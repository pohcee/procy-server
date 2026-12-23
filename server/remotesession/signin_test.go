package remotesession

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

func TestSignInWithSavedPassword(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		var got *terminal
		var first size
		s.backend.plan.SignIns[0].FirstCommand = "tmux attach\n"
		s.device.shell = func(c *terminal) {
			got, first = c, <-c.sizes
			echoShell(c)
		}
		p := s.page()
		p.send(openFrame())
		assert.Equal(t, "connecting", p.expect("status")["stage"])
		assert.Equal(t, "signing_in", p.expect("status")["stage"])
		ready := p.expect("ready")
		assert.Equal(t, "ubuntu", ready["username"])
		assert.EqualValues(t, 7, ready["credential_id"])
		assert.Equal(t, "main", ready["credential_label"])
		assert.Equal(t, false, ready["resumed"])
		assert.EqualValues(t, 0, ready["offset"])
		assert.Equal(t, false, ready["truncated"])
		assert.GreaterOrEqual(t, len(ready["resume_token"].(string)), 43)
		p.expectOutput("<tmux attach>")
		assert.Equal(t, "xterm-256color", got.term)
		assert.Equal(t, size{100, 30}, first)

		p.typed("hello\r")
		p.expectOutput("<hello>")
		p.send(map[string]any{"type": "ping"})
		p.expect("pong")
		p.typed("exit 3\r")
		p.expectOutput("bye")
		exit := p.expectExit(ReasonExited)
		assert.EqualValues(t, 3, exit["code"])
		<-p.served

		s.m.Close()
		require.Len(t, s.backend.started, 1)
		require.Len(t, s.backend.ended, 1)
		i := s.backend.ended[0].info
		assert.Equal(t, s.backend.started[0], i)
		assert.Equal(t, Target{"127.0.0.1", 22}, i.Target)
		assert.Equal(t, "client-1", i.ClientID)
		assert.Equal(t, int64(7), i.CredentialID)
		assert.Equal(t, ReasonExited, s.backend.ended[0].reason)
		assert.Equal(t, []string{"right"}, s.device.seen())

		// The key was remembered before the password was sent.
		assert.Equal(t, []string{""}, s.backend.replaced)
		assert.Equal(t, ssh.FingerprintSHA256(s.device.keys[0].PublicKey()), s.backend.fingerprint)
		assert.Zero(t, s.backend.passwordsAt)
	})
}

func acceptKey(key ssh.PublicKey) func() *ssh.ServerConfig {
	return func() *ssh.ServerConfig {
		return &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if string(k.Marshal()) == string(key.Marshal()) {
				return nil, nil
			}
			return nil, errors.New("no")
		}}
	}
}

func TestSignInWithKey(t *testing.T) {
	for name, passphrase := range map[string]string{"plain": "", "encrypted": "open sesame"} {
		t.Run(name, func(t *testing.T) {
			key, public := newPrivateKey(t, passphrase)
			run(t, Options{}, func(s *setup) {
				s.device.config = acceptKey(public)
				s.backend.plan.SignIns = []SignIn{{Username: "ubuntu", PrivateKey: key, Passphrase: passphrase}}
				p, _ := s.open()
				p.typed("exit 0\r")
				assert.EqualValues(t, 0, p.expectExit(ReasonExited)["code"])
			})
		})
	}
}

// interactive is a server that asks questions, one round after the other.
func (d *device) interactive(rounds ...map[string]string) func() *ssh.ServerConfig {
	return func() *ssh.ServerConfig {
		return &ssh.ServerConfig{KeyboardInteractiveCallback: func(c ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			ok := true
			for _, round := range rounds {
				var questions, want []string
				for q, a := range round {
					questions, want = append(questions, q), append(want, a)
				}
				answers, err := ask("", "Two-factor sign-in", questions, make([]bool, len(questions)))
				if err != nil {
					return nil, err
				}
				for i := range answers {
					d.note(c.User(), answers[i])
					ok = ok && answers[i] == want[i]
				}
			}
			if !ok {
				return nil, errors.New("no")
			}
			return nil, nil
		}}
	}
}

func TestKeyboardInteractivePasswordIsAnsweredOnce(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.device.config = s.device.interactive(map[string]string{"Password: ": "right"})
		s.open()
		assert.Equal(t, []string{"right"}, s.device.seen())
	})
}

func TestOneTimeCodeAfterThePassword(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.device.config = s.device.interactive(
			map[string]string{"Password: ": "right"}, map[string]string{"Verification code: ": "123456"})
		p := s.page()
		p.send(openFrame())
		prompt := p.expect("prompt")
		assert.Equal(t, "Two-factor sign-in", prompt["instruction"])
		assert.Equal(t, []any{map[string]any{"text": "Verification code: ", "echo": false}}, prompt["prompts"])
		time.Sleep(4 * time.Minute) // a person may take longer than a server
		p.send(map[string]any{"type": "answers", "answers": []string{"123456"}})
		p.expect("ready")
		assert.Equal(t, []string{"right", "123456"}, s.device.seen())
	})
}

