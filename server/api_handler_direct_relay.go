package chserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"

	"github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/share/direct/introduce"
)

// Connections of web pages through this server, for networks that allow no direct one (share/direct/PROTOCOL.md, "Through
// Procy"). The browser and the device encrypt between them: this server sees how much passes, and not what.

const (
	directRelayRoute = directRoutePrefix + "{organization}/relay"
	directRelayOnly  = "relay_only"
	directNotSetUp   = "not_set_up"
	relayFirst       = 10 * time.Second // until the browser said who it is
	relayWrite       = time.Minute
)

// relayRefusal is what the browser is told in place of the device's answer.
type relayRefusal struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	RetryAfter int    `json:"retry_after,omitempty"`
}

// handleDirectRelay handles GET /direct/{organization}/relay, a websocket (public; the token in its first message says who
// may).
func (al *APIListener) handleDirectRelay(w http.ResponseWriter, req *http.Request) {
	ctx, st, ok := al.directSetting(w, req, "")
	if !ok {
		return
	}
	al.serveRelay(ctx, w, req, func(in *introduce.RelayRequest, fp string) (string, *relayRefusal) {
		in.Test = false
		return al.relayDevice(ctx, st, mux.Vars(req)["organization"], in.Token, fp)
	})
}

// handleDirectTestWS handles GET /ws/clients/{client_id}/direct/test (administrators): a browser that finds out how fast the
// device is through this server. It reaches nothing on the device.
func (al *APIListener) handleDirectTestWS(w http.ResponseWriter, req *http.Request) {
	id := mux.Vars(req)[routes.ParamClientID]
	if !al.directTestAllowed(w, req, id) {
		return
	}
	al.serveRelay(req.Context(), w, req, func(in *introduce.RelayRequest, _ string) (string, *relayRefusal) {
		in.Test, in.Token = true, ""
		al.directTried(req.Context(), id)
		return id, nil
	})
}

// relayDevice says to which device a browser may be taken through the server.
func (al *APIListener) relayDevice(ctx context.Context, st directconn.Setting, org, token, fp string) (string, *relayRefusal) {
	d, now := al.direct, al.direct.now()
	claims, set, why := al.directClaims(ctx, st, token, fp)
	if why != nil {
		return "", why
	}
	if !d.browsers.allow(org+"\x00"+fp, now) || !d.device.allow(org+"\x00"+claims.Device, now) {
		return "", &relayRefusal{directRateLimited, "too many attempts", int(time.Minute / time.Second)}
	}
	if !claims.Relayable() {
		return "", &relayRefusal{Code: directRefused, Message: "the token allows direct connections only"}
	}
	if set.Target() == "" {
		return "", &relayRefusal{Code: directNotSetUp, Message: "the device has no direct tunnel"}
	}
	if _, relayed := set.Web.Goes(); !relayed {
		return "", &relayRefusal{Code: directRefused, Message: "the device's tunnel allows direct connections only"}
	}
	return claims.Device, nil
}

// directClaims checks a browser's token against the keys of whoever owns the tunnel of the device that it names.
func (al *APIListener) directClaims(ctx context.Context, st directconn.Setting, token, fp string) (*introduce.Claims, directconn.Device, *relayRefusal) {
	unknown := &relayRefusal{Code: directRefused, Message: "the token isn't signed with a known key"}
	now := al.direct.now()
	keys, err := st.Verifier()
	if err != nil {
		// as for a wrong key: nothing is said about which organizations there are
		return nil, directconn.Device{}, unknown
	}
	claims, err := keys.Verify(token, fp, now)
	if err != nil {
		return nil, directconn.Device{}, &relayRefusal{Code: directRefused, Message: err.Error()}
	}
	set, err := al.direct.store.Device(ctx, claims.Device)
	if err != nil {
		al.Errorf("direct connections: reading a device's setting: %v", err)
		return nil, set, &relayRefusal{Code: directUnavailable, Message: "try again later"}
	}
	if set.Web == nil {
		return claims, set, nil
	}
	if keys, err = st.VerifierOf(set); err != nil {
		return nil, set, unknown
	}
	if _, err = keys.Verify(token, fp, now); err != nil {
		return nil, set, unknown
	}
	return claims, set, nil
}

