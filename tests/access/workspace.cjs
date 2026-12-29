const { chromium } = require(process.cwd() + "/node_modules/playwright");
const assert = require("node:assert/strict");
const { SPACE_TEST_CLOUD: cloud, SPACE_TEST_LAN: lan, SPACE_TEST_PASSWORD: password } = process.env;
async function login(page, secret = password, target) {
  const source = new URL(page.url()).origin;
  const expected = target || (source === cloud ? cloud + "/o/east/space/apps" : source + "/space/apps");
  const catalog = source === cloud && !target
    ? page.waitForResponse(cloud + "/o/east/space/api/portal/apps") : null;
  await page.fill("#identifier", "admin@example.com");
  await page.fill("#password", secret);
  await page.click("#login [type=submit]");
  await page.waitForURL(expected);
  if (catalog) {
    assert.equal((await catalog).status(), 200);
    await page.evaluate(() => document.fonts.ready.then(() => undefined));
  }
}
async function checkRegistration(browser) {
  const context = await browser.newContext({ignoreHTTPSErrors:true,locale:"zh-CN"});
  const page = await context.newPage();
  page.setDefaultTimeout(10000);
  const options = page.getByRole("listbox");
  async function chooseFilter(id, value, search = false) {
    const trigger = page.locator(id);
    await trigger.click();
    await options.waitFor();
    if (search) {
      await page.getByRole("searchbox", {name:"搜索组织名称或标识"}).fill(value);
      await options.locator(`[role="option"]:not([data-value=""]):not([data-value="${value}"])`).first().waitFor({state:"hidden"});
    }
    await options.locator(`[role="option"][data-value="${value}"]`).click();
    await options.waitFor({state:"hidden"});
    assert(await trigger.evaluate(el => el === document.activeElement));
  }
  await page.goto(cloud + "/admin/login");
  await page.fill("#aAccount", "testadmin");
  await page.fill("#aPass", password);
  await page.click("#aSubmit");
  await page.getByRole("heading", {name:"运行总览"}).waitFor();
  assert.equal(await page.textContent("#online-count"), "2 / 2");
  const navigation = page.locator("#admin-nav");
  const toggle = page.locator("#nav-toggle");
  assert.equal(await toggle.getAttribute("aria-expanded"), "true");
  await toggle.click();
  assert(await navigation.evaluate(el => el.inert));
  await navigation.waitFor({state:"hidden"});
  await page.reload();
  await page.getByRole("heading", {name:"运行总览"}).waitFor();
  assert.equal(await toggle.getAttribute("aria-expanded"), "false");
  await toggle.click();
  await navigation.waitFor();
  // The chart is redrawn by ResizeObserver while the pane is opening.
  await navigation.evaluate(el => Promise.all(el.getAnimations().map(animation => animation.finished)));
  assert.equal(await toggle.getAttribute("aria-expanded"), "true");
  assert(!await navigation.evaluate(el => el.inert));
  await page.getByRole("button", {name:"近 30 天"}).click();
  const trend = page.getByRole("img", {name:"近 30 天连接趋势"});
  await trend.waitFor();
  assert(await trend.locator("circle.dot-on").first().isVisible());
  assert(await trend.locator("rect.dot-off").first().isVisible());
  assert.equal(await trend.locator(".ser-on").evaluate(el => getComputedStyle(el).strokeDasharray), "none");
  assert.notEqual(await trend.locator(".ser-off").evaluate(el => getComputedStyle(el).strokeDasharray), "none");
  const disconnects = page.locator('#panel-overview [data-series="off"]');
  await disconnects.click();
  const opacity = line => trend.locator(line).evaluate(el => Number(getComputedStyle(el).opacity));
  assert(await opacity(".ser-on") < await opacity(".ser-off"));
  await disconnects.click();
  assert.equal(await opacity(".ser-on"), 1);
  const status = page.locator("#chartStatus");
  await status.locator('li[data-status="在线"]').focus();
  assert(await status.locator('.don-c.is-active[data-status="在线"]').isVisible());
  await page.keyboard.press("Tab");
  assert.equal(await status.locator(".don-unit").textContent(), "离线");
  assert.equal(await status.locator(".don-total").textContent(), "0");
  await page.keyboard.press("Escape");
  assert.equal(await status.locator(".don-unit").textContent(), "个组织");
  assert.equal(await status.locator(".don-total").textContent(), "2");
  await page.getByRole("button", {name:"浏览器授权", exact:true}).click();
  assert.equal(await page.locator("#org-usage td:nth-child(3) .hb-fill").count(), 2);
  await page.click("#quick-inbox");
  const demos = page.locator('#admin-nav [data-panel="demos"]');
  await page.locator("#panel-demos").getByText("暂无演示预约。").waitFor();
  assert.equal(await demos.getAttribute("aria-current"), "page");
  await page.click('#admin-nav [data-panel="overview"]');
  const demo = {name:"林工", email:"demo@example.com", topic:"了解团队知识库"};
  await require("./homepage.cjs")(browser, cloud, demo);
  await demos.click();
  for (const value of Object.values(demo)) await page.locator("#leads").getByText(value).waitFor();
  await page.goto(cloud + "/admin/#records");
  await page.getByRole("heading", {name:"接入记录"}).waitFor();
  assert.equal(await page.getByRole("button", {name:"接入记录", exact:true}).getAttribute("aria-current"), "page");
  await page.locator("#log-total").filter({hasText:/[1-9]/}).waitFor();
  await chooseFilter("#log-org", "east", true);
  await chooseFilter("#log-hours", "24");
  const online = page.locator('#events .rec-row[data-action="gateway.online"]');
  const issued = page.locator('#events .rec-row[data-action="grant.activate"]');
  await page.click('.log-tabs [data-category="connection"]');
  await issued.first().waitFor({state:"hidden"});
  await online.first().waitFor();
  assert.match(await online.first().locator("time").evaluate(el => getComputedStyle(el).fontFamily), /JetBrains Mono/);
  await page.click('.log-tabs [data-category="credential"]');
  await issued.first().waitFor();
  assert.equal(await online.count(), 0);
  assert.match(await page.innerText("#log-hours"), /近 24 小时/);
  await page.getByRole("button", {name:"用户活动", exact:true}).click();
  await chooseFilter("#user-org", "west");
  await page.locator("#user-total").filter({hasText:/\d/}).waitFor();
  await page.click('#userTabs [data-users="activity"]');
  await page.locator("#user-content .rec-row").first().waitFor();
  await page.setViewportSize({width:390, height:844});
  assert(await page.locator(".admin-main").evaluate(el => el.scrollWidth <= el.clientWidth + 1), "组织活动");
  await page.click('#userTabs [data-users="lan"]');
  await page.locator("#user-content").getByText(/内网设备活动/).waitFor();
  await page.getByRole("button", {name:"展开导航"}).click();
  await page.getByRole("button", {name:"组织管理"}).click();
  await page.getByRole("heading", {name:"组织管理"}).waitFor();
  assert(!await page.locator("#admin-nav").isVisible());
  await chooseFilter("#org-status", "离线");
  await page.locator("#organization-list").getByText("没有符合条件的组织。").waitFor();
  await page.click("#org-status");
  await options.waitFor();
  await page.keyboard.press("Escape");
  await options.waitFor({state:"hidden"});
  assert.match(await page.innerText("#org-status"), /离线/);
  await page.setViewportSize({width:1280, height:900});
  await page.click("#create");
  await page.fill('#organization-form [name="Org"]', "enrollment");
  await page.click("#save-org");
  await page.getByRole("button", {name:"生成 Gateway 注册码"}).click();
  assert.equal(await page.locator('[name="Gateway"]').count(), 0);
  const local = page.locator('#grant-form [name="LocalOrg"]');
  assert.equal(await local.count(), 0);
  await page.click("#issue-code");
  await page.waitForSelector("#admin-code");
  assert.equal(await page.textContent("#cloud-origin"), cloud);
  assert.ok(/^[A-Za-z0-9_-]{43}$/.test(await page.textContent("#admin-code")));
  await page.click("#done");
  await page.waitForFunction(() => document.querySelector("#admin-code").textContent === "");
  assert.equal(await page.getByText(/Platform 组织 ID/).count(),0);
  page.once("dialog", d => d.accept());
  await page.getByRole("button", {name:"撤销注册码"}).click();
  await page.locator("#binding-detail").getByText("注册码失效", {exact:true}).waitFor();
  await page.click("#back-orgs");
  await page.waitForURL(cloud + "/admin/#orgs");
  await page.getByRole("heading", {name:"组织管理"}).waitFor();
  await page.goto(cloud + "/admin/orgs/east");
  await page.locator("#org-gateway").waitFor();
  await page.getByRole("img", {name:"组织近 7 天连接"}).waitFor();
  // With the sidebar open, this leaves just under 650px for the detail view.
  await page.setViewportSize({width:943, height:975});
  const typography = async el => {
    await Promise.all(el.getAnimations().map(animation => animation.finished));
    const style = getComputedStyle(el);
    return [style.fontSize, style.lineHeight, style.fontWeight, style.fontFamily, style.color];
  };
  const titleStyle = await page.locator("#board-title .org-name").evaluate(typography);
  assert.deepEqual(titleStyle.slice(0, 3), ["14px", "20px", "600"]);
  assert.deepEqual(titleStyle, await navigation.locator('[aria-current="page"]').evaluate(typography));
  assert(await page.locator("#panel-orgs").evaluate(panel => {
    const box = selector => panel.querySelector(selector).getBoundingClientRect();
    return box("#refresh").top < box("#board-title").bottom &&
      box("#org-trend").right <= box("#recent-events").left &&
      box(".credentials .row-actions").bottom <= window.innerHeight &&
      panel.scrollWidth <= panel.clientWidth + 1;
  }), "组织详情在中等宽度下并排显示趋势和接入记录，首屏可操作凭证");
  await page.click("#new-binding");
  assert.match(await page.textContent("#grant-hint"), /旧设备将断开/);
  assert.equal(await local.count(), 0);
  await page.click("#cancel");
  await page.getByRole("button", {name:"轮换凭证"}).click();
  assert.match(await page.textContent("#grant-hint"), /保留身份目录/);
  assert.equal(await local.count(), 0);
  await page.click("#cancel");
  await page.getByRole("button", {name:"查看公网会话"}).click();
  await page.locator("#org-sessions").getByText(/^有效公网会话（\d+）/).waitFor();
  const tabs = page.locator(".org-tabs");
  assert(await tabs.getByRole("button", {name:"公网会话", pressed:true}).isVisible());
  await page.setViewportSize({width:390, height:844});
  for (const name of ["流量统计", "组织设置", "Gateway 管理"]) {
    const tab = tabs.getByRole("button", {name});
    await tab.click();
    assert.equal(await tab.getAttribute("aria-pressed"), "true");
    assert(await page.locator(".admin-main").evaluate(el => el.scrollWidth <= el.clientWidth + 1), name);
    if (name === "组织设置")
      assert(await page.locator("#org-settings").getByRole("button", {name:"停用组织并断开连接"}).isVisible());
  }
  await page.locator("#org-gateway").getByRole("button", {name:"查看接入记录"}).click();
  await page.getByRole("heading", {name:"接入记录"}).waitFor();
  assert(await page.locator("#log-binding").evaluate(el => el.value));
  await context.close();
  console.log("PASS Cloud organization registration, grant revocation, rotation, mobile detail tabs and binding records");
}
async function showInvitation(page) {
  await page.getByRole("button", {name:"分发邀请"}).click();
  const dialog = page.getByRole("dialog");
  const link = new URL(await dialog.getByText(/^https:\/\/.*\/login#add=/).innerText());
  assert.equal(link.origin, cloud);
  const code = new URLSearchParams(link.hash.slice(1)).get("add");
  assert.ok(code);
  await dialog.getByText(code, {exact:true}).waitFor();
  return code;
}
async function issueInvitation(page, limit) {
  await page.getByRole("button", {name:"生成邀请"}).click();
  const dialog = page.getByRole("dialog");
  if (limit) await dialog.getByRole("spinbutton").fill(limit);
  await dialog.getByRole("button", {name:"生成邀请"}).click();
  return showInvitation(page);
}
async function run(browser) {
  const context = await browser.newContext({
    locale: "zh-CN",
    ignoreHTTPSErrors: true,
    viewport: { width: 390, height: 850 },
  });
  context.setDefaultTimeout(12000);
  const admin = await context.newPage();
  await admin.setViewportSize({ width: 1280, height: 900 });
  const member = await context.newPage();
  for (const page of [admin, member]) {
    page.on("pageerror", (err) => console.error(err.message));
    page.on("response", (r) => {
      if (r.status() >= 400) console.log(r.status(), new URL(r.url()).pathname);
    });
  }
  await admin.goto(lan + "/space/login");
  await login(admin);
  await admin.goto(lan + "/space/admin/space");
  const dialog = admin.getByRole("dialog");
  const first = await issueInvitation(admin, "3");
  await admin.reload();
  await admin.getByText("0 / 3 次", {exact:true}).waitFor();
  assert.equal(await showInvitation(admin), first);
  // Drop the response after Cloud committed the confirmation, then reload.
  await member.route("**/api/organizations/confirm", async route => {
    const upstream = await route.fetch();
    assert.equal(upstream.status(),204);
    await route.abort();
  }, {times:1});
  await member.goto(cloud + "/login#add=" + first);
  await member.getByText("确认添加", { exact: true }).click();
  await member.locator("#orgError:not(:empty)").waitFor();
  await context.clearCookies({name:"__Host-space-org-east"});
  const recovered = member.waitForResponse(r=>r.url().endsWith("/api/organizations/recover"));
  await member.reload();
  assert.equal((await recovered).status(),204);
  await member.waitForSelector("#identifier");
  assert.ok(!member.url().includes(first));
  // A failed password must not freeze the previous "remember" choice.
  await member.fill("#identifier","admin@example.com");
  await member.fill("#password","invalid-test-password");
  const denied = member.waitForResponse(r=>r.url().endsWith("/api/auth/login"));
  await member.click("#login [type=submit]");
  assert.equal((await denied).status(),401);
  await member.waitForFunction(()=>document.querySelector("#password").value==="");
  assert.equal(await member.inputValue("#identifier"),"admin@example.com");
  await member.route("**/api/auth/login", route => route.fulfill({
    status:429, headers:{"Retry-After":"2"}, json:{error:{code:"RATE_LIMIT",requestId:"test-trace"}}
  }), {times:1});
  await member.fill("#password","invalid-test-password");
  await member.click("#login [type=submit]");
  await member.getByText(/test-trace/).waitFor();
  assert.ok(await member.isDisabled("#login [type=submit]"));
  await member.waitForSelector("#login [type=submit]:enabled");
  await member.check("#temporary");
  await login(member);
  const cookies = (await context.cookies(cloud)).filter((c) =>
    /^__Host-space-(org-east|member|gateway)$/.test(c.name),
  );
  assert.equal(cookies.length, 3);
  assert.ok(cookies.every((c) => c.httpOnly && c.expires === -1));
  await admin.reload();
  const grant = admin.getByRole("table").getByRole("button", {name:/^#/});
  await grant.click();
  await dialog.getByRole("button", {name:"撤销授权"}).click();
  const sent = admin.waitForRequest((r) => r.method() === "POST" && r.url().endsWith("/api/admin/space"));
  await dialog.getByRole("button", {name:"确认撤销"}).click();
  const body = (await sent).postDataJSON();
  assert.equal(body.action, "authorization.revoke");
  assert.equal(body.expectedVersion, undefined);
  const result = await (await sent).response();
  assert.equal((await result.json()).status, "succeeded");
  await admin.getByRole("table").getByText("已撤销").waitFor();
  await grant.click();
  await dialog.getByText("撤销时间").waitFor();
  assert.equal(await dialog.getByRole("button", {name:"撤销授权"}).count(), 0);
  await admin.keyboard.press("Escape");
  assert.equal(await showInvitation(admin), first);
  await member.reload();
  assert.equal((await member.request.get(cloud + "/api/organizations")).status(), 200);
  assert.equal((await (await member.request.get(cloud + "/api/organizations")).json()).current, "east");
  const orgs = async page => (await page.request.get(cloud + "/api/organizations")).json();
  const logout = async page => {
    const {generation} = await orgs(page);
    const result = await page.request.post(cloud + "/api/auth/logout", {
      headers: {Origin:cloud,"X-Space-Generation":generation}, data:{},
    });
    assert.equal(result.status(),204);
  };
  // Re-adding after an authorization-only revocation must survive logout of
  // the old temporary session, even though both grants name the same org.
  await member.goto(cloud+"/login#add="+first);
  await member.getByText("确认添加",{exact:true}).click();
  await member.getByText("退出登录",{exact:true}).waitFor();
  assert.equal((await orgs(member)).organizations[0].temporary,false);
  await logout(member);
  assert.equal((await orgs(member)).organizations.length,1);
  const shared = await browser.newContext({locale:"zh-CN",ignoreHTTPSErrors:true});
  shared.setDefaultTimeout(12000);
  const page = await shared.newPage();
  await page.goto(cloud+"/login#add="+first);
  await page.getByText("确认添加",{exact:true}).click();
  await page.waitForSelector("#identifier");
  await shared.clearCookies({name:"__Host-space-confirm"});
  await page.reload();
  await page.check("#temporary");
  await login(page);
  assert.equal((await orgs(page)).organizations[0].temporary,true);
  assert.ok((await shared.cookies(cloud)).filter(c=>c.name==="__Host-space-org-east").every(c=>c.expires===-1));
  await logout(page);
  assert.deepEqual((await orgs(page)).organizations,[]);
  await shared.close();
  // Third redemption exhausted the invitation while the admin view was idle.
  await admin.evaluate(() => {
    window.copied = false;
    navigator.clipboard.writeText = async () => { window.copied = true; };
  });
  await dialog.getByRole("button", {name:"复制添加码"}).click();
  await dialog.waitFor({state:"detached"});
  await admin.getByText("邀请次数已用尽").waitFor();
  assert.equal(await admin.evaluate(() => window.copied), false);
  await admin.getByRole("button", {name:"重置邀请"}).click();
  assert.equal(await dialog.getByRole("spinbutton").inputValue(), "3");
  await dialog.getByRole("button", {name:"重置邀请"}).click();
  assert.notEqual(await showInvitation(admin), first);
  const second = await context.newPage();
  await second.goto(lan+"/space/admin/space");
  await second.getByRole("button", {name:"更多邀请操作"}).click();
  await second.getByRole("menuitem", {name:"停止添加"}).click();
  await second.getByRole("dialog").getByRole("button", {name:"停止添加"}).click();
  await second.getByRole("button", {name:"生成邀请"}).waitFor();
  let downloaded = false;
  admin.on("download",()=>{downloaded=true;});
  await dialog.getByRole("button", {name:"下载二维码"}).click();
  await dialog.waitFor({state:"detached"});
  await admin.getByText("已停止添加", {exact:true}).waitFor();
  assert.ok(!downloaded);
  await second.close();
  console.log("PASS exhausted and stopped invitations cannot be redistributed");
  // The grant now remembered in the first context predates this login.
  await member.goto(cloud+"/login");
  await member.fill("#identifier","admin@example.com");
  await member.fill("#password",password);
  await member.route("**/api/auth/login", async route => {
    assert.equal((await route.fetch()).status(),204);
    await route.abort();
  }, {times:1});
  await member.click("#login [type=submit]");
  await member.waitForSelector("#error:not(:empty)");
  await context.clearCookies({name:/^__Host-space-(member|gateway)$/});
  await member.reload();
  let replaced = false;
  member.once("dialog", async dialog => {
    replaced = true;
    await dialog.accept();
  });
  await member.check("#temporary");
  await login(member);
  assert.ok(replaced);
  await logout(member);
  assert.equal((await orgs(member)).organizations.length,1);
  console.log("PASS grant identity, delayed temporary login and explicit lost login recovery");
  // Two real organizations use different Platform logins. Adding another
  // organization must not sign the user out or change the existing grant.
  const west = process.env.SPACE_TEST_WEST;
  const westPassword = process.env.SPACE_TEST_WEST_PASSWORD;
  const manager = await browser.newContext({locale:"zh-CN"});
  manager.setDefaultTimeout(15000);
  const owner = await manager.newPage();
  await owner.goto(west+"/space/login");
  await login(owner,westPassword);
  await owner.goto(west+"/space/admin/space");
  const secondCode = await issueInvitation(owner);
  await member.goto(cloud+"/login");
  await login(member);
  const before = await orgs(member);
  assert.equal(before.current,"east");
  const westBase = cloud + "/o/west/space";
  const westShare = westBase + "/apps/agent/shared/threads/thread_manage";
  const sharedEntry = westBase + "/api/portal/apps/agent/shared-entry?abi=1";
  const hasAgent = !!process.env.SPACE_TEST_AGENT_DIST;
  async function openShare(page) {
    const probe = page.waitForResponse(westBase + "/api/auth/session/restore");
    const entry = page.waitForResponse(sharedEntry);
    assert.equal((await page.goto(westShare)).status(), 200);
    assert.equal((await probe).status(), 401);
    assert.equal((await entry).status(), hasAgent ? 200 : 404);
    if (hasAgent) await page.getByText("Visitor view", {exact:true}).waitFor();
    assert.equal(page.url(), westShare);
  }
  const guests = await browser.newContext({locale:"zh-CN", ignoreHTTPSErrors:true});
  guests.setDefaultTimeout(15000);
  const guest = await guests.newPage();
  await openShare(guest);
  if (hasAgent) {
    const coded = westShare.replace("thread_manage","with_code");
    await guest.goto(coded);
    const code = guest.getByLabel("提取码", {exact:true});
    const view = guest.getByRole("button", {name:"访问资源"});
    const content = guest.getByText("Authorized conversation text", {exact:true});
    await code.fill("WXYZ");
    await view.click();
    await guest.getByText(/提取码错误或已失效/).waitFor();
    assert.equal(await content.count(), 0);
    await code.fill("abcd");
    await view.click();
    await content.waitFor();
    assert.equal(guest.url(), coded);
    await guest.evaluate(() => dispatchEvent(new Event("focus")));
    await code.waitFor();
    assert.equal(await content.count(), 0);
    console.log("PASS Agent shared module, wrong code, proof, focus recheck after revocation");
  }
  assert.ok(!(await guests.cookies(cloud)).some(c=>c.name.startsWith("__Host-space-")));
  await guests.close();
  await openShare(member);
  assert.equal((await orgs(member)).generation, before.generation);
  const signIn = member.getByRole("button", {name:"登录", exact:true});
  await signIn.click();
  await member.getByText("此链接属于 west，请先用该组织的添加码添加。").waitFor();
  assert.equal((await orgs(member)).generation, before.generation);
  await member.goto(cloud+"/login#add="+secondCode);
  await member.getByText("确认添加",{exact:true}).click();
  const westEntry = member.getByRole("button",{name:/West · west/});
  await westEntry.waitFor();
  const added = await orgs(member);
  assert.equal(added.generation,before.generation);
  assert.equal(added.organizations.length,2);
  await openShare(member);
  await signIn.click();
  await member.getByText("此链接属于 west，请选择该组织继续。").waitFor();
  member.once("dialog", dialog => dialog.dismiss());
  await westEntry.click();
  assert.equal((await orgs(member)).generation, before.generation);
  member.once("dialog", dialog => dialog.accept());
  await westEntry.click();
  // West's local slug is tokyo. Without an Agent build, discovery returns 404.
  const lookup = member.waitForResponse(sharedEntry);
  await login(member, westPassword, westShare);
  assert.equal((await lookup).status(), hasAgent ? 200 : 404);
  if (hasAgent) await member.getByText("Member view", {exact:true}).waitFor();
  // Restoring a session must not interpret part of the resource ID as ?manage=1.
  const restored = member.waitForResponse(sharedEntry);
  await member.goto(cloud + "/login?next=" + encodeURIComponent(new URL(westShare).pathname));
  await member.waitForURL(westShare);
  assert.equal((await restored).status(), hasAgent ? 200 : 404);
  if (hasAgent) await member.getByText("Member view", {exact:true}).waitFor();
  await member.evaluate(() => document.fonts.ready.then(() => undefined));
  assert.equal((await orgs(member)).current,"west");
  assert.equal((await member.request.get(cloud + "/o/east/space/api/portal/apps")).status(),409);
  assert.equal((await member.request.post(cloud + "/o/east/space/api/auth/session/logout", {
    headers:{Origin:cloud, "X-Space-Generation":(await orgs(member)).generation}, data:{},
  })).status(),409);
  console.log("PASS cancel and confirm organization switch, share return and stale workspace isolation");
  const old = await member.request.post(cloud+"/api/auth/logout",{
    headers:{Origin:cloud,"X-Space-Generation":before.generation}, data:{},
  });
  assert.equal(old.status(),409);
  assert.equal((await orgs(member)).current,"west");
  await logout(member);
  assert.equal((await orgs(member)).organizations.length,2);
  await openShare(member);
  await signIn.click();
  await member.waitForSelector("#identifier");
  assert.match(await member.locator("#organizations").innerText(), /West · west/);
  await manager.close();
  console.log("PASS two organizations, no login on addition, old tab cannot log out replacement");
  await context.clearCookies({name:"AITHRU_GATEWAY"});
  await admin.getByText("刷新",{exact:true}).click();
  await admin.waitForSelector("#identifier");
  assert.equal(new URL(admin.url()).pathname,"/space/login");
  console.log("PASS expired LAN cookie redirects to sign-in");
  console.log("PASS LAN issuance, reset settings, mobile temporary login and authorization-only revocation");
}
(async () => {
  const browser = await chromium.launch();
  try {
    if (process.argv.includes("--pair")) {
      const context = await browser.newContext({locale:"zh-CN"});
      const page = await context.newPage();
      page.setDefaultTimeout(12000);
      await page.goto(lan + "/space/login");
      await login(page);
      await page.goto(lan + "/space/admin/space");
      await page.getByText(process.env.SPACE_TEST_ORG==="west" ? /West .*tokyo.*west/ : /East .*east.*east/).waitFor();
      const cancel = process.argv.includes("cancel");
      await page.getByRole("button",{name:cancel ? "取消接入" : "确认接入"}).click();
      if (!cancel) await page.getByRole("dialog").getByRole("button", {name:"确认接入"}).click();
      await page.getByText(cancel ? /已取消本机接入/ : /已确认，请稍后刷新/).waitFor();
      console.log(cancel ? "PASS LAN administrator cancelled pending pairing" :
        "PASS LAN organization administrator pairing before Cloud tunnel");
      await context.close();
      return;
    } else if (process.argv.includes("--replacement")) {
      const context = await browser.newContext({locale:"zh-CN", ignoreHTTPSErrors:true});
      context.setDefaultTimeout(12000);
      const admin = await context.newPage();
      await admin.goto(lan + "/space/login");
      await login(admin);
      await admin.goto(lan + "/space/admin/space");
      const code = await issueInvitation(admin);
      const member = await context.newPage();
      await member.goto(cloud + "/login#add=" + code);
      await member.getByText("确认添加", {exact:true}).click();
      await login(member);
      assert.equal((await (await member.request.get(cloud+"/api/organizations")).json()).current,"east");
      console.log("PASS replacement Gateway with existing Platform, fresh invitation and member login");
      return;
    }
    await checkRegistration(browser);
    await run(browser);
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
