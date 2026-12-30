package entity

import (
	"context"
	"database/sql/driver"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestReportUnavailable(t *testing.T) {
	var calls atomic.Int32

	t.Cleanup(func() { SetUnavailableHandler(nil) })

	// report passes the error to a new handler, and returns whether this was called.
	report := func(err error) bool {
		calls.Store(0)
		SetUnavailableHandler(func() { calls.Add(1) })
		reportUnavailable(&gorm.DB{Error: err})
		reportUnavailable(&gorm.DB{Error: err})
		time.Sleep(5 * time.Millisecond)
		assert.LessOrEqual(t, calls.Load(), int32(1), "at most once per second")

		return calls.Load() == 1
	}

	require.True(t, report(driver.ErrBadConn))
	assert.True(t, report(mysql.ErrInvalidConn))

	// A host that does not answer.
	dialer := net.Dialer{Timeout: time.Nanosecond}
	_, err := dialer.Dial("tcp", "192.0.2.1:3306")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.True(t, report(err))

	for _, err := range []error{nil, gorm.ErrRecordNotFound, errors.New("syntax error"), context.Canceled, &mysql.MySQLError{Number: 1205}, &mysql.MySQLError{Number: 1213}} {
		assert.False(t, report(err), "%v", err)
	}

	// A request that has ended does not tell anything about the database.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	SetUnavailableHandler(func() { calls.Store(100) })
	reportUnavailable(&gorm.DB{Error: driver.ErrBadConn, Statement: &gorm.Statement{Context: ctx}})
	time.Sleep(5 * time.Millisecond)
	assert.NotEqual(t, int32(100), calls.Load())

	SetUnavailableHandler(nil)
	reportUnavailable(&gorm.DB{Error: driver.ErrBadConn})
}

// TestRegisterUnavailable checks that each kind of statement reports that the database cannot be reached.
func TestRegisterUnavailable(t *testing.T) {
	const name = "test:unavailable"

	t.Cleanup(func() { SetUnavailableHandler(nil) })
	fail := func(db *gorm.DB) { _ = db.AddError(driver.ErrBadConn) }
	c := Db().Callback()
	require.NoError(t, errors.Join(
		c.Query().Before("gorm:query").Register(name, fail), c.Row().Before("gorm:row").Register(name, fail), c.Raw().Before("gorm:raw").Register(name, fail),
		c.Create().Before("gorm:create").Register(name, fail), c.Update().Before("gorm:update").Register(name, fail), c.Delete().Before("gorm:delete").Register(name, fail),
	))
	t.Cleanup(func() {
		_ = errors.Join(c.Query().Remove(name), c.Row().Remove(name), c.Raw().Remove(name), c.Create().Remove(name), c.Update().Remove(name), c.Delete().Remove(name))
	})

	for kind, run := range map[string]func(){
		"query":  func() { Db().Limit(1).Find(&[]Camera{}) },
		"row":    func() { _ = Db().Model(&Camera{}).Select("id").Limit(1).Row() },
		"raw":    func() { Db().Exec("SELECT 1") },
		"create": func() { Db().Create(&Camera{CameraSlug: "unavailable"}) },
		"update": func() { Db().Model(&Camera{}).Where("id = ?", 0).UpdateColumn("camera_notes", "") },
		"delete": func() { Db().Where("id = ?", 0).Delete(&Camera{}) },
	} {
		called := make(chan struct{}, 1)
		SetUnavailableHandler(func() { called <- struct{}{} })
		run()

		select {
		case <-called:
		case <-time.After(5 * time.Second):
			t.Errorf("%s does not report", kind)
		}
	}
}
