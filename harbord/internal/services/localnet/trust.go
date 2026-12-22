package localnet

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Download paths under /trust/, which the gateway serves on plain HTTP so a device can fetch the certificate before
// it trusts anything.
const (
	TrustPEMPath     = "/trust/snug-harbor-root.crt"
	TrustProfilePath = "/trust/snug-harbor.mobileconfig"
)

// RootSource provides the root certificate (*Caddy).
type RootSource interface {
	Root() (*Root, error)
}

// TrustHandler serves the root certificate for download: as a PEM .crt for Mac, Windows, Android and Linux, and as a
// configuration profile for iPhone, iPad and Mac. Only the public certificate is served, never a key.
func TrustHandler(src RootSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var serve func(*Root) (contentType, filename string, body []byte)
		switch r.URL.Path {
		case TrustPEMPath:
			serve = func(root *Root) (string, string, []byte) {
				return "application/x-x509-ca-cert", "SnugHarbor-Local-CA.crt", root.PEM
			}
		case TrustProfilePath:
			serve = func(root *Root) (string, string, []byte) {
				return "application/x-apple-aspen-config", "SnugHarbor-Local-CA.mobileconfig", MobileConfig(root.DER)
			}
		default:
			http.NotFound(w, r)
			return
		}
		root, err := src.Root()
		if errors.Is(err, ErrNoRoot) {
			http.Error(w, "The certificate isn't ready yet. Turn on sharing and try again in a minute.", http.StatusServiceUnavailable)
			return
		}
		if err != nil {
			http.Error(w, "The certificate can't be read.", http.StatusInternalServerError)
			return
		}
		ct, name, body := serve(root)
		h := w.Header()
		h.Set("Content-Type", ct)
		h.Set("Content-Disposition", `attachment; filename="`+name+`"`)
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodHead {
			_, _ = w.Write(body)
		}
	})
}

// MobileConfig returns an Apple configuration profile that installs der as a trusted root certificate. Its
// identifiers come from the certificate, so installing a new certificate replaces the old profile instead of adding
// a second one. The profile is unsigned, so iOS and macOS show it as "Not Signed" before it's installed.
func MobileConfig(der []byte) []byte {
	sum := sha256.Sum256(der)
	uuid := func(salt byte) string {
		b := sha256.Sum256(append([]byte{salt}, sum[:]...))
		return fmt.Sprintf("%X-%X-%X-%X-%X", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
	}
	var s strings.Builder
	s.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>PayloadContent</key>
	<array>
		<dict>
			<key>PayloadCertificateFileName</key>
			<string>SnugHarbor-Local-CA.cer</string>
			<key>PayloadContent</key>
			<data>`)
	s.WriteString(base64.StdEncoding.EncodeToString(der))
	s.WriteString(`</data>
			<key>PayloadDescription</key>
			<string>Lets this device trust the HTTPS names Snug Harbor serves on your home network.</string>
			<key>PayloadDisplayName</key>
			<string>Snug Harbor Local CA</string>
			<key>PayloadIdentifier</key>
			<string>io.github.atiannicelli.snug-harbor.local-ca.root</string>
			<key>PayloadType</key>
			<string>com.apple.security.root</string>
			<key>PayloadUUID</key>
			<string>` + uuid(1) + `</string>
			<key>PayloadVersion</key>
			<integer>1</integer>
		</dict>
	</array>
	<key>PayloadDescription</key>
	<string>Trusts the Snug Harbor local certificate authority.</string>
	<key>PayloadDisplayName</key>
	<string>Snug Harbor Local CA</string>
	<key>PayloadIdentifier</key>
	<string>io.github.atiannicelli.snug-harbor.local-ca</string>
	<key>PayloadOrganization</key>
	<string>Snug Harbor</string>
	<key>PayloadRemovalDisallowed</key>
	<false/>
	<key>PayloadType</key>
	<string>Configuration</string>
	<key>PayloadUUID</key>
	<string>` + uuid(2) + `</string>
	<key>PayloadVersion</key>
	<integer>1</integer>
</dict>
</plist>
`)
	return []byte(s.String())
}
