export const $ = (s) => document.querySelector(s),
  $$ = (s) => [...document.querySelectorAll(s)],
  clamp = (x, low = 0, high = 1) => Math.max(low, Math.min(x, high)),
  mix = (a, b, t) => a + (b - a) * t,
  cubic = (x) => x * x * (3 - 2 * x),
  ease = (x, l, h) => cubic(clamp((x - l) / (h - l)));
export const motion = matchMedia("(prefers-reduced-motion: reduce)"),
  mobile = matchMedia("(max-width:780px),(max-aspect-ratio:4/5)"),
  landscape = matchMedia("(max-height:560px) and (orientation:landscape)");
export function opacity(el, q) {
  el.style.opacity = clamp(q);
  el.style.visibility = q <= 0 ? "hidden" : "visible";
}

export const stage = $("#stage"),
  mast = $("#mast");
export let w, h, phone, headerHeight, appsTop, appUnit;

// Measure the sticky containers, whose svh stays stable when the mobile browser bar moves.
export function measure() {
  w = stage.clientWidth;
  h = stage.clientHeight;
  phone = mobile.matches && !landscape.matches;
  headerHeight = mast.offsetHeight;
  const apps = $("#apps");
  appsTop = apps.offsetTop;
  // Keep the last app still for 16% of a viewport before the deployment section.
  appUnit = (apps.offsetHeight - 1.16 * h) / 4;
}
