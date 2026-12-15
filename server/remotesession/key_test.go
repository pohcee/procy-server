package remotesession

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

// accounts is a server that takes passwords ("ubuntu": "right") and keys (those of users).
func (d *device) accounts(keys map[string]ssh.PublicKey) func() *ssh.ServerConfig {
	return func() *ssh.ServerConfig {
		c := d.acceptPasswords(map[string]string{"ubuntu": "right"})()
		c.MaxAuthTries = 20
		c.PublicKeyCallback = func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if want := keys[m.User()]; want != nil && bytes.Equal(want.Marshal(), k.Marshal()) {
				return nil, nil
			}
			return nil, errors.New("no")
		}
		return c
	}
}

func (p *browser) answer(text string) {
	p.send(map[string]any{"type": "answers", "answers": []string{text}})
}

func keySignIn(k *Key, username string) SignIn { return SignIn{Key: k, Username: username} }

var deviceSignIn = SignIn{CredentialID: 7, Label: "main", Username: "ubuntu", Password: "right"}

func TestOwnKeyIsUsedFirst(t *testing.T) {
	private, public := newPrivateKey(t, "")
	run(t, Options{}, func(s *setup) {
		key := s.addOwnKey(3, "laptop", "", private, public)
		s.device.config = s.device.accounts(map[string]ssh.PublicKey{"jason": public})
		s.backend.plan.SignIns = []SignIn{keySignIn(key, "jason"), deviceSignIn}
		_, ready := s.open()
		assert.Equal(t, "jason", ready["username"])
		assert.EqualValues(t, 3, ready["key_id"])
		assert.Equal(t, "laptop", ready["key_name"])
		assert.Nil(t, ready["credential_id"])
		assert.Nil(t, ready["notice"])
		assert.Equal(t, []string{"laptop as jason"}, s.backend.uses)
		assert.Equal(t, []string{"+jason"}, s.backend.logins)
		assert.Empty(t, s.device.seen())
		assert.Equal(t, 1, s.device.dialed())
		started := s.backend.started[0]
		assert.Equal(t, int64(3), started.KeyID)
		assert.Equal(t, "laptop", started.KeyName)
		assert.Equal(t, ssh.FingerprintSHA256(public), started.KeyFingerprint)
	})
}

func TestOwnRSAKey(t *testing.T) {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	block, err := ssh.MarshalPrivateKey(private, "")
	require.NoError(t, err)
	public, err := ssh.NewPublicKey(&private.PublicKey)
	require.NoError(t, err)
	run(t, Options{}, func(s *setup) {
		key := s.addOwnKey(3, "old", "", pem.EncodeToMemory(block), public)
		s.device.config = s.device.accounts(map[string]ssh.PublicKey{"jason": public})
		s.backend.plan.SignIns = []SignIn{keySignIn(key, "jason")}
		s.open()
	})
}

func TestRefusedKeyFallsBackToTheDeviceCredential(t *testing.T) {
	private, public := newPrivateKey(t, "secret phrase")
	for name, credential := range map[string]SignIn{"credential": deviceSignIn, "legacy": {Username: "ubuntu", Password: "right"}} {
		t.Run(name, func(t *testing.T) {
			run(t, Options{}, func(s *setup) {
				key := s.addOwnKey(3, "laptop", "secret phrase", private, public)
				s.device.config = s.device.accounts(nil)
				s.backend.plan.SignIns = []SignIn{keySignIn(key, "jason"), credential}
				_, ready := s.open()
				assert.Equal(t, "ubuntu", ready["username"])
				assert.Equal(t, "Your key wasn't accepted for jason. Signed in as ubuntu with the device credential.", ready["notice"])
				assert.Nil(t, ready["key_id"])
				// A key that the server doesn't know is never read, nor its passphrase asked for.
				assert.Empty(t, s.backend.loads)
				assert.Empty(t, s.backend.uses)
				// The next time the username is found in another way.
				assert.Equal(t, []string{"-jason"}, s.backend.logins)
			})
		})
	}
}

func TestSecondOwnKeyWorks(t *testing.T) {
	_, other := newPrivateKey(t, "")
	private, public := newPrivateKey(t, "")
	run(t, Options{}, func(s *setup) {
		first := s.addOwnKey(3, "laptop", "", private, other)
		second := s.addOwnKey(4, "work", "", private, public)
		s.device.config = s.device.accounts(map[string]ssh.PublicKey{"jason": public})
		s.backend.plan.SignIns = []SignIn{keySignIn(first, "jason"), keySignIn(second, "jason"), deviceSignIn}
		_, ready := s.open()
		assert.Equal(t, "Your key wasn't accepted for jason. Signed in as jason with your key “work”.", ready["notice"])
	})
}

