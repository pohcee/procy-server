package models

type Capabilities struct {
	ServerVersion      string
	MonitoringVersion  int
	IPAddressesVersion int
	// DoorsVersion is doors.Version (share/doors) when the server's [doors] enabled = true; omitted when 0, so a
	// server without doors sends the capabilities of before.
	DoorsVersion int `json:",omitempty"`
	// ResumeVersion is session.ResumeVersion when the server routes attachments of resumable streams ([connect]
	// resume); omitted when 0, so a server without it sends the capabilities of before.
	ResumeVersion int `json:",omitempty"`
	// StorageVersion is storage.Version (share/storage) when the server's [storage] enabled = true; omitted when 0,
	// so a client of before reads the payload of before. A client starts cloud storage work only when it is >= 1.
	StorageVersion int `json:",omitempty"`
	// SettingsVersion is devicesettings.Version (share/devicesettings) when the server keeps settings of devices and the
	// client said it takes them; omitted when 0, so any other client reads the payload of before.
	SettingsVersion int `json:",omitempty"`
}
