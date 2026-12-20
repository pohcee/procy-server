package publicports

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseMode(t *testing.T) {
	for _, m := range []Mode{Off, List, Open} {
		got, err := ParseMode(string(m))
		require.NoError(t, err)
		assert.Equal(t, m, got)
	}
	for _, s := range []string{"", "OPEN", "on", "closed"} {
		_, err := ParseMode(s)
		assert.Error(t, err, s)
	}
}

func TestModeOrder(t *testing.T) {
	assert.Equal(t, 0, Off.Rank())
	assert.Equal(t, 1, List.Rank())
	assert.Equal(t, 2, Open.Rank())
	assert.Equal(t, Off, Min(Off, Open))
	assert.Equal(t, List, Min(Open, List))
	assert.Equal(t, Open, Min(Open, Open))
}

func TestRefusalError(t *testing.T) {
	r := &Refusal{Code: ErrCodeOff, Message: MsgOff, HTTPStatus: 403}
	assert.Equal(t, MsgOff, r.Error())
}

func TestNilPolicy(t *testing.T) {
	var p *Policy
	assert.Equal(t, Open, p.Max())
	p.Forget("")
	assert.Equal(t, List, NewPolicy(nil, List, nil).Max())
}
