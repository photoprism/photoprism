package authn

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSourceType_String(t *testing.T) {
	assert.Equal(t, "api", SourceAPI.String())
	assert.Equal(t, "webdav", SourceWebDAV.String())
	assert.Equal(t, "oauth2", SourceOAuth2.String())
	assert.Equal(t, "", SourceType("").String())
}
