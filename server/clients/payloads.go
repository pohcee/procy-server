package clients

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/query"
)

type ClientPayload struct {
	ID                     *string                 `json:"id,omitempty"`
	Name                   *string                 `json:"name,omitempty"`
	Address                *string                 `json:"address,omitempty"`
	ConnectedHost          *string                 `json:"connected_host,omitempty"`
	Hostname               *string                 `json:"hostname,omitempty"`
	OS                     *string                 `json:"os,omitempty"`
	OSFullName             *string                 `json:"os_full_name,omitempty"`
	OSVersion              *string                 `json:"os_version,omitempty"`
	OSArch                 *string                 `json:"os_arch,omitempty"`
	OSFamily               *string                 `json:"os_family,omitempty"`
	OSKernel               *string                 `json:"os_kernel,omitempty"`
	OSVirtualizationSystem *string                 `json:"os_virtualization_system,omitempty"`
	OSVirtualizationRole   *string                 `json:"os_virtualization_role,omitempty"`
	NumCPUs                *int                    `json:"num_cpus,omitempty"`
	CPUFamily              *string                 `json:"cpu_family,omitempty"`
	CPUModel               *string                 `json:"cpu_model,omitempty"`
	CPUModelName           *string                 `json:"cpu_model_name,omitempty"`
	CPUVendor              *string                 `json:"cpu_vendor,omitempty"`
	MemoryTotal            *uint64                 `json:"mem_total,omitempty"`
	Timezone               *string                 `json:"timezone,omitempty"`
	ClientAuthID           *string                 `json:"client_auth_id,omitempty"`
	Version                *string                 `json:"version,omitempty"`
	DisconnectedAt         **time.Time             `json:"disconnected_at,omitempty"`
	LastHeartbeatAt        **time.Time             `json:"last_heartbeat_at,omitempty"`
	ConnectionState        *string                 `json:"connection_state,omitempty"`
	IPv4                   *[]string               `json:"ipv4,omitempty"`
	IPv6                   *[]string               `json:"ipv6,omitempty"`
	Tags                   *[]string               `json:"tags,omitempty"`
	AllowedUserGroups      *[]string               `json:"allowed_user_groups,omitempty"`
	Tunnels                *[]*clienttunnel.Tunnel `json:"tunnels,omitempty"`
	UpdatesStatus          **models.UpdatesStatus  `json:"updates_status,omitempty"`
	IPAddresses            **models.IPAddresses    `json:"ext_ip_addresses,omitempty"`
	ClientConfiguration    **clientconfig.Config   `json:"client_configuration,omitempty"`
	Groups                 *[]string               `json:"groups,omitempty"`
	Labels                 *map[string]string      `json:"labels,omitempty"`
	Connections            *ConnectionsPayload     `json:"connections,omitempty"`
}

// ConnectionsPayload is what a client accepts by its [connections] settings (share/session/PROTOCOL.md section 9).
// Reported is false, with both true, for a client that said nothing: one before this release, or one that accepts
// both.
type ConnectionsPayload struct {
	AcceptFromServer bool `json:"accept_from_server"`
	AcceptPeople     bool `json:"accept_people"`
	Reported         bool `json:"reported"`
}

// connectionsOf reads client.Refuses; the caller holds the client's lock.
func connectionsOf(client *clientdata.Client) *ConnectionsPayload {
	return &ConnectionsPayload{
		AcceptFromServer: !slices.Contains(client.Refuses, chshare.RefuseServer),
		AcceptPeople:     !slices.Contains(client.Refuses, chshare.RefusePeople),
		Reported:         len(client.Refuses) > 0,
	}
}

func ConvertToClientsPayload(clientsList []*clientdata.CalculatedClient, fields []query.FieldsOption) []ClientPayload {
	r := make([]ClientPayload, 0, len(clientsList))
	for _, cur := range clientsList {
		r = append(r, ConvertToClientPayload(cur, fields))
	}
	return r
}

