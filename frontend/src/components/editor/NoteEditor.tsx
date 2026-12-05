"use client";

import * as React from "react";
import { SpellCheck } from "lucide-react";
import { formatSource } from "@/lib/formatter";
import type { ResearchPaper, TagCount, TreeNode } from "@/lib/types";
import { cn, withoutExt } from "@/lib/utils";

export interface NoteEditorHandle {
  focus: () => void;
  insertText: (snippet: string, cursorOffset?: number) => void;
  replaceAllUndoable: (nextText: string) => void;
  formatDocument: () => Promise<void>;
  setScrollRatio: (ratio: number) => void;
}

export interface NoteEditorProps {
  value: string;
  onChange: (value: string) => void;
  isMarkdown: boolean;
  wrap: boolean;
  spellCheck?: boolean;
  onSpellCheckChange?: (enabled: boolean) => void;
  tree?: TreeNode | null;
  tags?: TagCount[];
  researchPapers?: ResearchPaper[];
  onScrollRatio?: (ratio: number) => void;
  onSave?: () => void;
  readOnly?: boolean;
  placeholder?: string;
  className?: string;
}

type AutocompleteKind = "wikilink" | "tag" | "cite";

interface AutocompleteItem {
  id: string;
  label: string;
  meta?: string;
  insertValue: string;
}

interface ActiveTrigger {
  kind: AutocompleteKind;
  start: number;
  end: number;
  query: string;
}

interface FlatNote {
  path: string;
  title: string;
  barePath: string;
}

function flattenNotes(node?: TreeNode | null, acc: FlatNote[] = []): FlatNote[] {
  if (!node) return acc;
  if (node.type === "note") {
    acc.push({
      path: node.path,
      title: node.title || withoutExt(node.name),
      barePath: withoutExt(node.path),
    });
    return acc;
  }
  for (const child of node.children ?? []) {
    flattenNotes(child, acc);
  }
  return acc;
}

