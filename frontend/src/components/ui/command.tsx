"use client";

import * as React from "react";
import { Command as Cmdk } from "cmdk";
import { Search } from "lucide-react";
import { cn } from "@/lib/utils";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";

export const Command = React.forwardRef<
  React.ComponentRef<typeof Cmdk>,
  React.ComponentPropsWithoutRef<typeof Cmdk>
>(({ className, ...props }, ref) => (
  <Cmdk
    ref={ref}
    className={cn(
      "flex h-full w-full flex-col overflow-hidden bg-[var(--paper-raised)] text-[var(--ink)]",
      className,
    )}
    {...props}
  />
));
Command.displayName = "Command";

export function CommandDialog({
  open,
  onOpenChange,
  title = "Command menu",
  children,
  commandProps,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title?: string;
  children: React.ReactNode;
  commandProps?: React.ComponentPropsWithoutRef<typeof Cmdk>;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent hideClose className="max-w-xl p-0">
        <DialogTitle className="sr-only">{title}</DialogTitle>
        <Command {...commandProps}>{children}</Command>
      </DialogContent>
    </Dialog>
  );
}

export const CommandInput = React.forwardRef<
  React.ComponentRef<typeof Cmdk.Input>,
  React.ComponentPropsWithoutRef<typeof Cmdk.Input>
>(({ className, ...props }, ref) => (
  <div className="flex items-center gap-2 border-b border-[var(--line)] px-3">
    <Search className="h-4 w-4 shrink-0 text-[var(--muted-foreground)]" />
    <Cmdk.Input
      ref={ref}
      className={cn(
        "h-11 w-full bg-transparent text-sm text-[var(--ink)] outline-none placeholder:text-[var(--muted-foreground)]",
        className,
      )}
      {...props}
    />
  </div>
));
CommandInput.displayName = "CommandInput";

export const CommandList = React.forwardRef<
  React.ComponentRef<typeof Cmdk.List>,
  React.ComponentPropsWithoutRef<typeof Cmdk.List>
>(({ className, ...props }, ref) => (
  <Cmdk.List
    ref={ref}
    className={cn("max-h-[52dvh] overflow-y-auto overflow-x-hidden p-1.5", className)}
    {...props}
  />
));
CommandList.displayName = "CommandList";

export const CommandEmpty = React.forwardRef<
  React.ComponentRef<typeof Cmdk.Empty>,
  React.ComponentPropsWithoutRef<typeof Cmdk.Empty>
>((props, ref) => (
  <Cmdk.Empty
    ref={ref}
    className="px-3 py-6 text-center text-xs text-[var(--muted-foreground)]"
    {...props}
  />
));
CommandEmpty.displayName = "CommandEmpty";

export const CommandGroup = React.forwardRef<
  React.ComponentRef<typeof Cmdk.Group>,
  React.ComponentPropsWithoutRef<typeof Cmdk.Group>
>(({ className, ...props }, ref) => (
  <Cmdk.Group
    ref={ref}
    className={cn(
      "overflow-hidden p-1 [&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1 [&_[cmdk-group-heading]]:text-[10px] [&_[cmdk-group-heading]]:font-medium [&_[cmdk-group-heading]]:uppercase [&_[cmdk-group-heading]]:tracking-wider [&_[cmdk-group-heading]]:text-[var(--muted-foreground)]",
      className,
    )}
    {...props}
  />
));
CommandGroup.displayName = "CommandGroup";

export const CommandItem = React.forwardRef<
  React.ComponentRef<typeof Cmdk.Item>,
  React.ComponentPropsWithoutRef<typeof Cmdk.Item>
>(({ className, ...props }, ref) => (
  <Cmdk.Item
    ref={ref}
    className={cn(
      "relative flex cursor-pointer select-none items-center gap-2 rounded-sm px-2.5 py-2 text-xs outline-none data-[selected=true]:bg-[var(--hover-bg)] data-[selected=true]:text-[var(--ink)] data-[disabled=true]:pointer-events-none data-[disabled=true]:opacity-45",
      className,
    )}
    {...props}
  />
));
CommandItem.displayName = "CommandItem";
