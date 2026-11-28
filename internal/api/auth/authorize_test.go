package auth_test

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"code.superseriousbusiness.org/gotosocial/internal/api/auth"
	"code.superseriousbusiness.org/gotosocial/internal/gtsmodel"
	"code.superseriousbusiness.org/gotosocial/internal/id"
	"code.superseriousbusiness.org/gotosocial/internal/oauth"
	"code.superseriousbusiness.org/gotosocial/internal/router"
	"code.superseriousbusiness.org/gotosocial/internal/util"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/memstore"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/suite"
)

type AuthAuthorizeTestSuite struct {
	AuthStandardTestSuite
}

type authorizeHandlerTestCase struct {
	description            string
	mutateUserAccount      func(*gtsmodel.User, *gtsmodel.Account) []string
	expectedStatusCode     int
	expectedLocationHeader string
}

func (suite *AuthAuthorizeTestSuite) TestAccountAuthorizeHandler() {
	tests := []authorizeHandlerTestCase{
		{
			description: "user has their email unconfirmed",
			mutateUserAccount: func(user *gtsmodel.User, account *gtsmodel.Account) []string {
				user.ConfirmedAt = time.Time{}
				return []string{"confirmed_at"}
			},
			expectedStatusCode:     http.StatusSeeOther,
			expectedLocationHeader: "/auth" + auth.AuthCheckYourEmailPath,
		},
		{
			description: "user has their email confirmed but is not approved",
			mutateUserAccount: func(user *gtsmodel.User, account *gtsmodel.Account) []string {
				user.ConfirmedAt = time.Now()
				user.Email = user.UnconfirmedEmail
				return []string{"confirmed_at", "email"}
			},
			expectedStatusCode:     http.StatusSeeOther,
			expectedLocationHeader: "/auth" + auth.AuthWaitForApprovalPath,
		},
		{
			description: "user has their email confirmed and is approved, but User entity has been disabled",
			mutateUserAccount: func(user *gtsmodel.User, account *gtsmodel.Account) []string {
				user.ConfirmedAt = time.Now()
				user.Email = user.UnconfirmedEmail
				user.Approved = util.Ptr(true)
				user.Disabled = util.Ptr(true)
				return []string{"confirmed_at", "email", "approved", "disabled"}
			},
			expectedStatusCode:     http.StatusSeeOther,
			expectedLocationHeader: "/auth" + auth.AuthAccountDisabledPath,
		},
		{
			description: "user has their email confirmed and is approved, but Account entity has been suspended",
			mutateUserAccount: func(user *gtsmodel.User, account *gtsmodel.Account) []string {
				user.ConfirmedAt = time.Now()
				user.Email = user.UnconfirmedEmail
				user.Approved = util.Ptr(true)
				user.Disabled = util.Ptr(false)
				account.SuspendedAt = time.Now()
				return []string{"confirmed_at", "email", "approved", "disabled"}
			},
			expectedStatusCode:     http.StatusSeeOther,
			expectedLocationHeader: "/auth" + auth.AuthAccountDisabledPath,
		},
	}

	doTest := func(testCase authorizeHandlerTestCase) {
		ctx, recorder := suite.newContext(http.MethodGet, auth.OauthAuthorizePath, nil, "")

		user := &gtsmodel.User{}
		account := &gtsmodel.Account{}

		*user = *suite.testUsers["unconfirmed_account"]
		*account = *suite.testAccounts["unconfirmed_account"]

		testSession := sessions.Default(ctx)
		testSession.Set(sessionUserID, user.ID)
		testSession.Set(sessionClientID, suite.testApplications["application_1"].ClientID)
		if err := testSession.Save(); err != nil {
			panic(fmt.Errorf("failed on case %s: %w", testCase.description, err))
		}

		columns := testCase.mutateUserAccount(user, account)

		testCase.description = fmt.Sprintf("%s, %t, %s", user.Email, *user.Disabled, account.SuspendedAt)

		err := suite.db.UpdateUser(suite.T().Context(), user, columns...)
		suite.NoError(err)
		err = suite.db.UpdateAccount(suite.T().Context(), account)
		suite.NoError(err)

		// call the handler
		suite.authModule.AuthorizeGETHandler(ctx)

		// 1. we should have a redirect
		suite.Equal(testCase.expectedStatusCode, recorder.Code, fmt.Sprintf("failed on case: %s", testCase.description))

		// 2. we should have a redirect to the check your email path, as this user has not confirmed their email yet.
		suite.Equal(testCase.expectedLocationHeader, recorder.Header().Get("Location"), fmt.Sprintf("failed on case: %s", testCase.description))
	}

	for _, testCase := range tests {
		doTest(testCase)
	}
}

