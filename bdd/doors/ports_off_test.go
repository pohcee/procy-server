package doors_test

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/bdd/helpers"
)

// Doors use no port on the server and aren't connections the server makes: they work in an organization with public
// ports off, between an entry and an exit that both refuse connections made by the server ([connections]
// accept_from_server = false, step 2). share/doors/PROTOCOL.md, plan step 3 "Compatibility tests".
func TestPublicPortsOff(t *testing.T) {
	s := startSiteWith(t, siteOptions{
		serverConf: "\n[public_ports]\n  new_organizations = \"off\"\n",
		clientConf: "\n[connections]\n  accept_from_server = false\n",
	})
	var ports struct {
		Mode string `json:"mode"`
	}
	require.Equal(t, http.StatusOK, s.Get("/organization/public-ports", &ports))
	require.Equal(t, "off", ports.Mode)

	d := s.createDoor()
	s.waitStatus(d.ID, "listening", 30*time.Second)
	echoBothWays(t, s.listen, payload(256<<10))
	s.WaitFor("today's counts", 10*time.Second, func() bool {
		got := s.door(d.ID)
		return got.Today.Connections >= 1 && got.Today.Bytes > 512<<10
	})

	t.Run("public ports are off", func(t *testing.T) {
		code := s.Do(http.MethodPut, "/clients/"+s.exit.ID+"/tunnels?remote="+
			url.QueryEscape("127.0.0.1:"+strconv.Itoa(helpers.EchoServer(t))), nil, "", nil)
		assert.Equal(t, http.StatusForbidden, code, "an API tunnel to the exit")
	})
	t.Run("both refuse the server, and the server opened no port for the door", func(t *testing.T) {
		for _, id := range []string{s.entry.ID, s.exit.ID} {
			var c struct {
				Tunnels     []any          `json:"tunnels"`
				Connections map[string]any `json:"connections"`
			}
			require.Equal(t, http.StatusOK, s.Get("/clients/"+id+"?fields[clients]=tunnels,connections", &c))
			assert.Empty(t, c.Tunnels, id)
			assert.Equal(t, false, c.Connections["accept_from_server"], id)
		}
	})
	t.Run("neither client refused a door channel", func(t *testing.T) {
		for _, c := range []*helpers.Client{s.entry, s.exit} {
			assert.Zero(t, c.Logged("accept_from_server = false"), c.ID)
			assert.Zero(t, c.Logged("Rejecting"), c.ID)
		}
	})
}
