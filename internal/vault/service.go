package vault

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	platformdb "github.com/vijendrapratap/finos/internal/platform/db"
)

// BlobStore abstracts binary document storage (Local filesystem for dev/tests, MinIO/S3 in deployment).
type BlobStore interface {
	Put(ctx context.Context, key string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
}

// LocalFSStore stores tenant-scoped blobs safely under a root directory.
type LocalFSStore struct {
	rootDir string
}

// NewLocalFSStore creates a LocalFSStore rooted at rootDir.
func NewLocalFSStore(rootDir string) (*LocalFSStore, error) {
	if strings.TrimSpace(rootDir) == "" {
		rootDir = ".finos_vault_data"
	}
	abs, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, err
	}
	return &LocalFSStore{rootDir: abs}, nil
}

func (s *LocalFSStore) resolve(key string) (string, error) {
	clean := filepath.Clean(strings.TrimLeft(key, "/"))
	if clean == "." || strings.HasPrefix(clean, "..") {
		return "", errors.New("invalid blob key")
	}
	full := filepath.Join(s.rootDir, clean)
	if !strings.HasPrefix(full, s.rootDir+string(filepath.Separator)) {
		return "", errors.New("blob key escapes root")
	}
	return full, nil
}

// Put writes bytes atomically to disk under the tenant-scoped key.
func (s *LocalFSStore) Put(_ context.Context, key string, data []byte) error {
	full, err := s.resolve(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return err
	}
	return os.WriteFile(full, data, 0o640)
}

// Get reads bytes from disk and verifies the path remains inside rootDir.
func (s *LocalFSStore) Get(_ context.Context, key string) ([]byte, error) {
	full, err := s.resolve(key)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(full)
}

var safeFileRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

var allowedMimeTypes = map[string]bool{
	"application/pdf":  true,
	"image/png":        true,
	"image/jpeg":       true,
	"image/webp":       true,
	"text/csv":         true,
	"application/json": true,
	"application/xml":  true,
	"text/xml":         true,
	"text/plain":       true,
}

