package clients

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/query"
)

// GET /clients and /clients/{id} show what a client refuses; reported is false, with both true, for one that said
// nothing (before this release).
func TestClientPayloadConnections(t *testing.T) {
	for name, tc := range map[string]struct {
		refuses []string
		want    string
	}{
		"old client":   {nil, `{"accept_from_server":true,"accept_people":true,"reported":false}`},
		"accepts both": {[]string{}, `{"accept_from_server":true,"accept_people":true,"reported":false}`},
		"server":       {[]string{chshare.RefuseServer}, `{"accept_from_server":false,"accept_people":true,"reported":true}`},
		"people":       {[]string{chshare.RefusePeople}, `{"accept_from_server":true,"accept_people":false,"reported":true}`},
		"both":         {[]string{chshare.RefusePeople, chshare.RefuseServer}, `{"accept_from_server":false,"accept_people":false,"reported":true}`},
		"unknown kept": {[]string{"later"}, `{"accept_from_server":true,"accept_people":true,"reported":true}`},
	} {
		t.Run(name, func(t *testing.T) {
			c := &clientdata.Client{ID: "c1", Refuses: tc.refuses}
			for _, fields := range [][]query.FieldsOption{nil, {{Resource: "clients", Fields: []string{"connections"}}}} {
				b, err := json.Marshal(ConvertToClientPayload(clientdata.NewCalculatedClient(c, nil, clientdata.Connected), fields))
				require.NoError(t, err)
				var got map[string]json.RawMessage
				require.NoError(t, json.Unmarshal(b, &got))
				assert.JSONEq(t, tc.want, string(got["connections"]))
			}
		})
	}
}
