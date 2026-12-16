package chserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/api"
	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/server/sessionfiles"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/tenant"
)

const (
	// filesTokenHeader carries the files_token that the web socket of a terminal gave to its page.
	filesTokenHeader = "X-Files-Token" //nolint:gosec // a name
	// maxSessionFilesRequest has room for two long paths, escaped.
	maxSessionFilesRequest = 64 << 10
)

type streamControlKey struct{}

// fileStreams prepares the requests whose body or answer is a whole file. It must run before all middleware that wraps
// the response: that may hide its deadlines, which end a transfer that waits for the browser. And it prevents
// compressing, which would cost time and hide the size.
func fileStreams(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if route := mux.CurrentRoute(r); route != nil &&
			(route.GetName() == routes.SessionFileUploadRouteName || route.GetName() == routes.SessionFileDownloadRouteName) {
			r = r.WithContext(context.WithValue(r.Context(), streamControlKey{}, http.NewResponseController(w)))
			r.Header.Del("Accept-Encoding")
		}
		next.ServeHTTP(w, r)
	})
}

func streamControl(r *http.Request) *http.ResponseController {
	rc, _ := r.Context().Value(streamControlKey{}).(*http.ResponseController)
	return rc
}

// past is a deadline that ends what waits at once.
var past = time.Unix(1, 0)

// addSessionFilesRoutes adds the files of browser terminals. They need the session's files token, except the transfers
// themselves: those have an id that only somebody with the token can get. The id of a download is its only sign-in, so
// that the browser itself can save the file; it works once, and for a minute.
func (al *APIListener) addSessionFilesRoutes(public, secure *mux.Router, systemGuard mux.MiddlewareFunc) {
	const prefix = "/remote-sessions/{" + routes.ParamSessionID + "}/files"
	files := secure.PathPrefix(prefix).Subrouter()
	files.Use(al.permissionsMiddleware(users.PermissionTunnels))
	add := func(path, method, name string, h http.Handler) {
		files.Handle(path, h).Methods(method).Name(name)
	}
	const transfer = "/{" + routes.ParamTransferID + "}"
	add("/list", http.MethodPost, routes.SessionFilesRouteName, http.HandlerFunc(al.handleListSessionFiles))
	add("/folders", http.MethodPost, routes.SessionFilesRouteName, http.HandlerFunc(al.handleCreateSessionFolder))
	add("/rename", http.MethodPost, routes.SessionFilesRouteName, http.HandlerFunc(al.handleRenameSessionFile))
	add("/delete", http.MethodPost, routes.SessionFilesRouteName, http.HandlerFunc(al.handleDeleteSessionFile))
	add("/uploads", http.MethodPost, routes.SessionFilesRouteName, al.transferGuard(http.HandlerFunc(al.handlePrepareSessionUpload)))
	add("/uploads"+transfer, http.MethodPut, routes.SessionFileUploadRouteName, http.HandlerFunc(al.handleSessionUpload))
	add("/uploads"+transfer, http.MethodGet, routes.SessionFilesRouteName, http.HandlerFunc(al.handleGetSessionUpload))
	add("/downloads", http.MethodPost, routes.SessionFilesRouteName, al.transferGuard(http.HandlerFunc(al.handlePrepareSessionDownload)))
	public.Handle(prefix+"/downloads"+transfer, systemGuard(http.HandlerFunc(al.handleSessionDownload))).
		Methods(http.MethodGet).Name(routes.SessionFileDownloadRouteName)
}

// filesError writes err, which is one of the sessionfiles package if it is for the person.
func (al *APIListener) filesError(w http.ResponseWriter, err error) {
	var known *sessionfiles.Error
	if errors.As(err, &known) {
		err = errors2.APIError{HTTPStatus: known.Status, ErrCode: known.Code, Message: known.Message}
	}
	al.jsonError(w, err)
}

func (al *APIListener) sessionOwner(req *http.Request) (remotesession.Owner, error) {
	id, err := tenant.FromContext(req.Context())
	if err != nil {
		return remotesession.Owner{}, err
	}
	user, err := al.getUserModelForAuth(req.Context())
	if err != nil {
		return remotesession.Owner{}, err
	}
	return remotesession.Owner{Tenant: id, Username: user.Username}, nil
}

// ofPerson returns a, or ErrNoSession if req comes from an API token or a script and somebody signed in to the session
// with an SSH key of theirs: the files are its terminal's, which those can't continue either.
func (al *APIListener) ofPerson(req *http.Request, a *remotesession.FilesAccess, err error) (*remotesession.FilesAccess, error) {
	if err != nil || a.Info.KeyID == 0 || al.loginSession(req) != nil {
		return a, err
	}
	a.Done()
	return nil, remotesession.ErrNoSession
}

