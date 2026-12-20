package doors

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Until its task, the contract's Validate refuses every door.
func TestContractNotBuilt(t *testing.T) {
	assert.EqualError(t, (&Door{}).Validate(), "not built yet")
}
