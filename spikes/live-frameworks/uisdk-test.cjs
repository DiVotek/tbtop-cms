// ui-sdk (React adapter through preact/compat) on the Preact page: SSR, hydration, clicks.
const { chromium } = require('playwright');
(async () => {
  const browser = await chromium.launch();
  const page = await browser.newPage({ viewport: { width: 1280, height: 900 }, deviceScaleFactor: 2 });
  const errors = [];
  page.on('console', m => { if (['error', 'warning'].includes(m.type())) errors.push(m.type() + ': ' + m.text()); });
  page.on('pageerror', e => errors.push('pageerror: ' + e.message));
  const html = await (await fetch('http://localhost:' + (process.env.PORT || 8091) + '/preact')).text();
  const r = { ssrHasAccordion: html.includes('First section'), ssrPanelAOpen: /data-test="panel-a"[^>]*>First panel/.test(html) };
  await page.goto('http://localhost:' + (process.env.PORT || 8091) + '/preact', { waitUntil: 'networkidle' });
  r.hydrated = await page.evaluate(() => document.documentElement.dataset.hydrated === '1');
  const vis = (s) => page.locator(`[data-test="${s}"]`).isVisible();
  r.panelA0 = await vis('panel-a'); r.panelB0 = await vis('panel-b');
  await page.click('[data-test="acc-b"]'); await page.waitForTimeout(300);
  r.panelA1 = await vis('panel-a'); r.panelB1 = await vis('panel-b');
  await page.click('[data-test="select-trigger"]'); await page.waitForTimeout(300);
  r.optionVisible = await vis('opt-pro');
  if (r.optionVisible) { await page.click('[data-test="opt-pro"]'); await page.waitForTimeout(300); }
  r.planOut = await page.locator('[data-test="plan-out"]').textContent();
  r.selectTrigger = await page.locator('[data-test="select-trigger"]').textContent();
  await page.keyboard.press('Escape');
  await page.click('[data-test="dialog-open"]'); await page.waitForTimeout(300);
  r.dialogOpen = await vis('dialog');
  await page.screenshot({ path: '/tmp/pw/uisdk-preact-dialog.png' });
  await page.keyboard.press('Escape'); await page.waitForTimeout(300);
  r.dialogClosedByEsc = !(await vis('dialog'));
  await page.click('[data-test="dialog-open"]'); await page.waitForTimeout(300);
  r.dialogReopened = await vis('dialog');
  if (r.dialogReopened) { await page.click('[data-test="dialog-close"]'); await page.waitForTimeout(300); r.dialogClosedByButton = !(await vis('dialog')); }
  // the rest of the page still works
  await page.getByRole('button', { name: /show all/i }).click(); await page.waitForTimeout(150);
  r.cards = await page.locator('article').count();
  r.errors = errors;
  console.log(JSON.stringify(r, null, 1));
  await browser.close();
})();
