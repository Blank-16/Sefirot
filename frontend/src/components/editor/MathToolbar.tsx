"use client";

import * as React from "react";
import { Braces, Search, Sigma } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { MATH_SYMBOLS } from "@/lib/math";
import { cn } from "@/lib/utils";

export interface MathToolbarProps {
  onInsert: (snippet: string, cursorOffset?: number) => void;
  onOpenMacros?: () => void;
  disabled?: boolean;
  className?: string;
}

interface QuickSnippet {
  label: string;
  title: string;
  snippet: string;
  cursorOffset?: number;
}

const QUICK_SNIPPETS: QuickSnippet[] = [
  { label: "$x$", title: "Inline math", snippet: "$$", cursorOffset: 1 },
  { label: "$$", title: "Display math", snippet: "$$\n\n$$", cursorOffset: 3 },
  {
    label: "eq",
    title: "Equation block",
    snippet: "\\begin{equation}\n  \n  \\label{eq:}\n\\end{equation}",
    cursorOffset: 19,
  },
  {
    label: "align",
    title: "Aligned block",
    snippet: "\\begin{aligned}\n  a &= b \\\\\n  c &= d\n\\end{aligned}",
    cursorOffset: 18,
  },
  { label: "frac", title: "Fraction", snippet: "\\frac{}{}", cursorOffset: 6 },
  { label: "sum", title: "Summation", snippet: "\\sum_{i=1}^{n}", cursorOffset: 14 },
  { label: "int", title: "Integral", snippet: "\\int_{a}^{b}", cursorOffset: 12 },
  {
    label: "mat",
    title: "Matrix",
    snippet: "\\begin{pmatrix}\n  a & b \\\\\n  c & d\n\\end{pmatrix}",
    cursorOffset: 18,
  },
  { label: "ce", title: "Chemical formula (mhchem)", snippet: "\\ce{}", cursorOffset: 4 },
  { label: "cite", title: "Citation", snippet: "\\cite{}", cursorOffset: 6 },
  { label: "eqref", title: "Equation reference", snippet: "\\eqref{eq:}", cursorOffset: 10 },
];

export function MathToolbar({
  onInsert,
  onOpenMacros,
  disabled = false,
  className,
}: MathToolbarProps) {
  const [paletteOpen, setPaletteOpen] = React.useState(false);
  const [query, setQuery] = React.useState("");
  const containerRef = React.useRef<HTMLDivElement | null>(null);
  const searchRef = React.useRef<HTMLInputElement | null>(null);

  const filteredSymbols = React.useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return MATH_SYMBOLS;
    return MATH_SYMBOLS.filter(
      (entry) =>
        entry.symbol.toLowerCase().includes(q) ||
        entry.label.toLowerCase().includes(q) ||
        entry.glyph.toLowerCase().includes(q),
    );
  }, [query]);

  React.useEffect(() => {
    if (!paletteOpen) return;
    searchRef.current?.focus();
    const onPointerDown = (event: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(event.target as Node)) {
        setPaletteOpen(false);
      }
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setPaletteOpen(false);
      }
    };
    document.addEventListener("mousedown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("mousedown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [paletteOpen]);

  return (
    <div
      className={cn(
        "relative flex flex-wrap items-center gap-1 border-b border-[var(--line)] bg-[var(--paper)] px-2.5 py-1 text-[11px]",
        className,
      )}
    >
      <span className="mr-1 inline-flex items-center gap-1 font-medium text-[var(--muted-foreground)]">
        <Sigma className="h-3 w-3 text-[var(--brass)]" />
        Math
      </span>

      {QUICK_SNIPPETS.map((item) => (
        <Button
          key={item.label}
          variant="ghost"
          size="sm"
          disabled={disabled}
          title={item.title}
          onClick={() => onInsert(item.snippet, item.cursorOffset)}
          className="h-6 rounded-sm px-1.5 font-mono text-[11px]"
        >
          {item.label}
        </Button>
      ))}

      <div ref={containerRef} className="relative ml-auto flex items-center gap-1">
        <Button
          variant={paletteOpen ? "secondary" : "outline"}
          size="sm"
          disabled={disabled}
          aria-expanded={paletteOpen}
          aria-haspopup="dialog"
          onClick={() => setPaletteOpen((prev) => !prev)}
          className="h-6 gap-1 px-2 text-[11px]"
        >
          <Search className="h-3 w-3" />
          Symbols
        </Button>

        {onOpenMacros && (
          <Button
            variant="ghost"
            size="sm"
            onClick={onOpenMacros}
            className="h-6 gap-1 px-2 text-[11px]"
            title="Edit LaTeX macros"
          >
            <Braces className="h-3 w-3" />
            Macros
          </Button>
        )}

        {paletteOpen && (
          <div
            role="dialog"
            aria-label="Math symbol palette"
            className="absolute right-0 top-8 z-40 w-72 rounded-md border border-[var(--line-strong)] bg-[var(--paper-raised)] p-2 shadow-xl"
          >
            <Input
              ref={searchRef}
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              placeholder="Search symbols (alpha, nabla, tensor)..."
              className="mb-2 h-7 text-[11px]"
            />
            {filteredSymbols.length === 0 ? (
              <p className="py-4 text-center text-[11px] text-[var(--muted-foreground)]">
                No matching symbols.
              </p>
            ) : (
              <div className="grid max-h-56 grid-cols-4 gap-1 overflow-y-auto">
                {filteredSymbols.map((entry) => (
                  <button
                    key={entry.symbol}
                    type="button"
                    title={`${entry.label} (${entry.symbol})`}
                    onClick={() => {
                      onInsert(entry.symbol);
                      setPaletteOpen(false);
                      setQuery("");
                    }}
                    className="flex flex-col items-center justify-center rounded-sm border border-[var(--line)] bg-[var(--paper)] px-1 py-1.5 text-[var(--ink)] transition-colors hover:border-[var(--brass)] hover:bg-[var(--hover-bg)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]"
                  >
                    <span className="font-serif text-base leading-none">{entry.glyph}</span>
                    <span className="mt-1 max-w-full truncate font-mono text-[9px] text-[var(--muted-foreground)]">
                      {entry.symbol}
                    </span>
                  </button>
                ))}
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
