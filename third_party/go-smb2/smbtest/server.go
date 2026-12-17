// Package smbtest has an SMB server for tests. It really signs in, signs and encrypts, and everything that it answers
// can be changed, so that a client can be tested against a server that lies. It has no files: a test answers the requests
// for them.
package smbtest

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/asn1"
	"encoding/binary"
	"hash"
	"io"
	"net"
	"slices"
	"sync"
	"testing"

	"github.com/cloudsoda/go-smb2/internal/crypto/ccm"
	"github.com/cloudsoda/go-smb2/internal/crypto/cmac"
	"github.com/cloudsoda/go-smb2/internal/ntlm"
	"github.com/cloudsoda/go-smb2/internal/smb2"
	"github.com/cloudsoda/go-smb2/internal/spnego"
	"github.com/cloudsoda/go-smb2/internal/utf16le"
)

// Commands, as in Request.Command.
const (
	Negotiate      = smb2.SMB2_NEGOTIATE
	SessionSetup   = smb2.SMB2_SESSION_SETUP
	TreeConnect    = smb2.SMB2_TREE_CONNECT
	Create         = smb2.SMB2_CREATE
	Close          = smb2.SMB2_CLOSE
	Read           = smb2.SMB2_READ
	Write          = smb2.SMB2_WRITE
	Ioctl          = smb2.SMB2_IOCTL
	QueryDirectory = smb2.SMB2_QUERY_DIRECTORY
	QueryInfo      = smb2.SMB2_QUERY_INFO
	SetInfo        = smb2.SMB2_SET_INFO
)

// Flags of the answer to a sign-in.
const (
	FlagGuest   = smb2.SMB2_SESSION_FLAG_IS_GUEST
	FlagNull    = smb2.SMB2_SESSION_FLAG_IS_NULL
	FlagEncrypt = smb2.SMB2_SESSION_FLAG_ENCRYPT_DATA
)

// Statuses of answers.
const (
	StatusMoreProcessing = 0xC0000016
	StatusLogonFailure   = 0xC000006D
	StatusBadNetworkName = 0xC00000CC
	StatusNotSupported   = 0xC00000BB
	StatusInvalid        = 0xC000000D
)

const sessionID = 0x1234

// Server is an SMB server. Its zero value speaks SMB 3.1.1 without encryption, and lets "user" in with "password".
type Server struct {
	User, Password string
	Dialect        uint16 // what it chooses; 0x0311 if 0
	Cipher         uint16 // 1: AES-128-CCM, 2: AES-128-GCM, 0: it can't encrypt
	MaxSize        uint32 // of reads, writes and lists; 1 MiB if 0
	FirstFlags     uint16 // in the first answer to a sign-in
	LastFlags      uint16 // in the last one
	ShareType      uint8  // 1 (a folder) if 0
	SignInStatus   uint32 // instead of success, with the right password
	TreeStatus     uint32
	NoSession      bool // doesn't sign its answers, like somebody in the middle who doesn't know the password

	// RealDialect is what the server says that it has chosen when the client asks again, in a signed question. It differs
	// from Dialect if somebody in the middle has changed the first answer. 0: the server doesn't know that question.
	RealDialect uint16

	// Handle answers everything after the share was opened. The result is an answer with its header, whose command,
	// message id and so on are filled in; nil: StatusNotSupported.
	Handle func(r Request) []byte
	// Change may change any answer before it is signed and encrypted. nil: no answer.
	Change func(r Request, answer []byte) []byte

	mu       sync.Mutex
	requests []Request
	conn     net.Conn
}

// Conn returns the server's end of the connection, for Handle and Change.
func (s *Server) Conn() net.Conn { return s.conn }

// Request is what the client has sent.
type Request struct {
	Command   uint16
	Encrypted bool
	Packet    []byte // with its header of 64 bytes
}

// Requests returns what has come so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

// Dial returns the client's end of a connection to s, which ends with the test.
func (s *Server) Dial(t testing.TB) net.Conn {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			close(accepted)
			return
		}
		accepted <- c
	}()
	client, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	server, ok := <-accepted
	if !ok {
		t.Fatal("no connection")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer server.Close()
		s.Serve(server)
	}()
	t.Cleanup(func() {
		_ = client.Close()
		_ = server.Close()
		<-done
	})
	return client
}

type connection struct {
	*Server
	net.Conn
	ntlm      *ntlm.Server
	preauth   [64]byte
	signer    hash.Hash
	encrypter cipher.AEAD
	decrypter cipher.AEAD
}

// Serve answers the requests of one client.
func (s *Server) Serve(conn net.Conn) {
	if s.Dialect == 0 {
		s.Dialect = smb2.SMB311
	}
	if s.MaxSize == 0 {
		s.MaxSize = 1 << 20
	}
	if s.User == "" {
		s.User, s.Password = "user", "password"
	}
	c := &connection{Server: s, Conn: conn, ntlm: ntlm.NewServer("NAS")}
	c.ntlm.AddAccount(s.User, s.Password)
	s.conn = conn
	for c.one() == nil {
	}
}

