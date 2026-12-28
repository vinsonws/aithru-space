import "./theme.js";
import { errorText } from "./error.js";
import { lineChart, donutChart, hbars } from "./charts.js";
const one = (selector) => document.querySelector(selector);
const all = (selector) => [...document.querySelectorAll(selector)];
const orgPath = (code) => "/admin/orgs/" + encodeURIComponent(code);
const orgCode = location.pathname.match(
  /^\/admin\/orgs\/([a-z0-9][a-z0-9_-]{0,62})$/,
)?.[1];
function element(tag, text, className) {
  const node = document.createElement(tag);
  if (text != null) node.textContent = text;
  if (className) node.className = className;
  return node;
}
function notify(text) {
  one("#feedback").textContent = text;
}
async function api(path, data) {
  const options =
    data === undefined
      ? {}
      : {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(data),
        };
  const res = await fetch(path, options);
  if (!res.ok) {
    if (res.status === 401)
      location.replace(
        "/admin/login" + (orgCode ? "?org=" + encodeURIComponent(orgCode) : ""),
      );
    const error = new Error((await errorText(res)) || "请求失败");
    error.status = res.status;
    throw error;
  }
  return res.status === 204 ? null : res.json();
}
async function run(action, control) {
  if (control) control.disabled = true;
  try {
    notify("");
    await action();
  } catch (err) {
    notify(err.message);
  } finally {
    if (control) control.disabled = false;
  }
}
one("#logout").onclick = () =>
  run(async () => {
    await api("/api/admin/logout", {});
    location.assign("/admin/login");
  }, one("#logout"));