func TestOneTimeCodeBeforeThePassword(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.device.config = s.device.interactive(
			map[string]string{"Verification code: ": "123456"}, map[string]string{"Password: ": "right"})
		p := s.page()
		p.send(openFrame())
		p.expect("prompt")
		p.send(map[string]any{"type": "answers", "answers": []string{"123456"}})
		p.expect("ready")
		assert.Equal(t, []string{"123456", "right"}, s.device.seen())
	})
}

func TestOnlyAQuestionForThePasswordGetsIt(t *testing.T) {
	for question, want := range map[string]bool{
		"Password: ": true, "Password for jane@host:": true, "(current) UNIX password: ": true, "Passwort: ": true, "Пароль:": true, "密码：": true,
		"Verification code: ": false, "TOTP: ": false, "Password & verification code: ": false, "One-time password (OATH) for `jane': ": false,
		"Enter PASSCODE: ": false, "Yubikey for `jane': ": false, "Challenge: ": false, "Response: ": false, "动态密码：": false,
		"New password: ": false, "Retype new password: ": false, "": false,
	} {
		assert.Equal(t, want, asksForPassword(question), question)
	}
	run(t, Options{}, func(s *setup) {
		s.device.config = s.device.interactive(map[string]string{"TOTP: ": "123456"}, map[string]string{"Password: ": "right"})
		p := s.page()
		p.send(openFrame())
		assert.Equal(t, []any{map[string]any{"text": "TOTP: ", "echo": false}}, p.expect("prompt")["prompts"])
		assert.Empty(t, s.device.seen())
		p.send(map[string]any{"type": "answers", "answers": []string{"123456"}})
		p.expect("ready")
		assert.Equal(t, []string{"123456", "right"}, s.device.seen())
	})
}

// An approval on a phone happens after the answer, and a person needs longer for it than a server.
func TestServerMayWaitForAnApproval(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.device.config = func() *ssh.ServerConfig {
			return &ssh.ServerConfig{KeyboardInteractiveCallback: func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
				if _, err := ask("", "Pushed a request to your \x1b[1mphone\x1b[0m.", nil, nil); err != nil {
					return nil, err
				}
				_, err := ask("", "", []string{"Passcode or option (1-3): "}, []bool{true})
				time.Sleep(90 * time.Second)
				return nil, err
			}}
		}
		p := s.page()
		p.send(openFrame())
		assert.Equal(t, "Pushed a request to your phone.", p.expect("prompt")["instruction"])
		p.send(map[string]any{"type": "answers", "answers": []string{"1"}})
		p.expect("ready")
	})
}

func TestRefusalsComeWithTheServersWords(t *testing.T) {
	refuse := func(s *setup) func() *ssh.ServerConfig {
		return func() *ssh.ServerConfig {
			c := s.device.acceptPasswords(nil)()
			c.BannerCallback = func(ssh.ConnMetadata) string { return "Closed for \x1b[31mmaintenance\x1b[0m\a.\r\nCall us.\r\n" }
			return c
		}
	}
	const said = "Closed for maintenance.\nCall us."
	run(t, Options{}, func(s *setup) {
		s.device.config = refuse(s)
		p := s.page()
		p.send(openFrame())
		assert.Equal(t, said, p.expect("auth_required")["said"])
		p.send(map[string]any{"type": "auth", "username": "ubuntu", "password": "a"})
		assert.Equal(t, said, p.expect("auth_required")["said"])
		p.send(map[string]any{"type": "auth", "username": "ubuntu", "password": "b"})
		assert.Contains(t, p.expectError(CodeSignInFailed)["message"], "for ubuntu. It said: “"+said+"”")
	})
	run(t, Options{}, func(s *setup) { // a form before any attempt has nothing to tell
		s.device.config = refuse(s)
		s.backend.plan.SignIns = nil
		p := s.page()
		p.send(openFrame())
		assert.NotContains(t, p.expect("auth_required"), "said")
		p.send(map[string]any{"type": "disconnect"})
		p.expectExit(ReasonDisconnected)
	})
	refused := func(greeting, want string, closed bool) { // before the sign-in starts
		run(t, Options{}, func(s *setup) {
			s.backend.dial = func(context.Context) (io.ReadWriteCloser, error) {
				ours, theirs := pipe()
				_, _ = io.WriteString(theirs, greeting)
				theirs.out.close()
				if closed { // nothing can be written any more either
					theirs.in.close()
				}
				return ours, nil
			}
			p := s.page()
			p.send(openFrame())
			assert.Contains(t, p.expectError(CodeTargetUnreachable)["message"], want)
		})
	}
	for _, closed := range []bool{false, true} {
		refused("Not allowed at this time\r\n", "It said: “Not allowed at this time”", closed)
		refused("SSH-2.0-OpenSSH_9.9\r\n", "The SSH server at 127.0.0.1:22 closed the connection.", closed)
	}
}

