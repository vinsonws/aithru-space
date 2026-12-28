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
  const rotating = purpose === "rotate";
  const pending = org.bindings.find((b) => b.state === "pending");
  form.elements.Org.value = org.code;
  form.elements.ReplacesID.value = binding?.id || "";
  form.elements.Purpose.value = purpose;
  one("#grant-org").textContent = org.name + " · " + org.code;
  one("#grant-title").textContent = rotating
    ? "轮换 Gateway 凭证"
    : binding ? "重新注册 Gateway" : "生成 Gateway 注册码";
  const hint = rotating
    ? "请在原设备上使用轮换码，保留身份目录。轮换不会更改组织绑定。"
    : binding
      ? "新设备注册成功后，旧设备将断开，原邀请、浏览器授权和公网会话失效。成员需要重新添加组织并登录。"
      : "Gateway 会自动识别内网组织。标识不一致时，请在内网 Platform 的“公网访问”页面确认接入。";
  const prior = rotating ? binding : pending;
  one("#grant-hint").textContent = hint +
    (prior?.grants.length ? " 生成新码会立即作废上一次未使用的码。" : "");
  one("#issue-code").textContent = rotating ? "生成轮换码" : "确认生成注册码";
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
one("#copy-code").onclick = async (event) => {
  const control = event.currentTarget;
  try {
    await navigator.clipboard.writeText(one("#admin-code").textContent);
    control.textContent = "已复制";
  } catch {
    one("#grant-error").textContent = "请手动选中并复制注册码。";
  }
};
dialog.oncancel = (event) => {
  if (one("#cancel").disabled) event.preventDefault();
};
submit("#grant-form", async (body) => {
  one("#cancel").disabled = true;
  try {
    const result = await api("/api/admin/grants", body);
    one("#grant-form").hidden = true;
    one("#grant-result").hidden = false;
    one("#issued-title").textContent = body.Purpose === "rotate" ? "已生成轮换码" : "已生成 Gateway 注册码";
    one("#issued-org").textContent = one("#grant-org").textContent;
    one("#cloud-origin").textContent = location.origin;
    one("#copy-code").textContent = "复制注册码";
    one("#admin-code").textContent = result.code;
    await loadState();
  } catch (e) {
    one("#grant-error").textContent = e.message;
  } finally {
    one("#cancel").disabled = false;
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
    ["组织标识", org.code],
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
  if (org.enabled) {
    const active = org.bindings.find((b) => b.state === "active");
    const create = button(
      active ? "重新注册 Gateway" : "生成 Gateway 注册码",
      () => showGrant(org, active, "activate"),
    );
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
    button("Gateway 状态", () =>
      panel
        .querySelector(".detail, .empty")
        ?.scrollIntoView({ block: "center" }),
    ),
    button("用户活动", () => showPanel("users")),
    button("接入记录", () => showPanel("records")),
  );
  panel.append(tabs);
  if (!org.bindings.length)
    panel.append(element("p", "尚未注册 Gateway。请生成注册码，在内网 Gateway 上完成接入。", "empty"));
  for (const b of org.bindings) {
    const section = element("section", null, "detail");
    panel.append(section);
    const status = bindingStatus(b);
    const header = element("header", null, "binding-head");
    const title = b.state === "active" ? "当前 Gateway" :
      b.state === "pending" ? "待激活的注册" : "历史注册";
    header.append(element("h3", title), badge(status));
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
    info.append(element("summary", "绑定时间记录"));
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
      button("查看接入记录", () => {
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
      section.append(element("p", "最近连接已中断，请查看 Gateway 本地诊断。"));
    if (b.last_rejected)
      section.append(element("p", "最近一次兑换被拒 · " + recent(b.last_rejected) +
        "。请核对注册码用途和 Gateway 身份目录。"));
    if (org.enabled && b.state === "active" && !b.credentials.length)
      section.append(element("p", "没有有效的设备凭证，请重新注册 Gateway。"));
    if (org.enabled && b.state === "active" && b.credentials.length)
      header.append(
        button("轮换凭证", () => showGrant(org, b, "rotate")),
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
  return binding ? bindingStatus(binding) : "未注册";
}
function renderOrganizations() {
  if (!state) return;
  const list = one("#organization-list");
  const query = one("#org-search").value.trim().toLowerCase();
  const status = one("#org-status").value;
  const matches = state.organizations.filter(
    (org) =>
      (!status || orgStatus(org) === status) &&
      [org.name, org.code, org.id].some(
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
      element("span", status, "org-cell"),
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
      element("span", org.code),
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
    ["未注册", "mu", "muted"],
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
    ["Gateway 在线", Object.keys(state.online).length],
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
    "在线 Gateway 档位",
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
    new Option("全部注册记录", ""),
    ...org.bindings.map(
      (b) =>
        new Option(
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
  "grant.activate": "签发 Gateway 注册码",
  "grant.rotate": "签发轮换码",
  "enroll.activate": "Gateway 已注册",
  "enroll.rotate": "凭证已轮换",
  "gateway.online": "Gateway 上线",
  "gateway.disconnected": "Gateway 断开",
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

/* ---- 设计升级层：页签墨色指示条 / 指标数字滚动 / 面板错峰进场（配合 upgrade.css，可整体删除回退） ---- */
(function () {
  const REDUCE = matchMedia("(prefers-reduced-motion: reduce)").matches;
  const nav = one(".admin-top nav");
  if (nav) {
    const ink = document.createElement("span");
    ink.id = "nav-ink";
    ink.setAttribute("aria-hidden", "true");
    nav.append(ink);
    const positionInk = () => {
      const active = nav.querySelector(".active");
      if (!active) return;
      ink.style.opacity = "1";
      ink.style.left = active.offsetLeft + "px";
      ink.style.width = active.offsetWidth + "px";
    };
    addEventListener(
      "resize",
      () => requestAnimationFrame(positionInk),
      { passive: true },
    );
    const baseShowPanel = showPanel;
    showPanel = function (name) {
      baseShowPanel(name);
      requestAnimationFrame(() => {
        positionInk();
        const panel = one("#panel-" + name);
        if (!panel || REDUCE) return;
        panel.classList.remove("rows-enter");
        void panel.offsetWidth;
        panel.classList.add("rows-enter");
        setTimeout(() => panel.classList.remove("rows-enter"), 900);
      });
    };
  }
  function countUp(node) {
    const final = node.textContent;
    const match = final.match(/^([\d,.]+)([\s\S]*)$/);
    if (!match) return;
    const target = parseFloat(match[1].replace(/,/g, ""));
    if (!isFinite(target) || target <= 0) return;
    const decimals = match[1].includes(".") ? 1 : 0;
    const start = performance.now(),
      duration = 650;
    const step = (now) => {
      const p = Math.min(1, (now - start) / duration);
      const eased = 1 - Math.pow(1 - p, 3);
      const value = target * eased;
      node.textContent =
        (decimals ? value.toFixed(decimals) : Math.round(value)) + match[2];
      if (p < 1) requestAnimationFrame(step);
      else node.textContent = final;
    };
    requestAnimationFrame(step);
  }
  if (!REDUCE) {
    for (const selector of ["#statGrid", "#user-stats"]) {
      const box = one(selector);
      if (!box) continue;
      new MutationObserver(() => {
        box.querySelectorAll(".n").forEach(countUp);
      }).observe(box, { childList: true });
    }
  }
})();
