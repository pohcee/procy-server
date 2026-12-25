// Package procystorage is Procy storage: a Google Cloud Storage bucket that this server's operator runs, offered to
// organizations without a Google Cloud account as the place of their shared storage (server/sharedstorage). Each
// organization gets a folder, <procy_prefix><organization id>/; files go directly between devices or people's
// computers and Google, with tokens downscoped from the server's own credentials (Source).
//
// The Service keeps what costs the operator in check: it measures each organization's folder hourly and adds what
// Procy clients and devices report writing since, turns write access off while an organization is over its limit
// (a soft limit: Full), mails the administrators at 80% and 100%, counts downloads and requests from the bucket's
// usage logs, meters all three (metering.SharedStorage*), and deletes an organization's folder 30 days after the
// organization was deleted or stopped using Procy storage (announced, audit-logged, canceled by using it again).
package procystorage

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/share/tenant"
)

// Config is the Procy storage part of [cloud_storage].
type Config struct {
	// Bucket holds the organizations' folders, under Prefix (ends with "/").
	Bucket, Prefix string
	// DefaultLimit is an organization's size limit in bytes unless an operator sets another.
	DefaultLimit int64
	// LogsBucket receives Bucket's usage logs; "": downloads and requests are not counted.
	LogsBucket string
	// Credentials is a Google credentials file; "": the application default credentials.
	Credentials string
	// AgentKey is the secret part of the user agent of the server's own requests to the buckets (AgentKey of a
	// secret every node of a cluster shares): the usage logs leave out the requests with it, and nobody else can send
	// it. "": nothing is left out.
	AgentKey string
}

// UserAgentName is the user agent of the server's own requests to the buckets, before its key.
const UserAgentName = "procy-server-storage/1"

// UserAgent is the user agent of the server's own requests to the buckets: UserAgentName and the key.
func (c Config) UserAgent() string {
	if c.AgentKey == "" {
		return UserAgentName
	}
	return UserAgentName + "-" + c.AgentKey
}

// own reports whether a request of the usage logs with the user agent ua is the server's own: one of its words,
// between spaces or commas, is exactly UserAgent (Google adds words, such as ",gzip(gfe)").
func (c Config) own(ua string) bool {
	if c.AgentKey == "" {
		return false
	}
	want := c.UserAgent()
	for _, f := range strings.FieldsFunc(ua, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		if f == want {
			return true
		}
	}
	return false
}

// AgentKey derives the key of the server's user agent from a secret that every node of a cluster has ([api]
// jwt_secret): the same on every node, and telling nothing of the secret. "" for none.
func AgentKey(secret string) string {
	if secret == "" {
		return ""
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("procy-storage-user-agent"))
	return hex.EncodeToString(m.Sum(nil))[:32]
}

// ConfigFrom returns the Procy storage configuration of a validated [cloud_storage], and false when Procy storage is
// off: cloud storage is off or procy_bucket is not set.
func ConfigFrom(c chconfig.CloudStorageConfig) (Config, bool) {
	if !c.Enabled || c.ProcyBucket == "" {
		return Config{}, false
	}
	limit := c.ProcyDefaultLimitBytes
	if limit <= 0 {
		limit, _ = chconfig.ParseSize(chconfig.DefaultProcyLimit)
	}
	prefix := c.ProcyPrefix
	if prefix == "" {
		prefix = chconfig.DefaultProcyPrefix
	}
	return Config{Bucket: c.ProcyBucket, Prefix: prefix, DefaultLimit: limit, LogsBucket: c.ProcyUsageLogsBucket,
		Credentials: c.ProcyCredentials}, true
}

// OrgPrefix is the folder of tid in Bucket: Prefix + tid + "/"; "" for an id that can't be a folder (empty, or with
// a slash), so that nothing is ever done outside one organization's folder.
func (c Config) OrgPrefix(tid tenant.ID) string {
	id := string(tid)
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\\r\n") {
		return ""
	}
	return c.Prefix + id + "/"
}
