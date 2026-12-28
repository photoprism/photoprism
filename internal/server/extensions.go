package server

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/pkg/clean"
)

var (
	extInit    sync.Once
	mwInit     sync.Once
	extMutex   sync.Mutex
	extensions atomic.Value
)

// Register registers a new package extension, which runs after the route groups are created.
func Register(name string, init func(router *gin.Engine, conf *config.Config) error) {
	register(Extension{name: name, init: init})
}

// RegisterMiddleware registers a package extension that adds middleware to the router. It runs before the route
// groups are created, since a group keeps only the middleware the router has at that time.
func RegisterMiddleware(name string, init func(router *gin.Engine, conf *config.Config) error) {
	register(Extension{name: name, init: init, middleware: true})
}

// register appends the extension to the registered extensions.
func register(e Extension) {
	extMutex.Lock()
	h, _ := extensions.Load().(Extensions)
	extensions.Store(append(h, e))
	extMutex.Unlock()
}

// Ext returns all registered package extensions.
func Ext() (ext Extensions) {
	extMutex.Lock()
	ext, _ = extensions.Load().(Extensions)
	extMutex.Unlock()
	return ext
}

// Extension represents a named package extension with callbacks.
type Extension struct {
	name       string
	init       func(router *gin.Engine, conf *config.Config) error
	middleware bool
}

// Extensions represents a list of package extensions.
type Extensions []Extension

// InitMiddleware initializes the extensions registered with RegisterMiddleware.
func (ext Extensions) InitMiddleware(router *gin.Engine, conf *config.Config) {
	mwInit.Do(func() { ext.load(router, conf, true) })
}

// Init initializes the extensions registered with Register.
func (ext Extensions) Init(router *gin.Engine, conf *config.Config) {
	extInit.Do(func() { ext.load(router, conf, false) })
}

// AddRoutes runs the extensions registered with Register on a router whether or not they were initialized before, e.g. to
// list their routes.
func (ext Extensions) AddRoutes(router *gin.Engine, conf *config.Config) {
	ext.load(router, conf, false)
}

// load runs the extensions that add middleware, or the others, in the order they were registered.
func (ext Extensions) load(router *gin.Engine, conf *config.Config, middleware bool) {
	for _, e := range ext {
		if e.middleware != middleware {
			continue
		}

		start := time.Now()

		if err := e.init(router, conf); err != nil {
			log.Warnf("server: %s when loading %s extension", err, clean.Log(e.name))
		} else {
			log.Tracef("server: %s extension loaded [%s]", clean.Log(e.name), time.Since(start))
		}
	}
}
