package gateway

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

type ctxKey int

const secureKey ctxKey = iota

// Secure reports whether the request reached the gateway through the HTTPS front listener, so the page the browser
// sees is https:// although the gateway itself speaks plain HTTP.
func Secure(r *http.Request) bool {
	v, _ := r.Context().Value(secureKey).(bool)
	return v
}

// unknownClient stands in for a client address that Caddy didn't pass on. It isn't a loopback address, so the
// request gets the LAN rules.
var unknownClient = netip.AddrFrom4([4]byte{})

// startFront binds Options.FrontAddr, the loopback listener the HTTPS server (Caddy) proxies to. Called with g.mu
// held once the main listener is up. A failure is logged and HTTPS simply isn't available.
//
// The gateway never trusts forwarding headers on its other listeners: a connection from 127.0.0.1 is the Mac itself
// and gets the Mac's full access. Caddy's connections to that listener come from 127.0.0.1 too, so they would turn
// every LAN client into "the Mac". The front listener is separate for that reason. Every request on it is a LAN
// request: its client is the address Caddy put in X-Forwarded-For, or an unknown non-loopback one.
func (g *Gateway) startFront() {
	addr := g.o.FrontAddr
	if addr == "" || g.front != nil {
		return
	}
	host, _, err := net.SplitHostPort(addr)
	if ip, perr := netip.ParseAddr(host); err != nil || perr != nil || !ip.IsLoopback() {
		g.log.Error("gateway: the front listener must be on a loopback address", "addr", addr)
		return
	}
	ln, err := listen(addr)
	if err != nil {
		g.log.Warn("gateway: can't listen for the HTTPS server", "addr", addr, "err", err)
		return
	}
	srv := &http.Server{
		Handler:           g.frontHandler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(g.log.Handler(), slog.LevelDebug),
	}
	g.front = srv
	g.serveOne(srv, ln)
	g.log.Info("gateway: listening for the HTTPS server", "addr", addr)
}

func (g *Gateway) closeFront() {
	if g.front != nil {
		_ = g.front.Close()
		g.front = nil
	}
}

func (g *Gateway) frontHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(context.WithValue(r.Context(), secureKey, true))
		r.RemoteAddr = net.JoinHostPort(forwardedClient(r).String(), "0")
		g.h.ServeHTTP(w, r)
	})
}

// forwardedClient is the last address in X-Forwarded-For, which is the one Caddy added, or unknownClient when the
// header is missing, malformed or names a loopback address.
func forwardedClient(r *http.Request) netip.Addr {
	v := r.Header.Get("X-Forwarded-For")
	if i := strings.LastIndexByte(v, ','); i >= 0 {
		v = v[i+1:]
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(v))
	if err != nil {
		return unknownClient
	}
	if ip = ip.Unmap().WithZone(""); ip.IsLoopback() || !ip.IsValid() {
		return unknownClient
	}
	return ip
}
