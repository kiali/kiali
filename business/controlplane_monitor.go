package business

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/utils/lru"

	"github.com/kiali/kiali/cache"
	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/istio"
	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/log"
	"github.com/kiali/kiali/models"
)

// ControlPlaneMonitor is an interface for the control plane monitor.
// This is an interface solely for testing purposes since we need to mock
// out portforwarding and polling.
type ControlPlaneMonitor interface {
	PollIstiodForProxyStatus(ctx context.Context)
	// RefreshIstioCache should update the kiali cache's istio related stores.
	RefreshIstioCache(ctx context.Context) error
}

func NewControlPlaneMonitor(cache cache.KialiCache, clientFactory kubernetes.ClientFactory, conf *config.Config, discovery istio.MeshDiscovery) *controlPlaneMonitor {
	return &controlPlaneMonitor{
		cache:           cache,
		clientFactory:   clientFactory,
		conf:            conf,
		discovery:       discovery,
		istiodVersions:  lru.New(128),
		logger:          log.Logger().With().Str("component", "controlplane-monitor").Logger(),
		pollingInterval: time.Duration(conf.ExternalServices.Istio.IstiodPollingIntervalSeconds) * time.Second,
	}
}

// controlPlaneMonitor periodically scrapes the running Istiod replicas for
// the discovered control planes and publishes their proxy status to the cache.
type controlPlaneMonitor struct {
	// Where we store the proxy status.
	cache cache.KialiCache
	// Used for getting the Kiali Service Account clients for all clusters.
	// Since these can change when clusters are added/removed we want to get
	// these directly from the client factory rather than passing in a static list.
	clientFactory kubernetes.ClientFactory
	conf          *config.Config
	discovery     istio.MeshDiscovery
	// Versions belong to running images. Bound the cache because rollouts introduce new image IDs.
	istiodVersions  *lru.Cache
	logger          zerolog.Logger
	pollingInterval time.Duration
}

type istiodVersionKey struct {
	cluster   string
	imageID   string
	namespace string
}

type istiodVersionSample struct {
	retryAfter time.Time
	version    string
}

const (
	istiodVersionRetryDelay    = time.Minute
	istiodVersionSampleTimeout = 3 * time.Second
)

// RefreshIstioCache will scrape the debug endpoint(s) of istiod a single time
// and update the kialiCache with proxy status from /debug/syncz.
func (p *controlPlaneMonitor) RefreshIstioCache(ctx context.Context) error {
	p.logger.Debug().Msg("Scraping istiod for debug info")
	ctx, cancel := context.WithTimeout(ctx, p.pollingInterval)
	defer cancel()

	mesh, err := p.discovery.Mesh(ctx)
	if err != nil {
		return fmt.Errorf("unable to get mesh when refreshing istio cache: %s", err)
	}

	revisionsPerCluster := map[string][]models.ControlPlane{}
	for _, controlPlane := range mesh.ControlPlanes {
		clusterName := controlPlane.Cluster.Name
		revisionsPerCluster[clusterName] = append(revisionsPerCluster[clusterName], controlPlane)
	}

	var proxyStatus []*kubernetes.ProxyStatus
	for cluster, controlPlanes := range revisionsPerCluster {
		log := p.logger.With().Str("cluster", cluster).Logger()
		client := p.clientFactory.GetSAClient(cluster)
		if client == nil {
			log.Error().Msg("client for cluster does not exist")
			continue
		}

		interval := p.pollingInterval / 2

		for _, controlPlane := range controlPlanes {
			log := log.With().Str("revision", controlPlane.Revision).Logger()
			if controlPlane.Status != kubernetes.ComponentHealthy {
				log.Warn().Msg("Skipping controlplane because it is not healthy.")
				if controlPlane.Status == kubernetes.ComponentUnreachable {
					log.Warn().Msg("unable to proxy Istiod pods. " +
						"Make sure your Kubernetes API server has access to the Istio control plane through 8080 port")
				}
				continue
			}

			pstatus, err := p.getProxyStatusWithRetry(log.WithContext(ctx), interval, client, controlPlane)
			if err != nil {
				log.Warn().Msgf("Unable to get proxy status from istiod. Proxy status may be stale: %s", err)
				continue
			}
			proxyStatus = append(proxyStatus, pstatus...)
		}
	}

	p.cache.SetPodProxyStatus(proxyStatus)

	return nil
}

