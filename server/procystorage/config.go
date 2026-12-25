// Package procystorage is Procy storage: a Google Cloud Storage bucket that this server's operator runs, offered to
// organizations without a Google Cloud account as the place of their shared storage (server/sharedstorage). Each
// organization gets a folder, <procy_prefix><organization id>/; files go directly between devices or people's
// computers and Google, with tokens downscoped from the server's own credentials (Source).
//
// The Service keeps what costs the operator in check: it measures each organization's folder hourly and adds what
// Procy clients and devices report writing since, turns write access off while an organization is over its limit
// (a soft limit: Full), mails the administrators at 80% and 100%, counts downloads and requests from the bucket's
// usage logs, meters all three (metering.SharedStorage*), and deletes an organization's folder 30 days after the
// organization was deleted or stopped using Procy storage (announced, audit-logged, cancelled by using it again).
package procystorage

import (
	"strings"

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
