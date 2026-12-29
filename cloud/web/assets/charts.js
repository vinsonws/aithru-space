const NS = "http://www.w3.org/2000/svg";
function mkSVG(tag, attrs, text) {
  const el = document.createElementNS(NS, tag);
  for (const k in attrs) el.setAttribute(k, attrs[k]);
  if (text != null) el.textContent = text;
  return el;
}

function emptyChart(box) {
  const note = document.createElement("p");
  note.className = "chart-empty";
  note.textContent = "暂无数据";
  box.replaceChildren(note);
}

// Measure the content box so padded detail charts and initially hidden tabs
// both get the right scale. A data refresh only replaces the drawing function.
const trends = new WeakMap();
const resize = new ResizeObserver((entries) => {
  for (const { target, contentRect } of entries) {
    if (!target.isConnected) {
      resize.unobserve(target);
      trends.delete(target);
      continue;
    }
    const chart = trends.get(target);
    const width = Math.floor(contentRect.width);
    if (!chart || chart.width === width) continue;
    chart.width = width;
    if (width) chart.draw(width);
  }
});

export function lineChart(box, on, off, labels, aria) {
  let chart = trends.get(box);
  if (!chart) {
    chart = { width: 0 };
    trends.set(box, chart);
    resize.observe(box);
  }
  chart.draw = (width) => {
    if (!labels.length) return emptyChart(box);
    box.replaceChildren(drawTrend(width, on, off, labels, aria));
  };
  if (chart.width) chart.draw(chart.width);
}

function drawTrend(width, on, off, labels, aria) {
  const svg = mkSVG("svg", {
    viewBox: `0 0 ${width} 174`,
    width: "100%",
    height: 174,
    class: "chart",
    role: "img",
    tabindex: 0,
    "aria-label": aria,
  });
  const peak = Math.max(1, ...on, ...off);
  const unit = 10 ** Math.max(0, Math.floor(Math.log10(peak / 4)));
  const tick = Math.max(1, Math.round(peak / (4 * unit))) * unit;
  const top = Math.max(2, Math.ceil(peak / tick)) * tick;
  const left = Math.max(24, 12 + 8 * String(top).length);
  const plotWidth = Math.max(1, width - left - 24);
  const spacing = plotWidth / Math.max(1, labels.length - 1);
  const x = (i) => left + (labels.length === 1 ? plotWidth / 2 : i * spacing);
  const y = (v) => 148 - (v / top) * 136;
  const details = labels.map((label, i) =>
    `${label} · 上线 ${on[i]} · 断开 ${off[i]}`,
  );
  svg.append(mkSVG("desc", {}, details.join("，")));

  for (let value = 0; value <= top; value += tick) {
    const pos = y(value);
    svg.append(
      mkSVG("line", { x1: left, x2: width - 6, y1: pos, y2: pos, class: "ax" }),
      mkSVG("text", { x: left - 7, y: pos + 4, "text-anchor": "end" }, value),
    );
  }
  const stride = Math.ceil(48 / spacing);
  labels.forEach((label, i) => {
    if (i !== labels.length - 1 && (i % stride || labels.length - 1 - i < stride)) return;
    svg.append(mkSVG("text", { x: x(i), y: 168, "text-anchor": "middle" }, label));
  });

  const points = (values) => values.map((v, i) => `${x(i)},${y(v)}`).join(" ");
  svg.append(
    mkSVG("polyline", { points: points(on), class: "ser-on" }),
    mkSVG("polyline", { points: points(off), class: "ser-off", "stroke-dasharray": "6 5" }),
  );
  // Draw markers after both lines. At ties, nest the circle inside a larger
  // square so neither series disappears, even when both are zero all week.
  const size = spacing < 16 ? 2 : 3;
  const markerStep = Math.ceil(11 / spacing);
  labels.forEach((_, i) => {
    if (i !== labels.length - 1 && (i % markerStep || labels.length - 1 - i < markerStep)) return;
    const tied = on[i] === off[i];
    const half = size + (tied ? 2 : 0);
    const r = size - (tied ? 0.5 : 0);
    svg.append(
      mkSVG("rect", {
        x: x(i) - half, y: y(off[i]) - half,
        width: half * 2, height: half * 2, class: "dot-off",
      }),
      mkSVG("circle", { cx: x(i), cy: y(on[i]), r, class: "dot-on" }),
    );
  });

  const tip = mkSVG("g", { class: "chart-tip", "pointer-events": "none", visibility: "hidden" });
  const guide = mkSVG("line", { y1: 12, y2: 148, stroke: "currentColor", opacity: 0.24 });
  const background = mkSVG("rect", { rx: 5, height: 26 });
  const text = mkSVG("text", { "text-anchor": "middle" });
  tip.append(guide, background, text);
  let selected = labels.length - 1;
  function show(i) {
    selected = i;
    const tipWidth = Math.min(width, 130 + 8 * (String(on[i]).length + String(off[i]).length));
    const tx = Math.max(0, Math.min(x(i) - tipWidth / 2, width - tipWidth));
    const ty = Math.min(y(on[i]), y(off[i])) > 46 ? 8 : 114;
    guide.setAttribute("x1", x(i));
    guide.setAttribute("x2", x(i));
    background.setAttribute("x", tx);
    background.setAttribute("y", ty);
    background.setAttribute("width", tipWidth);
    text.setAttribute("x", tx + tipWidth / 2);
    text.setAttribute("y", ty + 17);
    text.textContent = details[i];
    tip.setAttribute("visibility", "visible");
  }
  const hide = () => tip.setAttribute("visibility", "hidden");
  labels.forEach((_, i) => {
    const region = mkSVG("rect", {
      x: x(i) - spacing / 2, width: spacing, height: 174, fill: "transparent",
    });
    region.onpointerenter = () => show(i);
    svg.append(region);
  });
  svg.append(tip);
  svg.onpointerleave = svg.onblur = hide;
  svg.onfocus = () => show(selected);
  svg.onkeydown = (event) => {
    if (event.key === "Escape") hide();
    if (event.key === "ArrowLeft") show(Math.max(0, selected - 1));
    if (event.key === "ArrowRight") show(Math.min(labels.length - 1, selected + 1));
  };
  return svg;
}

