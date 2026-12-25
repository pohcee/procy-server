package clienttunnel

import (
	"context"
	"crypto/tls"
	"embed"
	_ "embed" //to embed CSS
	"errors"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/asaskevich/govalidator"
	"github.com/gorilla/mux"
	"github.com/rs/cors"

	"github.com/pohcee/procy-server/server/acme"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/security"
)

//go:embed css/tunnel-proxy.css
var tunnelProxyCSS embed.FS

// semantic.css was deminified via js-beautify
//
//go:embed css/semantic.css
var semanticCSS embed.FS

type InternalTunnelProxyConfig struct {
	Host         string   `mapstructure:"tunnel_host"`
	CertFile     string   `mapstructure:"tunnel_proxy_cert_file"`
	KeyFile      string   `mapstructure:"tunnel_proxy_key_file"`
	EnableAcme   bool     `mapstructure:"tunnel_enable_acme"`
	NovncRoot    string   `mapstructure:"novnc_root"`
	TLSMin       string   `mapstructure:"tls_min"`
	GuacdAddress string   `mapstructure:"guacd_address"`
	CORS         []string `mapstructure:"tunnel_cors"`
	Enabled      bool
}

func (c *InternalTunnelProxyConfig) ParseAndValidate() error {
	if c.CertFile == "" && c.KeyFile == "" && !c.EnableAcme {
		c.Enabled = false
		return nil
	}
	if c.CertFile != "" && c.KeyFile == "" {
		return errors.New("when 'tunnel_proxy_cert_file' is set, 'tunnel_proxy_key_file' must be set as well")
	}
	if c.KeyFile != "" && c.CertFile == "" {
		return errors.New("when 'tunnel_proxy_key_file' is set, 'tunnel_proxy_cert_file' must be set as well")
	}
	if c.EnableAcme && c.CertFile != "" {
		return errors.New("tunnel_proxy_cert_file, tunnel_proxy_key_file and tunnel_enable_acme cannot be used together")
	}
	if c.CertFile != "" && c.KeyFile != "" {
		_, err := tls.LoadX509KeyPair(c.CertFile, c.KeyFile)
		if err != nil {
			return fmt.Errorf("invalid 'tunnel_proxy_cert_file', 'tunnel_proxy_key_file': %v", err)
		}
	}
	if err := c.validateGuacd(c.GuacdAddress); err != nil {
		return fmt.Errorf("try guacd connection: %v", err)
	}
	if err := c.validateHost(); err != nil {
		return err
	}
	if c.TLSMin != "" && c.TLSMin != "1.2" && c.TLSMin != "1.3" {
		return errors.New("TLS must be either 1.2 or 1.3")
	}
	c.Enabled = true

	return nil
}

func (c *InternalTunnelProxyConfig) validateGuacd(addr string) error {
	if addr == "" {
		return nil
	}

	tcpAddr, err := net.ResolveTCPAddr("tcp", addr)
	if err != nil {
		return err
	}

	conn, err := net.DialTCP("tcp", nil, tcpAddr)
	if err != nil {
		return err
	}
	conn.Close()

	return nil
}

func (c *InternalTunnelProxyConfig) validateHost() error {
	if c.Host != "" && !govalidator.IsDNSName(c.Host) && !govalidator.IsIP(c.Host) {
		return fmt.Errorf("invalid tunnel_host '%s': use IP address or FQDN", c.Host)
	}
	return nil
}

type InternalTunnelProxy struct {
	Tunnel      *Tunnel
	Logger      *logger.Logger
	Config      *InternalTunnelProxyConfig
	Host        string
	Port        string
	TunnelHost  string
	TunnelPort  string
	acl         atomic.Pointer[TunnelACL]
	proxyServer *http.Server
	// listener is the proxy's port, taken by Start; Stop closes it (also before the server serves it)
	listener             net.Listener
	tunnelProxyConnector TunnelProxyConnector
	acme                 *acme.Acme
	// activity records each TCP connection to the proxy (tunnel activity); nil: not recorded
	activity *tunnelactivity.Tunnel

	// connsMu orders SetACL against the connections it cuts; conns are the open connections to the proxy (also
	// those a websocket hijacked)
	connsMu sync.Mutex
	conns   map[*proxyConn]struct{}
	// endReason is why the connections Stop ends end (EndPublicPorts…); nil: no reason
	endReason atomic.Pointer[string]
}

