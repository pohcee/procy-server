package clientdata

import (
	"encoding/json"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/cgroups"
)

// legacyBelongsTo is BelongsTo as it was before the rules could explain themselves (without label rules): the
// reference the shared walk must agree with.
func legacyBelongsTo(c *Client, group *cgroups.ClientGroup) bool {
	p := group.Params
	if p.HasNoParams() {
		return false
	}
	return p.ClientID.MatchesOneOf(c.ID) && p.Name.MatchesOneOf(c.Name) && p.OS.MatchesOneOf(c.OS) &&
		p.OSArch.MatchesOneOf(c.OSArch) && p.OSFamily.MatchesOneOf(c.OSFamily) && p.OSKernel.MatchesOneOf(c.OSKernel) &&
		p.Hostname.MatchesOneOf(c.Hostname) && p.IPv4.MatchesOneOf(c.IPv4...) && p.IPv6.MatchesOneOf(c.IPv6...) &&
		cgroups.MatchesRawTags(p.Tag, c.Tags) && p.Version.MatchesOneOf(c.Version) && p.Address.MatchesOneOf(c.Address) &&
		p.ClientAuthID.MatchesOneOf(c.ClientAuthID) &&
		p.ConnectionState.MatchesOneOf(string(c.calculateConnectionStateUnlocked()))
}

var (
	pool       = []string{"web-01", "WEB-02", "db-1", "ci", "linux", "Linux", "windows", "lab-east", "", "10.0.0.1"}
	patternSet = []string{"web-*", "*-01", "ci*", "linux", "LINUX*", "*", "db-?", "lab-*", "*east", "10.*", "nothing"}
)

func pick(r *rand.Rand, from []string, most int) []string {
	n := r.Intn(most + 1)
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, from[r.Intn(len(from))])
	}
	return out
}

func randomValues(r *rand.Rand) *cgroups.ParamValues {
	switch n := r.Intn(12); {
	case n < 9:
		return nil // absent: matches every device
	case n == 9:
		return &cgroups.ParamValues{} // present and empty: matches none
	}
	pv := cgroups.ParamValues{}
	for _, p := range pick(r, patternSet, 3) {
		pv = append(pv, cgroups.Param(p))
	}
	return &pv
}

func randomTag(r *rand.Rand) *json.RawMessage {
	var v any
	switch r.Intn(6) {
	case 0, 1:
		return nil
	case 2:
		v = pick(r, patternSet, 3)
	case 3:
		v = map[string][]string{"and": pick(r, patternSet, 3)}
	case 4:
		v = map[string][]string{"or": pick(r, patternSet, 3)}
	default:
		raw := json.RawMessage(`{"xor":["a"]}`) // invalid: matches nothing
		return &raw
	}
	b, _ := json.Marshal(v)
	raw := json.RawMessage(b)
	return &raw
}

func randomParams(r *rand.Rand) *cgroups.ClientParams {
	if r.Intn(10) == 0 {
		return &cgroups.ClientParams{} // no rules: no device
	}
	return &cgroups.ClientParams{
		ClientID: randomValues(r), Name: randomValues(r), OS: randomValues(r), OSArch: randomValues(r),
		OSFamily: randomValues(r), OSKernel: randomValues(r), Hostname: randomValues(r), IPv4: randomValues(r),
		IPv6: randomValues(r), Tag: randomTag(r), Version: randomValues(r), Address: randomValues(r),
		ClientAuthID: randomValues(r), ConnectionState: randomValues(r),
	}
}

func randomClient(r *rand.Rand) *Client {
	one := func() string { return pool[r.Intn(len(pool))] }
	c := &Client{ID: one(), Name: one(), OS: one(), OSArch: one(), OSFamily: one(), OSKernel: one(), Hostname: one(),
		IPv4: pick(r, pool, 2), IPv6: pick(r, pool, 2), Tags: pick(r, pool, 3), Version: one(), Address: one(),
		ClientAuthID: one(), Labels: map[string]string{}}
	for _, k := range pick(r, []string{"site", "Site", "env", "rack"}, 2) {
		c.Labels[k] = one()
	}
	if r.Intn(2) == 0 {
		at := time.Now()
		c.DisconnectedAt = &at
	}
	return c
}