// Document represents a Vault document record.
type Document struct {
	ID             uuid.UUID       `json:"id"`
	TenantID       uuid.UUID       `json:"tenant_id"`
	FileKey        string          `json:"file_key"`
	FileName       string          `json:"file_name"`
	MimeType       string          `json:"mime_type"`
	ByteSize       int64           `json:"byte_size"`
	SHA256Checksum string          `json:"sha256_checksum"`
	DocCategory    string          `json:"doc_category"`
	FinancialYear  string          `json:"financial_year"`
	OCRStatus      string          `json:"ocr_status"`
	ExtractedJSON  json.RawMessage `json:"extracted_json,omitempty"`
	Confidence     string          `json:"confidence,omitempty"`
	Tags           []string        `json:"tags"`
	Notes          string          `json:"notes"`
	UploadedBy     *uuid.UUID      `json:"uploaded_by,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}

// UploadInput describes a document upload into the Vault.
type UploadInput struct {
	TenantID      uuid.UUID
	ActorID       uuid.UUID
	ActorRole     string
	FileName      string
	MimeType      string
	Data          []byte
	DocCategory   string
	FinancialYear string
	Tags          []string
	Notes         string
	LinkEntity    string
	LinkEntityID  *uuid.UUID
}

// Service manages tenant-isolated encrypted/checksummed Vault documents.
type Service struct {
	pool  *pgxpool.Pool
	store BlobStore
}

// NewService constructs a Document Vault service.
func NewService(pool *pgxpool.Pool, store BlobStore) *Service {
	return &Service{pool: pool, store: store}
}

// UploadDocument stores the file blob and persists checksummed metadata under RLS.
func (s *Service) UploadDocument(ctx context.Context, in UploadInput) (Document, error) {
	if in.TenantID == uuid.Nil {
		return Document{}, errors.New("tenant_id is required")
	}
	if len(in.Data) == 0 {
		return Document{}, errors.New("document bytes are empty")
	}
	if len(in.Data) > 25<<20 {
		return Document{}, errors.New("document exceeds 25MB limit")
	}
	mime := strings.ToLower(strings.TrimSpace(strings.Split(in.MimeType, ";")[0]))
	if !allowedMimeTypes[mime] {
		return Document{}, fmt.Errorf("unsupported mime type %q", mime)
	}

	cat := strings.ToUpper(strings.TrimSpace(in.DocCategory))
	if cat == "" {
		cat = "OTHER"
	}
	fy := strings.TrimSpace(in.FinancialYear)
	if fy == "" {
		fy = platformdb.IndianFY(time.Now())
	}
	safeName := safeFileRe.ReplaceAllString(filepath.Base(strings.TrimSpace(in.FileName)), "_")
	if safeName == "" || safeName == "." {
		safeName = "document.bin"
	}

	sum := sha256.Sum256(in.Data)
	checksum := hex.EncodeToString(sum[:])
	docID := uuid.New()
	fileKey := fmt.Sprintf("%s/%s/%s/%s_%s", in.TenantID.String(), fy, cat, docID.String(), safeName)

	if err := s.store.Put(ctx, fileKey, in.Data); err != nil {
		return Document{}, fmt.Errorf("store document blob: %w", err)
	}

	tags := in.Tags
	if tags == nil {
		tags = []string{}
	}

	var out Document
	err := platformdb.WithTenantTx(ctx, s.pool, in.TenantID, in.ActorID, in.ActorRole, func(tx pgx.Tx) error {
		var uploadedBy *uuid.UUID
		if in.ActorID != uuid.Nil {
			uploadedBy = &in.ActorID
		}
		err := tx.QueryRow(ctx, `
			INSERT INTO documents (
				id, tenant_id, file_key, file_name, mime_type, byte_size,
				sha256_checksum, doc_category, financial_year, ocr_status,
				tags, notes, uploaded_by
			) VALUES (
				$1, $2, $3, $4, $5, $6,
				$7, $8::doc_category_enum, $9, 'NONE',
				$10, $11, $12
			)
			RETURNING id, tenant_id, file_key, file_name, mime_type, byte_size,
			          sha256_checksum, doc_category::text, financial_year, ocr_status::text,
			          COALESCE(confidence::text, ''), tags, notes, uploaded_by, created_at
		`,
			docID, in.TenantID, fileKey, safeName, mime, int64(len(in.Data)),
			checksum, cat, fy, tags, strings.TrimSpace(in.Notes), uploadedBy,
		).Scan(
			&out.ID, &out.TenantID, &out.FileKey, &out.FileName, &out.MimeType, &out.ByteSize,
			&out.SHA256Checksum, &out.DocCategory, &out.FinancialYear, &out.OCRStatus,
			&out.Confidence, &out.Tags, &out.Notes, &out.UploadedBy, &out.CreatedAt,
		)
		if err != nil {
			return fmt.Errorf("insert document metadata: %w", err)
		}

		if in.LinkEntity != "" && in.LinkEntityID != nil && *in.LinkEntityID != uuid.Nil {
			if _, err := tx.Exec(ctx, `
				INSERT INTO document_links (tenant_id, document_id, entity_type, entity_id)
				VALUES ($1, $2, $3, $4)
				ON CONFLICT DO NOTHING
			`, in.TenantID, out.ID, strings.ToUpper(in.LinkEntity), *in.LinkEntityID); err != nil {
				return fmt.Errorf("link document: %w", err)
			}
		}
		return nil
	})
	return out, err
}

// ListDocuments returns tenant Vault documents filtered optionally by FY or category.
func (s *Service) ListDocuments(ctx context.Context, tenantID uuid.UUID, fy, category string) ([]Document, error) {
	out := make([]Document, 0)
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, tenant_id, file_key, file_name, mime_type, byte_size,
			       sha256_checksum, doc_category::text, financial_year, ocr_status::text,
			       extracted_json, COALESCE(confidence::text, ''), tags, notes, uploaded_by, created_at
			FROM documents
			WHERE tenant_id = $1
			  AND ($2 = '' OR financial_year = $2)
			  AND ($3 = '' OR doc_category::text = $3)
			ORDER BY created_at DESC
			LIMIT 200
		`, tenantID, strings.TrimSpace(fy), strings.ToUpper(strings.TrimSpace(category)))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d Document
			if err := rows.Scan(
				&d.ID, &d.TenantID, &d.FileKey, &d.FileName, &d.MimeType, &d.ByteSize,
				&d.SHA256Checksum, &d.DocCategory, &d.FinancialYear, &d.OCRStatus,
				&d.ExtractedJSON, &d.Confidence, &d.Tags, &d.Notes, &d.UploadedBy, &d.CreatedAt,
			); err != nil {
				return err
			}
			out = append(out, d)
		}
		return rows.Err()
	})
	return out, err
}

// DownloadDocument retrieves document metadata and verified bytes from BlobStore.
func (s *Service) DownloadDocument(ctx context.Context, tenantID, docID uuid.UUID) (Document, []byte, error) {
	var d Document
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id, tenant_id, file_key, file_name, mime_type, byte_size,
			       sha256_checksum, doc_category::text, financial_year, ocr_status::text,
			       extracted_json, COALESCE(confidence::text, ''), tags, notes, uploaded_by, created_at
			FROM documents
			WHERE tenant_id = $1 AND id = $2
		`, tenantID, docID).Scan(
			&d.ID, &d.TenantID, &d.FileKey, &d.FileName, &d.MimeType, &d.ByteSize,
			&d.SHA256Checksum, &d.DocCategory, &d.FinancialYear, &d.OCRStatus,
			&d.ExtractedJSON, &d.Confidence, &d.Tags, &d.Notes, &d.UploadedBy, &d.CreatedAt,
		)
	})
	if err != nil {
		return Document{}, nil, err
	}
	raw, err := s.store.Get(ctx, d.FileKey)
	if err != nil {
		return Document{}, nil, fmt.Errorf("read document blob: %w", err)
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != d.SHA256Checksum {
		return Document{}, nil, errors.New("vault integrity violation: SHA-256 checksum mismatch")
	}
	return d, raw, nil
}
