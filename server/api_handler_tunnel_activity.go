package chserver

import (
	"errors"
	"net/http"
	"time"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/tunnelactivity"
)

// The organization's tunnel activity (GET /tunnel-activity and /tunnel-activity/summary): who connected to its
// tunnels, through which node, with what outcome. The tenant is the request's; the reader never sees another.

// handleListTunnelActivity serves GET /tunnel-activity: a page of connections, newest first, with the count.
func (al *APIListener) handleListTunnelActivity(w http.ResponseWriter, req *http.Request) {
	f, err := tunnelactivity.ParseFilter(req.URL.Query())
	if err != nil {
		al.tunnelActivityError(w, err)
		return
	}
	es, total, err := al.tunnelActivity.List(req.Context(), f)
	if err != nil {
		al.tunnelActivityError(w, err)
		return
	}
	rows := make([]tunnelactivity.Row, 0, len(es))
	for _, e := range es {
		rows = append(rows, tunnelactivity.RowOf(e))
	}
	al.writeJSONResponse(w, http.StatusOK, &api.SuccessPayload{Data: rows, Meta: api.NewMeta(int(total))})
}

// handleTunnelActivitySummary serves GET /tunnel-activity/summary?hours= (1 to 720, default 24).
func (al *APIListener) handleTunnelActivitySummary(w http.ResponseWriter, req *http.Request) {
	hours, err := tunnelactivity.ParseHours(req.URL.Query())
	if err != nil {
		al.tunnelActivityError(w, err)
		return
	}
	s, err := al.tunnelActivity.Summary(req.Context(), time.Now().Add(-time.Duration(hours)*time.Hour).UTC())
	if err != nil {
		al.tunnelActivityError(w, err)
		return
	}
	if s.ByNode == nil {
		s.ByNode = []tunnelactivity.NodeCount{}
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(s))
}

// handleTunnelActivityValues serves GET /tunnel-activity/values: what the connections can be filtered by.
func (al *APIListener) handleTunnelActivityValues(w http.ResponseWriter, req *http.Request) {
	v, err := al.tunnelActivity.Values(req.Context())
	if err != nil {
		al.tunnelActivityError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(v))
}

func (al *APIListener) tunnelActivityError(w http.ResponseWriter, err error) {
	if errors.Is(err, tunnelactivity.ErrInvalid) {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, err.Error())
		return
	}
	al.jsonError(w, err)
}
