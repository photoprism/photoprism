package activitytest

import (
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/urfave/cli/v2"
)

func TestClassify(t *testing.T) {
	list := ReadOnly(map[string]string{"POST /a": "album/create, update/photo"}, `
		GET /a
		GET /b
	`)
	assert.Equal(t, map[string]string{"POST /a": "album/create, update/photo", "GET /a": "exempt: only reads", "GET /b": "exempt: only reads"}, list)
	Classify(t, []string{"GET /a", "GET /b", "POST /a"}, list)

	for name, tc := range map[string]struct {
		names []string
		list  map[string]string
	}{
		"Unclassified": {[]string{"GET /a"}, map[string]string{}},
		"Removed":      {nil, map[string]string{"GET /a": "exempt: only reads"}},
		"NoReason":     {[]string{"GET /a"}, map[string]string{"GET /a": "exempt: "}},
		"Invalid":      {[]string{"GET /a"}, map[string]string{"GET /a": "yes"}},
	} {
		t.Run(name, func(t *testing.T) {
			assert.NotEmpty(t, findings(tc.names, tc.list))
		})
	}
}

func TestReadOnly(t *testing.T) {
	assert.Panics(t, func() { ReadOnly(map[string]string{"GET /a": "album/create"}, "GET /a") })
}

func TestRouteNames(t *testing.T) {
	router := gin.New()
	handler := func(c *gin.Context) {}
	router.Any("/api/v1/any", handler)
	router.Handle("MKCOL", "/api/v1/any", handler)
	router.POST("/api/v1/one", handler)
	router.GET("/two", handler)
	router.HEAD("/two", handler)
	router.HEAD("/three", handler)
	assert.Equal(t, []string{"ANY /any", "POST /one", "HEAD /three", "GET /two"}, RouteNames(router.Routes(), "/api/v1"))
}

func TestCommandNames(t *testing.T) {
	start, list := &cli.Command{Name: "start"}, &cli.Command{Name: "ls"}
	action := func(*cli.Context) error { return nil }
	commands := []*cli.Command{
		start,
		{Name: "users", Subcommands: []*cli.Command{{Name: "add"}, {Name: "app", Action: action, Subcommands: []*cli.Command{list}}}},
	}

	assert.Equal(t, []string{"start", "users add", "users app", "users app ls"}, CommandNames(commands, nil))
	assert.Equal(t, []string{"users add", "users app"}, CommandNames(commands, []*cli.Command{start, {Name: "add"}, list}))
}
