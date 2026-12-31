package localnet

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestRenderAdGuardAnswersEveryNameWithTheMacAddress(t *testing.T) {
	body, err := RenderAdGuard(AdGuardConfig{
		WebAddr: "127.0.0.1:8708", DNSPort: 53, Answer: netip.MustParseAddr("192.168.1.20"),
	})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		HTTP struct{ Address string }
		DNS  struct {
			BindHosts      []string `yaml:"bind_hosts"`
			Port           int
			Ratelimit      int
			AllowedClients []string `yaml:"allowed_clients"`
		}
		Filtering struct {
			Rewrites []struct {
				Domain, Answer string
				Enabled        bool
			}
		}
		Filters []struct {
			Enabled bool
			URL     string
		}
		Clients struct {
			RuntimeSources struct{ Whois, Rdns bool } `yaml:"runtime_sources"`
		}
		QueryLog struct{ Interval string } `yaml:"querylog"`
		Schema   int                       `yaml:"schema_version"`
	}
	if err := yaml.Unmarshal(body, &got); err != nil {
		t.Fatalf("not valid YAML: %v\n%s", err, body)
	}
	if got.DNS.Port != 53 || got.HTTP.Address != "127.0.0.1:8708" {
		t.Errorf("ports: %+v %+v", got.DNS, got.HTTP)
	}
	if got.DNS.Ratelimit != 0 {
		t.Errorf("rate limit %d would cut off a house behind one router address", got.DNS.Ratelimit)
	}
	if len(got.DNS.AllowedClients) == 0 {
		t.Error("anyone could ask this resolver")
	}
	for _, c := range got.DNS.AllowedClients {
		if _, err := netip.ParsePrefix(c); err != nil {
			t.Errorf("allowed client %q: %v", c, err)
		}
	}
	want := map[string]bool{NameHome: false, NameLocal: false, NameLegacy: false}
	for _, r := range got.Filtering.Rewrites {
		if r.Answer != "192.168.1.20" || !r.Enabled {
			t.Errorf("rewrite %+v", r)
		}
		want[r.Domain] = true
	}
	for n, ok := range want {
		if !ok {
			t.Errorf("no rewrite for %s", n)
		}
	}
	if len(got.Filters) == 0 || !got.Filters[0].Enabled {
		t.Errorf("no ad-blocking list: %+v", got.Filters)
	}
	if got.Clients.RuntimeSources.Whois || got.Clients.RuntimeSources.Rdns {
		t.Error("client lookups would leave the house")
	}
	if got.QueryLog.Interval != "24h" || got.Schema != adguardSchema {
		t.Errorf("querylog %q, schema %d", got.QueryLog.Interval, got.Schema)
	}
}

