(() => {
  // Confirm destructive steward actions if a button has data-confirm.
  document.addEventListener("click", (ev) => {
    const t = ev.target.closest("[data-confirm]");
    if (!t) return;
    if (!window.confirm(t.getAttribute("data-confirm"))) {
      ev.preventDefault();
    }
  });
})();
