package hub

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1" //nolint:gosec // retained for legacy key derivation check
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v2"

	"github.com/photoprism/photoprism/internal/service/hub/places"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	httpclient "github.com/photoprism/photoprism/pkg/http/client"
	"github.com/photoprism/photoprism/pkg/http/header"
)

// Status represents the hub registration state.
type Status string

const (
	// StatusUnknown indicates an undefined state.
	StatusUnknown Status = ""
	// StatusNew indicates a node has not registered yet.
	StatusNew Status = "unregistered"
	// StatusCommunity indicates Community Edition status.
	StatusCommunity Status = "ce"
)

// Config stores the encrypted Hub session and surface credentials used for maps and geodata requests.
type Config struct {
	Version   string     `json:"version" yaml:"-"`
	FileName  string     `json:"-" yaml:"-"`
	Key       string     `json:"key" yaml:"Key"`
	Secret    string     `json:"secret" yaml:"Secret"` //nolint:gosec // G117: Hub secret persisted in hub.yml.
	Session   string     `json:"session" yaml:"Session"`
	session   *Session   `yaml:"-"`
	sessionMu sync.Mutex `yaml:"-"`
	Status    Status     `json:"status" yaml:"Status"`
	Serial    string     `json:"serial" yaml:"Serial"`
	Env       string     `json:"-" yaml:"-"`
	Runtime   string     `json:"-" yaml:"-"`
	UserAgent string     `json:"-" yaml:"-"`
	PartnerID string     `json:"-" yaml:"-"`
}

// NewConfig constructs a Hub configuration with the supplied version metadata and defaults for dynamic values.
func NewConfig(version, fileName, serial, env, userAgent, partnerId string) *Config {
	return &Config{
		Version:   version,
		FileName:  fileName,
		Key:       "",
		Secret:    "",
		Session:   "",
		Status:    "",
		Serial:    serial,
		Env:       env,
		UserAgent: userAgent,
		PartnerID: partnerId,
	}
}

// MapKey returns the decrypted maps API key by decoding the cached session when available.
func (c *Config) MapKey() string {
	if sess, err := c.DecodeSession(true); err != nil {
		return ""
	} else {
		return sess.MapKey
	}
}

// Tier returns the numeric membership tier from the decoded session; zero indicates none.
func (c *Config) Tier() int {
	if sess, err := c.DecodeSession(true); err != nil {
		return 0
	} else {
		return sess.Tier
	}
}

// Membership returns the membership level as string.
func (c *Config) Membership() string {
	if !c.Sponsor() {
		return string(StatusCommunity)
	}

	return string(c.Status)
}

// Customer returns the customer name.
func (c *Config) Customer() string {
	if sess, err := c.DecodeSession(true); err != nil {
		return ""
	} else {
		return sess.Customer
	}
}

// Propagate publishes the current credentials to dependent packages (e.g. places search).
func (c *Config) Propagate() {
	places.Key = c.Key
	places.Secret = c.Secret
}

// Sponsor reports if you support the project.
func (c *Config) Sponsor() bool {
	switch c.Status {
	case StatusUnknown, StatusNew, StatusCommunity:
		return false
	}

	return len(c.Session) > 0 && len(c.MapKey()) > 0
}

// Sanitize verifies and sanitizes backend api credentials.
func (c *Config) Sanitize() {
	c.Key = strings.ToLower(c.Key)

	if c.Secret != "" {
		if c.Key != fmt.Sprintf("%x", sha1.Sum([]byte(c.Secret))) { //nolint:gosec // legacy SHA1 comparison
			c.Key = ""
			c.Secret = ""
			c.Session = ""
			c.Status = ""
		}
	}
}

// DecodeSession decodes backend api session data.
func (c *Config) DecodeSession(cached bool) (Session, error) {
	c.sessionMu.Lock()
	defer c.sessionMu.Unlock()

	c.Sanitize()

	// No session?
	if c.Session == "" {
		c.session = nil
		return Session{}, fmt.Errorf("empty session")
	}

	if cached && c.session != nil {
		// Return cached session.
		return *c.session, nil
	} else {
		// Clear session cache.
		c.session = nil
	}

	result := Session{}

	s, err := hex.DecodeString(c.Session)

	if err != nil {
		return result, err
	}

	hash := sha256.New()

	if _, hashErr := hash.Write([]byte(c.Secret)); hashErr != nil {
		return result, hashErr
	}

	var b []byte

	block, err := aes.NewCipher(hash.Sum(b))

	if err != nil {
		return result, err
	}

	iv := s[:aes.BlockSize]

	plaintext := make([]byte, len(s))

	stream := cipher.NewCTR(block, iv)
	stream.XORKeyStream(plaintext, s[aes.BlockSize:])

	plaintext = bytes.Trim(plaintext, "\x00")

	if jsonErr := json.Unmarshal(plaintext, &result); jsonErr != nil {
		return result, jsonErr
	}

	// Cache session.
	c.session = &result

	return result, nil
}

