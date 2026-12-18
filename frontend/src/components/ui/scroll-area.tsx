"use client";

import * as React from "react";
import * as ScrollPrimitive from "@radix-ui/react-scroll-area";
import { cn } from "@/lib/utils";

export const ScrollArea = React.forwardRef<
  React.ComponentRef<typeof ScrollPrimitive.Root>,
  React.ComponentPropsWithoutRef<typeof ScrollPrimitive.Root>
>(({ className, children, ...props }, ref) => (
  <ScrollPrimitive.Root
    ref={ref}
    className={cn("relative overflow-hidden", className)}
    {...props}
  >
    <ScrollPrimitive.Viewport className="h-full w-full rounded-[inherit] [&>div]:!block [&>div]:!min-w-0">
      {children}
    </ScrollPrimitive.Viewport>
    <ScrollPrimitive.Scrollbar
      orientation="vertical"
      className="flex w-2 touch-none select-none p-[1px] transition-colors"
    >
      <ScrollPrimitive.Thumb className="relative flex-1 rounded-full bg-[var(--line-strong)]" />
    </ScrollPrimitive.Scrollbar>
    <ScrollPrimitive.Corner />
  </ScrollPrimitive.Root>
));
ScrollArea.displayName = "ScrollArea";
