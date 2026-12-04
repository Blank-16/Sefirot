"use client";

import { Toaster as SonnerToaster } from "sonner";

export function Toaster() {
  return (
    <SonnerToaster
      position="bottom-right"
      richColors
      closeButton
      toastOptions={{
        classNames: {
          toast:
            "border border-[var(--line-strong)] bg-[var(--paper-raised)] text-[var(--ink)] shadow-xl text-xs",
          description: "text-[var(--muted-foreground)] text-[11px]",
        },
      }}
    />
  );
}
