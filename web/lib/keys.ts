"use client";

import { useEffect, useState } from "react";

export function useListKeys(count: number, onOpen: (index: number) => void) {
  const [cursor, setCursor] = useState(-1);

  useEffect(() => {
    setCursor(-1);
  }, [count]);

  useEffect(() => {
    function onKey(event: KeyboardEvent) {
      const target = event.target as HTMLElement | null;
      if (target?.closest("input, textarea, select, dialog")) return;
      if (count < 1) return;
      if (event.key === "j" || event.key === "ArrowDown") {
        event.preventDefault();
        setCursor((current) => Math.min(count - 1, current < 0 ? 0 : current + 1));
      } else if (event.key === "k" || event.key === "ArrowUp") {
        event.preventDefault();
        setCursor((current) => (current < 0 ? 0 : Math.max(0, current - 1)));
      } else if (event.key === "Enter" && cursor >= 0) {
        event.preventDefault();
        onOpen(cursor);
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [count, cursor, onOpen]);

  return cursor;
}
