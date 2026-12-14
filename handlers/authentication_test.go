package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	core_v1 "k8s.io/api/core/v1"
	meta_v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/clientcmd/api"

	"github.com/kiali/kiali/cache"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/handlers/authentication"
	"github.com/kiali/kiali/istio"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/kubernetes/kubetest"
	"github.com/kiali/kiali/util"
)

// TestStrategyTokenAuthentication checks that a user with no active
// session is logged in successfully
func TestStrategyTokenAuthentication(t *testing.T) {
	require := require.New(t)
	rand.New(rand.NewSource(time.Now().UnixNano()))
	cfg := config.NewConfig()
	cfg.Auth.Strategy = config.AuthStrategyToken
	cfg.LoginToken.SigningKey = config.Credential(util.RandomString(16))
	config.Set(cfg)

	k8s := kubetest.NewFakeK8sClient(&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "tutorial"}})
	k8s.OpenShift = true
	mockClientFactory := kubetest.NewK8SClientFactoryMock(k8s)
	cache := cache.NewTestingCacheWithFactory(t, mockClientFactory, *cfg)
	discovery := istio.NewDiscovery(kubernetes.ConvertFromUserClients(mockClientFactory.Clients), cache, cfg)

	authController, err := authentication.NewTokenAuthController(mockClientFactory, cache, cfg, discovery)
	require.NoError(err)

	clockTime := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	util.Clock = util.ClockMock{Time: clockTime}

	// Create request
	form := url.Values{}
	form.Add("token", "foo")
	request := httptest.NewRequest("POST", "http://kiali/api/authenticate", nil)
	request.PostForm = form

	responseRecorder := httptest.NewRecorder()
	Authenticate(cfg, authController)(responseRecorder, request)
	response := responseRecorder.Result()

	assert.Equal(t, http.StatusOK, response.StatusCode)
	assert.Len(t, response.Cookies(), 1)

	cookie := response.Cookies()[0]
	assert.Equal(t, authentication.SessionCookieName, cookie.Name)
	assert.True(t, cookie.HttpOnly)
	assert.NotEmpty(t, cookie.Value)
	assert.Equal(t, clockTime.Add(time.Second*time.Duration(cfg.LoginToken.ExpirationSeconds)), cookie.Expires)
}

// TestStrategyTokenFails checks that a login attempt is
// rejected if user provides wrong credentials
func TestStrategyTokenFails(t *testing.T) {
	require := require.New(t)
	cfg := config.NewConfig()
	cfg.Auth.Strategy = config.AuthStrategyToken
	cfg.LoginToken.SigningKey = config.Credential(util.RandomString(16))
	config.Set(cfg)

	k8s := kubetest.NewFakeK8sClient(&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "tutorial"}})
	k8s.OpenShift = true
	rejectClient := &rejectClient{k8s}
	mockClientFactory := kubetest.NewK8SClientFactoryMock(rejectClient)
	cache := cache.NewTestingCacheWithFactory(t, mockClientFactory, *cfg)
	discovery := istio.NewDiscovery(kubernetes.ConvertFromUserClients(mockClientFactory.Clients), cache, cfg)

	authController, err := authentication.NewTokenAuthController(mockClientFactory, cache, cfg, discovery)
	require.NoError(err)
	// Send a request
	form := url.Values{}
	form.Add("token", "dummy")
	request := httptest.NewRequest("POST", "http://kiali/api/authenticate", nil)
	request.PostForm = form

	responseRecorder := httptest.NewRecorder()
	Authenticate(cfg, authController)(responseRecorder, request)
	response := responseRecorder.Result()

	assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
	assert.Len(t, response.Cookies(), 0)
}

