package accessrequests_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/clients"
)

func TestAllowsIsTheOneRule(t *testing.T) {
	ways := []clients.UseKind{clients.UseDevice, clients.UseService, clients.UseSchedule, clients.UsePublicPort,
		clients.UseRecordedTerminal}
	want := map[string]map[clients.UseKind]bool{
		ar.KindDevice:           {clients.UseDevice: true, clients.UseService: true, clients.UseRecordedTerminal: true},
		ar.KindRecordedTerminal: {clients.UseRecordedTerminal: true},
	}
	for _, kind := range []string{ar.KindDevice, ar.KindRecordedTerminal, "", "camera_only", "DEVICE"} {
		for _, way := range ways {
			assert.Equal(t, want[kind][way], ar.Allows(kind, way), "kind %q, way %d", kind, way)
		}
		assert.False(t, ar.Allows(kind, clients.UseKind(99)), "a way in this release doesn't know: kind %q", kind)
	}
}

func TestEffectiveKind(t *testing.T) {
	strict := []ar.Policy{{GroupID: "a"}, {GroupID: "b", RecordedTerminalOnly: true}}
	assert.Equal(t, ar.KindRecordedTerminal, ar.EffectiveKind(ar.KindDevice, strict), "one group that requires it is enough")
	assert.Equal(t, ar.KindDevice, ar.EffectiveKind(ar.KindDevice, strict[:1]))
	assert.Equal(t, ar.KindRecordedTerminal, ar.EffectiveKind(ar.KindRecordedTerminal, nil))
	assert.Equal(t, "camera_only", ar.EffectiveKind("camera_only", strict), "an unknown kind stays unknown: it allows nothing")
}
