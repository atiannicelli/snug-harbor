import { useState } from 'preact/hooks';
import type { Section, SectionId, Status } from '../api/types';
import type { PageProps } from '../app';
import { Barometer } from '../components/Barometer';
import { Icon, type IconName } from '../components/Icon';
import { QrCode } from '../components/QrCode';
import { ErrorView, Loading } from '../components/States';
import { formatDateTime } from '../lib/format';
import { useDocumentTitle } from '../lib/hooks';
import { appLink, href, navigate } from '../router';
import { useStatus } from '../status';

/** What each section is for, in the words of someone who wants to use it. Sources is credits, so it gets a link instead. */
const ACTIVITIES: Partial<Record<SectionId, { icon: IconName; action: string; blurb: string }>> = {
  library: { icon: 'library', action: 'Look something up', blurb: 'encyclopedias, manuals and guides' },
  maps: { icon: 'map', action: 'Find a place', blurb: 'streets, addresses and nearby help' },
  ask: { icon: 'ask', action: 'Ask a question', blurb: 'answers from the AI at home' },
  media: { icon: 'play', action: 'Watch or listen', blurb: 'films, TV, music and audiobooks' },
  photos: { icon: 'image', action: 'See the family photos', blurb: 'albums and phone backups' },
  learn: { icon: 'spark', action: 'Take a course', blurb: 'lessons and exercises' },
  files: { icon: 'files', action: 'Open a textbook', blurb: 'textbooks and other downloads' },
  apps: { icon: 'download', action: 'Get offline apps', blurb: 'for phones and laptops' },
  tools: { icon: 'tool', action: 'Work something out', blurb: 'calculators and reference tools' },
};

const ORDER = Object.keys(ACTIVITIES) as SectionId[];

function Hero({ status }: { status: Status }) {
  const { state } = status.connectivity;
  const online = state === 'online' || state === 'degraded';
  return (
    <section class="hero" data-state={state} aria-labelledby="hero-title">
      <Barometer state={state} />
      <div>
        <h1 id="hero-title">{online ? 'The internet is up' : 'The internet is down'}</h1>
        <p>
          {online
            ? 'Everything here is kept at home, so it keeps working if the internet goes down.'
            : `Since ${formatDateTime(status.connectivity.since)}. Everything below still works.`}
        </p>
      </div>
    </section>
  );
}

function HomeSearch() {
  const [q, setQ] = useState('');
  return (
    <form
      class="home-search search-row"
      role="search"
      onSubmit={(e) => {
        e.preventDefault();
        if (q.trim()) navigate('/search', { q: q.trim() });
      }}
    >
      <label class="search-field">
        <span class="visually-hidden">Search the library, maps and documents</span>
        <Icon name="search" size={18} />
        <input
          type="search"
          placeholder="Search the library, maps and documents"
          value={q}
          enterKeyHint="search"
          onInput={(e) => setQ(e.currentTarget.value)}
        />
      </label>
      <button class="button" type="submit">
        Search
      </button>
    </form>
  );
}

function ActivityTile({ section }: { section: Section }) {
  const { icon, action, blurb } = ACTIVITIES[section.id]!;
  return (
    <a class="tile" href={appLink(section.path)}>
      <span class="porthole">
        <Icon name={icon} size={26} />
      </span>
      <span class="tile-body">
        <span class="tile-title">{action}</span>
        <span class="muted small">
          <span class="tile-section">{section.title}</span>: {blurb}
        </span>
      </span>
    </a>
  );
}

/** Prefers an address with an IP for the QR code, because some phones can't resolve `.local` names. */
export function qrUrl(urls: string[]): string | undefined {
  return urls.find((u) => /^https?:\/\/\d{1,3}(\.\d{1,3}){3}(:\d+)?(\/|$)/.test(u)) ?? urls[0];
}

function Share({ status }: { status: Status }) {
  const target = qrUrl(status.urls);
  return (
    <section class="section card" aria-labelledby="share-title">
      <h2 id="share-title">Open Snug Harbor on another device</h2>
      <div class="share">
        {target && <QrCode text={target} label={`QR code for ${target}`} />}
        <div>
          <p>On a phone, tablet or laptop on this Wi-Fi network, open:</p>
          <ul>
            {status.urls.map((url) => (
              <li key={url}>
                <span class="mono">{url}</span>
              </li>
            ))}
          </ul>
          <p class="small muted">If a name ending in .local doesn't open, use the number address or scan the code.</p>
        </div>
      </div>
    </section>
  );
}

export function Home(_: PageProps) {
  useDocumentTitle('');
  const { status, sections, error, reload } = useStatus();

  if (!status || !sections) {
    if (error) return <ErrorView error={error} retry={reload} title="Can't reach Snug Harbor" />;
    return <Loading />;
  }
  const activities = sections
    .filter((s) => s.available && ACTIVITIES[s.id])
    .sort((a, b) => ORDER.indexOf(a.id) - ORDER.indexOf(b.id));
  return (
    <>
      <Hero status={status} />
      <HomeSearch />
      {activities.length > 0 && (
        <section class="section" aria-labelledby="sections-title">
          <h2 id="sections-title">What would you like to do?</h2>
          <div class="tiles">
            {activities.map((s) => (
              <ActivityTile key={s.id} section={s} />
            ))}
          </div>
        </section>
      )}
      <Share status={status} />
      {sections.some((s) => s.id === 'sources' && s.available) && (
        <p class="small muted section">
          The library and maps come from open publishers. <a href={href('/sources')}>See who made them</a>.
        </p>
      )}
    </>
  );
}
