package localnet

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/atiannicelli/snug-harbor/harbord/internal/alerts"
	"github.com/atiannicelli/snug-harbor/harbord/internal/apitest"
	"github.com/atiannicelli/snug-harbor/harbord/internal/config"
	"github.com/atiannicelli/snug-harbor/harbord/internal/core"
	"github.com/atiannicelli/snug-harbor/harbord/internal/events"
	"github.com/atiannicelli/snug-harbor/harbord/internal/model"
	"github.com/atiannicelli/snug-harbor/harbord/internal/supervisor"
)

type noAlerts struct{}

func (noAlerts) Raise(context.Context, string, string, string, string, model.Subject) *model.Alert {
	return nil
}
func (noAlerts) Resolve(context.Context, string, model.Subject) {}

var _ alerts.Raiser = noAlerts{}

type rig struct {
	cfg     *config.Config
	adguard *AdGuard
	caddy   *Caddy
	rep     Reporter
}

func newRig(t *testing.T) *rig {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{
		StateDir: filepath.Join(dir, "state"), LogDir: filepath.Join(dir, "logs"), BindHost: "127.0.0.1",
		DNSPort: 53, HTTPSPort: 443, AdGuardPort: 8708, FrontPort: 8709,
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sup := supervisor.New(cfg, events.NewBus(), noAlerts{}, log, supervisor.Options{Grace: 200 * time.Millisecond})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		sup.Shutdown(ctx)
	})
	r := &rig{cfg: cfg}
	r.adguard = NewAdGuard(AdGuardOptions{Config: cfg, Supervisor: sup, Log: log})
	r.caddy = NewCaddy(CaddyOptions{Config: cfg, Supervisor: sup, Log: log})
	r.rep = Reporter{AdGuard: r.adguard, Caddy: r.caddy}
	return r
}

// stowed makes a runtime folder holding an executable that does nothing for a minute, like a server would.
func stowed(t *testing.T, name string) core.Served {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "sub", name)
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	v := "1.0.0"
	return core.Served{Entry: &model.StoreEntry{ID: "ent_" + name, Version: &v}, Dir: dir}
}