// servingIstiodVersionKey requires a known running image shared by all selected replicas.
// A mesh version can outlive the Istiod that reported it.
func servingIstiodVersionKey(controlPlane models.ControlPlane, istiods []*corev1.Pod) istiodVersionKey {
	if len(istiods) == 0 {
		return istiodVersionKey{}
	}
	imageID := istio.IstiodImageID(istiods[0])
	if imageID == "" {
		return istiodVersionKey{}
	}
	for _, pod := range istiods[1:] {
		if istio.IstiodImageID(pod) != imageID {
			return istiodVersionKey{}
		}
	}
	return istiodVersionKey{cluster: controlPlane.Cluster.Name, imageID: imageID, namespace: controlPlane.IstiodNamespace}
}

func (p *controlPlaneMonitor) cachedIstiodVersion(key istiodVersionKey) (string, bool) {
	if cached, ok := p.istiodVersions.Get(key); ok {
		sample := cached.(istiodVersionSample)
		if sample.retryAfter.IsZero() || time.Now().Before(sample.retryAfter) {
			return sample.version, true
		}
	}
	return "", false
}

func (p *controlPlaneMonitor) sampleIstiodVersion(ctx context.Context, client kubernetes.ClientInterface, key istiodVersionKey, pod *corev1.Pod, get kubernetes.ForwardedGet) string {
	// The optional lookup and its verification share a short budget so they do
	// not hold up already collected proxy status for the full HTTP timeout.
	ctx, cancel := context.WithTimeout(ctx, istiodVersionSampleTimeout)
	defer cancel()

	version, err := readIstiodReleaseVersion(ctx, client, pod, get)
	sample := istiodVersionSample{version: version}
	if err != nil {
		zerolog.Ctx(ctx).Debug().Err(err).Str("pod", pod.Name).Msg("Unable to verify Istiod version")
		sample.retryAfter = time.Now().Add(istiodVersionRetryDelay)
	}
	p.istiodVersions.Add(key, sample)
	return version
}

func readIstiodReleaseVersion(ctx context.Context, client kubernetes.ClientInterface, pod *corev1.Pod, get kubernetes.ForwardedGet) (string, error) {
	rawVersion, err := get(ctx, "/version")
	if err != nil {
		return "", err
	}

	// Confirm the source again before caching the response. The pod may have
	// been replaced or restarted since the port-forward was set up.
	current, err := client.Kube().CoreV1().Pods(pod.Namespace).Get(ctx, pod.Name, metav1.GetOptions{})
	if err != nil {
		return "", err
	}
	if current.UID != pod.UID || istio.IstiodImageID(current) != istio.IstiodImageID(pod) {
		return "", errors.New("Istiod pod or image changed during version lookup")
	}
	version := istio.ParseIstiodVersion(string(rawVersion))
	if !istio.IsUpstreamIstio(version) {
		return "", nil
	}
	return version.Version, nil
}

func (p *controlPlaneMonitor) PollIstiodForProxyStatus(ctx context.Context) {
	log := p.logger
	log.Debug().Msgf("Starting polling istiod(s) every %d seconds for proxy status", p.conf.ExternalServices.Istio.IstiodPollingIntervalSeconds)

	// Prime the pump once by calling refresh immediately here. Any errors are just logged
	// because they could be transient and we'll try again on the next interval.
	if err := p.RefreshIstioCache(ctx); err != nil {
		log.Error().Msgf("Unable to refresh istio cache: %s", err)
	}

	go func() {
		for {
			select {
			case <-ctx.Done():
				log.Debug().Msg("Stopping polling for istiod(s) proxy status")
				return
			case <-time.After(p.pollingInterval):
				if err := p.RefreshIstioCache(ctx); err != nil {
					log.Error().Msgf("Unable to refresh istio cache: %s", err)
				}
			}
		}
	}()
}

func (p *controlPlaneMonitor) getProxyStatusWithRetry(ctx context.Context, interval time.Duration, client kubernetes.ClientInterface, controlPlane models.ControlPlane) ([]*kubernetes.ProxyStatus, error) {
	log := zerolog.Ctx(ctx)
	var (
		proxyStatus []*kubernetes.ProxyStatus
		err         error
	)
	retryErr := wait.PollUntilContextCancel(ctx, interval, true, func(ctx context.Context) (bool, error) {
		log.Debug().Msgf("Getting proxy status from istiod")
		proxyStatus, err = p.getProxyStatus(ctx, client, controlPlane)
		if err != nil {
			return false, nil
		}

		return true, nil
	})
	if retryErr != nil {
		// Inner error may not be set if the operation timed out.
		if err == nil {
			err = retryErr
		}
		log.Warn().Msgf("Error getting proxy status from istiod. Proxy status may be stale. Err: %v", err)
		return nil, err
	}

	return proxyStatus, nil
}

