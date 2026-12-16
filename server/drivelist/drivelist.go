// Package drivelist describes the drives that are open, and shares them between the API processes of a cluster: each
// knows only those whose computers are connected to it.
package drivelist

import (
	"context"
	"time"
)

// Drive is a folder of a device that is open on somebody's computer.
type Drive struct {
	ID        string `json:"id"`
	ClientID  string `json:"client_id"`
	Kind      string `json:"kind"` // remotesession.KindSFTP or KindSMB
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Share     string `json:"share"`
	Path      string `json:"path"`
	Account   string `json:"account"` // on the device or file server
	User      string `json:"user"`
	Computer  string `json:"computer"`
	MountedAs string `json:"mounted_as"`
	ReadOnly  bool   `json:"read_only"`
	Encrypted bool   `json:"encrypted"`

	StartedAt    time.Time `json:"started_at"`
	BytesRead    int64     `json:"bytes_read"`
	BytesWritten int64     `json:"bytes_written"`
	UnsavedFiles int       `json:"unsaved_files"`
	UnsavedBytes int64     `json:"unsaved_bytes"`
}

const (
	// ReportEvery is how often a process reports its drives, and so how long it may take until one ends that another
	// process was asked to disconnect.
	ReportEvery = 5 * time.Second
	// Lost is after how long without a report a drive isn't listed any more.
	Lost = 45 * time.Second
)

// Store is where the processes meet. The organization is that of the context.
type Store interface {
	// Report adds drives or renews what is known of them, and returns the ids of those that are to end.
	Report(ctx context.Context, drives []Drive) (end []string, err error)
	// Remove forgets a drive that has ended.
	Remove(ctx context.Context, id string) error
	// List returns the drives of all processes, the oldest first, without those that are to end.
	List(ctx context.Context) ([]Drive, error)
	// RequestEnd marks a drive as one that is to end.
	RequestEnd(ctx context.Context, id string) error
}