func TestAccountUpdateTestSuite(t *testing.T) {
	suite.Run(t, new(AuthAuthorizeTestSuite))
}

func (suite *AuthAuthorizeTestSuite) TestPKCEAcrossSignInAndTokenExchange() {
	engine := gin.New()
	suite.Require().NoError(router.LoadTemplates(engine))
	engine.Use(sessions.Sessions("gotosocial-test", memstore.NewStore(make([]byte, 32))))
	suite.authModule.RouteAuth(engine.Group("/auth").Handle)
	suite.authModule.RouteOAuth(engine.Group("/oauth").Handle)

	app := suite.testApplications["application_1"]
	oobApp := *app
	oobApp.ID = id.NewULID()
	oobApp.ClientID = id.NewULID()
	oobApp.RedirectURIs = []string{oauth.OOBURI}
	suite.Require().NoError(suite.db.PutApplication(suite.T().Context(), &oobApp))
	verifier := strings.Repeat("a", 43)
	digest := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(digest[:])
	stateField := regexp.MustCompile(`name="authorization_state" value="([^"]+)"`)

	for _, tc := range []struct {
		name       string
		app        *gtsmodel.Application
		challenge  *string
		method     string
		verifier   *string
		authStatus int
		wantToken  bool
	}{
		{"matching verifier", app, &challenge, "S256", &verifier, http.StatusFound, true},
		{"matching verifier with OOB redirect", &oobApp, &challenge, "S256", &verifier, http.StatusFound, true},
		{"wrong verifier", app, &challenge, "S256", util.Ptr(strings.Repeat("b", 43)), http.StatusFound, false},
		{"missing verifier", app, &challenge, "S256", nil, http.StatusFound, false},
		{"legacy client", app, nil, "", nil, http.StatusFound, true},
		{"verifier without challenge", app, nil, "", &verifier, http.StatusFound, false},
		{"empty verifier", app, nil, "", util.Ptr(""), http.StatusFound, false},
		{"unsupported method", app, &challenge, "plain", nil, http.StatusUnauthorized, false},
		{"method without challenge", app, nil, "S256", nil, http.StatusBadRequest, false},
		{"empty challenge", app, util.Ptr(""), "", nil, http.StatusBadRequest, false},
	} {
		suite.Run(tc.name, func() {
			var cookies []*http.Cookie
			request := func(method, path string, form url.Values) *httptest.ResponseRecorder {
				req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
				req.Header.Set("accept", "*/*")
				if form != nil {
					req.Header.Set("content-type", "application/x-www-form-urlencoded")
				}
				for _, cookie := range cookies {
					req.AddCookie(cookie)
				}
				rec := httptest.NewRecorder()
				engine.ServeHTTP(rec, req)
				if nextCookies := rec.Result().Cookies(); len(nextCookies) != 0 {
					cookies = nextCookies
				}
				return rec
			}

			redirectURI := tc.app.RedirectURIs[0]
			query := url.Values{
				"client_id": {tc.app.ClientID}, "redirect_uri": {redirectURI},
				"response_type": {"code"}, "scope": {"read"},
			}
			if tc.challenge != nil {
				query.Set("code_challenge", *tc.challenge)
			}
			if tc.method != "" {
				query.Set("code_challenge_method", tc.method)
			}
			authPath := "/oauth" + auth.OauthAuthorizePath
			startPath := authPath + "?" + query.Encode()
			start := request(http.MethodGet, startPath, nil)
			if tc.authStatus == http.StatusBadRequest {
				suite.Equal(http.StatusBadRequest, start.Code)
				return
			}
			suite.Require().Equal(http.StatusSeeOther, start.Code)
			suite.Require().Equal("/auth"+auth.AuthSignInPath, start.Header().Get("Location"))
			loginForm := url.Values{
				"username": {suite.testUsers["local_account_1"].Email}, "password": {"password"},
			}
			login := request(http.MethodPost, start.Header().Get("Location"), loginForm)
			suite.Require().Equal(http.StatusFound, login.Code)
			suite.Require().Equal(authPath, login.Header().Get("Location"))
			readConsent := func() string {
				page := request(http.MethodGet, authPath, nil)
				suite.Require().Equal(http.StatusOK, page.Code)
				match := stateField.FindStringSubmatch(page.Body.String())
				suite.Require().Len(match, 2)
				return match[1]
			}
			consent := url.Values{"authorization_state": {readConsent()}}
			if tc.name == "matching verifier" {
				// A fresh request supersedes the previous consent page even
				// when the browser already has an authenticated session.
				restart := request(http.MethodGet, startPath, nil)
				suite.Require().Equal(http.StatusSeeOther, restart.Code)
				suite.Require().Equal(http.StatusFound, request(http.MethodPost, restart.Header().Get("Location"), loginForm).Code)
				stale := request(http.MethodPost, authPath, consent)
				suite.Equal(http.StatusBadRequest, stale.Code)
				suite.Empty(stale.Header().Get("Location"))
				consent.Set("authorization_state", readConsent())
			}
			authorize := request(http.MethodPost, authPath, consent)
			suite.Require().Equal(tc.authStatus, authorize.Code)
			if tc.authStatus != http.StatusFound {
				suite.Empty(authorize.Header().Get("Location"))
				return
			}

			callback, err := url.Parse(authorize.Header().Get("Location"))
			suite.Require().NoError(err)
			code := callback.Query().Get("code")
			suite.Require().NotEmpty(code)
			if redirectURI == oauth.OOBURI {
				suite.Require().Equal(http.StatusOK, request(http.MethodGet, callback.String(), nil).Code)
			}
			tokenForm := url.Values{
				"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURI},
				"client_id": {tc.app.ClientID}, "client_secret": {tc.app.ClientSecret},
			}
			if tc.verifier != nil {
				tokenForm.Set("code_verifier", *tc.verifier)
			}
			token := request(http.MethodPost, "/oauth"+auth.OauthTokenPath, tokenForm)
			if tc.wantToken {
				suite.Equal(http.StatusOK, token.Code, token.Body.String())
				suite.Contains(token.Body.String(), `"access_token":`)
			} else {
				suite.Equal(http.StatusBadRequest, token.Code)
				suite.NotContains(token.Body.String(), `"access_token":`)
			}
		})
	}
}

