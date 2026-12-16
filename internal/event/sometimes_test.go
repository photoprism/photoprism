package event

import (
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"golang.org/x/time/rate"
)

func TestSometimesLevel(t *testing.T) {
	t.Run("OncePerInterval", func(t *testing.T) {
		s := &rate.Sometimes{Interval: time.Hour}
		assert.Equal(t, logrus.ErrorLevel, SometimesLevel(s, logrus.ErrorLevel))
		assert.Equal(t, logrus.DebugLevel, SometimesLevel(s, logrus.ErrorLevel))
		assert.Equal(t, logrus.DebugLevel, SometimesLevel(s, logrus.WarnLevel))
	})
	t.Run("AgainAfterInterval", func(t *testing.T) {
		s := &rate.Sometimes{Interval: time.Millisecond}
		assert.Equal(t, logrus.WarnLevel, SometimesLevel(s, logrus.WarnLevel))
		time.Sleep(5 * time.Millisecond)
		assert.Equal(t, logrus.WarnLevel, SometimesLevel(s, logrus.WarnLevel))
	})
	t.Run("Nil", func(t *testing.T) {
		assert.Equal(t, logrus.DebugLevel, SometimesLevel(nil, logrus.ErrorLevel))
	})
}