// BelongsTo, ExplainMembership and the rules as they were decided before all agree, on many devices and groups.
func TestBelongsToAgreesWithExplain(t *testing.T) {
	r := rand.New(rand.NewSource(107))
	members := 0
	for i := 0; i < 20000; i++ {
		c, g := randomClient(r), &cgroups.ClientGroup{ID: "g", Params: randomParams(r)}
		want := legacyBelongsTo(c, g)
		got := c.BelongsTo(g)
		explained, rules := c.ExplainMembership(g)
		require.Equal(t, want, got, "case %d", i)
		require.Equal(t, want, explained, "case %d", i)
		if want {
			members++
		}
		allMatched := len(rules) > 0
		for _, rr := range rules {
			allMatched = allMatched && rr.Matched
		}
		require.Equal(t, want, allMatched, "case %d: the verdict is every rule matching", i)

		// a label rule ANDs with the rest
		lp := *g.Params
		lp.Label = randomLabels(r)
		lg := &cgroups.ClientGroup{ID: "l", Params: &lp}
		wantL := labelsMatch(c, lp.Label) && (want || g.Params.HasNoParams())
		require.Equal(t, wantL, c.BelongsTo(lg), "case %d with labels %v", i, lp.Label)
		explained, _ = c.ExplainMembership(lg)
		require.Equal(t, wantL, explained, "case %d with labels", i)
	}
	assert.Greater(t, members, 100, "the cases include members")
}

func randomLabels(r *rand.Rand) cgroups.LabelParams {
	out := cgroups.LabelParams{}
	for _, k := range pick(r, []string{"site", "SITE", "env", "rack"}, 2) {
		pv := cgroups.ParamValues{}
		for _, p := range pick(r, patternSet, 2) {
			pv = append(pv, cgroups.Param(p))
		}
		out[k] = pv
	}
	if len(out) == 0 {
		out["site"] = cgroups.ParamValues{"*"}
	}
	return out
}

// labelsMatch is the label rule written out plainly.
func labelsMatch(c *Client, lp cgroups.LabelParams) bool {
	for key, pv := range lp {
		found := false
		for k, v := range c.Labels {
			if !strings.EqualFold(k, key) {
				continue
			}
			for _, p := range pv {
				g := &cgroups.ClientGroup{Params: &cgroups.ClientParams{ClientID: &cgroups.ParamValues{p}}}
				if (&Client{ID: v}).BelongsTo(g) {
					found = true
				}
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func TestBelongsToRules(t *testing.T) {
	online := &Client{ID: "web-01", Tags: []string{"ci", "linux"}, Labels: map[string]string{"site": "lab-east"}}
	at := time.Now()
	offline := &Client{ID: "web-02", Tags: []string{"ci"}, DisconnectedAt: &at}
	cases := []struct {
		name    string
		params  string
		c       *Client
		want    bool
		nResult int
	}{
		{"no params: no device", `{}`, online, false, 0},
		{"absent rule matches all", `{"tag":["ci"]}`, online, true, 1},
		{"present empty list matches none", `{"tag":["ci"],"client_id":[]}`, online, false, 2},
		{"tag and", `{"tag":{"and":["ci","linux"]}}`, online, true, 1},
		{"tag and, one missing", `{"tag":{"and":["ci","linux"]}}`, offline, false, 1},
		{"tag or", `{"tag":{"or":["windows","linux"]}}`, online, true, 1},
		{"connection_state connected", `{"connection_state":["connected"]}`, online, true, 1},
		{"connection_state on an offline device", `{"connection_state":["connected"]}`, offline, false, 1},
		{"label", `{"label":{"site":["lab-*"]}}`, online, true, 1},
		{"label missing", `{"label":{"site":["lab-*"]}}`, offline, false, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &cgroups.ClientParams{}
			require.NoError(t, json.Unmarshal([]byte(tc.params), p))
			g := &cgroups.ClientGroup{ID: "g", Params: p}
			assert.Equal(t, tc.want, tc.c.BelongsTo(g))
			member, rules := tc.c.ExplainMembership(g)
			assert.Equal(t, tc.want, member)
			assert.Len(t, rules, tc.nResult)
		})
	}
}

func TestBelongsToDoesNotAllocate(t *testing.T) {
	c := &Client{ID: "web-01", Name: "web", IPv4: []string{"10.0.0.1"}, Labels: map[string]string{"site": "lab"}}
	g := &cgroups.ClientGroup{Params: &cgroups.ClientParams{ClientID: &cgroups.ParamValues{"web-*"},
		IPv4: &cgroups.ParamValues{"10.*"}}}
	require.True(t, c.BelongsTo(g))
	// HasNoParams compares with reflect.DeepEqual, as before; the walk adds nothing
	allocs := testing.AllocsPerRun(100, func() { c.BelongsTo(g) })
	assert.LessOrEqual(t, allocs, legacyAllocs(c, g))
}

func legacyAllocs(c *Client, g *cgroups.ClientGroup) float64 {
	return testing.AllocsPerRun(100, func() { legacyBelongsTo(c, g) })
}
