package remotedesktop

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"math/big"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/remotedesktop/rdtest"
)

func TestInstructions(t *testing.T) {
	sent := appendInstruction(nil, "clipboard", "", "grüße, 日本;😀")
	assert.Equal(t, "9.clipboard,0.,11.grüße, 日本;😀;", string(sent))
	sent = appendInstruction(sent, "nop")

	i, rest, err := splitInstruction(sent)
	require.NoError(t, err)
	assert.Equal(t, []string{"clipboard", "", "grüße, 日本;😀"}, i)
	i, rest, err = splitInstruction(rest)
	require.NoError(t, err)
	assert.Equal(t, []string{"nop"}, i)
	assert.Empty(t, rest)

	r := newInstructionReader(bytes.NewReader(sent))
	raw, opcode, err := r.next()
	require.NoError(t, err)
	assert.Equal(t, "clipboard", opcode)
	raw2, opcode, err := r.next()
	require.NoError(t, err)
	assert.Equal(t, "nop", opcode)
	assert.Equal(t, "3.nop;", string(raw2))
	assert.NotEmpty(t, raw)
	_, _, err = r.next()
	assert.ErrorIs(t, err, io.EOF)

	for _, bad := range []string{"", "x", "3.nop", "3.nop:", "4.nop;", "2.nop;", "-1.a;", ".;", "9999999.a;", "99999999999.a;", "1.\xff;", "3.nop,;"} {
		_, _, err := splitInstruction([]byte(bad))
		assert.Error(t, err, bad)
	}
	for _, bad := range []string{"x", "3.nop:", "-1.a;", ".;", "9999999.a;", "99999999999.a;"} {
		_, _, err := newInstructionReader(strings.NewReader(bad)).next()
		assert.ErrorIs(t, err, errBadInstruction, bad)
	}
}

func TestInputFilter(t *testing.T) {
	var f inputFilter
	for _, c := range []struct {
		in, out []string
		human   bool
	}{
		{[]string{"mouse", "10", "20", "1"}, []string{"mouse", "10", "20", "1"}, true},
		{[]string{"mouse", "100000", "-7", "0"}, []string{"mouse", "65536", "0", "0"}, true},
		{[]string{"key", "65293", "1"}, []string{"key", "65293", "1"}, true},
		{[]string{"key", "x", "1"}, nil, true},
		{[]string{"sync", "12"}, []string{"sync", "12"}, false},
		{[]string{"ack", "1", "OK", "0"}, []string{"ack", "1", "OK", "0"}, false},
		{[]string{"sync"}, nil, false},
		{[]string{"sync", "x"}, nil, false},
		{[]string{"ack", "1"}, nil, false},
		{[]string{"ack", "1", "OK", "x"}, nil, false},
		{[]string{"size", "1024", "700", "x"}, nil, false},
		{[]string{"nop"}, nil, false},
		{[]string{"size", "100000", "100"}, []string{"size", "4096", "200"}, false},
		{[]string{"size", "1025", "700"}, []string{"size", "1024", "700"}, false},
		{[]string{"size", "a", "700"}, nil, false},
		{[]string{"clipboard", "3", "text/html"}, nil, false},
		{[]string{"blob", "3", "YQ=="}, nil, false},
		{[]string{"clipboard", "3", "text/plain"}, []string{"clipboard", "3", "text/plain"}, true},
		{[]string{"blob", "3", "YQ=="}, []string{"blob", "3", "YQ=="}, false},
		{[]string{"end", "3"}, []string{"end", "3"}, false},
		{[]string{"end", "3"}, nil, false},
		{[]string{"blob", "3", "YQ=="}, nil, false},
		// Not for browsers: changing the connection, files, devices, other screens.
		{[]string{"argv", "1", "text/plain", "password"}, nil, false},
		{[]string{"file", "1", "text/plain", "x"}, nil, false},
		{[]string{"pipe", "1", "text/plain", "x"}, nil, false},
		{[]string{"put", "0", "1", "text/plain", "/x"}, nil, false},
		{[]string{"get", "0", "/"}, nil, false},
		{[]string{"audio", "1", "audio/L16"}, nil, false},
		{[]string{"select", "$id"}, nil, false},
		{[]string{"disconnect"}, nil, false},
	} {
		out, human, err := f.filter(rdtest.Instruction(c.in...))
		require.NoError(t, err)
		want := ""
		if c.out != nil {
			want = string(rdtest.Instruction(c.out...))
		}
		assert.Equal(t, want, string(out), c.in)
		assert.Equal(t, c.human, human, c.in)
	}
	out, human, err := f.filter([]byte("4.sync,1.1;3.key,2.65,1.1;4.file,1.1;"))
	require.NoError(t, err)
	assert.True(t, human)
	assert.Equal(t, "4.sync,1.1;3.key,2.65,1.1;", string(out))
	_, _, err = f.filter([]byte("3.key,2.65"))
	assert.Error(t, err, "only whole instructions")
}