// serveRelay takes the websocket, asks who says which device it is for, and carries the frames both ways until one side ends.
func (al *APIListener) serveRelay(ctx context.Context, w http.ResponseWriter, req *http.Request,
	who func(in *introduce.RelayRequest, fp string) (string, *relayRefusal)) {
	ws, err := apiUpgrader.Upgrade(w, req, nil)
	if err != nil {
		return // it is answered
	}
	defer ws.Close()
	ws.SetReadLimit(introduce.MaxFrame)
	refuse := func(why *relayRefusal) {
		_ = ws.SetWriteDeadline(time.Now().Add(relayFirst))
		if ws.WriteJSON(why) == nil {
			_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(relayFirst))
		}
	}
	var in introduce.RelayRequest
	_ = ws.SetReadDeadline(time.Now().Add(relayFirst))
	if err := ws.ReadJSON(&in); err != nil {
		return
	}
	_ = ws.SetReadDeadline(time.Time{})
	key, err := base64.RawURLEncoding.DecodeString(in.Key)
	if err != nil || len(key) != 65 {
		refuse(&relayRefusal{Code: directBadRequest, Message: "the key can't be read"})
		return
	}
	device, why := who(&in, introduce.KeyFingerprint(key))
	if why != nil {
		refuse(why)
		return
	}
	stream, why := al.openRelay(ctx, device)
	if why != nil {
		refuse(why)
		return
	}
	defer stream.Close()
	first, err := json.Marshal(in)
	if err != nil || introduce.WriteFrame(stream, first) != nil {
		refuse(&relayRefusal{Code: directUnavailable, Message: "the device can't be reached"})
		return
	}
	go func() {
		defer stream.Close()
		defer ws.Close()
		for {
			_, b, err := ws.ReadMessage()
			if err != nil || introduce.WriteFrame(stream, b) != nil {
				return
			}
		}
	}()
	kind := websocket.TextMessage // the device's answer; then only what is encrypted
	for {
		b, err := introduce.ReadFrame(stream)
		if err != nil {
			if kind == websocket.TextMessage {
				refuse(&relayRefusal{Code: directUnavailable, Message: "the device broke off"})
			}
			return
		}
		_ = ws.SetWriteDeadline(time.Now().Add(relayWrite))
		if ws.WriteMessage(kind, b) != nil {
			return
		}
		kind = websocket.BinaryMessage
	}
}

// openRelay opens the stream to the device. Tunnel Activity has it without the browser's address.
func (al *APIListener) openRelay(ctx context.Context, device string) (io.ReadWriteCloser, *relayRefusal) {
	c, err := directClients{al.clientService}.Client(ctx, device)
	switch {
	case err != nil:
		al.Errorf("direct connections: %v", err)
		return nil, &relayRefusal{Code: directUnavailable, Message: "try again later"}
	case c == nil || !c.Connected:
		return nil, &relayRefusal{Code: directOffline, Message: "the device isn't connected"}
	case c.Version < introduce.RelayVersion:
		return nil, &relayRefusal{Code: directUpdate, Message: "the device's Procy client is from before connections through the server"}
	}
	s, err := al.dispatcher.OpenStream(ctx, device, dispatch.StreamRequest{Host: introduce.RelayHost, Port: introduce.RelayPort, Scheme: "direct"})
	switch {
	case err == nil:
		return s, nil
	case errors.Is(err, dispatch.ErrClientNotConnected):
		return nil, &relayRefusal{Code: directOffline, Message: "the device isn't connected"}
	case errors.Is(err, dispatch.ErrTargetNotAllowed):
		return nil, &relayRefusal{Code: "refused_by_device", Message: "the device's own configuration refuses it"}
	}
	al.Infof("direct connections: device %q through the server: %v", device, err)
	return nil, &relayRefusal{Code: directUnavailable, Message: "the device can't be reached"}
}
