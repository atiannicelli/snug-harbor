package gateway

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// doFront sends a request the way Caddy does: from a loopback connection, with X-Forwarded-For set.
func doFront(f *fixture, method, path string, header map[string]string) *http.Response {
	r := httptest.NewRequest(method, "http://harbor.local"+path, strings.NewReader(""))
	r.RemoteAddr = "127.0.0.1:50000"
	for k, v := range header {
		if k == "Host" {
			r.Host = v
			continue
		}
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.g.frontHandler().ServeHTTP(rec, r)
	return rec.Result()
}

func TestFrontRequestsGetTheLANRules(t *testing.T) {
	f := newFixture(t, "")
	f.g.lanOn.Store(true)

	// On the main listener a loopback peer is the Mac itself and may use any method the route accepts.
	if resp := f.do(req{method: http.MethodDelete, path: "/api/v1/stores/x"}); resp.StatusCode == http.StatusMethodNotAllowed {
		t.Fatalf("the Mac itself got %d", resp.StatusCode)
	}
	// Through the front listener the same loopback peer is a LAN client, and the LAN is read-only.
	resp := doFront(f, http.MethodDelete, "/api/v1/stores/x", map[string]string{"X-Forwarded-For": "192.168.1.50"})
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("DELETE through the front listener: %d, want 405", resp.StatusCode)
	}
	// Ask is writable for the LAN.
	resp = doFront(f, http.MethodPost, "/api/v1/ask/sessions", map[string]string{
		"X-Forwarded-For": "192.168.1.50", "Origin": "https://harbor.local",
	})
	if resp.StatusCode != http.StatusOK {
		t.Errorf("POST to Ask from an https origin: %d, want 200", resp.StatusCode)
	}
}

func TestFrontNeverTrustsALoopbackOrMissingClient(t *testing.T) {
	f := newFixture(t, "")
	f.g.lanOn.Store(true)
	for name, xff := range map[string]string{
		"missing":   "",
		"loopback":  "127.0.0.1",
		"loopback6": "::1",
		"garbage":   "not-an-ip",
		"mapped":    "::ffff:127.0.0.1",
	} {
		h := map[string]string{}
		if xff != "" {
			h["X-Forwarded-For"] = xff
		}
		if resp := doFront(f, http.MethodDelete, "/api/v1/stores/x", h); resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s: DELETE got %d, want 405", name, resp.StatusCode)
		}
	}
}

func TestFrontTakesTheLastForwardedAddress(t *testing.T) {
	f := newFixture(t, "")
	f.g.lanOn.Store(true)
	// A client that sends its own X-Forwarded-For can't pick the address: Caddy's entry is the last one.
	resp := doFront(f, http.MethodDelete, "/api/v1/stores/x", map[string]string{"X-Forwarded-For": "127.0.0.1, 192.168.1.50"})
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("got %d, want 405", resp.StatusCode)
	}
	if got := forwardedClient(httptest.NewRequest("GET", "/", nil)); got != unknownClient {
		t.Errorf("no header: %v", got)
	}
}

func TestFrontServesNothingWhileSharingIsOff(t *testing.T) {
	f := newFixture(t, "")
	f.g.lanOn.Store(false)
	defer func() {
		if v := recover(); v != http.ErrAbortHandler {
			t.Errorf("recovered %v, want the connection aborted", v)
		}
	}()
	doFront(f, http.MethodGet, "/", map[string]string{"X-Forwarded-For": "192.168.1.50"})
}

func TestSecureOriginMatchesTheHTTPSHost(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Host = "snugharbor.home.arpa"
	r.Header.Set("Origin", "https://snugharbor.home.arpa")
	if SameOrigin(r) {
		t.Error("an https origin matched a plain-HTTP request")
	}
	r = r.WithContext(contextSecure(r))
	if !SameOrigin(r) {
		t.Error("an https origin didn't match the https request")
	}
	r.Header.Set("Origin", "http://snugharbor.home.arpa")
	if SameOrigin(r) {
		t.Error("an http origin matched an https request")
	}
}

func TestFrontMustBeOnLoopback(t *testing.T) {
	f := newFixture(t, "")
	f.g.o.FrontAddr = "0.0.0.0:0"
	f.g.startFront()
	if f.g.front != nil {
		t.Fatal("bound a front listener on a non-loopback address")
	}
}

func TestFrontServesOverTCP(t *testing.T) {
	f := newFixture(t, "")
	f.g.lanOn.Store(true)
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := free.Addr().String()
	free.Close()
	f.g.o.FrontAddr = addr
	f.g.startFront()
	defer f.g.closeFront()
	if f.g.front == nil {
		t.Fatal("front listener not started")
	}
	rq, _ := http.NewRequest(http.MethodDelete, "http://"+addr+"/api/v1/stores/x", nil)
	rq.Header.Set("X-Forwarded-For", "192.168.1.50")
	resp, err := http.DefaultClient.Do(rq)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("DELETE over the front listener: %d, want 405", resp.StatusCode)
	}
}

func contextSecure(r *http.Request) context.Context {
	return context.WithValue(r.Context(), secureKey, true)
}
