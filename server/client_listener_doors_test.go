package chserver

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	chshare "github.com/pohcee/procy-server/share"
	sharedoors "github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/models"
)

const doorsDeviceKey = "SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU"

// fakeDoors is a DoorsService that accepts every entry channel and counts what it gets.
type fakeDoors struct {
	mu       sync.Mutex
	channels int
	denials  []sharedoors.Denials
	synced   []string
	gone     []string
	accepted chan struct{}
}

func newFakeDoors() *fakeDoors { return &fakeDoors{accepted: make(chan struct{}, 10)} }

func (f *fakeDoors) HandleEntryChannel(_ *clientdata.Client, ch ssh.NewChannel) {
	f.mu.Lock()
	f.channels++
	f.mu.Unlock()
	c, reqs, err := ch.Accept()
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	f.accepted <- struct{}{}
	_ = c.Close()
}

func (f *fakeDoors) HandleDenials(_ *clientdata.Client, d sharedoors.Denials) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.denials = append(f.denials, d)
}

func (f *fakeDoors) Sync(_ context.Context, clientID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.synced = append(f.synced, clientID)
}

func (f *fakeDoors) ClientGone(c *clientdata.Client) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gone = append(f.gone, c.GetID())
}

func (f *fakeDoors) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.channels
}

func doorsClient(req chshare.ConnectionRequest) *clientdata.Client {
	return clientdata.NewClientFromConnRequest(context.Background(), nil, "a", "c1", &req, "", "", nil, testLog)
}

var (
	newDoorsClient = chshare.ConnectionRequest{ConnectVersion: 1, DeviceKey: doorsDeviceKey, DoorsVersion: 1}
	oldDoorsClient = chshare.ConnectionRequest{ConnectVersion: 1, DeviceKey: doorsDeviceKey}
)

// connectDoorsDevice returns the device's end of an SSH connection whose channels cl handles as client's.
func connectDoorsDevice(t *testing.T, cl *ClientListener, client *clientdata.Client) ssh.Conn {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(key)
	require.NoError(t, err)
	serverConfig := &ssh.ServerConfig{NoClientAuth: true}
	serverConfig.AddHostKey(signer)

	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		conn, chans, reqs, err := ssh.NewServerConn(c, serverConfig)
		if err != nil {
			_ = c.Close()
			return
		}
		go ssh.DiscardRequests(reqs)
		cl.handleClientChannels(client, conn, testLog, chans, nil)
	}()

	c, err := net.Dial("tcp", l.Addr().String())
	require.NoError(t, err)
	device, _, reqs, err := ssh.NewClientConn(c, "", &ssh.ClientConfig{HostKeyCallback: ssh.FixedHostKey(signer.PublicKey())})
	require.NoError(t, err)
	t.Cleanup(func() { _ = device.Close() })
	go ssh.DiscardRequests(reqs)
	return device
}

func openDoor(device ssh.Conn) error {
	data, _ := json.Marshal(sharedoors.EntryOpen{V: 1, DoorID: "d1", SourceIP: "192.0.2.31", SourcePort: 40000})
	ch, reqs, err := device.OpenChannel(sharedoors.ChannelEntry, data)
	if err != nil {
		return err
	}
	go ssh.DiscardRequests(reqs)
	_ = ch.Close()
	return nil
}

func requireRefused(t *testing.T, err error) {
	t.Helper()
	var refused *ssh.OpenChannelError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, ssh.UnknownChannelType, refused.Reason)
}

// With [doors] off, procy-door is refused as every unknown type is (#69).
func TestDoorChannelOnlyWhenEnabled(t *testing.T) {
	device := connectDoorsDevice(t, &ClientListener{logger: testLog, server: &listenerServices{}}, doorsClient(newDoorsClient))
	requireRefused(t, openDoor(device))
}

// A client that didn't say DoorsVersion >= 1 and opens procy-door anyway is refused, and the doors service never sees
// the channel.
func TestDoorChannelFromOldClient(t *testing.T) {
	doors := newFakeDoors()
	cl := &ClientListener{logger: testLog, server: &listenerServices{doors: doors}}
	for _, req := range []chshare.ConnectionRequest{oldDoorsClient, {}, {DoorsVersion: 1}} {
		device := connectDoorsDevice(t, cl, doorsClient(req))
		requireRefused(t, openDoor(device))
	}
	assert.Equal(t, 0, doors.count())

	device := connectDoorsDevice(t, cl, doorsClient(newDoorsClient))
	require.NoError(t, openDoor(device))
	assert.Equal(t, 1, doors.count())
}

