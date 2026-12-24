package accessrequests

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestApprovalOf(t *testing.T) {
	assert.Nil(t, ApprovalOf(nil))
	assert.Equal(t, &Approval{ApproverGroup: "leads", MaxMinutes: 60},
		ApprovalOf([]Policy{{GroupID: "a", ApproverGroup: "leads", MaxMinutes: 60}}))
	assert.Equal(t, &Approval{ApproverGroup: "leads", MaxMinutes: 30, RecordedOnly: true, RecordedKind: KindRecordedTerminal},
		ApprovalOf([]Policy{{GroupID: "a", ApproverGroup: "leads", MaxMinutes: 60},
			{GroupID: "b", ApproverGroup: "leads", MaxMinutes: 30, RecordedTerminalOnly: true}}),
		"the shortest maximum; recorded only when one requires it")
	assert.Equal(t, "", ApprovalOf([]Policy{{GroupID: "a", ApproverGroup: "leads", MaxMinutes: 60},
		{GroupID: "b", ApproverGroup: "ops", MaxMinutes: 60}}).ApproverGroup, "different approver groups: administrators")
	assert.Equal(t, "", ApprovalOf([]Policy{{GroupID: "a", MaxMinutes: 60},
		{GroupID: "b", ApproverGroup: "leads", MaxMinutes: 60}}).ApproverGroup)
}
