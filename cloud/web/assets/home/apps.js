import {
  $,
  $$,
  clamp,
  mix,
  ease,
  cubic,
  opacity,
  motion,
  mast,
  w,
  h,
  phone,
  headerHeight,
  appsTop,
  appUnit,
} from "./motion.js";
import { translate } from "../language.js";

const reel = $("#film"),
  appStories = $$(".story"),
  pigment = $(".pigment"),
  appTabs = $$("#appnav button"),
  rail = $(".rail"),
  propAction = $("#propAction"),
  appbar = $(".underline");
export let showing = 0;
let lastProgress = null;
const stories = $(".stories");

const palette = ["#1034ef", "#c8f3e3", "#d7bcff", "#f7f4ef", "#ff792e"];
// Keyframes: app progress, centre x/y and width/height (% of set),
// then rotation (deg), optional opacity and optional Y rotation (deg).

const footage = {
  binder: [
    [-1, 57, 116, 74, 62, 13, 0],
    [-0.06, 54, 47, 79, 66, -10],
    [1, 47, 51, 80, 67, -8],
    [1.79, 43, 103, 67, 56, -21, 0],
    [2.21, 51, 99, 64, 53, 17, 0],
    [3, 50, 52, 80, 67, -6],
    [4, 45, 53, 76, 64, -11],
  ],
  postcard: [
    [-0.94, -21, 68, 58, 38, -24, 0],
    [-0.08, 30, 61, 54, 35, -15],
    [0.18, 26, 59, 58, 38, -17],
    [0.76, 1, 9, 44, 28, -48, 0, -58],
  ],
  floorplan: [
    [-0.79, 124, 93, 58, 58, 32, 0, 48],
    [-0.04, 65, 48, 58, 58, 7],
    [0.16, 64, 46, 59, 59, 6],
    [0.73, 97, -27, 53, 53, 37, 0, 72],
  ],
  filetag: [
    [-0.44, 63, 102, 42, 13, 9, 0],
    [0, 74, 74, 42, 13, -5],
    [0.09, 74, 74, 42, 13, -5],
    [0.52, 96, 39, 42, 13, 14, 0],
  ],
  lined: [
    [0.23, 62, 69, 54, 50, 4, 0],
    [0.95, 44, 53, 70, 60, -10],
    [1.18, 44, 53, 70, 60, -10],
    [1.83, 38, 8, 61, 51, -27, 0],
  ],
  notes: [
    [0.21, 55, 82, 51, 46, 12, 0, -30],
    [0.88, 50, 49, 74, 63, -6],
    [1.08, 50, 49, 74, 63, -6],
    [1.92, 36, 45, 60, 61, -14],
    [2.21, 36, 45, 60, 61, -14],
    [2.75, 8, 9, 53, 52, -33, 0, -68],
  ],
  searchstrip: [
    [0.42, 74, 55, 53, 12, -18, 0],
    [0.87, 68, 35, 62, 12, -6],
    [1.12, 68, 35, 62, 12, -6],
    [1.59, 80, 15, 57, 12, 8, 0, 40],
  ],
  setup: [
    [1.21, 85, 73, 57, 53, 34, 0, 46],
    [1.84, 63, 43, 56, 57, 6],
    [2.16, 63, 43, 56, 57, 6],
    [2.76, 74, -20, 56, 58, 30, 0, 25],
  ],
  report: [
    [1.38, 59, 113, 65, 54, 22, 0, 18],
    [1.9, 50, 59.4, 73, 60, -5],
    [2.12, 50, 59.4, 73, 60, -5],
    [2.68, 18, 22, 64, 57, -17, 0, -74],
  ],
  chat: [
    [1.5, 90, 41, 51, 10, 10, 0],
    [1.95, 71, 29.2, 51, 9.5, -3],
    [2.07, 71, 29.2, 51, 9.5, -3],
    [2.55, 81, 11, 45, 10, 15, 0],
  ],
  draftpage: [
    [2.31, 82, 93, 65, 63, 22, 0, 70],
    [2.84, 49, 48, 70, 64, -6],
    [3.17, 49, 48, 70, 64, -6],
    [3.7, 36, -20, 67, 64, -25, 0, -48],
  ],
  ticket: [
    [2.57, 85, 115, 65, 17, 25, 0],
    [2.97, 62, 73, 65, 17, -10],
    [3.22, 60, 74, 65, 17, -11],
    [3.79, 15, 91, 43, 12, -49, 0, -24],
  ],
  times: [
    [3.25, 65, 77, 57, 56, 18, 0, 27],
    [3.85, 40, 47, 64, 64, -9],
    [4.4, 40, 47, 64, 64, -9],
  ],
  clockface: [
    [3.43, 112, 92, 50, 26, 13, 0, 32],
    [3.88, 70.3, 66, 52.5, 28, -6, 1, -10],
    [4.4, 70.3, 66, 52.5, 28, -6, 1, -10],
  ],
};

