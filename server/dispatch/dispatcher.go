// Package dispatch is the client dispatcher: the one way the server does something on a client and
// gets the result back. The API handlers, the job runner and the schedules use a Dispatcher and
// never touch a client's SSH connection.
//
// Local is the implementation for a client connected to this process. The API still reads a
// client's tunnels from the local client service before closing one or changing its ACL. Another implementation
// (in another Go module) can be given to the server with ServerOpts.Dispatcher.
package dispatch

import (
	"context"
	"errors"
	"io"

	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/devicesettings"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/storage"
)

var (
	// ErrClientNotConnected is returned when the client is unknown in the ctx tenant or has no
	// connection.
	ErrClientNotConnected = errors.New("client is not connected")
	// ErrTunnelNotFound is returned when the client has no tunnel with the given ID.
	ErrTunnelNotFound = clienttunnel.ErrNotFound
	// ErrDeviceRefuses is a connection that the device refuses by its [connections] settings.
	ErrDeviceRefuses = clienttunnel.ErrDeviceRefuses
)

// Dispatcher does work on a client. A client is identified by the tenant in ctx and its client ID;
// a ctx without a tenant is refused. Errors the client itself reports are *comm.ClientError.
type Dispatcher interface {
	// RunJob sends a command or script job to the client. It returns once the client has started it;
	// the result comes back later on the client connection.
	RunJob(ctx context.Context, clientID string, job *models.Job) (*comm.RunCmdResponse, error)
	// Upload asks the client to fetch file.SourceFilePath and store it at file.DestinationPath. It
	// returns when the client has answered.
	Upload(ctx context.Context, clientID string, file *models.UploadedFile) (*models.UploadResponse, error)
	// IsTunnelAllowed asks the client whether its configuration allows a tunnel to remote (host:port).
	IsTunnelAllowed(ctx context.Context, clientID, remote string) (bool, error)
	// CheckPort asks the client whether req.HostPort accepts connections.
	CheckPort(ctx context.Context, clientID string, req *comm.CheckPortRequest) (*comm.CheckPortResponse, error)
	// StartTunnels opens tunnels to the given remotes and returns them in the same order: one tunnel
	// per remote, or an error.
	StartTunnels(ctx context.Context, clientID string, remotes []*models.Remote) ([]*clienttunnel.Tunnel, error)
	// CloseTunnel closes a tunnel. Without force it fails while the tunnel has open connections.
	CloseTunnel(ctx context.Context, clientID, tunnelID string, force bool) error
	// SetTunnelACL replaces the ACL of a tunnel; nil allows every address.
	SetTunnelACL(ctx context.Context, clientID, tunnelID string, acl *string) error
	// RefreshUpdatesStatus asks the client to report its updates status again.
	RefreshUpdatesStatus(ctx context.Context, clientID string) error
	// OpenStream connects to req's target through the client, without a listening port. The stream ends when it is
	// closed, ctx ends or the device's end is over; the caller must close it. It is metered, limited and recorded as
	// a tunnel's connection. Errors: ErrTargetNotAllowed, ErrTargetUnreachable, ErrStreamUnsupported,
	// ErrClientNotConnected. When the target takes more than a second to connect, ErrTargetUnreachable may come from
	// the stream's Read instead.
	OpenStream(ctx context.Context, clientID string, req StreamRequest) (io.ReadWriteCloser, error)
	// OpenSession connects a person to req's target through the client: encrypted to the device (a procy-connect
	// channel) when the live client has ConnectVersion >= 1 and a DeviceKey and req has a PersonKey; else, unless
	// req.EndToEnd, a plain stream as OpenStream, with Session.Reason saying why. The caller must close the session.
	// Errors: those of OpenStream, and ErrDeviceOld. ErrStreamUnsupported: the node holding the client can't open
	// sessions; the caller may use OpenStream unless req.EndToEnd.
	//
	// With req.ResumeOf it opens an attachment of a resumable stream (share/session ChannelRequest.ResumeOf), only
	// ever encrypted to the device: ErrResumeUnknown when the device, or the process holding it, can't continue
	// streams, or the device holds no such one; ErrStreamUnsupported when the node holding the client is too old.
	OpenSession(ctx context.Context, clientID string, req SessionRequest) (*Session, error)
	// DropHeld asks the device to end streams it holds detached (share/session DropRequest), at once instead of at
	// the end of their hold time. Nothing is sent to a device that doesn't hold streams. With person, only streams
	// that the process holding the device opened a session of for that person are dropped; with "", all of drops.
	// A node too old for it ignores it.
	DropHeld(ctx context.Context, clientID, person string, drops []session.Drop) error
	// UpdateAttributes sends new tags and labels to the client.
	UpdateAttributes(ctx context.Context, clientID string, attributes models.Attributes) error
	// PutStorage sends the client its cloud storage set (put_storage) and returns its answer: only to a client that
	// said on its connection that it takes cloud storage (ErrStorageUnsupported, ErrSecretsKeyChanged: nothing sent). A
	// node holding the client that is too old for it answers an error.
	PutStorage(ctx context.Context, clientID string, req StoragePut) (*storage.PutReply, error)
	// PutSettings sends the client its settings that are kept on the server (put_settings) and returns its answer: only
	// to a client that said on its connection that it takes them (ErrSettingsUnsupported: nothing sent). A node holding
	// the client that is too old for it answers an error.
	PutSettings(ctx context.Context, clientID string, put devicesettings.Put) (*devicesettings.Reply, error)
	// DirectOffer brings a browser's offers for a direct connection to the client (direct_offer) and returns its answer,
	// also when that is a refusal: only to a client that said on its connection that it takes them
	// (ErrDirectUnsupported: nothing sent). The caller has checked the token. A node holding the client that is too old
	// for it answers an error.
	DirectOffer(ctx context.Context, clientID string, offer introduce.OfferRequest) (*introduce.Answer, error)
	// PutDirect sends the client its settings for direct connections (put_direct) and returns how they are then. Errors as
	// DirectOffer's.
	PutDirect(ctx context.Context, clientID string, s introduce.Settings) (*introduce.State, error)
	// DirectCheck asks the client how its direct connections are (direct_check). Errors as DirectOffer's.
	DirectCheck(ctx context.Context, clientID string) (*introduce.State, error)
}