// TestLogoutWhenNoSession checks that the Logout handler
// returns a blank response with no cookies being set when the
// user is not logged in.
func TestLogoutWhenNoSession(t *testing.T) {
	require := require.New(t)
	request := httptest.NewRequest("GET", "http://kiali/api/logout", nil)
	responseRecorder := httptest.NewRecorder()

	conf := config.NewConfig()
	conf.LoginToken.SigningKey = config.Credential(util.RandomString(16))
	k8s := kubetest.NewFakeK8sClient()
	mockClientFactory := kubetest.NewK8SClientFactoryMock(k8s)
	cache := cache.NewTestingCacheWithFactory(t, mockClientFactory, *conf)
	discovery := istio.NewDiscovery(kubernetes.ConvertFromUserClients(mockClientFactory.Clients), cache, conf)
	authController, err := authentication.NewTokenAuthController(mockClientFactory, cache, conf, discovery)
	require.NoError(err)

	Logout(conf, authController)(responseRecorder, request)

	response := responseRecorder.Result()
	assert.Equal(t, http.StatusNoContent, response.StatusCode)
	assert.Zero(t, len(response.Cookies()))
}

// TestLogout checks that the Logout handler
// sets a blank cookie to terminate the user's session
func TestLogout(t *testing.T) {
	require := require.New(t)
	clockTime := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	util.Clock = util.ClockMock{Time: clockTime}

	request := httptest.NewRequest("GET", "http://kiali/api/logout", nil)
	request.AddCookie(&http.Cookie{
		Name:  authentication.SessionCookieName,
		Value: "foo",
	})

	conf := config.NewConfig()
	conf.LoginToken.SigningKey = config.Credential(util.RandomString(16))
	k8s := kubetest.NewFakeK8sClient()
	mockClientFactory := kubetest.NewK8SClientFactoryMock(k8s)
	cache := cache.NewTestingCacheWithFactory(t, mockClientFactory, *conf)
	discovery := istio.NewDiscovery(kubernetes.ConvertFromUserClients(mockClientFactory.Clients), cache, conf)
	authController, err := authentication.NewTokenAuthController(mockClientFactory, cache, conf, discovery)
	require.NoError(err)

	responseRecorder := httptest.NewRecorder()
	Logout(conf, authController)(responseRecorder, request)

	response := responseRecorder.Result()
	assert.Equal(t, http.StatusNoContent, response.StatusCode)
	require.Equal(1, len(response.Cookies()))

	cookie := response.Cookies()[0]
	assert.Equal(t, authentication.SessionCookieName, cookie.Name)
	assert.True(t, cookie.HttpOnly)
	// assert.Equal(t,, http.SameSiteStrictMode, cookie.SameSite) ** Commented out because unsupported in go < 1.11

	assert.Equal(t, "", cookie.Value)
	assert.True(t, cookie.Expires.Before(clockTime))
}

