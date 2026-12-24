package sshkeys

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"net/http"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
)

// The sign flags of ssh-agent (draft-ietf-sshm-ssh-agent, SSH_AGENT_RSA_SHA2_*): which signature an RSA key makes.
const (
	AgentRSASHA256 uint32 = 2
	AgentRSASHA512 uint32 = 4
)

// MaxUserAuthRequest is the size of the largest request to sign in that is signed (bytes): an 8192-bit RSA key and an
// 8192-bit host key take less than half of it.
const MaxUserAuthRequest = 4096

// Limits of what an attacker could choose in a request: they leave no room for the blocks of a collision of SHA-1, of
// which ssh-rsa signatures are made (see allowedAlgorithm).
const (
	maxSessionID = 64 // SHA-512, the largest exchange hash
	maxUserName  = 255
)

// The methods of RFC 4252 §7 and of OpenSSH's PROTOCOL (2.5, since 8.9), which binds the request to the server's host
// key and which an OpenSSH client uses wherever the server offers it.
const (
	methodPublicKey = "publickey"
	methodHostBound = "publickey-hostbound-v00@openssh.com"
)

const msgUserAuthRequest = 50 // SSH_MSG_USERAUTH_REQUEST

// Error codes of signing (POST /me/ssh-keys/{id}/sign).
const (
	CodeNotUserAuth      = "not_ssh_userauth"
	CodePassphraseNeeded = "passphrase_needed"
	CodeWrongPassphrase  = "wrong_passphrase"
)

// UserAuthRequest is what an SSH client asks a key to sign to sign in with it (RFC 4252 §7).
type UserAuthRequest struct {
	// User is who signs in on the server.
	User string
	// Method is publickey, or publickey-hostbound-v00@openssh.com with HostKey.
	Method string
	// Algorithm is the signature's, which the server is told.
	Algorithm string
	// HostKey is the server's host key that the request is bound to, nil for publickey.
	HostKey ssh.PublicKey
}

func notUserAuth(why string) error {
	return errors2.APIError{HTTPStatus: http.StatusBadRequest, ErrCode: CodeNotUserAuth,
		Message: "only an SSH client's request to sign in with the key can be signed: " + why}
}

// ParseUserAuthRequest checks that data is exactly what an SSH client signs to sign in to a server as somebody with key,
// and nothing else, and that flags (ssh-agent's) ask for the signature that it names. Its errors are 400s with
// CodeNotUserAuth.
//
// That is: string session identifier, byte SSH_MSG_USERAUTH_REQUEST, string user name, string "ssh-connection", string
// "publickey", boolean TRUE, string algorithm, string key; or the same with "publickey-hostbound-v00@openssh.com" and
// then string host key.
func ParseUserAuthRequest(data []byte, key ssh.PublicKey, flags uint32) (*UserAuthRequest, error) {
	if len(data) > MaxUserAuthRequest {
		return nil, notUserAuth("it is too long")
	}
	r := reader{rest: data}
	sessionID := r.string()
	if r.bad || len(sessionID) == 0 || len(sessionID) > maxSessionID {
		return nil, notUserAuth("it doesn't start with an SSH session identifier")
	}
	if r.byte() != msgUserAuthRequest || r.bad {
		return nil, notUserAuth("it isn't a request to sign in")
	}
	user := r.string()
	if r.bad || !validUser(user) {
		return nil, notUserAuth("the user name is invalid")
	}
	if service := r.string(); r.bad || string(service) != "ssh-connection" {
		return nil, notUserAuth("it isn't for the ssh-connection service")
	}
	method := string(r.string())
	if r.bad || method != methodPublicKey && method != methodHostBound {
		return nil, notUserAuth("it isn't a sign-in with a public key")
	}
	if r.byte() != 1 || r.bad {
		return nil, notUserAuth("it doesn't have a signature")
	}
	alg := string(r.string())
	blob := r.string()
	if r.bad {
		return nil, notUserAuth("it is cut short")
	}
	if !bytes.Equal(blob, key.Marshal()) {
		return nil, notUserAuth("it is for another key")
	}
	req := &UserAuthRequest{User: string(user), Method: method, Algorithm: alg}
	if method == methodHostBound {
		hostKey := r.string()
		if r.bad {
			return nil, notUserAuth("it is cut short")
		}
		var err error
		if req.HostKey, err = ssh.ParsePublicKey(hostKey); err != nil {
			return nil, notUserAuth("the server's host key is invalid")
		}
	}
	if len(r.rest) > 0 {
		return nil, notUserAuth("something follows it")
	}
	if err := allowedAlgorithm(key, alg, flags); err != nil {
		return nil, err
	}
	return req, nil
}

func validUser(user []byte) bool {
	if len(user) == 0 || len(user) > maxUserName || !utf8.Valid(user) {
		return false
	}
	return !bytes.ContainsFunc(user, unicode.IsControl)
}

