package checkers

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	api_security_v1 "istio.io/api/security/v1"
	api_v1beta1 "istio.io/api/type/v1beta1"
	security_v1 "istio.io/client-go/pkg/apis/security/v1"
	meta_v1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/tests/data"
	"github.com/kiali/kiali/tests/testutils/validations"
)

func createRequestAuthenticationWithJwtRules(name, namespace string, jwtRules []*api_security_v1.JWTRule) *security_v1.RequestAuthentication {
	return &security_v1.RequestAuthentication{
		ObjectMeta: meta_v1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: api_security_v1.RequestAuthentication{
			JwtRules: jwtRules,
		},
	}
}

func createJwtRuleWithPresence(issuer string, presence api_security_v1.JWTRule_JWTRequirement) *api_security_v1.JWTRule {
	return &api_security_v1.JWTRule{
		Issuer:   issuer,
		Presence: presence,
	}
}

func createAuthzUsingJwtClaims(name, namespace string) *security_v1.AuthorizationPolicy {
	ap := data.CreateEmptyAuthorizationPolicy(name, namespace)
	ap.Spec.Rules = []*api_security_v1.Rule{
		{
			From: []*api_security_v1.Rule_From{
				{
					Source: &api_security_v1.Source{
						RequestPrincipals: []string{"https://issuer-a.com/*"},
					},
				},
			},
		},
	}
	return ap
}

func TestRequestAuthenticationChecker_OptionalJwtRuleWithJwtAuthz_Warns(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	ra := createRequestAuthenticationWithJwtRules("multi-jwt", "bookinfo", []*api_security_v1.JWTRule{
		createJwtRuleWithPresence("https://issuer-a.com", api_security_v1.JWTRule_OPTIONAL),
		createJwtRuleWithPresence("https://issuer-b.com", api_security_v1.JWTRule_REQUIRED),
	})
	ap := createAuthzUsingJwtClaims("jwt-authz", "bookinfo")

	checker := RequestAuthenticationChecker{
		AuthorizationPolicies:   []*security_v1.AuthorizationPolicy{ap},
		Cluster:                 conf.KubernetesConfig.ClusterName,
		RequestAuthentications:  []*security_v1.RequestAuthentication{ra},
		SupportsJwtRulePresence: true,
	}
	vals := checker.Check()

	key := models.BuildKey(kubernetes.RequestAuthentications, ra.Name, "bookinfo", conf.KubernetesConfig.ClusterName)
	validation, ok := vals[key]
	require.True(t, ok)
	assert.True(validation.Valid)

	var found bool
	for _, check := range validation.Checks {
		if check.Path == "spec/jwtRules[0]" {
			found = true
			assert.NoError(validations.ConfirmIstioCheckMessage("requestauthentication.jwt.presence.optional", check))
			assert.Equal(models.WarningSeverity, check.Severity)
		}
	}
	assert.True(found, "expected a KIA1118 check on spec/jwtRules[0]")
}

func TestRequestAuthenticationChecker_PresenceUnsupported_NoWarn(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	// Pre-1.32 Istio does not understand jwtRule.presence: suggesting
	// presence: REQUIRED would produce config istiod rejects, so no warning.
	ra := createRequestAuthenticationWithJwtRules("multi-jwt", "bookinfo", []*api_security_v1.JWTRule{
		createJwtRuleWithPresence("https://issuer-a.com", api_security_v1.JWTRule_OPTIONAL),
		createJwtRuleWithPresence("https://issuer-b.com", api_security_v1.JWTRule_OPTIONAL),
	})
	ap := createAuthzUsingJwtClaims("jwt-authz", "bookinfo")

	checker := RequestAuthenticationChecker{
		AuthorizationPolicies:  []*security_v1.AuthorizationPolicy{ap},
		Cluster:                conf.KubernetesConfig.ClusterName,
		RequestAuthentications: []*security_v1.RequestAuthentication{ra},
	}
	vals := checker.Check()

	key := models.BuildKey(kubernetes.RequestAuthentications, ra.Name, "bookinfo", conf.KubernetesConfig.ClusterName)
	validation, ok := vals[key]
	require.True(t, ok)
	assert.True(validation.Valid)
	for _, check := range validation.Checks {
		assert.NotEqual("spec/jwtRules[0]", check.Path)
	}
}

