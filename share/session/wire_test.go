// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"encoding/json"
	"testing"
)

// The JSON of the channel data and of the result is the contract between server and device.
func TestWireJSON(t *testing.T) {
	b, err := json.Marshal(ChannelRequest{V: Version, ALPN: ALPNPerson, Person: "p", PersonKey: "SHA256:k",
		Target: "127.0.0.1:22", ConnectionID: "c"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"v":1,"alpn":"procy-person/1","person":"p","person_key":"SHA256:k","target":"127.0.0.1:22","connection_id":"c"}`
	if string(b) != want {
		t.Errorf("ChannelRequest: %s, want %s", b, want)
	}
	for _, c := range []struct {
		v    any
		want string
	}{
		{Result{OK: true}, `{"ok":true}`},
		{Result{Code: CodeWrongKey}, `{"ok":false,"code":"wrong_key"}`},
		{Hello{Target: "127.0.0.1:22"}, `{"target":"127.0.0.1:22"}`},
		{Answer{OK: true}, `{"ok":true}`},
		{Answer{Code: CodeBadHello, Message: "m"}, `{"ok":false,"code":"bad_hello","message":"m"}`},
	} {
		b, err := json.Marshal(c.v)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != c.want {
			t.Errorf("%T: %s, want %s", c.v, b, c.want)
		}
	}
}

func TestRefusedError(t *testing.T) {
	var err error = &Refused{Code: CodeNotAllowed, Message: "not allowed by tunnel_allowed"}
	if err.Error() != "not_allowed: not allowed by tunnel_allowed" {
		t.Error(err)
	}
	if (&Refused{Code: CodeUnreachable}).Error() != "unreachable" {
		t.Error("code alone")
	}
}
