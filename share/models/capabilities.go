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
}
