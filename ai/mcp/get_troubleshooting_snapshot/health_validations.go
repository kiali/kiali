package get_troubleshooting_snapshot

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/kiali/kiali/ai/mcputil"
	"github.com/kiali/kiali/business"
	"github.com/kiali/kiali/models"
)

func snapshotRateInterval(args TroubleshootingSnapshotArgs) string {
	return args.ToTime.Sub(args.SinceTime).String()
}

// serviceDetailsResult caches the GetServiceDetails call so the health and
// validations collectors share one fetch for service targets.
type serviceDetailsResult struct {
	details *models.ServiceDetails
	err     error
	fetched bool
}

func (c *serviceDetailsResult) load(kialiInterface *mcputil.KialiInterface, args TroubleshootingSnapshotArgs) (*models.ServiceDetails, error) {
	if !c.fetched {
		c.fetched = true
		c.details, c.err = kialiInterface.BusinessLayer.Svc.GetServiceDetails(
			kialiInterface.Request.Context(), args.ClusterName, args.Namespace, args.ServiceName,
			snapshotRateInterval(args), args.ToTime)
	}
	return c.details, c.err
}

func (c *serviceDetailsResult) backsService(workload string) bool {
	if c == nil || c.details == nil || c.err != nil {
		return false
	}
	for _, item := range c.details.Workloads {
		if item != nil && item.Name == workload {
			return true
		}
	}
	return false
}

// filterValidationsForTarget keeps only the validations of the target itself
// (the service or the workload). GetValidationsForService/ForWorkload keep
// every validation of other object kinds cluster-wide, which is far too much
// data for an LLM response; for services, the validations of the backing
// workloads are kept as well since they are part of the target's health.
func filterValidationsForTarget(validations models.IstioValidations, args TroubleshootingSnapshotArgs, serviceDetails *serviceDetailsResult) models.IstioValidations {
	filtered := models.IstioValidations{}
	for key, validation := range validations {
		if validation == nil || key.Namespace != args.Namespace {
			continue
		}
		switch key.ObjectGVK.Kind {
		case "service":
			if args.ServiceName != "" && key.Name == args.ServiceName {
				filtered[key] = validation
			}
		case "workload":
			if args.WorkloadName != "" && key.Name == args.WorkloadName {
				filtered[key] = validation
			} else if args.ServiceName != "" && serviceDetails.backsService(key.Name) {
				filtered[key] = validation
			}
		}
	}
	return filtered
}

func collectHealth(kialiInterface *mcputil.KialiInterface, args TroubleshootingSnapshotArgs, promErr string, response *TroubleshootingSnapshotResponse, serviceDetails *serviceDetailsResult) {
	status := SourceStatus{Enabled: kialiInterface.Conf.ExternalServices.Prometheus.Enabled, Included: false}
	response.Health = nil
	if skipMeshSourceForObservabilityOnly(args, "health", response) {
		return
	}
	if !args.IncludeHealth {
		status.Reason = "disabled by request"
		response.Sources["health"] = status
		return
	}
	if !status.Enabled {
		status.Reason = "Prometheus is disabled"
		response.Sources["health"] = status
		return
	}
	// Health is metrics-based: without Prometheus it would return empty request
	// rates that look like "no traffic" rather than "Prometheus is down".
	if promErr != "" {
		setError(response, "health", errors.New(promErr))
		status.Reason = "Prometheus is unreachable"
		response.Sources["health"] = status
		return
	}

	ctx := kialiInterface.Request.Context()
	interval := snapshotRateInterval(args)

	if args.ServiceName != "" {
		details, err := serviceDetails.load(kialiInterface, args)
		if err != nil {
			setError(response, "health", err)
			status.Reason = "health request failed"
			response.Sources["health"] = status
			return
		}
		response.Health = healthSummaryFromService(details.Health)
		status.Included = true
		response.Sources["health"] = status
		return
	}

	workload, err := kialiInterface.BusinessLayer.Workload.GetWorkload(ctx, business.WorkloadCriteria{
		Cluster:      args.ClusterName,
		Namespace:    args.Namespace,
		WorkloadName: args.WorkloadName,
		QueryTime:    args.ToTime,
		RateInterval: interval,
	})
	if err != nil {
		setError(response, "health", err)
		status.Reason = "health request failed"
		response.Sources["health"] = status
		return
	}
	health, err := kialiInterface.BusinessLayer.Health.GetWorkloadHealth(
		ctx, args.Namespace, args.ClusterName, args.WorkloadName, interval, args.ToTime, workload)
	if err != nil {
		setError(response, "health", err)
		status.Reason = "health request failed"
		response.Sources["health"] = status
		return
	}
	workload.Health = health
	response.Health = healthSummaryFromWorkload(workload)
	status.Included = true
	response.Sources["health"] = status
}