func TestServerWithLargeGroupsOnly(t *testing.T) {
	for _, algorithm := range []string{ssh.KeyExchangeDH16SHA512, ssh.KeyExchangeDHGEXSHA256, ssh.InsecureKeyExchangeDH14SHA1} {
		run(t, Options{}, func(s *setup) {
			accept := s.device.config
			s.device.config = func() *ssh.ServerConfig {
				c := accept()
				c.KeyExchanges = []string{algorithm}
				return c
			}
			s.open()
		})
	}
}

func TestPasswordMethodThenOneTimeCode(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.device.config = func() *ssh.ServerConfig {
			return &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
				s.device.note(c.User(), string(p))
				return nil, &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{
					KeyboardInteractiveCallback: s.device.interactive(map[string]string{"Password: ": "a code in fact"})().KeyboardInteractiveCallback,
				}}
			}}
		}
		p := s.page()
		p.send(openFrame())
		p.expect("prompt") // the password isn't given a second time
		p.send(map[string]any{"type": "answers", "answers": []string{"a code in fact"}})
		p.expect("ready")
		assert.Equal(t, []string{"right", "a code in fact"}, s.device.seen())
	})
}

func TestKeyThenPasswordAsksForThePassword(t *testing.T) {
	key, public := newPrivateKey(t, "")
	run(t, Options{}, func(s *setup) {
		s.device.config = func() *ssh.ServerConfig {
			c := acceptKey(public)()
			check := c.PublicKeyCallback
			c.PublicKeyCallback = func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
				if _, err := check(m, k); err != nil {
					return nil, err
				}
				return nil, &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{
					PasswordCallback: s.device.acceptPasswords(map[string]string{"ubuntu": "right"})().PasswordCallback}}
			}
			return c
		}
		s.backend.plan.SignIns = []SignIn{{Username: "ubuntu", PrivateKey: key}}
		p := s.page()
		p.send(openFrame())
		prompt := p.expect("prompt")
		assert.Equal(t, []any{map[string]any{"text": "Password for ubuntu:", "echo": false}}, prompt["prompts"])
		p.send(map[string]any{"type": "answers", "answers": []string{"right"}})
		p.expect("ready")
	})
}

func TestWrongOneTimeCodeTriesTheSameSignInOnceMore(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.device.config = s.device.interactive(
			map[string]string{"Password: ": "right"}, map[string]string{"Code: ": "123456"})
		p := s.page()
		p.send(openFrame())
		for i := range 2 {
			prompt := p.expect("prompt")
			assert.Equal(t, i == 1, prompt["retry"] == true, "the second one says why it is asked again")
			p.send(map[string]any{"type": "answers", "answers": []string{"1"}})
		}
		assert.Equal(t, "refused", p.expect("auth_required")["reason"])
		p.send(map[string]any{"type": "auth", "username": "ubuntu", "password": "right"})
		p.expect("prompt")
		p.send(map[string]any{"type": "answers", "answers": []string{"1"}})
		p.expectError(CodeSignInFailed)
		assert.Equal(t, 3, s.device.dialed())
	})
}

func TestRefusedSignInsAreFollowedByTheNext(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.backend.plan.SignIns = []SignIn{
			{CredentialID: 1, Username: "deploy", Password: "wrong-a"},
			{CredentialID: 2, Username: "ubuntu", Password: "right"},
		}
		p := s.page()
		p.send(openFrame())
		ready := p.expect("ready")
		assert.EqualValues(t, 2, ready["credential_id"])
		assert.Equal(t, "The saved sign-in for deploy was not accepted. Signed in as ubuntu.", ready["notice"])
		assert.Equal(t, []string{"wrong-a", "right"}, s.device.seen())
	})
}

func TestThreeAttemptsAtMost(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.backend.plan.SignIns = []SignIn{
			{CredentialID: 1, Username: "a", Password: "1"}, {CredentialID: 2, Username: "b", Password: "2"},
			{CredentialID: 3, Username: "c", Password: "3"}, {CredentialID: 4, Username: "ubuntu", Password: "right"},
		}
		p := s.page()
		p.send(openFrame())
		p.expect("auth_required") // the person may know better, once
		assert.Equal(t, []string{"1", "2", "3"}, s.device.seen())
		p.send(map[string]any{"type": "auth", "username": "ubuntu", "password": "4"})
		p.expectError(CodeSignInFailed)
		assert.Empty(t, s.backend.started)
	})
	run(t, Options{}, func(s *setup) { // typed ones count too
		s.backend.plan.SignIns = []SignIn{{CredentialID: 1, Username: "ubuntu", Password: "1"}}
		p := s.page()
		p.send(openFrame())
		for _, password := range []string{"2", "3"} {
			form := p.expect("auth_required")
			assert.Equal(t, "refused", form["reason"])
			assert.Equal(t, "ubuntu", form["username"])
			p.send(map[string]any{"type": "auth", "username": "ubuntu", "password": password})
		}
		p.expectError(CodeSignInFailed)
		assert.Equal(t, []string{"1", "2", "3"}, s.device.seen())
	})
}