// SetActivity records each TCP connection to the proxy through a (nil: not recorded), with the client's address
// and the ACL's decision on its first request. Set before Start.
func (tp *InternalTunnelProxy) SetActivity(a *tunnelactivity.Tunnel) {
	tp.activity = a.WithProtocol(tunnelactivity.ProtocolProxy)
}

func NewInternalTunnelProxy(tunnel *Tunnel, logger *logger.Logger, config *InternalTunnelProxyConfig, host string, port string, acl *TunnelACL, acme *acme.Acme) *InternalTunnelProxy {
	tp := &InternalTunnelProxy{
		Tunnel:     tunnel,
		Config:     config,
		Host:       host,
		Port:       port,
		TunnelHost: tunnel.Remote.LocalHost,
		TunnelPort: tunnel.Remote.LocalPort,
		acme:       acme,
	}
	tp.SetACL(acl)
	tp.Logger = logger.Fork("tunnel-proxy:%s", tp.Addr())
	tp.tunnelProxyConnector = NewTunnelProxyConnector(tp)
	return tp
}

func (tp *InternalTunnelProxy) Start(_ context.Context) error {
	router := mux.NewRouter()
	router.Use(tp.handleACL)

	router.Handle("/css/tunnel-proxy.css", http.FileServer(http.FS(tunnelProxyCSS)))
	router.Handle("/css/semantic.css", http.FileServer(http.FS(semanticCSS)))

	router = tp.tunnelProxyConnector.InitRouter(router)

	if len(tp.Config.CORS) > 0 {
		router.Use(cors.New(cors.Options{
			AllowedOrigins:   tp.Config.CORS,
			AllowCredentials: true,
			AllowedMethods: []string{
				http.MethodHead,
				http.MethodGet,
				http.MethodPost,
				http.MethodPut,
				http.MethodPatch,
				http.MethodDelete,
			},
			AllowedHeaders: []string{"*"},
		}).Handler)
	}

	tp.proxyServer = &http.Server{
		Addr:              tp.Addr(),
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}
	// every connection is tracked with its source (a changed IP list ends those it no longer allows)
	tp.proxyServer.ConnContext = withProxyConn

	// this tlsmin is the InternalTunnelProxyConfig config in the server section
	tp.proxyServer.TLSConfig = security.TLSConfig(tp.Config.TLSMin)
	if tp.Config.EnableAcme {
		tp.proxyServer.TLSConfig = tp.acme.ApplyTLSConfig(tp.proxyServer.TLSConfig)
	} else if _, err := tls.LoadX509KeyPair(tp.Config.CertFile, tp.Config.KeyFile); err != nil {
		return fmt.Errorf("tunnel proxy: certificate: %w", err)
	}
	// the port is taken before the tunnel is reported started: one the proxy can't listen on is an error
	l, err := net.Listen("tcp", tp.proxyServer.Addr)
	if err != nil {
		return fmt.Errorf("tunnel proxy: %w", err)
	}
	tp.listener = l
	go tp.serve(l)

	tp.Logger.Infof("tunnel proxy started")
	return nil
}

func (tp *InternalTunnelProxy) serve(l net.Listener) {
	tp.Logger.Debugf("listener starting")
	err := tp.proxyServer.ServeTLS(proxyListener{Listener: l, tp: tp}, tp.Config.CertFile, tp.Config.KeyFile)
	// ServeTLS leaves the listener open when it can't load the certificate
	_ = l.Close()
	if err != nil && err == http.ErrServerClosed {
		tp.Logger.Infof("tunnel proxy closed")
		return
	}
	if err != nil {
		tp.Logger.Errorf("tunnel proxy ended with %v", err)
	}
}

func (tp *InternalTunnelProxy) Stop(ctx context.Context) error {
	ctxShutDown, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := tp.proxyServer.Shutdown(ctxShutDown); err != nil {
		tp.Logger.Infof("tunnel proxy shutdown failed:%+s", err)
	}
	// the port is free when Stop returns, also when the server didn't serve it yet
	if tp.listener != nil {
		_ = tp.listener.Close()
	}
	// Shutdown leaves the connections a websocket hijacked, and those still active when it gave up
	for _, pc := range tp.openConns() {
		pc.cut(tp.endReasonOf())
	}

	return nil
}

// openConns are the open connections to the proxy.
func (tp *InternalTunnelProxy) openConns() []*proxyConn {
	tp.connsMu.Lock()
	defer tp.connsMu.Unlock()
	out := make([]*proxyConn, 0, len(tp.conns))
	for pc := range tp.conns {
		out = append(out, pc)
	}
	return out
}

