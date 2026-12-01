# Study Workflow (SEFIROT + AI Agent)

This guide describes how to use SEFIROT together with a CLI AI agent as an interactive study notebook and searchable exam reference. It builds on the API contract in `backend/guides/agent-guide.md` and math notation notes in `docs/SCIENTIFIC_AUTHORING.md`.

## 1. Organize by Subject and Unit

Use a shallow hierarchy (at most three levels deep) with an index note at the root of each subject:

```text
vault/
  <Subject>/
    <Subject>.html                 # type: index (syllabus, roadmap, links)
    <Subject>_Master_Sheet.html    # type: reference (single-page formulas/priorities)
    <Unit>/
      <Topic>.html                 # type: concept or guide
    theory/                        # optional single-folder theory + graphs view
      theory.html                  # type: index
      Unit_I_<Topic>.html
```

- Create the index note first, write child notes, then update the index to link every child.
- Connect each note to at least its subject index and one related note so it stays navigable in the graph.
- Tag AI-written notes with `ai-generated` until you have reviewed and verified them.

## 2. The Interactive Learning Loop

1. **Share the syllabus or scope** first so the agent maps units, subtopics, and exam priorities before writing.
2. **Learn interactively in chat**: ask for worked examples, minimal exam-ready configs, intuition checks, and gotchas.
3. **Persist after each topic**: have the agent write or update the corresponding vault note via `PUT /api/notes/markdown` (`createOnly=1` for new notes, `expectedHash=<contentHash>` for updates).
4. **Distill before exams**: once units are covered, generate:
   - A **minimal practical cheat sheet** (short commands and configs only, no long prose).
   - A **single master formula and priority sheet** combining definitions, edge cases, and past-question patterns.

## 3. Synthesizing External Sources

When importing material from lecture transcripts, shared chats, or slide decks:

- Verify formulas and calculations independently before saving; transcripts and auto-captions frequently drop notation or misspell technical terms.
- Record the source scope (for example, which lecture or turn the snapshot stops at) in the subject index so later updates can extend notes cleanly without duplicating them.
- Do not copy secrets, API keys, passwords, or private credentials into notes.

## 4. Authoring Math and Offline Visuals

- **MathJax**: Write inline math as `$...$` (no space after the opening `$` or before the closing `$`) and display blocks as `$$ ... $$` on their own lines. Enable **Research Mode** in SEFIROT when viewing notes so MathJax renders equations.
- **Tables with math**: Avoid raw `|` inside table cell math (use `\mid` or `\lvert ... \rvert`) so the GFM table parser does not split cells.
- **Offline inline SVG graphs**: Goldmark allows raw HTML, so self-contained `<svg>` plots work offline in both light and dark themes when using `currentColor` for axes, ticks, and text.
  - Wrap each `<svg>` inside a `<div>` block with **no blank lines inside** so Goldmark does not run inline Markdown parsing over characters like `*` or `_` inside SVG labels (otherwise text like `a * b` can turn into `<em>`).
  - Escape `<`, `>`, and `&` inside SVG text/attributes as `&lt;`, `&gt;`, and `&amp;`.
  - Keep legends comfortably below x-axis titles (`+20px` extra gap) and validate SVGs as XML before saving.

## 5. Lock-Safe Writes and Verification

- **Normal writes**: Call the running SEFIROT server API (`PUT /api/notes/markdown`).
- **If another SEFIROT process holds `.sefirot.lock`**: Do not delete an active lockfile or write to `index.db` directly. Either write through the running server's URL, or start a temporary helper with isolated `-data-dir` and `-db-path` pointing `-vault-dir` at your vault so the active watcher re-indexes the newly created `.html` files safely.
- **Verify after every batch**:
  - Check `GET /api/integrity` (zero new `brokenLinks`, `ambiguousLinks`, or `orphans`).
  - Check `GET /api/search?q=<term>` to confirm FTS5 indexing.
  - Visually inspect rendered charts and formulas in a headless browser (or SEFIROT Reading View) in both light and dark themes.

## 6. Backing Up Your Vault With Git (Optional)

Keeping your **personal vault in its own separate private Git repository** fits local-first usage well:

- Notes remain plain local `.html` files (no proprietary cloud lock-in).
- Git gives version history, off-device backup, and manual multi-device sync.
- The main SEFIROT source repository ignores `/vault/`, `/obsidian-sync.json`, and `/.sefirot.lock`, so your local vault notes are never tracked by the app repo.
- SEFIROT ignores `.git/`, `.obsidian/`, `.trash/`, and `.sefirot/` inside a vault directory (indexing, file watcher, tree listing, archive export, and note/asset APIs), so initializing a private Git repo directly inside `vault/` will not interfere with SEFIROT.
- Inside a standalone private vault repo (or via **Tools > Obsidian sync > SEFIROT vault Git > Init**), keep a `.gitignore` covering:

```gitignore
.sefirot/
.obsidian/
.trash/
index.db
index.db*
settings.json
obsidian-sync.json
.sefirot.lock
*.bak
```

## 7. Syncing With an Obsidian Vault

Open **Tools > Obsidian sync...** (or run the `/api/sync/obsidian*` endpoints with `X-Vault-Token`) to sync plain `.md` notes with SEFIROT's Markdown-backed `.html` notes:

- **Configure**: Set your Obsidian vault folder path (must not overlap with your SEFIROT vault) and choose whether to also sync image/PDF assets (top-level `research/` is skipped on both sides to protect SEFIROT's internal paper records).
- **Preview first**: Run **Preview** (`dryRun: true`) before applying writes to inspect imports, exports, skipped raw HTML notes, and conflicts.
- **Conflict safety**: Sync baselines live in `obsidian-sync.json` next to `index.db` (outside both vaults). If both sides changed, a previously synced file disappeared from one side, or a raw HTML note collides with an `.md` note, neither file is overwritten.
- **GitHub-backed vaults**: The same panel shows status and manual **Init**, **Pull** (`--ff-only`), **Commit**, and **Push** buttons for both the Obsidian vault and SEFIROT's vault directory. Actions only run on a directory whose own `.git` root matches that directory, never on a parent repository.
