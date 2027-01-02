package cache_test

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kiali/kiali/cache"
	"github.com/kiali/kiali/kubernetes"
)

func TestGetPodTrimmed(t *testing.T) {
	require := require.New(t)
	ts := metav1.NewTime(time.Date(2026, 4, 21, 16, 55, 25, 0, time.UTC))
	obj := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Annotations:       map[string]string{"c": "d"},
			CreationTimestamp: ts,
			Labels:            map[string]string{"a": "b"},
			Name:              "foo",
			Namespace:         "test",
			OwnerReferences: []metav1.OwnerReference{
				{
					Name: "o",
				},
			},
			UID: "pod-uid",
		},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{
				{
					Name: "test",
				},
			},
			InitContainers: []corev1.Container{
				{
					Name: "test",
				},
			},
			ServiceAccountName: "testsa",
			Hostname:           "host.com",
		},
		Status: corev1.PodStatus{
			Phase:   "testphase",
			Message: "testmessage",
			Reason:  "reason",
			InitContainerStatuses: []corev1.ContainerStatus{
				{
					Name: "initstatus",
				},
			},
			ContainerStatuses: []corev1.ContainerStatus{
				{
					Name: "status",
				},
			},
		},
	}
	want := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Annotations:       map[string]string{"c": "d"},
			CreationTimestamp: ts,
			Labels:            map[string]string{"a": "b"},
			Name:              "foo",
			Namespace:         "test",
			OwnerReferences: []metav1.OwnerReference{
				{
					Name: "o",
				},
			},
			UID: "pod-uid",
		},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{
				{
					Name: "test",
				},
			},
			InitContainers: []corev1.Container{
				{
					Name: "test",
				},
			},
			ServiceAccountName: "testsa",
			Hostname:           "host.com",
		},
		Status: corev1.PodStatus{
			Phase:   "testphase",
			Message: "testmessage",
			Reason:  "reason",
			InitContainerStatuses: []corev1.ContainerStatus{
				{
					Name: "initstatus",
				},
			},
			ContainerStatuses: []corev1.ContainerStatus{
				{
					Name: "status",
				},
			},
		},
	}

	got, err := cache.TransformPod(obj)
	require.NoError(err)

	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatal(diff)
	}
}

func TestGetServiceTrimmed(t *testing.T) {
	require := require.New(t)
	ts := metav1.NewTime(time.Date(2026, 4, 21, 16, 55, 25, 0, time.UTC))
	obj := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Annotations:       map[string]string{"c": "d"},
			CreationTimestamp: ts,
			Labels:            map[string]string{"a": "b"},
			Name:              "foo",
			Namespace:         "test",
			OwnerReferences: []metav1.OwnerReference{
				{
					Name: "o",
				},
			},
			ResourceVersion: "v1",
		},
		Spec: corev1.ServiceSpec{
			Selector: map[string]string{"a": "b"},
			Ports: []corev1.ServicePort{
				{
					Name: "test",
					Port: 8080,
				},
			},
			Type:         kubernetes.ServiceType,
			ExternalName: "test",
			ClusterIP:    "127.0.0.1",
		},
	}
	want := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Annotations:       map[string]string{"c": "d"},
			CreationTimestamp: ts,
			Labels:            map[string]string{"a": "b"},
			Name:              "foo",
			Namespace:         "test",
			OwnerReferences: []metav1.OwnerReference{
				{
					Name: "o",
				},
			},
			ResourceVersion: "v1",
		},
		Spec: corev1.ServiceSpec{
			Selector: map[string]string{"a": "b"},
			Ports: []corev1.ServicePort{
				{
					Name: "test",
					Port: 8080,
				},
			},
			Type:         kubernetes.ServiceType,
			ExternalName: "test",
			ClusterIP:    "127.0.0.1",
		},
	}

	got, err := cache.TransformService(obj)
	require.NoError(err)

	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatal(diff)
	}
}
