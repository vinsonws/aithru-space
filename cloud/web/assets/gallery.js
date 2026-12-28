import { translate } from "./language.js";
import { apps, desktop, mobile } from "./scenes.js";

// Clickable parts of the original captures, in the source viewport coordinates.
const targets = {
  platform: [
    [472, 631, 210, 105, 1],
    ...[2, 4, 6, 7, 8].map((to, i) => [155 + 60 * i, 0, 60, 47, to]),
  ],
  directory: [2, 4, 6, 7, 8].map((to, i) => [
    13 + (i % 3) * 375,
    151 + Math.floor(i / 3) * 182,
    357,
    167,
    to,
  ]),
  drive: [[815, 0, 40, 64, 3]],
  "drive-list": [[777, 0, 40, 64, 2]],
  "knowledge-list": [[287, 298, 838, 176, 5]],
  knowledge: [[1055, 300, 63, 67, 4]],
  agenda: [[925, 314, 130, 157, 9]],
  "agenda-details": [
    [0, 0, 425, 740, 8],
    [927, 0, 224, 740, 8],
  ],
  "mobile-knowledge": [[255, 585, 130, 65, 3]],
  "mobile-knowledge-reader": [[296, 434, 85, 83, 2]],
  "mobile-agenda": [[55, 282, 310, 130, 7]],
  "mobile-agenda-details": [[0, 0, 390, 650, 6]],
};

const section = document.querySelector("#apps");
const find = (s) => section.querySelector(s);
const screen = find("#screen");
const viewer = find("#viewer");
const narrow = matchMedia("(max-width: 760px)");
const reduced = matchMedia("(prefers-reduced-motion: reduce)");
const hover = matchMedia("(hover: hover)");
const url = (key) => "/static/space/scenes/" + key + ".png";
let slides,
  current,
  progress,
  upcoming,
  visible = false;

function preloadNext() {
  if (!visible || reduced.matches) return;
  const key = slides[(current + 1) % slides.length][0];
  if (upcoming?.dataset.key === key) return;
  upcoming = new Image();
  upcoming.dataset.key = key;
  upcoming.src = url(key);
}

function icon(i) {
  const img = new Image();
  img.src = "/static/space/" + apps[i][1] + ".svg";
  img.alt = "";
  return img;
}
const buttons = apps.map(([name], i) => {
  const button = document.createElement("button");
  const rail = document.createElement("span");
  rail.append(document.createElement("i"));
  button.append(icon(i), translate(name), rail);
  button.onclick = () => show(slides.findIndex((s) => s[1] === i));
  find(".app-list").append(button);
  return button;
});

// The underline animation is also the clock. Pausing it preserves elapsed time.
function sync() {
  if (!progress) return;
  const paused =
    !visible ||
    document.hidden ||
    viewer.open ||
    (hover.matches && screen.matches(":hover")) ||
    section.querySelector(":focus-visible");
  if (paused) progress.pause();
  else if (progress.playState === "paused") progress.play();
}

function show(index, animate = true) {
  current = (index + slides.length) % slides.length;
  const [key, app, title, copy] = slides[current];
  const phone = slides === mobile;
  const stage = find(".stage");
  stage.dataset.app = app;
  find("#app-name").replaceChildren(icon(app), translate(apps[app][0]));
  find(".story h2").textContent = title;
  find(".story p").textContent = copy;
  const picture = upcoming?.dataset.key === key ? upcoming : new Image();
  upcoming = null;
  picture.alt = translate(apps[app][0]) + " · " + title.replace("\n", "");
  if (!picture.src) picture.src = url(key);
  const previous = screen.querySelector("img");
  const restoreFocus = screen.contains(document.activeElement);
  screen.replaceChildren(picture);
  for (const [x, y, w, h, to] of targets[key] || []) {
    const hit = document.createElement("button");
    hit.setAttribute("aria-label", slides[to][2].replace("\n", ""));
    hit.style.left = (x / (phone ? 390 : 1152)) * 100 + "%";
    hit.style.width = (w / (phone ? 390 : 1152)) * 100 + "%";
    hit.style.top = (y / (phone ? 650 : 740)) * 100 + "%";
    hit.style.height = (h / (phone ? 650 : 740)) * 100 + "%";
    hit.onclick = () => show(to);
    screen.append(hit);
  }
  if (restoreFocus) buttons[app].focus({ preventScroll: true });
  if (animate && !reduced.matches && previous && previous.src !== picture.src) {
    const options = { duration: 500, easing: "cubic-bezier(.4,0,.2,1)" };
    previous.alt = "";
    previous.className = "outgoing";
    screen.append(previous);
    previous.animate(
      { transform: ["translateY(0)", "translateY(-100%)"] },
      options,
    ).onfinish = () => previous.remove();
    picture.animate(
      { transform: ["translateY(100%)", "translateY(0)"] },
      options,
    );
    find(".story").animate(
      { opacity: [0, 1], transform: ["translateY(10px)", "translateY(0)"] },
      options,
    );
  }
  buttons.forEach((button, i) =>
    button.setAttribute("aria-pressed", String(i === app)),
  );
  progress?.cancel();
  progress = null;
  if (!reduced.matches) {
    const clock = buttons[app]
      .querySelector("i")
      .animate(
        { transform: ["scaleX(0)", "scaleX(1)"] },
        { duration: phone ? 4000 : 5000, fill: "forwards" },
      );
    progress = clock;
    clock.onfinish = () => {
      if (progress === clock) show(current + 1);
    };
    sync();
  }
  preloadNext();
}

function layout() {
  const app = slides?.[current][1] ?? 0;
  slides = narrow.matches ? mobile : desktop;
  if (viewer.open) viewer.close();
  show(
    slides.findIndex((s) => s[1] === app),
    false,
  );
}
layout();
narrow.onchange = layout;
reduced.onchange = () => show(current, false);
new IntersectionObserver(
  ([entry]) => {
    visible = entry.intersectionRatio >= 0.25;
    preloadNext();
    sync();
  },
  { threshold: 0.25 },
).observe(section);
document.addEventListener("visibilitychange", sync);
screen.onpointerenter = screen.onpointerleave = sync;
section.addEventListener("focusin", sync);
section.addEventListener("focusout", () => queueMicrotask(sync));
section.onkeydown = (e) => {
  const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[
    e.key
  ];
  if (!step) return;
  e.preventDefault();
  if (viewer.open) enlarge(step);
  else {
    show(current + step);
    buttons[slides[current][1]].focus({ preventScroll: true });
  }
};
let start;
screen.ontouchstart = (e) => {
  start = e.touches[0];
};
screen.ontouchend = (e) => {
  const end = e.changedTouches[0];
  const dx = end.clientX - start.clientX;
  if (Math.abs(dx) > Math.max(45, Math.abs(end.clientY - start.clientY)))
    show(current + (dx < 0 ? 1 : -1));
};

let enlarged;
function enlarge(step) {
  enlarged = (enlarged + step + desktop.length) % desktop.length;
  const [key, app, title] = desktop[enlarged];
  find("#viewer-title").textContent =
    translate(apps[app][0]) + " · " + title.replace("\n", "");
  find(".original img").src = url(key);
}
find("#zoom").onclick = () => {
  enlarged = current;
  enlarge(0);
  viewer.showModal();
  sync();
};
const [prev, next, close, original] = viewer.querySelectorAll("button");
prev.onclick = () => enlarge(-1);
next.onclick = () => enlarge(1);
close.onclick = original.onclick = () => viewer.close();
viewer.onclose = sync;

export function openScene(example) {
  show((narrow.matches ? [2, 4, 6] : [5, 6, 8])[example], false);
}
