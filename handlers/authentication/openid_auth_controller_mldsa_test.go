package authentication

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	core_v1 "k8s.io/api/core/v1"
	meta_v1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kiali/kiali/cache"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/istio"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/kubernetes/kubetest"
	"github.com/kiali/kiali/util"
)

// This file imports crypto/mldsa, which only exists in Go 1.27 and later. That is
// intentional: the ML-DSA tests fail to compile on an older toolchain rather than
// skipping silently, so a build of a toolchain where go-jose's ML-DSA support is
// stubbed out cannot report green (see OSSM-17295).

// signTestIdToken signs the given claims as a compact JWS with the given kid header.
// The signing key is wrapped in a JWK so the kid is emitted in the protected header.
func signTestIdToken(t *testing.T, alg jose.SignatureAlgorithm, key crypto.Signer, kid string, claims map[string]any) string {
	t.Helper()
	signingKey := jose.JSONWebKey{KeyID: kid, Key: key}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: alg, Key: signingKey}, nil)
	require.NoError(t, err, "Cannot create signer")

	payload, err := json.Marshal(claims)
	require.NoError(t, err)

	obj, err := signer.Sign(payload)
	require.NoError(t, err, "Cannot sign the id_token")
	token, err := obj.CompactSerialize()
	require.NoError(t, err, "Cannot serialize the id_token")
	return token
}

// openidMLDSAFlow signs an id_token with the given key and runs the full OpenID
// authorization-code flow against a stub IdP, mirroring the setup of
// TestValidateOpenIdTokenInHouse. The stub IdP returns the signed id_token from its
// token endpoint and publishes the signer's public key in its JWKS response, so the
// flow exercises both the alg gate and the JWKS signature verification in
// validateOpenIdTokenInHouse. It returns the HTTP response of the callback handler.
func openidMLDSAFlow(t *testing.T, alg jose.SignatureAlgorithm, key crypto.Signer, kid string) *http.Response {
	t.Helper()
	return openidMLDSAFlowWithKeySet(t, alg, key, key, kid)
}

