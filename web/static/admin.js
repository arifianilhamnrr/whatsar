(() => {
  document.querySelectorAll(".endpoint").forEach((endpoint, index) => {
    if (endpoint.tagName === "DETAILS") return;
    const head = endpoint.querySelector(":scope > .endpoint-head");
    const expandable = document.createElement("details");
    expandable.className = endpoint.className;
    if (index === 0) expandable.open = true;

    if (head) {
      const summary = document.createElement("summary");
      summary.className = head.className;
      while (head.firstChild) summary.appendChild(head.firstChild);
      expandable.appendChild(summary);
      head.remove();
    } else {
      const summary = document.createElement("summary");
      summary.className = "endpoint-head";
      const heading = endpoint.previousElementSibling;
      summary.textContent = heading?.matches("h3") ? heading.textContent : "Lihat contoh dan detail";
      expandable.appendChild(summary);
    }
    while (endpoint.firstChild) expandable.appendChild(endpoint.firstChild);
    endpoint.replaceWith(expandable);
  });

  const dialog = document.getElementById("confirm-dialog");
  if (!dialog) return;

  const title = dialog.querySelector("[data-confirm-title]");
  const message = dialog.querySelector("[data-confirm-message]");
  const confirmButton = dialog.querySelector("[data-confirm-accept]");
  const confirmedForms = new WeakSet();
  let proceed = null;

  function openConfirm(element, action) {
    title.textContent = element.dataset.confirmTitle || "Konfirmasi";
    message.textContent = element.dataset.confirm || "Lanjutkan tindakan ini?";
    confirmButton.textContent = element.dataset.confirmAction || "Lanjutkan";
    proceed = action;
    dialog.showModal();
  }

  document.body.addEventListener("htmx:confirm", (event) => {
    const element = event.detail.elt.closest("[data-confirm]");
    if (!element) return;
    event.preventDefault();
    const request = ["delete", "post", "put", "patch"].find((method) => element.hasAttribute(`hx-${method}`));
    const url = request && element.getAttribute(`hx-${request}`);
    if (!request || !url) return;
    openConfirm(element, async () => {
      const response = await fetch(url, {
        method: request.toUpperCase(),
        credentials: "same-origin",
        headers: { "HX-Request": "true" },
      });
      if (!response.ok) {
        title.textContent = "Tindakan gagal";
        message.textContent = `Server mengembalikan HTTP ${response.status}.`;
        dialog.showModal();
        return;
      }
      if (element.dataset.confirmRedirect) {
        window.location.assign(element.dataset.confirmRedirect);
        return;
      }
      const target = element.dataset.confirmRemove && element.closest(element.dataset.confirmRemove);
      if (target) target.remove();
    });
  });

  document.body.addEventListener("htmx:beforeRequest", (event) => {
    if (dialog.open && event.detail.elt.matches("[hx-trigger*='every']")) {
      event.preventDefault();
    }
  });

  document.addEventListener("submit", (event) => {
    const form = event.target;
    if (!form.matches("form[data-confirm]") || form.matches("[hx-post], [hx-put], [hx-patch], [hx-delete]")) return;
    if (confirmedForms.has(form)) {
      confirmedForms.delete(form);
      return;
    }
    event.preventDefault();
    openConfirm(form, () => {
      confirmedForms.add(form);
      form.requestSubmit();
    });
  });

  confirmButton.addEventListener("click", () => {
    const action = proceed;
    proceed = null;
    dialog.close();
    if (action) action();
  });

  dialog.addEventListener("close", () => { proceed = null; });
})();
