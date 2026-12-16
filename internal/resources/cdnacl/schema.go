package cdnacl

import (
	"context"
	"fmt"
	"maps"

	"github.com/fastly/terraform-provider-fastly-beta/internal/reconcile"
	"github.com/fastly/terraform-provider-fastly-beta/internal/service"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	fastly "github.com/fastly/go-fastly/v19/fastly"
)

const (
	DefaultForceDestroy = false
)

type NestedModel struct {
	Name         types.String `tfsdk:"name"`
	ACLID        types.String `tfsdk:"acl_id"`
	ForceDestroy types.Bool   `tfsdk:"force_destroy"`
}

func (n NestedModel) ModelsEqual(other NestedModel) bool {
	return service.StringValue(n.Name) == service.StringValue(other.Name) &&
		service.StringValue(n.ACLID) == service.StringValue(other.ACLID)
}

func CommonAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"name": schema.StringAttribute{
			Required:    true,
			Description: "A unique name to identify this ACL. Must be unique within the service.",
		},
		"acl_id": schema.StringAttribute{
			Computed:    true,
			Description: "The ID of the ACL.",
		},
		"force_destroy": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     booldefault.StaticBool(DefaultForceDestroy),
			Description: "Allow the ACL to be deleted, even if it contains entries. Default `false`.",
		},
	}
}

func ResourceAttributes() map[string]schema.Attribute {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:    true,
			Description: "Terraform resource identifier.",
		},
		"service_id": schema.StringAttribute{
			Required:    true,
			Description: "Fastly service ID.",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.RequiresReplace(),
			},
		},
		"version": schema.Int64Attribute{
			Required:    true,
			Description: "Writable Fastly service version to modify.",
		},
	}
	maps.Copy(attrs, CommonAttributes())
	// Add RequiresReplace to name for standalone resource only
	nameAttr := attrs["name"].(schema.StringAttribute)
	nameAttr.PlanModifiers = []planmodifier.String{
		stringplanmodifier.RequiresReplace(),
	}
	attrs["name"] = nameAttr
	return attrs
}

func NestedBlockSchema() schema.ListNestedBlock {
	return schema.ListNestedBlock{
		Description: "ACLs attached to this service.",
		NestedObject: schema.NestedBlockObject{
			Attributes: CommonAttributes(),
		},
		PlanModifiers: []planmodifier.List{
			service.PreserveNestedIDByName("acl_id", nil),
		},
	}
}

type ops struct{}

func (o ops) List(ctx context.Context, client *fastly.Client, serviceID string, version int) ([]*fastly.ACL, error) {
	return client.ListACLs(ctx, &fastly.ListACLsInput{
		ServiceID:      serviceID,
		ServiceVersion: version,
	})
}

func (o ops) GetName(api *fastly.ACL) string {
	return fastly.ToValue(api.Name)
}

func (o ops) Delete(ctx context.Context, client *fastly.Client, serviceID string, version int, name string) error {
	return client.DeleteACL(ctx, &fastly.DeleteACLInput{
		ServiceID:      serviceID,
		ServiceVersion: version,
		Name:           name,
	})
}

func (o ops) Create(ctx context.Context, client *fastly.Client, serviceID string, version int, desired NestedModel) (*fastly.ACL, error) {
	input := BuildCreateInput(serviceID, version, desired)
	return client.CreateACL(ctx, input)
}

func (o ops) Equal(desired NestedModel, remote *fastly.ACL) bool {
	remoteModel := FlattenToNestedModel(remote)
	return desired.ModelsEqual(remoteModel)
}

func (o ops) Update(_ context.Context, _ *fastly.Client, _ string, _ int, _ NestedModel) (*fastly.ACL, error) {
	return nil, nil
}

func (o ops) ToModel(api *fastly.ACL) NestedModel {
	return FlattenToNestedModel(api)
}

func (o ops) PreserveComputed(desired NestedModel, remote *fastly.ACL) NestedModel {
	result := FlattenToNestedModel(remote)
	result.ForceDestroy = desired.ForceDestroy
	return result
}

