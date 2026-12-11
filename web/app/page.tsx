"use client";

import { useRouter } from "next/navigation";
import { useEffect } from "react";
import { useSession } from "@/lib/session";

export default function Home() {
  const { ready, session } = useSession();
  const router = useRouter();
  useEffect(() => {
    if (!ready) return;
    router.replace(session ? "/position" : "/sign-in");
  }, [ready, session, router]);
  return <main className="boot">Opening the books…</main>;
}
