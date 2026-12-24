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
	"github.com/fastly/terraform-provider-fastly-beta/internal/constants"
)

func TestAccFastlyServiceLoggingCloudfiles_basic(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	loggerName := fmt.Sprintf("cloudfiles-logger-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: ConfigLoggingCloudfilesBasic(serviceName, domainName, loggerName),
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists("fastly_service_cdn.test"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "name", loggerName),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "bucket_name", "test-cloudfiles-bucket"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "authentication.user", "test-user"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "authentication.access_key", "test-access-key"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "processing_region", "none"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "format_version", "2"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "version", "1"),
					resource.TestCheckResourceAttrSet("fastly_service_logging_cloudfiles.test", "format"),
					resource.TestCheckResourceAttrSet("fastly_service_logging_cloudfiles.test", "service_id"),
					resource.TestCheckResourceAttrSet("fastly_service_logging_cloudfiles.test", "id"),
				),
			},
			{
				// The default format is a Computed default sent verbatim to the API,
				// so it must round-trip byte-for-byte and leave no residual diff.
				Config:   ConfigLoggingCloudfilesBasic(serviceName, domainName, loggerName),
				PlanOnly: true,
			},
		},
	})
}

// TestAccFastlyServiceLoggingCloudfiles_emptyFormat verifies an explicit
// format = "" is rejected at validate time rather than failing apply.
func TestAccFastlyServiceLoggingCloudfiles_emptyFormat(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	loggerName := fmt.Sprintf("cloudfiles-logger-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      ConfigLoggingCloudfilesEmptyFormat(serviceName, domainName, loggerName),
				ExpectError: regexp.MustCompile("`format` cannot be explicitly set to an empty string"),
			},
		},
	})
}

// TestAccFastlyServiceLoggingCloudfiles_emptyTimestampFormat verifies an
// explicit timestamp_format = "" is rejected at validate time.
func TestAccFastlyServiceLoggingCloudfiles_emptyTimestampFormat(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	loggerName := fmt.Sprintf("cloudfiles-logger-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      ConfigLoggingCloudfilesEmptyTimestampFormat(serviceName, domainName, loggerName),
				ExpectError: regexp.MustCompile("`timestamp_format` cannot be explicitly set to an empty string"),
			},
		},
	})
}

func TestAccFastlyServiceLoggingCloudfiles_update(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	loggerName := fmt.Sprintf("cloudfiles-logger-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: ConfigLoggingCloudfilesBasic(serviceName, domainName, loggerName),
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists("fastly_service_cdn.test"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "region", ""),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "processing_region", "none"),
				),
			},
			{
				Config: ConfigLoggingCloudfilesUpdated(serviceName, domainName, loggerName),
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists("fastly_service_cdn.test"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "authentication.access_key", "updated-access-key"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "region", "LON"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "processing_region", "eu"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "format", "%h %l %u %t \"%r\" %>s %b"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "format_version", "2"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "placement", "none"),
				),
			},
		},
	})
}

func TestAccFastlyServiceLoggingCloudfiles_importBasic(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	loggerName := fmt.Sprintf("cloudfiles-logger-%s", acctest.RandString(10))

	var serviceID string
	var versionNumber string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: ConfigLoggingCloudfilesForImport(serviceName, domainName, loggerName),
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists("fastly_service_cdn.test"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "name", loggerName),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["fastly_service_logging_cloudfiles.test"]
						if !ok {
							return fmt.Errorf("cloudfiles resource not found")
						}
						serviceID = rs.Primary.Attributes["service_id"]
						versionNumber = rs.Primary.Attributes["version"]
						return nil
					},
				),
			},
			{
				ResourceName: "fastly_service_logging_cloudfiles.test",
				ImportStateIdFunc: func(_ *terraform.State) (string, error) {
					return fmt.Sprintf("%s/%s/%s", serviceID, versionNumber, loggerName), nil
				},
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccFastlyServiceLoggingCloudfiles_clearToDefaults sets the optional
// attributes, then removes them, and verifies each reverts to its schema default
// (or, for placement, to unset — it has no default) rather than leaving a
// perpetual diff.
func TestAccFastlyServiceLoggingCloudfiles_clearToDefaults(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	loggerName := fmt.Sprintf("cloudfiles-logger-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: ConfigLoggingCloudfilesUpdated(serviceName, domainName, loggerName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "region", "LON"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "processing_region", "eu"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "placement", "none"),
				),
			},
			{
				Config: ConfigLoggingCloudfilesBasic(serviceName, domainName, loggerName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "region", ""),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "processing_region", "none"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "format_version", "2"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "response_condition", ""),
					// placement is left unconfigured here, which is distinct from
					// explicitly set to "none" — see
					// TestAccFastlyServiceLoggingCloudfiles_placementUnsetVsNone.
					resource.TestCheckNoResourceAttr("fastly_service_logging_cloudfiles.test", "placement"),
				),
			},
		},
	})
}

