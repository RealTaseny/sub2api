package remotebrowserd

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/net/dns/dnsmessage"
)

const mockProxyUser = "browser"
const mockProxyPassword = "test:p@ss/word"

func withProxyCredentials(raw string) string {
	return strings.Replace(raw, "://", "://"+url.UserPassword(mockProxyUser, mockProxyPassword).String()+"@", 1)
}

func hasProxyAuth(req *http.Request) bool {
	return req.Header.Get("Proxy-Authorization") == "Basic "+base64.StdEncoding.EncodeToString([]byte(mockProxyUser+":"+mockProxyPassword))
}

func testBridge(t *testing.T, raw string) *proxyBridge {
	t.Helper()
	b, err := newProxyBridge(raw, 2*time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { _ = b.Close() })
	return b
}

func requestBridge(t *testing.T, b *proxyBridge, method, target string) (*http.Response, net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", b.server.Addr, time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
	_, err = fmt.Fprintf(conn, "%s %s HTTP/1.1\r\nHost: %s\r\nProxy-Authorization: Basic from-browser\r\n\r\n", method, target, "ignored.invalid")
	require.NoError(t, err)
	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, &http.Request{Method: method})
	require.NoError(t, err)
	return resp, conn, reader
}

func assertBridgeForwards(t *testing.T, b *proxyBridge) {
	t.Helper()
	resp, conn, reader := requestBridge(t, b, "CONNECT", "auth.openai.com:443")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	_, err := io.WriteString(conn, "test")
	require.NoError(t, err)
	payload := make([]byte, 4)
	_, err = io.ReadFull(reader, payload)
	require.NoError(t, err)
	require.Equal(t, "test", string(payload))
	_ = conn.Close()
	resp, _, _ = requestBridge(t, b, "GET", "http://auth.openai.com/api/accounts/authorize?test=1")
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, "via-proxy", string(data))
}

func TestProxyBridgeHTTPAndHTTPSAuthentication(t *testing.T) {
	for _, scheme := range []string{"http", "https"} {
		t.Run(scheme, func(t *testing.T) {
			var accepted atomic.Int32
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !hasProxyAuth(r) {
					w.WriteHeader(http.StatusProxyAuthRequired)
					return
				}
				accepted.Add(1)
				if r.Method == http.MethodConnect && r.Host == "auth.openai.com:443" {
					conn, rw, err := w.(http.Hijacker).Hijack()
					if err != nil {
						t.Error(err)
						return
					}
					defer conn.Close()
					_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\n\r\n")
					_, _ = io.CopyN(conn, rw, 4)
					return
				}
				if r.Method != "GET" || r.URL.String() != "http://auth.openai.com/api/accounts/authorize?test=1" {
					t.Error("unexpected login target")
					w.WriteHeader(400)
					return
				}
				_, _ = io.WriteString(w, "via-proxy")
			}))
			server.Config.ErrorLog = log.New(io.Discard, "", 0)
			if scheme == "https" {
				server.StartTLS()
			} else {
				server.Start()
			}
			defer server.Close()
			b := testBridge(t, withProxyCredentials(server.URL))
			if scheme == "https" {
				// An untrusted proxy certificate must fail before sending credentials.
				untrusted := testBridge(t, withProxyCredentials(server.URL))
				resp, _, _ := requestBridge(t, untrusted, "CONNECT", "auth.openai.com:443")
				require.Equal(t, http.StatusBadGateway, resp.StatusCode)
				roots := x509.NewCertPool()
				roots.AddCert(server.Certificate())
				b.transport.TLSClientConfig = &tls.Config{RootCAs: roots}
			}
			assertBridgeForwards(t, b)
			require.Equal(t, int32(2), accepted.Load())
			rejected := testBridge(t, server.URL)
			rejected.transport.TLSClientConfig = b.transport.TLSClientConfig
			for method, target := range map[string]string{"GET": "http://auth.openai.com/login", "CONNECT": "auth.openai.com:443"} {
				resp, _, _ := requestBridge(t, rejected, method, target)
				require.Equal(t, http.StatusBadGateway, resp.StatusCode)
			}
			require.Equal(t, int32(2), accepted.Load())
		})
	}
}

