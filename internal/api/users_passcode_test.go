package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pquerna/otp/totp"
	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/dummy"
)

func TestCreateUserPasscode(t *testing.T) {
	t.Run("PublicMode", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CreateUserPasscode(router)
		r := PerformRequest(app, "POST", "/api/v1/users/uqxc08w3d0ej2283/passcode")
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("Unauthorized", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		CreateUserPasscode(router)

		r := PerformRequest(app, "POST", "/api/v1/users/uqxc08w3d0ej2283/passcode")
		assert.Equal(t, http.StatusUnauthorized, r.Code)
	})
	t.Run("UsersDontMatch", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		CreateUserPasscode(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")

		f := form.Passcode{
			Type:     "totp",
			Password: "Alice123!",
			Code:     "",
		}
		if pcStr, err := json.Marshal(f); err != nil { //nolint:gosec // test marshals a form with a password field to build the request body
			log.Fatal(err)
		} else {
			r := AuthenticatedRequestWithBody(app, "POST", "/api/v1/users/uqxc08w3d0ej2283/passcode", string(pcStr), sessId)
			assert.Equal(t, http.StatusForbidden, r.Code)
		}
	})
	t.Run("AliceUnsupportedType", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		CreateUserPasscode(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")

		f := form.Passcode{
			Type:     "xxx",
			Password: "abcdef",
			Code:     "",
		}
		if pcStr, err := json.Marshal(f); err != nil { //nolint:gosec // test marshals a form with a password field to build the request body
			log.Fatal(err)
		} else {
			r := AuthenticatedRequestWithBody(app, "POST", "/api/v1/users/uqxetse3cy5eo9z2/passcode", string(pcStr), sessId)
			assert.Equal(t, http.StatusBadRequest, r.Code)
		}
	})
	t.Run("AliceInvalidPassword", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		CreateUserPasscode(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")

		f := form.Passcode{
			Type:     "totp",
			Password: "wrong",
			Code:     "",
		}
		if pcStr, err := json.Marshal(f); err != nil { //nolint:gosec // test marshals a form with a password field to build the request body
			log.Fatal(err)
		} else {
			r := AuthenticatedRequestWithBody(app, "POST", "/api/v1/users/uqxetse3cy5eo9z2/passcode", string(pcStr), sessId)
			assert.Equal(t, http.StatusForbidden, r.Code)
		}
	})
	t.Run("RequestTooLarge", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		CreateUserPasscode(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")

		body := `{"Type":"totp","Password":"` + strings.Repeat("a", int(MaxAuthRequestBytes)) + `"}`
		r := AuthenticatedRequestWithBody(app, "POST", "/api/v1/users/uqxetse3cy5eo9z2/passcode", body, sessId)

		assert.Equal(t, http.StatusRequestEntityTooLarge, r.Code)
	})
	t.Run("InvalidRequestBody", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)
		CreateUserPasscode(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")

		r := AuthenticatedRequestWithBody(app, "POST", "/api/v1/users/uqxetse3cy5eo9z2/passcode", `{"Type":`, sessId)

		assert.Equal(t, http.StatusBadRequest, r.Code)
		assert.Equal(t, "unexpected EOF", gjson.Get(r.Body.String(), "details").String())
	})
	t.Run("AliceSuccess", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		CreateUserPasscode(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		testentity.CleanupTestSaveUsers(t, "alice")
		testentity.CleanupTestSavePasscodes(t, "alice")

		f := form.Passcode{
			Type:     "totp",
			Password: "Alice123!",
			Code:     "",
		}
		if pcStr, err := json.Marshal(f); err != nil { //nolint:gosec // test marshals a form with a password field to build the request body
			log.Fatal(err)
		} else {
			r := AuthenticatedRequestWithBody(app, "POST", "/api/v1/users/uqxetse3cy5eo9z2/passcode", string(pcStr), sessId)
			assert.Equal(t, http.StatusCreated, r.Code)
			assert.Equal(t, "/api/v1/users/uqxetse3cy5eo9z2/passcode", r.Header().Get("Location"))
		}
	})
}

