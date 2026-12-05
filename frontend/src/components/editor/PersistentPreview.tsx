"use client";

import * as React from "react";
import { getApiBase } from "@/lib/api";
import { mergeMathMacros } from "@/lib/math";
import type { MacroDefinition } from "@/lib/types";
import { cn } from "@/lib/utils";

export interface PersistentPreviewHandle {
  scrollToHeadingText: (text: string) => void;
  setScrollRatio: (ratio: number) => void;
}

export interface PersistentPreviewProps {
  html: string;
  isMarkdown: boolean;
  theme: "dark" | "light";
  researchMode: boolean;
  macros?: Record<string, MacroDefinition>;
  notePath?: string;
  onWikilinkClick?: (target: string) => void;
  onScrollRatio?: (ratio: number) => void;
  scrollToHeading?: { text: string; nonce: number } | null;
  className?: string;
}

const FORBIDDEN_MACRO_KEYS = new Set(["__proto__", "constructor", "prototype"]);

function canonicalMacroJson(macros: Record<string, MacroDefinition>): string {
  const sorted = Object.create(null) as Record<string, MacroDefinition>;
  for (const key of Object.keys(macros).sort()) {
    if (FORBIDDEN_MACRO_KEYS.has(key)) continue;
    const val = macros[key];
    if (val !== undefined) sorted[key] = val;
  }
  return JSON.stringify(sorted);
}

