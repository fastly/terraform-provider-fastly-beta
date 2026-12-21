package acceptancetests

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// sdkv2UpgradeSourceVersion is the published SDKv2 release that creates the
// state these tests upgrade.
const sdkv2UpgradeSourceVersion = "10.6.0"

func configSameNameUpgrade(blockPath, name, tsigSecret, keyPEM, datadogKey, jiraToken string) string {
	return RenderBlock(blockPath, map[string]string{
		"NAME":        name,
		"TSIG_SECRET": tsigSecret,
		"KEY_PEM":     strings.TrimSuffix(keyPEM, "\n"),
		"DATADOG_KEY": datadogKey,
		"JIRA_TOKEN":  jiraToken,
	})
}

// TestAccFastlySameNameStateUpgrade_fromSDKv2 creates resources with the
// published SDKv2 provider, then plans the same state with this provider and
// the manually migrated configuration. The plan must be empty: no resource is
// replaced or updated, and secrets that can't be read back stay in state.
//
// It can't run in parallel: TF_ACC_PROVIDER_NAMESPACE is process-wide, and it
// registers this provider as fastly/fastly so both steps share one address.
func TestAccFastlySameNameStateUpgrade_fromSDKv2(t *testing.T) {
	t.Setenv(resource.EnvTfAccProviderNamespace, "fastly")
	t.Setenv("FASTLY_API_KEY", os.Getenv("FASTLY_API_TOKEN"))

	name := fmt.Sprintf("tf-test-upgrade-%s", acctest.RandString(10))
	tsigSecret := base64.StdEncoding.EncodeToString([]byte(acctest.RandString(32)))
	_, keyPEM := generateTLSKey(t)
	datadogKey := acctest.RandString(32)
	jiraToken := acctest.RandString(32)

	var omittedSecret, emptySecret string

	resource.Test(t, resource.TestCase{
		PreCheck: func() { PreCheck(t) },
		CheckDestroy: resource.ComposeTestCheckFunc(
			CheckTSIGKeyDestroy,
			CheckTLSPrivateKeyDestroy,
			CheckObjectStorageAccessKeyDestroy,
			CheckCustomDashboardDestroy,
			CheckIntegrationDestroy,
		),
		Steps: []resource.TestStep{
			{
				ExternalProviders: map[string]resource.ExternalProvider{
					"fastly": {Source: "fastly/fastly", VersionConstraint: "= " + sdkv2UpgradeSourceVersion},
				},
				Config: configSameNameUpgrade("internal/acceptance_tests/blocks/same_name_upgrade_sdkv2.tf", name, tsigSecret, keyPEM, datadogKey, jiraToken),
				Check: resource.ComposeTestCheckFunc(
					captureResourceAttr("fastly_object_storage_access_keys.omitted_buckets", "secret_key", &omittedSecret),
					captureResourceAttr("fastly_object_storage_access_keys.empty_buckets", "secret_key", &emptySecret),
				),
			},
			{
				ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
				Config:                   configSameNameUpgrade("internal/acceptance_tests/blocks/same_name_upgrade_migrated.tf", name, tsigSecret, keyPEM, datadogKey, jiraToken),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("fastly_tsig_key.test", "secret.value", tsigSecret),
					resource.TestCheckNoResourceAttr("fastly_tsig_key.test", "description"),
					resource.TestCheckResourceAttrSet("fastly_tls_private_key.test", "private_key.pem"),
					checkResourceAttrEqualsCaptured("fastly_object_storage_access_keys.omitted_buckets", "authentication.secret_key", &omittedSecret),
					checkResourceAttrEqualsCaptured("fastly_object_storage_access_keys.empty_buckets", "authentication.secret_key", &emptySecret),
					resource.TestCheckResourceAttr("fastly_custom_dashboard.test", "dashboard_item.0.key", "requests"),
					resource.TestCheckResourceAttr("fastly_custom_dashboard.test", "dashboard_item.0.id", "requests"),
					resource.TestCheckResourceAttr("fastly_integration.datadog", "config.%", "1"),
					resource.TestCheckResourceAttr("fastly_integration.datadog", "config.site", "datadoghq.eu"),
					resource.TestCheckResourceAttr("fastly_integration.datadog", "authentication.apikey", datadogKey),
					resource.TestCheckResourceAttr("fastly_integration.jira", "config.%", "4"),
					resource.TestCheckResourceAttr("fastly_integration.jira", "authentication.%", "1"),
					resource.TestCheckResourceAttr("fastly_integration.jira", "authentication.token", jiraToken),
				),
			},
		},
	})
}
