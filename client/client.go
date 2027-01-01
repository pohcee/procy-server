package chclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	ipAddresses "github.com/pohcee/procy-server/client/ip_addresses"

	"github.com/pohcee/procy-server/share/random"

	"github.com/denisbrodbeck/machineid"
	"github.com/pkg/errors"

	"github.com/gorilla/websocket"
	"github.com/jpillora/backoff"
	"github.com/shirou/gopsutil/v3/host"
	"golang.org/x/crypto/ssh"
	"golang.org/x/net/proxy"

	clientdirect "github.com/pohcee/procy-server/client/direct"
	clientdoors "github.com/pohcee/procy-server/client/doors"
	"github.com/pohcee/procy-server/client/monitoring"
	clientstorage "github.com/pohcee/procy-server/client/storage"
	"github.com/pohcee/procy-server/client/system"
	"github.com/pohcee/procy-server/client/updates"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/devicesettings"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/files"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/storage"
)

// DialTimeout is for the connection to the server up to the websocket. An update of the client is undone when the new
// one isn't connected after two minutes, so one dial that gets no answer must leave time for another.
const DialTimeout = time.Minute

// AuthTimeout is for the SSH handshake after that, with the login.
const AuthTimeout = 30 * time.Second
const MinConnectionBackoffWaitTime = 5 * time.Second
const MaxConnectionBackoffWaitTime = 10 * 60 * time.Second
const ServerReconnectRequestBackoffTime = 3 * 60 * time.Second
const InitialConnectionRequestSendDelayJitterMilliseconds = 10000
const SendRequestTimeout = 30 * time.Second
const MinSendRequestRetryWaitTime = 1 * time.Second
const BackoffOnServerTimeoutMaxDuration = 1 * time.Second
const MaxKeepAliveJitterMilliseconds = 5000

// Client represents a client instance
type Client struct {
	*logger.Logger

	SessionID          string
	configHolder       *ClientConfigHolder
	sshConfig          *ssh.ClientConfig
	sshConnection      ssh.Conn
	running            bool
	runningc           chan struct{}
	connStats          chshare.ConnStats
	cmdExec            system.CmdExecutor
	systemInfo         system.SysInfo
	updates            *updates.Updates
	monitor            *monitoring.Monitor
	ipAddressesFetcher *ipAddresses.Fetcher
	serverCapabilities *models.Capabilities
	filesAPI           files.FileAPI
	watchdog           *Watchdog
	deviceKey          session.Key               // zero when it can't be used: then ConnectVersion is 0
	doors              *clientdoors.Manager      // nil without any doors, its own or the server's
	resume             resume                    // resumable connections of people; outlives every connection to the server
	healthStop         func()                    // ends the doors' health file and waits until it is removed
	storage            *clientstorage.Manager    // nil without [storage] enabled or without a secrets key
	secretsKey         *clientstorage.SecretsKey // nil when storage is off
	storageClose       sync.Once
	direct             *clientdirect.Manager // nil without direct connections
	directClose        sync.Once
	directRefusal      atomic.Pointer[string] // why web pages can't reach the target that Procy set
	// remotesIgnoredOnce logs once that [connections] accept_from_server = false ignores the own remotes
	remotesIgnoredOnce sync.Once

	mu sync.RWMutex
}

type sshClientConnection struct {
	Connection ssh.Conn
	Channels   <-chan ssh.NewChannel
	Requests   <-chan *ssh.Request
	// LastRead is when bytes last arrived from the server (nil: unknown).
	LastRead func() time.Time
}

// readTimeConn is a net.Conn that notes when bytes last arrived: a sign of life of the server even when its answer to
// a ping waits behind other data on a slow link.
type readTimeConn struct {
	net.Conn
	last atomic.Int64 // nanoseconds since readTimeBase, on the monotonic clock; 0: nothing yet
}

// readTimeBase is what readTimeConn counts from: a time with a monotonic reading, so the times it gives have one too.
var readTimeBase = time.Now()

func (c *readTimeConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if n > 0 {
		c.touch()
	}
	return n, err
}

func (c *readTimeConn) touch() { c.last.Store(max(int64(time.Since(readTimeBase)), 1)) }

func (c *readTimeConn) lastRead() time.Time {
	d := c.last.Load()
	if d == 0 {
		return time.Time{}
	}
	return readTimeBase.Add(time.Duration(d))
}

// NewClient creates a new client instance
func NewClient(config *ClientConfigHolder, filesAPI files.FileAPI) (*Client, error) {
	// Generate a session id that will not change while the client is running
	// This allows the server to resume sessions.
	sessionID, err := random.UUID4()
	if err != nil {
		return nil, fmt.Errorf("failed to create initial session id: %s", err)
	}

	cmdExec := system.NewCmdExecutor(logger.NewLogger("cmd executor", config.Logging.LogOutput, config.Logging.LogLevel))
	logger := logger.NewLogger("client", config.Logging.LogOutput, config.Logging.LogLevel)

	watchdog, err := NewWatchdog(config.Connection.WatchdogIntegration, config.Client.DataDir, logger)
	if err != nil {
		return nil, fmt.Errorf("failed to create watchdog: %s", err)
	}

	systemInfo := system.NewSystemInfo(cmdExec)
	client := &Client{
		SessionID:          sessionID,
		Logger:             logger,
		configHolder:       config,
		running:            true,
		runningc:           make(chan struct{}),
		cmdExec:            cmdExec,
		systemInfo:         systemInfo,
		updates:            updates.New(logger, config.Client.UpdatesInterval),
		monitor:            monitoring.NewMonitor(logger, config.Monitoring, systemInfo),
		ipAddressesFetcher: ipAddresses.NewFetcher(logger, config.Client.IPAPIURL, config.Client.IPRefreshMin),
		filesAPI:           filesAPI,
		watchdog:           watchdog,
	}

	client.sshConfig = &ssh.ClientConfig{
		User:            config.Client.AuthUser,
		Auth:            []ssh.AuthMethod{ssh.Password(config.Client.AuthPass)},
		ClientVersion:   "SSH-" + chshare.ProtocolVersion + "-client",
		HostKeyCallback: client.verifyServer,
		Timeout:         AuthTimeout,
	}

	logger.Infof("NewFetcher client instance with sessionID %s", sessionID)
	client.loadDeviceKey()
	client.setupResume()
	if config.Doors.Error != "" {
		client.Errorf("Tunnels between devices are off: the [doors] settings can't be used: %s. Everything else works as usual. "+
			"Correct them and restart rport.", config.Doors.Error)
	}
	if config.Doors.Enabled && client.deviceKey.Fingerprint() == "" {
		client.Errorf("Tunnels between devices are off: this device's key %s can't be used. The other device of each pins this "+
			"key, so rport never makes a new one by itself.", DeviceKeyPath(config.Client.DataDir))
	}
	if config.Doors.Any() {
		client.doors, err = clientdoors.NewManager(config.Doors, client.deviceKey, logger.Fork("doors"))
		if err != nil {
			return nil, err
		}
		client.doors.AllowTargets(func(target string) ([]string, bool, error) {
			return TunnelAllowedAddrs(client.configHolder.Client.TunnelAllowed, target)
		})
	}
	client.setupStorage()
	client.setupDirect()
	if client.doors != nil && client.direct != nil {
		client.doors.UseLinks(client.direct.Links())
	}
	return client, nil
}

