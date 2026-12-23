package chserver

import (
	"context"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/routes"
)

// initCredentials sets al.credentials if repos stores credentials; their secrets are encrypted with the vault's key.
func (al *APIListener) initCredentials(repos *Repositories) {
	if repos.Credentials != nil {
		al.credentials = credentials.NewService(repos.Credentials, al.vaultManager)
	}
}

// addCredentialRoutes adds the routes of the credentials of clients. clientDetails checks the access to the client.
// Who may open tunnels sees and uses credentials; changing them and reading a password needs the vault permission.
func (al *APIListener) addCredentialRoutes(secureAPI, clientDetails *mux.Router) {
	read := clientDetails.NewRoute().Subrouter()
	read.Use(al.anyPermissionMiddleware(users.PermissionTunnels, users.PermissionVault))
	read.HandleFunc("/credentials", al.handleGetCredentials).Methods(http.MethodGet)
	read.HandleFunc("/ssh-username", al.handleGetSSHUsername).Methods(http.MethodGet)

	manage := clientDetails.NewRoute().Subrouter()
	manage.Use(al.permissionsMiddleware(users.PermissionVault))
	one := "/credentials/{" + routes.ParamCredentialID + "}"
	manage.HandleFunc("/credentials", al.handlePostCredential).Methods(http.MethodPost).Name(routes.CredentialWriteRouteName + "-create")
	manage.HandleFunc(one, al.handlePutCredential).Methods(http.MethodPut).Name(routes.CredentialWriteRouteName + "-update")
	manage.HandleFunc(one, al.handleDeleteCredential).Methods(http.MethodDelete)
	manage.HandleFunc(one+"/reveal", al.handleRevealCredential).Methods(http.MethodPost)

	secureAPI.Handle("/credentials/convert-legacy", al.permissionsMiddleware(users.PermissionVault)(http.HandlerFunc(al.handleConvertLegacyCredentials))).Methods(http.MethodPost)
}

// credentialRequest returns the user and the ids of the route; id is 0 in a route without a credential.
func (al *APIListener) credentialRequest(req *http.Request) (user *users.User, clientID string, id int64, err error) {
	vars := mux.Vars(req)
	if s, ok := vars[routes.ParamCredentialID]; ok {
		if id, err = strconv.ParseInt(s, 10, 64); err != nil {
			return nil, "", 0, errors2.APIError{Message: "the credential id must be a number", HTTPStatus: http.StatusBadRequest}
		}
	}
	user, err = al.getUserModelForAuth(req.Context())
	return user, vars[routes.ParamClientID], id, err
}

func (al *APIListener) handleGetCredentials(w http.ResponseWriter, req *http.Request) {
	user, clientID, _, err := al.credentialRequest(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	list, err := al.credentials.List(req.Context(), clientID, user)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(list))
}

func (al *APIListener) handleGetSSHUsername(w http.ResponseWriter, req *http.Request) {
	user, clientID, _, err := al.credentialRequest(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	username, source, err := al.credentials.SSHUsername(req.Context(), clientID, user)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(map[string]string{"username": username, "source": source}))
}

func (al *APIListener) handlePostCredential(w http.ResponseWriter, req *http.Request) {
	user, clientID, _, err := al.credentialRequest(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	var in credentials.Input
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	c, err := al.credentials.Create(req.Context(), clientID, in, user)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditCredential(req, auditlog.ActionCreate, c)
	al.writeJSONResponse(w, http.StatusCreated, api.NewSuccessPayload(c))
}

func (al *APIListener) handlePutCredential(w http.ResponseWriter, req *http.Request) {
	user, clientID, id, err := al.credentialRequest(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	var in credentials.Input
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	c, err := al.credentials.Update(req.Context(), clientID, id, in, user)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditCredential(req, auditlog.ActionUpdate, c)
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(c))
}

func (al *APIListener) handleDeleteCredential(w http.ResponseWriter, req *http.Request) {
	user, clientID, id, err := al.credentialRequest(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	c, err := al.credentials.Delete(req.Context(), clientID, id, user)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditCredential(req, auditlog.ActionDelete, c)
	w.WriteHeader(http.StatusNoContent)
}

// auditCredential records a change of c. A credentials.Credential has no secret.
func (al *APIListener) auditCredential(req *http.Request, action string, c *credentials.Credential) {
	al.auditLog.Entry(auditlog.ApplicationClientCredential, action).
		WithHTTPRequest(req).
		WithID(c.ID).
		WithClientID(c.ClientID).
		WithRequest(c).
		Save()
}

func (al *APIListener) handleRevealCredential(w http.ResponseWriter, req *http.Request) {
	user, clientID, id, err := al.credentialRequest(req)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	password, err := al.credentials.Reveal(req.Context(), clientID, id, user)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.auditLog.Entry(auditlog.ApplicationClientCredential, auditlog.ActionReveal).
		WithHTTPRequest(req).
		WithID(id).
		WithClientID(clientID).
		Save()
	w.Header().Set("Cache-Control", "no-store")
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(map[string]string{"password": password}))
}

type convertLegacyRequest struct {
	// ClientID is the only client to convert; "" for every client of the organization with ssh-user or ssh-pass.
	ClientID string `json:"client_id"`
	DryRun   bool   `json:"dry_run"`
}

func (al *APIListener) handleConvertLegacyCredentials(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	var in convertLegacyRequest
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	devices, err := al.legacyDevices(ctx, in.ClientID, user)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	res, err := al.credentials.ConvertLegacy(ctx, devices, in.DryRun, user)
	if res != nil && !in.DryRun {
		// also what was done before an error
		for _, c := range res.Converted {
			al.auditLog.Entry(auditlog.ApplicationClientCredential, auditlog.ActionConvert).
				WithHTTPRequest(req).
				WithID(c.CredentialID).
				WithClientID(c.ClientID).
				WithRequest(c).
				Save()
		}
	}
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(res))
}

// legacyDevices returns the device clientID, which must exist and which user must have access to, or with "" every
// device with legacy entries, the ones that are gone or not accessible marked to be skipped.
func (al *APIListener) legacyDevices(ctx context.Context, clientID string, user *users.User) ([]credentials.Device, error) {
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		return nil, err
	}
	if clientID != "" {
		if err := al.clientService.CheckClientAccess(ctx, clientID, user, groups); err != nil {
			return nil, err
		}
		client, err := al.clientService.GetByID(ctx, clientID)
		if err != nil {
			return nil, err
		}
		if client == nil {
			return nil, credentials.ErrClientNotFound
		}
		return []credentials.Device{{ID: clientID, Name: client.GetName()}}, nil
	}

	ids, err := al.credentials.LegacyClientIDs(ctx)
	if err != nil {
		return nil, err
	}
	devices := make([]credentials.Device, 0, len(ids))
	for _, id := range ids {
		client, err := al.clientService.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		d := credentials.Device{ID: id}
		switch {
		case client == nil:
			d.Skip = credentials.SkipDeviceNotFound
		case al.clientService.CheckClientsAccess(ctx, []*clientdata.Client{client}, user, groups) != nil:
			d.Skip = credentials.SkipNotReadable
		default:
			d.Name = client.GetName()
		}
		devices = append(devices, d)
	}
	return devices, nil
}
