export type Role =
  | "FOUNDER_ADMIN"
  | "OPS_MANAGER"
  | "INTERNAL_ACCOUNTANT"
  | "CA_AUDITOR_READONLY"
  | string;

export type Account = {
  id: string;
  code: string;
  name: string;
  account_type: "ASSET" | "LIABILITY" | "EQUITY" | "INCOME" | "EXPENSE" | string;
  normal_balance: "DEBIT" | "CREDIT" | string;
  schedule_iii_group: string;
  currency: string;
  active: boolean;
};

export type Party = {
  id: string;
  legal_name: string;
  display_name: string;
  party_type: "CUSTOMER" | "VENDOR" | "BOTH" | string;
  is_foreign: boolean;
  country_code: string;
  currency: string;
  gstin: string;
  state_code: string;
  is_msme: boolean;
  udyam_number: string;
  email: string;
  phone: string;
  pan_on_file: boolean;
};

export type TrialRow = {
  account_id: string;
  code: string;
  name: string;
  account_type: string;
  normal_balance: string;
  schedule_iii_group: string;
  total_debit: string;
  total_credit: string;
};

export type AgeingRow = {
  party_id: string;
  legal_name: string;
  party_type: string;
  is_msme: boolean;
  msme_credit_days: number;
  bucket_0_15: string;
  bucket_16_30: string;
  bucket_31_45: string;
  bucket_46_90: string;
  bucket_90_plus: string;
  net_balance: string;
};

export type AuditReport = {
  tenant_id: string;
  financial_year?: string;
  valid: boolean;
  total_checked: number;
  fy_records_checked: number;
  first_seq: number;
  last_seq: number;
  head_hash: string;
  failure_seq?: number;
  failure_reason?: string;
};

export type LedgerLine = {
  voucher_id: string;
  voucher_number: string;
  voucher_type: string;
  voucher_date: string;
  voucher_narration: string;
  account_code: string;
  account_name: string;
  line_no: number;
  debit_inr: string;
  credit_inr: string;
  currency: string;
  foreign_amount: string;
  fx_rate: string;
  line_narration: string;
  running_balance_inr: string;
};

export type TallyMaster = {
  name: string;
  parent_group: string;
  gstin?: string;
  opening_balance: string;
  is_debit: boolean;
  is_party: boolean;
  party_type?: string;
  udyam_number?: string;
};

export type TallyResult = {
  format: string;
  company_name?: string;
  masters: TallyMaster[];
  total_debit: string;
  total_credit: string;
  balanced: boolean;
  imbalance_amount: string;
};

export type Session = {
  accessToken: string;
  refreshToken: string;
  tenantId: string;
  role: Role;
  email: string;
  specimen: boolean;
};

export type DocumentRecord = {
  id: string;
  file_name: string;
  mime_type: string;
  byte_size: number;
  sha256_checksum: string;
  doc_category: string;
  financial_year: string;
  ocr_status: string;
  confidence?: string;
  tags: string[];
  notes: string;
  created_at: string;
};

export type ItemService = {
  id: string;
  code: string;
  name: string;
  description: string;
  kind: string;
  hsn_sac_code: string;
  gst_rate: string;
  unit: string;
  default_price: string;
  currency: string;
};

export type InvoiceLine = {
  id: string;
  line_no: number;
  description: string;
  hsn_sac_code: string;
  quantity: string;
  unit_price_foreign: string;
  discount_pct: string;
  taxable_inr: string;
  gst_rate: string;
  cgst_inr: string;
  sgst_inr: string;
  igst_inr: string;
  line_total_inr: string;
};

export type Invoice = {
  id: string;
  invoice_number: string;
  invoice_kind: string;
  supply_type: string;
  party_id: string;
  party_name: string;
  party_gstin?: string;
  invoice_date: string;
  due_date: string;
  financial_year: string;
  place_of_supply_state?: string;
  currency: string;
  fx_rate: string;
  lut_arn?: string;
  subtotal_foreign: string;
  subtotal_inr: string;
  cgst_inr: string;
  sgst_inr: string;
  igst_inr: string;
  total_foreign: string;
  total_inr: string;
  amount_paid_inr: string;
  status: string;
  payment_status: string;
  irn?: string;
  ack_no?: string;
  public_share_token?: string;
  notes: string;
  voucher_id?: string;
  upi_id?: string;
  lines?: InvoiceLine[];
};

export type Bill = {
  id: string;
  bill_number: string;
  supplier_invoice_no: string;
  party_id: string;
  party_name: string;
  party_is_msme: boolean;
  bill_date: string;
  due_date: string;
  financial_year: string;
  supply_type: string;
  currency: string;
  fx_rate: string;
  is_rcm: boolean;
  tds_section: string;
  tds_rate: string;
  tds_amount_inr: string;
  subtotal_inr: string;
  cgst_inr: string;
  sgst_inr: string;
  igst_inr: string;
  rcm_igst_inr: string;
  total_inr: string;
  net_payable_inr: string;
  amount_paid_inr: string;
  status: string;
  payment_status: string;
  itc_eligible: boolean;
  notes: string;
  voucher_id?: string;
  document_id?: string;
};

export type StatementLine = {
  account_id?: string;
  code: string;
  name: string;
  account_type: string;
  schedule_iii_group: string;
  amount_inr: string;
  plain_explanation: string;
};

export type StatementSection = {
  key: string;
  founder_title: string;
  ca_title: string;
  total_inr: string;
  lines: StatementLine[];
};