// TestStrategyHeaderOidcAuthentication checks that a user with no active
// session is logged in successfully with an OIDC header
func TestStrategyHeaderOidcAuthentication(t *testing.T) {
	require := require.New(t)
	rand.New(rand.NewSource(time.Now().UnixNano()))
	cfg := config.NewConfig()
	cfg.Auth.Strategy = config.AuthStrategyHeader
	cfg.LoginToken.SigningKey = config.Credential(util.RandomString(16))
	config.Set(cfg)

	clockTime := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	util.Clock = util.ClockMock{Time: clockTime}

	k8s := kubetest.NewFakeK8sClient(&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "tutorial"}})
	k8s.OpenShift = true
	authController, err := authentication.NewHeaderAuthController(cfg, k8s)
	require.NoError(err)

	// OIDC Token
	oidcToken := "eyJraWQiOiJDPU15Q291bnRyeSwgU1Q9U3RhdGUgb2YgQ2x1c3RlciwgTD1NeSBDbHVzdGVyLCBPPU15T3JnLCBPVT1LdWJlcm5ldGVzLCBDTj11bmlzb24tc2FtbDItcnAtc2lnLUM9TXlDb3VudHJ5LCBTVD1TdGF0ZSBvZiBDbHVzdGVyLCBMPU15IENsdXN0ZXIsIE89TXlPcmcsIE9VPUt1YmVybmV0ZXMsIENOPXVuaXNvbi1zYW1sMi1ycC1zaWctMTYwOTQ1MjY2NjA1NyIsImFsZyI6IlJTMjU2In0.eyJpc3MiOiJodHRwczovL2s4c291LmFwcHMuMTkyLTE2OC0yLTE0OC5uaXAuaW8vYXV0aC9pZHAvazhzSWRwIiwiYXVkIjoia3ViZXJuZXRlcyIsImV4cCI6MTYwOTc1ODQzNywianRpIjoiZUFJS2xibllmc1ZSWkNFb1FERHJCUSIsImlhdCI6MTYwOTc1ODM3NywibmJmIjoxNjA5NzU4MjU3LCJzdWIiOiJtbW9zbGV5IiwibmFtZSI6IiBuYSIsImdyb3VwcyI6WyJDTj1rOHNfbG9naW5fY2t1c3Rlcl9hZG1pbnMsQ049VXNlcnMsREM9ZW50MmsxMixEQz1kb21haW4sREM9Y29tIiwiQ049b3VfYXVkaXRvcnMsQ049VXNlcnMsREM9ZW50MmsxMixEQz1kb21haW4sREM9Y29tIiwiQ049UG9ydGFsIFVzZXJzLENOPVVzZXJzLERDPWVudDJrMTIsREM9ZG9tYWluLERDPWNvbSJdLCJwcmVmZXJyZWRfdXNlcm5hbWUiOiJtbW9zbGV5IiwiZW1haWwiOiJtYXJjKzExMTFAdHJlbW9sby5pbyJ9.psr0VzpvXD9J2mjoumc9IHICFI4v4NWdFKA2plUW4ehXJyjCf96JlBipbtTmvHJwDGeHoR_cFaHqyfY_PQm65_Y6qBk9gF23BPxGBzjz8jug-SwxwF3U9d3XoxGjXNB2HpmG_tawJlUmwyMaTdu8TtDnAUB5hIOMTFNYrgK8SMhbr6tTohT8SXFnrlegSTiKngNEtYiB-wubQIO8laX6QO3OTx_nkd99-mnu2LE9q-S_Yl0dg3KbyrdYBUO1MPlgh0wy3KOOnfrz910LsqbcSrBHwEGeCO65lNinXFdSXuid3OJOt7it1s5jjx0h-5fYHzrfzrmogWPjlMlhkvQHvw"

	// Create request
	form := url.Values{}
	form.Add("token", "foo")
	request := httptest.NewRequest("POST", "http://kiali/api/authenticate", nil)
	request.Header.Set("Authorization", "Bearer "+oidcToken)
	request.PostForm = form

	responseRecorder := httptest.NewRecorder()
	Authenticate(cfg, authController)(responseRecorder, request)
	response := responseRecorder.Result()

	assert.Equal(t, http.StatusOK, response.StatusCode)
	assert.Len(t, response.Cookies(), 1)

	// Simply check that some cookie is set and has the right expiration. Testing cookie content is left to the session_persistor_test.go
	cookie := response.Cookies()[0]
	assert.Equal(t, authentication.SessionCookieName, cookie.Name)
	assert.True(t, cookie.HttpOnly)

	assert.Equal(t, clockTime.Add(time.Second*time.Duration(cfg.LoginToken.ExpirationSeconds)), cookie.Expires)
}

