package acceptancetests

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/key"
	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/providerconnection"
	"github.com/fastly/terraform-provider-fastly-beta/internal/errors"
)

const (
	aiRuntimeControlProviderConnection = "fastly_ai_runtime_control_provider_connection.test"
	aiRuntimeControlVirtualKey         = "fastly_ai_runtime_control_virtual_key.test"
	aiRuntimeControlFailoverPolicy     = "fastly_ai_runtime_control_virtual_key_failover_policy.test"
)

func TestAccFastlyAIRuntimeControlProviderConnection_apiKey(t *testing.T) {
	t.Parallel()
	name := fmt.Sprintf("tf-test-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             checkAIRuntimeControlProviderConnectionDestroy,
		Steps: []resource.TestStep{
			{
				Config: configAIRuntimeControlProviderConnection(name, "test-api-key", "gpt-4o"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(aiRuntimeControlProviderConnection, "name", name),
					resource.TestCheckResourceAttr(aiRuntimeControlProviderConnection, "auth_type", "api-key"),
					resource.TestCheckResourceAttr(aiRuntimeControlProviderConnection, "base_url", "https://api.openai.com"),
					resource.TestCheckResourceAttr(aiRuntimeControlProviderConnection, "models.#", "1"),
					resource.TestCheckNoResourceAttr(aiRuntimeControlProviderConnection, "region"),
					resource.TestCheckResourceAttrSet(aiRuntimeControlProviderConnection, "secret_id"),
					resource.TestCheckResourceAttrSet(aiRuntimeControlProviderConnection, "created_at"),
					checkAIRuntimeControlProviderConnectionModels(aiRuntimeControlProviderConnection, "gpt-4o"),
				),
			},
			{
				Config: configAIRuntimeControlProviderConnection(name, "rotated-api-key", "gpt-4o", "gpt-4o-mini"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(aiRuntimeControlProviderConnection, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(aiRuntimeControlProviderConnection, "models.#", "2"),
					resource.TestCheckResourceAttr(aiRuntimeControlProviderConnection, "authentication.api_key", "rotated-api-key"),
					checkAIRuntimeControlProviderConnectionModels(aiRuntimeControlProviderConnection, "gpt-4o", "gpt-4o-mini"),
				),
			},
			{
				ResourceName:      aiRuntimeControlProviderConnection,
				ImportState:       true,
				ImportStateVerify: true,
				// Credentials are never returned by the API.
				ImportStateVerifyIgnore: []string{"authentication"},
			},
		},
	})
}

// TestAccFastlyAIRuntimeControlProviderConnection_awsIAM uses a placeholder
// role, since the role is only assumed when requests are sent.
func TestAccFastlyAIRuntimeControlProviderConnection_awsIAM(t *testing.T) {
	t.Parallel()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             checkAIRuntimeControlProviderConnectionDestroy,
		Steps: []resource.TestStep{
			{
				Config: configAIRuntimeControlProviderConnectionAWSIAM("us-east-1", "arn:aws:iam::123456789012:role/FastlyBedrockAccess"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(aiRuntimeControlProviderConnection, "name", "bedrock"),
					resource.TestCheckResourceAttr(aiRuntimeControlProviderConnection, "auth_type", "aws-iam"),
					resource.TestCheckResourceAttr(aiRuntimeControlProviderConnection, "region", "us-east-1"),
					resource.TestCheckNoResourceAttr(aiRuntimeControlProviderConnection, "base_url"),
				),
			},
			{
				Config: configAIRuntimeControlProviderConnectionAWSIAM("us-west-2", "arn:aws:iam::123456789012:role/FastlyBedrockAccessUpdated"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(aiRuntimeControlProviderConnection, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(aiRuntimeControlProviderConnection, "region", "us-west-2"),
					resource.TestCheckResourceAttr(aiRuntimeControlProviderConnection, "authentication.customer_role_arn", "arn:aws:iam::123456789012:role/FastlyBedrockAccessUpdated"),
				),
			},
			{
				ResourceName:            aiRuntimeControlProviderConnection,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"authentication"},
			},
		},
	})
}