// Run starts client and blocks while connected
func (c *Client) Run(ctx context.Context) (err error) {
	if err = c.Start(ctx); err != nil {
		return err
	}

	err = c.Wait(ctx)
	c.stopHealth()
	c.closeResume()
	c.closeStorage()
	c.closeDirect()

	if err != nil {
		return err
	}

	return nil
}

func (c *Client) verifyServer(_ string, _ net.Addr, key ssh.PublicKey) error {
	got := chshare.FingerprintKey(key)
	if c.configHolder.Client.Fingerprint != "" && !strings.HasPrefix(got, c.configHolder.Client.Fingerprint) {
		return fmt.Errorf("invalid fingerprint (%s)", got)
	}
	//overwrite with complete fingerprint
	c.Infof("Server's full fingerprint %s", got)
	return nil
}

// Start client and do not block
func (c *Client) Start(ctx context.Context) error {
	//optional keepalive loop
	if c.configHolder.Connection.KeepAlive > 0 {
		c.Infof("Keepalive job (client to server ping) started with interval %s", c.configHolder.Connection.KeepAlive)
		go c.keepAliveLoop(ctx)
	}

	if c.storage != nil {
		// before the connection: a put_storage waits until procy was looked for
		c.storage.Start()
	}

	//connection loop
	go c.connectionLoop(ctx, true)

	if c.resume.streams != nil {
		go c.heldLoop(ctx)
	}

	if c.doors != nil {
		// for a local health check, such as keepalived's (rport --doors-health)
		hctx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		c.mu.Lock()
		c.healthStop = func() {
			cancel()
			select {
			case <-done:
			case <-time.After(time.Second):
			}
		}
		c.mu.Unlock()
		go func() {
			defer close(done)
			c.doors.RunHealth(hctx, c.configHolder.Client.DataDir)
		}()
	}

	c.updates.Start(ctx)

	return nil
}

func (c *Client) getConn() (sshConnection ssh.Conn) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.sshConnection
}

func (c *Client) setConn(sshConnection ssh.Conn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sshConnection = sshConnection
}

func printMemStats(c *Client) {
	var rtm runtime.MemStats
	runtime.ReadMemStats(&rtm)

	c.Debugf("mem usage summary: liveobjects=%d, heapObjects=%d, heapAlloc=%d, numGC=%d, lastGC=%s",
		rtm.Mallocs-rtm.Frees,
		rtm.HeapObjects,
		rtm.HeapAlloc,
		rtm.NumGC,
		time.UnixMilli(int64(rtm.LastGC/1_000_000)), //nolint:gosec // G115: ms since the epoch fit int64
	)
}

func (c *Client) keepAliveLoop(ctx context.Context) {
	for c.isRunning() {
		printMemStats(c)

		time.Sleep(c.configHolder.Connection.KeepAlive + (time.Duration(rand.Intn(MaxKeepAliveJitterMilliseconds)))*time.Millisecond)

		conn := c.getConn()

		if conn != nil {

			res, err := comm.WithRetry(func() (res *sendResponse, err error) {
				ok, _, rtt, err := comm.PingConnectionWithTimeout(ctx, conn, c.configHolder.Connection.KeepAliveTimeout, c.Logger)
				return &sendResponse{
					replyOk:   ok,
					rtt:       rtt,
					respBytes: nil,
				}, err
			}, canRetryFn, MinSendRequestRetryWaitTime, "ping", c.Logger)

			if err != nil || !res.replyOk {
				c.Errorf("Failed to send keepalive (client to server ping): %s", err)
				conn.Close()
			} else {
				msg := fmt.Sprintf("ping to %s succeeded within %s", conn.RemoteAddr(), res.rtt)
				c.Debugf(msg)
				c.watchdog.Ping(WatchdogStateConnected, msg)
			}
		}
	}

	c.Logger.Debugf("keepAliveLoop finished")
}

