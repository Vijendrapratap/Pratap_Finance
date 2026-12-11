"use client";

import { createContext, useContext, useEffect, useMemo, useState } from "react";
import { loadSession, login as apiLogin, persist, registerCompany as apiRegister } from "./api";
import type { Session } from "./types";


type SessionValue = {
  ready: boolean;
  session: Session | null;
  signIn: (input: { email: string; password: string; tenantId: string; totp: string }) => Promise<void>;
  register: (input: {
    email: string;
    fullName: string;
    password: string;
    companyName: string;
    entityType: string;
    stateCode: string;
    gstin?: string;
  }) => Promise<void>;
  openSpecimen: () => void;
  signOut: () => void;
};

const Ctx = createContext<SessionValue | null>(null);

export function SessionProvider({ children }: { children: React.ReactNode }) {
  const [ready, setReady] = useState(false);
  const [session, setSession] = useState<Session | null>(null);

  useEffect(() => {
    setSession(loadSession());
    setReady(true);
  }, []);

  const value = useMemo<SessionValue>(
    () => ({
      ready,
      session,
      async signIn(input) {
        const next = await apiLogin(input);
        setSession(next);
      },
      async register(input) {
        const next = await apiRegister(input);
        setSession(next);
      },
      openSpecimen() {
        const next: Session = {
          accessToken: "",
          refreshToken: "",
          tenantId: "specimen",
          role: "FOUNDER_ADMIN",
          email: "founder@kalakriti.example",
          specimen: true,
        };
        persist(next);
        setSession(next);
      },
      signOut() {
        persist(null);
        setSession(null);
      },
    }),
    [ready, session],
  );

  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useSession() {
  const value = useContext(Ctx);
  if (!value) throw new Error("useSession outside provider");
  return value;
}
