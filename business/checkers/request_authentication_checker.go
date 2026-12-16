package checkers

import (
	"fmt"
	"strings"

	security_api "istio.io/api/security/v1"
	security_v1 "istio.io/client-go/pkg/apis/security/v1"

	"github.com/kiali/kiali/business/checkers/common"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/models"
)

type RequestAuthenticationChecker struct {
	AuthorizationPolicies  []*security_v1.AuthorizationPolicy
	Cluster                string
	RequestAuthentications []*security_v1.RequestAuthentication
	WorkloadsPerNamespace  map[string]models.Workloads
}

func (m RequestAuthenticationChecker) Check() models.IstioValidations {
	validations := models.IstioValidations{}

	validations.MergeValidations(common.RequestAuthenticationMultiMatchChecker(m.Cluster, kubernetes.RequestAuthentications, m.RequestAuthentications, m.WorkloadsPerNamespace).Check())

	for _, peerAuthn := range m.RequestAuthentications {
		validations.MergeValidations(m.runChecks(peerAuthn))
	}

	validations.MergeValidations(m.checkJwtRulePresence())

	return validations
}

// runChecks runs all the individual checks for a single mesh policy and appends the result into validations.
func (m RequestAuthenticationChecker) runChecks(requestAuthn *security_v1.RequestAuthentication) models.IstioValidations {
	requestAuthnName := requestAuthn.Name
	key, rrValidation := EmptyValidValidation(requestAuthnName, requestAuthn.Namespace, kubernetes.RequestAuthentications, m.Cluster)
	matchLabels := make(map[string]string)
	if requestAuthn.Spec.Selector != nil {
		matchLabels = requestAuthn.Spec.Selector.MatchLabels
	}
	enabledCheckers := []Checker{
		common.SelectorNoWorkloadFoundChecker(kubernetes.RequestAuthentications, requestAuthn.Namespace, matchLabels, m.WorkloadsPerNamespace),
	}

	for _, checker := range enabledCheckers {
		checks, validChecker := checker.Check()
		rrValidation.Checks = append(rrValidation.Checks, checks...)
		rrValidation.Valid = rrValidation.Valid && validChecker
	}

	return models.IstioValidations{key: rrValidation}
}

// jwtIdentityKeyPrefixes are AuthorizationPolicy condition keys that match on JWT
// identity or claims.
var jwtIdentityKeyPrefixes = []string{
	"request.auth.claims",
	"request.auth.principal",
	"request.auth.audiences",
	"request.auth.presenter",
}

// checkJwtRulePresence warns (KIA1118) when an AuthorizationPolicy in the namespace
// matches on JWT identity/claims but, in a multi-issuer RequestAuthentication, one of
// the jwtRules stays OPTIONAL (the default). With several jwtRules, a request only
// carrying some of the tokens is still accepted by the RequestAuthentication while
// lacking the claims of the missing ones, so the AuthorizationPolicy silently rejects
// it. Istio 1.32+ supports presence: REQUIRED to reject those requests upfront.
// Single-issuer OPTIONAL plus an AuthZ policy is the normal setup and is not warned.
func (m RequestAuthenticationChecker) checkJwtRulePresence() models.IstioValidations {
	validations := models.IstioValidations{}

	for _, ra := range m.RequestAuthentications {
		if len(ra.Spec.JwtRules) <= 1 {
			continue
		}
		authzUsesJwt := false
		for _, ap := range m.AuthorizationPolicies {
			if ap.Namespace == ra.Namespace && authzPolicyUsesJwtIdentity(&ap.Spec) {
				authzUsesJwt = true
				break
			}
		}
		if !authzUsesJwt {
			continue
		}

		key, validation := EmptyValidValidation(ra.Name, ra.Namespace, kubernetes.RequestAuthentications, m.Cluster)
		added := false
		for ruleIndex, rule := range ra.Spec.JwtRules {
			if rule.GetPresence() != security_api.JWTRule_REQUIRED {
				check := models.Build("requestauthentication.jwt.presence.optional",
					fmt.Sprintf("spec/jwtRules[%d]", ruleIndex))
				validation.Checks = append(validation.Checks, &check)
				added = true
			}
		}
		if added {
			validation.Valid = false
			validations.MergeValidations(models.IstioValidations{key: validation})
		}
	}

	return validations
}

// authzPolicyUsesJwtIdentity reports whether an AuthorizationPolicy matches on JWT
// identity or claims: request.auth.* when conditions, or requestPrincipals sources.
func authzPolicyUsesJwtIdentity(spec *security_api.AuthorizationPolicy) bool {
	if spec == nil {
		return false
	}
	for _, rule := range spec.Rules {
		if rule == nil {
			continue
		}
		for _, from := range rule.From {
			if from.Source != nil && (len(from.Source.RequestPrincipals) > 0 || len(from.Source.NotRequestPrincipals) > 0) {
				return true
			}
		}
		for _, condition := range rule.When {
			if condition == nil {
				continue
			}
			for _, prefix := range jwtIdentityKeyPrefixes {
				if strings.HasPrefix(condition.Key, prefix) {
					return true
				}
			}
		}
	}
	return false
}
