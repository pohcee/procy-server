package sshkeys_test

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"io"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/sshkeys"
)

// userAuthBlob is what an SSH client signs (RFC 4252 §7).
type userAuthBlob struct {
	Session []byte
	Msg     uint8
	User    string
	Service string
	Method  string
	Sign    bool
	Algo    string
	PubKey  []byte
}

func blob(key ssh.PublicKey, alg string, change ...func(*userAuthBlob)) []byte {
	b := userAuthBlob{Session: make([]byte, 32), Msg: 50, User: "root", Service: "ssh-connection", Method: "publickey",
		Sign: true, Algo: alg, PubKey: key.Marshal()}
	for _, f := range change {
		f(&b)
	}
	return ssh.Marshal(b)
}

func newKey(t *testing.T, kind string) crypto.Signer {
	t.Helper()
	var k crypto.Signer
	var err error
	switch kind {
	case "ed25519":
		_, k, err = ed25519.GenerateKey(rand.Reader)
	case "ecdsa":
		k, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case "rsa":
		k, err = rsa.GenerateKey(rand.Reader, 2048)
	}
	require.NoError(t, err)
	return k
}

func publicOf(t *testing.T, k crypto.Signer) ssh.PublicKey {
	t.Helper()
	signer, err := ssh.NewSignerFromKey(k)
	require.NoError(t, err)
	return signer.PublicKey()
}

func requireNotUserAuth(t *testing.T, err error) {
	t.Helper()
	var ae errors2.APIError
	require.ErrorAs(t, err, &ae)
	assert.Equal(t, sshkeys.CodeNotUserAuth, ae.ErrCode, ae.Message)
	assert.Equal(t, 400, ae.HTTPStatus)
}

func TestParseUserAuthRequestAccepts(t *testing.T) {
	ed := publicOf(t, newKey(t, "ed25519"))
	ec := publicOf(t, newKey(t, "ecdsa"))
	rs := publicOf(t, newKey(t, "rsa"))
	for name, tc := range map[string]struct {
		key   ssh.PublicKey
		alg   string
		flags uint32
	}{
		"ed25519":      {ed, ssh.KeyAlgoED25519, 0},
		"ecdsa":        {ec, ssh.KeyAlgoECDSA256, 0},
		"rsa-sha2-256": {rs, ssh.KeyAlgoRSASHA256, sshkeys.AgentRSASHA256},
		"rsa-sha2-512": {rs, ssh.KeyAlgoRSASHA512, sshkeys.AgentRSASHA512},
		"ssh-rsa":      {rs, ssh.KeyAlgoRSA, 0},
	} {
		t.Run(name, func(t *testing.T) {
			req, err := sshkeys.ParseUserAuthRequest(blob(tc.key, tc.alg), tc.key, tc.flags)
			require.NoError(t, err)
			assert.Equal(t, sshkeys.UserAuthRequest{User: "root", Method: "publickey", Algorithm: tc.alg}, *req)
		})
	}
	t.Run("bound to the host key", func(t *testing.T) {
		host := publicOf(t, newKey(t, "ed25519"))
		data := append(blob(ed, ssh.KeyAlgoED25519, func(b *userAuthBlob) { b.Method = "publickey-hostbound-v00@openssh.com" }),
			ssh.Marshal(struct{ K []byte }{host.Marshal()})...)
		req, err := sshkeys.ParseUserAuthRequest(data, ed, 0)
		require.NoError(t, err)
		assert.Equal(t, host.Marshal(), req.HostKey.Marshal())
		assert.Equal(t, "publickey-hostbound-v00@openssh.com", req.Method)
	})
}