func TestAccFastlyAIRuntimeControlVirtualKey_basic(t *testing.T) {
	t.Parallel()
	name := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	var keyID string

	// Near-future expirations, matching what is known to work. The first is
	// offset-based so the test also covers convergence with the UTC value the
	// API returns.
	expiresAt := time.Now().Add(48 * time.Hour).Truncate(time.Second).In(time.FixedZone("", -4*60*60)).Format(time.RFC3339)
	expiresAtUpdated := time.Now().Add(72 * time.Hour).UTC().Truncate(time.Second).Format(time.RFC3339)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             checkAIRuntimeControlVirtualKeyDestroy,
		Steps: []resource.TestStep{
			{
				// An offset-based expires_at must converge with the UTC value
				// the API returns; the post-apply empty-plan check covers it.
				Config: configAIRuntimeControlVirtualKey(map[string]string{
					"NAME":       name,
					"EXPIRES_AT": expiresAt,
					"RPM_LIMIT":  "60",
				}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(aiRuntimeControlVirtualKey, "name", name),
					resource.TestCheckResourceAttr(aiRuntimeControlVirtualKey, "provider_name", "Anthropic"),
					resource.TestCheckResourceAttr(aiRuntimeControlVirtualKey, "expires_at", expiresAt),
					resource.TestCheckResourceAttr(aiRuntimeControlVirtualKey, "rpm_limit", "60"),
					resource.TestCheckNoResourceAttr(aiRuntimeControlVirtualKey, "tpm_limit"),
					resource.TestCheckResourceAttr(aiRuntimeControlVirtualKey, "spend_limit_enabled", "false"),
					resource.TestCheckResourceAttrSet(aiRuntimeControlVirtualKey, "authentication.access_token"),
					resource.TestCheckResourceAttrSet(aiRuntimeControlVirtualKey, "created_at"),
					resource.TestCheckNoResourceAttr(aiRuntimeControlVirtualKey, "model"),
					captureResourceID(aiRuntimeControlVirtualKey, &keyID),
				),
			},
			{
				Config: configAIRuntimeControlVirtualKey(map[string]string{
					"NAME":            name + "-renamed",
					"EXPIRES_AT":      expiresAtUpdated,
					"SECURITY_ACTION": "block",
					"SPEND_LIMIT":     "true",
				}),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(aiRuntimeControlVirtualKey, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(aiRuntimeControlVirtualKey, "name", name+"-renamed"),
					resource.TestCheckResourceAttr(aiRuntimeControlVirtualKey, "security_enabled", "true"),
					resource.TestCheckResourceAttr(aiRuntimeControlVirtualKey, "security_action", "block"),
					resource.TestCheckNoResourceAttr(aiRuntimeControlVirtualKey, "rpm_limit"),
					resource.TestCheckResourceAttr(aiRuntimeControlVirtualKey, "spend_limit_enabled", "true"),
					resource.TestCheckResourceAttrSet(aiRuntimeControlVirtualKey, "spend_limit_enabled_on"),
					resource.TestCheckResourceAttrSet(aiRuntimeControlVirtualKey, "authentication.access_token"),
					checkResourceIDUnchanged(aiRuntimeControlVirtualKey, &keyID),
				),
			},
			{
				// An expiration can't be cleared in place.
				Config: configAIRuntimeControlVirtualKey(map[string]string{
					"NAME":            name + "-renamed",
					"SECURITY_ACTION": "block",
					"SPEND_LIMIT":     "true",
				}),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(aiRuntimeControlVirtualKey, plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(aiRuntimeControlVirtualKey, "expires_at"),
					resource.TestCheckResourceAttrSet(aiRuntimeControlVirtualKey, "authentication.access_token"),
				),
			},
			{
				ResourceName:      aiRuntimeControlVirtualKey,
				ImportState:       true,
				ImportStateVerify: true,
				// The access token is only returned when the key is created,
				// and last_used_at can change between reads.
				ImportStateVerifyIgnore: []string{"authentication", "last_used_at"},
			},
		},
	})
}