func (c *Client) connectionLoop(ctx context.Context, withInitialSendRequestDelay bool) {
	//connection loop!
	var connerr error
	switchbackChan := make(chan *sshClientConnection, 1)
	backoff := c.newConnectionBackoff()

	for c.isRunning() {
		if connerr != nil {
			stopRetrying := c.handleConnectionError(backoff, connerr)
			if stopRetrying {
				break
			}
			connerr = nil
		}

		c.Logger.Debugf("conn loop attempt = %d", int(backoff.Attempt())+1)

		// make the connection attempt
		var sshClientConn *sshClientConnection
		var isPrimary bool
		select {
		// When switchback to main server succeeds we get connection on the channel, otherwise try to connect
		case sshClientConn = <-switchbackChan:
			isPrimary = true
		case <-ctx.Done():
			connerr = ctx.Err()
			continue
		default:
			var err error
			sshClientConn, isPrimary, err = c.connectToMainOrFallback()
			if err != nil {
				connerr = err // Setting a connerr causes the loop to sleep and try again later
				continue
			}
		}

		if c.doors != nil && sshClientConn.LastRead != nil {
			c.doors.Watch(sshClientConn.Connection, sshClientConn.LastRead)
		}
		go c.handleSSHRequests(ctx, sshClientConn)
		go c.connectStreams(sshClientConn.Channels)

		switchbackCtx, cancelSwitchback := context.WithCancel(ctx)
		if !isPrimary {
			go c.handleServerSwitchBack(switchbackCtx, switchbackChan, sshClientConn)
		}

		if withInitialSendRequestDelay {
			delay := time.Duration(rand.Intn(InitialConnectionRequestSendDelayJitterMilliseconds)) * time.Millisecond
			if c.holdingStreams() {
				// connections of people wait for this one
				delay = time.Duration(rand.Int63n(int64(time.Second)))
			}
			c.Logger.Debugf("waiting for %d milliseconds before sending connection request", delay/time.Millisecond)
			time.Sleep(delay)
		}

		err := c.sendConnectionRequest(ctx, sshClientConn.Connection, MinSendRequestRetryWaitTime)
		if err != nil {
			// Connection request has failed then the connection will be closed and we try again
			cancelSwitchback()
			connerr = err
			continue
		}

		// Connection request has succeeded
		backoff.Reset()

		// Hand over the open SSH connection to the client
		c.setConn(sshClientConn.Connection)

		// Hand over the open SSH connection to subsystems running their own go routines
		c.updates.SetConn(sshClientConn.Connection)
		c.ipAddressesFetcher.SetConn(sshClientConn.Connection)
		c.monitor.SetConn(sshClientConn.Connection)

		// watch for shutting down due to ctx.Done
		go func() {
			<-ctx.Done()
			_ = c.CloseConnection()
			c.Logger.Infof("connection closed by ctx.Done")
		}()

		// now wait with the client handling SSH Requests and Channel Connections
		err = sshClientConn.Connection.Wait()

		c.Logger.Infof("connection wait stopped")

		c.setConn(nil)
		c.monitor.Stop()
		c.updates.Stop()
		c.ipAddressesFetcher.Stop()
		cancelSwitchback()

		// use of closed network connection happens when switchback closes the connection, ignore the error
		if err != nil && err != io.EOF && !strings.HasSuffix(err.Error(), "use of closed network connection") {
			connerr = err
		}

		if c.doors != nil {
			c.doors.Disconnected(sshClientConn.Connection)
		}
		if c.storage != nil {
			c.storage.Disconnected(sshClientConn.Connection)
		}

		c.Infof("Disconnected\n")
	}

	close(c.runningc)

	c.Infof("connectionLoop finished")
}

func (c *Client) handleConnectionError(backoff *backoff.Backoff, connerr error) (stopRetrying bool) {
	attempt := int(backoff.Attempt())

	c.showConnectionError(connerr, attempt)

	// check if the user has set a max retry limit
	if c.configHolder.Connection.MaxRetryCount >= 0 && attempt >= c.configHolder.Connection.MaxRetryCount {
		c.Errorf("connection error: max retries exceeded")
		return true // if so, stop trying
	}

	d := c.retryDelay(backoff, connerr)
	msg := fmt.Sprintf("Retrying in %s...", d)
	c.Infof(msg)
	c.watchdog.Ping(WatchdogStateReconnecting, msg)
	chshare.SleepSignal(d)

	return false
}

// newConnectionBackoff returns the backoff between connection attempts: from MinConnectionBackoffWaitTime, doubling,
// up to [connection] max_retry_interval.
func (c *Client) newConnectionBackoff() *backoff.Backoff {
	maxWait := c.configHolder.Connection.MaxRetryInterval
	if maxWait <= 0 {
		maxWait = MaxConnectionBackoffWaitTime
	}
	return &backoff.Backoff{
		Min:    min(MinConnectionBackoffWaitTime+time.Duration(rand.Intn(1000))*time.Millisecond, maxWait),
		Max:    maxWait,
		Jitter: true,
	}
}

// organizationRefusal starts the server's reply when it refuses the client for its organization (suspended, client
// limit reached); the server answers it until an operator acts.
const organizationRefusal = "connection refused: the organization"

// MinOrganizationRefusalWait is the least the client waits after its organization refused it, when
// max_retry_interval is shorter.
const MinOrganizationRefusalWait = time.Minute

// retryDelay returns how long to wait before the next connection attempt after connerr; b counts the attempts.
// Waits grow up to max_retry_interval. A timeout means the server is there: the next attempt follows within a
// second. A refusal by the client's organization waits max_retry_interval, at least MinOrganizationRefusalWait
// (with jitter down to three quarters of it), so a fleet of refused devices doesn't keep the server busy.
func (c *Client) retryDelay(b *backoff.Backoff, connerr error) time.Duration {
	d := b.Duration()
	if _, ok := connerr.(comm.TimeoutError); ok {
		c.Debugf("reseting backoff timer")
		// Timeout means the server isn't offline, so reset the backoff and use an initial short retry duration
		b.Reset()
		// After Reset() Attempt() is 0, and rand.Intn(0) panics; retry within (0, max] instead.
		return time.Duration(rand.Int63n(int64(BackoffOnServerTimeoutMaxDuration))) + time.Millisecond
	}
	if connerr != nil && strings.HasPrefix(connerr.Error(), organizationRefusal) {
		wait := max(c.configHolder.Connection.MaxRetryInterval, MinOrganizationRefusalWait)
		return wait - time.Duration(rand.Int63n(int64(wait/4)+1))
	}
	return c.holdingWait(d)
}