function submit(selector, action) {
  one(selector).onsubmit = (event) => {
    event.preventDefault();
    const form = event.currentTarget;
    run(
      () => action(Object.fromEntries(new FormData(form))),
      form.querySelector("button:not([type=button])"),
    );
  };
}
let state, metrics;
const dialog = one("#registration");
function showGrant(org, binding, purpose) {
  const form = one("#grant-form");
  form.reset();
  form.hidden = false;
  one("#grant-result").hidden = true;
  one("#admin-code").textContent = "";
  one("#grant-error").textContent = "";
  const options = org
    ? [org]
    : state.organizations.filter((item) => item.enabled);
  const field = form.elements.Org;
  field.replaceChildren(
    ...options.map(
      (item) => new Option(item.name + " · " + item.code, item.code),
    ),
  );
  function selectOrg() {
    const item = options[field.selectedIndex];
    const exit = org
      ? binding
      : item.bindings.find((b) => b.state === "active");
    form.elements.Gateway.value = purpose === "rotate" ? exit.gateway : "";
    form.elements.LocalOrg.value = exit?.local_org || item.id;
    form.elements.ReplacesID.value =
      purpose === "activate" ? exit?.id || "" : "";
  }
  field.onchange = selectOrg;
  selectOrg();
  form.elements.Purpose.value = purpose;
  form.elements.Gateway.readOnly = purpose === "rotate";
  form.elements.LocalOrg.readOnly = purpose === "rotate";
  one("#grant-title").textContent =
    purpose === "rotate" ? "轮换出口凭证" : "创建接入入口";
  dialog.showModal();
}
const orgDialog = one("#organization-dialog");
function editOrganization(org) {
  const form = one("#organization-form");
  form.reset();
  form.elements.Org.readOnly = Boolean(org);
  form.elements.Org.value = org?.code || "";
  form.elements.Name.value = org?.name || "";
  form.elements.Name.required = Boolean(org);
  one("#org-dialog-title").textContent = org ? "修改组织名称" : "创建公网组织";
  one("#save-org").textContent = org ? "保存名称" : "创建组织";
  one("#organization-error").textContent = "";
  orgDialog.showModal();
}
one("#issue").onclick = () => showGrant(null, null, "activate");
one("#create").onclick = () => editOrganization();
one("#cancel-organization").onclick = () => orgDialog.close();
submit("#organization-form", async (body) => {
  try {
    if (one("#organization-form").elements.Org.readOnly) {
      await api("/api/admin/change", { ...body, Action: "rename" });
    } else {
      await api("/api/admin/organizations", body);
      location.assign(orgPath(body.Org));
      return;
    }
    one("#org-search").value = "";
    one("#org-status").value = "";
    orgDialog.close();
    await loadState();
  } catch (error) {
    one("#organization-error").textContent = error.message;
  }
});
one("#cancel").onclick = () => dialog.close();
one("#done").onclick = () => dialog.close();
dialog.onclose = () => (one("#admin-code").textContent = "");
submit("#grant-form", async (body) => {
  try {
    const result = await api("/api/admin/grants", body);
    one("#grant-form").hidden = true;
    one("#grant-result").hidden = false;
    one("#admin-code").textContent = result.code;
    await loadState();
  } catch (e) {
    one("#grant-error").textContent = e.message;
  }
});
function button(label, action) {
  const b = element("button", label);
  b.onclick = () => run(action, b);
  return b;
}
async function change(org, action, id, label) {
  if (!confirm(label + "？组织：" + org.code)) return;
  await api("/api/admin/change", { Org: org.code, Action: action, ID: id });
  await loadState();
}
async function orgDetail(org, reopenSessions) {
  const panel = one("#binding-detail");
  panel.replaceChildren();
  one("#new-binding")?.remove();
  if (!org) return;
  const meta = element("div", null, "detail-meta");
  for (const [label, value] of [
    ["组织 ID", org.id],
    ["登录标识", org.code],
    ["状态", org.enabled ? "启用" : "已停用"],
    ["公网会话", metrics.sessions],
  ]) {
    const item = element("span");
    item.append(element("span", label));
    const data = element("b", value);
    data.title = value;
    item.append(data);
    meta.append(item);
  }
  const copyID = button("复制", async () => {
    await navigator.clipboard.writeText(org.id);
    notify("组织 ID 已复制");
  });
  meta.firstElementChild.append(copyID);
  panel.append(meta);
  const traffic = element("details", null, "traffic");
  traffic.append(element("summary", "流量统计"));
  for (const [protocol, data] of Object.entries(state.traffic || {})) {
    traffic.append(
      element(
        "p",
        protocol.toUpperCase() +
          " · 本次运行 " +
          data.requests +
          " 个请求 · 传输中 " +
          data.active +
          " · 上行 " +
          data.uploadBytes +
          " B · 下行 " +
          data.downloadBytes +
          " B · 范围请求 " +
          data.rangeRequests +
          " · 中断 " +
          data.interrupted,
      ),
    );
  }
  const tools = element("div", null, "tools");
  panel.append(tools);
  tools.append(button("修改组织名称", () => editOrganization(org)));
  const sessions = element("div");
  panel.append(sessions);
  async function showSessions() {
    const rows = await api(
      "/api/admin/sessions?" + new URLSearchParams({ org: org.code }),
    );
    sessions.replaceChildren(
      element("h4", "有效公网会话（" + rows.length + "）"),
    );
    for (const session of rows) {
      const row = element("div", null, "record");
      row.append(
        element(
          "p",
          "浏览器授权 #" +
            session.grant_id.slice(0, 8) +
            " · 添加于 " +
            new Date(session.added_at).toLocaleString() +
            " · 到期 " +
            new Date(session.expires_at).toLocaleString(),
        ),
        element("small", "会话 " + session.id),
        button("撤销此会话", async () => {
          if (
            !confirm(
              "撤销 " +
                org.code +
                " 中授权 " +
                session.grant_id +
                " 的这次公网登录？",
            )
          )
            return;
          await api("/api/admin/change", {
            Org: org.code,
            Action: "revoke-session",
            ID: session.id,
          });
          await loadState(true);
        }),
      );
      row.append(
        button("撤销授权并退出", async () => {
          const count = rows.filter(
            (other) => other.grant_id === session.grant_id,
          ).length;
          if (
            !confirm(
              org.code +
                " · " +
                session.grant_id +
                " · " +
                new Date(session.added_at).toLocaleString() +
                " 添加。撤销授权并退出 " +
                count +
                " 次公网登录？",
            )
          )
            return;
          await api("/api/admin/change", {
            Org: org.code,
            Action: "revoke-authorization",
            ID: session.grant_id,
          });
          await loadState(true);
        }),
      );
      sessions.append(row);
    }
  }
  tools.append(button("查看公网会话", showSessions));
  if (org.enabled)
    tools.append(
      button("创建接入入口", () =>
        showGrant(
          org,
          org.bindings.find((b) => b.state === "active"),
          "activate",
        ),
      ),
    );
  if (org.enabled) {
    const create = tools.lastElementChild;
    create.id = "new-binding";
    one("#panel-orgs .panel-tools").append(create);
  }
  const label = org.enabled ? "停用组织并断开连接" : "启用组织";
  tools.append(
    button(label, () =>
      change(org, org.enabled ? "disable" : "enable", "", label),
    ),
  );
  const tabs = element("nav", null, "org-tabs");
  tabs.append(
    button("接入出口", () =>
      panel
        .querySelector(".detail, .empty")
        ?.scrollIntoView({ block: "center" }),
    ),
    button("用户活动", () => showPanel("users")),
    button("接入记录", () => showPanel("records")),
  );
  panel.append(tabs);
  if (!org.bindings.length)
    panel.append(element("p", "该组织尚无接入入口。", "empty"));
  for (const b of org.bindings) {
    const section = element("section", null, "detail");
    panel.append(section);
    const status = bindingStatus(b);
    const header = element("header", null, "binding-head");
    header.append(element("h3", b.gateway), badge(status));
    section.append(header);
    const counts = metrics.bindings[b.id];
    const facts = element("div", null, "detail-meta");
    for (const [title, value] of [
      ["最近接入", recent(b.last_online)],
      ["近 24 小时上线", (counts?.connects || 0) + " 次"],
      ["近 24 小时断开", (counts?.disconnects || 0) + " 次"],
    ]) {
      const field = element("span", title);
      field.append(element("b", value));
      facts.append(field);
    }
    const info = element("details", null, "binding-info");
    info.append(element("summary", "本地组织 " + b.local_org));
    for (const [label, date] of [
      ["创建", b.created_at],
      ["启用", b.activated_at],
      ["退役", b.retired_at],
    ]) {
      if (date)
        info.append(
          element("p", label + " · " + new Date(date).toLocaleString()),
        );
    }
    section.append(facts, info);
    header.append(
      button("查看入口记录", () => {
        one("#log-binding").value = b.id;
        showPanel("records");
      }),
    );
    if (b.state === "retired") continue;
    if (
      b.state === "active" &&
      !state.online[b.id] &&
      org.enabled &&
      b.last_connection_event === "gateway.disconnected"
    )
      section.append(element("p", "最近连接已中断，等待 Gateway 重连。"));
    if (org.enabled && b.state === "active")
      header.append(
        button("轮换或补发凭证", () => showGrant(org, b, "rotate")),
      );
    for (const id of b.credentials) {
      const row = element("div", null, "record");
      row.append(
        element("p", "凭证 " + id),
        button("吊销凭证", () =>
          change(org, "revoke-credential", id, "吊销凭证并断开使用它的连接"),
        ),
      );
      section.append(row);
    }
    for (const id of b.grants) {
      const row = element("div", null, "record");
      row.append(
        element("p", "待兑换授权 " + id),
        button("撤销注册码", () =>
          change(org, "revoke-grant", id, "撤销注册码"),
        ),
      );
      section.append(row);
    }
  }
  if (state.events.length) {
    panel.append(element("h3", "最近记录", "dt-sub"));
    for (const event of state.events.slice(0, 4)) {
      const row = element("div", null, "recent-event");
      row.append(
        element("time", recent(event.occurred_at)),
        element("span", eventNames[event.action] || event.action),
        element("span", event.target || event.actor),
      );
      panel.append(row);
    }
  }
  if (traffic.children.length > 1) panel.append(traffic);
  const trend = element("div", null, "card spark-box");
  panel.append(element("h3", "近 7 天连接", "dt-sub"), trend);
  const days = metrics.days.slice(-7);
  lineChart(
    trend,
    days.map((d) => d.connects),
    days.map((d) => d.disconnects),
    days.map((d) => d.day.slice(5)),
    "组织近 7 天连接",
  );
  if (reopenSessions) await showSessions();
}
function bindingStatus(binding) {
  if (binding.state === "retired") return "已退役";
  if (binding.state === "active")
    return state.online[binding.id] ? "在线" : "离线";
  return binding.grants.length ? "待注册" : "注册码失效";
}
function orgStatus(org) {
  if (!org.enabled) return "已停用";
  const binding =
    org.bindings.find((b) => b.state === "active") ||
    org.bindings.find((b) => b.state === "pending");
  return binding ? bindingStatus(binding) : "尚无入口";
}
function renderOrganizations() {
  if (!state) return;
  const list = one("#organization-list");
  const query = one("#org-search").value.trim().toLowerCase();
  const status = one("#org-status").value;
  const matches = state.organizations.filter(
    (org) =>
      (!status || orgStatus(org) === status) &&
      [org.name, org.code, org.id, ...org.bindings.map((b) => b.gateway)].some(
        (value) => value.toLowerCase().includes(query),
      ),
  );
  list.replaceChildren();
  if (!matches.length)
    list.append(
      element(
        "p",
        state.organizations.length ? "没有符合条件的组织。" : "尚无公网组织。",
        "empty",
      ),
    );
  for (const org of matches) {
    const row = element("a", null, "org-row");
    row.href = orgPath(org.code);
    const label = element("span", null, "od-stack");
    const status = orgStatus(org);
    label.append(
      element("span", org.name, "org-name"),
      element("span", org.code, "org-slug"),
    );
    const lead = element("span", null, "org-main");
    const dot = element("i", null, "org-dot");
    dot.style.background =
      { 在线: "var(--emerald)", 离线: "var(--rose)", 待注册: "var(--amber)" }[
        status
      ] || "var(--muted)";
    lead.title = status;
    lead.append(dot, label);
    row.setAttribute(
      "aria-label",
      org.name + " · " + org.code + " · " + status,
    );
    const id = element("span", org.id.slice(0, 8), "org-cell");
    id.title = org.id;
    row.append(
      lead,
      id,
      element("span", org.bindings.length, "org-cell"),
      element("span", org.sessions, "org-cell"),
      element("span", "›", "org-chev"),
    );
    list.append(row);
  }
}
function recent(date) {
  if (!date) return "—";
  const t = new Date(date);
  return (
    (t.toDateString() === new Date().toDateString()
      ? "今天"
      : t.toLocaleDateString()) +
    " " +
    t.toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit" })
  );
}
function badge(status) {
  const label = element("span", status, "status");
  label.dataset.status = status;
  return label;
}
function renderAttention(orgs) {
  const pending = one("#pending");
  pending.replaceChildren();
  for (const org of orgs) {
    const status = orgStatus(org);
    if (!org.enabled || status === "在线") continue;
    const b =
      org.bindings.find((b) => b.state === "active") ||
      org.bindings.find((b) => b.state === "pending");
    const row = element("a", null, "attention-row");
    row.href = orgPath(org.code);
    row.append(
      element("span", org.name),
      element("span", b?.gateway || "—"),
      badge(status),
      element("time", recent(b?.last_online)),
      element("span", "查看详情　›"),
    );
    pending.append(row);
  }
  one("#attention").hidden = !pending.childElementCount;
}
function renderMetrics() {
  const orgs = state.organizations,
    days = metrics.days;
  const categories = [
    ["在线", "em", "emerald"],
    ["待注册", "am", "amber"],
    ["离线", "ro", "rose"],
    ["已停用", "mu", "muted"],
    ["注册码失效", "mu", "muted"],
    ["尚无入口", "mu", "muted"],
  ].map(([label, key, color]) => ({
    label,
    cls: "don-" + key,
    c: "var(--" + color + ")",
    v: orgs.filter((o) => orgStatus(o) === label).length,
  }));
  renderAttention(orgs);
  one("#reload span").textContent =
    "更新于 " +
    new Date().toLocaleTimeString("zh-CN", {
      hour: "2-digit",
      minute: "2-digit",
    });
  const cards = [
    ["在线组织", categories[0].v + " / " + orgs.length],
    ["出口在线", Object.keys(state.online).length],
    ["有效浏览器授权", orgs.reduce((n, o) => n + o.grants, 0)],
    ["活跃公网会话", metrics.sessions],
    [
      "24 小时连接事件",
      metrics.connects + metrics.disconnects + metrics.registrations,
    ],
  ];
  one("#statGrid").replaceChildren(
    ...cards.map(([label, count]) => {
      const card = element("div", null, "stat-card od-stack");
      card.append(element("span", count, "n"), element("span", label, "l"));
      return card;
    }),
  );
  lineChart(
    one("#chartTrend"),
    days.map((d) => d.connects),
    days.map((d) => d.disconnects),
    days.map((d) => d.day.slice(5)),
    "连接趋势",
  );
  donutChart(
    one("#chartStatus"),
    categories.filter((x, i) => i < 4 || x.v),
    "组织状态",
  );
  const tiers = Object.values(state.protocols);
  hbars(
    one("#chartTiers"),
    [
      ["QUIC", "quic"],
      ["TCP + TLS", "tcp"],
      ["WSS", "wss"],
    ].map(([label, key]) => ({
      label,
      v: tiers.filter((p) => p === key).length,
      c: "var(--blue)",
    })),
    "在线出口档位",
  );
  hbars(
    one("#chartEvents"),
    [
      ["上线", metrics.connects, "emerald"],
      ["断开", metrics.disconnects, "muted"],
      ["注册", metrics.registrations, "blue"],
    ].map(([label, v, c]) => ({ label, v, c: "var(--" + c + ")" })),
    "近 24 小时接入事件",
  );
  for (const [selector, key] of [
    ["#chartSessions", "sessions"],
    ["#chartActiveUsers", "grants"],
  ]) {
    hbars(
      one(selector),
      orgs
        .map((o) => ({ label: o.name, v: o[key], c: "var(--blue)" }))
        .sort((a, b) => b.v - a.v),
      "按组织统计",
    );
  }
}
let refreshVersion = 0;
async function loadState(reopenSessions = false) {
  const version = ++refreshVersion;
  const query = "?" + new URLSearchParams({ org: orgCode || "", days: range });
  const [snapshot, stats] = await Promise.all([
    api("/api/admin/state" + query),
    api("/api/admin/metrics" + query),
  ]);
  if (version !== refreshVersion) return;
  state = snapshot;
  one("#issue").disabled = !state.organizations.some((o) => o.enabled);
  metrics = stats;
  const field = one("#log-org");
  const previous = field.value;
  field.replaceChildren(
    new Option("全部组织", ""),
    ...state.organizations.map(
      (org) => new Option(org.name + " · " + org.code, org.code),
    ),
  );
  field.value = orgCode || previous;
  const userOrg = one("#user-org");
  const selected = userOrg.value;
  userOrg.replaceChildren(
    ...state.organizations.map((o) => new Option(o.name, o.code)),
  );
  if (state.organizations.some((o) => o.code === selected))
    userOrg.value = selected;
  renderMetrics();
  if (!orgCode) {
    renderOrganizations();
    return;
  }
  const org = state.organizations[0];
  document.title = org.name + " · Aithru Cloud";
  one("#board-title").replaceChildren(org.name, badge(orgStatus(org)));
  const filter = one("#log-binding");
  const binding = filter.value;
  filter.replaceChildren(
    new Option("全部入口", ""),
    ...org.bindings.map(
      (b) =>
        new Option(
          b.gateway +
            " · " +
            bindingStatus(b) +
            " · " +
            new Date(b.created_at).toLocaleString(),
          b.id,
        ),
    ),
  );
  if (org.bindings.some((b) => b.id === binding)) filter.value = binding;
  await orgDetail(org, reopenSessions);
}
one("#org-search").oninput = renderOrganizations;
one("#org-status").onchange = renderOrganizations;
const eventNames = {
  "organization.create": "创建组织",
  rename: "修改组织名称",
  disable: "停用组织",
  enable: "启用组织",
  "grant.activate": "签发首次注册码",
  "grant.rotate": "签发轮换码",
  "enroll.activate": "出口已注册",
  "enroll.rotate": "出口已兑换轮换码",
  "gateway.online": "出口上线",
  "gateway.disconnected": "出口断开",
  "credential.rotated": "旧凭证已轮换",
  "revoke-grant": "撤销注册码",
  "revoke-credential": "吊销凭证",
  "revoke-session": "撤销公网会话",
};
let eventsVersion = 0;
let cursor = "";
async function loadEvents(append = false) {
  const version = ++eventsVersion;
  const records = one("#events");
  const more = one("#more-events");
  if (!append) {
    cursor = "";
    records.replaceChildren();
    more.hidden = true;
  }
  const params = new URLSearchParams({
    org: orgCode || one("#log-org").value,
    binding: one("#log-binding").value,
    before: cursor,
  });
  const page = await api("/api/admin/events?" + params);
  if (version !== eventsVersion) return;
  for (const e of page.events) {
    const row = element("div", null, "rec-row event-columns");
    row.append(
      element("time", new Date(e.occurred_at).toLocaleString(), "rec-t"),
      element("span", e.org || "—", "rec-org"),
      element("span", eventNames[e.action] || e.action, "rec-type"),
      element("span", e.actor || "—", "rec-exit"),
    );
    if (e.target)
      row.append(element("small", "对象 · " + e.target, "event-target"));
    records.append(row);
    cursor = e.id;
  }
  if (!records.children.length)
    records.append(element("p", "暂无接入记录。", "empty"));
  more.hidden = !page.more;
}
one("#log-binding").onchange = () => run(() => loadEvents());
one("#log-org").onchange = () => run(() => loadEvents());
one("#log-refresh").onclick = () =>
  run(() => loadEvents(), one("#log-refresh"));
