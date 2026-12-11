import assert from "node:assert/strict";
import test from "node:test";
import { formatPaise, indianFY, paise, toDecimalString } from "./money.ts";
import { attention, derivePosition, normalNet } from "./position.ts";
import { specimen } from "./specimen.ts";
import type { AgeingRow, TrialRow } from "./types.ts";

function row(partial: Partial<TrialRow> & Pick<TrialRow, "code" | "account_type" | "normal_balance">): TrialRow {
  return {
    account_id: partial.code,
    name: partial.name ?? partial.code,
    schedule_iii_group: "",
    total_debit: "0",
    total_credit: "0",
    ...partial,
  };
}

test("paise parses ledger strings without binary drift", () => {
  assert.equal(paise("1840000.0000"), 184000000);
  assert.equal(paise("1.0050"), 101);
  assert.equal(paise("-40000.0000"), -4000000);
  assert.equal(formatPaise(175600000), "17,56,000.00");
  assert.equal(formatPaise(-4500000), "−45,000.00");
});

test("decimal input stays at 4 places", () => {
  assert.equal(toDecimalString("12,000.5"), "12000.5000");
  assert.equal(toDecimalString("10.12345"), null);
  assert.equal(toDecimalString(""), null);
});

test("safe to spend keeps clearing and excess input credit out of cash", () => {
  const position = derivePosition([
    row({ code: "1010", account_type: "ASSET", normal_balance: "DEBIT", total_debit: "1000.0000" }),
    row({ code: "1021", account_type: "ASSET", normal_balance: "DEBIT", total_debit: "200.0000" }),
    row({ code: "2110", account_type: "LIABILITY", normal_balance: "CREDIT", total_credit: "80.0000" }),
    row({ code: "1210", account_type: "ASSET", normal_balance: "DEBIT", total_debit: "30.0000" }),
    row({ code: "2210", account_type: "LIABILITY", normal_balance: "CREDIT", total_credit: "20.0000" }),
  ]);
  assert.equal(position.bank, paise("1000"));
  assert.equal(position.clearing, paise("200"));
  assert.equal(position.gstNet, paise("50"));
  assert.equal(position.reserved, paise("70"));
  assert.equal(position.safe, paise("930"));
  assert.equal(position.shortfall, 0);
});

test("input credit above output tax is not treated as spendable", () => {
  const position = derivePosition([
    row({ code: "1010", account_type: "ASSET", normal_balance: "DEBIT", total_debit: "100.0000" }),
    row({ code: "2110", account_type: "LIABILITY", normal_balance: "CREDIT", total_credit: "10.0000" }),
    row({ code: "1210", account_type: "ASSET", normal_balance: "DEBIT", total_debit: "40.0000" }),
  ]);
  assert.equal(position.safe, paise("100"));
  assert.equal(position.itcExcess, paise("30"));
  assert.equal(position.gstNet, 0);
});

test("shortfall wins when tax on the books exceeds the bank", () => {
  const position = derivePosition([
    row({ code: "1010", account_type: "ASSET", normal_balance: "DEBIT", total_debit: "10.0000" }),
    row({ code: "2112", account_type: "LIABILITY", normal_balance: "CREDIT", total_credit: "50.0000" }),
  ]);
  assert.equal(position.safe, 0);
  assert.equal(position.shortfall, paise("40"));
});

test("attention calls out MSME bills past 45 days and a broken chain", () => {
  const ap: AgeingRow[] = [
    {
      party_id: "mehta",
      legal_name: "Mehta Prints",
      party_type: "VENDOR",
      is_msme: true,
      msme_credit_days: 45,
      bucket_0_15: "0",
      bucket_16_30: "0",
      bucket_31_45: "0",
      bucket_46_90: "-45000.0000",
      bucket_90_plus: "0",
      net_balance: "-45000.0000",
    },
  ];
  const items = attention(ap, [], { valid: false, failure_seq: 14 } as never, derivePosition([]));
  assert.equal(items[0]?.tone, "late");
  assert.match(items[0]?.text ?? "", /Mehta Prints/);
  assert.match(items.map((item) => item.text).join(" "), /sequence 14/);
});

test("a quiet balanced year says the chain holds", () => {
  const items = attention([], [], { valid: true } as never, derivePosition([]));
  assert.equal(items.length, 1);
  assert.equal(items[0]?.tone, "ok");
});

test("credit-normal accounts net the other way", () => {
  const net = normalNet(
    row({ code: "2010", account_type: "LIABILITY", normal_balance: "CREDIT", total_credit: "25.0000", total_debit: "5.0000" }),
  );
  assert.equal(net, paise("20"));
});

test("specimen books balance and tell the Kalakriti story", () => {
  const position = derivePosition(specimen.trialBalance);
  assert.equal(position.difference, 0);
  assert.equal(position.safe, paise("1756000"));
  assert.equal(position.reserved, paise("84000"));
  assert.equal(position.clearing, paise("215000"));
  assert.equal(position.receivable, paise("725000"));
  assert.equal(position.payable, paise("165000"));
  const items = attention(specimen.ageingAP, specimen.ageingAR, specimen.audit, position);
  assert.equal(items.length, 1);
  assert.match(items[0]?.text ?? "", /Mehta Prints/);
});

test("indian financial year turns on 1 April in Kolkata", () => {
  assert.equal(indianFY(new Date("2026-12-11T00:00:00+05:30")), "2026-27");
  assert.equal(indianFY(new Date("2026-03-31T22:00:00+05:30")), "2025-26");
  assert.equal(indianFY(new Date("2026-04-01T00:30:00+05:30")), "2026-27");
});
