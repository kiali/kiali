package main

// mldsa-idp is a minimal OpenID Connect provider used by the Kiali molecule tests
// to exercise ML-DSA (post-quantum) support end-to-end (OSSM-17295).
//
// Unlike the Hydra-based test IdP, which only supports classical algorithms, this
// provider:
//   - serves HTTPS with a serving certificate signed by its own ML-DSA-65 CA,
//     exercising Kiali's verification of ML-DSA-signed TLS certificate chains, and
//   - signs its id_tokens with ML-DSA-65 and publishes the AKP key in its JWKS,
//     exercising Kiali's in-house id_token verification (the alg allowlist and
//     go-jose ML-DSA support added for OSSM-17295).
//
// It implements just enough of OIDC for Kiali's authorization-code flow with PKCE:
// discovery, JWKS, an authorization endpoint that immediately redirects back with a
// code (there is no interactive login - every request is auto-approved as a fixed
// test user), a token endpoint that verifies the PKCE code_verifier and returns an
// ML-DSA-65 signed id_token, userinfo, and RP-initiated logout.
//
// All key material is generated at startup and nothing is persisted, so the CA and
// signing keys change on every restart. The CA certificate is served at /ca.pem so
// the test harness can distribute it to Kiali (via the kiali-cabundle ConfigMap)
// before logging in.

import (
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"flag"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// The subject of the auto-approved test user. Kiali's test configuration uses
// "email" as the username claim, so sub and email must both be this value.
const (
	subjectEmail  = "admin@example.com"
	signingKeyID  = "mldsa-idp-signing-key-1"
	codeLifetime  = 10 * time.Minute
	tokenLifetime = time.Hour
)

var (
	issuer    = flag.String("issuer", "", "The issuer URL, e.g. https://192-168-49-100.nip.io:30968. Must match the issuer_uri configured in Kiali.")
	port      = flag.Int("port", 8443, "The HTTPS port to listen on.")
	httpPort  = flag.Int("http-port", 8080, "A plain-HTTP port serving the same endpoints. Test harnesses whose TLS stacks cannot verify ML-DSA certificates (OpenSSL older than 3.5) can use this port to drive the flow as the 'browser'. Kiali itself must always use the HTTPS port - verifying the ML-DSA certificate is the feature under test. Set to 0 to disable.")
	clusterIP = flag.String("cluster-ip", "", "Cluster IP to include in the serving certificate SAN.")
	extraSANs = flag.String("sans", "", "Comma-separated extra DNS names to include in the serving certificate SAN.")
)

// caCertificate holds the runtime-generated ML-DSA CA and its DER encoding so
// /ca.pem can serve it to the test harness.
var caCertificate struct {
	der  []byte
	cert *x509.Certificate
}

// signingJWK is the ML-DSA key that signs the id_tokens, published in the JWKS.
var signingJWK jose.JSONWebKey

// authRequests stores the pending authorization codes with the state they must
// carry through to the token endpoint (nonce, PKCE challenge, client, redirect).
var authRequests sync.Map // code -> authRequest

type authRequest struct {
	nonce               string
	codeChallenge       string
	codeChallengeMethod string
	redirectURI         string
	clientID            string
	expires             time.Time
}

// oidcDiscovery is the subset of the discovery document Kiali consumes.
type oidcDiscovery struct {
	Issuer                            string   `json:"issuer"`
	AuthorizationEndpoint             string   `json:"authorization_endpoint"`
	TokenEndpoint                     string   `json:"token_endpoint"`
	UserinfoEndpoint                  string   `json:"userinfo_endpoint"`
	JWKSURI                           string   `json:"jwks_uri"`
	EndSessionEndpoint                string   `json:"end_session_endpoint"`
	ResponseTypesSupported            []string `json:"response_types_supported"`
	SubjectTypesSupported             []string `json:"subject_types_supported"`
	IDTokenSigningAlgValuesSupported  []string `json:"id_token_signing_alg_values_supported"`
	ScopesSupported                   []string `json:"scopes_supported"`
	TokenEndpointAuthMethodsSupported []string `json:"token_endpoint_auth_methods_supported"`
}

func main() {
	flag.Parse()
	if *issuer == "" {
		log.Fatal("--issuer is required")
	}
	issuerURL, err := url.Parse(*issuer)
	if err != nil {
		log.Fatalf("Invalid --issuer URL: %v", err)
	}

	generateCA()
	serverTLSCert := generateServerCertificate(issuerURL.Hostname())
	generateSigningKey()

	log.Printf("mldsa-idp starting: issuer=%s port=%d", *issuer, *port)
	log.Printf("serving certificate SANs: %v", serverTLSCert.Leaf.DNSNames)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", handleDiscovery)
	mux.HandleFunc("GET /.well-known/jwks.json", handleJWKS)
	mux.HandleFunc("GET /oauth2/auth", handleAuthorize)
	mux.HandleFunc("POST /oauth2/token", handleToken)
	mux.HandleFunc("GET /userinfo", handleUserinfo)
	mux.HandleFunc("GET /oauth2/sessions/logout", handleLogout)
	mux.HandleFunc("GET /ca.pem", handleCAPem)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	server := &http.Server{
		Addr:    fmt.Sprintf(":%d", *port),
		Handler: mux,
		TLSConfig: &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{serverTLSCert},
		},
	}
	if *httpPort > 0 {
		httpServer := &http.Server{Addr: fmt.Sprintf(":%d", *httpPort), Handler: mux}
		go func() {
			log.Printf("plain-HTTP listener (for test harnesses without ML-DSA TLS support) on port %d", *httpPort)
			if err := httpServer.ListenAndServe(); err != nil {
				log.Fatalf("HTTP listener failed: %v", err)
			}
		}()
	}
	log.Fatal(server.ListenAndServeTLS("", ""))
}