// TestStrategyHeaderAuthentication checks that a user with no active
// session is logged in successfully with a header that is NOT OIDC
func TestStrategyHeaderAuthentication(t *testing.T) {
	require := require.New(t)
	rand.New(rand.NewSource(time.Now().UnixNano()))
	cfg := config.NewConfig()
	cfg.Auth.Strategy = config.AuthStrategyHeader
	cfg.LoginToken.SigningKey = config.Credential(util.RandomString(16))
	config.Set(cfg)

	clockTime := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	util.Clock = util.ClockMock{Time: clockTime}

	k8s := kubetest.NewFakeK8sClient(&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "tutorial"}})
	k8s.OpenShift = true
	authController, err := authentication.NewHeaderAuthController(cfg, k8s)
	require.NoError(err)

	// OIDC Token
	oidcToken := "not_an_oidc_token"

	// Create request
	form := url.Values{}
	form.Add("token", "foo")
	request := httptest.NewRequest("POST", "http://kiali/api/authenticate", nil)
	request.Header.Set("Authorization", "Bearer "+oidcToken)
	request.PostForm = form

	responseRecorder := httptest.NewRecorder()
	Authenticate(cfg, authController)(responseRecorder, request)
	response := responseRecorder.Result()

	assert.Equal(t, http.StatusOK, response.StatusCode)
	assert.Len(t, response.Cookies(), 1)

	// Simply check that some cookie is set and has the right expiration. Testing cookie content is left to the session_persistor_test.go
	cookie := response.Cookies()[0]
	assert.Equal(t, authentication.SessionCookieName, cookie.Name)
	assert.True(t, cookie.HttpOnly)

	assert.Equal(t, clockTime.Add(time.Second*time.Duration(cfg.LoginToken.ExpirationSeconds)), cookie.Expires)
}

// TestStrategyHeaderOidcWithImpersonationAuthentication checks that a user with no active
// session is logged in successfully with a header that is NOT OIDC
func TestStrategyHeaderOidcWithImpersonationAuthentication(t *testing.T) {
	require := require.New(t)
	rand.New(rand.NewSource(time.Now().UnixNano()))
	cfg := config.NewConfig()
	cfg.Auth.Strategy = config.AuthStrategyHeader
	cfg.LoginToken.SigningKey = config.Credential(util.RandomString(16))
	config.Set(cfg)

	clockTime := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	util.Clock = util.ClockMock{Time: clockTime}

	k8s := kubetest.NewFakeK8sClient(&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "tutorial"}})
	k8s.OpenShift = true
	authController, err := authentication.NewHeaderAuthController(cfg, k8s)
	require.NoError(err)

	// OIDC Token
	oidcToken := "eyJhbGciOiJSUzI1NiIsImtpZCI6Imh1MUIyczUxR2xQbjRBWmJTNHNpWjR6VXY0MkZCcUhGM1g0Q3hjY3B4WU0ifQ.eyJpc3MiOiJrdWJlcm5ldGVzL3NlcnZpY2VhY2NvdW50Iiwia3ViZXJuZXRlcy5pby9zZXJ2aWNlYWNjb3VudC9uYW1lc3BhY2UiOiJvcGVudW5pc29uIiwia3ViZXJuZXRlcy5pby9zZXJ2aWNlYWNjb3VudC9zZWNyZXQubmFtZSI6Im9wZW51bmlzb24tb3JjaGVzdHJhLXRva2VuLTV4ZmZwIiwia3ViZXJuZXRlcy5pby9zZXJ2aWNlYWNjb3VudC9zZXJ2aWNlLWFjY291bnQubmFtZSI6Im9wZW51bmlzb24tb3JjaGVzdHJhIiwia3ViZXJuZXRlcy5pby9zZXJ2aWNlYWNjb3VudC9zZXJ2aWNlLWFjY291bnQudWlkIjoiNWU4NTcwMDItMmIwMy00ODUxLTljNDEtOGM5NGRhZTNhZWQzIiwic3ViIjoic3lzdGVtOnNlcnZpY2VhY2NvdW50Om9wZW51bmlzb246b3BlbnVuaXNvbi1vcmNoZXN0cmEifQ.eXlVuwZYYF85menphWJEHgSVNL8BTnCQfQiuE3QoJCEKO3Mi-xG1psPMxXnFkgeNlRdu30sejyd23_2ccW2b7q7Ss94o_m3ypWVV95ylGLegQOR8-b4mnysA8W9H1xpDsDii6kqc6k0IkJggUhBqImZHjSxbuvexuNuBmp-E_EOTuALIPmfWH3A7_z6dQEYc6sZ6xcmwBFJ-CuTDTpmYO-FvHvmBKVELpgCkEtMTeaXL3Avjg9KrrZ9T6rMcFfeDlMxNj-8KCEFV3QIiZCzULERuGU1WKKfukmb_sgEm5CshOHfC06ah0dyclZq8ctDPRqPVyRTgF5ZGtA_p4U6RsA"

	// Create request
	form := url.Values{}
	form.Add("token", "foo")
	request := httptest.NewRequest("POST", "http://kiali/api/authenticate", nil)
	request.Header.Set("Authorization", "Bearer "+oidcToken)
	request.Header.Set("Impersonate-User", "mmosley")
	request.PostForm = form

	responseRecorder := httptest.NewRecorder()
	Authenticate(cfg, authController)(responseRecorder, request)
	response := responseRecorder.Result()

	assert.Equal(t, http.StatusOK, response.StatusCode)
	assert.Len(t, response.Cookies(), 1)

	// Simply check that some cookie is set and has the right expiration. Testing cookie content is left to the session_persistor_test.go
	cookie := response.Cookies()[0]
	assert.Equal(t, authentication.SessionCookieName, cookie.Name)
	assert.True(t, cookie.HttpOnly)

	assert.Equal(t, clockTime.Add(time.Second*time.Duration(cfg.LoginToken.ExpirationSeconds)), cookie.Expires)
}

