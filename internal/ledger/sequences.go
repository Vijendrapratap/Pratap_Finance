package ledger

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// NextDocNumberTx atomically increments and formats a gap-free per-FY document number.
func NextDocNumberTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, fy, docType, defaultPrefix string) (string, error) {
	if tenantID == uuid.Nil {
		return "", fmt.Errorf("tenant_id is required")
	}
	if strings.TrimSpace(fy) == "" {
		return "", fmt.Errorf("financial_year is required")
	}
	prefix := strings.ToUpper(strings.TrimSpace(defaultPrefix))
	if prefix == "" {
		prefix = strings.ToUpper(strings.TrimSpace(docType))
	}

	var seq int64
	var actualPrefix string
	err := tx.QueryRow(ctx, `
		INSERT INTO doc_sequences (tenant_id, financial_year, doc_type, prefix, last_number)
		VALUES ($1, $2, $3, $4, 1)
		ON CONFLICT (tenant_id, financial_year, doc_type)
		DO UPDATE SET last_number = doc_sequences.last_number + 1, updated_at = now()
		RETURNING last_number, prefix
	`, tenantID, fy, docType, prefix).Scan(&seq, &actualPrefix)
	if err != nil {
		return "", fmt.Errorf("next doc sequence (%s): %w", docType, err)
	}

	// Compact FY tag: "2026-27" -> "2627"
	fyCompact := strings.ReplaceAll(fy, "-", "")
	if len(fyCompact) == 6 {
		fyCompact = fyCompact[2:]
	}
	return fmt.Sprintf("%s-%s-%04d", actualPrefix, fyCompact, seq), nil
}
