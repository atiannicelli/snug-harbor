/**
 * The navigator's table behind every page: a chart spread from edge to edge, with dividers and a parallel rule lying on
 * it. `bare` leaves the instruments out, for pages that fill the screen.
 */
export function ChartTable({ bare }: { bare: boolean }) {
  return (
    <div class="table" aria-hidden="true">
      <div class="table-chart" />
      {!bare && <Instruments />}
    </div>
  );
}

function Instruments() {
  return (
    <>
      <svg class="table-dividers" viewBox="0 0 120 330" focusable="false">
        <defs>
          <linearGradient id="table-brass" x1="0" x2="1">
            <stop offset="0" stop-color="#8a6126" />
            <stop offset="0.4" stop-color="#f0d692" />
            <stop offset="1" stop-color="#94692b" />
          </linearGradient>
          <linearGradient id="table-steel" x1="0" x2="1">
            <stop offset="0" stop-color="#6d767c" />
            <stop offset="0.5" stop-color="#eef2f3" />
            <stop offset="1" stop-color="#7a848a" />
          </linearGradient>
        </defs>
        <g transform="rotate(13 60 34)">
          <path d="M53 34H67L64 215H56Z" fill="url(#table-brass)" />
          <path d="M57 215H63L60.4 318Z" fill="url(#table-steel)" />
        </g>
        <g transform="rotate(-13 60 34)">
          <path d="M53 34H67L64 215H56Z" fill="url(#table-brass)" />
          <path d="M57 215H63L60.4 318Z" fill="url(#table-steel)" />
        </g>
        <circle cx="60" cy="34" r="17" fill="url(#table-brass)" stroke="#6b481a" />
        <circle cx="60" cy="34" r="6" fill="#7b5521" />
        <path d="M56 6h8v14h-8z" fill="url(#table-brass)" stroke="#6b481a" stroke-width=".6" />
      </svg>
      <svg class="table-rule" viewBox="0 0 420 120" focusable="false">
        <g fill="#1f1713" stroke="#000" stroke-opacity=".5">
          <rect x="4" y="8" width="380" height="38" rx="3" />
          <rect x="34" y="70" width="380" height="38" rx="3" />
        </g>
        <path
          d={Array.from({ length: 37 }, (_, i) => `M${14 + i * 10} 8v${i % 5 ? 6 : 11}M${44 + i * 10} 108v-${i % 5 ? 6 : 11}`).join('')}
          stroke="#e9dfc9"
          stroke-opacity=".75"
        />
        <g stroke="url(#table-brass)" stroke-width="11" stroke-linecap="round">
          <path d="M72 28L104.1 89M300 28L332.1 89" />
        </g>
        <g fill="#7b5521">
          <circle cx="72" cy="28" r="3" />
          <circle cx="104" cy="89" r="3" />
          <circle cx="300" cy="28" r="3" />
          <circle cx="332" cy="89" r="3" />
        </g>
      </svg>
    </>
  );
}