func TestAccFastlyAIRuntimeControlVirtualKeyFailoverPolicy_basic(t *testing.T) {
	t.Parallel()
	name := fmt.Sprintf("tf-test-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             checkAIRuntimeControlVirtualKeyDestroy,
		Steps: []resource.TestStep{
			{
				Config: configAIRuntimeControlFailoverPolicy(name, false, "primary", "fallback"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(aiRuntimeControlFailoverPolicy, "key_id", aiRuntimeControlVirtualKey, "id"),
					resource.TestCheckResourceAttrPair(aiRuntimeControlFailoverPolicy, "id", aiRuntimeControlVirtualKey, "id"),
					resource.TestCheckResourceAttr(aiRuntimeControlFailoverPolicy, "target.#", "2"),
					resource.TestCheckResourceAttrPair(aiRuntimeControlFailoverPolicy, "target.0.provider_connection_id", "fastly_ai_runtime_control_provider_connection.primary", "id"),
					resource.TestCheckResourceAttrPair(aiRuntimeControlFailoverPolicy, "target.1.provider_connection_id", "fastly_ai_runtime_control_provider_connection.fallback", "id"),
					resource.TestCheckResourceAttr(aiRuntimeControlFailoverPolicy, "timeout_enabled", "true"),
					resource.TestCheckResourceAttr(aiRuntimeControlFailoverPolicy, "rate_limit_429_enabled", "true"),
					resource.TestCheckResourceAttr(aiRuntimeControlFailoverPolicy, "server_error_5xx_enabled", "true"),
				),
			},
			{
				Config: configAIRuntimeControlFailoverPolicy(name, true, "fallback", "primary"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(aiRuntimeControlFailoverPolicy, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(aiRuntimeControlFailoverPolicy, "target.0.provider_connection_id", "fastly_ai_runtime_control_provider_connection.fallback", "id"),
					resource.TestCheckResourceAttrPair(aiRuntimeControlFailoverPolicy, "target.1.provider_connection_id", "fastly_ai_runtime_control_provider_connection.primary", "id"),
					resource.TestCheckResourceAttr(aiRuntimeControlFailoverPolicy, "timeout_enabled", "false"),
				),
			},
			{
				ResourceName:                         aiRuntimeControlFailoverPolicy,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "key_id",
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources[aiRuntimeControlVirtualKey].Primary.ID, nil
				},
			},
			{
				Config: configAIRuntimeControlFailoverPolicy(name, false, "primary"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(aiRuntimeControlFailoverPolicy, "target.#", "1"),
					resource.TestCheckResourceAttr(aiRuntimeControlFailoverPolicy, "timeout_enabled", "true"),
				),
			},
		},
	})
}

func TestAccFastlyAIRuntimeControlDataSources(t *testing.T) {
	t.Parallel()
	name := fmt.Sprintf("tf-test-%s", acctest.RandString(10))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             checkAIRuntimeControlVirtualKeyDestroy,
		Steps: []resource.TestStep{
			{
				Config: RenderBlock("internal/acceptance_tests/blocks/ai_runtime_control_data_sources.tf", map[string]string{"NAME": name}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.fastly_ai_runtime_control_providers.test", "providers.0.id"),
					resource.TestCheckTypeSetElemNestedAttrs("data.fastly_ai_runtime_control_provider_connections.test", "provider_connections.*", map[string]string{
						"name":      name,
						"auth_type": "api-key",
						"base_url":  "https://api.openai.com",
					}),
					resource.TestCheckResourceAttr("data.fastly_ai_runtime_control_virtual_keys.test", "virtual_keys.#", "1"),
					resource.TestCheckResourceAttrPair("data.fastly_ai_runtime_control_virtual_keys.test", "virtual_keys.0.id", aiRuntimeControlVirtualKey, "id"),
					resource.TestCheckResourceAttr("data.fastly_ai_runtime_control_virtual_keys.test", "virtual_keys.0.provider", "Anthropic"),
				),
			},
		},
	})
}

