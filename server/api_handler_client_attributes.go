package chserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients"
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
	if err := validateAttributes(attributes); err != nil {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, err.Error())
		return
	}

	// held from the check until the change is saved, so two changes can't together take a device out of a group
	// that needs approval when each alone wouldn't (not while the change is sent to the device)
	attributesMu.Lock()
	locked := true
	defer func() {
		if locked {
			attributesMu.Unlock()
		}
	}()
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

	// the server keeps the tags and labels: saved whether the device is connected or not
	previous := client.GetAttributes()
	if err := al.clientService.GetRepo().SaveAttributes(ctx, client, attributes); err != nil {
		if errors.Is(err, clients.ErrClientGone) {
			al.jsonErrorResponseWithTitle(w, http.StatusNotFound, fmt.Sprintf("client with id %q not found", client.GetID()))
			return
		}
		al.jsonErrorResponseWithError(w, http.StatusInternalServerError, "Failed to save the tags and labels.", err)
		return
	}
	al.auditLog.Entry(auditlog.ApplicationClientAttributes, auditlog.ActionUpdate).WithHTTPRequest(req).WithClient(client).
		WithID(client.GetID()).WithRequest(map[string]any{"tags": attributes.Tags, "labels": attributes.Labels,
		"previous": map[string]any{"tags": previous.Tags, "labels": previous.Labels}}).Save()
	al.deviceSettingsChanged(ctx, client.GetID()) // the device may be in other groups now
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

	attributesMu.Unlock()
	locked = false
	al.sendAttributesToDevice(ctx, client, attributes)

	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload("ok"))
}

// Limits of the tags and labels of a device, generous: they only keep a request from filling the record.
const (
	maxAttributes      = 1000
	maxAttributeLength = 1024
)

// validateAttributes refuses empty tags and label keys, and tags and labels beyond the limits.
func validateAttributes(a models.Attributes) error {
	if len(a.Tags) > maxAttributes || len(a.Labels) > maxAttributes {
		return fmt.Errorf("a device has at most %d tags and %d labels", maxAttributes, maxAttributes)
	}
	for _, t := range a.Tags {
		if strings.TrimSpace(t) == "" {
			return errors.New("a tag can't be empty")
		}
		if len(t) > maxAttributeLength {
			return fmt.Errorf("a tag has at most %d characters", maxAttributeLength)
		}
	}
	for k, v := range a.Labels {
		if strings.TrimSpace(k) == "" {
			return errors.New("a label's name can't be empty")
		}
		if len(k) > maxAttributeLength || len(v) > maxAttributeLength {
			return fmt.Errorf("a label's name and value have at most %d characters each", maxAttributeLength)
		}
	}
	return nil
}

// sendAttributesTimeout is how long sending a change of tags and labels to the device may take.
var sendAttributesTimeout = 30 * time.Second

// sendAttributesToDevice sends tags and labels saved on the server to the device when it is connected (and not
// paused), best effort: the device writes them to its attributes file, so that they stay close to the server's if
// the device is ever adopted again as new. The server's values win anyway; a failure (an old or hand-installed
// device without an attributes file, a device gone meanwhile) is logged, never reported to the user.
func (al *APIListener) sendAttributesToDevice(ctx context.Context, client *clientdata.Client, attributes models.Attributes) {
	if !client.IsConnected() || client.IsPaused() {
		return
	}
	// in the background: the request doesn't wait for a device that answers slowly, or not at all (a send over the
	// device's own connection doesn't end with a context)
	al.attributeSends.Add(1)
	go func() {
		defer al.attributeSends.Done()
		sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendAttributesTimeout)
		defer cancel()
		if err := al.dispatcher.UpdateAttributes(sendCtx, client.GetID(), attributes); err != nil {
			if _, ok := err.(*comm.ClientError); ok {
				al.Infof("client %s didn't take its new tags and labels (kept on the server): %v", client.GetID(), err)
			} else {
				al.Errorf("sending new tags and labels to client %s (kept on the server): %v", client.GetID(), err)
			}
		}
	}()
}

// withClient puts the client of the route, connected or not, in the request's context; 404 when there is none.
func (al *APIListener) withClient(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		cid := mux.Vars(request)[routes.ParamClientID]
		if cid == "" {
			al.jsonErrorResponseWithTitle(writer, http.StatusBadRequest, fmt.Sprintf("Missing %q route param.", routes.ParamClientID))
			return
		}

		client, err := al.clientService.GetByID(request.Context(), cid)
		if err != nil {
			al.jsonErrorResponseWithError(writer, http.StatusInternalServerError, fmt.Sprintf("Failed to find a client with id=%q.", cid), err)
			return
		}
		if client == nil {
			al.jsonErrorResponseWithTitle(writer, http.StatusNotFound, fmt.Sprintf("client with id %q not found", cid))
			return
		}

		next.ServeHTTP(writer, request.WithContext(context.WithValue(request.Context(), clientCtxKey, client)))
	})
}