func TestRenderAdGuardRejectsBadInput(t *testing.T) {
	ok := AdGuardConfig{WebAddr: "127.0.0.1:8708", DNSPort: 53, Answer: netip.MustParseAddr("10.0.0.2")}
	for name, mod := range map[string]func(*AdGuardConfig){
		"no address": func(c *AdGuardConfig) { c.Answer = netip.Addr{} },
		"ipv6":       func(c *AdGuardConfig) { c.Answer = netip.MustParseAddr("fe80::1") },
		"port 0":     func(c *AdGuardConfig) { c.DNSPort = 0 },
		"web addr":   func(c *AdGuardConfig) { c.WebAddr = "localhost" },
	} {
		c := ok
		mod(&c)
		if _, err := RenderAdGuard(c); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestRenderCaddyfile(t *testing.T) {
	body, err := RenderCaddyfile(CaddyConfig{
		StorageDir: "/var/caddy/storage", CADir: "/var/caddy/ca", HTTPSPort: 443, FrontAddr: "127.0.0.1:8709",
		IPs: []netip.Addr{netip.MustParseAddr("192.168.1.20"), netip.MustParseAddr("192.168.1.20")},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	for _, want := range []string{
		"admin off", "local_certs", "skip_install_trust", "auto_https disable_redirects", "https_port 443",
		`storage file_system "/var/caddy/storage"`, "tls internal", "reverse_proxy 127.0.0.1:8709",
		"pki {", "ca local {", `cert "/var/caddy/ca/root.crt"`, `key "/var/caddy/ca/root.key"`,
		`cert "/var/caddy/ca/intermediate.crt"`, `key "/var/caddy/ca/intermediate.key"`,
		"https://harbor.local", "https://snugharbor.home.arpa", "https://snugharbor.local", "https://192.168.1.20",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if strings.Count(s, "https://192.168.1.20") != 1 {
		t.Errorf("address listed twice:\n%s", s)
	}
}

func TestRenderCaddyfileRejectsInjection(t *testing.T) {
	base := CaddyConfig{StorageDir: "/s", CADir: "/s/ca", HTTPSPort: 443, FrontAddr: "127.0.0.1:8709"}
	for name, c := range map[string]CaddyConfig{
		"name":    {Names: []string{"evil.local {\n\tfile_server"}},
		"storage": {StorageDir: "/s\"\n}\nhttp://x {"},
		"empty":   {StorageDir: ""},
		"front":   {FrontAddr: "localhost"},
		"port":    {HTTPSPort: 70000},
		"ca":      {CADir: "/s/ca\"\n}\nhttp://x {"},
		"no ca":   {CADir: ""},
	} {
		m := base
		if c.Names != nil {
			m.Names = c.Names
		}
		if c.StorageDir != "" || name == "empty" {
			m.StorageDir = c.StorageDir
		}
		if c.CADir != "" || name == "no ca" {
			m.CADir = c.CADir
		}
		if c.FrontAddr != "" {
			m.FrontAddr = c.FrontAddr
		}
		if c.HTTPSPort != 0 {
			m.HTTPSPort = c.HTTPSPort
		}
		if _, err := RenderCaddyfile(m); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func testRootCert(t *testing.T, dir string, isCA bool) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "Snug Harbor Test Root"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: isCA, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "root.crt")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadRoot(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadRoot(filepath.Join(dir, "missing.crt")); err != ErrNoRoot {
		t.Errorf("missing file: %v", err)
	}
	root, err := ReadRoot(testRootCert(t, dir, true))
	if err != nil {
		t.Fatal(err)
	}
	if root.Subject != "Snug Harbor Test Root" || len(root.DER) == 0 {
		t.Errorf("%+v", root)
	}
	if n := len(strings.Split(root.Fingerprint, ":")); n != 32 {
		t.Errorf("fingerprint %q has %d bytes", root.Fingerprint, n)
	}
	if _, err := ReadRoot(testRootCert(t, t.TempDir(), false)); err == nil {
		t.Error("accepted a certificate that isn't an authority")
	}
	bad := filepath.Join(dir, "bad.crt")
	_ = os.WriteFile(bad, []byte("nope"), 0o600)
	if _, err := ReadRoot(bad); err == nil {
		t.Error("accepted a file that isn't PEM")
	}
}

type fakeRoot struct {
	root *Root
	err  error
}

func (f fakeRoot) Root() (*Root, error) { return f.root, f.err }

func TestTrustHandler(t *testing.T) {
	root, err := ReadRoot(testRootCert(t, t.TempDir(), true))
	if err != nil {
		t.Fatal(err)
	}
	h := TrustHandler(fakeRoot{root: root})
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	rec := get(TrustPEMPath)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/x-x509-ca-cert" || rec.Body.String() != string(root.PEM) {
		t.Errorf("pem: %d %v", rec.Code, rec.Header())
	}
	if strings.Contains(rec.Body.String(), "PRIVATE KEY") {
		t.Error("served a private key")
	}
	rec = get(TrustProfilePath)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/x-apple-aspen-config" ||
		!strings.Contains(rec.Body.String(), "com.apple.security.root") {
		t.Errorf("profile: %d %v", rec.Code, rec.Header())
	}
	if rec := get("/trust/other"); rec.Code != 404 {
		t.Errorf("other path: %d", rec.Code)
	}
	for _, e := range []error{ErrNoRoot} {
		rec := httptest.NewRecorder()
		TrustHandler(fakeRoot{err: e}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, TrustPEMPath, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("no root yet: %d", rec.Code)
		}
	}
}

func TestMobileConfigIsAValidPropertyList(t *testing.T) {
	root, err := ReadRoot(testRootCert(t, t.TempDir(), true))
	if err != nil {
		t.Fatal(err)
	}
	a, b := MobileConfig(root.DER), MobileConfig(root.DER)
	if string(a) != string(b) {
		t.Error("the profile changes between downloads, so reinstalling would add a second one")
	}
	if runtime.GOOS != "darwin" {
		t.Skip("plutil is macOS only")
	}
	path := filepath.Join(t.TempDir(), "p.mobileconfig")
	if err := os.WriteFile(path, a, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("plutil", "-lint", path).CombinedOutput(); err != nil {
		t.Errorf("plutil: %v: %s", err, out)
	}
}

func TestHostListDedupesAndSorts(t *testing.T) {
	got := hostList("Harbor.local.", "extra.home.arpa", "")
	want := []string{NameLegacy, "extra.home.arpa", NameLocal, NameHome}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := 1; i < len(got); i++ {
		if got[i-1] > got[i] {
			t.Errorf("not sorted: %v", got)
		}
	}
}
