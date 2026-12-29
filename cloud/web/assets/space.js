import "./theme.js";
import { createFilter, closeFilter } from "./filters.js";
import { errorText } from "./error.js";
import { lineChart, donutChart, hbars, trendMini } from "./charts.js";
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
    statusFilter.set("");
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
    selectOrgTab(one('[aria-controls="org-gateway"]'));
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
function addTableRow(table, values) {
  const row = table.tBodies[0].insertRow();
  values.forEach((value, i) => {
    const td = row.insertCell();
    td.dataset.label = table.tHead.rows[0].cells[i].textContent;
    td.append(value);
  });
  return row;
}
function detailTable(labels, rows, className) {
  const table = element("table", null, "detail-table " + className);
  const header = table.createTHead().insertRow();
  for (const label of labels) header.append(element("th", label));
  table.createTBody();
  for (const values of rows) addTableRow(table, values);
  return table;
}
function detailHeader(title, action) {
  const header = element("header", null, "binding-head");
  header.append(element("h3", title));
  if (action) header.append(action);
  return header;
}
function detailLink(label, action) {
  const link = button(label, action);
  link.className = "link";
  link.append(icon("next"));
  return link;
}
function protocolName(code) {
  return code === "tcp" ? "TCP + TLS" : code?.toUpperCase() || "";
}
function timestamp(value) {
  if (!value) return "—";
  return new Date(value).toLocaleString("zh-CN", {
    year: "numeric", month: "2-digit", day: "2-digit",
    hour: "2-digit", minute: "2-digit", second: "2-digit",
  });
}
function showRecords(binding = "") {
  bindingFilter.set(binding);
  hoursFilter.set("");
  selectOption("[data-category]", one('[data-category=""]'));
  showPanel("records");
}

function renderOrgSummary(org, binding) {
  one("#detail-code").textContent = org.code;
  one("#detail-id").textContent = org.id;
  setStatus(one("#org-enabled"), org.enabled ? "已启用" : "已停用");
  setStatus(one("#gateway-status"), binding ? bindingStatus(binding) : "未注册");
  one("#gateway-protocol").textContent = protocolName(state.protocols[binding?.id]);
  one("#last-access").textContent = binding?.last_online
    ? "最近接入 " + recent(binding.last_online)
    : "尚无接入记录";
  one("#detail-sessions").textContent = metrics.sessions;
  one("#detail-grants").textContent = org.grants;
  one("#detail-connects").textContent = metrics.connects;
  one("#detail-disconnects").textContent = metrics.disconnects;
  const days = metrics.days.slice(-7);
  lineChart(
    one("#org-trend"),
    days.map((d) => d.connects),
    days.map((d) => d.disconnects),
    days.map((d) => d.day.slice(5).replace("-", "/")),
    "组织近 7 天连接",
  );
  const list = one("#recent-events");
  list.replaceChildren();
  for (const event of state.events.slice(0, 4)) {
    const row = element("div", null, "recent-event");
    row.dataset.action = event.action;
    const time = element("time", recent(event.occurred_at));
    time.dateTime = event.occurred_at;
    time.title = timestamp(event.occurred_at);
    row.title = event.target || event.actor || "";
    row.append(eventLabel(event.action), time);
    list.append(row);
  }
  if (!list.childElementCount) list.append(element("p", "暂无接入记录。", "empty"));
}

