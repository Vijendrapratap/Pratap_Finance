package auth

import (
	"bytes"
	"encoding/base32"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestJWTAndRBAC(t *testing.T) {
	svc, err := NewTokenService(bytes.Repeat([]byte{0x55}, 32), "finos.test", 15*time.Minute, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewTokenService: %v", err)
	}

	uid := uuid.New()
	tid := uuid.New()
	tok, err := svc.IssueAccessToken(uid, tid, RoleCAAuditorReadOnly)
	if err != nil {
		t.Fatalf("IssueAccessToken: %v", err)
	}

	claims, err := svc.VerifyAccessToken(tok)
	if err != nil {
		t.Fatalf("VerifyAccessToken: %v", err)
	}
	if claims.UserID != uid || claims.TenantID != tid || claims.Role != RoleCAAuditorReadOnly {
		t.Fatalf("claims mismatch: %+v", claims)
	}

	if !HasPermission(RoleCAAuditorReadOnly, PermAuditVerify) {
		t.Fatal("CA auditor should have audit:verify permission")
	}
	if HasPermission(RoleCAAuditorReadOnly, PermLedgerPost) {
		t.Fatal("CA auditor must NOT have ledger:post permission")
	}
}

func TestTOTPVerification(t *testing.T) {
	secret, uri, err := GenerateTOTPSecret("FinOS", "founder@startup.in")
	if err != nil {
		t.Fatalf("GenerateTOTPSecret: %v", err)
	}
	if uri == "" {
		t.Fatal("expected non-empty otpauth URI")
	}

	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		t.Fatalf("decode secret: %v", err)
	}
	now := time.Unix(1775000000, 0).UTC()
	code := computeHOTP(key, uint64(now.Unix()/30))
	if !VerifyTOTP(secret, code, now) {
		t.Fatalf("expected VerifyTOTP to accept generated code %s", code)
	}
	if VerifyTOTP(secret, "000000", now) && code != "000000" {
		t.Fatal("expected invalid TOTP code to be rejected")
	}
}
