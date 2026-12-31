package pgserver

import (
	"context"
	"fmt"
	"io"

	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/devicesettings"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/storage"
)

// ErrNotConnected is what every NotConnectedDispatcher call returns. It wraps dispatch.ErrClientNotConnected, so the
// API treats it as an offline client.
var ErrNotConnected = fmt.Errorf("%w: this server does not hold client connections yet", dispatch.ErrClientNotConnected)

// NotConnectedDispatcher is the dispatcher of a server without a client listener (storage role "api") until work can be passed to the node holding the client: every
// client is unreachable.
type NotConnectedDispatcher struct{}

var _ dispatch.Dispatcher = NotConnectedDispatcher{}

func (NotConnectedDispatcher) RunJob(context.Context, string, *models.Job) (*comm.RunCmdResponse, error) {
	return nil, ErrNotConnected
}

func (NotConnectedDispatcher) Upload(context.Context, string, *models.UploadedFile) (*models.UploadResponse, error) {
	return nil, ErrNotConnected
}

func (NotConnectedDispatcher) IsTunnelAllowed(context.Context, string, string) (bool, error) {
	return false, ErrNotConnected
}

func (NotConnectedDispatcher) CheckPort(context.Context, string, *comm.CheckPortRequest) (*comm.CheckPortResponse, error) {
	return nil, ErrNotConnected
}

func (NotConnectedDispatcher) StartTunnels(context.Context, string, []*models.Remote) ([]*clienttunnel.Tunnel, error) {
	return nil, ErrNotConnected
}

func (NotConnectedDispatcher) CloseTunnel(context.Context, string, string, bool) error {
	return ErrNotConnected
}

func (NotConnectedDispatcher) SetTunnelACL(context.Context, string, string, *string) error {
	return ErrNotConnected
}

func (NotConnectedDispatcher) RefreshUpdatesStatus(context.Context, string) error {
	return ErrNotConnected
}

func (NotConnectedDispatcher) UpdateAttributes(context.Context, string, models.Attributes) error {
	return ErrNotConnected
}

func (NotConnectedDispatcher) OpenStream(context.Context, string, dispatch.StreamRequest) (io.ReadWriteCloser, error) {
	return nil, ErrNotConnected
}

func (NotConnectedDispatcher) OpenSession(context.Context, string, dispatch.SessionRequest) (*dispatch.Session, error) {
	return nil, ErrNotConnected
}

func (NotConnectedDispatcher) DropHeld(context.Context, string, string, []session.Drop) error {
	return ErrNotConnected
}

func (NotConnectedDispatcher) PutStorage(context.Context, string, dispatch.StoragePut) (*storage.PutReply, error) {
	return nil, ErrNotConnected
}

func (NotConnectedDispatcher) PutSettings(context.Context, string, devicesettings.Put) (*devicesettings.Reply, error) {
	return nil, ErrNotConnected
}

func (NotConnectedDispatcher) DirectOffer(context.Context, string, introduce.OfferRequest) (*introduce.Answer, error) {
	return nil, ErrNotConnected
}

func (NotConnectedDispatcher) PutDirect(context.Context, string, introduce.Settings) (*introduce.State, error) {
	return nil, ErrNotConnected
}

func (NotConnectedDispatcher) DirectCheck(context.Context, string) (*introduce.State, error) {
	return nil, ErrNotConnected
}
