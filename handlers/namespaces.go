package handlers

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/kiali/kiali/business"
	"github.com/kiali/kiali/cache"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/handlers/queryparams"
	"github.com/kiali/kiali/istio"
	"github.com/kiali/kiali/kubernetes"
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