function buildMarkdownShellHtml(initialTheme: "dark" | "light"): string {
  const themeJson = JSON.stringify(initialTheme);
  return `<!doctype html>
<html lang="en" data-theme=${themeJson}>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light dark">
<style>
  :root {
    --bg: #fbfaf7;
    --ink: #171717;
    --muted: #5c5d55;
    --line: #d6d3c7;
    --line-strong: #bcb8aa;
    --surface: #eeede8;
    --brass: #72561c;
    --brass-soft: #e8e0ce;
    --code-bg: #f1f0ea;
    color-scheme: light;
  }
  :root[data-theme="dark"] {
    --bg: #000000;
    --ink: #e9e8df;
    --muted: #a09f93;
    --line: #242424;
    --line-strong: #343430;
    --surface: #090909;
    --brass: #b69b5b;
    --brass-soft: #211c10;
    --code-bg: #0b0b0a;
    color-scheme: dark;
  }
  * { box-sizing: border-box; }
  html, body {
    margin: 0;
    padding: 0;
    background: var(--bg);
    color: var(--ink);
    font-family: "Iowan Old Style", "Palatino Linotype", "Book Antiqua", Georgia, serif;
    font-size: 16px;
    line-height: 1.75;
    -webkit-font-smoothing: antialiased;
  }
  #preview-root {
    max-width: 820px;
    margin: 0 auto;
    padding: 2rem 1.75rem 5rem;
    overflow-wrap: break-word;
  }
  #preview-root h1, #preview-root h2, #preview-root h3, #preview-root h4, #preview-root h5, #preview-root h6 {
    font-family: "Avenir Next", "Segoe UI", system-ui, sans-serif;
    line-height: 1.3;
    margin-top: 1.8em;
    margin-bottom: 0.6em;
    letter-spacing: -0.01em;
    color: var(--ink);
  }
  #preview-root h1 { font-size: 1.85rem; margin-top: 0.4em; padding-bottom: 0.35em; border-bottom: 1px solid var(--line); }
  #preview-root h2 { font-size: 1.35rem; padding-bottom: 0.25em; border-bottom: 1px solid var(--line); }
  #preview-root h3 { font-size: 1.1rem; }
  #preview-root p, #preview-root ul, #preview-root ol, #preview-root blockquote, #preview-root table, #preview-root pre {
    margin-top: 0;
    margin-bottom: 1.1em;
  }
  #preview-root a { color: var(--brass); text-decoration: underline; text-underline-offset: 2px; }
  #preview-root a[data-wikilink] {
    background: var(--brass-soft);
    padding: 0.05em 0.3em;
    border-radius: 3px;
    text-decoration: none;
    border-bottom: 1px solid var(--brass);
  }
  #preview-root blockquote {
    border-left: 3px solid var(--brass);
    margin-left: 0;
    padding: 0.25em 1em;
    color: var(--muted);
    background: var(--surface);
  }
  #preview-root code {
    font-family: "Cascadia Code", "SFMono-Regular", Consolas, monospace;
    font-size: 0.86em;
    background: var(--code-bg);
    padding: 0.1em 0.35em;
    border-radius: 3px;
    border: 1px solid var(--line);
  }
  #preview-root pre {
    background: var(--code-bg);
    border: 1px solid var(--line);
    border-radius: 5px;
    padding: 0.9rem 1rem;
    overflow-x: auto;
  }
  #preview-root pre code {
    background: transparent;
    border: 0;
    padding: 0;
    font-size: 0.82rem;
    line-height: 1.55;
  }
  #preview-root table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.92rem;
    display: block;
    overflow-x: auto;
  }
  #preview-root th, #preview-root td {
    border: 1px solid var(--line-strong);
    padding: 0.45rem 0.7rem;
    text-align: left;
  }
  #preview-root th {
    background: var(--surface);
    font-family: "Avenir Next", "Segoe UI", system-ui, sans-serif;
    font-weight: 600;
    font-size: 0.82rem;
  }
  #preview-root img { max-width: 100%; height: auto; border-radius: 4px; }
  #preview-root hr { border: 0; border-top: 1px solid var(--line); margin: 2em 0; }
  #preview-root mjx-container { overflow-x: auto; overflow-y: hidden; max-width: 100%; }
  #preview-root mjx-container[display="true"] { padding: 0.4em 0; }
  .sefirot-empty { color: var(--muted); font-family: "Avenir Next", system-ui, sans-serif; font-size: 0.9rem; }
</style>
</head>
<body>
<main id="preview-root"></main>
<script>
(function () {
  var root = document.getElementById("preview-root");
  var mathjaxPromise = null;
  var typesetChain = Promise.resolve();
  var suppressScrollUntil = 0;
  var scrollTimer = null;

  function applyTheme(theme) {
    var normalized = theme === "dark" ? "dark" : "light";
    document.documentElement.setAttribute("data-theme", normalized);
  }

  function safeUrl(raw) {
    try {
      var parsed = new URL(String(raw || ""), "https://example.invalid");
      return parsed.protocol === "http:" || parsed.protocol === "https:" ? String(raw) : "";
    } catch (e) {
      return "";
    }
  }

  function sanitizeAndResolve(rawHtml, apiOrigin) {
    var parser = new DOMParser();
    var doc = parser.parseFromString(String(rawHtml || ""), "text/html");
    var body = doc.body || doc.documentElement;
    var blocked = body.querySelectorAll("script, iframe, object, embed, base, style");
    for (var i = 0; i < blocked.length; i++) {
      blocked[i].remove();
    }
    var refreshMetas = body.querySelectorAll("meta[http-equiv]");
    for (var m = 0; m < refreshMetas.length; m++) {
      if ((refreshMetas[m].getAttribute("http-equiv") || "").toLowerCase() === "refresh") {
        refreshMetas[m].remove();
      }
    }
    var all = body.querySelectorAll("*");
    for (var j = 0; j < all.length; j++) {
      var el = all[j];
      var attrs = el.attributes;
      for (var k = attrs.length - 1; k >= 0; k--) {
        var name = attrs[k].name.toLowerCase();
        var value = attrs[k].value || "";
        if (name.indexOf("on") === 0) {
          el.removeAttribute(attrs[k].name);
          continue;
        }
        if (name === "xlink:href" || name === "formaction" || name === "action" || name === "srcset" || name === "poster") {
          el.removeAttribute(attrs[k].name);
          continue;
        }
        if ((name === "href" || name === "src") && !el.hasAttribute("data-wikilink")) {
          if (value.indexOf("/vault-assets/") === 0 && apiOrigin) {
            el.setAttribute(attrs[k].name, apiOrigin + value);
          } else if (/^\\s*(javascript|vbscript|data):/i.test(value)) {
            if (!(name === "src" && /^\\s*data:image\\//i.test(value))) {
              el.removeAttribute(attrs[k].name);
            }
          }
        }
      }
    }
    return body.innerHTML;
  }

  function ensureMathJax(mathjaxBase, macros) {
    if (window.MathJax && window.MathJax.typesetPromise) {
      return Promise.resolve(window.MathJax);
    }
    if (mathjaxPromise) return mathjaxPromise;

    window.MathJax = {
      tex: {
        inlineMath: [["$", "$"], ["\\\\(", "\\\\)"]],
        displayMath: [["$$", "$$"], ["\\\\[", "\\\\]"]],
        processEscapes: true,
        tags: "ams",
        packages: { "[+]": ["ams", "mhchem", "mathtools", "braket"] },
        macros: macros || {}
      },
      chtml: {
        fontURL: mathjaxBase + "/output/chtml/fonts/woff-v2"
      },
      options: {
        skipHtmlTags: ["script", "noscript", "style", "textarea", "pre", "code"]
      },
      startup: {
        typeset: false
      }
    };

    mathjaxPromise = new Promise(function (resolve, reject) {
      var script = document.createElement("script");
      script.src = mathjaxBase + "/tex-chtml-full.js";
      script.async = true;
      script.onload = function () {
        if (window.MathJax && window.MathJax.startup && window.MathJax.startup.promise) {
          window.MathJax.startup.promise.then(function () {
            resolve(window.MathJax);
          }, reject);
        } else if (window.MathJax && window.MathJax.typesetPromise) {
          resolve(window.MathJax);
        } else {
          reject(new Error("MathJax failed to initialize"));
        }
      };
      script.onerror = function () {
        mathjaxPromise = null;
        reject(new Error("Failed to load local MathJax"));
      };
      document.head.appendChild(script);
    });
    return mathjaxPromise;
  }

  function scrollToRatio(ratio) {
    var clamped = Math.max(0, Math.min(1, Number(ratio) || 0));
    var max = document.documentElement.scrollHeight - window.innerHeight;
    if (max <= 0) return;
    suppressScrollUntil = performance.now() + 140;
    window.scrollTo(0, clamped * max);
  }

  function scrollToHeading(text) {
    var target = String(text || "").trim().toLowerCase();
    if (!target) return;
    var headings = root.querySelectorAll("h1, h2, h3, h4, h5, h6");
    for (var i = 0; i < headings.length; i++) {
      var headingText = (headings[i].textContent || "").trim().toLowerCase();
      if (headingText === target || headingText.indexOf(target) !== -1) {
        suppressScrollUntil = performance.now() + 450;
        headings[i].scrollIntoView({ behavior: "auto", block: "start" });
        return;
      }
    }
  }

  root.addEventListener("click", function (event) {
    var targetEl = event.target && event.target.closest ? event.target.closest("a") : null;
    if (!targetEl) return;
    var wikilink = targetEl.getAttribute("data-wikilink");
    if (wikilink) {
      event.preventDefault();
      window.parent.postMessage({ type: "vault-wikilink", target: wikilink }, "*");
      return;
    }
    var href = targetEl.getAttribute("href") || "";
    if (href.charAt(0) === "#") {
      return;
    }
    var external = safeUrl(href);
    event.preventDefault();
    if (external) {
      window.open(external, "_blank", "noopener,noreferrer");
    }
  });

  window.addEventListener("scroll", function () {
    if (performance.now() < suppressScrollUntil) return;
    if (scrollTimer !== null) return;
    scrollTimer = requestAnimationFrame(function () {
      scrollTimer = null;
      var max = document.documentElement.scrollHeight - window.innerHeight;
      var ratio = max <= 0 ? 0 : Math.max(0, Math.min(1, window.scrollY / max));
      window.parent.postMessage({ type: "vault-scroll", ratio: ratio }, "*");
    });
  }, { passive: true });

  window.addEventListener("message", function (event) {
    if (event.source !== window.parent) return;
    var data = event.data;
    if (!data || typeof data !== "object") return;

    if (data.type === "sefirot:theme") {
      applyTheme(data.theme);
      return;
    }
    if (data.type === "sefirot:scroll-ratio") {
      scrollToRatio(data.ratio);
      return;
    }
    if (data.type === "sefirot:scroll-heading") {
      scrollToHeading(data.text);
      return;
    }
    if (data.type !== "sefirot:render") return;

    applyTheme(data.theme);
    var cleaned = sanitizeAndResolve(data.html, data.apiOrigin || "");
    if (cleaned.trim()) {
      root.innerHTML = cleaned;
    } else {
      root.innerHTML = '<p class="sefirot-empty">Empty note.</p>';
    }

    if (typeof data.scrollY === "number" && data.scrollY >= 0) {
      suppressScrollUntil = performance.now() + 140;
      window.scrollTo(0, data.scrollY);
    }

    if (data.researchMode && data.mathjaxBase) {
      typesetChain = typesetChain.then(function () {
        return ensureMathJax(data.mathjaxBase, data.macros).then(function (mj) {
          if (mj.typesetClear) mj.typesetClear([root]);
          return mj.typesetPromise([root]);
        }).catch(function () {});
      });
    }
  });

  window.parent.postMessage({ type: "vault-ready" }, "*");
})();
</script>
</body>
</html>`;
}

