package remotesession

import (
	"context"
	"errors"
	"io"
	"net"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/contain"
)

const (
	clientVersion    = "SSH-2.0-Procy"
	handshakeTimeout = 30 * time.Second // from dialing to a shell, without the time a person takes
	answerTimeout    = 2 * time.Minute  // after an answer: the server may wait for an approval on a phone
	maxPromptRounds  = 12
	maxPrompts       = 10
	maxPromptText    = 4 << 10
	maxSaid          = 1 << 10
	maxGreeting      = 200
)

var (
	// errRefused means that the server didn't accept a sign-in.
	errRefused = errors.New("sign-in refused")
	// errSkipped means that nothing was refused: the person's keys couldn't be used, or they didn't want to.
	errSkipped = errors.New("the keys were skipped")
	// errHungUp means that the server closed the connection before it had seen all that was to be offered.
	errHungUp = errors.New("the server hung up")
	// errDeviceGaveUp means that the server closed the connection while a person was asked.
	errDeviceGaveUp = errors.New("the device closed the connection")
)

// hostKeyChanged stops a connection before anything secret is sent.
type hostKeyChanged struct {
	old, new  string // fingerprints
	algorithm string // of the new key
}

func (h *hostKeyChanged) Error() string { return "the host key has changed" }

// streamConn makes a net.Conn of the stream to the device, for the ssh package, which uses neither
// the addresses nor the deadlines.
type streamConn struct {
	io.ReadWriteCloser
	lastRead atomic.Int64
	moved    atomic.Int64 // bytes in both directions
	once     sync.Once
	gone     chan struct{}

	mu       sync.Mutex
	greeting []byte // the first bytes, which tell what answered
}

func newStreamConn(rwc io.ReadWriteCloser) *streamConn {
	c := &streamConn{ReadWriteCloser: rwc, gone: make(chan struct{})}
	c.lastRead.Store(time.Now().UnixNano())
	return c
}

func (c *streamConn) Read(p []byte) (int, error) {
	n, err := c.ReadWriteCloser.Read(p)
	if n > 0 {
		c.moved.Add(int64(n))
		c.lastRead.Store(time.Now().UnixNano())
		c.mu.Lock()
		c.greeting = append(c.greeting, p[:min(n, maxGreeting-len(c.greeting))]...)
		c.mu.Unlock()
	}
	if err != nil {
		c.once.Do(func() { close(c.gone) })
	}
	return n, err
}

// Write reads what is left if a server has closed the connection before saying hello: it may have
// said why, and the ssh package doesn't look at it any more.
func (c *streamConn) Write(p []byte) (int, error) {
	n, err := c.ReadWriteCloser.Write(p)
	c.moved.Add(int64(max(n, 0)))
	if line, _ := c.greeted(); err != nil && line == "" {
		_, _ = c.Read(make([]byte, maxGreeting))
	}
	return n, err
}

func (c *streamConn) Close() error {
	c.once.Do(func() { close(c.gone) })
	return c.ReadWriteCloser.Close()
}

func (c *streamConn) isClosed() bool {
	select {
	case <-c.gone:
		return true
	default:
		return false
	}
}

// greeted returns the first line that came, and whether an SSH server introduced itself. One that
// refuses before that may say why in the line.
func (c *streamConn) greeted() (line string, isSSH bool) {
	c.mu.Lock()
	text := string(c.greeting)
	c.mu.Unlock()
	line, _, _ = strings.Cut(text, "\n")
	return line, strings.Contains("\n"+text, "\nSSH-")
}

// silence is how long the device has sent nothing at all.
func (c *streamConn) silence() time.Duration {
	return time.Since(time.Unix(0, c.lastRead.Load()))
}

func (c *streamConn) LocalAddr() net.Addr              { return streamAddr{} }
func (c *streamConn) RemoteAddr() net.Addr             { return streamAddr{} }
func (c *streamConn) SetDeadline(time.Time) error      { return nil }
func (c *streamConn) SetReadDeadline(time.Time) error  { return nil }
func (c *streamConn) SetWriteDeadline(time.Time) error { return nil }

type streamAddr struct{}

func (streamAddr) Network() string { return "procy" }
func (streamAddr) String() string  { return "device" }

