package remotesession

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"golang.org/x/crypto/ssh"
)

func TestKeysThatMadeAServerHangUpAreLeftOut(t *testing.T) {
	private, one := newPrivateKey(t, "")
	_, two := newPrivateKey(t, "")
	run(t, Options{}, func(s *setup) {
		accounts := s.device.accounts(nil)
		s.device.config = func() *ssh.ServerConfig {
			c := accounts()
			c.MaxAuthTries = 1 // the ssh package lets one more key pass
			return c
		}
		s.backend.plan.SignIns = []SignIn{
			keySignIn(s.addOwnKey(1, "laptop", "", private, one), "ubuntu"), keySignIn(s.addOwnKey(2, "phone", "", private, two), "ubuntu"), deviceSignIn,
		}
		_, ready := s.open()
		assert.Equal(t, "Your key wasn't accepted for ubuntu. Signed in as ubuntu with the device credential.", ready["notice"])
		assert.Equal(t, 2, s.device.dialed())
		_, ready = s.open()
		assert.Equal(t, "Your key wasn't tried: the device refused it for ubuntu a few minutes ago. Signed in as ubuntu with the device credential.", ready["notice"])
		assert.Equal(t, 3, s.device.dialed())
	})
}

func TestPassphraseQuestionDoesNotKeepTheConnection(t *testing.T) {
	private, public := newPrivateKey(t, "secret phrase")
	saved := deviceSignIn
	for name, after := range map[string]string{"answered": "secret phrase", "skipped": "", "wrong": "wrong"} {
		t.Run(name, func(t *testing.T) {
			run(t, Options{}, func(s *setup) {
				key := s.addOwnKey(3, "laptop", "secret phrase", private, public)
				s.device.config = s.device.accounts(map[string]ssh.PublicKey{"ubuntu": public})
				s.backend.plan.SignIns = []SignIn{keySignIn(key, "ubuntu"), saved}
				p := s.page()
				p.send(openFrame())
				p.expect("prompt")
				time.Sleep(hangUpAfter - time.Second)
				assert.Equal(t, 0, s.device.closed())
				// more tabs: the device is known to take the key, so none of them has a connection open
				others := []*browser{s.page(), s.page()}
				for _, o := range others {
					o.send(openFrame())
					o.expect("prompt")
				}
				assert.Equal(t, 1, s.device.dialed())
				time.Sleep(2 * time.Second)
				assert.Equal(t, 1, s.device.closed())
				time.Sleep(2 * time.Minute)
				for _, o := range append(others, p) {
					switch name {
					case "answered":
						o.answer(after)
					case "skipped":
						o.send(map[string]any{"type": "answers", "skip": true})
					default:
						for range maxPassphraseTries - 1 {
							o.answer(after)
							o.expect("prompt")
						}
						o.answer(after)
					}
					ready := o.expect("ready")
					assert.Equal(t, "ubuntu", ready["username"])
					if name == "answered" {
						assert.Equal(t, "laptop", ready["key_name"])
					} else {
						assert.EqualValues(t, 7, ready["credential_id"])
					}
				}
				assert.Equal(t, 4, s.device.dialed())
				assert.Equal(t, 1, s.device.closed())
			})
		})
	}
}

// Many people who think about their passphrases: their connections aren't closed all at once.
func TestWaitingConnectionsAreClosedOneAfterTheOther(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		const people = 5
		keys := map[string]ssh.PublicKey{}
		plans := []Plan{}
		for i := range people {
			private, public := newPrivateKey(t, "secret phrase")
			name := "user" + strconv.Itoa(i)
			keys[name] = public
			plans = append(plans, Plan{SignIns: []SignIn{keySignIn(s.addOwnKey(int64(i+1), name, "secret phrase", private, public), name)}})
		}
		s.device.config = s.device.accounts(keys)
		for i := range people {
			b := s.with(Owner{Tenant: testOwner.Tenant, Username: "user" + strconv.Itoa(i)})
			b.plan = plans[i]
			p := s.connect(b)
			go p.readLoop()
			p.send(openFrame())
			p.expect("prompt")
		}
		time.Sleep(hangUpAfter + 5*time.Second)
		assert.Equal(t, failuresAtATime, s.device.closed())
		time.Sleep(failureWindow)
		assert.Equal(t, 2*failuresAtATime, s.device.closed())
		time.Sleep(failureWindow)
		assert.Equal(t, people, s.device.closed())
	})
}

func TestOnlyAFewConnectionsWithNothingButKeysFailAtATime(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.device.config = s.device.accounts(nil)
		open := func(n int) (notices []string) {
			pages := []*browser{}
			for i := range n {
				private, public := newPrivateKey(t, "")
				b := s.with(Owner{Tenant: testOwner.Tenant, Username: "user" + strconv.Itoa(i)})
				id := int64(len(s.backend.ownKeys) + 1)
				b.plan = Plan{SignIns: []SignIn{keySignIn(s.addOwnKey(id, "laptop", "", private, public), "jason"), deviceSignIn}}
				p := s.connect(b)
				go p.readLoop()
				p.send(openFrame())
				pages = append(pages, p)
			}
			for _, p := range pages {
				notice, _ := p.expect("ready")["notice"].(string)
				notices = append(notices, notice)
			}
			return notices
		}
		tried := func(notices []string) int { return strings.Count(strings.Join(notices, "\n"), "wasn't accepted") }
		notices := open(6)
		assert.Equal(t, failuresAtATime, tried(notices), notices)
		assert.Contains(t, strings.Join(notices, "\n"), "Your key wasn't tried: too many sign-ins have just failed on this device.")
		assert.Equal(t, 6+failuresAtATime, s.device.dialed())
		time.Sleep(failureWindow)
		assert.Equal(t, 1, tried(open(1)))
	})
}