// sessionFiles reads the request into in and returns the files of its session. On false, the answer is written.
func (al *APIListener) sessionFiles(w http.ResponseWriter, req *http.Request, in any) (*remotesession.FilesAccess, bool) {
	if err := json.NewDecoder(req.Body).Decode(in); err != nil {
		al.filesError(w, &sessionfiles.Error{Status: http.StatusBadRequest, Message: "The request is not what was expected."})
		return nil, false
	}
	owner, err := al.sessionOwner(req)
	if err != nil {
		al.jsonError(w, err)
		return nil, false
	}
	a, err := al.remoteSessions.Files(req.Context(), owner, mux.Vars(req)[routes.ParamSessionID], req.Header.Get(filesTokenHeader))
	if a, err = al.ofPerson(req, a, err); err != nil {
		al.filesError(w, err)
		return nil, false
	}
	return a, true
}

type sessionFileAudit struct {
	Path     string `json:"path"`
	To       string `json:"to,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Size     *int64 `json:"size,omitempty"`
	Replaced bool   `json:"replaced,omitempty"`
}

// auditFile records what was done to a file. The size and names are, its content never is.
func (al *APIListener) auditFile(req *http.Request, a *remotesession.FilesAccess, action string, what sessionFileAudit, result any) {
	e := al.auditLog.Entry(auditlog.ApplicationClientFile, action).
		WithContext(tenant.WithID(context.WithoutCancel(req.Context()), a.Owner.Tenant))
	if e != nil {
		e.Username, e.RemoteIP = a.Owner.Username, chshare.RemoteIP(req)
	}
	e = e.WithClientID(a.Info.ClientID).WithID(a.Info.SessionID).WithRequest(what)
	if result != nil {
		e = e.WithResponse(result)
	}
	e.Save()
}

type transferAudit struct {
	Complete bool   `json:"complete"`
	Bytes    int64  `json:"bytes"`
	Error    string `json:"error,omitempty"`
}

func transferResult(n int64, err error) transferAudit {
	if err != nil {
		return transferAudit{Bytes: n, Error: err.Error()}
	}
	return transferAudit{Complete: true, Bytes: n}
}

type sessionFilePath struct {
	Path sessionfiles.Path `json:"path"`
}

func (al *APIListener) handleListSessionFiles(w http.ResponseWriter, req *http.Request) {
	var in sessionFilePath
	a, ok := al.sessionFiles(w, req, &in)
	if !ok {
		return
	}
	defer a.Done()
	folder, err := a.List(req.Context(), in.Path)
	if err != nil {
		al.filesError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(folder))
}

func (al *APIListener) handleCreateSessionFolder(w http.ResponseWriter, req *http.Request) {
	var in sessionFilePath
	a, ok := al.sessionFiles(w, req, &in)
	if !ok {
		return
	}
	defer a.Done()
	if err := a.CreateFolder(req.Context(), in.Path); err != nil {
		al.filesError(w, err)
		return
	}
	al.auditFile(req, a, auditlog.ActionCreate, sessionFileAudit{Path: in.Path.Text(), Kind: sessionfiles.KindFolder}, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (al *APIListener) handleRenameSessionFile(w http.ResponseWriter, req *http.Request) {
	var in struct {
		From sessionfiles.Path `json:"from"`
		To   sessionfiles.Path `json:"to"`
	}
	a, ok := al.sessionFiles(w, req, &in)
	if !ok {
		return
	}
	defer a.Done()
	was, err := a.Rename(req.Context(), in.From, in.To)
	if err != nil {
		al.filesError(w, err)
		return
	}
	al.auditFile(req, a, auditlog.ActionRename, sessionFileAudit{Path: in.From.Text(), To: in.To.Text(), Kind: was.Kind, Size: &was.Size}, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (al *APIListener) handleDeleteSessionFile(w http.ResponseWriter, req *http.Request) {
	var in sessionFilePath
	a, ok := al.sessionFiles(w, req, &in)
	if !ok {
		return
	}
	defer a.Done()
	was, err := a.Delete(req.Context(), in.Path)
	if err != nil {
		al.filesError(w, err)
		return
	}
	al.auditFile(req, a, auditlog.ActionDelete, sessionFileAudit{Path: in.Path.Text(), Kind: was.Kind, Size: &was.Size}, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (al *APIListener) handlePrepareSessionUpload(w http.ResponseWriter, req *http.Request) {
	in := struct {
		sessionFilePath
		Size      int64 `json:"size"`
		Overwrite bool  `json:"overwrite"`
	}{Size: -1}
	a, ok := al.sessionFiles(w, req, &in)
	if !ok {
		return
	}
	defer a.Done()
	id, err := a.PrepareUpload(req.Context(), in.Path, in.Size, in.Overwrite)
	if err != nil {
		al.filesError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(map[string]string{"id": id}))
}

// uploadFiles returns the files of the session of a prepared upload.
func (al *APIListener) uploadFiles(w http.ResponseWriter, req *http.Request) (*remotesession.FilesAccess, bool) {
	owner, err := al.sessionOwner(req)
	if err != nil {
		al.jsonError(w, err)
		return nil, false
	}
	a, err := al.remoteSessions.FilesOfOwner(req.Context(), owner, mux.Vars(req)[routes.ParamSessionID])
	if a, err = al.ofPerson(req, a, err); err != nil {
		al.filesError(w, err)
		return nil, false
	}
	return a, true
}

func (al *APIListener) handleSessionUpload(w http.ResponseWriter, req *http.Request) {
	a, ok := al.uploadFiles(w, req)
	if !ok {
		return
	}
	defer a.Done()
	rc := streamControl(req)
	unblock := func() {
		if rc != nil {
			_ = rc.SetReadDeadline(past)
		}
	}
	u, err := a.Upload(req.Context(), mux.Vars(req)[routes.ParamTransferID], req.Body, unblock)
	if u != nil {
		al.auditFile(req, a, auditlog.ActionUpload, sessionFileAudit{Path: u.Path.Text(), Size: &u.Size, Replaced: u.Replaced}, transferResult(u.Written, err))
	}
	if err != nil {
		al.filesError(w, err)
		return
	}
	if rc != nil {
		_ = rc.SetReadDeadline(time.Time{}) // the session may have ended at the last moment
	}
	w.WriteHeader(http.StatusNoContent)
}

func (al *APIListener) handleGetSessionUpload(w http.ResponseWriter, req *http.Request) {
	a, ok := al.uploadFiles(w, req)
	if !ok {
		return
	}
	defer a.Done()
	state, err := a.UploadResult(mux.Vars(req)[routes.ParamTransferID])
	if err != nil {
		al.filesError(w, err)
		return
	}
	res := struct {
		State string `json:"state"`
		Error string `json:"error,omitempty"`
		Code  string `json:"code,omitempty"`
	}{State: state.State}
	if state.Err != nil {
		res.Error = state.Err.Error()
		var known *sessionfiles.Error
		if errors.As(state.Err, &known) {
			res.Code = known.Code
		}
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(res))
}

func (al *APIListener) handlePrepareSessionDownload(w http.ResponseWriter, req *http.Request) {
	var in sessionFilePath
	a, ok := al.sessionFiles(w, req, &in)
	if !ok {
		return
	}
	defer a.Done()
	ticket, size, err := a.PrepareDownload(req.Context(), in.Path)
	if err != nil {
		al.filesError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Size int64  `json:"size"`
	}{ticket, in.Path.DownloadName(), size}))
}

// handleSessionDownload sends a file to be saved, never to be shown: it is whatever the device says.
func (al *APIListener) handleSessionDownload(w http.ResponseWriter, req *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Referrer-Policy", "no-referrer")
	a, err := al.remoteSessions.FilesForTicket(req.Context(), mux.Vars(req)[routes.ParamSessionID])
	if err != nil {
		al.filesError(w, err)
		return
	}
	defer a.Done()
	d, err := a.Download(req.Context(), mux.Vars(req)[routes.ParamTransferID])
	if err != nil {
		al.filesError(w, err)
		return
	}
	defer d.Close()

	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", sessionfiles.ContentDisposition(d.Name()))
	if d.Size >= 0 {
		h.Set("Content-Length", strconv.FormatInt(d.Size, 10))
	}
	rc := streamControl(req)
	stop := func() {
		if rc != nil {
			_ = rc.SetWriteDeadline(past)
		}
	}
	n, err := d.Copy(req.Context(), w, stop)
	if al.meter != nil { // meterResponses doesn't know whose request this is
		al.meter.Add(a.Owner.Tenant, "", metering.APIBytesOut, n)
	}
	if err != nil {
		stop() // the answer must not look complete, also if its size wasn't announced
	} else if rc != nil {
		_ = rc.SetWriteDeadline(time.Time{}) // the session may have ended at the last moment
	}
	what := sessionFileAudit{Path: d.Path.Text()}
	if d.Size >= 0 {
		what.Size = &d.Size
	}
	al.auditFile(req, a, auditlog.ActionDownload, what, transferResult(n, err))
}
