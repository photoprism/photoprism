package authn

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestSessionValues pins the texts that session log lines render, since log filters match them.
func TestSessionValues(t *testing.T) {
	assert.Equal(t, "app password", AppPassword)
	assert.Equal(t, "client credentials", ClientCredentials)

	for err, text := range map[error]string{
		ErrUsernameReserved:      "username is reserved",
		ErrUnknownProvider:       "unknown provider",
		ErrUnsupportedMethod:     "unsupported method",
		ErrLocalAuthDisabled:     "local authentication disabled",
		ErrProviderReturnedError: "provider returned error",
		ErrDomainMustMatch:       "domain must match",
		ErrRequiredGroupsInvalid: "required groups are not valid group IDs",
		ErrRequiredGroupsUnknown: "IdP omitted some or all groups; cannot validate required groups",
		ErrRequiredGroupMissing:  "missing required group membership",
	} {
		assert.Equal(t, text, err.Error())
	}
}
