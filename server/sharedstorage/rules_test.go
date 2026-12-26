package sharedstorage

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEffectiveRulesMergeOverlap(t *testing.T) {
	rules := []Rule{
		{Group: "staff", Folder: "", Access: Read},
		{Group: "reports", Folder: "reports/", Access: Write},
		{Group: "other", Folder: "", Access: Write}, // not theirs
	}
	got := Effective(rules, []string{"staff", "reports"}, false)
	assert.Equal(t, []Grant{{Prefix: "", Write: false}, {Prefix: "reports/", Write: true}}, got)

	// the same folder from two groups: the wider access
	got = Effective([]Rule{{Group: "a", Folder: "x/", Access: Read}, {Group: "b", Folder: "x/", Access: Write}},
		[]string{"a", "b"}, false)
	assert.Equal(t, []Grant{{Prefix: "x/", Write: true}}, got)
}

func TestEffectiveRulesDropCovered(t *testing.T) {
	got := Effective([]Rule{{Group: "g", Folder: "a/b/", Access: Read}, {Group: "g", Folder: "a/", Access: Write}},
		[]string{"g"}, false)
	assert.Equal(t, []Grant{{Prefix: "a/", Write: true}}, got)

	// a read folder inside a read folder goes; a write folder inside a read folder stays; "ab/" isn't inside "a/"
	got = Effective([]Rule{
		{Group: "g", Folder: "a/", Access: Read}, {Group: "g", Folder: "a/x/", Access: Read},
		{Group: "g", Folder: "a/y/", Access: Write}, {Group: "g", Folder: "ab/", Access: Read},
	}, []string{"g"}, false)
	assert.Equal(t, []Grant{{Prefix: "a/", Write: false}, {Prefix: "a/y/", Write: true}, {Prefix: "ab/", Write: false}}, got)
}

func TestEffectiveAdminsAndNobody(t *testing.T) {
	assert.Equal(t, []Grant{{Prefix: "", Write: true}}, Effective(nil, []string{"Administrators"}, true))
	assert.Empty(t, Effective([]Rule{{Group: "g", Access: Write}}, []string{"other"}, false))
	assert.Empty(t, Effective(nil, nil, false))
}

func TestTooManyRules(t *testing.T) {
	var rules []Rule
	for i := range 11 {
		rules = append(rules, Rule{Group: "many", Folder: fmt.Sprintf("f%02d/", i), Access: Read})
	}
	users := []UserGroups{{Username: "alice", Groups: []string{"few"}}, {Username: "bob", Groups: []string{"many"}},
		{Username: "root", Groups: []string{"many"}, Admin: true}}
	err := CheckRules(rules, users)
	var tm *TooManyRulesError
	require.True(t, errors.As(err, &tm), "%v", err)
	assert.Equal(t, "bob", tm.User)
	assert.Equal(t, 11, tm.Count)

	require.NoError(t, CheckRules(rules[:10], users))
}

func TestFolderValidation(t *testing.T) {
	for in, want := range map[string]string{"": "", "/": "", "reports": "reports/", "/a/b": "a/b/", `a\b\`: "a/b/", " x/ ": "x/"} {
		got, err := NormalizeFolder(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	for _, bad := range []string{"../x", "a/../b", "a//b", "a/./b", "a\x00b"} {
		_, err := NormalizeFolder(bad)
		assert.Error(t, err, bad)
	}

	in := []Rule{{Group: " staff ", Folder: "/reports", Access: "write"}, {Group: "staff", Folder: "", Access: "read"}}
	out, err := NormalizeRules(in)
	require.NoError(t, err)
	assert.Equal(t, "staff", out[0].Group)
	assert.Equal(t, "reports/", out[0].Folder)
	assert.Equal(t, Write, out[0].Access)

	for name, bad := range map[string][]Rule{
		"access":    {{Group: "g", Access: "admin"}},
		"no group":  {{Group: " ", Access: Read}},
		"folder":    {{Group: "g", Folder: "../x", Access: Read}},
		"duplicate": {{Group: "g", Folder: "a", Access: Read}, {Group: "g", Folder: "a/", Access: Write}},
	} {
		_, err := NormalizeRules(bad)
		assert.Error(t, err, name)
	}
}
