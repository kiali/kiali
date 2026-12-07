package handlers

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/kiali/kiali/business"
	"github.com/kiali/kiali/cache"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/grafana"
	"github.com/kiali/kiali/handlers/queryparams"
	"github.com/kiali/kiali/istio"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/log"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/prometheus"
	"github.com/kiali/kiali/tracing"
)

func NamespaceList(conf *config.Config, kialiCache cache.KialiCache, clientFactory kubernetes.ClientFactory, discovery istio.MeshDiscovery) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userClients, err := getUserClients(r, clientFactory)
		if err != nil {
			RespondWithError(w, http.StatusInternalServerError, "Services initialization error: "+err.Error())
			return
		}

		namespace := business.NewNamespaceService(kialiCache, conf, discovery, clientFactory.GetSAClients(), userClients)

		namespaces, err := namespace.GetNamespaces(r.Context())
		if err != nil {
			handleErrorResponse(w, err)
			return
		}

		RespondWithJSON(w, http.StatusOK, namespaces)
	}
}

func NamespaceInfo(conf *config.Config, cache cache.KialiCache, clientFactory kubernetes.ClientFactory, discovery istio.MeshDiscovery) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if err := queryparams.RejectUnknown(query, "clusterName"); err != nil {
			RespondWithQueryParamError(w, err.Error())
			return
		}
		vars := mux.Vars(r)
		namespace := vars["namespace"]
		cluster := queryparams.ClusterName(conf, query)

		userClients, err := getUserClients(r, clientFactory)
		if err != nil {
			RespondWithError(w, http.StatusInternalServerError, err.Error())
			return
		}

		namespaceService := business.NewNamespaceService(cache, conf, discovery, clientFactory.GetSAClients(), userClients)
		namespaceInfo, err := namespaceService.GetClusterNamespace(r.Context(), namespace, cluster)
		if err != nil {
			if business.IsAccessibleError(err) {
				respondNamespaceAccessError(w, err)
				return
			}
			handleErrorResponse(w, err)
			return
		}

		RespondWithJSON(w, http.StatusOK, namespaceInfo)
	}
}

// NamespaceValidationSummary is the API handler to fetch validations summary to be displayed.
// It is related to all the Istio Objects within the namespace
func NamespaceValidationSummary(
	conf *config.Config,
	kialiCache cache.KialiCache,
	clientFactory kubernetes.ClientFactory,
	prom prometheus.ClientInterface,
	cpm business.ControlPlaneMonitor,
	traceClientLoader func() tracing.ClientInterface,
	grafana *grafana.Service,
	discovery *istio.Discovery,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if err := queryparams.RejectUnknown(query, "clusterName"); err != nil {
			RespondWithQueryParamError(w, err.Error())
			return
		}
		vars := mux.Vars(r)
		namespace := vars["namespace"]

		cluster := queryparams.ClusterName(conf, query)

		business, err := getLayer(r, conf, kialiCache, clientFactory, cpm, prom, traceClientLoader, grafana, discovery)
		if err != nil {
			RespondWithError(w, http.StatusInternalServerError, "Services initialization error: "+err.Error())
			return
		}

		// A clusterName naming no cluster Kiali knows is a client error, the
		// same guard the Istio config permissions endpoint applies — not the
		// misleading "namespace not accessible" (403) the unvalidated param
		// produced in single-cluster installs.
		if !business.Mesh.IsValidCluster(cluster) {
			RespondWithError(w, http.StatusBadRequest, "Cluster ["+cluster+"] does not exist")
			return
		}

		var validationSummary models.IstioValidationSummary

		// Single-cluster mesh: discovery is the single source of truth for the
		// cluster to query — the clusterName param does not steer it, mirroring
		// the multi-cluster branch where the discovered set drives the query.
		// An inaccessible namespace is a 403 through the business gate.
		// Multi-cluster: merge the summaries of the clusters where the
		// namespace is in the user's accessible set (the param does not steer
		// here either), and 403 when it is accessible nowhere.
		clusters := discovery.Clusters()
		if len(clusters) == 1 {
			istioConfigValidationResults, errValidations := business.Validations.GetValidationsForNamespace(r.Context(), clusters[0].Name, namespace)
			if errValidations != nil {
				handleErrorResponse(w, errValidations)
				return
			}
			validationSummary = *istioConfigValidationResults.SummarizeValidation(namespace, clusters[0].Name)
		} else {
			accessibleNowhere := true
			for _, cl := range clusters {
				_, errNs := business.Namespace.GetClusterNamespace(r.Context(), namespace, cl.Name)
				if errNs == nil {
					accessibleNowhere = false
					clusterIstioConfigValidationResults, errValidations := business.Validations.GetValidationsForNamespace(r.Context(), cl.Name, namespace)
					if errValidations != nil {
						// A single cluster's validation failure must not fail
						// the merged view (remote-cluster tolerance), but it
						// is logged rather than silently swallowed.
						log.FromRequest(r).Error().Msgf("Error fetching validations for namespace [%s] in cluster [%s]: %s", namespace, cl.Name, errValidations.Error())
						continue
					}
					// Summarize against the cluster the entries came from: a
					// merged result set filtered through a single cluster name
					// would drop every other cluster's entries from the counts.
					clusterSummary := clusterIstioConfigValidationResults.SummarizeValidation(namespace, cl.Name)
					validationSummary.Errors += clusterSummary.Errors
					validationSummary.ObjectCount += clusterSummary.ObjectCount
					validationSummary.Warnings += clusterSummary.Warnings
				}
			}
			if accessibleNowhere {
				respondNamespaceNotAccessible(w, namespace)
				return
			}
			validationSummary.Namespace = namespace
			validationSummary.Cluster = cluster
		}

		RespondWithJSON(w, http.StatusOK, validationSummary)
	}
}

// NamespaceUpdate is the API to perform a patch on a Namespace configuration
func NamespaceUpdate(conf *config.Config, kialiCache cache.KialiCache, clientFactory kubernetes.ClientFactory, discovery istio.MeshDiscovery) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		params := mux.Vars(r)
		namespace := params["namespace"]
		body, err := boundedReadAll(r)
		if err != nil {
			RespondWithError(w, http.StatusBadRequest, "Update request with bad update patch: "+err.Error())
			return
		}
		defer r.Body.Close()

		jsonPatch := string(body)

		query := r.URL.Query()
		if err := queryparams.RejectUnknown(query, "clusterName"); err != nil {
			RespondWithQueryParamError(w, err.Error())
			return
		}
		cluster := queryparams.ClusterName(conf, query)

		userClients, err := getUserClients(r, clientFactory)
		if err != nil {
			RespondWithError(w, http.StatusInternalServerError, "Services initialization error: "+err.Error())
			return
		}

		namespaceService := business.NewNamespaceService(kialiCache, conf, discovery, clientFactory.GetSAClients(), userClients)
		ns, err := namespaceService.UpdateNamespace(r.Context(), namespace, jsonPatch, cluster)
		if err != nil {
			handleErrorResponse(w, err)
			return
		}
		audit(r, "UPDATE", namespace, "n/a", "Namespace Update. Patch: "+jsonPatch)
		RespondWithJSON(w, http.StatusOK, ns)
	}
}
