package message

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/share/i18n"
)

func TestTwoFAMail(t *testing.T) {
	data := Data{Title: TwoFATitle, SendTo: "sam@x.io", Token: "123456", UserAgent: "Firefox", RemoteAddress: "192.0.2.1",
		TTL: 600 * time.Second}
	subject, body := twoFAMail(data)
	assert.Equal(t, "🔐 RRort Two-Factor Token", subject)
	assert.Equal(t, `You have requested a token for the login to your RPort server.
The token is: 123456

The token has been requested from 192.0.2.1
with user agent Firefox.
Token is valid for 600 seconds.`, body)

	data.Lang = i18n.German
	subject, body = twoFAMail(data)
	assert.NotEqual(t, TwoFATitle, subject)
	assert.Contains(t, body, "123456")
	assert.Contains(t, body, "192.0.2.1")
	assert.Contains(t, body, "Firefox")
	assert.Contains(t, body, "600")
	assert.NotContains(t, body, "You have requested")

	// another title (none of the server's) stays as it is
	data.Title = "Custom"
	subject, _ = twoFAMail(data)
	assert.Equal(t, "Custom", subject)
}
