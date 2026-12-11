export function asText(value: unknown): string {
  if (value == null) return "";
  if (typeof value === "string") return value;
  if (typeof value === "number" || typeof value === "boolean") return String(value);
  if (typeof value === "object" && "Valid" in value) {
    const row = value as { Valid?: boolean; String?: string };
    return row.Valid ? String(row.String ?? "") : "";
  }
  return "";
}

export function asBool(value: unknown): boolean {
  return value === true;
}

export function partyName(party: { legal_name: string; display_name?: string }): string {
  return party.display_name?.trim() || party.legal_name;
}

export function voucherLabel(type: string): string {
  return type
    .toLowerCase()
    .split("_")
    .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
    .join(" ");
}

export function formatDay(value: string): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value.slice(0, 10);
  return new Intl.DateTimeFormat("en-IN", {
    timeZone: "Asia/Kolkata",
    day: "2-digit",
    month: "short",
    year: "numeric",
  }).format(date);
}

export function movementWords(partyType: string, debit: number, credit: number): string {
  const billed = debit > 0 && credit === 0;
  const settled = credit > 0 && debit === 0;
  if (partyType === "VENDOR") {
    if (billed) return "Billed to you";
    if (settled) return "You paid";
  }
  if (partyType === "CUSTOMER") {
    if (billed) return "You billed them";
    if (settled) return "They paid";
  }
  if (billed) return "Debit";
  if (settled) return "Credit";
  return "Entry";
}

export function balanceWords(partyType: string, running: number): string {
  if (running === 0) return "Settled";
  if (partyType === "CUSTOMER") return running > 0 ? "They owe you" : "Credit in their favour";
  if (partyType === "VENDOR") return running < 0 ? "You owe them" : "You have paid ahead";
  return running > 0 ? "Debit balance" : "Credit balance";
}
