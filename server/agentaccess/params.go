package agentaccess

import (
	"encoding/json"
	"fmt"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Shell is how a script reads its parameters.
type Shell int

// Shells that take parameters. ShellNone: the script can't take parameters.
const (
	ShellNone Shell = iota
	ShellPOSIX
	ShellPowerShell
	ShellCmd
)

var posixShells = []string{"sh", "bash", "dash", "zsh", "ksh", "ash", "mksh"}

// ShellOf returns how the implementation of a script for osKernel ("linux", "darwin", "windows"), run with
// interpreter, reads parameters, as the client picks the interpreter (client/system).
func ShellOf(osKernel, interpreter, code string) Shell {
	in := strings.TrimSpace(interpreter)
	lower := strings.ToLower(in)
	switch lower {
	case "default", "shorshebang", "systemdefaultshell":
		in, lower = "", ""
	}
	if strings.EqualFold(osKernel, "windows") {
		switch {
		case strings.Contains(lower, "powershell"):
			return ShellPowerShell
		case lower == "" || lower == "cmd" || lower == "cmd.exe":
			return ShellCmd
		}
		return ShellNone
	}
	if in == "" {
		// the device runs the #! line's interpreter, or /bin/sh
		first, _, _ := strings.Cut(strings.TrimLeft(code, " \t\r\n"), "\n")
		if !strings.HasPrefix(first, "#!") {
			return ShellPOSIX
		}
		fields := strings.Fields(strings.TrimPrefix(first, "#!"))
		if len(fields) == 0 {
			return ShellNone
		}
		prog := path.Base(fields[0])
		if prog == "env" && len(fields) > 1 {
			prog = path.Base(fields[1])
		}
		if slices.Contains(posixShells, prog) {
			return ShellPOSIX
		}
		return ShellNone
	}
	if strings.HasPrefix(in, "/") && slices.Contains(posixShells, path.Base(in)) {
		return ShellPOSIX
	}
	return ShellNone
}

var psParamBlock = regexp.MustCompile(`(?is)^\s*(?:(?:#[^\n]*\n)|(?:<#.*?#>)|\s)*(?:\[[^\]]*\]\s*)*param\s*\(`)

// CheckScript tells whether a script's implementation can take params with shell.
func CheckScript(shell Shell, code string, params []Param) error {
	if len(params) == 0 {
		return nil
	}
	switch shell {
	case ShellNone:
		return invalid("this script's interpreter can't take parameters; use sh, bash, PowerShell or cmd, or publish it without parameters")
	case ShellPowerShell:
		if psParamBlock.MatchString(code) {
			return invalid("a PowerShell script that starts with param(...) can't take Procy's parameters; read $PROCY_PARAM_<NAME> instead")
		}
		for _, p := range params {
			for _, v := range p.Values {
				if strings.ContainsFunc(v, func(r rune) bool { return r > 0x7e }) {
					return invalid("the value %q of parameter %q can only contain ASCII characters for PowerShell", v, p.Name)
				}
			}
		}
	case ShellCmd:
		for _, p := range params {
			for _, v := range p.Values {
				if !cmdSafe(v) {
					return invalid("the value %q of parameter %q can't be passed to cmd safely; use letters, digits, space and _ . , : @ + = / \\ -", v, p.Name)
				}
			}
		}
	}
	return nil
}

// Args are an agent's checked arguments: name to a string, int64 or bool.
type Args map[string]any

// CheckArgs checks the arguments an agent sent (JSON values) against the parameters, for shell, and returns them
// typed. Unknown arguments are refused.
func CheckArgs(params []Param, shell Shell, in map[string]json.RawMessage) (Args, error) {
	out := Args{}
	for name := range in {
		if !slices.ContainsFunc(params, func(p Param) bool { return p.Name == name }) {
			return nil, invalid("unknown parameter %q", agentText(name))
		}
	}
	for i := range params {
		p := &params[i]
		raw, ok := in[p.Name]
		if !ok || string(raw) == "null" {
			if p.Required {
				return nil, invalid("parameter %q is required", p.Name)
			}
			continue
		}
		v, err := p.check(raw, shell)
		if err != nil {
			return nil, err
		}
		out[p.Name] = v
	}
	return out, nil
}

func (p *Param) regexp() *regexp.Regexp {
	if p.re == nil && p.Pattern != "" {
		p.re, _ = regexp.Compile(`^(?:` + p.Pattern + `)$`)
	}
	return p.re
}

func (p *Param) check(raw json.RawMessage, shell Shell) (any, error) {
	switch p.Type {
	case ParamString, ParamEnum:
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, invalid("parameter %q is a string", p.Name)
		}
		if p.Type == ParamEnum {
			if !slices.Contains(p.Values, s) {
				return nil, invalid("parameter %q is one of: %s", p.Name, strings.Join(p.Values, ", "))
			}
			return s, nil
		}
		switch {
		case len([]rune(s)) > p.MaxLength:
			return nil, invalid("parameter %q is at most %d characters", p.Name, p.MaxLength)
		case hasControl(s) || strings.ContainsRune(s, 0):
			return nil, invalid("parameter %q may not contain line breaks or control characters", p.Name)
		case shell == ShellPowerShell && strings.ContainsFunc(s, func(r rune) bool { return r > 0x7e }):
			// Windows PowerShell reads a script without a byte order mark in the ANSI code page, where bytes of
			// UTF-8 characters can be typographic quotes (0x91-0x92 in windows-1252), which end a string
			return nil, invalid("parameter %q may only contain ASCII characters on this device", p.Name)
		case shell == ShellCmd && !cmdSafe(s):
			return nil, invalid("parameter %q may only contain letters, digits, space and _ . , : @ + = / \\ - on this device", p.Name)
		}
		if re := p.regexp(); re != nil && !re.MatchString(s) {
			return nil, invalid("parameter %q doesn't match its pattern %s", p.Name, p.Pattern)
		}
		return s, nil
	case ParamInteger:
		var f json.Number
		if t := strings.TrimSpace(string(raw)); t == "" || t[0] == '"' {
			return nil, invalid("parameter %q is an integer", p.Name)
		}
		if err := json.Unmarshal(raw, &f); err != nil {
			return nil, invalid("parameter %q is an integer", p.Name)
		}
		n, err := strconv.ParseInt(f.String(), 10, 64)
		if err != nil {
			// 42.0 is an integer in JSON Schema
			fl, ferr := f.Float64()
			if ferr != nil || fl != math.Trunc(fl) || math.Abs(fl) > 1<<53 {
				return nil, invalid("parameter %q is an integer", p.Name)
			}
			n = int64(fl)
		}
		if (p.Min != nil && n < *p.Min) || (p.Max != nil && n > *p.Max) {
			return nil, invalid("parameter %q is out of range", p.Name)
		}
		return n, nil
	case ParamBoolean:
		var b bool
		if err := json.Unmarshal(raw, &b); err != nil {
			return nil, invalid("parameter %q is true or false", p.Name)
		}
		return b, nil
	}
	return nil, invalid("parameter %q has an unknown type", p.Name)
}

