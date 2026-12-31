package auditlog

const (
	ActionCreate       = "create"
	ActionDelete       = "delete"
	ActionUndelete     = "undelete"
	ActionRestore      = "restore"
	ActionUpdate       = "update"
	ActionRun          = "run"
	ActionExecuteStart = "execute.start"
	ActionExecuteDone  = "execute.done"
	ActionSuccess      = "success"
	ActionFailed       = "failed"
	// ActionMove: a client moved to another organization (both organizations' audit logs record it)
	ActionMove = "move"
	// ActionReveal: the password of a credential was shown
	ActionReveal = "reveal"
	// ActionConvert: the ssh-user and ssh-pass vault entries of a client became a credential
	ActionConvert = "convert"
	// ActionStart and ActionEnd: a browser terminal was opened, and ended
	ActionStart = "start"
	ActionEnd   = "end"
	// ActionUse: an SSH key of a user signed in to a client
	ActionUse = "use"
	// ActionAuthorize: an SSH key of a user was added to the authorized keys of a client
	ActionAuthorize = "authorize"
	// ActionUpload, ActionDownload and ActionRename: files of a client, in a browser terminal
	ActionUpload   = "upload"
	ActionDownload = "download"
	ActionRename   = "rename"
	// ActionChange: files on a drive were changed, some at a time
	ActionChange = "change"
	// ActionView is the replay of a recording.
	ActionView = "view"
	// ActionPause, ActionResume and ActionContinue: a copy to cloud storage was paused, resumed, or let go on after
	// it was held (it would have deleted too much); ActionCheck: the access of a storage location was checked
	ActionPause    = "pause"
	ActionResume   = "resume"
	ActionContinue = "continue"
	ActionCheck    = "check"
	// ActionDisconnect: an administrator ended someone else's session (shared storage)
	ActionDisconnect = "disconnect"
)

const (
	ApplicationAuthUser        = "auth.user"
	ApplicationAuthUserMe      = "auth.user.me"
	ApplicationAuthUserMeToken = "auth.user.me.token" //nolint:gosec
	// ApplicationAuthUserToken: an administrator's change of a service account's API tokens.
	ApplicationAuthUserToken   = "auth.user.token" //nolint:gosec
	ApplicationAuthUserTotP    = "auth.user.totp"
	ApplicationAuthUserGroup   = "auth.user.group"
	ApplicationAuthAPISession  = "auth.api.session"
	ApplicationAuthAPISessions = "auth.api.sessions"
	ApplicationClient          = "client"
	ApplicationClientACL       = "client.acl"
	// ApplicationClientAttributes: the tags and labels of a client, kept by the server, were changed
	ApplicationClientAttributes = "client.attributes"
	ApplicationClientAuth       = "client.auth"
	ApplicationClientCredential = "client.credential" //nolint:gosec
	// ApplicationClientDoor: a tunnel between two devices (server/doors)
	ApplicationClientDoor  = "client.door"
	ApplicationClientGroup = "client.group"
	// ApplicationClientProfile and ApplicationClientSettings: a device profile, a device's own settings
	// (server/deviceprofiles)
	ApplicationClientProfile  = "client.profile"
	ApplicationClientSettings = "client.settings"
	// ApplicationClientRemoteSession: a terminal on a client, opened in the browser
	ApplicationClientRemoteSession = "client.remote_session"
	// ApplicationClientStorageCopy and ApplicationClientStorageDrive: a copy of a folder of a client to cloud storage,
	// a cloud drive on a client; ApplicationStorageLocation: a storage location (server/cloudstorage)
	ApplicationClientStorageCopy  = "client.storage.copy"
	ApplicationClientStorageDrive = "client.storage.drive"
	ApplicationStorageLocation    = "storage.location"
	// ApplicationStorageBackup and ApplicationStorageBackupSet: a backup of a client, a set of it the server deleted
	ApplicationStorageBackup    = "storage.backup"
	ApplicationStorageBackupSet = "storage.backup.set"
	// ApplicationSharedStorage, ApplicationSharedStorageRules, ApplicationSharedStorageSession and
	// ApplicationSharedStorageFile: an organization's shared storage (server/sharedstorage), its rules, a person's
	// drive of it, a deleted file of it brought back
	ApplicationSharedStorage        = "storage.shared"
	ApplicationSharedStorageRules   = "storage.shared.rules"
	ApplicationSharedStorageSession = "storage.shared.session"
	ApplicationSharedStorageFile    = "storage.shared.file"
	// ApplicationClientDrive: a folder of a client, opened as a drive on the computer of a user
	ApplicationClientDrive = "client.drive"
	// ApplicationClientFile: a file or folder of a client, in the files panel of a browser terminal
	ApplicationClientFile     = "client.file"
	ApplicationClientTunnel   = "client.tunnel"
	ApplicationClientCommand  = "client.command"
	ApplicationClientScript   = "client.script"
	ApplicationLibraryCommand = "library.command"
	ApplicationLibraryScript  = "library.script"
	ApplicationLibraryEntry   = "library.entry"
	ApplicationVault          = "vault"
	ApplicationSchedule       = "schedule"
	ApplicationUploads        = "uploads"
	// ApplicationUserSSHKey: a personal SSH key of a user
	ApplicationUserSSHKey = "user.ssh_key"
	// ApplicationOrganizationDirect: a change of the organization's keys and origins for direct connections
	ApplicationOrganizationDirect = "organization.direct"
	// ApplicationClientDirect: a change of a client's direct tunnel for web pages, or of its forwarded port
	ApplicationClientDirect = "client.direct"
	// ApplicationOrganizationPublicPorts: a change of the organization's public ports setting
	ApplicationOrganizationPublicPorts = "organization.public_ports"
	// ApplicationOrganizationLanguage: a change of the organization's default language (of emails)
	ApplicationOrganizationLanguage = "organization.language"
	// ApplicationOrganizationRecordings is the organization's setting for recording terminal sessions.
	ApplicationOrganizationRecordings = "organization.recordings"
	// ApplicationClientRecording is a recording of a terminal session: viewed or deleted.
	ApplicationClientRecording = "client.remote_session.recording"
)