// TestAccFastlyServiceLoggingCloudfiles_placementUnsetVsNone verifies that
// leaving placement unconfigured and explicitly setting it to "none" are
// distinct, round-trippable states — not just "on create" but across updates in
// both directions — rather than being collapsed together, since the API treats
// an unset placement (auto-place in vcl_log/vcl_deliver) differently from an
// explicit "none" (suppress the log statement entirely).
func TestAccFastlyServiceLoggingCloudfiles_placementUnsetVsNone(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	loggerName := fmt.Sprintf("cloudfiles-logger-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				// Start unset.
				Config: ConfigLoggingCloudfilesBasic(serviceName, domainName, loggerName),
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists("fastly_service_cdn.test"),
					resource.TestCheckNoResourceAttr("fastly_service_logging_cloudfiles.test", "placement"),
				),
			},
			{
				// Update to explicit "none".
				Config: ConfigLoggingCloudfilesUpdated(serviceName, domainName, loggerName),
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists("fastly_service_cdn.test"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "placement", "none"),
				),
			},
			{
				// Update back to unset.
				Config: ConfigLoggingCloudfilesBasic(serviceName, domainName, loggerName),
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists("fastly_service_cdn.test"),
					resource.TestCheckNoResourceAttr("fastly_service_logging_cloudfiles.test", "placement"),
				),
			},
			{
				// The API's null response must leave no residual diff against the
				// same, still-unset config.
				Config:   ConfigLoggingCloudfilesBasic(serviceName, domainName, loggerName),
				PlanOnly: true,
			},
		},
	})
}

// TestAccFastlyServiceLoggingCloudfiles_versionUpdateInPlace verifies that
// bumping the explicit resource's version argument is an in-place update
// against the new version rather than a destroy-and-recreate. The explicit
// clone workflow copies the endpoint into the new version, so version is
// intentionally not replacement-forcing (unlike service_id and name).
func TestAccFastlyServiceLoggingCloudfiles_versionUpdateInPlace(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	loggerName := fmt.Sprintf("cloudfiles-logger-%s", acctest.RandString(10))

	var serviceID string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: ConfigLoggingCloudfilesAtVersion(serviceName, domainName, loggerName, 1),
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists("fastly_service_cdn.test"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "name", loggerName),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "version", "1"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["fastly_service_logging_cloudfiles.test"]
						if !ok {
							return fmt.Errorf("cloudfiles resource not found")
						}
						serviceID = rs.Primary.Attributes["service_id"]
						return nil
					},
				),
			},
			{
				PreConfig: func() {
					client, err := NewFastlyClient()
					if err != nil {
						t.Fatalf("error creating Fastly client: %s", err)
					}
					if _, err := client.CloneVersion(context.Background(), &fastly.CloneVersionInput{
						ServiceID:      serviceID,
						ServiceVersion: 1,
					}); err != nil {
						t.Fatalf("error cloning version 1: %s", err)
					}
				},
				Config: ConfigLoggingCloudfilesAtVersion(serviceName, domainName, loggerName, 2),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("fastly_service_logging_cloudfiles.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists("fastly_service_cdn.test"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "name", loggerName),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "version", "2"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["fastly_service_logging_cloudfiles.test"]
						if !ok {
							return fmt.Errorf("cloudfiles resource not found")
						}

						gotID := rs.Primary.Attributes["id"]
						wantID := fmt.Sprintf("%s-2-%s", serviceID, loggerName)
						if gotID != wantID {
							return fmt.Errorf("expected id %q to reflect version 2, got %q", wantID, gotID)
						}

						client, err := NewFastlyClient()
						if err != nil {
							return fmt.Errorf("error creating Fastly client: %w", err)
						}
						if _, err := client.GetCloudfiles(context.Background(), &fastly.GetCloudfilesInput{
							ServiceID:      serviceID,
							ServiceVersion: 2,
							Name:           loggerName,
						}); err != nil {
							return fmt.Errorf("error fetching Cloudfiles logging endpoint at version 2: %w", err)
						}

						return nil
					},
				),
			},
		},
	})
}

// TestAccFastlyServiceLoggingCloudfiles_computeRejectsVCLOnlyFields verifies
// that fastly_service_logging_cloudfiles rejects format (a VCL-only attribute)
// when attached to a Compute service. The standalone resource's schema is
// shared across both service types, so this is enforced by
// ValidateNoVCLOnlyAttributesForCompute at apply time rather than by the schema
// itself.
func TestAccFastlyServiceLoggingCloudfiles_computeRejectsVCLOnlyFields(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	loggerName := fmt.Sprintf("cloudfiles-logger-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      ConfigLoggingCloudfilesComputeFormat(serviceName, loggerName),
				ExpectError: regexp.MustCompile("VCL-only attributes not supported on Compute services"),
			},
		},
	})
}

