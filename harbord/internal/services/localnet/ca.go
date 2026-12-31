package localnet

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// The local certificate authority is made by harbord, not Caddy, so its root and intermediate can carry critical
// name constraints: they may only vouch for names under .local and .home.arpa and for private, unique-local and
// link-local addresses. A device that installs the root is not trusting this Mac for the whole web, and whoever
// copies the keys cannot impersonate a public site to it. Loopback and localhost are deliberately left out: Caddy
// serves no such name, and adding one later means a new root that every device installs again.
//
// Caddy is handed both certificates and keys in the Caddyfile's pki block and only issues the short-lived site
// certificates. It does not renew a supplied intermediate, so harbord reissues that one from the root before it
// expires; the root devices installed never changes. A root that is missing pieces, corrupt, expired or not
// constrained as below is an error rather than a silent new authority: replacing the trust anchor without telling
// anyone would leave every device showing warnings with no explanation.

const (
	caRootCert         = "root.crt"
	caRootKey          = "root.key"
	caIntermediateCert = "intermediate.crt"
	caIntermediateKey  = "intermediate.key"

	caRootName         = "Snug Harbor Local Root CA"
	caIntermediateName = "Snug Harbor Local Intermediate CA"

	// The root is installed by hand on every device, so it lasts a decade; the intermediate only lives on this
	// Mac and harbord reissues it, so five years is plenty and bounds how long a copied intermediate key is useful.
	caRootYears         = 10
	caIntermediateYears = 5
	// Reissue the intermediate this long before it expires, so a Mac that is off for a while still comes back
	// with a working chain.
	caRenewBefore = 30 * 24 * time.Hour
	// Certificates start an hour in the past so a device whose clock is a little behind still accepts them.
	caClockSkew = time.Hour
)

// caPermittedDNSDomains are the only DNS names the authority may vouch for: proper subdomains of .local (Bonjour)
// and .home.arpa (RFC 8375). The leading dot is what keeps the bare names and lookalikes such as evil-local out.
var caPermittedDNSDomains = []string{".home.arpa", ".local"}

// caPermittedIPRanges are the only addresses the authority may vouch for: the private IPv4 ranges, IPv6
// unique-local and link-local. Every address in a site certificate is checked, so a certificate naming both a
// local name and a public address is rejected too.
var caPermittedIPRanges = []string{
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7", "fe80::/10",
}

// caPaths are the four files of the authority in its folder.
type caPaths struct{ rootCert, rootKey, intermediateCert, intermediateKey string }

func caFiles(dir string) caPaths {
	return caPaths{
		rootCert:         filepath.Join(dir, caRootCert),
		rootKey:          filepath.Join(dir, caRootKey),
		intermediateCert: filepath.Join(dir, caIntermediateCert),
		intermediateKey:  filepath.Join(dir, caIntermediateKey),
	}
}

// caResult says what ensureCA had to do, so the caller can log it and clear certificates Caddy cached under the
// old authority.
type caResult struct {
	// Created is true when a brand new root was made: devices must install it, and any root they installed
	// before must be removed.
	Created bool
	// IntermediateReissued is true when only the intermediate was replaced under the existing root. Devices
	// notice nothing.
	IntermediateReissued bool
}

