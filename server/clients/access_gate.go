package clients

import (
	"context"
	"time"

	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients/clientdata"
)

// UseKind is what a person does with a device, for the AccessGate.
type UseKind int

const (
	// UseDevice is anything on the device: commands, scripts, files, its settings. It needs access to the whole
	// device.
	UseDevice UseKind = iota
	// UseService is a connection to Use.Host:Use.Port as the device dials it: a terminal, desktop or drive in the
	// browser, procy connect. Access to the device or to that service is enough.
	UseService
	// UseSchedule is a schedule, which runs later on its own.
	UseSchedule
	// UsePublicPort is a public port tunnel to the device.
	UsePublicPort
	// UseRecordedTerminal is a terminal in the browser to Use.Host:Use.Port (an SSH server as the device dials it) that
	// this server records, required, with nothing else through it: no files, no added key. An approval of a recorded
	// terminal only lets this through (accessrequests.Allows).
	UseRecordedTerminal
	// UseRecordedDesktop is a remote desktop on the website to Use.Host:Use.Port (an RDP server as the device dials it)
	// that this server records, required, with nothing else through it. An approval of a recorded desktop only lets
	// this through (accessrequests.Allows).
	UseRecordedDesktop
)

// Use is one use of a device.
type Use struct {
	Kind UseKind
	Host string
	Port int
}

// AccessGate decides, after the user's groups gave them access, whether devices may be used now
// (accessrequests.Manager), all at once so that a check of many devices costs one. It is asked for users who aren't
// administrators only. It returns when the first approval that the answer relies on ends (zero: none), or an error:
// a refusal is an APIError with HTTP status 403; another error is a failure to check.
type AccessGate interface {
	AllowAll(ctx context.Context, user User, clients []*clientdata.Client, groups []*cgroups.ClientGroup, use Use) (time.Time, error)
}

// SetAccessGate sets the gate of every access check; nil: none (as before access requests).
func (s *ClientServiceProvider) SetAccessGate(g AccessGate) { s.gate = g }

// ErrCodeAccessRequestRequired is the API error code of a use that needs an approved access request
// (accessrequests.ErrCodeRequired).
const ErrCodeAccessRequestRequired = "access_request_required"

// PortGuard refuses a public port tunnel to client: an APIError with ErrCodeAccessRequestRequired, or nil
// (accessrequests.PortGuard). It is asked for every public port, whoever opens it, the device's own included.
type PortGuard func(client *clientdata.Client) error

// SetPortGuard sets the guard of every public port this process starts; nil: none.
func (s *ClientServiceProvider) SetPortGuard(g PortGuard) { s.portGuard = g }

// SetConnectNoter sets what is told of each device that connected, in the organization of ctx, after it was saved;
// nil: nothing. It must return at once (accessrequests.Noter queues): it is called on the connect's path.
func (s *ClientServiceProvider) SetConnectNoter(n func(ctx context.Context, client *clientdata.Client)) {
	s.connectNoter = n
}

// ErrCodeAccessRequestUnknown is the API error code of a public port refused because whether its device needs
// approved access requests can't be known now; a device's connect skips such a tunnel and tries it again later.
const ErrCodeAccessRequestUnknown = "access_request_unknown"