func (c *Client) showConnectionError(connerr error, attempt int) {
	if errors.Is(connerr, context.Canceled) {
		c.Infof("connection error: context canceled")
		return
	}
	maxAttempt := c.configHolder.Connection.MaxRetryCount
	//show error and attempt counts
	msg := fmt.Sprintf("connection error: %s", connerr)
	if attempt > 0 {
		maxAttemptStr := fmt.Sprint(maxAttempt)
		if maxAttempt < 0 {
			maxAttemptStr = "infinite"
		}
		msg += fmt.Sprintf(" (attempt: %d of %s)", attempt, maxAttemptStr)
	}
	c.Errorf(msg)
	if strings.Contains(msg, "previous session was not properly closed") {
		c.Infof("Server will clean up orphaned sessions within its {check_clients_connection_interval} automatically.")
	}
}

func (c *Client) handleServerSwitchBack(switchbackCtx context.Context, switchbackChan chan *sshClientConnection, sshClientConn *sshClientConnection) {
	for {
		switchbackTimer := time.NewTimer(c.configHolder.Client.ServerSwitchbackInterval)
		select {
		case <-switchbackCtx.Done():
			switchbackTimer.Stop()
			return
		case <-switchbackTimer.C:
			switchbackConn, err := c.connect(c.configHolder.Client.Server)
			if err != nil {
				c.Errorf("Switchback failed: %v", err.Error())
				continue
			}
			if switchbackCtx.Err() != nil {
				// the connection to the fallback server ended while connecting: the connection loop makes a new
				// attempt itself and must not pick up this one later, when the server stopped waiting for its
				// connection request
				_ = switchbackConn.Connection.Close()
				return
			}
			c.Infof("Connected to main server, switching back.")
			switchbackChan <- switchbackConn
			sshClientConn.Connection.Close()
			return
		}
	}
}

func (c *Client) connectToMainOrFallback() (conn *sshClientConnection, isPrimary bool, err error) {
	servers := append([]string{c.configHolder.Client.Server}, c.configHolder.Client.FallbackServers...)
	for i, server := range servers {
		conn, err = c.connect(server)
		if err != nil {
			continue // Try the next server in the list
		}
		return conn, i == 0, nil
	}
	return nil, false, err
}

func (c *Client) connect(server string) (*sshClientConnection, error) {
	via := ""
	if c.configHolder.Client.ProxyURL != nil {
		via = " via " + c.configHolder.Client.ProxyURL.Redacted()
	}
	c.Infof("Trying to connect to %s%s ...\n", server, via)
	c.Infof("Will wait up to %0.2f seconds for the server to respond", DialTimeout.Seconds())
	d, netDialer, err := c.setupDialer()
	if err != nil {
		return nil, err
	}

	//optionally proxy
	if c.configHolder.Client.ProxyURL != nil {
		err := c.addDialerProxySupport(d, netDialer)
		if err != nil {
			return nil, err
		}
	}

	wsConn, _, err := d.Dial(server, c.configHolder.Connection.HTTPHeaders)
	if err != nil {
		return nil, ConnectionErrorHints(server, c.Logger, err)
	}

	conn := &readTimeConn{Conn: chshare.NewWebSocketConn(wsConn)}
	conn.touch()

	// perform SSH handshake on net.Conn
	c.Debugf("Handshaking...")
	// NewClientConn waits for as long as it takes, whatever sshConfig.Timeout says: without a deadline, a server that
	// stops answering here keeps this client offline until it is restarted
	_ = conn.SetDeadline(time.Now().Add(c.sshConfig.Timeout))
	sshClientConn, chans, reqs, err := ssh.NewClientConn(conn, "", c.sshConfig)
	if err != nil {
		_ = conn.Close()
		if strings.Contains(err.Error(), "unable to authenticate") {
			c.Errorf("Authentication failed")
			return nil, err
		}
		return nil, err
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		_ = sshClientConn.Close()
		return nil, err
	}

	return &sshClientConnection{
		Connection: sshClientConn,
		Requests:   reqs,
		Channels:   chans,
		LastRead:   conn.lastRead,
	}, nil
}

func (c *Client) setupDialer() (d *websocket.Dialer, netDialer *net.Dialer, err error) {
	netDialer = &net.Dialer{}
	d = &websocket.Dialer{
		ReadBufferSize:   64 << 10,
		WriteBufferSize:  64 << 10,
		HandshakeTimeout: DialTimeout,
		Subprotocols:     []string{chshare.ProtocolVersion},
		NetDialContext:   netDialer.DialContext,
	}
	if c.configHolder.Client.BindInterface != "" {
		laddr, err := c.localAddrForInterface(c.configHolder.Client.BindInterface)
		if err != nil {
			return nil, nil, err
		}
		netDialer.LocalAddr = laddr
	}

	return d, netDialer, err
}

func (c *Client) addDialerProxySupport(d *websocket.Dialer, netDialer *net.Dialer) (err error) {
	if strings.HasPrefix(c.configHolder.Client.ProxyURL.Scheme, "socks") {
		// SOCKS5 proxy
		if c.configHolder.Client.ProxyURL.Scheme != "socks" && c.configHolder.Client.ProxyURL.Scheme != "socks5h" {
			return fmt.Errorf(
				"unsupported socks proxy type: %s:// (only socks5h:// or socks:// is supported)",
				c.configHolder.Client.ProxyURL.Scheme)
		}
		var auth *proxy.Auth
		if c.configHolder.Client.ProxyURL.User != nil {
			pass, _ := c.configHolder.Client.ProxyURL.User.Password()
			auth = &proxy.Auth{
				User:     c.configHolder.Client.ProxyURL.User.Username(),
				Password: pass,
			}
		}
		socksDialer, err := proxy.SOCKS5("tcp", c.configHolder.Client.ProxyURL.Host, auth, netDialer)
		if err != nil {
			return err
		}
		d.NetDialContext = socksDialer.(proxy.ContextDialer).DialContext
	} else {
		// CONNECT proxy
		d.Proxy = func(*http.Request) (*url.URL, error) {
			return c.configHolder.Client.ProxyURL, nil
		}
	}

	return nil
}

type sendResponse struct {
	replyOk   bool
	respBytes []byte
	rtt       time.Duration
}