// watchdog calls onTimeout if a connection doesn't get ready in time. It can be paused while a
// person is asked.
type watchdog struct {
	mu              sync.Mutex
	timer           *time.Timer
	paused, stopped bool
	fired           bool
}

func newWatchdog(d time.Duration, onTimeout func()) *watchdog {
	w := &watchdog{}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.timer = time.AfterFunc(d, func() {
		w.mu.Lock()
		fire := !w.paused && !w.stopped && !w.fired
		w.fired = w.fired || fire
		w.mu.Unlock()
		if fire {
			onTimeout()
		}
	})
	return w
}

func (w *watchdog) pause() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.paused = true
	w.timer.Stop()
}

func (w *watchdog) resume(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.paused = false
	if !w.stopped && !w.fired {
		w.timer.Reset(d)
	}
}

// stop is false if the time was already over.
func (w *watchdog) stop() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stopped = true
	w.timer.Stop()
	return !w.fired
}

// hostKeyAlgorithms are what the ssh package offers by default, except certificates, whose
// fingerprint changes with every renewal. Those of the remembered key come first, or else a server
// with several keys could show another one, which looks like a changed key.
func hostKeyAlgorithms(remembered string) []string {
	plain := slices.DeleteFunc(append(ssh.SupportedAlgorithms().HostKeys, ssh.KeyAlgoRSA), func(a string) bool {
		return strings.Contains(a, "-cert-")
	})
	family := func(a string) string {
		if strings.HasPrefix(a, "rsa-sha2-") {
			return ssh.KeyAlgoRSA
		}
		return a
	}
	slices.SortStableFunc(plain, func(a, b string) int {
		rank := func(algorithm string) int {
			switch {
			case remembered != "" && family(algorithm) == family(remembered):
				return 0
			case algorithm == ssh.KeyAlgoED25519:
				return 1
			case algorithm == ssh.KeyAlgoRSA:
				return 3
			}
			return 2
		}
		return rank(a) - rank(b)
	})
	return plain
}

// keyExchanges are all that the ssh package considers secure, and the one insecure one it offers by
// default. Without this, hardened servers with only the larger groups would be refused.
func keyExchanges() []string {
	return append(ssh.SupportedAlgorithms().KeyExchanges, ssh.InsecureKeyExchangeDH14SHA1)
}

// parseKey reads a private key, which the Backend has already checked when it was saved.
func parseKey(key []byte, passphrase string) (ssh.Signer, error) {
	signer, err := ssh.ParsePrivateKey(key)
	var locked *ssh.PassphraseMissingError
	if errors.As(err, &locked) && passphrase != "" {
		return ssh.ParsePrivateKeyWithPassphrase(key, []byte(passphrase))
	}
	return signer, err
}

// attempt is one connection with one sign-in. The ssh package keeps references to its callbacks for
// as long as the connection lives, so the secrets are removed from here when they aren't needed
// any more.
type attempt struct {
	flow   *flow
	target string
	dog    *watchdog
	conn   *streamConn
	ctx    context.Context

	// Used by the goroutine that signs in only.
	user         string
	offer        *offer
	trying       *keySigner // the personal key that was offered last
	skipped      bool       // a personal key was left out
	counted      bool       // its end was counted as a failure already
	password     string
	signer       ssh.Signer // of the saved private key
	passwordUsed bool       // given to the server, or asked for
	sent         bool       // something secret went to the server
	refused      bool       // the server accepts nothing that we have
	prompted     bool       // a person answered a question
	saved        bool       // the secret of the saved sign-in is the last thing that was given for this step
	helped       bool       // something else was accepted for a step
	retry        bool       // their answers in the attempt before were refused
	rounds       int
	passed       int    // methods that the server accepted, wanting another one
	info         string // what the server said without a question, for the next one
	err          error  // ends the attempt

	// The host key is checked by a goroutine of the ssh package, also later, when keys are renewed.
	mu      sync.Mutex
	made    *session      // once there is one
	key     ssh.PublicKey // accepted for this connection
	hostErr error
	broken  error  // something has panicked
	said    string // the server's banners and notices
}

// note keeps what the server says besides questions: often the reason for a refusal, such as an
// expired account or maintenance.
func (a *attempt) note(text string) error {
	if text = plainText(text); text == "" {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !strings.Contains(a.said, text) {
		a.said = shorten(strings.TrimSpace(a.said+"\n"+text), maxSaid)
	}
	return nil
}

func (a *attempt) notes() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.said
}

