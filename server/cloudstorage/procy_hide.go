package cloudstorage

import (
	"regexp"
	"strings"

	"github.com/pohcee/procy-server/share/storage"
)

// ProcyHidden replaces Google's words and service account names in what devices report of their items in shared
// storage while it is in Procy storage: the bucket and its accounts are the operators', not the organization's.
const ProcyHidden = "Procy storage can't do this at the moment; try again shortly"

var (
	// serviceAccount is a Google service account's email.
	serviceAccount = regexp.MustCompile(`[a-z0-9-]+@[a-z0-9-]+\.iam\.gserviceaccount\.com`)
	// gcsAnswer is the start of an error of share/storage/gcs (gcs.Error): what failed and Google's status, which
	// are kept; Google's message follows.
	gcsAnswer = regexp.MustCompile(`gcs: [a-z][a-z ]*?(?: "(?:[^"\\]|\\.)*")?: \d{3} `)
)

// HideProcyMessage returns s without Google's message nor any service account: an error of share/storage/gcs keeps
// what failed and Google's status, then ProcyHidden; other text naming a service account keeps what comes before
// its last ": " ahead of the account. Text with neither is returned as it is.
func HideProcyMessage(s string) string {
	if loc := gcsAnswer.FindStringIndex(s); loc != nil {
		return s[:loc[1]] + ProcyHidden
	}
	loc := serviceAccount.FindStringIndex(s)
	if loc == nil {
		return s
	}
	if i := strings.LastIndex(s[:loc[0]], ": "); i >= 0 {
		return s[:i+2] + ProcyHidden
	}
	return ProcyHidden
}

func hidePathErrors(errs []storage.PathError) []storage.PathError {
	if errs == nil {
		return nil
	}
	out := make([]storage.PathError, len(errs))
	for i, e := range errs {
		out[i] = storage.PathError{Path: e.Path, Message: HideProcyMessage(e.Message)}
	}
	return out
}

func hideCopyStatus(c storage.CopyStatus) storage.CopyStatus {
	c.Message, c.Errors = HideProcyMessage(c.Message), hidePathErrors(c.Errors)
	return c
}

func hideDriveStatus(d storage.DriveStatus) storage.DriveStatus {
	d.Message, d.Errors = HideProcyMessage(d.Message), hidePathErrors(d.Errors)
	return d
}

// HideProcyStatus returns v (an item in shared storage while it is in Procy storage) with HideProcyMessage applied
// to its messages: for what a device process stored, which can't tell where shared storage is (v isn't changed).
func HideProcyStatus(v ItemStatus) ItemStatus {
	v.Message = HideProcyMessage(v.Message)
	if v.Copy != nil {
		c := hideCopyStatus(*v.Copy)
		v.Copy = &c
	}
	if v.Drive != nil {
		d := hideDriveStatus(*v.Drive)
		v.Drive = &d
	}
	return v
}