const timeline = Object.entries(footage).map(([key, frames]) => {
  const el = $("#" + key);
  const base = frames.reduce((r, a) => (a[3] * a[4] > r[3] * r[4] ? a : r));
  el.style.width = base[3] + "%";
  el.style.height = base[4] + "%";
  return [el, frames, base];
});
export function measureFilm() {
  lastProgress = null;
  reel.style.removeProperty("--cut");
  const layers = [$(".set"), propAction];
  layers.forEach((el) => el.removeAttribute("style"));
  if (phone) {
    const top =
      parseFloat(getComputedStyle(stories).top) + Math.max(...appStories.map((s) => s.offsetHeight));
    const avail = Math.max(0, h - rail.offsetHeight - top);
    reel.style.setProperty("--cut", top + "px");
    for (const el of layers) {
      el.style.width = Math.min(w * 0.967, avail * 1.08) + "px";
      el.style.left = "50%";
      el.style.top = top + avail * 0.51 + "px";
    }
  }
}
// Size each prop at its largest keyframe so the typography stays stable as it moves.
function arrange(t) {
  for (const [el, frames, base] of timeline) {
    if (t < frames[0][0] || t > frames.at(-1)[0]) {
      el.style.visibility = "hidden";
      continue;
    }
    let i = 1;
    while (i < frames.length - 1 && frames[i][0] < t) i++;
    const a = frames[i - 1],
      b = frames[i],
      f = ease(t, a[0], b[0]);
    const n = (j, d = 0) => mix(a[j] ?? d, b[j] ?? d, f);
    const st = el.style;
    st.left = n(1) + "%";
    st.top = n(2) + "%";
    st.transform = `translate(-50%,-50%) perspective(130cqw) rotate(${n(5)}deg) rotateY(${n(7)}deg) scale(${n(3) / base[3]},${n(4) / base[4]})`;
    const alpha = n(6, 1);
    opacity(el, ease(alpha, 0, 0.44));
  }
  const angle = ease(t, 3.778, 3.991);
  $$(".closing").forEach((el, i) => {
    let k = ease(angle, (1 - i) * 0.035, 0.964 + (1 - i) * 0.035);
    const back = el.previousElementSibling;
    const value = k < 0.5 ? el.textContent : ["09", "00"][i];
    if (back.textContent !== value) back.textContent = value;
    el.style.clipPath = k > 0 ? "inset(0 0 50% 0)" : "none";
    el.style.transform = "rotateX(" + -90 * clamp(k * 2) + "deg)";
    el.style.visibility = k < 0.5 ? "inherit" : "hidden";
    el.nextElementSibling.style.transform = "rotateX(" + 90 * (1 - clamp(k * 2 - 1)) + "deg)";
  });
  $("#notes").style.setProperty("--fill", ease(t, 0.71, 0.98) * 100 + "%");
  $("#searchstrip span").style.maxWidth = 43 * ease(t, 0.55, 0.91) + "cqw";
  $("#draftpage").style.setProperty("--fill", ease(t, 2.68, 2.98) * 100 + "%");
  $("#report table").style.clipPath = "inset(0 0 " + (1 - ease(t, 1.66, 1.98)) * 100 + "% 0)";
  $$("#times li").forEach((li, i) => {
    li.style.opacity = ease(t, 3.48 + i * 0.07, 3.7 + i * 0.07);
  });
}

// Settle the artwork after a gesture without snapping the page scroll position.
// Blend the correction away as the next gesture leaves this point.

let settleId = 0,
  settleTimer = 0,
  dragging = false,
  manual = false,
  settleY = -1,
  settleDelta = 0;
function rested(z) {
  if (z <= 0 || z >= 4 || settleY < 0) return z;
  const distance = Math.abs(settleY - z);
  if (distance > 0.39) {
    settleY = -1;
    return z;
  }
  return clamp(z + settleDelta * (1 - ease(distance, 0, 0.39)), 0, 4);
}
function holdArt() {
  clearTimeout(settleTimer);
  cancelAnimationFrame(settleId);
}
export function clearRest() {
  manual = false;
  holdArt();
  settleY = -1;
  settleDelta = 0;
}
function settleArt() {
  if (dragging || motion.matches || !manual || $("dialog[open]")) return;
  const at = (scrollY - appsTop) / appUnit;
  if (at < 0 || at > 4) return;
  const dst = Math.round(at),
    cur = rested(at);
  if (Math.abs(cur - dst) < 0.032) return;
  settleY = at;
  const t0 = performance.now();
  const advance = (now) => {
    const q = clamp((now - t0) / 430);
    settleDelta = mix(cur, dst, cubic(q)) - at;
    renderApps();
    if (q < 1) settleId = requestAnimationFrame(advance);
  };
  settleId = requestAnimationFrame(advance);
}
for (const action of ["wheel", "touchstart", "touchmove"])
  addEventListener(
    action,
    () => {
      manual = true;
      holdArt();
    },
    { passive: true },
  );
