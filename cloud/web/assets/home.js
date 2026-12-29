import "./theme.js";
import { errorText } from "./error.js";
import { openShot } from "./gallery.js";
import { translate, language } from "./language.js";
import {
  $,
  $$,
  motion,
  clamp,
  cubic,
  measure,
  mast,
  stage,
  h,
  headerHeight,
  appsTop,
  appUnit,
} from "./home/motion.js";
import { measureStage, renderStage, animateIcons, enable3D } from "./home/stage.js";
import { measureFilm, renderApps, showing, clearRest } from "./home/apps.js";

const menu = $(".hamb"),
  pause = $("#pause"),
  appPlay = $("#appplay");
const book = $("#formbox"),
  viewer = $("#viewer"),
  form = $("#demo");
const navLinks = $$("#menu a");
let frame = 0,
  dirty = true,
  lastDraw = 0;
const entranceEnd = performance.now() + 1150;
let entranceComplete = false,
  graphicsStarted = false;

// A single render loop handles both scroll scenes. Only the opening illustration
// needs frames at rest. Suspend those frames under a dialog or in a hidden tab.
function queue() {
  if (!frame && !document.hidden) frame = requestAnimationFrame(tick);
}
function invalidate() {
  dirty = true;
  queue();
}
function tick(now) {
  frame = 0;
  const floating = scrollY < 2 && !motion.matches && !book.open && !viewer.open;
  // Always paint the final state, even when a slow frame skips the end of the entrance.
  if (dirty || (floating && !entranceComplete)) {
    render(now);
    lastDraw = now;
    entranceComplete = now >= entranceEnd;
  } else if (floating && now - lastDraw >= 25) {
    animateIcons(now);
    lastDraw = now;
    if (!graphicsStarted) {
      graphicsStarted = true;
      enable3D(invalidate);
    }
  }
  if (floating) queue();
}
function render(now = performance.now()) {
  dirty = false;
  const beyondStage = scrollY >= appsTop - 1;
  stage.inert = beyondStage;
  if (!beyondStage) {
    mast.classList.remove("apps");
    renderStage(now);
  } else {
    mast.classList.remove("start");
    if (scrollY > appsTop + 4 * appUnit + 0.16 * h)
      mast.classList.remove("apps", "scene", "white", "solid");
  }
  renderApps();
  const current = scrollY + headerHeight + 2;
  for (const link of navLinks) {
    const section = $(link.hash);
    if (
      current >= section.offsetTop &&
      current < (link.hash === "#gallery" ? appsTop : section.offsetTop + section.offsetHeight)
    )
      link.setAttribute("aria-current", "location");
    else link.removeAttribute("aria-current");
  }
}
function resize() {
  measure();
  measureStage();
  measureFilm();
  invalidate();
}
addEventListener("resize", resize);
addEventListener("scroll", invalidate, { passive: true });
for (const dialog of [book, viewer]) dialog.addEventListener("close", invalidate);
motion.addEventListener("change", () => {
  stop();
  graphicsStarted = false;
  resize();
});
document.addEventListener("visibilitychange", () => {
  if (document.hidden) stop();
  else invalidate();
});

let animation = 0,
  timer = 0,
  playing = false,
  playingApps = false;
function stop() {
  clearTimeout(timer);
  cancelAnimationFrame(animation);
  playing = false;
  pause.hidden = true;
  if (playingApps) setAppPlayback(false);
}
function glide(to, duration, done) {
  const start = scrollY,
    t0 = performance.now();
  function step(now) {
    const k = motion.matches ? 1 : clamp((now - t0) / duration);
    scrollTo(0, start + (to - start) * cubic(k));
    if (k < 1) animation = requestAnimationFrame(step);
    else {
      render();
      done?.();
    }
  }
  animation = requestAnimationFrame(step);
}
function seek(y) {
  stop();
  clearRest();
  const distance = y - scrollY;
  if (!motion.matches && Math.abs(distance) < 1.45 * h) return glide(y, 900);
  // Commit long jumps immediately so the destination accepts clicks during the reveal.
  scrollTo(0, y);
  render();
  if (!motion.matches) {
    const offset = Math.sign(distance) * 34;
    $("main").animate(
      [{ opacity: 0.35, transform: "translateY(" + offset + "px)" }, { opacity: 1, transform: "none" }],
      { duration: 410, easing: "cubic-bezier(.18,.7,.3,1)" },
    );
  }
}
const sectionTop = (id) => $(id).getBoundingClientRect().top + scrollY - headerHeight + 2;
function jump(scene) {
  seek(scene >= 5 ? appsTop : Math.max(0, scene) * h);
}
function goApp(i) {
  seek(i < 0 ? 4 * h : i > 4 ? sectionTop("#access") : appsTop + i * appUnit);
}
function play(resume = false) {
  stop();
  clearRest();
  if (motion.matches) return jump(1);
  playing = true;
  pause.hidden = false;
  pause.classList.remove("paused");
  pause.setAttribute("aria-label", translate("暂停自动演示"));
  function part(n) {
    glide(n === 5 ? appsTop : n * h, n === 5 ? 1270 : 1760, () => {
      if (n === 5) return stop();
      timer = setTimeout(() => part(n + 1), n === 1 ? 1550 : 2350);
    });
  }
  part(resume ? Math.min(5, Math.ceil(scrollY / h + 0.18)) : 1);
}
$("#play").onclick = () => play();
pause.onclick = () => {
  if (!playing) return play(true);
  clearTimeout(timer);
  cancelAnimationFrame(animation);
  playing = false;
  pause.classList.add("paused");
  pause.setAttribute("aria-label", translate("继续自动演示"));
};
function setAppPlayback(on) {
  playingApps = on;
  appPlay.classList.toggle("on", on);
  appPlay.querySelector("span").textContent = translate(on ? "暂停演示" : "播放演示");
  appPlay.setAttribute("aria-label", translate(on ? "暂停应用演示" : "播放应用演示"));
}
appPlay.onclick = () => {
  if (playingApps) return stop();
  stop();
  clearRest();
  setAppPlayback(true);
  function part(index) {
    glide(appsTop + appUnit * index, 2380, () => {
      if (index === 4) return stop();
      timer = setTimeout(() => part(index + 1), 1700);
    });
  }
  if (showing === 4) {
    scrollTo(0, appsTop);
    timer = setTimeout(() => part(1), 1300);
  } else part(showing + 1);
};
$("#appback").onclick = () => goApp(showing - 1);
$("#appnext").onclick = () => goApp(showing + 1);
for (const button of $$("[data-jump]")) button.onclick = () => jump(+button.dataset.jump);
for (const button of $$("[data-app]")) button.onclick = () => goApp(+button.dataset.app);
for (const button of $$("[data-shot],#propAction"))
  button.onclick = () => {
    stop();
    openShot(button.dataset.shot, button);
  };