// ConvertToClientPayload returns the requested fields of client. The payload holds copies taken under the client's
// lock, never pointers into the client: it is encoded after the lock is released, while the client may change (a
// cache refresh merging the user groups, the client reporting).
func ConvertToClientPayload(client *clientdata.CalculatedClient, fields []query.FieldsOption) ClientPayload { //nolint:gocyclo
	requestedFields := query.RequestedFields(fields, "clients")
	p := ClientPayload{}

	client.GetLock().RLock()
	defer client.GetLock().RUnlock()

	for field := range OptionsSupportedFields["clients"] {
		if len(fields) > 0 && !requestedFields[field] {
			continue
		}

		switch field {
		case "id":
			p.ID = ptr(client.ID)
		case "name":
			p.Name = ptr(client.Name)
		case "os":
			p.OS = ptr(strings.Clone(client.OS))
		case "os_arch":
			p.OSArch = ptr(client.OSArch)
		case "os_family":
			p.OSFamily = ptr(client.OSFamily)
		case "os_kernel":
			p.OSKernel = ptr(client.OSKernel)
		case "hostname":
			p.Hostname = ptr(client.Hostname)
		case "ipv4":
			p.IPv4 = ptr(slices.Clone(client.IPv4))
		case "ipv6":
			p.IPv6 = ptr(slices.Clone(client.IPv6))
		case "tags":
			p.Tags = ptr(slices.Clone(client.Tags))
		case "labels":
			p.Labels = ptr(maps.Clone(client.Labels))
		case "version":
			p.Version = ptr(client.Version)
		case "address":
			p.Address = ptr(client.Address)
		case "connected_host":
			p.ConnectedHost = ptr(client.ConnectedHost)
		case "tunnels":
			p.Tunnels = ptr(slices.Clone(client.Tunnels))
		case "disconnected_at":
			p.DisconnectedAt = ptr(client.DisconnectedAt)
		case "last_heartbeat_at":
			p.LastHeartbeatAt = ptr(client.LastHeartbeatAt)
		case "client_auth_id":
			p.ClientAuthID = ptr(client.ClientAuthID)
		case "os_full_name":
			p.OSFullName = ptr(client.OSFullName)
		case "os_version":
			p.OSVersion = ptr(client.OSVersion)
		case "os_virtualization_system":
			p.OSVirtualizationSystem = ptr(client.OSVirtualizationSystem)
		case "os_virtualization_role":
			p.OSVirtualizationRole = ptr(client.OSVirtualizationRole)
		case "cpu_family":
			p.CPUFamily = ptr(client.CPUFamily)
		case "cpu_model":
			p.CPUModel = ptr(client.CPUModel)
		case "cpu_model_name":
			p.CPUModelName = ptr(client.CPUModelName)
		case "cpu_vendor":
			p.CPUVendor = ptr(client.CPUVendor)
		case "timezone":
			p.Timezone = ptr(client.Timezone)
		case "num_cpus":
			p.NumCPUs = ptr(client.NumCPUs)
		case "mem_total":
			p.MemoryTotal = ptr(client.MemoryTotal)
		case "allowed_user_groups":
			p.AllowedUserGroups = ptr(slices.Clone(client.AllowedUserGroups))
		case "updates_status":
			// the setters replace these pointers, never what they point to: copying the pointer is enough
			p.UpdatesStatus = ptr(client.UpdatesStatus)
		case "ip_addresses":
			p.IPAddresses = ptr(client.IPAddresses)
		case "client_configuration":
			p.ClientConfiguration = ptr(client.ClientConfiguration.Redacted())
		case "groups":
			p.Groups = ptr(slices.Clone(client.Groups))
		case "connection_state":
			p.ConnectionState = ptr(string(client.GetConnectionState()))
		case "connections":
			p.Connections = connectionsOf(client.Client)
		}
	}
	return p
}

// ptr returns a pointer to a copy of v.
func ptr[T any](v T) *T { return &v }
