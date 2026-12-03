package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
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

func stringList(vals ...string) config.Variable {
	vs := make([]config.Variable, 0, len(vals))
	for _, v := range vals {
		vs = append(vs, config.StringVariable(v))
	}
	return config.ListVariable(vs...)
}

// Instances are added and removed under count (indexed addresses).
func TestAccFastlyServiceCDNAuto_count(t *testing.T) {
	t.Parallel()
	prefix := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	d0 := fmt.Sprintf("%s.example.com", acctest.RandString(10))
	d1 := fmt.Sprintf("%s.example.com", acctest.RandString(10))
	d2 := fmt.Sprintf("%s.example.com", acctest.RandString(10))

	step := func(domains ...string) resource.TestStep {
		checks := []resource.TestCheckFunc{}
		for i, d := range domains {
			addr := fmt.Sprintf("fastly_service_cdn_auto.counted.%d", i)
			checks = append(checks, CheckServiceExists(addr), resource.TestCheckResourceAttr(addr, "domain.0.name", d))
		}
		return resource.TestStep{
			Config: ConfigCDNAutoCount(),
			ConfigVariables: config.Variables{
				"prefix":  config.StringVariable(prefix),
				"domains": stringList(domains...),
			},
			Check: resource.ComposeTestCheckFunc(checks...),
		}
	}
	noop := func(domains ...string) resource.TestStep {
		s := step(domains...)
		s.Check = nil
		s.PlanOnly = true
		return s
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn_auto"),
		Steps: []resource.TestStep{
			step(d0),
			step(d0, d1, d2),
			noop(d0, d1, d2),
			step(d0),
			noop(d0),
		},
	})
}

// Optional backend attributes are fed from null-able variables and a
// conditional dynamic block; flipping between null and set must converge.
func TestAccFastlyServiceCDNAuto_conditionalNulls(t *testing.T) {
	t.Parallel()
	name := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domain := fmt.Sprintf("%s.example.com", acctest.RandString(10))
	res := cdnAutoResource

	vars := func(extra config.Variables) config.Variables {
		v := config.Variables{
			"name":   config.StringVariable(name),
			"domain": config.StringVariable(domain),
		}
		for k, val := range extra {
			v[k] = val
		}
		return v
	}
	nullsStep := func(extra config.Variables, checks ...resource.TestCheckFunc) resource.TestStep {
		return resource.TestStep{
			Config:          ConfigCDNAutoConditionalNulls(),
			ConfigVariables: vars(extra),
			Check:           resource.ComposeTestCheckFunc(append([]resource.TestCheckFunc{CheckServiceExists(res)}, checks...)...),
		}
	}
	noop := func(extra config.Variables) resource.TestStep {
		return resource.TestStep{
			Config:          ConfigCDNAutoConditionalNulls(),
			ConfigVariables: vars(extra),
			PlanOnly:        true,
		}
	}
	set := config.Variables{
		"port":         config.IntegerVariable(8080),
		"use_ssl":      config.BoolVariable(true),
		"ssl_hostname": config.StringVariable("origin.example.com"),
	}
	notSet := func(attr string) resource.TestCheckFunc {
		return resource.TestCheckResourceAttrWith(res, attr, func(v string) error {
			if v == "8080" {
				return fmt.Errorf("%s still has the previously configured value %s", attr, v)
			}
			return nil
		})
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn_auto"),
		Steps: []resource.TestStep{
			nullsStep(config.Variables{}, resource.TestCheckResourceAttr(res, "backend.#", "1")),
			noop(config.Variables{}),
			nullsStep(set,
				resource.TestCheckResourceAttr(res, "backend.0.port", "8080"),
				resource.TestCheckResourceAttr(res, "backend.0.use_ssl", "true"),
				resource.TestCheckResourceAttr(res, "backend.0.ssl_cert_hostname", "origin.example.com"),
			),
			noop(set),
			nullsStep(config.Variables{}, notSet("backend.0.port")),
			noop(config.Variables{}),
			nullsStep(config.Variables{"enable_backend": config.BoolVariable(false)}, resource.TestCheckResourceAttr(res, "backend.#", "0")),
			noop(config.Variables{"enable_backend": config.BoolVariable(false)}),
			nullsStep(config.Variables{}, resource.TestCheckResourceAttr(res, "backend.#", "1")),
		},
	})
}

