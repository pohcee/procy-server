package dispatch

import (
	"context"
	"io"
	"net/http"

	"golang.org/x/crypto/ssh"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/billing"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/share/comm"
	errors3 "github.com/pohcee/procy-server/share/errors"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
)

// LocalClients is what Local needs from the client service: the clients connected to this process
// and their tunnels. clients.ClientService satisfies it.
type LocalClients interface {
	GetByID(ctx context.Context, id string) (*clientdata.Client, error)
	StartClientTunnels(ctx context.Context, client *clientdata.Client, remotes []*models.Remote) ([]*clienttunnel.Tunnel, error)
	FindTunnel(c *clientdata.Client, id string) *clienttunnel.Tunnel
	TerminateTunnel(ctx context.Context, c *clientdata.Client, t *clienttunnel.Tunnel, force bool) error
	SetTunnelACL(ctx context.Context, c *clientdata.Client, t *clienttunnel.Tunnel, aclStr *string) error
	OpenStream(ctx context.Context, c *clientdata.Client, req clienttunnel.StreamRequest) (io.ReadWriteCloser, error)
	OpenSession(ctx context.Context, c *clientdata.Client, req clienttunnel.SessionRequest) (*clienttunnel.Session, error)
}

// Local is the Dispatcher for clients connected to this process: it sends each request over the
// client's SSH connection.
type Local struct {
	clients LocalClients
	grants  *FileGrants
	log     *logger.Logger
	// meter counts the jobs started (usage metering); nil: off
	meter *metering.Meter
	// transfer refuses new tunnels and uploads of tenants at their transfer limit (billing); nil: allowed
	transfer TransferGuard
	// resume: sessions may be made resumable here (SetResume)
	resume bool
	// owners are the persons of the resumable streams sessions were opened for here (DropHeld)
	owners streamOwners
}

// TransferGuard refuses new tunnels and uploads of a tenant at its hard transfer cap (billing.Enforcer).
type TransferGuard interface {
	Allow(tid tenant.ID) error
}

// SetTransferGuard refuses tunnels and uploads g doesn't allow (billing limits). Set during initialization.
func (d *Local) SetTransferGuard(g TransferGuard) { d.transfer = g }

// allowTransfer checks the transfer limit of ctx's tenant. A refusal is the API's 403 ERR_CODE_TRANSFER_LIMIT
// (as the api process's own guard answers), also when it comes back through a peer call.
func (d *Local) allowTransfer(ctx context.Context) error {
	if d.transfer == nil {
		return nil
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil
	}
	if err := d.transfer.Allow(tid); err != nil {
		return errors2.APIError{HTTPStatus: http.StatusForbidden, ErrCode: billing.ErrCodeTransferLimit, Message: err.Error(), Err: err}
	}
	return nil
}

var _ Dispatcher = (*Local)(nil)

// NewLocal returns a Local that finds clients in clients and grants uploaded files in grants (the
// grants the client listener's SFTP server checks).
func NewLocal(clients LocalClients, grants *FileGrants, log *logger.Logger) *Local {
	return &Local{clients: clients, grants: grants, log: log}
}

// SetMeter counts the jobs d starts in m (usage metering). Set during initialization.
func (d *Local) SetMeter(m *metering.Meter) { d.meter = m }

// client returns the client and its connection; ErrClientNotConnected when either is missing.
func (d *Local) client(ctx context.Context, clientID string) (*clientdata.Client, ssh.Conn, error) {
	client, err := d.clients.GetByID(ctx, clientID)
	if err != nil {
		return nil, nil, err
	}
	if client == nil {
		return nil, nil, ErrClientNotConnected
	}
	conn := client.GetConnection()
	if conn == nil {
		return nil, nil, ErrClientNotConnected
	}
	return client, conn, nil
}

// Connected returns ErrClientNotConnected when this process doesn't hold the client's connection.
func (d *Local) Connected(ctx context.Context, clientID string) error {
	_, _, err := d.client(ctx, clientID)
	return err
}

// tunnel returns the client and its tunnel. Closing a tunnel and setting its ACL act on the
// server's end of the tunnel, so the client needs no connection for them.
func (d *Local) tunnel(ctx context.Context, clientID, tunnelID string) (*clientdata.Client, *clienttunnel.Tunnel, error) {
	client, err := d.clients.GetByID(ctx, clientID)
	if err != nil {
		return nil, nil, err
	}
	if client == nil {
		return nil, nil, ErrClientNotConnected
	}
	t := d.clients.FindTunnel(client, tunnelID)
	if t == nil {
		return nil, nil, ErrTunnelNotFound
	}
	return client, t, nil
}

