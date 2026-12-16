package rmailer_test

import (
	"bufio"
	"context"
	"encoding/base64"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/notifications/channels/rmailer"
)

// The mailer logs in with [smtp] auth_username and auth_password, and doesn't without them.
func TestMailerLogsIn(t *testing.T) {
	for name, tc := range map[string]struct{ user, pass, wantLogin string }{
		"username and password": {"ann", "secret", "AUTH PLAIN " + base64.StdEncoding.EncodeToString([]byte("\x00ann\x00secret"))},
		"no login":              {"", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			defer l.Close()
			got := make(chan string, 1) // the login, when the mail begins
			go func() {
				c, err := l.Accept()
				if err != nil {
					return
				}
				defer c.Close()
				_, _ = c.Write([]byte("220 fake\r\n"))
				login := ""
				r := bufio.NewReader(c)
				for data := false; ; {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					line = strings.TrimSpace(line)
					answer := "250 ok"
					switch {
					case data && line != ".":
						continue
					case data:
						data = false
					case strings.HasPrefix(line, "EHLO"):
						answer = "250-fake\r\n250 AUTH PLAIN LOGIN"
					case strings.HasPrefix(line, "AUTH"):
						login, answer = line, "235 welcome"
					case strings.HasPrefix(line, "MAIL"):
						got <- login
					case line == "QUIT":
						answer = "221 bye"
					case line == "DATA":
						data, answer = true, "354 go on"
					}
					if _, err := c.Write([]byte(answer + "\r\n")); err != nil {
						return
					}
				}
			}()

			config, err := rmailer.ConfigFromSMTPConfig(chconfig.SMTPConfig{
				Server: l.Addr().String(), SenderEmail: "procy@example.com", AuthUsername: tc.user, AuthPassword: tc.pass,
			})
			require.NoError(t, err)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			require.NoError(t, rmailer.NewRMailer(config, testLog).Send(ctx, []string{"bob@example.com"}, "hi", rmailer.ContentTypeTextPlain, "hello"))
			assert.Equal(t, tc.wantLogin, <-got)
		})
	}
}
