package models

type Capabilities struct {
	ServerVersion      string
	MonitoringVersion  int
	IPAddressesVersion int
	// DoorsVersion is doors.Version (share/doors) when the server's [doors] enabled = true; omitted when 0, so a
	// server without doors sends the capabilities of before.
	DoorsVersion int `json:",omitempty"`
}