func (tp *InternalTunnelProxy) track(pc *proxyConn) {
	tp.connsMu.Lock()
	defer tp.connsMu.Unlock()
	if tp.conns == nil {
		tp.conns = map[*proxyConn]struct{}{}
	}
	tp.conns[pc] = struct{}{}
}

func (tp *InternalTunnelProxy) untrack(pc *proxyConn) {
	tp.connsMu.Lock()
	defer tp.connsMu.Unlock()
	delete(tp.conns, pc)
}

// setEndReason makes the connections Stop ends record reason.
func (tp *InternalTunnelProxy) setEndReason(reason string) {
	tp.endReason.Store(&reason)
}

func (tp *InternalTunnelProxy) endReasonOf() string {
	if r := tp.endReason.Load(); r != nil {
		return *r
	}
	return ""
}

// openConnections counts the open connections to the proxy.
func (tp *InternalTunnelProxy) openConnections() int {
	tp.connsMu.Lock()
	defer tp.connsMu.Unlock()
	return len(tp.conns)
}

func (tp *InternalTunnelProxy) Addr() string {
	return net.JoinHostPort(tp.Host, tp.Port)
}

func (tp *InternalTunnelProxy) TunnelAddr() string {
	return net.JoinHostPort(tp.TunnelHost, tp.TunnelPort)
}

// handleACL middleware to handle ACL
func (tp *InternalTunnelProxy) handleACL(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		acl := tp.acl.Load()
		if acl == nil {
			tp.record(r, net.ParseIP(chshare.RemoteIP(r)), true)
			next.ServeHTTP(w, r)
			return
		}
		clientIP := chshare.RemoteIP(r)
		ipv4 := net.ParseIP(clientIP)
		if ipv4 == nil {
			tp.Logger.Infof("Proxy Access rejected. Cannot parse ip: %s", clientIP)
		}
		if ipv4 != nil {
			tcpIP := &net.TCPAddr{IP: ipv4}
			if acl.CheckAccess(tcpIP.IP) {
				tp.record(r, ipv4, true)
				next.ServeHTTP(w, r)
				return
			}

			tp.Logger.Infof("Proxy Access rejected. Remote addr: %s", clientIP)
			tp.record(r, ipv4, false)
		}
		tp.sendHTML(w, http.StatusForbidden, "Access rejected by ACL")
	})
}

func (tp *InternalTunnelProxy) serveTemplate(w http.ResponseWriter, r *http.Request, templateContent string, templateData map[string]interface{}) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	tmpl, err := template.New("").Parse(templateContent)
	if err == nil {
		err = tmpl.Execute(w, templateData)
	}
	if err != nil {
		tp.Logger.Errorf("Error while serving template for request %s: %v", r.RequestURI, err)
	}
}

func (tp *InternalTunnelProxy) handleProxyError(w http.ResponseWriter, _ *http.Request, err error) {
	tp.Logger.Errorf("Error during proxy request %v", err)
	tp.sendHTML(w, http.StatusInternalServerError, err.Error())
}

func (tp *InternalTunnelProxy) sendHTML(w http.ResponseWriter, statusCode int, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=UTF-8")
	w.WriteHeader(statusCode)
	m := fmt.Sprintf("[%d] Rport tunnel proxy: %s", statusCode, msg)
	_, _ = w.Write([]byte(m))
}

// noCache middleware to disable caching
func (tp *InternalTunnelProxy) noCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	})
}

// SetACL puts acl in force and ends the open connections to the proxy whose source it doesn't allow (websockets
// included; recorded with EndACLChanged).
func (tp *InternalTunnelProxy) SetACL(acl *TunnelACL) {
	tp.acl.Store(acl)
	if acl == nil {
		return
	}
	for _, pc := range tp.openConns() {
		if ip := pc.source(); ip == nil || !acl.CheckAccess(ip) {
			if tp.Logger != nil {
				tp.Logger.Infof("connection from %s ended: no longer in the tunnel's IP list", ip)
			}
			pc.cut(EndACLChanged)
		}
	}
}