func (c *connection) one() error {
	var length [4]byte
	if _, err := io.ReadFull(c.Conn, length[:]); err != nil {
		return err
	}
	pkt := make([]byte, binary.BigEndian.Uint32(length[:]))
	if _, err := io.ReadFull(c.Conn, pkt); err != nil {
		return err
	}
	r := Request{Packet: pkt}
	if t := smb2.TransformCodec(pkt); !t.IsInvalid() {
		plain, err := c.decrypter.Open(nil, t.Nonce(c.decrypter.NonceSize()),
			slices.Concat(t.EncryptedData(), t.Signature()), t.AssociatedData())
		if err != nil {
			return err
		}
		r.Packet, r.Encrypted = plain, true
	}
	r.Command = smb2.PacketCodec(r.Packet).Command()
	c.mu.Lock()
	c.requests = append(c.requests, r)
	c.mu.Unlock()

	answer := c.answer(r)
	head, req := smb2.PacketCodec(answer), smb2.PacketCodec(r.Packet)
	head.SetProtocolId()
	head.SetStructureSize()
	head.SetCommand(r.Command)
	head.SetCreditCharge(req.CreditCharge())
	head.SetCreditResponse(max(req.CreditRequest(), 1))
	head.SetFlags(smb2.SMB2_FLAGS_SERVER_TO_REDIR)
	head.SetMessageId(req.MessageId())
	head.SetTreeId(req.TreeId())
	if r.Command == TreeConnect {
		head.SetTreeId(7)
	}
	if r.Command != Negotiate {
		head.SetSessionId(sessionID)
	}
	if c.Change != nil {
		if answer = c.Change(r, answer); answer == nil {
			return nil
		}
		head = answer
	}
	if r.Command == Negotiate || r.Command == SessionSetup && head.Status() == StatusMoreProcessing {
		c.hash(answer)
	}
	if c.signer != nil && !c.NoSession && !r.Encrypted && len(answer) >= 64 {
		head.SetFlags(head.Flags() | smb2.SMB2_FLAGS_SIGNED)
		head.SetSignature(make([]byte, 16))
		c.signer.Reset()
		c.signer.Write(answer)
		head.SetSignature(c.signer.Sum(nil))
	}
	if r.Encrypted {
		answer = c.encrypt(answer)
	}
	return c.send(answer)
}

func (c *connection) send(pkt []byte) error {
	_, err := c.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(pkt))), pkt...))
	return err
}

func (c *connection) encrypt(pkt []byte) []byte {
	out := make([]byte, 52)
	t := smb2.TransformCodec(out)
	t.SetProtocolId()
	_, _ = rand.Read(t.Nonce(c.encrypter.NonceSize()))
	t.SetOriginalMessageSize(uint32(len(pkt)))
	t.SetFlags(smb2.Encrypted)
	t.SetSessionId(sessionID)
	sealed := c.encrypter.Seal(nil, t.Nonce(c.encrypter.NonceSize()), pkt, t.AssociatedData())
	t.SetSignature(sealed[len(pkt):])
	return append(out, sealed[:len(pkt)]...)
}

// Bytes are the contents of an answer.
type Bytes []byte

func (b Bytes) Size() int       { return len(b) }
func (b Bytes) Encode(p []byte) { copy(p, b) }

// Encode returns an answer as Handle wants it.
func Encode(p smb2.Packet) []byte {
	b := make([]byte, p.Size())
	p.Encode(b)
	return b
}

// Refuse returns the answer that something failed with a status.
func Refuse(status uint32) []byte {
	return Encode(&smb2.ErrorResponse{PacketHeader: smb2.PacketHeader{Status: status}})
}

// RefuseWith returns Refuse with data, which is in a context of its own from SMB 3.1.1 on.
func RefuseWith(status uint32, data []byte, dialect uint16) []byte {
	b := Refuse(status)[:64+8]
	if dialect == smb2.SMB311 {
		b[64+2] = 1
		data = append(binary.LittleEndian.AppendUint64(nil, uint64(len(data))), data...)
	}
	binary.LittleEndian.PutUint32(b[64+4:], uint32(len(data)))
	return append(b, data...)
}

func (c *connection) hash(pkt []byte) {
	h := sha512.New()
	h.Write(c.preauth[:])
	h.Write(pkt)
	h.Sum(c.preauth[:0])
}

