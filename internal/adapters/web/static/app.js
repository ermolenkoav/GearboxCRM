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
// Close the mobile menu after navigation.
document.addEventListener("htmx:afterSettle", () => {
  const t = document.getElementById("menu-toggle");
  if (t) t.checked = false;
});