func configAIRuntimeControlProviderConnection(name, apiKey string, models ...string) string {
	quoted := make([]string, len(models))
	for i, m := range models {
		quoted[i] = fmt.Sprintf("%q", m)
	}
	return RenderBlock("internal/acceptance_tests/blocks/ai_runtime_control_provider_connection.tf", map[string]string{
		"NAME":    name,
		"API_KEY": apiKey,
		"MODELS":  strings.Join(quoted, ", "),
	})
}

func configAIRuntimeControlProviderConnectionAWSIAM(region, roleARN string) string {
	return RenderBlock("internal/acceptance_tests/blocks/ai_runtime_control_provider_connection_aws_iam.tf", map[string]string{
		"REGION":   region,
		"ROLE_ARN": roleARN,
	})
}

func configAIRuntimeControlVirtualKey(values map[string]string) string {
	return RenderBlock("internal/acceptance_tests/blocks/ai_runtime_control_virtual_key.tf", values)
}

func configAIRuntimeControlFailoverPolicy(name string, timeoutDisabled bool, targets ...string) string {
	var b strings.Builder
	for _, target := range targets {
		fmt.Fprintf(&b, "\n  target {\n    provider_connection_id = fastly_ai_runtime_control_provider_connection.%s.id\n  }\n", target)
	}
	values := map[string]string{"NAME": name, "TARGETS": b.String()}
	if timeoutDisabled {
		values["TIMEOUT_DISABLED"] = "true"
	}
	return RenderBlock("internal/acceptance_tests/blocks/ai_runtime_control_failover_policy.tf", values)
}

func checkAIRuntimeControlProviderConnectionModels(resourceName string, want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource not found: %s", resourceName)
		}
		client, err := NewFastlyClient()
		if err != nil {
			return err
		}
		got, err := providerconnection.Get(context.Background(), client, &providerconnection.GetInput{ID: new(rs.Primary.ID)})
		if err != nil {
			return fmt.Errorf("error fetching AI Runtime Control provider connection %s: %w", rs.Primary.ID, err)
		}
		have := make(map[string]bool, len(got.Models))
		for _, m := range got.Models {
			have[m] = true
		}
		if len(got.Models) != len(want) {
			return fmt.Errorf("models = %v, want %v", got.Models, want)
		}
		for _, m := range want {
			if !have[m] {
				return fmt.Errorf("models = %v, want %v", got.Models, want)
			}
		}
		return nil
	}
}

func checkResourceIDUnchanged(resourceName string, id *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource not found: %s", resourceName)
		}
		if rs.Primary.ID != *id {
			return fmt.Errorf("%s was replaced: id %s, want %s", resourceName, rs.Primary.ID, *id)
		}
		return nil
	}
}

// Both object types are soft deleted, so a deleted object may still be
// returned with deleted_at set rather than 404ing.
func checkAIRuntimeControlProviderConnectionDestroy(s *terraform.State) error {
	client, err := NewFastlyClient()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "fastly_ai_runtime_control_provider_connection" {
			continue
		}
		pc, err := providerconnection.Get(context.Background(), client, &providerconnection.GetInput{ID: new(rs.Primary.ID)})
		if errors.IsNotFound(err) || (err == nil && pc.DeletedAt != nil) {
			continue
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("AI Runtime Control provider connection %s still exists", rs.Primary.ID)
	}
	return nil
}

func checkAIRuntimeControlVirtualKeyDestroy(s *terraform.State) error {
	if err := checkAIRuntimeControlProviderConnectionDestroy(s); err != nil {
		return err
	}
	client, err := NewFastlyClient()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "fastly_ai_runtime_control_virtual_key" {
			continue
		}
		vk, err := key.Get(context.Background(), client, &key.GetInput{KeyID: new(rs.Primary.ID)})
		if errors.IsNotFound(err) || (err == nil && vk.DeletedAt != nil) {
			continue
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("AI Runtime Control virtual key %s still exists", rs.Primary.ID)
	}
	return nil
}
