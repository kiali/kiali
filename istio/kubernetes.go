package istio

// Where you should put kubernetes related utilities.
// Some of these are here simply because they would
// cause circular imports if they went in the top
// level kubernetes package.

import (
	"context"

	"golang.org/x/exp/maps"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/models"
)

func GetHealthyIstiodPods(kubeCache ctrlclient.Reader, revision string, namespace string) ([]*corev1.Pod, error) {
	podLabels := map[string]string{
		config.IstioAppLabel:      istiodAppLabelValue,
		config.IstioRevisionLabel: revision,
	}

	podList := &corev1.PodList{}
	err := kubeCache.List(context.Background(), podList, ctrlclient.InNamespace(namespace), ctrlclient.MatchingLabels(podLabels))
	if err != nil {
		return nil, err
	}
	istiods := podList.Items

	healthyIstiods := make([]*corev1.Pod, 0, len(istiods))
	for i, istiod := range istiods {
		if istiod.Status.Phase == corev1.PodRunning {
			healthyIstiods = append(healthyIstiods, &istiods[i])
		}
	}

	return healthyIstiods, nil
}

// istiodContainerName is the name of the istiod container in the istiod pod.
const istiodContainerName = "discovery"

// IstiodImageID identifies the running discovery container's image. A configured
// image tag can be reused for a different binary, so it cannot identify a version sample.
func IstiodImageID(pod *corev1.Pod) string {
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.Name == istiodContainerName && cs.State.Running != nil {
			return cs.ImageID
		}
	}
	return ""
}

func GetHealthyIstiodRevisions(kubeCache ctrlclient.Reader, namespace string) ([]string, error) {
	podLabels := map[string]string{
		config.IstioAppLabel: istiodAppLabelValue,
	}

	podList := &corev1.PodList{}
	err := kubeCache.List(context.Background(), podList, ctrlclient.InNamespace(namespace), ctrlclient.MatchingLabels(podLabels))
	if err != nil {
		return nil, err
	}
	istiods := podList.Items

	healthyRevisions := make(map[string]bool)
	for i, istiod := range istiods {
		if istiod.Status.Phase == corev1.PodRunning {
			if revision, ok := istiods[i].Labels[config.IstioRevisionLabel]; ok {
				healthyRevisions[revision] = true
			}
		}
	}

	return maps.Keys(healthyRevisions), nil
}

func GetLatestPod(pods []*corev1.Pod) *corev1.Pod {
	if len(pods) == 0 {
		return nil
	}

	latestPod := pods[0]
	for _, pod := range pods {
		if pod.CreationTimestamp.After(latestPod.CreationTimestamp.Time) {
			latestPod = pod
		}
	}

	return latestPod
}

// GetRevision returns the revision of the controlplane that manages this namespace.
// If this namespace is in the mesh, meaning it either has an injection label,
// a revision label, or an ambient label, then it returns the revision label.
// When a namespace has an injection label or an ambient label with no rev label,
// it is managed by the default revision.
// If a namespace is out of the mesh, then the empty string is returned.
func GetRevision(namespace models.Namespace) string {
	const maistraMemberOfLabel = "maistra.io/member-of"
	const maistraIgnoreNamespaceLabel = "maistra.io/ignore-namespace"
	if _, hasMaistraIgnoreLabel := namespace.Labels[maistraIgnoreNamespaceLabel]; !hasMaistraIgnoreLabel {
		if memberOf, hasMemberOfLabel := namespace.Labels[maistraMemberOfLabel]; hasMemberOfLabel {
			return memberOf
		}
	}
	rev := namespace.Labels[config.IstioRevisionLabel]
	injectionEnabled := namespace.Labels[config.IstioInjectionLabelName] == models.IstioInjectionEnabledLabelValue
	// Injection label takes precedence over revision label.
	// Or if there's no rev label (or it is empty) and ambient is enabled then set to default.
	// TODO: Factor in exclude namespaces for cni for ambient.
	if injectionEnabled || (rev == "" && namespace.IsAmbient) {
		rev = "default"
	}

	return rev
}

// isUnlabeledAmbientNamespace reports whether namespace is enrolled in Ambient mode
// without an explicit non-empty revision, sidecar injection, or Maistra membership label.
func isUnlabeledAmbientNamespace(namespace models.Namespace) bool {
	const maistraMemberOfLabel = "maistra.io/member-of"
	const maistraIgnoreNamespaceLabel = "maistra.io/ignore-namespace"
	if _, hasMaistraIgnoreLabel := namespace.Labels[maistraIgnoreNamespaceLabel]; !hasMaistraIgnoreLabel {
		if _, hasMemberOfLabel := namespace.Labels[maistraMemberOfLabel]; hasMemberOfLabel {
			return false
		}
	}
	rev := namespace.Labels[config.IstioRevisionLabel]
	injectionEnabled := namespace.Labels[config.IstioInjectionLabelName] == models.IstioInjectionEnabledLabelValue
	return !injectionEnabled && rev == "" && namespace.IsAmbient
}

func GetIstiodRevisions(ctx context.Context, kubeCache ctrlclient.Reader, namespace string) ([]string, error) {
	podLabels := map[string]string{
		config.IstioAppLabel: istiodAppLabelValue,
	}

	podList := &appsv1.DeploymentList{}
	err := kubeCache.List(ctx, podList, ctrlclient.InNamespace(namespace), ctrlclient.MatchingLabels(podLabels))
	if err != nil {
		return nil, err
	}
	istiods := podList.Items

	istiodRevisions := make(map[string]bool)
	for i := range istiods {
		if revision, ok := istiods[i].Labels[config.IstioRevisionLabel]; ok {
			istiodRevisions[revision] = true
		}
	}

	return maps.Keys(istiodRevisions), nil
}