func nestedGroups(groups ...[]string) config.Variable {
	out := make([]config.Variable, 0, len(groups))
	for _, g := range groups {
		conds := make([]config.Variable, 0, len(g)-1)
		for _, val := range g[1:] {
			conds = append(conds, config.ObjectVariable(map[string]config.Variable{
				"field":    config.StringVariable("path"),
				"operator": config.StringVariable("contains"),
				"value":    config.StringVariable(val),
			}))
		}
		out = append(out, config.ObjectVariable(map[string]config.Variable{
			"group_operator": config.StringVariable(g[0]),
			"conditions":     config.ListVariable(conds...),
		}))
	}
	return config.ListVariable(out...)
}

// A dynamic condition block nested in a dynamic group_condition block; the
// inner list is unknown at validate, which the rule validators must tolerate.
func TestAccFastlyNGWAFWorkspaceRequestRule_nestedDynamicBlocks(t *testing.T) {
	t.Parallel()
	name := fmt.Sprintf("tf-test-ws-req-rule-nested-%s", acctest.RandString(10))
	rule := "fastly_ngwaf_workspace_request_rule.test"

	step := func(groups config.Variable, checks ...resource.TestCheckFunc) resource.TestStep {
		return resource.TestStep{
			Config:          ConfigNGWAFWorkspaceRule("ngwaf_workspace_request_rule_nested_dynamic.tf", name),
			ConfigVariables: config.Variables{"groups": groups},
			Check:           resource.ComposeTestCheckFunc(checks...),
		}
	}
	noop := func(groups config.Variable) resource.TestStep {
		return resource.TestStep{
			Config:          ConfigNGWAFWorkspaceRule("ngwaf_workspace_request_rule_nested_dynamic.tf", name),
			ConfigVariables: config.Variables{"groups": groups},
			PlanOnly:        true,
		}
	}
	one := nestedGroups([]string{"all", "127.0.0.1", "127.0.0.2"})
	two := nestedGroups([]string{"all", "127.0.0.1"}, []string{"any", "10.0.0.1", "10.0.0.2", "10.0.0.3"})

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckNGWAFWorkspaceRuleDestroy,
		Steps: []resource.TestStep{
			step(one,
				resource.TestCheckResourceAttr(rule, "group_condition.#", "1"),
				resource.TestCheckResourceAttr(rule, "group_condition.0.condition.#", "2"),
			),
			noop(one),
			step(two,
				resource.TestCheckResourceAttr(rule, "group_condition.#", "2"),
				resource.TestCheckResourceAttr(rule, "group_condition.0.condition.#", "1"),
				resource.TestCheckResourceAttr(rule, "group_condition.1.group_operator", "any"),
				resource.TestCheckResourceAttr(rule, "group_condition.1.condition.#", "3"),
			),
			noop(two),
		},
	})
}

// Importing with a config that leaves optional attributes at their defaults
// must plan as a no-op; defaults the import doesn't populate show up as a diff.
func TestAccFastlyServiceCDNAuto_importBlockPlansNoop(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.example.com", acctest.RandString(10))
	defaults := ConfigCDNAutoImportDefaults(serviceName, domainName, "")
	cleanup := ConfigCDNAutoImportDefaults(serviceName, domainName, "  force_destroy = true")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn_auto"),
		Steps: []resource.TestStep{
			{
				Config: defaults,
				Check:  CheckServiceExists(cdnAutoResource),
			},
			{
				Config:          defaults,
				ResourceName:    cdnAutoResource,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				ImportPlanChecks: resource.ImportPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(cdnAutoResource, plancheck.ResourceActionNoop),
					},
				},
			},
			{
				Config: cleanup,
			},
		},
	})
}
