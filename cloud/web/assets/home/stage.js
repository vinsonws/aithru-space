import {
  $,
  $$,
  clamp,
  mix,
  ease,
  opacity,
  motion,
  landscape,
  stage,
  mast,
  w,
  h,
  phone,
  headerHeight,
  appsTop,
} from "./motion.js";
import { translate } from "../language.js";

const intro = $(".intro"),
  photo = $("#photo"),
  memo = $("#memo"),
  letter = $("#letter"),
  cal = $("#date"),
  bar = $(".chapter"),
  acts = $$(".act");
const fragments = $("#fragments"),
  firstFrame = performance.now();
let px = 0,
  py = 0,
  tx = 0,
  ty = 0,
  active = -1,
  moved = false,
  gap,
  mid;
let studio = null,
  points,
  textPieces,
  loading = false;

const canvas = $("#shapes"),
  iconDock = $("#dock"),
  objects = $$("#dock button"),
  slips = [photo, ...$$(".slip")];
const hot = objects.map(() => 0),
  hover = objects.map(() => 0);
// Each app has an independent phase and initial rotation. Its HTML button tracks the model.

const seeds = [1.7, 3.65, 0.22, 5.46, 3.9],
  initials = [
    [0.15, -0.29, 0.17],
    [0.23, -0.16, -0.1],
    [0.4, -0.42, -1.09],
    [0.11, 0.36, -0.164],
    [0.16, -0.37, -0.212],
  ];
for (let i = 0; i < 5; i++)
  for (const obj of [objects[i], slips[i]]) {
    obj.onpointerenter = (e) => {
      if (e.pointerType !== "touch") hover[i] = 1;
    };
    obj.onpointerleave = () => {
      hover[i] = 0;
    };
    obj.onfocus = () => {
      if (obj.matches(":focus-visible")) hover[i] = 1;
    };
    obj.onblur = () => {
      hover[i] = 0;
    };
  }

stage.onpointermove = (e) => {
  if (phone || scrollY > h || e.pointerType === "touch") return;
  tx = (e.clientX / w - 0.5) * 2;
  ty = (e.clientY / h - 0.5) * 2;
};
stage.onpointerleave = () => {
  tx = ty = 0;
};
canvas.addEventListener("webglcontextlost", () => {
  studio = null;
  iconDock.classList.remove("rendered");
});

// The five WebPs remain usable throughout startup and on devices without WebGL.
export async function enable3D(refresh) {
  if (motion.matches || loading || studio || !window.WebGL2RenderingContext) return;
  loading = true;
  try {
    const context = canvas.getContext("webgl2", {
      alpha: true,
      antialias: true,
      powerPreference: "low-power",
    });
    if (!context) return;
    const { initStudio } = await import("./sculpture.js");
    if (motion.matches) return;
    studio = initStudio(canvas, context);
    measureStage();
    refresh();
  } catch {
    studio = null;
    iconDock.classList.remove("rendered");
  } finally {
    loading = false;
  }
}

export function measureStage() {
  mid = h * 0.504;
  gap = bar.offsetHeight;

  const ar = w / h,
    u = Math.min(w, 1.72 * h);
  const small = phone || (ar < 1.025 && !landscape.matches);
  if (small) {
    const av = Math.min(w, h * 0.66);
    const hi = headerHeight + (h * 0.4735 - intro.offsetHeight / 2 - headerHeight) * 0.54;
    const start = h * 0.4735 + intro.offsetHeight / 2;
    const lo = h - start;
    points = [
      [0.143, hi / h + 0.022, 0.196],
      [0.147, (start + lo * 0.228) / h, 0.172],
      [0.129, (start + lo * 0.638) / h, 0.214],
      [0.715, hi / h + 0.025, 0.179],
      [0.83, (start + lo * 0.562) / h, 0.221],
    ].map(([x, y, z]) => [x * w, y * h, z * av]);
    textPieces = [
      [0.307, hi / h - 0.01, 0.302, 0.208, -11],
      [0.371, (start + lo * 0.215) / h, 0.308, 0.082, -6],
      [0.329, (start + lo * 0.538) / h, 0.301, 0.206, 8],
      [0.862, hi / h - 0.01, 0.198, 0.198, 12],
      [0.744, (start + lo * 0.295) / h, 0.349, 0.258, -7],
    ].map(([x, y, a, b, r]) => [x * w, h * y, av * a, av * b, r]);
  } else {
    const slim = ar > 1.92;
    // Give the top pair clearance below the header on landscape phones.
    const inset = landscape.matches ? Math.max(0, headerHeight / h - 0.09) : 0;
    points = [
      [0.112, (slim ? 0.31 : 0.284) + inset, 0.168],
      [0.084, 0.544, 0.108],
      [0.108, 0.808, 0.157],
      [0.784, 0.306 + inset, 0.134],
      [0.697, 0.8, 0.153],
    ].map(([x, y, z]) => [x * w, y * h, z * u]);
    textPieces = [
      [0.235, 0.225 + inset, 0.164, 0.114, -9],
      [0.221, 0.541, 0.145, 0.038, -7],
      [0.274, 0.788, 0.182, 0.134, 8],
      [0.897, 0.305 + inset, 0.144, 0.145, 13],
      [0.876, 0.707, 0.199, 0.146, -7],
    ].map(([x, y, a, b, r]) => [x * w, (slim ? y * 0.91 + 0.059 : y) * h, u * a, u * b, r]);
  }
  if (studio) {
    const ratio = Math.min(2, Math.max(1.25, devicePixelRatio || 1), 2350 / Math.max(w, h));
    studio.fit(w, h, ratio);
  }
}
function box(el, x, y, width, height, rot, extra = "") {
  const s = el.style;
  s.width = width + "px";
  s.height = height + "px";
  s.transform = `translate3d(${x - width / 2}px,${y - height / 2}px,0) rotate(${rot}deg) ${extra}`;
}

