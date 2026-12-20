package operator

import (
	"fmt"
	"net/http"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/portuse"
)

// The public ports each organization uses (portuse), for deciding about public ports. Operators only.

// mountPortUse registers GET /operator/port-use.
func (h *Handler) mountPortUse(r *mux.Router) {
	r.HandleFunc("/port-use", h.portUse).Methods(http.MethodGet)
}

func parsePortUseQuery(r *http.Request) (portuse.Query, error) {
	v := r.URL.Query()
	q := portuse.Query{Org: v.Get("org")}
	if s := v.Get("since"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return q, fmt.Errorf("%w: since must be an RFC 3339 time", ErrInvalid)
		}
		q.Since = t.UTC()
	}
	var err error
	if q.Limit, err = intQuery(r, "limit", portuse.DefaultLimit, 1, portuse.MaxLimit); err != nil {
		return q, err
	}
	if q.Offset, err = intQuery(r, "offset", 0, 0, 1<<31-1); err != nil {
		return q, err
	}
	return q, nil
}

func (h *Handler) portUse(w http.ResponseWriter, r *http.Request) {
	q, err := parsePortUseQuery(r)
	if err != nil {
		h.fail(w, err)
		return
	}
	rows, total, err := h.portUseReader.List(r.Context(), q)
	if err != nil {
		h.fail(w, err)
		return
	}
	if rows == nil {
		rows = []portuse.Row{}
	}
	h.respond.JSON(w, http.StatusOK, &api.SuccessPayload{Data: rows, Meta: api.NewMeta(int(total))})
}
