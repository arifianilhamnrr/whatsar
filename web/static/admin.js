(() => {
  const csrfToken = () => document.querySelector('meta[name="csrf-token"]')?.content || "";

  // 1. Toast helper
  function showToast(msg, type = "ok") {
    let host = document.getElementById("toast-host");
    if (!host) {
      host = document.createElement("div");
      host.id = "toast-host";
      host.className = "fixed bottom-4 right-4 z-50 flex flex-col gap-2 max-w-sm";
      host.setAttribute("aria-live", "polite");
      document.body.appendChild(host);
    }
    const el = document.createElement("div");
    const tone =
      type === "err"
        ? "border-rose-300 bg-rose-600 text-white dark:border-rose-700"
        : "border-slate-700 bg-slate-900 text-white dark:border-emerald-500/40 dark:bg-slate-800";
    el.className = `rounded-lg border px-3.5 py-2.5 text-xs font-medium shadow-lg transition-opacity duration-200 ${tone}`;
    el.textContent = msg;
    host.appendChild(el);
    setTimeout(() => {
      el.classList.add("opacity-0");
      setTimeout(() => el.remove(), 220);
    }, 2400);
  }
  window.whatsarToast = showToast;

  // 2. Dark mode 2-state toggle (system default vs opposite override)
  const metaScheme = document.querySelector('meta[name="color-scheme"]');
  const mql = window.matchMedia("(prefers-color-scheme: dark)");

  function applyTheme(stored) {
    const scheme = stored === "dark" || stored === "light" ? stored : "light dark";
    if (metaScheme) metaScheme.content = scheme;
    const isDark = scheme === "dark" || (scheme === "light dark" && mql.matches);
    document.documentElement.classList.toggle("dark", isDark);
    document.querySelectorAll("[data-theme-toggle]").forEach((btn) => {
      btn.setAttribute("aria-label", isDark ? "Ganti ke tema terang" : "Ganti ke tema gelap");
      btn.querySelector("[data-icon-sun]")?.classList.toggle("hidden", !isDark);
      btn.querySelector("[data-icon-moon]")?.classList.toggle("hidden", isDark);
    });
  }

  function safeStorageGet(k) {
    try { return localStorage.getItem(k); } catch { return null; }
  }
  function safeStorageSet(k, v) {
    try { v === null ? localStorage.removeItem(k) : localStorage.setItem(k, v); } catch {}
  }

  applyTheme(safeStorageGet("color-scheme"));
  mql.addEventListener("change", () => applyTheme(safeStorageGet("color-scheme")));
  window.addEventListener("storage", (e) => {
    if (e.key === "color-scheme") applyTheme(e.newValue);
  });

  document.addEventListener("click", (e) => {
    const toggle = e.target.closest("[data-theme-toggle]");
    if (!toggle) return;
    const currentIsDark = document.documentElement.classList.contains("dark");
    const target = currentIsDark ? "light" : "dark";
    const systemIsDark = mql.matches;
    const matchesSystem = (target === "dark") === systemIsDark;
    const next = matchesSystem ? null : target;
    safeStorageSet("color-scheme", next);
    applyTheme(next);
  });

  // 3. Mobile navigation drawer (<dialog>)
  const drawer = document.getElementById("mobile-drawer");
  if (drawer) {
    document.querySelectorAll("[data-drawer-open]").forEach((btn) => {
      btn.addEventListener("click", () => drawer.showModal());
    });
    document.querySelectorAll("[data-drawer-close]").forEach((btn) => {
      btn.addEventListener("click", () => drawer.close());
    });
    drawer.addEventListener("click", (e) => {
      const sheet = drawer.querySelector("[data-drawer-sheet]");
      if (sheet && !sheet.contains(e.target)) drawer.close();
    });
  }

  // 4. HTMX CSRF header + selection/hidden/pause-safe polling
  let pollingPaused = false;
  document.addEventListener("click", (e) => {
    const btn = e.target.closest("[data-toggle-poll]");
    if (!btn) return;
    pollingPaused = !pollingPaused;
    btn.setAttribute("aria-pressed", String(pollingPaused));
    btn.textContent = pollingPaused ? "Lanjutkan Auto-Refresh" : "Jeda Auto-Refresh";
    showToast(pollingPaused ? "Auto-refresh dijeda" : "Auto-refresh aktif");
  });

  document.body?.addEventListener("htmx:configRequest", (event) => {
    const token = csrfToken();
    if (token) event.detail.headers["X-CSRF-Token"] = token;
  });

  document.body?.addEventListener("htmx:beforeRequest", (event) => {
    const elt = event.detail.elt;
    if (!elt || !elt.matches("[hx-trigger*='every']")) return;
    const dialogOpen = !!document.querySelector("dialog[open]");
    const selectingText = (window.getSelection()?.toString() || "").trim().length > 0;
    if (pollingPaused || dialogOpen || selectingText || document.hidden) {
      event.preventDefault();
    }
  });

  // 5. Copy-to-clipboard delegation + docs code block copy buttons
  document.addEventListener("click", async (e) => {
    const btn = e.target.closest("[data-copy]");
    if (!btn) return;
    const text = btn.dataset.copyTarget
      ? document.querySelector(btn.dataset.copyTarget)?.textContent?.trim() || ""
      : btn.dataset.copy || "";
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      const prev = btn.textContent;
      if (prev && prev.trim().length <= 16) {
        btn.textContent = "Tersalin!";
        setTimeout(() => (btn.textContent = prev), 1800);
      }
      showToast(btn.dataset.copyLabel || "Disalin ke clipboard");
    } catch {
      showToast("Gagal menyalin ke clipboard", "err");
    }
  });

  document.querySelectorAll(".code-block pre").forEach((pre) => {
    const wrap = pre.parentElement;
    if (!wrap || wrap.querySelector("[data-code-copy]")) return;
    const btn = document.createElement("button");
    btn.type = "button";
    btn.dataset.codeCopy = "1";
    btn.className =
      "absolute right-2.5 top-2.5 rounded-md border border-slate-700 bg-slate-800/90 px-2 py-1 text-[11px] font-medium text-slate-300 hover:bg-slate-700 hover:text-white cursor-pointer";
    btn.textContent = "Salin";
    btn.addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText(pre.textContent || "");
        btn.textContent = "Tersalin!";
        setTimeout(() => (btn.textContent = "Salin"), 1800);
      } catch {
        showToast("Gagal menyalin kode", "err");
      }
    });
    wrap.appendChild(btn);
  });

  // 6. Password show/hide toggle
  document.addEventListener("click", (e) => {
    const btn = e.target.closest("[data-toggle-password]");
    if (!btn) return;
    const input = document.querySelector(btn.dataset.togglePassword);
    if (!input) return;
    const showing = input.type === "text";
    input.type = showing ? "password" : "text";
    btn.textContent = showing ? "Lihat" : "Sembunyikan";
  });

  // 7. Random secret generator for webhook form
  document.addEventListener("click", (e) => {
    const btn = e.target.closest("[data-gen-secret]");
    if (!btn) return;
    const target = document.querySelector(btn.dataset.genSecret);
    if (!target) return;
    const bytes = new Uint8Array(24);
    crypto.getRandomValues(bytes);
    target.value = "whsec_" + Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
    showToast("Secret acak dibuat");
  });

  // 8. Auto-open docs <details> on anchor hash
  function openHashSection() {
    if (!location.hash) return;
    const target = document.querySelector(location.hash);
    if (!target) return;
    if (target.tagName === "DETAILS") target.open = true;
    const first = target.querySelector("details.endpoint");
    if (first) first.open = true;
  }
  openHashSection();
  window.addEventListener("hashchange", openHashSection);

  // 9. Confirmation modal (<dialog id="confirm-dialog">)
  const dialog = document.getElementById("confirm-dialog");
  if (!dialog) return;

  const titleEl = dialog.querySelector("[data-confirm-title]");
  const messageEl = dialog.querySelector("[data-confirm-message]");
  const acceptBtn = dialog.querySelector("[data-confirm-accept]");
  const confirmedForms = new WeakSet();
  let proceed = null;

  function openConfirm(element, action) {
    titleEl.textContent = element.dataset.confirmTitle || "Konfirmasi";
    messageEl.textContent = element.dataset.confirm || "Lanjutkan tindakan ini?";
    acceptBtn.textContent = element.dataset.confirmAction || "Lanjutkan";
    const isDanger = element.dataset.confirmDanger !== "false";
    acceptBtn.className = isDanger ? "btn btn-danger-solid" : "btn btn-primary";
    proceed = action;
    dialog.showModal();
  }

  // Light-dismiss backdrop fallback
  let pressedOutside = false;
  const isOutside = (e) => {
    const r = dialog.getBoundingClientRect();
    return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
  };
  dialog.addEventListener("pointerdown", (e) => { pressedOutside = isOutside(e); });
  dialog.addEventListener("pointerup", (e) => { if (pressedOutside && isOutside(e)) dialog.close(); });

  document.body?.addEventListener("htmx:confirm", (event) => {
    const element = event.detail.elt.closest("[data-confirm]");
    if (!element) return;
    event.preventDefault();
    const method = ["delete", "post", "put", "patch"].find((m) => element.hasAttribute(`hx-${m}`));
    const url = method && element.getAttribute(`hx-${method}`);
    if (!method || !url) return;

    openConfirm(element, async () => {
      const response = await fetch(url, {
        method: method.toUpperCase(),
        credentials: "same-origin",
        headers: {
          "HX-Request": "true",
          "X-CSRF-Token": csrfToken(),
        },
      });
      if (response.status === 401 && response.headers.get("HX-Redirect")) {
        window.location.assign(response.headers.get("HX-Redirect"));
        return;
      }
      if (!response.ok) {
        const text = await response.text();
        showToast(text.trim() || `Gagal (HTTP ${response.status})`, "err");
        return;
      }
      if (element.dataset.confirmRedirect) {
        window.location.assign(element.dataset.confirmRedirect);
        return;
      }
      if (element.dataset.confirmReload === "true") {
        window.location.reload();
        return;
      }
      const target = element.dataset.confirmRemove && element.closest(element.dataset.confirmRemove);
      if (target) target.remove();
      if (element.dataset.confirmToast) showToast(element.dataset.confirmToast);
    });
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

  acceptBtn.addEventListener("click", () => {
    const action = proceed;
    proceed = null;
    dialog.close("accept");
    if (action) action();
  });

  dialog.addEventListener("close", () => {
    proceed = null;
    dialog.returnValue = "";
  });
})();
