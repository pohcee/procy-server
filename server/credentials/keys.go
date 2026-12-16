package credentials

import (
	"bytes"
	"encoding/pem"
	"errors"
	"strings"

	"golang.org/x/crypto/ssh"
)

// maxKDFRounds bounds the time it takes to unlock an OpenSSH key, which its author chooses (ssh-keygen -a, 16 by
// default).
const maxKDFRounds = 256

// defaultKDFRounds is what ssh.MarshalPrivateKeyWithPassphrase uses.
const defaultKDFRounds = 16

const readableKeys = "give an RSA, ECDSA or Ed25519 private key in the OpenSSH or PEM format"

// privateKey is a private key that was checked to be usable.
type privateKey struct {
	pem         []byte
	passphrase  string // "" when the key isn't encrypted
	fingerprint string // SHA256:… of the public half
	key         any    // as ssh.ParseRawPrivateKey returns it
	public      ssh.PublicKey
}

// parsePrivateKey checks that text is a private key that passphrase opens, so a key that can't sign in is refused
// when it is saved and not when it is used. Its errors are 400s and never hold anything of the key.
func parsePrivateKey(text, passphrase string) (*privateKey, error) {
	if len(text) > maxPrivateKey {
		return nil, badRequest("the private key is too long: at most %d bytes", maxPrivateKey)
	}
	if len(passphrase) > maxPassword {
		return nil, badRequest("the passphrase is too long: at most %d bytes", maxPassword)
	}
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	switch {
	case text == "":
		return nil, badRequest("private_key is required")
	case strings.HasPrefix(text, "PuTTY-User-Key-File-"):
		return nil, badRequest("this is a PuTTY key (.ppk): open it in PuTTYgen, choose Conversions > Export OpenSSH key, and save the exported key here")
	case strings.Contains(text, "BEGIN ENCRYPTED PRIVATE KEY"):
		return nil, badRequest("encrypted PKCS#8 keys can't be read: convert the key with ssh-keygen -p -f <file> and save it again")
	case strings.Contains(text, "PUBLIC KEY-----"), strings.Contains(text, "SSH2 PUBLIC KEY"), strings.HasPrefix(text, "ssh-"), strings.HasPrefix(text, "ecdsa-sha2-"):
		return nil, badRequest("this is a public key: give the private key, the file without .pub")
	}
	key := []byte(text + "\n")
	if err := checkKDFRounds(key); err != nil {
		return nil, err
	}

	raw, err := ssh.ParseRawPrivateKey(key)
	var locked *ssh.PassphraseMissingError
	switch {
	case err == nil:
		passphrase = "" // it isn't encrypted
	case !errors.As(err, &locked):
		return nil, badRequest("the private key can't be read: %s", readableKeys)
	case passphrase == "":
		return nil, badRequest("the private key is protected with a passphrase: give it too")
	default:
		if raw, err = ssh.ParseRawPrivateKeyWithPassphrase(key, []byte(passphrase)); err != nil {
			return nil, badRequest("the passphrase doesn't open the private key")
		}
	}
	signer, err := ssh.NewSignerFromKey(raw)
	if err != nil {
		return nil, badRequest("the private key can't be read: %s", readableKeys)
	}
	public := signer.PublicKey()
	return &privateKey{pem: key, passphrase: passphrase, fingerprint: ssh.FingerprintSHA256(public), key: raw, public: public}, nil
}

// openSSHKey is what is readable of an encrypted private key in the OpenSSH format.
type openSSHKey struct {
	block  *pem.Block
	public []byte
	rounds uint32 // of the KDF
}

// readOpenSSHKey returns nil if key isn't such a key, or can't be read.
func readOpenSSHKey(key []byte) *openSSHKey {
	const magic = "openssh-key-v1\x00"
	block, _ := pem.Decode(key)
	if block == nil || !strings.HasPrefix(string(block.Bytes), magic) {
		return nil
	}
	var header struct {
		Cipher, KDF, KDFOptions string
		Keys                    uint32
		Public                  []byte
		Rest                    []byte `ssh:"rest"`
	}
	if ssh.Unmarshal(block.Bytes[len(magic):], &header) != nil || header.KDF != "bcrypt" {
		return nil
	}
	var opts struct {
		Salt   string
		Rounds uint32
	}
	if ssh.Unmarshal([]byte(header.KDFOptions), &opts) != nil {
		return nil
	}
	return &openSSHKey{block, header.Public, opts.Rounds}
}

// checkKDFRounds refuses an OpenSSH key that takes too long to unlock. Anything it can't read is left to the parser.
func checkKDFRounds(key []byte) error {
	if k := readOpenSSHKey(key); k != nil && k.rounds > maxKDFRounds {
		return badRequest("the private key takes too long to unlock (%d rounds): set at most %d with ssh-keygen -p -a", k.rounds, maxKDFRounds)
	}
	return nil
}

// ParsedKey is a private key with the passphrase that opens it.
type ParsedKey struct {
	Key        any    // as ssh.ParseRawPrivateKey returns it
	Passphrase string // "" when it wasn't encrypted
	// Locked is the encrypted key as it was given, in the OpenSSH format, if that protects it at least as well as
	// ssh.MarshalPrivateKeyWithPassphrase does. Nil otherwise.
	Locked []byte
}

// ParsePrivateKey checks that text is a private key that passphrase opens, as a credential's key is checked. Its errors
// are 400s and never hold anything of the key.
func ParsePrivateKey(text, passphrase string) (*ParsedKey, error) {
	p, err := parsePrivateKey(text, passphrase)
	if err != nil {
		return nil, err
	}
	res := &ParsedKey{Key: p.key, Passphrase: p.passphrase}
	// its public half isn't protected, so it is compared
	if k := readOpenSSHKey(p.pem); p.passphrase != "" && k != nil && k.rounds >= defaultKDFRounds && bytes.Equal(k.public, p.public.Marshal()) {
		res.Locked = pem.EncodeToMemory(&pem.Block{Type: k.block.Type, Bytes: k.block.Bytes})
	}
	return res, nil
}
