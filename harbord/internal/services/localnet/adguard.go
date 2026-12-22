package localnet

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/atiannicelli/snug-harbor/harbord/internal/config"
	"github.com/atiannicelli/snug-harbor/harbord/internal/core"
	"github.com/atiannicelli/snug-harbor/harbord/internal/supervisor"
)

// AdGuardID is the manifest serve.service and admin ServiceId of AdGuard Home.
const AdGuardID = "adguard"

// adguardSchema is the AdGuard Home config schema version the rendered file is written for. AdGuard Home migrates
// older files and writes the file itself, so a newer release still reads this one.
const adguardSchema = 35

const (
	reasonSharingOff = "Sharing is off"
	reasonNoAddress  = "No network address"
)

// upstreams answer names that aren't local. They are plain IP addresses so no bootstrap lookup is needed.
var upstreams = []string{"1.1.1.1", "9.9.9.9"}

// privateClients are the only clients that may ask AdGuard Home: loopback and private-use ranges. The router's NAT
// keeps the internet out, and this keeps the Mac from being an open resolver if that ever changes.
var privateClients = []string{
	"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "::1/128", "fe80::/10", "fc00::/7",
}

// blocklist is AdGuard's default DNS filter. The list is downloaded when there's internet and cached on disk, so
// blocking and the local names keep working through an outage.
const (
	blocklistURL  = "https://adguardteam.github.io/HostlistsRegistry/assets/filter_1.txt"
	blocklistName = "AdGuard DNS filter"
)

// AdGuardConfig is what the rendered AdGuard Home config depends on.
type AdGuardConfig struct {
	// WebAddr is the loopback host:port of AdGuard Home's web UI and API.
	WebAddr string
	// DNSPort is the port to serve DNS on, on every interface.
	DNSPort int
	// Answer is the Mac's IPv4 address, the answer for every name.
	Answer netip.Addr
	// Names are the host names that resolve to Answer. Default Names().
	Names []string
}

type agh struct {
	HTTP       aghHTTP      `yaml:"http"`
	Users      []string     `yaml:"users"`
	DNS        aghDNS       `yaml:"dns"`
	Filters    []aghFilter  `yaml:"filters"`
	Filtering  aghFiltering `yaml:"filtering"`
	Clients    aghClients   `yaml:"clients"`
	QueryLog   aghLog       `yaml:"querylog"`
	Statistics aghStats     `yaml:"statistics"`
	Schema     int          `yaml:"schema_version"`
	DHCP       aghDHCPOff   `yaml:"dhcp"`
	TLS        aghTLSOff    `yaml:"tls"`
	Log        aghLogging   `yaml:"log"`
}

type aghHTTP struct {
	Address string `yaml:"address"`
}

type aghDNS struct {
	BindHosts         []string `yaml:"bind_hosts"`
	Port              int      `yaml:"port"`
	Ratelimit         int      `yaml:"ratelimit"`
	Upstream          []string `yaml:"upstream_dns"`
	Bootstrap         []string `yaml:"bootstrap_dns"`
	AllowedClients    []string `yaml:"allowed_clients"`
	PrivatePTR        bool     `yaml:"use_private_ptr_resolvers"`
	CacheEnabled      bool     `yaml:"cache_enabled"`
	CacheSize         int      `yaml:"cache_size"`
	CacheOptimistic   bool     `yaml:"cache_optimistic"`
	EnableDNSSEC      bool     `yaml:"enable_dnssec"`
	RefuseAny         bool     `yaml:"refuse_any"`
	HostsFileEnabled  bool     `yaml:"hostsfile_enabled"`
	UpstreamTimeout   string   `yaml:"upstream_timeout"`
	LocalPTRUpstreams []string `yaml:"local_ptr_upstreams"`
}

type aghFilter struct {
	Enabled bool   `yaml:"enabled"`
	URL     string `yaml:"url"`
	Name    string `yaml:"name"`
	ID      int    `yaml:"id"`
}

type aghFiltering struct {
	ProtectionEnabled bool         `yaml:"protection_enabled"`
	FilteringEnabled  bool         `yaml:"filtering_enabled"`
	RewritesEnabled   bool         `yaml:"rewrites_enabled"`
	Rewrites          []aghRewrite `yaml:"rewrites"`
	UpdateHours       int          `yaml:"filters_update_interval"`
}

type aghRewrite struct {
	Domain  string `yaml:"domain"`
	Answer  string `yaml:"answer"`
	Enabled bool   `yaml:"enabled"`
}

// aghClients turns off the lookups that would send LAN addresses to the internet (WHOIS) or ask the router about
// every client (reverse DNS).
type aghClients struct {
	RuntimeSources aghSources `yaml:"runtime_sources"`
}

