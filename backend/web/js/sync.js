"use strict";

(() => {
  const overlay = $("#syncOverlay");
  if (!overlay) return;

  const vaultToken = () =>
    document.querySelector('meta[name="vault-token"]')?.content || "";

  const authHeaders = () => ({ "X-Vault-Token": vaultToken() });

  function formatGitStatus(status) {
    if (!status || !status.gitAvailable) return "git not found on PATH";
    if (status.error) return status.error;
    if (!status.isRepo) return "Not initialized as its own Git repository.";
    const parts = [`branch: ${status.branch || "HEAD"}`];
    parts.push(status.dirty ? `${status.changes} uncommitted` : "clean");
    if (status.ahead || status.behind) {
      parts.push(`ahead ${status.ahead}, behind ${status.behind}`);
    }
    if (status.remote) parts.push(status.remote);
    return parts.join(" | ");
  }

  function toggleGitButtons(target, status) {
    overlay
      .querySelectorAll(`[data-git-target="${target}"]`)
      .forEach((btn) => {
        const action = btn.dataset.gitAction;
        if (!status || !status.gitAvailable) {
          btn.disabled = true;
          return;
        }
        if (action === "init") {
          btn.disabled = !!status.isRepo;
        } else {
          btn.disabled = !status.isRepo;
        }
      });
  }

  async function refreshSyncStatus() {
    const data = await api("/api/sync/obsidian/status");
    const pathInput = $("#syncObsidianPath");
    const assetsBox = $("#syncAssets");
    const meta = $("#syncMeta");
    const obsStatus = $("#syncObsGitStatus");
    const vaultStatus = $("#syncVaultGitStatus");

    if (pathInput && document.activeElement !== pathInput) {
      pathInput.value = data.obsidianVaultPath || "";
    }
    if (assetsBox) assetsBox.checked = !!data.syncAssets;
    if (meta) {
      const parts = [];
      if (!data.obsidianVaultPath) {
        parts.push("Not configured.");
      } else if (!data.pathValid) {
        parts.push(`Invalid path: ${data.pathError || "not accessible"}`);
      } else {
        parts.push(`${data.trackedFiles || 0} tracked baseline items`);
        parts.push(
          data.lastSyncAt
            ? `last sync: ${new Date(data.lastSyncAt).toLocaleString()}`
            : "never synced",
        );
      }
      meta.textContent = parts.join(" | ");
    }
    if (obsStatus) obsStatus.textContent = formatGitStatus(data.obsidianGit);
    if (vaultStatus) vaultStatus.textContent = formatGitStatus(data.vaultGit);
    toggleGitButtons("obsidian", data.obsidianGit);
    toggleGitButtons("vault", data.vaultGit);
    return data;
  }

  function renderSyncReport(report) {
    const out = $("#syncOutput");
    if (!out) return;
    const lines = [];
    const tag = report.dryRun ? "Preview" : "Applied";
    lines.push(
      `<div><strong>${escapeHTML(tag)} (${escapeHTML(report.mode)}):</strong> ` +
        `${report.imported.length} imported, ${report.exported.length} exported, ` +
        `${report.unchanged} unchanged, ${report.conflicts.length} conflicts, ` +
        `${report.skippedRawHtml.length} raw HTML skipped, ${report.errors.length} errors.</div>`,
    );
    const listBlock = (label, items) => {
      if (!items || !items.length) return "";
      const rows = items
        .slice(0, 25)
        .map((item) => `<li>${escapeHTML(item)}</li>`)
        .join("");
      const more =
        items.length > 25 ? `<li>...and ${items.length - 25} more</li>` : "";
      return `<div class="mt-2"><div class="text-zinc-300">${escapeHTML(label)}</div><ul class="ml-4 list-disc">${rows}${more}</ul></div>`;
    };
    lines.push(listBlock("Imported into SEFIROT", report.imported));
    lines.push(listBlock("Exported to Obsidian", report.exported));
    lines.push(listBlock("Skipped raw HTML", report.skippedRawHtml));
    lines.push(
      listBlock(
        "Conflicts (left untouched)",
        (report.conflicts || []).map((c) => `${c.path}: ${c.reason}`),
      ),
    );
    lines.push(listBlock("Errors", report.errors));
    out.innerHTML = lines.join("");
  }

  let busy = false;

  function setBusy(next) {
    busy = next;
    overlay
      .querySelectorAll(
        "#syncSaveConfig, #syncPreviewBtn, #syncTwoWayBtn, #syncImportBtn, #syncExportBtn, [data-git-target][data-git-action]",
      )
      .forEach((btn) => {
        if (next) {
          btn.dataset.prevDisabled = String(btn.disabled);
          btn.disabled = true;
        } else if (btn.dataset.prevDisabled !== undefined) {
          btn.disabled = btn.dataset.prevDisabled === "true";
          delete btn.dataset.prevDisabled;
        }
      });
  }

  async function saveConfig() {
    if (busy) return;
    const pathInput = $("#syncObsidianPath");
    const assetsBox = $("#syncAssets");
    const gitOut = $("#syncGitOutput");
    setBusy(true);
    try {
      await api("/api/sync/obsidian/config", {
        method: "POST",
        headers: authHeaders(),
        body: JSON.stringify({
          obsidianVaultPath: pathInput ? pathInput.value.trim() : "",
          syncAssets: assetsBox ? !!assetsBox.checked : false,
        }),
      });
      if (gitOut) gitOut.textContent = "Configuration saved.";
    } finally {
      setBusy(false);
    }
    await refreshSyncStatus();
  }

  async function runSync(mode, dryRun) {
    if (busy) return;
    const out = $("#syncOutput");
    if (out) out.textContent = dryRun ? "Previewing..." : "Syncing...";
    setBusy(true);
    try {
      const report = await api("/api/sync/obsidian", {
        method: "POST",
        headers: authHeaders(),
        body: JSON.stringify({ mode, dryRun }),
      });
      renderSyncReport(report);
      if (!dryRun) {
        await refreshTree();
      }
    } catch (error) {
      if (out) out.textContent = error.message;
      throw error;
    } finally {
      setBusy(false);
    }
    await refreshSyncStatus();
  }

  async function runGitAction(target, action) {
    if (busy) return;
    const gitOut = $("#syncGitOutput");
    const msgInput =
      target === "obsidian" ? $("#syncObsGitMsg") : $("#syncVaultGitMsg");
    const message = msgInput ? msgInput.value.trim() : "";
    if (gitOut) gitOut.textContent = `Running git ${action} (${target})...`;
    setBusy(true);
    try {
      const res = await api("/api/sync/obsidian/git", {
        method: "POST",
        headers: authHeaders(),
        body: JSON.stringify({ target, action, message }),
      });
      if (gitOut) {
        gitOut.textContent = res.output || `git ${action} completed.`;
      }
      if (action === "commit" && msgInput) msgInput.value = "";
      if (action === "pull" && target === "vault") await refreshTree();
    } catch (error) {
      if (gitOut) gitOut.textContent = error.message;
    } finally {
      setBusy(false);
    }
    await refreshSyncStatus();
  }

  async function openSync() {
    overlay.classList.remove("hidden");
    overlay.classList.add("flex");
    const gitOut = $("#syncGitOutput");
    if (gitOut) gitOut.textContent = "";
    await refreshSyncStatus();
  }

  function closeSync() {
    overlay.classList.add("hidden");
    overlay.classList.remove("flex");
  }

  $("#syncOpen")?.addEventListener("click", () => {
    document.querySelector(".tool-menu")?.removeAttribute("open");
    openSync().catch(showError);
  });
  $("#syncClose")?.addEventListener("click", closeSync);
  overlay.addEventListener("click", (event) => {
    if (event.target === overlay) closeSync();
  });
  $("#syncSaveConfig")?.addEventListener("click", () =>
    saveConfig().catch(showError),
  );
  $("#syncPreviewBtn")?.addEventListener("click", () =>
    runSync("sync", true).catch(showError),
  );
  $("#syncTwoWayBtn")?.addEventListener("click", () =>
    runSync("sync", false).catch(showError),
  );
  $("#syncImportBtn")?.addEventListener("click", () =>
    runSync("import", false).catch(showError),
  );
  $("#syncExportBtn")?.addEventListener("click", () =>
    runSync("export", false).catch(showError),
  );
  overlay.addEventListener("click", (event) => {
    const btn = event.target.closest("[data-git-target][data-git-action]");
    if (!btn || btn.disabled) return;
    runGitAction(btn.dataset.gitTarget, btn.dataset.gitAction).catch(showError);
  });
  window.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && !overlay.classList.contains("hidden")) {
      closeSync();
    }
  });

  if (typeof paletteCommands !== "undefined") {
    paletteCommands.push([
      "Obsidian sync",
      "Sync notes with an Obsidian vault and manage vault Git repos",
      () => openSync(),
    ]);
  }
})();