func TestRequestAuthenticationChecker_DisjointSelectors_NoWarn(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	// The AuthZ targets workloads the RequestAuthentication does not protect:
	// no workload sees both policies, so no KIA1118 warning.
	ra := createRequestAuthenticationWithJwtRules("ra-productpage", "bookinfo", []*api_security_v1.JWTRule{
		createJwtRuleWithPresence("https://issuer-a.com", api_security_v1.JWTRule_OPTIONAL),
		createJwtRuleWithPresence("https://issuer-b.com", api_security_v1.JWTRule_OPTIONAL),
	})
	ra.Spec.Selector = &api_v1beta1.WorkloadSelector{MatchLabels: map[string]string{"app": "productpage"}}
	ap := createAuthzUsingJwtClaims("jwt-authz", "bookinfo")
	ap.Spec.Selector = &api_v1beta1.WorkloadSelector{MatchLabels: map[string]string{"app": "reviews"}}

	checker := RequestAuthenticationChecker{
		AuthorizationPolicies:   []*security_v1.AuthorizationPolicy{ap},
		Cluster:                 conf.KubernetesConfig.ClusterName,
		RequestAuthentications:  []*security_v1.RequestAuthentication{ra},
		SupportsJwtRulePresence: true,
	}
	vals := checker.Check()

	key := models.BuildKey(kubernetes.RequestAuthentications, ra.Name, "bookinfo", conf.KubernetesConfig.ClusterName)
	validation, ok := vals[key]
	require.True(t, ok)
	assert.True(validation.Valid)
	for _, check := range validation.Checks {
		assert.NotEqual("spec/jwtRules[0]", check.Path)
	}
}

func TestRequestAuthenticationChecker_AllRulesRequired_NoWarn(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	ra := createRequestAuthenticationWithJwtRules("multi-jwt", "bookinfo", []*api_security_v1.JWTRule{
		createJwtRuleWithPresence("https://issuer-a.com", api_security_v1.JWTRule_REQUIRED),
		createJwtRuleWithPresence("https://issuer-b.com", api_security_v1.JWTRule_REQUIRED),
	})
	ap := createAuthzUsingJwtClaims("jwt-authz", "bookinfo")

	checker := RequestAuthenticationChecker{
		AuthorizationPolicies:  []*security_v1.AuthorizationPolicy{ap},
		Cluster:                conf.KubernetesConfig.ClusterName,
		RequestAuthentications: []*security_v1.RequestAuthentication{ra},
	}
	vals := checker.Check()

	key := models.BuildKey(kubernetes.RequestAuthentications, ra.Name, "bookinfo", conf.KubernetesConfig.ClusterName)
	validation, ok := vals[key]
	require.True(t, ok)
	for _, check := range validation.Checks {
		assert.NotEqual("spec/jwtRules[0]", check.Path)
		assert.NotEqual("spec/jwtRules[1]", check.Path)
	}
	assert.True(validation.Valid)
}

func TestRequestAuthenticationChecker_SingleJwtRule_NoWarn(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	// Single-issuer OPTIONAL plus a JWT AuthZ is the normal setup: no warning.
	ra := createRequestAuthenticationWithJwtRules("single-jwt", "bookinfo", []*api_security_v1.JWTRule{
		createJwtRuleWithPresence("https://issuer-a.com", api_security_v1.JWTRule_OPTIONAL),
	})
	ap := createAuthzUsingJwtClaims("jwt-authz", "bookinfo")

	checker := RequestAuthenticationChecker{
		AuthorizationPolicies:  []*security_v1.AuthorizationPolicy{ap},
		Cluster:                conf.KubernetesConfig.ClusterName,
		RequestAuthentications: []*security_v1.RequestAuthentication{ra},
	}
	vals := checker.Check()

	key := models.BuildKey(kubernetes.RequestAuthentications, ra.Name, "bookinfo", conf.KubernetesConfig.ClusterName)
	validation, ok := vals[key]
	require.True(t, ok)
	assert.True(validation.Valid)
}

