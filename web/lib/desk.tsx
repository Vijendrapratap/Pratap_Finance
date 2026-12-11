"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { defaultMode } from "./access";
import { api, ApiError } from "./api";
import { indianFY } from "./money";
import { useSession } from "./session";
import { specimen } from "./specimen";
import type { Account, AgeingRow, AuditReport, Party, TrialRow } from "./types";

type Mode = "founder" | "ca";

type DeskValue = {
  fy: string;
  setFy: (fy: string) => void;
  mode: Mode;
  setMode: (mode: Mode) => void;
  accounts: Account[];
  parties: Party[];
  trial: TrialRow[];
  ageingAR: AgeingRow[];
  ageingAP: AgeingRow[];
  audit: AuditReport | null;
  loading: boolean;
  error: string | null;
  refresh: () => void;
};

const Ctx = createContext<DeskValue | null>(null);

export function DeskProvider({ children }: { children: React.ReactNode }) {
  const { session, signOut } = useSession();
  const [fy, setFy] = useState(indianFY());
  const [mode, setModeState] = useState<Mode>("founder");
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [parties, setParties] = useState<Party[]>([]);
  const [trial, setTrial] = useState<TrialRow[]>([]);
  const [ageingAR, setAgeingAR] = useState<AgeingRow[]>([]);
  const [ageingAP, setAgeingAP] = useState<AgeingRow[]>([]);
  const [audit, setAudit] = useState<AuditReport | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [tick, setTick] = useState(0);

  useEffect(() => {
    const saved = localStorage.getItem("finos.mode");
    if (saved === "founder" || saved === "ca") setModeState(saved);
    else if (session) setModeState(defaultMode(session.role));
  }, [session]);

  const setMode = useCallback((next: Mode) => {
    setModeState(next);
    localStorage.setItem("finos.mode", next);
  }, []);

  const refresh = useCallback(() => setTick((n) => n + 1), []);

  useEffect(() => {
    if (!session) return;
    let cancelled = false;
    setLoading(true);
    setError(null);

    if (session.specimen) {
      const showYear = fy === "2026-27";
      setAccounts([...specimen.accounts]);
      setParties([...specimen.parties]);
      setTrial(
        showYear
          ? [...specimen.trialBalance]
          : specimen.trialBalance.map((row) => ({ ...row, total_debit: "0.0000", total_credit: "0.0000" })),
      );
      setAgeingAR(showYear ? [...specimen.ageingAR] : []);
      setAgeingAP(showYear ? [...specimen.ageingAP] : []);
      setAudit(showYear ? { ...specimen.audit, financial_year: fy } : { ...specimen.audit, financial_year: fy, total_checked: 0, fy_records_checked: 0, valid: true, head_hash: "" });
      setLoading(false);
      return;
    }

    (async () => {
      try {
        const [nextAccounts, nextParties, nextTrial, nextAR, nextAP] = await Promise.all([
          api.accounts(session),
          api.parties(session),
          api.trial(session, fy),
          api.ageing(session, "AR"),
          api.ageing(session, "AP"),
        ]);
        let nextAudit: AuditReport | null = null;
        try {
          nextAudit = await api.audit(session, fy);
        } catch (err) {
          if (!(err instanceof ApiError) || err.status !== 403) throw err;
        }
        if (cancelled) return;
        setAccounts(nextAccounts);
        setParties(nextParties);
        setTrial(nextTrial);
        setAgeingAR(nextAR);
        setAgeingAP(nextAP);
        setAudit(nextAudit);
      } catch (err) {
        if (cancelled) return;
        if (err instanceof ApiError && err.status === 401) {
          signOut();
          return;
        }
        setError(err instanceof Error ? err.message : "The books could not be loaded.");
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [session, fy, tick, signOut]);

  const value = useMemo<DeskValue>(
    () => ({
      fy,
      setFy,
      mode,
      setMode,
      accounts,
      parties,
      trial,
      ageingAR,
      ageingAP,
      audit,
      loading,
      error,
      refresh,
    }),
    [fy, mode, setMode, accounts, parties, trial, ageingAR, ageingAP, audit, loading, error, refresh],
  );

  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useDesk() {
  const value = useContext(Ctx);
  if (!value) throw new Error("useDesk outside provider");
  return value;
}
