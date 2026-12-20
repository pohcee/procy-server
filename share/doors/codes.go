package doors

// CodeSetupFailed is the entry's procy-door-result code when the session to the exit couldn't be set up for a
// reason other than a refusal with its own code: the TLS handshake failed (another ALPN, no certificate) or the
// channel ended during the setup. A refusal keeps its code (session.CodeWrongKey, CodeUnreachable, CodeBadHello,
// CodeNotConfigured). When the setup runs out of time the entry sends no result.
const CodeSetupFailed = "setup_failed"
