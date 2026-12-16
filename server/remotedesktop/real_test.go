package remotedesktop

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRealDesktops needs a guacd and desktops, which CI starts (.github/workflows/test_remote_desktop.yml):
//
//	PROCY_TEST_GUACD         127.0.0.1:4822
//	PROCY_TEST_BRIDGE_PORTS  optional: 31000-31099
//	PROCY_TEST_GUACD_RESTART optional: /run/guacd-restart.sock, for a guacd that serves one desktop at a time, at the
//	                         first port of PROCY_TEST_BRIDGE_PORTS
//	PROCY_TEST_DESKTOPS      tls://user:password@host:port nla://DOMAIN%5Cuser:password@host:port
//	PROCY_TEST_HOLD          optional: 2m, how long each desktop stays open
func TestRealDesktops(t *testing.T) {
	address := os.Getenv("PROCY_TEST_GUACD")
	if address == "" {
		t.Skip("PROCY_TEST_GUACD is not set")
	}
	var ports PortRange
	if first, last, ok := strings.Cut(os.Getenv("PROCY_TEST_BRIDGE_PORTS"), "-"); ok {
		ports.First, _ = strconv.Atoi(first)
		ports.Last, _ = strconv.Atoi(last)
	}
	c := Config{Address: address, BridgeHost: "127.0.0.1", BridgePorts: ports}
	if c.RestartSocket = os.Getenv("PROCY_TEST_GUACD_RESTART"); c.RestartSocket != "" {
		c.Instances = []Instance{{Address: address, BridgePort: ports.First}}
	}
	g := New(c)
	defer g.Close()
	require.True(t, g.Available(context.Background()))

	desktops := strings.Fields(os.Getenv("PROCY_TEST_DESKTOPS"))
	require.NotEmpty(t, desktops)
	for _, text := range desktops {
		u, err := url.Parse(text)
		require.NoError(t, err)
		t.Run(u.Scheme, func(t *testing.T) { testRealDesktop(t, g, u) })
	}
}

func testRealDesktop(t *testing.T, g *Guacd, u *url.URL) {
	hold, _ := time.ParseDuration(os.Getenv("PROCY_TEST_HOLD"))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute+hold)
	defer cancel()
	dial := func(ctx context.Context) (io.ReadWriteCloser, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", u.Host)
	}
	conn, err := dial(ctx)
	require.NoError(t, err)
	id, err := ReadIdentity(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, u.Scheme == "nla", id.NLA)

	login := Login{Username: u.User.Username(), Fingerprint: id.Fingerprint, NLA: id.NLA}
	login.Password, _ = u.User.Password()
	if domain, name, ok := strings.Cut(login.Username, `\`); ok {
		login.Domain, login.Username = domain, name
	}
	options := Options{Width: 1280, Height: 800, Keyboard: "en-us-qwerty", Timezone: "Europe/Berlin"}

	d, err := g.Connect(ctx, dial, login, options)
	require.NoError(t, err)
	seen := map[string]bool{}
	for !seen["img"] || !seen["sync"] {
		i, _, err := d.Next()
		require.NoError(t, err)
		opcode, _, _ := bytes.Cut(i, []byte{','})
		_, name, _ := strings.Cut(string(opcode), ".")
		seen[name] = true
	}
	in, human, err := d.Filter([]byte("3.key,2.97,1.1;3.key,2.97,1.0;5.mouse,3.100,3.100,1.0;"))
	require.NoError(t, err)
	assert.True(t, human)
	_, err = d.Write(in)
	require.NoError(t, err)
	ended := make(chan error, 1)
	go func() {
		for {
			if _, _, err := d.Next(); err != nil {
				ended <- err
				return
			}
		}
	}()
	select {
	case err = <-ended:
		t.Errorf("the desktop ended: %v", err)
	case <-time.After(hold):
	}
	d.Close()

	login.Fingerprint = "sha256:" + strings.Repeat("00:", 31) + "00"
	_, err = g.Connect(ctx, dial, login, options)
	require.ErrorIs(t, err, ErrOtherCertificate)

	login.Fingerprint = id.Fingerprint
	if id.NLA { // without it, the desktop asks again on its own screen
		login.Password = "wrong"
		_, err = g.Connect(ctx, dial, login, options)
		require.ErrorIs(t, err, ErrRefused)
	} else {
		login.NLA = true
		_, err = g.Connect(ctx, dial, login, options)
		require.Error(t, err, "nothing is sent to a machine that doesn't do NLA any more")
	}
}