func TestRequestAuthenticationChecker_NoJwtAuthz_NoWarn(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	// Multiple OPTIONAL jwtRules but no AuthZ relying on JWT identity: no warning.
	ra := createRequestAuthenticationWithJwtRules("multi-jwt", "bookinfo", []*api_security_v1.JWTRule{
		createJwtRuleWithPresence("https://issuer-a.com", api_security_v1.JWTRule_OPTIONAL),
		createJwtRuleWithPresence("https://issuer-b.com", api_security_v1.JWTRule_OPTIONAL),
	})
	ap := data.CreateAuthorizationPolicy([]string{"bookinfo"}, []string{"GET"}, []string{"reviews"}, nil)
	ap.Namespace = "bookinfo"

	checker := RequestAuthenticationChecker{
		AuthorizationPolicies:  []*security_v1.AuthorizationPolicy{ap},
		Cluster:                conf.KubernetesConfig.ClusterName,
		RequestAuthentications: []*security_v1.RequestAuthentication{ra},
	}
	vals := checker.Check()

	key := models.BuildKey(kubernetes.RequestAuthentications, ra.Name, "bookinfo", conf.KubernetesConfig.ClusterName)
	validation, ok := vals[key]
	require.True(t, ok)
	assert.True(validation.Valid)
}

func TestRequestAuthenticationChecker_ClaimsConditionAuthz_Warns(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	// AuthZ matching on request.auth.claims also counts as JWT identity usage.
	ap := data.CreateEmptyAuthorizationPolicy("claims-authz", "bookinfo")
	ap.Spec.Rules = []*api_security_v1.Rule{
		{
			When: []*api_security_v1.Condition{
				{Key: "request.auth.claims.sub", Values: []string{"alice"}},
			},
		},
	}
	ra := createRequestAuthenticationWithJwtRules("multi-jwt", "bookinfo", []*api_security_v1.JWTRule{
		createJwtRuleWithPresence("https://issuer-a.com", api_security_v1.JWTRule_OPTIONAL),
		createJwtRuleWithPresence("https://issuer-b.com", api_security_v1.JWTRule_OPTIONAL),
	})

	checker := RequestAuthenticationChecker{
		AuthorizationPolicies:   []*security_v1.AuthorizationPolicy{ap},
		Cluster:                 conf.KubernetesConfig.ClusterName,
		RequestAuthentications:  []*security_v1.RequestAuthentication{ra},
		SupportsJwtRulePresence: true,
	}
	vals := checker.Check()

	key := models.BuildKey(kubernetes.RequestAuthentications, ra.Name, "bookinfo", conf.KubernetesConfig.ClusterName)
	validation, ok := vals[key]
	require.True(t, ok)
	assert.True(validation.Valid)
	assert.Len(validation.Checks, 2)
	assert.NoError(validations.ConfirmIstioCheckMessage("requestauthentication.jwt.presence.optional", validation.Checks[0]))
	assert.Equal("spec/jwtRules[0]", validation.Checks[0].Path)
	assert.Equal("spec/jwtRules[1]", validation.Checks[1].Path)
}

func TestRequestAuthenticationChecker_TargetRefOnlyAuthz_NoWarn(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	// A JWT AuthZ attached via targetRefs only applies to specific resources,
	// not to the namespace workloads the RequestAuthentication protects.
	ra := createRequestAuthenticationWithJwtRules("ra-productpage", "bookinfo", []*api_security_v1.JWTRule{
		createJwtRuleWithPresence("https://issuer-a.com", api_security_v1.JWTRule_OPTIONAL),
		createJwtRuleWithPresence("https://issuer-b.com", api_security_v1.JWTRule_OPTIONAL),
	})
	ap := createAuthzUsingJwtClaims("jwt-authz", "bookinfo")
	ap.Spec.TargetRefs = []*api_v1beta1.PolicyTargetReference{
		{Kind: "Service", Name: "reviews"},
	}

	checker := RequestAuthenticationChecker{
		AuthorizationPolicies:   []*security_v1.AuthorizationPolicy{ap},
		Cluster:                 conf.KubernetesConfig.ClusterName,
		RequestAuthentications:  []*security_v1.RequestAuthentication{ra},
		SupportsJwtRulePresence: true,
	}
	vals := checker.Check()

	key := models.BuildKey(kubernetes.RequestAuthentications, ra.Name, "bookinfo", conf.KubernetesConfig.ClusterName)
	validation, ok := vals[key]
	require.True(t, ok)
	assert.True(validation.Valid)
	for _, check := range validation.Checks {
		assert.NotEqual("spec/jwtRules[0]", check.Path)
	}
}