// OpenSSH counts each connection that ends without a sign-in, and locks the device's own address out after a few.
func TestKeysAndTheDeviceCredentialShareAConnection(t *testing.T) {
	_, one := newPrivateKey(t, "")
	_, two := newPrivateKey(t, "")
	private, _ := newPrivateKey(t, "")
	saved, savedPublic := newPrivateKey(t, "")
	withKey := SignIn{CredentialID: 7, Username: "ubuntu", PrivateKey: saved}
	for name, credential := range map[string]SignIn{"password": deviceSignIn, "private key": withKey} {
		t.Run(name, func(t *testing.T) {
			run(t, Options{}, func(s *setup) {
				first, second := s.addOwnKey(3, "laptop", "", private, one), s.addOwnKey(4, "phone", "", private, two)
				s.device.config = s.device.accounts(map[string]ssh.PublicKey{"ubuntu": savedPublic})
				s.backend.plan.SignIns = []SignIn{keySignIn(first, "ubuntu"), keySignIn(second, "ubuntu"), credential}
				_, ready := s.open()
				assert.Equal(t, "Your key wasn't accepted for ubuntu. Signed in as ubuntu with the device credential.", ready["notice"])
				assert.EqualValues(t, 7, ready["credential_id"])
				assert.Nil(t, ready["key_id"])
				assert.Equal(t, 1, s.device.dialed())
				assert.Empty(t, s.backend.loads)
				assert.Empty(t, s.backend.logins, "the username is right")
			})
		})
	}
	t.Run("a server that allows one try", func(t *testing.T) {
		run(t, Options{}, func(s *setup) {
			first, second := s.addOwnKey(3, "laptop", "", private, one), s.addOwnKey(4, "phone", "", private, two)
			accounts := s.device.accounts(nil)
			s.device.config = func() *ssh.ServerConfig {
				c := accounts()
				c.MaxAuthTries = 1
				return c
			}
			s.backend.plan.SignIns = []SignIn{keySignIn(first, "ubuntu"), keySignIn(second, "ubuntu"), deviceSignIn}
			_, ready := s.open()
			assert.Equal(t, "Your key wasn't accepted for ubuntu. Signed in as ubuntu with the device credential.", ready["notice"])
			assert.Equal(t, 2, s.device.dialed())
		})
	})
	t.Run("the default credential stays the first one", func(t *testing.T) {
		run(t, Options{}, func(s *setup) {
			key := s.addOwnKey(3, "laptop", "", private, one)
			s.device.config = s.device.acceptPasswords(map[string]string{"ubuntu": "right", "root": "right"})
			s.backend.plan.SignIns = []SignIn{keySignIn(key, "root"), deviceSignIn, {CredentialID: 8, Username: "root", Password: "right"}}
			_, ready := s.open()
			assert.EqualValues(t, 7, ready["credential_id"])
		})
	})
}

// A connection with nothing but a key that was refused a moment ago would only add to the failures.
func TestRefusedKeyIsNotTriedAgainForAWhile(t *testing.T) {
	private, public := newPrivateKey(t, "")
	home := t.TempDir()
	run(t, Options{}, func(s *setup) {
		key := s.addOwnKey(3, "laptop", "", private, public)
		s.device.config = s.device.accounts(nil)
		s.device.exec = shellDevice(home, "sh")
		s.backend.plan.SignIns = []SignIn{keySignIn(key, "jason"), deviceSignIn}
		open := func() (*browser, string, int) {
			before := s.device.dialed()
			p, ready := s.open()
			notice, _ := ready["notice"].(string)
			return p, notice, s.device.dialed() - before
		}
		_, notice, dials := open()
		assert.Equal(t, "Your key wasn't accepted for jason. Signed in as ubuntu with the device credential.", notice)
		assert.Equal(t, 2, dials)
		_, notice, dials = open()
		assert.Equal(t, "Your key wasn't tried: the device refused it for jason a few minutes ago. Signed in as ubuntu with the device credential.", notice)
		assert.Equal(t, 1, dials)

		// for the same account of the same device only, and not if the person chooses it
		s.backend.plan.SignIns[0].Username = "root"
		_, _, dials = open()
		assert.Equal(t, 2, dials)
		s.backend.plan.SignIns[0].Username = "jason"
		s.backend.plan.Explicit = true
		s.device.config = s.device.accounts(map[string]ssh.PublicKey{"jason": public})
		_, notice, _ = open()
		assert.Empty(t, notice)
		s.backend.plan.Explicit = false
		_, notice, _ = open()
		assert.Empty(t, notice, "it works now")

		s.device.config = s.device.accounts(nil)
		open()
		time.Sleep(refuseFor + time.Second)
		_, notice, _ = open()
		assert.Contains(t, notice, "wasn't accepted")
	})
	run(t, Options{}, func(s *setup) { // added to the device
		key := s.addOwnKey(3, "laptop", "", private, public)
		s.device.config = s.device.accounts(nil)
		s.device.exec = shellDevice(home, "sh")
		s.backend.plan = Plan{SignIns: []SignIn{keySignIn(key, "ubuntu")}}
		p := s.page()
		p.send(openFrame())
		p.expect("auth_required")
		p.send(map[string]any{"type": "auth", "username": "ubuntu", "password": "right"})
		p.expect("ready")
		p.send(map[string]any{"type": "add_key", "key_id": 3})
		assert.Equal(t, true, p.expect("key_added")["ok"])
		s.device.config = s.device.accounts(map[string]ssh.PublicKey{"ubuntu": public})
		_, ready := s.open()
		assert.Equal(t, "laptop", ready["key_name"])
	})
}

