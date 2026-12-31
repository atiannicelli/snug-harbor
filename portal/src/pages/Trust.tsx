import type { ComponentChildren } from 'preact';
import { api } from '../api/client';
import type { Trust as TrustInfo } from '../api/types';
import type { PageProps } from '../app';
import { ErrorView, Loading } from '../components/States';
import { formatDate } from '../lib/format';
import { useAsync, useDocumentTitle } from '../lib/hooks';
import { detectPlatform, type Platform } from '../lib/platform';

const CERT_FILE = 'SnugHarbor-Local-CA.crt';

function Steps({ children }: { children: ComponentChildren }) {
  return <ol class="steps">{children}</ol>;
}

function Platforms({ info, current }: { info: TrustInfo; current: Platform }) {
  const open = (p: Platform) => (current === p ? true : undefined);
  const name = info.certificate?.subject ?? 'Snug Harbor Local Root CA';
  return (
    <section class="section" aria-labelledby="install-steps">
      <h2 id="install-steps">Install it on each device</h2>

      <details class="card platform" open={open('ios')}>
        <summary>iPhone and iPad</summary>
        <Steps>
          <li>
            Open this page in <strong>Safari</strong>. Other browsers can't install profiles.
          </li>
          <li>
            Tap <strong>Download profile for iPhone and iPad</strong> above, then <strong>Allow</strong>, then{' '}
            <strong>Close</strong>.
          </li>
          <li>
            Open <strong>Settings</strong>. Tap <strong>Profile Downloaded</strong> near the top (or{' '}
            <strong>General</strong> › <strong>VPN &amp; Device Management</strong>), choose{' '}
            <strong>Snug Harbor Local CA</strong>, then tap <strong>Install</strong> and enter your passcode. iOS warns that
            the profile is not signed; that is expected.
          </li>
          <li>
            Go to <strong>Settings</strong> › <strong>General</strong> › <strong>About</strong> ›{' '}
            <strong>Certificate Trust Settings</strong> and turn on <strong>{name}</strong>. Without this last step Safari
            still shows the warning.
          </li>
        </Steps>
      </details>

      <details class="card platform" open={open('mac')}>
        <summary>Mac</summary>
        <Steps>
          <li>
            Tap <strong>Download certificate</strong> above. It saves <span class="mono">{CERT_FILE}</span> in Downloads.
          </li>
          <li>
            Double-click it. <strong>Keychain Access</strong> opens. Choose the <strong>System</strong> keychain and click{' '}
            <strong>Add</strong>.
          </li>
          <li>
            In Keychain Access, open <strong>Certificates</strong>, double-click <strong>{name}</strong>, expand{' '}
            <strong>Trust</strong> and set <strong>When using this certificate</strong> to <strong>Always Trust</strong>.
            Close the window and enter your password.
          </li>
        </Steps>
        <p class="small">
          Or in Terminal:{' '}
          <span class="mono">
            sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain ~/Downloads/{CERT_FILE}
          </span>
        </p>
      </details>

      <details class="card platform" open={open('android')}>
        <summary>Android phone or tablet</summary>
        <Steps>
          <li>
            Tap <strong>Download certificate</strong> above.
          </li>
          <li>
            Open <strong>Settings</strong> and search for <strong>CA certificate</strong>. It is usually under{' '}
            <strong>Security &amp; privacy</strong> › <strong>More security &amp; privacy</strong> ›{' '}
            <strong>Encryption &amp; credentials</strong> › <strong>Install a certificate</strong> ›{' '}
            <strong>CA certificate</strong>.
          </li>
          <li>
            Tap <strong>Install anyway</strong> and choose <span class="mono">{CERT_FILE}</span> from Downloads.
          </li>
        </Steps>
        <p class="small">
          Android then shows a "network may be monitored" notice. That is normal for any certificate you add. Chrome and
          most browsers trust it; some apps ignore certificates you add yourself.
        </p>
      </details>

      <details class="card platform" open={open('windows')}>
        <summary>Windows</summary>
        <Steps>
          <li>
            Tap <strong>Download certificate</strong> above and double-click <span class="mono">{CERT_FILE}</span>.
          </li>
          <li>
            Click <strong>Install Certificate…</strong>, choose <strong>Local Machine</strong> and <strong>Next</strong>.
          </li>
          <li>
            Choose <strong>Place all certificates in the following store</strong>, click <strong>Browse</strong>, pick{' '}
            <strong>Trusted Root Certification Authorities</strong>, then <strong>Next</strong> and <strong>Finish</strong>.
            Answer <strong>Yes</strong> to the security warning.
          </li>
        </Steps>
        <p class="small">
          Or in PowerShell as administrator:{' '}
          <span class="mono">
            Import-Certificate -FilePath .\Downloads\{CERT_FILE} -CertStoreLocation Cert:\LocalMachine\Root
          </span>
        </p>
      </details>

      <details class="card platform">
        <summary>Firefox, Android TV and other devices</summary>
        <p>
          <strong>Firefox</strong> keeps its own list on Mac, Windows and Linux. Open <strong>Settings</strong> ›{' '}
          <strong>Privacy &amp; Security</strong> › <strong>View Certificates</strong> › <strong>Authorities</strong> ›{' '}
          <strong>Import</strong>, choose the downloaded file and tick <strong>Trust this CA to identify websites</strong>.
        </p>
        <p>
          <strong>Android TV and Google TV</strong> have no place to install a certificate. Open{' '}
          <span class="mono">snugharbor.home.arpa</span> there with <span class="mono">http</span> in front, not{' '}
          <span class="mono">https</span>; it works the same, without the padlock. The Jellyfin and Immich apps already
          use plain addresses and need nothing.
        </p>
      </details>
    </section>
  );
}

