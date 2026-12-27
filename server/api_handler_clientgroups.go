package chserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/share/ptr"
	"github.com/pohcee/procy-server/share/query"
	"github.com/pohcee/procy-server/share/types"
)

func (al *APIListener) handlePostClientGroups(w http.ResponseWriter, req *http.Request) {
	var group cgroups.ClientGroup
	err := parseRequestBody(req.Body, &group)
	if err != nil {
		al.jsonError(w, err)
		return
	}

	if err := validateInputClientGroup(group); err != nil {
		al.jsonErrorResponseWithError(w, http.StatusBadRequest, "Invalid client group.", err)
		return
	}
	if group.Params == nil {
		// No params given (absent or null): the group starts without rules.
		group.Params = &cgroups.ClientParams{}
	}

	if err := al.clientGroupProvider.Create(req.Context(), &group); err != nil {
		al.jsonErrorResponseWithError(w, http.StatusInternalServerError, "Failed to persist a new client group.", err)
		return
	}

	al.auditLog.Entry(auditlog.ApplicationClientGroup, auditlog.ActionCreate).
		WithHTTPRequest(req).
		WithRequest(group).
		WithID(group.ID).
		Save()
	al.deviceSettingsChanged(req.Context(), "")

	w.WriteHeader(http.StatusCreated)
	al.Debugf("Client Group [id=%q] created.", group.ID)
}

func (al *APIListener) handlePutClientGroup(w http.ResponseWriter, req *http.Request) {
	vars := mux.Vars(req)
	id := vars[routes.ParamGroupID]
	if id == "" {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, fmt.Sprintf("Missing %q route param.", routes.ParamGroupID))
		return
	}

	var group cgroups.ClientGroup
	err := parseRequestBody(req.Body, &group)
	if err != nil {
		al.jsonError(w, err)
		return
	}

	if id != group.ID {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, fmt.Sprintf("%q route param doesn't not match group ID from request body.", routes.ParamGroupID))
		return
	}

	if err := validateInputClientGroup(group); err != nil {
		al.jsonErrorResponseWithError(w, http.StatusBadRequest, "Invalid client group.", err)
		return
	}

	// Params is a pointer, so it is nil exactly when the body has no "params" key or sends null; an explicit {} is
	// non-nil and clears the rules. Without params the stored ones are kept, so a client that edits only the
	// description or the allowed user groups does not wipe the group's rules.
	existing, err := al.clientGroupProvider.Get(req.Context(), id)
	if err != nil {
		al.jsonErrorResponseWithError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to find client group[id=%q].", id), err)
		return
	}
	if group.Params == nil {
		if existing != nil && existing.Params != nil {
			group.Params = existing.Params
		} else {
			group.Params = &cgroups.ClientParams{}
		}
	}

	if err := al.clientGroupProvider.Update(req.Context(), &group); err != nil {
		al.jsonErrorResponseWithError(w, http.StatusInternalServerError, "Failed to persist client group.", err)
		return
	}

	al.clientGroupSaved(req, existing, &group)

	w.WriteHeader(http.StatusNoContent)
	al.Debugf("Client Group [id=%q] updated.", group.ID)
}

// clientGroupSaved does what follows an administrator's change of a group (existing: before, nil if new): the audit
// entry, and the access requests' bookkeeping. It returns the devices the change released from the group.
func (al *APIListener) clientGroupSaved(req *http.Request, existing, group *cgroups.ClientGroup) []string {
	id := group.ID
	al.auditLog.Entry(auditlog.ApplicationClientGroup, auditlog.ActionUpdate).
		WithHTTPRequest(req).
		WithRequest(group).
		WithID(id).
		Save()
	al.deviceSettingsChanged(req.Context(), "")
	if al.accessRequests == nil {
		return nil
	}
	// an administrator's change of the rules takes the devices it no longer matches out (accessrequests/members.go)
	released, err := al.accessRequests.GroupChanged(req.Context(), existing, group, al.clientService.GetAll(req.Context()))
	if err != nil {
		al.Errorf("access requests: recording the devices of client group %q: %v", id, err)
	}
	if len(released) > 0 {
		al.auditLog.Entry(ApplicationClientAccessRequest, ActionAccessRelease).WithHTTPRequest(req).
			WithID("member:" + id).WithRequest(map[string]any{"reason": "group_changed", "group_id": id,
			"client_ids": released}).Save()
	}
	return released
}

