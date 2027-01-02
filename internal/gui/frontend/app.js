(() => {
  const api = () => window.go.gui.App;
  const $ = (id) => document.getElementById(id);

  let state = null;
  let ext = null;
  let extScriptLoaded = "";
  let setupUI = null;
  let activeTab = "pricecheck";
  let initialTabChosen = false;
  let activeSettingsSec = "general";
  let logOpen = false;
  let logSource = "local";
  let logTimer = null;
  let logLoading = false;
  let tradeRatesBusy = false;
  let settingsDirty = false;
  let pendingTheme = "dark";
  let pendingStyle = "vaal";
  let pendingGlassBackdrop = "acrylic";

  // Market Discovery tab state (lazy-loaded on first open)
  let marketData = null;
  let marketLoading = false;
  let marketCat = "all";
  let marketSort = { key: "price", dir: "desc" };
  let selectedUniqueId = null;
  let basesGroup = "all";

  // Price Checker workbench + session history state
  let pcUI = null;
  let pcHistory = { entries: [], totalDiv: 0, totalChaos: 0, totalItems: 0 };
  let activeHistoryId = null;
  let pcHasLoadedItem = false;

  // --- Shared Formatters (reused from PriceCheckUI where shared with overlay) ---
  const { esc, highlightNumbers, rarityClass } = window.PriceCheckUI;

  function fmtInt(n) {
    return Math.round(Number(n) || 0).toLocaleString("en-US");
  }

  function fmtChaosShort(c) {
    const v = Math.round(Number(c) || 0);
    if (v >= 10000) return `${(v / 1000).toFixed(1)}k c`;
    return `${v.toLocaleString("en-US")}c`;
  }

  function ago(unixMs) {
    if (!unixMs) return "—";
    const sec = Math.max(0, Math.floor((Date.now() - unixMs) / 1000));
    if (sec < 60) return `${sec}s ago`;
    if (sec < 3600) return `${Math.floor(sec / 60)}m ago`;
    return `${Math.floor(sec / 3600)}h ago`;
  }

  function fmtTime(unixMs) {
    if (!unixMs) return "";
    const d = new Date(unixMs);
    return d.toTimeString().slice(0, 8);
  }

  function hasExt() {
    return !!ext;
  }

  function isModuleEnabled(id) {
    const mod = (state?.modules || []).find((m) => m.id === id);
    return mod ? !!mod.enabled : true;
  }

  function buildFlavorLabel() {
    return state?.buildFlavor === "core" ? "Core" : "All-in-One";
  }

  function loadExtensionScript(scriptName) {
    if (!scriptName || extScriptLoaded === scriptName) return Promise.resolve();
    extScriptLoaded = scriptName;
    return new Promise((resolve) => {
      const s = document.createElement("script");
      s.src = scriptName;
      s.onload = () => resolve();
      s.onerror = () => resolve();
      document.body.appendChild(s);
    });
  }

  function createExtHost() {
    return {
      api,
      getState: () => state,
      render: (snap) => render(snap),
      showStatus,
      esc,
      ago,
      fmtTime,
      rarityClass,
      highlightNumbers,
      getLogSource: () => logSource,
      setLogSource: (src) => { logSource = src; },
      bindDynamicTabs,
      bindDynamicSettingsInputs,
      bindDynamicLogTabs,
    };
  }

  window.VaalueExt = {
    register(extension) {
      if (!extension || ext) return;
      ext = extension;
      if (typeof ext.mount === "function") {
        ext.mount(createExtHost());
      }
    },
  };

  // --- Theme & Typography ---
  const sunSVG = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="4.5"/><path d="M12 2v2.4M12 19.6V22M4.93 4.93l1.7 1.7M17.37 17.37l1.7 1.7M2 12h2.4M19.6 12H22M4.93 19.07l1.7-1.7M17.37 6.63l1.7-1.7"/></svg>`;
  const moonSVG = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 12.79A9 9 0 1 1 11.21 3a7 7 0 0 0 9.79 9.79z"/></svg>`;

  function applyTheme(theme) {
    const t = theme === "light" ? "light" : "dark";
    const changed = document.documentElement.dataset.theme !== t || pendingTheme !== t;
    pendingTheme = t;
    document.documentElement.dataset.theme = t;
    localStorage.setItem("vaalue.theme", t);

    const btn = $("btn-theme");
    if (btn) {
      btn.innerHTML = t === "light" ? moonSVG : sunSVG;
      const lbl = t === "light" ? "Switch to Dark mode" : "Switch to Light mode";
      btn.title = lbl;
      btn.setAttribute("aria-label", lbl);
    }
    document.querySelectorAll(".theme-seg-btn").forEach((b) => {
      const isMatch = b.dataset.themeChoice === t;
      b.classList.toggle("active", isMatch);
      b.setAttribute("aria-checked", String(isMatch));
    });
    const keepDarkRow = $("overlay-keep-dark-row");
    if (keepDarkRow) {
      keepDarkRow.classList.toggle("hidden", t !== "light");
    }
    $("setup-keep-dark-row")?.classList.toggle("hidden", t !== "light");
    if (changed && pcUI && pcUI.refreshTheme) pcUI.refreshTheme();
  }

  const VALID_STYLES = new Set(["vaal", "poe2", "apple", "clean"]);
  const VALID_GLASS_BACKDROPS = new Set(["acrylic", "studio"]);

  function applyUIStyle(style) {
    const normalized = style === "glass" ? "apple" : style;
    const st = VALID_STYLES.has(normalized) ? normalized : "vaal";
    const changed = document.documentElement.dataset.style !== st || pendingStyle !== st;
    pendingStyle = st;
    document.documentElement.dataset.style = st;
    localStorage.setItem("vaalue.style", st);
    document.querySelectorAll("[data-style-choice]").forEach((b) => {
      const isMatch = b.dataset.styleChoice === st;
      b.classList.toggle("active", isMatch);
      b.setAttribute("aria-checked", String(isMatch));
    });
    const glassRow = $("glass-backdrop-row");
    if (glassRow) {
      glassRow.classList.toggle("hidden", st !== "apple");
    }
    if (changed && pcUI && pcUI.refreshTheme) pcUI.refreshTheme();
  }

  function applyGlassBackdrop(mode) {
    const bd = VALID_GLASS_BACKDROPS.has(mode) ? mode : "acrylic";
    pendingGlassBackdrop = bd;
    document.documentElement.dataset.glassBackdrop = bd;
    localStorage.setItem("vaalue.glassBackdrop", bd);
    document.querySelectorAll(".glass-backdrop-btn").forEach((b) => {
      const isMatch = b.dataset.glassChoice === bd;
      b.classList.toggle("active", isMatch);
      b.setAttribute("aria-checked", String(isMatch));
    });
  }

  function applyFontScale(pct) {
    const clamped = Math.max(85, Math.min(150, parseInt(pct, 10) || 100));
    document.documentElement.style.zoom = String(clamped / 100);
    document.querySelectorAll("[data-font-choice]").forEach((b) => {
      const isMatch = Number(b.dataset.fontChoice) === clamped;
      b.classList.toggle("active", isMatch);
      b.setAttribute("aria-checked", String(isMatch));
    });
  }

  function setSettingsDirty(dirty) {
    settingsDirty = !!dirty;
    $("settings-dirty-pill")?.classList.toggle("hidden", !settingsDirty);
    $("btn-discard-settings")?.classList.toggle("hidden", !settingsDirty);
    $("settings-clean-hint")?.classList.toggle("hidden", settingsDirty);
    document.querySelector(".settings-footer")?.classList.toggle("is-dirty", settingsDirty);
  }

  function switchSettingsSection(sec) {
    activeSettingsSec = sec || "general";
    document.querySelectorAll(".settings-nav-btn").forEach((b) => {
      const isAct = b.dataset.sec === activeSettingsSec;
      b.classList.toggle("active", isAct);
      b.setAttribute("aria-current", String(isAct));
    });
    document.querySelectorAll(".settings-section").forEach((s) => {
      s.classList.toggle("active", s.id === `settings-sec-${activeSettingsSec}`);
    });
  }

  function effectiveRateLimitAccount() {
    if (ext && typeof ext.effectiveAccount === "function") {
      return ext.effectiveAccount(activeTab);
    }
    return "main";
  }

  function refreshTopbarRateLimits() {
    if (!state) return;
    const acct = effectiveRateLimitAccount();
    const rls = (ext && typeof ext.getRateLimits === "function")
      ? ext.getRateLimits(acct)
      : (state.rateLimits || []);
    renderRateLimits(rls, acct);
  }

  function switchTab(tab) {
    if (!tab) return;
    if (tab === "market" && !isModuleEnabled("market")) {
      tab = "pricecheck";
    }
    if (!document.getElementById(`view-${tab}`)) {
      tab = "pricecheck";
    }
    activeTab = tab;
    document.querySelectorAll(".tab[data-tab]").forEach((t) => {
      const isAct = t.dataset.tab === tab;
      t.classList.toggle("active", isAct);
      t.setAttribute("aria-selected", String(isAct));
    });
    document.querySelectorAll(".view").forEach((v) => v.classList.toggle("active", v.id === `view-${tab}`));
    updateRatesVisibility();
    refreshTopbarRateLimits();
    if (tab === "settings") {
      if (!settingsDirty) {
        populateSettings();
      }
    } else if (tab === "market" && isModuleEnabled("market") && !marketData && !marketLoading) {
      loadMarket(false);
    } else if (tab === "pricecheck") {
      api().GetPriceCheckHistory().then((hist) => {
        renderPriceCheckHistory(hist);
        maybeAutoLoadLastHistory(hist);
      }).catch(() => {});
    }
  }

  function applyModuleVisibility() {
    const marketOn = isModuleEnabled("market");
    const ritualOn = isModuleEnabled("ritual");

    const mktTab = $("tab-market");
    if (mktTab) mktTab.classList.toggle("hidden", !marketOn);
    if (!marketOn && activeTab === "market") {
      switchTab("pricecheck");
    }

    const rtNav = $("nav-sec-ritual");
    if (rtNav) rtNav.classList.toggle("hidden", !ritualOn);
    const rtHkCard = $("hotkey-card-ritual");
    if (rtHkCard) rtHkCard.classList.toggle("hidden", !ritualOn);
    const rtHelpRow = $("help-row-ritual");
    if (rtHelpRow) rtHelpRow.classList.toggle("hidden", !ritualOn);
    if (!ritualOn && activeSettingsSec === "ritual") {
      switchSettingsSection("general");
    }
  }

  const pendingModuleToggles = new Map();

  function renderModulesListInto(container) {
    if (!container || !state) return;
    const mods = state.modules || [];
    container.innerHTML = mods.map((m) => {
      const effectiveOn = pendingModuleToggles.has(m.id) ? pendingModuleToggles.get(m.id) : !!m.enabled;
      const busy = pendingModuleToggles.has(m.id);
      const ctrl = m.core
        ? `<span class="module-core-tag">Always on</span>`
        : `<input type="checkbox" class="switch-input module-toggle" data-mod-id="${esc(m.id)}" aria-label="${esc(`Enable ${m.name}`)}" ${effectiveOn ? "checked" : ""} ${busy ? "disabled" : ""} />`;
      const coreBadge = m.core ? `<span class="badge badge-dim">Core</span>` : "";
      return `
        <div class="module-card ${m.core ? "is-core" : ""}">
          <div class="module-card-info">
            <div class="module-card-head">
              <span class="module-card-name">${esc(m.name)}</span>
              ${coreBadge}
            </div>
            <div class="field-hint">${esc(m.description)}</div>
            ${m.resourceNote ? `<div class="module-resource-note">${esc(m.resourceNote)}</div>` : ""}
          </div>
          ${ctrl}
        </div>
      `;
    }).join("");
    container.querySelectorAll(".module-toggle").forEach((chk) => {
      chk.addEventListener("change", async (ev) => {
        const id = ev.target.dataset.modId;
        const next = !!ev.target.checked;
        pendingModuleToggles.set(id, next);
        ev.target.disabled = true;
        try {
          const snap = await api().SetModuleEnabled(id, next);
          pendingModuleToggles.delete(id);
          render(snap);
          if (id === "ritual" && $("set-rt-enabled")) {
            $("set-rt-enabled").checked = isModuleEnabled("ritual");
          }
        } catch (e) {
          pendingModuleToggles.delete(id);
          renderModulesUI();
          showStatus("✗ " + e);
        }
      });
    });
  }

  function renderModulesUI() {
    const flavor = buildFlavorLabel();
    const setFlavor = $("settings-build-flavor");
    if (setFlavor) setFlavor.textContent = `${flavor} · Applies live`;
    const modFlavor = $("modules-modal-flavor");
    if (modFlavor) modFlavor.textContent = flavor;
    renderModulesListInto($("settings-modules-list"));
    renderModulesListInto($("modal-modules-list"));
  }

  function toggleModulesModal(force) {
    const el = $("modules-modal");
    if (!el) return;
    const open = typeof force === "boolean" ? force : el.classList.contains("hidden");
    el.classList.toggle("hidden", !open);
    if (open) renderModulesUI();
  }

  function applyBuildCapabilities() {
    applyModuleVisibility();
    if (!initialTabChosen) {
      initialTabChosen = true;
      switchTab((ext && ext.defaultTab) || "pricecheck");
    }
  }

  // --- Main Render Cycle ---
  function render(snap) {
    if (!snap) return;
    snap.searches = Array.isArray(snap.searches) ? snap.searches : [];
    snap.feed = Array.isArray(snap.feed) ? snap.feed : [];
    state = snap;

    applyBuildCapabilities();
    renderGlobalHeader();
    refreshTopbarRateLimits();
    renderRates();
    renderModulesUI();

    if (ext && typeof ext.onState === "function") {
      ext.onState(snap);
    }

    renderStatus();
    if (!settingsDirty && state.settings) {
      applyUIStyle(state.settings.uiStyle || "vaal");
      applyGlassBackdrop(state.settings.uiGlassBackdrop || "acrylic");
      applyTheme(state.settings.theme || "dark");
      if (state.settings.fontScale) applyFontScale(state.settings.fontScale);
      populateSettings();
    }
    if (pcUI && state.settings?.priceCheck) {
      pcUI.setSettings({ ...state.settings.priceCheck, watchEnabled: !!(ext && ext.watchEnabled) });
      const pc = state.settings.priceCheck;
      const hk = pc.hotkey || "Ctrl+D";
      const hkDisp = pc.enabled === false ? "Off" : hk;
      if ($("pc-hotkey-hint")) $("pc-hotkey-hint").textContent = hkDisp;
      if ($("help-pc-hotkey")) $("help-pc-hotkey").textContent = hkDisp;
      if ($("pc-sec-hk-badge")) $("pc-sec-hk-badge").textContent = hkDisp;
    }
    if (state.settings?.ritual) {
      const rt = state.settings.ritual;
      const rtDisp = (!isModuleEnabled("ritual") || rt.enabled === false) ? "Off" : (rt.hotkey || "F6");
      if ($("help-ritual-hotkey")) $("help-ritual-hotkey").textContent = rtDisp;
      if ($("rt-sec-hk-badge")) $("rt-sec-hk-badge").textContent = rtDisp;
    }
    if ($("help-hideout-hotkey") && state.settings) {
      $("help-hideout-hotkey").textContent = state.settings.hideoutHotkeyEnabled === false
        ? "Off"
        : (state.settings.hideoutHotkey || "F5");
    }
    maybeStartSetup();
  }

  // First start: open the setup wizard once the splash is out of the way.
  function maybeStartSetup() {
    if (state?.setupNeeded && setupUI && !$("vaal-splash")) setupUI.openOnce();
  }

  function renderGlobalHeader() {
    const openBtn = $("btn-log-open");
    if (openBtn) openBtn.classList.toggle("hidden", logSource !== "local");

    // Auth / Trade Verification Banner
    const banner = $("auth-banner");
    const extAuth = (ext && typeof ext.getAuthBanner === "function") ? ext.getAuthBanner(state) : null;
    const expired = extAuth ? !!extAuth.expired : !!state.tradeAuthNeeded;
    if (banner) {
      banner.classList.toggle("hidden", !expired);
      const bannerSpan = banner.querySelector("span");
      if (bannerSpan && expired) {
        bannerSpan.textContent = extAuth
          ? extAuth.text
          : "⚠ Trade site verification needed — open the built-in Trade Browser to complete a check or sign in.";
      }
    }

    // Public Trade Browser session pill & buttons
    const sessPill = $("trade-session-pill");
    if (sessPill) {
      const signedIn = !!state.tradeSignedIn;
      sessPill.classList.toggle("is-safe", signedIn);
      sessPill.textContent = signedIn ? "Signed In (Account Limits)" : "Public Guest Mode";
    }
    const btnTB = $("btn-trade-browser");
    if (btnTB) {
      btnTB.textContent = state.tradeSignedIn ? "Open Trade Browser" : "Sign in to Path of Exile";
    }
    const btnSignOut = $("btn-trade-signout");
    if (btnSignOut) {
      btnSignOut.classList.toggle("hidden", !state.tradeSignedIn);
    }
  }

  function fmtRate(v) {
    if (!v || v <= 0) return "—";
    if (v >= 100) return fmtInt(v);
    if (v >= 1) return v.toFixed(1);
    return v.toFixed(2);
  }

  function rateIcon(url, alt) {
    if (!url) return "";
    return `<img class="rate-icon" src="${esc(url)}" alt="${esc(alt)}" />`;
  }

  function updateRatesVisibility() {
    const bar = $("rates-bar");
    if (!bar) return;
    bar.classList.toggle("hidden", activeTab === "settings");
  }

  function renderRates() {
    updateRatesVisibility();
    const wrap = $("rates-items");
    if (wrap) {
      const r = state?.rates;
      if (!r || (!r.exaltPerDiv && !r.chaosPerDiv && !r.exaltPerChaos)) {
        wrap.innerHTML = `<span class="rates-tag">In-Game</span><span class="rates-loading">Loading exchange rates…</span>`;
      } else {
        const divParts = [];
        if (r.exaltPerDiv > 0) {
          divParts.push(`<span class="rate-pair">${rateIcon(r.exaltIcon, "Exalted Orb")}${esc(fmtRate(r.exaltPerDiv))} ex</span>`);
        }
        if (r.chaosPerDiv > 0) {
          divParts.push(`<span class="rate-pair">${rateIcon(r.chaosIcon, "Chaos Orb")}${esc(fmtRate(r.chaosPerDiv))} c</span>`);
        }

        const groups = [];
        if (divParts.length > 0) {
          const rangeBits = [];
          if (r.divExRange) rangeBits.push(`${r.divExRange} ex`);
          if (r.divChaosRange) rangeBits.push(`${r.divChaosRange} c`);
          if (r.divChanceRange) rangeBits.push(`${r.divChanceRange} chance`);
          const chanceBit = r.chancePerDiv > 0 ? ` · ${r.chancePerDiv.toFixed(2)} Chance` : "";
          const divTitle = `1 Divine Orb ≈ ${r.exaltPerDiv.toFixed(2)} Exalted · ${r.chaosPerDiv.toFixed(2)} Chaos${chanceBit}` +
            (rangeBits.length ? ` (range: ${rangeBits.join(" · ")})` : "");
          groups.push(
            `<span class="rate-group" title="${esc(divTitle)}">` +
              `<span class="rate-base">${rateIcon(r.divineIcon, "Divine Orb")}1 Div</span>` +
              `<span class="rate-eq">=</span>` +
              divParts.join(`<span class="rate-dot">·</span>`) +
            `</span>`
          );
        }

        if (r.exaltPerChaos > 0) {
          const chaosTitle = `1 Chaos Orb ≈ ${r.exaltPerChaos.toFixed(2)} Exalted Orbs` +
            (r.chaosExRange ? ` (range: ${r.chaosExRange} ex)` : "");
          groups.push(
            `<span class="rate-group" title="${esc(chaosTitle)}">` +
              `<span class="rate-base">${rateIcon(r.chaosIcon, "Chaos Orb")}1 Chaos</span>` +
              `<span class="rate-eq">=</span>` +
              `<span class="rate-pair">${rateIcon(r.exaltIcon, "Exalted Orb")}${esc(fmtRate(r.exaltPerChaos))} ex</span>` +
            `</span>`
          );
        }

        const tag = `<span class="rates-tag" title="Official in-game Currency Exchange (hourly digest)">In-Game</span>`;
        let metaHtml = "";
        const tsMs = r.digestHourMs || r.fetchedAtMs;
        if (tsMs) {
          const d = new Date(tsMs);
          const timeText = d.toTimeString().slice(0, 5);
          const srcText = r.source === "web.poecdn.com"
            ? "web.poecdn.com hourly Currency Exchange digest (auto-updates once per hour)"
            : `${r.source || "poe2scout.com"} (fallback)`;
          const leagueBit = r.league ? `${r.league} · ` : "";
          metaHtml = `<span class="rates-meta" title="${esc(`${leagueBit}Source: ${srcText}`)}">${esc(timeText)}</span>`;
        }
        wrap.innerHTML = tag + groups.join(`<span class="rate-sep"></span>`) + metaHtml;
      }
    }

    renderTradeSiteRates();
  }

  function renderTradeSiteRates() {
    const wrap = $("trade-rates-items");
    const meta = $("trade-rates-meta");
    const btn = $("btn-trade-rates-refresh");
    if (!wrap || !meta) return;

    const busy = tradeRatesBusy || !!state?.tradeRatesLoading;
    if (btn) {
      btn.disabled = busy;
      btn.classList.toggle("spinning", busy);
    }

    const r = state?.rates;
    const ts = state?.tradeSiteRates;
    const tag = `<span class="rates-tag" title="Measured directly from pathofexile2.com/api/trade/search (Exalted Orb Equivalent)">Trade Site</span>`;

    if (busy) {
      wrap.innerHTML = `${tag}<span class="rates-loading">checking…</span>`;
      meta.textContent = "";
      return;
    }
    if (!ts || (!ts.divine && !ts.chaos)) {
      wrap.innerHTML = `${tag}<span class="rates-loading">not checked</span>`;
      meta.textContent = "";
      return;
    }

    const groups = [];
    const divParts = [];
    let divChaosDerived = 0;
    if (ts.divine && ts.divine.value > 0) {
      divParts.push(`<span class="rate-pair">${rateIcon(r?.exaltIcon, "Exalted Orb")}${esc(fmtRate(ts.divine.value))} ex</span>`);
      if (ts.chaos && ts.chaos.value > 0) {
        divChaosDerived = ts.divine.value / ts.chaos.value;
        divParts.push(`<span class="rate-pair">${rateIcon(r?.chaosIcon, "Chaos Orb")}${esc(fmtRate(divChaosDerived))} c</span>`);
      }
      const chaosBit = divChaosDerived > 0 ? ` · ${divChaosDerived.toFixed(2)} Chaos (derived from div÷chaos)` : "";
      const title = `Trade site 1 Divine ≈ ${ts.divine.value.toFixed(1)} Exalted Equivalent (bounds: ${ts.divine.low}–${ts.divine.high} ex)${chaosBit}`;
      groups.push(
        `<span class="rate-group" title="${esc(title)}">` +
          `<span class="rate-base">${rateIcon(r?.divineIcon, "Divine Orb")}1 Div</span>` +
          `<span class="rate-eq">=</span>` +
          divParts.join(`<span class="rate-dot">·</span>`) +
        `</span>`
      );
    }
    if (ts.chaos && ts.chaos.value > 0) {
      const title = `Trade site 1 Chaos ≈ ${ts.chaos.value.toFixed(2)} Exalted Equivalent (bounds: ${ts.chaos.low}–${ts.chaos.high} ex)`;
      groups.push(
        `<span class="rate-group" title="${esc(title)}">` +
          `<span class="rate-base">${rateIcon(r?.chaosIcon, "Chaos Orb")}1 Chaos</span>` +
          `<span class="rate-eq">=</span>` +
          `<span class="rate-pair">${rateIcon(r?.exaltIcon, "Exalted Orb")}${esc(fmtRate(ts.chaos.value))} ex</span>` +
        `</span>`
      );
    }
    wrap.innerHTML = tag + groups.join(`<span class="rate-sep"></span>`);

    if (ts.checkedAtMs) {
      const d = new Date(ts.checkedAtMs);
      meta.textContent = d.toTimeString().slice(0, 5);
      meta.title = `${ts.league ? ts.league + " · " : ""}Measured on demand against pathofexile2.com at ${d.toLocaleTimeString()}`;
    } else {
      meta.textContent = "";
    }
  }

  async function refreshTradeSiteRatesNow() {
    if (tradeRatesBusy || state?.tradeRatesLoading) return;
    tradeRatesBusy = true;
    renderTradeSiteRates();
    try {
      const res = await api().RefreshTradeSiteRates();
      if (state && res) {
        state.tradeSiteRates = res;
        if (ext && typeof ext.onTradeRatesUpdated === "function") ext.onTradeRatesUpdated();
      }
    } catch (e) {
      showStatus("✗ Failed to check trade-site rates: " + e);
    } finally {
      tradeRatesBusy = false;
      renderTradeSiteRates();
    }
  }

  function applyDebugMode(enabled) {
    const on = !!enabled;
    const dbgBox = $("debug-tools-box");
    if (dbgBox) dbgBox.classList.toggle("hidden", !on);
    const logBtn = $("btn-toggle-log");
    if (logBtn) logBtn.classList.toggle("hidden", !on);
    if (!on) {
      if (logOpen) setLogDrawerOpen(false);
      const pop = $("rl-popover");
      const btn = $("btn-rate-limits");
      if (pop) pop.classList.add("hidden");
      if (btn) btn.setAttribute("aria-expanded", "false");
    }
  }

  function renderStatus() {
    const el = $("status-text");
    const msg = state.status || "";
    if (el) {
      el.textContent = msg;
      el.className = "status-text";
      if (msg.startsWith("✓") || msg.startsWith("⚡")) el.classList.add("ok");
      else if (msg.startsWith("⏸")) el.classList.add("warn");
      else if (msg.startsWith("✗")) el.classList.add("err");
    }
    const pills = $("status-pills");
    if (pills) {
      const chips = (ext && typeof ext.getStatusChips === "function")
        ? ext.getStatusChips(state)
        : [];
      pills.innerHTML = chips.join("");
    }
    const dbgOn = $("set-debug-mode") && settingsDirty
      ? $("set-debug-mode").checked
      : !!state?.settings?.showLogButton;
    applyDebugMode(dbgOn);
  }

  function showStatus(msg) {
    if (state) state.status = msg;
    renderStatus();
  }

  // --- Settings ---
  function populateSettings() {
    const s = state?.settings;
    if (!s) return;

    applyUIStyle(s.uiStyle || "vaal");
    applyGlassBackdrop(s.uiGlassBackdrop || "acrylic");
    applyTheme(s.theme || "dark");
    if ($("set-overlay-keep-dark")) $("set-overlay-keep-dark").checked = !!s.overlayKeepDark;
    if ($("set-debug-mode")) $("set-debug-mode").checked = !!s.showLogButton;
    applyDebugMode(!!s.showLogButton);
    if ($("set-hideout-hk-enabled")) $("set-hideout-hk-enabled").checked = s.hideoutHotkeyEnabled !== false;
    if ($("set-hideout-hk")) $("set-hideout-hk").value = s.hideoutHotkey || "F5";
    const fontScale = s.fontScale || 100;
    if ($("set-font-scale")) {
      $("set-font-scale").value = fontScale;
      $("set-font-scale-val").textContent = `${fontScale}%`;
    }
    if ($("set-editor")) $("set-editor").value = s.editor || "";

    const pc = s.priceCheck || {};
    if ($("set-pc-enabled")) {
      $("set-pc-enabled").checked = pc.enabled !== false;
      $("set-pc-overlay").checked = pc.overlayEnabled !== false;
      $("set-pc-hotkey").value = pc.hotkey || "Ctrl+D";
      $("set-pc-status").value = pc.defaultStatus || "securable";
      $("set-pc-tol").value = pc.rollTolerancePct ?? 15;
      $("set-pc-autosearch").checked = pc.autoSearch !== false;
      $("set-pc-norm-q20").checked = pc.normalizeQuality !== false;
      $("set-pc-restore-clip").checked = pc.restoreClipboard !== false;
      $("set-pc-save-hist").checked = pc.saveHistory !== false;
    }
    const td = state?.tradeData;
    const tdEl = $("set-td-status");
    if (tdEl && td) {
      tdEl.textContent = `GGG stats: ${fmtInt(td.statCount || 0)} (${td.source || "builtin"})`;
    }

    const rt = s.ritual || {};
    if ($("set-rt-enabled")) {
      $("set-rt-enabled").checked = rt.enabled !== false;
      $("set-rt-auto").checked = !!rt.autoDetect;
      $("set-rt-hotkey").value = rt.hotkey || "F6";
      $("set-rt-dim-enabled").checked = rt.dimEnabled !== false;
      $("set-rt-dim-below").value = rt.dimBelowEx ?? 10;
    }
    const rtSt = state?.ritual;
    const rtEl = $("set-rt-status");
    if (rtEl && rtSt) {
      if (rtSt.loading) {
        rtEl.textContent = "Ritual catalog: syncing icons & prices…";
      } else if (rtSt.iconCount > 0) {
        rtEl.textContent = `Ritual catalog: ${fmtInt(rtSt.itemCount || 0)} items · ${fmtInt(rtSt.iconCount)} icons (${rtSt.league || "active"})`;
      } else if (rtSt.lastError) {
        rtEl.textContent = `Ritual catalog error: ${rtSt.lastError}`;
      } else {
        rtEl.textContent = "Ritual catalog: not synced yet (auto-downloads on first scan)";
      }
    }

    if (ext && typeof ext.onPopulateSettings === "function") {
      ext.onPopulateSettings(s, state);
    }
  }

  // --- Rate-Limit HUD & Price Checker Tab ---
  function renderRateLimits(policies, acctScope) {
    const pill = $("btn-rate-limits");
    const pop = $("rl-popover");
    if (!pill || !window.PriceCheckUI) return;
    const effAcct = acctScope || effectiveRateLimitAccount();
    const showScope = !!(ext && typeof ext.hasMultipleAccounts === "function" && ext.hasMultipleAccounts());
    const scopeLbl = "";
    const sum = window.PriceCheckUI.summarizeRateLimitPill(policies, scopeLbl);
    pill.textContent = sum.text;
    pill.className = `pill pill-btn rl-pill ${sum.cls}`;
    if (pop) window.PriceCheckUI.renderRateLimitPopover(pop, policies, scopeLbl);
    if (pcUI && effAcct === "main") pcUI.setRateLimits(policies);
  }

  function renderPriceCheckHistory(hist) {
    if (!hist) return;
    pcHistory = hist;
    const cnt = $("pc-hist-count");
    if (cnt) cnt.textContent = String(hist.totalItems || 0);

    const listEl = $("pc-history-list");
    if (!listEl) return;
    const entries = hist.entries || [];
    if (entries.length === 0) {
      listEl.innerHTML = `<div class="empty-state">Checked items appear here for quick re-inspection.</div>`;
      return;
    }

    // Two-line card: full item name on line 1, class + age on line 2, hover-only delete.
    listEl.innerHTML = entries.map((e) => `
      <div class="pc-hist-item ${e.id === activeHistoryId ? "active" : ""}" tabindex="0" role="button" data-hid="${esc(e.id)}">
        <div class="pc-hist-top">
          <div class="pc-hist-name ${rarityClass(e.rarity)}" title="${esc(e.displayName || e.baseType)}">${esc(e.displayName || e.baseType)}</div>
          <button type="button" class="pc-hist-del" data-del-hid="${esc(e.id)}" aria-label="${esc(`Remove ${e.displayName || e.baseType} from history`)}" title="Remove from session">✕</button>
        </div>
        <div class="pc-hist-bottom">
          <div class="pc-hist-meta">
            <span>${esc(e.itemClass || "")}</span>
            <span>·</span>
            <span>${ago(e.checkedAtMs)}</span>
          </div>
        </div>
      </div>
    `).join("");
  }

  function maybeAutoLoadLastHistory(hist) {
    if (pcHasLoadedItem || !hist || !Array.isArray(hist.entries) || hist.entries.length === 0) return;
    const latest = hist.entries[0];
    if (!latest || !latest.rawClipboard) return;
    activeHistoryId = latest.id;
    renderPriceCheckHistory(hist);
    // Load filters immediately with 0 API calls so the right pane isn't blank.
    priceCheckRawText(latest.rawClipboard, false);
  }

  async function priceCheckRawText(raw, autoRun) {
    try {
      const prep = await api().PriceCheckClipboard(raw || "");
      if (pcUI) {
        pcHasLoadedItem = true;
        const isUnique = (prep?.spec?.item?.rarity || "").trim().toLowerCase() === "unique";
        const shouldSearch = autoRun === true || (autoRun === "unique" && isUnique);
        pcUI.loadPrepared(prep, shouldSearch);
      }
    } catch (e) {
      showStatus("✗ " + e);
    }
  }

  function initPriceCheckUI() {
    const root = $("pc-workbench-root");
    if (!root || !window.PriceCheckUI) return;
    pcUI = window.PriceCheckUI.mount(root, {
      mode: "tab",
      transport: {
        runQuery: (spec) => api().RunPriceCheck(spec),
        loadMore: (spec) => api().LoadMorePriceCheck(spec),
        relax: (spec, pct) => api().RelaxPriceCheck(spec, pct),
        dropWeakest: (spec) => api().DropWeakestPriceCheck(spec),
        cleanBase: (spec) => api().CleanBasePriceCheck(spec),
        openURL: (u) => api().OpenExternalURL(u),
      },
      onRateLimits: (rls) => renderRateLimits(rls, "main"),
    });
  }

  // --- Logs & Auth ---
  async function refreshLogs() {
    if (!logOpen || logLoading) return;
    const pre = $("log-content");
    const meta = $("log-meta");
    if (!pre) return;
    logLoading = true;
    const nearBottom = pre.scrollHeight - pre.scrollTop - pre.clientHeight < 48;
    try {
      const text = await api().GetLogs(logSource, 250);
      pre.textContent = text || "(empty)";
      const count = text ? text.split("\n").length : 0;
      if (meta) {
        meta.textContent = `vaalue.log · ${count} lines · ${new Date().toTimeString().slice(0, 8)}`;
      }
      if (nearBottom) pre.scrollTop = pre.scrollHeight;
    } catch (e) {
      pre.textContent = `Error loading logs: ${e}`;
      if (meta) meta.textContent = "";
    } finally {
      logLoading = false;
    }
  }

  function setLogDrawerOpen(open) {
    logOpen = !!open;
    const drawer = $("log-drawer");
    const btn = $("btn-toggle-log");
    if (drawer) drawer.classList.toggle("hidden", !logOpen);
    if (btn) {
      btn.classList.toggle("active", logOpen);
      btn.setAttribute("aria-expanded", String(logOpen));
    }
    if (logTimer) {
      clearInterval(logTimer);
      logTimer = null;
    }
    if (logOpen) {
      refreshLogs();
      logTimer = setInterval(refreshLogs, 2500);
    }
  }

  // --- Market Discovery ---
  function fmtDiv(v) {
    if (!v || v <= 0) return "—";
    if (v >= 100) return `${fmtInt(v)} div`;
    if (v >= 10) return `${v.toFixed(1)} div`;
    return `${v.toFixed(2)} div`;
  }

  function fmtTargetCap(priceDiv, discountPct, chaosPerDiv) {
    if (!priceDiv || priceDiv <= 0 || !discountPct || discountPct <= 0) return "No price cap";
    const targetDiv = priceDiv * (100 - discountPct) / 100;
    if (targetDiv >= 1.0) {
      const val = targetDiv >= 10 ? fmtInt(Math.floor(targetDiv)) : Math.max(1, Math.floor(targetDiv * 10) / 10);
      return `≤ ${val} div`;
    }
    if (chaosPerDiv > 0) {
      const c = Math.max(1, Math.floor(targetDiv * chaosPerDiv));
      return `≤ ${fmtInt(c)} chaos`;
    }
    return "No price cap";
  }

  function sparklineSVG(history, pct, hasTrend) {
    if (!Array.isArray(history) || history.length < 2) {
      return `<svg class="sparkline" viewBox="0 0 52 18"><line x1="2" y1="9" x2="50" y2="9" stroke="#7b8496" stroke-width="1.2" stroke-dasharray="2,2"/></svg>`;
    }
    const min = Math.min(...history);
    const max = Math.max(...history);
    const span = max - min || 1;
    const pts = history.map((val, i) => {
      const x = 2 + (i / (history.length - 1)) * 48;
      const y = 15 - ((val - min) / span) * 12;
      return `${x.toFixed(1)},${y.toFixed(1)}`;
    }).join(" ");
    const isLight = document.documentElement.dataset.theme === "light";
    const upCol = isLight ? "#0f632d" : "#4ade80";
    const dnCol = isLight ? "#a81818" : "#f87171";
    const flatCol = isLight ? "#525b6e" : "#848fab";
    const stroke = !hasTrend || Math.abs(pct) < 1 ? flatCol : (pct > 0 ? upCol : dnCol);
    return `<svg class="sparkline" viewBox="0 0 52 18" aria-hidden="true"><polyline fill="none" stroke="${stroke}" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" points="${pts}"/></svg>`;
  }

  async function loadMarket(forceRefresh) {
    if (marketLoading) return;
    marketLoading = true;
    const btn = $("btn-market-refresh");
    const stPill = $("market-status-pill");
    if (btn) {
      btn.disabled = true;
      btn.textContent = "Loading…";
    }
    if (stPill) {
      stPill.textContent = forceRefresh ? "Refreshing…" : "Loading poe2scout…";
      stPill.classList.remove("hidden");
    }
    try {
      marketData = await api().GetMarket(!!forceRefresh);
      if (stPill) stPill.classList.add("hidden");
      if (marketData.fetchedAtMs) {
        $("market-updated").textContent = `poe2scout.com · ${fmtTime(marketData.fetchedAtMs)}`;
      }
      renderMarketUniques();
      renderMarketBases();
    } catch (e) {
      if (stPill) {
        stPill.textContent = "Market unavailable";
        stPill.classList.remove("hidden");
      }
      showStatus("✗ Failed to load market data: " + e);
    } finally {
      marketLoading = false;
      if (btn) {
        btn.disabled = false;
        btn.textContent = "↻ Refresh";
      }
    }
  }

  function getFilteredUniques() {
    if (!marketData || !Array.isArray(marketData.uniques)) return [];
    const q = ($("market-search")?.value || "").trim().toLowerCase();
    const minPrice = parseFloat($("market-min-price")?.value || "0") || 0;
    const minQty = parseInt($("market-min-qty")?.value || "0", 10) || 0;

    const list = marketData.uniques.filter((u) => {
      if (marketCat !== "all" && u.category !== marketCat) return false;
      if (u.priceDiv < minPrice) return false;
      if (u.quantity < minQty) return false;
      if (q && !u.name.toLowerCase().includes(q) && !(u.baseType || "").toLowerCase().includes(q)) return false;
      return true;
    });

    const dir = marketSort.dir === "asc" ? 1 : -1;
    list.sort((a, b) => {
      if (marketSort.key === "name") return dir * a.name.localeCompare(b.name);
      if (marketSort.key === "qty") return dir * (a.quantity - b.quantity);
      if (marketSort.key === "trend") {
        if (!a.hasTrend && b.hasTrend) return 1;
        if (a.hasTrend && !b.hasTrend) return -1;
        return dir * (a.changePct - b.changePct);
      }
      return dir * (a.priceDiv - b.priceDiv);
    });
    return list;
  }

  function updateMarketSortHeaders() {
    document.querySelectorAll(".market-table th[data-msort]").forEach((th) => {
      const k = th.dataset.msort;
      const ind = th.querySelector(".sort-ind");
      if (k === marketSort.key) {
        th.classList.add("sort-active");
        if (ind) ind.textContent = marketSort.dir === "asc" ? "↑" : "↓";
      } else {
        th.classList.remove("sort-active");
        if (ind) ind.textContent = "";
      }
    });
  }

  function renderMarketUniques() {
    const body = $("market-body");
    const empty = $("market-empty");
    const list = getFilteredUniques();
    updateMarketSortHeaders();
    $("market-count").textContent = `${fmtInt(list.length)} items`;

    if (list.length === 0) {
      body.innerHTML = "";
      empty.classList.remove("hidden");
      renderMarketInspector(null);
      return;
    }
    empty.classList.add("hidden");

    if (!selectedUniqueId || !list.some((u) => u.id === selectedUniqueId)) {
      selectedUniqueId = list[0].id;
    }

    body.innerHTML = list.map((u) => {
      const sel = u.id === selectedUniqueId ? "selected" : "";
      const subPrice = u.priceDiv < 1 && u.priceChaos > 0
        ? fmtChaosShort(u.priceChaos)
        : (u.priceChaos > 0 ? `≈ ${fmtChaosShort(u.priceChaos)}` : "");
      const trendCls = !u.hasTrend || Math.abs(u.changePct) < 1
        ? "trend-flat"
        : (u.changePct > 0 ? "trend-up" : "trend-down");
      const trendTxt = !u.hasTrend
        ? "—"
        : `${u.changePct > 0 ? "+" : ""}${Math.round(u.changePct)}%`;

      return `
        <tr class="${sel}" data-uid="${u.id}">
          <td>
            <div class="m-item-cell">
              ${u.iconUrl ? `<img class="m-icon" src="${esc(u.iconUrl)}" loading="lazy" alt="" />` : ""}
              <div class="m-item-text">
                <span class="m-item-name">${esc(u.name)}</span>
                <span class="m-item-base">${esc(u.baseType || u.category)}</span>
              </div>
            </div>
          </td>
          <td class="mcol-price">
            <span class="m-price-main">${esc(fmtDiv(u.priceDiv))}</span>
            ${subPrice ? `<span class="m-price-sub">${esc(subPrice)}</span>` : ""}
          </td>
          <td class="mcol-trend">
            <span class="m-trend-cell">
              ${sparklineSVG(u.history, u.changePct, u.hasTrend)}
              <span class="trend-pct ${trendCls}">${esc(trendTxt)}</span>
            </span>
          </td>
          <td class="mcol-qty">${fmtInt(u.quantity)}</td>
          <td class="mcol-act">
            <button class="btn btn-subtle btn-sm market-open-trade" data-uid="${u.id}" title="Open pre-filled trade search in browser">Trade ↗</button>
          </td>
        </tr>`;
    }).join("");

    const selected = list.find((u) => u.id === selectedUniqueId) || null;
    renderMarketInspector(selected);
  }

  function renderMarketInspector(u) {
    const body = $("market-inspector-body");
    const catBadge = $("market-insp-cat");
    if (!u) {
      catBadge.classList.add("hidden");
      body.innerHTML = `<div class="empty-state">Select a unique to inspect its variable roll ranges and open a pre-filled trade search.</div>`;
      return;
    }

    catBadge.textContent = u.category;
    catBadge.classList.remove("hidden");
    const discount = parseInt($("market-discount")?.value || "25", 10) || 0;
    const targetCap = fmtTargetCap(u.priceDiv, discount, marketData?.chaosPerDiv || 0);
    const capLabel = (ext && typeof ext.marketCapLabel === "function")
      ? ext.marketCapLabel(discount)
      : `Target Cap (${discount > 0 ? `-${discount}%` : "off"})`;
    const trendTxt = !u.hasTrend
      ? "—"
      : `${u.changePct > 0 ? "+" : ""}${Math.round(u.changePct)}%`;

    const impHtml = (u.implicit && u.implicit.length > 0)
      ? `<div class="minsp-section-title">Implicit</div><div class="insp-mods">${u.implicit.map((m) => `<div class="mod-line">${highlightNumbers(m)}</div>`).join("")}</div>`
      : "";
    const expHtml = (u.explicit && u.explicit.length > 0)
      ? `<div class="minsp-section-title">Explicit Rolls</div><div class="insp-mods">${u.explicit.map((m) => `<div class="mod-line">${highlightNumbers(m)}</div>`).join("")}</div>`
      : `<div class="empty-state">No mod roll metadata available for this unique.</div>`;

    const watchBtnHtml = (ext && typeof ext.marketWatchButtonHtml === "function")
      ? ext.marketWatchButtonHtml()
      : "";

    body.innerHTML = `
      <div class="insp-scroll">
        <div class="minsp-top">
          ${u.iconUrl ? `<img class="minsp-icon" src="${esc(u.iconUrl)}" alt="" />` : ""}
          <div>
            <div class="insp-name rarity-unique">${esc(u.name)}</div>
            <div class="m-item-base">${esc(u.baseType || "")}</div>
          </div>
        </div>
        <div class="minsp-stats">
          <div class="minsp-stat-box">
            <div class="minsp-stat-lbl">Market Avg</div>
            <div class="minsp-stat-val gold">${esc(fmtDiv(u.priceDiv))}</div>
          </div>
          <div class="minsp-stat-box">
            <div class="minsp-stat-lbl">${esc(capLabel)}</div>
            <div class="minsp-stat-val">${esc(targetCap)}</div>
          </div>
          <div class="minsp-stat-box">
            <div class="minsp-stat-lbl">Listed Supply</div>
            <div class="minsp-stat-val">${fmtInt(u.quantity)}</div>
          </div>
          <div class="minsp-stat-box">
            <div class="minsp-stat-lbl">7d Trend</div>
            <div class="minsp-stat-val">${esc(trendTxt)}</div>
          </div>
        </div>
        ${impHtml}
        ${expHtml}
      </div>
      <div class="insp-actions">
        <button type="button" id="btn-minsp-trade" class="btn btn-gold">Open Trade Search ↗</button>
        ${watchBtnHtml}
      </div>
    `;

    $("btn-minsp-trade")?.addEventListener("click", () => openUniqueInBrowser(u));
    if (ext && typeof ext.onMarketInspect === "function") {
      ext.onMarketInspect(u, marketData, discount, targetCap);
    }
  }

  async function openUniqueInBrowser(u) {
    if (!u || !marketData) return;
    const discount = parseInt($("market-discount")?.value || "25", 10) || 0;
    try {
      await api().OpenUniqueTrade(
        marketData.league || "",
        u.name,
        u.baseType || "",
        u.priceDiv || 0,
        discount,
        marketData.chaosPerDiv || 0
      );
    } catch (e) {
      showStatus("✗ " + e);
    }
  }

  function renderMarketBases() {
    const grid = $("bases-grid");
    const presets = (marketData && Array.isArray(marketData.presets)) ? marketData.presets : [];
    const list = basesGroup === "all" ? presets : presets.filter((p) => p.group === basesGroup);
    if (list.length === 0) {
      grid.innerHTML = `<div class="empty-state">No crafting base presets available.</div>`;
      return;
    }
    grid.innerHTML = list.map((p) => `
      <div class="base-card">
        <div class="base-card-head">
          <div class="base-card-title">${esc(p.title)}</div>
          <span class="base-card-group">${esc(p.group)}</span>
        </div>
        <div class="base-card-tags">
          ${(p.tags || []).map((t) => `<span class="badge-tag">${esc(t)}</span>`).join("")}
        </div>
        <div class="base-card-desc">${esc(p.description)}</div>
        <div class="base-card-foot">
          <button class="btn btn-gold btn-sm preset-open-trade" data-pid="${esc(p.id)}">Open Trade Search ↗</button>
        </div>
      </div>
    `).join("");
  }

  // --- Wire UI Listeners ---
  function bindListeners() {
    bindNavigationAndThemeListeners();
    bindPriceCheckAndSyncListeners();
    bindAuthAndLogListeners();
    bindMarketListeners();
    bindSettingsFormListeners();
    bindGlobalShortcutListeners();
  }

  function bindDynamicTabs() {
    document.querySelectorAll(".tab[data-tab]").forEach((btn) => {
      if (btn.dataset.boundTab) return;
      btn.dataset.boundTab = "1";
      btn.addEventListener("click", () => switchTab(btn.dataset.tab));
    });
    document.querySelectorAll(".settings-nav-btn").forEach((btn) => {
      if (btn.dataset.boundSec) return;
      btn.dataset.boundSec = "1";
      btn.addEventListener("click", () => switchSettingsSection(btn.dataset.sec || "general"));
    });
  }

  function bindNavigationAndThemeListeners() {
    bindDynamicTabs();
    document.querySelectorAll(".settings-jump-btn").forEach((btn) => {
      btn.addEventListener("click", () => switchSettingsSection(btn.dataset.jumpSec || "hotkeys"));
    });
    $("btn-modules-add")?.addEventListener("click", () => toggleModulesModal(true));
    $("modules-modal-close")?.addEventListener("click", () => toggleModulesModal(false));
    $("modules-modal")?.addEventListener("click", (ev) => {
      if (ev.target === $("modules-modal")) toggleModulesModal(false);
    });

    $("btn-theme")?.addEventListener("click", async () => {
      const next = document.documentElement.dataset.theme === "light" ? "dark" : "light";
      applyTheme(next);
      try {
        const snap = await api().SetTheme(next);
        render(snap);
        if (marketData && activeTab === "market") renderMarketUniques();
      } catch (e) {
        showStatus("✗ " + e);
      }
    });

    document.querySelectorAll("[data-style-choice]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const raw = btn.dataset.styleChoice;
        const next = VALID_STYLES.has(raw) ? raw : "vaal";
        if (next === pendingStyle && state?.settings?.uiStyle === next) return;
        applyUIStyle(next);
        try {
          const snap = await api().SetUIStyle(next);
          render(snap);
        } catch (e) {
          showStatus("✗ " + e);
        }
      });
    });

    document.querySelectorAll(".glass-backdrop-btn").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const raw = btn.dataset.glassChoice;
        const next = VALID_GLASS_BACKDROPS.has(raw) ? raw : "acrylic";
        if (next === pendingGlassBackdrop && state?.settings?.uiGlassBackdrop === next) return;
        applyGlassBackdrop(next);
        try {
          const snap = await api().SetUIGlassBackdrop(next);
          render(snap);
        } catch (e) {
          showStatus("✗ " + e);
        }
      });
    });

    document.querySelectorAll(".theme-seg-btn").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const next = btn.dataset.themeChoice === "light" ? "light" : "dark";
        if (next === pendingTheme && state?.settings?.theme === next) return;
        applyTheme(next);
        try {
          const snap = await api().SetTheme(next);
          render(snap);
          if (marketData && activeTab === "market") renderMarketUniques();
        } catch (e) {
          showStatus("✗ " + e);
        }
      });
    });

    $("set-debug-mode")?.addEventListener("change", (ev) => {
      applyDebugMode(ev.target.checked);
      if (ev.target.checked) refreshTopbarRateLimits();
    });

    const setRlPopoverOpen = (open) => {
      const pop = $("rl-popover");
      const btn = $("btn-rate-limits");
      if (!pop) return;
      pop.classList.toggle("hidden", !open);
      if (btn) btn.setAttribute("aria-expanded", String(open));
    };
    $("btn-rate-limits")?.addEventListener("click", async (ev) => {
      ev.stopPropagation();
      const pop = $("rl-popover");
      if (!pop) return;
      const opening = pop.classList.contains("hidden");
      setRlPopoverOpen(opening);
      if (opening) {
        try {
          if (effectiveRateLimitAccount() === "main") {
            const rls = await api().GetRateLimits();
            if (state) state.rateLimits = rls;
          }
          refreshTopbarRateLimits();
        } catch (_) {}
      }
    });
  }

  function bindPriceCheckAndSyncListeners() {
    $("btn-pc-from-clip")?.addEventListener("click", () => priceCheckRawText("", "unique"));
    $("pc-paste-input")?.addEventListener("paste", () => {
      setTimeout(() => {
        const raw = $("pc-paste-input")?.value || "";
        if (raw.trim()) priceCheckRawText(raw, "unique");
      }, 20);
    });
    $("pc-paste-input")?.addEventListener("keydown", (ev) => {
      if (ev.key === "Enter" && (ev.ctrlKey || ev.metaKey)) {
        ev.preventDefault();
        const raw = $("pc-paste-input")?.value || "";
        if (raw.trim()) priceCheckRawText(raw, "unique");
      }
    });
    $("btn-pc-clear-hist")?.addEventListener("click", async () => {
      try { renderPriceCheckHistory(await api().ClearPriceCheckHistory()); } catch (_) {}
    });
    $("pc-history-list")?.addEventListener("keydown", (ev) => {
      if (ev.key !== "Enter" && ev.key !== " ") return;
      if (ev.target.closest("[data-del-hid]")) return;
      const row = ev.target.closest(".pc-hist-item");
      if (!row) return;
      ev.preventDefault();
      row.click();
    });
    $("pc-history-list")?.addEventListener("click", async (ev) => {
      const del = ev.target.closest("[data-del-hid]");
      if (del) {
        ev.stopPropagation();
        try { renderPriceCheckHistory(await api().RemovePriceCheckHistory(del.dataset.delHid)); } catch (_) {}
        return;
      }
      const row = ev.target.closest(".pc-hist-item");
      if (!row) return;
      const entry = (pcHistory.entries || []).find((e) => e.id === row.dataset.hid);
      if (!entry) return;
      activeHistoryId = entry.id;
      renderPriceCheckHistory(pcHistory);
      priceCheckRawText(entry.rawClipboard, false);
    });
    $("btn-sync-tradedata")?.addEventListener("click", async () => {
      const btn = $("btn-sync-tradedata");
      if (btn) btn.disabled = true;
      try {
        const st = await api().SyncTradeDataNow();
        const el = $("set-td-status");
        if (el) el.textContent = `GGG stats: ${fmtInt(st.statCount || 0)} (${st.source || "live"})`;
      } catch (e) {
        showStatus("✗ " + e);
      } finally {
        if (btn) btn.disabled = false;
      }
    });
    $("btn-sync-ritual")?.addEventListener("click", async () => {
      const btn = $("btn-sync-ritual");
      const el = $("set-rt-status");
      if (btn) btn.disabled = true;
      if (el) el.textContent = "Ritual catalog: syncing icons & prices…";
      try {
        const st = await api().SyncRitualCatalogNow();
        if (el) {
          el.textContent = st.iconCount > 0
            ? `Ritual catalog: ${fmtInt(st.itemCount || 0)} items · ${fmtInt(st.iconCount)} icons (${st.league || "active"})`
            : "Ritual catalog: synced (0 icons cached)";
        }
      } catch (e) {
        if (el) el.textContent = `Ritual catalog error: ${e}`;
        showStatus("✗ " + e);
      } finally {
        if (btn) btn.disabled = false;
      }
    });
    $("btn-trade-rates-refresh")?.addEventListener("click", refreshTradeSiteRatesNow);
  }

  function openConfigEditor() {
    api().OpenConfigFile().catch((e) => showStatus("✗ " + e));
  }

  async function reloadConfigNow() {
    try { render(await api().ReloadConfig()); } catch (e) { showStatus("✗ " + e); }
  }

  function toggleHelpModal(force) {
    const el = $("help-modal");
    if (!el) return;
    if (typeof force === "boolean") el.classList.toggle("hidden", !force);
    else el.classList.toggle("hidden");
  }

  function bindDynamicLogTabs() {
    document.querySelectorAll(".log-tab").forEach((btn) => {
      if (btn.dataset.boundLogTab) return;
      btn.dataset.boundLogTab = "1";
      btn.addEventListener("click", () => {
        const next = btn.dataset.logsrc || "local";
        if (logSource === next) return;
        logSource = next;
        document.querySelectorAll(".log-tab").forEach((b) => {
          const isAct = b.dataset.logsrc === logSource;
          b.classList.toggle("active", isAct);
          b.setAttribute("aria-selected", String(isAct));
        });
        $("btn-log-open")?.classList.toggle("hidden", logSource !== "local");
        refreshLogs();
      });
    });
  }

  function bindAuthAndLogListeners() {
    const openTradeBrowser = () => {
      api().OpenTradeBrowser().catch((e) => showStatus("✗ " + e));
    };
    $("btn-banner-browser")?.addEventListener("click", openTradeBrowser);
    $("btn-trade-browser")?.addEventListener("click", openTradeBrowser);
    $("btn-trade-signout")?.addEventListener("click", async () => {
      try { render(await api().SignOutTrade()); } catch (e) { showStatus("✗ " + e); }
    });

    $("btn-toggle-log")?.addEventListener("click", () => setLogDrawerOpen(!logOpen));
    $("btn-log-close")?.addEventListener("click", () => setLogDrawerOpen(false));
    $("btn-log-refresh")?.addEventListener("click", () => refreshLogs());
    $("btn-log-copy")?.addEventListener("click", async () => {
      const text = $("log-content")?.textContent || "";
      if (!text) return;
      try {
        await navigator.clipboard.writeText(text);
        showStatus("✓ Copied logs to clipboard");
      } catch (e) {
        showStatus("✗ Copy failed: " + e);
      }
    });
    $("btn-log-open")?.addEventListener("click", () => {
      api().OpenLogFile().catch((e) => showStatus("✗ " + e));
    });
    bindDynamicLogTabs();

    $("btn-set-open-toml")?.addEventListener("click", openConfigEditor);
    $("btn-set-reload")?.addEventListener("click", reloadConfigNow);

    $("btn-help")?.addEventListener("click", () => toggleHelpModal(true));
    $("help-close")?.addEventListener("click", () => toggleHelpModal(false));
    $("help-modal")?.addEventListener("click", (ev) => {
      if (ev.target === $("help-modal")) toggleHelpModal(false);
    });
  }

  function bindMarketListeners() {
    document.querySelectorAll(".subtab:not(.acct-subtab):not(.log-tab)").forEach((btn) => {
      btn.addEventListener("click", () => {
        document.querySelectorAll(".subtab:not(.acct-subtab):not(.log-tab)").forEach((b) => {
          const isAct = b === btn;
          b.classList.toggle("active", isAct);
          b.setAttribute("aria-selected", String(isAct));
        });
        const sub = btn.dataset.subtab;
        document.querySelectorAll(".market-subview").forEach((v) => v.classList.remove("active"));
        $(`market-sub-${sub}`)?.classList.add("active");
      });
    });
    $("btn-market-refresh")?.addEventListener("click", () => loadMarket(true));
    $("market-cat-pills")?.addEventListener("click", (ev) => {
      const btn = ev.target.closest(".cat-pill");
      if (!btn) return;
      marketCat = btn.dataset.cat || "all";
      document.querySelectorAll("#market-cat-pills .cat-pill").forEach((b) => {
        const isAct = b === btn;
        b.classList.toggle("active", isAct);
        b.setAttribute("aria-pressed", String(isAct));
      });
      renderMarketUniques();
    });
    ["market-search", "market-min-price", "market-min-qty", "market-discount"].forEach((id) => {
      $(id)?.addEventListener("input", () => renderMarketUniques());
      $(id)?.addEventListener("change", () => renderMarketUniques());
    });
    document.querySelectorAll(".market-table th[data-msort]").forEach((th) => {
      const activateSort = () => {
        const k = th.dataset.msort;
        if (marketSort.key === k) {
          marketSort.dir = marketSort.dir === "desc" ? "asc" : "desc";
        } else {
          marketSort = { key: k, dir: k === "name" ? "asc" : "desc" };
        }
        renderMarketUniques();
      };
      th.addEventListener("click", activateSort);
      th.addEventListener("keydown", (ev) => {
        if (ev.key === "Enter" || ev.key === " ") {
          ev.preventDefault();
          activateSort();
        }
      });
    });
    $("market-body")?.addEventListener("click", (ev) => {
      const tradeBtn = ev.target.closest(".market-open-trade");
      if (tradeBtn) {
        const uid = parseInt(tradeBtn.dataset.uid, 10);
        const u = (marketData?.uniques || []).find((x) => x.id === uid);
        if (u) openUniqueInBrowser(u);
        return;
      }
      const row = ev.target.closest("tr[data-uid]");
      if (!row) return;
      selectedUniqueId = parseInt(row.dataset.uid, 10);
      renderMarketUniques();
    });
    $("bases-group-pills")?.addEventListener("click", (ev) => {
      const btn = ev.target.closest(".cat-pill");
      if (!btn) return;
      basesGroup = btn.dataset.bgroup || "all";
      document.querySelectorAll("#bases-group-pills .cat-pill").forEach((b) => {
        const isAct = b === btn;
        b.classList.toggle("active", isAct);
        b.setAttribute("aria-pressed", String(isAct));
      });
      renderMarketBases();
    });
    $("bases-grid")?.addEventListener("click", async (ev) => {
      const btn = ev.target.closest(".preset-open-trade");
      if (!btn) return;
      const pid = btn.dataset.pid;
      const maxPrice = parseFloat($("bases-max-price")?.value || "0") || 0;
      try {
        await api().OpenPresetTrade(marketData?.league || "", pid, maxPrice);
      } catch (e) {
        showStatus("✗ " + e);
      }
    });
  }

  function collectSettingsDTO() {
    const parseClampedInt = (id, fallback, lo, hi) => {
      const v = parseInt($(id)?.value, 10);
      if (Number.isNaN(v)) return fallback;
      return hi !== undefined ? Math.max(lo, Math.min(hi, v)) : Math.max(lo, v);
    };
    const dimBelow = parseFloat($("set-rt-dim-below")?.value);
    const dto = {
      editor: $("set-editor")?.value || "",
      fontScale: parseInt($("set-font-scale")?.value, 10) || 100,
      theme: pendingTheme,
      uiStyle: pendingStyle,
      uiGlassBackdrop: pendingGlassBackdrop,
      overlayKeepDark: $("set-overlay-keep-dark")?.checked ?? false,
      showLogButton: $("set-debug-mode")?.checked ?? false,
      hideoutHotkeyEnabled: $("set-hideout-hk-enabled")?.checked ?? true,
      hideoutHotkey: $("set-hideout-hk")?.value || "F5",
      priceCheck: {
        enabled: $("set-pc-enabled")?.checked ?? true,
        overlayEnabled: $("set-pc-overlay")?.checked ?? true,
        hotkey: $("set-pc-hotkey")?.value || "Ctrl+D",
        defaultStatus: $("set-pc-status")?.value || "securable",
        rollTolerancePct: parseClampedInt("set-pc-tol", 15, 0, 60),
        autoSearch: $("set-pc-autosearch")?.checked ?? true,
        normalizeQuality: $("set-pc-norm-q20")?.checked ?? true,
        debounceMs: 450,
        restoreClipboard: $("set-pc-restore-clip")?.checked ?? true,
        saveHistory: $("set-pc-save-hist")?.checked ?? true,
      },
      ritual: {
        enabled: $("set-rt-enabled")?.checked ?? true,
        hotkey: $("set-rt-hotkey")?.value || "F6",
        autoDetect: $("set-rt-auto")?.checked ?? false,
        dimEnabled: $("set-rt-dim-enabled")?.checked ?? true,
        dimBelowEx: Number.isNaN(dimBelow) ? 10 : Math.max(0, dimBelow),
      },
    };
    if (ext && typeof ext.onCollectSettings === "function") {
      ext.onCollectSettings(dto);
    }
    return dto;
  }

  const instantAppearanceIds = new Set(["set-font-scale", "set-overlay-keep-dark"]);

  function bindDynamicSettingsInputs() {
    document.querySelectorAll("#view-settings input, #view-settings textarea, #view-settings select").forEach((el) => {
      if (instantAppearanceIds.has(el.id) || el.classList.contains("module-toggle") || el.dataset.boundDirty) return;
      el.dataset.boundDirty = "1";
      el.addEventListener("input", () => setSettingsDirty(true));
      el.addEventListener("change", () => setSettingsDirty(true));
    });
  }

  function bindSettingsFormListeners() {
    async function saveAppearancePatch(patch) {
      if (!state?.settings) return;
      const base = JSON.parse(JSON.stringify(state.settings));
      Object.assign(base, patch, { theme: pendingTheme });
      try {
        const snap = await api().SaveSettings(base);
        if (settingsDirty) {
          state = snap;
        } else {
          render(snap);
        }
        $("settings-msg").textContent = "Appearance saved";
        setTimeout(() => { $("settings-msg").textContent = ""; }, 1800);
      } catch (e) {
        $("settings-msg").textContent = "Error: " + e;
      }
    }

    setupUI = window.SetupUI?.create({ api, getState: () => state, render, showStatus, saveAppearance: saveAppearancePatch });
    $("btn-run-setup")?.addEventListener("click", () => {
      if (settingsDirty) {
        $("settings-msg").textContent = "Save or discard your changes first";
        setTimeout(() => { $("settings-msg").textContent = ""; }, 2500);
        return;
      }
      setupUI?.open();
    });

    bindDynamicSettingsInputs();
    $("set-overlay-keep-dark")?.addEventListener("change", (ev) => {
      saveAppearancePatch({ overlayKeepDark: !!ev.target.checked });
    });
    $("set-font-scale")?.addEventListener("input", (ev) => {
      const v = parseInt(ev.target.value, 10) || 100;
      $("set-font-scale-val").textContent = `${v}%`;
      applyFontScale(v);
    });
    $("set-font-scale")?.addEventListener("change", (ev) => {
      const v = parseInt(ev.target.value, 10) || 100;
      $("set-font-scale-val").textContent = `${v}%`;
      applyFontScale(v);
      saveAppearancePatch({ fontScale: v });
    });
    $("btn-discard-settings")?.addEventListener("click", () => {
      setSettingsDirty(false);
      populateSettings();
      if (state?.settings?.fontScale) applyFontScale(state.settings.fontScale);
      $("settings-msg").textContent = "Discarded unsaved changes";
      setTimeout(() => { $("settings-msg").textContent = ""; }, 2000);
    });
    $("btn-save-settings")?.addEventListener("click", async () => {
      try {
        setSettingsDirty(false);
        const snap = await api().SaveSettings(collectSettingsDTO());
        render(snap);
        $("settings-msg").textContent = "Saved & applied";
        setTimeout(() => { $("settings-msg").textContent = ""; }, 2500);
      } catch (e) {
        $("settings-msg").textContent = "Error: " + e;
      }
    });
  }

  function bindGlobalShortcutListeners() {
    document.addEventListener("keydown", (ev) => {
      if (setupUI?.isOpen()) return;
      if (ev.key === "Escape") {
        if ($("modules-modal") && !$("modules-modal").classList.contains("hidden")) {
          toggleModulesModal(false);
          return;
        }
        if ($("help-modal") && !$("help-modal").classList.contains("hidden")) {
          toggleHelpModal(false);
          return;
        }
      }
      const tag = (ev.target && ev.target.tagName) || "";
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
      if (ev.key === "?") {
        toggleHelpModal();
        return;
      }
      if ($("help-modal") && !$("help-modal").classList.contains("hidden")) return;
      if ($("modules-modal") && !$("modules-modal").classList.contains("hidden")) return;

      if (ext && typeof ext.onKeydown === "function" && ext.onKeydown(ev)) return;

      const k = ev.key.toLowerCase();
      if (k === "e") openConfigEditor();
      else if (k === "r") reloadConfigNow();
    });
  }

  function initSplash() {
    const savedTheme = localStorage.getItem("vaalue.theme");
    if (savedTheme === "light" || savedTheme === "dark") {
      document.documentElement.dataset.theme = savedTheme;
    }
    const el = $("vaal-splash");
    if (!el) return;
    let dismissed = false;
    const dismiss = () => {
      if (dismissed) return;
      dismissed = true;
      window.removeEventListener("keydown", onKey);
      el.classList.add("is-leaving");
      setTimeout(() => {
        el.remove();
        maybeStartSetup();
      }, 480);
    };
    const onKey = () => dismiss();
    el.addEventListener("click", dismiss);
    window.addEventListener("keydown", onKey);
    setTimeout(dismiss, 4500);
  }

  // --- Bootstrap ---
  async function init() {
    applyUIStyle(localStorage.getItem("vaalue.style") || "vaal");
    applyGlassBackdrop(localStorage.getItem("vaalue.glassBackdrop") || "acrylic");
    applyTheme(localStorage.getItem("vaalue.theme") || "dark");
    initSplash();

    initPriceCheckUI();
    bindListeners();

    if (window.runtime && window.runtime.EventsOn) {
      window.runtime.EventsOn("state", (snap) => render(snap));
      window.runtime.EventsOn("pricecheck:prepared", (ev) => {
        if (pcUI && ev && ev.prepared) {
          pcHasLoadedItem = true;
          pcUI.loadPrepared(ev.prepared, !!ev.autoSearch);
        }
      });
      window.runtime.EventsOn("pricecheck:result", (res) => {
        if (pcUI && res) pcUI.applyResult(res);
      });
      window.runtime.EventsOn("pricecheck:history", (hist) => {
        renderPriceCheckHistory(hist);
      });
      window.runtime.EventsOn("pricecheck:watch", (item) => {
        if (ext && typeof ext.onPriceCheckWatch === "function") {
          ext.onPriceCheckWatch(item);
        }
      });
    }

    try {
      const snap = await api().GetState();
      if (snap?.extScript) {
        await loadExtensionScript(snap.extScript);
      }
      render(snap);
      const hist = await api().GetPriceCheckHistory();
      renderPriceCheckHistory(hist);
      if (activeTab === "pricecheck") {
        maybeAutoLoadLastHistory(hist);
      }
    } catch (e) {
      showStatus("✗ failed to load initial state: " + e);
    }

    setInterval(() => {
      if (state && ext && typeof ext.onPoll === "function" && !document.hidden) {
        ext.onPoll(activeTab);
      }
    }, 5000);
  }

  if (document.readyState === "loading") {
    window.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
