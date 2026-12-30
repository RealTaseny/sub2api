package remotebrowserd

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/proxyurl"
	"github.com/Wei-Shaw/sub2api/internal/pkg/proxyutil"
	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
)

var errBlockedDestination = errors.New("remote browser destination blocked")

// The upstream is an administrator-configured proxy, not a web destination.
// Only a direct connection is allowed to resolve the destination locally.
type proxyBridge struct {
	server    *http.Server
	transport *http.Transport
	forward   *httputil.ReverseProxy
	upstream  *url.URL
	timeout   time.Duration
	cancel    context.CancelFunc
}

func newProxyBridge(raw string, timeout time.Duration) (*proxyBridge, error) {
	_, upstream, err := proxyurl.Parse(raw)
	if err != nil || raw != "" && upstream == nil || upstream != nil &&
		(upstream.RawQuery != "" || upstream.Fragment != "" || upstream.Path != "" && upstream.Path != "/") {
		return nil, errors.New("invalid account proxy")
	}
	tr := &http.Transport{
		DialContext: bridgeDialer(upstream, timeout).DialContext, DisableCompression: true,
		IdleConnTimeout: 30 * time.Second, TLSHandshakeTimeout: timeout,
		ResponseHeaderTimeout: 30 * time.Second,
	}
	if err := proxyutil.ConfigureTransportProxy(tr, upstream); err != nil {
		return nil, errors.New("invalid account proxy")
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	b := &proxyBridge{upstream: upstream, timeout: timeout, transport: tr, cancel: cancel}
	// Rewrite strips hop-by-hop, forwarding and proxy authorization headers.
	// Use the transport's explicit proxy settings even if NO_PROXY is set.
	b.forward = &httputil.ReverseProxy{
		Transport: tr,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.Host = r.In.URL.Host
			r.Out.Header.Del("Proxy-Authorization")
			r.Out.Header.Del("X-Real-IP")
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "proxy unavailable", http.StatusBadGateway)
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.StatusCode == http.StatusProxyAuthRequired {
				return errors.New("account proxy rejected request")
			}
			return nil
		},
		ErrorLog: log.New(io.Discard, "", 0),
	}
	b.server = &http.Server{
		Addr: ln.Addr().String(), Handler: b, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx },
		ErrorLog:    log.New(io.Discard, "", 0),
	}
	go func() { _ = b.server.Serve(ln) }()
	return b, nil
}

func (b *proxyBridge) URL() string { return "http://" + b.server.Addr }

func (b *proxyBridge) Close() error {
	b.cancel() // Includes hijacked CONNECT tunnels, which Server.Close skips.
	b.transport.CloseIdleConnections()
	return b.server.Close()
}

func bridgeDialer(upstream *url.URL, timeout time.Duration) *net.Dialer {
	dialer := &net.Dialer{Timeout: timeout}
	if upstream == nil {
		dialer.Control = guardResolvedIP
	}
	return dialer
}

var blockedNetworks = [...]netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("2002::/16"),
}

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return false
	}
	for _, network := range blockedNetworks {
		if network.Contains(ip) {
			return false
		}
	}
	return true
}

// Control is called after DNS resolution for each individual connect attempt,
// including a fallback address chosen by the dual-stack dialer.
func guardResolvedIP(_, address string, _ syscall.RawConn) error {
	addr, err := netip.ParseAddrPort(address)
	if err != nil || !publicIP(addr.Addr()) {
		return errBlockedDestination
	}
	return nil
}

func webDestination(host, port string) bool {
	if port != "443" && port != "80" {
		return false
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if urlvalidator.IsBlockedHost(host) {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return publicIP(ip)
	}
	if len(host) > 253 || !strings.Contains(host, ".") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".home.arpa") {
		return false
	}
	// Some proxies interpret abbreviated, octal and hexadecimal forms of IPs.
	// Only accept DNS names with a nonnumeric final label.
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	last := labels[len(labels)-1]
	return strings.Trim(last, "0123456789") != "" && !strings.HasPrefix(last, "0x")
}

func (b *proxyBridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u := r.URL
	port := u.Port()
	if r.Method == http.MethodConnect {
		if u.Scheme != "" || u.User != nil || u.Path != "" || !webDestination(u.Hostname(), port) {
			http.Error(w, "blocked", http.StatusForbidden)
			return
		}
		b.tunnel(w, r)
		return
	}
	if port == "" {
		port = "80"
	}
	if u.Scheme != "http" || u.User != nil || !webDestination(u.Hostname(), port) {
		http.Error(w, "blocked", http.StatusForbidden)
		return
	}
	b.forward.ServeHTTP(w, r)
}

func (b *proxyBridge) tunnel(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), b.timeout)
	up, err := b.dialTunnel(ctx, r.URL.Host)
	cancel()
	if err != nil {
		http.Error(w, "proxy unavailable", http.StatusBadGateway)
		return
	}
	defer up.Close()
	down, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer down.Close()
	if _, err := rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil || rw.Flush() != nil {
		return
	}
	stop := context.AfterFunc(r.Context(), func() { _ = up.Close(); _ = down.Close() })
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(up, rw.Reader)
		_ = up.Close()
	}()
	_, _ = io.Copy(down, up)
	_ = down.Close()
	<-done
}

// Preserve any tunnel bytes coalesced with the upstream's 200 response.
type bufferedTunnel struct {
	net.Conn
	reader *bufio.Reader
}

func (c *bufferedTunnel) Read(p []byte) (int, error) { return c.reader.Read(p) }

func (b *proxyBridge) dialTunnel(ctx context.Context, target string) (net.Conn, error) {
	p := b.upstream
	if p == nil || p.Scheme == "socks5h" {
		return b.transport.DialContext(ctx, "tcp", target)
	}
	port := p.Port()
	if port == "" {
		port = "80"
		if p.Scheme == "https" {
			port = "443"
		}
	}
	conn, err := b.transport.DialContext(ctx, "tcp", net.JoinHostPort(p.Hostname(), port))
	if err != nil {
		return nil, err
	}
	// Closing a session must also interrupt a proxy that never answers CONNECT.
	rawConn := conn
	stop := context.AfterFunc(ctx, func() { _ = rawConn.Close() })
	defer stop()
	ok := false
	defer func() {
		if !ok {
			_ = conn.Close()
		}
	}()
	deadline, _ := ctx.Deadline()
	if err = conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	if p.Scheme == "https" {
		cfg := b.transport.TLSClientConfig.Clone()
		if cfg == nil {
			cfg = &tls.Config{MinVersion: tls.VersionTLS12}
		}
		cfg.ServerName = p.Hostname()
		tlsConn := tls.Client(conn, cfg)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return nil, err
		}
		conn = tlsConn
	}
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: target}, Host: target, Header: make(http.Header)}
	if p.User != nil {
		pass, _ := p.User.Password()
		req.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(p.User.Username()+":"+pass)))
	}
	if err = req.Write(conn); err != nil {
		return nil, err
	}
	// Bound the proxy response headers. The limit is removed for tunneled bytes.
	limited := &io.LimitedReader{R: conn, N: 64 << 10}
	reader := bufio.NewReader(limited)
	resp, err := http.ReadResponse(reader, req)
	if err != nil || resp.StatusCode != http.StatusOK || limited.N == 0 {
		return nil, errors.New("account proxy CONNECT failed")
	}
	limited.N = 1<<63 - 1
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	ok = true
	return &bufferedTunnel{Conn: conn, reader: reader}, nil
}
