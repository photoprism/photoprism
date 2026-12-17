//go:build windows || plan9 || js

package proc

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestKilledBySignal(t *testing.T) {
	assert.False(t, killedBySignal(nil))
	assert.False(t, killedBySignal(errors.New("failed")))
}