// Keys that the device doesn't know take no attempt away, and the form always comes.
func TestRefusedKeysAreNoAttempts(t *testing.T) {
	private, one := newPrivateKey(t, "")
	_, two := newPrivateKey(t, "")
	for name, stale := range map[string][]SignIn{
		"nothing saved":        nil,
		"a stale password":     {{CredentialID: 7, Username: "ubuntu", Password: "old"}},
		"three stale ones":     {{CredentialID: 7, Username: "ubuntu", Password: "a"}, {CredentialID: 8, Username: "ubuntu", Password: "b"}, {CredentialID: 9, Username: "root", Password: "c"}},
		"for another username": {{CredentialID: 7, Username: "root", Password: "old"}},
	} {
		t.Run(name, func(t *testing.T) {
			run(t, Options{}, func(s *setup) {
				first, second := s.addOwnKey(3, "laptop", "", private, one), s.addOwnKey(4, "phone", "", private, two)
				s.device.config = s.device.accounts(nil)
				s.backend.plan.SignIns = append([]SignIn{keySignIn(first, "a"), keySignIn(second, "ubuntu")}, stale...)
				p := s.page()
				p.send(openFrame())
				typos := maxAttempts - 1 - min(len(stale), maxAttempts-1)
				for i := range typos {
					p.expect("auth_required")
					p.send(map[string]any{"type": "auth", "username": "ubuntu", "password": "typo" + string(rune('0'+i))})
				}
				p.expect("auth_required")
				p.send(map[string]any{"type": "auth", "username": "ubuntu", "password": "right"})
				p.expect("ready")
			})
		})
	}
}

// Who thinks about the passphrase for so long that the server hangs up still gets the saved sign-in.
func TestServerHangsUpBeforeTheKeyIsSkipped(t *testing.T) {
	private, public := newPrivateKey(t, "secret phrase")
	run(t, Options{}, func(s *setup) {
		key := s.addOwnKey(3, "laptop", "secret phrase", private, public)
		s.device.config = s.device.accounts(map[string]ssh.PublicKey{"ubuntu": public})
		s.backend.plan.SignIns = []SignIn{keySignIn(key, "ubuntu"), deviceSignIn}
		p := s.page()
		p.send(openFrame())
		p.expect("prompt")
		s.device.cut()
		time.Sleep(time.Second)
		p.send(map[string]any{"type": "answers", "skip": true})
		ready := p.expect("ready")
		assert.Equal(t, "Your key was skipped. Signed in as ubuntu with the device credential.", ready["notice"])
		assert.Equal(t, []string{"right"}, s.device.seen())
	})
}

// The saved password is for a sign-in of its own: the second factor after a key is the person's to give.
func TestKeyThenPasswordDoesNotGetTheSavedOne(t *testing.T) {
	private, public := newPrivateKey(t, "")
	run(t, Options{}, func(s *setup) {
		key := s.addOwnKey(3, "laptop", "", private, public)
		passwords := s.device.acceptPasswords(map[string]string{"ubuntu": "right"})().PasswordCallback
		s.device.config = func() *ssh.ServerConfig {
			return &ssh.ServerConfig{PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
				return nil, &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{PasswordCallback: passwords}}
			}}
		}
		s.backend.plan.SignIns = []SignIn{keySignIn(key, "ubuntu"), deviceSignIn}
		p := s.page()
		p.send(openFrame())
		p.expect("prompt")
		assert.Empty(t, s.device.seen())
		p.answer("right")
		ready := p.expect("ready")
		assert.Equal(t, "laptop", ready["key_name"])
		assert.Nil(t, ready["credential_id"])
	})
}

func TestChosenKeyIsTheOnlyOneTried(t *testing.T) {
	private, public := newPrivateKey(t, "")
	run(t, Options{}, func(s *setup) {
		key := s.addOwnKey(3, "laptop", "", private, public)
		s.device.config = s.device.accounts(nil)
		s.backend.plan = Plan{SignIns: []SignIn{keySignIn(key, "jason"), deviceSignIn}, Explicit: true}
		p := s.page()
		p.send(openFrame())
		ask := p.expect("auth_required")
		assert.Equal(t, AskRefused, ask["reason"])
		assert.Equal(t, "jason", ask["username"])
		assert.Equal(t, "Your key wasn't accepted for jason.", ask["notice"])
		assert.Empty(t, s.device.seen())

		// Another username in the form works with a key too.
		s.device.config = s.device.accounts(map[string]ssh.PublicKey{"root": public})
		p.send(map[string]any{"type": "auth", "username": "root", "key_id": 3})
		ready := p.expect("ready")
		assert.Equal(t, "root", ready["username"])
		assert.Nil(t, ready["notice"])
		assert.Equal(t, []string{"-jason", "+root"}, s.backend.logins)
	})
}

