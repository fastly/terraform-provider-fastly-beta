package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/fastly/go-fastly/v19/fastly"
)

// These tests cover collection resources that own no members while the
// remote collection is not empty. Refreshes, including refresh-only runs,
// must never adopt the undeclared members, and destroying the resource must
// leave them in place.

func TestAccFastlyServiceCDNACLEntries_emptyOwnershipNeverAdopts(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	aclName := fmt.Sprintf("acl_%s", acctest.RandString(10))
	entries := "fastly_service_cdn_acl_entries.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: ConfigACLEntriesACLOnly(serviceName, domainName, aclName),
				Check:  InsertACLEntry("fastly_service_cdn.test", aclName, "203.0.113.5", 32, "external"),
			},
			{
				Config: ConfigACLEntriesDelete(serviceName, domainName, aclName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(entries, "entry.#", "0"),
					CheckACLEntriesRemoteState("fastly_service_cdn.test", aclName, 1),
				),
			},
			{
				// Add a second external entry while the resource is in state.
				Config: ConfigACLEntriesDelete(serviceName, domainName, aclName),
				Check:  InsertACLEntry("fastly_service_cdn.test", aclName, "198.51.100.9", 32, "also-external"),
			},
			{
				RefreshState: true,
				Check:        resource.TestCheckResourceAttr(entries, "entry.#", "0"),
			},
			{
				RefreshState: true,
				Check:        resource.TestCheckResourceAttr(entries, "entry.#", "0"),
			},
			{
				Config:             ConfigACLEntriesDelete(serviceName, domainName, aclName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: ConfigACLEntriesACLOnly(serviceName, domainName, aclName),
				Check:  CheckACLEntriesRemoteState("fastly_service_cdn.test", aclName, 2),
			},
		},
	})
}

// TestAccFastlyServiceCDNACLEntries_ownedEntryDeletedRemotely covers the case
// where every owned entry disappears out of band: the resource must plan to
// recreate it, not adopt the external entries left in the ACL.
func TestAccFastlyServiceCDNACLEntries_ownedEntryDeletedRemotely(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	aclName := fmt.Sprintf("acl_%s", acctest.RandString(10))
	entries := "fastly_service_cdn_acl_entries.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: ConfigACLEntriesACLOnly(serviceName, domainName, aclName),
				Check:  InsertACLEntry("fastly_service_cdn.test", aclName, "203.0.113.5", 32, "external"),
			},
			{
				Config: ConfigACLEntriesCreate(serviceName, domainName, aclName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(entries, "entry.#", "1"),
					CheckACLEntriesRemoteState("fastly_service_cdn.test", aclName, 2),
				),
			},
			{
				// The Check deletes the owned entry after apply, so the
				// post-apply refresh plan must show it being recreated.
				Config:             ConfigACLEntriesCreate(serviceName, domainName, aclName),
				ExpectNonEmptyPlan: true,
				Check:              DeleteACLEntry("fastly_service_cdn.test", aclName, "127.0.0.1", 24),
			},
			{
				// The follow-up plan recreates only the owned entry; adopting
				// the external entry would instead leave entry.# at 1.
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
				Check:              resource.TestCheckResourceAttr(entries, "entry.#", "0"),
			},
			{
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
				Check:              resource.TestCheckResourceAttr(entries, "entry.#", "0"),
			},
			{
				Config: ConfigACLEntriesCreate(serviceName, domainName, aclName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(entries, "entry.#", "1"),
					CheckACLEntriesRemoteState("fastly_service_cdn.test", aclName, 2),
					CheckACLEntryPresent("fastly_service_cdn.test", aclName, "203.0.113.5", 32),
				),
			},
		},
	})
}

// TestAccFastlyServiceCDNACLEntries_importAdoptsExternalEntries verifies that
// an explicit import, unlike a refresh, takes ownership of every remote entry.
func TestAccFastlyServiceCDNACLEntries_importAdoptsExternalEntries(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	aclName := fmt.Sprintf("acl_%s", acctest.RandString(10))
	entries := "fastly_service_cdn_acl_entries.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn"),
		Steps: []resource.TestStep{
			{
				Config: ConfigACLEntriesACLOnly(serviceName, domainName, aclName),
				Check:  InsertACLEntry("fastly_service_cdn.test", aclName, "203.0.113.5", 32, "external"),
			},
			{
				Config: ConfigACLEntriesCreate(serviceName, domainName, aclName),
				Check:  resource.TestCheckResourceAttr(entries, "entry.#", "1"),
			},
			{
				ResourceName: entries,
				ImportState:  true,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("expected 1 imported resource, got %d", len(states))
					}
					if got := states[0].Attributes["entry.#"]; got != "2" {
						return fmt.Errorf("expected import to adopt 2 entries, got %s", got)
					}
					return nil
				},
			},
		},
	})
}