// connectionRequestLog returns req for the log: without the secrets of its configuration and its tunnels' passwords.
func connectionRequestLog(req *chshare.ConnectionRequest) string {
	r := *req
	r.Remotes = clientconfig.RedactRemotes(req.Remotes)
	r.ClientConfiguration = req.ClientConfiguration.Redacted()
	b, err := json.Marshal(&r)
	if err != nil {
		return err.Error()
	}
	return string(b)
}

func canRetryFn(err error) (can bool) {
	// if a timeout err, retry on the existing connection
	return strings.Contains(err.Error(), "timeout")
}

func (c *Client) sendConnectionRequest(ctx context.Context, sshConn ssh.Conn, minRetryWaitDuration time.Duration) error {
	connReq, err := c.connectionRequest(ctx)
	if err != nil {
		return err
	}

	req, err := chshare.EncodeConnectionRequest(connReq)
	if err != nil {
		return fmt.Errorf("could not encode connection request: %v", err)
	}

	c.Infof("Sending connection request.")
	c.Debugf("Sending connection request with client details %s", connectionRequestLog(connReq))
	t0 := time.Now()
	res, err := comm.WithRetry(func() (res *sendResponse, err error) {
		replyOk, respBytes, err := comm.SendRequestWithTimeout(ctx, sshConn, "new_connection", true, req, SendRequestTimeout, c.Logger)
		return &sendResponse{
			replyOk:   replyOk,
			respBytes: respBytes,
		}, err
	}, canRetryFn, minRetryWaitDuration, "Connection Request", c.Logger)

	if err != nil {
		c.Errorf("connection request err = %v", err)
		c.Errorf("closing sshConn")
		if closeErr := sshConn.Close(); closeErr != nil {
			c.Errorf("Failed to close connection: %s", closeErr)
		}
		reconnect := strings.Contains(err.Error(), "reconnect")
		if reconnect {
			reconnectDelay := c.holdingWait(ServerReconnectRequestBackoffTime + (time.Duration(rand.Intn(30)) * time.Second))
			c.Debugf("reconnect requested. waiting %d seconds before retrying.", reconnectDelay/time.Second)
			// this probably means the server is too busy for us. wait quite a while
			// before returning to the conn loop.
			time.Sleep(reconnectDelay)
		}
		return err
	}

	c.Debugf("Connection request has been answered within %s.", time.Since(t0))
	if !res.replyOk {
		msg := string(res.respBytes)
		// a refused connection is not used again: the next attempt makes a new one
		if closeErr := sshConn.Close(); closeErr != nil {
			c.Debugf("closing the refused connection: %v", closeErr)
		}

		// if replied with client credentials already used - retry
		if strings.Contains(msg, "client is already connected:") {
			return errors.New("client is already connected or previous session was not properly closed")
		}

		return errors.New(msg)
	}

	var remotes []*models.Remote
	err = json.Unmarshal(res.respBytes, &remotes)
	if err != nil {
		return fmt.Errorf("can't decode reply payload: %s", err)
	}

	msg := fmt.Sprintf("Connected to %s within %s", sshConn.RemoteAddr().String(), time.Since(t0))
	c.watchdog.Ping(WatchdogStateConnected, msg)
	c.Infof(msg)

	for _, r := range remotes {
		c.Infof("New tunnel: %s", r.String())

		serverStr := r.Local()
		if r.HTTPProxy {
			serverStr = "https://" + serverStr
		}

		c.Infof("Local port %s has become available on %s", r.Remote(), serverStr)
	}

	return nil
}

// afterPutCapabilities is the place to do things dependent on server capabilities
func (c *Client) afterPutCapabilities(ctx context.Context) {
	if c.serverCapabilities.SettingsVersion < 1 && c.monitor != nil {
		// a server without settings (changed back to an older version): what one with them said is no longer so
		c.monitor.Forget()
	}
	if c.serverCapabilities.MonitoringVersion > 0 {
		c.monitor.Start(ctx)
	} else {
		c.Debugf("Server has no monitoring capability, measurement not started")
	}

	if c.serverCapabilities.IPAddressesVersion > 0 {
		c.ipAddressesFetcher.Start(ctx)
	} else {
		c.Debugf("Server has no Fetcher capability, fetching not started")
	}
}

func (c *Client) handlePutCapabilitiesRequest(ctx context.Context, sc *sshClientConnection, payload []byte) {
	conn := sc.Connection
	caps := &models.Capabilities{}
	if err := json.Unmarshal(payload, caps); err != nil {
		c.Errorf("failed to decode %T: %v", caps, err)
		return
	}
	// a held request and attachments only with a server that said it routes them
	c.resumeConnected(sc, caps.ResumeVersion)
	c.Debugf("Server has capabilities: %s", string(payload))
	c.serverCapabilities = caps
	c.afterPutCapabilities(ctx)
	if c.doors != nil {
		// a door's channel and requests go only to a server that said it has doors
		c.doors.Connected(conn, caps.DoorsVersion)
	}
	if c.storage != nil {
		// cloud storage work starts with a server that has it, and status goes only to such a server
		c.storage.Connected(conn, caps.StorageVersion)
	}
}