func TestKeyWithoutAUsername(t *testing.T) {
	private, public := newPrivateKey(t, "")
	run(t, Options{}, func(s *setup) {
		key := s.addOwnKey(3, "laptop", "", private, public)
		s.device.config = s.device.accounts(map[string]ssh.PublicKey{"jason": public})
		s.backend.plan.SignIns = []SignIn{keySignIn(key, "")}
		p := s.page()
		p.send(openFrame())
		ask := p.expect("auth_required")
		assert.Equal(t, AskNoneSaved, ask["reason"])
		assert.EqualValues(t, 3, ask["key_id"])
		assert.Zero(t, s.device.dialed())
		p.send(map[string]any{"type": "auth", "username": "jason", "key_id": 3})
		p.expect("ready")
	})
}

func TestKeyWithoutAUsernameDoesNotStopTheNext(t *testing.T) {
	private, public := newPrivateKey(t, "")
	_, other := newPrivateKey(t, "")
	for name, works := range map[string]bool{"works": true, "refused": false} {
		t.Run(name, func(t *testing.T) {
			run(t, Options{}, func(s *setup) {
				first, second := s.addOwnKey(3, "laptop", "", nil, other), s.addOwnKey(4, "phone", "", private, public)
				accounts := map[string]ssh.PublicKey{}
				if works {
					accounts["root"] = public
				}
				s.device.config = s.device.accounts(accounts)
				s.backend.plan.SignIns = []SignIn{keySignIn(first, ""), keySignIn(second, "root")}
				p := s.page()
				p.send(openFrame())
				if works {
					assert.Equal(t, "root", p.expect("ready")["username"])
					return
				}
				ask := p.expect("auth_required")
				assert.EqualValues(t, 3, ask["key_id"])
				assert.Equal(t, AskRefused, ask["reason"])
				p.send(map[string]any{"type": "cancel"})
			})
		})
	}
}

func TestKeyOfSomebodyElseInTheForm(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.backend.plan.SignIns = nil
		p := s.page()
		p.send(openFrame())
		p.expect("auth_required")
		p.send(map[string]any{"type": "auth", "username": "jason", "key_id": 99})
		p.expectError(CodeCredentialNotFound)
		assert.Zero(t, s.device.dialed())
	})
}

// locked is a setup with a key that needs a passphrase, and is accepted for jason.
func locked(t *testing.T, test func(s *setup, p *browser)) {
	private, public := newPrivateKey(t, "secret phrase")
	run(t, Options{}, func(s *setup) {
		key := s.addOwnKey(3, "laptop", "secret phrase", private, public)
		s.device.config = s.device.accounts(map[string]ssh.PublicKey{"jason": public})
		s.backend.plan.SignIns = []SignIn{keySignIn(key, "jason"), deviceSignIn}
		p := s.page()
		p.send(openFrame())
		test(s, p)
		log, err := os.ReadFile(s.log)
		require.NoError(t, err)
		assert.NotContains(t, string(log), "secret phrase")
		assert.NotContains(t, string(log), "PRIVATE KEY")
	})
}

func TestPassphraseIsAskedFor(t *testing.T) {
	locked(t, func(s *setup, p *browser) {
		ask := p.expect("prompt")
		assert.EqualValues(t, 3, ask["key_id"])
		assert.Equal(t, true, ask["can_skip"])
		assert.Nil(t, ask["wrong"])
		assert.Equal(t, []any{map[string]any{"text": "Passphrase for your key “laptop”:", "echo": false}}, ask["prompts"])
		assert.Empty(t, s.backend.uses)
		p.answer("wrong")
		assert.Equal(t, true, p.expect("prompt")["wrong"])
		p.answer("secret phrase")
		assert.Equal(t, "jason", p.expect("ready")["username"])
		assert.Equal(t, []string{"laptop as jason"}, s.backend.uses)
		assert.Equal(t, 1, s.device.dialed())
	})
}

func TestSkippedPassphrase(t *testing.T) {
	locked(t, func(s *setup, p *browser) {
		p.expect("prompt")
		p.send(map[string]any{"type": "answers", "skip": true})
		ready := p.expect("ready")
		assert.Equal(t, "Your key was skipped. Signed in as ubuntu with the device credential.", ready["notice"])
		assert.Empty(t, s.backend.uses)
		assert.Empty(t, s.backend.logins)
	})
}

// Who has forgotten the passphrase can type a password, also where nothing else is saved.
func TestSkippedPassphraseOfTheOnlySignIn(t *testing.T) {
	private, public := newPrivateKey(t, "secret phrase")
	run(t, Options{}, func(s *setup) {
		key := s.addOwnKey(3, "laptop", "secret phrase", private, public)
		s.device.config = s.device.accounts(map[string]ssh.PublicKey{"jason": public})
		s.backend.plan.SignIns = []SignIn{keySignIn(key, "jason")}
		p := s.page()
		p.send(openFrame())
		assert.Equal(t, true, p.expect("prompt")["can_skip"])
		p.send(map[string]any{"type": "answers", "skip": true})
		ask := p.expect("auth_required")
		assert.Equal(t, "Your key was skipped.", ask["notice"])
		assert.Equal(t, "jason", ask["username"])
		assert.Nil(t, ask["said"])
	})
}

