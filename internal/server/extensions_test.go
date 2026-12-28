package server

import (
	"errors"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
)

// resetExtensions restores the registered extensions and the init guard after a test.
func resetExtensions(t *testing.T) {
	t.Helper()

	orig := Ext()
	extInit, mwInit = sync.Once{}, sync.Once{}

	t.Cleanup(func() {
		extensions.Store(orig)
		extInit, mwInit = sync.Once{}, sync.Once{}
	})
}

func TestRegister(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		resetExtensions(t)
		n := len(Ext())

		Register("zz-test", func(router *gin.Engine, conf *config.Config) error { return nil })

		ext := Ext()
		require.Len(t, ext, n+1)
		assert.Equal(t, "zz-test", ext[n].name)
		assert.NotNil(t, ext[n].init)
		assert.False(t, ext[n].middleware)
	})
}

func TestExt(t *testing.T) {
	t.Run("PreservesOrder", func(t *testing.T) {
		resetExtensions(t)
		n := len(Ext())

		Register("zz-first", func(router *gin.Engine, conf *config.Config) error { return nil })
		Register("zz-second", func(router *gin.Engine, conf *config.Config) error { return nil })

		ext := Ext()
		require.Len(t, ext, n+2)
		assert.Equal(t, "zz-first", ext[n].name)
		assert.Equal(t, "zz-second", ext[n+1].name)
	})
}

func TestExtensions_Init(t *testing.T) {
	t.Run("RunsOnceAndReportsErrors", func(t *testing.T) {
		resetExtensions(t)
		hook := captureRecoveryLog(t, logrus.TraceLevel)

		router := gin.New()
		conf := config.NewMinimalTestConfig(t.TempDir())

		var calls []string

		ext := Extensions{
			{name: "zz-ok", init: func(r *gin.Engine, c *config.Config) error {
				assert.Same(t, router, r)
				assert.Same(t, conf, c)
				calls = append(calls, "zz-ok")
				return nil
			}},
			{name: "zz-fail", init: func(r *gin.Engine, c *config.Config) error {
				calls = append(calls, "zz-fail")
				return errors.New("zz-error")
			}},
		}

		ext.Init(router, conf)
		ext.Init(router, conf)

		assert.Equal(t, []string{"zz-ok", "zz-fail"}, calls)

		var warned bool

		for _, entry := range hook.AllEntries() {
			if entry.Level == logrus.WarnLevel {
				warned = true
				assert.Contains(t, entry.Message, "zz-error when loading zz-fail extension")
			}
		}

		assert.True(t, warned)
	})
}

func TestExtensions_InitMiddleware(t *testing.T) {
	t.Run("RunsOnlyMiddlewareOnce", func(t *testing.T) {
		resetExtensions(t)

		router := gin.New()
		conf := config.NewMinimalTestConfig(t.TempDir())

		var calls []string

		ext := Extensions{
			{name: "zz-routes", init: func(*gin.Engine, *config.Config) error { calls = append(calls, "zz-routes"); return nil }},
			{name: "zz-mw", middleware: true, init: func(*gin.Engine, *config.Config) error { calls = append(calls, "zz-mw"); return nil }},
		}

		ext.InitMiddleware(router, conf)
		ext.InitMiddleware(router, conf)
		assert.Equal(t, []string{"zz-mw"}, calls)

		ext.Init(router, conf)
		assert.Equal(t, []string{"zz-mw", "zz-routes"}, calls)
	})
}

func TestRegisterMiddleware(t *testing.T) {
	resetExtensions(t)
	n := len(Ext())

	RegisterMiddleware("zz-mw", func(router *gin.Engine, conf *config.Config) error { return nil })

	ext := Ext()
	require.Len(t, ext, n+1)
	assert.Equal(t, "zz-mw", ext[n].name)
	assert.True(t, ext[n].middleware)
}

func TestExtensions_AddRoutes(t *testing.T) {
	resetExtensions(t)

	calls := 0
	Register("zz-routes", func(router *gin.Engine, conf *config.Config) error { calls++; return nil })
	RegisterMiddleware("zz-middleware", func(router *gin.Engine, conf *config.Config) error { calls += 10; return nil })
	Ext()[len(Ext())-2:].AddRoutes(gin.New(), nil)
	Ext()[len(Ext())-2:].AddRoutes(gin.New(), nil)
	assert.Equal(t, 2, calls, "runs each time and adds no middleware")
}