// openidMLDSAFlowWithKeySet is openidMLDSAFlow with the key published in the JWKS
// decoupled from the key that signs the id_token. Tests use it to prove the
// signature is actually verified: publishing a key that did not sign the token
// must cause a rejection rather than a silent pass.
func openidMLDSAFlowWithKeySet(t *testing.T, alg jose.SignatureAlgorithm, signingKey, jwksKey crypto.Signer, kid string) *http.Response {
	t.Helper()

	cachedOpenIdMetadata.Store(nil)
	cachedOpenIdKeySet.Store(nil)
	var oidcMetadata []byte
	var jwksResponseBytes []byte
	var idToken string

	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			w.WriteHeader(200)
			_, _ = w.Write(oidcMetadata)
		case "/jwks":
			w.WriteHeader(200)
			_, _ = w.Write(jwksResponseBytes)
		case "/token":
			_ = r.ParseForm()
			assert.Equal(t, "f0code", r.Form.Get("code"))
			assert.Equal(t, "authorization_code", r.Form.Get("grant_type"))
			assert.Equal(t, "kiali-client", r.Form.Get("client_id"))
			assert.Equal(t, "https://kiali.io:44/kiali-test", r.Form.Get("redirect_uri"))
			assert.Equal(t, "test_code_verifier_43_chars_long_12345678", r.Form.Get("code_verifier"))

			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{ "id_token": "` + idToken + `" }`))
		}
	}))
	defer testServer.Close()

	// The nonce claim of the id_token must be the hex-encoded sha224 hash of the
	// nonce code stored in the browser cookie (see validateOpenIdNonceCode).
	nonceCookieValue := "nonceString"
	nonceHash := sha256.Sum224([]byte(nonceCookieValue))
	nonceClaim := fmt.Sprintf("%x", nonceHash)

	// Sign the id_token now that the stub IdP URL is known, so the issuer claim matches.
	// The server handler closures read the variables above at request time.
	idToken = signTestIdToken(t, alg, signingKey, kid, map[string]any{
		"aud":   "kiali-client",
		"exp":   1638316801,
		"iat":   1516239022,
		"iss":   testServer.URL,
		"nonce": nonceClaim,
		"sub":   "jdoe@domain.com",
	})

	jwks := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{KeyID: kid, Key: jwksKey.Public()}}}
	var err error
	jwksResponseBytes, err = json.Marshal(jwks)
	require.NoError(t, err)

	oidcMeta := openIdMetadata{
		Issuer:                 testServer.URL,
		AuthURL:                testServer.URL + "/auth",
		TokenURL:               testServer.URL + "/token",
		JWKSURL:                testServer.URL + "/jwks",
		UserInfoURL:            "",
		Algorithms:             nil,
		ScopesSupported:        []string{"openid"},
		ResponseTypesSupported: []string{"code"},
	}
	oidcMetadata, err = json.Marshal(oidcMeta)
	require.NoError(t, err)

	clockTime := time.Date(2021, 12, 1, 0, 0, 0, 0, time.UTC)
	util.Clock = util.ClockMock{Time: clockTime}

	conf := config.NewConfig()
	conf.Server.WebRoot = "/kiali-test"
	conf.LoginToken.SigningKey = "kiali67890123456"
	conf.LoginToken.ExpirationSeconds = 1
	conf.Auth.OpenId.IssuerUri = testServer.URL
	conf.Auth.OpenId.ClientId = "kiali-client"
	conf.Auth.OpenId.DisableRBAC = true // true is needed to trigger the call to validateOpenIdTokenInHouse
	config.Set(conf)

	// Returning some namespace when a cluster API call is made should have the result of
	// a successful authentication.
	k8s := kubetest.NewFakeK8sClient(
		&core_v1.Namespace{ObjectMeta: meta_v1.ObjectMeta{Name: "Foo"}},
	)
	k8s.OpenShift = true
	mockClientFactory := kubetest.NewK8SClientFactoryMock(k8s)
	kialiCache := cache.NewTestingCacheWithFactory(t, mockClientFactory, *conf)
	discovery := istio.NewDiscovery(kubernetes.ConvertFromUserClients(mockClientFactory.Clients), kialiCache, conf)

	stateHash := sha256.Sum224([]byte(fmt.Sprintf("%s+%s+%s", nonceCookieValue, clockTime.UTC().Format("060102150405"), conf.LoginToken.SigningKey)))
	uri := fmt.Sprintf("https://kiali.io:44/api/authenticate?code=f0code&state=%x-%s", stateHash, clockTime.UTC().Format("060102150405"))
	request := httptest.NewRequest(http.MethodGet, uri, nil)
	request.AddCookie(&http.Cookie{
		Name:  nonceCookieName(conf.KubernetesConfig.ClusterName),
		Value: nonceCookieValue,
	})
	request.AddCookie(&http.Cookie{
		Name:  codeVerifierCookieName(conf.KubernetesConfig.ClusterName),
		Value: "test_code_verifier_43_chars_long_12345678",
	})

	controller, err := NewOpenIdAuthController(kialiCache, mockClientFactory, conf, discovery)
	require.NoError(t, err)

	rr := httptest.NewRecorder()
	controller.GetAuthCallbackHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Failf(t, "Callback function shouldn't have been called.", "")
	})).ServeHTTP(rr, request)

	return rr.Result()
}

// TestValidateOpenIdTokenInHouseAcceptsMLDSA runs the full OpenID code flow with
// id_tokens signed with each ML-DSA parameter set and JWKS responses carrying the
// matching AKP key. Login must succeed for all of them.
func TestValidateOpenIdTokenInHouseAcceptsMLDSA(t *testing.T) {
	for _, tc := range []struct {
		alg    jose.SignatureAlgorithm
		params mldsa.Parameters
	}{
		{alg: jose.MLDSA44, params: mldsa.MLDSA44()},
		{alg: jose.MLDSA65, params: mldsa.MLDSA65()},
		{alg: jose.MLDSA87, params: mldsa.MLDSA87()},
	} {
		t.Run(string(tc.alg), func(t *testing.T) {
			priv, err := mldsa.GenerateKey(tc.params)
			require.NoError(t, err, "Cannot generate ML-DSA key")

			// A unique kid per variant: the JWKS key-set cache is a package-global
			// (see getJwkFromKeySet), so a repeated kid could serve a stale key from
			// a previous subtest even though the cache is reset on flow start.
			response := openidMLDSAFlow(t, tc.alg, priv, "kiali-"+strings.ToLower(string(tc.alg))+"-key")
			defer response.Body.Close()

			// An ML-DSA id_token is much larger than an RS256 one (the signature alone
			// is ~4KB), so the session may be persisted as chunked cookies rather than
			// a single one. Look up the primary session cookie by name.
			var sessionCookie *http.Cookie
			for _, c := range response.Cookies() {
				if c.Name == SessionCookieName {
					sessionCookie = c
					break
				}
			}
			require.NotNil(t, sessionCookie, "login did not succeed - no session cookie was set")
			expectedExpiration := time.Date(2021, 12, 1, 0, 0, 1, 0, time.UTC)
			assert.Equal(t, expectedExpiration, sessionCookie.Expires)
			assert.Equal(t, http.StatusFound, response.StatusCode)
			// Redirection to boot the UI
			assert.Equal(t, "/kiali-test/", response.Header.Get("Location"))
		})
	}
}

// TestValidateOpenIdTokenInHouseRejectsUnexpectedAlg signs an id_token with ES256,
// which parses fine (ES256 is in the JOSE parse allowlist) but is not in the set of
// algorithms Kiali accepts on id_tokens. The flow must reject it at the alg gate.
func TestValidateOpenIdTokenInHouseRejectsUnexpectedAlg(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	response := openidMLDSAFlow(t, jose.ES256, key, "kiali-es256key")
	defer response.Body.Close()

	// The exact error redirect pins the failure; the cookie count is deliberately
	// not asserted because it depends on which cleanup cookies Kiali emits, which
	// is incidental to this test.
	assert.Equal(t, http.StatusFound, response.StatusCode)
	expectedError := "the OpenID token was rejected: the OpenId token has unexpected alg header claim; got alg=[ES256]"
	expectedLocation := fmt.Sprintf("/kiali-test/?openid_error=%s", url.QueryEscape(expectedError))
	assert.Equal(t, expectedLocation, response.Header.Get("Location"))
}

// TestValidateOpenIdTokenInHouseRejectsWrongSigningKey proves the signature is
// actually verified: the id_token is signed with one ML-DSA-65 key while the JWKS
// publishes a different key under the same kid. If the in-house validation ever
// skipped jws.Verify, this test would fail because the login would succeed.
func TestValidateOpenIdTokenInHouseRejectsWrongSigningKey(t *testing.T) {
	signingKey, err := mldsa.GenerateKey(mldsa.MLDSA65())
	require.NoError(t, err, "Cannot generate the signing key")

	wrongKey, err := mldsa.GenerateKey(mldsa.MLDSA65())
	require.NoError(t, err, "Cannot generate the wrong JWKS key")

	response := openidMLDSAFlowWithKeySet(t, jose.MLDSA65, signingKey, wrongKey, "kiali-mldsakey")
	defer response.Body.Close()

	assert.Equal(t, http.StatusFound, response.StatusCode)
	assert.Contains(t, response.Header.Get("Location"), url.QueryEscape("the OpenID token was rejected: the signature of the OpenId token is invalid"))
	// The session cookie must not have been created. The cleanup cookies
	// (kiali-token-nonce-*, kiali-token-pkce-verifier-*) are always present and
	// have empty values, so only non-empty cookies can be session cookies.
	for _, cookie := range response.Cookies() {
		if cookie.Value != "" {
			assert.NotContains(t, cookie.Name, "kiali-token", "a session cookie was created from an id_token signed by an unknown key")
		}
	}
}

// TestValidateOpenIdTokenInHouseRejectsParameterMismatch proves the JWKS key's
// ML-DSA parameter set is checked against the token's alg: the id_token is signed
// with ML-DSA-44 while the JWKS publishes an ML-DSA-65 key under the same kid.
func TestValidateOpenIdTokenInHouseRejectsParameterMismatch(t *testing.T) {
	signingKey, err := mldsa.GenerateKey(mldsa.MLDSA44())
	require.NoError(t, err, "Cannot generate the ML-DSA-44 signing key")

	mismatchedKey, err := mldsa.GenerateKey(mldsa.MLDSA65())
	require.NoError(t, err, "Cannot generate the ML-DSA-65 JWKS key")

	response := openidMLDSAFlowWithKeySet(t, jose.MLDSA44, signingKey, mismatchedKey, "kiali-mldsakey")
	defer response.Body.Close()

	assert.Equal(t, http.StatusFound, response.StatusCode)
	assert.Contains(t, response.Header.Get("Location"), url.QueryEscape("the OpenID token was rejected:"))
	for _, cookie := range response.Cookies() {
		if cookie.Value != "" {
			assert.NotContains(t, cookie.Name, "kiali-token", "a session cookie was created from an id_token signed with a mismatched parameter set")
		}
	}
}
