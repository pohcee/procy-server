package chserver

import (
	"net/http"
	"strings"

	"github.com/gorilla/handlers"
	"github.com/gorilla/mux"
	"github.com/jpillora/requestlog"
	"github.com/rs/cors"

	rportplus "github.com/pohcee/procy-server/plus"
	"github.com/pohcee/procy-server/plus/capabilities/oauth"
	"github.com/pohcee/procy-server/server/api/middleware"
	"github.com/pohcee/procy-server/server/api/uploads"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/billing"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/security"
	"github.com/pohcee/procy-server/share/tenant"
)

// define which URL paths vue aka the frontend is using. Listed paths are rewritten to / aka returning index.html
// to make the vue.js history working.
var vueHistoryPaths = []string{
	"dashboard",
	"auth",
	"tunnels",
	"inventory",
	"documentation",
	"commands",
	"scripts",
	"settings",
	// the platform operators' console (/operator/...)
	"operator",
	// the confirmation page of a CLI sign-in (procy login)
	"cli-login",
	// a terminal on a device (/connect/<client id>), opened in a tab of its own
	"connect",
	// access requests, and one of them (/access-requests/<id>, the link in the approvers' email)
	"access-requests",
	// terminal recordings, and the replay of one (/recordings/<id>)
	"recordings",
	// AI agents and their tools (/agent-access?tab=...)
	"agent-access",
}

