package entity

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAuditEventTarget_TableName(t *testing.T) {
	assert.Equal(t, "audit_events_targets", AuditEventTarget{}.TableName())
	assert.Contains(t, Entities, AuditEventTarget{}.TableName())
	assert.NotContains(t, TransferLogTables, AuditEventTarget{}.TableName())
}
