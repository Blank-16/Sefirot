"use client";

import * as React from "react";
import { Plus, RotateCcw, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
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
import { DEFAULT_MATH_MACROS } from "@/lib/math";
import type { MacroDefinition } from "@/lib/types";

export interface MacroManagerDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  customMacros: Record<string, MacroDefinition>;
  onSave: (overrides: Record<string, MacroDefinition>) => Promise<void> | void;
}

interface MacroRow {
  key: string;
  name: string;
  definition: string;
  args: number;
  isDefault: boolean;
}

const MACRO_NAME_REGEX = /^[A-Za-z]+$/;

function unpackMacro(value: MacroDefinition): { definition: string; args: number } {
  if (Array.isArray(value)) {
    return { definition: value[0] ?? "", args: Number(value[1]) || 0 };
  }
  return { definition: value, args: 0 };
}

function packMacro(definition: string, args: number): MacroDefinition {
  return args > 0 ? [definition, args] : definition;
}

function macroEqual(a: MacroDefinition, b: MacroDefinition): boolean {
  const ua = unpackMacro(a);
  const ub = unpackMacro(b);
  return ua.definition === ub.definition && ua.args === ub.args;
}

function buildInitialRows(customMacros: Record<string, MacroDefinition>): MacroRow[] {
  const rows: MacroRow[] = [];
  const seen = new Set<string>();
  let idx = 0;

  for (const [name, defaultValue] of Object.entries(DEFAULT_MATH_MACROS)) {
    seen.add(name);
    const active = Object.prototype.hasOwnProperty.call(customMacros, name)
      ? customMacros[name]
      : defaultValue;
    const { definition, args } = unpackMacro(active);
    rows.push({
      key: `d-${idx++}-${name}`,
      name,
      definition,
      args,
      isDefault: true,
    });
  }

  for (const [name, value] of Object.entries(customMacros)) {
    if (seen.has(name)) continue;
    const { definition, args } = unpackMacro(value);
    rows.push({
      key: `c-${idx++}-${name}`,
      name,
      definition,
      args,
      isDefault: false,
    });
  }

  return rows;
}

