// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"
)

// The types of share/session v0.1.0, as released. Peers built on them must keep working with this version, and this
// version must send them exactly what v0.1.0 sent when resuming isn't used.

type helloV010 struct {
	Target string `json:"target"`
}

type answerV010 struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

type channelRequestV010 struct {
	V            int    `json:"v"`
	ALPN         string `json:"alpn"`
	Person       string `json:"person"`
	PersonKey    string `json:"person_key"`
	Target       string `json:"target"`
	ConnectionID string `json:"connection_id"`
}

type resultV010 struct {
	OK   bool   `json:"ok"`
	Code string `json:"code,omitempty"`
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestWireUnchangedWithoutResume: every type encodes byte for byte as v0.1.0 when its new fields are unused, and the
// old types decode the new JSON.
func TestWireUnchangedWithoutResume(t *testing.T) {
	cr := ChannelRequest{V: 1, ALPN: ALPNPerson, Person: "p", PersonKey: "SHA256:k", Target: "h:1", ConnectionID: "c"}
	crOld := channelRequestV010{V: 1, ALPN: ALPNPerson, Person: "p", PersonKey: "SHA256:k", Target: "h:1", ConnectionID: "c"}
	for _, c := range []struct{ now, old any }{
		{Hello{Target: "h:1"}, helloV010{Target: "h:1"}},
		{Answer{OK: true}, answerV010{OK: true}},
		{Answer{Code: CodeNotAllowed, Message: "m"}, answerV010{Code: CodeNotAllowed, Message: "m"}},
		{cr, crOld},
		{Result{OK: true}, resultV010{OK: true}},
		{Result{Code: CodeWrongKey}, resultV010{Code: CodeWrongKey}},
	} {
		if a, b := mustJSON(t, c.now), mustJSON(t, c.old); a != b {
			t.Errorf("%T: %s, v0.1.0 %s", c.now, a, b)
		}
	}
	// new JSON into the old types
	cr.Resume, cr.ResumeOf = true, "c0"
	var oldCR channelRequestV010
	if err := json.Unmarshal([]byte(mustJSON(t, cr)), &oldCR); err != nil || oldCR != crOld {
		t.Errorf("ChannelRequest: %+v %v", oldCR, err)
	}
	var oldR resultV010
	if err := json.Unmarshal([]byte(mustJSON(t, Result{OK: true, Resume: true})), &oldR); err != nil || oldR != (resultV010{OK: true}) {
		t.Errorf("Result: %+v %v", oldR, err)
	}
	var oldH helloV010
	if err := json.Unmarshal([]byte(mustJSON(t, Hello{Target: "h:1", Resume: &ResumeHello{Offer: true, Window: 5}})), &oldH); err != nil || oldH.Target != "h:1" {
		t.Errorf("Hello: %+v %v", oldH, err)
	}
	var oldA answerV010
	if err := json.Unmarshal([]byte(mustJSON(t, Answer{OK: true, Resume: &ResumeAnswer{ID: "x", Hold: 90, Window: 7}})), &oldA); err != nil || oldA != (answerV010{OK: true}) {
		t.Errorf("Answer: %+v %v", oldA, err)
	}
	// the new messages
	for _, c := range []struct {
		v    any
		want string
	}{
		{Hello{Target: "h:1", Resume: &ResumeHello{Offer: true, Window: 262144}}, `{"target":"h:1","resume":{"offer":true,"window":262144}}`},
		{Hello{Target: "h:1", Resume: &ResumeHello{ID: "i", Epoch: 2, Received: 5}}, `{"target":"h:1","resume":{"id":"i","epoch":2,"received":5}}`},
		{Answer{OK: true, Resume: &ResumeAnswer{ID: "i", Hold: 90, Window: 262144}}, `{"ok":true,"resume":{"id":"i","hold":90,"window":262144}}`},
		{Answer{OK: true, Resume: &ResumeAnswer{Received: 7}}, `{"ok":true,"resume":{"received":7}}`},
		{Answer{OK: true, Resume: &ResumeAnswer{}}, `{"ok":true,"resume":{}}`},
		{Drops{Drops: []Drop{{ConnectionID: "c", Code: "access_lost"}}}, `{"drops":[{"connection_id":"c","code":"access_lost"}]}`},
		{Held{Held: []HeldStream{{ConnectionID: "c", Person: "p", PersonKey: "SHA256:k", Target: "h:1", Since: time.Date(2026, 12, 24, 1, 2, 3, 0, time.UTC)}}},
			`{"held":[{"connection_id":"c","person":"p","person_key":"SHA256:k","target":"h:1","since":"2026-12-24T01:02:03Z"}]}`},
	} {
		if got := mustJSON(t, c.v); got != c.want {
			t.Errorf("%T: %s, want %s", c.v, got, c.want)
		}
	}
}

// rawMessage reads one message's JSON as it came.
func rawMessage(t *testing.T, r io.Reader) []byte {
	t.Helper()
	var n [2]byte
	if _, err := io.ReadFull(r, n[:]); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, binary.BigEndian.Uint16(n[:]))
	if _, err := io.ReadFull(r, b); err != nil {
		t.Fatal(err)
	}
	return b
}

