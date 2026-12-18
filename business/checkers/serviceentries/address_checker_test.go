package serviceentries

import (
	"testing"

	"github.com/stretchr/testify/assert"
	api_networking_v1 "istio.io/api/networking/v1"
	networking_v1 "istio.io/client-go/pkg/apis/networking/v1"

	"github.com/kiali/kiali/config"
	"github.com/kiali/kiali/models"
	"github.com/kiali/kiali/tests/testutils/validations"
)

func createAddressServiceEntry(name string, resolution api_networking_v1.ServiceEntry_Resolution, addresses []string, exportTo []string) *networking_v1.ServiceEntry {
	se := networking_v1.ServiceEntry{}
	se.Name = name
	se.Namespace = "bookinfo"
	se.Spec.Hosts = []string{"example.com"}
	se.Spec.ExportTo = exportTo
	se.Spec.Resolution = resolution
	se.Spec.Addresses = addresses
	return &se
}

func TestAddressCheckerWarnsOnCatchAllAddresses(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	dangerous := []string{
		"0.0.0.0",
		"::",
		"0.0.0.0/16",
		"::/64",
		"0.0.0.0/0",
		"10.0.0.0/4",
	}

	for _, address := range dangerous {
		ac := AddressChecker{Cluster: config.DefaultClusterID, ServiceEntries: []*networking_v1.ServiceEntry{
			createAddressServiceEntry("se-catchall", api_networking_v1.ServiceEntry_NONE, []string{address}, nil),
		}}
		vals := ac.Check()
		assert.Len(vals, 1, "expected a validation for address %s", address)
		for _, validation := range vals {
			// KIA1213 is warning severity: the ServiceEntry stays valid.
			assert.True(validation.Valid)
			assert.Len(validation.Checks, 1)
			check := validation.Checks[0]
			assert.Equal(models.WarningSeverity, check.Severity)
			assert.NoError(validations.ConfirmIstioCheckMessage("serviceentries.catchall.address", check))
			assert.Equal("spec/addresses[0]", check.Path)
		}
	}
}

func TestAddressCheckerWarnsOnlyOnDangerousIndex(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	ac := AddressChecker{Cluster: config.DefaultClusterID, ServiceEntries: []*networking_v1.ServiceEntry{
		createAddressServiceEntry("se-mixed", api_networking_v1.ServiceEntry_NONE, []string{"192.168.1.1", "0.0.0.0"}, nil),
	}}
	vals := ac.Check()
	assert.Len(vals, 1)
	for _, validation := range vals {
		assert.Len(validation.Checks, 1)
		assert.Equal("spec/addresses[1]", validation.Checks[0].Path)
	}
}

func TestAddressCheckerNarrowAddressesValid(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	ac := AddressChecker{Cluster: config.DefaultClusterID, ServiceEntries: []*networking_v1.ServiceEntry{
		// 0.0.0.0/32 and ::/128 are exact-IP entries, not catch-alls (matches Istio's isBroadAddress).
		createAddressServiceEntry("se-narrow", api_networking_v1.ServiceEntry_NONE, []string{"192.168.1.1", "10.0.0.0/8", "0.0.0.0/32", "::/128"}, nil),
	}}
	vals := ac.Check()
	assert.Empty(vals)
}

func TestAddressCheckerResolutionDNSNoWarn(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	ac := AddressChecker{Cluster: config.DefaultClusterID, ServiceEntries: []*networking_v1.ServiceEntry{
		createAddressServiceEntry("se-dns", api_networking_v1.ServiceEntry_DNS, []string{"0.0.0.0"}, nil),
	}}
	vals := ac.Check()
	assert.Empty(vals)
}

func TestAddressCheckerRestrictedExportNoWarn(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	ac := AddressChecker{Cluster: config.DefaultClusterID, ServiceEntries: []*networking_v1.ServiceEntry{
		createAddressServiceEntry("se-restricted", api_networking_v1.ServiceEntry_NONE, []string{"0.0.0.0"}, []string{"."}),
	}}
	vals := ac.Check()
	assert.Empty(vals)
}

func TestAddressCheckerWildcardExportWarns(t *testing.T) {
	conf := config.NewConfig()
	config.Set(conf)
	assert := assert.New(t)

	ac := AddressChecker{Cluster: config.DefaultClusterID, ServiceEntries: []*networking_v1.ServiceEntry{
		createAddressServiceEntry("se-wildcard", api_networking_v1.ServiceEntry_NONE, []string{"0.0.0.0"}, []string{"*"}),
	}}
	vals := ac.Check()
	assert.Len(vals, 1)
}
