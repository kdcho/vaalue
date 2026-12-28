/* Fluid selection for segmented controls (Glass and Quiet).
   themes.css draws one highlight per control (::before) between its left and right edge.
   When the active button changes, the edge facing the new button runs ahead and the other
   follows, so the highlight stretches across like a drop instead of leaving a gap. */
window.SegGlide = (() => {
  "use strict";
  const SEGS = ".tabs, .ui-seg, .subtabs, .style-seg, .theme-seg, .pc-seg, .pc-mode-tabs";
  const LEAD = { duration: 240, easing: "cubic-bezier(0.25, 0.8, 0.3, 1)" };
  const TRAIL = { duration: 460, easing: "cubic-bezier(0.45, 0.05, 0.15, 1)" };
  const calm = matchMedia("(prefers-reduced-motion: reduce)");
  const running = new WeakMap();

  // Current highlight edges in px, including mid-glide. null when the style draws none.
  function edges(seg) {
    const cs = seg && getComputedStyle(seg, "::before");
    if (!cs || cs.content === "none" || cs.position !== "absolute") return null;
    const left = parseFloat(cs.left);
    const right = parseFloat(cs.right);
    return Number.isFinite(left) && Number.isFinite(right) ? { left, right } : null;
  }

  function glide(seg, from) {
    (running.get(seg) || []).forEach((a) => a.cancel());
    running.delete(seg);
    const to = from && !calm.matches ? edges(seg) : null;
    if (!to || (Math.abs(from.left - to.left) < 1 && Math.abs(from.right - to.right) < 1)) return;
    const toRight = to.left > from.left;
    const run = (side, timing) =>
      seg.animate([{ [side]: from[side] + "px" }, { [side]: to[side] + "px" }], { ...timing, pseudoElement: "::before" });
    running.set(seg, [run("left", toRight ? TRAIL : LEAD), run("right", toRight ? LEAD : TRAIL)]);
  }

  // Controls that stay in the page: start from the button that just lost .active.
  function watch(seg) {
    new MutationObserver((records) => {
      const old = records.find((r) => r.target.parentElement === seg && /(^|\s)active(\s|$)/.test(r.oldValue || ""))?.target;
      if (!old || old.classList.contains("active") || !old.offsetWidth) return;
      const busy = (running.get(seg) || []).some((a) => a.playState === "running");
      glide(seg, busy ? edges(seg) : { left: old.offsetLeft, right: seg.clientWidth - old.offsetLeft - old.offsetWidth });
    }).observe(seg, { subtree: true, attributes: true, attributeFilter: ["class"], attributeOldValue: true });
  }
  document.querySelectorAll(SEGS).forEach(watch);

  // Controls rebuilt by a render: call before replacing the HTML, then call the result after.
  function carry(root, selectors) {
    const before = selectors.map((sel) => edges(root.querySelector(sel)));
    return () => selectors.forEach((sel, i) => {
      const seg = before[i] && root.querySelector(sel);
      if (seg) glide(seg, before[i]);
    });
  }
  return { carry };
})();
