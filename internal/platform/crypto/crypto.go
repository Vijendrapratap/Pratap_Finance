package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

const envelopeVersion byte = 1

var panRegex = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)

// EnvelopeEncryptor provides AES-256-GCM envelope encryption and HMAC-SHA256 blind indexing
// for sensitive identifiers (PAN, TAN, bank account numbers, gateway secrets).
type EnvelopeEncryptor struct {
	masterKey []byte
	blindKey  []byte
}

// NewEnvelopeEncryptor constructs an encryptor from 32-byte master and blind-index keys.
func NewEnvelopeEncryptor(masterKey, blindKey []byte) (*EnvelopeEncryptor, error) {
	if len(masterKey) != 32 {
		return nil, fmt.Errorf("masterKey must be 32 bytes, got %d", len(masterKey))
	}
	if len(blindKey) != 32 {
		return nil, fmt.Errorf("blindKey must be 32 bytes, got %d", len(blindKey))
	}
	mk := append([]byte(nil), masterKey...)
	bk := append([]byte(nil), blindKey...)
	return &EnvelopeEncryptor{masterKey: mk, blindKey: bk}, nil
}

// Encrypt generates a fresh per-record DEK, encrypts plaintext with AAD, and wraps the DEK.
func (e *EnvelopeEncryptor) Encrypt(plaintext string, aad []byte) ([]byte, error) {
	dek := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, dek); err != nil {
		return nil, fmt.Errorf("generate dek: %w", err)
	}
	defer zeroBytes(dek)

	wrappedDEK, err := sealGCM(e.masterKey, dek, aad)
	if err != nil {
		return nil, fmt.Errorf("wrap dek: %w", err)
	}
	ciphertext, err := sealGCM(dek, []byte(plaintext), aad)
	if err != nil {
		return nil, fmt.Errorf("encrypt payload: %w", err)
	}

	out := make([]byte, 1+2+len(wrappedDEK)+len(ciphertext))
	out[0] = envelopeVersion
	binary.BigEndian.PutUint16(out[1:3], uint16(len(wrappedDEK)))
	copy(out[3:3+len(wrappedDEK)], wrappedDEK)
	copy(out[3+len(wrappedDEK):], ciphertext)
	return out, nil
}

// Decrypt unwraps the per-record DEK using AAD and decrypts the payload.
func (e *EnvelopeEncryptor) Decrypt(blob []byte, aad []byte) (string, error) {
	if len(blob) < 4 {
		return "", errors.New("ciphertext too short")
	}
	if blob[0] != envelopeVersion {
		return "", fmt.Errorf("unsupported envelope version %d", blob[0])
	}
	wrappedLen := int(binary.BigEndian.Uint16(blob[1:3]))
	if wrappedLen <= 0 || 3+wrappedLen >= len(blob) {
		return "", errors.New("malformed envelope header")
	}

	wrappedDEK := blob[3 : 3+wrappedLen]
	ciphertext := blob[3+wrappedLen:]

	dek, err := openGCM(e.masterKey, wrappedDEK, aad)
	if err != nil {
		return "", fmt.Errorf("unwrap dek: %w", err)
	}
	defer zeroBytes(dek)

	plain, err := openGCM(dek, ciphertext, aad)
	if err != nil {
		return "", fmt.Errorf("decrypt payload: %w", err)
	}
	return string(plain), nil
}

// BlindIndex returns a deterministic 64-char hex HMAC-SHA256 digest for exact lookup.
func (e *EnvelopeEncryptor) BlindIndex(value string) string {
	normalized := strings.ToUpper(strings.TrimSpace(value))
	mac := hmac.New(sha256.New, e.blindKey)
	mac.Write([]byte(normalized))
	return hex.EncodeToString(mac.Sum(nil))
}

// ParsePAN validates an Indian PAN and returns its 4th character entity type (P, C, H, F, etc.).
func ParsePAN(pan string) (normalized string, entityType string, valid bool) {
	n := strings.ToUpper(strings.TrimSpace(pan))
	if !panRegex.MatchString(n) {
		return "", "", false
	}
	return n, string(n[3]), true
}

func sealGCM(key, plaintext, aad []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plaintext, aad), nil
}

func openGCM(key, sealed, aad []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(sealed) < ns {
		return nil, errors.New("sealed data shorter than nonce")
	}
	return gcm.Open(nil, sealed[:ns], sealed[ns:], aad)
}

func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
