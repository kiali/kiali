package serviceentries

import (
	"fmt"
	"net"

	networking_v1_api "istio.io/api/networking/v1"
	networking_v1 "istio.io/client-go/pkg/apis/networking/v1"

	"github.com/kiali/kiali/kubernetes"
	"github.com/kiali/kiali/models"
)

// AddressChecker warns on catch-all or overly broad ServiceEntry addresses
// (KIA1213), mirroring the istio.io/istio#62124 admission webhook warning.
// A catch-all address (0.0.0.0, ::, unspecified CIDRs like 0.0.0.0/16 or ::/0,
// or any CIDR shorter than /8) combined with resolution NONE and mesh-wide
// exportTo lets any traffic match the entry, opening mesh-wide passthrough and
// bypassing REGISTRY_ONLY outbound policy.
type AddressChecker struct {
	Cluster        string
	ServiceEntries []*networking_v1.ServiceEntry
}

func (a AddressChecker) Check() models.IstioValidations {
	validations := models.IstioValidations{}
	for _, se := range a.ServiceEntries {
		a.checkServiceEntry(se, validations)
	}
	return validations
}

func (a AddressChecker) checkServiceEntry(se *networking_v1.ServiceEntry, validations models.IstioValidations) {
	spec := &se.Spec
	if spec.Resolution != networking_v1_api.ServiceEntry_NONE {
		// With DNS/other resolutions the addresses are resolved more strictly;
		// the passthrough risk is specific to resolution NONE.
		return
	}
	if !meshWideExport(spec.ExportTo) {
		return
	}

	checks := make([]*models.IstioCheck, 0, len(spec.Addresses))
	for addrIndex, address := range spec.Addresses {
		if isDangerousAddress(address) {
			check := models.Build("serviceentries.catchall.address",
				fmt.Sprintf("spec/addresses[%d]", addrIndex))
			checks = append(checks, &check)
		}
	}
	if len(checks) == 0 {
		return
	}

	key := models.IstioValidationKey{
		Name:      se.Name,
		Namespace: se.Namespace,
		ObjectGVK: kubernetes.ServiceEntries,
		Cluster:   a.Cluster,
	}
	validation := &models.IstioValidation{
		Cluster:   a.Cluster,
		Name:      se.Name,
		Namespace: se.Namespace,
		ObjectGVK: kubernetes.ServiceEntries,
		// KIA1213 is warning severity: keep Valid true, matching the sibling
		// MultiMatchChecker (KIA1211) convention.
		Valid:      true,
		Checks:     checks,
		References: make([]models.IstioValidationKey, 0),
	}
	validations.MergeValidations(models.IstioValidations{key: validation})
}

// meshWideExport reports whether the ServiceEntry is exported to the whole mesh
// (no exportTo, or an explicit "*").
func meshWideExport(exportTo []string) bool {
	if len(exportTo) == 0 {
		return true
	}
	for _, e := range exportTo {
		if e == "*" {
			return true
		}
	}
	return false
}

// isDangerousAddress reports whether a ServiceEntry address is a catch-all
// (0.0.0.0, ::), an unspecified CIDR (0.0.0.0/N, ::/N) or a very broad CIDR
// (prefix shorter than /8). Addresses that are not IPs or CIDRs are ignored;
// istiod owns that validation.
func isDangerousAddress(address string) bool {
	if address == "0.0.0.0" || address == "::" {
		return true
	}
	_, network, err := net.ParseCIDR(address)
	if err != nil {
		return false
	}
	ones, bits := network.Mask.Size()
	if ones < 8 {
		return true
	}
	// Match Istio's isBroadAddress: an unspecified network (0.0.0.0/N, ::/N)
	// is only broad while N < 32/128 — 0.0.0.0/32 is an exact-IP entry.
	return network.IP.IsUnspecified() && ones < bits
}
