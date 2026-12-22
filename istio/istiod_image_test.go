package istio

import (
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
)

func TestIstiodImageID(t *testing.T) {
	pod := &corev1.Pod{
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{Name: istiodContainerName, Image: "istio/pilot:stable"}},
		},
		Status: corev1.PodStatus{
			ContainerStatuses: []corev1.ContainerStatus{
				{Name: "sidecar", ImageID: "sha256:sidecar", State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}},
				{Name: istiodContainerName, ImageID: "sha256:old"},
			},
		},
	}
	assert.Empty(t, IstiodImageID(pod))

	discovery := &pod.Status.ContainerStatuses[1]
	discovery.State.Running = &corev1.ContainerStateRunning{}
	discovery.ImageID = ""
	assert.Empty(t, IstiodImageID(pod))

	discovery.ImageID = "sha256:current"
	assert.Equal(t, "sha256:current", IstiodImageID(pod))
}