// authenticatedSOCKS accepts only RFC 1929 credentials and a domain-name
// address. Sending a locally resolved IP instead of the hostname fails.
func authenticatedSOCKS(t *testing.T, serve func(net.Conn, string)) string {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Go(func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(15 * time.Second))
				read := func(n int) []byte {
					buf := make([]byte, n)
					if _, err := io.ReadFull(c, buf); err != nil {
						return nil
					}
					return buf
				}
				prefixed := func() string {
					n := read(1)
					if n == nil {
						return ""
					}
					return string(read(int(n[0])))
				}
				if string(read(1)) != "\x05" || !strings.Contains(prefixed(), "\x02") {
					return
				}
				_, _ = c.Write([]byte{5, 2})
				if string(read(1)) != "\x01" || prefixed() != mockProxyUser || prefixed() != mockProxyPassword {
					_, _ = c.Write([]byte{1, 1})
					return
				}
				_, _ = c.Write([]byte{1, 0})
				if string(read(4)) != "\x05\x01\x00\x03" {
					return
				}
				host, port := prefixed(), read(2)
				if host == "" || port == nil {
					return
				}
				_, _ = c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
				serve(c, net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(port)))))
			})
		}
	})
	t.Cleanup(func() { _ = ln.Close(); wg.Wait() })
	return ln.Addr().String()
}

func TestProxyBridgeSOCKSRemoteDNS(t *testing.T) {
	for _, scheme := range []string{"socks5", "socks5h"} {
		t.Run(scheme, func(t *testing.T) {
			addr := authenticatedSOCKS(t, func(c net.Conn, target string) {
				switch target {
				case "auth.openai.com:443":
					_, _ = io.CopyN(c, c, 4)
				case "auth.openai.com:80":
					r, err := http.ReadRequest(bufio.NewReader(c))
					if err != nil || r.Host != "auth.openai.com" || r.URL.Path != "/api/accounts/authorize" || r.Header.Get("Proxy-Authorization") != "" {
						t.Error("invalid request or leaked proxy credentials")
						return
					}
					_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 9\r\nConnection: close\r\n\r\nvia-proxy")
				default:
					t.Error("unexpected domain or port")
				}
			})
			b := testBridge(t, withProxyCredentials(scheme+"://"+addr))
			assertBridgeForwards(t, b)
			bad := testBridge(t, scheme+"://bad:credentials@"+addr)
			resp, _, _ := requestBridge(t, bad, "CONNECT", "auth.openai.com:443")
			require.Equal(t, http.StatusBadGateway, resp.StatusCode)
		})
	}
}

func TestProxyBridgeFailClosed(t *testing.T) {
	for _, raw := range []string{"  ", "ftp://user:secret@invalid", "https://:bogus", "socks5h://"} {
		_, err := newProxyBridge(raw, time.Second)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "secret")
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())
	for _, scheme := range []string{"http", "https", "socks5", "socks5h"} {
		t.Run(scheme, func(t *testing.T) {
			b := testBridge(t, withProxyCredentials(scheme+"://"+addr))
			dial := b.transport.DialContext
			b.transport.DialContext = func(ctx context.Context, network, target string) (net.Conn, error) {
				if target != addr && !strings.HasPrefix(scheme, "socks") {
					t.Error("attempted to bypass configured proxy")
					return nil, errBlockedDestination
				}
				return dial(ctx, network, target)
			}
			for method, target := range map[string]string{"GET": "http://login.invalid/", "CONNECT": "login.invalid:443"} {
				resp, _, _ := requestBridge(t, b, method, target)
				require.Equal(t, http.StatusBadGateway, resp.StatusCode)
				data, err := io.ReadAll(resp.Body)
				require.NoError(t, err)
				require.NotContains(t, string(data), mockProxyPassword)
			}
		})
	}
}