function detectTrigger(text: string, cursor: number): ActiveTrigger | null {
  const before = text.slice(0, cursor);

  const citeMatch = before.match(/\\cite\{([^}\n]*)$/);
  if (citeMatch) {
    const raw = citeMatch[1] ?? "";
    return {
      kind: "cite",
      start: cursor - citeMatch[0].length,
      end: cursor,
      query: raw.trim().toLowerCase(),
    };
  }

  const wikiMatch = before.match(/\[\[([^\]\n|]*)$/);
  if (wikiMatch) {
    const raw = wikiMatch[1] ?? "";
    return {
      kind: "wikilink",
      start: cursor - wikiMatch[0].length,
      end: cursor,
      query: raw.trim().toLowerCase(),
    };
  }
  const wikiAliasMatch = before.match(/\[\[([^\]\n|]+)\|([^\]\n]*)$/);
  if (wikiAliasMatch) {
    const rawTarget = wikiAliasMatch[1] ?? "";
    return {
      kind: "wikilink",
      start: cursor - wikiAliasMatch[0].length,
      end: cursor,
      query: rawTarget.trim().toLowerCase(),
    };
  }

  const tagMatch = before.match(/(?:^|\s)(#[A-Za-z0-9_/-]*)$/);
  if (tagMatch) {
    const token = tagMatch[1] ?? "";
    return {
      kind: "tag",
      start: cursor - token.length,
      end: cursor,
      query: token.slice(1).toLowerCase(),
    };
  }

  return null;
}

function measureCaretPosition(textarea: HTMLTextAreaElement, position: number): { top: number; left: number } {
  const style = window.getComputedStyle(textarea);
  const mirror = document.createElement("div");
  const props = [
    "fontFamily",
    "fontSize",
    "fontWeight",
    "fontStyle",
    "letterSpacing",
    "lineHeight",
    "textTransform",
    "paddingTop",
    "paddingRight",
    "paddingBottom",
    "paddingLeft",
    "borderTopWidth",
    "borderRightWidth",
    "borderBottomWidth",
    "borderLeftWidth",
    "boxSizing",
    "tabSize",
  ] as const;

  mirror.style.position = "fixed";
  mirror.style.top = "-9999px";
  mirror.style.left = "-9999px";
  mirror.style.visibility = "hidden";
  mirror.style.whiteSpace = style.whiteSpace;
  mirror.style.wordWrap = style.wordWrap;
  mirror.style.overflowWrap = style.overflowWrap;
  mirror.style.width = `${textarea.clientWidth}px`;
  for (const prop of props) {
    mirror.style[prop] = style[prop];
  }

  mirror.textContent = textarea.value.slice(0, position);
  const marker = document.createElement("span");
  marker.textContent = textarea.value.slice(position, position + 1) || ".";
  mirror.appendChild(marker);
  document.body.appendChild(mirror);

  const lineHeight = parseFloat(style.lineHeight) || parseFloat(style.fontSize) * 1.6 || 20;
  const rawTop = marker.offsetTop - textarea.scrollTop + lineHeight + 4;
  const rawLeft = marker.offsetLeft - textarea.scrollLeft;
  mirror.remove();

  const maxTop = Math.max(8, textarea.clientHeight - 210);
  const maxLeft = Math.max(8, textarea.clientWidth - 290);
  return {
    top: Math.max(8, Math.min(rawTop, maxTop)),
    left: Math.max(8, Math.min(rawLeft, maxLeft)),
  };
}

function applyUndoableReplacement(
  textarea: HTMLTextAreaElement,
  start: number,
  end: number,
  replacement: string,
  onChange: (next: string) => void,
  nextCursorStart?: number,
  nextCursorEnd?: number,
) {
  textarea.focus();
  textarea.setSelectionRange(start, end);
  const ok =
    typeof document.execCommand === "function" &&
    document.execCommand("insertText", false, replacement);
  if (!ok) {
    textarea.setRangeText(replacement, start, end, "end");
    onChange(textarea.value);
  }
  if (nextCursorStart !== undefined) {
    const selEnd = nextCursorEnd ?? nextCursorStart;
    requestAnimationFrame(() => {
      textarea.setSelectionRange(nextCursorStart, selEnd);
    });
  }
}

export const NoteEditor = React.forwardRef<NoteEditorHandle, NoteEditorProps>(function NoteEditor(
  {
    value,
    onChange,
    isMarkdown,
    wrap,
    spellCheck,
    onSpellCheckChange,
    tree,
    tags,
    researchPapers,
    onScrollRatio,
    onSave,
    readOnly = false,
    placeholder,
    className,
  },
  ref,
) {
  const textareaRef = React.useRef<HTMLTextAreaElement | null>(null);
  const suppressScrollUntilRef = React.useRef(0);
  const scrollRafRef = React.useRef<number | null>(null);
  const blurTimerRef = React.useRef<ReturnType<typeof setTimeout> | null>(null);
  const [internalSpellCheck, setInternalSpellCheck] = React.useState(isMarkdown);
  const [trigger, setTrigger] = React.useState<ActiveTrigger | null>(null);
  const [selectedIndex, setSelectedIndex] = React.useState(0);
  const [popoverPos, setPopoverPos] = React.useState<{ top: number; left: number }>({
    top: 28,
    left: 16,
  });

  React.useEffect(() => {
    setInternalSpellCheck(isMarkdown);
  }, [isMarkdown]);

  const effectiveSpellCheck = spellCheck ?? internalSpellCheck;

  const flatNotes = React.useMemo(() => flattenNotes(tree), [tree]);
  const titleCounts = React.useMemo(() => {
    const counts = new Map<string, number>();
    for (const note of flatNotes) {
      const key = note.title.toLowerCase();
      counts.set(key, (counts.get(key) ?? 0) + 1);
    }
    return counts;
  }, [flatNotes]);

  const suggestions = React.useMemo<AutocompleteItem[]>(() => {
    if (!trigger) return [];
    const q = trigger.query;

    if (trigger.kind === "wikilink") {
      return flatNotes
        .filter(
          (note) =>
            !q ||
            note.title.toLowerCase().includes(q) ||
            note.barePath.toLowerCase().includes(q),
        )
        .slice(0, 12)
        .map((note) => {
          const isUnique = (titleCounts.get(note.title.toLowerCase()) ?? 0) <= 1;
          const target = isUnique ? note.title : note.barePath;
          return {
            id: `w:${note.path}`,
            label: note.title,
            meta: note.barePath,
            insertValue: `[[${target}]]`,
          };
        });
    }

    if (trigger.kind === "tag") {
      return (tags ?? [])
        .filter((entry) => !q || entry.tag.toLowerCase().includes(q))
        .slice(0, 12)
        .map((entry) => ({
          id: `t:${entry.tag}`,
          label: `#${entry.tag}`,
          meta: `${entry.count}`,
          insertValue: `#${entry.tag}`,
        }));
    }

    return (researchPapers ?? [])
      .filter((paper) => {
        if (!q) return true;
        return (
          (paper.citeKey ?? "").toLowerCase().includes(q) ||
          paper.title.toLowerCase().includes(q) ||
          paper.authors.some((author) => author.toLowerCase().includes(q)) ||
          (paper.doi ?? "").toLowerCase().includes(q)
        );
      })
      .slice(0, 12)
      .map((paper) => {
        const key = paper.citeKey?.trim() || String(paper.id);
        return {
          id: `c:${paper.id}`,
          label: key,
          meta: paper.title,
          insertValue: `\\cite{${key}}`,
        };
      });
  }, [trigger, flatNotes, titleCounts, tags, researchPapers]);

  React.useEffect(() => {
    setSelectedIndex(0);
  }, [trigger?.kind, trigger?.query]);

  const updateAutocomplete = React.useCallback((textarea: HTMLTextAreaElement) => {
    if (textarea.selectionStart !== textarea.selectionEnd) {
      setTrigger(null);
      return;
    }
    const next = detectTrigger(textarea.value, textarea.selectionStart);
    setTrigger(next);
    if (next) {
      setPopoverPos(measureCaretPosition(textarea, textarea.selectionStart));
    }
  }, []);

  const acceptSuggestion = React.useCallback(
    (item: AutocompleteItem) => {
      const textarea = textareaRef.current;
      if (!textarea || !trigger) return;
      let end = trigger.end;
      if (trigger.kind === "cite" && textarea.value[end] === "}") {
        end += 1;
      } else if (trigger.kind === "wikilink") {
        const rest = textarea.value.slice(end);
        const closeMatch = rest.match(/^(\|[^\]\n]*)?\]\]/);
        if (closeMatch) {
          end += closeMatch[0].length;
        }
      }
      applyUndoableReplacement(textarea, trigger.start, end, item.insertValue, onChange);
      setTrigger(null);
    },
    [trigger, onChange],
  );

  React.useImperativeHandle(
    ref,
    () => ({
      focus() {
        textareaRef.current?.focus();
      },
      insertText(snippet: string, cursorOffset?: number) {
        const textarea = textareaRef.current;
        if (!textarea) return;
        const start = textarea.selectionStart;
        const end = textarea.selectionEnd;
        const targetCursor = cursorOffset !== undefined ? start + cursorOffset : start + snippet.length;
        applyUndoableReplacement(textarea, start, end, snippet, onChange, targetCursor);
      },
      replaceAllUndoable(nextText: string) {
        const textarea = textareaRef.current;
        if (!textarea) {
          onChange(nextText);
          return;
        }
        if (textarea.value === nextText) return;
        const prevStart = textarea.selectionStart;
        const prevScroll = textarea.scrollTop;
        applyUndoableReplacement(
          textarea,
          0,
          textarea.value.length,
          nextText,
          onChange,
          Math.min(prevStart, nextText.length),
        );
        requestAnimationFrame(() => {
          textarea.scrollTop = prevScroll;
        });
      },
      async formatDocument() {
        const textarea = textareaRef.current;
        const source = textarea ? textarea.value : value;
        const formatted = await formatSource(source, isMarkdown);
        const currentTextarea = textareaRef.current;
        if (currentTextarea) {
          if (currentTextarea.value !== source) {
            return;
          }
          if (currentTextarea.value !== formatted) {
            const prevScroll = currentTextarea.scrollTop;
            applyUndoableReplacement(
              currentTextarea,
              0,
              currentTextarea.value.length,
              formatted,
              onChange,
            );
            requestAnimationFrame(() => {
              currentTextarea.scrollTop = prevScroll;
            });
          }
        } else if (formatted !== source) {
          onChange(formatted);
        }
      },
      setScrollRatio(ratio: number) {
        const textarea = textareaRef.current;
        if (!textarea) return;
        const max = textarea.scrollHeight - textarea.clientHeight;
        if (max <= 0) return;
        suppressScrollUntilRef.current = performance.now() + 140;
        textarea.scrollTop = Math.max(0, Math.min(1, ratio)) * max;
      },
    }),
    [value, isMarkdown, onChange],
  );

  React.useEffect(() => {
    return () => {
      if (scrollRafRef.current !== null) {
        cancelAnimationFrame(scrollRafRef.current);
      }
      if (blurTimerRef.current !== null) {
        clearTimeout(blurTimerRef.current);
      }
    };
  }, []);

  const handleScroll = () => {
    if (!onScrollRatio || performance.now() < suppressScrollUntilRef.current) return;
    if (scrollRafRef.current !== null) return;
    scrollRafRef.current = requestAnimationFrame(() => {
      scrollRafRef.current = null;
      const textarea = textareaRef.current;
      if (!textarea) return;
      const max = textarea.scrollHeight - textarea.clientHeight;
      if (max <= 0) {
        onScrollRatio(0);
        return;
      }
      onScrollRatio(Math.max(0, Math.min(1, textarea.scrollTop / max)));
    });
  };

  const wrapSelection = (before: string, after: string) => {
    const textarea = textareaRef.current;
    if (!textarea) return;
    const start = textarea.selectionStart;
    const end = textarea.selectionEnd;
    const selected = textarea.value.slice(start, end);
    const wrapped = `${before}${selected}${after}`;
    const cursorStart = start + before.length;
    const cursorEnd = cursorStart + selected.length;
    applyUndoableReplacement(textarea, start, end, wrapped, onChange, cursorStart, cursorEnd);
  };

  const toggleComment = () => {
    const textarea = textareaRef.current;
    if (!textarea) return;
    let start = textarea.selectionStart;
    let end = textarea.selectionEnd;
    if (start === end) {
      start = textarea.value.lastIndexOf("\n", start - 1) + 1;
      const nextNewline = textarea.value.indexOf("\n", end);
      end = nextNewline === -1 ? textarea.value.length : nextNewline;
    }
    const segment = textarea.value.slice(start, end);
    const singleCommentMatch = segment.match(/^(\s*)<!--\s?([\s\S]*?)\s?-->(\s*)$/);
    const isSingleComment =
      singleCommentMatch !== null &&
      !(singleCommentMatch[2] ?? "").includes("-->") &&
      !(singleCommentMatch[2] ?? "").includes("<!--");
    if (isSingleComment && singleCommentMatch) {
      const inner = `${singleCommentMatch[1] ?? ""}${singleCommentMatch[2] ?? ""}${singleCommentMatch[3] ?? ""}`;
      applyUndoableReplacement(textarea, start, end, inner, onChange, start, start + inner.length);
    } else {
      const next = `<!-- ${segment} -->`;
      applyUndoableReplacement(textarea, start, end, next, onChange, start, start + next.length);
    }
  };

  const handleKeyDown = (event: React.KeyboardEvent<HTMLTextAreaElement>) => {
    const textarea = event.currentTarget;

    if (trigger && suggestions.length > 0) {
      if (event.key === "ArrowDown") {
        event.preventDefault();
        setSelectedIndex((prev) => (prev + 1) % suggestions.length);
        return;
      }
      if (event.key === "ArrowUp") {
        event.preventDefault();
        setSelectedIndex((prev) => (prev - 1 + suggestions.length) % suggestions.length);
        return;
      }
      if (event.key === "Enter" || event.key === "Tab") {
        event.preventDefault();
        const chosen = suggestions[selectedIndex] ?? suggestions[0];
        if (chosen) acceptSuggestion(chosen);
        return;
      }
      if (event.key === "Escape") {
        event.preventDefault();
        setTrigger(null);
        return;
      }
    } else if (event.key === "Escape" && trigger) {
      setTrigger(null);
      return;
    }

    const mod = event.ctrlKey || event.metaKey;
    if (mod && event.key.toLowerCase() === "s" && onSave) {
      event.preventDefault();
      onSave();
      return;
    }
    if (readOnly) return;

    if (event.key === "Tab") {
      event.preventDefault();
      const start = textarea.selectionStart;
      const end = textarea.selectionEnd;
      if (event.shiftKey) {
        const lineStart = textarea.value.lastIndexOf("\n", start - 1) + 1;
        const segment = textarea.value.slice(lineStart, end);
        const lines = segment.split("\n");
        let firstLineRemoved = 0;
        let totalRemoved = 0;
        const outdented = lines
          .map((line, index) => {
            const match = line.match(/^( {1,2}|\t)/);
            if (!match) return line;
            const len = match[0].length;
            if (index === 0) firstLineRemoved = len;
            totalRemoved += len;
            return line.slice(len);
          })
          .join("\n");
        const nextStart = Math.max(lineStart, start - firstLineRemoved);
        const nextEnd = Math.max(nextStart, end - totalRemoved);
        applyUndoableReplacement(textarea, lineStart, end, outdented, onChange, nextStart, nextEnd);
      } else if (start === end) {
        applyUndoableReplacement(textarea, start, end, "  ", onChange, start + 2);
      } else {
        const lineStart = textarea.value.lastIndexOf("\n", start - 1) + 1;
        const segment = textarea.value.slice(lineStart, end);
        const lines = segment.split("\n");
        const indented = lines.map((line) => `  ${line}`).join("\n");
        const nextStart = start + 2;
        const nextEnd = end + lines.length * 2;
        applyUndoableReplacement(textarea, lineStart, end, indented, onChange, nextStart, nextEnd);
      }
      return;
    }

    if (mod && event.key.toLowerCase() === "b") {
      event.preventDefault();
      if (isMarkdown) wrapSelection("**", "**");
      else wrapSelection("<strong>", "</strong>");
      return;
    }

    if (mod && event.key.toLowerCase() === "i") {
      event.preventDefault();
      if (isMarkdown) wrapSelection("*", "*");
      else wrapSelection("<em>", "</em>");
      return;
    }

    if (mod && event.key === "/") {
      event.preventDefault();
      toggleComment();
    }
  };

  const toggleSpellCheck = () => {
    const next = !effectiveSpellCheck;
    if (onSpellCheckChange) onSpellCheckChange(next);
    else setInternalSpellCheck(next);
  };

  return (
    <div className={cn("relative flex min-h-0 flex-1 flex-col bg-[var(--editor-bg)]", className)}>
      <textarea
        ref={textareaRef}
        value={value}
        readOnly={readOnly}
        spellCheck={effectiveSpellCheck}
        autoCapitalize={isMarkdown ? "sentences" : "off"}
        autoCorrect={isMarkdown ? "on" : "off"}
        placeholder={placeholder ?? (isMarkdown ? "Write Markdown with [[links]], #tags, and $math$..." : "Write HTML...")}
        onChange={(event) => {
          onChange(event.target.value);
          updateAutocomplete(event.currentTarget);
        }}
        onClick={(event) => updateAutocomplete(event.currentTarget)}
        onKeyUp={(event) => {
          if (
            event.key === "ArrowDown" ||
            event.key === "ArrowUp" ||
            event.key === "Enter" ||
            event.key === "Tab" ||
            event.key === "Escape"
          ) {
            return;
          }
          updateAutocomplete(event.currentTarget);
        }}
        onKeyDown={handleKeyDown}
        onScroll={handleScroll}
        onBlur={() => {
          if (blurTimerRef.current !== null) clearTimeout(blurTimerRef.current);
          blurTimerRef.current = setTimeout(() => {
            blurTimerRef.current = null;
            setTrigger(null);
          }, 120);
        }}
        className={cn(
          "h-full w-full flex-1 resize-none border-0 bg-transparent px-4 py-3 pb-10 font-mono text-[13px] leading-relaxed text-[var(--ink)] outline-none placeholder:text-[var(--muted-foreground)] focus-visible:outline-none",
          wrap ? "whitespace-pre-wrap break-words" : "overflow-x-auto whitespace-pre",
        )}
      />

      <button
        type="button"
        onClick={toggleSpellCheck}
        aria-pressed={effectiveSpellCheck}
        title="Toggle spellcheck"
        className={cn(
          "absolute bottom-2 right-3 inline-flex items-center gap-1 rounded-sm border border-[var(--line)] bg-[var(--paper-raised)]/90 px-2 py-0.5 text-[10px] transition-colors hover:bg-[var(--hover-bg)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]",
          effectiveSpellCheck ? "text-[var(--moss)]" : "text-[var(--muted-foreground)]",
        )}
      >
        <SpellCheck className="h-3 w-3" />
        Spell {effectiveSpellCheck ? "on" : "off"}
      </button>

      {trigger && suggestions.length > 0 && (
        <ul
          role="listbox"
          aria-label={
            trigger.kind === "wikilink"
              ? "Note link suggestions"
              : trigger.kind === "tag"
                ? "Tag suggestions"
                : "Citation suggestions"
          }
          style={{ top: popoverPos.top, left: popoverPos.left }}
          className="absolute z-30 max-h-48 w-72 overflow-y-auto rounded-md border border-[var(--line-strong)] bg-[var(--paper-raised)] p-1 shadow-xl"
        >
          {suggestions.map((item, idx) => (
            <li key={item.id} role="option" aria-selected={idx === selectedIndex}>
              <button
                type="button"
                onMouseDown={(event) => {
                  event.preventDefault();
                  acceptSuggestion(item);
                }}
                onMouseEnter={() => setSelectedIndex(idx)}
                className={cn(
                  "flex w-full items-center justify-between gap-2 rounded-sm px-2 py-1.5 text-left text-xs transition-colors",
                  idx === selectedIndex
                    ? "bg-[var(--hover-bg)] text-[var(--ink)]"
                    : "text-[var(--ink)]",
                )}
              >
                <span className="truncate font-medium">{item.label}</span>
                {item.meta && (
                  <span className="max-w-[120px] truncate text-[10px] text-[var(--muted-foreground)]">
                    {item.meta}
                  </span>
                )}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
});
