import { translate } from "./language.js";
import { desktop, mobile, targets } from "./scenes.js";

const viewer = document.querySelector("#viewer");
const title = viewer.querySelector("#viewer-title");
const close = viewer.querySelector("[data-close]");
const capture = viewer.querySelector(".capture");
const image = capture.querySelector("img");
const narrow = matchMedia("(max-width: 760px)");
let current, opener, returnY;

function show(shot) {
  const phone = narrow.matches;
  // On phones the directory and list view use their app's main screenshot.
  current =
    phone && !shot.phone ? mobile.find((s) => s.app === shot.app) : shot;
  const file = phone ? current.phone : current.key;
  const [width, height] = phone ? [390, 650] : [1152, 740];
  title.textContent = current.title + " · " + translate("示例数据");
  image.alt = current.title;
  image.width = width;
  image.height = height;
  image.src = "/static/space/scenes/" + file + ".png";

  // Keep focus inside the dialog when replacing a focused hotspot.
  if (capture.contains(document.activeElement))
    close.focus({ preventScroll: true });
  capture.replaceChildren(image);
  for (const [x, y, w, h, key] of targets[file] || []) {
    const target = desktop.find((s) => s.key === key);
    const button = document.createElement("button");
    button.type = "button";
    button.setAttribute("aria-label", target.title);
    button.style.left = (x / width) * 100 + "%";
    button.style.top = (y / height) * 100 + "%";
    button.style.width = (w / width) * 100 + "%";
    button.style.height = (h / height) * 100 + "%";
    button.onclick = () => show(target);
    capture.append(button);
  }
}

export function openShot(key, trigger = document.activeElement) {
  const shot = desktop.find((s) => s.key === key);
  if (!shot) return;
  show(shot);
  if (viewer.open) return;
  opener = trigger;
  returnY = window.scrollY;
  viewer.showModal();
}

function step(delta) {
  const shots = narrow.matches ? mobile : desktop;
  show(shots[(shots.indexOf(current) + delta + shots.length) % shots.length]);
}

narrow.onchange = () => {
  if (viewer.open) show(current);
};
for (const button of viewer.querySelectorAll("[data-step]")) {
  button.onclick = () => step(Number(button.dataset.step));
}
viewer.onkeydown = (event) => {
  if (event.altKey || event.ctrlKey || event.metaKey) return;
  const delta = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[
    event.key
  ];
  if (!delta) return;
  event.preventDefault();
  event.stopPropagation();
  step(delta);
};

let start;
capture.ontouchstart = (event) => {
  start = event.touches.length === 1 ? event.touches[0] : null;
};
capture.ontouchend = (event) => {
  if (!start) return;
  const end = event.changedTouches[0];
  const dx = end.clientX - start.clientX;
  const dy = end.clientY - start.clientY;
  start = null;
  if (Math.abs(dx) > Math.max(36, Math.abs(dy))) {
    event.preventDefault();
    step(dx < 0 ? 1 : -1);
  }
};

close.onclick = image.onclick = () => viewer.close();
viewer.onclick = (event) => {
  if (event.target !== viewer) return;
  const { left, right, top, bottom } = viewer.getBoundingClientRect();
  if (
    event.clientX < left ||
    event.clientX > right ||
    event.clientY < top ||
    event.clientY > bottom
  )
    viewer.close();
};
viewer.onclose = () => {
  opener?.focus({ preventScroll: true });
  if (window.scrollY !== returnY) {
    window.scrollTo({ top: returnY, behavior: "instant" });
  }
};
