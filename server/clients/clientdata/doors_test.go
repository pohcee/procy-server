package clientdata

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDoorsVersionInClient(t *testing.T) {
	var old Client
	require.NoError(t, json.Unmarshal([]byte(`{"id":"c","name":"n","version":"0.30.3"}`), &old))
	assert.Equal(t, 0, old.DoorsVersion)

	b, err := json.Marshal(&Client{ID: "c"})
	require.NoError(t, err)
	assert.NotContains(t, string(b), "doors_version")

	b, err = json.Marshal(&Client{ID: "c", DoorsVersion: 1})
	require.NoError(t, err)
	assert.Contains(t, string(b), `"doors_version":1`)
}
