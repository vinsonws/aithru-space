const NS = "http://www.w3.org/2000/svg";
function mkSVG(tag, attrs) {
  const el = document.createElementNS(NS, tag);
  for (const k in attrs) el.setAttribute(k, attrs[k]);
  return el;
}
export function lineChart(box, on, off, labels, aria) {
  box.innerHTML = "";
  const W = Math.max(340, box.clientWidth || 1000),
    H = 150,
    L = 36,
    R = 22,
    T = 14,
    B = 28;
  const iw = W - L - R,
    ih = H - T - B;
  const max = Math.max(1, ...on, ...off);
  const top = Math.ceil(max / 2) * 2;
  const X = (i) =>
    L + iw * (labels.length === 1 ? 0.5 : i / (labels.length - 1));
  const Y = (v) => T + ih * (1 - v / top);
  const svg = mkSVG("svg", {
    viewBox: `0 0 ${W} ${H}`,
    width: "100%",
    height: H,
    class: "chart",
    role: "img",
    "aria-label": aria,
  });
  [0, top / 2, top].forEach((v) => {
    svg.appendChild(
      mkSVG("line", { x1: L, x2: W - R, y1: Y(v), y2: Y(v), class: "ax" }),
    );
    const t = mkSVG("text", { x: L - 8, y: Y(v) + 3, "text-anchor": "end" });
    t.textContent = v;
    svg.appendChild(t);
  });
  const step = Math.ceil((labels.length - 1) / (W < 500 ? 4 : 6));
  labels.forEach((lb, i) => {
    if (
      i !== labels.length - 1 &&
      (i % step !== 0 || X(labels.length - 1) - X(i) < 42)
    )
      return;
    const t = mkSVG("text", { x: X(i), y: H - 8, "text-anchor": "middle" });
    t.textContent = lb;
    svg.appendChild(t);
  });
  const pts = on.map((v, i) => `${X(i)},${Y(v)}`).join(" ");
  svg.appendChild(
    mkSVG("polygon", {
      points: `${pts} ${X(on.length - 1)},${T + ih} ${X(0)},${T + ih}`,
      class: "ser-on-a",
    }),
  );
  svg.appendChild(mkSVG("polyline", { points: pts, class: "ser-on" }));
  svg.appendChild(
    mkSVG("polyline", {
      points: off.map((v, i) => `${X(i)},${Y(v)}`).join(" "),
      class: "ser-off",
    }),
  );
  if (on.length <= 8) {
    on.forEach((v, i) => {
      const c = mkSVG("circle", { cx: X(i), cy: Y(v), r: 3, class: "dot-on" });
      const ti = mkSVG("title", {});
      ti.textContent = `${labels[i]} · 上线 ${on[i]} · 断开 ${off[i]}`;
      c.appendChild(ti);
      svg.appendChild(c);
    });
  }
  box.appendChild(svg);
  drawIn(svg.querySelectorAll(".ser-on,.ser-off"));
}
function drawIn(lines) {
  if (matchMedia("(prefers-reduced-motion: reduce)").matches) return;
  for (const line of lines) {
    const len = line.getTotalLength();
    line.style.strokeDasharray = len;
    line.style.strokeDashoffset = len;
    line
      .animate(
        { strokeDashoffset: [len, 0] },
        { duration: 400, easing: "ease-out", fill: "forwards" },
      )
      .onfinish = () => {
        line.style.strokeDasharray = "";
        line.style.strokeDashoffset = "";
      };
  }
}
export function donutChart(box, segs, aria) {
  box.innerHTML = "";
  const total = segs.reduce((s, x) => s + x.v, 0);
  const svg = mkSVG("svg", {
    viewBox: "0 0 160 160",
    class: "chart",
    role: "img",
    "aria-label": aria,
  });
  let acc = 0;
  segs.forEach((s) => {
    if (s.v <= 0) return;
    const c = mkSVG("circle", {
      cx: 80,
      cy: 80,
      r: 54,
      pathLength: 100,
      class: "don-c " + s.cls,
    });
    const len = Math.max(0, (s.v / total) * 100 - 1.2);
    c.setAttribute("stroke-dasharray", `${len} ${100 - len}`);
    c.setAttribute("stroke-dashoffset", (-acc / total) * 100);
    c.setAttribute("transform", "rotate(-90 80 80)");
    const ti = mkSVG("title", {});
    ti.textContent = `${s.label} ${s.v}`;
    c.appendChild(ti);
    svg.appendChild(c);
    acc += s.v;
  });
  const num = mkSVG("text", {
    x: 80,
    y: 84,
    "text-anchor": "middle",
    class: "don-total",
  });
  num.textContent = total;
  svg.appendChild(num);
  const lab = mkSVG("text", { x: 80, y: 102, "text-anchor": "middle" });
  lab.textContent = "个组织";
  svg.appendChild(lab);
  const ul = document.createElement("ul");
  ul.className = "don-legend";
  for (const segment of segs) {
    const item = document.createElement("li");
    const swatch = document.createElement("span");
    swatch.className = "sw";
    swatch.style.backgroundColor = segment.c;
    const count = document.createElement("span");
    count.className = "v";
    count.textContent = segment.v;
    item.append(swatch, segment.label, count);
    ul.append(item);
  }
  box.appendChild(svg);
  box.appendChild(ul);
}
export function hbars(box, items, aria) {
  box.innerHTML = "";
  box.setAttribute("role", "group");
  box.setAttribute("aria-label", aria);
  const max = Math.max(1, ...items.map((i) => i.v));
  items.forEach((it) => {
    const row = document.createElement("div");
    row.className = "hb-row";
    row.setAttribute("role", "img");
    row.setAttribute("aria-label", `${it.label} ${it.v}`);
    row.innerHTML = `<span class="hb-l"></span><span class="hb-track"><span class="hb-fill"></span></span><span class="hb-v">${it.v}</span>`;
    const bar = row.querySelector(".hb-fill");
    bar.style.width = "0%";
    bar.style.backgroundColor = it.c;
    bar.getBoundingClientRect();
    requestAnimationFrame(() => {
      bar.style.width = (it.v / max) * 100 + "%";
    });
    row.querySelector(".hb-l").textContent = it.label;
    box.appendChild(row);
  });
}