// Open the photograph into the gallery while the four other samples fly clear.
// Each pose is also used for hit testing and the reduced-motion fallback.

function fly(p, zoom, pageTurn, now) {
  const moving = !motion.matches;
  const time = moving ? (now - firstFrame) * 0.001 : 2.4;
  const arrival = motion.matches || moved ? 1 : clamp(time / 1.14);
  const compact = phone || w / h < 1.025,
    poses = [];
  const u = Math.min(w, h * 1.7);
  const usable = 1 - ease(p, 0.16, 0.52);
  opacity(canvas, usable);
  opacity(iconDock, usable);
  opacity(fragments, 1 - ease(p, 0.15, 0.54));
  iconDock.inert = p > 0.16;
  fragments.inert = p > 0.16;
  const scale = compact ? Math.min(h * 0.55, w) : u;
  const lift = ease(p, 0.014, 0.56);
  for (let i = 0; i < (usable > 0 ? objects.length : 1); i++) {
    let [x, y, size] = points[i];
    const seed = seeds[i];
    const wave = moving ? Math.sin(time * 1.55 + seed) : 0,
      drift = moving ? Math.cos(time * 1.15 + seed) : 0;
    const [originX, originY, paperWidth, paperHeight, angle] = textPieces[i];
    const enter =
      1 -
      ease(arrival, [0.06, 0.22, 0.14, 0.02, 0.16][i], 0.85) -
      0.072 * Math.sin(Math.PI * clamp((arrival - 0.76) / 0.24));
    const dir = x < w * 0.5 ? -1 : 1,
      vert = y < h * 0.49 ? -1 : 1;
    if (!moving) hot[i] = 0;
    else hot[i] += (hover[i] - hot[i]) * 0.14;
    const hoverAmount = hot[i];
    const paperX =
      originX +
      (wave * 0.0038 + px * 0.006) * scale +
      hoverAmount * dir * 0.011 * scale +
      enter * 0.13 * dir * scale;
    const paperY =
      originY +
      (drift * 0.004 + py * 0.004) * scale +
      enter * vert * h * 0.105 -
      hoverAmount * 0.012 * h;
    const roll = angle + drift * 1.12 + dir * enter * 31 + dir * hoverAmount * 5;
    if (i === 0) {
      const edge =
        (compact ? Math.min(paperWidth * 0.034, 6) : Math.min(paperWidth * 0.04, 10)) * (1 - zoom);
      photo.style.setProperty("--edge", edge + "px");
      box(
        photo,
        mix(paperX, w * 0.5, zoom),
        mix(paperY, mid, zoom) - pageTurn * h * 0.1,
        mix(paperWidth * (1 + hoverAmount * 0.06), w + 5, zoom),
        mix(paperHeight * (1 + hoverAmount * 0.06), h * 1.035, zoom),
        roll * (1 - zoom),
      );
      opacity(photo, (1 - ease(pageTurn, 0.88, 1)) * (1 - enter));
      photo.disabled = p > 0.48;
    } else if (usable > 0) {
      box(
        slips[i],
        paperX + dir * lift * w * 0.31,
        paperY + vert * lift * h * 0.31,
        paperWidth,
        paperHeight,
        roll + dir * lift * 34,
        "scale(" + (1 + hoverAmount * 0.075 - enter * 0.18) + ")",
      );
      opacity(slips[i], 1 - enter);
    }
    if (usable <= 0) continue;
    let [rx, ry, rz] = initials[i];
    const hop =
      1 -
      ease(arrival, i * 0.035, 0.627 + i * 0.053) -
      0.095 * Math.sin(Math.PI * clamp((arrival - 0.58 - i * 0.05) / 0.218));
    x += scale * (drift * 0.007 + px * 0.017) + dir * (scale * 0.19 * hop + w * 0.31 * lift);
    y +=
      scale * (wave * 0.0108 + py * 0.011) -
      hoverAmount * size * 0.089 +
      vert * (hop * h * 0.21 + lift * h * 0.41);
    rx += wave * 0.15 + py * 0.24 + hop * 1.23 + hoverAmount * 0.19;
    ry += drift * 0.198 + px * 0.31 + dir * (lift * 2.6 + hop * 1.9 - hoverAmount * 0.55);
    rz +=
      wave * 0.077 +
      drift * 0.04 +
      dir * (lift * 0.91 + hop * 1.52) +
      hoverAmount * (i === 2 ? 0.63 : 0.27);
    size *= Math.max(0.01, 1 - 0.62 * hop + hoverAmount * 0.098 - 0.11 * lift);
    poses.push({ x, y, size, rx, ry, rz, hot: hoverAmount, phase: drift });
    const node = objects[i];
    node.style.width = size + "px";
    node.style.height = size * (i === 0 ? 0.77 : 1) + "px";
    node.style.transform = `translate3d(${x - size / 2}px,${y - size * (i === 0 ? 0.385 : 0.5)}px,0)`;
    node.style.opacity = 1 - hop;
    if (!studio)
      node.querySelector("img").style.transform = "rotate(" + (-rz + initials[i][2]) + "rad)";
  }
  if (usable > 0 && studio) {
    studio.draw(poses);
    if (!iconDock.classList.contains("rendered")) iconDock.classList.add("rendered");
  }
}

