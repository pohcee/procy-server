// Package direct_test runs this tree's rportd and rport, and connects a browser (pion's WebRTC in its
// place; share/direct/web/test has Chrome) to a program on the device: the server introduces the two, and the bytes go
// between them alone.
package direct_test

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/bdd/helpers"
	"github.com/pohcee/procy-server/share/direct"
	"github.com/pohcee/procy-server/share/direct/introduce"
)

const origin = "https://app.example.com"

// program is the one on the device: it answers a line with itself, if the stream has the secret.
func program(t *testing.T, secret func() string) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				line, _ := r.ReadBytes('\n')
				var pre direct.Preamble
				if json.Unmarshal(line, &pre) != nil || pre.Secret != secret() {
					return
				}
				_, _ = io.Copy(c, r)
			}()
		}
	}()
	return l.Addr().String()
}

type token struct {
	key ed25519.PrivateKey
}

func (k token) sign(device, fp string) string {
	h, _ := json.Marshal(map[string]string{"alg": "EdDSA", "kid": "k1"})
	b, _ := json.Marshal(map[string]any{"aud": introduce.Audience, "device": device, "fp": fp, "exp": time.Now().Add(time.Minute).Unix()})
	s := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(b)
	return s + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(k.key, []byte(s)))
}

type browser struct {
	t     *testing.T
	pc    *webrtc.PeerConnection
	offer string
	fp    string
	hello chan string
}

func newBrowser(t *testing.T) *browser {
	var se webrtc.SettingEngine
	se.DetachDataChannels()
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(webrtc.Configuration{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = pc.Close() })
	b := &browser{t: t, pc: pc, hello: make(chan string, 10)}
	b.channel(direct.ControlLabel, func(data []byte, _ bool) { b.hello <- string(data) })
	o, err := pc.CreateOffer(nil)
	require.NoError(t, err)
	gathered := webrtc.GatheringCompletePromise(pc)
	require.NoError(t, pc.SetLocalDescription(o))
	<-gathered
	b.offer = pc.LocalDescription().SDP
	b.fp, err = introduce.OfferFingerprint([]string{b.offer})
	require.NoError(t, err)
	return b
}

func (b *browser) channel(label string, on func(data []byte, text bool)) (*webrtc.DataChannel, chan struct{}) {
	dc, err := b.pc.CreateDataChannel(label, nil)
	require.NoError(b.t, err)
	open := make(chan struct{})
	dc.OnOpen(func() {
		raw, err := dc.Detach()
		close(open)
		if err != nil {
			return
		}
		go func() {
			buf := make([]byte, 1<<16)
			for {
				n, text, err := raw.ReadDataChannel(buf)
				if err != nil {
					return
				}
				on(append([]byte{}, buf[:n]...), text)
			}
		}()
	})
	return dc, open
}

// ask sends the offer to the server, as a page does.
func ask(t *testing.T, p *helpers.Pair, tok, offer string) (int, map[string]any) {
	b, _ := json.Marshal(introduce.OfferRequest{Token: tok, Offers: []string{offer}})
	req, err := http.NewRequest(http.MethodPost, p.API+"/direct/default/connect", bytes.NewReader(b))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origin)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	var out map[string]any
	require.NoError(t, json.NewDecoder(res.Body).Decode(&out))
	return res.StatusCode, out
}