// Without the clipboard (a desktop of an approval of recorded sessions: the clipboard isn't recorded), nothing of it
// passes from the browser, and the rest does as before.
func TestInputFilterWithoutClipboard(t *testing.T) {
	f := inputFilter{noClipboard: true}
	for _, in := range [][]string{{"clipboard", "3", "text/plain"}, {"blob", "3", "YQ=="}, {"end", "3"}} {
		out, _, err := f.filter(rdtest.Instruction(in...))
		require.NoError(t, err)
		assert.Empty(t, out, in)
	}
	out, human, err := f.filter(rdtest.Instruction("key", "65", "1"))
	require.NoError(t, err)
	assert.True(t, human)
	assert.Equal(t, string(rdtest.Instruction("key", "65", "1")), string(out))
}

// guacd is told not to copy or paste, and what it sends of the clipboard anyway doesn't reach the browser; other
// streams do.
func TestConnectWithoutClipboard(t *testing.T) {
	g, fake, m, dial := newPair(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	login := Login{Username: "anna", Password: "pw", Fingerprint: m.Fingerprint(), NLA: true}
	d, err := g.Connect(ctx, dial, login, Options{Width: 1024, Height: 700, NoClipboard: true})
	require.NoError(t, err)
	defer d.Close()
	p := fake.Connects()[0]
	assert.Equal(t, "true", p["disable-copy"])
	assert.Equal(t, "true", p["disable-paste"])
	for {
		raw, _, err := d.Next()
		require.NoError(t, err)
		if i, _, _ := splitInstruction(raw); i[0] == "sync" {
			break
		}
	}
	fake.Send("clipboard", "7", "text/plain")
	fake.Send("blob", "7", "c2VjcmV0")
	fake.Send("end", "7")
	fake.Send("img", "8", "14", "0", "image/png", "0", "0")
	fake.Send("blob", "8", "cGljdHVyZQ==")
	fake.Send("end", "8")
	var seen [][]string
	for len(seen) < 3 {
		raw, _, err := d.Next()
		require.NoError(t, err)
		i, _, err := splitInstruction(raw)
		require.NoError(t, err)
		seen = append(seen, i)
	}
	assert.Equal(t, [][]string{{"img", "8", "14", "0", "image/png", "0", "0"}, {"blob", "8", "cGljdHVyZQ=="}, {"end", "8"}}, seen)

	out, _, err := d.Filter([]byte(string(rdtest.Instruction("clipboard", "1", "text/plain")) +
		string(rdtest.Instruction("blob", "1", "YQ==")) + string(rdtest.Instruction("end", "1"))))
	require.NoError(t, err)
	assert.Empty(t, out)

	// with the clipboard, guacd may copy and paste
	d2, err := g.Connect(ctx, dial, login, Options{Width: 1024, Height: 700})
	require.NoError(t, err)
	defer d2.Close()
	p = fake.Connects()[1]
	assert.Equal(t, "false", p["disable-copy"])
	assert.Equal(t, "false", p["disable-paste"])
}

func TestFitSize(t *testing.T) {
	for _, c := range [][4]int{
		{1920, 1080, 1920, 1080}, {1921, 1081, 1920, 1081}, {0, 5, 1280, 800}, {10, 10, 200, 200}, {3840, 2160, 3840, 2160},
	} {
		w, h := FitSize(c[0], c[1])
		assert.Equal(t, [2]int{c[2], c[3]}, [2]int{w, h}, c)
	}
	w, h := FitSize(8000, 8000)
	assert.LessOrEqual(t, w*h, maxPixels)
	assert.InDelta(t, w, h, 2)
	w, h = FitSize(1<<62, 1<<62)
	assert.LessOrEqual(t, w*h, maxPixels)
}

func dialBridge(t *testing.T, b *bridge) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", b.ln.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func request(token string) []byte {
	body := []byte{1, 0, 8, 0, 2, 0, 0, 0}
	if token != "" {
		body = append([]byte(token+"\r\n"), body...)
	}
	return connectRequest(body)
}

