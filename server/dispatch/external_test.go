package dispatch_test

import (
	"context"
	"io"

	"github.com/pohcee/procy-server/share/devicesettings"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/storage"

	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/models"
)

// externalDispatcher implements the interface from outside the package without embedding it,
// which proves another Go module can provide a Dispatcher.
type externalDispatcher struct{}

func (externalDispatcher) RunJob(context.Context, string, *models.Job) (*comm.RunCmdResponse, error) {
	return nil, nil
}
func (externalDispatcher) Upload(context.Context, string, *models.UploadedFile) (*models.UploadResponse, error) {
	return nil, nil
}
func (externalDispatcher) IsTunnelAllowed(context.Context, string, string) (bool, error) {
	return false, nil
}
func (externalDispatcher) CheckPort(context.Context, string, *comm.CheckPortRequest) (*comm.CheckPortResponse, error) {
	return nil, nil
}
func (externalDispatcher) StartTunnels(context.Context, string, []*models.Remote) ([]*clienttunnel.Tunnel, error) {
	return nil, nil
}
func (externalDispatcher) CloseTunnel(context.Context, string, string, bool) error     { return nil }
func (externalDispatcher) SetTunnelACL(context.Context, string, string, *string) error { return nil }
func (externalDispatcher) RefreshUpdatesStatus(context.Context, string) error          { return nil }
func (externalDispatcher) UpdateAttributes(context.Context, string, models.Attributes) error {
	return nil
}
func (externalDispatcher) PutSettings(context.Context, string, devicesettings.Put) (*devicesettings.Reply, error) {
	return nil, nil
}

func (externalDispatcher) PutStorage(context.Context, string, dispatch.StoragePut) (*storage.PutReply, error) {
	return nil, nil
}

func (externalDispatcher) DropHeld(context.Context, string, string, []session.Drop) error {
	return nil
}
func (externalDispatcher) OpenStream(context.Context, string, dispatch.StreamRequest) (io.ReadWriteCloser, error) {
	return nil, nil
}
func (externalDispatcher) OpenSession(context.Context, string, dispatch.SessionRequest) (*dispatch.Session, error) {
	return nil, nil
}

var (
	_ dispatch.Dispatcher = externalDispatcher{}
	_ dispatch.Dispatcher = (*dispatch.Local)(nil)
)

func (externalDispatcher) DirectOffer(context.Context, string, introduce.OfferRequest) (*introduce.Answer, error) {
	return nil, nil
}

func (externalDispatcher) PutDirect(context.Context, string, introduce.Settings) (*introduce.State, error) {
	return nil, nil
}

func (externalDispatcher) DirectCheck(context.Context, string) (*introduce.State, error) {
	return nil, nil
}
