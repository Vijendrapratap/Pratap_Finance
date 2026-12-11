package knowledge

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	platformdb "github.com/vijendrapratap/finos/internal/platform/db"
)

// PlaybookEntry represents an Indian startup accounting/compliance rule or tenant SOP.
type PlaybookEntry struct {
	Slug     string `json:"slug"`
	Title    string `json:"title"`
	Category string `json:"category"`
	Content  string `json:"content"`
	Source   string `json:"source"`
}

// HSNSACCode represents a GST HSN/SAC master entry for startup billing & expenses.
type HSNSACCode struct {
	Code        string `json:"code"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	DefaultRate string `json:"default_rate"`
}

var builtinPlaybook = []PlaybookEntry{
	{
		Slug:     "export-lut-zero-rated",
		Title:    "Export of Software & Services under LUT (0% IGST)",
		Category: "GST_EXPORT",
		Source:   "IGST Act Sec 16 / CGST Rule 96A",
		Content:  "Indian tech startups exporting software or consulting services outside India can bill at 0% IGST using an annual Letter of Undertaking (LUT) ARN, provided payment arrives in convertible foreign exchange (USD/EUR/AED) and e-FIRA/FIRC proof is archived in the Vault.",
	},
	{
		Slug:     "foreign-saas-rcm",
		Title:    "Reverse Charge (RCM) on Foreign Cloud & AI SaaS",
		Category: "GST_RCM",
		Source:   "IGST Act Sec 5(3) / Import of Services",
		Content:  "When an Indian company pays foreign SaaS/AI vendors (AWS US, OpenAI, Anthropic, GitHub, Vercel, Figma) that do not charge Indian GST, the company must self-assess 18% IGST under Reverse Charge in GSTR-3B Table 3.1(d) (paid in cash) and immediately claim it back as Input Tax Credit in Table 4(A)(3).",
	},
	{
		Slug:     "msme-sec-43bh",
		Title:    "MSME 45-Day Payment Rule (Income Tax Sec 43B(h))",
		Category: "TAX_MSME",
		Source:   "Income Tax Act Sec 43B(h)",
		Content:  "Invoices from Micro & Small Enterprises (Udyam registered) must be paid within 45 days (or 15 days if no written agreement exists). Unpaid MSME expenses past the due window by March 31 are disallowed as business deductions for Income Tax that year.",
	},
	{
		Slug:     "gstr2b-itc-rule",
		Title:    "GSTR-2B ITC Reconciliation before Monthly Filing",
		Category: "GST_ITC",
		Source:   "CGST Rule 36(4) / Sec 16(2)(aa)",
		Content:  "You can only claim GST Input Tax Credit in GSTR-3B if the supplier has filed their GSTR-1 and the invoice appears in your GSTR-2B statement. FinOS flags MISSING_IN_2B invoices before you file.",
	},
	{
		Slug:     "tds-sections-startup",
		Title:    "Startup TDS Rules: Sec 192, 194J, 194C, 194I & Due Date",
		Category: "TDS",
		Source:   "Income Tax Act Chapter XVII-B",
		Content:  "Deduct 10% under Sec 194J for technical/professional consultants, 1% (individual) or 2% (company) under Sec 194C for contractors, 10% under Sec 194I for rent, and Sec 192 slab TDS for salaried employees. Deposit all TDS via ITNS 281 by the 7th of the following month.",
	},
	{
		Slug:     "as11-forex",
		Title:    "AS 11 Foreign Currency Settlement & Realized FX Gain/Loss",
		Category: "ACCOUNTING",
		Source:   "AS 11 / Ind AS 21",
		Content:  "Export invoices are booked in INR using the invoice-date RBI/customs reference rate. When funds later settle through Skydo, Wise, or PayPal, any exchange difference between invoice rate and bank settlement rate is booked to Realized Forex Gain (4110) or Loss (5110).",
	},
	{
		Slug:     "mca-rule-3-audit-trail",
		Title:    "MCA Rule 3(1) Tamper-Evident Edit Log Compliance",
		Category: "AUDIT",
		Source:   "Companies (Accounts) Rules 3(1)",
		Content:  "Every Pvt Ltd / OPC company must use accounting software with a non-disableable edit log recording every create, edit, and delete with timestamps. FinOS enforces an append-only SHA-256 hash chain in PostgreSQL.",
	},
}

var builtinHSNSAC = []HSNSACCode{
	{Code: "998314", Kind: "SAC", Title: "IT design, software development & SaaS platforms", DefaultRate: "18"},
	{Code: "998313", Kind: "SAC", Title: "IT consulting, technical advisory & architecture", DefaultRate: "18"},
	{Code: "998315", Kind: "SAC", Title: "Hosting, cloud infrastructure & IT infrastructure provisioning", DefaultRate: "18"},
	{Code: "998316", Kind: "SAC", Title: "IT infrastructure & network management services", DefaultRate: "18"},
	{Code: "998311", Kind: "SAC", Title: "Management consulting & business strategy services", DefaultRate: "18"},
	{Code: "998361", Kind: "SAC", Title: "Advertising, digital marketing & growth services", DefaultRate: "18"},
	{Code: "998399", Kind: "SAC", Title: "Other professional, technical & UI/UX design services", DefaultRate: "18"},
	{Code: "998431", Kind: "SAC", Title: "Online text, SaaS content & digital information services", DefaultRate: "18"},
	{Code: "997331", Kind: "SAC", Title: "Licensing services for right to use computer software", DefaultRate: "18"},
	{Code: "8471", Kind: "HSN", Title: "Automatic data processing machines (Laptops, Servers, GPU rigs)", DefaultRate: "18"},
	{Code: "8517", Kind: "HSN", Title: "Networking routers, switches & communication gear", DefaultRate: "18"},
	{Code: "9403", Kind: "HSN", Title: "Office furniture & workstations", DefaultRate: "18"},
}

// Service provides statutory Indian accounting playbooks, tenant SOPs, and HSN/SAC lookup.
type Service struct {
	pool *pgxpool.Pool
}

// NewService constructs a knowledge Service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// SearchHSNSAC searches built-in GST HSN/SAC codes by keyword or code prefix.
func SearchHSNSAC(query string) []HSNSACCode {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return append([]HSNSACCode(nil), builtinHSNSAC...)
	}
	out := make([]HSNSACCode, 0)
	for _, item := range builtinHSNSAC {
		if strings.Contains(strings.ToLower(item.Code+" "+item.Title+" "+item.Kind), q) {
			out = append(out, item)
		}
	}
	return out
}

// SearchPlaybook returns matching built-in statutory rules plus tenant custom knowledge articles.
func (s *Service) SearchPlaybook(ctx context.Context, tenantID uuid.UUID, query string) ([]PlaybookEntry, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]PlaybookEntry, 0)

	for _, entry := range builtinPlaybook {
		if q == "" || strings.Contains(strings.ToLower(entry.Title+" "+entry.Content+" "+entry.Category), q) {
			out = append(out, entry)
		}
	}

	if tenantID != uuid.Nil && s.pool != nil {
		_ = platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `
				SELECT slug, title, category, content
				FROM knowledge_articles
				WHERE tenant_id = $1
				  AND ($2 = '' OR search_tsv @@ plainto_tsquery('english', $2))
				ORDER BY updated_at DESC
				LIMIT 20
			`, tenantID, strings.TrimSpace(query))
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var p PlaybookEntry
				p.Source = "Company SOP"
				if err := rows.Scan(&p.Slug, &p.Title, &p.Category, &p.Content); err != nil {
					return err
				}
				out = append(out, p)
			}
			return rows.Err()
		})
	}
	return out, nil
}