// Whoever connects to a bridge before guacd gets nothing, and doesn't take guacd's place.
func TestBridgeOnlyServesWhoKnowsTheSecret(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b, err := newBridge("127.0.0.1", PortRange{})
	require.NoError(t, err)
	address := b.ln.Addr().String()

	type result struct {
		conn net.Conn
		msg  []byte
		err  error
	}
	got := make(chan result, 1)
	go func() {
		c, msg, err := b.accept(ctx)
		got <- result{c, msg, err}
	}()

	var impostors []net.Conn
	for _, msg := range [][]byte{
		nil, // silent
		request(""),
		request(strings.Repeat("x", len(b.secret))),
		request("Cookie: mstshash=" + b.secret),
		request(b.secret[:len(b.secret)-1]),
		[]byte("GET / HTTP/1.1\r\n\r\n"),
		{3, 0, 0xff, 0xff},
		{3, 0, 0, 4},
	} {
		c := dialBridge(t, b)
		impostors = append(impostors, c)
		if msg != nil {
			_, err := c.Write(msg)
			require.NoError(t, err)
			_ = c.SetReadDeadline(time.Now().Add(firstMessageTimeout + 5*time.Second))
			_, err = c.Read(make([]byte, 1))
			assert.True(t, errors.Is(err, io.EOF) || strings.Contains(err.Error(), "reset"), "%v", err)
		}
	}
	select {
	case r := <-got:
		t.Fatalf("an impostor was accepted: %v", r.err)
	default:
	}
	// Many silent ones don't keep guacd out.
	for range 3 * maxUnproven {
		impostors = append(impostors, dialBridge(t, b))
	}

	guacd := dialBridge(t, b)
	_, err = guacd.Write(request(b.secret))
	require.NoError(t, err)
	r := <-got
	require.NoError(t, r.err)
	defer r.conn.Close()
	assert.Equal(t, request(""), r.msg, "the machine must not see the secret")

	// One connection only: everybody else is cut off, and nobody can come later.
	for _, c := range impostors {
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, err = c.Read(make([]byte, 1))
		var timeout net.Error
		assert.False(t, errors.As(err, &timeout) && timeout.Timeout(), "an impostor is still connected")
	}
	_, err = net.Dial("tcp", address)
	assert.Error(t, err)

	_, err = guacd.Write([]byte("hello"))
	require.NoError(t, err)
	buf := make([]byte, 5)
	_, err = io.ReadFull(r.conn, buf)
	require.NoError(t, err)
	assert.Equal(t, "hello", string(buf))
}