var escapeSequence = regexp.MustCompile("\x1b(\\[[0-?]*[ -/]*[@-~]|.)")

// plainText removes what only a terminal understands.
func plainText(s string) string {
	s = escapeSequence.ReplaceAllString(strings.ToValidUTF8(s, ""), "")
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r != '\n' && !unicode.IsPrint(r) {
			if r == '\t' {
				return ' '
			}
			return -1
		}
		return r
	}, s))
}

// saying appends the server's own words to a message for the person.
func saying(message, words string) string {
	if words = plainText(words); words == "" {
		return message
	}
	return message + " It said: “" + words + "”"
}

func (a *attempt) forgetSecrets() {
	a.password = ""
	a.signer = nil
	a.trying = nil
}

// crash ends the connection because of a panic in a goroutine of the ssh package, or next to the one that signs in.
func (a *attempt) crash(p *contain.Panic) {
	a.mu.Lock()
	s, first := a.made, a.broken == nil
	if first {
		a.broken = errInternal()
	}
	a.mu.Unlock()
	switch {
	case s != nil:
		s.crash(p)
	case first:
		a.flow.m.log.Errorf("client %q: opening a session: %s", a.flow.open.ClientID, p)
	}
}

// hand makes s the one that a panic ends from now on.
func (a *attempt) hand(s *session) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.made = s
}

// hasCrashed returns the error for a panic before that.
func (a *attempt) hasCrashed() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.broken
}

func (a *attempt) hostKeyResult() (ssh.PublicKey, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.key, a.hostErr
}

// checkHostKey runs before any sign-in is sent, and after the server has proven to own the key.
func (a *attempt) checkHostKey(_ string, _ net.Addr, key ssh.PublicKey) (err error) {
	if p := contain.Do(func() { err = a.checkKey(key) }); p != nil {
		a.crash(p)
		return errInternal()
	}
	return err
}

func (a *attempt) checkKey(key ssh.PublicKey) error {
	a.mu.Lock()
	accepted := a.key
	a.mu.Unlock()
	if accepted != nil {
		return ssh.FixedHostKey(accepted)("", nil, key)
	}

	err := a.flow.checkHostKey(a.ctx, HostKey{
		Algorithm: key.Type(), Fingerprint: ssh.FingerprintSHA256(key), Key: key.Marshal(),
	})
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		a.hostErr = err
		return err
	}
	a.key = key
	a.flow.k.send(statusFrame{Type: "status", Stage: stageSigningIn})
	return nil
}

// keyTried notes what became of the personal key that was offered last. answered is false if the server said nothing.
func (a *attempt) keyTried(accepted, answered bool) {
	s, o := a.trying, a.offer
	if s == nil {
		return
	}
	a.trying = nil
	if a.err != nil {
		return // it wasn't refused; with errReconnect, it is offered again
	}
	si := o.keys[0]
	o.keys = o.keys[1:]
	switch {
	case accepted:
		a.use(si)
		o.used.Key = si.Key // whatever was accepted before it
	case s.skip != nil:
		a.skipped = true
		a.flow.tell(s.skip.why)
		if s.skip.byPerson {
			o.keys, a.flow.noKeys = nil, true
		}
	case !answered:
		a.flow.tell("Your key wasn't used: the device closed the connection.")
	default:
		o.refused = append(o.refused, si)
	}
}

// disconnectRefusal is the text of the ssh package for a server that ends the connection because there were too many tries, or
// nothing is left to try: the reasons SSH_DISCONNECT_PROTOCOL_ERROR, which OpenSSH gives, and
// SSH_DISCONNECT_NO_MORE_AUTH_METHODS_AVAILABLE. Its type isn't exported.
var disconnectRefusal = regexp.MustCompile(`ssh: disconnect, reason (2|14):`)

// use notes what the server accepted first.
func (a *attempt) use(si SignIn) {
	if !a.offer.accepted {
		a.offer.accepted, a.offer.used = true, si
	}
}

// stepPassed notes whose secret the server has just accepted.
func (a *attempt) stepPassed() {
	a.helped, a.saved = a.helped || !a.saved, false
}