export function animateIcons(now) {
  px += 0.12 * (tx - px);
  py += 0.12 * (ty - py);
  fly(0, 0, 0, now);
}

// A unit of progress is one viewport. The four integer stops are the
// gallery, meeting minutes, opening notice and schedule.
export function renderStage(now) {
  if (motion.matches) tx = ty = px = py = 0;
  if (scrollY > 0) moved = true;

  const raw = clamp(scrollY / h, 0, 4),
    p = motion.matches ? Math.round(raw) : raw;
  const zoom = ease(p, 0.015, 0.88),
    pageTurn = ease(p, 1.12, 1.87),
    night = ease(p, 3.12, 3.86);
  const minutesOut = ease(p, 2.14, 2.83),
    noticeIn = ease(p, 2.06, 2.82),
    t = motion.matches || moved ? 1 : clamp((now - firstFrame) / 1090);
  const light = p > 0.62 && scrollY < appsTop - headerHeight * 1.95;
  mast.classList.toggle("start", p < 0.5);
  bar.classList.toggle("white", p > 0.53);
  opacity(
    bar,
    (1 - ease(scrollY, appsTop - h, appsTop - h * 0.69)) *
      (1 - ease(p, 0.055, 0.28) + ease(p, 0.68, 0.94)),
  );
  bar.inert = (p > 0.11 && p < 0.68) || scrollY > appsTop - h * 0.85;

  mast.classList.toggle("solid", light && scrollY > appsTop - h + 2);
  mast.classList.toggle("scene", scrollY < appsTop - h + 7 || light);
  mast.classList.toggle("white", light);
  const crossing = ease(Math.abs(p - Math.round(p)), 0.11, 0.39);
  mast.style.setProperty("--cross", crossing);
  const fade = ease(p, 0.01, 0.35);
  const introIn = 1 - ease(t, 0.01, 0.62);
  opacity(intro, (1 - fade) * (1 - introIn));
  intro.style.transform =
    "translate3d(-50%,calc(-50% + " +
    (introIn * 25 - fade * h * 0.13) +
    "px),0) scale(" +
    (1 - introIn * 0.055 - fade * 0.16) +
    ")";
  intro.inert = fade > 0.42;
  if (p < 1.985) {
    fly(p, zoom, pageTurn, now);
  } else {
    for (const el of [photo, canvas, iconDock, fragments]) opacity(el, 0);
  }
  opacity($(".shade"), ease(p, 0.22, 0.88) * (1 - ease(pageTurn, 0.85, 1)));
  const wall = $(".bluewall");
  wall.style.transform =
    "translate3d(0," +
    (1 - pageTurn) * 125 +
    "%,0) rotate(" +
    (1 - pageTurn) * -12 +
    "deg) scale(" +
    (1 + (1 - pageTurn) * 0.34) +
    ")";
  opacity(wall, +(pageTurn > 0 && night < 1));
  const turn = ease(p, 1.08, 1.89);
  const docWidth = phone ? Math.min(w * 0.838, h * 0.391) : Math.min(w * 0.41, h * 0.609, 685);
  const docX = phone ? w * 0.516 : w * 0.5 + Math.min(w * 0.22, 362);
  const docY = phone ? h * 0.653 : h * 0.512;
  const docHeight = docWidth * 1.048;
  const scheduleBottom = headerHeight + h * 0.047 + acts[3].offsetHeight;
  const calendarW = phone
    ? Math.max(82, Math.min(w * 0.61, h * 0.268, (h - gap - scheduleBottom) * 0.74))
    : Math.min(0.35 * w, h * 0.56, 560);
  const fromTop = phone ? headerHeight + h * 0.047 : 0;
  const high = ease(p, 1.64, 1.985);
  opacity(memo, p < 1 ? 0 : ease(turn, 0, 0.33) * (1 - ease(minutesOut, 0.75, 1)));
  memo.style.zIndex = p < 1 ? "3" : "8";
  if (p >= 1)
    box(
      memo,
      docX + (1 - turn) * w * 0.21 - minutesOut * w * 0.338,
      docY + (1 - turn) * h * 0.95 - minutesOut * h * 0.085,
      docWidth,
      docHeight,
      -5 + 28 * (1 - turn) - 24 * minutesOut,
      "perspective(1300px) rotateY(" + -76 * minutesOut + "deg)",
    );
  memo.style.setProperty("--fill", 100 * high + "%");
  opacity(letter, ease(noticeIn, 0, 0.21) * (1 - ease(night, 0.6, 1)));
  if (noticeIn > 0 && night < 1)
    box(
      letter,
      docX + (1 - noticeIn) * w * 0.135 + night * w * 0.22,
      docY + h * (0.95 * (1 - noticeIn) - 0.48 * night),
      docWidth,
      docHeight * 1.035,
      -5 + 26 * (1 - noticeIn) + 22 * night,
      "perspective(1200px) rotateX(" + 30 * (1 - noticeIn) + "deg)",
    );
  letter.style.setProperty("--fill", 100 * ease(p, 2.57, 2.98) + "%");
  const dark = $(".darkwall");
  dark.style.clipPath = "circle(" + night * 130 + "% at 76% 65%)";
  opacity(dark, +(night > 0));
  const calendarIn = ease(p, 3.04, 3.86);
  opacity(cal, p < 1 ? 0 : ease(calendarIn, 0.01, 0.42));
  if (calendarIn > 0)
    box(
      cal,
      phone ? w * 0.5 : docX,
      phone
        ? (h - gap + scheduleBottom) * 0.5 + (1 - calendarIn) * h * 0.7
        : mid + (1 - calendarIn) * h * 0.88,
      calendarW,
      calendarW * 0.965,
      6 + (1 - calendarIn) * 25,
      "perspective(1100px) rotateX(" + -58 * (1 - calendarIn) + "deg)",
    );
  $$("#schedule li").forEach((li, i) => {
    const reveal = ease(p, 3.38 + i * 0.075, 3.64 + i * 0.075);
    opacity(li, reveal);
    li.style.transform = "translateX(" + (1 - reveal) * 36 + "px)";
  });
  const ranges = [
    [0.51, 0.961, 1.1, 1.52],
    [1.36, 1.86, 2.1, 2.52],
    [2.4, 2.82, 3.08, 3.47],
    [3.26, 3.7, 5, 6],
  ];
  for (let i = 0; i < 4; i++) {
    const el = acts[i],
      r = ranges[i],
      y = 1 - ease(p, r[0], r[1]),
      z = ease(p, r[2], r[3]),
      o = 1 - y - z;
    opacity(el, o);
    el.inert = o < 0.48;
    if (o > 0)
      el.style.transform =
        "translate3d(0," +
        ((phone ? (i === 0 ? 0 : fromTop - headerHeight) : -el.offsetHeight * 0.5) +
          (y - z) * h * 0.13) +
        "px,0)";
  }
  const index = Math.round(p);
  if (index !== active) {
    active = index;
    $("#nextdown span").textContent = translate(index === 4 ? "浏览应用" : "向下滚动");
    $("#nextdown").dataset.jump = index + 1;
  }
  stage.classList.add("ready");
}
