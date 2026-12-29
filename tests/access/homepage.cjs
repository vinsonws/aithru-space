const assert = require("node:assert/strict");

// Exercise the public site in a fresh, unauthenticated browser. The caller
// checks the submitted request in the administrator's inbox.
module.exports = async function checkHomepage(browser, cloud, demo) {
  for (const phone of [true, false]) {
    const page = await browser.newPage({
      ignoreHTTPSErrors: true,
      locale: "zh-CN",
      viewport: phone ? { width: 390, height: 844 } : { width: 1440, height: 900 },
      isMobile: phone,
      hasTouch: phone,
      reducedMotion: "reduce",
    });
    page.setDefaultTimeout(10000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    try {
      await page.goto(cloud + "/");
      assert.equal(await page.locator("#dock button").count(), 5);
      await page.locator("#play").click();
      await page.locator("#question button").click();
      await page.locator("#check [data-shot]").click();
      const image = page.locator("#viewer img");
      await image.waitFor();
      assert.equal(
        await image.getAttribute("src"),
        "/static/space/scenes/" + (phone ? "mobile-knowledge-reader.png" : "knowledge.png"),
      );
      await page.keyboard.press("ArrowLeft");
      await page.locator(".capture button").first().click();
      assert.match(await image.getAttribute("src"), /knowledge(-reader)?\.png$/);
      await page.keyboard.press("Escape");
      if (phone) await page.locator(".hamb").click();
      await page.locator('#menu a[href="#apps"]').click();
      await page.locator('#appnav [data-app="2"]').click();
      await page.locator('#appnav [data-app="2"][aria-pressed="true"]').waitFor();
      await page.locator("#propAction").click();
      await image.waitFor();
      assert.match(await image.getAttribute("src"), /agent\.png$/);
      await page.locator("#viewer [data-close]").click();
      assert(await page.evaluate(() => document.body.scrollWidth <= innerWidth));

      if (!phone) {
        await page.locator('#mast [data-action="book"]').click();
        for (const [name, value] of Object.entries(demo))
          await page.locator('#demo [name="' + name + '"]').fill(value);
        const received = page.waitForResponse((r) => r.url() === cloud + "/api/demo");
        await page.locator("#demo button").click();
        assert.equal((await received).status(), 204);
        await page.getByText("预约已收到，我们会通过邮件联系你。").waitFor();
      }
      assert.deepEqual(errors, []);
    } finally {
      await page.close();
    }
  }
};
