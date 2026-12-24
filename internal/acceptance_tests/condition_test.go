package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/fastly/go-fastly/v19/fastly"
)

func TestAccFastlyServiceCondition_basic(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	conditionName := fmt.Sprintf("condition-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: ConfigConditionBasic(serviceName, domainName, conditionName),
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists("fastly_service_cdn.test"),
					resource.TestCheckResourceAttr("fastly_service_condition.test", "name", conditionName),
					resource.TestCheckResourceAttr("fastly_service_condition.test", "type", "REQUEST"),
					resource.TestCheckResourceAttr("fastly_service_condition.test", "statement", `req.url ~ "^/admin"`),
					resource.TestCheckResourceAttr("fastly_service_condition.test", "priority", "10"),
					resource.TestCheckResourceAttr("fastly_service_condition.test", "version", "1"),
					resource.TestCheckResourceAttrSet("fastly_service_condition.test", "service_id"),
					resource.TestCheckResourceAttrSet("fastly_service_condition.test", "id"),
				),
			},
		},
	})
}

func TestAccFastlyServiceCondition_update(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	conditionName := fmt.Sprintf("condition-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: ConfigConditionBasic(serviceName, domainName, conditionName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("fastly_service_condition.test", "statement", `req.url ~ "^/admin"`),
					resource.TestCheckResourceAttr("fastly_service_condition.test", "priority", "10"),
				),
			},
			{
				Config: ConfigConditionUpdated(serviceName, domainName, conditionName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("fastly_service_condition.test", "statement", `req.url ~ "^/private"`),
					resource.TestCheckResourceAttr("fastly_service_condition.test", "priority", "5"),
				),
			},
		},
	})
}

func TestAccFastlyServiceCondition_typeChange(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	conditionName := fmt.Sprintf("condition-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: ConfigConditionBasic(serviceName, domainName, conditionName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("fastly_service_condition.test", "type", "REQUEST"),
				),
			},
			{
				// The Fastly API doesn't support updating a condition's type via PUT, so the
				// resource's Update handler must delete and recreate it (see condition's
				// ops.Update). Confirm the resource still applies cleanly and the new type
				// sticks, rather than erroring or silently keeping the old type.
				Config: ConfigConditionTypeChanged(serviceName, domainName, conditionName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("fastly_service_condition.test", "name", conditionName),
					resource.TestCheckResourceAttr("fastly_service_condition.test", "type", "CACHE"),
					resource.TestCheckResourceAttr("fastly_service_condition.test", "statement", "beresp.status == 200"),
				),
			},
		},
	})
}

func TestAccFastlyServiceCondition_multiple(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	conditionName1 := fmt.Sprintf("condition-a-%s", acctest.RandString(10))
	conditionName2 := fmt.Sprintf("condition-b-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: ConfigConditionMultiple(serviceName, domainName, conditionName1, conditionName2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("fastly_service_condition.test1", "name", conditionName1),
					resource.TestCheckResourceAttr("fastly_service_condition.test1", "type", "REQUEST"),
					resource.TestCheckResourceAttr("fastly_service_condition.test2", "name", conditionName2),
					resource.TestCheckResourceAttr("fastly_service_condition.test2", "type", "CACHE"),
				),
			},
		},
	})
}

// TestAccFastlyServiceCondition_heredocContent confirms that a statement written as a HEREDOC
// (which typically has a trailing newline in configuration) round-trips exactly through the
// Fastly API, including the trailing newline, with no perpetual diff on a subsequent plan.
func TestAccFastlyServiceCondition_heredocContent(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	conditionName := fmt.Sprintf("condition-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: ConfigConditionHeredoc(serviceName, domainName, conditionName),
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists("fastly_service_cdn.test"),
					resource.TestCheckResourceAttr("fastly_service_condition.test", "name", conditionName),
					resource.TestCheckResourceAttr("fastly_service_condition.test", "statement", "req.url ~ \"^/admin\"\n"),
				),
			},
			{
				Config:   ConfigConditionHeredoc(serviceName, domainName, conditionName),
				PlanOnly: true,
			},
		},
	})
}