// TestAccFastlyServiceLoggingCloudfiles_formatDefault catches upstream changes
// to the format Fastly assigns when none is sent, which would leave
// constants.LoggingCloudfilesDefaultFormat stale. Compute is used because it's
// the only path that omits format from the request - on VCL the schema default
// is always sent, so the API just echoes our own constant back.
func TestAccFastlyServiceLoggingCloudfiles_formatDefault(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	loggerName := fmt.Sprintf("cloudfiles-logger-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_compute"),
		Steps: []resource.TestStep{
			{
				Config: ConfigLoggingCloudfilesCompute(serviceName, loggerName),
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists("fastly_service_compute.test"),
					CheckLoggingCloudfilesFormatDefault("fastly_service_compute.test", loggerName, 1),
				),
			},
		},
	})
}

// TestAccFastlyServiceLoggingCloudfiles_computeConsistentAfterApply covers the
// whole plan -> API response -> flatten -> state path on a Compute service,
// which the unit tests cannot reach. The VCL-only attributes are never sent for
// Compute, but their schema defaults still land in the plan, so the API's own
// values (a different default format, and placement forced to "none" on wasm)
// used to be read back into state and fail Terraform's post-apply consistency
// check with "Provider produced inconsistent result after apply". The trailing
// PlanOnly step then proves the same values survive a refresh with no residual
// diff.
func TestAccFastlyServiceLoggingCloudfiles_computeConsistentAfterApply(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	loggerName := fmt.Sprintf("cloudfiles-logger-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_compute"),
		Steps: []resource.TestStep{
			{
				Config: ConfigLoggingCloudfilesCompute(serviceName, loggerName),
				Check: resource.ComposeTestCheckFunc(
					CheckServiceExists("fastly_service_compute.test"),
					CheckLoggingCloudfilesExistsInFastly("fastly_service_compute.test", loggerName, 1),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "name", loggerName),
					// The VCL-only attributes must hold their schema defaults, not
					// whatever the API returned for the wasm service.
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "format", constants.LoggingCloudfilesDefaultFormat),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "format_version", "2"),
					resource.TestCheckResourceAttr("fastly_service_logging_cloudfiles.test", "response_condition", ""),
					resource.TestCheckNoResourceAttr("fastly_service_logging_cloudfiles.test", "placement"),
				),
			},
			{
				Config:   ConfigLoggingCloudfilesCompute(serviceName, loggerName),
				PlanOnly: true,
			},
		},
	})
}

// CheckLoggingCloudfilesFormatDefault fails if the format Fastly reports for a
// logging endpoint differs from constants.LoggingCloudfilesDefaultFormat. Reads
// the API directly, since FlattenToComputeNestedModel writes the constant into
// state without consulting the response. Only meaningful on an endpoint created
// without a format in the request.
func CheckLoggingCloudfilesFormatDefault(serviceName, loggerName string, version int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[serviceName]
		if !ok {
			return fmt.Errorf("service not found: %s", serviceName)
		}

		client, err := NewFastlyClient()
		if err != nil {
			return fmt.Errorf("error creating Fastly client: %w", err)
		}

		logger, err := client.GetCloudfiles(context.Background(), &fastly.GetCloudfilesInput{
			ServiceID:      rs.Primary.ID,
			ServiceVersion: version,
			Name:           loggerName,
		})
		if err != nil {
			return fmt.Errorf("error fetching Cloudfiles logging endpoint from Fastly: %w", err)
		}
		if logger == nil {
			return fmt.Errorf("Cloudfiles logging endpoint %s not found in Fastly", loggerName)
		}

		if logger.Format == nil {
			return fmt.Errorf("Fastly returned a null format for Cloudfiles logging endpoint %s, expected its default format", loggerName)
		}

		if got := *logger.Format; got != constants.LoggingCloudfilesDefaultFormat {
			return fmt.Errorf(
				"constants.LoggingCloudfilesDefaultFormat no longer matches the format Fastly assigns by default\ngot from API: %q\nconstant:     %q",
				got, constants.LoggingCloudfilesDefaultFormat,
			)
		}

		return nil
	}
}

// CheckLoggingCloudfilesExistsInFastly verifies a Cloudfiles logging endpoint
// exists in the Fastly API.
func CheckLoggingCloudfilesExistsInFastly(serviceName, loggerName string, version int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[serviceName]
		if !ok {
			return fmt.Errorf("service not found: %s", serviceName)
		}

		client, err := NewFastlyClient()
		if err != nil {
			return fmt.Errorf("error creating Fastly client: %w", err)
		}

		logger, err := client.GetCloudfiles(context.Background(), &fastly.GetCloudfilesInput{
			ServiceID:      rs.Primary.ID,
			ServiceVersion: version,
			Name:           loggerName,
		})
		if err != nil {
			return fmt.Errorf("error fetching Cloudfiles logging endpoint from Fastly: %w", err)
		}

		if logger == nil {
			return fmt.Errorf("Cloudfiles logging endpoint %s not found in Fastly", loggerName)
		}

		return nil
	}
}