func (al *APIListener) initRouter() {
	r := mux.NewRouter()
	resolver := al.tenantResolver
	if resolver == nil {
		resolver = tenant.DefaultResolver{}
	}
	r.Use(tenant.Middleware(resolver, func(err error) { al.Errorf("a request got no answer: %v", err) }))
	r.Use(fileStreams)
	if al.meter != nil {
		r.Use(meterResponses(al.meter))
	}
	al.uploads = uploads.New(uploads.Options{
		Config:      al.config,
		Files:       al.filesAPI,
		Dispatcher:  al.dispatcher,
		AuditLog:    al.auditLog,
		Targets:     al.targets(),
		Groups:      al.clientGroupProvider,
		Access:      al.clientService,
		CurrentUser: al.getUserModelForAuth,
		Respond:     al.responder(),
		Upgrader:    &apiUpgrader,
		Logger:      al.Logger,
	})
	api := r.PathPrefix(routes.AllRoutesPrefix).Subrouter()

	secureAPI := api.NewRoute().Subrouter()
	if !al.insecureForTests {
		secureAPI.Use(al.wrapWithAuthMiddleware(false))
	}
	// the platform operators' tenant gets its own account routes and the operator API only
	systemGuard := operator.SystemTenantGuard(al.responder())
	secureAPI.Use(systemGuard)
	secureAPI.Use(al.billingReadOnly)
	var operatorRouter *mux.Router
	if al.operatorAPI != nil {
		operatorRouter = secureAPI.PathPrefix(operator.RoutePrefix).Subrouter()
		al.operatorAPI.Mount(operatorRouter)
	}
	secureAPI.HandleFunc("/status", al.handleGetStatus).Methods(http.MethodGet)
	if al.signupAPI != nil {
		al.signupAPI.MountOrganization(secureAPI, al.wrapAdminAccessMiddleware)
		al.signupAPI.MountAccount(secureAPI)
	}
	if al.usage != nil {
		secureAPI.Handle("/usage", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleGetUsage))).Methods(http.MethodGet)
	}
	if al.billing != nil && al.billing.Org != nil {
		secureAPI.Handle("/billing", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleGetBilling))).Methods(http.MethodGet)
		if al.billing.Plans != nil {
			secureAPI.Handle("/billing/plans", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleGetBillingPlans))).Methods(http.MethodGet)
		}
		secureAPI.Handle("/billing/periods", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleGetBillingPeriods))).Methods(http.MethodGet)
		secureAPI.Handle("/billing/spending-limit", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handlePutSpendingLimit))).Methods(http.MethodPut)
	}
	al.addBillingProviderRoutes(api, secureAPI, operatorRouter)
	secureAPI.HandleFunc("/me", al.handleGetMe).Methods(http.MethodGet)
	secureAPI.HandleFunc("/me", al.handleChangeMe).Methods(http.MethodPut)
	secureAPI.HandleFunc("/me/ip", al.handleGetIP).Methods(http.MethodGet)
	if al.preferences != nil {
		secureAPI.HandleFunc("/me/preferences", al.handleGetPreferences).Methods(http.MethodGet)
		secureAPI.HandleFunc("/me/preferences", al.handlePutPreferences).Methods(http.MethodPut).Name(routes.PreferencesWriteRouteName)
	}
	if al.memberships != nil {
		secureAPI.HandleFunc("/me/organizations", al.handleGetMyOrganizations).Methods(http.MethodGet)
		secureAPI.HandleFunc("/me/organization", al.handleGetMyOrganization).Methods(http.MethodGet)
		secureAPI.HandleFunc("/me/organization", al.handleSwitchOrganization).Methods(http.MethodPost)
		secureAPI.HandleFunc("/me/invitations", al.handleGetMyInvitations).Methods(http.MethodGet)
		secureAPI.HandleFunc("/me/invitations/{organization}", al.handleAcceptInvitation).Methods(http.MethodPost)
		secureAPI.HandleFunc("/me/invitations/{organization}", al.handleDeclineInvitation).Methods(http.MethodDelete)
	}

	if al.cliLogin != nil {
		// approving a CLI sign-in ("procy login") with the session of the web UI
		secureAPI.HandleFunc(cliLoginRoute+"/{user_code}", al.handleGetCLILogin).Methods(http.MethodGet)
		secureAPI.HandleFunc(cliLoginRoute+"/{user_code}/approve", al.handleApproveCLILogin).Methods(http.MethodPost)
		secureAPI.HandleFunc(cliLoginRoute+"/{user_code}/deny", al.handleDenyCLILogin).Methods(http.MethodPost)
	}

	secureAPI.HandleFunc("/me/token", al.handleTokenGone).Methods(http.MethodGet)
	secureAPI.HandleFunc("/me/token", al.handleTokenGone).Methods(http.MethodPost)
	secureAPI.HandleFunc("/me/token/{_}", al.handleTokenGone).Methods(http.MethodPut)
	secureAPI.HandleFunc("/me/token/{_}", al.handleTokenGone).Methods(http.MethodDelete)

	secureAPI.HandleFunc("/me/tokens", al.handleGetToken).Methods(http.MethodGet)
	secureAPI.HandleFunc("/me/tokens", al.handlePostToken).Methods(http.MethodPost)
	secureAPI.HandleFunc("/me/tokens/{prefix}", al.handlePutToken).Methods(http.MethodPut)
	secureAPI.HandleFunc("/me/tokens/{prefix}", al.handleDeleteToken).Methods(http.MethodDelete)

	secureAPI.HandleFunc("/clients", al.handleGetClients).Methods(http.MethodGet)
	clientDetails := secureAPI.PathPrefix("/clients/{client_id}").Subrouter()
	clientDetails.Use(al.wrapClientAccessMiddleware)
	clientDetails.HandleFunc("", al.handleGetClient).Methods(http.MethodGet)
	clientDetails.HandleFunc("", al.handleDeleteClient).Methods(http.MethodDelete)
	clientDetails.Handle("/acl", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handlePostClientACL))).Methods(http.MethodPost)
	// who can reach the device and why; anybody who can see it, each seeing what concerns them
	clientDetails.HandleFunc("/access", al.handleGetClientAccess).Methods(http.MethodGet)
	if al.clientMover != nil {
		clientDetails.Handle("/move", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleMoveClient))).Methods(http.MethodPost)
		if operatorRouter != nil {
			// behind the operator check of operatorRouter (operator.Handler.Mount)
			operatorRouter.HandleFunc("/organizations/{id}/clients/{"+routes.ParamClientID+"}/move", al.handleOperatorMoveClient).Methods(http.MethodPost)
		}
	}
	clientDetails.Handle("/scripts", al.permissionsMiddleware(users.PermissionCommands)(http.HandlerFunc(al.handleExecuteScript))).Methods(http.MethodPost)

	clientAttributes := clientDetails.PathPrefix("/attributes").Subrouter()
	clientAttributes.Use(al.withClient) // connected or not: the server keeps tags and labels
	clientAttributes.HandleFunc("", al.handleGetClientAttributes).Methods(http.MethodGet)
	clientAttributes.HandleFunc("", al.handleUpdateClientAttributes).Methods(http.MethodPut)

	clientCommands := clientDetails.PathPrefix("/commands").Subrouter()
	clientCommands.Use(al.permissionsMiddleware(users.PermissionCommands))
	clientCommands.HandleFunc("", al.handlePostCommand).Methods(http.MethodPost)
	clientCommands.HandleFunc("", al.handleGetCommands).Methods(http.MethodGet)
	clientCommands.HandleFunc("/{job_id}", al.handleGetCommand).Methods(http.MethodGet)

	clientTunnels := clientDetails.NewRoute().Subrouter()
	clientTunnels.Use(al.permissionsMiddleware(users.PermissionTunnels))
	clientTunnels.Handle("/tunnels", al.guardPublicPorts(al.transferGuard(http.HandlerFunc(al.handlePutClientTunnel)))).Methods(http.MethodPut)
	clientTunnels.HandleFunc("/tunnels/{tunnel_id}", al.handleDeleteClientTunnel).Methods(http.MethodDelete)
	clientTunnels.HandleFunc("/tunnels/{tunnel_id}/acl", al.handlePutClientTunnelACL).Methods(http.MethodPut)
	clientTunnels.HandleFunc("/stored-tunnels", al.handleGetStoredTunnels).Methods(http.MethodGet)
	clientTunnels.Handle("/stored-tunnels", al.guardPublicPorts(http.HandlerFunc(al.handlePostStoredTunnels))).Methods(http.MethodPost)
	clientTunnels.HandleFunc("/stored-tunnels/{tunnel_id}", al.handleDeleteStoredTunnel).Methods(http.MethodDelete)
	clientTunnels.Handle("/stored-tunnels/{tunnel_id}", al.guardPublicPorts(http.HandlerFunc(al.handlePutStoredTunnel))).Methods(http.MethodPut)

	if al.credentials != nil {
		al.addCredentialRoutes(secureAPI, clientDetails)
	}
	al.addDoorRoutes(secureAPI)
	al.addStorageRoutes(secureAPI, clientDetails)
	al.addBackupRoutes(secureAPI)
	al.addSharedStorageRoutes(secureAPI)

	clientMonitoring := clientDetails.NewRoute().Subrouter()
	clientMonitoring.Use(al.permissionsMiddleware(users.PermissionMonitoring))
	clientMonitoring.HandleFunc("/updates-status", al.handleRefreshUpdatesStatus).Methods(http.MethodPost)
	if al.config.Monitoring.Enabled {
		clientMonitoring.HandleFunc("/graph-metrics", al.handleGetClientGraphMetrics).Methods(http.MethodGet)
		clientMonitoring.HandleFunc("/graph-metrics/{"+routes.ParamGraphName+"}", al.handleGetClientGraphMetricsGraph).Methods(http.MethodGet)
		clientMonitoring.HandleFunc("/metrics", al.handleGetClientMetrics).Methods(http.MethodGet)
		clientMonitoring.HandleFunc("/mountpoints", al.handleGetClientMountpoints).Methods(http.MethodGet)
	} else {
		clientMonitoring.HandleFunc("/graph-metrics", al.handleMonitoringDisabled).Methods(http.MethodGet)
		clientMonitoring.HandleFunc("/graph-metrics/{"+routes.ParamGraphName+"}", al.handleMonitoringDisabled).Methods(http.MethodGet)
		clientMonitoring.HandleFunc("/metrics", al.handleMonitoringDisabled).Methods(http.MethodGet)
		clientMonitoring.HandleFunc("/mountpoints", al.handleMonitoringDisabled).Methods(http.MethodGet)
	}

	secureAPI.HandleFunc("/client-tags", al.handleGetClientTags).Methods(http.MethodGet)

	secureAPI.Handle("/tunnels", al.permissionsMiddleware(users.PermissionTunnels)(http.HandlerFunc(al.handleGetTunnels))).Methods(http.MethodGet)
	secureAPI.Handle("/auditlog", al.permissionsMiddleware(users.PermissionsAuditLog)(http.HandlerFunc(al.handleListAuditLog))).Methods(http.MethodGet)
	secureAPI.Handle("/auditlog/values", al.permissionsMiddleware(users.PermissionsAuditLog)(http.HandlerFunc(al.handleAuditLogValues))).Methods(http.MethodGet)
	if al.tunnelActivity != nil {
		secureAPI.Handle("/tunnel-activity", al.permissionsMiddleware(users.PermissionsAuditLog)(http.HandlerFunc(al.handleListTunnelActivity))).Methods(http.MethodGet)
		secureAPI.Handle("/tunnel-activity/summary", al.permissionsMiddleware(users.PermissionsAuditLog)(http.HandlerFunc(al.handleTunnelActivitySummary))).Methods(http.MethodGet)
		secureAPI.Handle("/tunnel-activity/values", al.permissionsMiddleware(users.PermissionsAuditLog)(http.HandlerFunc(al.handleTunnelActivityValues))).Methods(http.MethodGet)
	}
	secureAPI.Handle("/files", al.permissionsMiddleware(users.PermissionUploads)(al.transferGuard(http.HandlerFunc(al.uploads.HandleFileUploads)))).Methods(http.MethodPost).Name(routes.FilesUploadRouteName)

	secureAPI.HandleFunc("/client-groups", al.handleGetClientGroups).Methods(http.MethodGet)
	secureAPI.HandleFunc("/client-groups/{group_id}", al.handleGetClientGroup).Methods(http.MethodGet)

	adminOnly := secureAPI.NewRoute().Subrouter()
	adminOnly.Use(al.wrapAdminAccessMiddleware)
	al.addDeviceProfileRoutes(adminOnly, clientDetails)
	al.addAccessRequestRoutes(secureAPI, adminOnly)
	al.addAgentAccessRoutes(api, secureAPI, adminOnly, systemGuard)
	adminOnly.HandleFunc("/client-groups", al.handlePostClientGroups).Methods(http.MethodPost)
	adminOnly.HandleFunc("/client-groups/preview", al.handlePostClientGroupPreview).Methods(http.MethodPost)
	adminOnly.HandleFunc("/client-groups/{group_id}/clients", al.handlePostClientGroupClient).Methods(http.MethodPost)
	adminOnly.HandleFunc("/client-groups/{group_id}/clients/{"+routes.ParamClientID+"}", al.handleDeleteClientGroupClient).Methods(http.MethodDelete)
	adminOnly.HandleFunc("/client-groups/{group_id}", al.handlePutClientGroup).Methods(http.MethodPut)
	adminOnly.HandleFunc("/client-groups/{group_id}", al.handleDeleteClientGroup).Methods(http.MethodDelete)
	adminOnly.HandleFunc("/users", al.wrapStaticPassModeMiddleware(al.handleGetUsers)).Methods(http.MethodGet)
	adminOnly.HandleFunc("/users", al.wrapStaticPassModeMiddleware(al.wrapOperatorActing(al.handleChangeUser))).Methods(http.MethodPost)
	adminOnly.HandleFunc("/users/{user_id}", al.wrapStaticPassModeMiddleware(al.wrapOperatorActing(al.handleChangeUser))).Methods(http.MethodPut)
	adminOnly.HandleFunc("/users/{user_id}", al.wrapStaticPassModeMiddleware(al.wrapOperatorActing(al.handleDeleteUser))).Methods(http.MethodDelete)
	if al.sshKeys != nil {
		al.addSSHKeyRoutes(secureAPI, adminOnly)
	}
	if al.memberships != nil {
		adminOnly.HandleFunc("/organization/members", al.wrapOperatorActing(al.handleInviteMember)).Methods(http.MethodPost)
		adminOnly.HandleFunc("/organization/invitations", al.handleGetPendingInvitations).Methods(http.MethodGet)
		adminOnly.HandleFunc("/organization/invitations/{username}", al.handleWithdrawInvitation).Methods(http.MethodDelete)
	}
	adminOnly.HandleFunc("/users/{user_id}/totp-secret", al.wrapStaticPassModeMiddleware(
		al.wrapTotPEnabledMiddleware(al.wrapOperatorActing(al.handleDeleteUsersTotP)),
	)).Methods(http.MethodDelete)

	if al.signInPolicies != nil {
		adminOnly.HandleFunc("/organization/sign-in", al.handleGetOrganizationSignIn).Methods(http.MethodGet)
		adminOnly.HandleFunc("/organization/sign-in", al.handlePutOrganizationSignIn).Methods(http.MethodPut)
		secureAPI.HandleFunc("/me/sign-in", al.handlePutMeSignIn).Methods(http.MethodPut)
	}
	al.addOrganizationLanguageRoutes(adminOnly)
	al.addDirectRoutes(api, secureAPI, adminOnly, clientDetails)
	al.addRecordingRoutes(secureAPI, adminOnly)
	al.addFeatureRoutes(secureAPI, adminOnly, operatorRouter)
	if al.publicPorts != nil {
		secureAPI.HandleFunc("/organization/public-ports", al.handleGetPublicPorts).Methods(http.MethodGet)
		adminOnly.HandleFunc("/organization/public-ports/impact", al.handleGetPublicPortsImpact).Methods(http.MethodGet)
		adminOnly.HandleFunc("/organization/public-ports", al.handlePutPublicPorts).Methods(http.MethodPut)
	}
	if al.oidcLogin != nil {
		adminOnly.HandleFunc("/users/{user_id}/oidc-identity", al.wrapOperatorActing(al.handleDeleteUserOIDCIdentity)).Methods(http.MethodDelete)
		adminOnly.HandleFunc("/users/{user_id}/oidc-identities", al.handleGetUserOIDCIdentities).Methods(http.MethodGet)
		secureAPI.HandleFunc("/me/oidc-identities", al.handleGetMeOIDCIdentities).Methods(http.MethodGet)
		secureAPI.HandleFunc("/me/password", al.handleDeleteMyPassword).Methods(http.MethodDelete)
		secureAPI.HandleFunc("/me/oidc-connect", al.handlePostMeOIDCConnect).Methods(http.MethodPost)
		secureAPI.HandleFunc("/me/oidc-connect/pending", al.handlePostMeOIDCConnectPending).Methods(http.MethodPost)
		secureAPI.HandleFunc("/me/oidc-connect/finish", al.handlePostMeOIDCConnectFinish).Methods(http.MethodPost)
	}
	if al.signInPolicies != nil {
		// service accounts' API tokens (api_handler_service_accounts.go)
		adminOnly.HandleFunc("/users/{user_id}/tokens", al.handleGetToken).Methods(http.MethodGet)
		adminOnly.HandleFunc("/users/{user_id}/tokens", al.wrapOperatorActing(al.handlePostToken)).Methods(http.MethodPost)
		adminOnly.HandleFunc("/users/{user_id}/tokens/{prefix}", al.wrapOperatorActing(al.handlePutToken)).Methods(http.MethodPut)
		adminOnly.HandleFunc("/users/{user_id}/tokens/{prefix}", al.wrapOperatorActing(al.handleDeleteToken)).Methods(http.MethodDelete)
	}
	adminOnly.HandleFunc("/users/{user_id}/sessions", al.handleGetUserAPISessions).Methods(http.MethodGet)
	adminOnly.HandleFunc("/users/{user_id}/sessions", al.handleDeleteAllUserAPISessions).Methods(http.MethodDelete)
	adminOnly.HandleFunc("/users/{user_id}/sessions/{session_id}", al.handleDeleteUserAPISession).Methods(http.MethodDelete)

	adminOnly.HandleFunc("/user-groups", al.handleListUserGroups).Methods(http.MethodGet)
	adminOnly.HandleFunc("/user-groups/{group_name}", al.wrapStaticPassModeMiddleware(al.handleGetUserGroup)).Methods(http.MethodGet)
	adminOnly.HandleFunc("/user-groups/{group_name}", al.wrapStaticPassModeMiddleware(al.wrapOperatorActing(al.handleUpdateUserGroup))).Methods(http.MethodPut)
	adminOnly.HandleFunc("/user-groups/{group_name}", al.wrapStaticPassModeMiddleware(al.wrapOperatorActing(al.handleDeleteUserGroup))).Methods(http.MethodDelete)
	adminOnly.HandleFunc("/user-groups/{group_name}/access", al.wrapStaticPassModeMiddleware(al.handleGetUserGroupAccess)).Methods(http.MethodGet)
	adminOnly.HandleFunc("/user-groups/{group_name}/members", al.wrapStaticPassModeMiddleware(al.wrapOperatorActing(al.handlePutUserGroupMembers))).Methods(http.MethodPut)
	adminOnly.HandleFunc("/user-groups/{group_name}/client-groups", al.wrapStaticPassModeMiddleware(al.wrapOperatorActing(al.handlePutUserGroupClientGroups))).Methods(http.MethodPut)

	adminOnly.HandleFunc("/clients-auth", al.handleGetClientsAuth).Methods(http.MethodGet)
	adminOnly.HandleFunc("/clients-auth/{client_auth_id}", al.handleGetClientAuth).Methods(http.MethodGet)
	adminOnly.HandleFunc("/clients-auth", al.handlePostClientsAuth).Methods(http.MethodPost)
	adminOnly.HandleFunc("/clients-auth/{client_auth_id}", al.handleDeleteClientAuth).Methods(http.MethodDelete)
	adminOnly.HandleFunc("/clients-auth/{client_auth_id}/password", al.handlePostClientAuthPassword).Methods(http.MethodPost)

	adminOnly.HandleFunc("/notification-logs", al.handleGetNotifications).Methods(http.MethodGet)
	adminOnly.HandleFunc("/notification-logs/{notification_id}", al.handleGetNotificationDetails).Methods(http.MethodGet)

	commands := secureAPI.NewRoute().Subrouter()
	commands.Use(al.permissionsMiddleware(users.PermissionCommands))
	commands.HandleFunc("/commands", al.handlePostMultiClientCommand).Methods(http.MethodPost)
	commands.HandleFunc("/commands", al.handleGetMultiClientCommands).Methods(http.MethodGet)
	commands.HandleFunc("/commands/{job_id}", al.handleGetMultiClientCommand).Methods(http.MethodGet)
	commands.HandleFunc("/commands/{job_id}/jobs", al.handleGetMultiClientCommandJobs).Methods(http.MethodGet)
	commands.HandleFunc("/library/commands", al.handleListCommands).Methods(http.MethodGet)
	commands.HandleFunc("/library/commands", al.handleCommandCreate).Methods(http.MethodPost)
	commands.HandleFunc("/library/commands/{"+routes.ParamCommandValueID+"}", al.handleCommandUpdate).Methods(http.MethodPut)
	commands.HandleFunc("/library/commands/{"+routes.ParamCommandValueID+"}", al.handleReadCommand).Methods(http.MethodGet)
	commands.HandleFunc("/library/commands/{"+routes.ParamCommandValueID+"}", al.handleDeleteCommand).Methods(http.MethodDelete)
	al.addLibraryEntriesRoutes(commands)

	scripts := secureAPI.NewRoute().Subrouter()
	scripts.Use(al.permissionsMiddleware(users.PermissionCommands))
	scripts.HandleFunc("/library/scripts", al.handleListScripts).Methods(http.MethodGet)
	scripts.HandleFunc("/library/scripts", al.handleScriptCreate).Methods(http.MethodPost)
	scripts.HandleFunc("/library/scripts/{"+routes.ParamScriptValueID+"}", al.handleScriptUpdate).Methods(http.MethodPut)
	scripts.HandleFunc("/library/scripts/{"+routes.ParamScriptValueID+"}", al.handleReadScript).Methods(http.MethodGet)
	scripts.HandleFunc("/library/scripts/{"+routes.ParamScriptValueID+"}", al.handleDeleteScript).Methods(http.MethodDelete)
	scripts.HandleFunc("/scripts", al.handlePostMultiClientScript).Methods(http.MethodPost)

	vault := secureAPI.NewRoute().Subrouter()
	vault.Use(al.permissionsMiddleware(users.PermissionVault))
	vault.HandleFunc("/vault-admin", al.handleGetVaultStatus).Methods(http.MethodGet)
	vault.Handle("/vault-admin/sesame", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleVaultUnlock))).Methods(http.MethodPost)
	vault.Handle("/vault-admin/init", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleVaultInit))).Methods(http.MethodPost)
	vault.Handle("/vault-admin/sesame", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleVaultLock))).Methods(http.MethodDelete)
	vault.HandleFunc("/vault", al.handleListVaultValues).Methods(http.MethodGet)
	vault.HandleFunc("/vault", al.handleVaultStoreValue).Methods(http.MethodPost)
	vault.HandleFunc("/vault/{"+routes.ParamVaultValueID+"}", al.handleReadVaultValue).Methods(http.MethodGet)
	vault.HandleFunc("/vault/{"+routes.ParamVaultValueID+"}", al.handleVaultStoreValue).Methods(http.MethodPut)
	vault.HandleFunc("/vault/{"+routes.ParamVaultValueID+"}", al.handleVaultDeleteValue).Methods(http.MethodDelete)

	schedules := secureAPI.PathPrefix("/schedules").Subrouter()
	schedules.Use(al.permissionsMiddleware(users.PermissionScheduler))
	schedules.HandleFunc("", al.handleListSchedules).Methods(http.MethodGet)
	schedules.HandleFunc("", al.handlePostSchedules).Methods(http.MethodPost)
	schedules.HandleFunc("/{schedule_id}", al.handleGetSchedule).Methods(http.MethodGet)
	schedules.HandleFunc("/{schedule_id}", al.handleUpdateSchedule).Methods(http.MethodPut)
	schedules.HandleFunc("/{schedule_id}", al.handleDeleteSchedule).Methods(http.MethodDelete)

	secureAPI.HandleFunc(routes.TotPRoutes, al.wrapTotPEnabledMiddleware(al.handleGetTotP)).Methods(http.MethodGet)
	secureAPI.HandleFunc(routes.TotPRoutes, al.wrapTotPEnabledMiddleware(al.handlePostTotP)).Methods(http.MethodPost)
	secureAPI.HandleFunc(routes.TotPRoutes, al.wrapTotPEnabledMiddleware(al.handleDeleteTotP)).Methods(http.MethodDelete)

	// all routes defined below do not have authorization middleware, auth is done in each handler separately
	api.HandleFunc("/login", al.handleGetLogin).Methods(http.MethodGet)
	api.HandleFunc("/login", al.handlePostLogin).Methods(http.MethodPost)
	api.HandleFunc("/logout", al.handleDeleteLogout).Methods(http.MethodDelete)
	if al.oidcLogin != nil {
		api.HandleFunc(oidcRoutePrefix+"/login", al.handleOIDCLogin).Methods(http.MethodGet)
		api.HandleFunc(oidcRoutePrefix+"/callback", al.handleOIDCCallback).Methods(http.MethodGet)
		api.HandleFunc(oidcRoutePrefix+"/token", al.handleOIDCToken).Methods(http.MethodPost)
		api.HandleFunc(oidcRoutePrefix+"/admin-consent", al.handleOIDCAdminConsent).Methods(http.MethodGet)
		// confirming an address the provider doesn't vouch for (api_handler_oidc_confirm.go)
		api.HandleFunc(oidcRoutePrefix+"/confirm", al.handleOIDCConfirm).Methods(http.MethodPost)
		api.HandleFunc(oidcRoutePrefix+"/confirm/email", al.handleOIDCConfirmEmail).Methods(http.MethodPost)
		api.HandleFunc(oidcRoutePrefix+"/confirm/info", al.handleOIDCConfirmInfo).Methods(http.MethodPost)
	}
	if al.cliLogin != nil {
		api.HandleFunc(cliLoginRoute, al.handleCLILoginStart).Methods(http.MethodPost)
		api.HandleFunc(cliLoginRoute+"/token", al.handleCLILoginToken).Methods(http.MethodPost)
	}
	if al.signupAPI != nil {
		al.signupAPI.MountPublic(api)
		if al.oidcLogin != nil {
			api.HandleFunc(oidcRoutePrefix+"/signup", al.handleOIDCSignup).Methods(http.MethodGet)
		}
	}
	if al.billing != nil && al.billing.Plans != nil {
		// the plan catalog for the public home page (no provider ids)
		api.HandleFunc("/plans", al.handleGetBillingPlans).Methods(http.MethodGet)
	}
	api.Handle(routes.Verify2FaRoute, al.wrapWithAuthMiddleware(true)(al.handlePostVerify2FAToken())).Methods(http.MethodPost)

	// web sockets
	// common auth middleware is not used due to JS issue https://stackoverflow.com/questions/22383089/is-it-possible-to-use-bearer-authentication-for-websocket-upgrade-requests
	api.HandleFunc("/ws/commands", al.wsAuth(systemGuard(al.billingReadOnly(al.permissionsMiddleware(users.PermissionCommands)(http.HandlerFunc(al.handleCommandsWS)))))).Methods(http.MethodGet)
	api.HandleFunc("/ws/library-entries", al.wsAuth(systemGuard(al.billingReadOnly(al.permissionsMiddleware(users.PermissionCommands)(http.HandlerFunc(al.handleLibraryEntriesWS)))))).Methods(http.MethodGet)
	api.HandleFunc("/ws/scripts", al.wsAuth(systemGuard(al.billingReadOnly(al.permissionsMiddleware(users.PermissionCommands)(http.HandlerFunc(al.handleScriptsWS)))))).Methods(http.MethodGet)
	api.HandleFunc("/ws/uploads", al.wsAuth(systemGuard(al.billingReadOnly(al.permissionsMiddleware(users.PermissionUploads)(http.HandlerFunc(al.uploads.HandleUploadsWS)))))).Methods(http.MethodGet)
	if al.direct != nil && al.direct.service != nil {
		api.HandleFunc("/ws/clients/{"+routes.ParamClientID+"}/direct/test", al.wsAuth(systemGuard(al.billingReadOnly(al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleDirectTestWS)))))).Methods(http.MethodGet)
	}
	if al.remoteSessions != nil {
		api.HandleFunc("/ws/remote-sessions", al.wsAuth(systemGuard(al.billingReadOnly(al.permissionsMiddleware(users.PermissionTunnels)(al.transferGuard(http.HandlerFunc(al.handleRemoteSessionsWS))))))).Methods(http.MethodGet)
	}

	al.addConnectRoutes(api, systemGuard)

	if al.remoteSessions != nil {
		al.addSessionFilesRoutes(api, secureAPI, systemGuard)
		al.addDriveRoutes(secureAPI, clientDetails)
	}

	if al.config.API.EnableWsTestEndpoints {
		api.HandleFunc("/test/commands/ui", al.wsCommands)
		api.HandleFunc("/test/scripts/ui", al.wsScripts)
		api.HandleFunc("/test/uploads/ui", al.wsUploads)
	}

	if al.bannedIPs != nil {
		api.Use(security.RejectBannedIPs(al.bannedIPs))
	}

	// add max bytes middleware
	al.applyMaxBytes(api)

	plusRouter := api.PathPrefix("/plus").Subrouter()
	plusRouter.HandleFunc("/status", al.handlePlusStatus).Methods(http.MethodGet)

	authRouter := api.PathPrefix(routes.AuthRoutesPrefix).Subrouter()
	authRouter.HandleFunc(routes.AuthProviderRoute, al.handleGetAuthProvider).Methods(http.MethodGet)
	authRouter.HandleFunc(routes.AuthSettingsRoute, al.handleGetAuthSettings).Methods(http.MethodGet)
	authRouter.HandleFunc(routes.AuthDeviceSettingsRoute, al.handleGetAuthDeviceSettings).Methods(http.MethodGet)

	if rportplus.IsPlusEnabled(al.config.PlusConfig) {
		secureASRouter := secureAPI.PathPrefix(routes.AlertingServiceRoutesPrefix).Subrouter()

		secureASRouter.Handle(routes.ASRuleSetRoute, al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleGetRuleSet))).Methods(http.MethodGet)
		secureASRouter.Handle(routes.ASRuleSetRoute, al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleDeleteRuleSet))).Methods(http.MethodDelete)

		secureASRouter.Handle(routes.ASRuleSetRoute, al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleSaveRuleSet))).Methods(http.MethodPut)

		secureASRouter.Handle(routes.ASProblemsRoute+"/{"+routes.ParamProblemID+"}", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleGetProblem))).Methods(http.MethodGet)
		secureASRouter.Handle(routes.ASProblemsRoute, al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleGetLatestProblems))).Methods(http.MethodGet)

		secureASRouter.Handle(routes.ASProblemsRoute+"/{"+routes.ParamProblemID+"}", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleUpdateProblem))).Methods(http.MethodPut)

		secureASRouter.Handle(routes.ASTemplatesRoute, al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleGetAllTemplates))).Methods(http.MethodGet)
		secureASRouter.Handle(routes.ASTemplatesRoute+"/{"+routes.ParamTemplateID+"}",
			al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleGetTemplate))).Methods(http.MethodGet)
		secureASRouter.Handle(routes.ASTemplatesRoute+"/{"+routes.ParamTemplateID+"}",
			al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleDeleteTemplate))).Methods(http.MethodDelete)

		secureASRouter.Handle(routes.ASTemplatesRoute, al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleSaveTemplate))).Methods(http.MethodPost)
		secureASRouter.Handle(routes.ASTemplatesRoute+"/{"+routes.ParamTemplateID+"}", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleSaveTemplate))).Methods(http.MethodPut)

		secureASRouter.Handle(routes.ASRuleSetRoute+routes.ASRunTestRulesRoute, al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleTestRules))).Methods(http.MethodPut)
		secureASRouter.Handle(routes.ASRuleSetRoute+routes.ASSampleDataRoute+"/{"+routes.ParamSampleDataChoice+"}", al.wrapAdminAccessMiddleware(http.HandlerFunc(al.handleGetSampleData))).Methods(http.MethodGet)
	}

	if rportplus.IsPlusOAuthEnabled(al.config.PlusConfig) {
		api.HandleFunc(oauth.DefaultLoginURI, al.handleOAuthAuthorizationCode).Methods(http.MethodGet)
		api.HandleFunc(oauth.DefaultDeviceLoginURI, al.handleGetDeviceAuth).Methods(http.MethodGet)
	}

	al.registerPairingRoutes(r)

	docRoot := al.config.API.DocRoot
	if docRoot != "" {
		// Start a http file server with proper Vue.js HTML5 history mode (aka rewrite to /) for the following paths
		r.PathPrefix("/").Handler(middleware.Rewrite404ForVueJs(middleware.KeepContentEncoding(http.FileServer(http.Dir(docRoot))), vueHistoryPaths))
	}

	if al.requestLogOptions != nil {
		r.Use(exceptDirect(func(next http.Handler) http.Handler { return requestlog.WrapWith(next, *al.requestLogOptions) }))
	}
	if al.accessLogFile != nil {
		r.Use(exceptDirect(func(next http.Handler) http.Handler {
			return redactForAccessLog(handlers.CombinedLoggingHandler(al.accessLogFile, next))
		}))
	}

	if len(al.config.API.CORS) > 0 {
		r.Use(exceptDirect(cors.New(cors.Options{
			AllowedOrigins:   al.config.API.CORS,
			AllowCredentials: true,
			AllowedMethods: []string{
				http.MethodHead,
				http.MethodGet,
				http.MethodPost,
				http.MethodPut,
				http.MethodDelete,
			},
			AllowedHeaders: []string{"Authorization", "Content-Type", filesTokenHeader},
		}).Handler))

		// gorilla/mux only applies r.Use() middlewares to matched routes. None of the routes above
		// are registered for OPTIONS, so without this catch-all, preflight requests 404 before the
		// CORS middleware above ever gets a chance to answer them.
		r.Methods(http.MethodOptions).PathPrefix("/").HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	}

	r.Use(handlers.CompressHandler)
	r.Use(handlers.RecoveryHandler(
		handlers.PrintRecoveryStack(true),
		handlers.RecoveryLogger(middleware.NewRecoveryLogger(al.Logger)),
	))

	al.router = r
}

