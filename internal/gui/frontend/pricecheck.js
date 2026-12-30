// Shared Price Checker UI component used by both the main Wails "Price Check"
// tab and the pre-warmed WebView2 in-game overlay.
(() => {
  function esc(str) {
    return String(str ?? "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  // Highlight numbers including negative decimals & PoE2 roll ranges like (-2--1.76).
  function highlightNumbers(str) {
    return esc(str).replace(/(\([-+]?\d+(?:\.\d+)?--?[-+]?\d+(?:\.\d+)?\)%?|[+-]?\d+(?:\.\d+)?%?)/g, '<span class="mod-num">$1</span>');
  }

  function rarityClass(r) {
    switch ((r || "").toLowerCase()) {
      case "unique": return "rarity-unique";
      case "magic": return "rarity-magic";
      case "normal": return "rarity-normal";
      case "currency": return "rarity-currency";
      case "gem": return "rarity-gem";
      default: return "rarity-rare";
    }
  }

  function isNonAffixCategory(cat) {
    const c = (cat || "").toLowerCase();
    return c === "implicit" || c === "enchant" || c === "rune" || c === "augment" || c === "sanctified";
  }

  function modOriginTag(cat) {
    switch ((cat || "").toLowerCase()) {
      case "implicit": return { label: "IMP", cls: "implicit" };
      case "enchant": return { label: "ENCH", cls: "implicit" };
      case "rune":
      case "augment": return { label: "RUNE", cls: "implicit" };
      case "sanctified": return { label: "SANC", cls: "sanctified" };
      case "fractured": return { label: "FRAC", cls: "fractured" };
      case "desecrated": return { label: "DES", cls: "desecrated" };
      case "crafted": return { label: "CRFT", cls: "crafted" };
      case "mutated": return { label: "MUT", cls: "mutated" };
      default: return null;
    }
  }

  function tierBadgeClass(sf) {
    if (sf.isPseudo) return "pseudo";
    if (sf.category === "sanctified") return "sanctified";
    if (isNonAffixCategory(sf.category)) return "implicit";
    if (sf.category === "fractured") return "fractured";
    if (sf.category === "desecrated") return "desecrated";
    if (sf.category === "crafted") return "crafted";
    if (sf.category === "mutated") return "mutated";
    if (sf.tier === 1) return "t1";
    if (sf.tier === 2) return "t2";
    return "";
  }

  function affixSummaryLabel(a) {
    if (!a || !a.known) return "";
    const base = `${a.prefixes}P / ${a.suffixes}S`;
    const open = [];
    if (a.openPrefixes > 0) open.push(`${a.openPrefixes} Open P`);
    if (a.openSuffixes > 0) open.push(`${a.openSuffixes} Open S`);
    return open.length ? `${base} · ${open.join(", ")}` : `${base} · Full`;
  }

  function renderSparklineSVG(history, changePct) {
    if (!Array.isArray(history) || history.length < 2) return "";
    const w = 54, h = 16;
    const min = Math.min(...history);
    const max = Math.max(...history);
    const span = max - min || 1;
    const pts = history.map((v, i) => {
      const x = (i / (history.length - 1)) * (w - 2) + 1;
      const y = h - 2 - ((v - min) / span) * (h - 4);
      return `${x.toFixed(1)},${y.toFixed(1)}`;
    }).join(" ");
    const isLight = document.documentElement.dataset.theme === "light";
    const upCol = isLight ? "#0f632d" : "#4ade80";
    const dnCol = isLight ? "#a81818" : "#f87171";
    const flatCol = isLight ? "#764e07" : "#e2bd70";
    const col = changePct > 2 ? upCol : changePct < -2 ? dnCol : flatCol;
    return `<svg width="${w}" height="${h}" viewBox="0 0 ${w} ${h}" aria-hidden="true"><polyline fill="none" stroke="${col}" stroke-width="1.6" points="${pts}"/></svg>`;
  }

  // Render live EE2-style rate-limit table into a container element.
  function renderRateLimitPopover(el, policies, scopeLabel) {
    if (!el) return;
    const titleSuffix = scopeLabel ? ` · ${esc(scopeLabel)}` : "";
    if (!Array.isArray(policies) || policies.length === 0) {
      el.innerHTML = `<div class="rl-pop-title"><span>GGG API Rate Limits${titleSuffix}</span></div><div style="color:var(--text-dim)">No trade requests recorded yet.</div>`;
      return;
    }
    const blocks = policies.map((p) => {
      const rows = (p.windows || []).map((w) => {
        const pct = w.max > 0 ? Math.min(100, Math.round((w.hits / w.max) * 100)) : 0;
        const cls = pct >= 85 ? "crit" : pct >= 65 ? "warn" : "";
        return `
          <div class="rl-win-row">
            <span>${w.hits} / ${w.max} over ${w.periodSec}s</span>
            <div class="rl-win-bar"><div class="rl-win-fill ${cls}" style="width:${pct}%"></div></div>
          </div>
        `;
      }).join("");
      return `<div class="rl-policy-block"><div class="rl-policy-name">${esc(p.policy)}</div>${rows}</div>`;
    }).join("");
    el.innerHTML = `<div class="rl-pop-title"><span>GGG API Rate Limits${titleSuffix}</span><span style="color:var(--text-muted);font-weight:400">Live</span></div>${blocks}`;
  }

  function summarizeRateLimitPill(policies, scopePrefix) {
    const pfx = scopePrefix ? `${scopePrefix}: ` : "";
    if (!Array.isArray(policies) || policies.length === 0) {
      return { text: `${pfx}API Ready`, cls: "rl-ok" };
    }
    let worstPct = 0;
    let worstLabel = "API Ready";
    for (const p of policies) {
      for (const w of (p.windows || [])) {
        if (!w.max) continue;
        const pct = (w.hits / w.max) * 100;
        if (pct >= worstPct) {
          worstPct = pct;
          const shortPol = p.policy.includes("fetch") ? "Fetch" : p.policy.includes("search") ? "Search" : p.policy.includes("exchange") ? "Exchange" : "API";
          worstLabel = `${shortPol} ${w.hits}/${w.max}`;
        }
      }
    }
    const cls = worstPct >= 85 ? "rl-crit" : worstPct >= 65 ? "rl-warn" : "rl-ok";
    return { text: `${pfx}${worstLabel}`, cls };
  }

  function mount(rootEl, opts) {
    const mode = opts.mode || "tab"; // "tab" | "overlay"
    const transport = opts.transport;
    const onRateLimits = opts.onRateLimits || null;
    const onClose = opts.onClose || null;
    const onPinChange = opts.onPinChange || null;
    const onHoverCardChange = opts.onHoverCardChange || null;

    const splitStorageKey = mode === "overlay" ? "vaalue.pcOverlayFiltersHeight" : "vaalue.pcFiltersHeight";
    let filtersHeightPx = (() => {
      try {
        const saved = parseInt(localStorage.getItem(splitStorageKey) || "", 10);
        return saved >= 110 ? saved : 0;
      } catch {
        return 0;
      }
    })();

    let spec = null;
    let scout = null;
    let tradeUrl = "";
    let result = null;
    let loading = false;
    let errMsg = "";
    let errIsWarn = false;
    let hoveredIdx = -1;
    let pinned = false;
    let autoSearch = opts.autoSearch !== false;
    let debounceMs = opts.debounceMs || 450;
    let debounceTimer = null;
    let hoverSearchTimer = null;
    let lastSearchedSig = "";
    let rateLimits = [];
    let reqSeq = 0;

    function setSettings(s) {
      if (!s) return;
      if (typeof s.autoSearch === "boolean") autoSearch = s.autoSearch;
      if (typeof s.debounceMs === "number" && s.debounceMs > 0) debounceMs = s.debounceMs;
    }

    function setRateLimits(rls) {
      if (Array.isArray(rls)) rateLimits = rls;
      updateOverlayRatePill();
    }

    function updateOverlayRatePill() {
      const pill = rootEl.querySelector(".pc-ov-rl-pill");
      const pop = rootEl.querySelector(".pc-ov-rl-pop");
      if (pill) {
        const s = summarizeRateLimitPill(rateLimits);
        pill.textContent = s.text;
        pill.className = `pill pill-btn rl-pill pc-ov-rl-pill ${s.cls}`;
      }
      if (pop) renderRateLimitPopover(pop, rateLimits);
    }

    function specSig() {
      if (!spec) return "";
      try {
        return JSON.stringify(spec);
      } catch {
        return "";
      }
    }

    function loadPrepared(prep, shouldSearch) {
      clearTimeout(debounceTimer);
      clearTimeout(hoverSearchTimer);
      hoverSearchTimer = null;
      lastSearchedSig = "";
      spec = prep.spec;
      scout = prep.scout || null;
      tradeUrl = prep.tradeUrl || "";
      result = null;
      hoveredIdx = -1;
      errMsg = "";
      errIsWarn = false;
      render();
      if (shouldSearch) {
        executeSearch();
      }
    }

    function applyResult(res) {
      if (!res) return;
      spec = res.spec || spec;
      scout = res.scout || scout;
      tradeUrl = res.tradeUrl || tradeUrl;
      result = res;
      if (Array.isArray(res.rateLimits)) {
        rateLimits = res.rateLimits;
        if (onRateLimits) onRateLimits(rateLimits);
      }
      if (hoveredIdx < 0 && Array.isArray(res.listings) && res.listings.length > 0 && mode === "tab") {
        hoveredIdx = 0;
      }
      loading = false;
      errMsg = "";
      lastSearchedSig = specSig();
      render();
    }

    function updateActiveCountBadge() {
      const el = rootEl.querySelector(".pc-active-count");
      if (!el) return;
      const total = rootEl.querySelectorAll(".pc-prop-cb, .pc-stat-cb").length;
      const active = rootEl.querySelectorAll(".pc-prop-cb:checked, .pc-stat-cb:checked").length;
      el.textContent = `${active} / ${total} active`;
    }

    function scheduleAutoSearch() {
      clearTimeout(debounceTimer);
      if (!autoSearch || !spec) return;
      debounceTimer = setTimeout(() => {
        executeSearch();
      }, debounceMs);
    }

    function parseNumVal(str) {
      const cleaned = String(str ?? "").trim().replace(",", ".");
      if (cleaned === "") return null;
      const n = Number(cleaned);
      return Number.isFinite(n) ? n : null;
    }

    function allowsNegativeInput(inp) {
      if (inp.classList.contains("pc-meta-num")) return false;
      const base = parseNumVal(inp.dataset.base);
      return base !== null && base < 0;
    }

    function isFracInput(inp, curVal) {
      if (inp.classList.contains("pc-meta-num")) return false;
      const base = parseNumVal(inp.dataset.base);
      return (curVal !== null && Math.abs(curVal - Math.round(curVal)) > 1e-6) ||
        (base !== null && Math.abs(base - Math.round(base)) > 1e-6 && Math.abs(base) < 20);
    }

    function clampInputValue(inp, v) {
      if (v === null) return null;
      if (inp.classList.contains("pc-meta-num")) {
        return Math.max(1, Math.round(v));
      }
      if (!allowsNegativeInput(inp) && v <= 0) {
        return isFracInput(inp, v) ? 0.1 : 1;
      }
      return v;
    }

    function formatStepped(n, isFrac) {
      if (!Number.isFinite(n)) return "";
      if (isFrac) {
        return String(Math.round(n * 10) / 10);
      }
      return String(Math.round(n));
    }

    function syncNumericInput(inp, commitClamp, autoEnable = true) {
      let v = parseNumVal(inp.value);
      if (commitClamp && v !== null) {
        const clamped = clampInputValue(inp, v);
        if (clamped !== v) {
          v = clamped;
          inp.value = formatStepped(v, isFracInput(inp, v));
        }
      }
      if (inp.classList.contains("pc-prop-min") || inp.classList.contains("pc-prop-max")) {
        const i = parseInt(inp.dataset.pidx, 10);
        if (inp.classList.contains("pc-prop-min")) spec.propFilters[i].min = v;
        else spec.propFilters[i].max = v;
        if (autoEnable && v !== null && !spec.propFilters[i].enabled) {
          spec.propFilters[i].enabled = true;
          const row = inp.closest(".pc-mod-row");
          if (row) {
            row.classList.add("enabled");
            const cb = row.querySelector(".pc-prop-cb");
            if (cb) cb.checked = true;
          }
          updateActiveCountBadge();
        }
      } else if (inp.classList.contains("pc-stat-min") || inp.classList.contains("pc-stat-max")) {
        const i = parseInt(inp.dataset.sidx, 10);
        if (inp.classList.contains("pc-stat-min")) spec.statFilters[i].min = v;
        else spec.statFilters[i].max = v;
        if (autoEnable && v !== null && !spec.statFilters[i].enabled) {
          spec.statFilters[i].enabled = true;
          const row = inp.closest(".pc-mod-row");
          if (row) {
            row.classList.add("enabled");
            const cb = row.querySelector(".pc-stat-cb");
            if (cb) cb.checked = true;
          }
          updateActiveCountBadge();
        }
      } else if (inp.classList.contains("pc-meta-num")) {
        if (v === null) {
          spec[inp.dataset.field] = 0;
        } else {
          spec[inp.dataset.field] = commitClamp ? Math.max(1, Math.round(v)) : Math.max(0, Math.round(v));
        }
      }
    }

    function commitAllNumericInputs() {
      rootEl.querySelectorAll(".pc-num-input, .pc-meta-num").forEach((inp) => {
        if (inp.disabled) return;
        if (inp.classList.contains("pc-prop-min") || inp.classList.contains("pc-prop-max")) {
          const i = parseInt(inp.dataset.pidx, 10);
          if (!spec.propFilters?.[i]?.enabled) return;
        } else if (inp.classList.contains("pc-stat-min") || inp.classList.contains("pc-stat-max")) {
          const i = parseInt(inp.dataset.sidx, 10);
          if (!spec.statFilters?.[i]?.enabled) return;
        }
        syncNumericInput(inp, true, false);
      });
    }

    async function executeSearch() {
      if (!spec) return;
      commitAllNumericInputs();
      clearTimeout(debounceTimer);
      clearTimeout(hoverSearchTimer);
      hoverSearchTimer = null;
      lastSearchedSig = specSig();
      const mySeq = ++reqSeq;
      loading = true;
      errMsg = "";
      errIsWarn = false;
      render();
      try {
        const res = await transport.runQuery(spec);
        if (mySeq !== reqSeq) return;
        applyResult(res);
      } catch (e) {
        if (mySeq !== reqSeq) return;
        loading = false;
        const msg = String(e || "Search failed");
        errMsg = msg;
        errIsWarn = msg.toLowerCase().includes("rate limit");
        render();
      }
    }

    async function loadMore() {
      if (!spec || loading) return;
      loading = true;
      errMsg = "";
      render();
      try {
        const res = await transport.loadMore(spec);
        applyResult(res);
      } catch (e) {
        loading = false;
        errMsg = String(e || "Failed to load more");
        errIsWarn = errMsg.toLowerCase().includes("rate limit");
        render();
      }
    }

    async function mutateSpec(fnName, arg) {
      if (!spec) return;
      try {
        const prep = await transport[fnName](spec, arg);
        spec = prep.spec;
        tradeUrl = prep.tradeUrl || tradeUrl;
        render();
        executeSearch();
      } catch (e) {
        errMsg = String(e);
        errIsWarn = true;
        render();
      }
    }

    function setHoverIdx(idx) {
      if (hoveredIdx === idx) return;
      hoveredIdx = idx;
      const list = result?.listings || [];
      const listing = idx >= 0 && idx < list.length ? list[idx] : null;
      // Update row highlight + compare pane without blowing away input focus.
      rootEl.querySelectorAll(".pc-listing-row").forEach((tr) => {
        tr.classList.toggle("hovered", parseInt(tr.dataset.idx, 10) === idx);
      });
      const cmpPane = rootEl.querySelector(".pc-compare-pane");
      if (cmpPane) {
        cmpPane.innerHTML = renderCompareCardHTML(listing);
      }
      const wb = rootEl.querySelector(".pc-workbench");
      if (wb) {
        const show = !!listing;
        wb.classList.toggle("has-hover-card", show);
        if (cmpPane) cmpPane.classList.toggle("hidden", !show);
        if (mode === "overlay" && onHoverCardChange) onHoverCardChange(show);
      }
    }

    function renderCompareCardHTML(listing) {
      if (!listing || !listing.card) {
        return `<div class="empty-state" style="padding:28px 16px">Run a search, then hover any row in Live Trade Listings to inspect its full stats and compare every roll side-by-side against yours.</div>`;
      }
      const c = listing.card;
      const dpsBadge = c.dps > 0
        ? `<div class="pc-cmp-dps">
             <span>DPS <strong>${c.dps}</strong>${c.pdps > 0 ? ` · p${c.pdps}` : ""}${c.edps > 0 ? ` · e${c.edps}` : ""}</span>
             ${c.dpsDelta ? `<span class="pc-cmp-delta ${c.dpsDelta.startsWith("+") ? "higher" : c.dpsDelta.startsWith("-") ? "lower" : "equal"}">${esc(c.dpsDelta)}</span>` : ""}
           </div>`
        : "";
      const defParts = [];
      if (c.armour > 0) defParts.push(`AR ${c.armour}`);
      if (c.evasion > 0) defParts.push(`EV ${c.evasion}`);
      if (c.energyShield > 0) defParts.push(`ES ${c.energyShield}`);
      const defHtml = defParts.length ? `<div style="font-family:var(--mono);font-size:13px;color:var(--cyan)">${esc(defParts.join(" · "))}</div>` : "";

      const propsHtml = (c.properties && c.properties.length > 0)
        ? `<div class="pc-cmp-props">${c.properties.map((p) => `<div>${highlightNumbers(p)}</div>`).join("")}</div>`
        : "";

      const renderCmpMod = (m) => {
        const deltaLbl = m.matchState === "extra" ? "EXTRA" : (m.deltaText || "");
        const orig = modOriginTag(m.category);
        const catSpan = orig ? `<span class="pc-cmp-cat ${esc(orig.cls)}">${esc(orig.label)}</span>` : "";
        const rawTier = (m.tier || "").trim();
        const isDuplicateOriginTier = rawTier && (
          (orig && rawTier.toLowerCase() === orig.label.toLowerCase()) ||
          /^(imp|ench|rune|sanc|frac|des|crft|mut)$/i.test(rawTier)
        );
        const tierSpan = rawTier && !isDuplicateOriginTier ? `<span class="pc-cmp-tier">[${esc(rawTier)}]</span>` : "";
        return `<div class="pc-cmp-mod ${esc(m.matchState)}">
          <span class="pc-cmp-mod-text">${catSpan}${tierSpan}${highlightNumbers(m.text)}</span>
          ${deltaLbl ? `<span class="pc-cmp-delta ${esc(m.matchState)}">${esc(deltaLbl)}</span>` : ""}
        </div>`;
      };

      const nonAffixMods = (c.mods || []).filter((m) => isNonAffixCategory(m.category));
      const affixMods = (c.mods || []).filter((m) => !isNonAffixCategory(m.category));

      let modsHtml = "";
      if (nonAffixMods.length === 0 && affixMods.length === 0) {
        modsHtml = `<div style="color:var(--text-muted);font-size:11.5px">No mods on this listing.</div>`;
      } else {
        const sections = [];
        if (nonAffixMods.length > 0) {
          sections.push(`
            <div class="pc-cmp-group">
              <div class="pc-cmp-group-hdr">Implicit · Enchant · Runes</div>
              <div class="pc-cmp-mods">${nonAffixMods.map(renderCmpMod).join("")}</div>
            </div>`);
        }
        if (affixMods.length > 0) {
          sections.push(`
            <div class="pc-cmp-group">
              <div class="pc-cmp-group-hdr">Affixes</div>
              <div class="pc-cmp-mods">${affixMods.map(renderCmpMod).join("")}</div>
            </div>`);
        }
        modsHtml = sections.join("");
      }

      const missingList = (c.missingMods && c.missingMods.length > 0)
        ? c.missingMods
        : (c.missingFromListed || []).map((t) => ({ text: t, category: "" }));
      const missingHtml = missingList.length > 0
        ? `<div class="pc-cmp-missing">
             <div class="pc-cmp-missing-title">Your Item Has (Missing Here)</div>
             ${missingList.map((mm) => {
               const orig = modOriginTag(mm.category);
               const tag = orig
                 ? `<span class="pc-cmp-cat ${esc(orig.cls)}">${esc(orig.label)}</span>`
                 : `<span class="pc-cmp-cat affix">AFF</span>`;
               return `<div class="pc-cmp-missing-line"><span>${tag}${esc(mm.text)}</span></div>`;
             }).join("")}
           </div>`
        : "";

      return `
        <div class="pc-cmp-header">
          <div class="pc-cmp-name ${rarityClass(c.rarity)}">${esc(c.itemName || c.baseType)}</div>
          <div class="pc-cmp-sub">
            <span>${esc(listing.priceDisplay)}${listing.formattedFee ? ` (${esc(listing.formattedFee)})` : ""}</span>
            ${c.ilvl > 0 ? `<span>ilvl ${c.ilvl}</span>` : ""}
            ${c.sockets > 0 ? `<span>${c.sockets}S</span>` : ""}
            ${c.corrupted ? `<span style="color:var(--red);font-weight:600">Corrupted</span>` : ""}
            ${c.sanctified ? `<span style="color:var(--badge-sanc);font-weight:600">Sanctified</span>` : ""}
          </div>
          ${c.affixNote ? `<div style="font-size:11px;color:var(--cyan);margin-top:3px">${esc(c.affixNote)}</div>` : ""}
        </div>
        <div class="pc-cmp-body">
          ${dpsBadge}
          ${defHtml}
          ${propsHtml}
          ${modsHtml}
          ${missingHtml}
        </div>
      `;
    }

    let lastRenderedRaw = "";

    function render() {
      if (!spec || !spec.item) {
        lastRenderedRaw = "";
        rootEl.innerHTML = `
          <div class="panel" style="height:100%;display:flex;align-items:center;justify-content:center;padding:32px;text-align:center">
            <div style="max-width:420px;color:var(--text-dim)">
              <div style="font-size:16px;font-weight:700;color:var(--gold);margin-bottom:8px">PoE2 Price Checker Ready</div>
              <div>Hover any item in Path of Exile 2 and press <kbd>Ctrl+D</kbd> (or paste item text on the left) to inspect mod tiers, open affixes, smart median valuation, and hover-diff live listings.</div>
            </div>
          </div>`;
        return;
      }

      const it = spec.item;
      const val = result?.valuation || null;
      const listings = result?.listings || [];
      const curListing = hoveredIdx >= 0 && hoveredIdx < listings.length ? listings[hoveredIdx] : null;
      const showCompareCard = !!curListing;

      // Chips row
      const chips = [];
      if (it.gemLevel > 0) chips.push(`<span class="pc-chip">Lvl ${it.gemLevel}</span>`);
      if (it.itemLevel > 0) chips.push(`<span class="pc-chip">ilvl ${it.itemLevel}</span>`);
      if (it.quality > 0) chips.push(`<span class="pc-chip">Q +${it.quality}%</span>`);
      if (it.sockets > 0) chips.push(`<span class="pc-chip">${it.sockets} Socket${it.sockets > 1 ? "s" : ""}</span>`);
      const affLbl = affixSummaryLabel(it.affixes);
      if (affLbl) chips.push(`<span class="pc-chip affix">${esc(affLbl)}</span>`);
      if (it.craftingNote) chips.push(`<span class="pc-chip craft">${esc(it.craftingNote)}</span>`);
      if (it.corrupted) chips.push(`<span class="pc-chip corrupted">Corrupted</span>`);
      if (it.sanctified) chips.push(`<span class="pc-chip sanctified">Sanctified</span>`);
      if (it.waystoneTier > 0) chips.push(`<span class="pc-chip">Waystone T${it.waystoneTier}</span>`);
      for (const wt of (it.waystoneTags || [])) {
        chips.push(`<span class="pc-chip danger-${esc(wt.severity)}">${esc(wt.label)}</span>`);
      }

      // Valuation strip
      let estHtml = `<div class="pc-est-block"><div class="pc-est-main"><span class="pc-est-price" style="color:var(--text-dim)">${loading ? "Searching…" : "Ready"}</span></div><div class="pc-est-meta"><span>${loading ? "Querying GGG Trade API (10-item batch)…" : "Pick filters below or click Search"}</span></div></div>`;
      if (val && val.sampleCount > 0) {
        estHtml = `
          <div class="pc-est-block">
            <div class="pc-est-main">
              <span class="pc-est-price">${esc(val.primaryDisplay || "—")}</span>
              ${val.secondaryDisplay ? `<span class="pc-est-sec">${esc(val.secondaryDisplay)}</span>` : ""}
              <span class="pc-conf ${esc(val.confidence)}">${esc(val.confidence)}</span>
            </div>
            <div class="pc-est-meta">
              ${val.rangeDisplay ? `<span>IQR: <strong>${esc(val.rangeDisplay)}</strong></span>` : ""}
              <span>${val.instantBuyoutCount} buyout · ${val.inPersonCount} in-person</span>
              ${val.outlierCount > 0 ? `<span style="color:var(--amber)">${val.outlierCount} outlier${val.outlierCount > 1 ? "s" : ""} filtered</span>` : ""}
              ${val.formattedMedianFee ? `<span>med fee ${esc(val.formattedMedianFee)}</span>` : ""}
            </div>
          </div>`;
      } else if (result && !loading) {
        estHtml = `
          <div class="pc-est-block">
            <div class="pc-est-main"><span class="pc-est-price" style="color:var(--amber)">0 listings</span></div>
            <div class="pc-est-meta"><span>Try <strong>-10%</strong>, <strong>-20%</strong>, or <strong>Drop Weakest</strong></span></div>
          </div>`;
      }

      // Scout baseline badge
      let scoutHtml = "";
      if (scout && scout.priceDiv > 0) {
        const trend = scout.hasTrend ? `${scout.changePct > 0 ? "+" : ""}${Math.round(scout.changePct)}%` : "";
        let scoutVal = "";
        if (scout.priceDiv >= 0.85) {
          scoutVal = `${scout.priceDiv >= 10 ? Math.round(scout.priceDiv) : scout.priceDiv.toFixed(1)} div`;
        } else if (scout.priceChaos >= 1.5) {
          scoutVal = `${Math.round(scout.priceChaos)}c`;
        } else if (scout.priceExalt > 0) {
          scoutVal = `${Math.max(1, Math.round(scout.priceExalt))} ex`;
        } else {
          scoutVal = `${scout.priceChaos.toFixed(1)}c`;
        }
        scoutHtml = `<div class="pc-scout-pill" title="poe2scout.com 7d market baseline (0 GGG API calls)">
          <span>Scout: ${esc(scoutVal)}</span>
          ${renderSparklineSVG(scout.history, scout.changePct)}
          ${trend ? `<span>${esc(trend)}</span>` : ""}
        </div>`;
      }

      // Histogram
      let histHtml = "";
      if (val && Array.isArray(val.histogram) && val.histogram.length > 0) {
        const maxCnt = Math.max(...val.histogram.map((b) => b.count), 1);
        histHtml = `<div class="pc-histogram" title="Price distribution clusters">${val.histogram.map((b) => {
          const h = Math.max(4, Math.round((b.count / maxCnt) * 22));
          const isOut = !!(b.hasOutlier || b.outlier);
          return `<div class="pc-bar-col">
            <div class="pc-bar-track"><div class="pc-bar-fill ${isOut ? "outlier" : ""}" style="height:${h}px" title="${esc(b.label)}: ${b.count} listing(s)${isOut ? " (outlier)" : ""}"></div></div>
            <div class="pc-bar-lbl">${esc(b.label)} <span style="color:var(--text-muted)">×${b.count}</span></div>
          </div>`;
        }).join("")}</div>`;
      }

      // Overlay header controls (Pin + Rate-limit + Close)
      const rlSum = summarizeRateLimitPill(rateLimits);
      const headerRight = mode === "overlay"
        ? `<div class="pc-header-controls">
             <div class="rl-wrap">
               <button type="button" class="pill pill-btn rl-pill pc-ov-rl-pill ${rlSum.cls}" aria-haspopup="dialog" aria-expanded="false" title="Live GGG API rate-limit budget">${esc(rlSum.text)}</button>
               <div class="rl-popover pc-ov-rl-pop hidden" role="dialog" aria-label="GGG API Rate Limits"></div>
             </div>
             <button type="button" class="pc-btn-pin ${pinned ? "is-pinned" : ""}" aria-pressed="${pinned}" title="${pinned ? "Pinned: stays open when clicking outside (click to unpin)" : "Pin overlay so it stays open when clicking outside"}"><svg class="ui-svg ui-svg-sm" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 17v5"/><path d="M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z"/></svg>${pinned ? "Pinned" : "Pin"}</button>
             <button type="button" class="btn btn-icon pc-btn-close" aria-label="Close overlay" title="Close (Esc)"><svg class="ui-svg ui-svg-sm" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M18 6L6 18M6 6l12 12"/></svg></button>
           </div>`
        : `<div class="pc-header-controls">
             ${scoutHtml}
             <span class="badge">${esc(spec.league || "League")}</span>
           </div>`;

      // Identity / Meta toggle pills
      const isGem = (it.rarity || "").toLowerCase() === "gem" || (it.itemClass || "").toLowerCase().includes("gem");
      const metaPills = [];
      if (it.baseType) {
        metaPills.push(`<label class="pc-meta-pill ${spec.useBaseType ? "on" : ""}"><input type="checkbox" class="pc-meta-cb" data-field="useBaseType" ${spec.useBaseType ? "checked" : ""}/> Base: ${esc(it.baseType)}</label>`);
      }
      if (spec.category && !isGem) {
        metaPills.push(`<label class="pc-meta-pill ${spec.useCategory ? "on" : ""}"><input type="checkbox" class="pc-meta-cb" data-field="useCategory" ${spec.useCategory ? "checked" : ""}/> Class: ${esc(it.itemClass)}</label>`);
      }
      if (it.gemLevel > 0) {
        metaPills.push(`<label class="pc-meta-pill ${spec.gemLevelEnabled ? "on" : ""}"><input type="checkbox" class="pc-meta-cb" data-field="gemLevelEnabled" ${spec.gemLevelEnabled ? "checked" : ""}/> Gem Lvl ≥ <input type="text" inputmode="numeric" class="pc-meta-num" data-field="gemLevelMin" data-en="gemLevelEnabled" value="${spec.gemLevelMin || it.gemLevel}" title="Type or scroll mouse wheel (press Enter or Search to query)"/></label>`);
      }
      if (it.quality > 0 || isGem) {
        metaPills.push(`<label class="pc-meta-pill ${spec.qualityEnabled ? "on" : ""}"><input type="checkbox" class="pc-meta-cb" data-field="qualityEnabled" ${spec.qualityEnabled ? "checked" : ""}/> Quality ≥ <input type="text" inputmode="numeric" class="pc-meta-num" data-field="qualityMin" data-en="qualityEnabled" value="${spec.qualityMin || it.quality || 20}" title="Type or scroll mouse wheel (press Enter or Search to query)"/></label>`);
      }
      if (it.itemLevel > 0) {
        metaPills.push(`<label class="pc-meta-pill ${spec.ilvlEnabled ? "on" : ""}"><input type="checkbox" class="pc-meta-cb" data-field="ilvlEnabled" ${spec.ilvlEnabled ? "checked" : ""}/> ilvl ≥ <input type="text" inputmode="numeric" class="pc-meta-num" data-field="ilvlMin" data-en="ilvlEnabled" value="${spec.ilvlMin || it.itemLevel}" title="Type or scroll mouse wheel (press Enter or Search to query)"/></label>`);
      }
      if (it.sockets > 0) {
        const sockLbl = isGem ? "Gem Sockets" : "Sockets";
        metaPills.push(`<label class="pc-meta-pill ${spec.socketsEnabled ? "on" : ""}"><input type="checkbox" class="pc-meta-cb" data-field="socketsEnabled" ${spec.socketsEnabled ? "checked" : ""}/> ${sockLbl} ≥ <input type="text" inputmode="numeric" class="pc-meta-num" data-field="socketsMin" data-en="socketsEnabled" value="${spec.socketsMin || it.sockets}" title="Type or scroll mouse wheel (press Enter or Search to query)"/></label>`);
      }
      if (it.waystoneTier > 0) {
        metaPills.push(`<label class="pc-meta-pill ${spec.waystoneTierOn ? "on" : ""}"><input type="checkbox" class="pc-meta-cb" data-field="waystoneTierOn" ${spec.waystoneTierOn ? "checked" : ""}/> Tier ≥ <input type="text" inputmode="numeric" class="pc-meta-num" data-field="waystoneTierMin" data-en="waystoneTierOn" value="${spec.waystoneTierMin || it.waystoneTier}" title="Type or scroll mouse wheel (press Enter or Search to query)"/></label>`);
      }
      const rf = spec.rarityFilter || "";
      if (!isGem && (it.rarity || "").toLowerCase() !== "currency") {
        metaPills.push(`<label class="pc-meta-pill ${rf ? "on" : ""}">Rarity:
          <select class="pc-meta-sel" data-field="rarityFilter">
            <option value="" ${rf === "" ? "selected" : ""}>Any</option>
            <option value="nonunique" ${rf === "nonunique" ? "selected" : ""}>Non-Unique</option>
            <option value="normal" ${rf === "normal" ? "selected" : ""}>Normal</option>
            <option value="magic" ${rf === "magic" ? "selected" : ""}>Magic</option>
            <option value="rare" ${rf === "rare" ? "selected" : ""}>Rare</option>
            <option value="unique" ${rf === "unique" ? "selected" : ""}>Unique</option>
          </select>
        </label>`);
      }
      metaPills.push(`<label class="pc-meta-pill ${spec.corrupted !== "any" ? "on" : ""}">Corrupted:
        <select class="pc-meta-sel" data-field="corrupted">
          <option value="any" ${spec.corrupted === "any" ? "selected" : ""}>Any</option>
          <option value="false" ${spec.corrupted === "false" ? "selected" : ""}>No</option>
          <option value="true" ${spec.corrupted === "true" ? "selected" : ""}>Yes</option>
        </select>
      </label>`);

      function renderNumBox(cls, dataAttr, idx, placeholder, val, baseVal, disabled, ariaDesc) {
        const valStr = (val !== null && val !== undefined && val !== "") ? String(val) : "";
        const boundName = placeholder === "max" ? "Maximum" : "Minimum";
        return `
          <div class="pc-num-wrap ${disabled ? "is-disabled" : ""}">
            <input type="text" inputmode="decimal" class="pc-num-input ${cls}" ${dataAttr}="${idx}" data-base="${baseVal ?? ""}" placeholder="${placeholder}" aria-label="${esc(`${boundName} ${ariaDesc || "value"}`)}" value="${esc(valStr)}" ${disabled ? "disabled" : ""} title="Type, click arrows, or scroll mouse wheel (Shift = ×5; Enter to search)" />
            <div class="pc-spin">
              <button type="button" class="pc-spin-btn" data-dir="1" tabindex="-1" aria-hidden="true" ${disabled ? "disabled" : ""} title="Increase (+1, Shift +5)">▲</button>
              <button type="button" class="pc-spin-btn" data-dir="-1" tabindex="-1" aria-hidden="true" ${disabled ? "disabled" : ""} title="Decrease (-1, Shift -5)">▼</button>
            </div>
          </div>
        `;
      }

      // Prop + Stat Filter Rows split into Total (Pseudo) vs Raw (Affixes) mode.
      const hasModeSplit =
        (spec.propFilters || []).length > 0 ||
        (spec.statFilters || []).some((sf) => sf.rolledInto || sf.isPseudo);
      const filterMode = hasModeSplit ? (spec.filterMode === "raw" ? "raw" : "total") : "raw";

      let visibleTotal = 0;
      let visibleActive = 0;

      const propRows = filterMode === "total"
        ? (spec.propFilters || []).map((pf, idx) => {
            visibleTotal++;
            if (pf.enabled) visibleActive++;
            const qBadge = pf.q20 ? `<span class="pc-q20-pill" title="Normalized to 20% quality (PoE2 floors down)">Q20</span>` : "";
            return `
              <div class="pc-mod-row ${pf.enabled ? "enabled" : ""}">
                <label class="pc-mod-toggle">
                  <input type="checkbox" class="pc-prop-cb" data-pidx="${idx}" aria-label="${esc(`Filter by ${pf.label}`)}" ${pf.enabled ? "checked" : ""} />
                  <span class="pc-tier-badge prop">Pseudo</span>
                  <div class="pc-mod-text-wrap"><div class="pc-mod-text">${esc(pf.label)}: <span class="mod-num">${pf.value}</span>${qBadge}</div></div>
                </label>
                ${renderNumBox("pc-prop-min", "data-pidx", idx, "min", pf.min, pf.value, false, pf.label)}
                ${renderNumBox("pc-prop-max", "data-pidx", idx, "max", pf.max, pf.value, false, pf.label)}
              </div>
            `;
          })
        : [];

      const renderStatRow = (sf, idx) => {
        const badge = sf.tierLabel || (sf.isPseudo ? "Pseudo" : (sf.category || "exp").slice(0, 3).toUpperCase());
        const rollPct = Number.isFinite(sf.rollPct) ? sf.rollPct : 0;
        const rollMeter = sf.hasRollRange
          ? `<div class="pc-roll-meter">
               <span>${sf.rollMin}–${sf.rollMax}</span>
               <div class="pc-roll-bar ${rollPct >= 80 ? "high" : ""}"><span style="width:${rollPct}%"></span></div>
               <span>${rollPct}%</span>
             </div>`
          : "";
        const numDis = sf.unmatched || !sf.hasValue;
        // Show an inline origin tag for special affix types (Fractured / Desecrated / Crafted / Mutated)
        // when the badge is showing a tier like "S1" or "P2".
        const orig = !sf.isPseudo && !isNonAffixCategory(sf.category) ? modOriginTag(sf.category) : null;
        const showOrigPill = orig && badge.toLowerCase() !== orig.label.toLowerCase();
        const origPill = showOrigPill ? `<span class="pc-mod-origin ${esc(orig.cls)}">${esc(orig.label)}</span>` : "";
        return `
          <div class="pc-mod-row ${sf.enabled ? "enabled" : ""} ${sf.unmatched ? "unmatched" : ""}" title="${sf.unmatched ? "Not matched in GGG stat table — click Sync Trade Data in Settings" : esc(sf.text)}">
            <label class="pc-mod-toggle">
              <input type="checkbox" class="pc-stat-cb" data-sidx="${idx}" aria-label="${esc(`Filter by ${sf.text}`)}" ${sf.enabled ? "checked" : ""} ${sf.unmatched ? "disabled" : ""} />
              <span class="pc-tier-badge ${tierBadgeClass(sf)}">${esc(badge)}</span>
              <div class="pc-mod-text-wrap">
                <div class="pc-mod-text">${origPill}${highlightNumbers(sf.text)}</div>
                ${rollMeter}
              </div>
            </label>
            ${renderNumBox("pc-stat-min", "data-sidx", idx, "min", sf.min, sf.value, numDis, sf.text)}
            ${renderNumBox("pc-stat-max", "data-sidx", idx, "max", sf.max, sf.value, numDis, sf.text)}
          </div>
        `;
      };

      const pseudoRows = [];
      const nonAffixRows = [];
      const affixRows = [];
      (spec.statFilters || []).forEach((sf, idx) => {
        if (filterMode === "total" && sf.rolledInto) return;
        if (filterMode === "raw" && sf.isPseudo) return;
        visibleTotal++;
        if (sf.enabled) visibleActive++;
        const html = renderStatRow(sf, idx);
        if (sf.isPseudo) {
          pseudoRows.push(html);
        } else if (isNonAffixCategory(sf.category)) {
          nonAffixRows.push(html);
        } else {
          affixRows.push(html);
        }
      });

      const modeBarHtml = hasModeSplit
        ? `<div class="pc-mode-bar">
             <div class="pc-mode-tabs" role="tablist" aria-label="Filter mode">
               <button type="button" class="pc-mode-tab ${filterMode === "total" ? "active" : ""}" role="tab" aria-selected="${filterMode === "total"}" data-mode="total" title="Overall Q20 stats & pseudo sums — switches to Class / Any rarity">Total</button>
               <button type="button" class="pc-mode-tab ${filterMode === "raw" ? "active" : ""}" role="tab" aria-selected="${filterMode === "raw"}" data-mode="raw" title="Selectable raw affixes — switches to exact Base Type & rarity">Raw</button>
             </div>
             <span class="pc-active-count" title="Active filters driving the search in this tab">${visibleActive} / ${visibleTotal} active</span>
           </div>`
        : (visibleTotal > 0
            ? `<div class="pc-mode-bar pc-mode-bar-solo"><span class="pc-active-count">${visibleActive} / ${visibleTotal} active</span></div>`
            : "");

      const filterGroups = [];
      if (propRows.length > 0 || pseudoRows.length > 0) {
        filterGroups.push(`
          <div class="pc-mod-group">
            <div class="pc-mod-group-hdr"><span>Stats &amp; Totals</span></div>
            <div class="pc-mod-list">${propRows.join("")}${pseudoRows.join("")}</div>
          </div>`);
      }
      if (nonAffixRows.length > 0) {
        filterGroups.push(`
          <div class="pc-mod-group">
            <div class="pc-mod-group-hdr"><span>Implicit · Enchant · Runes</span></div>
            <div class="pc-mod-list">${nonAffixRows.join("")}</div>
          </div>`);
      }
      if (affixRows.length > 0) {
        filterGroups.push(`
          <div class="pc-mod-group">
            <div class="pc-mod-group-hdr"><span>Affixes</span>${affLbl ? `<span class="pc-mod-group-meta">${esc(affLbl)}</span>` : ""}</div>
            <div class="pc-mod-list">${affixRows.join("")}</div>
          </div>`);
      }
      const filterGroupsHtml = filterGroups.join("");

      // Listings Table
      let resultsBody = `<tr><td colspan="5" style="text-align:center;padding:20px;color:var(--text-dim)">${loading ? "Fetching live PoE2 listings…" : "No listings loaded yet."}</td></tr>`;
      if (listings.length > 0) {
        const rowsHtml = listings.map((l, idx) => {
          const isOut = !!(l.outlier || l.isOutlier);
          return `
          <tr class="pc-listing-row ${isOut ? "outlier" : ""} ${idx === hoveredIdx ? "hovered" : ""}" tabindex="0" data-idx="${idx}">
            <td>
              <div class="pc-price-cell">
                ${l.currencyIcon ? `<img class="pc-cur-icon" src="${esc(l.currencyIcon)}" alt=""/>` : ""}
                <span>${esc(l.priceDisplay)}</span>
                ${isOut ? `<span class="pc-outlier-tag" title="${esc(l.outlierReason || "Filtered price outlier")}">${esc(l.outlierReason || "outlier")}</span>` : ""}
              </div>
            </td>
            <td style="font-family:var(--mono);font-size:12.5px;color:var(--text-dim)">${esc(l.formattedFee || "—")}</td>
            <td style="font-family:var(--mono);font-size:12.5px;color:var(--text-dim)">${esc(l.ageLabel)}</td>
            <td><span class="pc-method-tag ${l.instantBuyout ? "" : "inperson"}">${esc(l.methodLabel)}</span></td>
            <td style="font-size:12.5px;color:var(--text-dim);max-width:125px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="${esc(l.seller)}">${esc(l.seller)}</td>
          </tr>
        `;
        }).join("");
        const moreRowHtml = result && result.hasMore
          ? `<tr class="pc-load-more-row"><td colspan="5"><button type="button" class="btn btn-subtle pc-btn-more" ${loading ? "disabled" : ""}>${loading ? "Loading…" : "Load +10 listings"}</button></td></tr>`
          : "";
        resultsBody = rowsHtml + moreRowHtml;
      }

      const resultsMeta = result
        ? `${result.fetched} / ${result.totalHits.toLocaleString()} shown${result.fromCache ? " · cached" : ` · ${result.latencyMs}ms`}`
        : "Hover or focus a listing to compare";

      const hasResultsView = listings.length > 0 || loading;
      const filterStyle = hasResultsView && filtersHeightPx >= 110 ? `style="height:${filtersHeightPx}px"` : "";

      const itemKey = `${spec.item.raw || ""}|${spec.item.displayName || ""}`;
      const sameItem = itemKey === lastRenderedRaw;
      const viewEl = rootEl.closest(".view");
      const prevViewScroll = sameItem ? (viewEl?.scrollTop || 0) : 0;
      const prevCardScroll = sameItem ? (rootEl.querySelector(".pc-main-card")?.scrollTop || 0) : 0;
      const prevFiltersScroll = sameItem ? (rootEl.querySelector(".pc-filters-section")?.scrollTop || 0) : 0;
      const prevResultsScroll = sameItem ? (rootEl.querySelector(".pc-results-scroll")?.scrollTop || 0) : 0;
      const prevCmpScroll = sameItem ? (rootEl.querySelector(".pc-cmp-body")?.scrollTop || 0) : 0;
      lastRenderedRaw = itemKey;

      // The rebuild replaces the segmented controls; keep their highlight gliding
      const slideSegments = window.SegGlide.carry(rootEl, [".pc-seg", ".pc-mode-tabs"]);
      rootEl.innerHTML = `
        <div class="pc-workbench ${mode === "overlay" ? "overlay-mode" : ""} ${showCompareCard ? "has-hover-card" : ""}">
          <div class="pc-main-card">
            <div class="pc-card-top">
              <div class="pc-item-header ${rarityClass(it.rarity)}">
                <div class="pc-header-top">
                  <div style="min-width:0">
                    <div class="pc-item-title ${rarityClass(it.rarity)}">${esc(it.displayName || it.baseType)}</div>
                    <div class="pc-item-sub">${esc(it.itemClass)}${it.name && it.baseType && it.name !== it.baseType ? ` · ${esc(it.baseType)}` : ""}</div>
                  </div>
                  ${headerRight}
                </div>
                <div class="pc-badges-row">${chips.join("")}${mode === "overlay" ? scoutHtml : ""}</div>
              </div>

              <div class="pc-val-strip">
                ${estHtml}
                ${histHtml}
              </div>

              <div class="pc-toolbar">
                <div class="pc-seg" role="radiogroup" aria-label="Listing status">
                  <button type="button" class="pc-seg-btn ${spec.status === "securable" ? "active" : ""}" role="radio" aria-checked="${spec.status === "securable"}" data-status="securable">Instant Buyout</button>
                  <button type="button" class="pc-seg-btn ${spec.status === "available" ? "active" : ""}" role="radio" aria-checked="${spec.status === "available"}" data-status="available">All Online</button>
                  <button type="button" class="pc-seg-btn ${spec.status === "any" ? "active" : ""}" role="radio" aria-checked="${spec.status === "any"}" data-status="any">Any</button>
                </div>
                <div class="pc-quick-btns">
                  <button type="button" class="btn btn-subtle pc-btn-relax10" title="Lower all checked min rolls by 10%">-10%</button>
                  <button type="button" class="btn btn-subtle pc-btn-relax20" title="Lower all checked min rolls by 20%">-20%</button>
                  <button type="button" class="btn btn-subtle pc-btn-drop" title="Uncheck the least important active mod">Drop Mod</button>
                  <button type="button" class="btn btn-subtle pc-btn-base" title="Check value of the clean base type + ilvl">Base Value</button>
                  <button type="button" class="btn btn-subtle pc-btn-open-trade-top" ${tradeUrl ? "" : "disabled"} title="Open this exact search on pathofexile2.com">Trade Website ↗</button>
                  <button type="button" class="btn btn-gold pc-btn-search" ${loading ? "disabled" : ""}>${loading ? "Searching…" : "Search"}</button>
                </div>
              </div>
            </div>

            ${errMsg ? `<div class="pc-error-banner ${errIsWarn ? "warn" : ""}" role="alert">${esc(errMsg)}</div>` : ""}

            <div class="pc-body-scroll ${hasResultsView ? "has-results" : ""}">
              <div class="pc-filters-section" ${filterStyle}>
                <div class="pc-meta-toggles">${metaPills.join("")}</div>
                ${modeBarHtml}
                <div class="pc-mod-groups">${filterGroupsHtml}</div>
              </div>

              <div class="pc-resizer-h" role="separator" aria-orientation="horizontal" aria-label="Resize filters and listings" tabindex="0" title="Drag to resize filters vs listings (double-click to reset)">
                <span class="resizer-grip"></span>
              </div>

              <div class="pc-results-section">
                <div class="pc-results-head">
                  <span class="pc-results-title">Live Trade Listings</span>
                  <div class="pc-results-head-right">
                    <span class="pc-results-meta">${esc(resultsMeta)}</span>
                  </div>
                </div>
                <div class="pc-results-scroll">
                  <table class="pc-results-table">
                    <thead>
                      <tr>
                        <th>Price</th>
                        <th>Fee</th>
                        <th>Age</th>
                        <th>Type</th>
                        <th>Seller</th>
                      </tr>
                    </thead>
                    <tbody>${resultsBody}</tbody>
                  </table>
                </div>
              </div>
            </div>
          </div>

          <aside class="pc-compare-pane ${!showCompareCard ? "hidden" : ""}">
            ${renderCompareCardHTML(curListing)}
          </aside>
        </div>
      `;
      slideSegments();

      wireRenderedEvents();
      updateOverlayRatePill();
      if (sameItem) {
        if (viewEl && prevViewScroll > 0) viewEl.scrollTop = prevViewScroll;
        const cardEl = rootEl.querySelector(".pc-main-card");
        if (cardEl && prevCardScroll > 0) cardEl.scrollTop = prevCardScroll;
        const fEl = rootEl.querySelector(".pc-filters-section");
        if (fEl && prevFiltersScroll > 0) fEl.scrollTop = prevFiltersScroll;
        const rEl = rootEl.querySelector(".pc-results-scroll");
        if (rEl && prevResultsScroll > 0) rEl.scrollTop = prevResultsScroll;
        const cEl = rootEl.querySelector(".pc-cmp-body");
        if (cEl && prevCmpScroll > 0) cEl.scrollTop = prevCmpScroll;
      }
    }

    function wireRenderedEvents() {
      // Status segmented buttons
      rootEl.querySelectorAll(".pc-seg-btn").forEach((b) => {
        b.addEventListener("click", () => {
          spec.status = b.dataset.status;
          render();
          executeSearch();
        });
      });

      // Quick actions
      rootEl.querySelector(".pc-btn-relax10")?.addEventListener("click", () => mutateSpec("relax", 10));
      rootEl.querySelector(".pc-btn-relax20")?.addEventListener("click", () => mutateSpec("relax", 20));
      rootEl.querySelector(".pc-btn-drop")?.addEventListener("click", () => mutateSpec("dropWeakest"));
      rootEl.querySelector(".pc-btn-base")?.addEventListener("click", () => mutateSpec("cleanBase"));
      const searchBtn = rootEl.querySelector(".pc-btn-search");
      if (searchBtn) {
        searchBtn.addEventListener("click", () => executeSearch());
        searchBtn.addEventListener("mouseenter", () => {
          if (!autoSearch || loading || !spec) return;
          if (result && specSig() === lastSearchedSig) return;
          clearTimeout(hoverSearchTimer);
          hoverSearchTimer = setTimeout(() => {
            hoverSearchTimer = null;
            if (!loading && spec && !(result && specSig() === lastSearchedSig)) {
              executeSearch();
            }
          }, 220);
        });
        searchBtn.addEventListener("mouseleave", () => {
          clearTimeout(hoverSearchTimer);
          hoverSearchTimer = null;
        });
      }
      rootEl.querySelector(".pc-btn-more")?.addEventListener("click", () => loadMore());
      rootEl.querySelector(".pc-btn-open-trade-top")?.addEventListener("click", () => {
        if (tradeUrl) transport.openURL(tradeUrl);
      });

      // Draggable horizontal splitter between Filters and Live Trade Listings
      const filtersEl = rootEl.querySelector(".pc-filters-section");
      const bodyScrollEl = rootEl.querySelector(".pc-body-scroll");
      const pcResizer = rootEl.querySelector(".pc-resizer-h");
      if (filtersEl && bodyScrollEl && pcResizer) {
        const saveSplit = (px) => {
          filtersHeightPx = px;
          try {
            if (px > 0) localStorage.setItem(splitStorageKey, String(px));
            else localStorage.removeItem(splitStorageKey);
          } catch {}
        };
        pcResizer.addEventListener("dblclick", () => {
          filtersEl.style.height = "";
          saveSplit(0);
        });
        pcResizer.addEventListener("keydown", (ev) => {
          if (ev.key !== "ArrowUp" && ev.key !== "ArrowDown") return;
          ev.preventDefault();
          const bodyH = bodyScrollEl.getBoundingClientRect().height;
          const maxH = Math.max(140, bodyH - 135);
          const curH = filtersEl.getBoundingClientRect().height;
          const next = Math.min(maxH, Math.max(110, Math.round(curH + (ev.key === "ArrowDown" ? 22 : -22))));
          filtersEl.style.height = `${next}px`;
          saveSplit(next);
        });
        pcResizer.addEventListener("mousedown", (ev) => {
          ev.preventDefault();
          const startY = ev.clientY;
          const startH = filtersEl.getBoundingClientRect().height;
          const bodyH = bodyScrollEl.getBoundingClientRect().height;
          const maxH = Math.max(140, bodyH - 135);
          pcResizer.classList.add("dragging");
          document.body.style.cursor = "ns-resize";

          const onMove = (e) => {
            const next = Math.min(maxH, Math.max(110, Math.round(startH + (e.clientY - startY))));
            filtersEl.style.height = `${next}px`;
          };
          const onUp = () => {
            pcResizer.classList.remove("dragging");
            document.body.style.cursor = "";
            saveSplit(Math.round(filtersEl.getBoundingClientRect().height));
            window.removeEventListener("mousemove", onMove);
            window.removeEventListener("mouseup", onUp);
          };
          window.addEventListener("mousemove", onMove);
          window.addEventListener("mouseup", onUp);
        });
      }

      // Total (Pseudo) | Raw (Base Item Affixes) mode switch
      rootEl.querySelectorAll(".pc-mode-tab").forEach((btn) => {
        btn.addEventListener("click", () => {
          const next = btn.dataset.mode === "raw" ? "raw" : "total";
          if ((spec.filterMode || "total") === next) return;
          spec.filterMode = next;
          const rLow = (spec.item?.rarity || "").toLowerCase();
          if (rLow !== "unique") {
            if (next === "total") {
              if (spec.category) {
                spec.useCategory = true;
                spec.useBaseType = false;
              } else if (spec.item?.baseType) {
                spec.useBaseType = true;
                spec.useCategory = false;
              }
              spec.rarityFilter = "";
            } else {
              if (spec.item?.baseType) {
                spec.useBaseType = true;
                spec.useCategory = false;
              }
              if (rLow === "normal" || rLow === "magic" || rLow === "rare") {
                spec.rarityFilter = rLow;
              }
            }
          }
          render();
        });
      });

      // Overlay controls
      rootEl.querySelector(".pc-btn-close")?.addEventListener("click", () => {
        if (onClose) onClose();
      });
      rootEl.querySelector(".pc-btn-pin")?.addEventListener("click", () => {
        pinned = !pinned;
        if (onPinChange) onPinChange(pinned);
        render();
      });
      const ovRlPill = rootEl.querySelector(".pc-ov-rl-pill");
      const ovRlPop = rootEl.querySelector(".pc-ov-rl-pop");
      if (ovRlPill && ovRlPop) {
        ovRlPill.addEventListener("click", (ev) => {
          ev.stopPropagation();
          const open = ovRlPop.classList.contains("hidden");
          ovRlPop.classList.toggle("hidden", !open);
          ovRlPill.setAttribute("aria-expanded", String(open));
        });
      }

      // Meta toggles
      rootEl.querySelectorAll(".pc-meta-cb").forEach((cb) => {
        cb.addEventListener("change", () => {
          spec[cb.dataset.field] = cb.checked;
          if (cb.dataset.field === "useBaseType" && cb.checked) spec.useCategory = false;
          if (cb.dataset.field === "useCategory" && cb.checked) spec.useBaseType = false;
          render();
        });
      });
      function stepNumericInput(inp, dir, shiftKey) {
        if (!inp || inp.disabled) return;
        const cur = parseNumVal(inp.value);
        const base = parseNumVal(inp.dataset.base);
        const isMeta = inp.classList.contains("pc-meta-num");
        const isFrac = isFracInput(inp, cur);
        let step = isFrac ? 0.5 : 1;
        if (shiftKey) step = isFrac ? 2 : 5;

        let next;
        if (cur === null) {
          next = base !== null ? Math.floor(base) + dir * step : Math.max(1, dir * step);
        } else {
          next = cur + dir * step;
        }
        if (isMeta || !allowsNegativeInput(inp)) {
          const minAllowed = isFrac ? 0.1 : 1;
          if (next < minAllowed) next = minAllowed;
        }
        inp.value = formatStepped(next, isFrac);
        syncNumericInput(inp, true);
      }

      // Meta numeric pills: type or mouse wheel — no auto-search while dialing; Enter runs Search.
      rootEl.querySelectorAll(".pc-meta-num").forEach((inp) => {
        inp.addEventListener("input", () => syncNumericInput(inp, false));
        inp.addEventListener("change", () => syncNumericInput(inp, true));
        inp.addEventListener("blur", () => syncNumericInput(inp, true, false));
        inp.addEventListener("wheel", (ev) => {
          ev.preventDefault();
          ev.stopPropagation();
          stepNumericInput(inp, ev.deltaY < 0 ? 1 : -1, ev.shiftKey);
        }, { passive: false });
        inp.addEventListener("keydown", (ev) => {
          if (ev.key === "ArrowUp" || ev.key === "ArrowDown") {
            ev.preventDefault();
            stepNumericInput(inp, ev.key === "ArrowUp" ? 1 : -1, ev.shiftKey);
          } else if (ev.key === "Enter") {
            ev.preventDefault();
            executeSearch();
          }
        });
      });
      rootEl.querySelectorAll(".pc-meta-sel").forEach((sel) => {
        sel.addEventListener("change", () => {
          spec[sel.dataset.field] = sel.value;
          render();
        });
      });

      // Property filter checkboxes
      rootEl.querySelectorAll(".pc-prop-cb").forEach((cb) => {
        cb.addEventListener("change", () => {
          const i = parseInt(cb.dataset.pidx, 10);
          spec.propFilters[i].enabled = cb.checked;
          cb.closest(".pc-mod-row")?.classList.toggle("enabled", cb.checked);
          updateActiveCountBadge();
        });
      });

      // Stat filter checkboxes
      rootEl.querySelectorAll(".pc-stat-cb").forEach((cb) => {
        cb.addEventListener("change", () => {
          const i = parseInt(cb.dataset.sidx, 10);
          spec.statFilters[i].enabled = cb.checked;
          cb.closest(".pc-mod-row")?.classList.toggle("enabled", cb.checked);
          updateActiveCountBadge();
        });
      });

      // Min/Max numeric inputs: dark custom stepper arrows + mouse wheel + Enter to search (no auto-search on step!).
      rootEl.querySelectorAll(".pc-num-wrap").forEach((wrap) => {
        const inp = wrap.querySelector(".pc-num-input");
        if (!inp) return;
        inp.addEventListener("input", () => syncNumericInput(inp, false));
        inp.addEventListener("change", () => syncNumericInput(inp, true));
        inp.addEventListener("blur", () => syncNumericInput(inp, true, false));
        inp.addEventListener("keydown", (ev) => {
          if (ev.key === "ArrowUp" || ev.key === "ArrowDown") {
            ev.preventDefault();
            stepNumericInput(inp, ev.key === "ArrowUp" ? 1 : -1, ev.shiftKey);
          } else if (ev.key === "Enter") {
            ev.preventDefault();
            executeSearch();
          }
        });
        wrap.addEventListener("wheel", (ev) => {
          if (inp.disabled) return;
          ev.preventDefault();
          ev.stopPropagation();
          stepNumericInput(inp, ev.deltaY < 0 ? 1 : -1, ev.shiftKey);
        }, { passive: false });
        wrap.querySelectorAll(".pc-spin-btn").forEach((btn) => {
          btn.addEventListener("click", (ev) => {
            ev.preventDefault();
            ev.stopPropagation();
            const dir = parseInt(btn.dataset.dir, 10) || 1;
            stepNumericInput(inp, dir, ev.shiftKey);
          });
        });
      });

      // Listing hover + keyboard focus/arrow navigation -> instant CompareCard!
      const allRows = Array.from(rootEl.querySelectorAll(".pc-listing-row"));
      allRows.forEach((tr) => {
        const idx = parseInt(tr.dataset.idx, 10);
        tr.addEventListener("mouseenter", () => setHoverIdx(idx));
        tr.addEventListener("focus", () => setHoverIdx(idx));
        tr.addEventListener("click", (ev) => {
          if (ev.target.closest("button")) return;
          setHoverIdx(idx);
        });
        tr.addEventListener("keydown", (ev) => {
          if (ev.key === "ArrowDown" || ev.key === "ArrowUp") {
            ev.preventDefault();
            const pos = allRows.indexOf(tr);
            const nextPos = ev.key === "ArrowDown"
              ? Math.min(allRows.length - 1, pos + 1)
              : Math.max(0, pos - 1);
            allRows[nextPos]?.focus();
          } else if (ev.key === "h" || ev.key === "H") {
            const tpBtn = tr.querySelector(".pc-act-tp");
            if (tpBtn) { ev.preventDefault(); tpBtn.click(); }
          } else if (ev.key === "w" || ev.key === "W") {
            const wBtn = tr.querySelector(".pc-act-w");
            if (wBtn) { ev.preventDefault(); wBtn.click(); }
          }
        });
      });
    }

    render();

    return {
      loadPrepared,
      applyResult,
      executeSearch,
      setSettings,
      setRateLimits,
      refreshTheme: () => { if (spec) render(); },
      isPinned: () => pinned,
      setPinned: (v) => { pinned = !!v; render(); },
    };
  }

  window.PriceCheckUI = {
    mount,
    renderRateLimitPopover,
    summarizeRateLimitPill,
    esc,
    highlightNumbers,
    rarityClass,
  };
})();
