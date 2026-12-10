import "./theme.js";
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
    const error = new Error((await res.text()).trim() || "请求失败");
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
  if (!org) return;
  const meta = element("div", null, "detail-meta");
  for (const [label, value] of [
    ["组织 ID", org.id],
    ["登录标识", org.code],
    ["状态", orgStatus(org)],
    ["公网会话", metrics.sessions],
  ]) {
    const item = element("span", label);
    item.append(element("b", value));
    meta.append(item);
  }
  panel.append(meta);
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
          "成员 " +
            session.local_user_id +
            " · 到期 " +
            new Date(session.expires_at).toLocaleString(),
        ),
        element("small", "会话 " + session.id),
        button("撤销此会话", async () => {
          if (
            !confirm(
              "撤销 " +
                org.code +
                " 中成员 " +
                session.local_user_id +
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
  const label = org.enabled ? "停用组织并断开连接" : "启用组织";
  tools.append(
    button(label, () =>
      change(org, org.enabled ? "disable" : "enable", "", label),
    ),
  );
  panel.append(element("h3", "接入出口", "dt-sub"));
  if (!org.bindings.length)
    panel.append(element("p", "该组织尚无接入入口。", "empty"));
  for (const b of org.bindings) {
    const section = element("section", null, "detail");
    panel.append(section);
    const status = bindingStatus(b);
    section.append(
      element("b", b.gateway + " · " + status),
      element("p", "本地组织 " + b.local_org),
    );
    const counts = metrics.bindings[b.id];
    section.append(
      element(
        "p",
        "近 24 小时 · 上线 " +
          (counts?.connects || 0) +
          " 次 / 断开 " +
          (counts?.disconnects || 0) +
          " 次",
      ),
    );
    for (const [label, date] of [
      ["创建", b.created_at],
      ["启用", b.activated_at],
      ["退役", b.retired_at],
    ]) {
      if (date)
        section.append(
          element("p", label + " · " + new Date(date).toLocaleString()),
        );
    }
    section.append(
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
    if (b.last_online)
      section.append(
        element("p", "最近接入 " + new Date(b.last_online).toLocaleString()),
      );
    if (org.enabled && b.state === "active")
      section.append(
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
  const cards = [
    ["在线组织", categories[0].v + " / " + orgs.length],
    ["有效会话用户", orgs.reduce((n, o) => n + o.users, 0)],
    ["活跃公网会话", metrics.sessions],
    [
      "24 小时连接事件",
      metrics.connects + metrics.disconnects + metrics.registrations,
    ],
    ["出口在线", Object.keys(state.online).length],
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
    ["#chartActiveUsers", "users"],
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
  document.title = org.name + " · Aithru Space";
  one("#board-title").textContent = org.name;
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
      [new Set(rows.map((r) => r.local_user_id)).size, "公网用户"],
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
      element(
        "b",
        sessions ? item.local_user_id : eventNames[item.action] || item.action,
      ),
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
    b.setAttribute("aria-selected", String(b.dataset.panel === name));
  });
  if (name === "records") run(loadEvents);
  if (name === "users") run(renderUsers);
}
all("[data-panel]").forEach(
  (b) =>
    (b.onclick = () => {
      if (orgCode && b.dataset.panel !== "records")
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
all("[data-range]").forEach(
  (b) =>
    (b.onclick = () => {
      range = Number(b.dataset.range);
      all("[data-range]").forEach((x) => {
        x.classList.toggle("active", x === b);
        x.setAttribute("aria-selected", String(x === b));
      });
      run(loadState);
    }),
);
one("#refresh").onclick = () => run(loadState, one("#refresh"));
if (orgCode) {
  one("#back-orgs").hidden = false;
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