func (c *Client) handleSSHRequests(ctx context.Context, sshClientConn *sshClientConnection) {
	c.Logger.Debugf("handleSSHRequests started")

	for r := range sshClientConn.Requests {
		c.Logger.Debugf("handling request: %s", r.Type)
		if r.Type != introduce.RequestType && r.Type != introduce.PutRequest { // a token, and addresses of people and sites
			c.Logger.Debugf("payload: %v", string(r.Payload))
		}
		var err error
		var resp interface{}
		switch r.Type {

		case comm.RequestTypeUpdateClientAttributes:
			resp, err = c.updateAttributes(r.Payload)
		case comm.RequestTypeCheckPort:
			resp, err = checkPort(r.Payload)
			// fall through for err and resp handling
		case comm.RequestTypeRunCmd:
			resp, err = c.HandleRunCmdRequest(ctx, sshClientConn.Connection, r.Payload)
			// fall through for err and resp handling
		case comm.RequestTypeRefreshUpdatesStatus:
			c.updates.Refresh()
			// fall through to reply success with empty resp
		case comm.RequestTypePutCapabilities:
			c.handlePutCapabilitiesRequest(ctx, sshClientConn, r.Payload)
			// fall through to reply success with empty resp
		case comm.RequestTypeUpload:
			uploadManager := NewSSHUploadManager(
				c.Logger,
				c.filesAPI,
				c.configHolder,
				sshClientConn.Connection,
				system.SysUserProvider{},
			)
			resp, err = uploadManager.HandleUploadRequest(r.Payload)
			// fall through for err and resp handling
		case comm.RequestTypeCheckTunnelAllowed:
			resp, err = c.checkTunnelAllowed(r.Payload)
			// fall through for err and resp handling
		case doors.PutRequestType:
			if c.doors == nil {
				c.Debugf("Unknown request: %q", r.Type)
				comm.ReplyError(c.Logger, r, errors.New("unknown request"))
				continue
			}
			resp, err = c.putDoors(sshClientConn.Connection, r.Payload)
			// fall through for err and resp handling
		case devicesettings.PutRequest:
			if !c.configHolder.Client.SettingsFromServer {
				c.Debugf("Unknown request: %q", r.Type)
				comm.ReplyError(c.Logger, r, errors.New("unknown request"))
				continue
			}
			resp, err = c.putSettings(r.Payload)
			// fall through for err and resp handling
		case storage.PutStorageRequest:
			// Checking folders may wait for a disk or share: not in this loop, which also answers pings. The number
			// keeps the puts in the order they came.
			seq := c.nextPutSeq()
			go c.handlePutStorage(r, sshClientConn.Connection, seq)
			continue
		case introduce.RequestType, introduce.PutRequest, introduce.CheckRequest:
			if c.direct == nil {
				c.Debugf("Unknown request: %q", r.Type)
				comm.ReplyError(c.Logger, r, errors.New("unknown request"))
				continue
			}
			switch r.Type {
			case introduce.PutRequest:
				c.handlePutDirect(ctx, r)
			case introduce.CheckRequest:
				go c.handleDirectCheck(ctx, r)
			default:
				go c.handleDirectOffer(ctx, r)
			}
			continue
		case session.DropRequest:
			if c.resume.streams == nil {
				c.Debugf("Unknown request: %q", r.Type)
				comm.ReplyError(c.Logger, r, errors.New("unknown request"))
				continue
			}
			c.handleDropRequest(r)
			continue
		case comm.RequestTypePing:
			// use empty reply (and NOT empty resp with success reply)
			_ = r.Reply(true, nil)
			continue
		default:
			c.Debugf("Unknown request: %q", r.Type)
			comm.ReplyError(c.Logger, r, errors.New("unknown request"))
			continue
		}

		if err != nil {
			c.Errorf("Failed to handle %q request: %v", r.Type, err)
			comm.ReplyError(c.Logger, r, err)
			continue
		}

		comm.ReplySuccessJSON(c.Logger, r, resp)
	}

	c.resumeDisconnected(sshClientConn.Connection)
	c.Logger.Debugf("handleSSHRequests finished")
}

// putSettings is a put_settings request: this device's settings that are kept on the server.
func (c *Client) putSettings(payload []byte) (*devicesettings.Reply, error) {
	var put devicesettings.Put
	if err := json.Unmarshal(payload, &put); err != nil {
		return nil, fmt.Errorf("can't read the settings: %w", err)
	}
	reply := c.monitor.Apply(put.Monitoring)
	c.Debugf("put_settings: %s, ok: %t", payload, reply.OK)
	return &reply, nil
}

// putDoors is a put_doors request: the full list of this entry's doors.
func (c *Client) putDoors(conn ssh.Conn, payload []byte) (*doors.PutReply, error) {
	var req doors.Put
	if err := json.Unmarshal(payload, &req); err != nil {
		return nil, fmt.Errorf("can't read the tunnels between devices: %w", err)
	}
	reply, err := c.doors.PutOn(conn, req)
	if err != nil {
		return nil, err
	}
	return &reply, nil
}

func checkPort(payload []byte) (*comm.CheckPortResponse, error) {
	req, err := comm.DecodeCheckPortRequest(payload)
	if err != nil {
		return nil, err
	}

	open, checkErr := system.IsPortOpen(req.HostPort, req.Timeout)
	var errMsg string
	if checkErr != nil {
		errMsg = checkErr.Error()
	}
	return &comm.CheckPortResponse{
		Open:   open,
		ErrMsg: errMsg,
	}, nil
}

func (c *Client) checkTunnelAllowed(payload []byte) (*comm.CheckTunnelAllowedResponse, error) {
	var req comm.CheckTunnelAllowedRequest
	err := json.Unmarshal(payload, &req)
	if err != nil {
		return nil, err
	}

	if !c.acceptsServer() {
		// a public port is a connection made by the server
		c.Errorf("Tunnel to %q not allowed: [connections] accept_from_server = false", req.Remote)
		return &comm.CheckTunnelAllowedResponse{IsAllowed: false}, nil
	}
	allowed, err := TunnelIsAllowed(c.configHolder.Client.TunnelAllowed, req.Remote)
	if err != nil {
		return nil, err
	}
	if !allowed {
		c.Errorf(`Tunnel to %q not allowed based on "tunnel_allowed" config: %v`, req.Remote, c.configHolder.Client.TunnelAllowed)
	}

	return &comm.CheckTunnelAllowedResponse{
		IsAllowed: allowed,
	}, nil
}

// Wait blocks while the client is running.
// Can only be called once.
func (c *Client) Wait(ctx context.Context) (err error) {
	select {
	case <-c.runningc:
	case <-ctx.Done():
		c.Logger.Debugf("context canceled during client wait")
		err = ctx.Err()
	}
	return err
}

// Close manually stops the client
func (c *Client) Close() error {
	c.stopRunning()
	c.stopHealth()
	c.closeResume()
	c.closeStorage()
	c.closeDirect()
	c.watchdog.Close()
	return c.CloseConnection()
}

