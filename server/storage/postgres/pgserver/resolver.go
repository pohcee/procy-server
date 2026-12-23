package pgserver

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/agentaccess"
	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/tenant"
)

// Unresolved is the reserved tenant of requests that carry no credentials naming a tenant. It has no users, so
// authentication fails there with the server's usual 401.
const Unresolved tenant.ID = "_unresolved"

// webSocketAccessTokenParam is where the web UI puts the session token for websocket requests.
const webSocketAccessTokenParam = "access_token"

// maxLoginBody bounds how much of a login request body the resolver reads to find the username.
const maxLoginBody = 64 << 10

var loginPath = routes.AllRoutesPrefix + "/login"

// Resolver finds the tenant of an API request before authentication. It only chooses which tenant's users and
// sessions authentication runs against; it never authenticates anything itself:
//   - a session token (websocket access_token parameter or Authorization: Bearer) names its tenant in the tid claim,
//     read only from a token signed with the server's JWT secret;
//   - basic auth with an API token goes to the tenant the token belongs to (api_token_logins; a token is bound to
//     one organization);
//   - the username of a login request (body or basic auth) is looked up in the global membership index: a login
//     request may name the organization ("organization", query parameter or body field), which must be one the
//     login is a member of; otherwise it goes to its first membership by id (where a login of several gets the list
//     of its organizations). A login of one organization goes there, as before;
//   - basic auth with a password on other requests resolves only for a login of exactly one active organization (a
//     password names no organization; logins of several use session or API tokens);
//   - a tenant that isn't active, and everything else, resolves to Unresolved.
//
// The order follows the server's own authentication: the websocket token first, then basic auth, then the bearer
// token. Credentials of different tenants in one request make authentication fail, never cross tenants.
type Resolver struct {
	db        *sqlx.DB
	jwtSecret string
}

var _ tenant.Resolver = (*Resolver)(nil)

// NewResolver returns the resolver; db is the application connection, jwtSecret the API's JWT secret.
func NewResolver(db *sqlx.DB, jwtSecret string) *Resolver {
	return &Resolver{db: db, jwtSecret: jwtSecret}
}

// Resolve implements tenant.Resolver. It returns an error only when the database can't be read, also not a little later.
func (r *Resolver) Resolve(req *http.Request) (tenant.ID, error) {
	if tok := req.URL.Query().Get(webSocketAccessTokenParam); tok != "" {
		return r.fromToken(req, tok)
	}
	if user, pass, ok := req.BasicAuth(); ok {
		if prefix, _, err := authorization.Extract(pass); err == nil {
			id, found, err := r.fromAPIToken(req, user, prefix)
			if err != nil || found {
				return id, err
			}
		}
		if !isLogin(req) {
			// a password sent with each request names no organization: only a login of one organization may use it
			return r.fromSoleMembership(req, user)
		}
		return r.fromUsername(req, user, loginOrganization(req, ""))
	}
	if tok, ok := bearer.GetBearerToken(req); ok {
		if tid, ok := agentaccess.TokenTenant(tok); ok {
			if strings.TrimSuffix(req.URL.Path, "/") != routes.AgentMCPRoute {
				return Unresolved, nil
			}
			// an AI agent's token names its organization; the MCP endpoint checks the token in it
			return r.active(req, tid)
		}
		return r.fromToken(req, tok)
	}
	if req.Method == http.MethodPost && strings.TrimSuffix(req.URL.Path, "/") == loginPath {
		user, org, err := loginUsername(req)
		if err != nil || user == "" {
			return Unresolved, nil
		}
		return r.fromUsername(req, user, loginOrganization(req, org))
	}
	return Unresolved, nil
}

func (r *Resolver) fromToken(req *http.Request, tok string) (tenant.ID, error) {
	tc, err := bearer.ParseToken(tok, r.jwtSecret)
	if err != nil || tc.AppClaims.TenantID == "" {
		return Unresolved, nil
	}
	return r.active(req, tc.AppClaims.TenantID)
}

// fromAPIToken finds the active tenant of the API token prefix of username; found is false when there is none.
func (r *Resolver) fromAPIToken(req *http.Request, username, prefix string) (_ tenant.ID, found bool, _ error) {
	var id string
	err := r.get(req, &id,
		`SELECT k.tenant_id FROM api_token_logins k JOIN tenants t ON t.id = k.tenant_id
		 WHERE k.username = $1 AND k.prefix = $2 AND t.status = 'active' ORDER BY k.tenant_id LIMIT 1`, username, prefix)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("pgserver: resolve tenant: %w", err)
	}
	return tenant.ID(id), true, nil
}

