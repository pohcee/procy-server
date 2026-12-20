package doors

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Until their tasks, the contract's constructors refuse to build anything.
func TestContractNotBuilt(t *testing.T) {
	s, err := NewService(ServiceOptions{})
	assert.Nil(t, s)
	assert.EqualError(t, err, "not built yet")
	assert.EqualError(t, (&Door{}).Validate(), "not built yet")
}
