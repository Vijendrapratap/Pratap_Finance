package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

// Role constants matching PostgreSQL rbac_role_enum.
const (
	RoleFounderAdmin       = "FOUNDER_ADMIN"
	RoleOpsManager         = "OPS_MANAGER"
	RoleInternalAccountant = "INTERNAL_ACCOUNTANT"
	RoleCAAuditorReadOnly  = "CA_AUDITOR_READONLY"
)

// Permission represents an RBAC capability.
type Permission string

const (
	PermLedgerRead    Permission = "ledger:read"
	PermLedgerPost    Permission = "ledger:post"
	PermLedgerReverse Permission = "ledger:reverse"
	PermMasterWrite   Permission = "master:write"
	PermAuditVerify   Permission = "audit:verify"
	PermTallyImport   Permission = "ledger:tally_import"
)

var rolePermissions = map[string]map[Permission]bool{
	RoleFounderAdmin: {
		PermLedgerRead: true, PermLedgerPost: true, PermLedgerReverse: true,
		PermMasterWrite: true, PermAuditVerify: true, PermTallyImport: true,
	},
	RoleOpsManager: {
		PermLedgerRead: true, PermLedgerPost: true, PermMasterWrite: true,
	},
	RoleInternalAccountant: {
		PermLedgerRead: true, PermLedgerPost: true, PermLedgerReverse: true,
		PermMasterWrite: true, PermAuditVerify: true, PermTallyImport: true,
	},
	RoleCAAuditorReadOnly: {
		PermLedgerRead: true, PermAuditVerify: true,
	},
}

// HasPermission reports whether the given RBAC role grants the permission.
func HasPermission(role string, perm Permission) bool {
	perms, ok := rolePermissions[role]
	if !ok {
		return false
	}
	return perms[perm]
}

// Claims holds authenticated tenant/user identity embedded in short-lived access JWTs.
type Claims struct {
	UserID   uuid.UUID `json:"uid"`
	TenantID uuid.UUID `json:"tid"`
	Role     string    `json:"role"`
	jwt.RegisteredClaims
}

// TokenService issues and verifies short-lived JWT access tokens and rotating refresh tokens.
type TokenService struct {
	signingKey      []byte
	issuer          string
	accessTokenTTL  time.Duration
	refreshTokenTTL time.Duration
}

// NewTokenService constructs a TokenService.
func NewTokenService(signingKey []byte, issuer string, accessTTL, refreshTTL time.Duration) (*TokenService, error) {
	if len(signingKey) < 32 {
		return nil, errors.New("JWT signing key must be at least 32 bytes")
	}
	return &TokenService{
		signingKey:      append([]byte(nil), signingKey...),
		issuer:          issuer,
		accessTokenTTL:  accessTTL,
		refreshTokenTTL: refreshTTL,
	}, nil
}

// IssueAccessToken creates a signed HS256 JWT valid for accessTokenTTL (default 15m).
func (s *TokenService) IssueAccessToken(userID, tenantID uuid.UUID, role string) (string, error) {
	now := time.Now().UTC()
	claims := Claims{
		UserID:   userID,
		TenantID: tenantID,
		Role:     role,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    s.issuer,
			Subject:   userID.String(),
			ID:        uuid.NewString(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.accessTokenTTL)),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString(s.signingKey)
}

// VerifyAccessToken validates signature, issuer, and expiry of an access JWT.
func (s *TokenService) VerifyAccessToken(tokenString string) (*Claims, error) {
	tok, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method %v", t.Header["alg"])
		}
		return s.signingKey, nil
	}, jwt.WithIssuer(s.issuer))
	if err != nil {
		return nil, err
	}
	claims, ok := tok.Claims.(*Claims)
	if !ok || !tok.Valid {
		return nil, errors.New("invalid token claims")
	}
	return claims, nil
}

// NewRefreshToken generates an opaque refresh token and its SHA-256 hex digest.
func NewRefreshToken() (raw string, hash string, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(b)
	return raw, HashToken(raw), nil
}

