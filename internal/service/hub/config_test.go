package hub

import (
	"fmt"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfig_MapKey(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		c := NewConfig("test", "testdata/new.yml", "zqkunt22r0bewti9", "test", "PhotoPrism/Test", "test")
		assert.Equal(t, "", c.MapKey())
	})
}

func TestConfig_Sponsor(t *testing.T) {
	t.Run("Status", func(t *testing.T) {
		c := NewConfig("test", "testdata/new.yml", "zr58wrg19i8jfjam", "test", "PhotoPrism/Test", "test")
		c.Key = "0e159b773c6fb779c3bf6c8ba6e322abf559dbaf"
		c.Secret = "23f0024975bd65ade06edcc8191f7fcc"
		assert.False(t, c.Sponsor())
		c.Status = "sponsor"
		assert.False(t, c.Sponsor())
		c.Session = "bde6d0cf514e5456591de5ae09d981056eb88dccf71ba268974bf2cc7b028545e7641c1dfbaa716e4d13f8b0e0d1863e64c16e1f0ac551fc85e1171a87cbda6608cbe330de9e0d5f5b0e14ff61f2ff08fee369"
		assert.True(t, c.Sponsor())
		c.Status = ""
		assert.False(t, c.Sponsor())
		c.Session = ""
	})
}

func TestConfig_ReSync_CloseResponse(t *testing.T) {
	for name, status := range map[string]int{"Success": http.StatusOK, "Redirect": http.StatusTemporaryRedirect, "NotFound": http.StatusNotFound, "ServerError": http.StatusInternalServerError} {
		t.Run(name, func(t *testing.T) {
			conns := newConnCountServer(t, status, `{"session":""}`)
			c := NewConfig("test", filepath.Join(t.TempDir(), "hub.yml"), "zqkunt22r0bewti9", "test", "PhotoPrism/Test", "test")

			for range 2 {
				err := c.ReSync("")

				if status < 300 {
					require.NoError(t, err)
				} else {
					require.Error(t, err)
					assert.ErrorContains(t, err, fmt.Sprintf("(error %d)", status))
				}
			}

			assert.Equal(t, int32(1), conns.Load())
		})
	}
}

func TestConfig_ReSync_Redirect(t *testing.T) {
	hits := newRedirectServer(t)
	c := NewConfig("test", filepath.Join(t.TempDir(), "hub.yml"), "zqkunt22r0bewti9", "test", "PhotoPrism/Test", "test")

	err := c.ReSync("")
	require.Error(t, err)
	assert.ErrorContains(t, err, fmt.Sprintf("(error %d)", http.StatusTemporaryRedirect))
	assert.Equal(t, int32(0), hits.Load())
}

func TestConfig_ReSync_SentOnce(t *testing.T) {
	for name, key := range map[string]string{"Post": "", "Put": "f60f5b25d59c397989e3cd374f81cdd7710a4fca"} {
		t.Run(name, func(t *testing.T) {
			flaky := newFlakyServer(t, requestAttempts)
			c := NewConfig("test", filepath.Join(t.TempDir(), "hub.yml"), "zqkunt22r0bewti9", "test", "PhotoPrism/Test", "test")
			c.Key = key

			err := c.ReSync("token")
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "ContentLength")

			bodies := flaky.Bodies()
			require.Len(t, bodies, 1)
			assert.Contains(t, bodies[0], `"ApiToken":"token"`)
		})
	}
}