var reconciler = &reconcile.Resource[NestedModel, fastly.ACL]{
	Ops: ops{},
	GetName: func(m NestedModel) string {
		return service.StringValue(m.Name)
	},
	Sortable: true,
}

// ReadForVersion reads ACLs from a service version without plan context.
// Note: force_destroy will not be preserved when using this function.
// Use ReadForVersionWithPlan when reading as part of resource state management.
func ReadForVersion(ctx context.Context, client *fastly.Client, serviceID string, version int) ([]NestedModel, error) {
	return ReadForVersionWithPlan(ctx, client, serviceID, version, nil)
}

// ReadForVersionWithPlan reads ACLs from a service version and preserves configuration-only
// fields (like force_destroy) from the provided plan. This ensures that fields which don't
// round-trip through the API maintain their configured values in Terraform state.
func ReadForVersionWithPlan(ctx context.Context, client *fastly.Client, serviceID string, version int, plan []NestedModel) ([]NestedModel, error) {
	remote, err := ops{}.List(ctx, client, serviceID, version)
	if err != nil {
		return nil, err
	}

	planByName := make(map[string]NestedModel)
	for _, p := range plan {
		planByName[service.StringValue(p.Name)] = p
	}

	result := make([]NestedModel, 0, len(remote))
	for _, item := range remote {
		model := FlattenToNestedModel(item)
		if planItem, exists := planByName[service.StringValue(model.Name)]; exists {
			model.ForceDestroy = planItem.ForceDestroy
		}
		result = append(result, model)
	}

	return result, nil
}

func Reconcile(ctx context.Context, client *fastly.Client, serviceID string, version int, desired []NestedModel) error {
	return reconciler.Run(ctx, client, serviceID, version, desired)
}

// ReconcileWithPrevious reconciles ACLs while validating force_destroy requirements for deletions.
// It checks that ACLs being removed either have force_destroy=true in their previous state or are
// empty. The guard mechanics (map previous/desired by name, check force_destroy, check
// emptiness, error) are shared with dictionary via reconcile.GuardedRun.
func ReconcileWithPrevious(ctx context.Context, client *fastly.Client, serviceID string, version int, previous, desired []NestedModel) error {
	return reconciler.GuardedRun(
		ctx, client, serviceID, version, previous, desired,
		func(m NestedModel) bool { return service.BoolValue(m.ForceDestroy) },
		func(_, _ NestedModel, stillPresent bool) bool { return !stillPresent },
		func(ctx context.Context, prev NestedModel) (bool, error) {
			return isACLEmpty(ctx, serviceID, service.StringValue(prev.ACLID), client)
		},
		func(name string, prev NestedModel) error {
			return fmt.Errorf("cannot delete ACL %q (ID: %s): list is not empty. The ACL contains entries that must be removed first, or set force_destroy to true before removing the ACL", name, service.StringValue(prev.ACLID))
		},
	)
}

// Equal reports whether two ACL lists are equivalent from the Terraform resource's
// point of view. Unlike NestedModel.ModelsEqual (used for the live API comparison in
// ops.Equal), this also considers force_destroy so that a force_destroy-only config
// change is detected as a change - otherwise the caller's no-op path would reorder
// items from stale prior state and never apply the new force_destroy value.
func Equal(a, b []NestedModel) bool {
	equalIncludingForceDestroy := func(a, b NestedModel) bool {
		return a.ModelsEqual(b) && service.BoolValue(a.ForceDestroy) == service.BoolValue(b.ForceDestroy)
	}
	return reconcile.ModelsEqual(a, b, func(m NestedModel) string { return service.StringValue(m.Name) }, equalIncludingForceDestroy, true)
}

func MatchOrder(items, order []NestedModel) []NestedModel {
	return reconcile.MatchOrder(items, order, func(m NestedModel) string { return service.StringValue(m.Name) })
}
