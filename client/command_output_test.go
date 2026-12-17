package chclient

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/comm"
)

// outputConn is a connection to a server that, like the real one, handles a result only once the output channels of
// its job have ended, and answers the ping behind the result after that.
type outputConn struct {
	ssh.Conn
	open      sync.WaitGroup
	confirmed chan error
}

type outputChannel struct {
	ssh.Channel
	end func()
}

func (c outputChannel) Write(p []byte) (int, error) { return len(p), nil }
func (c outputChannel) Close() error                { c.end(); return nil }

func (c *outputConn) OpenChannel(string, []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	c.open.Add(1)
	reqs := make(chan *ssh.Request)
	close(reqs)
	return outputChannel{end: sync.OnceFunc(c.open.Done)}, reqs, nil
}

func (c *outputConn) SendRequest(name string, _ bool, _ []byte) (bool, []byte, error) {
	if name != comm.RequestTypePing {
		return true, nil, nil
	}
	ended := make(chan struct{})
	go func() { c.open.Wait(); close(ended) }()
	var err error
	select {
	case <-ended:
	case <-time.After(time.Second):
		err = errors.New("the output channels are still open")
	}
	c.confirmed <- err
	return true, nil, nil
}

// The client ends a job's output before it waits for the server to confirm the result: the server waits for that end,
// so otherwise each waits for the other.
func TestOutputEndsBeforeTheResultIsConfirmed(t *testing.T) {
	config := getDefaultValidMinConfig()
	config.Client.DataDir = t.TempDir()
	config.RemoteCommands.SendBackLimit = 1024
	require.NoError(t, PrepareDirs(&config))
	execMock := NewCmdExecutorMock()
	execMock.ReturnPID = 123
	execMock.ReturnStdOut = []string{"output"}
	conn := &outputConn{confirmed: make(chan error, 1)}
	c := Client{cmdExec: execMock, sshConnection: conn, Logger: testLog, configHolder: &config}

	_, err := c.HandleRunCmdRequest(context.Background(), conn, []byte(jobToRunJSON))
	require.NoError(t, err)
	select {
	case err := <-conn.confirmed:
		assert.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("no result was sent")
	}
}
