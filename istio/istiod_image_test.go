package istio

import (
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
)

func istiodPod(image, imageID string) *corev1.Pod {
	return &corev1.Pod{
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{Name: istiodContainerName, Image: image}},
		},
		Status: corev1.PodStatus{
			ContainerStatuses: []corev1.ContainerStatus{{Name: istiodContainerName, ImageID: imageID}},
		},
	}
}

func TestSameIstiodImage(t *testing.T) {
	cases := map[string]struct {
		pods     []*corev1.Pod
		expected bool
	}{
		"single replica": {
			pods:     []*corev1.Pod{istiodPod("istio/pilot:1.28.0", "sha256:aaa")},
			expected: true,
		},
		"replicas on the same image": {
			pods:     []*corev1.Pod{istiodPod("istio/pilot:1.28.0", "sha256:aaa"), istiodPod("istio/pilot:1.28.0", "sha256:aaa")},
			expected: true,
		},
		"rollout with different images": {
			pods:     []*corev1.Pod{istiodPod("istio/pilot:1.27.3", "sha256:bbb"), istiodPod("istio/pilot:1.28.0", "sha256:aaa")},
			expected: false,
		},
		"same tag re-pushed with different content": {
			pods:     []*corev1.Pod{istiodPod("istio/pilot:1.28.0", "sha256:aaa"), istiodPod("istio/pilot:1.28.0", "sha256:ccc")},
			expected: false,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.expected, SameIstiodImage(tc.pods))
		})
	}
}