func TestPasswordIsSentOnceIfBothMethodsAreOffered(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.device.config = func() *ssh.ServerConfig {
			c := s.device.acceptPasswords(nil)()
			c.KeyboardInteractiveCallback = s.device.interactive(map[string]string{"Password: ": "x"})().KeyboardInteractiveCallback
			return c
		}
		p := s.page()
		p.send(openFrame())
		p.expect("auth_required")
		assert.Equal(t, []string{"right"}, s.device.seen())
	})
}

func TestExplicitSignInNeverFallsThrough(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.backend.plan.Explicit = true
		s.backend.plan.SignIns = []SignIn{
			{CredentialID: 1, Username: "deploy", Password: "wrong"}, {CredentialID: 2, Username: "ubuntu", Password: "right"},
		}
		p := s.page()
		p.send(openFrame())
		form := p.expect("auth_required")
		assert.Equal(t, "refused", form["reason"])
		assert.Equal(t, "deploy", form["username"])
		assert.Equal(t, []string{"wrong"}, s.device.seen())
		p.send(map[string]any{"type": "disconnect"})
		p.expectExit(ReasonDisconnected)
	})
}

func TestTypedSignInIsSavedAfterItWorked(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.backend.plan.SignIns = nil
		s.backend.plan.AskUsername = "ubuntu"
		p := s.page()
		p.send(openFrame())
		form := p.expect("auth_required")
		assert.Equal(t, map[string]any{"type": "auth_required", "username": "ubuntu", "can_save": true, "reason": "none_saved"}, form)
		// A double click must not use up an attempt later.
		p.send(map[string]any{"type": "auth", "username": "ubuntu", "password": "wrong", "save": true})
		p.send(map[string]any{"type": "auth", "username": "ubuntu", "password": "wrong", "save": true})
		time.Sleep(time.Second)
		p.expect("auth_required")
		p.mu.Lock()
		p.frames = nil // there may be another one
		p.mu.Unlock()
		assert.Empty(t, s.backend.saved)
		p.send(map[string]any{"type": "auth", "username": "ubuntu", "password": "right", "save": true})
		p.expect("ready")
		assert.Equal(t, []saved{{"ubuntu", "right"}}, s.backend.saved)
		assert.Equal(t, []string{"wrong", "right"}, s.device.seen())
	})
	run(t, Options{}, func(s *setup) { // the same wrong password again never reaches the device
		s.backend.plan.SignIns = nil
		p := s.page()
		p.send(openFrame())
		for range 5 {
			p.expect("auth_required")
			p.send(map[string]any{"type": "auth", "username": "ubuntu", "password": "wrong"})
		}
		assert.Equal(t, "refused", p.expect("auth_required")["reason"])
		assert.Equal(t, []string{"wrong"}, s.device.seen())
	})
	run(t, Options{}, func(s *setup) { // typed with "Other connection"
		p := s.page()
		f := openFrame()
		f["username"], f["password"], f["save"] = "ubuntu", "right", true
		p.send(f)
		p.expect("ready")
		assert.Equal(t, []saved{{"ubuntu", "right"}}, s.backend.saved)
	})
	run(t, Options{}, func(s *setup) { // not without the permission
		s.backend.plan.CanSave = false
		p := s.page()
		f := openFrame()
		f["username"], f["password"], f["save"] = "ubuntu", "right", true
		p.send(f)
		p.expect("ready")
		assert.Empty(t, s.backend.saved)
	})
	run(t, Options{}, func(s *setup) { // a failure to save doesn't cost the session
		s.backend.saveErr = errors.New("disk full")
		p := s.page()
		f := openFrame()
		f["username"], f["password"], f["save"] = "ubuntu", "right", true
		p.send(f)
		assert.Equal(t, "The sign-in could not be saved.", p.expect("ready")["notice"])
	})
}

// ran reports whether the shell got a line by itself.
func (b *browser) ran(line string) bool {
	time.Sleep(time.Second)
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.Contains(string(b.output), "<"+line+">")
}