function buildRawHtmlSrcDoc(html: string, theme: "dark" | "light"): string {
  const initialTheme = JSON.stringify(theme);
  const bridge = `<script>
(function () {
  var suppressScrollUntil = 0;
  var scrollRaf = null;
  function applyTheme(next) {
    var val = next === "dark" ? "dark" : "light";
    document.documentElement.setAttribute("data-theme", val);
    document.documentElement.style.colorScheme = val;
  }
  applyTheme(${initialTheme});
  document.addEventListener("click", function (event) {
    var el = event.target && event.target.closest ? event.target.closest("a[data-wikilink]") : null;
    if (!el) return;
    event.preventDefault();
    window.parent.postMessage({ type: "vault-wikilink", target: el.getAttribute("data-wikilink") || "" }, "*");
  });
  window.addEventListener("scroll", function () {
    if (performance.now() < suppressScrollUntil) return;
    if (scrollRaf !== null) return;
    scrollRaf = requestAnimationFrame(function () {
      scrollRaf = null;
      var max = document.documentElement.scrollHeight - window.innerHeight;
      var ratio = max <= 0 ? 0 : Math.max(0, Math.min(1, window.scrollY / max));
      window.parent.postMessage({ type: "vault-scroll", ratio: ratio }, "*");
    });
  }, { passive: true });
  window.addEventListener("message", function (event) {
    if (event.source !== window.parent) return;
    var data = event.data;
    if (!data || typeof data !== "object") return;
    if (data.type === "sefirot:theme") {
      applyTheme(data.theme);
    } else if (data.type === "sefirot:scroll-ratio") {
      var max = document.documentElement.scrollHeight - window.innerHeight;
      if (max > 0) {
        suppressScrollUntil = performance.now() + 140;
        window.scrollTo(0, Math.max(0, Math.min(1, Number(data.ratio) || 0)) * max);
      }
    } else if (data.type === "sefirot:scroll-heading") {
      var target = String(data.text || "").trim().toLowerCase();
      if (!target) return;
      var hs = document.querySelectorAll("h1, h2, h3, h4, h5, h6");
      for (var i = 0; i < hs.length; i++) {
        var t = (hs[i].textContent || "").trim().toLowerCase();
        if (t === target || t.indexOf(target) !== -1) {
          suppressScrollUntil = performance.now() + 450;
          hs[i].scrollIntoView({ behavior: "auto", block: "start" });
          break;
        }
      }
    }
  });
  window.parent.postMessage({ type: "vault-ready" }, "*");
})();
</script>`;

  const source = html || "<!doctype html><html><body></body></html>";
  const lower = source.toLowerCase();
  const lastBodyClose = lower.lastIndexOf("</body>");
  if (lastBodyClose !== -1) {
    return `${source.slice(0, lastBodyClose)}${bridge}${source.slice(lastBodyClose)}`;
  }
  return `${source}${bridge}`;
}

