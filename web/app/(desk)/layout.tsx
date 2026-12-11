"use client";

import { useRouter } from "next/navigation";
import { useEffect } from "react";
import { Shell } from "@/components/shell";
import { DeskProvider } from "@/lib/desk";
import { useSession } from "@/lib/session";

export default function DeskLayout({ children }: { children: React.ReactNode }) {
  const { ready, session } = useSession();
  const router = useRouter();

  useEffect(() => {
    if (ready && !session) router.replace("/sign-in");
  }, [ready, session, router]);

  if (!ready || !session) return <main className="boot">Opening the books…</main>;

  return (
    <DeskProvider>
      <Shell>{children}</Shell>
    </DeskProvider>
  );
}
