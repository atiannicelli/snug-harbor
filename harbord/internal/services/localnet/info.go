package localnet

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"github.com/atiannicelli/snug-harbor/harbord/internal/api"
	"github.com/atiannicelli/snug-harbor/harbord/internal/supervisor"
)

// Address is the IPv4 address the Mac was last told it has, or an invalid address.
func (a *AdGuard) Address() netip.Addr {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.addr
}

// Reporter describes the names and the certificate to the admin API and the portal.
type Reporter struct {
	AdGuard *AdGuard
	Caddy   *Caddy
}

// ServiceInfo is the state of one of the two servers.
type ServiceInfo struct {
	// State is a supervisor state: unavailable (not stowed), stopped, starting, running, unhealthy or failed.
	State  string  `json:"state"`
	Reason *string `json:"reason"`
	Port   int     `json:"port"`
}

// DNSInfo is the DNS server's part of NamesInfo.
type DNSInfo struct {
	ServiceInfo
	// Queries and Blocked count the last 24 hours. They are null while AdGuard Home isn't answering.
	Queries *int `json:"queries"`
	Blocked *int `json:"blocked"`
}

// HTTPSInfo is the HTTPS server's part of NamesInfo.
type HTTPSInfo struct {
	ServiceInfo
	URL         string       `json:"url"`
	Certificate *Certificate `json:"certificate"`
}

// Certificate describes the local certificate authority's root certificate.
type Certificate struct {
	FingerprintSHA256 string    `json:"fingerprint_sha256"`
	Subject           string    `json:"subject"`
	NotBefore         time.Time `json:"not_before"`
	NotAfter          time.Time `json:"not_after"`
}

// NamesInfo is the admin LanNames schema: what the Mac answers to, and whether DNS and HTTPS are up.
type NamesInfo struct {
	Names   []string  `json:"names"`
	Address *string   `json:"address"`
	DNS     DNSInfo   `json:"dns"`
	HTTPS   HTTPSInfo `json:"https"`
}

// Downloads are the paths of the files on the trust page.
type Downloads struct {
	Certificate string `json:"certificate"`
	Profile     string `json:"profile"`
}

// Trust is the portal's Trust schema: what the trust page needs.
type Trust struct {
	// Ready is true once the certificate exists and can be downloaded.
	Ready bool `json:"ready"`
	// Reason says why not: not_installed (Caddy isn't stowed) or starting.
	Reason       *string      `json:"reason"`
	HTTPSURL     string       `json:"https_url"`
	HTTPSRunning bool         `json:"https_running"`
	Names        []string     `json:"names"`
	Certificate  *Certificate `json:"certificate"`
	Downloads    Downloads    `json:"downloads"`
}

func serviceInfo(p *supervisor.Process, port int) ServiceInfo {
	st := p.Status()
	return ServiceInfo{State: st.State, Reason: st.StateReason, Port: port}
}

func certificate(r *Root) *Certificate {
	if r == nil {
		return nil
	}
	return &Certificate{FingerprintSHA256: r.Fingerprint, Subject: r.Subject, NotBefore: r.NotBefore.UTC(), NotAfter: r.NotAfter.UTC()}
}

// httpsURL is the address to open on a device that has installed the certificate. The port is left out for 443.
func (r Reporter) httpsURL() string {
	if p := r.Caddy.cfg.HTTPSPort; p != 443 {
		return "https://" + NameHome + ":" + strconv.Itoa(p) + "/"
	}
	return "https://" + NameHome + "/"
}

// Names reports the DNS and HTTPS servers.
func (r Reporter) Names(ctx context.Context) NamesInfo {
	n := NamesInfo{Names: Names()}
	if a := r.AdGuard.Address(); a.IsValid() {
		s := a.String()
		n.Address = &s
	}
	n.DNS = DNSInfo{ServiceInfo: serviceInfo(r.AdGuard.proc, r.AdGuard.cfg.DNSPort)}
	if n.DNS.State == supervisor.Running {
		sctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if st, err := r.AdGuard.Stats(sctx); err == nil {
			n.DNS.Queries, n.DNS.Blocked = &st.Queries, &st.Blocked
		}
	}
	n.HTTPS = HTTPSInfo{ServiceInfo: serviceInfo(r.Caddy.proc, r.Caddy.cfg.HTTPSPort), URL: r.httpsURL()}
	if root, err := r.Caddy.Root(); err == nil {
		n.HTTPS.Certificate = certificate(root)
	}
	return n
}

// Trust reports what the trust page needs.
func (r Reporter) Trust() Trust {
	t := Trust{Names: Names(), HTTPSURL: r.httpsURL(), Downloads: Downloads{Certificate: TrustPEMPath, Profile: TrustProfilePath}}
	st := r.Caddy.proc.Status()
	t.HTTPSRunning = st.State == supervisor.Running
	root, err := r.Caddy.Root()
	switch {
	case err == nil:
		t.Ready, t.Certificate = true, certificate(root)
	case errors.Is(err, ErrNoRoot) && st.State == supervisor.Unavailable:
		reason := "not_installed"
		t.Reason = &reason
	default:
		reason := "starting"
		t.Reason = &reason
	}
	return t
}

// MountPortal registers GET /trust under prefix, which anyone on the network may read.
func (r Reporter) MountPortal(mux *http.ServeMux, prefix string) {
	mux.HandleFunc("GET "+prefix+"/trust", func(w http.ResponseWriter, _ *http.Request) { api.OK(w, r.Trust()) })
}

// MountAdmin registers GET /lan/names under prefix.
func (r Reporter) MountAdmin(mux *http.ServeMux, prefix string) {
	mux.HandleFunc("GET "+prefix+"/lan/names", func(w http.ResponseWriter, req *http.Request) { api.OK(w, r.Names(req.Context())) })
}
