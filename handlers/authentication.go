package handlers

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/tools/clientcmd/api"

	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/handlers/authentication"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/log"
	"github.com/kiali/kiali/util/httputil"
)

// AnonymousSessionID is the session ID used for anonymous/unauthenticated users.
// All anonymous users share this single session ID.
const AnonymousSessionID = "anonymous-shared"

type AuthenticationHandler struct {
	conf                *config.Config
	authController      authentication.AuthController
	homeClusterSAClient kubernetes.ClientInterface
	kialiSAClients      map[string]kubernetes.ClientInterface
	authRedirectHandler http.Handler
}

type AuthInfo struct {
	AuthorizationEndpoint           string            `json:"authorizationEndpoint,omitempty"`
	AuthorizationEndpointPerCluster map[string]string `json:"authorizationEndpointPerCluster,omitempty"`
	ImpersonationEnabled            bool              `json:"impersonationEnabled,omitempty"`
	LogoutEndpoint                  string            `json:"logoutEndpoint,omitempty"`
	LogoutRedirect                  string            `json:"logoutRedirect,omitempty"`
	SecretMissing                   bool              `json:"secretMissing,omitempty"`
	SessionInfo                     sessionInfo       `json:"sessionInfo"`
	Strategy                        string            `json:"strategy"`
}

type sessionClusterInfo struct {
	Name string `json:"name,omitempty"`
}

// sessionInfo represents all the logged in sessions across all clusters
// which could be different users for each cluster or the same user for all clusters
// depending on the authentication strategy. The top level username and expires fields
// represent the "kiali home cluster" session. This probably should change in the future
// where you don't need to login to the home cluster to login to other clusters.
type sessionInfo struct {
	// ClusterInfo represents the clusters you are logged into for this session.
	ClusterInfo map[string]sessionClusterInfo `json:"clusterInfo,omitempty"`
	ExpiresOn   string                        `json:"expiresOn,omitempty"`
	Username    string                        `json:"username,omitempty"`
}

func NewAuthenticationHandler(
	conf *config.Config,
	authController authentication.AuthController,
	homeClusterSAClient kubernetes.ClientInterface,
	authRedirectHandler http.Handler,
	kialiSAClients map[string]kubernetes.ClientInterface,
) AuthenticationHandler {
	return AuthenticationHandler{
		authController:      authController,
		authRedirectHandler: authRedirectHandler,
		conf:                conf,
		homeClusterSAClient: homeClusterSAClient,
		kialiSAClients:      kialiSAClients,
	}
}