type fakeAuthController struct {
	sessions     authentication.UserSessions
	err          error
	terminateErr error
	// validatedUser, when set, simulates a real controller setting the
	// Kiali-User header from a verified identity during ValidateSession.
	validatedUser string
}

func (f *fakeAuthController) Authenticate(r *http.Request, w http.ResponseWriter) (*authentication.UserSessionData, error) {
	return nil, nil
}

func (f *fakeAuthController) TerminateSession(r *http.Request, w http.ResponseWriter) error {
	return f.terminateErr
}

func (f *fakeAuthController) ValidateSession(r *http.Request, w http.ResponseWriter) (authentication.UserSessions, error) {
	if f.validatedUser != "" {
		r.Header.Set("Kiali-User", f.validatedUser)
	}
	return f.sessions, f.err
}

// interface guard for fake auth controller
var _ authentication.AuthController = &fakeAuthController{}

func TestAuthenticationInfo(t *testing.T) {
	// TODO: test session info.
	oneHourFromNow := time.Now().Add(time.Hour)
	cases := map[string]struct {
		authStrategy         string
		currentSessions      authentication.UserSessions
		expectedResponse     AuthInfo
		clusters             []string
		impersonationEnabled bool
	}{
		"token auth returns just strategy": {
			authStrategy: config.AuthStrategyToken,
			expectedResponse: AuthInfo{
				Strategy: config.AuthStrategyToken,
			},
			clusters: []string{"test-cluster"},
		},
		"openshift auth returns auth endpoints": {
			authStrategy: config.AuthStrategyOpenshift,
			expectedResponse: AuthInfo{
				Strategy:              config.AuthStrategyOpenshift,
				AuthorizationEndpoint: "https://kiali.io:20001/api/auth/redirect",
				AuthorizationEndpointPerCluster: map[string]string{
					"test-cluster": "https://kiali.io:20001/api/auth/redirect/test-cluster",
				},
			},
			clusters: []string{"test-cluster"},
		},
		"header auth returns just strategy": {
			authStrategy: config.AuthStrategyHeader,
			expectedResponse: AuthInfo{
				Strategy: config.AuthStrategyHeader,
			},
			clusters: []string{"test-cluster"},
		},
		"anonymous auth returns just strategy": {
			authStrategy: config.AuthStrategyAnonymous,
			expectedResponse: AuthInfo{
				Strategy: config.AuthStrategyAnonymous,
			},
			clusters: []string{"test-cluster"},
		},
		"openid auth returns auth endpoint": {
			authStrategy: config.AuthStrategyOpenId,
			expectedResponse: AuthInfo{
				Strategy:              config.AuthStrategyOpenId,
				AuthorizationEndpoint: "https://kiali.io:20001/api/auth/openid_redirect",
			},
			clusters: []string{"test-cluster"},
		},
		"openshift with single session returns session info": {
			authStrategy: config.AuthStrategyOpenshift,
			currentSessions: authentication.UserSessions{
				"test-cluster": &authentication.UserSessionData{
					ExpiresOn: oneHourFromNow,
					SessionID: "sessionid",
					Username:  "test-user",
					AuthInfo:  &api.AuthInfo{Token: "test"},
				},
			},
			expectedResponse: AuthInfo{
				Strategy:              config.AuthStrategyOpenshift,
				AuthorizationEndpoint: "https://kiali.io:20001/api/auth/redirect",
				AuthorizationEndpointPerCluster: map[string]string{
					"test-cluster": "https://kiali.io:20001/api/auth/redirect/test-cluster",
				},
				SessionInfo: sessionInfo{
					ExpiresOn: oneHourFromNow.Format(time.RFC1123Z),
					Username:  "test-user",
					ClusterInfo: map[string]sessionClusterInfo{
						"test-cluster": {
							Name: "test-cluster",
						},
					},
				},
			},
			clusters: []string{"test-cluster"},
		},
		"openshift with multiple sessions returns session info with multiple clusters": {
			authStrategy: config.AuthStrategyOpenshift,
			currentSessions: authentication.UserSessions{
				"test-cluster": &authentication.UserSessionData{
					ExpiresOn: oneHourFromNow,
					SessionID: "sessionid1",
					Username:  "test-user",
					AuthInfo:  &api.AuthInfo{Token: "test"},
				},
				"test-cluster-2": &authentication.UserSessionData{
					ExpiresOn: oneHourFromNow,
					SessionID: "sessionid2",
					Username:  "test-user-2",
					AuthInfo:  &api.AuthInfo{Token: "test-2"},
				},
			},
			expectedResponse: AuthInfo{
				Strategy:              config.AuthStrategyOpenshift,
				AuthorizationEndpoint: "https://kiali.io:20001/api/auth/redirect",
				AuthorizationEndpointPerCluster: map[string]string{
					"test-cluster":   "https://kiali.io:20001/api/auth/redirect/test-cluster",
					"test-cluster-2": "https://kiali.io:20001/api/auth/redirect/test-cluster-2",
				},
				SessionInfo: sessionInfo{
					ExpiresOn: oneHourFromNow.Format(time.RFC1123Z),
					Username:  "test-user",
					ClusterInfo: map[string]sessionClusterInfo{
						"test-cluster": {
							Name: "test-cluster",
						},
						"test-cluster-2": {
							Name: "test-cluster-2",
						},
					},
				},
			},
			clusters: []string{"test-cluster", "test-cluster-2"},
		},
		"openshift with impersonation returns impersonationEnabled and no per-cluster endpoints": {
			authStrategy:         config.AuthStrategyOpenshift,
			impersonationEnabled: true,
			expectedResponse: AuthInfo{
				AuthorizationEndpoint: "https://kiali.io:20001/api/auth/redirect",
				ImpersonationEnabled:  true,
				Strategy:              config.AuthStrategyOpenshift,
			},
			clusters: []string{"test-cluster", "test-cluster-2"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			require := require.New(t)
			conf := config.NewConfig()
			conf.KubernetesConfig.ClusterName = "test-cluster"
			conf.Server.WebFQDN = "kiali.io"
			conf.Server.WebSchema = "https"
			conf.Auth.Strategy = tc.authStrategy
			conf.Auth.OpenShift.Impersonation.Enabled = tc.impersonationEnabled
			authController := &fakeAuthController{
				sessions: tc.currentSessions,
			}

			r := httptest.NewRequest("GET", "/api/auth/info", nil)
			w := httptest.NewRecorder()
			AuthenticationInfo(conf, authController, tc.clusters)(w, r)
			require.Equal(http.StatusOK, w.Result().StatusCode)

			defer w.Result().Body.Close()
			b, err := io.ReadAll(w.Result().Body)
			require.NoError(err)

			var response AuthInfo
			require.NoError(json.Unmarshal(b, &response))
			require.Equal(tc.expectedResponse, response)
		})
	}
}