addEventListener("touchstart", () => (dragging = true), { passive: true });
for (const action of ["touchend", "touchcancel"])
  addEventListener(
    action,
    () => {
      dragging = false;
      holdArt();
      settleTimer = setTimeout(settleArt, 245);
    },
    { passive: true },
  );
addEventListener(
  "scroll",
  () => {
    holdArt();
    if (manual) settleTimer = setTimeout(settleArt, 255);
  },
  { passive: true },
);
addEventListener("resize", clearRest);
export function renderApps() {
  const y = scrollY - appsTop;
  const end = 4 * appUnit + h * 0.16,
    visible = y > -h && y < end + h,
    full = y >= -headerHeight * 0.5 && y <= end + headerHeight * 0.18;
  if (!visible) {
    lastProgress = null;
    return;
  }
  reel.classList.add("ready");
  const z = clamp(y / appUnit, -1, 4),
    t = motion.matches ? Math.max(0, Math.round(z)) : rested(z);
  const p = clamp(t, 0, 4),
    idx = Math.round(p);
  mast.classList.toggle("apps", full);
  if (full) {
    mast.style.setProperty("--cross", 0);
    mast.classList.add("scene");
    mast.classList.toggle("white", p < 0.696);
    mast.classList.remove("solid");
  }
  if (y < 0 && y >= -headerHeight * 2) {
    mast.classList.add("white", "scene");
    mast.classList.remove("solid");
  }
  if (lastProgress === t) return;
  lastProgress = t;
  const from = Math.floor(p),
    to = Math.min(4, from + 1),
    fraction = p - from;
  const wipe = ease(fraction, 0.205, 0.795);
  reel.style.background = palette[from];
  pigment.style.background = palette[to];
  pigment.style.clipPath =
    "polygon(0 " + (117 - 138 * wipe) + "%,100% " + (102 - 118 * wipe) + "%,100% 100%,0 100%)";

  const x0 = stories.offsetLeft / w,
    x1 = x0 + stories.offsetWidth / w;
  // Clip both text layers to the same diagonal as the background wipe.
  const yAt = (x) => (1.17 - 1.38 * wipe + x * (-0.15 + 0.2 * wipe)) * h;
  for (const [i, el] of appStories.entries()) {
    const diff = t - i,
      abs = Math.abs(diff),
      inView = i === from || i === to;
    const alpha = t < 0 ? 1 - ease(abs, 0.1, 0.76) : +inView;
    opacity(el, alpha);
    el.inert = i !== idx || alpha < 0.5;
    if (!inView) continue;
    const eh = el.offsetHeight,
      position = phone
        ? stories.offsetTop
        : headerHeight + (h - headerHeight - rail.offsetHeight - eh) * 0.5;
    const lift = diff < 0 ? 1 : -1,
      dy = lift * ease(abs, 0.14, 0.79) * h * (phone ? 0.011 : 0.029);
    el.style.transform = "translate3d(0,calc(" + (phone ? "0%" : "-50%") + " + " + dy + "px),0)";
    const y0 = yAt(x0) - position - dy,
      y1 = yAt(x1) - position - dy;
    const limit = i === from ? -30 : eh + 30;
    el.style.clipPath =
      from === to || (fraction < 0.125 && i === from)
        ? "none"
        : "polygon(-8px " + limit + "px,105% " + limit + "px,105% " + y1 + "px,-8px " + y0 + "px)";
    el.querySelector("h2 span:last-child").style.transform = "translateX(" + dy * 0.41 + "px)";
    el.querySelector(".cartouche").style.transform = "translateX(" + dy * 0.4 + "px)";
    el.querySelector(".peek").style.transform = "translateY(" + dy * 0.56 + "px)";
  }
  arrange(t);
  appbar.style.transform = "translateX(" + ((from + ease(fraction, 0.11, 0.88)) * 100) / 0.6 + "%)";
  if (idx !== showing || !appTabs[0].hasAttribute("aria-pressed")) {
    showing = idx;
    appTabs.forEach((el, i) => el.setAttribute("aria-pressed", i === idx));
    $("#appback").setAttribute("aria-label", translate(idx ? "上一个应用" : "返回工作演示"));
    $("#appnext").setAttribute("aria-label", translate(idx === 4 ? "查看部署方式" : "下一个应用"));
    const trigger = appStories[idx].querySelector(".peek button");
    propAction.setAttribute("aria-label", trigger.textContent.trim());
    propAction.dataset.shot = trigger.dataset.shot;
  }
}
