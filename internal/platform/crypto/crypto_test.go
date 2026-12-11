package crypto

import (
	"bytes"
	"testing"
)

func TestEnvelopeEncryptDecrypt(t *testing.T) {
	mk := bytes.Repeat([]byte{0x11}, 32)
	bk := bytes.Repeat([]byte{0x22}, 32)
	enc, err := NewEnvelopeEncryptor(mk, bk)
	if err != nil {
		t.Fatalf("NewEnvelopeEncryptor: %v", err)
	}

	aad := []byte("tenant-123")
	blob, err := enc.Encrypt("ABCDE1234F", aad)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	got, err := enc.Decrypt(blob, aad)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if got != "ABCDE1234F" {
		t.Fatalf("got %q, want %q", got, "ABCDE1234F")
	}

	if _, err := enc.Decrypt(blob, []byte("tenant-999")); err == nil {
		t.Fatal("expected Decrypt with wrong tenant AAD to fail")
	}
}

func TestBlindIndexAndPAN(t *testing.T) {
	mk := bytes.Repeat([]byte{0x11}, 32)
	bk := bytes.Repeat([]byte{0x22}, 32)
	enc, _ := NewEnvelopeEncryptor(mk, bk)

	h1 := enc.BlindIndex("abcde1234f")
	h2 := enc.BlindIndex("  ABCDE1234F ")
	if h1 != h2 || len(h1) != 64 {
		t.Fatalf("expected deterministic 64-char blind index, got %q vs %q", h1, h2)
	}

	norm, entityType, ok := ParsePAN(" aabcp1234q ")
	if !ok || norm != "AABCP1234Q" || entityType != "C" {
		t.Fatalf("unexpected PAN parse: norm=%q type=%q ok=%v", norm, entityType, ok)
	}
	normP, entityTypeP, okP := ParsePAN("aaapc1234q")
	if !okP || normP != "AAAPC1234Q" || entityTypeP != "P" {
		t.Fatalf("unexpected individual PAN parse: norm=%q type=%q ok=%v", normP, entityTypeP, okP)
	}
	if _, _, ok := ParsePAN("INVALID"); ok {
		t.Fatal("expected invalid PAN to be rejected")
	}
}