func TestParseUserAuthRequestRefuses(t *testing.T) {
	ed := publicOf(t, newKey(t, "ed25519"))
	rs := publicOf(t, newKey(t, "rsa"))
	other := publicOf(t, newKey(t, "ed25519"))
	good := blob(ed, ssh.KeyAlgoED25519)
	hostBound := blob(ed, ssh.KeyAlgoED25519, func(b *userAuthBlob) { b.Method = "publickey-hostbound-v00@openssh.com" })
	for name, tc := range map[string]struct {
		data  []byte
		key   ssh.PublicKey
		flags uint32
	}{
		"empty":                {nil, ed, 0},
		"trailing bytes":       {append(good[:len(good):len(good)], 0), ed, 0},
		"cut short":            {good[:len(good)-1], ed, 0},
		"wrong message":        {blob(ed, ssh.KeyAlgoED25519, func(b *userAuthBlob) { b.Msg = 51 }), ed, 0},
		"other service":        {blob(ed, ssh.KeyAlgoED25519, func(b *userAuthBlob) { b.Service = "ssh-userauth" }), ed, 0},
		"other method":         {blob(ed, ssh.KeyAlgoED25519, func(b *userAuthBlob) { b.Method = "hostbased" }), ed, 0},
		"FALSE":                {blob(ed, ssh.KeyAlgoED25519, func(b *userAuthBlob) { b.Sign = false }), ed, 0},
		"other key":            {blob(other, ssh.KeyAlgoED25519), ed, 0},
		"no session":           {blob(ed, ssh.KeyAlgoED25519, func(b *userAuthBlob) { b.Session = nil }), ed, 0},
		"long session":         {blob(ed, ssh.KeyAlgoED25519, func(b *userAuthBlob) { b.Session = make([]byte, 65) }), ed, 0},
		"no user":              {blob(ed, ssh.KeyAlgoED25519, func(b *userAuthBlob) { b.User = "" }), ed, 0},
		"control in user":      {blob(ed, ssh.KeyAlgoED25519, func(b *userAuthBlob) { b.User = "a\nb" }), ed, 0},
		"long user":            {blob(ed, ssh.KeyAlgoED25519, func(b *userAuthBlob) { b.User = string(make([]byte, 256)) }), ed, 0},
		"oversize":             {blob(ed, ssh.KeyAlgoED25519, func(b *userAuthBlob) { b.Session = make([]byte, 5000) }), ed, 0},
		"other algorithm":      {blob(ed, ssh.KeyAlgoRSASHA256), ed, 0},
		"flags of ed25519":     {good, ed, sshkeys.AgentRSASHA256},
		"rsa without flags":    {blob(rs, ssh.KeyAlgoRSASHA256), rs, 0},
		"rsa other flags":      {blob(rs, ssh.KeyAlgoRSASHA256), rs, sshkeys.AgentRSASHA512},
		"rsa both flags":       {blob(rs, ssh.KeyAlgoRSASHA512), rs, sshkeys.AgentRSASHA256 | sshkeys.AgentRSASHA512},
		"ssh-rsa with flags":   {blob(rs, ssh.KeyAlgoRSA), rs, sshkeys.AgentRSASHA256},
		"certificate":          {blob(ed, ssh.CertAlgoED25519v01), ed, 0},
		"bound without key":    {hostBound, ed, 0},
		"bound bad key":        {append(hostBound[:len(hostBound):len(hostBound)], ssh.Marshal(struct{ K []byte }{[]byte("x")})...), ed, 0},
		"a string, not a blob": {[]byte("SSHSIG"), ed, 0},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := sshkeys.ParseUserAuthRequest(tc.data, tc.key, tc.flags)
			requireNotUserAuth(t, err)
		})
	}
}

// agentSigner signs as the command line's agent does: it asks the server, which checks what is signed.
type agentSigner struct {
	t       *testing.T
	public  ssh.PublicKey
	private []byte // as stored
	locked  bool
	seen    []string
}

func (s *agentSigner) PublicKey() ssh.PublicKey { return s.public }

func (s *agentSigner) Sign(r io.Reader, data []byte) (*ssh.Signature, error) {
	return s.SignWithAlgorithm(r, data, s.public.Type())
}

