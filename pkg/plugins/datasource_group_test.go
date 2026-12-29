package plugins

import (
	"io"

	prv "github.com/mudler/yip/pkg/plugins/datasourceProviders"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/sirupsen/logrus"
)

var _ = Describe("groupProviders", Label("datasource"), func() {
	l := logrus.New()
	l.SetOutput(io.Discard)

	isVMware := func(p prv.Provider) bool {
		_, ok := p.(*prv.ProviderVMware)
		return ok
	}

	It("probes vmware locally, not with the network providers", func() {
		local, network := groupProviders(l, []string{"aws", "vmware", "gcp"}, "")

		Expect(local).To(HaveLen(1))
		Expect(isVMware(local[0])).To(BeTrue())
		Expect(network).To(HaveLen(2))
		for _, p := range network {
			Expect(isVMware(p)).To(BeFalse(), "vmware must not be in the network group")
		}
	})

	It("tries seed disks before vmware, whatever the configured order", func() {
		local, _ := groupProviders(l, []string{"vmware", "cdrom", "config-drive"}, "")

		// The seed disks found depend on the machine running the test, so only
		// the position of vmware is checked: it is the one hypervisor provider
		// and it comes after every seed disk.
		Expect(local).ToNot(BeEmpty())
		Expect(isVMware(local[len(local)-1])).To(BeTrue())
		for _, p := range local[:len(local)-1] {
			Expect(isVMware(p)).To(BeFalse())
		}
	})

	It("keeps vmware out of the local group when it is not configured", func() {
		local, network := groupProviders(l, []string{"aws", "gcp"}, "")

		for _, p := range local {
			Expect(isVMware(p)).To(BeFalse())
		}
		Expect(network).To(HaveLen(2))
	})

	It("probes vmware once when it is listed more than once", func() {
		local, _ := groupProviders(l, []string{"vmware", "vmware"}, "")

		Expect(local).To(HaveLen(1))
	})
})
