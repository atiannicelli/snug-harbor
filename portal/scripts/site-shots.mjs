#!/usr/bin/env node
// Retakes the portal screenshots on the website and in the README, from the built portal and its mock data. Run it after
// changing how the portal looks:
//
//     npm run gen:shots      (needs `npx playwright install --only-shell chromium`)

import { readFile, writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { chromium } from '@playwright/test';
import { preview } from 'vite';

const OUT = new URL('../../site/images/', import.meta.url);
const PHONE = { viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, isMobile: true, hasTouch: true };
const DESKTOP = { viewport: { width: 1440, height: 860 }, deviceScaleFactor: 1.5 };

const server = await preview({ root: fileURLToPath(new URL('..', import.meta.url)), preview: { port: 4189, strictPort: true, host: 'localhost' } });
const base = 'http://localhost:4189';
const browser = await chromium.launch();

/** Re-encodes a PNG as WebP, which is a quarter of the size with the wood and chart in the picture. */
async function webp(png) {
  const page = await browser.newPage();
  const url = await page.evaluate(async (src) => {
    const img = new Image();
    img.src = src;
    await img.decode();
    const canvas = document.createElement('canvas');
    canvas.width = img.width;
    canvas.height = img.height;
    canvas.getContext('2d').drawImage(img, 0, 0);
    return canvas.toDataURL('image/webp', 0.86);
  }, `data:image/png;base64,${png.toString('base64')}`);
  await page.close();
  return Buffer.from(url.split(',')[1], 'base64');
}

async function shoot(name, device, path, prepare = async () => {}) {
  const context = await browser.newContext({ ...device, colorScheme: 'light', serviceWorkers: 'block' });
  const page = await context.newPage();
  await page.request.post(`${base}/__mock/state`, { data: { reset: true, connectivity: 'offline' } });
  await page.goto(`${base}/#${path}`);
  await page.locator('h1, h2').first().waitFor();
  await prepare(page);
  // The barometer's needle and the map's labels take a moment to settle.
  await page.waitForTimeout(2500);
  await writeFile(new URL(`${name}.webp`, OUT), await webp(await page.screenshot()));
  await context.close();
  console.log(`wrote ${name}.webp`);
}

await shoot('desktop-home', DESKTOP, '/');
await shoot('phone-home', PHONE, '/');
await shoot('phone-library', PHONE, '/library');
await shoot('phone-maps', PHONE, '/maps', async (page) => {
  await page.waitForFunction(() => document.querySelector('.maps')?.getAttribute('data-ready') === 'true');
  await page.getByRole('group', { name: 'Find the nearest' }).getByRole('button', { name: 'Pharmacies' }).click();
});
await shoot('phone-ask', PHONE, '/ask', async (page) => {
  await page.getByRole('dialog').getByRole('button').click();
  await page.getByRole('textbox', { name: 'Your question' }).fill('Someone is very cold and shivering. Is it hypothermia?');
  await page.getByRole('button', { name: 'Ask', exact: true }).click();
  await page.locator('article.message-assistant[aria-busy="false"]').waitFor({ timeout: 30_000 });
  await page.evaluate(() => {
    document.activeElement?.blur();
    document.querySelector('.message-assistant .prose')?.scrollIntoView();
    window.scrollBy(0, -130);
  });
});

// The picture shown when someone shares a link to the website.
const data = async (name, type) => `data:image/${type};base64,${(await readFile(new URL(name, OUT))).toString('base64')}`;
const font = (await readFile(new URL('../fonts/caslon-700.woff2', OUT))).toString('base64');
const page = await browser.newPage({ viewport: { width: 1200, height: 630 } });
await page.setContent(`<style>
@font-face { font-family: Caslon; font-weight: 700; src: url(data:font/woff2;base64,${font}); }
body { margin: 0; width: 1200px; height: 630px; overflow: hidden; position: relative; color: #16262f; font-family: system-ui, sans-serif;
  background: linear-gradient(90deg, rgb(243 247 246 / .8) 55%, rgb(243 247 246 / .3)), url(${await data('chart-day.svg', 'svg+xml')}) 40% 45% / 2000px; }
header { height: 74px; display: flex; align-items: center; gap: 14px; padding: 0 48px; color: #f8ecd6; font: 700 30px Caslon;
  background: url(${await data('wood.webp', 'webp')}); border-bottom: 3px solid #c1954a; }
h1 { position: absolute; left: 48px; top: 118px; width: 500px; margin: 0; font: 700 54px/1.14 Caslon; }
p { position: absolute; left: 48px; top: 446px; width: 440px; margin: 0; font-size: 25px; line-height: 1.42; color: #40525d; }
.desktop { position: absolute; left: 566px; top: 134px; width: 720px; border: 9px solid #1b1f22; border-radius: 12px; box-shadow: 0 16px 40px rgb(22 38 47 / .4); }
.phone { position: absolute; left: 560px; top: 268px; width: 178px; border: 7px solid #1b1f22; border-radius: 28px; box-shadow: 0 14px 34px rgb(22 38 47 / .5); }
</style><header><img src="${await data('icon.png', 'png')}" width="50">Snug Harbor</header>
<h1>Turn a spare Mac mini into your home's offline internet</h1>
<p>Wikipedia, maps, medical references and a local AI. Free and open source.</p>
<img class="desktop" src="${await data('desktop-home.webp', 'webp')}"><img class="phone" src="${await data('phone-home.webp', 'webp')}">`);
await page.waitForTimeout(500);
await page.screenshot({ path: fileURLToPath(new URL('social.png', OUT)) });
console.log('wrote social.png');

await browser.close();
await server.close();