// HashToken returns the SHA-256 hex digest of a raw refresh token.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// IssueRefreshToken persists a new refresh token family row inside a tenant transaction.
func (s *TokenService) IssueRefreshToken(ctx context.Context, tx pgx.Tx, tenantID, userID uuid.UUID) (string, uuid.UUID, error) {
	raw, hash, err := NewRefreshToken()
	if err != nil {
		return "", uuid.Nil, err
	}
	familyID := uuid.New()
	expiresAt := time.Now().UTC().Add(s.refreshTokenTTL)
	_, err = tx.Exec(ctx,
		`INSERT INTO refresh_tokens (tenant_id, user_id, token_hash, family_id, expires_at)
		 VALUES ($1, $2, $3, $4, $5)`,
		tenantID, userID, hash, familyID, expiresAt,
	)
	if err != nil {
		return "", uuid.Nil, fmt.Errorf("insert refresh token: %w", err)
	}
	return raw, familyID, nil
}

// RotateRefreshToken enforces one-time refresh token rotation and revokes the entire token family on reuse.
func (s *TokenService) RotateRefreshToken(ctx context.Context, tx pgx.Tx, rawToken string) (newRaw string, userID uuid.UUID, tenantID uuid.UUID, err error) {
	oldHash := HashToken(rawToken)
	var id, familyID uuid.UUID
	var expiresAt time.Time
	var revokedAt *time.Time

	err = tx.QueryRow(ctx,
		`SELECT id, tenant_id, user_id, family_id, expires_at, revoked_at
		 FROM refresh_tokens
		 WHERE token_hash = $1
		 FOR UPDATE`,
		oldHash,
	).Scan(&id, &tenantID, &userID, &familyID, &expiresAt, &revokedAt)
	if err != nil {
		return "", uuid.Nil, uuid.Nil, errors.New("refresh token not found")
	}

	if revokedAt != nil {
		// Replay detected: revoke the entire family immediately.
		_, _ = tx.Exec(ctx,
			`UPDATE refresh_tokens SET revoked_at = COALESCE(revoked_at, now()) WHERE family_id = $1`,
			familyID,
		)
		return "", uuid.Nil, uuid.Nil, errors.New("refresh token reuse detected; family revoked")
	}

	if time.Now().UTC().After(expiresAt) {
		return "", uuid.Nil, uuid.Nil, errors.New("refresh token expired")
	}

	newRaw, newHash, err := NewRefreshToken()
	if err != nil {
		return "", uuid.Nil, uuid.Nil, err
	}

	if _, err := tx.Exec(ctx,
		`UPDATE refresh_tokens SET revoked_at = now(), replaced_by_token_hash = $2 WHERE id = $1`,
		id, newHash,
	); err != nil {
		return "", uuid.Nil, uuid.Nil, err
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO refresh_tokens (tenant_id, user_id, token_hash, family_id, expires_at)
		 VALUES ($1, $2, $3, $4, $5)`,
		tenantID, userID, newHash, familyID, time.Now().UTC().Add(s.refreshTokenTTL),
	); err != nil {
		return "", uuid.Nil, uuid.Nil, err
	}

	return newRaw, userID, tenantID, nil
}

// HashPassword hashes a plaintext password with bcrypt.
func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// CheckPassword verifies a plaintext password against its bcrypt hash.
func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// GenerateTOTPSecret creates a base32-encoded 20-byte RFC 6238 secret and otpauth URI.
func GenerateTOTPSecret(issuer, accountEmail string) (secretBase32, otpauthURL string, err error) {
	raw := make([]byte, 20)
	if _, err = rand.Read(raw); err != nil {
		return "", "", err
	}
	secretBase32 = base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
	label := url.PathEscape(fmt.Sprintf("%s:%s", issuer, accountEmail))
	otpauthURL = fmt.Sprintf("otpauth://totp/%s?secret=%s&issuer=%s&digits=6&period=30",
		label, secretBase32, url.QueryEscape(issuer))
	return secretBase32, otpauthURL, nil
}

// VerifyTOTP validates a 6-digit TOTP code against secretBase32 allowing +/- 1 time step (30s).
func VerifyTOTP(secretBase32, code string, now time.Time) bool {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return false
	}
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(secretBase32)))
	if err != nil {
		return false
	}
	counter := now.UTC().Unix() / 30
	for delta := int64(-1); delta <= 1; delta++ {
		expected := computeHOTP(key, uint64(counter+delta))
		if subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return true
		}
	}
	return false
}

func computeHOTP(key []byte, counter uint64) string {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	binCode := (int(sum[offset]&0x7f) << 24) |
		(int(sum[offset+1]&0xff) << 16) |
		(int(sum[offset+2]&0xff) << 8) |
		int(sum[offset+3]&0xff)
	return fmt.Sprintf("%06d", binCode%1000000)
}
