import type { Status } from '../api/types';

const TICKS = Array.from({ length: 31 }, (_, i) => -120 + i * 8);

function point(radius: number, degrees: number): string {
  const a = ((degrees - 90) * Math.PI) / 180;
  return `${(60 + radius * Math.cos(a)).toFixed(1)} ${(60 + radius * Math.sin(a)).toFixed(1)}`;
}

/** A brass barometer that reads the internet connection: fair, change or stormy. The words beside it say the same. */
export function Barometer({ state }: { state: Status['connectivity']['state'] }) {
  return (
    <svg class="barometer" data-state={state} viewBox="0 0 120 120" aria-hidden="true" focusable="false">
      <defs>
        <linearGradient id="barometer-brass" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stop-color="#f3dc9c" />
          <stop offset="0.35" stop-color="#b98a3c" />
          <stop offset="0.6" stop-color="#e6c57a" />
          <stop offset="1" stop-color="#7d5620" />
        </linearGradient>
        <path id="barometer-stormy" d={`M${point(32, -112)}A32 32 0 0 1 ${point(32, -28)}`} />
        <path id="barometer-fair" d={`M${point(32, 28)}A32 32 0 0 1 ${point(32, 112)}`} />
      </defs>
      <circle cx="60" cy="60" r="58" fill="url(#barometer-brass)" />
      <circle cx="60" cy="60" r="50" class="barometer-rim" />
      <circle cx="60" cy="60" r="48.5" class="barometer-face" />
      <path
        class="barometer-ticks"
        d={TICKS.map((a, i) => `M${point(46, a)}L${point(i % 5 === 0 ? 38.5 : 42, a)}`).join('')}
      />
      <g class="barometer-words">
        <text>
          <textPath href="#barometer-stormy" startOffset="50%">
            STORMY
          </textPath>
        </text>
        <text>
          <textPath href="#barometer-fair" startOffset="50%">
            FAIR
          </textPath>
        </text>
      </g>
      <g class="barometer-needle">
        <path d="M60 17L62.4 60L61.4 78H58.6L57.6 60Z" />
        <circle cx="60" cy="81" r="4.2" />
      </g>
      <circle cx="60" cy="60" r="5" fill="url(#barometer-brass)" />
    </svg>
  );
}