// ensureCA makes sure dir holds a valid name-constrained root and intermediate, creating or reissuing what is
// safe to replace. See the package comment above for what is and is not replaced silently.
func ensureCA(dir string, now time.Time) (caResult, error) {
	paths := caFiles(dir)
	present, err := caPresent(dir)
	if err != nil {
		return caResult{}, err
	}
	if !present[caRootCert] && !present[caRootKey] {
		if present[caIntermediateCert] || present[caIntermediateKey] {
			return caResult{}, fmt.Errorf("localnet: %s has an intermediate but no root; refusing to make a new root silently", dir)
		}
		if err := createCA(dir, now); err != nil {
			return caResult{}, err
		}
		return caResult{Created: true}, nil
	}
	if !present[caRootCert] || !present[caRootKey] {
		return caResult{}, fmt.Errorf("localnet: %s is missing part of the root certificate authority; refusing to replace it silently", dir)
	}
	root, rootKey, err := loadCA(paths.rootCert, paths.rootKey)
	if err != nil {
		return caResult{}, fmt.Errorf("localnet: root certificate authority in %s: %w; refusing to replace it silently", dir, err)
	}
	if err := checkCA(root, root, 1, now); err != nil {
		return caResult{}, fmt.Errorf("localnet: root certificate authority in %s: %w; refusing to replace it silently", dir, err)
	}
	if err := tightenCA(dir, paths); err != nil {
		return caResult{}, err
	}
	// The intermediate is replaceable: it is signed by the root devices already trust, so reissuing it changes
	// nothing they installed. Anything wrong with it (missing, corrupt, unconstrained, expiring) is fixed by
	// making a new one from the root.
	if present[caIntermediateCert] && present[caIntermediateKey] {
		if intermediate, _, err := loadCA(paths.intermediateCert, paths.intermediateKey); err == nil &&
			checkCA(intermediate, root, 0, now) == nil && intermediate.NotAfter.After(now.Add(caRenewBefore)) {
			return caResult{}, nil
		}
	}
	if err := writeIntermediate(paths, root, rootKey, now); err != nil {
		return caResult{}, err
	}
	return caResult{IntermediateReissued: true}, nil
}

// caPresent lists which authority files exist in dir. A folder that does not exist yet, or is empty, has none;
// unexpected files are an error, so ensureCA never tramples something it does not understand.
func caPresent(dir string) (map[string]bool, error) {
	present := map[string]bool{}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return present, nil
	}
	if err != nil {
		return nil, fmt.Errorf("localnet: read %s: %w", dir, err)
	}
	for _, e := range entries {
		name := e.Name()
		switch name {
		case caRootCert, caRootKey, caIntermediateCert, caIntermediateKey:
			if !e.Type().IsRegular() {
				return nil, fmt.Errorf("localnet: %s is not a regular file", filepath.Join(dir, name))
			}
			present[name] = true
		default:
			// Leftovers of an interrupted atomic write, and dotfiles such as .DS_Store, are not authority
			// material and can be ignored.
			if strings.HasSuffix(name, ".tmp") || strings.HasPrefix(name, ".") {
				continue
			}
			return nil, fmt.Errorf("localnet: unexpected file %s in the certificate authority folder", filepath.Join(dir, name))
		}
	}
	return present, nil
}

// createCA writes a new root and intermediate into a temporary sibling folder and renames it into place, so an
// interrupted first run leaves either nothing or a complete authority, never half of one.
func createCA(dir string, now time.Time) error {
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return fmt.Errorf("localnet: create %s: %w", parent, err)
	}
	tmp, err := os.MkdirTemp(parent, ".ca-*")
	if err != nil {
		return fmt.Errorf("localnet: create certificate authority folder: %w", err)
	}
	defer os.RemoveAll(tmp)
	root, rootKey, err := makeCA(caRootName, nil, nil, 1, now, now.AddDate(caRootYears, 0, 0))
	if err != nil {
		return err
	}
	tmpPaths := caFiles(tmp)
	if err := writeCAFiles(tmpPaths.rootCert, tmpPaths.rootKey, root, rootKey); err != nil {
		return err
	}
	if err := writeIntermediate(tmpPaths, root, rootKey, now); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o700); err != nil {
		return fmt.Errorf("localnet: %s: %w", tmp, err)
	}
	// Renaming onto an existing empty folder works; onto a folder with files it fails, which is what we want if
	// something appeared since caPresent looked.
	if err := os.Rename(tmp, dir); err != nil {
		return fmt.Errorf("localnet: put certificate authority in %s: %w", dir, err)
	}
	return nil
}

// writeIntermediate makes a fresh intermediate signed by root and writes it over any existing one.
func writeIntermediate(paths caPaths, root *x509.Certificate, rootKey *ecdsa.PrivateKey, now time.Time) error {
	notAfter := now.AddDate(caIntermediateYears, 0, 0)
	if notAfter.After(root.NotAfter) {
		notAfter = root.NotAfter
	}
	intermediate, key, err := makeCA(caIntermediateName, root, rootKey, 0, now, notAfter)
	if err != nil {
		return err
	}
	return writeCAFiles(paths.intermediateCert, paths.intermediateKey, intermediate, key)
}

