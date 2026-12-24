package chserver

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	chshare "github.com/pohcee/procy-server/share"
)

// Approvals of recorded desktops (release 3): which kinds can be chosen now, and the refusal of VNC.

// errCodeDesktopRecordingUnavailable (409): recorded desktops can't be chosen now (as for the recording setting).
const errCodeDesktopRecordingUnavailable = "desktop_recording_unavailable"

// msgKindsUpdating is why no kind but the device can be chosen while a node of an earlier release runs.
const msgKindsUpdating = "Some servers of this installation still run an earlier release, which doesn't know approvals of recorded sessions. Try again when all are updated."

// recordedDesktopsUnavailable says why recorded desktops can't be chosen now in the organization of ctx (the reasons
// that stop turning their recording on, desktopUnavailable), "" if they can (accessrequests.Options.Desktops).
func (al *APIListener) recordedDesktopsUnavailable(ctx context.Context) string {
	if al.recordings == nil {
		return "This server doesn't record sessions."
	}
	_, why := al.desktopUnavailable(ctx)
	return why
}

// accessKind is a kind of approval, and whether it can be chosen now (GET /access-requests/kinds).
type accessKind struct {
	Kind      string `json:"kind"`
	Available bool   `json:"available"`
	// Message says why it isn't, for people.
	Message string `json:"message,omitempty"`
}

// handleGetAccessKinds handles GET /access-requests/kinds (every member): the kinds a request, an approval or a client
// group's policy may be of now. A kind that isn't available is refused when chosen (409).
func (al *APIListener) handleGetAccessKinds(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	updating := ""
	if nc := al.accessRequestsVersionCheck; nc != nil {
		up, err := nc.NodesUpdating(ctx, chshare.BuildVersion)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		if up {
			updating = msgKindsUpdating
		}
	}
	desktops := updating
	if desktops == "" {
		desktops = al.accessRequests.DesktopsUnavailable(ctx)
	}
	out := []accessKind{{Kind: accessrequests.KindDevice, Available: true}}
	for _, k := range []struct{ kind, why string }{
		{accessrequests.KindRecordedTerminal, updating},
		{accessrequests.KindRecordedDesktop, desktops},
		{accessrequests.KindRecordedSession, desktops},
	} {
		out = append(out, accessKind{Kind: k.kind, Available: k.why == "", Message: k.why})
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(out))
}

// vncRefusal is the refusal of a VNC tunnel (PUT /clients/{id}/tunnels?scheme=vnc) to someone whose approval is of
// recorded sessions: it says that VNC isn't recorded. Any other error is as it is.
func vncRefusal(req *http.Request, err error) error {
	var ae errors2.APIError
	if !accessrequests.IsRefusal(err) || !errors.As(err, &ae) || req.Method != http.MethodPut ||
		!strings.HasSuffix(req.URL.Path, "/tunnels") || !strings.HasPrefix(ae.Message, "Your approval") {
		return err
	}
	switch strings.ToLower(req.URL.Query().Get("scheme")) {
	case "vnc", "realvnc":
		return accessrequests.Refusal("VNC sessions aren't recorded, so your approval of recorded sessions doesn't allow them. Open the remote desktop on the website instead, if the device has one.")
	}
	return err
}
