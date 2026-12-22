import { expect, expectAccessible, resetMock, test } from './fixtures';

test.beforeEach(async ({ page }) => {
  await resetMock(page);
});

test('the secure connection page offers both downloads and the steps for each device', async ({ page }) => {
  await page.goto('/#/sources');
  await page.getByRole('link', { name: 'install its certificate' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Secure connection' })).toBeVisible();

  await expect(page.getByRole('link', { name: 'Download profile for iPhone and iPad' })).toHaveAttribute(
    'href',
    '/trust/snug-harbor.mobileconfig',
  );
  const cert = page.getByRole('link', { name: 'Download certificate' });
  await expect(cert).toHaveAttribute('href', '/trust/snug-harbor-root.crt');
  await expect(cert).toHaveAttribute('download', 'SnugHarbor-Local-CA.crt');
  await expect(page.getByText('6B:1E:0A:44:C2:9D')).toBeVisible();

  for (const name of ['iPhone and iPad', 'Mac', 'Android phone or tablet', 'Windows', 'Firefox, Android TV and other devices']) {
    await expect(page.getByText(name, { exact: true })).toBeVisible();
  }
  await expect(page.getByRole('link', { name: 'https://snugharbor.home.arpa/' })).toBeVisible();
  await expectAccessible(page);
});

test('a platform opens its own steps first', async ({ browser }) => {
  const context = await browser.newContext({
    userAgent:
      'Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Mobile Safari/537.36',
  });
  const page = await context.newPage();
  await page.request.post('/__mock/state', { data: { reset: true } });
  await page.goto('/#/trust');
  await expect(page.getByText('Install anyway')).toBeVisible();
  await expect(page.getByText('Keychain Access').first()).toBeHidden();
  await context.close();
});

test('while the certificate is being made the page says so and checks again', async ({ page }) => {
  await resetMock(page, { trust: 'starting' });
  await page.goto('/#/trust');
  await expect(page.getByText('The certificate is still being made')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Download certificate' })).toHaveCount(0);

  await resetMock(page, { trust: 'ready' });
  await page.getByRole('button', { name: 'Check again' }).click();
  await expect(page.getByRole('link', { name: 'Download certificate' })).toBeVisible();
});

test('without the HTTPS server stowed the page says what to add', async ({ page }) => {
  await resetMock(page, { trust: 'not_installed' });
  await page.goto('/#/trust');
  await expect(page.getByText("Secure connections aren't set up on this Mac")).toBeVisible();
  await expect(page.getByText(/Secure local web address \(Caddy\)/)).toBeVisible();
});