func (aHandler *AuthenticationHandler) Handle(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Defense-in-depth: the Kiali-User header is server-internal; it is set
		// by the auth controllers from verified identities. Strip any
		// client-supplied copy so it can never be used to spoof a user for
		// audit logging or AI feature access control.
		r.Header.Del("Kiali-User")

		// Defense-in-depth: strip user-supplied impersonation headers for all
		// strategies except header, where a trusted proxy provides them.
		if aHandler.conf.Auth.Strategy != config.AuthStrategyHeader {
			r.Header.Del("Impersonate-User")
			r.Header.Del("Impersonate-Group")
			for key := range r.Header {
				if strings.HasPrefix(key, "Impersonate-Extra-") {
					r.Header.Del(key)
				}
			}
		}

		statusCode := http.StatusOK
		userSessions := make(authentication.UserSessions)

		switch authStrategy := aHandler.conf.Auth.Strategy; authStrategy {
		case config.AuthStrategyToken, config.AuthStrategyOpenId, config.AuthStrategyOpenshift, config.AuthStrategyHeader:
			sessions, err := aHandler.authController.ValidateSession(r, w)
			if err != nil {
				if errors.Is(err, authentication.ErrSessionNotFound) || errors.Is(err, authentication.ErrSubjectMismatch) {
					// Session doesn't exist or has an integrity violation - user needs to authenticate
					statusCode = http.StatusUnauthorized
				} else if errors.Is(err, authentication.ErrNotInAllowlist) {
					statusCode = http.StatusForbidden
					log.Warningf("Impersonation allowlist denied access [client: %s]: %s", r.RemoteAddr, err.Error())
				} else if errors.Is(err, authentication.ErrImpersonationDenied) {
					statusCode = http.StatusUnauthorized
				} else if k8serrors.IsUnauthorized(err) {
					// Kubernetes API rejected the token as invalid/expired.
					// This can occur when ValidateSession calls GetNamespaces, which makes K8s API calls.
					statusCode = http.StatusUnauthorized
				} else if k8serrors.IsForbidden(err) {
					// Token is valid but user lacks sufficient RBAC privileges.
					// Note: This may not always bubble up from ValidateSession because:
					// - In ClusterWideAccess mode, Forbidden errors trigger a fallback to Kiali SA
					// - In non-CWA mode, Forbidden errors on individual namespaces are caught and logged
					// However, this check is still useful for cases where the fallback fails or
					// for other K8s API calls that may return Forbidden.
					statusCode = http.StatusForbidden
					log.Errorf("User does not have sufficient privileges [client: %s]: %s", r.RemoteAddr, err.Error())
				} else {
					// Unexpected server error during validation
					log.Errorf("Failed to validate session [client: %s]: %s", r.RemoteAddr, err.Error())
					statusCode = http.StatusInternalServerError
				}
			} else {
				userSessions = sessions
				statusCode = http.StatusOK
			}
		case config.AuthStrategyAnonymous:
			log.Tracef("Access to the server endpoint is not secured with credentials - letting request come in. Url: [%s]", r.URL.String())
			for cluster, client := range aHandler.kialiSAClients {
				userSessions[cluster] = &authentication.UserSessionData{
					AuthInfo:  &api.AuthInfo{Token: client.GetToken()},
					SessionID: AnonymousSessionID, // All anonymous users share a single session ID
				}
			}
		}

		switch statusCode {
		case http.StatusOK:
			if len(userSessions) == 0 {
				http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
				log.Errorf("No active user session [client: %s]: %v", r.RemoteAddr, http.StatusBadRequest)
				return
			}
			ctx := authentication.SetAuthInfoContext(r.Context(), userSessions.GetAuthInfos())
			// Extract session ID from home cluster session and put it in context for graph caching
			// SessionID may be empty for 3rd-party auth (e.g., OpenShift Bearer header/oauth_token)
			if homeSession, ok := userSessions[aHandler.conf.KubernetesConfig.ClusterName]; ok {
				ctx = authentication.SetSessionIDContext(ctx, homeSession.SessionID)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		case http.StatusUnauthorized:
			err := aHandler.authController.TerminateSession(r, w)
			if err != nil {
				log.Errorf("Failed to clean a stale session [client: %s]: %s", r.RemoteAddr, err.Error())
			}
			http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
		case http.StatusForbidden:
			// User is authenticated but lacks privileges - don't terminate session
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		default:
			http.Error(w, http.StatusText(statusCode), statusCode)
			log.Errorf("Cannot send response to user [client: %s]: %v", r.RemoteAddr, statusCode)
		}
	})
}

func (aHandler *AuthenticationHandler) HandleUnauthenticated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authInfos := make(map[string]*api.AuthInfo)
		for cluster := range aHandler.kialiSAClients {
			authInfos[cluster] = &api.AuthInfo{Token: ""}
		}
		ctx := authentication.SetAuthInfoContext(r.Context(), authInfos)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func Authenticate(conf *config.Config, authController authentication.AuthController) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch conf.Auth.Strategy {
		case config.AuthStrategyToken, config.AuthStrategyOpenId, config.AuthStrategyOpenshift, config.AuthStrategyHeader:
			response, err := authController.Authenticate(r, w)
			if err != nil {
				if e, ok := err.(*authentication.AuthenticationFailureError); ok {
					status := http.StatusUnauthorized
					if e.HttpStatus != 0 {
						status = e.HttpStatus
					}
					if e.Detail != nil {
						log.Warningf("Authentication failure [%s] [client: %s]: %v", e.Reason, r.RemoteAddr, e.Detail)
					}
					RespondWithError(w, status, e.Reason)
				} else {
					log.Errorf("Unexpected authentication error [client: %s]: %s", r.RemoteAddr, err.Error())
					RespondWithError(w, http.StatusInternalServerError, "Internal server error")
				}
			} else {
				// Only logins are audited. The one exception is the openshift strategy's
				// GET /api/authenticate, which is a session check rather than a login and
				// must not produce login audit events; every real login - including the
				// header strategy's GET, which creates a session - is audited.
				if conf.Server.AuditLog && (conf.Auth.Strategy != config.AuthStrategyOpenshift || r.Method != http.MethodGet) {
					event := log.FromRequest(r).Info().
						Str("user", response.Username).
						Str("client", r.RemoteAddr)
					if response.AuthInfo != nil {
						tokenFingerprint := fmt.Sprintf("%x", sha256.Sum256([]byte(response.AuthInfo.Token)))[:16]
						event = event.Str("token", tokenFingerprint)
					}
					event.Msg("AUDIT: Login successful")
				}
				RespondWithJSONIndent(w, http.StatusOK, response)
			}
		case config.AuthStrategyAnonymous:
			log.Warning("Authentication attempt with anonymous access enabled.")
		default:
			message := fmt.Sprintf("Cannot authenticate users, because strategy <%s> is unknown.", conf.Auth.Strategy)
			log.Errorf("%s", message)
			RespondWithError(w, http.StatusInternalServerError, message)
		}
	}
}