function renderBinding(org, b) {
  const section = element("section", null, "detail");
  const active = b.state === "active";
  const retired = b.state === "retired";
  const title = active ? "当前绑定" : retired ? "历史注册" : "待激活的注册";
  const header = detailHeader(title, detailLink("查看接入记录", () => showRecords(b.id)));
  if (retired || (b.state === "pending" && b !== currentBinding(org)))
    header.firstChild.append(badge(bindingStatus(b)));
  section.append(header);
  const counts = metrics.bindings[b.id];
  const history = element("details", null, "binding-info");
  history.append(element("summary", "绑定时间记录"));
  const dates = element("div");
  for (const [label, value] of [
    ["创建", b.created_at], ["启用", b.activated_at], ["退役", b.retired_at],
    ["最近接入", b.last_online],
  ]) {
    if (value) dates.append(element("span", label + "　" + timestamp(value)));
  }
  dates.append(
    element("span", "近 24 小时上线　" + (counts?.connects || 0) + " 次"),
    element("span", "近 24 小时断开　" + (counts?.disconnects || 0) + " 次"),
  );
  history.append(dates);
  if (retired) {
    history.open = true;
    section.append(history);
    return section;
  }
  function warn(text) {
    section.append(element("p", text, "binding-warning"));
  }
  if (active && org.enabled && !b.credentials.length)
    warn("没有有效的设备凭证，请重新注册 Gateway。");
  else if (active && org.enabled && !state.online[b.id] &&
    b.last_connection_event === "gateway.disconnected")
    warn("最近连接已中断，请查看 Gateway 本地诊断。");
  if (b.last_rejected)
    warn("最近一次兑换被拒 · " + recent(b.last_rejected) + "。请核对注册码用途和 Gateway 身份目录。");
  if (b.state === "pending" && !b.grants.length && org.enabled)
    warn("请重新生成注册码，在内网 Gateway 上完成接入。");

  if (b.credentials.length) {
    const rows = b.credentials.map((id, index) => {
      const name = element("span", null, "device-id");
      name.append(icon("key"), element("span", id));
      const actions = element("div", null, "row-actions");
      // Rotation applies to the whole binding, even during credential overlap.
      if (!index && org.enabled && active)
        actions.append(button("轮换凭证", () => showGrant(org, b, "rotate")));
      actions.append(button("吊销凭证", () =>
        change(org, "revoke-credential", id, "吊销凭证并断开使用它的连接"),
      ));
      return [name, timestamp(b.activated_at), badge(state.online[b.id] === id ? "使用中" : "有效"), actions];
    });
    section.append(detailTable(["设备凭证", "绑定时间", "状态", "操作"], rows, "credentials"));
  }
  for (const id of b.grants) {
    const row = element("div", null, "record grant-row");
    row.append(
      element("span", (active ? "待兑换轮换码" : "待兑换授权") + "　" + id),
      button("撤销注册码", () => change(org, "revoke-grant", id, "撤销注册码")),
    );
    section.append(row);
  }
  section.append(history);
  return section;
}

function renderGateway(org, binding) {
  const panel = one("#org-gateway");
  panel.replaceChildren();
  if (!binding) {
    const hint = org.enabled
      ? "请生成注册码，在内网 Gateway 上完成接入。"
      : "请先在组织设置中启用组织。";
    panel.append(element("p", "尚未注册 Gateway。" + hint, "empty"));
  }
  const archive = element("details", null, "archive");
  for (const b of org.bindings) {
    const target = b.state === "retired" ? archive : panel;
    target.append(renderBinding(org, b));
  }
  if (archive.childElementCount) {
    archive.prepend(element("summary", "历史注册（" + archive.childElementCount + "）"));
    panel.append(archive);
  }
}

function bytes(value) {
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let n = value, index = 0;
  while (n >= 1024 && index < units.length - 1) {
    n /= 1024;
    index++;
  }
  const size = element("span", n.toLocaleString("zh-CN", { maximumFractionDigits: 2 }) + " " + units[index]);
  size.title = value + " B";
  return size;
}
function renderTraffic() {
  const panel = one("#org-traffic");
  panel.replaceChildren(detailHeader("Cloud 本次运行流量"));
  const rows = Object.entries(state.traffic || {}).map(([code, t]) => [
    protocolName(code), t.requests, t.active, bytes(t.uploadBytes),
    bytes(t.downloadBytes), t.rangeRequests, t.interrupted,
  ]);
  panel.append(rows.length
    ? detailTable(["隧道", "请求", "传输中", "上行", "下行", "范围请求", "中断"], rows, "traffic")
    : element("p", "本次运行暂无流量记录。", "empty"));
}

function renderSettings(org) {
  const panel = one("#org-settings");
  panel.replaceChildren(detailHeader("组织设置"));
  const name = element("div", null, "record");
  name.append(element("b", org.name), button("修改组织名称", () => editOrganization(org)));
  const label = org.enabled ? "停用组织并断开连接" : "启用组织";
  const row = element("div", null, "record");
  const action = button(label, () => change(org, org.enabled ? "disable" : "enable", "", label));
  if (org.enabled) action.className = "danger";
  row.append(element("p", org.enabled
    ? "停用会断开公网连接，撤销公网会话、未完成的登录和未使用的授权。"
    : "组织已停用。启用后，设备需要重新认证，成员需要重新登录。"), action);
  panel.append(name, row);
}