// oldPerson is the person's side of v0.1.0: TLS, the hello, the answer, then the bytes themselves.
func oldPerson(t *testing.T, raw io.ReadWriteCloser, key Key, deviceFP, target string) (net.Conn, []byte) {
	t.Helper()
	tc, err := clientHandshake(context.Background(), raw, DialOptions{Key: key, ALPN: ALPNPerson}, deviceFP)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeMessage(tc, helloV010{Target: target}); err != nil {
		t.Fatal(err)
	}
	return tc, rawMessage(t, tc)
}

// TestOldPersonNewDevice: a v0.1.0 person and a device with a Holder: the answer is v0.1.0's, the connection is
// plain bytes, and the Holder holds nothing.
func TestOldPersonNewDevice(t *testing.T) {
	tgt, res := startTarget(t, 5, true)
	w := newWorld(t, tgt, HolderOptions{}, 0)
	raw, err := w.relay.dial()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Write([]byte("new c-old\n")); err != nil {
		t.Fatal(err)
	}
	c, answer := oldPerson(t, raw, w.person.key, w.dev.key.Fingerprint(), tgt)
	if string(answer) != `{"ok":true}` {
		t.Fatalf("answer %s", answer)
	}
	if k, _ := w.dev.holder.Used(); k != 0 {
		t.Fatal("held")
	}
	if _, err := c.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	_ = c.(interface{ CloseWrite() error }).CloseWrite()
	b, err := io.ReadAll(c)
	if err != nil || len(b) != 5 || !bytes.Equal(b, mustRead(newSeeded(2, 5))) {
		t.Fatalf("%q %v", b, err)
	}
	if g := <-res; g.n != 5 || g.err != nil {
		t.Fatal(g)
	}
}

func mustRead(r io.Reader) []byte {
	b, _ := io.ReadAll(r)
	return b
}

// oldDevice is the device's side of v0.1.0 over one connection: TLS, the hello decoded into the old type, the answer
// {"ok":true}, then the bytes. It returns the hello as it came.
func oldDevice(t *testing.T, raw io.ReadWriteCloser, key Key) (net.Conn, []byte) {
	t.Helper()
	tc, err := serverHandshake(context.Background(), raw, AcceptOptions{Key: key, ALPN: ALPNPerson})
	if err != nil {
		t.Fatal(err)
	}
	h := rawMessage(t, tc)
	var old helloV010
	if err := json.Unmarshal(h, &old); err != nil {
		t.Fatal(err)
	}
	if err := writeMessage(tc, answerV010{OK: true}); err != nil {
		t.Fatal(err)
	}
	return tc, h
}

// TestNewPersonOldDevice: a person that offers resuming to a v0.1.0 device gets a plain connection; without the
// offer its hello is v0.1.0's byte for byte.
func TestNewPersonOldDevice(t *testing.T) {
	for _, resume := range []bool{true, false} {
		a, b := tcpPair(t)
		pk, dk := rigKey(t), rigKey(t)
		type dev struct {
			c     net.Conn
			hello []byte
		}
		devc := make(chan dev, 1)
		go func() { c, h := oldDevice(t, hide{b}, dk); devc <- dev{c, h} }()
		budget := NewBudget(DefaultDialMemory)
		c, err := Dial(context.Background(), hide{a}, DialOptions{Key: pk, PeerKey: dk.Fingerprint(), ALPN: ALPNPerson,
			Hello: Hello{Target: "h:1"}, Resume: resume, Budget: budget})
		if err != nil {
			t.Fatal(err)
		}
		d := <-devc
		if _, ok := c.(*Stream); ok {
			t.Fatal("a stream with an old device")
		}
		want := `{"target":"h:1"}`
		if resume {
			want = `{"target":"h:1","resume":{"offer":true,"window":262144}}`
		}
		if string(d.hello) != want {
			t.Errorf("hello %s, want %s", d.hello, want)
		}
		if budget.Used() != 0 {
			t.Errorf("budget %d kept for a plain connection", budget.Used())
		}
		if _, err := c.Write([]byte("abc")); err != nil {
			t.Fatal(err)
		}
		got := make([]byte, 3)
		if _, err := io.ReadFull(d.c, got); err != nil || string(got) != "abc" {
			t.Fatalf("%q %v: not the bytes themselves", got, err)
		}
		_ = c.Close()
		_ = d.c.Close()
	}
}

// TestDeviceWithoutHolder: a device without a Holder answers an offer as v0.1.0 did.
func TestDeviceWithoutHolder(t *testing.T) {
	a, b := tcpPair(t)
	pk, dk := rigKey(t), rigKey(t)
	echo := echoServer(t)
	go func() {
		inner, up, err := Accept(context.Background(), hide{b}, AcceptOptions{Key: dk, ALPN: ALPNPerson,
			Check: func(string, Hello) *Refused { return nil },
			Dial:  func(_ context.Context, tg string) (net.Conn, error) { return net.Dial("tcp", tg) }})
		if err == nil {
			Relay(inner, up.(*net.TCPConn))
		}
	}()
	tc, err := clientHandshake(context.Background(), a, DialOptions{Key: pk, ALPN: ALPNPerson}, dk.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	if err := writeMessage(tc, Hello{Target: echo, Resume: &ResumeHello{Offer: true, Window: InitialWindow}}); err != nil {
		t.Fatal(err)
	}
	if got := rawMessage(t, tc); string(got) != `{"ok":true}` {
		t.Fatalf("answer %s", got)
	}
	_ = tc.Close()
}