export function trendMini(values, step) {
  const svg = mkSVG("svg", {
    viewBox: "0 0 160 56",
    width: "100%",
    class: "trend-mini",
    "aria-hidden": "true",
    fill: "currentColor",
  });
  if (!values.length) return svg;
  const peak = Math.max(1, ...values);
  const y = (v) => 51 - (46 * v) / peak;
  if (step) {
    const path = values.map((v, i) =>
      i ? `H${5 + (150 * i) / (values.length - 1)} V${y(v)}` : `M5 ${y(v)}`,
    );
    if (values.length === 1) path.push("H155");
    svg.append(mkSVG("path", {
      d: path.join(" "), stroke: "currentColor", "stroke-width": 2.3,
      "stroke-linecap": "round", "stroke-linejoin": "round", fill: "none",
    }));
  } else {
    const slot = 160 / values.length;
    values.forEach((v, i) => {
      svg.append(mkSVG("rect", {
        x: (i + 0.175) * slot, y: y(v), height: 51 - y(v),
        width: slot * 0.65, rx: values.length > 7 ? 1 : 2,
      }));
    });
  }
  return svg;
}

// Each arc owns its pointer hit area, including the narrowest sections.
function ringSegment(start, angle, attrs) {
  if (angle === 2 * Math.PI) {
    return mkSVG("circle", { cx: 80, cy: 80, r: 66, ...attrs });
  }
  const point = (a) => `${80 + 66 * Math.sin(a)} ${80 - 66 * Math.cos(a)}`;
  const inset = Math.min(0.025, angle / 8);
  const large = angle - 2 * inset > Math.PI ? 1 : 0;
  return mkSVG("path", {
    d: `M${point(start + inset)} A66 66 0 ${large} 1 ${point(start + angle - inset)}`,
    ...attrs,
  });
}