export const PersistentPreview = React.forwardRef<PersistentPreviewHandle, PersistentPreviewProps>(
  function PersistentPreview(
    {
      html,
      isMarkdown,
      theme,
      researchMode,
      macros,
      notePath,
      onWikilinkClick,
      onScrollRatio,
      scrollToHeading,
      className,
    },
    ref,
  ) {
    const mdIframeRef = React.useRef<HTMLIFrameElement | null>(null);
    const rawIframeRef = React.useRef<HTMLIFrameElement | null>(null);
    const mdReadyRef = React.useRef(false);
    const lastNoteKeyRef = React.useRef<string>("");
    const currentThemeRef = React.useRef<"dark" | "light">(theme);
    currentThemeRef.current = theme;
    const latestRenderRef = React.useRef({
      html,
      theme,
      researchMode,
      macros: mergeMathMacros(macros),
      notePath,
    });

    const mergedMacros = React.useMemo(() => mergeMathMacros(macros), [macros]);
    const macroKey = React.useMemo(() => canonicalMacroJson(mergedMacros), [mergedMacros]);

    const shellSrcDoc = React.useMemo(
      () => buildMarkdownShellHtml(currentThemeRef.current),
      // Re-bootstrap the persistent MathJax shell only when custom macros actually change.
      // eslint-disable-next-line react-hooks/exhaustive-deps
      [macroKey],
    );

    // Capture current theme for raw HTML srcDoc so theme toggles postMessage instead of resetting script state.
    const rawSrcDoc = React.useMemo(
      () => (isMarkdown ? "" : buildRawHtmlSrcDoc(html, currentThemeRef.current)),
      [html, isMarkdown],
    );

    latestRenderRef.current = { html, theme, researchMode, macros: mergedMacros, notePath };

    const postToMarkdown = React.useCallback((message: Record<string, unknown>) => {
      const win = mdIframeRef.current?.contentWindow;
      if (win) win.postMessage(message, "*");
    }, []);

    const postToActive = React.useCallback((message: Record<string, unknown>) => {
      const win = isMarkdown
        ? mdIframeRef.current?.contentWindow
        : rawIframeRef.current?.contentWindow;
      if (win) win.postMessage(message, "*");
    }, [isMarkdown]);

    const sendMarkdownRender = React.useCallback(() => {
      if (!mdReadyRef.current) return;
      const origin = typeof window !== "undefined" ? window.location.origin : "";
      const apiBase = getApiBase();
      const apiOrigin = apiBase || origin;
      const current = latestRenderRef.current;
      const titleMatch = current.html.match(/<title[^>]*>([\s\S]*?)<\/title>/i);
      const nextNoteKey = current.notePath ?? (titleMatch?.[1]?.trim() ?? "");
      const noteSwitched = nextNoteKey !== lastNoteKeyRef.current;
      lastNoteKeyRef.current = nextNoteKey;
      postToMarkdown({
        type: "sefirot:render",
        html: current.html,
        theme: current.theme,
        researchMode: current.researchMode,
        macros: current.macros,
        scrollY: noteSwitched ? 0 : undefined,
        mathjaxBase: `${origin}/vendor/mathjax`,
        apiOrigin,
      });
    }, [postToMarkdown]);

    React.useEffect(() => {
      mdReadyRef.current = false;
    }, [macroKey]);

    React.useEffect(() => {
      if (isMarkdown && mdReadyRef.current) {
        sendMarkdownRender();
      }
    }, [html, isMarkdown, researchMode, macroKey, notePath, sendMarkdownRender]);

    React.useEffect(() => {
      postToMarkdown({ type: "sefirot:theme", theme });
      rawIframeRef.current?.contentWindow?.postMessage({ type: "sefirot:theme", theme }, "*");
    }, [theme, postToMarkdown]);

    React.useEffect(() => {
      const onMessage = (event: MessageEvent) => {
        const mdWin = mdIframeRef.current?.contentWindow;
        const rawWin = rawIframeRef.current?.contentWindow;
        const fromMd = mdWin !== null && mdWin !== undefined && event.source === mdWin;
        const fromRaw = rawWin !== null && rawWin !== undefined && event.source === rawWin;
        if (!fromMd && !fromRaw) return;

        const data = event.data as { type?: string; target?: string; ratio?: number } | null;
        if (!data || typeof data !== "object") return;

        if (data.type === "vault-ready") {
          if (fromMd) {
            mdReadyRef.current = true;
            sendMarkdownRender();
          } else if (fromRaw) {
            rawIframeRef.current?.contentWindow?.postMessage(
              { type: "sefirot:theme", theme: latestRenderRef.current.theme },
              "*",
            );
          }
          return;
        }
        if (data.type === "vault-wikilink" && typeof data.target === "string") {
          onWikilinkClick?.(data.target);
          return;
        }
        if (data.type === "vault-scroll" && typeof data.ratio === "number") {
          if ((isMarkdown && fromMd) || (!isMarkdown && fromRaw)) {
            onScrollRatio?.(data.ratio);
          }
        }
      };

      window.addEventListener("message", onMessage);
      return () => window.removeEventListener("message", onMessage);
    }, [isMarkdown, onScrollRatio, onWikilinkClick, sendMarkdownRender]);

    React.useImperativeHandle(
      ref,
      () => ({
        scrollToHeadingText(text: string) {
          postToActive({ type: "sefirot:scroll-heading", text });
        },
        setScrollRatio(ratio: number) {
          postToActive({ type: "sefirot:scroll-ratio", ratio });
        },
      }),
      [postToActive],
    );

    React.useEffect(() => {
      if (scrollToHeading && scrollToHeading.text) {
        postToActive({ type: "sefirot:scroll-heading", text: scrollToHeading.text });
      }
    }, [scrollToHeading, postToActive]);

    return (
      <div
        className={cn(
          "relative flex min-h-0 flex-1 overflow-hidden",
          theme === "dark" ? "bg-[#000000]" : "bg-[#fbfaf7]",
          className,
        )}
      >
        <iframe
          key={macroKey}
          ref={mdIframeRef}
          title="Note preview"
          sandbox="allow-scripts"
          referrerPolicy="no-referrer"
          srcDoc={shellSrcDoc}
          className={cn("h-full w-full flex-1 border-0", !isMarkdown && "hidden")}
        />
        {!isMarkdown && (
          <iframe
            ref={rawIframeRef}
            title="Raw HTML note preview"
            sandbox="allow-scripts"
            referrerPolicy="no-referrer"
            srcDoc={rawSrcDoc}
            className="h-full w-full flex-1 border-0"
          />
        )}
      </div>
    );
  },
);
