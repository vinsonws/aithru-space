import { themeMode, setThemeMode } from "./theme.js";
import { messages } from "./login-assets/messages.js";
const $ = (s) => document.querySelector(s);
const $$ = (s) => [...document.querySelectorAll(s)];
const APPS = [
  {
    key: "drive",
    name: "云盘",
    tag: "Drive",
    rail: "团队文件",
    logo: "/static/space/drive.svg",
    c: "#2563eb",
    pitch: "文件在组织里流动。",
    points: [
      "团队空间与个人空间，目录即权限",
      "大文件直传，分片续传不断点",
      "链接分享，可到期、可撤销",
    ],
    wf: '<svg viewBox="0 0 640 360" role="img" aria-label="云盘界面示意"><g fill="none" stroke="currentColor" stroke-width="2" opacity=".4"><rect x="24" y="24" width="592" height="56" rx="12"/><circle cx="52" cy="52" r="5"/><circle cx="74" cy="52" r="5"/><circle cx="96" cy="52" r="5"/><rect x="24" y="92" width="150" height="244" rx="12"/><path d="M48 124h102M48 156h102M48 188h70"/><rect x="198" y="92" width="146" height="110" rx="12"/><rect x="360" y="92" width="146" height="110" rx="12"/><rect x="522" y="92" width="94" height="110" rx="12"/><rect x="198" y="218" width="146" height="118" rx="12"/><rect x="360" y="218" width="146" height="118" rx="12"/><rect x="522" y="218" width="94" height="118" rx="12"/></g><g fill="none" stroke="var(--ap-c)" stroke-width="2.5" opacity=".9"><rect x="198" y="92" width="146" height="110" rx="12"/><path d="M222 172l20-24 14 12 18-22 22 34"/></g></svg>',
  },
  {
    key: "knowledge",
    name: "知识库",
    tag: "Knowledge",
    rail: "沉淀与检索",
    logo: "/static/space/knowledge.svg",
    c: "#059669",
    pitch: "把散落的信息，收成知识。",
    points: [
      "页面级协作，改动全程可溯",
      "全文检索，秒级命中",
      "引用与回链，知识有出处",
    ],
    wf: '<svg viewBox="0 0 640 360" role="img" aria-label="知识库界面示意"><g fill="none" stroke="currentColor" stroke-width="2" opacity=".4"><rect x="24" y="24" width="592" height="56" rx="12"/><circle cx="52" cy="52" r="5"/><circle cx="74" cy="52" r="5"/><circle cx="96" cy="52" r="5"/><rect x="24" y="92" width="34" height="244" rx="10"/><rect x="84" y="92" width="248" height="40" rx="20"/><rect x="84" y="152" width="532" height="44" rx="10"/><rect x="84" y="208" width="532" height="44" rx="10"/><rect x="84" y="264" width="532" height="44" rx="10"/><path d="M108 174h130M108 230h170M108 286h110"/><path d="M560 174h30M560 230h30M560 286h30"/></g><g fill="none" stroke="var(--ap-c)" stroke-width="2.5" opacity=".9"><rect x="84" y="152" width="532" height="44" rx="10"/><circle cx="108" cy="174" r="4" fill="var(--ap-c)" stroke="none"/></g><circle cx="312" cy="112" r="4" fill="currentColor" opacity=".5"/></svg>',
  },
  {
    key: "page",
    name: "页面",
    tag: "Page",
    rail: "文档与发布",
    logo: "/static/space/page.svg",
    c: "oklch(from #06b6d4 calc(l*.68) c h)",
    pitch: "文档即产品。",
    points: ["块级编辑，实时协同", "一键发布到分享中心", "版本可回溯"],
    wf: '<svg viewBox="0 0 640 360" role="img" aria-label="页面界面示意"><g fill="none" stroke="currentColor" stroke-width="2" opacity=".4"><rect x="24" y="24" width="592" height="56" rx="12"/><circle cx="52" cy="52" r="5"/><circle cx="74" cy="52" r="5"/><circle cx="96" cy="52" r="5"/><rect x="24" y="92" width="34" height="244" rx="10"/><rect x="82" y="92" width="460" height="244" rx="12"/><path d="M106 130h150" stroke-width="7" stroke-linecap="round"/><path d="M106 158h300M106 180h260M106 202h180"/><rect x="106" y="226" width="240" height="56" rx="10"/><path d="M126 246h60M126 262h96"/><path d="M106 300h120M106 318h80"/><rect x="562" y="92" width="54" height="54" rx="12"/></g><g fill="none" stroke="var(--ap-c)" stroke-width="2.5" opacity=".9"><rect x="106" y="226" width="240" height="56" rx="10"/><path d="M576 118l12 12 20-24"/></g></svg>',
  },
  {
    key: "agenda",
    name: "日程",
    tag: "Agenda",
    rail: "共享时间",
    logo: "/static/space/agenda.svg",
    c: "oklch(from #38bdf8 calc(l*.6) c h)",
    pitch: "时间对齐，不用来回确认。",
    points: [
      "共享日历，全员一个视图",
      "智能排期，避开冲突时段",
      "与智能体联动，自动提醒",
    ],
    wf: '<svg viewBox="0 0 640 360" role="img" aria-label="日历界面示意"><g fill="none" stroke="currentColor" stroke-width="2" opacity=".4"><rect x="24" y="24" width="592" height="56" rx="12"/><circle cx="52" cy="52" r="5"/><circle cx="74" cy="52" r="5"/><circle cx="96" cy="52" r="5"/><path d="M24 100h592M24 160h592M24 220h592M24 280h592"/><path d="M108 100v236M192 100v236M276 100v236M360 100v236M444 100v236M528 100v236"/></g><rect x="117" y="168" width="58" height="12" rx="6" fill="var(--ap-c)" opacity=".9"/><rect x="285" y="228" width="58" height="12" rx="6" fill="currentColor" opacity=".35"/><rect x="453" y="110" width="67" height="44" rx="8" fill="none" stroke="var(--ap-c)" stroke-width="2.5" opacity=".9"/></svg>',
  },
  {
    key: "agent",
    name: "智能体",
    tag: "Agent",
    rail: "会话与记忆",
    logo: "/static/space/agent.svg",
    c: "#6d28d9",
    pitch: "交给会记住上下文的助手。",
    points: [
      "组织记忆，跨会话延续",
      "工具调用，结果可追溯",
      "会话可分享、可回放",
    ],
    wf: '<svg viewBox="0 0 640 360" role="img" aria-label="智能体会话示意"><g fill="none" stroke="currentColor" stroke-width="2" opacity=".4"><rect x="24" y="24" width="592" height="56" rx="12"/><circle cx="52" cy="52" r="5"/><circle cx="74" cy="52" r="5"/><circle cx="96" cy="52" r="5"/><rect x="330" y="100" width="286" height="72" rx="14"/><path d="M356 128h180M356 150h120"/><rect x="24" y="188" width="286" height="72" rx="14"/><path d="M50 216h150M50 238h200"/><rect x="24" y="276" width="300" height="34" rx="17"/><path d="M48 293h80"/><rect x="360" y="276" width="110" height="34" rx="17"/></g><g fill="none" stroke="var(--ap-c)" stroke-width="2" opacity=".9"><rect x="360" y="276" width="110" height="34" rx="17"/><path d="M380 293h18M406 293h18M432 293h18" stroke-linecap="round" stroke-width="2.5"/></g><circle cx="36" cy="224" r="12" fill="var(--ap-c)" opacity=".9"/></svg>',
  },
];
function readLocale() {
  try {
    const s = localStorage.getItem("aithru:locale");
    if (s === "en-US" || s === "zh-CN" || s === "ja-JP") return s;
  } catch (e) {}
  const n = (typeof navigator !== "undefined" && navigator.language) || "";
  const l = n.toLowerCase();
  if (l.startsWith("zh")) return "zh-CN";
  if (l.startsWith("ja")) return "ja-JP";
  if (l.startsWith("en")) return "en-US";
  return "zh-CN";
}
let locale = readLocale();
function applyLocale() {
  const L = messages[locale];
  document.documentElement.lang = locale;
  $$("[data-tc]").forEach((el) => (el.textContent = L[el.dataset.tc]));
  $$("[data-tk]").forEach((el) => (el.textContent = L[el.dataset.tk]));
  $("#langBtnHome").setAttribute("aria-label", L.language);
  $("#themeBtnHome").setAttribute("aria-label", L.theme);
  $$(".corner-menu .corner-item[data-locale]").forEach((it) =>
    it.setAttribute("aria-checked", it.dataset.locale === locale),
  );
  $$(".corner-menu .corner-item[data-mode]").forEach((it) =>
    it.setAttribute("aria-checked", it.dataset.mode === themeMode),
  );
}
let openMenu = null;
function closeMenus() {
  if (!openMenu) return;
  const btn = openMenu._btn;
  openMenu.classList.remove("open");
  btn.setAttribute("aria-expanded", "false");
  openMenu = null;
  btn.focus();
}
function toggleMenu(btn, menu) {
  if (openMenu === menu) {
    closeMenus();
    return;
  }
  if (openMenu) closeMenus();
  menu.classList.add("open");
  btn.setAttribute("aria-expanded", "true");
  menu._btn = btn;
  openMenu = menu;
  const first = menu.querySelector(".corner-item");
  if (first) first.focus();
}
$("#langBtnHome").addEventListener("click", () =>
  toggleMenu($("#langBtnHome"), $("#langMenuHome")),
);
$("#themeBtnHome").addEventListener("click", () =>
  toggleMenu($("#themeBtnHome"), $("#themeMenuHome")),
);
document.addEventListener("click", (e) => {
  if (openMenu && !e.target.closest(".corner-wrap")) closeMenus();
});
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && openMenu) closeMenus();
});
$$(".corner-menu").forEach((m) =>
  m.addEventListener("keydown", (e) => {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    e.preventDefault();
    const items = [...m.querySelectorAll(".corner-item")];
    const i = items.indexOf(document.activeElement);
    const n =
      (i + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
    items[n].focus();
  }),
);
$$(".corner-menu .corner-item[data-locale]").forEach((it) =>
  it.addEventListener("click", () => {
    locale = it.dataset.locale;
    try {
      localStorage.setItem("aithru:locale", locale);
    } catch (e) {}
    applyLocale();
    closeMenus();
  }),
);
$$(".corner-menu .corner-item[data-mode]").forEach((it) =>
  it.addEventListener("click", () => {
    setThemeMode(it.dataset.mode);
    applyLocale();
    closeMenus();
  }),
);

/* ============ 首页：应用深读 ============ */
let curApp = "drive";
function renderRail() {
  $("#appRail").innerHTML = APPS.map(
    (a) =>
      `<button class="app-tab" role="tab" data-app="${a.key}" aria-selected="false"><img src="${a.logo}" alt=""><span class="od-stack"><span class="t-name">${a.name}</span><span class="t-role">${a.rail}</span></span></button>`,
  ).join("");
}
function selectApp(key) {
  const a = APPS.find((x) => x.key === key);
  if (!a) return;
  curApp = key;
  $$("#appRail .app-tab").forEach((b) =>
    b.setAttribute("aria-selected", b.dataset.app === key),
  );
  const p = $("#appPanel");
  p.style.setProperty("--ap-c", a.c);
  p.innerHTML = `<div class="ap-head"><img src="${a.logo}" alt=""><span class="ap-name">${a.name}</span><span class="ap-chip">${a.tag}</span></div>
  <p class="ap-pitch">${a.pitch}</p>
  <ul class="ap-points">${a.points.map((pt, i) => `<li><span class="n">0${i + 1}</span>${pt}</li>`).join("")}</ul>
  <figure class="ap-shot">${a.wf}</figure>`;
}
$("#appRail").addEventListener("click", (e) => {
  const b = e.target.closest(".app-tab");
  if (b) selectApp(b.dataset.app);
});
$("#appRail").addEventListener("keydown", (e) => {
  if (!["ArrowDown", "ArrowUp", "ArrowLeft", "ArrowRight"].includes(e.key))
    return;
  e.preventDefault();
  const tabs = $$("#appRail .app-tab");
  const i = tabs.findIndex((t) => t.dataset.app === curApp);
  const n =
    (i +
      (e.key === "ArrowDown" || e.key === "ArrowRight" ? 1 : -1) +
      tabs.length) %
    tabs.length;
  selectApp(tabs[n].dataset.app);
  tabs[n].focus();
});
$$(".hero-app[data-app]").forEach((a) =>
  a.addEventListener("click", () => selectApp(a.dataset.app)),
);
/* 场景视差（尊重减弱动效） */
const REDUCE =
  window.matchMedia &&
  window.matchMedia("(prefers-reduced-motion: reduce)").matches;
if (!REDUCE) {
  const wraps = $$("[data-parallax]");
  let ticking = false;
  const applyPar = () => {
    ticking = false;
    const vh = window.innerHeight;
    wraps.forEach((w) => {
      const r = w.parentElement.getBoundingClientRect();
      if (r.bottom < 0 || r.top > vh) return;
      const f = parseFloat(w.dataset.parallax) || 0;
      const d = (r.top + r.height / 2 - vh / 2) * -f;
      w.style.transform = "translate3d(0," + d.toFixed(1) + "px,0)";
    });
  };
  window.addEventListener(
    "scroll",
    () => {
      if (!ticking) {
        ticking = true;
        requestAnimationFrame(applyPar);
      }
    },
    { passive: true },
  );
  applyPar();
}
/* 自动播放：入口卡打字机演示 */
(function () {
  const input = $("#heroOrg");
  if (!input) return;
  const base = "例如：";
  const orgs = ["云帆设计工作室", "明州律所", "星野文创"];
  let oi = 0,
    ci = 0,
    t = null;
  if (REDUCE) {
    input.placeholder = base + orgs[0];
    return;
  }
  input.addEventListener("focus", () => {
    input.placeholder = base + orgs[oi];
  });
  function typeNext() {
    const text = orgs[oi];
    ci = 0;
    (function step() {
      if (
        document.hidden ||
        input.value !== "" ||
        document.activeElement === input
      ) {
        t = setTimeout(typeNext, 1600);
        return;
      }
      ci++;
      input.placeholder =
        base + text.slice(0, ci) + (ci < text.length ? "▍" : "");
      if (ci < text.length) {
        t = setTimeout(step, 120);
      } else {
        t = setTimeout(() => {
          oi = (oi + 1) % orgs.length;
          t = setTimeout(typeNext, 1000);
        }, 2400);
      }
    })();
  }
  typeNext();
})();
/* 自动播放：应用轮播（用户点选后停止） */
(function () {
  const panel = $("#appPanel"),
    rail = $("#appRail");
  if (!panel || !rail) return;
  if (REDUCE) return;
  let idx = APPS.findIndex((a) => a.key === curApp),
    userTook = false;
  function inView() {
    const r = rail.getBoundingClientRect();
    return r.bottom > 0 && r.top < window.innerHeight;
  }
  rail.addEventListener("click", () => {
    userTook = true;
  });
  panel.addEventListener("click", () => {
    userTook = true;
  });
  (function cycle() {
    setTimeout(() => {
      if (!userTook && !document.hidden && inView()) {
        idx = (idx + 1) % APPS.length;
        panel.classList.add("swapping");
        setTimeout(() => {
          selectApp(APPS[idx].key);
          panel.classList.remove("swapping");
        }, 230);
      }
      cycle();
    }, 5000);
  })();
})();

/* ============ 首页：液态玻璃演示 ============ */
let curGp = "work";
function renderGpStats(key) {
  curGp = key;
  const sets = {
    work: () => [
      { n: 5, l: "应用" },
      { n: 60, l: "在线会话" },
    ],
    share: () => [
      { n: 12, l: "有效分享" },
      { n: 3, l: "今日到期" },
    ],
    login: () => [
      { n: 5, l: "组织" },
      { n: 3, l: "在线出口" },
    ],
  };
  $("#gpStats").innerHTML = sets[key]()
    .map(
      (s) =>
        `<div class="gp-stat od-stack"><span class="n">${s.n}</span><span class="l">${s.l}</span></div>`,
    )
    .join("");
}
$$("#gpTabs .gp-tab").forEach((b) =>
  b.addEventListener("click", () => {
    $$("#gpTabs .gp-tab").forEach((x) =>
      x.setAttribute("aria-selected", x === b),
    );
    renderGpStats(b.dataset.gp);
  }),
);
const stage = $("#glassStage"),
  panel = $("#glassPanel");
stage.addEventListener("pointermove", (e) => {
  const r = panel.getBoundingClientRect();
  panel.style.setProperty("--mx", e.clientX - r.left + "px");
  panel.style.setProperty("--my", e.clientY - r.top + "px");
});
$$(".glass-thick .tab").forEach((b) =>
  b.addEventListener("click", () => {
    $$(".glass-thick .tab").forEach((x) => {
      x.classList.toggle("active", x === b);
      x.setAttribute("aria-selected", x === b);
    });
    panel.style.setProperty("--gblur", b.dataset.thick + "px");
  }),
);

/* ============ 进场动效 ============ */
const io = new IntersectionObserver(
  (es) =>
    es.forEach((x) => {
      if (x.isIntersecting) {
        x.target.classList.add("in");
        io.unobserve(x.target);
      }
    }),
  { threshold: 0.12 },
);
$$(".reveal,.stagger").forEach((el) => io.observe(el));

renderRail();
selectApp("drive");
renderGpStats("work");
applyLocale();
