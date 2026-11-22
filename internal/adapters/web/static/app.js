// Minimal behaviour (no inline scripts: CSP script-src 'self').
// data-confirm="text" on a form or button asks before submitting.
document.addEventListener("submit", (e) => {
  const el = e.submitter?.closest("[data-confirm]") || e.target.closest("[data-confirm]");
  if (el && !confirm(el.dataset.confirm)) { e.preventDefault(); e.stopImmediatePropagation(); }
}, true);
// Service template editor: "add consumable row" clones the last row.
document.addEventListener("click", (e) => {
  const btn = e.target.closest("[data-add-row]");
  if (!btn) return;
  const tbody = document.querySelector(btn.dataset.addRow);
  const last = tbody?.lastElementChild;
  if (!last) return;
  const row = last.cloneNode(true);
  row.querySelectorAll("input").forEach((i) => (i.value = ""));
  row.querySelectorAll("select").forEach((s) => (s.selectedIndex = 0));
  tbody.appendChild(row);
});
document.addEventListener("click", (e) => {
  const btn = e.target.closest("[data-remove-row]");
  if (!btn) return;
  const tr = btn.closest("tr");
  if (tr && tr.parentElement.children.length > 1) tr.remove();
  else tr?.querySelectorAll("input").forEach((i) => (i.value = ""));
});
// Mobile menu: a real button with aria-expanded (keyboard and screen readers).
function setMenu(open) {
  const btn = document.querySelector(".burger");
  if (!btn) return;
  btn.setAttribute("aria-expanded", String(open));
  btn.closest(".top").classList.toggle("open", open);
}
document.addEventListener("click", (e) => {
  const btn = e.target.closest(".burger");
  if (btn) setMenu(btn.getAttribute("aria-expanded") !== "true");
});
document.addEventListener("keydown", (e) => { if (e.key === "Escape") setMenu(false); });
document.addEventListener("htmx:afterSettle", () => setMenu(false)); // close after navigation

// Requests that fail without a page to show (network down, 403/429…) — say so instead of
// silently doing nothing. Texts come from data attributes (translated server-side).
function showBanner(text) {
  let b = document.getElementById("net-banner");
  if (!b) {
    b = document.createElement("div");
    b.id = "net-banner";
    b.className = "alert banner";
    b.setAttribute("role", "alert");
    document.body.prepend(b);
  }
  b.textContent = text;
  clearTimeout(b._t);
  b._t = setTimeout(() => b.remove(), 6000);
}
document.addEventListener("htmx:sendError", () => showBanner(document.body.dataset.errNetwork));
document.addEventListener("htmx:responseError", (e) => {
  if (!e.detail.shouldSwap) showBanner(document.body.dataset.errRequest);
});
