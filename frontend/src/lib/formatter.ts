interface PrettierPlugin {
  parsers?: Record<string, unknown>;
}

interface PrettierGlobal {
  format: (source: string, options: Record<string, unknown>) => Promise<string>;
}

interface PrettierWindow extends Window {
  prettier?: PrettierGlobal;
  prettierPlugins?: {
    markdown?: PrettierPlugin;
    html?: PrettierPlugin;
  };
}

const PRETTIER_SCRIPTS = [
  "/vendor/prettier/standalone.js",
  "/vendor/prettier/markdown.js",
  "/vendor/prettier/html.js",
] as const;

const FRONTMATTER_REGEX = /^---\r?\n[A-Za-z0-9_-]+[ \t]*:[\s\S]*?\r?\n---[ \t]*(?:\r?\n|$)/;

let prettierLoadPromise: Promise<void> | null = null;

function loadScript(src: string): Promise<void> {
  return new Promise((resolve, reject) => {
    const existing = document.querySelector<HTMLScriptElement>(`script[data-prettier-src="${src}"]`);
    if (existing) {
      if (existing.dataset.loaded === "true") {
        resolve();
        return;
      }
      existing.addEventListener("load", () => resolve(), { once: true });
      existing.addEventListener(
        "error",
        () => {
          existing.remove();
          reject(new Error(`Could not load ${src}.`));
        },
        { once: true },
      );
      return;
    }

    const script = document.createElement("script");
    script.src = src;
    script.async = true;
    script.dataset.prettierSrc = src;
    script.addEventListener(
      "load",
      () => {
        script.dataset.loaded = "true";
        resolve();
      },
      { once: true },
    );
    script.addEventListener(
      "error",
      () => {
        script.remove();
        reject(new Error(`Could not load ${src}.`));
      },
      { once: true },
    );
    document.head.appendChild(script);
  });
}

function ensurePrettier(): Promise<void> {
  if (typeof window === "undefined") {
    return Promise.reject(new Error("Formatter can only run in the browser."));
  }
  const win = window as PrettierWindow;
  if (win.prettier && win.prettierPlugins?.markdown && win.prettierPlugins?.html) {
    return Promise.resolve();
  }
  if (!prettierLoadPromise) {
    prettierLoadPromise = Promise.all(PRETTIER_SCRIPTS.map(loadScript))
      .then(() => {
        if (!win.prettier || !win.prettierPlugins?.markdown || !win.prettierPlugins?.html) {
          throw new Error("The formatter did not initialize.");
        }
      })
      .catch((error: unknown) => {
        prettierLoadPromise = null;
        throw error;
      });
  }
  return prettierLoadPromise;
}

function createNonce(source: string): string {
  const bytes = new Uint8Array(8);
  for (let attempt = 0; attempt < 16; attempt++) {
    if (typeof crypto !== "undefined" && typeof crypto.getRandomValues === "function") {
      crypto.getRandomValues(bytes);
    } else {
      for (let i = 0; i < bytes.length; i++) {
        bytes[i] = Math.floor(Math.random() * 256);
      }
    }
    const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
    const candidate = `SEFIROTMATH${hex}`;
    if (!source.includes(candidate)) return candidate;
  }
  return `SEFIROTMATH${Date.now().toString(36)}${Math.random().toString(36).slice(2, 10)}`;
}

function isEscaped(source: string, index: number): boolean {
  let backslashes = 0;
  for (let i = index - 1; i >= 0 && source[i] === "\\"; i--) {
    backslashes++;
  }
  return backslashes % 2 === 1;
}

