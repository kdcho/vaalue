// First-start setup wizard. Appearance choices reuse the live Settings controls in
// app.js and save at once; hotkeys and price checker choices are saved on Finish.
(() => {
  const $ = (id) => document.getElementById(id);
  const HOTKEYS = ["pc", "rt", "ho"];
  const NAMED_KEYS = { 9: "Tab", 32: "Space", 33: "PgUp", 34: "PgDn", 35: "End", 36: "Home", 45: "Insert" };

  // Chromium's keyCode is the Windows virtual key, which is what the hotkey listener compares.
  function keyName(code) {
    if ((code >= 65 && code <= 90) || (code >= 48 && code <= 57)) return String.fromCharCode(code);
    if (code >= 112 && code <= 135) return `F${code - 111}`;
    return NAMED_KEYS[code] || "";
  }

  function modifiers(ev) {
    return (ev.ctrlKey ? "Ctrl+" : "") + (ev.altKey ? "Alt+" : "") + (ev.shiftKey ? "Shift+" : "");
  }

  function create(ctx) {
    const modal = $("setup-modal");
    const steps = [...modal.querySelectorAll(".setup-step")];
    let step = 0;
    let opened = false;
    let busy = false;
    let returnFocus = null;

    const isOpen = () => !modal.classList.contains("hidden");

    function showError(msg) {
      $("setup-error").textContent = msg;
      $("setup-error").classList.toggle("hidden", !msg);
    }

    function showStep(n) {
      step = n;
      steps.forEach((s, i) => s.classList.toggle("hidden", i !== n));
      $("setup-title").textContent = steps[n].dataset.setupTitle;
      $("setup-progress").textContent = `Step ${n + 1} of ${steps.length}`;
      $("setup-back").classList.toggle("hidden", n === 0);
      $("setup-next").textContent = n === steps.length - 1 ? "Finish" : "Next";
      showError("");
      modal.querySelector(".setup-body").scrollTop = 0;
      $("setup-title").focus();
    }

    function syncHotkeyFields() {
      const ritualModOn = $("setup-mod-ritual")?.checked ?? true;
      const rtCard = $("setup-hotkey-card-ritual");
      if (rtCard) rtCard.classList.toggle("hidden", !ritualModOn);
      HOTKEYS.forEach((k) => { $(`setup-${k}-hotkey`).disabled = !$(`setup-${k}-enabled`).checked; });
    }

    function moduleEnabledInSnap(snap, id, fallback) {
      const mod = (snap?.modules || []).find((m) => m.id === id);
      return mod ? !!mod.enabled : fallback;
    }

    function open() {
      const snap = ctx.getState();
      const s = snap?.settings;
      if (!s || isOpen()) return;
      opened = true;
      const pc = s.priceCheck || {};
      const rt = s.ritual || {};
      const mktOn = moduleEnabledInSnap(snap, "market", true);
      const rtOn = moduleEnabledInSnap(snap, "ritual", rt.enabled !== false);
      $("setup-keep-dark").checked = !!s.overlayKeepDark;
      if ($("setup-mod-market")) $("setup-mod-market").checked = mktOn;
      if ($("setup-mod-ritual")) $("setup-mod-ritual").checked = rtOn;
      $("setup-pc-hotkey").value = pc.hotkey || "Ctrl+D";
      $("setup-pc-enabled").checked = pc.enabled !== false;
      $("setup-rt-hotkey").value = rt.hotkey || "F6";
      $("setup-rt-enabled").checked = rtOn;
      $("setup-ho-hotkey").value = s.hideoutHotkey || "F5";
      $("setup-ho-enabled").checked = s.hideoutHotkeyEnabled !== false;
      $("setup-overlay").checked = pc.overlayEnabled !== false;
      $("setup-status").value = pc.defaultStatus || "securable";
      // "online" is valid in config.toml but has no option here
      if (!$("setup-status").value) $("setup-status").value = "available";
      $("setup-skip").textContent = snap.setupNeeded ? "Skip setup" : "Cancel";
      syncHotkeyFields();
      returnFocus = document.activeElement;
      document.querySelector(".app").inert = true;
      modal.classList.remove("hidden");
      showStep(0);
    }

    function close() {
      modal.classList.add("hidden");
      document.querySelector(".app").inert = false;
      returnFocus?.focus?.();
    }

    function choices() {
      const ritualModOn = $("setup-mod-ritual")?.checked ?? true;
      return {
        priceCheckEnabled: $("setup-pc-enabled").checked,
        priceCheckHotkey: $("setup-pc-hotkey").value,
        marketEnabled: $("setup-mod-market")?.checked ?? true,
        ritualEnabled: ritualModOn && $("setup-rt-enabled").checked,
        ritualHotkey: $("setup-rt-hotkey").value,
        hideoutEnabled: $("setup-ho-enabled").checked,
        hideoutHotkey: $("setup-ho-hotkey").value,
        overlayEnabled: $("setup-overlay").checked,
        defaultStatus: $("setup-status").value,
      };
    }

    async function next() {
      if (busy) return;
      busy = true;
      try {
        if (step === 2) await ctx.api().CheckSetupHotkeys(choices());
        if (step < steps.length - 1) {
          showStep(step + 1);
        } else {
          const snap = await ctx.api().FinishSetup(choices());
          close();
          ctx.render(snap);
        }
      } catch (e) {
        showError(String(e?.message || e));
      } finally {
        busy = false;
      }
    }

    async function skip() {
      if (busy) return;
      close();
      if (!ctx.getState()?.setupNeeded) return;
      try {
        ctx.render(await ctx.api().SkipSetup());
      } catch (e) {
        ctx.showStatus("✗ " + e);
      }
    }

    HOTKEYS.forEach((k) => {
      const input = $(`setup-${k}-hotkey`);
      let before = "";
      input.addEventListener("focus", () => { before = input.value; });
      input.addEventListener("keydown", (ev) => {
        const mods = modifiers(ev);
        // Plain Tab still moves between the fields
        if (ev.key === "Tab" && !ev.ctrlKey && !ev.altKey) return;
        ev.preventDefault();
        ev.stopPropagation();
        if (ev.key === "Escape") {
          input.value = before;
          input.blur();
          return;
        }
        if (["Control", "Alt", "AltGraph", "Shift"].includes(ev.key)) {
          input.value = mods;
          return;
        }
        const name = ev.metaKey ? "" : keyName(ev.keyCode);
        if (!name) {
          input.value = before;
          showError("That key can't be a hotkey. Use a letter, a number, F1–F24, Insert, Home, End, PgUp or PgDn.");
          return;
        }
        before = input.value = mods + name;
        showError("");
      });
      // Only modifiers were pressed: go back to the last full hotkey
      const restore = () => { if (!input.value || input.value.endsWith("+")) input.value = before; };
      input.addEventListener("keyup", restore);
      input.addEventListener("blur", restore);
      $(`setup-${k}-enabled`).addEventListener("change", () => {
        syncHotkeyFields();
        showError("");
      });
    });

    $("setup-mod-ritual")?.addEventListener("change", (ev) => {
      $("setup-rt-enabled").checked = !!ev.target.checked;
      syncHotkeyFields();
      showError("");
    });
    modal.querySelectorAll("[data-font-choice]").forEach((btn) => {
      btn.addEventListener("click", () => ctx.saveAppearance({ fontScale: Number(btn.dataset.fontChoice) }));
    });
    $("setup-keep-dark").addEventListener("change", (ev) => ctx.saveAppearance({ overlayKeepDark: ev.target.checked }));
    $("setup-signin").addEventListener("click", () => {
      ctx.api().OpenTradeBrowser().catch((e) => showError(String(e?.message || e)));
    });
    $("setup-next").addEventListener("click", next);
    $("setup-back").addEventListener("click", () => { if (!busy) showStep(step - 1); });
    $("setup-skip").addEventListener("click", skip);
    document.addEventListener("keydown", (ev) => {
      if (isOpen() && ev.key === "Escape") skip();
    });

    return { open, openOnce: () => { if (!opened) open(); }, isOpen };
  }

  window.SetupUI = { create };
})();