func TestProxyBridgeBlocksInternalTargetsAndRebinding(t *testing.T) {
	b := testBridge(t, "")
	for _, host := range []string{"127.0.0.1", "127.0.0.2", "169.254.169.254", "10.0.0.2", "172.18.0.1", "192.168.0.2", "100.100.100.200", "[fc00::2]", "[fe80::1]", "[::1]", "[::ffff:127.0.0.1]", "0.0.0.0", "postgres", "redis", "remote-browser", "sub2api", "localhost.", "db.local", "service.internal", "api.localhost", "127.1", "0x7f.0.0.1", "0177.0.0.1", "2130706433"} {
		for method, target := range map[string]string{"GET": "http://" + host + "/", "CONNECT": host + ":443"} {
			resp, _, _ := requestBridge(t, b, method, target)
			require.Equal(t, http.StatusForbidden, resp.StatusCode, target)
		}
	}
	for _, target := range []string{"auth.openai.com:8080", "example.com:22", "example.com:5432"} {
		resp, _, _ := requestBridge(t, b, "CONNECT", target)
		require.Equal(t, http.StatusForbidden, resp.StatusCode)
	}
	// Exercise the actual direct dialer after resolution using a live listener.
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	_, err = b.transport.DialContext(t.Context(), "tcp4", ln.Addr().String())
	require.ErrorIs(t, err, errBlockedDestination)
	require.True(t, webDestination("auth.openai.com", "443"))
	require.ErrorIs(t, guardResolvedIP("tcp", "192.168.0.1:443", nil), errBlockedDestination)
	require.NoError(t, guardResolvedIP("tcp", "8.8.8.8:443", nil))
}

func TestProxyBridgeRejectsDNSRebindingAtConnect(t *testing.T) {
	// First the DNS name resolves publicly. Once the dialer resolves it
	// again, DNS points at a real local listener. No public IP is dialled.
	dns, err := net.ListenPacket("udp4", "127.0.0.1:0")
	require.NoError(t, err)
	defer dns.Close()
	var replies atomic.Int32
	go func() {
		buf := make([]byte, 2048)
		for {
			n, peer, err := dns.ReadFrom(buf)
			if err != nil {
				return
			}
			var msg dnsmessage.Message
			if msg.Unpack(buf[:n]) != nil || len(msg.Questions) != 1 {
				return
			}
			ip := [4]byte{93, 184, 216, 34}
			if replies.Add(1) > 1 {
				ip = [4]byte{127, 0, 0, 1}
			}
			msg.Header.Response = true
			msg.Header.RecursionAvailable = true
			msg.Answers = []dnsmessage.Resource{{
				Header: dnsmessage.ResourceHeader{Name: msg.Questions[0].Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET},
				Body:   &dnsmessage.AResource{A: ip},
			}}
			response, err := msg.Pack()
			if err != nil {
				return
			}
			_, _ = dns.WriteTo(response, peer)
		}
	}()
	dialer := bridgeDialer(nil, 2*time.Second)
	dialer.Resolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp4", dns.LocalAddr().String())
	}}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	const hostname = "login-fixture.example."
	require.True(t, webDestination(hostname, "443"))
	addrs, err := dialer.Resolver.LookupIP(ctx, "ip4", hostname)
	require.NoError(t, err)
	require.Equal(t, "93.184.216.34", addrs[0].String())
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	conn, err := dialer.DialContext(ctx, "tcp4", net.JoinHostPort(hostname, port))
	if conn != nil {
		_ = conn.Close()
	}
	require.ErrorIs(t, err, errBlockedDestination)
	require.Equal(t, int32(2), replies.Load())
}