// Update renews backend api credentials without a token.
func (c *Config) Update() error {
	return c.ReSync("")
}

// ReSync renews backend api credentials with an optional token.
func (c *Config) ReSync(token string) (err error) {
	mutex.Lock()
	defer mutex.Unlock()

	// Clear session.
	c.session = nil

	// Make sure storage folder exists.
	if err = fs.MkdirAll(filepath.Dir(c.FileName)); err != nil {
		return err
	}

	c.Sanitize()

	// Create new http.Client instance.
	//
	// NOTE: Timeout specifies a time limit for requests made by
	// this Client. The timeout includes connection time, any
	// redirects, and reading the response body. The timer remains
	// running after Get, Head, Post, or Do return and will
	// interrupt reading of the Response.Body.
	client := &http.Client{Timeout: 60 * time.Second}

	endpointUrl := GetServiceURL(c.Key)

	// Return if no endpoint URL is set.
	if endpointUrl == "" {
		log.Debugf("config: unable to obtain key for maps and places (service disabled)")
		return nil
	} else if err = ValidateServiceURL(endpointUrl); err != nil {
		return requestError(err)
	}

	var method string
	var req *http.Request

	if c.Key == "" {
		method = http.MethodPost
		log.Tracef("config: requesting new key for maps and places")
	} else {
		method = http.MethodPut
		log.Tracef("config: requesting key for maps and places")
	}

	// Create JSON request.
	var j []byte

	if j, err = json.Marshal(NewRequest(c.Version, c.Serial, c.Env, c.Runtime, c.PartnerID, token)); err != nil { //nolint:gosec // G117: request carries the token by design
		return err
	} else if req, err = http.NewRequest(method, endpointUrl, bytes.NewReader(j)); err != nil {
		return requestError(err)
	}

	// Set user agent.
	if c.UserAgent != "" {
		req.Header.Set(header.UserAgent, c.UserAgent)
	} else {
		req.Header.Set(header.UserAgent, "PhotoPrism/Test")
	}

	// Add Content-Type header.
	req.Header.Add(header.ContentType, header.ContentTypeJson)

	var r *http.Response

	// Send request.
	for range 3 {
		// #nosec G704 endpointUrl is validated with ValidateServiceURL.
		r, err = client.Do(req)

		if err == nil {
			break
		}
	}

	// Ok?
	if err != nil {
		return requestError(err)
	}

	defer httpclient.DrainAndClose(r)

	if r.StatusCode >= 400 {
		err = fmt.Errorf("failed to request key from %s (error %d)", GetServiceHost(), r.StatusCode)
		return err
	}

	// Decode JSON response.
	err = json.NewDecoder(r.Body).Decode(c)

	if err != nil {
		return err
	}

	return nil
}

// Load backend api credentials from a YAML file.
func (c *Config) Load() error {
	if !fs.FileExists(c.FileName) {
		return fmt.Errorf("%s not found", clean.Log(c.FileName))
	}

	mutex.Lock()
	defer mutex.Unlock()

	yamlConfig, err := os.ReadFile(c.FileName)

	if err != nil {
		return err
	}

	if err = yaml.Unmarshal(yamlConfig, c); err != nil {
		return err
	}

	c.Sanitize()
	c.Propagate()

	var sess Session

	if sess, err = c.DecodeSession(false); err != nil {
		return err
	} else if sess.Expired() {
		return errors.New("session expired")
	}

	return nil
}

// Save backend api credentials to a YAML file.
func (c *Config) Save() error {
	mutex.Lock()
	defer mutex.Unlock()

	c.Sanitize()

	data, err := yaml.Marshal(c) //nolint:gosec // G117: config file stores the secret by design

	if err != nil {
		return err
	}

	c.Propagate()

	if err = fs.MkdirAll(filepath.Dir(c.FileName)); err != nil {
		return err
	}

	if err = fs.WriteFile(c.FileName, data, fs.ModeConfigFile); err != nil {
		return err
	}

	c.Propagate()

	return nil
}