func getIstiodDebugStatus(client kubernetes.ClientInterface, healthyIstiods []*corev1.Pod, monitoringPort int, debugPath string, onReport func(snapshot, live *corev1.Pod, get kubernetes.ForwardedGet)) (map[string][]byte, error) {
	wg := sync.WaitGroup{}
	wg.Add(len(healthyIstiods))
	errChan := make(chan error, len(healthyIstiods))
	syncChan := make(chan map[string][]byte, len(healthyIstiods))

	result := map[string][]byte{}
	for _, istiod := range healthyIstiods {
		go func() {
			defer wg.Done()

			// The 15014 port on Istiod is open for control plane monitoring.
			// Here's the Istio doc page about the port usage by istio:
			// https://istio.io/latest/docs/ops/deployment/requirements/#ports-used-by-istio
			err := client.WithPodPortForward(istiod.Namespace, istiod.Name, monitoringPort, func(live *corev1.Pod, get kubernetes.ForwardedGet) error {
				res, err := get(context.Background(), debugPath)
				if err != nil {
					return err
				}
				syncChan <- map[string][]byte{istiod.Name: res}
				if onReport != nil {
					onReport(istiod, live, get)
				}
				return nil
			})
			if err != nil {
				errChan <- fmt.Errorf("%s: %s", istiod.Name, err.Error())
			}
		}()
	}

	wg.Wait()
	close(errChan)
	close(syncChan)

	errs := ""
	for err := range errChan {
		if errs != "" {
			errs = errs + "; "
		}
		errs = errs + err.Error()
	}
	errs = "Error fetching the proxy-status in the following pods: " + errs

	for status := range syncChan {
		for pilot, sync := range status {
			result[pilot] = sync
		}
	}

	if len(result) > 0 {
		return result, nil
	} else {
		return nil, errors.New(errs)
	}
}

func parseProxyStatus(statuses map[string][]byte, controlPlane kubernetes.ProxyControlPlane) ([]*kubernetes.ProxyStatus, error) {
	var fullStatus []*kubernetes.ProxyStatus
	for pilot, status := range statuses {
		var ss []*kubernetes.ProxyStatus
		err := json.Unmarshal(status, &ss)
		if err != nil {
			return nil, err
		}
		for _, s := range ss {
			s.Pilot = pilot
			s.ControlPlane = controlPlane
		}
		fullStatus = append(fullStatus, ss...)
	}
	return fullStatus, nil
}

func (p *controlPlaneMonitor) getProxyStatus(ctx context.Context, client kubernetes.ClientInterface, controlPlane models.ControlPlane) ([]*kubernetes.ProxyStatus, error) {
	log := zerolog.Ctx(ctx)
	const synczPath = "/debug/syncz"

	kubeCache, err := p.cache.GetKubeCache(client.ClusterInfo().Name)
	if err != nil {
		return nil, err
	}

	istiods, err := istio.GetHealthyIstiodPods(kubeCache, controlPlane.Revision, controlPlane.IstiodNamespace)
	if err != nil {
		return nil, err
	}

	var version string
	var identityChanged atomic.Bool
	var onReport func(snapshot, live *corev1.Pod, get kubernetes.ForwardedGet)
	if key := servingIstiodVersionKey(controlPlane, istiods); key.imageID != "" {
		var cached bool
		version, cached = p.cachedIstiodVersion(key)
		var sampling atomic.Bool
		onReport = func(snapshot, live *corev1.Pod, get kubernetes.ForwardedGet) {
			// The pod read during forwarding setup can be newer than the informer.
			if live == nil || live.UID != snapshot.UID || istio.IstiodImageID(live) != key.imageID {
				identityChanged.Store(true)
				return
			}
			// Sample once, through a successful scrape's still-open forward.
			if !cached && ctx.Err() == nil && sampling.CompareAndSwap(false, true) {
				version = p.sampleIstiodVersion(ctx, client, key, live, get)
			}
		}
	}

	debugStatus, err := getIstiodDebugStatus(client, istiods, controlPlane.MonitoringPort, synczPath, onReport)
	if err != nil {
		log.Error().Msgf("Failed to call Istiod endpoint %s error: %s", synczPath, err)
		return nil, err
	}
	if identityChanged.Load() {
		version = ""
	}

	serving := kubernetes.ProxyControlPlane{
		Cluster:  controlPlane.Cluster.Name,
		Revision: controlPlane.Revision,
		Version:  version,
	}
	return parseProxyStatus(debugStatus, serving)
}

// Interface guards
var _ ControlPlaneMonitor = &controlPlaneMonitor{}
