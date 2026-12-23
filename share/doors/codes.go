package doors

// CodeSetupFailed is the entry's procy-door-result code when the session to the exit couldn't be set up for a
// reason other than a refusal with its own code: the TLS handshake failed (another ALPN, no certificate) or the
// channel ended during the setup. A refusal keeps its code (session.CodeWrongKey, CodeUnreachable, CodeBadHello,
// CodeNotConfigured). When the setup runs out of time the entry sends no result.
const CodeSetupFailed = "setup_failed"

// Reasons of a rejected ChannelEntry channel, as the server gives them (server/doors). The entry reads them to decide
// whether another exit may help (Retryable).
const (
	RejectBadRequest    = "bad_request"       // the channel's data isn't an EntryOpen
	RejectNotAllowed    = "not_allowed"       // no such door for this client, off, or the source isn't allowed
	RejectLimit         = "limit"             // max_connections or the rate of new connections
	RejectTransferLimit = "transfer_limit"    // the organization's transfer limit
	RejectExitOffline   = "exit_offline"      // the exit device isn't connected, or didn't answer in time
	RejectExitOld       = "exit_needs_update" // the exit's client, or its node, is from before doors
	RejectExitNotReady  = "exit_not_ready"    // the exit takes no doors now
	RejectExitRefused   = "exit_refused"      // the exit's node or client refused the channel
	RejectExitUnknown   = "exit_unknown"      // EntryOpen.ExitID isn't an exit of the door (VersionFailover)
)

// Retryable reports whether an attempt that failed with code (a rejection of the server, or a refusal or failure of
// the session to the exit) may succeed through another exit of the same door. The door's own refusals (it is off,
// the source isn't allowed, a limit) apply to every exit: those aren't retried.
func Retryable(code string) bool {
	switch code {
	case RejectBadRequest, RejectNotAllowed, RejectLimit, RejectTransferLimit:
		return false
	}
	return true
}
