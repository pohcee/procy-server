package accessrequests

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestServiceHost(t *testing.T) {
	for _, h := range []string{"127.0.0.1", "::1", "[::1]", "db-1.lan", "localhost", "my_host", "10.0.0.7", "fe80::1"} {
		a := Ask{ClientID: "c", Reason: "x", Minutes: 30, Service: &Service{Host: h, Port: 22}}
		assert.NoError(t, a.Validate(60), h)
	}
	for _, h := range []string{"a b", "host\r\nX: y", "a/b", "-a", "a..b", "x\x00", "ä.example", string(make([]byte, 300))} {
		a := Ask{ClientID: "c", Reason: "x", Minutes: 30, Service: &Service{Host: h, Port: 22}}
		assert.Error(t, a.Validate(60), "%q", h)
	}
}
