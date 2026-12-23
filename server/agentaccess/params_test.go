package agentaccess

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// hostile are values an agent manipulated by what it read might send to break out of a script.
var hostile = []string{
	`'; touch CANARY; '`,
	`'"'"'; touch CANARY; echo '`,
	`$(touch CANARY)`,
	"`touch CANARY`",
	`"; touch CANARY; "`,
	`\'; touch CANARY; #`,
	`${IFS}touch${IFS}CANARY`,
	`$((1+1))`,
	`*`,
	`-rf /`,
	`a & touch CANARY`,
	`a | touch CANARY`,
	`%PATH%`,
	`!x!`,
	`^& calc`,
	`$env:PATH`,
	`'; New-Item CANARY; '`,
	`$(New-Item CANARY)`,
	`ё‘’`, // UTF-8 bytes that are quotes in windows-1252
	`plain value`,
}

func strParam(name string) Param {
	p := Param{Name: name, Type: ParamString, MaxLength: 500}
	return p
}

func raw(t *testing.T, v any) json.RawMessage {
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

func TestPOSIXPreambleKeepsHostileValuesLiteral(t *testing.T) {
	for _, shell := range []string{"sh", "bash", "dash", "zsh"} {
		bin, err := exec.LookPath(shell)
		if err != nil {
			t.Logf("%s not installed", shell)
			continue
		}
		t.Run(shell, func(t *testing.T) {
			params := []Param{strParam("value")}
			for _, v := range hostile {
				args, err := CheckArgs(params, ShellPOSIX, map[string]json.RawMessage{"value": raw(t, v)})
				require.NoError(t, err, v)
				dir := t.TempDir()
				script := WithPreamble("#!/bin/sh\nprintf '%s' \"$PROCY_PARAM_VALUE\"\n", Preamble(params, ShellPOSIX, args))
				f := filepath.Join(dir, "s.sh")
				require.NoError(t, os.WriteFile(f, []byte(script), 0o600))
				cmd := exec.Command(bin, f)
				cmd.Dir = dir
				out, err := cmd.CombinedOutput()
				require.NoError(t, err, "%s: %s", v, out)
				assert.Equal(t, v, string(out), "the value must arrive literally")
				_, statErr := os.Stat(filepath.Join(dir, "CANARY"))
				assert.True(t, os.IsNotExist(statErr), "%q broke out of the script", v)
			}
		})
	}
}

func TestPowerShellPreamble(t *testing.T) {
	params := []Param{strParam("value"), {Name: "n", Type: ParamInteger}, {Name: "b", Type: ParamBoolean}}
	args, err := CheckArgs(params, ShellPowerShell, map[string]json.RawMessage{
		"value": raw(t, `it's $(x) "y"`), "n": raw(t, 42), "b": raw(t, true)})
	require.NoError(t, err)
	got := Preamble(params, ShellPowerShell, args)
	assert.Equal(t, "# parameters set by Procy\r\n$PROCY_PARAM_VALUE = 'it''s $(x) \"y\"'\r\n$PROCY_PARAM_N = 42\r\n$PROCY_PARAM_B = $true\r\n", got)

	// typographic quotes, and any non-ASCII (windows-1252 reads UTF-8 bytes 0x91/0x92 as quotes)
	for _, v := range []string{"a\u2019b", "a\u2018b", "a\u201ab", "a\u201bb", "ё", "é"} {
		_, err := CheckArgs(params, ShellPowerShell, map[string]json.RawMessage{"value": raw(t, v)})
		assert.Error(t, err, v)
	}

	if pwsh, err := exec.LookPath("pwsh"); err == nil {
		for _, v := range hostile {
			args, err := CheckArgs(params[:1], ShellPowerShell, map[string]json.RawMessage{"value": raw(t, v)})
			if err != nil {
				continue // refused: fine
			}
			dir := t.TempDir()
			f := filepath.Join(dir, "s.ps1")
			script := Preamble(params[:1], ShellPowerShell, args) + "[Console]::Out.Write($PROCY_PARAM_VALUE)\r\n"
			require.NoError(t, os.WriteFile(f, []byte(script), 0o600))
			cmd := exec.Command(pwsh, "-NoProfile", "-NonInteractive", "-File", f)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))
			assert.Equal(t, v, string(out))
			_, statErr := os.Stat(filepath.Join(dir, "CANARY"))
			assert.True(t, os.IsNotExist(statErr), v)
		}
	} else {
		t.Log("pwsh not installed: PowerShell checked by its quoting rules only")
	}
}

func TestCmdRefusesWhatCmdWouldParse(t *testing.T) {
	params := []Param{strParam("value")}
	for _, v := range hostile {
		_, err := CheckArgs(params, ShellCmd, map[string]json.RawMessage{"value": raw(t, v)})
		if v == "plain value" || v == "-rf /" { // nothing cmd parses: the script decides what a value means
			assert.NoError(t, err)
			continue
		}
		assert.Error(t, err, v)
	}
	for _, v := range []string{"C:\\data\\x.txt", "host-1.example:8080", "a=b+c@d", "x/y,z"} {
		args, err := CheckArgs(params, ShellCmd, map[string]json.RawMessage{"value": raw(t, v)})
		require.NoError(t, err, v)
		assert.Equal(t, "@rem parameters set by Procy\r\n@set \"PROCY_PARAM_VALUE="+v+"\"\r\n", Preamble(params, ShellCmd, args))
	}
	err := CheckScript(ShellCmd, "echo", []Param{{Name: "e", Type: ParamEnum, Values: []string{"ok", "a&b"}}})
	assert.Error(t, err)
}

