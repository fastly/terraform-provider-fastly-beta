package airuntimecontrolvirtualkey

import (
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fastly/go-fastly/v19/fastly/airuntimecontrol/v1/key"
)

// FlattenToModel maps an API virtual key to state. prior supplies the access
// token, which is only returned on create, and the configured form of
// expires_at.
func FlattenToModel(vk *key.VirtualKeyListItem, prior Model) Model {
	authentication := prior.Authentication
	if authentication.IsUnknown() {
		authentication = types.ObjectNull(authenticationAttrTypes)
	}

	return Model{
		ID:                  types.StringValue(vk.ID),
		Name:                types.StringValue(vk.Name),
		ProviderName:        types.StringValue(vk.Provider),
		ExpiresAt:           preferEquivalentTimestamp(vk.ExpiresAt, prior.ExpiresAt),
		SecurityEnabled:     types.BoolPointerValue(vk.SecurityEnabled),
		SecurityAction:      nonEmptyStringPointer(vk.SecurityAction),
		RPMLimit:            int64Pointer(vk.RPMLimit),
		TPMLimit:            int64Pointer(vk.TPMLimit),
		SpendLimitEnabled:   types.BoolValue(vk.SpendLimitEnabled),
		SpendLimitEnabledOn: nonEmptyStringPointer(vk.SpendLimitEnabledOn),
		Authentication:      authentication,
		Type:                types.StringValue(vk.Type),
		CreatedAt:           types.StringValue(vk.CreatedAt),
		CreatedBy:           types.StringValue(vk.CreatedBy),
		UpdatedAt:           types.StringValue(vk.UpdatedAt),
		LastUsedAt:          nonEmptyStringPointer(vk.LastUsedAt),
		UserID:              types.StringValue(vk.UserID),
	}
}

// partialCreateState is recorded when a step after key creation fails. It uses
// only the create response, which has no unknown values.
func partialCreateState(created *key.VirtualKeyWithToken, plan Model) Model {
	return FlattenToModel(&key.VirtualKeyListItem{
		ID:                  created.ID,
		Name:                created.Name,
		Provider:            created.Provider,
		UserID:              created.UserID,
		CreatedBy:           created.UserName,
		CreatedAt:           created.CreatedAt,
		UpdatedAt:           created.UpdatedAt,
		ExpiresAt:           created.ExpiresAt,
		RPMLimit:            created.RPMLimit,
		TPMLimit:            created.TPMLimit,
		SpendLimitEnabled:   created.SpendLimitEnabled,
		SpendLimitEnabledOn: created.SpendLimitEnabledOn,
	}, plan)
}

func nonEmptyStringPointer(v *string) types.String {
	if v == nil || *v == "" {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

func int64Pointer(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}