func collectIstioValidations(kialiInterface *mcputil.KialiInterface, args TroubleshootingSnapshotArgs, response *TroubleshootingSnapshotResponse, serviceDetails *serviceDetailsResult) {
	status := SourceStatus{Enabled: true, Included: false}
	response.IstioValidations = nil
	if skipMeshSourceForObservabilityOnly(args, "validations", response) {
		return
	}
	if !args.IncludeValidations {
		status.Reason = "disabled by request"
		response.Sources["validations"] = status
		return
	}

	ctx := kialiInterface.Request.Context()
	var (
		validations models.IstioValidations
		err         error
	)

	if args.ServiceName != "" {
		validations, err = kialiInterface.BusinessLayer.Validations.GetValidationsForService(
			ctx, args.ClusterName, args.Namespace, args.ServiceName)
		if err != nil {
			setError(response, "validations", err)
			status.Reason = "validations request failed"
			response.Sources["validations"] = status
			return
		}
		// The service details call is optional enrichment here: when it fails,
		// the validations from GetValidationsForService are still returned.
		if details, detailErr := serviceDetails.load(kialiInterface, args); detailErr == nil {
			validations = validations.MergeValidations(details.Validations)
		}
	} else {
		validations, err = kialiInterface.BusinessLayer.Validations.GetValidationsForWorkload(
			ctx, args.ClusterName, args.Namespace, args.WorkloadName)
		if err != nil {
			setError(response, "validations", err)
			status.Reason = "validations request failed"
			response.Sources["validations"] = status
			return
		}
	}

	summary := compactIstioValidations(filterValidationsForTarget(validations, args, serviceDetails))
	response.IstioValidations = &summary
	status.Included = true
	response.Sources["validations"] = status
}

func healthSummaryFromService(health models.ServiceHealth) *TargetHealthSummary {
	out := &TargetHealthSummary{HealthStatus: "NA"}
	if health.Status != nil {
		out.HealthStatus = string(health.Status.Status)
	}
	out.InboundSuccessRate2xx = computeSuccessRate(health.Requests.Inbound)
	return out
}

func healthSummaryFromWorkload(workload *models.Workload) *TargetHealthSummary {
	out := &TargetHealthSummary{HealthStatus: "NA"}
	if workload.Health.Status != nil {
		out.HealthStatus = string(workload.Health.Status.Status)
	}
	out.InboundSuccessRate2xx = computeSuccessRate(workload.Health.Requests.Inbound)
	out.OutboundSuccessRate2xx = computeSuccessRate(workload.Health.Requests.Outbound)
	if workload.AvailableReplicas > 0 || workload.DesiredReplicas > 0 {
		avail := workload.AvailableReplicas
		desired := workload.DesiredReplicas
		out.ReplicasAvailable = &avail
		out.ReplicasDesired = &desired
	}
	return out
}

func compactIstioValidations(validations models.IstioValidations) TargetValidationsSummary {
	objects := make([]IstioObjectValidationSummary, 0, len(validations))
	errors, warnings := 0, 0
	for _, validation := range validations {
		if validation == nil {
			continue
		}
		checks := make([]IstioValidationCheckSummary, 0, len(validation.Checks))
		for _, check := range validation.Checks {
			if check == nil {
				continue
			}
			severity := string(check.Severity)
			checks = append(checks, IstioValidationCheckSummary{
				Message:  check.Message,
				Severity: severity,
			})
			switch strings.ToLower(severity) {
			case "error":
				errors++
			case "warning":
				warnings++
			}
		}
		objects = append(objects, IstioObjectValidationSummary{
			Checks: checks,
			Kind:   shortIstioKind(validation.ObjectGVK.Kind),
			Name:   validation.Name,
			Valid:  validation.Valid,
		})
	}
	sort.Slice(objects, func(i, j int) bool {
		if objects[i].Kind == objects[j].Kind {
			return objects[i].Name < objects[j].Name
		}
		return objects[i].Kind < objects[j].Kind
	})

	summary := TargetValidationsSummary{Objects: objects}
	if errors > 0 || warnings > 0 {
		summary.Summary = fmt.Sprintf("%d errors, %d warnings", errors, warnings)
	}
	return summary
}

func computeSuccessRate(traffic map[string]map[string]float64) string {
	if len(traffic) == 0 {
		return ""
	}
	var total, success float64
	for _, statusCodes := range traffic {
		for code, rate := range statusCodes {
			total += rate
			if strings.HasPrefix(code, "2") {
				success += rate
			}
		}
	}
	if total == 0 {
		return ""
	}
	pct := (success / total) * 100
	return fmt.Sprintf("%.0f%%", pct)
}

func shortIstioKind(kind string) string {
	switch kind {
	case "VirtualService":
		return "VS"
	case "DestinationRule":
		return "DR"
	case "Gateway":
		return "GW"
	case "ServiceEntry":
		return "SE"
	case "Sidecar":
		return "SC"
	case "AuthorizationPolicy":
		return "AP"
	case "PeerAuthentication":
		return "PA"
	case "RequestAuthentication":
		return "RA"
	case "EnvoyFilter":
		return "EF"
	case "WorkloadEntry":
		return "WE"
	case "WorkloadGroup":
		return "WG"
	case "WasmPlugin":
		return "WP"
	case "Telemetry":
		return "T"
	case "K8sGateway":
		return "K8sGW"
	case "K8sHTTPRoute":
		return "K8sHTTP"
	case "K8sGRPCRoute":
		return "K8sGRPC"
	default:
		return kind
	}
}
