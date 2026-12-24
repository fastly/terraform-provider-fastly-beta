package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/fastly/go-fastly/v19/fastly"
)

const testIAMRole = "arn:aws:iam::123456789012:role/tf-test-role"

// testIAMExternalID returns the token's customer ID, one of the external ID forms that
// service version validation accepts.
func testIAMExternalID(t *testing.T) string {
	t.Helper()
	// resource.Test skips without TF_ACC; this lookup runs before it.
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	PreCheck(t)
	client, err := NewFastlyClient()
	if err != nil {
		t.Fatal(err)
	}
	user, err := client.GetCurrentUser(context.Background())
	if err != nil {
		t.Fatalf("get current user: %v", err)
	}
	return fastly.ToValue(user.CustomerID)
}

func TestAccFastlyServiceBackend_iamCDN(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	backendName := fmt.Sprintf("backend-%s", acctest.RandString(10))
	externalID := testIAMExternalID(t)
	const res = "fastly_service_backend.origin"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: configBackendIAMExplicit(ServiceCDN, serviceName, domainName, backendName, "us-east-1", externalID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(res, "iam_vendor", "aws"),
					resource.TestCheckResourceAttr(res, "iam_product", "s3"),
					resource.TestCheckResourceAttr(res, "iam_region", "us-east-1"),
					resource.TestCheckResourceAttr(res, "authentication.iam_role", testIAMRole),
					resource.TestCheckResourceAttr(res, "authentication.iam_external_id", externalID),
					checkBackendIAMInFastly("aws", "us-east-1", testIAMRole, externalID),
				),
			},
			{
				ResourceName:      res,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: backendImportID(res),
			},
			{
				Config: configBackendIAMExplicit(ServiceCDN, serviceName, domainName, backendName, "eu-west-1", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(res, "iam_region", "eu-west-1"),
					resource.TestCheckResourceAttr(res, "authentication.iam_role", testIAMRole),
					resource.TestCheckNoResourceAttr(res, "authentication.iam_external_id"),
					checkBackendIAMInFastly("aws", "eu-west-1", testIAMRole, ""),
				),
			},
			{
				Config: ConfigBackendBasic(serviceName, domainName, backendName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(res, "iam_vendor"),
					resource.TestCheckNoResourceAttr(res, "iam_product"),
					resource.TestCheckNoResourceAttr(res, "iam_region"),
					resource.TestCheckNoResourceAttr(res, "authentication.iam_role"),
					checkBackendIAMInFastly("", "", "", ""),
				),
			},
		},
	})
}

func TestAccFastlyServiceBackend_iamCompute(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	backendName := fmt.Sprintf("backend-%s", acctest.RandString(10))
	externalID := testIAMExternalID(t)
	const res = "fastly_service_backend.origin"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_compute"),
		Steps: []resource.TestStep{
			{
				Config: configBackendIAMExplicit(ServiceCompute, serviceName, "", backendName, "us-east-1", externalID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(res, "iam_vendor", "aws"),
					resource.TestCheckResourceAttr(res, "authentication.iam_role", testIAMRole),
					checkBackendIAMInFastly("aws", "us-east-1", testIAMRole, externalID),
				),
			},
		},
	})
}

func TestAccFastlyServiceBackend_iamValidation(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	backendName := fmt.Sprintf("backend-%s", acctest.RandString(10))

	cases := []struct {
		hcl  string
		want string
	}{
		{hcl: `iam_vendor = "gcp"`, want: `iam_vendor value must be one of`},
		{hcl: `iam_region = "us-east-1"`, want: `"iam_vendor" must be specified when "iam_region" is specified`},
		{hcl: `iam_product = "s3"`, want: `"iam_vendor" must be specified when "iam_product" is specified`},
		{hcl: fmt.Sprintf("authentication = { iam_role = %q }", testIAMRole), want: `"iam_vendor" must be specified when "authentication" is specified`},
		{hcl: `iam_vendor = "aws"` + "\n" + `authentication = { iam_external_id = "x" }`, want: `"iam_role" is required`},
		{hcl: `iam_vendor = "aws"` + "\n" + `iam_region = ""`, want: `iam_region string length must be at least 1`},
	}

	steps := make([]resource.TestStep, 0, len(cases))
	for _, c := range cases {
		steps = append(steps, resource.TestStep{
			Config: BuildConfig(
				ServiceCDN,
				map[string]string{
					"SERVICE_NAME":    serviceName,
					"SERVICE_COMMENT": "",
					"DOMAIN_NAME":     domainName,
					"SERVICE_VERSION": "1",
					"BACKEND_NAME":    backendName,
					"IAM_INVALID":     c.hcl,
				},
				"internal/acceptance_tests/blocks/service_cdn_domain.tf",
				"internal/acceptance_tests/blocks/backend_iam_invalid.tf",
			),
			PlanOnly:    true,
			ExpectError: wrappedErrorRegexp(c.want),
		})
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		Steps:                    steps,
	})
}

