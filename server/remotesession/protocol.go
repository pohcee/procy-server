package remotesession

import (
	"encoding/json"
	"errors"
)

// Kinds of sessions.
const (
	KindSSH  = "ssh"  // a terminal
	KindRDP  = "rdp"  // a remote desktop
	KindSFTP = "sftp" // a drive: files of an SSH server
	KindSMB  = "smb"  // a drive: a Windows share
)

// Error codes of the websocket contract.
const (
	CodeBadRequest             = "bad_request"
	CodeDeviceOffline          = "device_offline"
	CodeTargetNotAllowed       = "target_not_allowed"
	CodeTargetUnreachable      = "target_unreachable"
	CodeServerUpdating         = "server_updating"
	CodeSignInFailed           = "sign_in_failed"
	CodeCredentialNotFound     = "credential_not_found"     //nolint:gosec // not a credential
	CodeCredentialWrongAddress = "credential_wrong_address" //nolint:gosec // not a credential
	CodeTooManySessions        = "too_many_sessions"
	CodeResumeFailed           = "resume_failed"
	CodeHostKeyRejected        = "host_key_rejected"
	CodeServerBusy             = "server_busy"         // all desktops of this server are in use
	CodeDesktopUnavailable     = "desktop_unavailable" // guacd doesn't answer, or isn't set up
	CodeNLARequired            = "nla_required"
	CodeDrivesUnavailable      = "drives_unavailable"
	CodeShareNotFound          = "share_not_found"
	CodePathNotFound           = "path_not_found"
	CodeInsecureServer         = "insecure_server" // a file server without signing, or that lets anybody in
	CodeInternal               = "internal"
	// CodeDeviceRefuses: the device refuses connections made by the server ([connections] accept_from_server).
	CodeDeviceRefuses = "device_refuses"
	// CodeRecordingUnavailable: the organization requires terminal sessions to be recorded, and this one can't be.
	CodeRecordingUnavailable = "recording_unavailable"
	// CodeAccessRequestRequired: the device needs an approved access request, and the person has none running for
	// this (accessrequests.ErrCodeRequired).
	CodeAccessRequestRequired = "access_request_required"
)

// Why a session ended, or why a websocket lost it (ReasonTakenOver, which never ends a session).
const (
	ReasonExited         = "exited"
	ReasonDisconnected   = "disconnected"
	ReasonIdle           = "idle"
	ReasonAccessLost     = "access_lost"
	ReasonAccessEnded    = "access_ended" // the approved access request it ran under ended (CodeAccessRequestRequired)
	ReasonDeviceOffline  = "device_offline"
	ReasonServerStopping = "server_stopping"
	ReasonTakenOver      = "taken_over"
	ReasonDesktopTaken   = "desktop_taken"   // somebody else signed in to the desktop
	ReasonConnectionLost = "connection_lost" // the machine, the device or guacd dropped the desktop
	// ReasonRecordingFailed: the organization requires recording, and the recording failed or reached its limit.
	ReasonRecordingFailed = "recording_failed"
)

// Why the person is asked for a username and password.
const (
	AskNoneSaved   = "none_saved"
	AskRefused     = "refused"
	AskVaultLocked = "vault_locked"
)

const (
	stageConnecting = "connecting"
	stageSigningIn  = "signing_in"
)

// Sizes of what a browser may send. The first frame is larger for a pasted key.
const (
	maxFirstFrame = 1 << 20
	maxFrame      = 64 << 10
)

const maxClientID = 256

// Terminals larger than this are taken to be a mistake.
const maxCells = 2000

// Error is a failure the browser is told about. Message is shown to the person and must never
// contain a secret.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Open is the first frame of a new session. Password is cleared after Backend.Prepare.
type Open struct {
	ClientID     string `json:"client_id"`
	Kind         string `json:"kind"`
	Cols         int    `json:"cols"`
	Rows         int    `json:"rows"`
	CredentialID int64  `json:"credential_id"`
	Username     string `json:"username"`
	Password     string `json:"password"`
	KeyID        int64  `json:"key_id"` // a personal key to sign in with
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Save         bool   `json:"save"`
	// Security "tls" allows a desktop without NLA for a sign-in that the person types.
	Security string         `json:"security"`
	Desktop  DesktopOptions `json:"desktop"`
	Drive    *DriveOptions  `json:"drive"`
}

// DesktopOptions are the person's choices for a remote desktop. They may change with each resume.
type DesktopOptions struct {
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Keyboard string `json:"keyboard"`
	Timezone string `json:"timezone"`
	Quality  string `json:"quality"`
	Sound    bool   `json:"sound"`
}