// cmdSafe: characters that cmd neither expands nor re-parses where a script expands %VAR%.
func cmdSafe(s string) bool {
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune(" _.,:@+=/\\-", r):
		default:
			return false
		}
	}
	return true
}

// Preamble writes the lines that set every declared parameter (unset optional ones to empty or false) for shell.
// args must come from CheckArgs with the same shell.
func Preamble(params []Param, shell Shell, args Args) string {
	if len(params) == 0 {
		return ""
	}
	var b strings.Builder
	switch shell {
	case ShellPOSIX:
		b.WriteString("# parameters set by Procy\n")
	case ShellPowerShell:
		b.WriteString("# parameters set by Procy\r\n")
	case ShellCmd:
		b.WriteString("@rem parameters set by Procy\r\n")
	}
	for _, p := range params {
		v, set := args[p.Name]
		switch shell {
		case ShellPOSIX:
			fmt.Fprintf(&b, "%s=%s\n", p.Variable(), shQuote(textOf(v, set)))
		case ShellPowerShell:
			fmt.Fprintf(&b, "$%s = %s\r\n", p.Variable(), psLiteral(p, v, set))
		case ShellCmd:
			fmt.Fprintf(&b, "@set \"%s=%s\"\r\n", p.Variable(), textOf(v, set))
		}
	}
	return b.String()
}

func textOf(v any, set bool) string {
	if !set {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case int64:
		return strconv.FormatInt(x, 10)
	case bool:
		return strconv.FormatBool(x)
	}
	return ""
}

// shQuote quotes s for POSIX shells: within single quotes nothing is special; a quote ends, is escaped, starts again.
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func psLiteral(p Param, v any, set bool) string {
	switch p.Type {
	case ParamInteger:
		if !set {
			return "$null"
		}
		return strconv.FormatInt(v.(int64), 10)
	case ParamBoolean:
		if set && v.(bool) {
			return "$true"
		}
		return "$false"
	}
	// single-quoted: nothing expands; a quote is written twice
	return "'" + strings.ReplaceAll(textOf(v, set), "'", "''") + "'"
}

// WithPreamble puts preamble in front of code, after its #! line if it has one.
func WithPreamble(code, preamble string) string {
	if preamble == "" {
		return code
	}
	if trimmed := strings.TrimLeft(code, " \t\r\n"); strings.HasPrefix(trimmed, "#!") {
		// as ShellOf reads it: the #! line first, where the device honors it
		code = trimmed
		first, rest, found := strings.Cut(code, "\n")
		if !found {
			return first + "\n" + preamble
		}
		return first + "\n" + preamble + rest
	}
	return preamble + code
}

// RecordedParams is how a call's arguments are recorded (audit log, call list): sensitive ones redacted, long
// strings cut.
func RecordedParams(params []Param, args Args) map[string]any {
	out := map[string]any{}
	for _, p := range params {
		v, ok := args[p.Name]
		if !ok {
			continue
		}
		if p.Sensitive {
			out[p.Name] = "[redacted]"
			continue
		}
		if s, ok := v.(string); ok {
			out[p.Name] = cut(s, 200)
			continue
		}
		out[p.Name] = v
	}
	return out
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + fmt.Sprintf("… (%d characters)", len(r))
}