func (s *agentSigner) SignWithAlgorithm(_ io.Reader, data []byte, alg string) (*ssh.Signature, error) {
	flags := map[string]uint32{ssh.KeyAlgoRSASHA256: sshkeys.AgentRSASHA256, ssh.KeyAlgoRSASHA512: sshkeys.AgentRSASHA512}[alg]
	req, err := sshkeys.ParseUserAuthRequest(data, s.public, flags)
	if err != nil {
		return nil, err
	}
	s.seen = append(s.seen, req.User+" "+req.Algorithm)
	passphrase := ""
	if s.locked {
		passphrase = "pass phrase"
	}
	return sshkeys.SignUserAuth(append([]byte(nil), s.private...), s.locked, passphrase, s.public, req, data)
}

// What a real SSH client signs is accepted, and the signature lets it in.
func TestSignUserAuthSignsIn(t *testing.T) {
	for _, kind := range []string{"ed25519", "ecdsa", "rsa"} {
		t.Run(kind, func(t *testing.T) {
			k := newKey(t, kind)
			block, err := ssh.MarshalPrivateKeyWithPassphrase(k, "", []byte("pass phrase"))
			require.NoError(t, err)
			s := &agentSigner{t: t, public: publicOf(t, k), private: pem.EncodeToMemory(block), locked: true}
			signIn(t, s)
			want := map[string]string{"ed25519": "ssh-ed25519", "ecdsa": "ecdsa-sha2-nistp256", "rsa": "rsa-sha2-256"}[kind]
			assert.Equal(t, []string{"jane " + want}, s.seen)
		})
	}
}

func signIn(t *testing.T, s *agentSigner) {
	t.Helper()
	hostKey, err := ssh.NewSignerFromKey(newKey(t, "ed25519"))
	require.NoError(t, err)
	config := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if string(key.Marshal()) == string(s.public.Marshal()) {
			return nil, nil
		}
		return nil, io.EOF
	}}
	config.AddHostKey(hostKey)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	done := make(chan error, 1)
	go func() {
		a, err := l.Accept()
		if err != nil {
			done <- err
			return
		}
		defer a.Close()
		conn, chans, reqs, err := ssh.NewServerConn(a, config)
		if err == nil {
			go ssh.DiscardRequests(reqs)
			go func() {
				for c := range chans {
					_ = c.Reject(ssh.Prohibited, "no")
				}
			}()
			_ = conn.Close()
		}
		done <- err
	}()
	b, err := net.Dial("tcp", l.Addr().String())
	require.NoError(t, err)
	defer b.Close()
	conn, _, _, err := ssh.NewClientConn(b, "device", &ssh.ClientConfig{User: "jane", Auth: []ssh.AuthMethod{ssh.PublicKeys(s)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey()}) //nolint:gosec // a test
	require.NoError(t, err)
	_ = conn.Close()
	require.NoError(t, <-done)
}

func TestSignUserAuthPassphrase(t *testing.T) {
	k := newKey(t, "ed25519")
	public := publicOf(t, k)
	block, err := ssh.MarshalPrivateKeyWithPassphrase(k, "", []byte("pass phrase"))
	require.NoError(t, err)
	locked := pem.EncodeToMemory(block)
	data := blob(public, ssh.KeyAlgoED25519)
	req, err := sshkeys.ParseUserAuthRequest(data, public, 0)
	require.NoError(t, err)

	_, err = sshkeys.SignUserAuth(append([]byte(nil), locked...), true, "", public, req, data)
	assert.ErrorIs(t, err, sshkeys.ErrSignPassphraseNeeded)
	_, err = sshkeys.SignUserAuth(append([]byte(nil), locked...), true, "wrong", public, req, data)
	assert.ErrorIs(t, err, sshkeys.ErrWrongPassphrase)
	private := append([]byte(nil), locked...)
	sig, err := sshkeys.SignUserAuth(private, true, "pass phrase", public, req, data)
	require.NoError(t, err)
	require.NoError(t, public.Verify(data, sig))
	assert.Equal(t, make([]byte, len(private)), private, "cleared")

	// another key than the record's is refused
	_, err = sshkeys.SignUserAuth(append([]byte(nil), locked...), true, "pass phrase", publicOf(t, newKey(t, "ed25519")), req, data)
	assert.ErrorIs(t, err, sshkeys.ErrUnreadable)
}
