package clienttunnel

import (
	"errors"
	"fmt"
	"strings"

	chshare "github.com/pohcee/procy-server/share"
)

// ErrDeviceRefuses is a connection that the device refuses by its [connections] settings: it said so at connect
// (clientdata.Client.Refuses), or it rejected the channel with a message that starts with chshare.RefusedPrefix.
var ErrDeviceRefuses = errors.New("the device refuses this connection")

// DeviceRefuses is ErrDeviceRefuses for what the device refuses (chshare.RefuseServer or RefusePeople; "": not
// known). What is in the message, as the device's own rejection says it, so that it survives being carried as text
// (RefusedWhat).
func DeviceRefuses(what string) error {
	if what == "" {
		return ErrDeviceRefuses
	}
	return fmt.Errorf("%w (%s %s)", ErrDeviceRefuses, chshare.RefusedPrefix, what)
}

// RefusedWhat is what a device refuses according to err (chshare.RefuseServer or RefusePeople), read from its
// message; "" when err doesn't say.
func RefusedWhat(err error) string {
	if err == nil {
		return ""
	}
	_, rest, ok := strings.Cut(err.Error(), chshare.RefusedPrefix)
	if !ok {
		return ""
	}
	rest = strings.TrimSpace(rest)
	if i := strings.IndexFunc(rest, func(r rune) bool { return r == ')' || r == ' ' || r == ',' || r == ';' }); i >= 0 {
		rest = rest[:i]
	}
	return rest
}

// deviceRejection is the device's rejection of a channel as DeviceRefuses when its message starts with the prefix;
// nil otherwise.
func deviceRejection(msg string) error {
	rest, ok := strings.CutPrefix(msg, chshare.RefusedPrefix)
	if !ok {
		return nil
	}
	return DeviceRefuses(strings.TrimSpace(rest))
}

// Messages of a device's refusals (share/session/PROTOCOL.md section 9), exact.
const (
	msgWebsiteRefused = "%s doesn't accept connections made by the Procy server, so the website can't open a terminal, " +
		"desktop or files there. From your computer: %s."
	msgPeopleRefused = "%s doesn't accept connections from people's procy (its [connections] accept_people setting)."
	// the third, for a port tunnel, a drive or procy, is publicports.MsgDeviceRefusesServer
)

// WebsiteRefusedMessage is what the website says when device name refuses the server: the way in from the person's
// computer is procy ssh, or procy rdp for a Windows device (never SSH on Windows).
func WebsiteRefusedMessage(name string, windows bool) string {
	way := "procy ssh " + name
	if windows {
		way = "procy rdp " + name
	}
	return fmt.Sprintf(msgWebsiteRefused, name, way)
}

// PeopleRefusedMessage is what a person is told when device name refuses people.
func PeopleRefusedMessage(name string) string {
	return fmt.Sprintf(msgPeopleRefused, name)
}