function Ready({ info }: { info: TrustInfo }) {
  const current = detectPlatform(navigator.userAgent, navigator.maxTouchPoints);
  const secure = location.protocol === 'https:';
  const cert = info.certificate;
  return (
    <>
      {secure && (
        <p class="state state-ok" role="status">
          This page is already open over HTTPS, so this device trusts the certificate.
        </p>
      )}
      <section class="section card" aria-labelledby="download">
        <h2 id="download">Download</h2>
        <div class="actions">
          <a class="button" href={info.downloads.profile}>
            Download profile for iPhone and iPad
          </a>
          <a class="button button-secondary" href={info.downloads.certificate} download={CERT_FILE}>
            Download certificate
          </a>
        </div>
        <p class="small">
          Use the profile on iPhone and iPad. Use the certificate everywhere else. Both are the same public certificate and
          contain no password or key.
        </p>
        {cert && (
          <dl class="facts">
            <dt>Fingerprint (SHA-256)</dt>
            <dd class="mono">{cert.fingerprint_sha256}</dd>
            <dt>Valid until</dt>
            <dd>{formatDate(cert.not_after)}</dd>
          </dl>
        )}
        <p class="small">
          Only install a certificate you downloaded from your own Snug Harbor, and never one from a page you don't
          recognise. This certificate is limited to local names — addresses ending in <span class="mono">.local</span> or{' '}
          <span class="mono">.home.arpa</span>, and private network addresses — so it cannot vouch for public websites
          such as your bank. The Snug Harbor app on the Mac shows the same fingerprint; compare them if you want to be
          sure.
        </p>
        <p class="small">
          Installed a Snug Harbor certificate before? This one replaces it, and the old one no longer works: install
          this certificate on each device again (on iPhone and iPad, turn trust on for it again in Certificate Trust
          Settings), then remove the old one — look for <strong>Caddy Local Authority</strong> in the device's
          certificate or profile settings. Until you do, that device shows a warning again.
        </p>
      </section>

      <Platforms info={info} current={current} />

      <section class="section card" aria-labelledby="check">
        <h2 id="check">Check it worked</h2>
        <p>
          Open <a href={info.https_url}>{info.https_url}</a>. You should see a padlock and no warning. If you still see one,
          check that you finished the last step for your device.
        </p>
        <p class="small">
          With HTTPS a browser can share this device's location with the map, so <strong>Find me</strong> works on phones
          and laptops. If you don't install the certificate, the plain <span class="mono">harbor.local</span> address
          keeps working over <span class="mono">http</span>.
        </p>
      </section>
    </>
  );
}

const WAITING: Record<string, { title: string; text: string }> = {
  not_installed: {
    title: "Secure connections aren't set up on this Mac",
    text: 'Ask whoever looks after Snug Harbor to stow "Secure local web address (Caddy)" in the Snug Harbor app.',
  },
  starting: {
    title: 'The certificate is still being made',
    text: 'This takes a few seconds after sharing turns on. Try again in a minute.',
  },
};

export function Trust(_: PageProps) {
  useDocumentTitle('Secure connection');
  const { data, error, reload } = useAsync((signal) => api.trust(signal), []);

  let body;
  if (error !== undefined) body = <ErrorView error={error} retry={reload} />;
  else if (!data) body = <Loading />;
  else if (!data.ready) {
    const waiting = WAITING[data.reason ?? 'starting'] ?? WAITING.starting!;
    body = (
      <div class="state state-unavailable">
        <div>
          <strong>{waiting.title}</strong>
          <p>{waiting.text}</p>
          <button type="button" class="button button-secondary button-small" onClick={reload}>
            Check again
          </button>
        </div>
      </div>
    );
  } else body = <Ready info={data} />;

  return (
    <>
      <div class="page-header">
        <h1>Secure connection</h1>
        <p>
          Snug Harbor can be opened over HTTPS at <span class="mono">snugharbor.home.arpa</span>, with no internet needed. Because the Mac makes its own certificate, each device has to be told once to trust it. Until then, the
          browser shows a warning. This page is served on the plain address so it works before you have done that.
        </p>
      </div>
      {body}
    </>
  );
}
