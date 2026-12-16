package updates

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/models"
)

func TestLongUpdateListIsShortened(t *testing.T) {
	status := models.UpdatesStatus{UpdatesAvailable: 2000}
	for range 2000 {
		status.UpdateSummaries = append(status.UpdateSummaries, models.UpdateSummary{Title: "t", Description: strings.Repeat("d", 200)})
	}
	data, err := encodeStatus(status, 100_000)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(data), 100_000)
	var got models.UpdatesStatus
	require.NoError(t, json.Unmarshal(data, &got))
	assert.Equal(t, 2000, got.UpdatesAvailable)
	assert.NotEmpty(t, got.UpdateSummaries)
	assert.Len(t, status.UpdateSummaries, 2000)
}
