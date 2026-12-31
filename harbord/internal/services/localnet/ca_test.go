package localnet

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testCA creates an authority in a fresh folder and returns its folder, root and intermediate.
func testCA(t *testing.T) (string, *x509.Certificate, *x509.Certificate) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "ca")
	result, err := ensureCA(dir, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !result.Created || result.IntermediateReissued {
		t.Fatalf("first ensureCA: %+v", result)
	}
	paths := caFiles(dir)
	root, _, err := loadCA(paths.rootCert, paths.rootKey)
	if err != nil {
		t.Fatal(err)
	}
	intermediate, _, err := loadCA(paths.intermediateCert, paths.intermediateKey)
	if err != nil {
		t.Fatal(err)
	}
	return dir, root, intermediate
}

func TestEnsureCACreatesConstrainedRootAndIntermediate(t *testing.T) {
	dir, root, intermediate := testCA(t)
	if root.Subject.CommonName != caRootName || intermediate.Subject.CommonName != caIntermediateName {
		t.Errorf("subjects %q / %q", root.Subject.CommonName, intermediate.Subject.CommonName)
	}
	for _, cert := range []*x509.Certificate{root, intermediate} {
		if !cert.IsCA || !cert.BasicConstraintsValid || cert.KeyUsage&x509.KeyUsageCertSign == 0 {
			t.Errorf("%s is not a signing CA: %+v", cert.Subject.CommonName, cert)
		}
		if !cert.PermittedDNSDomainsCritical {
			t.Errorf("%s name constraints are not critical", cert.Subject.CommonName)
		}
		if !sameStrings(cert.PermittedDNSDomains, caPermittedDNSDomains) {
			t.Errorf("%s permitted domains %v", cert.Subject.CommonName, cert.PermittedDNSDomains)
		}
		var ranges []string
		for _, r := range cert.PermittedIPRanges {
			ranges = append(ranges, r.String())
		}
		if !sameStrings(ranges, caPermittedIPRanges) {
			t.Errorf("%s permitted ranges %v", cert.Subject.CommonName, ranges)
		}
		if cert.SerialNumber.Sign() <= 0 || cert.SerialNumber.BitLen() < 120 {
			t.Errorf("%s serial %v is not a random 128-bit number", cert.Subject.CommonName, cert.SerialNumber)
		}
		if cert.NotBefore.After(time.Now()) {
			t.Errorf("%s is not valid yet", cert.Subject.CommonName)
		}
	}
	if root.MaxPathLen != 1 || root.MaxPathLenZero {
		t.Errorf("root path length %d (zero %v), want 1", root.MaxPathLen, root.MaxPathLenZero)
	}
	if !intermediate.MaxPathLenZero {
		t.Error("intermediate path length is not 0, so it could make another CA below it")
	}
	if err := intermediate.CheckSignatureFrom(root); err != nil {
		t.Errorf("intermediate is not signed by the root: %v", err)
	}
	if years := root.NotAfter.Year() - root.NotBefore.Year(); years < caRootYears-1 || years > caRootYears+1 {
		t.Errorf("root lasts about %d years", years)
	}
	if years := intermediate.NotAfter.Year() - intermediate.NotBefore.Year(); years < caIntermediateYears-1 || years > caIntermediateYears+1 {
		t.Errorf("intermediate lasts about %d years", years)
	}
	if st, err := os.Stat(dir); err != nil || st.Mode().Perm() != 0o700 {
		t.Errorf("authority folder mode %v, %v", st.Mode().Perm(), err)
	}
	paths := caFiles(dir)
	for _, p := range []string{paths.rootCert, paths.rootKey, paths.intermediateCert, paths.intermediateKey} {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %o, want 600", filepath.Base(p), st.Mode().Perm())
		}
	}
}

