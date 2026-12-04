"use client";

import * as React from "react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

export interface PromptDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description?: React.ReactNode;
  label?: string;
  placeholder?: string;
  defaultValue?: string;
  value?: string;
  onValueChange?: (value: string) => void;
  confirmLabel?: string;
  cancelLabel?: string;
  variant?: "default" | "destructive";
  required?: boolean;
  validate?: (value: string) => string | null;
  busy?: boolean;
  onSubmit: (value: string) => void | Promise<void>;
  onCancel?: () => void;
}

export function PromptDialog({
  open,
  onOpenChange,
  title,
  description,
  label,
  placeholder,
  defaultValue = "",
  value,
  onValueChange,
  confirmLabel = "Save",
  cancelLabel = "Cancel",
  variant = "default",
  required = true,
  validate,
  busy = false,
  onSubmit,
  onCancel,
}: PromptDialogProps) {
  const inputId = React.useId();
  const inputRef = React.useRef<HTMLInputElement | null>(null);
  const [internalValue, setInternalValue] = React.useState(defaultValue);
  const [error, setError] = React.useState<string | null>(null);

  const isControlled = value !== undefined;
  const currentValue = isControlled ? value : internalValue;

  React.useEffect(() => {
    if (open) {
      if (!isControlled) {
        setInternalValue(defaultValue);
      }
      setError(null);
    }
  }, [open, defaultValue, isControlled]);

  const setCurrentValue = React.useCallback(
    (next: string) => {
      if (!isControlled) {
        setInternalValue(next);
      }
      onValueChange?.(next);
      if (error) {
        setError(null);
      }
    },
    [isControlled, onValueChange, error],
  );

  const handleOpenChange = React.useCallback(
    (nextOpen: boolean) => {
      if (!nextOpen && busy) return;
      if (!nextOpen) {
        onCancel?.();
      }
      onOpenChange(nextOpen);
    },
    [busy, onCancel, onOpenChange],
  );

  const handleOpenAutoFocus = React.useCallback((event: Event) => {
    event.preventDefault();
    const input = inputRef.current;
    if (input) {
      input.focus();
      input.select();
    }
  }, []);

  const handleCancelClick = React.useCallback(() => {
    if (busy) return;
    onCancel?.();
    onOpenChange(false);
  }, [busy, onCancel, onOpenChange]);

  const handleFormSubmit = React.useCallback(
    (event: React.FormEvent) => {
      event.preventDefault();
      if (busy) return;

      const trimmed = currentValue.trim();
      if (required && !trimmed) {
        setError("Please enter a value.");
        inputRef.current?.focus();
        return;
      }

      if (validate) {
        const validationMessage = validate(currentValue);
        if (validationMessage) {
          setError(validationMessage);
          inputRef.current?.focus();
          return;
        }
      }

      void onSubmit(currentValue);
    },
    [busy, currentValue, required, validate, onSubmit],
  );

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent
        onOpenAutoFocus={handleOpenAutoFocus}
        onEscapeKeyDown={(event) => {
          if (busy) event.preventDefault();
        }}
        onPointerDownOutside={(event) => {
          if (busy) event.preventDefault();
        }}
        className="max-w-md"
      >
        <form onSubmit={handleFormSubmit}>
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            {description && <DialogDescription>{description}</DialogDescription>}
          </DialogHeader>

          <div className="flex flex-col gap-2 px-4 py-4">
            {label && <Label htmlFor={inputId}>{label}</Label>}
            <Input
              ref={inputRef}
              id={inputId}
              value={currentValue}
              onChange={(event) => setCurrentValue(event.target.value)}
              placeholder={placeholder}
              disabled={busy}
              aria-invalid={Boolean(error)}
              aria-describedby={error ? `${inputId}-error` : undefined}
            />
            {error && (
              <p
                id={`${inputId}-error`}
                role="alert"
                className="text-[11px] text-[var(--destructive)]"
              >
                {error}
              </p>
            )}
          </div>

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={busy}
              onClick={handleCancelClick}
            >
              {cancelLabel}
            </Button>
            <Button
              type="submit"
              variant={variant === "destructive" ? "destructive" : "default"}
              disabled={busy}
            >
              {busy ? "Working..." : confirmLabel}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export interface PromptOptions {
  title: string;
  description?: React.ReactNode;
  label?: string;
  placeholder?: string;
  defaultValue?: string;
  confirmLabel?: string;
  cancelLabel?: string;
  variant?: "default" | "destructive";
  required?: boolean;
  validate?: (value: string) => string | null;
}

export function usePromptDialog() {
  const [options, setOptions] = React.useState<PromptOptions | null>(null);
  const resolverRef = React.useRef<((value: string | null) => void) | null>(null);

  const settle = React.useCallback((result: string | null) => {
    const resolve = resolverRef.current;
    resolverRef.current = null;
    setOptions(null);
    resolve?.(result);
  }, []);

  const prompt = React.useCallback(
    (nextOptions: PromptOptions): Promise<string | null> => {
      if (resolverRef.current) {
        resolverRef.current(null);
      }
      return new Promise<string | null>((resolve) => {
        resolverRef.current = resolve;
        setOptions(nextOptions);
      });
    },
    [],
  );

  React.useEffect(() => {
    return () => {
      if (resolverRef.current) {
        resolverRef.current(null);
        resolverRef.current = null;
      }
    };
  }, []);

  const dialogProps: PromptDialogProps = {
    open: options !== null,
    onOpenChange: (nextOpen) => {
      if (!nextOpen) settle(null);
    },
    title: options?.title ?? "",
    description: options?.description,
    label: options?.label,
    placeholder: options?.placeholder,
    defaultValue: options?.defaultValue,
    confirmLabel: options?.confirmLabel,
    cancelLabel: options?.cancelLabel,
    variant: options?.variant,
    required: options?.required,
    validate: options?.validate,
    onSubmit: (submittedValue) => settle(submittedValue),
    onCancel: () => settle(null),
  };

  return { prompt, dialogProps };
}