// TestAccFastlyServiceCondition_computeServiceRejected verifies that fastly_service_condition, a
// VCL-only resource, is rejected when targeting a Compute service.
func TestAccFastlyServiceCondition_computeServiceRejected(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	conditionName := fmt.Sprintf("condition-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_compute"),
		Steps: []resource.TestStep{
			{
				Config:      ConfigConditionOnComputeService(serviceName, conditionName),
				ExpectError: regexp.MustCompile(`(?s)fastly_service_condition does not support Fastly service.*of type "Compute"`),
			},
		},
	})
}

// TestAccFastlyServiceCondition_lockedVersion verifies that the provider refuses to write a
// condition to an activated (locked) service version. Version 1, which holds the service and
// domain the test cleans up afterward, is never activated - only a cloned version 2 is - so the
// locked-version write attempt itself never lands in state and cleanup of version 1 is
// unaffected.
func TestAccFastlyServiceCondition_lockedVersion(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	conditionName := fmt.Sprintf("condition-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: ConfigServiceCDNWithDomain(serviceName, domainName, 1),
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists("fastly_service_cdn.test"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["fastly_service_cdn.test"]
						if !ok {
							return fmt.Errorf("service resource not found")
						}

						client, err := NewFastlyClient()
						if err != nil {
							return fmt.Errorf("error creating Fastly client: %w", err)
						}

						ctx := context.Background()
						cloned, err := client.CloneVersion(ctx, &fastly.CloneVersionInput{
							ServiceID:      rs.Primary.ID,
							ServiceVersion: 1,
						})
						if err != nil {
							return fmt.Errorf("error cloning version: %w", err)
						}

						_, err = client.ActivateVersion(ctx, &fastly.ActivateVersionInput{
							ServiceID:      rs.Primary.ID,
							ServiceVersion: fastly.ToValue(cloned.Number),
						})
						if err != nil {
							return fmt.Errorf("error activating cloned version: %w", err)
						}

						return nil
					},
				),
			},
			{
				Config:      ConfigConditionOnLockedVersion(serviceName, domainName, conditionName),
				ExpectError: regexp.MustCompile(`(?s)is locked and cannot be modified`),
			},
		},
	})
}

func TestAccFastlyServiceCondition_importBasic(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	conditionName := fmt.Sprintf("condition-%s", acctest.RandString(10))

	var serviceID string
	var versionNumber string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: ConfigConditionForImport(serviceName, domainName, conditionName),
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists("fastly_service_cdn.test"),
					resource.TestCheckResourceAttr("fastly_service_condition.test", "name", conditionName),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["fastly_service_condition.test"]
						if !ok {
							return fmt.Errorf("condition resource not found")
						}
						serviceID = rs.Primary.Attributes["service_id"]
						versionNumber = rs.Primary.Attributes["version"]
						return nil
					},
				),
			},
			{
				ResourceName: "fastly_service_condition.test",
				ImportStateIdFunc: func(_ *terraform.State) (string, error) {
					return fmt.Sprintf("%s/%s/%s", serviceID, versionNumber, conditionName), nil
				},
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccFastlyServiceCondition_nameForcesReplace verifies changing name forces destroy/create
// rather than an in-place update.
func TestAccFastlyServiceCondition_nameForcesReplace(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	conditionName1 := fmt.Sprintf("condition-%s", acctest.RandString(10))
	conditionName2 := fmt.Sprintf("condition-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: ConfigConditionBasic(serviceName, domainName, conditionName1),
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists("fastly_service_cdn.test"),
					resource.TestCheckResourceAttr("fastly_service_condition.test", "name", conditionName1),
				),
			},
			{
				Config: ConfigConditionBasic(serviceName, domainName, conditionName2),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("fastly_service_condition.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr("fastly_service_condition.test", "name", conditionName2),
			},
		},
	})
}
