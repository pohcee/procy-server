package tunnelactivity

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"
)

// Item is a connection as ingest_tunnel_connections takes it (one item of its batch).
type Item struct {
	TenantID string `json:"tenant_id"`
	// Key is the write's own key: the open and the end of a connection are two writes of one ConnKey.
	Key           string     `json:"key"`
	ConnKey       string     `json:"conn_key"`
	NodeID        string     `json:"node_id"`
	ClientID      string     `json:"client_id"`
	TunnelID      string     `json:"tunnel_id"`
	Protocol      string     `json:"protocol"`
	Scheme        string     `json:"scheme"`
	LocalPort     int        `json:"local_port"`
	Remote        string     `json:"remote"`
	SourceIP      string     `json:"source_ip"`
	SourcePort    int        `json:"source_port"`
	Status        string     `json:"status"`
	Reason        string     `json:"reason"`
	Attempts      int        `json:"attempts"`
	StartedAt     time.Time  `json:"started_at"`
	EndedAt       *time.Time `json:"ended_at"`
	BytesToDevice int64      `json:"bytes_to_device"`
	BytesToUser   int64      `json:"bytes_to_user"`
	// Username and Encryption: left out for a public port, as an older node's items have neither.
	Username   string `json:"username,omitempty"`
	Encryption string `json:"encryption,omitempty"`
	Path       string `json:"path,omitempty"`
}

// WriteKey is the key of c's write: one for the open, one when it became direct, one for the end.
func (c Connection) WriteKey() string {
	if c.EndedAt != nil {
		return c.Key + "/end"
	}
	if c.Path != "" {
		return c.Key + "/" + c.Path
	}
	return c.Key + "/open"
}

// Item returns c as ingest_tunnel_connections takes it: NULs removed (Postgres can't store them) and texts cut
// to the lengths the function takes.
func (c Connection) Item() Item {
	return Item{
		TenantID:      clean(string(c.TenantID), 200),
		Key:           clean(c.WriteKey(), 200),
		ConnKey:       clean(c.Key, 200),
		NodeID:        clean(c.NodeID, 200),
		ClientID:      clean(c.ClientID, 200),
		TunnelID:      clean(c.TunnelID, 50),
		Protocol:      string(c.Protocol),
		Scheme:        clean(c.Scheme, 50),
		LocalPort:     c.LocalPort,
		Remote:        clean(c.Remote, 300),
		SourceIP:      c.SourceIP,
		SourcePort:    c.SourcePort,
		Status:        string(c.Status),
		Reason:        clean(c.Reason, 200),
		Attempts:      max(c.Attempts, 1),
		StartedAt:     c.StartedAt.UTC(),
		EndedAt:       c.EndedAt,
		BytesToDevice: max(c.BytesToDevice, 0),
		BytesToUser:   max(c.BytesToUser, 0),
		Username:      clean(c.Username, 200),
		Encryption:    c.Encryption,
		Path:          c.Path,
	}
}

// Payload is Item as JSON.
func (c Connection) Payload() ([]byte, error) {
	return json.Marshal(c.Item())
}

// clean removes NULs and invalid UTF-8 from s and cuts it to n characters.
func clean(s string, n int) string {
	if strings.ContainsRune(s, 0) {
		s = strings.ReplaceAll(s, "\x00", "")
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