// Others choose the first command of a credential. It must not run with what a person has.
func TestFirstCommandOnlyWithTheSecretOfItsCredential(t *testing.T) {
	private, public := newPrivateKey(t, "")
	type round = map[string]string
	password, code := round{"Password: ": "right"}, round{"Verification code: ": "right"}
	asks := func(rounds ...round) func(*device) *ssh.ServerConfig {
		return func(d *device) *ssh.ServerConfig { return d.interactive(rounds...)() }
	}
	passwords := func(d *device) *ssh.ServerConfig { return d.acceptPasswords(map[string]string{"ubuntu": "right"})() }
	keys := func(*device) *ssh.ServerConfig { return acceptKey(public)() }
	// says is a server that says something without a question, after the rounds.
	says := func(text string, rounds ...round) func(*device) *ssh.ServerConfig {
		return func(d *device) *ssh.ServerConfig {
			check := d.interactive(rounds...)().KeyboardInteractiveCallback
			return &ssh.ServerConfig{KeyboardInteractiveCallback: func(c ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
				if _, err := check(c, ask); err != nil {
					return nil, err
				}
				_, err := ask("", text, nil, nil)
				return nil, err
			}}
		}
	}
	for name, tc := range map[string]struct {
		saved   SignIn
		own     bool // and a personal key
		steps   []func(*device) *ssh.ServerConfig
		answers int // of the person
		runs    bool
	}{
		"saved password":                         {SignIn{Password: "right"}, false, []func(*device) *ssh.ServerConfig{passwords}, 0, true},
		"asked for it":                           {SignIn{Password: "right"}, false, []func(*device) *ssh.ServerConfig{asks(password)}, 0, true},
		"asked for it, as OpenSSH with PAM does": {SignIn{Password: "right"}, false, []func(*device) *ssh.ServerConfig{says("", password)}, 0, true},
		"a code and then that":                   {SignIn{Password: "right"}, false, []func(*device) *ssh.ServerConfig{asks(code, password)}, 1, false},
		"accepted, then a code":                  {SignIn{Password: "right"}, false, []func(*device) *ssh.ServerConfig{passwords, asks(code)}, 1, false},
		"accepted, then a secret of the person":  {SignIn{Password: "right"}, false, []func(*device) *ssh.ServerConfig{passwords, asks(round{"Secret: ": "right"})}, 1, false},
		"accepted, then approved elsewhere":      {SignIn{Password: "right"}, false, []func(*device) *ssh.ServerConfig{passwords, says("Approve at https://example.com/x")}, 0, false},
		"then something else in one go":          {SignIn{Password: "right"}, false, []func(*device) *ssh.ServerConfig{asks(password, code)}, 1, false},
		"then a typed password":                  {SignIn{Password: "right"}, false, []func(*device) *ssh.ServerConfig{asks(password, password)}, 1, false},
		"then approved elsewhere":                {SignIn{Password: "right"}, false, []func(*device) *ssh.ServerConfig{says("Approve at https://example.com/x", password)}, 0, false},
		"only approved elsewhere":                {SignIn{Password: "right"}, false, []func(*device) *ssh.ServerConfig{says("Approve at https://example.com/x")}, 0, false},
		"only a code":                            {SignIn{Password: "right"}, false, []func(*device) *ssh.ServerConfig{asks(code)}, 1, false},
		"only a secret of the person":            {SignIn{Password: "right"}, false, []func(*device) *ssh.ServerConfig{asks(round{"Secret: ": "right"})}, 1, false},
		"nothing at all":                         {SignIn{Password: "right"}, false, []func(*device) *ssh.ServerConfig{func(*device) *ssh.ServerConfig { return &ssh.ServerConfig{NoClientAuth: true} }}, 0, false},
		"saved key":                              {SignIn{PrivateKey: private}, false, []func(*device) *ssh.ServerConfig{keys}, 0, true},
		"saved key, then the saved password":     {SignIn{PrivateKey: private, Password: "right"}, false, []func(*device) *ssh.ServerConfig{keys, passwords}, 0, true},
		"saved key, then a code":                 {SignIn{PrivateKey: private}, false, []func(*device) *ssh.ServerConfig{keys, asks(code)}, 1, false},
		"personal key":                           {SignIn{Password: "right"}, true, []func(*device) *ssh.ServerConfig{keys}, 0, false},
		"saved password, personal key":           {SignIn{Password: "right"}, true, []func(*device) *ssh.ServerConfig{passwords, keys}, 0, false},
		"personal key, then a code":              {SignIn{Password: "right"}, true, []func(*device) *ssh.ServerConfig{keys, asks(code)}, 1, false},
	} {
		t.Run(name, func(t *testing.T) {
			run(t, Options{}, func(s *setup) {
				s.device.config = func() *ssh.ServerConfig { return inSteps(s.device, tc.steps) }
				si := tc.saved
				si.CredentialID, si.Username, si.FirstCommand = 7, "ubuntu", "theirs"
				s.backend.plan.SignIns = []SignIn{si}
				if tc.own {
					s.backend.plan.SignIns = []SignIn{keySignIn(s.addOwnKey(3, "laptop", "", private, public), "ubuntu"), si}
				}
				p := s.page()
				p.send(openFrame())
				for range tc.answers {
					p.expect("prompt")
					p.answer("right")
				}
				ready := p.expect("ready")
				assert.Equal(t, tc.runs, p.ran("theirs"))
				if tc.own { // a script can't go on with it
					assert.EqualValues(t, 3, ready["key_id"])
					s.backend.script = true
					again := s.page()
					again.send(resumeFrame(ready, 0))
					assert.Equal(t, CodeResumeFailed, again.expect("error")["code"])
				} else {
					assert.Nil(t, ready["key_id"])
				}
			})
		})
	}
}

