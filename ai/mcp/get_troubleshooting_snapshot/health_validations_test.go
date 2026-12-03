package get_troubleshooting_snapshot

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/kiali/kiali/models"
)

func TestParseArgs_IncludeHealthAndValidationsDefaultTrue(t *testing.T) {
	args, errMsg, code := parseArgs(map[string]interface{}{
		"namespace":    "bookinfo",
		"workloadName": "productpage-v1",
	}, testKialiInterface())

	require.Empty(t, errMsg)
	assert.Equal(t, http.StatusOK, code)
	assert.True(t, args.IncludeHealth)
	assert.True(t, args.IncludeValidations)
}

func TestParseArgs_IncludeHealthAndValidationsCanBeDisabled(t *testing.T) {
	args, errMsg, code := parseArgs(map[string]interface{}{
		"namespace":          "bookinfo",
		"serviceName":        "productpage",
		"includeHealth":      false,
		"includeValidations": false,
	}, testKialiInterface())

	require.Empty(t, errMsg)
	assert.Equal(t, http.StatusOK, code)
	assert.False(t, args.IncludeHealth)
	assert.False(t, args.IncludeValidations)
}

func TestFilterValidationsForTarget_WorkloadKeepsOnlyTarget(t *testing.T) {
	validations := models.IstioValidations{
		models.IstioValidationKey{Name: "productpage-v1", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "workload"}}: {
			Name: "productpage-v1", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "workload"}, Valid: true,
		},
		models.IstioValidationKey{Name: "reviews", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "workload"}}: {
			Name: "reviews", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "workload"}, Valid: true,
		},
		models.IstioValidationKey{Name: "bookinfo-gw", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "Gateway"}}: {
			Name: "bookinfo-gw", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "Gateway"}, Valid: true,
		},
		models.IstioValidationKey{Name: "other-ns", Namespace: "istio-system", ObjectGVK: schema.GroupVersionKind{Kind: "workload"}}: {
			Name: "other-ns", Namespace: "istio-system", ObjectGVK: schema.GroupVersionKind{Kind: "workload"}, Valid: true,
		},
	}

	args := TroubleshootingSnapshotArgs{Namespace: "bookinfo", WorkloadName: "productpage-v1"}
	filtered := filterValidationsForTarget(validations, args, nil)

	require.Len(t, filtered, 1)
	assert.Contains(t, filtered, models.IstioValidationKey{Name: "productpage-v1", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "workload"}})
}

func TestFilterValidationsForTarget_ServiceKeepsBackingWorkloads(t *testing.T) {
	validations := models.IstioValidations{
		models.IstioValidationKey{Name: "productpage", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "service"}}: {
			Name: "productpage", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "service"}, Valid: true,
		},
		models.IstioValidationKey{Name: "productpage-v1", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "workload"}}: {
			Name: "productpage-v1", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "workload"}, Valid: true,
		},
		models.IstioValidationKey{Name: "reviews", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "workload"}}: {
			Name: "reviews", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "workload"}, Valid: true,
		},
		models.IstioValidationKey{Name: "bookinfo-vs", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "VirtualService"}}: {
			Name: "bookinfo-vs", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "VirtualService"}, Valid: true,
		},
	}

	details := &serviceDetailsResult{
		details: &models.ServiceDetails{
			Workloads: models.WorkloadOverviews{
				&models.WorkloadListItem{Name: "productpage-v1"},
			},
		},
		fetched: true,
	}
	args := TroubleshootingSnapshotArgs{Namespace: "bookinfo", ServiceName: "productpage"}
	filtered := filterValidationsForTarget(validations, args, details)

	require.Len(t, filtered, 2)
	assert.Contains(t, filtered, models.IstioValidationKey{Name: "productpage", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "service"}})
	assert.Contains(t, filtered, models.IstioValidationKey{Name: "productpage-v1", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "workload"}})
}

func TestCompactIstioValidations_OrdersAndSummarizes(t *testing.T) {
	validations := models.IstioValidations{
		models.IstioValidationKey{Name: "reviews", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "VirtualService"}}: {
			Name:      "reviews",
			Namespace: "bookinfo",
			ObjectGVK: schema.GroupVersionKind{Kind: "VirtualService"},
			Valid:     false,
			Checks: []*models.IstioCheck{
				{Message: "no destination", Severity: "error"},
				{Message: "deprecated field", Severity: "warning"},
			},
		},
		models.IstioValidationKey{Name: "reviews", Namespace: "bookinfo", ObjectGVK: schema.GroupVersionKind{Kind: "DestinationRule"}}: {
			Name:      "reviews",
			Namespace: "bookinfo",
			ObjectGVK: schema.GroupVersionKind{Kind: "DestinationRule"},
			Valid:     true,
		},
	}

	summary := compactIstioValidations(validations)
	require.Len(t, summary.Objects, 2)
	assert.Equal(t, "DR", summary.Objects[0].Kind)
	assert.Equal(t, "VS", summary.Objects[1].Kind)
	assert.Equal(t, "1 errors, 1 warnings", summary.Summary)
}

func TestHealthSummaryFromWorkload(t *testing.T) {
	avail := int32(2)
	desired := int32(3)
	workload := &models.Workload{
		AvailableReplicas: avail,
		DesiredReplicas:   desired,
		WorkloadListItem: models.WorkloadListItem{
			Health: models.WorkloadHealth{
				Status: &models.CalculatedHealthStatus{Status: models.HealthStatusHealthy},
				Requests: models.RequestHealth{
					Inbound:  map[string]map[string]float64{"http": {"200": 0.9, "500": 0.1}},
					Outbound: map[string]map[string]float64{"http": {"200": 1.0}},
				},
			},
		},
	}

	summary := healthSummaryFromWorkload(workload)
	require.NotNil(t, summary)
	assert.Equal(t, string(models.HealthStatusHealthy), summary.HealthStatus)
	assert.Equal(t, "90%", summary.InboundSuccessRate2xx)
	assert.Equal(t, "100%", summary.OutboundSuccessRate2xx)
	require.NotNil(t, summary.ReplicasAvailable)
	assert.Equal(t, avail, *summary.ReplicasAvailable)
}