func TestServicesRunOnlyWhileSharingAndFollowTheAddress(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if err := r.adguard.Activate(ctx, stowed(t, "AdGuardHome")); err != nil {
		t.Fatal(err)
	}
	if err := r.caddy.Activate(ctx, stowed(t, "caddy")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []*supervisor.Process{r.adguard.Process(), r.caddy.Process()} {
		st := p.Status()
		if st.State != supervisor.Stopped || st.StateReason == nil || *st.StateReason != reasonSharingOff {
			t.Errorf("%s before sharing: %s %v", p.ID(), st.State, st.StateReason)
		}
	}

	a1 := netip.MustParseAddr("192.168.1.20")
	r.adguard.Follow(true, a1)
	r.caddy.Follow(true, a1)
	agh, err := os.ReadFile(filepath.Join(r.cfg.AdGuardDir(), "AdGuardHome.yaml"))
	if err != nil || !strings.Contains(string(agh), "answer: 192.168.1.20") {
		t.Fatalf("AdGuard Home config: %v\n%s", err, agh)
	}
	cf, err := os.ReadFile(filepath.Join(r.cfg.CaddyDir(), "Caddyfile"))
	if err != nil || !strings.Contains(string(cf), "https://192.168.1.20") || !strings.Contains(string(cf), "https://snugharbor.home.arpa") {
		t.Fatalf("Caddyfile: %v\n%s", err, cf)
	}
	// The Caddyfile hands Caddy harbord's constrained authority, and the root is there for the trust page.
	if !strings.Contains(string(cf), "pki {") || !strings.Contains(string(cf), r.caddy.RootPath()) {
		t.Errorf("Caddyfile does not supply the constrained authority:\n%s", cf)
	}
	root, err := r.caddy.Root()
	if err != nil || root.Subject != caRootName {
		t.Fatalf("root: %+v, %v", root, err)
	}
	for _, p := range []*supervisor.Process{r.adguard.Process(), r.caddy.Process()} {
		if st := p.Status(); st.State == supervisor.Stopped || st.State == supervisor.Unavailable {
			t.Errorf("%s with sharing on: %s", p.ID(), st.State)
		}
	}

	// A new address rewrites both configs.
	a2 := netip.MustParseAddr("192.168.1.77")
	r.adguard.Follow(true, a2)
	r.caddy.Follow(true, a2)
	agh, _ = os.ReadFile(filepath.Join(r.cfg.AdGuardDir(), "AdGuardHome.yaml"))
	cf, _ = os.ReadFile(filepath.Join(r.cfg.CaddyDir(), "Caddyfile"))
	if !strings.Contains(string(agh), "192.168.1.77") || strings.Contains(string(agh), "192.168.1.20") ||
		!strings.Contains(string(cf), "https://192.168.1.77") {
		t.Errorf("configs didn't follow the address:\n%s\n%s", agh, cf)
	}
	if got := r.adguard.Address(); got != a2 {
		t.Errorf("address %v", got)
	}

	r.adguard.Follow(false, a2)
	r.caddy.Follow(false, a2)
	deadline := time.Now().Add(10 * time.Second)
	for _, p := range []*supervisor.Process{r.adguard.Process(), r.caddy.Process()} {
		for p.Status().State != supervisor.Stopped && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		if st := p.Status(); st.State != supervisor.Stopped || st.StateReason == nil || *st.StateReason != reasonSharingOff {
			t.Errorf("%s after sharing turned off: %s %v", p.ID(), st.State, st.StateReason)
		}
	}
}

func TestNoAddressMeansNoServers(t *testing.T) {
	r := newRig(t)
	if err := r.adguard.Activate(context.Background(), stowed(t, "AdGuardHome")); err != nil {
		t.Fatal(err)
	}
	r.adguard.Follow(true, netip.Addr{})
	if st := r.adguard.Process().Status(); st.State != supervisor.Stopped || st.StateReason == nil || *st.StateReason != reasonNoAddress {
		t.Errorf("%s %v", st.State, st.StateReason)
	}
}

func TestActivateNeedsTheBinary(t *testing.T) {
	r := newRig(t)
	empty := core.Served{Entry: &model.StoreEntry{ID: "ent_x"}, Dir: t.TempDir()}
	if err := r.adguard.Activate(context.Background(), empty); err == nil {
		t.Error("activated a runtime folder without AdGuardHome in it")
	}
	if err := r.caddy.Activate(context.Background(), core.Served{Dir: t.TempDir()}); err == nil {
		t.Error("activated without an entry")
	}
	if err := r.caddy.Deactivate(context.Background(), core.Served{}); err != nil {
		t.Error(err)
	}
}

func TestReportersMatchTheContracts(t *testing.T) {
	r := newRig(t)
	admin, portal := apitest.Admin(t), apitest.Portal(t)

	// Nothing stowed yet.
	trust := r.rep.Trust()
	if trust.Ready || trust.Reason == nil || *trust.Reason != "not_installed" {
		t.Errorf("trust before install: %+v", trust)
	}
	if err := portal.ValidateValue("Trust", trust); err != nil {
		t.Errorf("Trust: %v", err)
	}
	names := r.rep.Names(context.Background())
	if names.DNS.State != supervisor.Unavailable || names.Address != nil || names.HTTPS.Certificate != nil {
		t.Errorf("names before install: %+v", names)
	}
	if err := admin.ValidateValue("LanNames", names); err != nil {
		t.Errorf("LanNames: %v", err)
	}

	// Stowed: activating makes the constrained authority, so the root downloads even before sharing is on.
	if err := r.caddy.Activate(context.Background(), stowed(t, "caddy")); err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(r.cfg.CaddyDir(), "ca", "root.crt"); r.caddy.RootPath() != want {
		t.Errorf("root path %s, want %s", r.caddy.RootPath(), want)
	}
	r.adguard.Follow(true, netip.MustParseAddr("192.168.1.20"))
	trust = r.rep.Trust()
	if !trust.Ready || trust.Reason != nil || trust.Certificate == nil || trust.HTTPSURL != "https://snugharbor.home.arpa/" ||
		trust.Downloads.Certificate != TrustPEMPath {
		t.Errorf("trust after install: %+v", trust)
	}
	if err := portal.ValidateValue("Trust", trust); err != nil {
		t.Errorf("Trust: %v", err)
	}
	names = r.rep.Names(context.Background())
	if names.Address == nil || *names.Address != "192.168.1.20" || names.HTTPS.Certificate == nil {
		t.Errorf("names after install: %+v", names)
	}
	if err := admin.ValidateValue("LanNames", names); err != nil {
		t.Errorf("LanNames: %v", err)
	}
	if b, _ := json.Marshal(trust); strings.Contains(string(b), "PRIVATE") {
		t.Error("key material in the trust response")
	}

	// A certificate but no Caddy to serve it still downloads, and says HTTPS isn't running.
	if trust.HTTPSRunning {
		t.Error("HTTPS reported running while sharing is off")
	}
}

func TestHTTPSURLKeepsANonStandardPort(t *testing.T) {
	r := newRig(t)
	r.cfg.HTTPSPort = 18443
	if got := r.rep.httpsURL(); got != "https://snugharbor.home.arpa:18443/" {
		t.Error(got)
	}
}