// inSteps is a server that wants all of steps, one after the other.
func inSteps(d *device, steps []func(*device) *ssh.ServerConfig) *ssh.ServerConfig {
	c := steps[0](d)
	if len(steps) == 1 {
		return c
	}
	rest := inSteps(d, steps[1:])
	next := &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{PasswordCallback: rest.PasswordCallback,
		PublicKeyCallback: rest.PublicKeyCallback, KeyboardInteractiveCallback: rest.KeyboardInteractiveCallback}}
	if check := c.PasswordCallback; check != nil {
		c.PasswordCallback = func(m ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if _, err := check(m, password); err != nil {
				return nil, err
			}
			return nil, next
		}
	}
	if check := c.PublicKeyCallback; check != nil {
		c.PublicKeyCallback = func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) { //nolint:gosec // G408: a test
			if _, err := check(m, k); err != nil {
				return nil, err
			}
			return nil, next
		}
	}
	return c
}

func TestFirstCommandBelongsToTheSignIn(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.backend.plan.SignIns = []SignIn{{Username: "deploy", Password: "x", FirstCommand: "theirs"}, {Username: "ubuntu", Password: "right", FirstCommand: "ours"}}
		p := s.page()
		p.send(openFrame())
		p.expect("ready")
		p.expectOutput("<ours>")
		assert.NotContains(t, string(p.output), "theirs")

		s.backend.plan.SignIns = []SignIn{{Username: "ubuntu", FirstCommand: "theirs"}}
		p = s.page()
		p.send(openFrame())
		p.expect("auth_required")
		p.send(map[string]any{"type": "auth", "username": "ubuntu", "password": "right"})
		p.expect("ready")
		assert.False(t, p.ran("theirs"))
	})
}

func TestUsernameOnlyCredentialAsks(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.backend.plan.SignIns = []SignIn{{CredentialID: 5, Label: "main", Username: "ubuntu"}, {CredentialID: 6, Username: "deploy", Password: "x"}}
		s.backend.plan.AskReason = AskVaultLocked
		p := s.page()
		p.send(openFrame())
		form := p.expect("auth_required")
		assert.Equal(t, "ubuntu", form["username"])
		assert.Equal(t, "vault_locked", form["reason"])
		p.send(map[string]any{"type": "auth", "username": "", "password": "right"})
		ready := p.expect("ready")
		assert.EqualValues(t, 5, ready["credential_id"])
		assert.Equal(t, []string{"right"}, s.device.seen())
	})
}

func TestChangedHostKeyStopsBeforeThePassword(t *testing.T) {
	other := newHostKey(t)
	known := func(s *setup) {
		s.backend.fingerprint, s.backend.algorithm = ssh.FingerprintSHA256(other.PublicKey()), other.PublicKey().Type()
	}
	run(t, Options{}, func(s *setup) {
		known(s)
		p := s.page()
		p.send(openFrame())
		changed := p.expect("host_key_changed")
		assert.Equal(t, ssh.FingerprintSHA256(other.PublicKey()), changed["old_fingerprint"])
		assert.Equal(t, ssh.FingerprintSHA256(s.device.keys[0].PublicKey()), changed["new_fingerprint"])
		assert.Equal(t, false, changed["can_accept"])
		p.expectError(CodeHostKeyRejected)
		assert.Empty(t, s.device.seen())
		assert.Empty(t, s.backend.replaced)
	})
	run(t, Options{}, func(s *setup) {
		known(s)
		s.backend.plan.CanAcceptHostKey = true
		p := s.page()
		p.send(openFrame())
		changed := p.expect("host_key_changed")
		assert.Equal(t, true, changed["can_accept"])
		time.Sleep(time.Minute)
		assert.Empty(t, s.device.seen())
		p.send(map[string]any{"type": "accept_host_key", "fingerprint": changed["new_fingerprint"]})
		p.expect("ready")
		assert.Equal(t, []string{ssh.FingerprintSHA256(other.PublicKey())}, s.backend.replaced)
		assert.Equal(t, changed["new_fingerprint"], s.backend.fingerprint)
		assert.Zero(t, s.backend.passwordsAt)
		assert.Equal(t, 2, s.device.dialed())
	})
	run(t, Options{}, func(s *setup) { // another fingerprint is no acceptance
		known(s)
		s.backend.plan.CanAcceptHostKey = true
		p := s.page()
		p.send(openFrame())
		p.expect("host_key_changed")
		p.send(map[string]any{"type": "accept_host_key", "fingerprint": ssh.FingerprintSHA256(other.PublicKey())})
		p.expectError(CodeHostKeyRejected)
		assert.Empty(t, s.device.seen())
	})
	third := newHostKey(t)
	run(t, Options{}, func(s *setup) { // the key changes again after it was accepted
		known(s)
		s.backend.plan.CanAcceptHostKey = true
		p := s.page()
		p.send(openFrame())
		changed := p.expect("host_key_changed")
		s.device.keys = []ssh.Signer{third}
		p.send(map[string]any{"type": "accept_host_key", "fingerprint": changed["new_fingerprint"]})
		p.expectError(CodeHostKeyRejected)
		assert.Empty(t, s.device.seen())
		assert.Empty(t, s.backend.replaced)
	})
}

