package publicports

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/models"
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

// Until task A1, nothing is refused: every path behaves as before.
func TestContractAllowsEverything(t *testing.T) {
	assert.Nil(t, Check(Off, models.Remote{}))
	assert.Equal(t, "", Why(Off, nil))
	p := NewPolicy(nil, Open, nil)
	assert.Equal(t, Open, p.Max())
	m, err := p.Effective(context.Background(), "t")
	require.NoError(t, err)
	assert.Equal(t, Open, m)
	p.Forget("")
}