// applyMaxBytes limits the request body of every route of r. File uploads,
// session files, library entry writes, credentials, SSH keys and preferences have their own limits, all other routes use
// api.max_request_bytes.
func (al *APIListener) applyMaxBytes(r *mux.Router) {
	_ = r.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		name := route.GetName()
		switch {
		case name == billing.WebhookRouteName:
			// provider events (Stripe: invoices with many lines) are larger than API requests
			route.HandlerFunc(middleware.MaxBytes(route.GetHandler(), billing.MaxWebhookBody))
		case name == routes.DirectConnectRouteName:
			route.HandlerFunc(middleware.MaxBytes(route.GetHandler(), introduce.MaxRequest))
		case name == routes.SessionFileUploadRouteName:
			// as large as was prepared; it isn't kept here
		case name == routes.SessionFilesRouteName:
			route.HandlerFunc(middleware.MaxBytes(route.GetHandler(), max(al.config.API.MaxRequestBytes, maxSessionFilesRequest)))
		case name == routes.FilesUploadRouteName:
			route.HandlerFunc(middleware.MaxBytes(route.GetHandler(), al.config.API.MaxFilePushSize))
		case strings.HasPrefix(name, routes.LibraryEntryWriteRouteName):
			limit := al.config.API.MaxRequestBytesLibrary
			if limit <= 0 {
				limit = al.config.API.MaxRequestBytes
			}
			route.HandlerFunc(middleware.MaxBytes(route.GetHandler(), limit))
		case strings.HasPrefix(name, routes.CredentialWriteRouteName):
			// a private key is larger than other requests
			route.HandlerFunc(middleware.MaxBytes(route.GetHandler(), max(al.config.API.MaxRequestBytes, credentials.MaxInputBytes)))
		case strings.HasPrefix(name, routes.DeviceProfileWriteRouteName):
			route.HandlerFunc(middleware.MaxBytes(route.GetHandler(), max(al.config.API.MaxRequestBytes, maxDeviceProfileRequest)))
		case name == routes.SSHKeyWriteRouteName:
			route.HandlerFunc(middleware.MaxBytes(route.GetHandler(), max(al.config.API.MaxRequestBytes, credentials.MaxInputBytes)))
		case name == routes.PreferencesWriteRouteName:
			route.HandlerFunc(middleware.MaxBytes(route.GetHandler(), max(al.config.API.MaxRequestBytes, maxPreferencesRequest)))
		default:
			route.HandlerFunc(middleware.MaxBytes(route.GetHandler(), al.config.API.MaxRequestBytes))
		}
		return nil
	})
}
