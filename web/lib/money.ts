/** Display-only money. The ledger stays exact on the server. */

export function paise(raw: string | number | null | undefined): number {
  if (raw == null) return 0;
  let s = typeof raw === "number" ? raw.toFixed(4) : String(raw).trim();
  if (!s || s === "null") return 0;
  let neg = false;
  if (s.startsWith("-")) {
    neg = true;
    s = s.slice(1);
  }
  if (!/^\d+(\.\d+)?$/.test(s)) return 0;
  const [whole, frac = ""] = s.split(".");
  const scale = BigInt(10000);
  const millis = BigInt(whole) * scale + BigInt((frac + "0000").slice(0, 4));
  const rounded = (millis + BigInt(50)) / BigInt(100);
  const n = Number(rounded);
  return neg ? -n : n;
}

export function formatPaise(p: number): string {
  const sign = p < 0 ? "−" : "";
  const abs = Math.abs(Math.trunc(p));
  const rupees = Math.floor(abs / 100);
  const cents = abs % 100;
  const grouped = new Intl.NumberFormat("en-IN", { maximumFractionDigits: 0 }).format(rupees);
  return `${sign}${grouped}.${String(cents).padStart(2, "0")}`;
}

export function splitPaise(p: number): { sign: string; rupees: string; paise: string } {
  const sign = p < 0 ? "−" : "";
  const abs = Math.abs(Math.trunc(p));
  const rupees = Math.floor(abs / 100);
  const cents = abs % 100;
  return {
    sign,
    rupees: new Intl.NumberFormat("en-IN", { maximumFractionDigits: 0 }).format(rupees),
    paise: String(cents).padStart(2, "0"),
  };
}

/** User-typed rupees to a NUMERIC(19,4) string. Rejects blanks and extra precision. */
export function toDecimalString(input: string): string | null {
  const s = input.replace(/,/g, "").replace(/₹/g, "").trim();
  if (!/^\d+(\.\d{1,4})?$/.test(s)) return null;
  if (s.replace(".", "").length > 15) return null;
  const [whole, frac = ""] = s.split(".");
  return `${whole}.${(frac + "0000").slice(0, 4)}`;
}

export function indianFY(date = new Date()): string {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone: "Asia/Kolkata",
    year: "numeric",
    month: "numeric",
  }).formatToParts(date);
  const year = Number(parts.find((p) => p.type === "year")?.value);
  const month = Number(parts.find((p) => p.type === "month")?.value);
  const start = month < 4 ? year - 1 : year;
  return `${String(start).padStart(4, "0")}-${String((start + 1) % 100).padStart(2, "0")}`;
}

export function previousFY(fy: string): string {
  const start = Number(fy.slice(0, 4));
  if (!Number.isFinite(start)) return fy;
  return `${start - 1}-${String(start % 100).padStart(2, "0")}`;
}