func TestWrongPassphrases(t *testing.T) {
	locked(t, func(s *setup, p *browser) {
		for range maxPassphraseTries {
			p.expect("prompt")
			p.answer("wrong")
		}
		ready := p.expect("ready")
		assert.Equal(t, "Your key wasn't used: the passphrase was wrong. Signed in as ubuntu with the device credential.", ready["notice"])
		assert.Empty(t, s.backend.uses)
	})
}

func TestServerHangsUpDuringThePassphrase(t *testing.T) {
	locked(t, func(s *setup, p *browser) {
		p.expect("prompt")
		time.Sleep(2 * time.Minute)
		s.device.cut()
		time.Sleep(time.Minute)
		p.answer("secret phrase")
		assert.Equal(t, "jason", p.expect("ready")["username"])
		assert.Equal(t, 2, s.device.dialed())
		assert.Equal(t, []string{"laptop as jason"}, s.backend.uses)
		assert.Len(t, s.backend.loads, 1)
	})
}

func TestKeyIsGoneAfterThePassphrase(t *testing.T) {
	t.Run("removed", func(t *testing.T) {
		locked(t, func(s *setup, p *browser) {
			p.expect("prompt")
			s.backend.ownKeys[3].gone = &KeyError{"it was removed."}
			p.answer("secret phrase")
			ready := p.expect("ready")
			assert.Equal(t, "Your key wasn't used: it was removed. Signed in as ubuntu with the device credential.", ready["notice"])
			assert.Empty(t, s.backend.uses)
		})
	})
	t.Run("signed out", func(t *testing.T) {
		locked(t, func(s *setup, p *browser) {
			p.expect("prompt")
			s.backend.ownKeys[3].gone = &Error{CodeBadRequest, "You are signed out."}
			p.answer("secret phrase")
			p.expectError(CodeBadRequest) // and no other sign-in either
			assert.Empty(t, s.device.seen())
			assert.Equal(t, 1, s.device.dialed())
		})
	})
}

func TestKeyThatCannotBeRead(t *testing.T) {
	private, public := newPrivateKey(t, "")
	_, other := newPrivateKey(t, "")
	for name, change := range map[string]func(*ownKey){
		"vault locked": func(k *ownKey) { k.loadErr = &KeyError{"the vault is locked."} },
		"broken":       func(k *ownKey) { k.private = []byte("nonsense") },
		"another key":  func(k *ownKey) { k.Public = other },
	} {
		t.Run(name, func(t *testing.T) {
			run(t, Options{}, func(s *setup) {
				s.addOwnKey(3, "laptop", "", private, public)
				change(s.backend.ownKeys[3])
				key := s.backend.ownKeys[3].Key
				s.device.config = s.device.accounts(map[string]ssh.PublicKey{"jason": key.Public})
				s.backend.plan.SignIns = []SignIn{keySignIn(&key, "jason"), deviceSignIn}
				_, ready := s.open()
				assert.Contains(t, ready["notice"], "Your key wasn't used: ")
				assert.Equal(t, "ubuntu", ready["username"])
				assert.Empty(t, s.backend.uses)
			})
		})
	}
}

func TestChosenKeyWithWrongPassphraseAsksAgain(t *testing.T) {
	private, public := newPrivateKey(t, "secret phrase")
	run(t, Options{}, func(s *setup) {
		key := s.addOwnKey(3, "laptop", "secret phrase", private, public)
		s.device.config = s.device.accounts(map[string]ssh.PublicKey{"jason": public})
		s.backend.plan = Plan{SignIns: []SignIn{keySignIn(key, "jason")}, Explicit: true}
		p := s.page()
		p.send(openFrame())
		for range maxPassphraseTries {
			assert.Nil(t, p.expect("prompt")["can_skip"])
			p.answer("wrong")
		}
		ask := p.expect("auth_required")
		assert.Equal(t, "Your key wasn't used: the passphrase was wrong.", ask["notice"])
		assert.Equal(t, AskNoneSaved, ask["reason"])
		p.send(map[string]any{"type": "auth", "username": "jason", "key_id": 3})
		p.expect("prompt")
		p.answer("secret phrase")
		p.expect("ready")
	})
}

// A key is only the first factor here. The second one must not ask for the passphrase again.
func TestKeyAndOneTimeCode(t *testing.T) {
	private, public := newPrivateKey(t, "secret phrase")
	run(t, Options{}, func(s *setup) {
		key := s.addOwnKey(3, "laptop", "secret phrase", private, public)
		s.device.config = func() *ssh.ServerConfig {
			next := s.device.interactive(map[string]string{"Verification code: ": "123456"})()
			return &ssh.ServerConfig{PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
				return nil, &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{KeyboardInteractiveCallback: next.KeyboardInteractiveCallback}}
			}}
		}
		s.backend.plan.SignIns = []SignIn{keySignIn(key, "jason")}
		p := s.page()
		p.send(openFrame())
		assert.EqualValues(t, 3, p.expect("prompt")["key_id"])
		p.answer("secret phrase")
		assert.Nil(t, p.expect("prompt")["key_id"])
		p.answer("000000")
		again := p.expect("prompt")
		assert.Nil(t, again["key_id"])
		assert.Equal(t, true, again["retry"])
		p.answer("123456")
		p.expect("ready")
	})
}

