package event

import (
	"github.com/sirupsen/logrus"
	"golang.org/x/time/rate"
)

// SometimesLevel returns level when s runs, and logrus.DebugLevel otherwise or if s is nil, so a repeated
// condition is logged above debug at most as often as s allows.
func SometimesLevel(s *rate.Sometimes, level logrus.Level) logrus.Level {
	runs := false

	if s != nil {
		s.Do(func() { runs = true })
	}

	if runs {
		return level
	}

	return logrus.DebugLevel
}
