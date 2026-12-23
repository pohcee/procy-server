package chserver

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/models"
)

// attributesMu serializes changes of devices' tags and labels made through the API (rare), for the access requests
// check in handleUpdateClientAttributes.
var attributesMu sync.Mutex

type clientCtxKeyType int

const clientCtxKey clientCtxKeyType = iota

func (al *APIListener) getClientFromContext(ctx context.Context) (*clientdata.Client, error) {
	maybeClient := ctx.Value(clientCtxKey)
	if maybeClient == nil {
		return nil, fmt.Errorf("client not present in the request")
	}
	client, ok := maybeClient.(*clientdata.Client)
	if !ok {
		return nil, fmt.Errorf("client is not of the client type")
	}
	return client, nil
}

func (al *APIListener) handleGetClientAttributes(w http.ResponseWriter, req *http.Request) {

	ctx := req.Context()

	client, err := al.getClientFromContext(ctx)
	if err != nil {
		al.jsonErrorResponseWithTitle(w, http.StatusInternalServerError, "client not present in the request")
		return
	}

	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(client.GetAttributes()))
}

func (al *APIListener) handleUpdateClientAttributes(w http.ResponseWriter, req *http.Request) {

	ctx := req.Context()

	client, err := al.getClientFromContext(ctx)
	if err != nil {
		al.jsonErrorResponseWithTitle(w, http.StatusInternalServerError, "client not present in the request")
		return
	}

	attributesRaw, err := io.ReadAll(req.Body)
	if err != nil {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, fmt.Sprintf("failed reading request: %v", err))
		return
	}

	attributes := models.Attributes{}
	err = json.Unmarshal(attributesRaw, &attributes)
	if err != nil {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, fmt.Sprintf("failed parsing attributes: %v", err))
		return
	}

	// held from the check until the change is saved, so two changes can't together take a device out of a group
	// that needs approval when each alone wouldn't
	attributesMu.Lock()
	defer attributesMu.Unlock()
	var (
		before *clientdata.Client // what client groups matched on before the change
		groups []*cgroups.ClientGroup
	)
	if al.accessRequests != nil {
		user, err := al.getUserModelForAuth(ctx)
		if err != nil {
			al.jsonError(w, err)
			return
		}
		if groups, err = al.clientGroupProvider.GetAll(ctx); err != nil {
			al.jsonError(w, err)
			return
		}
		if user.IsAdmin() {
			before = client.WithAttributes(client.GetAttributes())
		}
		if err := al.accessRequests.CheckAttributes(ctx, user, client, groups, attributes); err != nil {
			al.jsonError(w, err)
			return
		}
	}

	err = al.dispatcher.UpdateAttributes(ctx, client.GetID(), attributes)
	if err != nil {
		if _, ok := err.(*comm.ClientError); ok {
			al.jsonErrorResponseWithTitle(w, http.StatusConflict, err.Error())
		} else {
			al.jsonErrorResponseWithError(w, http.StatusInternalServerError, "Failed to execute remote command.", err)
		}
		return
	}

	client.SetAttributes(attributes)
	if al.accessRequests != nil {
		// an administrator's change takes the device out of the groups it no longer matches; anyone's puts it in
		// those it now matches (accessrequests/members.go)
		var err error
		if before != nil {
			var released []string
			released, err = al.accessRequests.AttributesChanged(ctx, before, client, groups)
			if len(released) > 0 {
				al.auditLog.Entry(ApplicationClientAccessRequest, ActionAccessRelease).WithHTTPRequest(req).WithClient(client).
					WithID("member:/" + client.GetID()).WithRequest(map[string]any{"reason": "attributes_changed",
					"client_id": client.GetID(), "group_ids": released}).Save()
			}
		} else {
			err = al.accessRequests.NoteMatching(ctx, []*clientdata.Client{client}, groups)
		}
		if err != nil {
			al.Errorf("access requests: recording the client groups of %s: %v", client.GetID(), err)
		}
		// a device that now matches a group that requires recorded terminals: its approvals are narrowed (the
		// sweep would within a minute)
		if _, err := al.accessRequests.NarrowRequired(ctx); err != nil {
			al.Errorf("access requests: narrowing to recorded terminals: %v", err)
		}
	}

	err = al.clientService.GetRepo().Save(ctx, client)
	if err != nil {
		al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload("client attributes updated, error saving changes to local db, changes will be visible after next client connection"))
		return
	}

	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload("ok"))
}

func (al *APIListener) withActiveClient(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {

		vars := mux.Vars(request)
		cid := vars[routes.ParamClientID]
		if cid == "" {
			al.jsonErrorResponseWithTitle(writer, http.StatusBadRequest, fmt.Sprintf("Missing %q route param.", routes.ParamClientID))
			return
		}

		client, err := al.clientService.GetActiveByID(request.Context(), cid)
		if err != nil {
			al.jsonErrorResponseWithError(writer, http.StatusInternalServerError, fmt.Sprintf("Failed to find an active client with id=%q.", cid), err)
			return
		}
		if client == nil {
			al.jsonErrorResponseWithTitle(writer, http.StatusNotFound, fmt.Sprintf("Active client with id=%q not found.", cid))
			return
		}

		if client.IsPaused() {
			al.jsonErrorResponseWithTitle(writer, http.StatusNotFound, fmt.Sprintf("failed to execute command/script for client with id %s due to client being paused (reason = %s)", client.GetID(), client.GetPausedReason()))
			return
		}

		next.ServeHTTP(writer, request.WithContext(context.WithValue(request.Context(), clientCtxKey, client)))
	})
}