// stopHealth removes the doors' health file, so a health check fails at once instead of passing until the file is too
// old: the process may end before the goroutine that writes it would remove it.
func (c *Client) stopHealth() {
	c.mu.RLock()
	stop := c.healthStop
	c.mu.RUnlock()
	if stop != nil {
		stop()
	}
}

func (c *Client) CloseConnection() error {
	sshConn := c.getConn()
	if sshConn == nil {
		return nil
	}
	return sshConn.Close()
}

func (c *Client) isRunning() (isRunning bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.running
}

func (c *Client) stopRunning() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.running = false
}

// relayRemote is no address: the stream is for a browser that reaches this device through the server.
var relayRemote = net.JoinHostPort(introduce.RelayHost, strconv.Itoa(introduce.RelayPort))

func (c *Client) connectStreams(chans <-chan ssh.NewChannel) {
	c.Logger.Debugf("connectStreams started")
	for ch := range chans {
		if ch.ChannelType() == session.ChannelType {
			// A person's connection: its data is never an address, and it never waits for other channels.
			go c.handleConnectChannel(ch)
			continue
		}
		if ch.ChannelType() == doors.ChannelExit {
			// A door's connection to this client as its exit: its data is never an address either. Doors are not
			// affected by accept_from_server (share/doors/PROTOCOL.md), so this comes before that check.
			if c.doors == nil {
				_ = ch.Reject(ssh.UnknownChannelType, "tunnels between devices are off on this client")
				continue
			}
			go c.doors.HandleExit(ch)
			continue
		}
		if !c.acceptsServer() {
			// an rport channel is a connection made by the server; refused before its address is read.
			c.rejectRefused(ch, chshare.RefuseServer, "accept_from_server")
			continue
		}
		remote := string(ch.ExtraData())
		protocol := models.ProtocolTCP
		c.Debugf("handling connect stream: remote=%s, protocol=%s", remote, protocol)
		parts := strings.SplitN(remote, "/", 2)
		if len(parts) == 2 {
			remote = parts[0]
			protocol = parts[1]
		}

		if remote == relayRemote {
			go c.handleDirectRelay(ch)
			continue
		}

		// TODO: the check resolves the name and the dial resolves it again, so a name that resolves elsewhere by
		// then (DNS rebinding) gets past tunnel_allowed. procy-connect channels dial the checked addresses
		// (TunnelAllowedAddrs); this path serves old servers and is left as it is.
		allowed, err := TunnelIsAllowed(c.configHolder.Client.TunnelAllowed, remote)
		if err != nil {
			c.Errorf("Could not check if remote is allowed: %v", err)
		}
		if !allowed {
			c.Errorf(`Rejecting stream to %q based on "tunnel_allowed" config: %v`, remote, c.configHolder.Client.TunnelAllowed)
			err := ch.Reject(ssh.Prohibited, `not allowed with "tunnel_allowed" config`)
			if err != nil {
				c.Errorf("Failed to reject stream: %v", err)
			}
			continue
		}

		stream, reqs, err := ch.Accept()
		if err != nil {
			c.Debugf("Failed to accept stream: %s", err)
			continue
		}
		go ssh.DiscardRequests(reqs)

		switch protocol {
		case models.ProtocolTCP:
			l := c.Logger.Fork("tcp conn#%d", c.connStats.New())
			go chshare.HandleTCPStream(l, &c.connStats, stream, remote)
		case models.ProtocolUDP:
			go func() {
				err := newUDPHandler(c.Logger.Fork("udp#%s", remote), remote).Handle(stream)
				if err != nil {
					c.Errorf("Error with UDP: %v", err)
				}
			}()
		default:
			c.Errorf("Unsupported protocol %v for tunnel %v", protocol, remote)
			stream.Close()
		}
	}
	c.Logger.Debugf("connectStreams finished")
}

// returns all local ipv4, ipv6 addresses
func (c *Client) localIPAddresses() ([]string, []string, error) {
	ipv4 := []string{}
	ipv6 := []string{}

	addrs, err := c.systemInfo.InterfaceAddrs()
	if err != nil {
		return nil, nil, err
	}
	for _, addr := range addrs {
		var ip net.IP
		switch v := addr.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if ip.IsLoopback() {
			continue
		}
		if ip.To4() != nil {
			ipv4 = append(ipv4, ip.String())
		} else if ip.To16() != nil {
			ipv6 = append(ipv6, ip.String())
		}
	}
	return ipv4, ipv6, nil
}