func TestDirectConnection(t *testing.T) {
	root := helpers.FindProjectRoot(t)
	rportd, rport := helpers.Build(t, filepath.Join(root, "cmd/rportd")), helpers.Build(t, filepath.Join(root, "cmd/rport"))
	pub, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	public, sign := base64.RawURLEncoding.EncodeToString(pub), token{key}
	stunPort := helpers.FreeFixedPort(t)
	p := helpers.StartPairWith(t, rportd, rport, helpers.PairOptions{ServerConf: fmt.Sprintf("\n[direct]\n  stun_listen = \"127.0.0.1:%d\"\n", stunPort)})

	programFile := ""
	prog := func() (out direct.Program) {
		b, _ := os.ReadFile(programFile)
		_ = json.Unmarshal(b, &out)
		return out
	}
	target := program(t, func() string { return prog().Secret })
	dev := p.NewClient(rport, "direct-1")
	dev.Configure("")
	dev.Start()

	b := newBrowser(t)
	tok := sign.sign(dev.ID, b.fp)
	status, out := ask(t, p, tok, b.offer)
	assert.Equal(t, http.StatusForbidden, status, "before the organization has keys: %v", out)

	require.Equal(t, http.StatusOK, p.Do(http.MethodPut, "/organization/direct", strings.NewReader(
		`{"keys":[{"id":"k1","key":"`+public+`"}],"origins":["`+origin+`"]}`), "application/json", nil))
	var set struct {
		Path string
		Keys []struct{ ID string }
	}
	require.Equal(t, http.StatusOK, p.Get("/organization/direct", &set))
	assert.Equal(t, "/api/v1/direct/default/connect", set.Path)
	assert.Len(t, set.Keys, 1)
	setTunnel := func(target string) int {
		return p.Do(http.MethodPut, "/clients/"+dev.ID+"/direct", strings.NewReader(
			`{"tunnel":{"name":"test","target":"`+target+`","enabled":true}}`), "application/json", nil)
	}
	require.Equal(t, http.StatusOK, setTunnel(target))
	assert.Equal(t, http.StatusBadRequest, setTunnel("192.0.2.1:80"))
	var got struct {
		State struct {
			State       string
			ProgramFile string `json:"program_file"`
		}
		Check struct{ Result string }
	}
	p.WaitFor("the device to have its settings", 30*time.Second, func() bool {
		return p.Get("/clients/"+dev.ID+"/direct", &got) == http.StatusOK && got.State.State == introduce.StateReady
	})
	programFile = got.State.ProgramFile
	assert.Equal(t, target, prog().Target)

	p.WaitFor("the device to answer", 30*time.Second, func() bool {
		status, out = ask(t, p, tok, b.offer)
		return status == http.StatusOK
	})
	answer := out["answers"].([]any)[0].(string)
	fp, err := introduce.OfferFingerprint([]string{answer})
	require.NoError(t, err)
	assert.Equal(t, prog().Fingerprint, fp, "the key that the program on the device can tell the application")
	require.NoError(t, b.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}))
	select {
	case m := <-b.hello:
		assert.JSONEq(t, `{"hello":1}`, m)
	case <-time.After(20 * time.Second):
		t.Fatal("no connection")
	}

	echo := func() {
		got := make(chan string, 10)
		dc, open := b.channel(direct.StreamLabel, func(data []byte, text bool) {
			if !text {
				got <- string(data)
			}
		})
		select {
		case <-open:
		case <-time.After(20 * time.Second):
			t.Fatal("the stream didn't open")
		}
		require.NoError(t, dc.SendText(`{"more":1000}`))
		require.NoError(t, dc.Send([]byte("hello device\n")))
		select {
		case s := <-got:
			assert.Equal(t, "hello device\n", s)
		case <-time.After(20 * time.Second):
			t.Fatal("no answer from the program")
		}
	}
	echo()

	t.Run("it doesn't need the server any more", func(_ *testing.T) {
		p.RestartServer()
		echo()
		dev.WaitConnected()
		echo()
	})
	t.Run("a device without a tunnel", func(t *testing.T) {
		b := newBrowser(t)
		var clients []struct{ ID string }
		require.Equal(t, http.StatusOK, p.Get("/clients", &clients))
		for _, c := range clients {
			if c.ID == dev.ID {
				continue
			}
			var out map[string]any
			p.WaitFor("the pair's client to be back after the restart", 30*time.Second, func() bool {
				another := newBrowser(t) // one browser may only try ten times a minute
				_, out = ask(t, p, sign.sign(c.ID, another.fp), another.offer)
				return out["code"] != "offline"
			})
			assert.Equal(t, "not_set_up", out["code"])
		}
		status, out := ask(t, p, sign.sign("nobody", b.fp), b.offer)
		assert.Equal(t, http.StatusBadGateway, status)
		assert.Equal(t, "offline", out["code"])
	})
	t.Run("the server tells an address", func(t *testing.T) {
		c, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", stunPort))
		require.NoError(t, err)
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		_, err = c.Write(append([]byte{0, 1, 0, 0, 0x21, 0x12, 0xA4, 0x42}, make([]byte, 12)...))
		require.NoError(t, err)
		buf := make([]byte, 100)
		n, err := c.Read(buf)
		require.NoError(t, err)
		assert.Equal(t, []byte{1, 1}, buf[:n][:2])
	})
	t.Run("the check", func(t *testing.T) {
		var c struct {
			Result  string
			Program *bool
		}
		require.Equal(t, http.StatusOK, p.Do(http.MethodPost, "/clients/"+dev.ID+"/direct/check", nil, "", &c))
		require.NotNil(t, c.Program, c.Result)
		assert.True(t, *c.Program)
	})
	for _, log := range []string{p.ServerLog(), dev.Log} {
		b, err := os.ReadFile(log)
		require.NoError(t, err)
		assert.NotContains(t, string(b), tok)
		assert.NotContains(t, string(b), "candidate:")
		assert.NotContains(t, string(b), prog().Secret)
	}
}