func TestHandleStripsImpersonationHeadersForOpenShift(t *testing.T) {
	require := require.New(t)

	conf := config.NewConfig()
	conf.Auth.Strategy = config.AuthStrategyOpenshift
	conf.KubernetesConfig.ClusterName = "test-cluster"
	conf.LoginToken.SigningKey = config.Credential(util.RandomString(16))

	var capturedHeaders http.Header
	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	})

	// The fakeAuthController returns a valid session so Handle proceeds to
	// the next handler where we can inspect which headers survived.
	authController := &fakeAuthController{
		sessions: authentication.UserSessions{
			"test-cluster": &authentication.UserSessionData{
				AuthInfo:  &api.AuthInfo{Token: "sa-token"},
				ExpiresOn: time.Now().Add(time.Hour),
				Username:  "testuser",
			},
		},
	}

	handler := NewAuthenticationHandler(
		conf,
		authController,
		kubetest.NewFakeK8sClient(),
		nil,
		map[string]kubernetes.ClientInterface{},
	)

	r := httptest.NewRequest("GET", "/api/namespaces", nil)
	r.Header.Set("Impersonate-User", "cluster-admin")
	r.Header.Set("Impersonate-Group", "system:masters")
	r.Header.Set("Impersonate-Extra-Scopes", "full")
	w := httptest.NewRecorder()

	handler.Handle(nextHandler).ServeHTTP(w, r)

	require.Equal(http.StatusOK, w.Code)
	require.NotNil(capturedHeaders, "next handler should have been called")
	require.Empty(capturedHeaders.Get("Impersonate-User"), "Impersonate-User should be stripped")
	require.Empty(capturedHeaders.Get("Impersonate-Group"), "Impersonate-Group should be stripped")
	require.Empty(capturedHeaders.Get("Impersonate-Extra-Scopes"), "Impersonate-Extra-* should be stripped")
}

