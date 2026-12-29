const { chromium } = require(process.cwd() + "/node_modules/playwright");
const assert = require("node:assert/strict");
const { SPACE_TEST_CLOUD: cloud, SPACE_TEST_LAN: lan, SPACE_TEST_PASSWORD: password } = process.env;
async function login(page, secret = password) {
  await page.fill("#identifier", "admin@example.com");
  await page.fill("#password", secret);
  await page.click("#login [type=submit]");
  await page.waitForURL("**/space/apps");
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
  const confirmations = [];
  admin.on("dialog", async (d) => {
    confirmations.push(d.message());
    await d.accept();
  });
  await admin.goto(lan + "/space/login");
  await login(admin);
  await admin.goto(lan + "/space/admin/space");
  const limit = admin.locator("input[type=number]").last();
  await limit.fill("3");
  await admin.getByText("生成邀请", { exact: true }).click();
  const code = admin.locator("code").last();
  const first = await code.innerText();
  assert.match(confirmations[0], /3/);
  await admin.reload();
  assert.equal(await limit.inputValue(), "3");
  assert.equal(await code.innerText(), first);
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
  const revoke = admin.getByText("撤销授权", { exact: true });
  const sent = admin.waitForRequest((r) => r.method() === "POST" && r.url().endsWith("/api/admin/space"));
  await revoke.click();
  const body = (await sent).postDataJSON();
  assert.equal(body.action, "authorization.revoke");
  assert.equal(body.expectedVersion, undefined);
  const result = await (await sent).response();
  assert.equal((await result.json()).status, "succeeded");
  await admin.getByText("已撤销").waitFor();
  await revoke.waitFor({ state: "detached" });
  assert.equal(await code.innerText(), first);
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
  const copies = confirmations.length;
  await admin.getByText("复制添加码",{exact:true}).click();
  await code.waitFor({state:"detached"});
  assert.equal(confirmations.length,copies);
  await admin.getByText("重置邀请",{exact:true}).click();
  await code.waitFor();
  const second = await context.newPage();
  second.on("dialog", d=>d.accept());
  await second.goto(lan+"/space/admin/space");
  await second.getByText("停止添加",{exact:true}).click();
  await second.getByText("生成邀请",{exact:true}).waitFor();
  let downloaded = false;
  admin.on("download",()=>{downloaded=true;});
  await admin.getByText("下载二维码",{exact:true}).click();
  await code.waitFor({state:"detached"});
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
  owner.on("dialog", dialog=>dialog.accept());
  await owner.goto(west+"/space/login");
  await login(owner,westPassword);
  await owner.goto(west+"/space/admin/space");
  await owner.getByText("生成邀请",{exact:true}).click();
  const secondCode = await owner.locator("code").last().innerText();
  await member.goto(cloud+"/login");
  await login(member);
  const before = await orgs(member);
  assert.equal(before.current,"east");
  await member.goto(cloud+"/login#add="+secondCode);
  await member.getByText("确认添加",{exact:true}).click();
  const westEntry = member.getByRole("button",{name:/West · west/});
  await westEntry.waitFor();
  const added = await orgs(member);
  assert.equal(added.generation,before.generation);
  assert.equal(added.organizations.length,2);
  member.once("dialog",dialog=>dialog.accept());
  await westEntry.click();
  await login(member,westPassword);
  assert.equal((await orgs(member)).current,"west");
  const old = await member.request.post(cloud+"/api/auth/logout",{
    headers:{Origin:cloud,"X-Space-Generation":before.generation}, data:{},
  });
  assert.equal(old.status(),409);
  assert.equal((await orgs(member)).current,"west");
  await logout(member);
  assert.equal((await orgs(member)).organizations.length,2);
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
      await page.getByText(cancel ? /已取消本机接入/ : /已确认，请稍后刷新/).waitFor();
      console.log(cancel ? "PASS LAN administrator cancelled pending pairing" :
        "PASS LAN organization administrator pairing before Cloud tunnel");
      await context.close();
      return;
    } else if (process.argv.includes("--replacement")) {
      const context = await browser.newContext({locale:"zh-CN", ignoreHTTPSErrors:true});
      context.setDefaultTimeout(12000);
      const admin = await context.newPage();
      admin.on("dialog", d => d.accept());
      await admin.goto(lan + "/space/login");
      await login(admin);
      await admin.goto(lan + "/space/admin/space");
      await admin.getByText("生成邀请", {exact:true}).click();
      const code = await admin.locator("code").last().innerText();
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