// generateCA creates the runtime ML-DSA-65 CA that signs the serving certificate.
func generateCA() {
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		log.Fatalf("Cannot generate ML-DSA CA key: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Kiali ML-DSA Test CA", Organization: []string{"Kiali Test Infrastructure"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(30 * 24 * time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		SignatureAlgorithm:    x509.MLDSA65,
		PublicKeyAlgorithm:    x509.MLDSA,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		log.Fatalf("Cannot create ML-DSA CA certificate: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		log.Fatalf("Cannot parse ML-DSA CA certificate: %v", err)
	}
	caCertificate.der = der
	caCertificate.cert = cert
	log.Printf("Generated ML-DSA-65 CA certificate (subject: %s)", cert.Subject.CommonName)

	caSigningKey = key
}

// caSigningKey is the ML-DSA key of the runtime CA, set by generateCA and used
// to sign the serving certificate.
var caSigningKey *mldsa.PrivateKey

// generateServerCertificate creates the ML-DSA-65 serving certificate with the
// SANs Kiali and the test harness connect with.
func generateServerCertificate(hostname string) tls.Certificate {
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		log.Fatalf("Cannot generate ML-DSA server key: %v", err)
	}

	dnsNames := []string{hostname, "localhost", "mldsa-idp", "mldsa-idp.ory", "mldsa-idp.ory.svc.cluster.local"}
	if *extraSANs != "" {
		for _, san := range strings.Split(*extraSANs, ",") {
			if san = strings.TrimSpace(san); san != "" {
				dnsNames = append(dnsNames, san)
			}
		}
	}
	var ips []net.IP
	if *clusterIP != "" {
		if ip := net.ParseIP(*clusterIP); ip != nil {
			ips = append(ips, ip)
		}
	}
	ips = append(ips, net.ParseIP("127.0.0.1"))

	template := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               pkix.Name{CommonName: hostname, Organization: []string{"Kiali Test Infrastructure"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(30 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		DNSNames:              dnsNames,
		IPAddresses:           ips,
		SignatureAlgorithm:    x509.MLDSA65,
		PublicKeyAlgorithm:    x509.MLDSA,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, caCertificate.cert, key.Public(), caSigningKey)
	if err != nil {
		log.Fatalf("Cannot create ML-DSA server certificate: %v", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		log.Fatalf("Cannot parse ML-DSA server certificate: %v", err)
	}
	log.Printf("Generated ML-DSA-65 serving certificate (CN: %s)", template.Subject.CommonName)

	cert := tls.Certificate{
		Certificate: [][]byte{der, caCertificate.der},
		PrivateKey:  key,
		Leaf:        leaf,
	}
	return cert
}

// generateSigningKey creates the ML-DSA-65 key used to sign id_tokens.
func generateSigningKey() {
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		log.Fatalf("Cannot generate ML-DSA token signing key: %v", err)
	}
	signingJWK = jose.JSONWebKey{KeyID: signingKeyID, Key: key}
	log.Printf("Generated ML-DSA-65 token signing key (kid: %s)", signingKeyID)
}

func handleDiscovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, oidcDiscovery{
		Issuer:                            *issuer,
		AuthorizationEndpoint:             *issuer + "/oauth2/auth",
		TokenEndpoint:                     *issuer + "/oauth2/token",
		UserinfoEndpoint:                  *issuer + "/userinfo",
		JWKSURI:                           *issuer + "/.well-known/jwks.json",
		EndSessionEndpoint:                *issuer + "/oauth2/sessions/logout",
		ResponseTypesSupported:            []string{"code"},
		SubjectTypesSupported:             []string{"public"},
		IDTokenSigningAlgValuesSupported:  []string{"ML-DSA-65"},
		ScopesSupported:                   []string{"openid", "offline"},
		TokenEndpointAuthMethodsSupported: []string{"client_secret_basic", "client_secret_post"},
	})
}

func handleJWKS(w http.ResponseWriter, _ *http.Request) {
	// JSONWebKey.Public returns a full JSONWebKey whose Key is the *mldsa.PublicKey.
	// go-jose serializes it as an AKP JWK (RFC 9964), which is what Kiali's JWKS
	// parsing expects for ML-DSA tokens.
	writeJSON(w, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{signingJWK.Public()}})
}

func handleAuthorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("response_type") != "code" {
		oauthError(w, http.StatusBadRequest, "unsupported_response_type", "only response_type=code is supported")
		return
	}
	redirectURI := q.Get("redirect_uri")
	clientID := q.Get("client_id")
	if redirectURI == "" || clientID == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "redirect_uri and client_id are required")
		return
	}

	code := randomHex(32)
	authRequests.Store(code, authRequest{
		nonce:               q.Get("nonce"),
		codeChallenge:       q.Get("code_challenge"),
		codeChallengeMethod: q.Get("code_challenge_method"),
		redirectURI:         redirectURI,
		clientID:            clientID,
		expires:             time.Now().Add(codeLifetime),
	})

	sep := "?"
	if strings.Contains(redirectURI, "?") {
		sep = "&"
	}
	location := redirectURI + sep + "code=" + url.QueryEscape(code) + "&state=" + url.QueryEscape(q.Get("state"))
	http.Redirect(w, r, location, http.StatusFound)
}

func handleToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "cannot parse form")
		return
	}
	if r.Form.Get("grant_type") != "authorization_code" {
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "only grant_type=authorization_code is supported")
		return
	}
	code := r.Form.Get("code")
	stored, ok := authRequests.LoadAndDelete(code)
	if !ok {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "unknown or already used code")
		return
	}
	req := stored.(authRequest)
	if time.Now().After(req.expires) {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "code expired")
		return
	}

	// The client may authenticate via form fields or basic auth. Kiali sends a
	// client secret but the test IdP accepts any value.
	clientID := r.Form.Get("client_id")
	if clientID == "" {
		if basicUser, _, ok := r.BasicAuth(); ok {
			clientID = basicUser
		}
	}
	if clientID != "" && clientID != req.clientID {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "client_id does not match the authorization request")
		return
	}

	// Verify PKCE when a challenge was sent with the authorization request.
	if req.codeChallenge != "" {
		verifier := r.Form.Get("code_verifier")
		if verifier == "" {
			oauthError(w, http.StatusBadRequest, "invalid_grant", "PKCE code_verifier is required")
			return
		}
		if req.codeChallengeMethod != "S256" {
			oauthError(w, http.StatusBadRequest, "invalid_request", "only code_challenge_method=S256 is supported")
			return
		}
		sum := sha256.Sum256([]byte(verifier))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != req.codeChallenge {
			oauthError(w, http.StatusBadRequest, "invalid_grant", "PKCE verification failed")
			return
		}
	}

	now := time.Now()
	claims := map[string]any{
		"iss":   *issuer,
		"sub":   subjectEmail,
		"aud":   req.clientID,
		"email": subjectEmail,
		"iat":   now.Unix(),
		"exp":   now.Add(tokenLifetime).Unix(),
		"nonce": req.nonce,
		"azp":   req.clientID,
		"sid":   "mldsa-idp-test-session",
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.MLDSA65, Key: signingJWK}, nil)
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", fmt.Sprintf("cannot create signer: %v", err))
		return
	}
	idToken, err := jwt.Signed(signer).Claims(claims).Serialize()
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", fmt.Sprintf("cannot sign id_token: %v", err))
		return
	}

	writeJSON(w, map[string]any{
		"access_token": randomHex(32),
		"id_token":     idToken,
		"token_type":   "Bearer",
		"expires_in":   int(tokenLifetime.Seconds()),
		"scope":        "openid",
	})
}

func handleUserinfo(w http.ResponseWriter, _ *http.Request) {
	// Kiali only calls userinfo when it is configured to; the response does not
	// influence id_token validation. The test user is returned for any request.
	writeJSON(w, map[string]any{"sub": subjectEmail, "email": subjectEmail})
}

func handleLogout(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	location := q.Get("post_logout_redirect_uri")
	if location == "" {
		location = *issuer
	}
	if state := q.Get("state"); state != "" {
		sep := "?"
		if strings.Contains(location, "?") {
			sep = "&"
		}
		location += sep + "state=" + url.QueryEscape(state)
	}
	http.Redirect(w, r, location, http.StatusFound)
}

func handleCAPem(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/x-pem-file")
	_ = pem.Encode(w, &pem.Block{Type: "CERTIFICATE", Bytes: caCertificate.der})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("Failed to write JSON response: %v", err)
	}
}

func oauthError(w http.ResponseWriter, status int, code, description string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "error_description": description})
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		log.Fatalf("Random number generator failed: %v", err)
	}
	return fmt.Sprintf("%x", b)
}