func (c *connection) answer(r Request) []byte {
	data := r.Packet[64:]
	switch r.Command {
	case Negotiate:
		c.hash(r.Packet)
		res := &smb2.NegotiateResponse{
			SecurityMode: smb2.SMB2_NEGOTIATE_SIGNING_ENABLED, DialectRevision: c.Dialect,
			Capabilities: smb2.SMB2_GLOBAL_CAP_LARGE_MTU, MaxTransactSize: c.MaxSize, MaxReadSize: c.MaxSize, MaxWriteSize: c.MaxSize,
			SystemTime: &smb2.Filetime{}, ServerStartTime: &smb2.Filetime{},
		}
		if c.Cipher != 0 {
			res.Capabilities |= smb2.SMB2_GLOBAL_CAP_ENCRYPTION
		}
		if c.Dialect == smb2.SMB311 {
			res.Contexts = append(res.Contexts, &smb2.HashContext{HashAlgorithms: []uint16{smb2.SHA512}, HashSalt: make([]byte, 32)})
			if c.Cipher != 0 {
				res.Contexts = append(res.Contexts, &smb2.CipherContext{Ciphers: []uint16{c.Cipher}})
			}
		}
		return Encode(res)
	case SessionSetup:
		c.hash(r.Packet)
		return c.signIn(smb2.SessionSetupRequestDecoder(data).SecurityBuffer())
	case TreeConnect:
		if c.TreeStatus != 0 {
			return Refuse(c.TreeStatus)
		}
		return Encode(&smb2.TreeConnectResponse{ShareType: max(c.ShareType, smb2.SMB2_SHARE_TYPE_DISK)})
	case Ioctl:
		if binary.LittleEndian.Uint32(data[4:]) == 0x00140204 && c.RealDialect != 0 { // FSCTL_VALIDATE_NEGOTIATE_INFO
			info := make([]byte, 24)
			caps := uint32(smb2.SMB2_GLOBAL_CAP_LARGE_MTU)
			if c.Cipher != 0 {
				caps |= smb2.SMB2_GLOBAL_CAP_ENCRYPTION
			}
			binary.LittleEndian.PutUint32(info, caps)
			binary.LittleEndian.PutUint16(info[20:], smb2.SMB2_NEGOTIATE_SIGNING_ENABLED)
			binary.LittleEndian.PutUint16(info[22:], c.RealDialect)
			return Encode(&smb2.IoctlResponse{FileId: &smb2.FileId{}, Input: Bytes(nil), Output: Bytes(info)})
		}
	case smb2.SMB2_LOGOFF:
		return Encode(&smb2.LogoffResponse{})
	}
	if c.Handle != nil {
		if b := c.Handle(r); b != nil {
			return b
		}
	}
	return Refuse(StatusNotSupported)
}

func (c *connection) signIn(token []byte) []byte {
	if init, err := spnego.DecodeNegTokenInit(token); err == nil {
		challenge, err := c.ntlm.Challenge(init.MechToken)
		if err != nil {
			return Refuse(StatusInvalid)
		}
		out, _ := spnego.EncodeNegTokenResp(1, spnego.NlmpOid, challenge, nil)
		return Encode(&smb2.SessionSetupResponse{
			PacketHeader: smb2.PacketHeader{Status: StatusMoreProcessing}, SessionFlags: c.FirstFlags, SecurityBuffer: out})
	}
	resp, err := spnego.DecodeNegTokenResp(token)
	if err != nil {
		return Refuse(StatusInvalid)
	}
	if !c.NoSession {
		if err = c.ntlm.Authenticate(bytes.Clone(resp.ResponseToken)); err != nil {
			return Refuse(StatusLogonFailure)
		}
		c.keys(c.ntlm.Session().SessionKey())
	}
	if c.SignInStatus != 0 {
		return Refuse(c.SignInStatus)
	}
	out, _ := spnego.EncodeNegTokenResp(asn1.Enumerated(0), nil, nil, nil)
	return Encode(&smb2.SessionSetupResponse{SessionFlags: c.LastFlags, SecurityBuffer: out})
}

func (c *connection) keys(key []byte) {
	var sign, in, out []byte
	switch c.Dialect {
	case smb2.SMB311:
		sign = kdf(key, "SMBSigningKey\x00", c.preauth[:])
		in, out = kdf(key, "SMBC2SCipherKey\x00", c.preauth[:]), kdf(key, "SMBS2CCipherKey\x00", c.preauth[:])
	case smb2.SMB300, smb2.SMB302:
		sign = kdf(key, "SMB2AESCMAC\x00", []byte("SmbSign\x00"))
		in, out = kdf(key, "SMB2AESCCM\x00", []byte("ServerIn \x00")), kdf(key, "SMB2AESCCM\x00", []byte("ServerOut\x00"))
	default:
		c.signer = hmac.New(sha256.New, key)
		return
	}
	b, _ := aes.NewCipher(sign)
	c.signer = cmac.New(b)
	aead := func(key []byte) cipher.AEAD {
		b, _ := aes.NewCipher(key)
		a, err := ccm.NewCCMWithNonceAndTagSizes(b, 11, 16)
		if c.Cipher == smb2.AES128GCM && c.Dialect == smb2.SMB311 {
			a, err = cipher.NewGCMWithNonceSize(b, 12)
		}
		if err != nil {
			panic(err)
		}
		return a
	}
	c.decrypter, c.encrypter = aead(in), aead(out)
}

func kdf(key []byte, label string, context []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte{0, 0, 0, 1})
	h.Write([]byte(label))
	h.Write([]byte{0})
	h.Write(context)
	h.Write([]byte{0, 0, 0, 0x80})
	return h.Sum(nil)[:16]
}

// Tree returns the path of the share that a TreeConnect asks for.
func (r Request) Tree() string {
	return smb2.TreeConnectRequestDecoder(r.Packet[64:]).Path(utf16le.MapCharsNone)
}
