"use strict";

// One place decides which main view is visible, so no screen can be left half-shown
// by another one forgetting to hide itself.
const VIEW_ELEMENTS = {
  home: "#homeView",
  notes: "#workspace",
  graph: "#graphView",
  terminal: "#terminalView",
};
const VIEW_BUTTONS = { graph: "#graphOpen", terminal: "#terminalOpen" };

function showView(name) {
  if (!VIEW_ELEMENTS[name]) name = "home";
  if (state.page !== name) state.previousView = state.page;
  state.page = name;
  for (const [view, selector] of Object.entries(VIEW_ELEMENTS))
    $(selector).classList.toggle("hidden", view !== name);
  $("#documentToolbar").classList.toggle("hidden", name !== "notes");
  $("#rightSidebar").classList.toggle(
    "hidden-pane",
    !(name === "notes" && state.rightOpen),
  );
  $("#emptyState").classList.add("hidden-pane");
  for (const [view, selector] of Object.entries(VIEW_BUTTONS)) {
    const button = $(selector);
    if (!button) continue;
    button.classList.toggle("active", view === name);
    button.setAttribute("aria-current", view === name ? "page" : "false");
  }
  document.dispatchEvent(
    new CustomEvent("sefirot:view", { detail: { view: name } }),
  );
}

// Leave a full-page view such as the graph or the terminal for wherever the user came from.
async function leaveView() {
  const back =
    state.previousView && state.previousView !== state.page
      ? state.previousView
      : state.currentPath
        ? "notes"
        : "home";
  if (back === "notes" && state.currentPath) {
    showView("notes");
    applyView();
    ensurePreviewAlive();
    return;
  }
  await openHome();
}
