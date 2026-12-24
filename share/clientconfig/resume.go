package clientconfig

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Limits of [connections] resume_hold and resume_memory (share/session/PROTOCOL.md, section 10).
const (
	DefaultResumeHold         = 90 * time.Second
	MinResumeHold             = 10 * time.Second
	MaxResumeHold             = 10 * time.Minute
	DefaultResumeMemory int64 = 64 << 20
	MinResumeMemory     int64 = 1 << 20
	MaxResumeMemory     int64 = 4 << 30
)

// ResumeSettings are what [connections] says about resumable connections of people.
type ResumeSettings struct {
	On     bool          // resume
	Hold   time.Duration // resume_hold: how long a stream is held after its path broke
	Memory int64         // resume_memory: bytes for all of them
}

// ResumeSettings reads resume, resume_hold and resume_memory. A value that can't be used is never an error, because
// the client may be the only way to reach the device: it is named in problems, and its default is used.
func (c ConnectionsConfig) ResumeSettings() (s ResumeSettings, problems []string) {
	s = ResumeSettings{On: true, Hold: DefaultResumeHold, Memory: DefaultResumeMemory}
	bad := func(setting string, v any, why string, def any) {
		problems = append(problems, fmt.Sprintf("connections.%s: %v %s; the default %v is used", setting, v, why, def))
	}
	if c.Resume != nil {
		if on, ok := readBool(c.Resume); ok {
			s.On = on
		} else {
			bad("resume", quote(c.Resume), "isn't true or false", true)
		}
	}
	if c.ResumeHold != nil {
		str, isString := c.ResumeHold.(string)
		d, err := time.ParseDuration(strings.TrimSpace(str))
		switch {
		case !isString || err != nil:
			bad("resume_hold", quote(c.ResumeHold), "isn't a time with a unit, such as '90s' or '2m'", "'90s'")
		case d < MinResumeHold || d > MaxResumeHold:
			bad("resume_hold", quote(c.ResumeHold), "is outside 10s to 10m", "'90s'")
		default:
			s.Hold = d
		}
	}
	if c.ResumeMemory != nil {
		n, err := readSize(c.ResumeMemory)
		switch {
		case err != nil:
			bad("resume_memory", quote(c.ResumeMemory), err.Error(), "'64MiB'")
		case n < MinResumeMemory || n > MaxResumeMemory:
			bad("resume_memory", quote(c.ResumeMemory), "is outside 1MiB to 4GiB", "'64MiB'")
		default:
			s.Memory = n
		}
	}
	return s, problems
}

func quote(v any) string {
	if s, ok := v.(string); ok {
		return strconv.Quote(s)
	}
	return fmt.Sprint(v)
}

func readBool(v any) (bool, bool) {
	switch b := v.(type) {
	case bool:
		return b, true
	case string:
		on, err := strconv.ParseBool(strings.TrimSpace(b))
		return on, err == nil
	}
	return false, false
}

var sizePattern = regexp.MustCompile(`^(\d+)\s*([A-Za-z]*)$`)

var sizeUnits = map[string]int64{
	"": 1, "b": 1,
	"kib": 1 << 10, "mib": 1 << 20, "gib": 1 << 30,
	"kb": 1e3, "mb": 1e6, "gb": 1e9,
}

// readSize reads a number of bytes: a whole number of bytes, or a string such as '64MiB' (KiB, MiB, GiB; KB, MB, GB
// are powers of 1000).
func readSize(v any) (int64, error) {
	switch n := v.(type) {
	case int64:
		return n, nil
	case int:
		return int64(n), nil
	case string:
		m := sizePattern.FindStringSubmatch(strings.TrimSpace(n))
		if m == nil {
			return 0, fmt.Errorf("isn't a size, such as '64MiB'")
		}
		unit, ok := sizeUnits[strings.ToLower(m[2])]
		if !ok {
			return 0, fmt.Errorf("has an unknown unit (KiB, MiB or GiB)")
		}
		num, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || num > math.MaxInt64/unit {
			return 0, fmt.Errorf("is too large")
		}
		return num * unit, nil
	}
	return 0, fmt.Errorf("isn't a size, such as '64MiB'")
}