type aghSources struct {
	ARP   bool `yaml:"arp"`
	DHCP  bool `yaml:"dhcp"`
	Hosts bool `yaml:"hosts"`
	RDNS  bool `yaml:"rdns"`
	WHOIS bool `yaml:"whois"`
}

type aghLog struct {
	Enabled     bool   `yaml:"enabled"`
	FileEnabled bool   `yaml:"file_enabled"`
	Interval    string `yaml:"interval"`
}

type aghStats struct {
	Enabled  bool   `yaml:"enabled"`
	Interval string `yaml:"interval"`
}

type aghDHCPOff struct {
	Enabled bool `yaml:"enabled"`
}

type aghTLSOff struct {
	Enabled bool `yaml:"enabled"`
}

type aghLogging struct {
	File    string `yaml:"file"`
	Enabled bool   `yaml:"enabled"`
}

// RenderAdGuard returns the AdGuard Home config: DNS on every interface for private clients, local names answered
// with c.Answer, ad blocking from the default list and a day of history.
func RenderAdGuard(c AdGuardConfig) ([]byte, error) {
	if !c.Answer.Is4() {
		return nil, fmt.Errorf("localnet: the answer must be an IPv4 address, got %q", c.Answer)
	}
	if c.DNSPort < 1 || c.DNSPort > 65535 {
		return nil, fmt.Errorf("localnet: invalid DNS port %d", c.DNSPort)
	}
	if _, err := netip.ParseAddrPort(c.WebAddr); err != nil {
		return nil, fmt.Errorf("localnet: invalid web address %q: %w", c.WebAddr, err)
	}
	var rewrites []aghRewrite
	for _, n := range hostList(c.Names...) {
		rewrites = append(rewrites, aghRewrite{Domain: n, Answer: c.Answer.String(), Enabled: true})
	}
	cfg := agh{
		HTTP:  aghHTTP{Address: c.WebAddr},
		Users: []string{},
		DNS: aghDNS{
			BindHosts: []string{"0.0.0.0"}, Port: c.DNSPort,
			// The router may forward every device's query from one address, so a per-client limit would cut the whole
			// house off.
			Ratelimit: 0, Upstream: upstreams, Bootstrap: upstreams, AllowedClients: privateClients,
			CacheEnabled: true, CacheSize: 4 << 20,
			// Serve a cached answer past its expiry while the upstream is slow or down, so names keep resolving in an
			// outage.
			CacheOptimistic: true, RefuseAny: true, HostsFileEnabled: true, UpstreamTimeout: "5s",
			LocalPTRUpstreams: []string{},
		},
		Filters: []aghFilter{{Enabled: true, URL: blocklistURL, Name: blocklistName, ID: 1}},
		Filtering: aghFiltering{
			ProtectionEnabled: true, FilteringEnabled: true, RewritesEnabled: true, Rewrites: rewrites, UpdateHours: 24,
		},
		Clients:    aghClients{RuntimeSources: aghSources{ARP: true, Hosts: true}},
		QueryLog:   aghLog{Enabled: true, FileEnabled: true, Interval: "24h"},
		Statistics: aghStats{Enabled: true, Interval: "24h"},
		Schema:     adguardSchema,
	}
	return yaml.Marshal(cfg)
}

// AdGuardOptions configure the AdGuard Home service.
type AdGuardOptions struct {
	Config     *config.Config
	Supervisor *supervisor.Supervisor
	Log        *slog.Logger
}

// AdGuard runs the stowed AdGuard Home runtime. It is a core.Service for the runtime entry and a Follower.
type AdGuard struct {
	cfg    *config.Config
	proc   *supervisor.Process
	log    *slog.Logger
	client *http.Client

	mu      sync.Mutex
	runtime *runtimeEntry
	sharing bool
	addr    netip.Addr
	// written is the hash of the config this process last wrote, so a file AdGuard Home has since expanded with its
	// own defaults isn't rewritten for nothing.
	written string
}

var (
	_ core.Service = (*AdGuard)(nil)
	_ Follower     = (*AdGuard)(nil)
)

// NewAdGuard returns the service and registers adguard with the supervisor.
func NewAdGuard(o AdGuardOptions) *AdGuard {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	a := &AdGuard{
		cfg:    o.Config,
		log:    o.Log.With("service", AdGuardID),
		client: &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}},
	}
	a.proc = o.Supervisor.Register(supervisor.Info{
		ID: AdGuardID, Title: "AdGuard Home", Phase: "mvp", Port: o.Config.DNSPort,
	})
	return a
}

// ID implements core.Service.
func (a *AdGuard) ID() string { return AdGuardID }

// Process returns the supervised AdGuard Home process.
func (a *AdGuard) Process() *supervisor.Process { return a.proc }