// An SFTP session channel is served in its own goroutine: a door opens while a transfer is open.
func TestUploadDoesNotBlockDoors(t *testing.T) {
	doors := newFakeDoors()
	cl := &ClientListener{logger: testLog, server: &listenerServices{doors: doors}}
	device := connectDoorsDevice(t, cl, doorsClient(newDoorsClient))

	ch, reqs, err := device.OpenChannel("session", nil)
	require.NoError(t, err)
	go ssh.DiscardRequests(reqs)
	ok, err := ch.SendRequest("subsystem", true, ssh.Marshal(struct{ Name string }{"sftp"}))
	require.NoError(t, err)
	require.True(t, ok)
	sc, err := sftp.NewClientPipe(ch, ch)
	require.NoError(t, err)
	defer sc.Close()

	done := make(chan error, 1)
	go func() { done <- openDoor(device) }()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("the door didn't open within 1 s while an SFTP session was open")
	}
}

// door_denials go to the doors service only from a client that takes doors.
func TestDoorDenialsRequest(t *testing.T) {
	doors := newFakeDoors()
	cl := &ClientListener{logger: testLog, server: &listenerServices{doors: doors}}
	payload, _ := json.Marshal(sharedoors.Denials{Items: []sharedoors.Denial{{DoorID: "d1", SourceIP: "192.0.2.9", Attempts: 3}}})

	cl.doorDenials(doorsClient(oldDoorsClient), payload)
	cl.doorDenials(doorsClient(newDoorsClient), []byte("not json"))
	cl.doorDenials(doorsClient(newDoorsClient), payload)
	(&ClientListener{logger: testLog, server: &listenerServices{}}).doorDenials(doorsClient(newDoorsClient), payload)

	doors.mu.Lock()
	defer doors.mu.Unlock()
	require.Len(t, doors.denials, 1)
	assert.Equal(t, 3, doors.denials[0].Items[0].Attempts)
}

// put_capabilities carries DoorsVersion only with [doors] enabled: VersionFailover, which clients of version 1 take too
// (they check >= 1).
func TestCapabilitiesDoors(t *testing.T) {
	caps := &models.Capabilities{MonitoringVersion: 1}

	off := &ClientListener{logger: testLog, server: &listenerServices{capabilities: caps}}
	b, err := off.capabilitiesPayload()
	require.NoError(t, err)
	assert.NotContains(t, string(b), "DoorsVersion")

	on := &ClientListener{logger: testLog, server: &listenerServices{capabilities: caps, doors: newFakeDoors()}}
	b, err = on.capabilitiesPayload()
	require.NoError(t, err)
	var got models.Capabilities
	require.NoError(t, json.Unmarshal(b, &got))
	assert.Equal(t, sharedoors.VersionFailover, got.DoorsVersion)
	assert.GreaterOrEqual(t, got.DoorsVersion, sharedoors.Version)
	assert.Equal(t, 1, got.MonitoringVersion)
	assert.Equal(t, 0, caps.DoorsVersion, "the shared capabilities are not changed")
}

// After connect, the doors of a client that takes doors are synced; nothing is sent to any other.
func TestSyncDoorsOnConnect(t *testing.T) {
	doors := newFakeDoors()
	cl := &ClientListener{logger: testLog, server: &listenerServices{doors: doors}}
	cl.syncDoors(doorsClient(oldDoorsClient))
	cl.syncDoors(doorsClient(newDoorsClient))
	require.Eventually(t, func() bool {
		doors.mu.Lock()
		defer doors.mu.Unlock()
		return len(doors.synced) == 1
	}, time.Second, 10*time.Millisecond)

	(&ClientListener{logger: testLog, server: &listenerServices{}}).syncDoors(doorsClient(newDoorsClient)) // off: no panic
}

// After a client that takes doors goes away, the doors service forgets it; nothing is asked for any other.
func TestDoorsClientGone(t *testing.T) {
	doors := newFakeDoors()
	cl := &ClientListener{logger: testLog, server: &listenerServices{doors: doors}}
	cl.doorsClientGone(doorsClient(oldDoorsClient))
	cl.doorsClientGone(doorsClient(newDoorsClient))
	require.Eventually(t, func() bool {
		doors.mu.Lock()
		defer doors.mu.Unlock()
		return len(doors.gone) == 1
	}, time.Second, 10*time.Millisecond)

	(&ClientListener{logger: testLog, server: &listenerServices{}}).doorsClientGone(doorsClient(newDoorsClient)) // off: no panic
}