// A program that keeps connecting doesn't keep guacd out.
func TestBridgeUnderFlood(t *testing.T) {
	for range 5 {
		b, err := newBridge("127.0.0.1", PortRange{})
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		flood, stop := context.WithCancel(ctx)
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				var open []net.Conn
				for flood.Err() == nil {
					c, err := net.Dial("tcp", b.ln.Addr().String())
					if err != nil {
						break
					}
					if open = append(open, c); len(open) > 100 {
						_ = open[0].Close()
						open = open[1:]
					}
				}
				for _, c := range open {
					_ = c.Close()
				}
			})
		}
		wg.Go(func() {
			time.Sleep(50 * time.Millisecond)
			for flood.Err() == nil { // almost always once
				c, err := net.Dial("tcp", b.ln.Addr().String())
				if err != nil {
					return
				}
				_, _ = c.Write(request(b.secret))
				_, err = c.Read(make([]byte, 1))
				_ = c.Close()
				if err == nil {
					return
				}
			}
		})
		conn, _, err := b.accept(ctx)
		require.NoError(t, err)
		_ = conn.Close()
		stop()
		wg.Wait()
		cancel()
	}
}

func TestBridgeEndsWithItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	b, err := newBridge("127.0.0.1", PortRange{})
	require.NoError(t, err)
	time.AfterFunc(20*time.Millisecond, cancel)
	_, _, err = b.accept(ctx)
	require.ErrorIs(t, err, context.Canceled)
	assert.Eventually(t, func() bool { // closed, at the latest when Accept has returned
		c, err := net.Dial("tcp", b.ln.Addr().String())
		if err == nil {
			_ = c.Close()
		}
		return err != nil
	}, 5*time.Second, time.Millisecond)
}

func TestBridgePorts(t *testing.T) {
	first, err := newBridge("127.0.0.1", PortRange{})
	require.NoError(t, err)
	defer first.close()
	_, err = newBridge("127.0.0.1", PortRange{first.port(), first.port()})
	require.ErrorIs(t, err, ErrBusy)
	first.close()
	second, err := newBridge("127.0.0.1", PortRange{first.port(), first.port()})
	require.NoError(t, err)
	assert.Equal(t, first.port(), second.port())
	second.close()
}

func identityOf(t *testing.T, m *rdtest.Machine) (*Identity, error) {
	t.Helper()
	c, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(m.Port())))
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return ReadIdentity(ctx, c)
}

func TestReadIdentity(t *testing.T) {
	m := rdtest.NewMachine(t, "pw")
	id, err := identityOf(t, m)
	require.NoError(t, err)
	assert.True(t, id.NLA)
	assert.Equal(t, m.Fingerprint(), id.Fingerprint)

	m.OfferNLA(false)
	id, err = identityOf(t, m)
	require.NoError(t, err)
	assert.False(t, id.NLA)
	assert.Equal(t, m.Fingerprint(), id.Fingerprint)
	assert.Empty(t, m.Received(), "nothing is sent after the handshake")

	m.OfferNoTLS()
	_, err = identityOf(t, m)
	require.ErrorIs(t, err, ErrNoTLS)
}

// Windows makes such certificates for itself, and Go refuses them unless told otherwise (cmd/rportd/main.go).
func TestReadIdentityOfANegativeSerialNumber(t *testing.T) {
	t.Setenv("GODEBUG", "x509negativeserial=1")
	m := rdtest.NewMachine(t, "pw")
	m.SetCertificate(rdtest.NewCertificate(t, big.NewInt(-5)))
	id, err := identityOf(t, m)
	require.NoError(t, err)
	assert.Equal(t, m.Fingerprint(), id.Fingerprint)

	main, err := os.ReadFile("../../cmd/rportd/main.go")
	require.NoError(t, err)
	assert.Contains(t, string(main), "\n//go:debug x509negativeserial=1\n")
}

func TestReadIdentityOfOthers(t *testing.T) {
	here, there := net.Pipe()
	go func() {
		r := bufio.NewReader(there)
		_, _ = r.ReadByte()
		_, _ = there.Write([]byte("SSH-2.0-OpenSSH_9.6\r\n"))
	}()
	_, err := ReadIdentity(context.Background(), here)
	require.ErrorIs(t, err, ErrNotRDP)

	here, _ = net.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = ReadIdentity(ctx, here)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func newPair(t *testing.T) (*Guacd, *rdtest.Guacd, *rdtest.Machine, DialFunc) {
	fake, m := rdtest.NewGuacd(t), rdtest.NewMachine(t, "pw")
	g := New(Config{Address: fake.Address(), BridgeHost: "127.0.0.1"})
	return g, fake, m, func(ctx context.Context) (io.ReadWriteCloser, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(m.Port())))
	}
}

