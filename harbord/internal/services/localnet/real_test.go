package localnet

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// These tests run the real AdGuard Home and Caddy with the configs this package renders. They need the binaries:
//
//	SNUG_HARBOR_TEST_ADGUARD=/path/to/AdGuardHome SNUG_HARBOR_TEST_CADDY=/path/to/caddy go test ./internal/services/localnet

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func start(t *testing.T, dir, bin string, env []string, args ...string) {
	t.Helper()
	var out bytes.Buffer
	cmd := exec.Command(bin, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, &out, &out
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir}, env...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if t.Failed() {
			t.Logf("%s output:\n%s", filepath.Base(bin), out.String())
		}
	})
}

func waitFor(t *testing.T, what string, fn func() error) {
	t.Helper()
	var err error
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if err = fn(); err == nil {
			return
		}
	}
	t.Fatalf("%s: %v", what, err)
}

func TestRealAdGuardResolvesTheNames(t *testing.T) {
	bin := os.Getenv("SNUG_HARBOR_TEST_ADGUARD")
	if bin == "" {
		t.Skip("SNUG_HARBOR_TEST_ADGUARD is not set")
	}
	dir := t.TempDir()
	dnsPort, webPort := freePort(t), freePort(t)
	body, err := RenderAdGuard(AdGuardConfig{
		WebAddr: "127.0.0.1:" + strconv.Itoa(webPort), DNSPort: dnsPort, Answer: netip.MustParseAddr("192.168.1.20"),
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, "AdGuardHome.yaml")
	if err := os.WriteFile(cfg, body, 0o600); err != nil {
		t.Fatal(err)
	}
	start(t, dir, bin, nil, "--work-dir", dir, "--config", cfg, "--no-check-update")

	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(dnsPort))
	resolver := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp", addr)
	}}
	lookup := func(network, name string) ([]net.IP, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return resolver.LookupIP(ctx, network, name)
	}
	waitFor(t, "AdGuard Home to answer", func() error { _, err := lookup("ip4", NameHome); return err })
	for _, name := range Names() {
		ips, err := lookup("ip4", name)
		if err != nil || len(ips) != 1 || ips[0].String() != "192.168.1.20" {
			t.Errorf("%s: %v, %v", name, ips, err)
		}
	}
	// There is no IPv6 address for the names. The answer is "none", not a failure that makes clients retry.
	if ips, err := lookup("ip6", NameHome); len(ips) != 0 {
		t.Errorf("AAAA for %s: %v", NameHome, ips)
	} else if dnsErr := (&net.DNSError{}); err != nil && !errors.As(err, &dnsErr) {
		t.Errorf("AAAA for %s: %v", NameHome, err)
	}
	// The status API the service probes answers too.
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/control/status", webPort))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("status: %d", resp.StatusCode)
	}
}

func TestRealCaddyServesTrustedHTTPS(t *testing.T) {
	bin := os.Getenv("SNUG_HARBOR_TEST_CADDY")
	if bin == "" {
		t.Skip("SNUG_HARBOR_TEST_CADDY is not set")
	}
	dir := t.TempDir()
	storage := filepath.Join(dir, "storage")
	if err := os.MkdirAll(storage, 0o700); err != nil {
		t.Fatal(err)
	}
	var seen http.Header
	backend := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Clone()
		_, _ = io.WriteString(w, "hello from the gateway")
	})}
	bl, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go backend.Serve(bl)
	t.Cleanup(func() { backend.Close() })

	// harbord's constrained authority, as in production. The address is a private one: the constraints
	// deliberately do not cover loopback, so a certificate for 127.0.0.1 would not verify.
	caDir := filepath.Join(dir, "ca")
	if _, err := ensureCA(caDir, time.Now()); err != nil {
		t.Fatal(err)
	}
	httpsPort := freePort(t)
	body, err := RenderCaddyfile(CaddyConfig{
		StorageDir: storage, CADir: caDir, HTTPSPort: httpsPort, FrontAddr: bl.Addr().String(),
		IPs: []netip.Addr{netip.MustParseAddr("192.168.1.20")},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "Caddyfile")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	start(t, dir, bin, []string{"XDG_DATA_HOME=" + storage, "XDG_CONFIG_HOME=" + filepath.Join(dir, "config")},
		"run", "--config", path, "--adapter", "caddyfile")

	root, err := ReadRoot(caFiles(caDir).rootCert)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(root.PEM) {
		t.Fatal("root PEM not accepted")
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(httpsPort))
	for _, name := range append(Names(), "192.168.1.20") {
		client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: name},
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, addr)
			},
		}}
		var got string
		waitFor(t, "HTTPS for "+name, func() error {
			resp, err := client.Get("https://" + name + "/")
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			got = string(b)
			return nil
		})
		if got != "hello from the gateway" {
			t.Errorf("%s: %q", name, got)
		}
		if name == NameHome {
			if seen.Get("X-Forwarded-For") != "127.0.0.1" || seen.Get("X-Forwarded-Proto") != "https" {
				t.Errorf("forwarding headers %v", seen)
			}
		}
	}
}