const groupIDMaxLength = 30
const validGroupIDChars = "A-Za-z0-9_-*"

var invalidGroupIDRegexp = regexp.MustCompile(`[^\*A-Za-z0-9_-]`)

func validateInputClientGroup(group cgroups.ClientGroup) error {
	if strings.TrimSpace(group.ID) == "" {
		return errors.New("group ID cannot be empty")
	}
	if len(group.ID) > groupIDMaxLength {
		return fmt.Errorf("invalid group ID: max length %d, got %d", groupIDMaxLength, len(group.ID))
	}
	if invalidGroupIDRegexp.MatchString(group.ID) {
		return fmt.Errorf("invalid group ID %q: can contain only %q", group.ID, validGroupIDChars)
	}
	return group.Params.Validate()
}

func (al *APIListener) handleGetClientGroup(w http.ResponseWriter, req *http.Request) {
	vars := mux.Vars(req)
	id := vars[routes.ParamGroupID]
	if id == "" {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, fmt.Sprintf("Missing %q route param.", routes.ParamGroupID))
		return
	}

	options := query.GetRetrieveOptions(req)
	err := query.ValidateRetrieveOptions(options, cgroups.OptionsSupportedFields)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	requestedFields := query.RequestedFields(options.Fields, cgroups.OptionsResource)

	group, err := al.clientGroupProvider.Get(req.Context(), id)
	if err != nil {
		al.jsonErrorResponseWithError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to find client group[id=%q].", id), err)
		return
	}
	if group == nil {
		al.jsonErrorResponseWithTitle(w, http.StatusNotFound, fmt.Sprintf("Client Group[id=%q] not found.", id))
		return
	}

	curUser, err := al.getUserModelForAuth(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}

	al.clientService.PopulateGroupsWithUserClients(req.Context(), []*cgroups.ClientGroup{group}, curUser)

	payload, err := al.convertToClientGroupPayload(req.Context(), group, requestedFields)
	if err != nil {
		al.jsonError(w, err)
		return
	}

	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(payload))
}

func (al *APIListener) handleGetClientGroups(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	options := query.NewOptions(req, cgroups.OptionsListDefaultSort, nil /* filtersDefault */, cgroups.OptionsListDefaultFields)

	err := query.ValidateListOptions(options, cgroups.OptionsSupportedFiltersAndSorts, cgroups.OptionsSupportedFiltersAndSorts, cgroups.OptionsSupportedFields, &query.PaginationConfig{
		MaxLimit:     500,
		DefaultLimit: 50,
	})
	if err != nil {
		al.jsonError(w, err)
		return
	}

	// pagination and fields are not done in db, because of filterEmptyGroups
	pagination := options.Pagination
	options.Pagination = nil
	requestedFields := query.RequestedFields(options.Fields, cgroups.OptionsResource)
	options.Fields = nil

	groups, err := al.clientGroupProvider.List(ctx, options)
	if err != nil {
		al.jsonErrorResponseWithError(w, http.StatusInternalServerError, "Failed to get client groups.", err)
		return
	}

	curUser, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}

	al.clientService.PopulateGroupsWithUserClients(ctx, groups, curUser)

	// for non-admins filter out groups with no clients
	if !curUser.IsAdmin() {
		groups = filterEmptyGroups(groups)
	}

	totalCount := len(groups)
	start, end := pagination.GetStartEnd(totalCount)
	limited := groups[start:end]

	payload, err := al.convertToClientGroupsPayload(ctx, limited, requestedFields)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, &api.SuccessPayload{
		Data: payload,
		Meta: api.NewMeta(len(groups)),
	})
}

func filterEmptyGroups(groups []*cgroups.ClientGroup) []*cgroups.ClientGroup {
	var nonEmptyGroups []*cgroups.ClientGroup
	for _, group := range groups {
		if len(group.ClientIDs) > 0 {
			nonEmptyGroups = append(nonEmptyGroups, group)
		}
	}
	return nonEmptyGroups
}

