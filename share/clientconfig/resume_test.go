package clientconfig

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestResumeSettingsDefaults(t *testing.T) {
	s, problems := ConnectionsConfig{}.ResumeSettings()
	if len(problems) > 0 {
		t.Fatalf("problems without settings: %v", problems)
	}
	want := ResumeSettings{On: true, Hold: 90 * time.Second, Memory: 64 << 20}
	if s != want {
		t.Fatalf("got %+v, want %+v", s, want)
	}
}

func TestResumeSettingsRead(t *testing.T) {
	for name, tc := range map[string]struct {
		c    ConnectionsConfig
		want ResumeSettings
	}{
		"off":           {ConnectionsConfig{Resume: false}, ResumeSettings{false, DefaultResumeHold, DefaultResumeMemory}},
		"on":            {ConnectionsConfig{Resume: true}, ResumeSettings{true, DefaultResumeHold, DefaultResumeMemory}},
		"off as string": {ConnectionsConfig{Resume: "false"}, ResumeSettings{false, DefaultResumeHold, DefaultResumeMemory}},
		"hold":          {ConnectionsConfig{ResumeHold: "2m"}, ResumeSettings{true, 2 * time.Minute, DefaultResumeMemory}},
		"hold least":    {ConnectionsConfig{ResumeHold: "10s"}, ResumeSettings{true, 10 * time.Second, DefaultResumeMemory}},
		"hold most":     {ConnectionsConfig{ResumeHold: "10m"}, ResumeSettings{true, 10 * time.Minute, DefaultResumeMemory}},
		"memory MiB":    {ConnectionsConfig{ResumeMemory: "8MiB"}, ResumeSettings{true, DefaultResumeHold, 8 << 20}},
		"memory spaced": {ConnectionsConfig{ResumeMemory: " 2 MiB "}, ResumeSettings{true, DefaultResumeHold, 2 << 20}},
		"memory GiB":    {ConnectionsConfig{ResumeMemory: "1GiB"}, ResumeSettings{true, DefaultResumeHold, 1 << 30}},
		"memory MB":     {ConnectionsConfig{ResumeMemory: "16MB"}, ResumeSettings{true, DefaultResumeHold, 16_000_000}},
		"memory lower":  {ConnectionsConfig{ResumeMemory: "32mib"}, ResumeSettings{true, DefaultResumeHold, 32 << 20}},
		"memory bytes":  {ConnectionsConfig{ResumeMemory: int64(2 << 20)}, ResumeSettings{true, DefaultResumeHold, 2 << 20}},
		"memory B":      {ConnectionsConfig{ResumeMemory: "2097152B"}, ResumeSettings{true, DefaultResumeHold, 2 << 20}},
		"memory int":    {ConnectionsConfig{ResumeMemory: 4 << 20}, ResumeSettings{true, DefaultResumeHold, 4 << 20}},
	} {
		t.Run(name, func(t *testing.T) {
			got, problems := tc.c.ResumeSettings()
			if len(problems) > 0 {
				t.Fatalf("problems: %v", problems)
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// A mistake in these settings never stops the client, which may be the only way to reach the device: each is told
// and its default used.
func TestResumeSettingsMistakes(t *testing.T) {
	for name, tc := range map[string]struct {
		c       ConnectionsConfig
		setting string
	}{
		"resume not a bool":   {ConnectionsConfig{Resume: "maybe"}, "connections.resume"},
		"resume a number":     {ConnectionsConfig{Resume: int64(1)}, "connections.resume"},
		"hold no unit":        {ConnectionsConfig{ResumeHold: int64(90)}, "connections.resume_hold"},
		"hold not a duration": {ConnectionsConfig{ResumeHold: "soon"}, "connections.resume_hold"},
		"hold too short":      {ConnectionsConfig{ResumeHold: "5s"}, "connections.resume_hold"},
		"hold too long":       {ConnectionsConfig{ResumeHold: "11m"}, "connections.resume_hold"},
		"hold negative":       {ConnectionsConfig{ResumeHold: "-90s"}, "connections.resume_hold"},
		"memory unit":         {ConnectionsConfig{ResumeMemory: "64 apples"}, "connections.resume_memory"},
		"memory too small":    {ConnectionsConfig{ResumeMemory: "100KiB"}, "connections.resume_memory"},
		"memory too large":    {ConnectionsConfig{ResumeMemory: "5GiB"}, "connections.resume_memory"},
		"memory negative":     {ConnectionsConfig{ResumeMemory: int64(-1)}, "connections.resume_memory"},
		"memory overflow":     {ConnectionsConfig{ResumeMemory: "99999999999999999999GiB"}, "connections.resume_memory"},
		"memory a bool":       {ConnectionsConfig{ResumeMemory: true}, "connections.resume_memory"},
		"memory decimal":      {ConnectionsConfig{ResumeMemory: "1.5MiB"}, "connections.resume_memory"},
	} {
		t.Run(name, func(t *testing.T) {
			got, problems := tc.c.ResumeSettings()
			if len(problems) != 1 || !strings.HasPrefix(problems[0], tc.setting+":") {
				t.Fatalf("want one problem with %s, got %q", tc.setting, problems)
			}
			if !strings.Contains(problems[0], "default") {
				t.Fatalf("the problem doesn't say that the default is used: %q", problems[0])
			}
			want := ResumeSettings{On: true, Hold: DefaultResumeHold, Memory: DefaultResumeMemory}
			if got != want {
				t.Fatalf("got %+v, want the defaults", got)
			}
		})
	}
}

// [connections] is never sent as configuration, so the connection request stays as before whatever is set.
func TestResumeSettingsNotSent(t *testing.T) {
	c := Config{Connections: ConnectionsConfig{Resume: false, ResumeHold: "2m", ResumeMemory: "8MiB"}}
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "resume") {
		t.Fatalf("resume settings in the configuration sent: %s", b)
	}
}
