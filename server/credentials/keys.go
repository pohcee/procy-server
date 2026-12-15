package credentials

import (
	"encoding/pem"
	"errors"
	"strings"

	"golang.org/x/crypto/ssh"
)

// maxKDFRounds bounds the time it takes to unlock an OpenSSH key, which its author chooses (ssh-keygen -a, 16 by
// default).
const maxKDFRounds = 256

const readableKeys = "give an RSA, ECDSA or Ed25519 private key in the OpenSSH or PEM format"

// privateKey is a private key that was checked to be usable.
type privateKey struct {
	pem         []byte
	passphrase  string // "" when the key isn't encrypted
	fingerprint string // SHA256:… of the public half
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

	signer, err := ssh.ParsePrivateKey(key)
	var locked *ssh.PassphraseMissingError
	switch {
	case err == nil:
		passphrase = "" // it isn't encrypted
	case !errors.As(err, &locked):
		return nil, badRequest("the private key can't be read: %s", readableKeys)
	case passphrase == "":
		return nil, badRequest("the private key is protected with a passphrase: give it too")
	default:
		if signer, err = ssh.ParsePrivateKeyWithPassphrase(key, []byte(passphrase)); err != nil {
			return nil, badRequest("the passphrase doesn't open the private key")
		}
	}
	return &privateKey{pem: key, passphrase: passphrase, fingerprint: ssh.FingerprintSHA256(signer.PublicKey())}, nil
}

// checkKDFRounds refuses an OpenSSH key that takes too long to unlock. Anything it can't read is left to the parser.
func checkKDFRounds(key []byte) error {
	const magic = "openssh-key-v1\x00"
	block, _ := pem.Decode(key)
	if block == nil || !strings.HasPrefix(string(block.Bytes), magic) {
		return nil
	}
	var header struct {
		Cipher, KDF, KDFOptions string
		Rest                    []byte `ssh:"rest"`
	}
	if ssh.Unmarshal(block.Bytes[len(magic):], &header) != nil || header.KDF != "bcrypt" {
		return nil
	}
	var opts struct {
		Salt   string
		Rounds uint32
	}
	if ssh.Unmarshal([]byte(header.KDFOptions), &opts) == nil && opts.Rounds > maxKDFRounds {
		return badRequest("the private key takes too long to unlock (%d rounds): set at most %d with ssh-keygen -p -a", opts.Rounds, maxKDFRounds)
	}
	return nil
}

// ParsePrivateKey checks that text is a private key that passphrase opens, as a credential's key is checked, and
// returns the key itself with its passphrase ("" when text isn't encrypted). Its errors are 400s and never hold
// anything of the key.
func ParsePrivateKey(text, passphrase string) (key any, usedPassphrase string, err error) {
	p, err := parsePrivateKey(text, passphrase)
	if err != nil {
		return nil, "", err
	}
	if p.passphrase == "" {
		key, err = ssh.ParseRawPrivateKey(p.pem)
	} else {
		key, err = ssh.ParseRawPrivateKeyWithPassphrase(p.pem, []byte(p.passphrase))
	}
	if err != nil {
		return nil, "", badRequest("the private key can't be read: %s", readableKeys)
	}
	return key, p.passphrase, nil
}