func (al *APIListener) handleDeleteClientGroup(w http.ResponseWriter, req *http.Request) {
	vars := mux.Vars(req)
	id := vars[routes.ParamGroupID]
	if id == "" {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, fmt.Sprintf("Missing %q route param.", routes.ParamGroupID))
		return
	}

	err := al.clientGroupProvider.Delete(req.Context(), id)
	if err != nil {
		al.jsonErrorResponseWithError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to delete client group[id=%q].", id), err)
		return
	}

	al.auditLog.Entry(auditlog.ApplicationClientGroup, auditlog.ActionDelete).
		WithHTTPRequest(req).
		WithID(id).
		Save()
	if al.accessRequests != nil {
		// a new group of the same name starts without the setting
		if _, err := al.accessRequests.DeletePolicy(req.Context(), id); err != nil {
			al.Errorf("Client group %q deleted, but not its access requests setting: %v", id, err)
		}
	}
	if al.deviceProfiles != nil {
		// nor is a new group of the same name in the device profiles of this one
		if err := al.deviceProfiles.Store().ForgetGroup(req.Context(), id); err != nil {
			al.Errorf("Client group %q deleted, but it stays in device profiles: %v", id, err)
		}
		al.deviceSettingsChanged(req.Context(), "")
	}

	w.WriteHeader(http.StatusNoContent)
	al.Debugf("Client Group [id=%q] deleted.", id)
}

type ClientGroupPayload struct {
	ID                  *string               `json:"id,omitempty"`
	Description         *string               `json:"description,omitempty"`
	Params              *cgroups.ClientParams `json:"params,omitempty" db:"params"`
	AllowedUserGroups   *types.StringSlice    `json:"allowed_user_groups,omitempty"`
	ClientIDs           *[]string             `json:"client_ids,omitempty" db:"-"`
	NumClients          *int                  `json:"num_clients,omitempty" db:"-"`
	NumClientsConnected *int                  `json:"num_clients_connected,omitempty" db:"-"`
}

func (al *APIListener) convertToClientGroupsPayload(ctx context.Context, clientGroups []*cgroups.ClientGroup, requestedFields map[string]bool) ([]ClientGroupPayload, error) {
	r := make([]ClientGroupPayload, 0, len(clientGroups))
	for _, cur := range clientGroups {
		payload, err := al.convertToClientGroupPayload(ctx, cur, requestedFields)
		if err != nil {
			return nil, err
		}
		r = append(r, payload)
	}
	return r, nil
}

func (al *APIListener) convertToClientGroupPayload(ctx context.Context, clientGroup *cgroups.ClientGroup, requestedFields map[string]bool) (ClientGroupPayload, error) {
	p := ClientGroupPayload{}
	for field := range cgroups.OptionsSupportedFields[cgroups.OptionsResource] {
		if len(requestedFields) > 0 && !requestedFields[field] {
			continue
		}
		switch field {
		case "id":
			p.ID = &clientGroup.ID
		case "description":
			p.Description = &clientGroup.Description
		case "params":
			p.Params = clientGroup.Params
		case "allowed_user_groups":
			p.AllowedUserGroups = &clientGroup.AllowedUserGroups
		case "client_ids":
			p.ClientIDs = &clientGroup.ClientIDs
		case "num_clients":
			p.NumClients = ptr.Int(len(clientGroup.ClientIDs))
		case "num_clients_connected":
			count, err := al.countActiveClients(ctx, clientGroup.ClientIDs)
			if err != nil {
				return p, err
			}
			p.NumClientsConnected = &count
		}
	}
	return p, nil
}

func (al *APIListener) countActiveClients(ctx context.Context, clientIDs []string) (int, error) {
	count := 0
	for _, clientID := range clientIDs {
		client, err := al.clientService.GetActiveByID(ctx, clientID)
		if err != nil {
			return 0, err
		}
		if client != nil {
			count++
		}
	}
	return count, nil
}