export function donutChart(box, segs, aria) {
  const total = segs.reduce((sum, s) => sum + s.v, 0);
  delete box.dataset.activeStatus;
  const svg = mkSVG("svg", {
    viewBox: "0 0 160 160",
    class: "chart",
    role: "img",
    "aria-label": `${aria}，${total} 个组织`,
  });
  if (!total) svg.append(ringSegment(0, 2 * Math.PI, { class: "don-c don-empty" }));
  const countLabel = mkSVG("text", { x: 80, y: 80, "text-anchor": "middle", class: "don-total" }, total);
  const unitLabel = mkSVG("text", { x: 80, y: 101, "text-anchor": "middle", class: "don-unit" }, "个组织");
  const ul = document.createElement("ul");
  ul.className = "don-legend";
  const entries = [];
  let focused = null;
  function highlight(entry) {
    if (entry) box.dataset.activeStatus = entry.segment.label;
    else delete box.dataset.activeStatus;
    for (const current of entries) {
      current.item.classList.toggle("is-active", current === entry);
      current.arc?.classList.toggle("is-active", current === entry);
    }
    countLabel.textContent = entry ? entry.segment.v : total;
    unitLabel.textContent = entry ? entry.segment.label : "个组织";
  }
  let offset = 0;
  segs.forEach((segment, index) => {
    const item = document.createElement("li");
    item.dataset.status = segment.label;
    item.tabIndex = 0;
    item.setAttribute("aria-label", `${segment.label}，${segment.v} 个组织`);
    const swatch = document.createElement("span");
    swatch.className = "sw";
    swatch.style.setProperty("--swatch", segment.c);
    const count = document.createElement("span");
    count.className = "v";
    count.textContent = segment.v;
    item.append(swatch, segment.label, count);
    ul.append(item);
    const entry = { item, segment };
    entries.push(entry);
    if (segment.v > 0) {
      const angle = (segment.v / total) * 2 * Math.PI;
      entry.arc = ringSegment(offset, angle, {
        class: "don-c", stroke: segment.c, "data-status": segment.label,
      });
      svg.append(entry.arc);
      offset += angle;
    }
    for (const node of [item, entry.arc].filter(Boolean)) {
      node.onpointerenter = () => highlight(entry);
      node.onpointerleave = () => highlight(focused);
    }
    item.onfocus = () => {
      focused = entry;
      highlight(entry);
    };
    item.onblur = () => {
      focused = null;
      highlight(null);
    };
    item.onkeydown = (event) => {
      if (event.key === "Escape") highlight(null);
      const delta = { ArrowUp: -1, ArrowLeft: -1, ArrowDown: 1, ArrowRight: 1 }[event.key];
      if (!delta) return;
      event.preventDefault();
      entries[(index + delta + entries.length) % entries.length].item.focus();
    };
  });
  svg.append(countLabel, unitLabel);
  box.replaceChildren(svg, ul);
}

export function hbars(box, items, aria) {
  box.setAttribute("role", "group");
  box.setAttribute("aria-label", aria);
  if (!items.length) return emptyChart(box);
  const max = Math.max(1, ...items.map((i) => i.v));
  const rows = items.map((it) => {
    const row = document.createElement("div");
    row.className = "hb-row";
    row.setAttribute("role", "img");
    row.setAttribute("aria-label", `${it.label} ${it.v}`);
    row.innerHTML = '<span class="hb-l"></span><span class="hb-track"><span class="hb-fill"></span></span><span class="hb-v"></span>';
    const label = row.querySelector(".hb-l");
    label.textContent = label.title = it.label;
    row.querySelector(".hb-v").textContent = it.v;
    const bar = row.querySelector(".hb-fill");
    bar.style.width = (it.v / max) * 100 + "%";
    bar.style.backgroundColor = it.c;
    return row;
  });
  box.replaceChildren(...rows);
}
