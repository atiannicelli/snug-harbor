package localnet

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/atiannicelli/snug-harbor/harbord/internal/config"
	"github.com/atiannicelli/snug-harbor/harbord/internal/core"
	"github.com/atiannicelli/snug-harbor/harbord/internal/supervisor"
)

// CaddyID is the manifest serve.service and admin ServiceId of Caddy.
const CaddyID = "caddy"

// ErrNoRoot means harbord hasn't created the local certificate authority yet. It does that the first time the
// Caddy runtime is active.
var ErrNoRoot = errors.New("localnet: the local certificate authority doesn't exist yet")

// CaddyConfig is what the rendered Caddyfile depends on.
type CaddyConfig struct {
	// StorageDir holds Caddy's data, including its cached site certificates.
	StorageDir string
	// CADir holds harbord's name-constrained root and intermediate (see ca.go), which Caddy is handed in the
	// pki block. It is required: without it Caddy would make its own unconstrained authority.
	CADir string
	// HTTPSPort is the port to serve HTTPS on, on every interface.
	HTTPSPort int
	// FrontAddr is the gateway's loopback host:port that trusts the client address Caddy passes on.
	FrontAddr string
	// Names are the host names the certificate covers. Default Names().
	Names []string
	// IPs are IP addresses the certificate covers, so https://192.168.1.20 works as well.
	IPs []netip.Addr
}

