// Package localnet runs the two servers that give every device on the home network a name for the Mac and a
// certificate for it: AdGuard Home (DNS with ad blocking) and Caddy (HTTPS from a local certificate authority).
//
// Both are stowed runtimes that harbord supervises like Ollama. They run only while LAN sharing is on, so a laptop on
// a café network never serves DNS or HTTPS to strangers, and both follow the Mac's address: DNS answers with it and
// the certificate names it.
package localnet

import (
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/atiannicelli/snug-harbor/harbord/internal/core"
)

// The names the Mac answers to on the home network.
const (
	// NameHome is the DNS name AdGuard Home resolves, under the .home.arpa domain reserved for home networks
	// (RFC 8375).
	NameHome = "snugharbor.home.arpa"
	// NameLocal is the Bonjour name of the Mac. AdGuard Home also answers it for devices that don't do mDNS, such as
	// many Android phones and TVs.
	NameLocal = "snugharbor.local"
	// NameLegacy is the name from before the others; existing bookmarks, QR codes and Immich and Jellyfin clients
	// use it.
	NameLegacy = "harbor.local"
)

// Names returns the host names the Mac answers to, in the order they are listed to the user.
func Names() []string { return []string{NameHome, NameLocal, NameLegacy} }

// Follower is a service that runs while LAN sharing is on and tracks the Mac's address. The LAN manager calls
// Follow whenever either changes. addr is invalid when the Mac has no IPv4 address. Follow must not block or call
// back into the manager.
type Follower interface {
	Follow(sharing bool, addr netip.Addr)
}

// runtimeEntry is a stowed runtime: its folder and the binary found in it.
type runtimeEntry struct {
	storeID, dir, binary, version string
}

// findBinary returns the executable called name inside dir.
func findBinary(dir, name string) (string, error) {
	if dir == "" {
		return "", fmt.Errorf("localnet: no runtime directory: %w", core.ErrFormat)
	}
	var found string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Name() != name {
			return nil
		}
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0 {
			found = p
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("localnet: scan %s: %w", dir, err)
	}
	if found == "" {
		return "", fmt.Errorf("localnet: %s not found in %s: %w", name, dir, core.ErrFormat)
	}
	return found, nil
}

// hostList returns the names with duplicates and blanks removed, lower case and sorted, so equal sets produce equal
// config files.
func hostList(extra ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, n := range append(Names(), extra...) {
		n = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(n), "."))
		if n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}
