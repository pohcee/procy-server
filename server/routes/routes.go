package routes

const (
	ParamClientID         = "client_id"
	ParamClientAuthID     = "client_auth_id"
	ParamUserID           = "user_id"
	ParamSessionID        = "session_id"
	ParamDriveID          = "drive_id"
	ParamJobID            = "job_id"
	ParamGroupID          = "group_id"
	ParamTokenPrefix      = "prefix"
	ParamVaultValueID     = "vault_value_id"
	ParamScriptValueID    = "script_value_id"
	ParamCommandValueID   = "command_value_id"
	ParamEntryID          = "entry_id"
	ParamEntryVersion     = "version"
	ParamGraphName        = "graph_name"
	ParamTemplateID       = "template_id"
	ParamProblemID        = "problem_id"
	ParamNotificationID   = "notification_id"
	ParamSampleDataChoice = "sample_data_choice"
	ParamTransferID       = "transfer_id"
	ParamCredentialID     = "credential_id" //nolint:gosec // G101: a parameter name
	ParamSSHKeyID         = "ssh_key_id"

	AllRoutesPrefix             = "/api/v1"
	AuthRoutesPrefix            = "/auth"
	AuthProviderRoute           = "/provider"
	AuthSettingsRoute           = "/ext/settings"
	AuthDeviceSettingsRoute     = "/ext/settings/device"
	AlertingServiceRoutesPrefix = "/monitoring"
	ASRuleSetRoute              = "/rules"
	ASTemplatesRoute            = "/notification-templates"
	ASProblemsRoute             = "/problems"
	ASRunTestRulesRoute         = "/test"
	ASSampleDataRoute           = "/sample-data"
	TotPRoutes                  = "/me/totp-secret"
	Verify2FaRoute              = "/verify-2fa"
	FilesUploadRouteName        = "files"
	LibraryEntryWriteRouteName  = "library-entry-write"
	CredentialWriteRouteName    = "client-credential-write"
	PreferencesWriteRouteName   = "me-preferences-write"
	SSHKeyWriteRouteName        = "me-ssh-key-write"
	// Routes of session files: small requests with paths, and those whose body is a file
	SessionFilesRouteName        = "session-files"
	SessionFileUploadRouteName   = "session-file-upload"
	SessionFileDownloadRouteName = "session-file-download"
)

// AgentMCPRoute is the MCP endpoint of AI agents (agent access, server/agentaccess).
const AgentMCPRoute = AllRoutesPrefix + "/mcp"

// DeviceProfileWriteRouteName is the start of the names of the routes that write device profiles and device settings,
// which may name many devices and paths.
const DeviceProfileWriteRouteName = "device-profile-write"

// DirectConnectRouteName is the route that brings offers to a device: larger than other requests.
const DirectConnectRouteName = "direct-connect"
