package config

import "testing"

func TestEnforceDBConfirmHost(t *testing.T) {
	if err := EnforceDBConfirmHost("postgres://user:pass@localhost:5432/finos", ""); err != nil {
		t.Fatalf("localhost should not require DB_CONFIRM_HOST: %v", err)
	}
	if err := EnforceDBConfirmHost("postgres://user:pass@127.0.0.1:5432/finos", ""); err != nil {
		t.Fatalf("127.0.0.1 should not require DB_CONFIRM_HOST: %v", err)
	}
	if err := EnforceDBConfirmHost("postgres://user:pass@prod-db.ap-south-1.rds.amazonaws.com:5432/finos", ""); err == nil {
		t.Fatal("expected remote host without DB_CONFIRM_HOST to fail")
	}
	if err := EnforceDBConfirmHost("postgres://user:pass@prod-db.ap-south-1.rds.amazonaws.com:5432/finos", "wrong-host"); err == nil {
		t.Fatal("expected mismatched DB_CONFIRM_HOST to fail")
	}
	if err := EnforceDBConfirmHost("postgres://user:pass@prod-db.ap-south-1.rds.amazonaws.com:5432/finos", "prod-db.ap-south-1.rds.amazonaws.com"); err != nil {
		t.Fatalf("matching DB_CONFIRM_HOST should pass: %v", err)
	}
}