export function MacroManagerDialog({
  open,
  onOpenChange,
  customMacros,
  onSave,
}: MacroManagerDialogProps) {
  const [rows, setRows] = React.useState<MacroRow[]>([]);
  const [error, setError] = React.useState<string>("");
  const [saving, setSaving] = React.useState(false);
  const nextIdRef = React.useRef(1);

  React.useEffect(() => {
    if (open) {
      setRows(buildInitialRows(customMacros));
      setError("");
      setSaving(false);
    }
  }, [open, customMacros]);

  const updateRow = (key: string, patch: Partial<MacroRow>) => {
    setRows((prev) => prev.map((row) => (row.key === key ? { ...row, ...patch } : row)));
    setError("");
  };

  const handleAddRow = () => {
    const id = nextIdRef.current++;
    setRows((prev) => [
      ...prev,
      {
        key: `n-${id}`,
        name: "",
        definition: "",
        args: 0,
        isDefault: false,
      },
    ]);
  };

  const handleResetDefault = (row: MacroRow) => {
    const def = DEFAULT_MATH_MACROS[row.name];
    if (!def) return;
    const unpacked = unpackMacro(def);
    updateRow(row.key, { definition: unpacked.definition, args: unpacked.args });
  };

  const handleDeleteRow = (key: string) => {
    setRows((prev) => prev.filter((row) => row.key !== key));
    setError("");
  };

  const handleSave = async () => {
    if (saving) return;
    const overrides: Record<string, MacroDefinition> = {};
    const namesSeen = new Set<string>();

    for (const row of rows) {
      const name = row.name.trim().replace(/^\\+/, "");
      const definition = row.definition.trim();
      const args = Number.isFinite(row.args) ? Math.trunc(row.args) : NaN;

      if (!name && !definition) {
        continue;
      }
      if (!MACRO_NAME_REGEX.test(name) || name.length < 1 || name.length > 32) {
        setError(`Invalid macro name "${row.name}". Use 1 to 32 ASCII letters only.`);
        return;
      }
      if (namesSeen.has(name)) {
        setError(`Duplicate macro name "${name}".`);
        return;
      }
      namesSeen.add(name);
      if (!definition || definition.length > 300) {
        setError(`Macro "\\${name}" definition must be 1 to 300 characters.`);
        return;
      }
      if (!Number.isInteger(args) || args < 0 || args > 9) {
        setError(`Macro "\\${name}" arguments must be between 0 and 9.`);
        return;
      }

      const packed = packMacro(definition, args);
      const defaultVal = DEFAULT_MATH_MACROS[name];
      if (!defaultVal || !macroEqual(packed, defaultVal)) {
        overrides[name] = packed;
      }
    }

    if (Object.keys(overrides).length > 50) {
      setError("A maximum of 50 custom macro overrides is allowed.");
      return;
    }

    setSaving(true);
    try {
      await onSave(overrides);
      toast.success(
        Object.keys(overrides).length === 0
          ? "Using default LaTeX macros."
          : `Saved ${Object.keys(overrides).length} custom macro override(s).`,
      );
      onOpenChange(false);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to save macros.";
      setError(msg);
      toast.error(msg);
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={(next) => !saving && onOpenChange(next)}>
      <DialogContent className="max-w-3xl">
        <DialogHeader>
          <DialogTitle>LaTeX Macro Manager</DialogTitle>
          <DialogDescription>
            Customize MathJax macros for research preview. Only overrides and custom entries are
            stored in settings; unchanged defaults stay clean.
          </DialogDescription>
        </DialogHeader>

        <div className="flex flex-col gap-2 overflow-hidden px-4 py-3">
          <div className="flex items-center justify-between gap-2">
            <span className="text-[11px] text-[var(--muted-foreground)]">
              Arguments range from 0 to 9 (use #1, #2, etc. in definitions).
            </span>
            <Button variant="outline" size="sm" onClick={handleAddRow} disabled={saving}>
              <Plus className="h-3.5 w-3.5" />
              Add macro
            </Button>
          </div>

          <div className="max-h-[48dvh] overflow-auto rounded-sm border border-[var(--line)]">
            <table className="w-full border-collapse text-left text-xs">
              <thead className="sticky top-0 z-10 border-b border-[var(--line)] bg-[var(--paper)] text-[11px] text-[var(--muted-foreground)]">
                <tr>
                  <th className="w-36 px-2.5 py-2 font-medium">Name</th>
                  <th className="px-2.5 py-2 font-medium">Definition</th>
                  <th className="w-20 px-2.5 py-2 font-medium">Args</th>
                  <th className="w-24 px-2.5 py-2 font-medium">Status</th>
                  <th className="w-20 px-2.5 py-2 text-right font-medium">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[var(--line)]">
                {rows.map((row) => {
                  const defaultVal = row.isDefault ? DEFAULT_MATH_MACROS[row.name] : undefined;
                  const isOverridden =
                    defaultVal !== undefined &&
                    !macroEqual(packMacro(row.definition.trim(), row.args), defaultVal);
                  return (
                    <tr key={row.key} className="bg-[var(--paper-raised)]">
                      <td className="px-2 py-1.5">
                        <div className="flex items-center gap-1">
                          <span className="font-mono text-[var(--muted-foreground)]">\</span>
                          <Input
                            value={row.name}
                            disabled={row.isDefault || saving}
                            onChange={(event) => updateRow(row.key, { name: event.target.value })}
                            placeholder="macro"
                            aria-label="Macro name"
                            className="h-7 font-mono text-[11px]"
                          />
                        </div>
                      </td>
                      <td className="px-2 py-1.5">
                        <Input
                          value={row.definition}
                          disabled={saving}
                          onChange={(event) =>
                            updateRow(row.key, { definition: event.target.value })
                          }
                          placeholder="\mathbb{C}"
                          aria-label={`Definition for ${row.name || "macro"}`}
                          className="h-7 font-mono text-[11px]"
                        />
                      </td>
                      <td className="px-2 py-1.5">
                        <Input
                          type="number"
                          min={0}
                          max={9}
                          step={1}
                          value={String(row.args)}
                          disabled={saving}
                          onChange={(event) => {
                            const next = Number(event.target.value);
                            updateRow(row.key, {
                              args: Number.isNaN(next) ? 0 : Math.min(9, Math.max(0, next)),
                            });
                          }}
                          aria-label={`Arguments for ${row.name || "macro"}`}
                          className="h-7 text-center font-mono text-[11px] tabular-nums"
                        />
                      </td>
                      <td className="px-2 py-1.5">
                        {row.isDefault ? (
                          <Badge variant={isOverridden ? "brass" : "secondary"}>
                            {isOverridden ? "override" : "default"}
                          </Badge>
                        ) : (
                          <Badge variant="moss">custom</Badge>
                        )}
                      </td>
                      <td className="px-2 py-1.5 text-right">
                        {row.isDefault ? (
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            disabled={!isOverridden || saving}
                            onClick={() => handleResetDefault(row)}
                            aria-label={`Reset ${row.name} to default`}
                            title="Reset to default"
                            className="h-7 w-7"
                          >
                            <RotateCcw className="h-3.5 w-3.5" />
                          </Button>
                        ) : (
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            disabled={saving}
                            onClick={() => handleDeleteRow(row.key)}
                            aria-label={`Delete ${row.name || "macro"}`}
                            title="Delete macro"
                            className="h-7 w-7 text-[var(--destructive)] hover:text-[var(--destructive)]"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </Button>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>

          {error && (
            <p role="alert" className="text-[11px] text-[var(--destructive)]">
              {error}
            </p>
          )}
        </div>

        <DialogFooter>
          <Button variant="outline" size="sm" disabled={saving} onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button size="sm" disabled={saving} onClick={handleSave}>
            {saving ? "Saving..." : "Save overrides"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