// Somebody else's terminal remembers a key while this one waits for a person.
func TestHostKeyRememberedMeanwhile(t *testing.T) {
	other, third := newHostKey(t), newHostKey(t)
	remember := func(s *setup, k ssh.Signer) {
		s.backend.mu.Lock()
		defer s.backend.mu.Unlock()
		s.backend.fingerprint, s.backend.algorithm = ssh.FingerprintSHA256(k.PublicKey()), k.PublicKey().Type()
	}
	run(t, Options{}, func(s *setup) { // while the form is open
		s.backend.plan.SignIns = nil
		p := s.page()
		p.send(openFrame())
		p.expect("auth_required")
		remember(s, other)
		p.send(map[string]any{"type": "auth", "username": "ubuntu", "password": "right"})
		changed := p.expect("host_key_changed")
		assert.Equal(t, ssh.FingerprintSHA256(other.PublicKey()), changed["old_fingerprint"])
		p.expectError(CodeHostKeyRejected)
		assert.Empty(t, s.device.seen())
		assert.Empty(t, s.backend.replaced)
	})
	run(t, Options{}, func(s *setup) { // while a changed key is shown
		s.backend.plan.CanAcceptHostKey = true
		remember(s, other)
		p := s.page()
		p.send(openFrame())
		changed := p.expect("host_key_changed")
		remember(s, third)
		p.send(map[string]any{"type": "accept_host_key", "fingerprint": changed["new_fingerprint"]})
		p.expectError(CodeHostKeyRejected)
		assert.Empty(t, s.device.seen())
		assert.Empty(t, s.backend.replaced)
	})
	run(t, Options{}, func(s *setup) { // somebody else accepted the same one
		s.backend.plan.CanAcceptHostKey = true
		remember(s, other)
		p := s.page()
		p.send(openFrame())
		changed := p.expect("host_key_changed")
		remember(s, s.device.keys[0])
		p.send(map[string]any{"type": "accept_host_key", "fingerprint": changed["new_fingerprint"]})
		p.expect("ready")
		assert.Empty(t, s.backend.replaced)
	})
}

func TestHostKeyThatCantBeRememberedStops(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.backend.trust = errors.New("database down")
		p := s.page()
		p.send(openFrame())
		assert.NotContains(t, p.expectError(CodeInternal)["message"], "database")
		assert.Empty(t, s.device.seen())
	})
}

func TestServerWithSeveralHostKeys(t *testing.T) {
	ec := newECDSAHostKey(t)
	for _, known := range []int{0, 1} {
		run(t, Options{}, func(s *setup) {
			s.device.keys = append(s.device.keys, ec)
			k := s.device.keys[known].PublicKey()
			s.backend.fingerprint, s.backend.algorithm = ssh.FingerprintSHA256(k), k.Type()
			s.open()
			assert.Empty(t, s.backend.replaced)
		})
	}
	assert.Equal(t, []string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSA}, hostKeyAlgorithms("ssh-rsa")[:3])
	assert.Equal(t, ssh.KeyAlgoED25519, hostKeyAlgorithms("")[0])
	for _, a := range hostKeyAlgorithms("") {
		assert.NotContains(t, a, "cert")
	}
}

func TestKeyRenewalKeepsTheSession(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		passwords := s.device.config
		s.device.config = func() *ssh.ServerConfig {
			c := passwords()
			c.RekeyThreshold = 1 << 12
			return c
		}
		p, _ := s.open()
		for range 20 {
			p.typed(strings.Repeat("x", 1000) + "\r")
			p.expectOutput("x>")
		}
		assert.Len(t, s.backend.replaced, 1)
	})
}

func TestUnreachable(t *testing.T) {
	failing := func(dial func(context.Context) (io.ReadWriteCloser, error), code, text string) {
		t.Helper()
		run(t, Options{}, func(s *setup) {
			s.backend.dial = dial
			p := s.page()
			p.send(openFrame())
			assert.Contains(t, p.expectError(code)["message"], text)
			assert.Empty(t, s.backend.started)
		})
	}
	failing(func(context.Context) (io.ReadWriteCloser, error) {
		return nil, &Error{CodeDeviceOffline, "The device is offline."}
	}, CodeDeviceOffline, "offline")
	failing(func(context.Context) (io.ReadWriteCloser, error) {
		return nil, errors.New("refused")
	}, CodeTargetUnreachable, "could not connect to 127.0.0.1:22")
	failing(func(ctx context.Context) (io.ReadWriteCloser, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}, CodeTargetUnreachable, "in time")
	failing(func(context.Context) (io.ReadWriteCloser, error) { // accepts and says nothing
		ours, _ := pipe()
		return ours, nil
	}, CodeTargetUnreachable, "in time")
	failing(func(context.Context) (io.ReadWriteCloser, error) { // a web server
		ours, theirs := pipe()
		_, _ = io.WriteString(theirs, "HTTP/1.1 400 Bad Request\r\n\r\n")
		_ = theirs.Close()
		return ours, nil
	}, CodeTargetUnreachable, "like an SSH server")
}