// clientFrame is any text frame of the browser.
type clientFrame struct {
	Type string `json:"type"`
	Open
	SessionID   string   `json:"session_id"`
	Token       string   `json:"token"`
	Received    int64    `json:"received"`
	Answers     []string `json:"answers"`
	Skip        bool     `json:"skip"` // instead of answers: go on without the key
	Fingerprint string   `json:"fingerprint"`
	// What a computer hasn't saved yet.
	UnsavedFiles int   `json:"unsaved_files"`
	UnsavedBytes int64 `json:"unsaved_bytes"`
}

var errBadFrame = errors.New("not a JSON object of the expected form")

// parseFrame never repeats the frame in its error: it may hold a password.
func parseFrame(data []byte) (clientFrame, error) {
	var f clientFrame
	if err := json.Unmarshal(data, &f); err != nil || f.Type == "" {
		return clientFrame{}, errBadFrame
	}
	return f, nil
}

type statusFrame struct {
	Type  string `json:"type"`
	Stage string `json:"stage"`
}

type authRequiredFrame struct {
	Type     string `json:"type"`
	Username string `json:"username"`
	CanSave  bool   `json:"can_save"`
	Reason   string `json:"reason"`
	Said     string `json:"said,omitempty"`   // by the SSH server, when it refused
	KeyID    int64  `json:"key_id,omitempty"` // a personal key that only lacks a username
	Notice   string `json:"notice,omitempty"` // why personal keys didn't work
}

type promptQuestion struct {
	Text string `json:"text"`
	Echo bool   `json:"echo"`
}

type promptFrame struct {
	Type        string           `json:"type"`
	Instruction string           `json:"instruction"`
	Prompts     []promptQuestion `json:"prompts"`
	Retry       bool             `json:"retry,omitempty"` // the answers before were refused
	// For the passphrase of a personal key only:
	KeyID   int64 `json:"key_id,omitempty"`
	CanSkip bool  `json:"can_skip,omitempty"` // the person may sign in another way
	Wrong   bool  `json:"wrong,omitempty"`    // the last answer was
}

type hostKeyChangedFrame struct {
	Type           string `json:"type"`
	OldFingerprint string `json:"old_fingerprint"`
	NewFingerprint string `json:"new_fingerprint"`
	CanAccept      bool   `json:"can_accept"`
}

type readyFrame struct {
	Type            string `json:"type"`
	SessionID       string `json:"session_id"`
	ResumeToken     string `json:"resume_token"`
	FilesToken      string `json:"files_token,omitempty"` // for the files routes of the API; a desktop has none
	Username        string `json:"username"`
	CredentialID    int64  `json:"credential_id,omitempty"`
	CredentialLabel string `json:"credential_label,omitempty"`
	KeyID           int64  `json:"key_id,omitempty"`
	KeyName         string `json:"key_name,omitempty"`
	Notice          string `json:"notice,omitempty"`
	Resumed         bool   `json:"resumed"`
	Offset          int64  `json:"offset"`
	End             int64  `json:"end"` // the output up to here was printed before
	Truncated       bool   `json:"truncated"`
	// Recording is RecordOn or RecordRequired while the session is recorded; there is none otherwise.
	Recording string `json:"recording,omitempty"`
	// RecordedOnly: the person may use this terminal or desktop only because of an approval of recorded sessions:
	// there are no files and no adding of keys.
	RecordedOnly bool `json:"recorded_only,omitempty"`
	// NoClipboard: a desktop that copies and pastes nothing, either way (one of RecordedOnly: the clipboard isn't
	// recorded).
	NoClipboard bool `json:"no_clipboard,omitempty"`

	Drive *driveFrame `json:"drive,omitempty"`
}

// keyAddedFrame answers add_key.
type keyAddedFrame struct {
	Type    string `json:"type"`
	KeyID   int64  `json:"key_id"`
	OK      bool   `json:"ok"`
	Result  string `json:"result"` // added, exists, no_shell or failed
	Message string `json:"message"`
}

// recordingFrame tells that the recording of a session stopped, which goes on (RecordOn only).
type recordingFrame struct {
	Type    string `json:"type"`
	State   string `json:"state"` // "stopped"
	Message string `json:"message"`
}

type exitFrame struct {
	Type   string `json:"type"`
	Reason string `json:"reason"`
	Code   *int   `json:"code,omitempty"`
}

type errorFrame struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type pongFrame struct {
	Type string `json:"type"`
}

func newExit(reason string, code *int) exitFrame {
	return exitFrame{Type: "exit", Reason: reason, Code: code}
}

// size is a terminal's size in characters.
type size struct{ cols, rows int }

// valid is false for sizes that no terminal has, such as those of a hidden browser tab.
func (s size) valid() bool { return s.cols > 0 && s.rows > 0 }

func (s size) clamped() size {
	return size{cols: min(s.cols, maxCells), rows: min(s.rows, maxCells)}
}