// makeCA creates one name-constrained CA certificate. A nil parent makes a self-signed root. maxPathLen is how
// many CA certificates may sit below this one: 1 for the root (the intermediate), 0 for the intermediate (only
// site certificates below it).
func makeCA(name string, parent *x509.Certificate, parentKey *ecdsa.PrivateKey, maxPathLen int, now, notAfter time.Time) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("localnet: make %s key: %w", name, err)
	}
	serial, err := caSerial()
	if err != nil {
		return nil, nil, err
	}
	ranges := make([]*net.IPNet, 0, len(caPermittedIPRanges))
	for _, cidr := range caPermittedIPRanges {
		_, ipnet, err := net.ParseCIDR(cidr)
		if err != nil {
			return nil, nil, fmt.Errorf("localnet: permitted range %q: %w", cidr, err)
		}
		ranges = append(ranges, ipnet)
	}
	tpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: name, Organization: []string{"Snug Harbor"}},
		NotBefore:    now.Add(-caClockSkew),
		NotAfter:     notAfter,
		IsCA:         true,
		// BasicConstraintsValid with MaxPathLenZero is how a path length of 0 is encoded rather than omitted.
		BasicConstraintsValid:       true,
		MaxPathLen:                  maxPathLen,
		MaxPathLenZero:              maxPathLen == 0,
		KeyUsage:                    x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         append([]string(nil), caPermittedDNSDomains...),
		PermittedIPRanges:           ranges,
	}
	if parent == nil {
		parent, parentKey = tpl, key
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, parent, &key.PublicKey, parentKey)
	if err != nil {
		return nil, nil, fmt.Errorf("localnet: make %s: %w", name, err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, fmt.Errorf("localnet: parse new %s: %w", name, err)
	}
	return cert, key, nil
}

// caSerial returns a random positive 128-bit serial number.
func caSerial() (*big.Int, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("localnet: make serial number: %w", err)
	}
	b[0] &= 0x7f // keep it positive without a leading zero byte
	if b[0] == 0 {
		b[0] = 1
	}
	return new(big.Int).SetBytes(b), nil
}

// writeCAFiles writes a certificate and its key as PEM, both mode 0600 like every other secret harbord writes.
func writeCAFiles(certPath, keyPath string, cert *x509.Certificate, key *ecdsa.PrivateKey) error {
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return fmt.Errorf("localnet: encode key for %s: %w", certPath, err)
	}
	if err := writeFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})); err != nil {
		return fmt.Errorf("localnet: write %s: %w", keyPath, err)
	}
	if err := writeFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})); err != nil {
		return fmt.Errorf("localnet: write %s: %w", certPath, err)
	}
	return nil
}

// loadCA reads a certificate and key pair and checks the key belongs to the certificate.
func loadCA(certPath, keyPath string) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return nil, nil, err
	}
	block, _ := pem.Decode(certPEM)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, nil, fmt.Errorf("%s is not a PEM certificate", certPath)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("parse %s: %w", certPath, err)
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, nil, err
	}
	block, _ = pem.Decode(keyPEM)
	if block == nil {
		return nil, nil, fmt.Errorf("%s is not a PEM key", keyPath)
	}
	var key *ecdsa.PrivateKey
	if parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		var ok bool
		if key, ok = parsed.(*ecdsa.PrivateKey); !ok {
			return nil, nil, fmt.Errorf("%s is not an ECDSA key", keyPath)
		}
	} else if key, err = x509.ParseECPrivateKey(block.Bytes); err != nil {
		return nil, nil, fmt.Errorf("parse %s: %w", keyPath, err)
	}
	if !key.PublicKey.Equal(cert.PublicKey) {
		return nil, nil, fmt.Errorf("%s does not match %s", keyPath, certPath)
	}
	return cert, key, nil
}