func TestEnsureCAIsIdempotent(t *testing.T) {
	dir, root, intermediate := testCA(t)
	result, err := ensureCA(dir, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if result.Created || result.IntermediateReissued {
		t.Errorf("second ensureCA changed something: %+v", result)
	}
	again, err := ReadRoot(caFiles(dir).rootCert)
	if err != nil {
		t.Fatal(err)
	}
	if again.Fingerprint == "" || again.Subject != caRootName {
		t.Errorf("root after second ensureCA: %+v", again)
	}
	paths := caFiles(dir)
	root2, _, err := loadCA(paths.rootCert, paths.rootKey)
	if err != nil {
		t.Fatal(err)
	}
	intermediate2, _, err := loadCA(paths.intermediateCert, paths.intermediateKey)
	if err != nil {
		t.Fatal(err)
	}
	if !root.Equal(root2) || !intermediate.Equal(intermediate2) {
		t.Error("second ensureCA replaced a certificate, so devices would need the new root")
	}
}

// issueLeaf signs a site certificate with the intermediate, the way Caddy does.
func issueLeaf(t *testing.T, dir string, dns []string, ips []net.IP) *x509.Certificate {
	t.Helper()
	paths := caFiles(dir)
	intermediate, intermediateKey, err := loadCA(paths.intermediateCert, paths.intermediateKey)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, err := caSerial()
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "leaf"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(12 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     dns,
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, intermediate, &key.PublicKey, intermediateKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return leaf
}

func verifyLeaf(root, intermediate, leaf *x509.Certificate, name string) error {
	roots := x509.NewCertPool()
	roots.AddCert(root)
	intermediates := x509.NewCertPool()
	intermediates.AddCert(intermediate)
	_, err := leaf.Verify(x509.VerifyOptions{
		DNSName:       name,
		Roots:         roots,
		Intermediates: intermediates,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	return err
}

func TestNameConstraintsAllowOnlyLocalNamesAndAddresses(t *testing.T) {
	dir, root, intermediate := testCA(t)
	for _, name := range []string{NameHome, NameLocal, NameLegacy, "printer.local", "nas.home.arpa"} {
		leaf := issueLeaf(t, dir, []string{name}, nil)
		if err := verifyLeaf(root, intermediate, leaf, name); err != nil {
			t.Errorf("%s should verify: %v", name, err)
		}
	}
	for _, addr := range []string{"192.168.1.20", "10.0.0.5", "172.16.3.4", "172.31.255.1", "fd00::1", "fe80::1"} {
		leaf := issueLeaf(t, dir, nil, []net.IP{net.ParseIP(addr)})
		if err := verifyLeaf(root, intermediate, leaf, addr); err != nil {
			t.Errorf("%s should verify: %v", addr, err)
		}
	}
	// One certificate for every name and the address, as Caddy issues, verifies for each of them.
	leaf := issueLeaf(t, dir, Names(), []net.IP{net.ParseIP("192.168.1.20")})
	for _, name := range append(Names(), "192.168.1.20") {
		if err := verifyLeaf(root, intermediate, leaf, name); err != nil {
			t.Errorf("combined certificate for %s: %v", name, err)
		}
	}
}

func TestNameConstraintsRejectEverythingElse(t *testing.T) {
	dir, root, intermediate := testCA(t)
	for _, name := range []string{
		"example.com", "www.example.com", "local", "home.arpa", "evil-local",
		"harbor.local.example.com", "localhost",
	} {
		leaf := issueLeaf(t, dir, []string{name}, nil)
		err := verifyLeaf(root, intermediate, leaf, name)
		if err == nil {
			t.Errorf("%s verified, so the installed root can vouch for it", name)
			continue
		}
		if !strings.Contains(err.Error(), "not permitted by any constraint") {
			t.Errorf("%s: error %v is not a name constraint violation", name, err)
		}
	}
	for _, addr := range []string{"8.8.8.8", "1.1.1.1", "127.0.0.1", "::1", "100.64.0.1", "172.32.0.1", "2001:db8::1"} {
		leaf := issueLeaf(t, dir, nil, []net.IP{net.ParseIP(addr)})
		if err := verifyLeaf(root, intermediate, leaf, addr); err == nil {
			t.Errorf("%s verified, so the installed root can vouch for it", addr)
		}
	}
	// Every name in a certificate is checked, not just the one being visited: a local name does not smuggle a
	// public address past the constraints.
	leaf := issueLeaf(t, dir, []string{NameLegacy}, []net.IP{net.ParseIP("8.8.8.8")})
	if err := verifyLeaf(root, intermediate, leaf, NameLegacy); err == nil {
		t.Error("a certificate naming harbor.local and 8.8.8.8 verified")
	}
	leaf = issueLeaf(t, dir, []string{NameLegacy, "example.com"}, nil)
	if err := verifyLeaf(root, intermediate, leaf, NameLegacy); err == nil {
		t.Error("a certificate naming harbor.local and example.com verified")
	}
}

func TestIntermediateCannotMakeAnotherCA(t *testing.T) {
	dir, root, intermediate := testCA(t)
	paths := caFiles(dir)
	_, intermediateKey, err := loadCA(paths.intermediateCert, paths.intermediateKey)
	if err != nil {
		t.Fatal(err)
	}
	// A sub-CA signed by the intermediate, then a leaf under it: the intermediate's path length of 0 must stop
	// the chain verifying even though every name is local.
	sub, subKey, err := makeCA("Sub CA", intermediate, intermediateKey, 0, time.Now(), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, err := caSerial()
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: NameLegacy},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames: []string{NameLegacy},
	}, sub, &key.PublicKey, subKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	intermediates := x509.NewCertPool()
	intermediates.AddCert(intermediate)
	intermediates.AddCert(sub)
	if _, err := leaf.Verify(x509.VerifyOptions{
		DNSName: NameLegacy, Roots: roots, Intermediates: intermediates,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err == nil {
		t.Error("a leaf under a sub-CA of the intermediate verified")
	}
}

func TestEnsureCAReissuesOnlyTheIntermediate(t *testing.T) {
	dir, root, intermediate := testCA(t)
	paths := caFiles(dir)

	// Corrupt intermediate: reissued under the same root.
	if err := os.WriteFile(paths.intermediateCert, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := ensureCA(dir, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if result.Created || !result.IntermediateReissued {
		t.Errorf("corrupt intermediate: %+v", result)
	}
	root2, _, err := loadCA(paths.rootCert, paths.rootKey)
	if err != nil {
		t.Fatal(err)
	}
	if !root.Equal(root2) {
		t.Error("the root changed, so devices would need to install it again")
	}
	intermediate2, _, err := loadCA(paths.intermediateCert, paths.intermediateKey)
	if err != nil {
		t.Fatal(err)
	}
	if intermediate.Equal(intermediate2) {
		t.Error("the corrupt intermediate was kept")
	}
	if err := verifyLeaf(root, intermediate2, issueLeaf(t, dir, []string{NameLegacy}, nil), NameLegacy); err != nil {
		t.Errorf("leaf under reissued intermediate: %v", err)
	}

	// Missing intermediate: reissued.
	if err := os.Remove(paths.intermediateKey); err != nil {
		t.Fatal(err)
	}
	if result, err = ensureCA(dir, time.Now()); err != nil || !result.IntermediateReissued {
		t.Errorf("missing intermediate key: %+v, %v", result, err)
	}

	// Expiring intermediate: reissued before it runs out, capped by the root's expiry.
	soon := intermediate2.NotAfter.Add(-caRenewBefore / 2)
	if result, err = ensureCA(dir, soon); err != nil || !result.IntermediateReissued {
		t.Errorf("expiring intermediate: %+v, %v", result, err)
	}
	intermediate3, _, err := loadCA(paths.intermediateCert, paths.intermediateKey)
	if err != nil {
		t.Fatal(err)
	}
	if intermediate3.NotAfter.After(root.NotAfter) {
		t.Error("reissued intermediate outlives the root")
	}
}

func TestEnsureCARefusesToReplaceTheRootSilently(t *testing.T) {
	write := func(t *testing.T, path string, body []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("corrupt root certificate", func(t *testing.T) {
		dir, _, _ := testCA(t)
		paths := caFiles(dir)
		keyBefore, err := os.ReadFile(paths.rootKey)
		if err != nil {
			t.Fatal(err)
		}
		write(t, paths.rootCert, []byte("not a certificate"))
		if _, err := ensureCA(dir, time.Now()); err == nil {
			t.Fatal("accepted a corrupt root")
		}
		keyAfter, _ := os.ReadFile(paths.rootKey)
		if string(keyBefore) != string(keyAfter) {
			t.Error("the root key was replaced")
		}
	})

	t.Run("missing root key", func(t *testing.T) {
		dir, _, _ := testCA(t)
		if err := os.Remove(caFiles(dir).rootKey); err != nil {
			t.Fatal(err)
		}
		if _, err := ensureCA(dir, time.Now()); err == nil {
			t.Fatal("made a new root because the key was missing")
		}
	})

	t.Run("intermediate without a root", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "ca")
		write(t, caFiles(dir).intermediateCert, []byte("x"))
		if _, err := ensureCA(dir, time.Now()); err == nil {
			t.Fatal("made a new root beside an orphaned intermediate")
		}
		if _, err := os.Stat(caFiles(dir).rootCert); !errors.Is(err, os.ErrNotExist) {
			t.Error("a root certificate appeared")
		}
	})

	t.Run("unconstrained root on disk", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "ca")
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		tpl := &x509.Certificate{
			SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Unconstrained"},
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(10, 0, 0),
			IsCA: true, BasicConstraintsValid: true, MaxPathLen: 1,
			KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		}
		der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		paths := caFiles(dir)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := writeCAFiles(paths.rootCert, paths.rootKey, cert, key); err != nil {
			t.Fatal(err)
		}
		if _, err := ensureCA(dir, time.Now()); err == nil {
			t.Fatal("used an unconstrained root found on disk")
		}
		if _, err := os.Stat(paths.intermediateCert); !errors.Is(err, os.ErrNotExist) {
			t.Error("an intermediate was made under the unconstrained root")
		}
	})

	t.Run("expired root", func(t *testing.T) {
		dir, root, _ := testCA(t)
		if _, err := ensureCA(dir, root.NotAfter.Add(time.Hour)); err == nil {
			t.Fatal("kept using an expired root")
		}
	})

	t.Run("unexpected file", func(t *testing.T) {
		dir, _, _ := testCA(t)
		write(t, filepath.Join(dir, "notes.txt"), []byte("hello"))
		if _, err := ensureCA(dir, time.Now()); err == nil {
			t.Fatal("ignored an unexpected file in the authority folder")
		}
	})
}

func TestRemoveOldCaddyAuthorityOnlyTouchesTheOldAuthority(t *testing.T) {
	storage := t.TempDir()
	keep := []string{
		filepath.Join(storage, "certificates", "other", "keep.crt"),
		filepath.Join(storage, "pki", "authorities", "other", "keep.key"),
		filepath.Join(storage, "autosave.json"),
	}
	gone := []string{
		filepath.Join(storage, "certificates", "local", "harbor.local", "harbor.local.crt"),
		filepath.Join(storage, "pki", "authorities", "local", "root.crt"),
		filepath.Join(storage, "pki", "authorities", "local", "root.key"),
	}
	for _, p := range append(append([]string{}, keep...), gone...) {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	migrated, err := removeOldCaddyAuthority(storage)
	if err != nil || !migrated {
		t.Fatalf("removeOldCaddyAuthority: %v, %v", migrated, err)
	}
	for _, p := range gone {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s still there", p)
		}
	}
	for _, p := range keep {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was deleted: %v", p, err)
		}
	}
	if migrated, err := removeOldCaddyAuthority(storage); err != nil || migrated {
		t.Errorf("second removal: %v, %v", migrated, err)
	}
}