func (suite *AuthAuthorizeTestSuite) TestAuthorizationSessionFromBeforePKCEFixRequiresRestart() {
	body := url.Values{"authorization_state": {"old-state"}}.Encode()
	ctx, recorder := suite.newContext(http.MethodPost, "oauth/authorize", []byte(body), "application/x-www-form-urlencoded")
	session := sessions.Default(ctx)
	session.Set("userid", suite.testUsers["local_account_1"].ID)
	session.Set("response_type", "code")
	session.Set("client_id", suite.testApplications["application_1"].ClientID)
	session.Set("redirect_uri", "http://localhost:8080")
	session.Set("scope", "read")
	session.Set("internal_state", "old-state")
	suite.Require().NoError(session.Save())
	suite.authModule.AuthorizePOSTHandler(ctx)
	suite.Equal(http.StatusBadRequest, recorder.Code)
	suite.Empty(recorder.Header().Get("Location"))
}

// A password-only session must not issue an authorization code before 2FA.
func (suite *AuthAuthorizeTestSuite) TestAwaitingTwoFactorCannotAuthorize() {
	ctx, recorder := suite.newContext(http.MethodPost, "oauth/authorize", nil, "")
	session := sessions.Default(ctx)
	session.Set("userid_awaiting_2fa", suite.testUsers["local_account_1"].ID)
	session.Set("response_type", "code")
	session.Set("client_id", suite.testApplications["application_1"].ClientID)
	session.Set("redirect_uri", "https://localhost/callback")
	session.Set("scope", "read")
	suite.Require().NoError(session.Save())
	suite.authModule.AuthorizePOSTHandler(ctx)
	suite.Equal(http.StatusInternalServerError, recorder.Code)
	suite.Empty(recorder.Header().Get("Location"))
	suite.Nil(session.Get("userid_awaiting_2fa"))
}

func (suite *AuthAuthorizeTestSuite) TestAwaitingTwoFactorCannotReadOOBCode() {
	ctx, recorder := suite.newContext(http.MethodGet, "oauth/oob?code=secret-code", nil, "")
	session := sessions.Default(ctx)
	session.Set("userid_awaiting_2fa", suite.testUsers["local_account_1"].ID)
	session.Set("scope", "read")
	suite.Require().NoError(session.Save())
	suite.authModule.OOBTokenGETHandler(ctx)
	suite.Equal(http.StatusInternalServerError, recorder.Code)
	suite.NotContains(recorder.Body.String(), "secret-code")
	suite.Nil(session.Get("userid_awaiting_2fa"))
}