// mayRunCommand reports whether the saved sign-in signed in by its own secret alone, with no key or answer of the person.
// Nobody who can save one may have a command typed into what the person signed in to.
func (a *attempt) mayRunCommand() bool { return !a.helped && !a.prompted && a.offer.used.Key == nil }

// closeOffer notes how the last method ended.
func (a *attempt) closeOffer(err error) {
	signedIn := err == nil
	a.keyTried(signedIn, !signedIn && disconnectRefusal.MatchString(err.Error()))
	if signedIn {
		a.stepPassed()
	}
	switch {
	case !signedIn:
	case a.offer.then != nil:
		a.use(*a.offer.then)
	default:
		a.use(SignIn{Username: a.user}) // the server wanted nothing
	}
}

// nextMethod chooses how to sign in next. Every method gets one try, but publickey one for each key.
func (a *attempt) nextMethod(c *ssh.ClientAuthContext) (ssh.AuthMethod, error) {
	passed := len(c.PartialSuccessMethods)
	// A server that ends the connection says so, and that doesn't come here. Who can't be sure whether its answer arrived
	// doesn't call it a refusal.
	silent := a.trying != nil && a.trying.skip == nil && a.conn.isClosed()
	a.keyTried(passed > a.passed, !silent)
	if passed > a.passed {
		if a.offer.then != nil {
			a.use(*a.offer.then)
		}
		a.stepPassed()
	}
	a.passed, a.saved = passed, false
	if a.err != nil {
		return nil, a.err
	}
	o := a.offer
	done := func(method string) bool { return slices.Contains(c.PartialSuccessMethods, method) }
	can := func(method string) bool {
		return slices.Contains(c.AllowedMethods, method) && !slices.Contains(c.TriedMethods, method)
	}
	halfway := passed > 0
	if o.used.Key != nil {
		a.password = "" // a saved one is for a sign-in of its own, and not a second factor
	}
	keys := slices.Contains(c.AllowedMethods, "publickey") && !done("publickey")
	if !halfway && a.conn.isClosed() && (len(o.keys) > 0 || o.then != nil && !o.tried) {
		a.err = errHungUp
		if a.skipped && !silent {
			a.err = errReconnect // the person took too long
		}
		return nil, a.err
	}
	if silent {
		a.err = errHungUp
		return nil, a.err
	}
	// Without a saved sign-in, the others first learn what becomes of the key.
	if o.then != nil && (!keys || len(o.keys) == 0) {
		a.flow.giveTurn()
	}
	switch {
	case keys && len(o.keys) > 0:
		a.sent = true
		a.trying = &keySigner{a: a, key: o.keys[0].Key}
		return ssh.PublicKeys(a.trying), nil
	case keys && a.signer != nil:
		a.sent, a.saved, o.tried = true, true, true
		signer := a.signer
		a.signer = nil
		return ssh.PublicKeys(signer), nil
	// Before "password", since it can ask for a one-time code too. A refused key isn't followed by
	// questions: the next sign-in is more useful.
	case can("keyboard-interactive") && (halfway || o.then != nil && len(o.then.PrivateKey) == 0):
		o.tried = o.tried || !halfway
		return ssh.KeyboardInteractive(a.answer), nil
	case can("password") && !a.passwordUsed && (a.password != "" || halfway):
		o.tried = o.tried || !halfway
		return ssh.PasswordCallback(a.givePassword), nil
	}
	switch {
	case o.then != nil:
		// The server doesn't want it. After a key, it wasn't for it.
		o.tried = o.tried || o.used.Key == nil
	case a.skipped && len(o.refused) == 0 && !halfway:
		a.err = errSkipped
		return nil, a.err
	case !halfway:
		o.refused, o.keys = append(o.refused, o.keys...), nil // the server takes no keys
	}
	a.refused = true
	return nil, errRefused
}

func (a *attempt) givePassword() (string, error) {
	a.passwordUsed = true
	if a.password != "" {
		a.sent, a.saved = true, true
		return a.password, nil
	}
	answers, err := a.ask("", []promptQuestion{{Text: "Password for " + a.user + ":"}})
	if err != nil {
		return "", err
	}
	return answers[0], nil
}