func TestHostKeyIsCheckedBeforeThePassphrase(t *testing.T) {
	private, public := newPrivateKey(t, "secret phrase")
	run(t, Options{}, func(s *setup) {
		key := s.addOwnKey(3, "laptop", "secret phrase", private, public)
		s.device.config = s.device.accounts(map[string]ssh.PublicKey{"jason": public})
		s.backend.fingerprint, s.backend.algorithm = "SHA256:other", ssh.KeyAlgoED25519
		s.backend.plan.SignIns = []SignIn{keySignIn(key, "jason")}
		p := s.page()
		p.send(openFrame())
		p.expectErrorAfter("host_key_changed", CodeHostKeyRejected)
		assert.Empty(t, s.backend.loads)
	})
}

func (p *browser) expectErrorAfter(frame, code string) {
	p.t.Helper()
	p.expect(frame)
	p.expectError(code)
}

func TestKeySessionIsNotResumedByAScript(t *testing.T) {
	private, public := newPrivateKey(t, "")
	run(t, Options{}, func(s *setup) {
		key := s.addOwnKey(3, "laptop", "", private, public)
		s.device.config = s.device.accounts(map[string]ssh.PublicKey{"jason": public})
		s.backend.plan.SignIns = []SignIn{keySignIn(key, "jason")}
		p, ready := s.open()
		script := s.with(testOwner)
		script.script = true
		q := s.connect(script)
		go q.readLoop()
		q.send(resumeFrame(ready, 0))
		q.expectError(CodeResumeFailed)
		p.typed("still here\r")
		p.expectOutput("<still here>")
		p.drop()
		_, again := s.resume(ready, 0)
		assert.Equal(t, "laptop", again["key_name"])
	})
}

// shellDevice runs commands with a real sh, as a user whose home is home.
func shellDevice(home, sh string) func(ssh.Channel, string) {
	return func(ch ssh.Channel, command string) {
		cmd := exec.CommandContext(context.Background(), sh, "-c", command)               //nolint:gosec // a test
		cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "LC_ALL=C.UTF-8"} // glibc, musl and macOS 15 know it
		in, _ := cmd.StdinPipe()
		go func() {
			_, _ = io.Copy(in, ch)
			_ = in.Close()
		}()
		out, _ := cmd.Output()
		_, _ = ch.Write(out)
		_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
		_ = ch.Close()
	}
}

func TestAddKeyToTheDevice(t *testing.T) {
	private, public := newPrivateKey(t, "")
	home := t.TempDir()
	run(t, Options{}, func(s *setup) {
		s.addOwnKey(3, "laptop", "", private, public)
		s.device.exec = shellDevice(home, "sh")
		p, _ := s.open()
		p.send(map[string]any{"type": "add_key", "key_id": 3})
		f := p.expect("key_added")
		assert.Equal(t, true, f["ok"], f)
		assert.Equal(t, "added", f["result"])
		assert.EqualValues(t, 3, f["key_id"])
		assert.Equal(t, "Your key was added for ubuntu.", f["message"])
		p.send(map[string]any{"type": "add_key", "key_id": 3})
		assert.Equal(t, "exists", p.expect("key_added")["result"])
		assert.Equal(t, []string{"laptop for ubuntu: true", "laptop for ubuntu: false"}, s.backend.keysAdded)
		assert.Contains(t, s.backend.logins, "+ubuntu")
		assert.Empty(t, s.backend.loads)
		p.typed("go on\r") // the terminal wasn't touched
		p.expectOutput("<go on>")
		p.send(map[string]any{"type": "add_key", "key_id": 4})
		assert.Equal(t, false, p.expect("key_added")["ok"])
	})
	text, err := os.ReadFile(filepath.Join(home, ".ssh", "authorized_keys"))
	require.NoError(t, err)
	got, _, _, rest, err := ssh.ParseAuthorizedKey(text)
	require.NoError(t, err)
	assert.Equal(t, public.Marshal(), got.Marshal())
	assert.Empty(t, rest)
}

func TestAddKeyThatIsRestrictedThere(t *testing.T) {
	_, public := newPrivateKey(t, "")
	home := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(home, ".ssh"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".ssh", "authorized_keys"), append([]byte(`command="/bin/false" `), ssh.MarshalAuthorizedKey(public)...), 0o600))
	run(t, Options{}, func(s *setup) {
		s.addOwnKey(3, "laptop", "", nil, public)
		s.device.exec = shellDevice(home, "sh")
		p, _ := s.open()
		p.send(map[string]any{"type": "add_key", "key_id": 3})
		f := p.expect("key_added")
		assert.Equal(t, "restricted", f["result"])
		assert.Contains(t, f["message"], "options that restrict it")
		assert.NotContains(t, s.backend.logins, "+ubuntu")
	})
}

