package cgroups

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func params(t *testing.T, s string) *ClientParams {
	t.Helper()
	p := &ClientParams{}
	require.NoError(t, json.Unmarshal([]byte(s), p))
	return p
}

func TestLabelRule(t *testing.T) {
	web := &Subject{ClientID: "web-01", Labels: map[string]string{"site": "Lab-East", "env": "prod"}}
	none := &Subject{ClientID: "web-02"}
	cases := []struct {
		name   string
		params string
		s      *Subject
		want   bool
	}{
		{"value matches a pattern", `{"label":{"site":["lab-*"]}}`, web, true},
		{"case-insensitive key and value", `{"label":{"SITE":["LAB-EAST"]}}`, web, true},
		{"one of the patterns", `{"label":{"site":["dc-*","*east"]}}`, web, true},
		{"value doesn't match", `{"label":{"site":["dc-*"]}}`, web, false},
		{"every key must match", `{"label":{"site":["lab-*"],"env":["dev"]}}`, web, false},
		{"every key matches", `{"label":{"site":["lab-*"],"env":["prod","dev"]}}`, web, true},
		{"key missing on the device", `{"label":{"rack":["*"]}}`, web, false},
		{"device without labels", `{"label":{"site":["*"]}}`, none, false},
		{"empty list matches none", `{"label":{"site":[]}}`, web, false},
		{"and with other rules", `{"client_id":["web-*"],"label":{"site":["lab-*"]}}`, web, true},
		{"and with other rules failing", `{"client_id":["db-*"],"label":{"site":["lab-*"]}}`, web, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := params(t, tc.params)
			assert.Equal(t, tc.want, p.Matches(tc.s))
			got, _ := p.Explain(tc.s)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestLabelRuleKeepsOtherGroupsUnchanged(t *testing.T) {
	p := params(t, `{"client_id":["a"]}`)
	b, err := json.Marshal(p)
	require.NoError(t, err)
	assert.NotContains(t, string(b), "label", "a group without label rules is stored as before")
	assert.True(t, (&ClientParams{}).HasNoParams())
	assert.False(t, params(t, `{"label":{"site":["x"]}}`).HasNoParams())
}

func TestValidateLabel(t *testing.T) {
	assert.NoError(t, params(t, `{"label":{"site":["lab-*"]}}`).Validate())
	assert.NoError(t, params(t, `{"label":{"site":[]}}`).Validate())
	assert.EqualError(t, params(t, `{"label":{}}`).Validate(), "label rule: name at least one label")
	assert.EqualError(t, params(t, `{"label":{" ":["x"]}}`).Validate(), "label rule: a label name can't be empty")
	assert.Error(t, params(t, `{"tag":{"xor":["a"]}}`).Validate())
	assert.NoError(t, params(t, `{}`).Validate())
	assert.NoError(t, (*ClientParams)(nil).Validate())
}

func TestExplainResults(t *testing.T) {
	s := &Subject{ClientID: "web-01", Name: "Web 01", OSFamily: "linux", Tags: []string{"ci", "linux"},
		Labels: map[string]string{"site": "lab-east"}, ConnectionState: "connected", IPv4: []string{"10.0.0.1"}}
	p := params(t, `{"tag":["ci*"],"os_family":["windows*"],"label":{"site":["lab-*"],"rack":["r1"]},"connection_state":["connected"],"ipv6":[]}`)
	member, rules := p.Explain(s)
	assert.False(t, member)
	assert.Equal(t, []RuleResult{
		{Rule: "os_family", Patterns: []string{"windows*"}, Values: []string{"linux"}, MatchedValues: []string{}},
		{Rule: "ipv6", Patterns: []string{}, Values: []string{}, Matched: true, MatchedValues: []string{}},
		{Rule: "tag", Operator: "or", Patterns: []string{"ci*"}, Values: []string{"ci", "linux"}, Matched: true, MatchedValues: []string{"ci"}},
		{Rule: "connection_state", Patterns: []string{"connected"}, Values: []string{"connected"}, Matched: true, MatchedValues: []string{"connected"}},
		{Rule: "label", Key: "rack", Patterns: []string{"r1"}, Values: []string{}, MatchedValues: []string{}},
		{Rule: "label", Key: "site", Patterns: []string{"lab-*"}, Values: []string{"lab-east"}, Matched: true, MatchedValues: []string{"lab-east"}},
	}, rules)

	member, rules = params(t, `{"tag":{"and":["ci","linux"]}}`).Explain(s)
	assert.True(t, member)
	assert.Equal(t, []RuleResult{{Rule: "tag", Operator: "and", Patterns: []string{"ci", "linux"}, Values: []string{"ci", "linux"},
		Matched: true, MatchedValues: []string{"ci", "linux"}}}, rules)

	member, rules = (&ClientParams{}).Explain(s)
	assert.False(t, member)
	assert.Equal(t, []RuleResult{}, rules)
}

// HasNoParams must know every rule: a field added to ClientParams and forgotten there would make a group with only
// that rule match nothing.
func TestHasNoParamsKnowsEveryField(t *testing.T) {
	v := reflect.ValueOf(&ClientParams{}).Elem()
	for i := 0; i < v.NumField(); i++ {
		p := &ClientParams{}
		f := reflect.ValueOf(p).Elem().Field(i)
		switch f.Kind() {
		case reflect.Pointer:
			f.Set(reflect.New(f.Type().Elem()))
		case reflect.Map:
			f.Set(reflect.MakeMap(f.Type()))
		default:
			t.Fatalf("field %s: unexpected kind %s", v.Type().Field(i).Name, f.Kind())
		}
		assert.False(t, p.HasNoParams(), v.Type().Field(i).Name)
	}
}

// An operator in capitals used to pass validation and then match no device (pohcee/procy#112): it is refused now.
func TestTagOperatorMustBeLowerCase(t *testing.T) {
	for _, op := range []string{"AND", "Or", "oR"} {
		p := params(t, `{"tag":{"`+op+`":["ci"]}}`)
		err := p.Validate()
		require.Error(t, err, op)
		assert.Contains(t, err.Error(), "in lower case", op)
	}
	for _, op := range []string{"and", "or"} {
		p := params(t, `{"tag":{"`+op+`":["ci"]}}`)
		require.NoError(t, p.Validate(), op)
		assert.True(t, p.Matches(&Subject{Tags: []string{"ci"}}), op)
	}
}
