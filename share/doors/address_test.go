package doors

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var validAddresses = map[string]string{
	"192.0.2.20:11112":          "192.0.2.20:11112",
	"[0:0:0:0:0:0:0:1]:515":     "[::1]:515",
	"[::1]:515":                 "[::1]:515",
	"Printer.Example:515":       "printer.example:515",
	"[::ffff:192.0.2.1]:1":      "192.0.2.1:1",
	"[2001:DB8::1]:65535":       "[2001:db8::1]:65535",
	"localhost:515":             "localhost:515",
	"[192.0.2.1]:515":           "192.0.2.1:515",
	"printer-1.example.org:515": "printer-1.example.org:515",
}

func TestParseAddress(t *testing.T) {
	for in, want := range validAddresses {
		a, err := ParseAddress(in)
		if assert.NoError(t, err, in) {
			assert.Equal(t, want, a.String(), in)
		}
	}
	for _, in := range []string{
		"", ":515", "515", "192.0.2.1", "192.0.2.1:0", "192.0.2.1:65536", "192.0.2.1:-1", "192.0.2.1:+5",
		"::1:515", "192.0.2.0/24:515", "[fe80::1%eth0]:515", "printer example:515", "printer..example:515",
		"-printer.example:515", "192.0.2:515", "[]:515", "192.0.2.1:http",
	} {
		_, err := ParseAddress(in)
		assert.Error(t, err, in)
	}
}

func TestAddressRoundTrip(t *testing.T) {
	for in := range validAddresses {
		a, err := ParseAddress(in)
		require.NoError(t, err, in)
		b, err := ParseAddress(a.String())
		require.NoError(t, err, a.String())
		assert.Equal(t, a, b, in)
	}
}

func TestAddressIP(t *testing.T) {
	a, err := ParseAddress("[::ffff:192.0.2.1]:1")
	require.NoError(t, err)
	ip, ok := a.IP()
	assert.True(t, ok)
	assert.Equal(t, netip.MustParseAddr("192.0.2.1"), ip)
	a, err = ParseAddress("printer.example:515")
	require.NoError(t, err)
	_, ok = a.IP()
	assert.False(t, ok)
}

func TestParseSources(t *testing.T) {
	p, err := ParseSources([]string{"192.0.2.31", "192.0.2.0/24", "2001:db8::/32", "::ffff:192.0.2.40", "192.0.2.77/28"})
	require.NoError(t, err)
	assert.Equal(t, []netip.Prefix{
		netip.MustParsePrefix("192.0.2.31/32"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("192.0.2.40/32"),
		netip.MustParsePrefix("192.0.2.64/28"),
	}, p)
	assert.Equal(t, []string{"192.0.2.31/32", "192.0.2.0/24"}, SourceStrings(p[:2]))

	for _, in := range [][]string{
		nil, {}, {"0.0.0.0/0"}, {"::/0"}, {"192.0.2.1", "0.0.0.0/0"}, {"host.example"}, {"192.0.2.1/33"}, {""},
		{"fe80::1%eth0"}, {"::ffff:0.0.0.0/96"},
		// wider than /8 (IPv4) or /32 (IPv6), as the public ports' IP list: a server can't open a door to the world
		// in a few wide halves
		{"0.0.0.0/1", "128.0.0.0/1"}, {"10.0.0.0/7"}, {"::/1"}, {"2001:db8::/31"}, {"::ffff:10.0.0.0/103"},
	} {
		_, err := ParseSources(in)
		assert.Error(t, err, "%q", in)
	}
}

func TestParseSourcesWidest(t *testing.T) {
	p, err := ParseSources([]string{"10.0.0.0/8", "2001:db8::/32", "::ffff:10.0.0.0/104"})
	require.NoError(t, err)
	assert.Equal(t, []string{"10.0.0.0/8", "2001:db8::/32", "10.0.0.0/8"}, SourceStrings(p))
}

func TestSourceAllowedMapped(t *testing.T) {
	p, err := ParseSources([]string{"192.0.2.31"})
	require.NoError(t, err)
	assert.True(t, SourceAllowed(p, netip.MustParseAddr("::ffff:192.0.2.31")))
	assert.True(t, SourceAllowed(p, netip.MustParseAddr("192.0.2.31")))
	assert.False(t, SourceAllowed(p, netip.MustParseAddr("192.0.2.32")))
	assert.False(t, SourceAllowed(nil, netip.MustParseAddr("192.0.2.31")))

	p, err = ParseSources([]string{"::1"})
	require.NoError(t, err)
	assert.True(t, SourceAllowed(p, netip.MustParseAddr("::1")))
}
