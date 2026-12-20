package chshare

import (
	"encoding/json"
	"fmt"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/models"
)

// ConnectionRequest represents configuration options when initiating client-server connection
type ConnectionRequest struct {
	ID                     string
	Name                   string
	SessionID              string
	OS                     string
	OSFullName             string
	OSVersion              string
	OSVirtualizationSystem string
	OSVirtualizationRole   string
	OSArch                 string
	OSFamily               string
	OSKernel               string
	Version                string
	Hostname               string
	CPUFamily              string
	CPUModel               string
	CPUModelName           string
	CPUVendor              string
	NumCPUs                int
	MemoryTotal            uint64
	Timezone               string
	IPv4                   []string
	IPv6                   []string
	Tags                   []string
	Labels                 map[string]string
	Remotes                []*models.Remote
	ClientConfiguration    *clientconfig.Config

	// ConnectVersion is session.Version when the client handles procy-connect channels and has a readable device
	// key, else 0 (every client before it). The server sends a procy-connect channel only to a client with 1 or more.
	ConnectVersion int
	// DeviceKey is the fingerprint of the client's device key (share/session); "" with ConnectVersion 0.
	DeviceKey string
}

func DecodeConnectionRequest(b []byte) (*ConnectionRequest, error) {
	c := &ConnectionRequest{}
	err := json.Unmarshal(b, c)
	if err != nil {
		return nil, fmt.Errorf("Invalid JSON config")
	}
	return c, nil
}

func EncodeConnectionRequest(c *ConnectionRequest) ([]byte, error) {
	return json.Marshal(c)
}