// Any manual scroll or other action takes control immediately.
for (const event of ["wheel", "touchstart", "pointerdown", "keydown"])
  addEventListener(
    event,
    (e) => {
      const playbackButton = e.target.closest?.("#pause,#appplay");
      if (
        !playbackButton ||
        event === "wheel" ||
        (event === "keydown" && !["Enter", " "].includes(e.key))
      )
        stop();
    },
    { passive: true, capture: true },
  );

function toggleMenu(open) {
  mast.classList.toggle("open", open);
  menu.setAttribute("aria-expanded", String(open));
}
menu.onclick = () => toggleMenu(!mast.classList.contains("open"));
document.addEventListener("click", (e) => {
  if (!menu.contains(e.target)) toggleMenu(false);
});
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape") toggleMenu(false);
  if (e.altKey || e.ctrlKey || e.metaKey || viewer.open || book.open) return;
  if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
  const move = e.key === "ArrowRight" ? 1 : -1;
  if (scrollY >= appsTop - 0.35 * h && scrollY <= appsTop + 4 * appUnit + 0.32 * h)
    goApp(showing + move);
  else if (scrollY <= 4 * h) jump(Math.round(scrollY / h) + move);
  else return;
  e.preventDefault();
});
for (const link of $$('a[href^="#"]'))
  link.onclick = (e) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    const id = link.hash;
    if (id === "#gallery") jump(1);
    else if (id === "#apps") goApp(0);
    else seek(id === "#start" ? 0 : sectionTop(id));
  };
for (const button of $$("[data-locale]")) {
  button.setAttribute("aria-pressed", String(language === button.dataset.locale));
  button.onclick = () => {
    try {
      localStorage.setItem("aithru:locale", button.dataset.locale);
    } catch {
      return;
    }
    location.reload();
  };
}
for (const button of $$("[data-action=book]"))
  button.onclick = () => {
    stop();
    form.querySelector("[role=status]").textContent = "";
    book.showModal();
  };
book.querySelector("[data-close]").onclick = () => book.close();
book.onclick = (e) => {
  if (e.target !== book) return;
  const box = book.getBoundingClientRect();
  if (e.clientX < box.left || e.clientX > box.right || e.clientY < box.top || e.clientY > box.bottom)
    book.close();
};
form.onsubmit = async (event) => {
  event.preventDefault();
  const submit = form.querySelector("button");
  const status = form.querySelector("[role=status]");
  submit.disabled = true;
  status.textContent = "";
  try {
    const response = await fetch(form.action, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(Object.fromEntries(new FormData(form))),
    });
    if (response.status !== 204) {
      const [message, ...details] = (await errorText(response)).split(" · ");
      status.textContent = [translate(message || "提交失败，请稍后重试。"), ...details].join(" · ");
      return;
    }
    form.reset();
    status.textContent = translate("预约已收到，我们会通过邮件联系你。");
  } catch {
    status.textContent = translate("提交失败，请稍后重试。");
  } finally {
    submit.disabled = false;
  }
};
for (const button of $$("[data-net]"))
  button.onclick = () => {
    const remote = button.dataset.net === "1";
    for (const option of $$("[data-net]")) {
      option.setAttribute("aria-pressed", String(button === option));
      option.nextElementSibling.hidden = button !== option;
    }
    $(".map").classList.toggle("remote", remote);
    $(".map").setAttribute(
      "aria-label",
      translate(remote ? "从外部经 Cloud 访问团队工作台" : "通过内网访问团队工作台"),
    );
    $(".laptop span").textContent = translate(remote ? "展厅电脑" : "办公室电脑");
    reveal(button.nextElementSibling);
  };
function reveal(el) {
  if (!motion.matches)
    el.animate(
      [
        { opacity: 0, transform: "translateY(-10px)" },
        { opacity: 1, transform: "none" },
      ],
      { duration: 340 },
    );
}
for (const item of $$(".answers details"))
  item.ontoggle = () => {
    if (item.open) reveal(item.querySelector("p"));
  };
const observer = new IntersectionObserver(
  (entries) => {
    for (const entry of entries) {
      if (!entry.isIntersecting) continue;
      if (!motion.matches)
        entry.target.animate(
          [
            { opacity: 0, transform: "translateY(36px)" },
            { opacity: 1, transform: "none" },
          ],
          { duration: 690, easing: "cubic-bezier(.21,.65,.2,1)" },
        );
      observer.unobserve(entry.target);
    }
  },
  { threshold: 0.13 },
);
for (const el of $$(".rise,.netcopy,.answers,.footTop,.word")) observer.observe(el);

resize();
document.fonts.ready.then(resize);
if (location.hash === "#demo") book.showModal();
