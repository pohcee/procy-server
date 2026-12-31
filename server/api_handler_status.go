package chserver

import (
	"net/http"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/capabilities"
	chshare "github.com/pohcee/procy-server/share"
)

func (al *APIListener) handleGetStatus(w http.ResponseWriter, req *http.Request) {
	countActive := al.clientService.CountActive(req.Context())

	countDisconnected, err := al.clientService.CountDisconnected(req.Context())
	if err != nil {
		al.jsonErrorResponse(w, http.StatusInternalServerError, err)
		return
	}

	var twoFADelivery string
	if al.twoFASrv.MsgSrv != nil {
		twoFADelivery = al.twoFASrv.MsgSrv.DeliveryMethod()
	} else if al.config.API.TotPEnabled {
		twoFADelivery = "totp_authenticator_app"
	}

	response := api.NewSuccessPayload(map[string]interface{}{
		"version":                   chshare.BuildVersion,
		"clients_connected":         countActive,
		"clients_disconnected":      countDisconnected,
		"fingerprint":               al.fingerprint,
		"connect_url":               al.config.Server.URL,
		"pairing_url":               al.pairingURL(req),
		"pairing_builtin":           al.config.Pairing.Enabled,
		"latest_client_version":     al.latestClientVersion(),
		"clients_auth_source":       al.clientAuthProvider.Source(),
		"clients_auth_mode":         al.getClientsAuthMode(),
		"users_auth_source":         al.userService.GetProviderType(),
		"group_permissions_enabled": al.userService.SupportsGroupPermissions(),
		"two_fa_enabled":            al.config.API.IsTwoFAOn() || al.config.API.TotPEnabled,
		"two_fa_delivery_method":    twoFADelivery,
		"auditlog":                  al.auditLog.Status(),
		"auth_header":               al.config.API.AuthHeader != "",
		"tunnel_host":               al.config.Server.InternalTunnelProxyConfig.Host,
		"tunnel_proxy_enabled":      al.config.Server.InternalTunnelProxyConfig.Enabled,
		"caddy_integration_enabled": al.config.Caddy.Enabled,
		"excluded_ports":            al.config.Server.ExcludedPortsRaw,
		"used_ports":                al.config.Server.UsedPortsRaw,
		"monitoring_enabled":        al.config.Monitoring.Enabled,
		"password_min_length":       al.config.API.PasswordMinLength,
		"capabilities":              al.requestCapabilities(req),
		"oidc_enabled":              al.oidcLogin != nil,
	})

	al.writeJSONResponse(w, http.StatusOK, response)
}

// requestCapabilities returns statusCapabilities with those that depend on the requesting user.
func (al *APIListener) requestCapabilities(req *http.Request) capabilities.Capabilities {
	c := al.statusCapabilities()
	c.RemoteDesktop = al.guacd != nil && al.guacd.Available(req.Context())
	c.SSHKeys = c.SSHKeys && !al.inSystemTenant(req.Context())
	c.SSHKeySigning = c.SSHKeySigning && c.SSHKeys
	c.SessionRecording = c.SessionRecording && !al.inSystemTenant(req.Context())
	c.Operator = al.operatorAPI != nil && al.operatorAPI.IsOperator(req.Context())
	c.Features = al.features != nil && (c.Operator || !al.inSystemTenant(req.Context()))
	c.OperatorMembers = c.Operator
	c.OperatorChangeEmails = c.Operator && al.operatorAccess != nil && al.operatorAccess.mailReady
	return c
}

// statusCapabilities returns the capabilities reported by the status endpoint.
func (al *APIListener) statusCapabilities() capabilities.Capabilities {
	c := capabilities.FromConfig(al.config)
	// a vault key provider that is not the passphrase needs no passphrase screens
	c.VaultPassphrase = al.vaultManager == nil || al.vaultManager.UsesPassphrase()
	// usage metering (Postgres with [metering] enabled)
	c.Usage = al.usage != nil
	// self-service signup (Postgres with [signup] enabled)
	c.Signup = al.signupAPI != nil
	// billing plans and limits (Postgres with [billing] enabled)
	c.Billing = al.billing != nil
	c.Organizations = al.memberships != nil
	// tunnel activity (GET /tunnel-activity), wherever a reader is configured
	c.TunnelActivity = al.tunnelActivity != nil
	// credentials of clients, wherever the storage keeps them
	c.Credentials = al.credentials != nil
	c.BrowserTerminal = al.remoteSessions != nil
	c.SSHKeys = al.sshKeys != nil
	c.SSHKeySigning = c.SSHKeys
	c.SessionFiles = al.remoteSessions != nil
	c.Drives = al.remoteSessions != nil && !al.config.Drives.Disabled
	c.Storage = al.storage != nil
	c.Backups = al.storage != nil && al.storage.backups != nil
	if c.Storage {
		c.StorageProcyAccount = al.storage.service.ProcyEmail()
	}
	c.SharedStorage = al.shared != nil
	// also where this server doesn't record, or can't: the settings say so (server_records, problem), an administrator
	// can still change them, and recordings made before are replayed
	c.SessionRecording = al.recordings != nil
	c.AccessRequests = al.accessRequests != nil
	c.OIDCIdentities = al.oidcLogin != nil
	c.RecordedTerminalAccess = al.accessRequests != nil
	c.RecordedDesktopAccess = al.accessRequests != nil
	c.AgentAccess = al.agentAccess != nil
	c.DoorMembers = al.doors != nil
	c.DoorsFromServer = al.doors != nil
	c.DeviceProfiles = al.deviceProfiles != nil
	c.ProfileTunnels = al.deviceProfiles != nil && al.deviceProfiles.TunnelsOn()
	c.ProfileStorage = al.deviceProfiles != nil && al.deviceProfiles.StorageOn()
	c.DirectConnections = al.direct != nil && al.direct.service != nil
	c.FilterValues = true
	if al.capabilitiesOverride != nil {
		c = al.capabilitiesOverride(c)
	}
	return c
}