// lateError fails at the first read, as a device stream does when the device takes long to say no.
type lateError struct{ io.ReadWriteCloser }

func (lateError) Read([]byte) (int, error) {
	return 0, &Error{CodeDeviceOffline, "The device is gone."}
}
func (lateError) Write(p []byte) (int, error) { return len(p), nil }
func (lateError) Close() error                { return nil }

func TestStreamThatFailsLateIsExplained(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.backend.dial = func(context.Context) (io.ReadWriteCloser, error) { return lateError{}, nil }
		p := s.page()
		p.send(openFrame())
		assert.Equal(t, "The device is gone.", p.expectError(CodeDeviceOffline)["message"])
	})
}

func TestOutdatedServer(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.device.config = func() *ssh.ServerConfig {
			c := &ssh.ServerConfig{NoClientAuth: true}
			c.Ciphers = []string{ssh.InsecureCipherAES128CBC}
			return c
		}
		p := s.page()
		p.send(openFrame())
		assert.Contains(t, p.expectError(CodeTargetUnreachable)["message"], "outdated encryption")
	})
}

func TestPersonsHaveFiveMinutes(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.backend.plan.SignIns = nil
		start := time.Now()
		p := s.page()
		p.send(openFrame())
		p.expect("auth_required")
		p.expectError(CodeSignInFailed)
		assert.Equal(t, 5*time.Minute, time.Since(start))
	})
}

func TestServerThatGivesUpDuringAPrompt(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.device.config = s.device.interactive(map[string]string{"Code: ": "1"})
		p := s.page()
		p.send(openFrame())
		p.expect("prompt")
		s.device.cut()
		assert.Equal(t, "refused", p.expect("auth_required")["reason"])
	})
}

func TestPrepareErrors(t *testing.T) {
	run(t, Options{}, func(s *setup) {
		s.backend.err = &Error{CodeCredentialNotFound, "That credential does not exist."}
		p := s.page()
		p.send(openFrame())
		p.expectError(CodeCredentialNotFound)
		s.backend.err = errors.New("secret database error")
		p = s.page()
		p.send(openFrame())
		assert.NotContains(t, p.expectError(CodeInternal)["message"], "secret")
	})
}

func TestLeavingDuringSignIn(t *testing.T) {
	run(t, Options{MaxPerUser: 1}, func(s *setup) {
		s.backend.plan.SignIns = nil
		p := s.page()
		p.send(openFrame())
		p.expect("auth_required")

		second := s.page() // one that waits for a person counts
		second.send(openFrame())
		second.expectError(CodeTooManySessions)

		p.drop()
		time.Sleep(time.Second)
		third := s.page()
		third.send(openFrame())
		third.expect("auth_required")
	})
}

func TestNoSecretInTheLog(t *testing.T) {
	key, _ := newPrivateKey(t, "pass-phrase")
	run(t, Options{}, func(s *setup) {
		s.backend.plan.SignIns = []SignIn{
			{Username: "a", Password: "hunter2"}, {Username: "b", PrivateKey: key, Passphrase: "other-phrase"}}
		p := s.page()
		p.send(openFrame())
		p.expect("auth_required")
		p.send(map[string]any{"type": "auth", "username": "ubuntu", "password": "right"})
		p.expectOutput("$ ")
		p.typed("typed-text\r")
		p.expectOutput("typed-text")
		s.m.Close()
		log, err := os.ReadFile(s.log)
		require.NoError(t, err)
		assert.Contains(t, string(log), "signed in")
		for _, secret := range []string{"hunter2", "right", "phrase", "typed-text", "PRIVATE"} {
			assert.NotContains(t, string(log), secret)
		}
	})
}

// On an approval of one service, a host key that isn't remembered yet isn't trusted: it would be kept for everyone.
// The message says to have an administrator connect first; a changed key says it too.
func TestNewHostKeyNeedsSomeoneWhoMayKeepIt(t *testing.T) {
	const why = "An approval of one service can't trust it: ask an administrator to connect first."
	run(t, Options{}, func(s *setup) {
		s.backend.plan.NoNewHostKey = why
		p := s.page()
		p.send(openFrame())
		msg := p.expectError(CodeHostKeyRejected)["message"]
		assert.Contains(t, msg, "isn't known yet")
		assert.Contains(t, msg, why)
		assert.Empty(t, s.device.seen())
		assert.Empty(t, s.backend.fingerprint, "not remembered")
	})
	other := newHostKey(t)
	run(t, Options{}, func(s *setup) {
		s.backend.fingerprint, s.backend.algorithm = ssh.FingerprintSHA256(other.PublicKey()), other.PublicKey().Type()
		s.backend.plan.NoNewHostKey = why
		p := s.page()
		p.send(openFrame())
		p.expect("host_key_changed")
		assert.Contains(t, p.expectError(CodeHostKeyRejected)["message"], why)
	})
}
