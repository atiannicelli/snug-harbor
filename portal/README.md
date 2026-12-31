# Snug Harbor portal

The web app people on the home network open at `http://harbor.local`. It is a static Preact single-page app that talks only to the harbord gateway through the portal API in [`api/portal.openapi.yaml`](../api/portal.openapi.yaml).

## Develop

```sh
npm ci
npm run dev          # http://localhost:5173 against the built-in mock API
HARBOR_TARGET=http://harbor.local npm run dev   # against a running harbord instead
```

The mock in `mock/` implements the whole portal API with fixtures, synthetic PMTiles for Burlington, Vermont, and a scripted Ask stream. `POST /__mock/state` with `{ "reset": true, "connectivity": "online", "askAvailable": false, "uploadsAllowed": false }` changes what it reports. In Ask, questions about the cold or water get scripted answers with citations, "slow" slows the stream down and "fail" makes it fail.

After changing the contract, run `npm run gen:api` to regenerate `src/api/schema.d.ts`.

## Look

The portal is a boat's chart table: wood rails with brass fittings, a chart spread from edge to edge, and content on paper laid over it. Dark mode uses the night colours of a ship's chart display.

- Colours, brass and wood are custom properties at the top of `src/styles.css`. Text that sits straight on the chart relies on `--veil`, which fades the chart behind the text column, and `--halo`. Put anything longer than a line or two on a `.card`.
- `npm run gen:art` redraws the chart in both palettes and the wood, for the portal (`src/art/`) and the website (`../site/images/`). The chart is made up, so don't navigate by it.
- `npm run gen:shots` retakes the portal screenshots on the website and in the README. Run it after changing how the portal looks.
- `Barometer` on the home page shows the connection as fair, change or stormy. It's decoration; the heading beside it says the same in words.

## Build

```sh
npm run build
```

This writes the static site to `dist/`, which harbord embeds and serves from the gateway root. The build then runs `scripts/check-offline.mjs`, which fails if anything in `dist/` refers to another host. Fonts, glyphs, map icons and styles are all bundled, so the portal works with no internet connection.

## Test

```sh
npm run lint
npm run typecheck
npm test                                     # unit tests, including the mock against the contract
npx playwright install --only-shell chromium
npm run e2e                                  # desktop and phone end-to-end tests against the mock
```

The end-to-end tests fail on any console error, CSP violation or request to another host, and run axe accessibility checks on each section.
