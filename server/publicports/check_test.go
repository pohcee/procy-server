package publicports

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/models"
)

func remoteWith(acl string, mod func(r *models.Remote)) models.Remote {
	r := models.Remote{LocalPort: "20000", RemoteHost: "127.0.0.1", RemotePort: "22", Protocol: models.ProtocolTCP}
	if acl != "" {
		r.ACL = &acl
	}
	if mod != nil {
		mod(&r)
	}
	return r
}

// every kind of tunnel the check sees: TCP, UDP, both, with the HTTP proxy and with a subdomain
var kinds = map[string]func(r *models.Remote){
	"tcp":       nil,
	"udp":       func(r *models.Remote) { r.Protocol = models.ProtocolUDP },
	"tcp+udp":   func(r *models.Remote) { r.Protocol = models.ProtocolTCPUDP },
	"proxy":     func(r *models.Remote) { r.HTTPProxy = true },
	"subdomain": func(r *models.Remote) { r.HTTPProxy = true; r.TunnelURL = "https://abc.tunnels.example.com" },
}

func TestCheckOff(t *testing.T) {
	for name, mod := range kinds {
		for _, acl := range []string{"", "192.0.2.10", "10.0.0.0/8"} {
			r := Check(Off, remoteWith(acl, mod))
			require.NotNil(t, r, "%s %q", name, acl)
			assert.Equal(t, ErrCodeOff, r.Code)
			assert.Equal(t, http.StatusForbidden, r.HTTPStatus)
			assert.Equal(t, MsgOff, r.Message)
		}
	}
	empty := ""
	r := models.Remote{ACL: &empty}
	assert.Equal(t, ErrCodeOff, Check(Off, r).Code)
}

func TestCheckListRequired(t *testing.T) {
	for name, mod := range kinds {
		r := Check(List, remoteWith("", mod))
		require.NotNil(t, r, name)
		assert.Equal(t, ErrCodeListRequired, r.Code)
		assert.Equal(t, http.StatusBadRequest, r.HTTPStatus)
		assert.Equal(t, MsgListRequired, r.Message)
	}
	empty := ""
	assert.Equal(t, ErrCodeListRequired, Check(List, models.Remote{ACL: &empty}).Code, "an empty list")
	assert.Equal(t, ErrCodeListRequired, Check(List, remoteWith("not-an-ip", nil)).Code, "no usable list")
}

func TestCheckListWidth(t *testing.T) {
	for _, acl := range []string{"10.0.0.0/8", "192.0.2.0/24", "192.0.2.10", "2001:db8::/32", "2001:db8::1",
		"192.0.2.0/24,10.0.0.0/8", "::ffff:10.0.0.0/104"} {
		for name, mod := range kinds {
			assert.Nil(t, Check(List, remoteWith(acl, mod)), "%s %s", name, acl)
		}
	}
	for acl, entry := range map[string]string{
		"10.0.0.0/7":             "10.0.0.0/7",
		"2001:db8::/31":          "2001:db8::/31",
		"192.0.2.10,128.0.0.0/1": "128.0.0.0/1",
		"::ffff:0.0.0.1/96":      "::ffff:0.0.0.1/96", // every IPv4 address, written as IPv6
		"192.0.2.0/24,2000::/3":  "2000::/3",
		"::ffff:10.0.0.0/103":    "::ffff:10.0.0.0/103",
	} {
		r := Check(List, remoteWith(acl, nil))
		require.NotNil(t, r, acl)
		assert.Equal(t, ErrCodeListTooWide, r.Code, acl)
		assert.Equal(t, http.StatusBadRequest, r.HTTPStatus)
		assert.Equal(t, entry+" is wider than this organization allows (at most /8 for IPv4, /32 for IPv6).", r.Message)
	}
}

func TestCheckOpen(t *testing.T) {
	for name, mod := range kinds {
		for _, acl := range []string{"", "10.0.0.0/7", "2000::/3", "192.0.2.1"} {
			assert.Nil(t, Check(Open, remoteWith(acl, mod)), "%s %q", name, acl)
		}
	}
}

func TestCheckUnknownModeRefuses(t *testing.T) {
	r := Check(Mode("closed"), remoteWith("192.0.2.1", nil))
	require.NotNil(t, r)
	assert.Equal(t, ErrCodeOff, r.Code, "an unknown mode ranks as off")
}

func TestWhy(t *testing.T) {
	s := func(v string) *string { return &v }
	empty := ""
	assert.Equal(t, WhyAllowed, Why(Open, nil))
	assert.Equal(t, WhyAllowed, Why(Open, s("2000::/3")))
	assert.Equal(t, WhyOff, Why(Off, nil))
	assert.Equal(t, WhyOff, Why(Off, s("192.0.2.1")))
	assert.Equal(t, WhyNoList, Why(List, nil))
	assert.Equal(t, WhyNoList, Why(List, &empty))
	assert.Equal(t, WhyTooWide, Why(List, s("10.0.0.0/7")))
	assert.Equal(t, WhyAllowed, Why(List, s("10.0.0.0/8")))
}