// RenderCaddyfile returns the Caddyfile: one HTTPS site for every name and address, signed by harbord's
// name-constrained local certificate authority and proxied to the gateway's front listener.
//
// Caddy never touches port 80 (the gateway owns it) and never installs the root certificate in the system keychain
// (it runs as the service user and couldn't); users install it from the trust page instead. Both the root and the
// intermediate are supplied, so Caddy generates no authority of its own and renews neither; harbord owns the
// intermediate's renewal (see ca.go).
func RenderCaddyfile(c CaddyConfig) ([]byte, error) {
	if c.HTTPSPort < 1 || c.HTTPSPort > 65535 {
		return nil, fmt.Errorf("localnet: invalid HTTPS port %d", c.HTTPSPort)
	}
	if _, err := netip.ParseAddrPort(c.FrontAddr); err != nil {
		return nil, fmt.Errorf("localnet: invalid front address %q: %w", c.FrontAddr, err)
	}
	if !validCaddyPath(c.StorageDir) {
		return nil, fmt.Errorf("localnet: invalid storage directory %q", c.StorageDir)
	}
	if !validCaddyPath(c.CADir) {
		return nil, fmt.Errorf("localnet: invalid certificate authority directory %q", c.CADir)
	}
	ca := caFiles(c.CADir)
	var sites []string
	for _, n := range hostList(c.Names...) {
		if !validHost(n) {
			return nil, fmt.Errorf("localnet: invalid host name %q", n)
		}
		sites = append(sites, "https://"+n)
	}
	seen := map[netip.Addr]bool{}
	for _, ip := range c.IPs {
		if ip.IsValid() && !seen[ip] {
			seen[ip] = true
			sites = append(sites, "https://"+ip.String())
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, `{
	admin off
	local_certs
	skip_install_trust
	auto_https disable_redirects
	https_port %d
	storage file_system "%s"
	pki {
		ca local {
			name "Snug Harbor Local CA"
			root {
				cert "%s"
				key "%s"
			}
			intermediate {
				cert "%s"
				key "%s"
			}
		}
	}
}

%s {
	tls internal
	reverse_proxy %s {
		flush_interval -1
	}
}
`, c.HTTPSPort, c.StorageDir, ca.rootCert, ca.rootKey, ca.intermediateCert, ca.intermediateKey,
		strings.Join(sites, ", "), c.FrontAddr)
	return []byte(b.String()), nil
}

// validCaddyPath reports whether p can sit inside a quoted Caddyfile string without breaking out of it.
func validCaddyPath(p string) bool {
	if p == "" || strings.ContainsAny(p, "\n\r\"{}\\") {
		return false
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func validHost(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	for _, r := range h {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.') {
			return false
		}
	}
	return true
}

// CaddyOptions configure the Caddy service.
type CaddyOptions struct {
	Config     *config.Config
	Supervisor *supervisor.Supervisor
	Log        *slog.Logger
}

// Caddy runs the stowed Caddy runtime. It is a core.Service for the runtime entry and a Follower, and it serves the
// local certificate authority's root certificate to the trust page.
type Caddy struct {
	cfg  *config.Config
	proc *supervisor.Process
	log  *slog.Logger

	mu      sync.Mutex
	applyMu sync.Mutex // serialises apply, so the authority is only ever created once
	runtime *runtimeEntry
	sharing bool
	addr    netip.Addr
	written string
}

var (
	_ core.Service = (*Caddy)(nil)
	_ Follower     = (*Caddy)(nil)
)

// NewCaddy returns the service and registers caddy with the supervisor.
func NewCaddy(o CaddyOptions) *Caddy {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	c := &Caddy{cfg: o.Config, log: o.Log.With("service", CaddyID)}
	c.proc = o.Supervisor.Register(supervisor.Info{ID: CaddyID, Title: "Caddy", Phase: "mvp", Port: o.Config.HTTPSPort})
	return c
}

// ID implements core.Service.
func (c *Caddy) ID() string { return CaddyID }

// Process returns the supervised Caddy process.
func (c *Caddy) Process() *supervisor.Process { return c.proc }

func (c *Caddy) storageDir() string { return filepath.Join(c.cfg.CaddyDir(), "storage") }

// caDir holds harbord's name-constrained authority, beside Caddy's storage rather than inside it: Caddy loads
// the supplied root and intermediate from these files and does not copy them into its storage.
func (c *Caddy) caDir() string { return filepath.Join(c.cfg.CaddyDir(), "ca") }

// Activate implements core.Service: the runtime entry sets the binary.
func (c *Caddy) Activate(ctx context.Context, sv core.Served) error {
	if sv.Entry == nil {
		return fmt.Errorf("caddy: activate without an entry: %w", core.ErrFormat)
	}
	bin, err := findBinary(sv.Dir, "caddy")
	if err != nil {
		return err
	}
	rt := &runtimeEntry{storeID: sv.Entry.ID, dir: sv.Dir, binary: bin}
	if sv.Entry.Version != nil {
		rt.version = *sv.Entry.Version
	}
	c.mu.Lock()
	c.runtime = rt
	c.mu.Unlock()
	c.apply()
	return nil
}

// Deactivate implements core.Service.
func (c *Caddy) Deactivate(_ context.Context, sv core.Served) error {
	if sv.Entry == nil {
		return nil
	}
	c.mu.Lock()
	if c.runtime != nil && c.runtime.storeID == sv.Entry.ID && (sv.Dir == "" || sv.Dir == c.runtime.dir) {
		c.runtime = nil
	}
	c.mu.Unlock()
	c.apply()
	return nil
}

// Health implements core.Service: the binary is there, and while wanted, Caddy answers a TLS handshake.
func (c *Caddy) Health(ctx context.Context, _ core.Served) error {
	c.mu.Lock()
	rt, wanted := c.runtime, c.sharing && c.addr.IsValid()
	c.mu.Unlock()
	if rt == nil {
		return fmt.Errorf("caddy: runtime not active: %w", core.ErrNotFound)
	}
	if _, err := os.Stat(rt.binary); err != nil {
		return fmt.Errorf("caddy: %w", err)
	}
	if !wanted {
		return nil
	}
	wctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return c.proc.WaitRunning(wctx)
}

// Follow implements Follower.
func (c *Caddy) Follow(sharing bool, addr netip.Addr) {
	c.mu.Lock()
	c.sharing, c.addr = sharing, addr
	c.mu.Unlock()
	c.apply()
}

func (c *Caddy) apply() {
	c.applyMu.Lock()
	defer c.applyMu.Unlock()
	c.mu.Lock()
	rt, sharing, addr := c.runtime, c.sharing, c.addr
	c.mu.Unlock()
	if rt == nil {
		c.proc.SetSpec(nil, "")
		return
	}
	dir := c.cfg.CaddyDir()
	// The authority is ensured as soon as the runtime is active, even while sharing is off, so the trust page
	// can offer the root for download before HTTPS starts and an old unconstrained authority is migrated away
	// while Caddy is not running.
	if err := c.ensureAuthority(); err != nil {
		c.log.Error("caddy: certificate authority", "err", err)
		c.proc.SetSpec(nil, "Can't set up its certificate authority")
		return
	}
	if !sharing || !addr.IsValid() {
		reason := reasonSharingOff
		if sharing {
			reason = reasonNoAddress
		}
		c.proc.SetSpec(&supervisor.Spec{Binary: rt.binary, Version: rt.version, Dir: dir}, "")
		c.proc.Want(false, reason)
		return
	}
	body, err := RenderCaddyfile(CaddyConfig{
		StorageDir: c.storageDir(), CADir: c.caDir(), HTTPSPort: c.cfg.HTTPSPort, FrontAddr: c.cfg.FrontAddr(),
		IPs: []netip.Addr{addr},
	})
	path := filepath.Join(dir, "Caddyfile")
	if err == nil {
		err = os.MkdirAll(c.storageDir(), 0o700)
	}
	if err == nil {
		err = writeFile(path, body)
	}
	// The intermediate certificate is part of the config hash: reissuing it leaves the Caddyfile unchanged
	// (same paths), and Caddy must still restart to load the new one instead of serving the old from memory.
	var intermediate []byte
	if err == nil {
		intermediate, err = os.ReadFile(caFiles(c.caDir()).intermediateCert)
	}
	if err != nil {
		c.log.Error("caddy: write config", "err", err)
		c.proc.SetSpec(nil, "Can't write its config")
		return
	}
	sum := sha256.Sum256(append(body, intermediate...))
	c.proc.SetSpec(&supervisor.Spec{
		Binary: rt.binary,
		Args:   []string{"run", "--config", path, "--adapter", "caddyfile"},
		Env: []string{
			"HOME=" + dir, "XDG_DATA_HOME=" + c.storageDir(), "XDG_CONFIG_HOME=" + filepath.Join(dir, "config"),
			// The hash restarts Caddy when the config changes; with the admin API off it can't reload.
			"SNUG_HARBOR_CONFIG=" + hex.EncodeToString(sum[:8]),
		},
		Dir:     dir,
		Version: rt.version,
		Probe:   tlsProbe(net.JoinHostPort("127.0.0.1", strconv.Itoa(c.cfg.HTTPSPort)), NameHome),
	}, "")
	c.proc.Want(true, "")
}

// ensureAuthority creates or validates the name-constrained authority and migrates an install that still has
// the unconstrained authority Caddy used to make: its cached site certificates and its keys are deleted, so no
// certificate chaining to the old root is served or can be made again. Devices that installed the old root must
// install the new one from the trust page and remove the old one; the trust page says so.
func (c *Caddy) ensureAuthority() error {
	result, err := ensureCA(c.caDir(), time.Now())
	if err != nil {
		return err
	}
	switch {
	case result.Created:
		c.log.Info("caddy: created the name-constrained local certificate authority; devices must install its root from the trust page")
		if err := clearCaddyLeafCache(c.storageDir()); err != nil {
			return err
		}
	case result.IntermediateReissued:
		c.log.Info("caddy: reissued the local certificate authority's intermediate; the root devices installed is unchanged")
	}
	migrated, err := removeOldCaddyAuthority(c.storageDir())
	if err != nil {
		return err
	}
	if migrated {
		c.log.Info("caddy: removed the old unconstrained certificate authority and its cached site certificates")
	}
	if root, err := c.Root(); err == nil && time.Until(root.NotAfter) < 365*24*time.Hour {
		c.log.Warn("caddy: the local certificate authority's root expires soon and every device will need a new one",
			"not_after", root.NotAfter.Format(time.RFC3339))
	}
	return nil
}

// tlsProbe completes a TLS handshake with addr for name. It doesn't verify the certificate: the probe asks whether
// Caddy answers, not whether this Mac trusts its authority.
func tlsProbe(addr, name string) func(context.Context) error {
	return func(ctx context.Context) error {
		d := tls.Dialer{Config: &tls.Config{ServerName: name, InsecureSkipVerify: true}} //nolint:gosec // liveness probe only
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			return err
		}
		return conn.Close()
	}
}

// RootPath is where harbord keeps the local certificate authority's root certificate.
func (c *Caddy) RootPath() string {
	return caFiles(c.caDir()).rootCert
}

// Root is the local certificate authority's root certificate that devices install to trust the HTTPS names.
type Root struct {
	// PEM is the certificate as harbord wrote it.
	PEM []byte
	// DER is the same certificate in binary form, for formats such as an iOS profile.
	DER         []byte
	Fingerprint string // SHA-256 of DER, upper-case hex pairs joined by colons
	Subject     string
	NotBefore   time.Time
	NotAfter    time.Time
}

// Root reads the root certificate. It returns ErrNoRoot until the Caddy runtime has been active once.
func (c *Caddy) Root() (*Root, error) {
	return ReadRoot(c.RootPath())
}

// ReadRoot parses a PEM root certificate file.
func ReadRoot(path string) (*Root, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoRoot
	}
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, fmt.Errorf("localnet: %s is not a PEM certificate", path)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("localnet: parse %s: %w", path, err)
	}
	if !cert.IsCA {
		return nil, fmt.Errorf("localnet: %s is not a certificate authority", path)
	}
	sum := sha256.Sum256(cert.Raw)
	return &Root{
		PEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}), DER: cert.Raw,
		Fingerprint: colonHex(sum[:]), Subject: cert.Subject.CommonName, NotBefore: cert.NotBefore, NotAfter: cert.NotAfter,
	}, nil
}

func colonHex(b []byte) string {
	h := strings.ToUpper(hex.EncodeToString(b))
	parts := make([]string, 0, len(b))
	for i := 0; i < len(h); i += 2 {
		parts = append(parts, h[i:i+2])
	}
	return strings.Join(parts, ":")
}
