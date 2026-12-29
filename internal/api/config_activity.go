package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// recordConfig records a change to the configuration, whose data names what was changed, but never the values. The outcome
// depends on the status of the response.
func recordConfig(c *gin.Context, s *entity.Session, action activity.Action, data map[string]any) {
	if !activity.Enabled() {
		return
	}

	e := NewActivity(c, s, activity.ChannelConfig, action)
	e.Status, e.Outcome = c.Writer.Status(), status.Succeeded

	if e.Status >= 400 {
		e.Outcome, e.Severity = status.Failed, level.Error
	}

	for name, value := range data {
		e.Data[name] = value
	}

	activity.Record(e)
}

// recordConfigDenied records that the session of the auth token was refused to change the configuration.
func recordConfigDenied(c *gin.Context, action activity.Action) {
	s := refusedSession(c)

	if s == nil {
		return
	}

	e := NewActivity(c, s, activity.ChannelConfig, action)
	e.Status, e.Outcome, e.Severity = c.Writer.Status(), status.Denied, level.Warning

	activity.Record(e)
}

// configChanges compares options or settings before and after a request. It is nil while recording is off.
type configChanges struct {
	action activity.Action
	before config.Values
	read   func() config.Values
}

// trackConfig remembers the values that the function returns.
func trackConfig(action activity.Action, read func() config.Values) *configChanges {
	if !activity.Enabled() {
		return nil
	}

	return &configChanges{action: action, before: read(), read: read}
}

// record records the names of the changed values, which can be active even if they could not be saved, and a request that
// was refused without changes.
func (a *configChanges) record(c *gin.Context, s *entity.Session) {
	if a == nil {
		return
	}

	if keys := config.ChangedKeys(a.before, a.read()); len(keys) > 0 {
		recordConfig(c, s, a.action, map[string]any{"keys": keys})
	} else if c.Writer.Status() >= http.StatusBadRequest {
		recordConfig(c, s, a.action, nil)
	}
}

// recordService records that a remote service was created, updated, or deleted, with the names of the changed settings.
func recordService(c *gin.Context, s *entity.Session, op activity.Action, m entity.Service, before form.Service) {
	if !activity.Enabled() {
		return
	}

	// The URL of the service can contain credentials.
	data := map[string]any{"op": string(op), "service": m.AccName, "serviceId": m.ID}

	if op != activity.ActionDelete {
		after, err := form.NewService(m)

		if err != nil {
			event.SystemError([]string{"audit", "read service", status.Error(err)})
		}

		diff, err := changes.Compare(before, after, form.ServiceFields)

		if err != nil {
			event.SystemError([]string{"audit", "compare service", status.Error(err)})
		} else if len(diff) == 0 {
			return
		}

		data["keys"] = diff.Fields()
	}

	recordConfig(c, s, activity.ActionService, data)
}
