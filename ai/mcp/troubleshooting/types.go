package troubleshooting

const (
	CategoryConnectivity       = "connectivity"
	CategoryControlPlane       = "control_plane"
	CategoryDataPlane          = "data_plane"
	CategoryIstioObjects       = "istio_objects"
	CategoryObservabilityStack = "observability_stack"
	CategorySecurity           = "security"
	CategoryTraffic            = "traffic"

	SeverityCritical = "critical"
	SeverityWarning  = "warning"

	ActionTypeAdvice   = "Advice"
	ActionTypeAnalyze  = "Analyze"
	ActionTypeApply    = "Apply"
	ActionTypeFix      = "Fix"
	ActionTypeQuestion = "Question"

	UIActionAsk = "Ask"
	UIActionFix = "Fix"

	ResourceTypeApp           = "app"
	ResourceTypeArgoApp       = "argoapp"
	ResourceTypeConnectivity  = "connectivity"
	ResourceTypeControlPlane  = "control_plane"
	ResourceTypeIstio         = "istio"
	ResourceTypeNamespace     = "namespace"
	ResourceTypeObservability = "observability"
	ResourceTypePod           = "pod"
	ResourceTypeService       = "service"
	ResourceTypeTrafficEdge   = "traffic_edge"
	ResourceTypeWorkload      = "workload"
	ResourceTypeZtunnel       = "ztunnel"
)

// Request is the POST /api/ai/troubleshooting body.
// Empty action and prompt run a mesh scan via the troubleshooting tool.
type Request struct {
	Action      string `json:"action,omitempty"`
	ClusterName string `json:"clusterName,omitempty"`
	Namespace   string `json:"namespace,omitempty"`
	Prompt      string `json:"prompt,omitempty"`
}

// Problem is one unique mesh troubleshooting finding returned as a flat list.
type Problem struct {
	Category         string            `json:"category"`
	Checks           []ValidationCheck `json:"checks,omitempty"`
	Cluster          string            `json:"cluster,omitempty"`
	ID               string            `json:"id"`
	Impact           string            `json:"impact"`
	IstioObject      *IstioObjectRef   `json:"istioObject,omitempty"`
	Namespace        string            `json:"namespace,omitempty"`
	Problem          string            `json:"problem"`
	Resource         *ResourceRef      `json:"resource,omitempty"`
	RuleID           string            `json:"ruleId"`
	Severity         string            `json:"severity"`
	SuggestedActions []SuggestedAction `json:"suggestedActions,omitempty"`
	SuggestedPrompt  string            `json:"suggestedPrompt,omitempty"`
	Target           string            `json:"target"`
	Title            string            `json:"title"`
}

// ResourceRef identifies the affected Kubernetes, Istio, mesh, or observability resource.
type ResourceRef struct {
	Group     string `json:"group,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
	Type      string `json:"type"`
	Version   string `json:"version,omitempty"`
}

// IstioObjectRef identifies an Istio config object so the UI can open its details page.
type IstioObjectRef struct {
	Group     string `json:"group"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Version   string `json:"version"`
}

// ValidationCheck is one Kiali validation result on an Istio object.
// Several checks for the same object share one problem.
type ValidationCheck struct {
	Code            string `json:"code"`
	Message         string `json:"message"`
	Path            string `json:"path,omitempty"`
	Severity        string `json:"severity,omitempty"`
	SuggestedPrompt string `json:"suggestedPrompt,omitempty"`
}

type SuggestedAction struct {
	Command     string `json:"command,omitempty"`
	Description string `json:"description"`
	Prompt      string `json:"prompt,omitempty"`
	Type        string `json:"type"`
	YAML        string `json:"yaml,omitempty"`
}