// A shell may print more than is kept before it runs the script.
func TestAddKeyAfterALotOfOutput(t *testing.T) {
	_, public := newPrivateKey(t, "")
	run(t, Options{}, func(s *setup) {
		s.addOwnKey(3, "laptop", "", nil, public)
		s.device.exec = func(ch ssh.Channel, _ string) {
			_, _ = io.WriteString(ch, strings.Repeat("welcome\n", maxAddKeyOutput)+"procy-key:added\n")
			_ = ch.Close()
		}
		p, _ := s.open()
		p.send(map[string]any{"type": "add_key", "key_id": 3})
		assert.Equal(t, "added", p.expect("key_added")["result"])
	})
}

func TestLastBytes(t *testing.T) {
	var w lastBytes
	_, direct := any(&w).(io.ReaderFrom)
	assert.False(t, direct, "io.Copy would fill it without Write")
	n, err := io.Copy(&w, io.MultiReader(strings.NewReader(strings.Repeat("x", 10<<20)), strings.NewReader("the end")))
	require.NoError(t, err)
	assert.EqualValues(t, 10<<20+7, n)
	assert.Len(t, w.kept, maxAddKeyOutput)
	assert.LessOrEqual(t, cap(w.kept), 4*maxAddKeyOutput)
	assert.True(t, strings.HasSuffix(string(w.kept), "xthe end"))
	for range 3 {
		_, _ = w.Write([]byte("ab"))
	}
	assert.True(t, strings.HasSuffix(string(w.kept), "the endababab"))
	assert.Len(t, w.kept, maxAddKeyOutput)
}

// Each try would leave something waiting on a device that doesn't even answer whether there can be a channel.
func TestAddKeyToADeviceThatHangs(t *testing.T) {
	_, public := newPrivateKey(t, "")
	run(t, Options{}, func(s *setup) {
		s.addOwnKey(3, "laptop", "", nil, public)
		s.device.mute = true
		p, _ := s.open()
		p.send(map[string]any{"type": "add_key", "key_id": 3})
		assert.Contains(t, p.expect("key_added")["message"], "in time")
		p.send(map[string]any{"type": "add_key", "key_id": 3})
		assert.Contains(t, p.expect("key_added")["message"], "the last time")
	})
}

func TestAddKeyWhereItCannotWork(t *testing.T) {
	_, public := newPrivateKey(t, "")
	printing := func(text string) func(ssh.Channel, string) {
		return func(ch ssh.Channel, _ string) {
			_, _ = io.WriteString(ch, text)
			_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 1})
			_ = ch.Close()
		}
	}
	for name, test := range map[string]struct {
		change  func(*setup)
		result  string
		message string
	}{
		"no commands":           {func(*setup) {}, "no_shell", "needs a POSIX shell"},
		"Windows":               {func(s *setup) { s.device.exec = printing("'sh' is not recognized as a command\r\n") }, "no_shell", "needs a POSIX shell"},
		"Windows with sh":       {func(s *setup) { s.device.exec = printing("procy-key:windows\n") }, "no_shell", "needs a POSIX shell"},
		"endless output":        {func(s *setup) { s.device.exec = printing(strings.Repeat("x", 1<<20)) }, "no_shell", "needs a POSIX shell"},
		"one channel":           {func(s *setup) { s.device.single = true }, "failed", "doesn't allow a second connection"},
		"no answer":             {func(s *setup) { s.device.exec = func(ssh.Channel, string) {} }, "failed", "in time"},
		"signed in as a script": {func(s *setup) { s.backend.script = true }, "failed", "no such key"},
	} {
		t.Run(name, func(t *testing.T) {
			run(t, Options{}, func(s *setup) {
				s.addOwnKey(3, "laptop", "", nil, public)
				test.change(s)
				p, _ := s.open()
				p.send(map[string]any{"type": "add_key", "key_id": 3})
				f := p.expect("key_added")
				assert.Equal(t, false, f["ok"])
				assert.Equal(t, test.result, f["result"])
				assert.Contains(t, f["message"], test.message)
				assert.Empty(t, s.backend.keysAdded)
				p.typed("go on\r")
				p.expectOutput("<go on>")
			})
		})
	}
}