let sessionsVersion = 0;
async function renderSessions() {
  const version = ++sessionsVersion;
  const panel = one("#org-sessions");
  panel.replaceChildren(element("p", "正在加载公网会话…", "empty"));
  let rows;
  try {
    rows = await api("/api/admin/sessions?" + new URLSearchParams({ org: orgCode }));
  } catch (error) {
    if (version === sessionsVersion) panel.replaceChildren(element("p", error.message, "empty"));
    return;
  }
  if (version !== sessionsVersion) return;
  panel.replaceChildren(detailHeader(
    "有效公网会话（" + rows.length + "）",
    detailLink("查看用户活动", () => showPanel("users")),
  ));
  if (!rows.length) {
    panel.append(element("p", "当前没有有效公网会话。", "empty"));
    return;
  }
  const data = rows.map((session) => {
    const actions = element("div", null, "row-actions");
    actions.append(
      button("撤销此会话", async () => {
        if (!confirm("撤销 " + orgCode + " 中授权 " + session.grant_id + " 的这次公网登录？")) return;
        await api("/api/admin/change", { Org: orgCode, Action: "revoke-session", ID: session.id });
        await loadState();
      }),
      button("撤销授权并退出", async () => {
        const count = rows.filter((r) => r.grant_id === session.grant_id).length;
        if (!confirm(orgCode + " · " + session.grant_id + " · " +
          timestamp(session.added_at) + " 添加。撤销授权并退出 " + count + " 次公网登录？")) return;
        await api("/api/admin/change", { Org: orgCode, Action: "revoke-authorization", ID: session.grant_id });
        await loadState();
      }),
    );
    return [session.id, session.grant_id, timestamp(session.added_at), timestamp(session.expires_at), actions];
  });
  panel.append(detailTable(["会话编号", "浏览器授权", "授权添加时间", "到期时间", "操作"], data, "session-table"));
}

const orgTabs = all(".org-tabs button");
function selectOrgTab(tab) {
  selectOption(".org-tabs button", tab);
  for (const control of orgTabs)
    document.getElementById(control.getAttribute("aria-controls")).hidden = control !== tab;
  if (!one("#org-sessions").hidden) return run(renderSessions);
}
for (const tab of orgTabs) tab.onclick = () => selectOrgTab(tab);
async function openOrgSessions() {
  const tab = one('[aria-controls="org-sessions"]');
  await selectOrgTab(tab);
  if (one("#org-sessions").hidden || one("#panel-orgs").hidden) return;
  tab.focus({ preventScroll: true });
  one(".org-tabs").scrollIntoView({ block: "start" });
}
one("#view-sessions").onclick = openOrgSessions;
one("#manage-sessions").onclick = (event) => {
  if (!orgCode || event.ctrlKey || event.metaKey || event.shiftKey) return;
  event.preventDefault();
  showPanel("orgs");
  openOrgSessions();
};
one("#org-events").onclick = () => showRecords();

