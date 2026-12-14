package authentication

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/tools/clientcmd/api"

	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/util"
)

// tokenReviewStub lets tests control the result of the TokenReview call the
// header auth controller uses to resolve the verified identity of a token.
type tokenReviewStub struct {
	kubernetes.ClientInterface
	subject string
	err     error
}

func (s *tokenReviewStub) GetTokenSubject(*api.AuthInfo) (string, error) {
	return s.subject, s.err
}

func newHeaderTestController(t *testing.T, subject string, tokenReviewErr error) (*headerAuthController, *http.Request) {
	t.Helper()

	conf := config.NewConfig()
	conf.KubernetesConfig.ClusterName = "kubernetes"
	conf.LoginToken.SigningKey = config.Credential(util.RandomString(16))
	config.Set(conf)
	util.Clock = util.ClockMock{Time: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}

	controller, err := NewHeaderAuthController(conf, &tokenReviewStub{subject: subject, err: tokenReviewErr})
	require.NoError(t, err)

	request := httptest.NewRequest(http.MethodGet, "/api/namespaces", nil)
	request.Header.Set("Authorization", "Bearer some-token")
	return controller, request
}

// TestHeaderAuthValidateSessionDeletesClientSuppliedKialiUserOnTokenReviewFailure
// ensures that when the token cannot be verified, any client-supplied
// Kiali-User header is deleted rather than trusted. Without this, a caller
// could spoof the identity used for audit logging and AI access control.
func TestHeaderAuthValidateSessionDeletesClientSuppliedKialiUserOnTokenReviewFailure(t *testing.T) {
	controller, request := newHeaderTestController(t, "", errors.New("token review failed"))

	// A client tries to spoof the internal identity header.
	request.Header.Set("Kiali-User", "spoofed-user")

	sessions, err := controller.ValidateSession(request, httptest.NewRecorder())
	require.NoError(t, err)
	require.NotNil(t, sessions["kubernetes"])

	// The session is still valid (header auth trusts the proxy to have done
	// the real authentication), but the unverified client-supplied identity
	// must not survive.
	assert.Empty(t, request.Header.Get("Kiali-User"))
}

// TestHeaderAuthValidateSessionOverwritesClientSuppliedKialiUserWithVerifiedSubject
// ensures that a successfully verified token subject replaces whatever
// Kiali-User value the client sent.
func TestHeaderAuthValidateSessionOverwritesClientSuppliedKialiUserWithVerifiedSubject(t *testing.T) {
	controller, request := newHeaderTestController(t, "system:serviceaccount:istio-system:real-user", nil)

	request.Header.Set("Kiali-User", "spoofed-user")

	sessions, err := controller.ValidateSession(request, httptest.NewRecorder())
	require.NoError(t, err)
	require.NotNil(t, sessions["kubernetes"])

	assert.Equal(t, "istio-system:real-user", request.Header.Get("Kiali-User"))
}

// TestHeaderAuthValidateSessionSetsKialiUserWhenClientDidNotSendIt ensures
// the verified identity is propagated even when the client sent no
// Kiali-User header of its own.
func TestHeaderAuthValidateSessionSetsKialiUserWhenClientDidNotSendIt(t *testing.T) {
	controller, request := newHeaderTestController(t, "system:serviceaccount:istio-system:real-user", nil)

	sessions, err := controller.ValidateSession(request, httptest.NewRecorder())
	require.NoError(t, err)
	require.NotNil(t, sessions["kubernetes"])

	assert.Equal(t, "istio-system:real-user", request.Header.Get("Kiali-User"))
}