func TestConnect(t *testing.T) {
	g, fake, m, dial := newPair(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var early []byte
	fake.BeforeDial = func(address string) {
		// Somebody else is faster than guacd.
		c, err := net.Dial("tcp", address)
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = c.Write(request(""))
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		early, _ = io.ReadAll(c)
	}
	login := Login{Username: "anna", Domain: "CORP", Password: "pw", Fingerprint: m.Fingerprint(), NLA: true}
	start := time.Now()
	d, err := g.Connect(ctx, dial, login, Options{Width: 1024, Height: 700, Keyboard: "de-de-qwertz", Timezone: "Europe/Berlin"})
	require.NoError(t, err)
	defer d.Close()
	assert.Less(t, time.Since(start), 900*time.Millisecond, "guacd sat on the picture")
	assert.Empty(t, early)
	assert.Equal(t, []string{`CORP\anna pw de-de-qwertz`}, m.Received())
	require.Len(t, m.Requests(), 1, "only guacd got to the machine")
	assert.Len(t, m.Requests()[0], 19, "and the machine didn't see the secret")

	p := fake.Connects()[0]
	assert.Equal(t, "false", p["ignore-cert"])
	assert.Equal(t, "false", p["cert-tofu"])
	assert.Equal(t, "nla", p["security"])
	assert.Equal(t, "", p["recording-path"])
	assert.Equal(t, "false", p["enable-drive"])
	assert.Equal(t, "true", p["disable-audio"])
	assert.Equal(t, "1024", p["width"])

	var seen []string
	for len(seen) < 4 {
		raw, drawn, err := d.Next()
		require.NoError(t, err)
		i, _, err := splitInstruction(raw)
		require.NoError(t, err)
		seen = append(seen, i[0])
		assert.Equal(t, i[0] != "sync", drawn)
	}
	assert.Equal(t, []string{"cursor", "size", "size", "sync"}, seen)

	out, human, err := d.Filter([]byte("3.key,2.65,1.1;"))
	require.NoError(t, err)
	assert.True(t, human)
	_, err = d.Write(out)
	require.NoError(t, err)
	assert.Eventually(t, func() bool { return len(fake.Received()) == 3 }, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, [][]string{{"mouse", "0", "0", "128"}, {"mouse", "0", "0", "0"}, {"key", "65", "1"}}, fake.Received())

	fake.Send("error", "Disconnected by other connection.", "521")
	_, _, err = d.Next()
	var status *StatusError
	require.ErrorAs(t, err, &status)
	assert.Equal(t, StatusSessionConflict, status.Code)
	assert.NoError(t, d.DeviceError())
	d.Close()
	assert.Eventually(t, func() bool { return fake.Desktops() == 0 }, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, 1, fake.Goodbyes())
}

// With an idle desktop guacd doesn't always notice that the machine is gone.
func TestMachineGoneUnnoticed(t *testing.T) {
	g, fake, m, dial := newPair(t)
	fake.Deaf.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	d, err := g.Connect(ctx, dial, Login{Username: "anna", Password: "pw", Fingerprint: m.Fingerprint(), NLA: true}, Options{})
	require.NoError(t, err)
	defer d.Close()
	m.Drop()
	for err == nil {
		_, _, err = d.Next()
	}
	require.ErrorIs(t, err, ErrDropped)
	assert.NoError(t, ctx.Err())
}

func TestConnectBoundsWhatComesBeforeThePicture(t *testing.T) {
	g, fake, m, dial := newPair(t)
	fake.Chatty.Store(true)
	_, err := g.Connect(context.Background(), dial, Login{Username: "anna", Password: "pw", Fingerprint: m.Fingerprint(), NLA: true}, Options{})
	require.ErrorContains(t, err, "too much")
}

func TestConnectFailures(t *testing.T) {
	g, fake, m, dial := newPair(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	good := Login{Username: "anna", Password: "pw", Fingerprint: m.Fingerprint(), NLA: true}

	wrong := good
	wrong.Password = "nope"
	_, err := g.Connect(ctx, dial, wrong, Options{})
	require.ErrorIs(t, err, ErrRefused)

	// The machine is another one by now, or somebody poses as it.
	before := len(m.Received())
	m.SetCertificate(rdtest.NewCertificate(t, big.NewInt(2)))
	_, err = g.Connect(ctx, dial, good, Options{})
	require.ErrorIs(t, err, ErrOtherCertificate)
	assert.Len(t, m.Received(), before, "nothing was sent to it")
	good.Fingerprint = m.Fingerprint()

	// It pretends not to know NLA, in the hope for a password.
	m.OfferNLA(false)
	_, err = g.Connect(ctx, dial, good, Options{})
	require.Error(t, err)
	assert.Len(t, m.Received(), before)
	m.OfferNLA(true)

	unreachable := errors.New("no route")
	_, err = g.Connect(ctx, func(context.Context) (io.ReadWriteCloser, error) { return nil, unreachable }, good, Options{})
	require.ErrorIs(t, err, unreachable)

	short, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	_, err = g.Connect(short, func(ctx context.Context) (io.ReadWriteCloser, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}, good, Options{})
	require.ErrorIs(t, err, context.DeadlineExceeded)

	for _, missing := range []Login{{Username: "a", Password: "b"}, {Username: "a", Fingerprint: "c"}} {
		_, err = g.Connect(ctx, dial, missing, Options{})
		require.Error(t, err)
	}
	assert.Equal(t, 0, fake.Desktops())
	fake.Stop()
	_, err = g.Connect(ctx, dial, good, Options{})
	require.ErrorIs(t, err, ErrUnavailable)
}

// The first answer is for all who ask, also when the first of them has gone.
func TestAvailableIsAskedOnce(t *testing.T) {
	g, _, _, _ := newPair(t)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	g.Available(gone)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() { assert.True(t, g.Available(context.Background())) })
	}
	wg.Wait()
}