export type FinancialStatements = {
  financial_year: string;
  as_of_date: string;
  balance_sheet_balanced: boolean;
  total_assets_inr: string;
  total_liabilities_inr: string;
  total_equity_inr: string;
  total_liab_and_equity_inr: string;
  assets: StatementSection[];
  liabilities: StatementSection[];
  equity: StatementSection[];
  total_income_inr: string;
  total_expense_inr: string;
  net_profit_inr: string;
  net_margin_pct: string;
  profit_and_loss: StatementSection[];
  cash_opening_inr: string;
  cash_operating_inr: string;
  cash_investing_inr: string;
  cash_financing_inr: string;
  cash_closing_inr: string;
  monthly_avg_expense_inr: string;
  estimated_runway_months: string;
  founder_plain_summary: string;
};

export type FieldDiff = {
  field: string;
  before: string;
  after: string;
};

export type ActivityItem = {
  chain_seq: number;
  occurred_at: string;
  actor_name: string;
  actor_role: string;
  action: string;
  table_name: string;
  record_id: string;
  summary: string;
  changes?: FieldDiff[];
  row_hash: string;
};

export type BankAccount = {
  id: string;
  account_id: string;
  account_code: string;
  provider_name: string;
  account_label: string;
  account_number_masked: string;
  ifsc_or_swift: string;
  currency: string;
  is_gateway: boolean;
};

export type MatchCandidate = {
  entity_type: string;
  entity_id: string;
  doc_number: string;
  party_name: string;
  open_inr: string;
  confidence: string;
  reason: string;
};

export type BankTransaction = {
  id: string;
  bank_account_id: string;
  provider_name: string;
  tx_date: string;
  description: string;
  reference_no: string;
  debit_inr: string;
  credit_inr: string;
  foreign_amount: string;
  currency: string;
  gateway_fee_inr: string;
  status: string;
  matched_entity_type?: string;
  suggestions?: MatchCandidate[];
};

export type GSTR1Summary = {
  return_period: string;
  total_invoices: number;
  b2b_count: number;
  export_count: number;
  b2cs_count: number;
  cdnr_count: number;
  taxable_value_inr: string;
  cgst_inr: string;
  sgst_inr: string;
  igst_inr: string;
  export_zero_inr: string;
  warnings: string[];
  portal_json: unknown;
};

export type GSTR2BReconcileRow = {
  source: string;
  supplier_gstin: string;
  supplier_name: string;
  invoice_number: string;
  taxable_inr: string;
  total_gst_inr: string;
  match_status: string;
};

export type GSTR3BSummary = {
  return_period: string;
  outward_taxable_inr: string;
  export_zero_rated_inr: string;
  output_cgst_inr: string;
  output_sgst_inr: string;
  output_igst_inr: string;
  rcm_igst_inr: string;
  eligible_itc_cgst_inr: string;
  eligible_itc_sgst_inr: string;
  eligible_itc_igst_inr: string;
  cash_cgst_payable_inr: string;
  cash_sgst_payable_inr: string;
  cash_igst_payable_inr: string;
  total_cash_challan_inr: string;
  itc_carry_forward_inr: string;
  missing_in_2b_count: number;
  itc_at_risk_inr: string;
  period_status: string;
  gstr1_arn?: string;
  gstr3b_arn?: string;
  founder_explanation: string;
};

export type Employee = {
  id: string;
  emp_code: string;
  full_name: string;
  designation: string;
  email: string;
  pf_enabled: boolean;
  pt_state: string;
  tax_regime: string;
  annual_ctc_inr: string;
  bank_account_no: string;
  bank_ifsc: string;
};

export type PayrollRun = {
  id: string;
  pay_month: string;
  financial_year: string;
  run_date: string;
  status: string;
  total_gross_inr: string;
  total_pf_inr: string;
  total_pt_inr: string;
  total_tds_inr: string;
  total_net_inr: string;
};

export type TDSSectionSummary = {
  section: string;
  code: string;
  name: string;
  payable_inr: string;
};

export type DraftAction = {
  id: string;
  agent_name: string;
  action_type: string;
  title: string;
  rationale: string;
  confidence: string;
  debit_credit_preview: { side: string; account: string; amount_inr: string }[];
  validation_errors: string[];
  document_id?: string;
  status: string;
  created_at: string;
};

export type HabitInsight = {
  id: string;
  insight_key: string;
  category: string;
  severity: string;
  title: string;
  rationale: string;
  recommended_action: string;
  potential_impact_inr: string;
};

export type Citation = {
  label: string;
  href: string;
};

export type CopilotReply = {
  conversation_id: string;
  answer: string;
  provider: string;
  citations: Citation[];
  draft_action?: DraftAction;
};

export type TenantProfile = {
  tenant_id: string;
  legal_name: string;
  entity_type: string;
  gstin: string;
  state_code: string;
  active_lut_arn: string;
  business_mode: string;
  upi_id: string;
  bank_name: string;
  bank_account_no: string;
  bank_ifsc: string;
  invoice_terms: string;
  default_sac_code: string;
  auto_rcm_foreign_saas: boolean;
};

export type RecurringSchedule = {
  id: string;
  party_id: string;
  party_name: string;
  template_name: string;
  invoice_kind: string;
  currency: string;
  fx_rate: string;
  description: string;
  hsn_sac_code: string;
  unit_price_foreign: string;
  gst_rate: string;
  interval_days: number;
  next_run_date: string;
  auto_post: boolean;
};

export type FixedAsset = {
  id: string;
  asset_code: string;
  name: string;
  category: string;
  purchase_date: string;
  cost_inr: string;
  salvage_value_inr: string;
  useful_life_months: number;
  depreciation_method: string;
  accumulated_dep_inr: string;
  net_book_value_inr: string;
  last_dep_date?: string;
};

export type HSNSACCode = {
  code: string;
  kind: string;
  title: string;
  default_rate: string;
};

export type PlaybookEntry = {
  slug: string;
  title: string;
  category: string;
  content: string;
  source: string;
};