// Activate implements core.Service: the runtime entry sets the binary.
func (a *AdGuard) Activate(ctx context.Context, sv core.Served) error {
	if sv.Entry == nil {
		return fmt.Errorf("adguard: activate without an entry: %w", core.ErrFormat)
	}
	bin, err := findBinary(sv.Dir, "AdGuardHome")
	if err != nil {
		return err
	}
	rt := &runtimeEntry{storeID: sv.Entry.ID, dir: sv.Dir, binary: bin}
	if sv.Entry.Version != nil {
		rt.version = *sv.Entry.Version
	}
	a.mu.Lock()
	a.runtime = rt
	a.mu.Unlock()
	a.apply()
	return nil
}

// Deactivate implements core.Service.
func (a *AdGuard) Deactivate(_ context.Context, sv core.Served) error {
	if sv.Entry == nil {
		return nil
	}
	a.mu.Lock()
	if a.runtime != nil && a.runtime.storeID == sv.Entry.ID && (sv.Dir == "" || sv.Dir == a.runtime.dir) {
		a.runtime = nil
	}
	a.mu.Unlock()
	a.apply()
	return nil
}

// Health implements core.Service: the binary is there, and while wanted, AdGuard Home answers.
func (a *AdGuard) Health(ctx context.Context, _ core.Served) error {
	a.mu.Lock()
	rt, wanted := a.runtime, a.sharing && a.addr.IsValid()
	a.mu.Unlock()
	if rt == nil {
		return fmt.Errorf("adguard: runtime not active: %w", core.ErrNotFound)
	}
	if _, err := os.Stat(rt.binary); err != nil {
		return fmt.Errorf("adguard: %w", err)
	}
	if !wanted {
		return nil
	}
	wctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return a.proc.WaitRunning(wctx)
}

// Follow implements Follower.
func (a *AdGuard) Follow(sharing bool, addr netip.Addr) {
	a.mu.Lock()
	a.sharing, a.addr = sharing, addr
	a.mu.Unlock()
	a.apply()
}

// apply writes the config and tells the supervisor how to run AdGuard Home and whether it should run.
func (a *AdGuard) apply() {
	a.mu.Lock()
	rt, sharing, addr := a.runtime, a.sharing, a.addr
	a.mu.Unlock()
	if rt == nil {
		a.proc.SetSpec(nil, "")
		return
	}
	if !sharing || !addr.IsValid() {
		reason := reasonSharingOff
		if sharing {
			reason = reasonNoAddress
		}
		a.proc.SetSpec(&supervisor.Spec{Binary: rt.binary, Version: rt.version, Dir: a.cfg.AdGuardDir()}, "")
		a.proc.Want(false, reason)
		return
	}
	dir := a.cfg.AdGuardDir()
	body, err := RenderAdGuard(AdGuardConfig{WebAddr: a.cfg.AdGuardAddr(), DNSPort: a.cfg.DNSPort, Answer: addr})
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:8])
	path := filepath.Join(dir, "AdGuardHome.yaml")
	if err == nil && !a.alreadyWritten(hash, path) {
		err = writeFile(path, body)
		if err == nil {
			a.mu.Lock()
			a.written = hash
			a.mu.Unlock()
		}
	}
	if err != nil {
		a.log.Error("adguard: write config", "err", err)
		a.proc.SetSpec(nil, "Can't write its config")
		return
	}
	a.proc.SetSpec(&supervisor.Spec{
		Binary: rt.binary,
		Args:   []string{"--work-dir", dir, "--config", filepath.Join(dir, "AdGuardHome.yaml"), "--no-check-update"},
		// The hash restarts AdGuard Home when the config changes, because it reads the file only at start.
		Env:     []string{"HOME=" + dir, "SNUG_HARBOR_CONFIG=" + hash},
		Dir:     dir,
		Version: rt.version,
		Probe:   supervisor.HTTPProbe(a.client, "http://"+a.cfg.AdGuardAddr()+"/control/status"),
	}, "")
	a.proc.Want(true, "")
}

// Stats are AdGuard Home's counters for the last day.
type Stats struct {
	Queries int `json:"queries"`
	Blocked int `json:"blocked"`
}

// Stats reads today's counters from AdGuard Home's API.
func (a *AdGuard) Stats(ctx context.Context) (Stats, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+a.cfg.AdGuardAddr()+"/control/stats", nil)
	if err != nil {
		return Stats{}, err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return Stats{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Stats{}, fmt.Errorf("adguard: stats: %s", strconv.Itoa(resp.StatusCode))
	}
	var v struct {
		Queries int `json:"num_dns_queries"`
		Blocked int `json:"num_blocked_filtering"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		return Stats{}, fmt.Errorf("adguard: stats: %w", err)
	}
	return Stats{Queries: v.Queries, Blocked: v.Blocked}, nil
}

func (a *AdGuard) alreadyWritten(hash, path string) bool {
	a.mu.Lock()
	same := a.written == hash
	a.mu.Unlock()
	if !same {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

// writeFile writes body atomically and creates the folder.
func writeFile(path string, body []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