func TestAvailable(t *testing.T) {
	fake := rdtest.NewGuacd(t)
	now := time.Now()
	g := New(Config{Address: fake.Address()})
	g.now = func() time.Time { return now }
	ctx := context.Background()
	assert.True(t, g.Available(ctx))
	fake.SetArgs([]string{"VERSION_1_3_0", "hostname", "port", "username", "password", "security", "load-balance-info"})
	assert.True(t, g.Available(ctx), "it isn't asked each time")
	now = now.Add(availableFor)
	g.Available(ctx)
	assert.Eventually(t, func() bool { return !g.Available(ctx) }, 5*time.Second, 5*time.Millisecond, "version 1.5 can't check certificates")
	fake.SetArgs(rdtest.Args)
	assert.False(t, g.Available(ctx))
	now = now.Add(unavailableFor)
	g.Available(ctx)
	assert.Eventually(t, func() bool { return g.Available(ctx) }, 5*time.Second, 5*time.Millisecond)

	g = New(Config{Address: "127.0.0.1:1"})
	assert.False(t, g.Available(ctx))
}

// guacd hangs up on a machine with another certificate while the machine still sends: that isn't the machine's failure,
// and guacd's own reason is the one to tell.
func TestGuacdHangingUpIsntTheDevicesFailure(t *testing.T) {
	broken := errors.New("broken")
	guacd, other := net.Pipe()
	require.NoError(t, other.Close())
	assert.NoError(t, copyFromDevice(guacd, strings.NewReader("more")), "guacd is gone")
	assert.NoError(t, copyFromDevice(io.Discard, strings.NewReader("all")), "the machine closed the connection")
	assert.ErrorIs(t, copyFromDevice(io.Discard, io.MultiReader(strings.NewReader("some"), iotest.ErrReader(broken))), broken)
}