// TestHandleStripsClientSuppliedKialiUserHeader ensures the authentication
// middleware never lets a client-supplied Kiali-User header reach the API
// handlers, regardless of the auth strategy. Kiali-User is a server-internal
// header set from verified identities; a client-supplied copy could otherwise
// spoof the user for audit logging and AI access control.
func TestHandleStripsClientSuppliedKialiUserHeader(t *testing.T) {
	for _, strategy := range []string{
		config.AuthStrategyToken,
		config.AuthStrategyOpenId,
		config.AuthStrategyOpenshift,
		config.AuthStrategyHeader,
	} {
		t.Run(strategy, func(t *testing.T) {
			require := require.New(t)

			conf := config.NewConfig()
			conf.Auth.Strategy = strategy
			conf.KubernetesConfig.ClusterName = "test-cluster"
			conf.LoginToken.SigningKey = config.Credential(util.RandomString(16))

			var capturedKialiUser string
			nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				capturedKialiUser = r.Header.Get("Kiali-User")
				w.WriteHeader(http.StatusOK)
			})

			authController := &fakeAuthController{
				sessions: authentication.UserSessions{
					"test-cluster": &authentication.UserSessionData{
						AuthInfo:  &api.AuthInfo{Token: "sa-token"},
						ExpiresOn: time.Now().Add(time.Hour),
						Username:  "testuser",
					},
				},
			}

			handler := NewAuthenticationHandler(
				conf,
				authController,
				kubetest.NewFakeK8sClient(),
				nil,
				map[string]kubernetes.ClientInterface{},
			)

			r := httptest.NewRequest("GET", "/api/namespaces", nil)
			r.Header.Set("Kiali-User", "spoofed-user")
			w := httptest.NewRecorder()

			handler.Handle(nextHandler).ServeHTTP(w, r)

			require.Equal(http.StatusOK, w.Code)
			require.Empty(capturedKialiUser, "client-supplied Kiali-User must not reach the next handler")
		})
	}
}