func (d *Local) RunJob(ctx context.Context, clientID string, job *models.Job) (*comm.RunCmdResponse, error) {
	client, conn, err := d.client(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if err := client.WaitSettled(ctx); err != nil {
		return nil, err
	}
	resp := &comm.RunCmdResponse{}
	if err := comm.SendRequestAndGetResponse(conn, comm.RequestTypeRunCmd, job, resp, d.log); err != nil {
		return nil, err
	}
	d.meter.Job(ctx, job)
	return resp, nil
}

func (d *Local) Upload(ctx context.Context, clientID string, file *models.UploadedFile) (*models.UploadResponse, error) {
	client, conn, err := d.client(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if cfg := client.GetFileReceptionConfig(); cfg != nil && !cfg.Enabled {
		return nil, errors3.ErrUploadsDisabled
	}
	if err := d.allowTransfer(ctx); err != nil {
		return nil, err
	}
	// The client fetches the file over SFTP while it handles the request.
	revoke := d.grants.Grant(conn, file.SourceFilePath)
	defer revoke()

	resp := &models.UploadResponse{}
	err = comm.SendRequestAndGetResponse(conn, comm.RequestTypeUpload, file, resp, d.log)
	return resp, err
}

func (d *Local) IsTunnelAllowed(ctx context.Context, clientID, remote string) (bool, error) {
	client, conn, err := d.client(ctx, clientID)
	if err != nil {
		return false, err
	}
	if err := refusesTunnel(client); err != nil {
		return false, err
	}
	return clienttunnel.IsAllowed(remote, conn, d.log)
}

func (d *Local) CheckPort(ctx context.Context, clientID string, req *comm.CheckPortRequest) (*comm.CheckPortResponse, error) {
	_, conn, err := d.client(ctx, clientID)
	if err != nil {
		return nil, err
	}
	resp := &comm.CheckPortResponse{}
	if err := comm.SendRequestAndGetResponse(conn, comm.RequestTypeCheckPort, req, resp, d.log); err != nil {
		return nil, err
	}
	return resp, nil
}

func (d *Local) StartTunnels(ctx context.Context, clientID string, remotes []*models.Remote) ([]*clienttunnel.Tunnel, error) {
	client, _, err := d.client(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if err := refusesTunnel(client); err != nil {
		return nil, err
	}
	if err := d.allowTransfer(ctx); err != nil {
		return nil, err
	}
	return d.clients.StartClientTunnels(ctx, client, remotes)
}

func (d *Local) CloseTunnel(ctx context.Context, clientID, tunnelID string, force bool) error {
	client, t, err := d.tunnel(ctx, clientID, tunnelID)
	if err != nil {
		return err
	}
	return d.clients.TerminateTunnel(ctx, client, t, force)
}

func (d *Local) SetTunnelACL(ctx context.Context, clientID, tunnelID string, acl *string) error {
	client, t, err := d.tunnel(ctx, clientID, tunnelID)
	if err != nil {
		return err
	}
	return d.clients.SetTunnelACL(ctx, client, t, acl)
}

func (d *Local) RefreshUpdatesStatus(ctx context.Context, clientID string) error {
	_, conn, err := d.client(ctx, clientID)
	if err != nil {
		return err
	}
	return comm.SendRequestAndGetResponse(conn, comm.RequestTypeRefreshUpdatesStatus, nil, nil, d.log)
}

// attributesResponse is the client's answer to an attributes update; its content is not used.
type attributesResponse struct {
	OK string `json:"ok"`
}

// UpdateAttributes sends the tags and labels the server keeps for the client to it; the client held here takes them
// too (on a process that sees no changes, such as a device process, it has no other way to hear of them).
func (d *Local) UpdateAttributes(ctx context.Context, clientID string, attributes models.Attributes) error {
	client, conn, err := d.client(ctx, clientID)
	if err != nil {
		return err
	}
	client.SetAttributes(attributes)
	return comm.SendRequestAndGetResponse(conn, comm.RequestTypeUpdateClientAttributes, attributes, &attributesResponse{}, d.log)
}

// FileGrants returns the grants uploads are made in; the client listener's SFTP server must check
// the same ones.
func (d *Local) FileGrants() *FileGrants {
	return d.grants
}