// The password is given without asking only to a question for a password, in the languages of common
// servers. Any other question, such as for a one-time code, must reach the person, also if it comes
// before the password's: an answer that is wrong can use up the attempt, or lock the account.
var (
	passwordPrompt = regexp.MustCompile(`(?i)password|passwort|kennwort|passphrase|mot de passe|contraseña|senha|palavra-passe|` +
		`wachtwoord|lösenord|adgangskode|passord|salasana|hasło|heslo|jelszó|parola|parolă|şifre|пароль|密码|密碼|口令|パスワード|암호|비밀번호`)
	otherPrompt = regexp.MustCompile(`(?i)\b(code|passcode|one[- ]?time|token|pin|verification|authenticator|2fa|mfa|duo|` +
		`dynamic|new|retype|repeat|again)\b|otp|einmal|动态|動態|验证码|驗證碼|ワンタイム|일회용`)
)

func asksForPassword(question string) bool {
	return passwordPrompt.MatchString(question) && !otherPrompt.MatchString(question)
}

// answer is the keyboard-interactive challenge.
func (a *attempt) answer(name, instruction string, questions []string, echos []bool) ([]string, error) {
	a.rounds++
	if a.rounds > maxPromptRounds || len(questions) > maxPrompts {
		a.err = errRefused
		return nil, a.err
	}
	text := plainText(name + "\n" + instruction)
	if len(questions) == 0 {
		// Text without a question may be about something that the person does elsewhere, such as following a link.
		a.saved = a.saved && text == ""
		a.info = strings.TrimSpace(a.info + "\n" + text)
		return nil, a.note(text)
	}
	if len(questions) == 1 && !echos[0] && a.password != "" && !a.passwordUsed && asksForPassword(questions[0]) {
		a.passwordUsed, a.sent, a.saved = true, true, true
		return []string{a.password}, nil
	}
	prompts := make([]promptQuestion, len(questions))
	for i := range questions {
		prompts[i] = promptQuestion{Text: shorten(questions[i], maxPromptText), Echo: echos[i]}
	}
	text, a.info = strings.TrimSpace(a.info+"\n"+text), ""
	return a.ask(shorten(text, maxPromptText), prompts)
}

func shorten(s string, limit int) string {
	if len(s) > limit {
		s = s[:limit]
	}
	return strings.ToValidUTF8(s, "")
}

// ask lets a person answer the server's questions.
func (a *attempt) ask(instruction string, prompts []promptQuestion) ([]string, error) {
	a.dog.pause()
	defer a.dog.resume(answerTimeout)
	f, err := a.flow.k.ask(promptFrame{Type: "prompt", Instruction: instruction, Prompts: prompts, Retry: a.retry}, "answers", a.conn.gone)
	a.retry = false
	if err == nil && len(f.Answers) != len(prompts) {
		err = errNotUnderstood()
	}
	if err != nil {
		a.err = err
		return nil, err
	}
	a.prompted, a.sent, a.saved = true, true, false
	return f.Answers, nil
}

// failure explains why the connection didn't come about.
func (a *attempt) failure(err error) error {
	key, hostErr := a.hostKeyResult()
	greeting, isSSH := a.conn.greeted()
	var negotiation *ssh.AlgorithmNegotiationError
	var known *Error // of the stream to the device, which may learn late that the target can't be reached
	switch {
	case a.flow.k.ctx.Err() != nil:
		return a.flow.k.ctx.Err()
	case a.hasCrashed() != nil:
		return a.hasCrashed()
	case hostErr != nil:
		return hostErr
	case errors.Is(a.err, errDeviceGaveUp):
		return errRefused
	case a.err != nil:
		return a.err
	case !a.dog.stop():
		return &Error{CodeTargetUnreachable, "The SSH server at " + a.target + " did not answer in time."}
	case errors.As(err, &known):
		return known
	case errors.As(err, &negotiation):
		return &Error{CodeTargetUnreachable, "The SSH server at " + a.target +
			" only offers outdated encryption (" + negotiation.What + "). Update it to connect."}
	case key == nil && !isSSH:
		return &Error{CodeTargetUnreachable, saying("Nothing at "+a.target+
			" answered like an SSH server. Check that an SSH server is running there.", greeting)}
	case a.sent || a.refused:
		return errRefused
	}
	return &Error{CodeTargetUnreachable, saying("The SSH server at "+a.target+" closed the connection.", a.notes())}
}