func AuthenticationInfo(conf *config.Config, authController authentication.AuthController, clusters []string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var response AuthInfo

		response.Strategy = conf.Auth.Strategy

		switch conf.Auth.Strategy {
		case config.AuthStrategyOpenshift:
			response.AuthorizationEndpoint = fmt.Sprintf("%s/api/auth/redirect", httputil.GuessKialiURL(conf, r))
			if conf.Auth.OpenShift.Impersonation.Enabled {
				response.ImpersonationEnabled = true
			} else {
				response.AuthorizationEndpointPerCluster = make(map[string]string)
				for _, cluster := range clusters {
					response.AuthorizationEndpointPerCluster[cluster] = fmt.Sprintf("%s/api/auth/redirect/%s", httputil.GuessKialiURL(conf, r), cluster)
				}
			}
		case config.AuthStrategyOpenId:
			// Do the redirection through an intermediary own endpoint
			response.AuthorizationEndpoint = fmt.Sprintf("%s/api/auth/openid_redirect",
				httputil.GuessKialiURL(conf, r))
		}

		if conf.Auth.Strategy != config.AuthStrategyAnonymous {
			sessions, err := authController.ValidateSession(r, w)
			if err != nil {
				log.Debugf("Unable to validate session: %v", err)
			}

			response.SessionInfo.ClusterInfo = make(map[string]sessionClusterInfo)
			// TODO: Handle different usernames and expiration dates for different sessions.
			for cluster, session := range sessions {
				response.SessionInfo.ClusterInfo[cluster] = sessionClusterInfo{Name: cluster}
				if cluster == conf.KubernetesConfig.ClusterName {
					response.SessionInfo.ExpiresOn = session.ExpiresOn.Format(time.RFC1123Z)
					response.SessionInfo.Username = session.Username
				}
			}
		}

		RespondWithJSON(w, http.StatusOK, response)
	}
}

func Logout(conf *config.Config, authController authentication.AuthController) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if conf.Auth.Strategy == config.AuthStrategyAnonymous {
			if conf.Server.AuditLog {
				log.FromRequest(r).Info().
					Str("client", r.RemoteAddr).
					Msg("AUDIT: Logout requested (anonymous strategy)")
			}
			RespondWithCode(w, http.StatusNoContent)
		} else {
			err := authController.TerminateSession(r, w)
			if lr, ok := err.(*authentication.LogoutRedirect); ok {
				if conf.Server.AuditLog {
					log.FromRequest(r).Info().
						Str("client", r.RemoteAddr).
						Msg("AUDIT: Logout completed (redirecting to IdP)")
				}
				RespondWithJSON(w, http.StatusOK, map[string]string{"redirect_url": lr.RedirectURL})
			} else if err != nil {
				log.Errorf("Logout failed [client: %s]: %s", r.RemoteAddr, err.Error())
				if e, ok := err.(*authentication.TerminateSessionError); ok {
					RespondWithError(w, e.HttpStatus, e.Error())
				} else {
					RespondWithError(w, http.StatusInternalServerError, "Internal server error")
				}
			} else {
				if conf.Server.AuditLog {
					log.FromRequest(r).Info().
						Str("client", r.RemoteAddr).
						Msg("AUDIT: Logout completed")
				}
				RespondWithCode(w, http.StatusNoContent)
			}
		}
	}
}
