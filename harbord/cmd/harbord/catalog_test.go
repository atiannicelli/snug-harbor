package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aead.dev/minisign"
)

func TestCatalogKeygenPublicKeyFormat(t *testing.T) {
	// Cheap substitutes: production keygen (minisign.GenerateKey +
	// EncryptKey) makes post-quantum SLH-DSA keys and runs scrypt at
	// sensitive limits, ~43s under -race, for a format check.
	// TestCatalogKeygenSLHDSA below covers the real thing.
	encrypt := func(string, minisign.PrivateKey) ([]byte, error) { return []byte("fixture key\n"), nil }
	checkKeygenFormat(t, func(out string) int { return catalogKeygen(out, minisign.GenerateEdDSAKey, encrypt) })
}

// TestCatalogKeygenSLHDSA exercises the production key generator end to end.
// It is gated because SLH-DSA keygen is deliberately expensive; CI runs it
// nightly and on manual dispatch of harbord.yml. Run locally with:
//
//	HARBOR_SLOW_TESTS=1 go test -run TestCatalogKeygenSLHDSA ./cmd/harbord/
func TestCatalogKeygenSLHDSA(t *testing.T) {
	if os.Getenv("HARBOR_SLOW_TESTS") != "1" {
		t.Skip("set HARBOR_SLOW_TESTS=1 to run the SLH-DSA keygen test")
	}
	checkKeygenFormat(t, func(out string) int { return catalogCmd([]string{"keygen", "--out", out}) })
}

func checkKeygenFormat(t *testing.T, keygen func(out string) int) {
	t.Helper()
	t.Setenv("MINISIGN_PASSWORD", "test")
	out := filepath.Join(t.TempDir(), "catalog")
	if got := keygen(out); got != 0 {
		t.Fatalf("keygen returned %d", got)
	}

	if _, err := os.Stat(out + ".key"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(data), "\n") {
		t.Fatal("public key file must end with a newline")
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("public key file has %d lines, want 2", len(lines))
	}
	var pub minisign.PublicKey
	if err := pub.UnmarshalText(data); err != nil {
		t.Fatal(err)
	}
	if lines[1] != pub.String() {
		t.Fatal("last line is not the public key")
	}
}
