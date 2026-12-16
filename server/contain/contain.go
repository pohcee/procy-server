// Package contain keeps a panic in one session from ending the server. A panic ends the whole process unless the
// goroutine that it happens in recovers from it, and net/http only does that for the goroutines of requests.
package contain

import (
	"fmt"
	"runtime"
	"strings"
)

// Panic is what Do has caught. Its text is for the log: where it happened, and no value of the program, which may be a
// secret or something that a person has typed. Not even the arguments of the functions are in it.
type Panic struct {
	what   string
	frames []runtime.Frame // innermost first, down to what Do was given
}

// Do runs do. It returns nil, or the panic that ended it. Whoever starts a goroutine for a session gives what that does
// to Do, writes the Panic to the log, and ends the session.
func Do(do func()) (p *Panic) {
	defer func() {
		if v := recover(); v != nil {
			p = caught(v)
		}
	}()
	do()
	return nil
}

func caught(v any) *Panic {
	p := &Panic{what: fmt.Sprintf("%T", v)}
	if e, ok := v.(runtime.Error); ok {
		p.what = e.Error() // of types and numbers only
	}
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs)]) // without Callers, caught and Do's function
	for {
		f, more := frames.Next()
		if strings.HasSuffix(f.Function, "/server/contain.Do") {
			break
		}
		if len(p.frames) > 0 || !strings.HasPrefix(f.Function, "runtime.") {
			p.frames = append(p.frames, f)
		}
		if !more {
			break
		}
	}
	return p
}

func (p *Panic) String() string {
	var b strings.Builder
	b.WriteString("panic: " + p.what)
	for _, f := range p.frames {
		fmt.Fprintf(&b, "\n\t%s\n\t\t%s:%d", f.Function, f.File, f.Line)
	}
	return b.String()
}

// In says whether the code of a package outside of the standard library has caused the panic.
func (p *Panic) In(pkg string) bool {
	for _, f := range p.frames {
		if host, _, ok := strings.Cut(f.Function, "/"); ok && strings.Contains(host, ".") {
			return strings.HasPrefix(f.Function, pkg+".")
		}
	}
	return false
}
