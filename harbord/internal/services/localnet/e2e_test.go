package localnet

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/atiannicelli/snug-harbor/harbord/internal/config"
	"github.com/atiannicelli/snug-harbor/harbord/internal/core"
	"github.com/atiannicelli/snug-harbor/harbord/internal/events"
	"github.com/atiannicelli/snug-harbor/harbord/internal/gateway"
	"github.com/atiannicelli/snug-harbor/harbord/internal/model"
	"github.com/atiannicelli/snug-harbor/harbord/internal/supervisor"
)

// TestRealStackOverTheGateway runs the whole path with the real binaries: the supervisor starts AdGuard Home and
// Caddy when sharing turns on, DNS answers the names, HTTPS reaches the gateway through its front listener with the
// LAN rules, and the root certificate downloads over plain HTTP and verifies the HTTPS names. Needs the binaries; see
// real_test.go.
func TestRealStackOverTheGateway(t *testing.T) {
	aghBin, caddyBin := os.Getenv("SNUG_HARBOR_TEST_ADGUARD"), os.Getenv("SNUG_HARBOR_TEST_CADDY")
	if aghBin == "" || caddyBin == "" {
		t.Skip("SNUG_HARBOR_TEST_ADGUARD and SNUG_HARBOR_TEST_CADDY are not set")
	}
	dir := t.TempDir()
	cfg := &config.Config{
		StateDir: filepath.Join(dir, "state"), LogDir: filepath.Join(dir, "logs"),
		BindHost: "127.0.0.1", GatewayPort: freePort(t), GatewayFallbackPort: freePort(t),
		DNSPort: freePort(t), HTTPSPort: freePort(t), AdGuardPort: freePort(t), FrontPort: freePort(t),
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sup := supervisor.New(cfg, events.NewBus(), noAlerts{}, log, supervisor.Options{Grace: time.Second})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		sup.Shutdown(ctx)
	})
	agh := NewAdGuard(AdGuardOptions{Config: cfg, Supervisor: sup, Log: log})
	caddy := NewCaddy(CaddyOptions{Config: cfg, Supervisor: sup, Log: log})

	var lastLAN bool
	var lastMethod string
	portal := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastLAN, lastMethod = gateway.FromLAN(r), r.Method
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	gw := gateway.New(gateway.Options{
		Config: cfg, Portal: portal, FrontAddr: cfg.FrontAddr(), Trust: TrustHandler(caddy), Log: log,
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := gw.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := gw.SetLAN(true); err != nil {
		t.Fatal(err)
	}

	served := func(bin string) core.Served {
		v := "test"
		return core.Served{Entry: &model.StoreEntry{ID: "ent_" + filepath.Base(bin), Version: &v}, Dir: filepath.Dir(bin)}
	}
	if err := agh.Activate(ctx, served(aghBin)); err != nil {
		t.Fatal(err)
	}
	if err := caddy.Activate(ctx, served(caddyBin)); err != nil {
		t.Fatal(err)
	}
	// Nothing runs until sharing is on.
	if st := agh.Process().Status(); st.State != supervisor.Stopped {
		t.Fatalf("AdGuard Home before sharing: %s", st.State)
	}

	mac := netip.MustParseAddr("127.0.0.1")
	agh.Follow(true, mac)
	caddy.Follow(true, mac)
	wctx, wcancel := context.WithTimeout(ctx, 60*time.Second)
	defer wcancel()
	for _, p := range []*supervisor.Process{agh.Process(), caddy.Process()} {
		if err := p.WaitRunning(wctx); err != nil {
			t.Fatalf("%s didn't start: %v (%s)", p.ID(), err, p.Status().State)
		}
	}

	// DNS: every name resolves to the Mac's address.
	dnsAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.DNSPort))
	resolver := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp", dnsAddr)
	}}
	for _, name := range Names() {
		ips, err := resolver.LookupIP(ctx, "ip4", name)
		if err != nil || len(ips) != 1 || ips[0].String() != "127.0.0.1" {
			t.Errorf("DNS %s: %v %v", name, ips, err)
		}
	}

	// The certificate downloads over plain HTTP from the gateway, before anything is trusted.
	base := "http://127.0.0.1:" + strconv.Itoa(gw.Port())
	var pemBody []byte
	waitFor(t, "the certificate", func() error {
		resp, err := http.Get(base + TrustPEMPath)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		pemBody, _ = io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			return os.ErrNotExist
		}
		return nil
	})
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBody) {
		t.Fatal("the downloaded certificate isn't PEM")
	}
	resp, err := http.Get(base + TrustProfilePath)
	if err != nil {
		t.Fatal(err)
	}
	profile, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(profile), "com.apple.security.root") {
		t.Errorf("profile: %d", resp.StatusCode)
	}

	// HTTPS with that certificate, by each name, reaches the portal. The client is a LAN client: it may read, and the
	// gateway's LAN rules refuse changes it doesn't allow LAN clients, although Caddy connects from loopback.
	httpsAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.HTTPSPort))
	for _, name := range Names() {
		client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: name},
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, httpsAddr)
			},
		}}
		get, err := client.Get("https://" + name + "/api/v1/status")
		if err != nil {
			t.Errorf("GET https://%s: %v", name, err)
			continue
		}
		body, _ := io.ReadAll(get.Body)
		get.Body.Close()
		var got struct{ OK bool }
		if get.StatusCode != 200 || json.Unmarshal(body, &got) != nil || !got.OK {
			t.Errorf("GET https://%s: %d %s", name, get.StatusCode, body)
		}
		if !lastLAN || lastMethod != "GET" {
			t.Errorf("https://%s reached the portal as the Mac itself (lan=%v)", name, lastLAN)
		}

		del, _ := http.NewRequest(http.MethodDelete, "https://"+name+"/api/v1/stores/x", nil)
		dr, err := client.Do(del)
		if err != nil {
			t.Errorf("DELETE https://%s: %v", name, err)
			continue
		}
		dr.Body.Close()
		if dr.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("DELETE https://%s: %d, want 405: the HTTPS path skipped the LAN rules", name, dr.StatusCode)
		}
	}

	// Turning sharing off stops both servers.
	agh.Follow(false, mac)
	caddy.Follow(false, mac)
	waitFor(t, "both servers to stop", func() error {
		for _, p := range []*supervisor.Process{agh.Process(), caddy.Process()} {
			if p.Status().State != supervisor.Stopped {
				return os.ErrInvalid
			}
		}
		return nil
	})
	if c, err := net.DialTimeout("tcp", httpsAddr, time.Second); err == nil {
		c.Close()
		t.Error("HTTPS still answers with sharing off")
	}
}