function matchFenceOpen(source: string, pos: number): { char: string; length: number } | null {
  if (pos > 0 && source[pos - 1] !== "\n") return null;
  let i = pos;
  let indent = 0;
  while (i < source.length && source[i] === " " && indent < 3) {
    i++;
    indent++;
  }
  const ch = source[i];
  if (ch !== "`" && ch !== "~") return null;
  let length = 0;
  while (i + length < source.length && source[i + length] === ch) {
    length++;
  }
  if (length < 3) return null;
  if (ch === "`") {
    const lineEnd = source.indexOf("\n", i + length);
    const info = source.slice(i + length, lineEnd === -1 ? source.length : lineEnd);
    if (info.includes("`")) return null;
  }
  return { char: ch, length };
}

function findFenceClose(source: string, start: number, char: string, minLength: number): number {
  let lineStart = source.indexOf("\n", start);
  if (lineStart === -1) return source.length;
  lineStart += 1;

  while (lineStart < source.length) {
    let i = lineStart;
    let indent = 0;
    while (i < source.length && source[i] === " " && indent < 3) {
      i++;
      indent++;
    }
    let count = 0;
    while (i + count < source.length && source[i + count] === char) {
      count++;
    }
    if (count >= minLength) {
      let rest = i + count;
      while (rest < source.length && (source[rest] === " " || source[rest] === "\t")) {
        rest++;
      }
      if (rest >= source.length || source[rest] === "\n" || source[rest] === "\r") {
        const lineEnd = source.indexOf("\n", rest);
        return lineEnd === -1 ? source.length : lineEnd + 1;
      }
    }
    const nextLine = source.indexOf("\n", lineStart);
    if (nextLine === -1) return source.length;
    lineStart = nextLine + 1;
  }
  return source.length;
}

function findInlineCodeEnd(source: string, start: number, tickLength: number): number {
  let i = start + tickLength;
  while (i < source.length) {
    if (source[i] === "`") {
      let run = 0;
      while (i + run < source.length && source[i + run] === "`") {
        run++;
      }
      if (run === tickLength) {
        return i + run;
      }
      i += run;
    } else {
      i++;
    }
  }
  return -1;
}

function findDisplayDollarEnd(source: string, start: number): number {
  let i = start + 2;
  while (i < source.length - 1) {
    if (source[i] === "$" && source[i + 1] === "$" && !isEscaped(source, i)) {
      return i + 2;
    }
    i++;
  }
  return -1;
}

function findBracketMathEnd(source: string, start: number): number {
  let i = start + 2;
  while (i < source.length - 1) {
    if (source[i] === "\\" && source[i + 1] === "]" && !isEscaped(source, i)) {
      return i + 2;
    }
    i++;
  }
  return -1;
}

function findParenMathEnd(source: string, start: number): number {
  let i = start + 2;
  while (i < source.length - 1) {
    const ch = source[i];
    if (ch === "\\" && source[i + 1] === ")" && !isEscaped(source, i)) {
      return i + 2;
    }
    i++;
  }
  return -1;
}

function findInlineDollarEnd(source: string, start: number): number {
  if (isEscaped(source, start)) return -1;
  const next = source[start + 1];
  if (!next || next === "$" || /\s/.test(next)) return -1;

  let i = start + 1;
  while (i < source.length) {
    const ch = source[i];
    if (ch === "\n" && (source[i + 1] === "\n" || (source[i + 1] === "\r" && source[i + 2] === "\n"))) {
      return -1;
    }
    if (ch === "\\") {
      i += 2;
      continue;
    }
    if (ch === "$") {
      const prev = source[i - 1];
      const after = source[i + 1];
      if (!prev || /\s/.test(prev) || (after !== undefined && /\d/.test(after))) {
        return -1;
      }
      return i + 1;
    }
    i++;
  }
  return -1;
}

export interface ProtectedMath {
  text: string;
  spans: string[];
  nonce: string;
}

