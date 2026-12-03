const { test, expect } = require('@playwright/test');

// Fail any flow on a console error or uncaught page error.
test.beforeEach(async ({ page }) => {
  const errors = [];
  page.on('console', (m) => m.type() === 'error' && errors.push('console: ' + m.text()));
  page.on('pageerror', (e) => errors.push('pageerror: ' + e.message));
  page.errors = errors;
});
test.afterEach(async ({ page }) => {
  expect(page.errors).toEqual([]);
});

async function login(page) {
  await page.goto('/admin/login');
  await page.fill('#email', 'admin@example.com');
  await page.fill('#password', 'admin123');
  await Promise.all([page.waitForNavigation(), page.click('button[type=submit]')]);
}

const isPost = (suffix) => (r) =>
  r.request().method() === 'POST' && new URL(r.url()).pathname.match(suffix);

test('new Article editor: autosave, id adoption, publish', async ({ page }) => {
  await login(page);
  await page.goto('/admin/articles/new');
  await page.fill('#title', 'Smoke article');
  const editable = page.locator('#flow-editor [contenteditable=true]');

  const first = page.waitForResponse(isPost(/^\/admin\/articles\/autosave$/));
  await editable.click();
  await page.keyboard.type('First words.');
  expect((await first).status()).toBe(200);
  await expect(page).toHaveURL(/\/admin\/articles\/\d+\/edit$/);
  const id = page.url().match(/articles\/(\d+)\/edit/)[1];

  const second = page.waitForResponse(isPost(new RegExp(`^/admin/articles/${id}/autosave$`)));
  await page.keyboard.type(' More words.');
  expect((await second).status()).toBe(200);

  const publish = page.locator('form[data-action-suffix="publish"] button[type=submit]');
  await expect(publish).toBeEnabled();
  const [pub] = await Promise.all([
    page.waitForResponse(isPost(new RegExp(`^/admin/articles/${id}/publish$`))),
    publish.click(),
  ]);
  expect(pub.status()).toBe(303);
});

test('Petition editor: autosave, publish, autosave again (no 409)', async ({ page }) => {
  await login(page);
  await page.goto('/admin/petition');
  const editable = page.locator('#flow-editor [contenteditable=true]');

  const first = page.waitForResponse(isPost(/^\/admin\/petition\/autosave$/));
  await editable.click();
  await page.keyboard.press('End');
  await page.keyboard.type(' Added.');
  expect((await first).status()).toBe(200);

  const publish = page.locator('form[action="/admin/petition/publish"] button[type=submit]');
  await expect(publish).toBeEnabled();
  const [pub] = await Promise.all([
    page.waitForResponse(isPost(/^\/admin\/petition\/publish$/)),
    publish.click(),
  ]);
  expect(pub.status()).toBe(303);
  await expect(page).toHaveURL(/\/admin\/petition$/);

  const again = page.waitForResponse(isPost(/^\/admin\/petition\/autosave$/));
  await editable.click();
  await page.keyboard.press('End');
  await page.keyboard.type(' Again.');
  expect((await again).status()).toBe(200);
});