// record records request r on the TCP connection it came on, from the client's address ip, as the ACL decided.
// Every denied request counts as a denied attempt (the recorder groups them per source and minute). An allowed
// request opens a record for its source unless the connection's current record is of the same source: a connection
// can carry the requests of several users (a pooling or HTTP/2 proxy in front), so a new source ends the current
// record and opens one of its own.
func (tp *InternalTunnelProxy) record(r *http.Request, ip net.IP, allowed bool) {
	pc, _ := r.Context().Value(proxyConnKey{}).(*proxyConn)
	if pc == nil || ip == nil {
		return
	}
	if !allowed {
		tp.activity.Deny(ip, "acl")
		return
	}
	pc.mu.Lock()
	defer pc.mu.Unlock()
	if pc.closed || (pc.rec != nil && pc.src.Equal(ip)) {
		return
	}
	pc.endLocked()
	// the peer's port, unless the address came from X-Forwarded-For
	port := 0
	if host, p, err := net.SplitHostPort(r.RemoteAddr); err == nil && net.ParseIP(host).Equal(ip) {
		port, _ = strconv.Atoi(p)
	}
	pc.rec, pc.src = tp.activity.Open(ip, port), ip
	pc.readAt, pc.writtenAt = pc.read.Load(), pc.written.Load()
}

type proxyConnKey struct{}

// withProxyConn is the proxy server's ConnContext: it makes the connection's *proxyConn reachable from requests.
func withProxyConn(ctx context.Context, c net.Conn) context.Context {
	if pc := unwrapProxyConn(c); pc != nil {
		return context.WithValue(ctx, proxyConnKey{}, pc)
	}
	return ctx
}

// unwrapProxyConn finds the *proxyConn under c (the TLS connection the server serves over it).
func unwrapProxyConn(c net.Conn) *proxyConn {
	for i := 0; i < 4 && c != nil; i++ {
		switch v := c.(type) {
		case *proxyConn:
			return v
		case interface{ NetConn() net.Conn }:
			c = v.NetConn()
		default:
			return nil
		}
	}
	return nil
}

// proxyListener wraps each accepted connection in a *proxyConn, tracked by tp until it is closed.
type proxyListener struct {
	net.Listener
	tp *InternalTunnelProxy
}

func (l proxyListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	pc := &proxyConn{Conn: c, tp: l.tp}
	if l.tp != nil {
		l.tp.track(pc)
	}
	return pc, nil
}

// proxyConn is a TCP connection to the proxy: it counts the bytes read from (toward the device) and written to
// (toward the user) the client, and ends the connection's record when it is closed. Its record is made on its first
// request (InternalTunnelProxy.record); a connection that never had one (a failed TLS handshake) isn't recorded.
type proxyConn struct {
	net.Conn
	read, written atomic.Int64

	mu                sync.Mutex
	rec               *tunnelactivity.Conn // the current source's record; nil: none yet
	src               net.IP
	readAt, writtenAt int64 // the byte counts when rec was opened
	closed            bool
	reason            string               // why the server cut it ("" if it didn't)
	tp                *InternalTunnelProxy // tracks it; nil: not tracked
}

// source is the address the connection's requests come from (X-Forwarded-For from a trusted proxy), or its peer's
// before its first request.
func (c *proxyConn) source() net.IP {
	c.mu.Lock()
	src := c.src
	c.mu.Unlock()
	if src != nil {
		return src
	}
	if a, ok := c.Conn.RemoteAddr().(*net.TCPAddr); ok {
		return a.IP
	}
	return nil
}

// cut closes the connection, recording reason as why it ended ("" for none).
func (c *proxyConn) cut(reason string) {
	c.mu.Lock()
	if c.reason == "" {
		c.reason = reason
	}
	c.mu.Unlock()
	_ = c.Close()
}

func (c *proxyConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.read.Add(int64(n))
	return n, err
}

func (c *proxyConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.written.Add(int64(n))
	return n, err
}

// endLocked ends the current record with the bytes since it was opened (read: toward the device).
func (c *proxyConn) endLocked() {
	if c.rec == nil {
		return
	}
	toDevice, toUser := c.read.Load()-c.readAt, c.written.Load()-c.writtenAt
	if c.reason != "" {
		c.rec.CloseBecause(time.Time{}, c.reason, toDevice, toUser)
	} else {
		c.rec.Close(toDevice, toUser)
	}
	c.rec = nil
}

func (c *proxyConn) Close() error {
	err := c.Conn.Close()
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		c.endLocked()
	}
	c.mu.Unlock()
	if c.tp != nil {
		c.tp.untrack(c)
	}
	return err
}
