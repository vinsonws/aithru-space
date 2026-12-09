"use strict";
const one = (selector) => document.querySelector(selector);
const all = (selector) => [...document.querySelectorAll(selector)];
const views = {
  "/": "home",
  "/login": "login",
  "/admin/login": "ops",
  "/admin/": "console",
};
const orgPath = code => "/admin/orgs/" + encodeURIComponent(code);
const orgCode = location.pathname.match(/^\/admin\/orgs\/([a-z0-9][a-z0-9_-]{0,62})$/)?.[1];
const view = location.pathname.startsWith("/admin/orgs/") ? "console" : views[location.pathname];
const notes = {
  drive: "在云盘中归集项目文件，按组织权限查阅和分享同一份资料。",
  knowledge: "把团队规范、项目背景和评审结论整理成可查阅的知识库。",
  page: "撰写项目页面，把资料、会议记录和决定整理在一起。",
  agenda: "查看团队日程与会议安排，确定下一次讨论的时间。",
  agent: "在工作空间向助手提问，结合有权访问的资料推进任务。",
};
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
    if (res.status === 401 && view === "console")
      location.replace("/admin/login" + (orgCode ? "?org=" + encodeURIComponent(orgCode) : ""));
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
all("[data-view]").forEach(
  (section) => (section.hidden = section.dataset.view !== view),
);
all("[data-nav]").forEach(
  (b) => (b.onclick = () => location.assign(b.dataset.nav)),
);
all("[data-info]").forEach(
  (b) =>
    (b.onclick = () => {
      const panel = one("#sp-info");
      panel.hidden = !panel.hidden;
      if (!panel.hidden) panel.scrollIntoView({ block: "nearest" });
    }),
);
all("[data-app]").forEach(
  (button) =>
    (button.onclick = () => {
      all("[data-app]").forEach((other) =>
        other.setAttribute("aria-pressed", String(other === button)),
      );
      one("#sp-desc").textContent = notes[button.dataset.app];
    }),
);
one("#sp-account").hidden = ["ops", "login"].includes(view);
if (view === "console") {
  const link = one("#sp-account");
  link.textContent = "退出登录";
  link.onclick = () =>
    run(async () => {
      await api("/api/admin/logout", {});
      location.assign("/admin/login");
    }, link);
}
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
submit("#admin-login", async (credentials) => {
  await api("/api/admin/login", credentials);
  const org = new URLSearchParams(location.search).get("org") || "";
  location.replace(/^[a-z0-9][a-z0-9_-]{0,62}$/.test(org) ? orgPath(org) : "/admin/");
});
let attemptOrg = "";
one("#member [name=org]").oninput = () => {
  attemptOrg = "";
  one("#new-password").hidden = true;
  one("#member [name=newPassword]").value = "";
};
submit("#member", async (values) => {
  if (values.org !== attemptOrg) {
    await api("/api/auth/start", { Org: values.org });
    attemptOrg = values.org;
  }
  try {
    await api("/api/auth/login", {
      Identifier: values.identifier,
      Password: values.password,
      NewPassword: values.newPassword,
    });
    location.replace("/space/apps");
  } catch (error) {
    if (error.status === 428) {
      one("#new-password").hidden = false;
      one("#member [name=newPassword]").focus();
    } else {
      attemptOrg = "";
    }
    throw error;
  }
});
let state, metrics;
const dialog = one("#registration");
function showGrant(org, binding, purpose) {
  const form = one("#grant-form");
  form.reset();
  form.hidden = false;
  one("#grant-result").hidden = true;
  one("#admin-code").textContent = "";
  one("#grant-error").textContent = "";
  form.elements.Org.value = org.code;
  form.elements.Gateway.value = purpose === "rotate" ? binding.gateway : "";
  form.elements.LocalOrg.value = binding?.local_org || org.id;
  form.elements.Purpose.value = purpose;
  form.elements.ReplacesID.value =
    purpose === "activate" ? binding?.id || "" : "";
  form.elements.Gateway.readOnly = purpose === "rotate";
  form.elements.LocalOrg.readOnly = purpose === "rotate";
  one("#grant-title").textContent = purpose === "rotate" ? "轮换出口凭证" : "创建接入入口";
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
  panel.append(element("h3", "接入入口与管理"), element("p", "登录标识 · " + org.code + "　" + orgStatus(org)));
  panel.append(element("p", "Cloud 组织 ID · " + org.id));
  const tools = element("div", null, "tools");
  panel.append(tools);
  tools.append(button("修改组织名称", () => editOrganization(org)));
  const sessions = element("div");
  panel.append(sessions);
  async function showSessions() {
    const rows = await api("/api/admin/sessions?" + new URLSearchParams({org: org.code}));
    sessions.replaceChildren(element("h4", "有效公网会话（" + rows.length + "）"));
    for (const session of rows) {
      const row = element("div", null, "record");
      row.append(element("p", "成员 " + session.local_user_id + " · 到期 " + new Date(session.expires_at).toLocaleString()),
        element("small", "会话 " + session.id),
        button("撤销此会话", async () => {
          if (!confirm("撤销 " + org.code + " 中成员 " + session.local_user_id + " 的这次公网登录？")) return;
          await api("/api/admin/change", {Org: org.code, Action: "revoke-session", ID: session.id});
          await loadState(true);
        }));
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
  if (!org.bindings.length) panel.append(element("p", "该组织尚无接入入口。"));
  for (const b of org.bindings) {
    const section = element("section", null, "detail");
    panel.append(section);
    const status =
      bindingStatus(b);
    section.append(
      element("b", b.gateway + " · " + status),
      element("p", "本地组织 " + b.local_org),
    );
    const counts = metrics.bindings[b.id];
    section.append(element("p", "近 24 小时 · 上线 " + (counts?.connects || 0) + " 次 / 断开 " + (counts?.disconnects || 0) + " 次"));
    for (const [label, date] of [["创建", b.created_at], ["启用", b.activated_at], ["退役", b.retired_at]]) {
      if (date) section.append(element("p", label + " · " + new Date(date).toLocaleString()));
    }
    section.append(button("查看入口记录", () => {
      one("#log-binding").value = b.id;
      one('[data-tab="logs"]').click();
    }));
    if (b.state === "retired") continue;
    if (b.state === "active" && !state.online[b.id] && org.enabled && b.last_connection_event === "gateway.disconnected")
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
  if (reopenSessions) await showSessions();
}
function bindingStatus(binding) {
  if (binding.state === "retired") return "已退役";
  if (binding.state === "active") return state.online[binding.id] ? "在线" : "离线";
  return binding.grants.length ? "待注册" : "注册码失效";
}
function orgStatus(org) {
  if (!org.enabled) return "已停用";
  const binding = org.bindings.find(b => b.state === "active") || org.bindings.find(b => b.state === "pending");
  return binding ? bindingStatus(binding) : "尚无入口";
}
function renderOrganizations() {
  if (!state) return;
  const list = one("#organization-list");
  const query = one("#org-search").value.trim().toLowerCase();
  const status = one("#org-status").value;
  const matches = state.organizations.filter(org =>
    (!status || orgStatus(org) === status) &&
    [org.name, org.code, org.id, ...org.bindings.map(b => b.gateway)].some(value => value.toLowerCase().includes(query)));
  list.replaceChildren();
  if (!matches.length) list.append(element("p", state.organizations.length ? "没有符合条件的组织。" : "尚无公网组织。"));
  for (const org of matches) {
    const row = element("a", null, "row");
    row.href = orgPath(org.code);
    row.append(element("b", org.name), element("small", org.code, "mono"), element("span", orgStatus(org) + " ›"));
    list.append(row);
  }

}
function renderMetrics() {
  const root = one("#metrics");
  const orgs = state.organizations;
  const online = orgs.filter(org => orgStatus(org) === "在线").length;
  const offline = orgs.filter(org => orgStatus(org) === "离线").length;
  const items = orgCode ? [] : [["组织总数", orgs.length], ["在线组织", online], ["出口离线组织", offline]];
  items.push(["有效公网会话", metrics.sessions], ["24 小时上线", metrics.connects],
    ["24 小时断开", metrics.disconnects], ["24 小时注册入口", metrics.registrations]);
  const cards = element("dl", null, "metric-grid");
  for (const [label, count] of items) {
    const item = element("div");
    item.append(element("dt", label), element("dd", count));
    cards.append(item);
  }
  const trend = element("details", null, "trend");
  trend.append(element("summary", "近 7 天连接记录（北京时间）"));
  const table = element("table");
  const header = table.createTHead().insertRow();
  for (const title of ["日期", "上线次数", "断开次数"]) header.append(element("th", title));
  const rows = table.createTBody();
  for (const day of metrics.days) {
    const row = rows.insertRow();
    row.append(element("td", day.day), element("td", day.connects), element("td", day.disconnects));
  }
  trend.append(table);
  root.replaceChildren(cards, trend);
}
let refreshVersion = 0;
async function loadState(reopenSessions = false) {
  const version = ++refreshVersion;
  const query = orgCode ? "?" + new URLSearchParams({org: orgCode}) : "";
  const [snapshot, stats] = await Promise.all([api("/api/admin/state" + query), api("/api/admin/metrics" + query)]);
  if (version !== refreshVersion) return;
  state = snapshot;
  metrics = stats;
  const field = one("#log-org");
  const previous = field.value;
  field.replaceChildren(new Option("全部组织", ""), ...state.organizations.map(org => new Option(org.name + " · " + org.code, org.code)));
  field.value = orgCode || previous;
  renderMetrics();
  if (!orgCode) {
    renderOrganizations();
    return;
  }
  const org = state.organizations[0];
  document.title = org.name + " · Aithru Space";
  if (one("#log-pane").hidden) one("#board-title").textContent = org.name;
  const filter = one("#log-binding");
  const binding = filter.value;
  filter.replaceChildren(new Option("全部入口", ""), ...org.bindings.map(b => new Option(b.gateway + " · " + bindingStatus(b) + " · " + new Date(b.created_at).toLocaleString(), b.id)));
  if (org.bindings.some(b => b.id === binding)) filter.value = binding;
  await orgDetail(org, reopenSessions);
}
one("#org-search").oninput = renderOrganizations;
one("#org-status").onchange = renderOrganizations;
const eventNames = {
  "organization.create": "创建组织", rename: "修改组织名称", disable: "停用组织", enable: "启用组织",
  "grant.activate": "签发首次注册码", "grant.rotate": "签发轮换码", "enroll.activate": "出口已注册",
  "enroll.rotate": "出口已兑换轮换码", "gateway.online": "出口上线", "gateway.disconnected": "出口断开",
  "credential.rotated": "旧凭证已轮换", "revoke-grant": "撤销注册码", "revoke-credential": "吊销凭证", "revoke-session": "撤销公网会话"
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
  const params = new URLSearchParams({org: orgCode || one("#log-org").value, binding: one("#log-binding").value, before: cursor});
  const page = await api("/api/admin/events?" + params);
  if (version !== eventsVersion) return;
  for (const e of page.events) {
    const row = element("div", null, "record");
    row.append(element("b", eventNames[e.action] || e.action),
      element("p", [new Date(e.occurred_at).toLocaleString(), e.org, e.actor].filter(Boolean).join(" · ")));
    if (e.target) row.append(element("small", "对象 · " + e.target));
    records.append(row);
    cursor = e.id;
  }
  if (!records.children.length) records.append(element("p", "暂无接入记录。"));
  more.hidden = !page.more;
}
one("#log-binding").onchange = () => run(() => loadEvents());
one("#log-org").onchange = () => run(() => loadEvents());
one("#log-refresh").onclick = () => run(() => loadEvents(), one("#log-refresh"));
one("#more-events").onclick = () => run(() => loadEvents(true), one("#more-events"));
all("[data-tab]").forEach(b => b.onclick = () => {
  const logs = b.dataset.tab === "logs";
  one("#board-title").textContent = orgCode && !logs ? state?.organizations[0]?.name || "组织详情" : b.textContent;
  one("#log-pane").hidden = !logs;
  one("#org-pane").hidden = logs;
  all("[data-tab]").forEach(x => x.setAttribute("aria-pressed", String(x === b)));
  if (logs) run(() => loadEvents());
});
one("#refresh").onclick = () => run(loadState, one("#refresh"));
if (view === "console") {
  if (location.pathname.startsWith("/admin/orgs/")) {
    one("#back-orgs").hidden = false;
    one("#create").hidden = true;
    one("#org-filters").hidden = true;
    one("#organization-list").hidden = true;
    one("#log-org").parentElement.hidden = true;
    one("#binding-filter").hidden = false;
    one("#board-title").textContent = "组织详情";
    one('[data-tab="orgs"]').textContent = "组织详情";
    one('[data-tab="logs"]').textContent = "组织接入记录";
  }
  run(loadState);
}