// The tabs of one person, whose key is for another account.
func TestTabsLearnFromEachOther(t *testing.T) {
	private, public := newPrivateKey(t, "")
	run(t, Options{}, func(s *setup) {
		s.device.config = s.device.accounts(nil)
		s.backend.plan.SignIns = []SignIn{keySignIn(s.addOwnKey(3, "laptop", "", private, public), "jason"), deviceSignIn}
		pages := []*browser{}
		for range 5 {
			p := s.page()
			p.send(openFrame())
			pages = append(pages, p)
		}
		for _, p := range pages {
			p.expect("ready")
		}
		assert.Equal(t, 6, s.device.dialed())
	})
}

// A server that doesn't answer keeps the others waiting, but not for long, and not if they leave.
func TestWaitingForTheTurnEnds(t *testing.T) {
	private, public := newPrivateKey(t, "")
	run(t, Options{}, func(s *setup) {
		key := s.addOwnKey(3, "laptop", "", private, public)
		s.backend.plan.SignIns = []SignIn{keySignIn(key, "jason")}
		done, err := s.m.turns.wait(context.Background(), place{testOwner.Tenant, "client-1", Target{Host: "127.0.0.1", Port: 22}})
		assert.NoError(t, err)
		gone, p := s.page(), s.page()
		gone.send(openFrame())
		p.send(openFrame())
		time.Sleep(time.Second)
		start := time.Now()
		gone.drop()
		<-gone.served
		assert.Less(t, time.Since(start), time.Second)
		ask := p.expect("auth_required")
		assert.Equal(t, "Your key wasn't tried: others are signing in on this device.", ask["notice"])
		assert.Equal(t, 0, s.device.dialed())
		// one that is picked by hand doesn't wait
		s.device.config = s.device.accounts(map[string]ssh.PublicKey{"jason": public})
		p.send(map[string]any{"type": "auth", "username": "jason", "key_id": 3})
		assert.Equal(t, "laptop", p.expect("ready")["key_name"])
		done()
		done()
		s.m.turns.mu.Lock()
		defer s.m.turns.mu.Unlock()
		for _, q := range s.m.turns.at {
			assert.Zero(t, q.users)
		}
	})
}

// Only the server can refuse a key, not a connection that breaks.
func TestBrokenConnectionIsNoRefusal(t *testing.T) {
	private, public := newPrivateKey(t, "")
	for name, username := range map[string]string{"shared with the credential": "ubuntu", "alone": "jason"} {
		t.Run(name, func(t *testing.T) {
			run(t, Options{}, func(s *setup) {
				key := s.addOwnKey(3, "laptop", "", private, public)
				accounts := s.device.accounts(map[string]ssh.PublicKey{username: public})
				breaks := true
				s.device.config = func() *ssh.ServerConfig {
					c := accounts()
					check := c.PublicKeyCallback
					c.PublicKeyCallback = func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) { //nolint:gosec // G408: a test
						if breaks {
							breaks = false
							s.device.cut()
						}
						return check(m, k)
					}
					return c
				}
				s.backend.plan.SignIns = []SignIn{keySignIn(key, username), deviceSignIn}
				_, ready := s.open()
				assert.Equal(t, "Your key wasn't used: the device closed the connection. Signed in as ubuntu with the device credential.", ready["notice"])
				assert.Empty(t, s.backend.logins)
				_, ready = s.open()
				assert.Equal(t, "laptop", ready["key_name"])
				assert.Nil(t, ready["notice"])
			})
		})
	}
}

// The account may have another way in for the saved sign-in than for the key.
func TestSavedSignInAfterAKeyWithAWrongCode(t *testing.T) {
	private, public := newPrivateKey(t, "")
	run(t, Options{}, func(s *setup) {
		key := s.addOwnKey(3, "laptop", "", private, public)
		passwords := s.device.acceptPasswords(map[string]string{"ubuntu": "right"})().PasswordCallback
		s.device.config = func() *ssh.ServerConfig {
			next := s.device.interactive(map[string]string{"Verification code: ": "123456"})()
			return &ssh.ServerConfig{PasswordCallback: passwords, PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
				return nil, &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{KeyboardInteractiveCallback: next.KeyboardInteractiveCallback}}
			}}
		}
		s.backend.plan.SignIns = []SignIn{keySignIn(key, "ubuntu"), deviceSignIn}
		p := s.page()
		p.send(openFrame())
		for range 2 {
			p.expect("prompt")
			p.answer("000000")
		}
		ready := p.expect("ready")
		assert.EqualValues(t, 7, ready["credential_id"])
		assert.Equal(t, "Your key was accepted for ubuntu, but what the device asked for after it was not. Signed in as ubuntu with the device credential.", ready["notice"])
		assert.Equal(t, []string{"000000", "000000", "right"}, s.device.seen())
	})
}
