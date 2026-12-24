package accessrequests_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/clients"
)

func TestAllowsIsTheOneRule(t *testing.T) {
	ways := []clients.UseKind{clients.UseDevice, clients.UseService, clients.UseSchedule, clients.UsePublicPort,
		clients.UseRecordedTerminal, clients.UseRecordedDesktop}
	want := map[string]map[clients.UseKind]bool{
		ar.KindDevice: {clients.UseDevice: true, clients.UseService: true, clients.UseRecordedTerminal: true,
			clients.UseRecordedDesktop: true},
		ar.KindRecordedTerminal: {clients.UseRecordedTerminal: true},
		ar.KindRecordedDesktop:  {clients.UseRecordedDesktop: true},
		ar.KindRecordedSession:  {clients.UseRecordedTerminal: true, clients.UseRecordedDesktop: true},
	}
	for _, kind := range []string{ar.KindDevice, ar.KindRecordedTerminal, ar.KindRecordedDesktop, ar.KindRecordedSession,
		"", "camera_only", "DEVICE", "recorded_none"} {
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
	assert.Equal(t, ar.KindRecordedDesktop, ar.EffectiveKind(ar.KindRecordedDesktop, strict[:1]))
	assert.Equal(t, ar.KindRecordedSession, ar.EffectiveKind(ar.KindRecordedSession, nil))
}

// A group's recorded kind (RecordedKind) only counts with RecordedTerminalOnly, the flag that release 2 reads: without
// it a group requires nothing, whatever the kind says.
func TestPolicyRecorded(t *testing.T) {
	for _, c := range []struct {
		p    ar.Policy
		want string
	}{
		{ar.Policy{}, ""},
		{ar.Policy{RecordedKind: ar.KindRecordedDesktop}, ""},
		{ar.Policy{RecordedTerminalOnly: true}, ar.KindRecordedTerminal},
		{ar.Policy{RecordedTerminalOnly: true, RecordedKind: ar.KindRecordedTerminal}, ar.KindRecordedTerminal},
		{ar.Policy{RecordedTerminalOnly: true, RecordedKind: ar.KindRecordedDesktop}, ar.KindRecordedDesktop},
		{ar.Policy{RecordedTerminalOnly: true, RecordedKind: ar.KindRecordedSession}, ar.KindRecordedSession},
		{ar.Policy{RecordedTerminalOnly: true, RecordedKind: "recorded_hologram"}, "recorded_hologram"},
	} {
		assert.Equal(t, c.want, c.p.Recorded(), "%+v", c.p)
	}
}

// Each group that requires recorded sessions narrows what an approval allows on its devices; several groups together
// allow only what every one of them allows, and an approval never allows more than its own kind.
func TestEffectiveKindOfRecordedGroups(t *testing.T) {
	term := ar.Policy{GroupID: "t", RecordedTerminalOnly: true}
	desk := ar.Policy{GroupID: "d", RecordedTerminalOnly: true, RecordedKind: ar.KindRecordedDesktop}
	both := ar.Policy{GroupID: "s", RecordedTerminalOnly: true, RecordedKind: ar.KindRecordedSession}
	free := ar.Policy{GroupID: "f"}
	future := ar.Policy{GroupID: "x", RecordedTerminalOnly: true, RecordedKind: "recorded_hologram"}
	for _, c := range []struct {
		kind     string
		policies []ar.Policy
		want     string
	}{
		{ar.KindDevice, []ar.Policy{desk}, ar.KindRecordedDesktop},
		{ar.KindDevice, []ar.Policy{both, free}, ar.KindRecordedSession},
		{ar.KindDevice, []ar.Policy{both, term}, ar.KindRecordedTerminal},
		{ar.KindDevice, []ar.Policy{both, desk}, ar.KindRecordedDesktop},
		{ar.KindDevice, []ar.Policy{term, desk}, ""},
		{ar.KindDevice, []ar.Policy{future}, ""},
		{ar.KindRecordedSession, []ar.Policy{term}, ar.KindRecordedTerminal},
		{ar.KindRecordedSession, []ar.Policy{desk}, ar.KindRecordedDesktop},
		{ar.KindRecordedSession, []ar.Policy{both}, ar.KindRecordedSession},
		{ar.KindRecordedSession, []ar.Policy{term, desk}, ""},
		{ar.KindRecordedTerminal, []ar.Policy{desk}, ""},
		{ar.KindRecordedTerminal, []ar.Policy{both}, ar.KindRecordedTerminal},
		{ar.KindRecordedDesktop, []ar.Policy{term}, ""},
		{ar.KindRecordedDesktop, []ar.Policy{both, free}, ar.KindRecordedDesktop},
		{ar.KindRecordedDesktop, []ar.Policy{future}, ""},
		{"recorded_hologram", []ar.Policy{future}, "recorded_hologram"}, // unknown: allows nothing anyway
	} {
		got := ar.EffectiveKind(c.kind, c.policies)
		assert.Equal(t, c.want, got, "%s under %+v", c.kind, c.policies)
		for _, way := range []clients.UseKind{clients.UseDevice, clients.UseService, clients.UseRecordedTerminal,
			clients.UseRecordedDesktop, clients.UseSchedule, clients.UsePublicPort} {
			if ar.Allows(got, way) {
				assert.True(t, ar.Allows(c.kind, way), "never more than the approval's own kind: %s, way %d", c.kind, way)
			}
		}
	}
}

func TestRequiredKind(t *testing.T) {
	term := ar.Policy{GroupID: "t", RecordedTerminalOnly: true}
	desk := ar.Policy{GroupID: "d", RecordedTerminalOnly: true, RecordedKind: ar.KindRecordedDesktop}
	kind, restricted := ar.RequiredKind(nil)
	assert.Equal(t, "", kind)
	assert.False(t, restricted)
	kind, restricted = ar.RequiredKind([]ar.Policy{{GroupID: "f"}, desk})
	assert.Equal(t, ar.KindRecordedDesktop, kind)
	assert.True(t, restricted)
	kind, restricted = ar.RequiredKind([]ar.Policy{term, desk})
	assert.Equal(t, "", kind, "nothing is allowed by both")
	assert.True(t, restricted)
}