one("#more-events").onclick = () =>
  run(() => loadEvents(true), one("#more-events"));
let range = 7;
let userView = "sessions",
  userVersion = 0;
async function renderUsers() {
  const version = ++userVersion;
  const root = one("#user-content"),
    org = one("#user-org").value;
  root.replaceChildren();
  const stats = one("#user-stats");
  stats.hidden = userView !== "sessions";
  stats.replaceChildren();
  one("#user-filter").hidden = userView === "lan";
  if (userView === "lan") {
    root.append(
      element(
        "p",
        "内网设备活动由组织内的 Gateway 管理。Space Cloud 尚未接收设备访问记录。",
        "empty",
      ),
    );
    return;
  }
  if (!org) {
    root.append(element("p", "尚无公网组织。", "empty"));
    return;
  }
  const sessions = userView === "sessions";
  const result = await api(
    "/api/admin/" +
      (sessions ? "sessions" : "events") +
      "?" +
      new URLSearchParams({ org }),
  );
  if (version !== userVersion) return;
  const rows = sessions ? result : result.events;
  if (sessions) {
    for (const [n, label] of [
      [new Set(rows.map((r) => r.grant_id)).size, "关联授权"],
      [rows.length, "有效公网会话"],
    ]) {
      const card = element("div", null, "stat-card od-stack");
      card.append(element("span", n, "n"), element("span", label, "l"));
      stats.append(card);
    }
  }
  for (const item of rows) {
    const row = element("div", null, "record");
    row.append(
      element("b", sessions ? item.id : eventNames[item.action] || item.action),
      element(
        "span",
        sessions
          ? "公网 · 到期 " + new Date(item.expires_at).toLocaleString()
          : item.actor + " · " + new Date(item.occurred_at).toLocaleString(),
      ),
    );
    root.append(row);
  }
  if (!rows.length)
    root.append(
      element(
        "p",
        sessions ? "当前没有有效公网会话" : "暂无组织活动记录",
        "empty",
      ),
    );
}
function showPanel(name) {
  all(".admin-content > .panel").forEach(
    (p) => (p.hidden = p.id !== "panel-" + name),
  );
  all("[data-panel]").forEach((b) => {
    b.classList.toggle("active", b.dataset.panel === name);
    if (b.dataset.panel === name) b.setAttribute("aria-current", "page");
    else b.removeAttribute("aria-current");
  });
  if (!orgCode) {
    const active = one(".admin-top nav .active");
    document.title = active.textContent + " · Aithru Cloud";
    history.replaceState(
      null,
      "",
      name === "overview" ? "/admin/" : "/admin/#" + name,
    );
  }
  window.scrollTo({ top: 0, behavior: "instant" });
  if (name === "records") run(loadEvents);
  if (name === "users") run(renderUsers);
}
all("[data-panel]").forEach(
  (b) =>
    (b.onclick = () => {
      if (orgCode && ["overview", "orgs"].includes(b.dataset.panel))
        location.assign("/admin/#" + b.dataset.panel);
      else showPanel(b.dataset.panel);
    }),
);
one("#adminHome").onclick = () => location.assign("/admin/");
all("[data-users]").forEach(
  (b) =>
    (b.onclick = () => {
      userView = b.dataset.users;
      all("[data-users]").forEach((x) => x.classList.toggle("active", x === b));
      run(renderUsers);
    }),
);
one("#user-refresh").onclick = () => run(renderUsers);
one("#user-org").onchange = () => run(renderUsers);
one("#rangeTabs").onchange = (e) => {
  range = Number(e.target.value);
  run(loadState, e.target);
};
one("#reload").onclick = () => run(loadState, one("#reload"));
one("#refresh").onclick = () => run(loadState, one("#refresh"));
if (orgCode) {
  one("#back-orgs").hidden = false;
  for (const panel of ["users", "records"]) {
    const back = element("a", "← 返回组织详情", "btn btn-ghost btn-sm");
    back.href = orgPath(orgCode);
    one("#panel-" + panel).prepend(back);
  }
  for (const id of [
    "create",
    "issue",
    "org-filters",
    "organization-list",
    "org-columns",
  ])
    one("#" + id).hidden = true;
  one("#log-org").parentElement.hidden = true;
  one("#binding-filter").hidden = false;
}
const initialPanel = orgCode ? "orgs" : location.hash.slice(1);
run(async () => {
  await loadState();
  showPanel(
    ["orgs", "users", "records"].includes(initialPanel)
      ? initialPanel
      : "overview",
  );
});

const requests = one("#requests");
const leads = one("#leads");
const earlier = one("#earlier");
async function loadRequests(before = "") {
  earlier.disabled = true;
  const rows = await api("/api/admin/demos?before=" + before);
  if (!before) leads.replaceChildren();
  if (!rows.length && !before)
    leads.append(element("p", "暂无演示预约。", "empty"));
  for (const request of rows.slice(0, 50)) {
    const item = element("article");
    item.append(
      element("time", recent(request.created_at)),
      element("b", request.name),
      element("span", request.email),
      element("p", request.topic),
    );
    leads.append(item);
  }
  earlier.hidden = rows.length <= 50;
  earlier.disabled = false;
  earlier.onclick = () => run(() => loadRequests(rows[49].id), earlier);
}
one("#inbox").onclick = () =>
  run(async () => {
    one(".popup").open = false;
    await loadRequests();
    requests.showModal();
  }, one("#inbox"));
requests.onclose = () => leads.replaceChildren();
document.addEventListener("click", (e) => {
  if (!e.target.closest(".popup")) one(".popup").open = false;
});
