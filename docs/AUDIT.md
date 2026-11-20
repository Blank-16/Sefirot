# Audit log

Findings from the engineering review of the uploaded source tree, with status.

## Fixed

| Area          | Finding                                                                                                                                                                                                                                                                         | Resolution                                                                                                   |
| ------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| Build         | Tree did not compile: undefined `summarizeDocument`/`summarizeWords`, `log` not imported in `indexing` and `main`, `rootReadDir` only in `main`, nonexistent `gmhtml.WithNodeRenderers`, unexported field access in `search.go`, undefined `errorString`, duplicate test import | Corrected; `go vet` and `go test` pass                                                                       |
| Data loss     | Note saves truncated the file before writing                                                                                                                                                                                                                                    | Atomic stage + fsync + rename (`internal/vaultfs`)                                                           |
| Data loss     | Delete removed the file and its revision history                                                                                                                                                                                                                                | Trash with 30-day retention; revisions survive deletion                                                      |
| Data loss     | 50-revision cap consumed in under a minute of autosaves                                                                                                                                                                                                                         | Snapshots coalesced to one per five minutes                                                                  |
| Integrity     | Research data existed only in SQLite and was missing from exports                                                                                                                                                                                                               | Vault-backed `record.json`, rebuilt on startup and after import                                              |
| Integrity     | Export failed on files over 32 MiB and returned a truncated 200 on error                                                                                                                                                                                                        | Built to a temp file first; 128 MiB per file                                                                 |
| Security      | Import trusted ZIP header sizes, buffered in memory, could half-apply                                                                                                                                                                                                           | Streamed, pre-validated, byte-counted, rolled back on failure                                                |
| Correctness   | `updated_at` was index time                                                                                                                                                                                                                                                     | File modification time                                                                                       |
| Correctness   | New empty Markdown notes were detected as raw HTML, so Markdown was never rendered                                                                                                                                                                                              | Source-comment pattern accepts an empty payload                                                              |
| Correctness   | Markdown mangled LaTeX (`_`, `*`, `\`)                                                                                                                                                                                                                                          | Math spans are preserved verbatim by a goldmark parser; currency such as "$5 and $10" is not treated as math |
| Frontend      | MathJax delimiters lost their backslashes; `$$` was not a display delimiter                                                                                                                                                                                                     | Fixed escaping; `$$...$$` added                                                                              |
| Frontend      | `String.replace` interpreted `$'` in injected script text                                                                                                                                                                                                                       | Function replacers                                                                                           |
| Frontend      | `/visual-system.css` had no route; the redesign stylesheet was never served                                                                                                                                                                                                     | Route added                                                                                                  |
| Frontend      | MathJax fonts blocked by CORS in the sandboxed preview                                                                                                                                                                                                                          | `/vendor/` GETs are exempt from the Origin check and send CORS headers; API stays closed to opaque origins   |
| Frontend      | MathJax loaded for every note                                                                                                                                                                                                                                                   | Loaded only in Research Mode                                                                                 |
| Frontend      | Preview scroll reset on every autosave                                                                                                                                                                                                                                          | Position reported by the preview and restored                                                                |
| Frontend      | Desktop uses a random port, so `localStorage` preferences were lost every launch                                                                                                                                                                                                | Preferences stored server-side (`/api/settings`) with browser storage as a fast cache                        |
| Frontend      | Clicking outside the terminal killed the running agent                                                                                                                                                                                                                          | Overlay hides; "End session" stops it explicitly                                                             |
| Frontend      | Split view unusable on narrow screens; edit pane did not fill height                                                                                                                                                                                                            | Split hidden below 800 px; pane layout fixed                                                                 |
| Routing       | Unknown routes returned the index page with 200                                                                                                                                                                                                                                 | 404, JSON under `/api/`                                                                                      |
| Accessibility | Dialogs had no role, label or focus handling; search and palette had no arrow-key navigation                                                                                                                                                                                    | Added                                                                                                        |
| First run     | Seed note linked to a missing note and used an off-brand palette                                                                                                                                                                                                                | Rewritten                                                                                                    |

| Schema | No migration framework; columns were added with ignored errors | Versioned migrations, transactional, with a pre-migration backup and a forced reindex when derived data changes |
| Links | Wiki-links resolved by file name only; same-named notes silently collided | Path, name, title and alias resolution; ambiguity reported, never guessed |
| Notes | Markdown notes could not carry tags, type or aliases | YAML front matter |
| Search | Notation was invisible to full-text search | `math_text` index column and query expansion |
| Research | No standard bibliography formats; no provenance | BibTeX and RIS import and export, opt-in Crossref lookup, per-record origin, verbatim original records |
| Research UI | Citations and annotations could not be removed | Remove controls, origin badges |
| Concurrency | Two processes (Windows and WSL) could open one live database | Heartbeat lock file and risky-path warnings |
| CI | No vet, race detector or browser checks | Added; browser job uploads screenshots |

| UI | Search reopened with the old query selected, harsh amber highlight and focus ring | Cursor placed without selecting, 22% brass tint, no ring |
| UI | Tools chevron sat low against its label | Flex-centred with a 1 px optical offset |
| UI | Dark theme template dropdown rendered white native options | Dark surface and ink for all select options |
| UI | Standalone HTML documents (welcome note) stayed dark in the light theme | Theme variables and base colours injected into every preview; shipped welcome note uses them and an untouched old copy is upgraded by hash |
| UI | Light theme panels depended on Tailwind utility overrides | Surfaces and borders pinned for sidebars, toolbars and home view |
| UI | Editor toolbar clipped buttons beside the preview | Toolbar wraps |
| Terminal | Script `onerror` cannot retry a failed `src`, so xterm never loaded without the bundled copy | Fresh element per candidate, bundled copy first, CDN fallback disclosed |
| Terminal | WSL profile offered (and launchable) from Linux/WSL | Hidden off Windows, refused by the server, shell default |
| Terminal | Reload ended the running session | Server-owned sessions with replay buffer, takeover and idle timeout |
| Editor | No wrap control or formatter | Wrap toggle and Prettier-based Format that cannot alter math |

| Views | Each screen showed and hid its siblings by hand, so a failure could leave a half-shown or stale view | One `showView()` controller; `openNote` runs every panel update independently and always renders the preview and view; the reading frame reports readiness and is replaced and reloaded if it stalls |
| Conflict | A save failing after an external edit blocked navigation with only Reload or Overwrite | Keep both: your edits are saved as a sibling note and the disk version is loaded |
| Terminal | A modal that felt bolted on, reached through Tools | Main view with its own header button and a running indicator |
| Graph | Static ring layout in SVG, full redraw on every pointer move, permanent side column | Canvas, Barnes-Hut force layout, hover isolation, filters and forces panel, local graph, keyboard access |
| Agents | Master prompt told agents to hand-write HTML files | Rewritten guide, raw-Markdown write endpoint, upgrade of untouched old guides |

## Open

- Ambiguous wiki-links draw no graph edge until the author disambiguates them.
- Research workspace: no in-app PDF reader, annotations are manual page and quote records, no claims/evidence ledger, no equation-level provenance.
- No in-app AI assistant; "summaries" are deterministic word truncations.
- Graph layout runs on the main thread (fine to a few thousand notes; a worker and community colouring are planned).
- Tailwind zinc utilities are re-themed through `!important` overrides in `visual-system.css`.
- Polling every 7 seconds walks the vault tree.
- `go.sum` is not committed (CI warns).
- No Python/SymPy execution layer.
- Windows rename-over-open-file behaviour, WSL/Windows shared-database locking, desktop packaging and updates are unverified.

The plan for every open item is in `docs/LIMITATIONS_PLAN.md`.
