#!/usr/bin/env node
// Draws the background art for the portal (src/art) and the website (site/images): a made-up nautical chart in a day and
// a night palette, and the wood of the table it lies on. Everything is computed from fixed seeds, so running it again gives the same files.
//
//     npm run gen:art        (needs `npx playwright install --only-shell chromium` for the wood)

import { writeFile } from 'node:fs/promises';
import { chromium } from '@playwright/test';

const OUT = ['../src/art/', '../../site/images/'].map((dir) => new URL(dir, import.meta.url));
const W = 2000;
const H = 1500;

const PALETTES = {
  'chart-day': {
    deep: '#f3f7f6', mid: '#e4eff3', shallow: '#d2e5ee', tidal: '#d5dfbf', land: '#f2e6c0', contour: '#9dbccb',
    coast: '#8b8568', ink: '#4d6272', magenta: '#b2558f', pencil: '#6b6f76',
  },
  'chart-night': {
    deep: '#0c1822', mid: '#0f2230', shallow: '#143043', tidal: '#1e3229', land: '#29281c', contour: '#264557',
    coast: '#57533a', ink: '#5b788a', magenta: '#8c477a', pencil: '#75818a',
  },
};

// ---------- The sea bed ----------

function random(seed) {
  let a = seed;
  return () => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

function hash(x, y) {
  const n = Math.sin(x * 127.1 + y * 311.7) * 43758.5453;
  return n - Math.floor(n);
}

function noise(x, y) {
  const xi = Math.floor(x);
  const yi = Math.floor(y);
  const ease = (t) => t * t * (3 - 2 * t);
  const u = ease(x - xi);
  const v = ease(y - yi);
  const top = hash(xi, yi) * (1 - u) + hash(xi + 1, yi) * u;
  const bottom = hash(xi, yi + 1) * (1 - u) + hash(xi + 1, yi + 1) * u;
  return (top * (1 - v) + bottom * v) * 2 - 1;
}

const rough = (x, y) => noise(x / 230, y / 230) * 0.6 + noise(x / 95, y / 95) * 0.28 + noise(x / 42, y / 42) * 0.12;

const ISLANDS = [
  [1590, 610, 62],
  [1668, 700, 26],
  [512, 1190, 46],
  [1240, 1330, 34],
];

/** Depth in fathoms: negative on land. */
function depth(x, y) {
  const west = x - (400 + 70 * Math.sin(y / 210) + 34 * Math.sin(y / 83 + 1));
  const northEast = Math.hypot(Math.max(0, 1905 - x), Math.max(0, y - 40)) - 300 + (y < 40 ? 40 - y : 0);
  let d = Math.min(west, northEast);
  // Snug Harbor: a round basin with a narrow way in.
  const basin = 74 - Math.hypot((x - 322) * 0.9, y - 640);
  const mouth = Math.min(30 - Math.abs(y - 655 + (x - 380) * 0.12), x - 322, 520 - x);
  d = Math.max(d, basin, mouth);
  for (const [cx, cy, r] of ISLANDS) d = Math.min(d, Math.hypot(x - cx, y - cy) - r);
  return d / 15 + rough(x, y) * Math.min(7, 1.6 + Math.abs(d) / 60);
}

const STEP = 16;
const PAD = 4;

/** Closed outlines of everywhere shallower than `level`, by marching squares. */
function outlines(level) {
  const cols = Math.ceil(W / STEP) + PAD * 2;
  const rows = Math.ceil(H / STEP) + PAD * 2;
  const at = (i) => (i - PAD) * STEP;
  const value = [];
  for (let j = 0; j <= rows; j++) {
    value.push([]);
    for (let i = 0; i <= cols; i++) {
      const edge = i === 0 || j === 0 || i === cols || j === rows;
      value[j].push(edge ? 1 : depth(at(i), at(j)) - level);
    }
  }
  const point = new Map();
  const next = new Map();
  const cross = (i1, j1, i2, j2) => {
    const key = `${i1},${j1},${i2},${j2}`;
    if (!point.has(key)) {
      const a = value[j1][i1];
      const b = value[j2][i2];
      const t = a / (a - b);
      point.set(key, [at(i1 + (i2 - i1) * t), at(j1 + (j2 - j1) * t)]);
    }
    return key;
  };
  // Segments run with the shallow side always on the same hand, so they join into loops.
  const CASES = { 1: ['BL'], 2: ['RB'], 3: ['RL'], 4: ['TR'], 5: ['TR', 'BL'], 6: ['TB'], 7: ['TL'], 8: ['LT'], 9: ['BT'], 10: ['LT', 'RB'], 11: ['RT'], 12: ['LR'], 13: ['BR'], 14: ['LB'] };
  for (let j = 0; j < rows; j++) {
    for (let i = 0; i < cols; i++) {
      const inside = (di, dj) => (value[j + dj][i + di] < 0 ? 1 : 0);
      const code = inside(0, 0) * 8 + inside(1, 0) * 4 + inside(1, 1) * 2 + inside(0, 1);
      const side = {
        T: () => cross(i, j, i + 1, j),
        R: () => cross(i + 1, j, i + 1, j + 1),
        B: () => cross(i, j + 1, i + 1, j + 1),
        L: () => cross(i, j, i, j + 1),
      };
      for (const [from, to] of CASES[code] ?? []) next.set(side[from](), side[to]());
    }
  }
  const loops = [];
  while (next.size) {
    const start = next.keys().next().value;
    const loop = [];
    for (let key = start; next.has(key); ) {
      loop.push(point.get(key));
      const to = next.get(key);
      next.delete(key);
      key = to;
    }
    if (loop.length > 6) loops.push(loop);
  }
  return loops;
}

const round = (n) => Math.round(n);

function smooth(loop) {
  const mid = (a, b) => `${round((a[0] + b[0]) / 2)} ${round((a[1] + b[1]) / 2)}`;
  let d = `M${mid(loop[0], loop[1])}`;
  for (let i = 1; i <= loop.length; i++) {
    const p = loop[i % loop.length];
    d += `Q${round(p[0])} ${round(p[1])} ${mid(p, loop[(i + 1) % loop.length])}`;
  }
  return `${d}Z`;
}

const region = (level) => outlines(level).map(smooth).join('');

// ---------- What's printed on it ----------

const polar = (r, degrees) => {
  const a = ((degrees - 90) * Math.PI) / 180;
  return [r * Math.cos(a), r * Math.sin(a)].map((n) => Math.round(n * 10) / 10);
};

function rose(cx, cy, r, c) {
  const ring = (radius, every, sizes, turn = 0) => {
    let d = '';
    for (let a = 0; a < 360; a += every) {
      const size = a % 30 === 0 ? sizes[0] : a % 10 === 0 ? sizes[1] : sizes[2];
      d += `M${polar(radius, a + turn)}L${polar(radius - size, a + turn)}`;
    }
    return `<path d="${d}"/>`;
  };
  const labels = (radius, turn, size) =>
    Array.from({ length: 12 }, (_, i) => i * 30)
      .map((a) => {
        const [x, y] = polar(radius, a + turn);
        return `<text transform="translate(${x} ${y}) rotate(${a + turn})" font-size="${size}">${a}</text>`;
      })
      .join('');
  const variation = -14;
  const needle = `M${polar(r * 0.5, variation)}L${polar(r * 0.5, variation + 180)}M${polar(r * 0.5, variation)}L${polar(r * 0.43, variation - 4)}M${polar(r * 0.5, variation)}L${polar(r * 0.43, variation + 4)}M${polar(r * 0.12, variation + 90)}L${polar(r * 0.12, variation - 90)}`;
  const star = Array.from({ length: 10 }, (_, i) => polar(i % 2 ? 5 : 12, i * 36)).map((p) => p.join(' ')).join('L');
  return `<g transform="translate(${cx} ${cy})" stroke="${c.magenta}" fill="none" stroke-width="1">
<circle r="${r}"/><circle r="${round(r * 0.66)}"/>${ring(r, 2, [16, 11, 6])}${ring(round(r * 0.66), 5, [12, 8, 5], variation)}<path d="${needle}"/>
<path transform="translate(0 ${-r - 16})" d="M${star}Z" fill="${c.magenta}" stroke="none"/>
<g fill="${c.magenta}" stroke="none" text-anchor="middle" font-family="Helvetica Neue,Arial,sans-serif">${labels(r - 27, 0, round(r / 12))}${labels(round(r * 0.66) - 21, variation, round(r / 15))}<text y="${round(r * 0.24)}" font-size="${round(r / 15)}">VAR 14°W (2026)</text></g></g>`;
}

function soundings(c) {
  const rand = random(7);
  const out = [];
  const clear = [[1600, 1050, 190], [1010, 470, 175], [325, 650, 70], [1590, 610, 90]];
  // Boxes kept free for lettering: left, top, right, bottom.
  const lettering = [
    [620, 745, 1175, 880], [1240, 180, 1620, 260], [1405, 1310, 1620, 1365], [545, 305, 715, 370], [1225, 985, 1440, 1040],
    [545, 635, 640, 685], [675, 665, 790, 745], [1465, 750, 1530, 795], [1100, 910, 1175, 970], [1480, 835, 1550, 880],
    [410, 560, 500, 605], [540, 1025, 580, 1075],
  ];
  for (let y = 40; y < H; y += 62) {
    for (let x = 30; x < W; x += 74) {
      const px = x + (rand() - 0.5) * 44;
      const py = y + (rand() - 0.5) * 34;
      const d = depth(px, py);
      if (d < 0.8 || clear.some(([cx, cy, r]) => Math.hypot(px - cx, py - cy) < r)) continue;
      if (lettering.some(([x1, y1, x2, y2]) => px > x1 && px < x2 && py > y1 && py < y2)) continue;
      out.push(`<text x="${round(px)}" y="${round(py)}">${Math.round(d)}</text>`);
    }
  }
  return `<g fill="${c.ink}" fill-opacity=".62" font-family="Helvetica Neue,Arial,sans-serif" font-size="12.5" text-anchor="middle">${out.join('')}</g>`;
}

function light(x, y, c, label) {
  return `<g transform="translate(${x} ${y})"><path d="M3 -3C14 -10 30 -22 38 -20C44 -16 26 -2 5 3Z" fill="${c.magenta}" fill-opacity=".75"/><path d="M0 -7L2 -2L7 -2L3 1L4 6L0 3L-4 6L-3 1L-7 -2L-2 -2Z" fill="${c.ink}"/><text x="-6" y="20" font-size="11">${label}</text></g>`;
}

function buoy(x, y, c, label) {
  return `<g transform="translate(${x} ${y})"><circle r="3.4" fill="none" stroke="${c.magenta}"/><path d="M0 -4L5 -13L0 -22L-5 -13Z" fill="${c.magenta}" fill-opacity=".55" stroke="${c.ink}" stroke-width=".8"/><text x="9" y="-10" font-size="11">${label}</text></g>`;
}

const anchor = (x, y, c, s = 1) =>
  `<path transform="translate(${x} ${y}) scale(${s})" d="M0 -10a3 3 0 1 0 .1 0M0 -4V11M-6 0H6M-9 4C-8 9 -4 11 0 11C4 11 8 9 9 4" fill="none" stroke="${c.magenta}" stroke-width="1.6" stroke-linecap="round"/>`;

function chart(c) {
  const grid = [];
  for (let x = 250; x < W; x += 250) grid.push(`M${x} 0V${H}`);
  for (let y = 250; y < H; y += 250) grid.push(`M0 ${y}H${W}`);
  const contours = [3, 6, 10, 20, 30].map(region);
  const sea = (x, y, size, text, turn = 0, spacing = 1.5) =>
    `<text transform="translate(${x} ${y}) rotate(${turn})" font-size="${size}" letter-spacing="${spacing}">${text}</text>`;
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${H}" width="${W}" height="${H}">
<rect width="${W}" height="${H}" fill="${c.deep}"/>
<path d="${contours[2]}" fill="${c.mid}"/><path d="${contours[0]}" fill="${c.shallow}"/><path d="${region(0.6)}" fill="${c.tidal}"/>
<path d="${contours.join('')}" fill="none" stroke="${c.contour}" stroke-width="1"/>
<path d="${region(0)}" fill="${c.land}" stroke="${c.coast}" stroke-width="1.6"/>
<path d="${region(-6)}${region(-11)}" fill="none" stroke="${c.coast}" stroke-opacity=".4"/>
<path d="${grid.join('')}" stroke="${c.ink}" stroke-opacity=".22" stroke-width="1"/>
${soundings(c)}
${rose(1600, 1050, 165, c)}<g opacity=".62">${rose(1010, 470, 150, c)}</g>
<g font-family="Georgia,Times New Roman,serif" font-style="italic" fill="${c.ink}">
${sea(288, 634, 17, 'Snug')}${sea(280, 654, 17, 'Harbor')}<g fill-opacity=".5">${sea(640, 860, 40, 'Fair Weather Sound', -8, 9)}</g>${sea(1255, 210, 26, 'Halfway Rock Passage', 6, 4)}${sea(1420, 1350, 24, 'Long Reach', -4, 6)}${sea(560, 330, 20, 'Kettle Bight', 12, 3)}</g>
<g font-family="Helvetica Neue,Arial,sans-serif" fill="${c.ink}">
<text x="300" y="560" font-size="13" letter-spacing="1">Lantern Pt</text><text x="1556" y="596" font-size="13" letter-spacing="1">Tern I</text><text x="488" y="1178" font-size="12">Gull I</text>
${light(420, 575, c, 'Fl 4s 52ft 14M')}${light(1604, 640, c, 'Oc R 6s 9M')}${buoy(560, 668, c, 'G “1”')}${buoy(690, 690, c, 'RW “SH” Mo(A)')}${buoy(1480, 780, c, 'R “2”')}
<text x="1240" y="1010" font-size="13" letter-spacing="2" fill="${c.magenta}">SOUNDINGS IN FATHOMS</text><text x="1240" y="1030" font-size="13" letter-spacing="2" fill="${c.magenta}">NOT FOR NAVIGATION</text></g>
${anchor(330, 690, c)}${anchor(560, 1050, c, 1.3)}
<g stroke="${c.pencil}" stroke-opacity=".7" fill="none" stroke-width="1.5" stroke-linecap="round"><path d="M520 660L690 705L1110 930L1490 865L1745 1160"/><path d="M684 699l12 12m0-12l-12 12M1104 924l12 12m0-12l-12 12M1484 859l12 12m0-12l-12 12"/></g>
<g fill="${c.pencil}" font-family="Bradley Hand,Segoe Print,cursive" font-size="16"><text x="700" y="736">0840</text><text x="1122" y="960">1015</text><text x="1500" y="852">1150</text><text transform="translate(850 780) rotate(28)">118° 5.2 kn</text></g>
</svg>
`;
}

// ---------- The table ----------

/** Varnished planks, as a tile that repeats both ways. */
async function wood() {
  const size = 768;
  const planks = Array.from({ length: 6 }, (_, i) => {
    const y = (i * size) / 6;
    const tone = [0, 0.1, 0.04, 0.13, 0.02, 0.08][i];
    return `<rect y="${y}" width="${size}" height="128" fill="#1a0a03" opacity="${tone}"/><rect y="${y}" width="${size}" height="1.5" fill="#120602" opacity=".75"/><rect y="${y + 1.5}" width="${size}" height="1" fill="#d99a63" opacity=".16"/>`;
  });
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}"><defs>
<filter id="g" x="0" y="0" width="100%" height="100%"><feTurbulence type="fractalNoise" baseFrequency="0.0052 0.117" numOctaves="4" seed="11" stitchTiles="stitch"/><feColorMatrix values="0 0 0 0 .1  0 0 0 0 .035  0 0 0 0 .01  1.9 0 0 0 -.62"/></filter>
<filter id="h" x="0" y="0" width="100%" height="100%"><feTurbulence type="fractalNoise" baseFrequency="0.0026 0.026" numOctaves="2" seed="4" stitchTiles="stitch"/><feColorMatrix values="0 0 0 0 .86  0 0 0 0 .45  0 0 0 0 .2  0 1.5 0 0 -.6"/></filter></defs>
<rect width="100%" height="100%" fill="#5b2c17"/><rect width="100%" height="100%" filter="url(#h)" opacity=".5"/><rect width="100%" height="100%" filter="url(#g)"/>${planks.join('')}</svg>`;
  const browser = await chromium.launch();
  const page = await browser.newPage();
  const data = await page.evaluate(
    async ({ svg, size }) => {
      const img = new Image();
      img.src = `data:image/svg+xml,${encodeURIComponent(svg)}`;
      await img.decode();
      const canvas = document.createElement('canvas');
      canvas.width = canvas.height = size;
      canvas.getContext('2d').drawImage(img, 0, 0);
      return canvas.toDataURL('image/webp', 0.8);
    },
    { svg, size },
  );
  await browser.close();
  return Buffer.from(data.split(',')[1], 'base64');
}

const files = Object.entries(PALETTES).map(([name, palette]) => [`${name}.svg`, chart(palette)]);
files.push(['wood.webp', await wood()]);
for (const dir of OUT) for (const [name, data] of files) await writeFile(new URL(name, dir), data);
