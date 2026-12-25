// Package storage holds what the Procy server, the device client (rport) and the procy program exchange for cloud
// storage: copies of device folders and shared drives to a Google Cloud Storage bucket, and cloud drives on a device.
// See PROTOCOL.md. Subpackage gcs is a small client for the GCS JSON API, and gcs/gcstest a fake of it for tests.
//
// This module is Apache-2.0 so that procy-cli can use it; the server is AGPL.
package storage