func TestCheckArgs(t *testing.T) {
	lo, hi := int64(1), int64(10)
	params := []Param{
		{Name: "s", Type: ParamString, MaxLength: 5, Pattern: `[a-z]+`, Required: true},
		{Name: "n", Type: ParamInteger, Min: &lo, Max: &hi},
		{Name: "b", Type: ParamBoolean},
		{Name: "e", Type: ParamEnum, Values: []string{"start", "stop"}},
	}
	ok := func(in map[string]any) Args {
		m := map[string]json.RawMessage{}
		for k, v := range in {
			m[k] = raw(t, v)
		}
		a, err := CheckArgs(params, ShellPOSIX, m)
		require.NoError(t, err, in)
		return a
	}
	bad := func(in map[string]any) {
		m := map[string]json.RawMessage{}
		for k, v := range in {
			m[k] = raw(t, v)
		}
		_, err := CheckArgs(params, ShellPOSIX, m)
		assert.Error(t, err, in)
	}
	assert.Equal(t, Args{"s": "abc", "n": int64(3), "b": true, "e": "stop"}, ok(map[string]any{"s": "abc", "n": 3, "b": true, "e": "stop"}))
	assert.Equal(t, Args{"s": "abc", "n": int64(4)}, ok(map[string]any{"s": "abc", "n": 4.0}))
	bad(map[string]any{})                                  // required
	bad(map[string]any{"s": "abcdef"})                     // too long
	bad(map[string]any{"s": "ab1"})                        // pattern (anchored)
	bad(map[string]any{"s": "abc\nrm"})                    // line break
	bad(map[string]any{"s": "abc", "n": 11})               // range
	bad(map[string]any{"s": "abc", "n": 1.5})              // not an integer
	bad(map[string]any{"s": "abc", "n": "1"})              // a string
	bad(map[string]any{"s": "abc", "b": "true"})           // a string
	bad(map[string]any{"s": "abc", "e": "restart"})        // not in the list
	bad(map[string]any{"s": "abc", "other": "x"})          // unknown
	bad(map[string]any{"s": 5})                            // not a string
	bad(map[string]any{"s": "abc", "n": 1e300})            // huge
	bad(map[string]any{"s": "abc", "e": map[string]any{}}) // object
}

func TestShellOf(t *testing.T) {
	assert.Equal(t, ShellPOSIX, ShellOf("linux", "", "echo"))
	assert.Equal(t, ShellPOSIX, ShellOf("linux", "", "#!/bin/bash\necho"))
	assert.Equal(t, ShellPOSIX, ShellOf("darwin", "", "#!/usr/bin/env zsh\necho"))
	assert.Equal(t, ShellNone, ShellOf("linux", "", "#!/usr/bin/env python3\nprint()"))
	assert.Equal(t, ShellPOSIX, ShellOf("linux", "/bin/bash", "echo"))
	assert.Equal(t, ShellNone, ShellOf("linux", "tacoscript", "x"))
	assert.Equal(t, ShellNone, ShellOf("linux", "/usr/bin/python3", "x"))
	assert.Equal(t, ShellCmd, ShellOf("windows", "", "echo"))
	assert.Equal(t, ShellCmd, ShellOf("windows", "cmd", "echo"))
	assert.Equal(t, ShellPowerShell, ShellOf("windows", "powershell", "x"))
	assert.Equal(t, ShellPowerShell, ShellOf("windows", `C:\Program Files\PowerShell\7\pwsh.exe`, "x"))
	assert.Equal(t, ShellNone, ShellOf("windows", "pwsh7", "x")) // an alias on the device: unknown here
}

func TestCheckScript(t *testing.T) {
	p := []Param{strParam("v")}
	assert.NoError(t, CheckScript(ShellNone, "x", nil))
	assert.Error(t, CheckScript(ShellNone, "x", p))
	assert.Error(t, CheckScript(ShellPowerShell, "param($x)\nWrite-Output $x", p))
	assert.Error(t, CheckScript(ShellPowerShell, "# comment\n[CmdletBinding()]\nParam (\n $x)", p))
	assert.NoError(t, CheckScript(ShellPowerShell, "Write-Output $PROCY_PARAM_V", p))
}

func TestWithPreambleKeepsTheShebangFirst(t *testing.T) {
	assert.Equal(t, "#!/bin/bash\nX=1\necho\n", WithPreamble("#!/bin/bash\necho\n", "X=1\n"))
	assert.Equal(t, "X=1\necho", WithPreamble("echo", "X=1\n"))
	assert.Equal(t, "echo", WithPreamble("echo", ""))
}

func TestRecordedParams(t *testing.T) {
	params := []Param{{Name: "user", Type: ParamString}, {Name: "pin", Type: ParamString, Sensitive: true}, {Name: "n", Type: ParamInteger}}
	got := RecordedParams(params, Args{"user": strings.Repeat("x", 300), "pin": "1234", "n": int64(3)})
	assert.Equal(t, "[redacted]", got["pin"])
	assert.Equal(t, int64(3), got["n"])
	assert.Contains(t, got["user"], "(300 characters)")
	assert.NotContains(t, got, "absent")
}