func TestAccFastlyACLEntries_emptyOwnershipNeverAdopts(t *testing.T) {
	t.Parallel()
	aclName := fmt.Sprintf("tf_test_acl_entries_empty_%s", acctest.RandString(10))
	entries := "fastly_acl_entries.acl_entries"
	external := map[string]string{
		"10.0.0.0/8":    "ALLOW",
		"172.16.0.0/12": "BLOCK",
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckACLDestroy,
		Steps: []resource.TestStep{
			{
				Config: ConfigACL(aclName),
				Check:  InsertStandaloneACLEntry("fastly_acl.acl", "10.0.0.0/8", "ALLOW"),
			},
			{
				Config: ConfigACLEntries(aclName, map[string]string{}),
				Check:  resource.TestCheckResourceAttr(entries, "entries.%", "0"),
			},
			{
				Config: ConfigACLEntries(aclName, map[string]string{}),
				Check:  InsertStandaloneACLEntry(entries, "172.16.0.0/12", "BLOCK"),
			},
			{
				RefreshState: true,
				Check:        resource.TestCheckResourceAttr(entries, "entries.%", "0"),
			},
			{
				Config:             ConfigACLEntries(aclName, map[string]string{}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: ConfigACL(aclName),
				Check:  CheckStandaloneACLEntriesRemoteState("fastly_acl.acl", external),
			},
		},
	})
}

func TestAccFastlyConfigStoreItems_emptyOwnershipNeverAdopts(t *testing.T) {
	t.Parallel()
	storeName := fmt.Sprintf("tf_test_items_empty_%s", acctest.RandString(10))
	items := "fastly_configstore_items.items"
	external := map[string]string{
		"external-1": "outside-terraform",
		"external-2": "also-outside-terraform",
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckConfigStoreDestroy,
		Steps: []resource.TestStep{
			{
				Config: ConfigConfigStore(storeName),
				Check:  InsertConfigStoreItem("fastly_configstore.store", "external-1", "outside-terraform"),
			},
			{
				Config: ConfigConfigStoreItems(storeName, map[string]string{}),
				Check:  resource.TestCheckResourceAttr(items, "items.%", "0"),
			},
			{
				Config: ConfigConfigStoreItems(storeName, map[string]string{}),
				Check:  InsertConfigStoreItem("fastly_configstore.store", "external-2", "also-outside-terraform"),
			},
			{
				RefreshState: true,
				Check:        resource.TestCheckResourceAttr(items, "items.%", "0"),
			},
			{
				Config:             ConfigConfigStoreItems(storeName, map[string]string{}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: ConfigConfigStore(storeName),
				Check:  CheckConfigStoreItemsRemoteState("fastly_configstore.store", external),
			},
		},
	})
}

func TestAccFastlyServiceDictionaryItems_emptyOwnershipNeverAdopts(t *testing.T) {
	t.Parallel()
	serviceName := fmt.Sprintf("tf-test-%s", acctest.RandString(10))
	domainName := fmt.Sprintf("%s.fastly-example.com", acctest.RandString(10))
	dictionaryName := fmt.Sprintf("dict_%s", acctest.RandString(10))
	items := "fastly_service_dictionary_items.items"
	external := map[string]string{
		"external-1": "outside-terraform",
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories(),
		CheckDestroy:             CheckServiceDestroy("fastly_service_cdn_auto"),
		Steps: []resource.TestStep{
			{
				Config: ConfigServiceDictionaryItems(serviceName, domainName, dictionaryName, map[string]string{}),
				Check:  resource.TestCheckResourceAttr(items, "items.%", "0"),
			},
			{
				Config: ConfigServiceDictionaryItems(serviceName, domainName, dictionaryName, map[string]string{}),
				Check:  InsertDictionaryItem(items, "external-1", "outside-terraform"),
			},
			{
				RefreshState: true,
				Check:        resource.TestCheckResourceAttr(items, "items.%", "0"),
			},
			{
				Config:             ConfigServiceDictionaryItems(serviceName, domainName, dictionaryName, map[string]string{}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: ConfigCDNAutoWithDictionary(serviceName, domainName, dictionaryName),
				Check:  CheckDictionaryRemoteState("fastly_service_cdn_auto.test", "dictionary.0", external),
			},
		},
	})
}

// DeleteACLEntry deletes an ACL entry directly via the API, bypassing
// Terraform, to simulate an owned entry removed out of band.
func DeleteACLEntry(serviceResource, aclName, ip string, subnet int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		client, serviceID, aclID, err := lookupServiceAndACLID(s, serviceResource, aclName)
		if err != nil {
			return err
		}

		entry, err := findRemoteACLEntry(client, serviceID, aclID, ip, subnet)
		if err != nil {
			return err
		}
		if entry == nil || entry.EntryID == nil {
			return fmt.Errorf("ACL entry %s/%d not found", ip, subnet)
		}

		if err := client.DeleteACLEntry(context.Background(), &fastly.DeleteACLEntryInput{
			ServiceID: serviceID,
			ACLID:     aclID,
			EntryID:   *entry.EntryID,
		}); err != nil {
			return fmt.Errorf("error deleting ACL entry: %w", err)
		}
		return nil
	}
}
