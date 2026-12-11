import assert from "node:assert/strict";
import test from "node:test";
import {
  buildPaymentReminderText,
  calculateGSTPaise,
  checkEInvoiceAndEWay,
  upcomingComplianceDates,
  validateGSTIN,
} from "./indian-tax";

test("validateGSTIN verifies mod-36 check digit and extracts state + PAN + entity type", () => {
  const ok = validateGSTIN("27aabcu9603r1zn");
  assert.equal(ok.valid, true);
  assert.equal(ok.gstin, "27AABCU9603R1ZN");
  assert.equal(ok.stateCode, "27");
  assert.equal(ok.stateName, "Maharashtra");
  assert.equal(ok.pan, "AABCU9603R");
  assert.equal(ok.entityTypeCode, "C");

  const badCheck = validateGSTIN("27AABCU9603R1Z0");
  assert.equal(badCheck.valid, false);
  assert.equal(badCheck.expectedCheckDigit, "N");

  const badLen = validateGSTIN("27AABCU9603");
  assert.equal(badLen.valid, false);
});

test("calculateGSTPaise preserves CGST == SGST in exclusive and inclusive modes", () => {
  const excl = calculateGSTPaise(100000_00, 18, "INTRA_STATE", false);
  assert.equal(excl.taxablePaise, 100000_00);
  assert.equal(excl.cgstPaise, 9000_00);
  assert.equal(excl.sgstPaise, 9000_00);
  assert.equal(excl.totalPaise, 118000_00);

  const incl = calculateGSTPaise(118000_00, 18, "INTRA_STATE", true);
  assert.equal(incl.totalPaise, 118000_00);
  assert.equal(incl.cgstPaise, incl.sgstPaise);
  assert.equal(incl.taxablePaise + incl.cgstPaise + incl.sgstPaise, incl.totalPaise);

  const lut = calculateGSTPaise(500000_00, 18, "EXPORT_LUT", false);
  assert.equal(lut.totalTaxPaise, 0);
  assert.equal(lut.totalPaise, 500000_00);
});

test("upcomingComplianceDates adjusts QRMP due date for Group X state 29 (22nd) vs Group Y state 07 (24th)", () => {
  const may5 = new Date("2026-05-05T06:00:00Z");
  const monthly = upcomingComplianceDates({ stateCode: "29", qrmp: false, today: may5 });
  assert.ok(monthly.some((d) => d.filing.includes("TDS") && d.dueDateISO === "2026-05-07"));
  assert.ok(monthly.some((d) => d.filing.includes("GSTR-1") && d.dueDateISO === "2026-05-11"));
  assert.ok(monthly.some((d) => d.filing.includes("GSTR-3B") && d.dueDateISO === "2026-05-20"));

  const july5 = new Date("2026-07-05T06:00:00Z");
  const qrmpKA = upcomingComplianceDates({ stateCode: "29", qrmp: true, today: july5 });
  const qrmpDL = upcomingComplianceDates({ stateCode: "07", qrmp: true, today: july5 });
  assert.ok(qrmpKA.some((d) => d.dueDateISO === "2026-07-22"));
  assert.ok(qrmpDL.some((d) => d.dueDateISO === "2026-07-24"));
});

test("checkEInvoiceAndEWay and buildPaymentReminderText produce accurate compliance & reminder strings", () => {
  const ei = checkEInvoiceAndEWay({
    annualTurnoverCrores: 12,
    transactionType: "B2B",
    supplyNature: "SERVICES",
    invoiceValueINR: 250000,
  });
  assert.equal(ei.eInvoiceMandatory, true);
  assert.equal(ei.irp30DayRule, true);
  assert.equal(ei.eWayBillRequired, false);

  const rem = buildPaymentReminderText({
    companyName: "Kalakriti Studio Pvt Ltd",
    invoiceNumber: "INV/26-27/001",
    partyName: "Zepto Cloud",
    amountDuePaise: 141600_00,
    daysOverdue: 11,
    upiId: "kalakriti@icici",
    shareUrl: "http://localhost:3001/i/tok_1",
  });
  assert.match(rem.message, /INV\/26-27\/001/);
  assert.match(rem.message, /kalakriti@icici/);
  assert.match(rem.message, /overdue by 11 days/);
});
