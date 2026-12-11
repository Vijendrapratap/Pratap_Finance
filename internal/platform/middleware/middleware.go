package middleware

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/time/rate"

	"github.com/vijendrapratap/finos/internal/platform/auth"
	"github.com/vijendrapratap/finos/internal/platform/db"
)

type ctxKey string

const claimsContextKey ctxKey = "finos_auth_claims"

// ClaimsFromContext retrieves verified JWT claims injected by Authenticate.
func ClaimsFromContext(ctx context.Context) (*auth.Claims, bool) {
	c, ok := ctx.Value(claimsContextKey).(*auth.Claims)
	return c, ok
}

// StructuredLogger emits structured slog JSON/text logs per HTTP request.
func StructuredLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)

			var tenantID, userID, role string
			if c, ok := ClaimsFromContext(r.Context()); ok {
				tenantID = c.TenantID.String()
				userID = c.UserID.String()
				role = c.Role
			}

			logger.Info("http_request",
				slog.String("request_id", middleware.GetReqID(r.Context())),
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", ww.Status()),
				slog.Int("bytes", ww.BytesWritten()),
				slog.Duration("duration", time.Since(start)),
				slog.String("tenant_id", tenantID),
				slog.String("user_id", userID),
				slog.String("role", role),
			)
		})
	}
}

// Authenticate validates Bearer JWTs and attaches Claims to request context.
func Authenticate(tokens *auth.TokenService) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := strings.TrimSpace(r.Header.Get("Authorization"))
			if !strings.HasPrefix(raw, "Bearer ") {
				writeJSONError(w, http.StatusUnauthorized, "missing bearer token")
				return
			}
			claims, err := tokens.VerifyAccessToken(strings.TrimPrefix(raw, "Bearer "))
			if err != nil {
				writeJSONError(w, http.StatusUnauthorized, "invalid or expired token")
				return
			}
			ctx := context.WithValue(r.Context(), claimsContextKey, claims)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequirePermission enforces RBAC permissions on protected routes.
func RequirePermission(perm auth.Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := ClaimsFromContext(r.Context())
			if !ok {
				writeJSONError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			if !auth.HasPermission(claims.Role, perm) {
				writeJSONError(w, http.StatusForbidden, "insufficient role permissions")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

type ipLimiterEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// RateLimit applies an in-memory per-IP token bucket limiter with bounded map cleanup.
func RateLimit(rps rate.Limit, burst int) func(http.Handler) http.Handler {
	var (
		mu      sync.Mutex
		entries = make(map[string]*ipLimiterEntry)
	)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := clientIP(r)
			now := time.Now()

			mu.Lock()
			if len(entries) > 5000 {
				cutoff := now.Add(-10 * time.Minute)
				for k, v := range entries {
					if v.lastSeen.Before(cutoff) {
						delete(entries, k)
					}
				}
			}
			entry, ok := entries[ip]
			if !ok {
				entry = &ipLimiterEntry{limiter: rate.NewLimiter(rps, burst)}
				entries[ip] = entry
			}
			entry.lastSeen = now
			allowed := entry.limiter.Allow()
			mu.Unlock()

			if !allowed {
				writeJSONError(w, http.StatusTooManyRequests, "rate limit exceeded")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Idempotency enforces Postgres-backed Idempotency-Key deduplication on mutating requests.
func Idempotency(pool *pgxpool.Pool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodPatch {
				next.ServeHTTP(w, r)
				return
			}
			key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
			if key == "" {
				next.ServeHTTP(w, r)
				return
			}
			claims, ok := ClaimsFromContext(r.Context())
			if !ok || claims.TenantID == uuid.Nil {
				next.ServeHTTP(w, r)
				return
			}

			bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, "failed to read request body")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(bodyBytes))

			sum := sha256.Sum256(bodyBytes)
			reqHash := hex.EncodeToString(sum[:])

			var replayStatus int
			var replayBody []byte
			var replayed bool
			var conflict bool

			err = db.WithTenantTx(r.Context(), pool, claims.TenantID, claims.UserID, claims.Role, func(tx pgx.Tx) error {
				var existingHash string
				var respStatus *int
				var respBody []byte

				err := tx.QueryRow(r.Context(),
					`SELECT request_hash, response_status, response_body
					 FROM idempotency_keys
					 WHERE tenant_id = $1 AND idempotency_key = $2
					 FOR UPDATE`,
					claims.TenantID, key,
				).Scan(&existingHash, &respStatus, &respBody)
				if err == nil {
					if existingHash != reqHash {
						conflict = true
						return nil
					}
					if respStatus != nil {
						replayStatus = *respStatus
						replayBody = respBody
						replayed = true
					}
					return nil
				}
				if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}

				_, err = tx.Exec(r.Context(),
					`INSERT INTO idempotency_keys (tenant_id, idempotency_key, request_method, request_path, request_hash)
					 VALUES ($1, $2, $3, $4, $5)`,
					claims.TenantID, key, r.Method, r.URL.Path, reqHash,
				)
				return err
			})
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, "idempotency check failed")
				return
			}
			if conflict {
				writeJSONError(w, http.StatusConflict, "Idempotency-Key reused with different request payload")
				return
			}
			if replayed {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Idempotency-Replayed", "true")
				w.WriteHeader(replayStatus)
				_, _ = w.Write(replayBody)
				return
			}

			rec := &responseRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)

			if rec.status >= 200 && rec.status < 500 {
				_ = db.WithTenantTx(r.Context(), pool, claims.TenantID, claims.UserID, claims.Role, func(tx pgx.Tx) error {
					_, err := tx.Exec(r.Context(),
						`UPDATE idempotency_keys
						 SET response_status = $3, response_body = $4, completed_at = now()
						 WHERE tenant_id = $1 AND idempotency_key = $2`,
						claims.TenantID, key, rec.status, rec.body.Bytes(),
					)
					return err
				})
			}
		})
	}
}

type responseRecorder struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (rr *responseRecorder) WriteHeader(code int) {
	rr.status = code
	rr.ResponseWriter.WriteHeader(code)
}

func (rr *responseRecorder) Write(b []byte) (int, error) {
	rr.body.Write(b)
	return rr.ResponseWriter.Write(b)
}

func clientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if first, _, ok := strings.Cut(xff, ","); ok {
			return strings.TrimSpace(first)
		}
		return xff
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