async function orgDetail(org) {
  one("#binding-detail").hidden = false;
  one("#edit-org").hidden = false;
  one("#edit-org").onclick = () => editOrganization(org);
  one("#copy-org").onclick = () => run(async () => {
    await navigator.clipboard.writeText(org.id);
    notify("组织 ID 已复制");
  });
  const binding = currentBinding(org);
  one("#new-binding")?.remove();
  if (org.enabled) {
    const active = binding?.state === "active" ? binding : null;
    const create = button(
      active ? "重新注册 Gateway" : "生成 Gateway 注册码",
      () => showGrant(org, active, "activate"),
    );
    create.id = "new-binding";
    create.className = "btn";
    one("#panel-orgs .panel-tools").append(create);
  }
  renderOrgSummary(org, binding);
  renderGateway(org, binding);
  renderTraffic();
  renderSettings(org);
  if (!one("#org-sessions").hidden) await renderSessions();
}
function bindingStatus(binding) {
  if (binding.state === "retired") return "已退役";
  if (binding.state === "active")
    return state.online[binding.id] ? "在线" : "离线";
  return binding.grants.length ? "待注册" : "注册码失效";
}
function currentBinding(org) {
  return org.bindings.find((b) => b.state === "active") ||
    org.bindings.find((b) => b.state === "pending");
}
function orgStatus(org) {
  if (!org.enabled) return "已停用";
  const binding = currentBinding(org);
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
    const status = orgStatus(org);
    row.setAttribute(
      "aria-label",
      org.name + " · " + org.code + " · " + status,
    );
    const id = element("span", org.id.slice(0, 8), "org-cell");
    id.title = org.id;
    row.append(
      orgLabel(org),
      id,
      badge(status),
      element("span", org.sessions, "session-count"),
      icon("next"),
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
const statusIcons = {
  在线: "online", 已启用: "online", 使用中: "online", 有效: "online",
  离线: "offline", 已停用: "paused", 已退役: "paused",
  待注册: "clock", 注册码失效: "alert", 未注册: "unregistered",
  常规会话: "online", 临时会话: "clock",
};
function setStatus(label, status) {
  label.dataset.status = status;
  label.replaceChildren(icon(statusIcons[status]), status);
  return label;
}
function badge(status) {
  return setStatus(element("span", null, "status"), status);
}
function icon(name) {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("class", "icon");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("aria-hidden", "true");
  const use = document.createElementNS(svg.namespaceURI, "use");
  use.setAttribute("href", "#i-" + name);
  svg.append(use);
  return svg;
}

function orgLabel(org) {
  const label = element("span", null, "od-stack");
  label.append(
    element("span", org.name, "org-name"),
    element("span", org.code, "org-slug"),
  );
  label.title = org.name + " · " + org.code;
  return label;
}

function renderAttention(orgs) {
  const pending = one("#pending");
  pending.replaceChildren();
  for (const org of orgs) {
    const status = orgStatus(org);
    if (!org.enabled || status === "在线") continue;
    const binding = currentBinding(org);
    const row = element("a", null, "attention-row");
    row.href = orgPath(org.code);
    const last = element("time", recent(binding?.last_online));
    last.title = binding?.last_online ? "最近接入 " + last.textContent : "尚无接入记录";
    row.dataset.status = status;
    row.append(
      icon(statusIcons[status]),
      orgLabel(org),
      element("span", status, "status"),
      last,
      icon("next"),
    );
    pending.append(row);
  }
  if (!pending.childElementCount) {
    if (orgs.length) pending.append(element("p", "暂无需要关注的组织。", "empty"));
    else {
      const empty = element("div", "尚无公网组织。", "empty");
      empty.append(button("创建组织", () => editOrganization()));
      pending.append(empty);
    }
  }
}

function renderUsage() {
  const key = one('[data-sort][aria-pressed="true"]').dataset.sort;
  const orgs = [...state.organizations].sort((a, b) => b[key] - a[key]);
  const body = one("#org-usage");
  body.replaceChildren();
  if (!orgs.length) {
    const empty = body.insertRow().insertCell();
    empty.colSpan = 3;
    empty.className = "empty";
    empty.textContent = "暂无组织用量。";
  }
  for (const org of orgs) {
    const row = body.insertRow();
    const link = element("a", org.name);
    link.href = orgPath(org.code);
    link.title = org.name + " · " + org.code;
    row.insertCell().append(link);
    for (const field of ["sessions", "grants"]) {
      const cell = row.insertCell();
      const group = element("div", null, "usage-value");
      if (field === key) {
        const track = element("span", null, "hb-track");
        const fill = element("span", null, "hb-fill");
        fill.style.width = (org[field] / Math.max(1, orgs[0][key])) * 100 + "%";
        track.append(fill);
        group.append(track);
      }
      group.append(element("span", org[field]));
      cell.append(group);
    }
  }
  one(".usage-list").scrollTop = 0;
}

function renderMetrics() {
  const orgs = state.organizations;
  const days = metrics.days;
  const categories = [
    ["在线", "online"],
    ["离线", "offline"],
    ["待注册", "pending"],
    ["已停用", "disabled"],
    ["注册码失效", "expired"],
    ["未注册", "unregistered"],
  ].map(([label, color]) => ({
    label,
    c: "var(--" + color + ")",
    v: orgs.filter((o) => orgStatus(o) === label).length,
  }));
  const online = categories[0].v;
  const percent = orgs.length ? (online / orgs.length) * 100 : 0;
  one("#online-count").replaceChildren(online + " ", element("small", "/ " + orgs.length));
  one("#gateways").textContent = Object.keys(state.online).length;
  one("#online-share").textContent = orgs.length ? Math.round(percent) + "%" : "—";
  one(".online-ring").style.setProperty("--share", percent + "%");
  one("#online-arc").setAttribute("stroke-dasharray", percent + " 100");

  // The series covers calendar days in Shanghai. The caption is a rolling 24h count.
  const dates = days.map((d) => d.day.slice(5).replace("-", "/"));
  const connects = days.map((d) => d.connects);
  const disconnects = days.map((d) => d.disconnects);
  for (const [key, values] of [["connects", connects], ["disconnects", disconnects]]) {
    const tile = one("#" + key);
    const sum = values.reduce((a, b) => a + b, 0);
    tile.querySelector("p").replaceChildren(sum + " ", element("small", "次"));
    tile.querySelector("span").textContent = metrics[key] + " 次";
    const labels = element("div");
    labels.append(element("span", dates[0]), element("span", dates.at(-1)));
    tile.querySelector(".mini").replaceChildren(trendMini(values, key === "disconnects"), labels);
  }
  lineChart(one("#chartTrend"), connects, disconnects, dates, "近 " + days.length + " 天连接趋势");
  renderAttention(orgs);
  one("#sessions-total").textContent = metrics.sessions;
  one("#grants-total").textContent = orgs.reduce((n, o) => n + o.grants, 0);
  renderUsage();
  donutChart(one("#chartStatus"), categories.filter((c, i) => i < 4 || c.v), "组织状态");
  const tiers = Object.values(state.protocols);
  hbars(
    one("#chartTiers"),
    [["QUIC", "quic"], ["TCP + TLS", "tcp"], ["WSS", "wss"]].map(([label, key]) => ({
      label,
      v: tiers.filter((p) => p === key).length,
      c: "var(--online)",
    })),
    "在线 Gateway 档位",
  );
  const total = metrics.connects + metrics.disconnects + metrics.registrations;
  one("#event-total").textContent = "近 24 小时 " + total + " 次";
  hbars(
    one("#chartEvents"),
    [
      ["上线", metrics.connects, "online"],
      ["断开", metrics.disconnects, "disconnect"],
      ["注册", metrics.registrations, "pending"],
    ].map(([label, v, c]) => ({ label, v, c: "var(--" + c + ")" })),
    "近 24 小时接入事件",
  );
  one("#updated").textContent = "更新于 " +
    new Date().toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit" });
}
function statusChoice(label, value = label) {
  const symbol = icon(statusIcons[label]);
  symbol.dataset.status = label;
  return { value, label, symbol };
}
const statusFilter = createFilter(one("#org-status"), [
  { value: "", label: "全部状态", symbol: icon("filter") },
  ...["在线", "离线", "待注册", "注册码失效", "未注册", "已停用"].map(s => statusChoice(s)),
]);
const sessionFilter = createFilter(one("#session-kind"), [
  { value: "", label: "全部会话" },
  statusChoice("常规会话", "regular"),
  statusChoice("临时会话", "temporary"),
  { value: "expiring", label: "1 小时内到期", symbol: icon("clock") },
]);
const hoursFilter = createFilter(one("#log-hours"), [
  { value: "", label: "全部时间" },
  { value: "24", label: "近 24 小时" },
  { value: "168", label: "近 7 天" },
  { value: "720", label: "近 30 天" },
]);
const logFilter = createFilter(one("#log-org"), [], true);
const userFilter = createFilter(one("#user-org"), [], true);
const bindingFilter = createFilter(one("#log-binding"));

let refreshVersion = 0;
async function loadState(days = range) {
  const version = ++refreshVersion;
  const query = "?" + new URLSearchParams({ org: orgCode || "", days });
  const [snapshot, stats] = await Promise.all([
    api("/api/admin/state" + query),
    api("/api/admin/metrics" + query),
  ]);
  if (version !== refreshVersion) return;
  state = snapshot;
  metrics = stats;
  range = days;
  selectOption("[data-days]", one('[data-days="' + days + '"]'));
  const organizations = state.organizations.map(org => ({
    value: org.code, label: org.name || org.code, detail: org.name !== org.code ? org.code : "",
  }));
  logFilter.replace([{ value: "", label: "全部组织" }, ...organizations], orgCode || one("#log-org").value);
  userFilter.replace(organizations);
  one("#user-org").disabled = Boolean(orgCode) || !organizations.length;
  if (!orgCode) {
    renderMetrics();
    renderOrganizations();
    return;
  }
  const org = state.organizations[0];
  document.title = org.name + " · Aithru Cloud";
  const name = element("span", org.name, "org-name");
  name.title = org.name;
  one("#board-title").replaceChildren(name);
  bindingFilter.replace([
    { value: "", label: "全部注册记录" },
    ...org.bindings.map(binding => ({
      value: binding.id,
      label: bindingStatus(binding) + " · " + timestamp(binding.created_at),
    })),
  ]);
  await orgDetail(org);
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
  "revoke-authorization": "撤销浏览器授权",
};
function orgCaption(code) {
  if (!code) return "全部组织";
  const org = state.organizations.find((item) => item.code === code);
  return org && org.name !== org.code ? org.name + " · " + org.code : code;
}
function setScope(selector, text) {
  const caption = one(selector);
  caption.textContent = caption.title = text;
}
function activityTime(value) {
  const time = element("time", timestamp(value));
  time.dateTime = value;
  return time;
}
function eventLabel(action) {
  const label = element("span", eventNames[action] || action, "rec-type");
  const symbol = action === "gateway.online" ? "connect"
    : action === "gateway.disconnected" ? "disconnect"
    : /^(grant\.|enroll\.|credential\.|revoke-(credential|grant)$)/.test(action) ? "key"
    : "records";
  label.prepend(icon(symbol));
  label.dataset.symbol = symbol;
  return label;
}
// Organization activity and the full audit log share the same fields.
// A scoped activity list already identifies its organization in the header.
function appendEvents(root, events, includeOrg) {
  const orgs = new Map(state.organizations.map((org) => [org.code, org]));
  const labels = includeOrg ? ["时间", "组织"] : ["时间"];
  const table = root.querySelector("table") || detailTable(
    [...labels, "事件", "操作者", "操作对象"], [], includeOrg ? "log-table" : "history-table",
  );
  for (const event of events) {
    const fields = [activityTime(event.occurred_at)];
    if (includeOrg) {
      const org = orgs.get(event.org);
      const label = org ? orgLabel(org) : element("span", event.org || "—");
      label.classList.add("rec-org");
      fields.push(label);
    }
    fields.push(
      eventLabel(event.action),
      element("span", event.actor || "—", "identifier"),
      element("span", event.target || "—", "identifier"),
    );
    const row = addTableRow(table, fields);
    row.className = "rec-row";
    row.dataset.action = event.action;
  }
  if (!table.parentElement) root.replaceChildren(table);
}

let eventsVersion = 0;
let cursor = "";
const logCounters = ["total", "connects", "disconnects", "credentials", "management"];
async function loadEvents(append = false) {
  const version = ++eventsVersion;
  const records = one("#events");
  const more = one("#more-events");
  const org = orgCode || one("#log-org").value;
  const binding = one("#log-binding").value;
  if (!append) {
    cursor = "";
    more.hidden = true;
    records.replaceChildren();
    const filter = binding ? " · " + one("#log-binding").textContent : "";
    setScope("#log-scope", orgCaption(org) + filter);
    for (const key of logCounters) one("#log-" + key).textContent = "—";
    one(".admin-main").scrollTop = 0;
  }
  const params = new URLSearchParams({
    org, binding, before: cursor,
    category: one('[data-category][aria-pressed="true"]').dataset.category,
    hours: one("#log-hours").value,
  });
  let page;
  try {
    page = await api("/api/admin/events?" + params);
  } catch (error) {
    if (version === eventsVersion) {
      if (append) throw error;
      records.replaceChildren(element("p", error.message, "empty"));
    }
    return;
  }
  if (version !== eventsVersion) return;
  if (page.summary) {
    for (const key of logCounters) one("#log-" + key).textContent = page.summary[key];
  }
  if (page.events.length) {
    appendEvents(records, page.events, true);
    cursor = page.events.at(-1).id;
  } else if (!append) {
    records.append(element("p", "没有符合条件的接入记录。", "empty"));
  }
  more.hidden = !page.more;
}
for (const tab of all("[data-category]")) {
  tab.onclick = () => {
    selectOption("[data-category]", tab);
    run(loadEvents);
  };
}
one("#log-binding").onchange = one("#log-org").onchange =
  one("#log-hours").onchange = () => run(loadEvents);
one("#log-refresh").onclick = () => run(loadEvents, one("#log-refresh"));
one("#more-events").onclick = () => run(() => loadEvents(true), one("#more-events"));

let range = 7;
let userView = "sessions", userVersion = 0;
let userRows = null;
function renderSessionList() {
  if (!userRows || userView !== "sessions") return;
  const root = one("#user-content");
  const query = one("#session-search").value.trim().toLowerCase();
  const kind = one("#session-kind").value;
  const rows = userRows.filter((session) => (
    (!kind || (kind === "expiring" ? session.expiring : session.kind === kind)) &&
    [session.id, session.grant_id].some((id) => id.toLowerCase().includes(query))
  ));
  if (!rows.length) {
    const message = userRows.length ? "没有符合条件的公网会话。" : "当前没有有效公网会话。";
    root.replaceChildren(element("p", message, "empty"));
    return;
  }
  const data = rows.map((session) => {
    const name = element("span", null, "device-id");
    name.append(icon("screen"), element("span", session.id));
    const expiry = activityTime(session.expires_at);
    if (session.expiring) {
      expiry.className = "expiring";
      expiry.title = "1 小时内到期";
      expiry.prepend(icon("clock"));
    }
    return [
      name, element("span", session.grant_id, "identifier"), activityTime(session.added_at),
      expiry, badge(session.temporary ? "临时会话" : "常规会话"),
    ];
  });
  root.replaceChildren(detailTable(
    ["会话编号", "浏览器授权", "授权添加时间", "到期时间", "会话类型"], data, "activity-sessions",
  ));
}
one("#session-search").oninput = one("#session-kind").onchange = renderSessionList;
one("#activity-records").onclick = () => {
  logFilter.set(one("#user-org").value);
  showRecords();
};
async function renderUsers() {
  const version = ++userVersion;
  const root = one("#user-content");
  const org = one("#user-org").value;
  const manage = one("#manage-sessions");
  userRows = null;
  root.replaceChildren();
  manage.hidden = !org;
  manage.href = orgPath(org) + "#sessions";
  one("#session-filters").hidden = !org || userView !== "sessions";
  one("#activity-records").hidden = !org || userView !== "activity";
  setScope("#user-scope", org ? orgCaption(org) : "尚无公网组织");
  for (const number of all("#user-stats strong")) number.textContent = org ? "—" : "0";
  one(".admin-main").scrollTop = 0;
  if (!org) {
    root.append(element("p", "尚无公网组织。", "empty"));
    return;
  }
  const query = "?" + new URLSearchParams({ org });
  let sessions, activity;
  try {
    [sessions, activity] = await Promise.all([
      api("/api/admin/sessions" + query),
      userView === "activity" ? api("/api/admin/events" + query) : null,
    ]);
  } catch (error) {
    if (version === userVersion) root.append(element("p", error.message, "empty"));
    return;
  }
  if (version !== userVersion) return;
  const threshold = Date.now() + 3600000;
  userRows = sessions.map((s) => ({
    ...s, kind: s.temporary ? "temporary" : "regular", expiring: Date.parse(s.expires_at) <= threshold,
  }));
  one("#user-total").textContent = userRows.length;
  one("#user-grants").textContent = new Set(userRows.map((s) => s.grant_id)).size;
  one("#user-temporary").textContent = userRows.filter((s) => s.temporary).length;
  one("#user-expiring").textContent = userRows.filter((s) => s.expiring).length;
  if (userView === "lan") {
    const note = element("div", null, "lan-note");
    note.append(icon("screen"), element("h2", "内网用户"),
      element("p", "内网设备活动由组织内的 Gateway 管理。Space Cloud 尚未接收设备访问记录。"));
    root.append(note);
  } else if (activity) {
    if (activity.events.length) appendEvents(root, activity.events, false);
    else root.append(element("p", "暂无组织活动记录。", "empty"));
  } else renderSessionList();
}
const sidebar = one("#admin-nav");
const mobile = matchMedia("(max-width: 768px)");
const navToggle = one("#nav-toggle");
let collapsed = false;
try {
  collapsed = localStorage.getItem("aithru:cloud:collapsed") === "true";
} catch { /* Storage can be disabled. */ }

function updateNavigation() {
  const expanded = mobile.matches ? sidebar.open : !collapsed;
  one("#view-admin").classList.toggle("nav-compact", mobile.matches || collapsed);
  // Keep the desktop pane in the layout until the width transition finishes.
  sidebar.inert = !mobile.matches && collapsed;
  navToggle.setAttribute("aria-expanded", String(expanded));
  navToggle.title = expanded ? "收起导航" : "展开导航";
  navToggle.setAttribute("aria-label", navToggle.title);
}
function syncNavigation() {
  if (sidebar.open) sidebar.close();
  sidebar.open = !mobile.matches;
  updateNavigation();
}
function toggleNavigation() {
  if (mobile.matches) {
    if (sidebar.open) sidebar.close();
    else sidebar.showModal();
  } else {
    collapsed = !collapsed;
    try {
      localStorage.setItem("aithru:cloud:collapsed", String(collapsed));
    } catch { /* Keep the preference for this page. */ }
  }
  updateNavigation();
}
syncNavigation();
mobile.addEventListener("change", syncNavigation);
navToggle.onclick = toggleNavigation;
one("#adminHome").onclick = (event) => {
  if (navToggle.getAttribute("aria-expanded") === "false") {
    event.preventDefault();
    navToggle.click();
  }
};
one("#close-nav").onclick = () => sidebar.close();
sidebar.onclose = updateNavigation;
sidebar.onclick = (event) => {
  if (mobile.matches && event.clientX >= sidebar.getBoundingClientRect().right)
    sidebar.close();
};

function showPanel(name) {
  closeFilter();
  if (mobile.matches) sidebar.close();
  all(".admin-content > .panel").forEach(
    (p) => (p.hidden = p.id !== "panel-" + name),
  );
  all("[data-panel]").forEach((b) => {
    if (b.dataset.panel === name) b.setAttribute("aria-current", "page");
    else b.removeAttribute("aria-current");
  });
  if (!orgCode) {
    document.title = one('[data-panel][aria-current="page"]').textContent + " · Aithru Cloud";
    history.replaceState(null, "", name === "overview" ? "/admin/" : "/admin/#" + name);
  }
  one(".admin-main").scrollTop = 0;
  if (name === "records") run(loadEvents);
  if (name === "users") run(renderUsers);
  if (name === "demos") run(loadRequests);
}
all("[data-panel]").forEach((b) => {
  b.onclick = () => {
    const name = b.dataset.panel;
    if (orgCode && ["overview", "orgs", "demos"].includes(name))
      location.assign(name === "overview" ? "/admin/" : "/admin/#" + name);
    else if (orgCode && name === "records") showRecords();
    else showPanel(name);
  };
});
function selectOption(selector, selected) {
  all(selector).forEach((item) => item.setAttribute("aria-pressed", String(item === selected)));
}
for (const control of all("[data-series]")) {
  control.onclick = () => {
    const pressed = control.getAttribute("aria-pressed") === "true";
    for (const other of control.parentElement.querySelectorAll("[data-series]"))
      other.setAttribute("aria-pressed", String(!pressed && control === other));
  };
}
all("[data-users]").forEach((b) => {
  b.onclick = () => {
    userView = b.dataset.users;
    selectOption("[data-users]", b);
    run(renderUsers);
  };
});
all("[data-sort]").forEach((b) => {
  b.onclick = () => {
    selectOption("[data-sort]", b);
    renderUsage();
  };
});
one("#user-refresh").onclick = () => run(renderUsers, one("#user-refresh"));
one("#user-org").onchange = () => {
  one("#session-search").value = "";
  sessionFilter.set("");
  run(renderUsers);
};
all("[data-days]").forEach((b) => {
  b.onclick = () => run(() => loadState(Number(b.dataset.days)), b);
});
one("#reload").onclick = () => run(loadState, one("#reload"));
one("#refresh").onclick = () => run(loadState, one("#refresh"));
one("#all-orgs").onclick = () => showPanel("orgs");
one("#quick-create").onclick = () => editOrganization();
one("#quick-records").onclick = () => showPanel("records");
if (orgCode) {
  one("#panel-orgs").classList.add("org-detail");
  one("#back-orgs").hidden = false;
  one("#org-enabled").hidden = false;
  for (const panel of ["users", "records"]) {
    const back = element("a", null, "back-detail");
    back.href = orgPath(orgCode);
    back.title = "返回组织详情";
    back.setAttribute("aria-label", back.title);
    back.append(icon("next"));
    one("#panel-" + panel + " h1").prepend(back);
  }
  for (const id of ["create", "org-filters", "organization-list", "org-columns"])
    one("#" + id).hidden = true;
  one("#log-org").parentElement.hidden = true;
  one("#binding-filter").hidden = false;
}
function showCurrentRoute() {
  const name = orgCode ? "orgs" : location.hash.slice(1);
  showPanel(["orgs", "users", "records", "demos"].includes(name) ? name : "overview");
  if (orgCode && location.hash === "#sessions") openOrgSessions();
}
async function initialize() {
  try {
    await loadState();
  } catch (error) {
    one("#loading span").textContent = "管理数据加载失败";
    one("#retry").hidden = false;
    throw error;
  }
  one("#loading").hidden = true;
  one("#admin-nav nav").inert = false;
  showCurrentRoute();
  if (!orgCode) window.addEventListener("hashchange", showCurrentRoute);
}
one("#retry").onclick = () => run(initialize, one("#retry"));
run(initialize);

const leads = one("#leads");
const earlier = one("#earlier");
let requestVersion = 0;
function contactEmail(email) {
  const cell = element("span", null, "contact-email");
  const copy = button("", async () => {
    try {
      await navigator.clipboard.writeText(email);
      copy.replaceChildren(icon("check"));
      setTimeout(() => copy.replaceChildren(icon("copy")), 1600);
    } catch {
      notify("请手动复制工作邮箱。");
    }
  });
  copy.className = "icon-button";
  copy.title = "复制工作邮箱";
  copy.setAttribute("aria-label", "复制工作邮箱 " + email);
  copy.append(icon("copy"));
  cell.append(element("span", email), copy);
  return cell;
}
async function loadRequests(before = "") {
  const version = ++requestVersion;
  if (!before) {
    earlier.hidden = true;
    leads.replaceChildren(element("p", "正在加载演示预约…", "empty"));
    one(".admin-main").scrollTop = 0;
  }
  let rows;
  try {
    rows = await api("/api/admin/demos?" + new URLSearchParams({ before }));
  } catch (error) {
    if (version !== requestVersion) return;
    if (before) throw error;
    leads.replaceChildren(element("p", error.message, "empty"));
    return;
  }
  if (version !== requestVersion) return;
  if (!before && !rows.length) {
    leads.replaceChildren(element("p", "暂无演示预约。", "empty"));
    return;
  }
  const table = leads.querySelector("table") || detailTable(
    ["提交时间", "称呼", "工作邮箱", "想了解的内容"], [], "demo-table",
  );
  for (const request of rows.slice(0, 50)) {
    addTableRow(table, [
      activityTime(request.created_at),
      element("span", request.name || "—", "contact-name"),
      contactEmail(request.email),
      element("span", request.topic || "—", "contact-topic"),
    ]);
  }
  if (!table.parentElement) leads.replaceChildren(table);
  earlier.hidden = rows.length <= 50;
  if (!earlier.hidden) earlier.onclick = () => run(() => loadRequests(rows[49].id), earlier);
}
one("#quick-inbox").onclick = () => showPanel("demos");
one("#demo-refresh").onclick = () => run(loadRequests, one("#demo-refresh"));

document.addEventListener("click", (e) => {
  if (!e.target.closest(".popup")) one(".popup").open = false;
});
document.addEventListener("keydown", (event) => {
  if (event.key === "Escape" && one(".popup").open) {
    one(".popup").open = false;
    one(".popup summary").focus();
  }
});