// Single-pass scanner that skips fenced code blocks, inline code spans, and HTML
// comments while replacing math expressions with collision-free nonce placeholders.
export function protectMath(source: string): ProtectedMath {
  const nonce = createNonce(source);
  const spans: string[] = [];
  let output = "";
  let i = 0;

  while (i < source.length) {
    const ch = source[i];

    const fence = matchFenceOpen(source, i);
    if (fence) {
      const end = findFenceClose(source, i, fence.char, fence.length);
      output += source.slice(i, end);
      i = end;
      continue;
    }

    if (ch === "`") {
      let tickLength = 0;
      while (i + tickLength < source.length && source[i + tickLength] === "`") {
        tickLength++;
      }
      const end = findInlineCodeEnd(source, i, tickLength);
      if (end !== -1) {
        output += source.slice(i, end);
        i = end;
        continue;
      }
      output += source.slice(i, i + tickLength);
      i += tickLength;
      continue;
    }

    if (ch === "<" && source.startsWith("<!--", i)) {
      const commentEnd = source.indexOf("-->", i + 4);
      const end = commentEnd === -1 ? source.length : commentEnd + 3;
      output += source.slice(i, end);
      i = end;
      continue;
    }

    if (ch === "$" && source[i + 1] === "$" && !isEscaped(source, i)) {
      const end = findDisplayDollarEnd(source, i);
      if (end !== -1) {
        const token = `${nonce}${spans.length}X`;
        spans.push(source.slice(i, end));
        output += token;
        i = end;
        continue;
      }
    }

    if (ch === "\\" && source[i + 1] === "[" && !isEscaped(source, i)) {
      const end = findBracketMathEnd(source, i);
      if (end !== -1) {
        const token = `${nonce}${spans.length}X`;
        spans.push(source.slice(i, end));
        output += token;
        i = end;
        continue;
      }
    }

    if (ch === "\\" && source[i + 1] === "(" && !isEscaped(source, i)) {
      const end = findParenMathEnd(source, i);
      if (end !== -1) {
        const token = `${nonce}${spans.length}X`;
        spans.push(source.slice(i, end));
        output += token;
        i = end;
        continue;
      }
    }

    if (ch === "$") {
      const end = findInlineDollarEnd(source, i);
      if (end !== -1) {
        const token = `${nonce}${spans.length}X`;
        spans.push(source.slice(i, end));
        output += token;
        i = end;
        continue;
      }
    }

    output += ch;
    i += 1;
  }

  return { text: output, spans, nonce };
}

export function restoreMath(text: string, spans: string[], nonce: string): string {
  let restored = text;
  for (let i = 0; i < spans.length; i++) {
    const token = `${nonce}${i}X`;
    const first = restored.indexOf(token);
    if (first === -1 || restored.indexOf(token, first + token.length) !== -1) {
      throw new Error(
        "Formatting would have changed a math expression, so nothing was changed.",
      );
    }
    const replacement = spans[i];
    restored = restored.slice(0, first) + replacement + restored.slice(first + token.length);
  }
  return restored;
}

export async function formatSource(source: string, isMarkdown: boolean): Promise<string> {
  await ensurePrettier();
  const win = window as PrettierWindow;
  const prettier = win.prettier;
  const markdownPlugin = win.prettierPlugins?.markdown;
  const htmlPlugin = win.prettierPlugins?.html;
  if (!prettier || !markdownPlugin || !htmlPlugin) {
    throw new Error("The formatter is unavailable.");
  }

  const plugins = [markdownPlugin, htmlPlugin];
  if (!isMarkdown) {
    return prettier.format(source, {
      parser: "html",
      plugins,
      printWidth: 100,
    });
  }

  const frontmatterMatch = source.match(FRONTMATTER_REGEX);
  const head = frontmatterMatch ? frontmatterMatch[0] : "";
  const body = source.slice(head.length);
  const { text, spans, nonce } = protectMath(body);
  const formatted = await prettier.format(text, {
    parser: "markdown",
    plugins,
    proseWrap: "preserve",
    embeddedLanguageFormatting: "off",
  });
  return head + restoreMath(formatted, spans, nonce);
}