// allowedAlgorithm checks that alg is a signature algorithm of key, and that flags ask for it.
//
// An RSA key signs with rsa-sha2-256 or rsa-sha2-512, or with ssh-rsa (SHA-1) for the servers that know nothing else
// (OpenSSH before 7.2): an OpenSSH client uses that only where the server offers nothing better and the client allows it
// (PubkeyAcceptedAlgorithms). What is signed is a request to sign in with little room for what an attacker chooses, so
// a collision of SHA-1 can't make it something else.
func allowedAlgorithm(key ssh.PublicKey, alg string, flags uint32) error {
	want := uint32(0)
	switch {
	case key.Type() != ssh.KeyAlgoRSA:
		if alg != key.Type() {
			return notUserAuth("the signature algorithm " + quote(alg) + " isn't one of the key")
		}
	case alg == ssh.KeyAlgoRSASHA256:
		want = AgentRSASHA256
	case alg == ssh.KeyAlgoRSASHA512:
		want = AgentRSASHA512
	case alg == ssh.KeyAlgoRSA:
	default:
		return notUserAuth("the signature algorithm " + quote(alg) + " isn't one of the key")
	}
	if flags != want {
		return notUserAuth("the flags ask for another signature than the one named in the request")
	}
	return nil
}

func quote(s string) string {
	if len(s) > 64 || !utf8.ValidString(s) {
		return "(invalid)"
	}
	return `"` + s + `"`
}

// reader reads the fields of the SSH wire format. bad is set by the first that isn't there.
type reader struct {
	rest []byte
	bad  bool
}

func (r *reader) byte() byte {
	if r.bad || len(r.rest) < 1 {
		r.bad = true
		return 0
	}
	b := r.rest[0]
	r.rest = r.rest[1:]
	return b
}

func (r *reader) string() []byte {
	if r.bad || len(r.rest) < 4 {
		r.bad = true
		return nil
	}
	rest, n := r.rest[4:], binary.BigEndian.Uint32(r.rest)
	if int64(n) > int64(len(rest)) {
		r.bad = true
		return nil
	}
	s := rest[:n]
	r.rest = rest[n:]
	return s
}

var (
	// ErrSignPassphraseNeeded is returned by SignUserAuth for a key with a passphrase when none is given.
	ErrSignPassphraseNeeded = errors2.APIError{HTTPStatus: http.StatusBadRequest, ErrCode: CodePassphraseNeeded,
		Message: "the SSH key has a passphrase: give it to sign with the key"}
	// ErrWrongPassphrase is returned by SignUserAuth for a wrong passphrase.
	ErrWrongPassphrase = errors2.APIError{HTTPStatus: http.StatusBadRequest, ErrCode: CodeWrongPassphrase,
		Message: "the passphrase of the SSH key is wrong"}
	// ErrUnreadable is returned by SignUserAuth for a stored key that can't be read, or isn't the one of its record.
	ErrUnreadable = errors.New("the stored SSH key can't be read")
)

// SignUserAuth signs data, a request that ParseUserAuthRequest accepted as req, with private (Service.PrivateKey), the
// private half of public, which is locked with passphrase if hasPassphrase. It clears private.
func SignUserAuth(private []byte, hasPassphrase bool, passphrase string, public ssh.PublicKey, req *UserAuthRequest, data []byte) (*ssh.Signature, error) {
	defer clear(private)
	if hasPassphrase && passphrase == "" {
		return nil, ErrSignPassphraseNeeded
	}
	var raw any
	var err error
	if hasPassphrase {
		raw, err = ssh.ParseRawPrivateKeyWithPassphrase(private, []byte(passphrase))
		if errors.Is(err, x509.IncorrectPasswordError) {
			return nil, ErrWrongPassphrase
		}
	} else {
		raw, err = ssh.ParseRawPrivateKey(private)
	}
	if err != nil {
		return nil, ErrUnreadable
	}
	defer forget(raw)
	signer, err := ssh.NewSignerFromKey(raw)
	if err != nil || !bytes.Equal(signer.PublicKey().Marshal(), public.Marshal()) {
		return nil, ErrUnreadable
	}
	as, ok := signer.(ssh.AlgorithmSigner)
	if !ok {
		return nil, ErrUnreadable
	}
	return as.SignWithAlgorithm(rand.Reader, data, req.Algorithm)
}

// forget overwrites what can be overwritten of a private key that was read. The crypto packages keep copies of their own
// of RSA and ECDSA keys, which are left to the garbage collector.
func forget(key any) {
	switch k := key.(type) {
	case *ed25519.PrivateKey:
		clear(*k)
	case ed25519.PrivateKey:
		clear(k)
	case *rsa.PrivateKey:
		k.D.SetInt64(0)
		for _, p := range k.Primes {
			p.SetInt64(0)
		}
	}
}