func TestAddKeyScript(t *testing.T) {
	_, public := newPrivateKey(t, "")
	_, other := newPrivateKey(t, "")
	key := &Key{Public: public}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(public)))
	added := line + " Procy\n"
	existing := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(other))) + " somebody"
	shells := map[string][]string{}
	for _, name := range []string{"sh", "dash", "bash", "ksh", "zsh"} {
		if path, err := exec.LookPath(name); err == nil {
			shells[name] = []string{path, "-s"}
		}
	}
	if path, err := exec.LookPath("busybox"); err == nil {
		shells["busybox"] = []string{path, "sh", "-s"}
	}
	for name, shell := range shells {
		for what, test := range map[string]struct {
			before *string
			after  string
			result string
			mode   os.FileMode
		}{
			"no file":            {nil, added, "added", 0},
			"empty file":         {ptr(""), added, "added", 0o600},
			"other key":          {ptr(existing + "\n"), existing + "\n" + added, "added", 0o600},
			"no final newline":   {ptr(existing), existing + "\n" + added, "added", 0o600},
			"CRLF":               {ptr(existing + "\r\n"), existing + "\r\n" + added, "added", 0o600},
			"there already":      {ptr(line + " me@laptop"), line + " me@laptop", "exists", 0o600},
			"there with options": {ptr(`command="/bin/false" ` + line + "\n"), `command="/bin/false" ` + line + "\n", "restricted", 0o600},
			"with and without":   {ptr(`from="10.0.0.0/8" ` + line + "\n \t" + line + "\n"), `from="10.0.0.0/8" ` + line + "\n \t" + line + "\n", "exists", 0o600},
			"commented out":      {ptr("# " + line + "\n"), "# " + line + "\n" + added, "added", 0o600},
			"Latin-1 comment":    {ptr(existing + " caf\xe9\n" + `from="10.0.0.0/8" ` + line + " caf\xe9\n"), existing + " caf\xe9\n" + `from="10.0.0.0/8" ` + line + " caf\xe9\n", "restricted", 0o600},
			"writable by others": {ptr(existing + "\n"), existing + "\n" + added, "added", 0o666},
		} {
			t.Run(name+"/"+what, func(t *testing.T) {
				home := t.TempDir()
				dir, file := filepath.Join(home, ".ssh"), filepath.Join(home, ".ssh", "authorized_keys")
				if test.before != nil {
					require.NoError(t, os.Mkdir(dir, 0o700))
					require.NoError(t, os.Chmod(dir, 0o777)) //nolint:gosec // the script corrects it
					require.NoError(t, os.WriteFile(file, []byte(*test.before), 0o600))
					require.NoError(t, os.Chmod(file, test.mode))
				}
				assert.Equal(t, "procy-key:"+test.result+"\n", runSh(t, shell, home, key.addScript()))
				after, err := os.ReadFile(file)
				require.NoError(t, err)
				assert.Equal(t, test.after, string(after))
				at, err := os.Stat(file)
				require.NoError(t, err)
				assert.Equal(t, os.FileMode(0o600), at.Mode().Perm()&^0o044)
				at, err = os.Stat(dir)
				require.NoError(t, err)
				assert.Zero(t, at.Mode().Perm()&0o022)
				if test.before == nil {
					assert.Equal(t, os.FileMode(0o700), at.Mode().Perm())
				}
				runSh(t, shell, home, key.addScript())
				again, err := os.ReadFile(file)
				require.NoError(t, err)
				assert.Equal(t, test.after, string(again))
			})
		}
		// such a file is damaged: grep and sshd read it differently
		t.Run(name+"/NUL bytes", func(t *testing.T) {
			for _, before := range []string{
				existing + "\x00\n" + `from="10.0.0.0/8" ` + line + "\n",
				"# \x00" + line + "\n",
				existing + "\x00",
			} {
				home := t.TempDir()
				file := filepath.Join(home, ".ssh", "authorized_keys")
				require.NoError(t, os.Mkdir(filepath.Dir(file), 0o700))
				require.NoError(t, os.WriteFile(file, []byte(before), 0o600))
				assert.Equal(t, "procy-key:failed\n", runSh(t, shell, home, key.addScript()))
				after, err := os.ReadFile(file)
				require.NoError(t, err)
				assert.Equal(t, before, string(after))
			}
		})
		t.Run(name+"/not writable", func(t *testing.T) {
			home := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(home, ".ssh"), nil, 0o600)) // works for root too
			assert.Equal(t, "procy-key:failed\n", runSh(t, shell, home, key.addScript()))
		})
		t.Run(name+"/authorized_keys is a folder", func(t *testing.T) {
			home := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(home, ".ssh", "authorized_keys"), 0o700))
			assert.Equal(t, "procy-key:failed\n", runSh(t, shell, home, key.addScript()))
		})
		t.Run(name+"/no home", func(t *testing.T) {
			assert.Equal(t, "procy-key:home\n", runSh(t, shell, "/does/not/exist", key.addScript()))
		})
		t.Run(name+"/cut off", func(t *testing.T) {
			home := t.TempDir()
			script := key.addScript()
			runSh(t, shell, home, script[:len(script)-40])
			_, err := os.Stat(filepath.Join(home, ".ssh"))
			assert.ErrorIs(t, err, os.ErrNotExist)
		})
	}
}

func ptr[T any](v T) *T { return &v }

func runSh(t *testing.T, shell []string, home, script string) string {
	cmd := exec.CommandContext(t.Context(), shell[0], shell[1:]...)                   //nolint:gosec // a test
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "LC_ALL=C.UTF-8"} // glibc, musl and macOS 15 know it
	cmd.Stdin = strings.NewReader(script)
	out, _ := cmd.Output()
	return string(out)
}