// TestHandlePreservesKialiUserSetDuringValidation ensures the strip happens
// before session validation runs: a Kiali-User header legitimately set by an
// auth controller from a verified identity must still reach the next handler.
func TestHandlePreservesKialiUserSetDuringValidation(t *testing.T) {
	require := require.New(t)

	conf := config.NewConfig()
	conf.Auth.Strategy = config.AuthStrategyHeader
	conf.KubernetesConfig.ClusterName = "test-cluster"
	conf.LoginToken.SigningKey = config.Credential(util.RandomString(16))

	var capturedKialiUser string
	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedKialiUser = r.Header.Get("Kiali-User")
		w.WriteHeader(http.StatusOK)
	})

	authController := &fakeAuthController{
		validatedUser: "verified-user",
		sessions: authentication.UserSessions{
			"test-cluster": &authentication.UserSessionData{
				AuthInfo:  &api.AuthInfo{Token: "sa-token"},
				ExpiresOn: time.Now().Add(time.Hour),
				Username:  "testuser",
			},
		},
	}

	handler := NewAuthenticationHandler(
		conf,
		authController,
		kubetest.NewFakeK8sClient(),
		nil,
		map[string]kubernetes.ClientInterface{},
	)

	r := httptest.NewRequest("GET", "/api/namespaces", nil)
	r.Header.Set("Kiali-User", "spoofed-user")
	w := httptest.NewRecorder()

	handler.Handle(nextHandler).ServeHTTP(w, r)

	require.Equal(http.StatusOK, w.Code)
	require.Equal("verified-user", capturedKialiUser, "verified identity set during validation must survive the strip")
}

func TestLogoutHandlerReturnsRedirectWhenControllerReturnsLogoutRedirect(t *testing.T) {
	conf := config.NewConfig()
	conf.Auth.Strategy = config.AuthStrategyOpenId

	controller := &fakeAuthController{
		terminateErr: &authentication.LogoutRedirect{RedirectURL: "https://idp.example.com/logout?id_token_hint=abc"},
	}

	r := httptest.NewRequest("GET", "/api/logout", nil)
	w := httptest.NewRecorder()
	Logout(conf, controller)(w, r)

	assert.Equal(t, http.StatusOK, w.Result().StatusCode)

	var body map[string]string
	err := json.NewDecoder(w.Result().Body).Decode(&body)
	require.NoError(t, err)
	assert.Equal(t, "https://idp.example.com/logout?id_token_hint=abc", body["redirect_url"])
}

func TestLogoutHandlerReturns204WhenNoRedirect(t *testing.T) {
	conf := config.NewConfig()
	conf.Auth.Strategy = config.AuthStrategyOpenId

	controller := &fakeAuthController{
		terminateErr: nil,
	}

	r := httptest.NewRequest("GET", "/api/logout", nil)
	w := httptest.NewRecorder()
	Logout(conf, controller)(w, r)

	assert.Equal(t, http.StatusNoContent, w.Result().StatusCode)
}

type rejectClient struct{ kubernetes.UserClientInterface }

func (r *rejectClient) GetNamespaces(_ context.Context, labelSelector string) ([]core_v1.Namespace, error) {
	return nil, fmt.Errorf("Rejecting")
}