func (c *Client) connectionRequest(ctx context.Context) (*chshare.ConnectionRequest, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second*5)
	defer cancel()

	connReq := &chshare.ConnectionRequest{
		ID:                     c.configHolder.Client.ID,
		Name:                   c.configHolder.Client.Name,
		SessionID:              c.SessionID,
		Tags:                   c.configHolder.Client.Tags,
		Labels:                 c.configHolder.Client.Labels,
		Remotes:                c.requestRemotes(),
		OS:                     system.UnknownValue,
		OSArch:                 c.systemInfo.GoArch(),
		OSKernel:               system.UnknownValue,
		OSFamily:               system.UnknownValue,
		OSVersion:              system.UnknownValue,
		OSVirtualizationRole:   system.UnknownValue,
		OSVirtualizationSystem: system.UnknownValue,
		Version:                chshare.BuildVersion,
		Hostname:               system.UnknownValue,
		CPUFamily:              system.UnknownValue,
		CPUModel:               system.UnknownValue,
		CPUModelName:           system.UnknownValue,
		CPUVendor:              system.UnknownValue,
		// the server doesn't need the credential or the other secrets of the configuration: it shows it to users
		ClientConfiguration: c.configHolder.Config.Redacted(),
	}
	connReq.ConnectVersion, connReq.DeviceKey = c.connectVersion()
	connReq.Refuses = c.refuses()
	connReq.DoorsVersion = clientdoors.Reported(c.configHolder.Doors, connReq.ConnectVersion)
	connReq.ResumeVersion = c.resumeVersion(connReq.ConnectVersion)
	connReq.StorageVersion, connReq.SecretsKey = c.storageVersion()
	connReq.DirectVersion = c.directVersion()
	connReq.SettingsVersion = devicesettings.Refused
	if c.configHolder.Client.SettingsFromServer {
		connReq.SettingsVersion = devicesettings.Version
	}

	var err error
	if connReq.ID == "" && c.configHolder.Client.UseSystemID {
		connReq.ID, err = machineid.ID()
		if err != nil {
			return nil, fmt.Errorf("could not use system id as client id: try to set client.id manually or disable client.use_system_id. Error: %w", err)
		}
	}

	if connReq.Name == "" && c.configHolder.Client.UseHostname {
		connReq.Name, err = c.systemInfo.Hostname()
		if err != nil {
			return nil, fmt.Errorf("could not use system hostname as client name: try to set client.name manually or disable client.use_hostname. Error: %w", err)
		}
	}

	info, err := c.systemInfo.HostInfo(ctx)
	if err != nil {
		c.Logger.Errorf("Could not get os information: %v", err)
	} else {
		connReq.OSKernel = info.OS
		connReq.OSFamily = info.PlatformFamily
	}

	os, err := c.getOS(ctx, info)
	if err != nil {
		c.Logger.Errorf("Could not get os name: %v", err)
	} else {
		connReq.OS = os
	}

	connReq.OSFullName = c.getOSFullName(info)
	if info != nil && info.PlatformVersion != "" {
		connReq.OSVersion = info.PlatformVersion
	}

	oSVirtualizationSystem, oSVirtualizationRole, err := c.systemInfo.VirtualizationInfo(ctx)
	if err != nil {
		c.Logger.Errorf("Could not get OS Virtualization Info: %v", err)
	} else {
		connReq.OSVirtualizationSystem = oSVirtualizationSystem
		connReq.OSVirtualizationRole = oSVirtualizationRole
	}

	connReq.IPv4, connReq.IPv6, err = c.localIPAddresses()
	if err != nil {
		c.Logger.Errorf("Could not get local ips: %v", err)
	}

	hostname, err := c.systemInfo.Hostname()
	if err != nil {
		c.Logger.Errorf("Could not get hostname: %v", err)
	} else {
		connReq.Hostname = hostname
	}

	cpuInfo, err := c.systemInfo.CPUInfo(ctx)

	if err != nil {
		c.Logger.Errorf("Could not get cpu information: %v", err)
	}

	if len(cpuInfo.CPUs) > 0 {
		connReq.CPUFamily = cpuInfo.CPUs[0].Family
		connReq.CPUModel = cpuInfo.CPUs[0].Model
		connReq.CPUModelName = cpuInfo.CPUs[0].ModelName
		connReq.CPUVendor = cpuInfo.CPUs[0].VendorID
	}
	connReq.NumCPUs = cpuInfo.NumCores

	memoryInfo, err := c.systemInfo.MemoryStats(ctx)
	if err != nil {
		c.Logger.Errorf("Could not get memory information: %v", err)
	} else if memoryInfo != nil {
		connReq.MemoryTotal = memoryInfo.Total
	}

	connReq.Timezone = c.getTimezone()

	return connReq, nil
}

func (c *Client) getOS(ctx context.Context, info *host.InfoStat) (string, error) {
	if info == nil {
		return system.UnknownValue, nil
	} else if info.OS == "windows" {
		return info.Platform + " " + info.PlatformVersion + " " + info.PlatformFamily, nil
	}
	return c.systemInfo.Uname(ctx)
}

func (c *Client) getOSFullName(infoStat *host.InfoStat) string {
	if infoStat == nil {
		return system.UnknownValue
	}

	return fmt.Sprintf("%s %s", strings.Title(strings.ToLower(infoStat.Platform)), infoStat.PlatformVersion)
}

func (c *Client) getTimezone() string {
	return c.systemInfo.SystemTime().Format("MST (UTC-07:00)")
}

func (c *Client) localAddrForInterface(ifaceName string) (net.Addr, error) {
	iface, err := net.InterfaceByName(ifaceName)
	if err != nil {
		return nil, errors.Wrapf(err, "unable to find %s", ifaceName)
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return nil, errors.Wrapf(err, "unable to get address for %s", ifaceName)
	}
	var selected net.IP
	for _, a := range addrs {
		ip, _, err := net.ParseCIDR(a.String())
		if err != nil {
			return nil, err
		}
		if ip.IsUnspecified() {
			continue
		}
		selected = ip
		break
	}
	if selected == nil {
		return nil, errors.Errorf("no address found for %s", ifaceName)
	}
	laddr, err := net.ResolveTCPAddr("tcp", fmt.Sprintf("%v:0", selected))
	if err != nil {
		return nil, errors.Wrapf(err, "could not resolve tcp address for %s", ifaceName)
	}

	c.Infof("Connecting using %s (%s)", iface.Name, selected)

	return laddr, nil
}

func (c *Client) updateAttributes(payload []byte) (any, error) {
	c.mu.RLock()
	attributesFilePath := c.configHolder.Client.AttributesFilePath
	c.mu.RUnlock()

	if attributesFilePath == "" {
		return nil, fmt.Errorf("attributes file path not set")
	}

	configHolder := &models.Attributes{}
	err := json.Unmarshal(payload, configHolder)
	if err != nil {
		return nil, fmt.Errorf("payload unreadable: %v", err)
	}

	data, err := json.Marshal(configHolder)
	if err != nil {
		return nil, fmt.Errorf("can't serialize attributes: %v", err)
	}

	err = os.WriteFile(attributesFilePath, data, 0600)
	if err != nil {
		return nil, fmt.Errorf("can't write attributes to file: %v", err)
	}

	c.mu.Lock()
	c.configHolder.Client.Tags = configHolder.Tags
	c.configHolder.Client.Labels = configHolder.Labels
	c.mu.Unlock()

	return struct {
		Status string `json:"status"`
	}{Status: "OK"}, nil
}