func TestConfirmUserPasscode(t *testing.T) {
	t.Run("PublicMode", func(t *testing.T) {
		app, router, _ := NewApiTest()
		ConfirmUserPasscode(router)
		r := PerformRequest(app, "POST", "/api/v1/users/uqxc08w3d0ej2283/passcode/confirm")
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("AlicePasscodeTooShort", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		ConfirmUserPasscode(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")

		f := form.Passcode{
			Type:     "totp",
			Password: "Alice123!",
			Code:     "123",
		}
		if pcStr, err := json.Marshal(f); err != nil { //nolint:gosec // test marshals a form with a password field to build the request body
			log.Fatal(err)
		} else {
			r := AuthenticatedRequestWithBody(app, "POST", "/api/v1/users/uqxetse3cy5eo9z2/passcode/confirm", string(pcStr), sessId)
			assert.Equal(t, http.StatusForbidden, r.Code)
		}
	})
	t.Run("AliceInvalidPassCode", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		ConfirmUserPasscode(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		testentity.CleanupTestSaveUsers(t, "alice")

		f := form.Passcode{
			Type:     "totp",
			Password: "Alice123!",
			Code:     "123456",
		}
		if pcStr, err := json.Marshal(f); err != nil { //nolint:gosec // test marshals a form with a password field to build the request body
			log.Fatal(err)
		} else {
			r := AuthenticatedRequestWithBody(app, "POST", "/api/v1/users/uqxetse3cy5eo9z2/passcode/confirm", string(pcStr), sessId)
			assert.Equal(t, http.StatusForbidden, r.Code)
		}
	})
}

func TestActivateUserPasscode(t *testing.T) {
	t.Run("UsersDontMatch", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		ActivateUserPasscode(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		testentity.CleanupTestSaveUsers(t, "alice")

		f := form.Passcode{
			Type:     "totp",
			Password: "Alice123!",
			Code:     "",
		}
		if pcStr, err := json.Marshal(f); err != nil { //nolint:gosec // test marshals a form with a password field to build the request body
			log.Fatal(err)
		} else {
			r := AuthenticatedRequestWithBody(app, "POST", "/api/v1/users/uqxc08w3d0ej2283/passcode/activate", string(pcStr), sessId)
			assert.Equal(t, http.StatusForbidden, r.Code)
		}
	})
	t.Run("InvalidPasscode", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		ActivateUserPasscode(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		testentity.CleanupTestSaveUsers(t, "alice")

		f := form.Passcode{
			Type:     "totp",
			Password: "Alice123!",
			Code:     "",
		}
		if pcStr, err := json.Marshal(f); err != nil { //nolint:gosec // test marshals a form with a password field to build the request body
			log.Fatal(err)
		} else {
			r := AuthenticatedRequestWithBody(app, "POST", "/api/v1/users/uqxetse3cy5eo9z2/passcode/activate", string(pcStr), sessId)
			assert.Equal(t, http.StatusForbidden, r.Code)
		}
	})
}

func TestDeactivateUserPasscode(t *testing.T) {
	t.Run("Unauthorized", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		DeactivateUserPasscode(router)

		r := PerformRequest(app, "POST", "/api/v1/users/uqxc08w3d0ej2283/passcode/deactivate")
		assert.Equal(t, http.StatusUnauthorized, r.Code)
	})
	t.Run("AliceInvalidPassword", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		DeactivateUserPasscode(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		testentity.CleanupTestSaveUsers(t, "alice")

		f := form.Passcode{
			Type:     "totp",
			Password: "wrong",
			Code:     "",
		}
		if pcStr, err := json.Marshal(f); err != nil { //nolint:gosec // test marshals a form with a password field to build the request body
			log.Fatal(err)
		} else {
			r := AuthenticatedRequestWithBody(app, "POST", "/api/v1/users/uqxetse3cy5eo9z2/passcode/deactivate", string(pcStr), sessId)
			assert.Equal(t, http.StatusForbidden, r.Code)
		}
	})
}

func TestUserPasscode(t *testing.T) {
	// create
	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	CreateUserPasscode(router)
	sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
	testentity.CleanupTestSaveUsers(t, "alice")
	testentity.CleanupTestSaveSessions(t, "alice")
	testentity.CleanupTestSavePasscodes(t, "alice")

	f0 := form.Passcode{
		Type:     "totp",
		Password: "Alice123!",
		Code:     "",
	}

	pcStr, err := json.Marshal(f0) //nolint:gosec // test marshals a form with a password field to build the request body

	if err != nil {
		t.Fatalf("marshal passcode: %v", err)
	}

	r := AuthenticatedRequestWithBody(app, "POST", "/api/v1/users/uqxetse3cy5eo9z2/passcode", string(pcStr), sessId)
	assert.Equal(t, http.StatusCreated, r.Code)

	secret := gjson.Get(r.Body.String(), "Secret").String()
	activatedAt := gjson.Get(r.Body.String(), "ActivatedAt").String()
	verifiedAt := gjson.Get(r.Body.String(), "VerifiedAt").String()

	assert.Empty(t, activatedAt)
	assert.Empty(t, verifiedAt)

	code, err := totp.GenerateCode(secret, time.Now())

	// confirm
	ConfirmUserPasscode(router)

	if err != nil {
		t.Fatalf("generate totp code: %v", err)
	}

	f := form.Passcode{
		Type:     "totp",
		Password: "Alice123!",
		Code:     code,
	}

	pcStr, err = json.Marshal(f) //nolint:gosec // test marshals a form with a password field to build the request body

	if err != nil {
		t.Fatalf("marshal passcode confirm: %v", err)
	}

	r = AuthenticatedRequestWithBody(app, "POST", "/api/v1/users/uqxetse3cy5eo9z2/passcode/confirm", string(pcStr), sessId)
	assert.Equal(t, http.StatusOK, r.Code)

	activatedAt = gjson.Get(r.Body.String(), "ActivatedAt").String()
	verifiedAt = gjson.Get(r.Body.String(), "VerifiedAt").String()

	assert.Empty(t, activatedAt)
	assert.NotEmpty(t, verifiedAt)

	// activate
	ActivateUserPasscode(router)

	r = AuthenticatedRequestWithBody(app, "POST", "/api/v1/users/uqxetse3cy5eo9z2/passcode/activate", string(pcStr), sessId)
	assert.Equal(t, http.StatusOK, r.Code)

	activatedAt = gjson.Get(r.Body.String(), "ActivatedAt").String()
	verifiedAt = gjson.Get(r.Body.String(), "VerifiedAt").String()

	assert.NotEmpty(t, activatedAt)
	assert.NotEmpty(t, verifiedAt)

	// deactivate
	DeactivateUserPasscode(router)

	r = AuthenticatedRequestWithBody(app, "POST", "/api/v1/users/uqxetse3cy5eo9z2/passcode/deactivate", string(pcStr), sessId)
	assert.Equal(t, http.StatusOK, r.Code)
}

func TestCheckUserPasscodePassword(t *testing.T) {
	user := &entity.User{UserUID: "uqxc08w3d0ej2283", UserName: "jane", AuthProvider: authn.ProviderLDAP.String()}
	other := &entity.User{UserUID: "uqxqg7i1kperxvu7", UserName: "jane", AuthProvider: authn.ProviderLDAP.String()}

	stubAuth := func(t *testing.T, found *entity.User, method authn.MethodType, err error) {
		auth := entity.Auth
		t.Cleanup(func() { entity.Auth = auth })
		entity.Auth = func(frm form.Login, s *entity.Session, c *gin.Context) (*entity.User, authn.ProviderType, authn.MethodType, error) {
			return found, authn.ProviderLDAP, method, err
		}
	}

	c, _ := gin.CreateTestContext(httptest.NewRecorder())

	t.Run("PasscodeRequired", func(t *testing.T) {
		stubAuth(t, user, authn.Method2FA, authn.ErrPasscodeRequired)
		code, _, err := checkUserPasscodePassword(c, user, "photoprism")
		assert.NoError(t, err)
		assert.Equal(t, http.StatusOK, code)
	})
	t.Run("PasscodeRequiredOtherAccount", func(t *testing.T) {
		stubAuth(t, other, authn.Method2FA, authn.ErrPasscodeRequired)
		code, _, err := checkUserPasscodePassword(c, user, "photoprism")
		assert.ErrorIs(t, err, authn.ErrUserDoesNotMatch)
		assert.Equal(t, http.StatusForbidden, code)
	})
	t.Run("PasscodeRequiredNoAccount", func(t *testing.T) {
		stubAuth(t, nil, authn.Method2FA, authn.ErrPasscodeRequired)
		code, _, err := checkUserPasscodePassword(c, user, "photoprism")
		assert.ErrorIs(t, err, authn.ErrAccountNotFound)
		assert.Equal(t, http.StatusForbidden, code)
	})
	t.Run("OtherAccount", func(t *testing.T) {
		stubAuth(t, other, authn.MethodDefault, nil)
		code, _, err := checkUserPasscodePassword(c, user, "photoprism")
		assert.ErrorIs(t, err, authn.ErrUserDoesNotMatch)
		assert.Equal(t, http.StatusForbidden, code)
	})
	t.Run("InvalidPassword", func(t *testing.T) {
		stubAuth(t, user, authn.MethodDefault, authn.ErrInvalidPassword)
		code, _, err := checkUserPasscodePassword(c, user, "wrong")
		assert.ErrorIs(t, err, authn.ErrInvalidPassword)
		assert.Equal(t, http.StatusForbidden, code)
	})
	t.Run("RefusedSignInCheck", func(t *testing.T) {
		// The generic refusal of entity.Auth, e.g. for a wrong password of a default or LDAP account.
		stubAuth(t, user, authn.MethodUndefined, authn.ErrInvalidCredentials)
		code, _, err := checkUserPasscodePassword(c, user, "wrong")
		assert.ErrorIs(t, err, authn.ErrInvalidCredentials)
		assert.Equal(t, http.StatusForbidden, code)
	})
	t.Run("Verified", func(t *testing.T) {
		stubAuth(t, user, authn.MethodDefault, nil)
		code, _, err := checkUserPasscodePassword(c, user, "photoprism")
		assert.NoError(t, err)
		assert.Equal(t, http.StatusOK, code)
	})
}

func TestConfirmUserPasscodePassword(t *testing.T) {
	user := &entity.User{UserUID: "uqxc08w3d0ej2283", UserName: "jane", AuthProvider: authn.ProviderLDAP.String()}
	s := entity.NewSession(0, 0)

	// confirm runs the check with the stubbed sign-in result and returns its result, status, system and audit lines.
	confirm := func(t *testing.T, authErr error, auditEnabled bool) (bool, int, []string, []string) {
		t.Helper()
		auth := entity.Auth
		t.Cleanup(func() { entity.Auth = auth })
		entity.Auth = func(frm form.Login, s *entity.Session, c *gin.Context) (*entity.User, authn.ProviderType, authn.MethodType, error) {
			return user, authn.ProviderLDAP, authn.MethodDefault, authErr
		}

		origAudit, origSystem := event.AuditLog, event.SystemLog
		logger, hook := test.NewNullLogger()
		logger.SetLevel(logrus.InfoLevel)
		auditLogger, auditHook := test.NewNullLogger()
		auditLogger.SetLevel(logrus.InfoLevel)
		event.AuditLog, event.SystemLog = dummy.NewLogger(), logger
		if auditEnabled {
			event.AuditLog = auditLogger
		}
		t.Cleanup(func() { event.AuditLog, event.SystemLog = origAudit, origSystem })

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		ok := confirmUserPasscodePassword(c, s, user, "password", authn.ErrPasscodeGenerateFailed)

		var lines, auditLines []string
		for _, e := range hook.AllEntries() {
			lines = append(lines, e.Message)
		}
		for _, e := range auditHook.AllEntries() {
			auditLines = append(auditLines, e.Message)
		}

		return ok, w.Code, lines, auditLines
	}

	t.Run("Confirmed", func(t *testing.T) {
		ok, _, lines, auditLines := confirm(t, nil, true)
		assert.True(t, ok)
		assert.Empty(t, lines)
		assert.Empty(t, auditLines)
	})
	t.Run("WrongPassword", func(t *testing.T) {
		ok, code, lines, _ := confirm(t, authn.ErrInvalidCredentials, false)
		assert.False(t, ok)
		assert.Equal(t, http.StatusForbidden, code)
		require.Len(t, lines, 1)
		assert.True(t, strings.HasSuffix(lines[0], " › session "+s.RefID+" › confirm password as 'jane' › invalid credentials"), lines[0])
	})
	t.Run("OtherError", func(t *testing.T) {
		// Other refusals are audited with the failure the caller names.
		ok, code, lines, auditLines := confirm(t, i18n.Error(i18n.ErrUnexpected), true)
		assert.False(t, ok)
		assert.Equal(t, http.StatusForbidden, code)
		assert.Empty(t, lines)
		require.Len(t, auditLines, 1)
		assert.Contains(t, auditLines[0], " › session "+s.RefID+" › users › 'jane' › "+authn.ErrPasscodeGenerateFailed.Error()+" › ")
	})
}
