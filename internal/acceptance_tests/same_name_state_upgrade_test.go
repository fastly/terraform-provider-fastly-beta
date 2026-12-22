package acceptancetests

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"reflect"
	"sort"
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

// expectNoPlannedAttributeChanges fails with every changed attribute path, so
// a failure shows what would change. Strings are reported only as null, empty,
// or their length, so secrets never appear in test output.
//
// An update that changes no values and only which values are marked sensitive
// is allowed: SDKv2 marked a whole attribute, such as the TSIG key secret, where
// the target marks a nested value. Terraform records that in state without
// calling the provider.
type expectNoPlannedAttributeChanges struct{}

func (expectNoPlannedAttributeChanges) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	var problems []string
	for _, rc := range req.Plan.ResourceChanges {
		if rc.Change == nil || rc.Change.Actions.NoOp() {
			continue
		}
		var diffs []string
		diffPlannedValues("", rc.Change.Before, rc.Change.After, &diffs)
		if len(diffs) == 0 && rc.Change.Actions.Update() {
			if !reflect.DeepEqual(rc.Change.BeforeSensitive, rc.Change.AfterSensitive) {
				continue
			}
			diffs = append(diffs, "update with no value or sensitivity changes")
		}
		sort.Strings(diffs)
		problems = append(problems, fmt.Sprintf("%s %v (replace paths %v):\n    %s",
			rc.Address, rc.Change.Actions, rc.Change.ReplacePaths, strings.Join(diffs, "\n    ")))
	}
	if len(problems) > 0 {
		resp.Error = fmt.Errorf("unexpected planned changes:\n%s", strings.Join(problems, "\n"))
	}
}

func diffPlannedValues(path string, before, after any, out *[]string) {
	beforeMap, beforeIsMap := before.(map[string]any)
	afterMap, afterIsMap := after.(map[string]any)
	if beforeIsMap && afterIsMap {
		keys := map[string]bool{}
		for k := range beforeMap {
			keys[k] = true
		}
		for k := range afterMap {
			keys[k] = true
		}
		for k := range keys {
			diffPlannedValues(strings.TrimPrefix(path+"."+k, "."), beforeMap[k], afterMap[k], out)
		}
		return
	}
	beforeList, beforeIsList := before.([]any)
	afterList, afterIsList := after.([]any)
	if beforeIsList && afterIsList && len(beforeList) == len(afterList) {
		for i := range beforeList {
			diffPlannedValues(fmt.Sprintf("%s.%d", path, i), beforeList[i], afterList[i], out)
		}
		return
	}
	if !reflect.DeepEqual(before, after) {
		*out = append(*out, fmt.Sprintf("%s: %s -> %s", path, describePlannedValue(before), describePlannedValue(after)))
	}
}

func describePlannedValue(v any) string {
	switch v := v.(type) {
	case nil:
		return "null (or unknown)"
	case string:
		if v == "" {
			return `""`
		}
		return fmt.Sprintf("string(len %d)", len(v))
	case []any:
		return fmt.Sprintf("list(len %d)", len(v))
	case map[string]any:
		return fmt.Sprintf("object(%d keys)", len(v))
	default:
		return fmt.Sprintf("%v", v)
	}
}

// TestAccFastlySameNameStateUpgrade_fromSDKv2 creates resources with the
// published SDKv2 provider, then plans the same state with this provider and
// the manually migrated configuration. No resource may be replaced or
// updated, so applying makes no write requests, and secrets that can't be read
// back stay in state.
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
					PreApply: []plancheck.PlanCheck{expectNoPlannedAttributeChanges{}},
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
					// An omitted and an explicit empty description both keep the stored "".
					resource.TestCheckResourceAttr("fastly_integration.datadog", "description", ""),
					resource.TestCheckResourceAttr("fastly_integration.empty_description", "description", ""),
					resource.TestCheckResourceAttr("fastly_integration.empty_description", "authentication.apikey", datadogKey),
				),
			},
		},
	})
}
