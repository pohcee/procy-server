package cgroups

import (
	"errors"
	"slices"
	"sort"
	"strings"
)

// LabelParams is the label rule of a group: label name → patterns. Every named label must be on the device, with a
// value that matches one of its patterns (case-insensitive, with * wildcards, as other rules). Names are compared
// without regard to case.
type LabelParams map[string]ParamValues

// Subject is what a device offers to a group's rules. It holds references to the device's own slices and map, so
// building one doesn't allocate; it must not outlive the lock the device was read under.
type Subject struct {
	ClientID        string
	Name            string
	OS              string
	OSArch          string
	OSFamily        string
	OSKernel        string
	Hostname        string
	IPv4            []string
	IPv6            []string
	Tags            []string
	Version         string
	Address         string
	ClientAuthID    string
	ConnectionState string
	Labels          map[string]string
}

// RuleResult is how one rule of a group decided about a device (POST /client-groups/preview, GET
// /clients/{client_id}/access).
type RuleResult struct {
	// Rule is the params key; Key the label name of a label rule (one result per name).
	Rule string `json:"rule"`
	Key  string `json:"key"`
	// Operator is "and" or "or" for tag rules, empty otherwise.
	Operator string   `json:"operator"`
	Patterns []string `json:"patterns"`
	// Values are the device's values for the rule.
	Values        []string `json:"values"`
	Matched       bool     `json:"matched"`
	MatchedValues []string `json:"matched_values"`
}

// Matches reports whether the device s is in a group with the rules p: every rule present must match; a group
// without rules matches no device.
func (p *ClientParams) Matches(s *Subject) bool {
	return p.walk(s, nil)
}

// Explain is Matches with the result of each rule present, in a fixed order (that of ClientParams, label rules last
// by name). It decides exactly as Matches: both run the same walk.
func (p *ClientParams) Explain(s *Subject) (bool, []RuleResult) {
	out := []RuleResult{}
	member := p.walk(s, &out)
	return member, out
}

// walk decides whether s matches p. Without a collector it stops at the first rule that fails; with one it records
// every rule present.
func (p *ClientParams) walk(s *Subject, collect *[]RuleResult) bool {
	if p.HasNoParams() {
		return false
	}
	ok := true
	one := func(rule string, pv *ParamValues, values ...string) bool {
		if pv == nil {
			return true
		}
		m := pv.MatchesOneOf(values...)
		if collect != nil {
			*collect = append(*collect, RuleResult{Rule: rule, Patterns: patterns(*pv), Values: nonNil(values),
				Matched: m, MatchedValues: matchedValues(*pv, values)})
		}
		ok = ok && m
		return m || collect != nil
	}
	_ = one("client_id", p.ClientID, s.ClientID) &&
		one("name", p.Name, s.Name) &&
		one("os", p.OS, s.OS) &&
		one("os_arch", p.OSArch, s.OSArch) &&
		one("os_family", p.OSFamily, s.OSFamily) &&
		one("os_kernel", p.OSKernel, s.OSKernel) &&
		one("hostname", p.Hostname, s.Hostname) &&
		one("ipv4", p.IPv4, s.IPv4...) &&
		one("ipv6", p.IPv6, s.IPv6...) &&
		p.tagRule(s, collect, &ok) &&
		one("version", p.Version, s.Version) &&
		one("address", p.Address, s.Address) &&
		one("client_auth_id", p.ClientAuthID, s.ClientAuthID) &&
		one("connection_state", p.ConnectionState, s.ConnectionState) &&
		p.labelRule(s, collect, &ok)
	return ok
}

// tagRule applies the tag rule (MatchesRawTags) and reports whether the walk goes on.
func (p *ClientParams) tagRule(s *Subject, collect *[]RuleResult, ok *bool) bool {
	if p.Tag == nil {
		return true
	}
	m := MatchesRawTags(p.Tag, s.Tags)
	*ok = *ok && m
	if collect == nil {
		return m
	}
	r := RuleResult{Rule: "tag", Values: nonNil(s.Tags), Matched: m, Patterns: []string{}, MatchedValues: []string{}}
	if operator, operands, err := ParseTag(p.Tag); err == nil {
		r.Operator, r.Patterns = operator, nonNil(operands)
		for _, v := range s.Tags {
			for _, o := range operands {
				if Param(o).matches(v) {
					r.MatchedValues = append(r.MatchedValues, v)
					break
				}
			}
		}
	}
	*collect = append(*collect, r)
	return true
}

// labelRule applies the label rule and reports whether the walk goes on.
func (p *ClientParams) labelRule(s *Subject, collect *[]RuleResult, ok *bool) bool {
	if p.Label == nil {
		return true
	}
	if len(p.Label) == 0 {
		// can't be saved (Validate); naming no label selects nothing rather than everything
		*ok = false
		if collect == nil {
			return false
		}
		*collect = append(*collect, RuleResult{Rule: "label", Patterns: []string{}, Values: []string{}, MatchedValues: []string{}})
		return true
	}
	if collect == nil {
		for key, pv := range p.Label {
			if !labelMatches(s.Labels, key, pv) {
				*ok = false
				return false
			}
		}
		return true
	}
	keys := make([]string, 0, len(p.Label))
	for key := range p.Label {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		pv := p.Label[key]
		values := []string{}
		for k, v := range s.Labels {
			if strings.EqualFold(k, key) {
				values = append(values, v)
			}
		}
		sort.Strings(values)
		m := labelMatches(s.Labels, key, pv)
		*ok = *ok && m
		*collect = append(*collect, RuleResult{Rule: "label", Key: key, Patterns: patterns(pv), Values: values,
			Matched: m, MatchedValues: matchedValues(pv, values)})
	}
	return true
}

// labelMatches reports whether labels has the label key (in any case) with a value that matches one of pv.
func labelMatches(labels map[string]string, key string, pv ParamValues) bool {
	if v, found := labels[key]; found && pv.matchesValue(v) {
		return true
	}
	for k, v := range labels {
		if k != key && strings.EqualFold(k, key) && pv.matchesValue(v) {
			return true
		}
	}
	return false
}

func (p ParamValues) matchesValue(v string) bool {
	for _, cur := range p {
		if cur.matches(v) {
			return true
		}
	}
	return false
}

func patterns(pv ParamValues) []string {
	out := make([]string, 0, len(pv))
	for _, p := range pv {
		out = append(out, string(p))
	}
	return out
}

func matchedValues(pv ParamValues, values []string) []string {
	out := []string{}
	for _, v := range values {
		if pv.matchesValue(v) {
			out = append(out, v)
		}
	}
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return slices.Clone(s)
}

// Validate checks rules that can't be told from their JSON shape alone: the tag operator and operands, and that a
// label rule names labels.
func (p *ClientParams) Validate() error {
	if p == nil {
		return nil
	}
	if p.Tag != nil {
		if _, _, err := ParseTag(p.Tag); err != nil {
			return err
		}
	}
	if p.Label != nil {
		if len(p.Label) == 0 {
			return errors.New("label rule: name at least one label")
		}
		for key := range p.Label {
			if strings.TrimSpace(key) == "" {
				return errors.New("label rule: a label name can't be empty")
			}
		}
	}
	return nil
}