func TestAccFastlyServiceCDNAuto_backendIAM(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	backendName := fmt.Sprintf("backend-%s", acctest.RandString(10))
	externalID := testIAMExternalID(t)
	const res = "fastly_service_cdn_auto.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn_auto"),
		Steps: []resource.TestStep{
			{
				Config: BuildConfig(
					ServiceCDNAuto,
					map[string]string{
						"SERVICE_NAME": serviceName, "DOMAIN_NAME": domainName, "BACKEND_NAME": backendName,
						"IAM_EXTERNAL_ID": externalID,
					},
					"internal/acceptance_tests/blocks/domain_single.tf",
					"internal/acceptance_tests/blocks/backend_iam_nested.tf",
				),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(res, "backend.0.iam_vendor", "aws"),
					resource.TestCheckResourceAttr(res, "backend.0.iam_product", "s3"),
					resource.TestCheckResourceAttr(res, "backend.0.iam_region", "us-east-1"),
					resource.TestCheckResourceAttr(res, "backend.0.authentication.iam_role", testIAMRole),
					resource.TestCheckResourceAttr(res, "backend.0.authentication.iam_external_id", externalID),
				),
			},
			{
				Config: ConfigCDNAutoWithBackend(serviceName, domainName, backendName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(res, "backend.0.iam_vendor"),
					resource.TestCheckNoResourceAttr(res, "backend.0.authentication.iam_role"),
				),
			},
		},
	})
}

func TestAccFastlyServiceComputeAuto_backendIAM(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	backendName := fmt.Sprintf("backend-%s", acctest.RandString(10))
	externalID := testIAMExternalID(t)
	const res = "fastly_service_compute_auto.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_compute_auto"),
		Steps: []resource.TestStep{
			{
				Config: BuildConfig(
					ServiceComputeAuto,
					map[string]string{
						"SERVICE_NAME": serviceName, "DOMAIN_NAME": domainName, "BACKEND_NAME": backendName,
						"PACKAGE_PATH": GetPackagePath(), "IAM_EXTERNAL_ID": externalID,
					},
					"internal/acceptance_tests/blocks/domain_single.tf",
					"internal/acceptance_tests/blocks/backend_iam_nested.tf",
					"internal/acceptance_tests/blocks/package.tf",
				),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(res, "backend.0.iam_vendor", "aws"),
					resource.TestCheckResourceAttr(res, "backend.0.authentication.iam_role", testIAMRole),
					resource.TestCheckResourceAttr(res, "backend.0.authentication.iam_external_id", externalID),
				),
			},
		},
	})
}

func configBackendIAMExplicit(serviceType ServiceType, serviceName, domainName, backendName, region, externalID string) string {
	auth := fmt.Sprintf("    iam_role = %q", testIAMRole)
	if externalID != "" {
		auth += fmt.Sprintf("\n    iam_external_id = %q", externalID)
	}
	blocks := []string{"internal/acceptance_tests/blocks/backend_iam_explicit.tf"}
	if serviceType == ServiceCDN {
		blocks = append([]string{"internal/acceptance_tests/blocks/service_cdn_domain.tf"}, blocks...)
	}
	return BuildConfig(
		serviceType,
		map[string]string{
			"SERVICE_NAME":       serviceName,
			"SERVICE_COMMENT":    "",
			"DOMAIN_NAME":        domainName,
			"SERVICE_VERSION":    "1",
			"SERVICE_REF":        fmt.Sprintf("fastly_%s.test.id", serviceType),
			"BACKEND_NAME":       backendName,
			"IAM_REGION":         region,
			"IAM_AUTHENTICATION": auth,
		},
		blocks...,
	)
}

func backendImportID(resourceName string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", resourceName)
		}
		a := rs.Primary.Attributes
		return fmt.Sprintf("%s/%s/%s", a["service_id"], a["version"], a["name"]), nil
	}
}

func checkBackendIAMInFastly(vendor, region, role, externalID string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources["fastly_service_backend.origin"]
		if !ok {
			return fmt.Errorf("fastly_service_backend.origin not found in state")
		}
		client, err := NewFastlyClient()
		if err != nil {
			return err
		}
		a := rs.Primary.Attributes
		var version int
		if _, err := fmt.Sscan(a["version"], &version); err != nil {
			return err
		}
		b, err := client.GetBackend(context.Background(), &fastly.GetBackendInput{
			ServiceID: a["service_id"], ServiceVersion: version, Name: a["name"],
		})
		if err != nil {
			return err
		}
		for field, pair := range map[string][2]string{
			"iam_vendor":      {vendor, fastly.ToValue(b.IAMVendor)},
			"iam_region":      {region, fastly.ToValue(b.IAMRegion)},
			"iam_role":        {role, fastly.ToValue(b.IAMRole)},
			"iam_external_id": {externalID, fastly.ToValue(b.IAMExternalID)},
		} {
			if pair[0] != pair[1] {
				return fmt.Errorf("backend %s: %s = %q in Fastly, want %q", a["name"], field, pair[1], pair[0])
			}
		}
		return nil
	}
}

// wrappedErrorRegexp matches words across the line wrapping Terraform applies to diagnostics.
func wrappedErrorRegexp(message string) *regexp.Regexp {
	words := strings.Fields(message)
	for i, w := range words {
		words[i] = regexp.QuoteMeta(w)
	}
	return regexp.MustCompile(`(?s)` + strings.Join(words, `[\s.]+`))
}