// checkCA verifies a CA certificate harbord is about to hand to Caddy: signed by parent (itself for the root),
// a CA with the expected path length, exactly the name constraints above and nothing broader, and valid now.
// Anything else is not used, so a tampered or unconstrained authority on disk fails loudly instead of being
// served.
func checkCA(cert, parent *x509.Certificate, maxPathLen int, now time.Time) error {
	if err := cert.CheckSignatureFrom(parent); err != nil {
		return fmt.Errorf("signature: %w", err)
	}
	if !cert.IsCA || !cert.BasicConstraintsValid {
		return errors.New("not a certificate authority")
	}
	if cert.KeyUsage&x509.KeyUsageCertSign == 0 {
		return errors.New("cannot sign certificates")
	}
	if maxPathLen == 0 {
		if !cert.MaxPathLenZero {
			return errors.New("path length is not 0")
		}
	} else if cert.MaxPathLen != maxPathLen || cert.MaxPathLenZero {
		return fmt.Errorf("path length is %d, want %d", cert.MaxPathLen, maxPathLen)
	}
	if now.Before(cert.NotBefore) {
		return fmt.Errorf("not valid until %s", cert.NotBefore.Format(time.RFC3339))
	}
	if !now.Before(cert.NotAfter) {
		return fmt.Errorf("expired %s", cert.NotAfter.Format(time.RFC3339))
	}
	if !cert.PermittedDNSDomainsCritical {
		return errors.New("name constraints are not critical")
	}
	if !sameStrings(cert.PermittedDNSDomains, caPermittedDNSDomains) {
		return fmt.Errorf("permitted DNS domains are %v", cert.PermittedDNSDomains)
	}
	ranges := make([]string, 0, len(cert.PermittedIPRanges))
	for _, r := range cert.PermittedIPRanges {
		ranges = append(ranges, r.String())
	}
	if !sameStrings(ranges, caPermittedIPRanges) {
		return fmt.Errorf("permitted IP ranges are %v", ranges)
	}
	if len(cert.ExcludedDNSDomains) > 0 || len(cert.ExcludedIPRanges) > 0 ||
		len(cert.PermittedEmailAddresses) > 0 || len(cert.ExcludedEmailAddresses) > 0 ||
		len(cert.PermittedURIDomains) > 0 || len(cert.ExcludedURIDomains) > 0 {
		return errors.New("unexpected name constraints")
	}
	return nil
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	as, bs := append([]string(nil), a...), append([]string(nil), b...)
	sort.Strings(as)
	sort.Strings(bs)
	for i := range as {
		if as[i] != bs[i] {
			return false
		}
	}
	return true
}

// tightenCA puts the authority folder and files back to 0700/0600 if something loosened them.
func tightenCA(dir string, paths caPaths) error {
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("localnet: %s: %w", dir, err)
	}
	for _, p := range []string{paths.rootCert, paths.rootKey, paths.intermediateCert, paths.intermediateKey} {
		if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return fmt.Errorf("localnet: %s: %w", p, err)
		}
		if err := os.Chmod(p, 0o600); err != nil {
			return fmt.Errorf("localnet: %s: %w", p, err)
		}
	}
	return nil
}

// clearCaddyLeafCache removes the site certificates Caddy cached for its local authority, so certificates issued
// under a previous authority are not served after the switch. Only that one folder is touched.
func clearCaddyLeafCache(storageDir string) error {
	dir := filepath.Join(storageDir, "certificates", "local")
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("localnet: clear cached site certificates %s: %w", dir, err)
	}
	return nil
}

// removeOldCaddyAuthority deletes the unconstrained authority Caddy used to make for itself, keys included, once
// harbord's constrained one exists. It reports whether there was one, which is also the sign that this install
// still has to migrate: if removing it or the cached site certificates fails, the next apply tries again because
// the old authority is still there.
func removeOldCaddyAuthority(storageDir string) (bool, error) {
	dir := filepath.Join(storageDir, "pki", "authorities", "local")
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("localnet: %s: %w", dir, err)
	}
	// Cached site certificates first: while the old authority folder remains, a failure here is retried.
	if err := clearCaddyLeafCache(storageDir); err != nil {
		return true, err
	}
	if err := os.RemoveAll(dir); err != nil {
		return true, fmt.Errorf("localnet: remove old certificate authority %s: %w", dir, err)
	}
	return true, nil
}
