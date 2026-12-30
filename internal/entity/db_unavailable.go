package entity

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
)

// unavailableInterval is the minimum time between two calls of the unavailable handler.
const unavailableInterval = time.Second

var (
	unavailableHandler atomic.Pointer[func()]
	unavailableCalled  atomic.Int64
)

// SetUnavailableHandler sets the function that is called in the background, at most once per second, when a statement has
// failed because the database cannot be reached. It is removed with nil.
func SetUnavailableHandler(f func()) {
	if unavailableCalled.Store(0); f == nil {
		unavailableHandler.Store(nil)
	} else {
		unavailableHandler.Store(&f)
	}
}

// reportUnavailable calls the handler if a statement has failed because the database cannot be reached. A locked database
// and a canceled request do not count.
func reportUnavailable(db *gorm.DB) {
	err := db.Error

	if err == nil || errors.Is(err, gorm.ErrRecordNotFound) {
		return
	}

	f := unavailableHandler.Load()

	if f == nil || !IsUnavailableError(err) || isLockError(err) || errors.Is(err, context.Canceled) {
		return
	}

	// The context is that of the caller, while the error of a connection attempt can also be a timeout.
	if db.Statement != nil && db.Statement.Context != nil && db.Statement.Context.Err() != nil {
		return
	}

	if last, now := unavailableCalled.Load(), time.Now().UnixNano(); now-last >= int64(unavailableInterval) && unavailableCalled.CompareAndSwap(last, now) {
		go (*f)()
	}
}

// registerUnavailable adds reportUnavailable after the statements of each kind.
func registerUnavailable(db *gorm.DB) error {
	const name = "photoprism:report_unavailable"

	c := db.Callback()

	return errors.Join(
		c.Query().After("gorm:query").Register(name, reportUnavailable),
		c.Row().After("gorm:row").Register(name, reportUnavailable),
		c.Raw().After("gorm:raw").Register(name, reportUnavailable),
		c.Create().After("gorm:create").Register(name, reportUnavailable),
		c.Update().After("gorm:update").Register(name, reportUnavailable),
		c.Delete().After("gorm:delete").Register(name, reportUnavailable),
	)
}
