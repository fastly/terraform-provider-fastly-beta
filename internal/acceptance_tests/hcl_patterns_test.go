package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const cdnAutoResource = "fastly_service_cdn_auto.test"

// Variables are unknown during validate, which exercises ValidateConfig.
func TestAccFastlyServiceCDNAuto_externalVariables(t *testing.T) {
	t.Parallel()
	name := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domain := fmt.Sprintf("%s.example.com", acctest.RandString(10))
	one := [][2]string{{"origin-1", "origin-1.example.com"}}
	two := [][2]string{{"origin-1", "origin-1.example.com"}, {"origin-2", "origin-2.example.com"}}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn_auto"),
		Steps: []resource.TestStep{
			{
				Config:          ConfigCDNAutoVariables(),
				ConfigVariables: CDNAutoVariables(name, []string{domain}, one),
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists(cdnAutoResource),
					resource.TestCheckResourceAttr(cdnAutoResource, "name", name),
					resource.TestCheckResourceAttr(cdnAutoResource, "domain.0.name", domain),
					resource.TestCheckResourceAttr(cdnAutoResource, "backend.#", "1"),
					resource.TestCheckResourceAttr(cdnAutoResource, "active_version", "1"),
				),
			},
			{
				Config:          ConfigCDNAutoVariables(),
				ConfigVariables: CDNAutoVariables(name, []string{domain}, two),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(cdnAutoResource, "backend.#", "2"),
					resource.TestCheckResourceAttr(cdnAutoResource, "active_version", "2"),
				),
			},
			{
				Config:          ConfigCDNAutoVariables(),
				ConfigVariables: CDNAutoVariables(name, []string{domain}, two),
				PlanOnly:        true,
			},
		},
	})
}

// Backends are keyed by name, so a pure reorder must not create a new version.
func TestAccFastlyServiceCDNAuto_dynamicBlocks(t *testing.T) {
	t.Parallel()
	name := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	d1 := fmt.Sprintf("%s.example.com", acctest.RandString(10))
	d2 := fmt.Sprintf("%s.example.com", acctest.RandString(10))
	b1 := [2]string{"origin-1", "origin-1.example.com"}
	b2 := [2]string{"origin-2", "origin-2.example.com"}
	b3 := [2]string{"origin-3", "origin-3.example.com"}

	step := func(domains []string, backends [][2]string, version string, nBackends string) resource.TestStep {
		return resource.TestStep{
			Config:          ConfigCDNAutoVariables(),
			ConfigVariables: CDNAutoVariables(name, domains, backends),
			Check: resource.ComposeTestCheckFunc(
				CheckServiceExists(cdnAutoResource),
				resource.TestCheckResourceAttr(cdnAutoResource, "domain.#", fmt.Sprint(len(domains))),
				resource.TestCheckResourceAttr(cdnAutoResource, "backend.#", nBackends),
				resource.TestCheckResourceAttr(cdnAutoResource, "active_version", version),
			),
		}
	}
	noop := func(domains []string, backends [][2]string) resource.TestStep {
		return resource.TestStep{
			Config:          ConfigCDNAutoVariables(),
			ConfigVariables: CDNAutoVariables(name, domains, backends),
			PlanOnly:        true,
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn_auto"),
		Steps: []resource.TestStep{
			step([]string{d1}, [][2]string{b1}, "1", "1"),
			step([]string{d1, d2}, [][2]string{b1, b2, b3}, "2", "3"),
			noop([]string{d1, d2}, [][2]string{b1, b2, b3}),
			step([]string{d1, d2}, [][2]string{b3, b1, b2}, "2", "3"),
			noop([]string{d1, d2}, [][2]string{b3, b1, b2}),
			step([]string{d1}, [][2]string{b2}, "3", "1"),
			step([]string{d1}, [][2]string{}, "4", "0"),
			noop([]string{d1}, [][2]string{}),
		},
	})
}

// The block list is unknown at plan time, not only during validate.
func TestAccFastlyServiceCDNAuto_dynamicBlocksUnknownAtPlan(t *testing.T) {
	t.Parallel()
	name := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domain := fmt.Sprintf("%s.example.com", acctest.RandString(10))
	cfg := ConfigCDNAutoDynamicUnknownAtPlan(name, domain)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn_auto"),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists(cdnAutoResource),
					resource.TestCheckResourceAttr(cdnAutoResource, "backend.#", "2"),
					resource.TestCheckResourceAttr(cdnAutoResource, "active_version", "1"),
				),
			},
			{
				Config:   cfg,
				PlanOnly: true,
			},
		},
	})
}