// fromSoleMembership finds the active tenant of username when it is a member of exactly one active tenant.
func (r *Resolver) fromSoleMembership(req *http.Request, username string) (tenant.ID, error) {
	if username == "" {
		return Unresolved, nil
	}
	var ids []string
	err := r.sel(req, &ids,
		`SELECT l.tenant_id FROM user_logins l JOIN tenants t ON t.id = l.tenant_id
		 WHERE l.username = $1 AND t.status = 'active' ORDER BY l.tenant_id LIMIT 2`, username)
	if err != nil {
		return "", fmt.Errorf("pgserver: resolve tenant: %w", err)
	}
	if len(ids) != 1 {
		return Unresolved, nil
	}
	return tenant.ID(ids[0]), nil
}

// fromUsername finds the active tenant username logs in to: org if it names one (and the login is a member there),
// else its first by id (a login of several naming none gets the list of its organizations there).
func (r *Resolver) fromUsername(req *http.Request, username, org string) (tenant.ID, error) {
	if username == "" {
		return Unresolved, nil
	}
	var id string
	err := r.get(req, &id,
		`SELECT l.tenant_id FROM user_logins l JOIN tenants t ON t.id = l.tenant_id
		 WHERE l.username = $1 AND t.status = 'active' AND ($2 = '' OR l.tenant_id = $2)
		 ORDER BY l.tenant_id LIMIT 1`, username, org)
	if errors.Is(err, sql.ErrNoRows) {
		return Unresolved, nil
	}
	if err != nil {
		return "", fmt.Errorf("pgserver: resolve tenant: %w", err)
	}
	return tenant.ID(id), nil
}

func (r *Resolver) active(req *http.Request, id tenant.ID) (tenant.ID, error) {
	var status string
	err := r.get(req, &status, "SELECT status FROM tenants WHERE id = $1", string(id))
	if errors.Is(err, sql.ErrNoRows) {
		return Unresolved, nil
	}
	if err != nil {
		return "", fmt.Errorf("pgserver: resolve tenant: %w", err)
	}
	if status != "active" {
		return Unresolved, nil
	}
	return id, nil
}

func (r *Resolver) get(req *http.Request, dest any, query string, args ...any) error {
	return postgres.Repeat(req.Context(), func() error { return r.db.GetContext(req.Context(), dest, query, args...) })
}

// sel is get for a slice.
func (r *Resolver) sel(req *http.Request, dest any, query string, args ...any) error {
	return postgres.Repeat(req.Context(), func() error { return r.db.SelectContext(req.Context(), dest, query, args...) })
}

func isLogin(req *http.Request) bool { return strings.TrimSuffix(req.URL.Path, "/") == loginPath }

// loginOrganization is the organization a login request names: the "organization" query parameter, else the
// body's (fromBody). Other requests name none.
func loginOrganization(req *http.Request, fromBody string) string {
	if !isLogin(req) {
		return ""
	}
	if org := req.URL.Query().Get("organization"); org != "" {
		return org
	}
	return fromBody
}

// loginUsername reads the username and organization of a login request the way the login handler does (form or
// JSON body) and puts the body back unchanged for it.
func loginUsername(req *http.Request) (username, org string, _ error) {
	if req.Body == nil {
		return "", "", nil
	}
	head, err := io.ReadAll(io.LimitReader(req.Body, maxLoginBody))
	if err != nil {
		return "", "", err
	}
	req.Body = readCloser{Reader: io.MultiReader(bytes.NewReader(head), req.Body), Closer: req.Body}
	switch req.Header.Get("Content-Type") {
	case "application/x-www-form-urlencoded":
		v, err := url.ParseQuery(string(head))
		if err != nil {
			return "", "", err
		}
		return v.Get("username"), v.Get("organization"), nil
	case "application/json":
		var body struct {
			Username     string `json:"username"`
			Organization string `json:"organization"`
		}
		if err := json.Unmarshal(head, &body); err != nil {
			return "", "", err
		}
		return body.Username, body.Organization, nil
	}
	return "", "", nil
}

type readCloser struct {
	io.Reader
	io.Closer
}
