package sctp

import (
	"testing"

	"github.com/pion/logging"
	"github.com/stretchr/testify/assert"
)

// Streams that are closed while a reset request is unanswered wait for the answer, and then go in one request.
func TestOneResetRequestAtATime(t *testing.T) {
	a := createAssociationFromConfigWithTsn(&Config{LoggerFactory: logging.NewDefaultLoggerFactory()}, 1)
	a.setState(established)
	defer a.closeAllTimers()
	sent := func() [][]uint16 {
		a.lock.Lock()
		defer a.lock.Unlock()
		budget, consumed := int64(1<<30), false
		var out [][]uint16
		for _, raw := range a.gatherOutboundDataAndReconfigPackets(nil, &budget, &consumed) {
			p := &packet{}
			assert.NoError(t, p.unmarshal(false, raw))
			for _, c := range p.chunks {
				if r, ok := c.(*chunkReconfig); ok {
					out = append(out, r.paramA.(*paramOutgoingResetRequest).streamIdentifiers) //nolint:forcetypeassert
				}
			}
		}

		return out
	}
	answer := func(result reconfigResult) {
		a.lock.Lock()
		defer a.lock.Unlock()
		for rsn := range a.reconfigs {
			_, err := a.handleReconfigParam(&paramReconfigResponse{reconfigResponseSequenceNumber: rsn, result: result})
			assert.NoError(t, err)

			return
		}
	}

	assert.NoError(t, a.sendResetRequest(1))
	assert.Equal(t, [][]uint16{{1}}, sent())
	assert.NoError(t, a.sendResetRequest(3))
	assert.Empty(t, sent())
	assert.NoError(t, a.sendResetRequest(5))
	answer(reconfigResultInProgress)
	assert.Empty(t, sent())
	answer(reconfigResultSuccessPerformed)
	assert.Equal(t, [][]uint16{{3, 5}}, sent())
	answer(reconfigResultSuccessPerformed)
	assert.Empty(t, sent())
}
