import "./theme.js";
import { errorText } from "./error.js";
import { openScene } from "./gallery.js";
import { translate, language } from "./language.js";

const one = (s) => document.querySelector(s);
const all = (s) => document.querySelectorAll(s);
const menu = one("#menu-toggle");
const languageMenu = one(".preferences details");
function toggleMenu(open) {
  one("#main-menu").classList.toggle("open", open);
  menu.setAttribute("aria-expanded", String(open));
  if (!open) languageMenu.open = false;
}
menu.onclick = () => toggleMenu(menu.getAttribute("aria-expanded") !== "true");
document.addEventListener("click", (e) => {
  if (!languageMenu.contains(e.target)) languageMenu.open = false;
  if (!e.target.closest(".preferences, #menu-toggle")) toggleMenu(false);
});
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape") toggleMenu(false);
});
for (const b of all("[data-locale]")) {
  b.setAttribute("aria-pressed", String(language === b.dataset.locale));
  b.onclick = () => {
    try {
      localStorage.setItem("aithru:locale", b.dataset.locale);
    } catch {}
    location.reload();
  };
}
const links = [...all(".mast nav a")];
function currentSection() {
  const atEnd =
    window.scrollY + innerHeight >= document.documentElement.scrollHeight - 2;
  const active = atEnd
    ? links.at(-1)
    : links
        .filter(
          (a) => one(a.hash).getBoundingClientRect().top < innerHeight * 0.45,
        )
        .at(-1);
  for (const a of links) {
    if (a === active) a.setAttribute("aria-current", "location");
    else a.removeAttribute("aria-current");
  }
}
currentSection();
window.addEventListener("scroll", currentSection, { passive: true });

const examples = [
  [
    "春季展览，最后定在哪天开幕？",
    "4 月 18 日，周六上午 10 点。",
    "策展例会纪要",
    "M14 2H5v20h14V7zM14 2v6h5M8 12h8M8 16h8",
  ],
  [
    "帮我写两句本周的筹展进展。",
    "开幕时间已定，展厅动线已确认。",
    "查看周报草稿",
    "M14 2H5v20h14v-5M14 2v6h5M11 17l1-4 8-8 2 2-8 8z",
  ],
  [
    "开幕当天上午有哪些安排？",
    "9 点检查展厅，10 点开幕。",
    "查看当天安排",
    "M3 5h18v16H3zM3 10h18M8 3v4M16 3v4M8 14h1M14 14h1M8 17h1",
  ],
];
const tasks = all(".examples button");
let current = 0;
function example(index, animate = true) {
  current = index;
  tasks.forEach((b, i) => b.setAttribute("aria-pressed", String(index === i)));
  const [question, answer, source, path] = examples[index];
  one("#question").textContent = translate(question);
  one("#answer").textContent = translate(answer);
  one("#source span").textContent = translate(source);
  one("#source-icon").setAttribute("d", path);
  if (animate && !matchMedia("(prefers-reduced-motion: reduce)").matches) {
    for (const el of all("#answer,#source"))
      el.animate(
        { opacity: [0, 1], transform: ["translateY(5px)", "none"] },
        { duration: 400, easing: "ease-out" },
      );
  }
}
tasks.forEach((b, i) => (b.onclick = () => example(i)));
one("#replay").onclick = () => example(current);
one("#source").onclick = () => openScene(current);
example(0, false);

const form = one("#demo");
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
    if (response.status !== 204) throw new Error(await errorText(response));
    form.reset();
    status.textContent = translate("预约已收到，我们会通过邮件联系你。");
  } catch (error) {
    status.textContent =
      error instanceof TypeError
        ? translate("提交失败，请稍后重试。")
        : error.message;
  } finally {
    submit.disabled = false;
  }
};

/* 顶栏滚动态 + 段落进场 */
const mast = document.querySelector(".mast");
const hero = document.querySelector("#top");
function mastState() {
  mast.classList.toggle(
    "scrolled",
    (window.scrollY || pageYOffset) >
      hero.offsetTop + hero.offsetHeight - mast.offsetHeight,
  );
}
addEventListener("scroll", mastState, { passive: true });
mastState();
if (!matchMedia("(prefers-reduced-motion: reduce)").matches) {
  const io = new IntersectionObserver(
    (entries) => {
      for (const entry of entries)
        if (entry.isIntersecting) {
          entry.target.classList.add("in");
          io.unobserve(entry.target);
        }
    },
    { threshold: 0.15 },
  );
  for (const el of all(
    "#apps .stage,#apps .app-list,#faq .questions,#faq #demo",
  ))
    io.observe(el);
}

/* 设计升级层：首屏照片视差 + 缓慢漂移（配合 upgrade.css，可整体删除回退） */
if (!matchMedia("(prefers-reduced-motion: reduce)").matches) {
  const hero = one("#top");
  const tick = () => {
    if (!document.hidden && hero) {
      const t = performance.now() / 1000;
      hero.style.setProperty(
        "--bs",
        (
          1.07 + 0.04 * (0.5 + 0.5 * Math.sin((t * 2 * Math.PI) / 22))
        ).toFixed(4),
      );
      hero.style.setProperty(
        "--bp",
        (
          Math.min(window.scrollY || pageYOffset || 0, hero.offsetHeight) *
          0.08
        ).toFixed(1) + "px",
      );
    }
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
}
