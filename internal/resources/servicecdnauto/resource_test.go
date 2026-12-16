package servicecdnauto

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/fastly/go-fastly/v19/fastly"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/cdnacl"
)

func TestPartialCreateState(t *testing.T) {
	plan := &Model{
		Name:         types.StringValue("test-service"),
		Comment:      types.StringValue("a comment"),
		ForceDestroy: types.BoolValue(true),
		Reuse:        types.BoolValue(false),
	}

	got := partialCreateState("SID123", 1, plan)

	if got.ID != types.StringValue("SID123") {
		t.Errorf("ID = %v, want %v", got.ID, types.StringValue("SID123"))
	}
	if got.Name != plan.Name {
		t.Errorf("Name = %v, want %v", got.Name, plan.Name)
	}
	if got.Comment != plan.Comment {
		t.Errorf("Comment = %v, want %v", got.Comment, plan.Comment)
	}
	if got.ForceDestroy != plan.ForceDestroy {
		t.Errorf("ForceDestroy = %v, want %v", got.ForceDestroy, plan.ForceDestroy)
	}
	if got.Reuse != plan.Reuse {
		t.Errorf("Reuse = %v, want %v", got.Reuse, plan.Reuse)
	}
	if got.ManagedVersion != types.Int64Value(1) {
		t.Errorf("ManagedVersion = %v, want %v", got.ManagedVersion, types.Int64Value(1))
	}
	if !got.ActiveVersion.IsNull() {
		t.Errorf("ActiveVersion = %v, want null", got.ActiveVersion)
	}
	if len(got.Backend) != 0 || len(got.Domain) != 0 {
		t.Errorf("expected nested blocks to be empty, got Backend=%v Domain=%v", got.Backend, got.Domain)
	}
}

// TestPartialCreateStateMarshalsToSchema exercises the same state.Set call recordOrphanSafeState
// relies on at runtime, against a State built from the resource's real schema. resp.State.Set
// only adds a diagnostic on a schema/model mismatch - it doesn't panic or otherwise fail loud -
// so without this, such a mismatch would silently defeat the orphan fix (Create's error
// diagnostics still discard the returned state) and only surface, if at all, in the acceptance
// test.
func TestPartialCreateStateMarshalsToSchema(t *testing.T) {
	ctx := context.Background()
	r := NewResource()

	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("Schema() returned diagnostics: %v", schemaResp.Diagnostics)
	}

	state := tfsdk.State{
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
		Schema: schemaResp.Schema,
	}

	plan := &Model{
		Name:         types.StringValue("test-service"),
		Comment:      types.StringValue("a comment"),
		ForceDestroy: types.BoolValue(true),
		Reuse:        types.BoolValue(false),
	}

	diags := state.Set(ctx, partialCreateState("SID123", 1, plan))
	if diags.HasError() {
		t.Fatalf("state.Set(partialCreateState(...)) returned diagnostics: %v", diags)
	}

	var gotID types.String
	if diags := state.GetAttribute(ctx, path.Root("id"), &gotID); diags.HasError() {
		t.Fatalf("GetAttribute(id) returned diagnostics: %v", diags)
	}
	if gotID.ValueString() != "SID123" {
		t.Errorf("id = %v, want SID123", gotID)
	}

	var gotManagedVersion types.Int64
	if diags := state.GetAttribute(ctx, path.Root("managed_version"), &gotManagedVersion); diags.HasError() {
		t.Fatalf("GetAttribute(managed_version) returned diagnostics: %v", diags)
	}
	if gotManagedVersion.ValueInt64() != 1 {
		t.Errorf("managed_version = %v, want 1", gotManagedVersion)
	}

	var gotActiveVersion types.Int64
	if diags := state.GetAttribute(ctx, path.Root("active_version"), &gotActiveVersion); diags.HasError() {
		t.Fatalf("GetAttribute(active_version) returned diagnostics: %v", diags)
	}
	if !gotActiveVersion.IsNull() {
		t.Errorf("active_version = %v, want null", gotActiveVersion)
	}
}

func TestACLReadBackPreservesPlanOrder(t *testing.T) {
	t.Parallel()

	var gotRequests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		gotRequests = append(gotRequests, req.Method+" "+req.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		// Return ACLs in reverse order relative to plan.ACL to prove readBack
		// reorders them to match the configured plan indices.
		_, _ = io.WriteString(w, `[{"id":"acl-b","name":"beta"},{"id":"acl-a","name":"alpha"}]`)
	}))
	defer server.Close()

	client, err := fastly.NewClientForEndpoint("test-token", server.URL)
	if err != nil {
		t.Fatalf("fastly.NewClientForEndpoint() error = %v", err)
	}

	plan := &Model{
		ACL: []cdnacl.NestedModel{
			{Name: types.StringValue("alpha"), ACLID: types.StringValue("acl-a"), ForceDestroy: types.BoolValue(true)},
			{Name: types.StringValue("beta"), ACLID: types.StringValue("acl-b"), ForceDestroy: types.BoolValue(false)},
		},
	}
	previous := &Model{}

	var aclStep *mutateStep
	for _, s := range beforeDictionaryAndRateLimiterSteps(plan, previous) {
		if s.label == "ACLs" {
			step := s
			aclStep = &step
			break
		}
	}
	if aclStep == nil {
		t.Fatal("ACLs mutate step not found")
	}

	if err := aclStep.readBack(t.Context(), client, "svc-1", 2); err != nil {
		t.Fatalf("readBack() error = %v", err)
	}

	if len(gotRequests) != 1 || gotRequests[0] != "GET /service/svc-1/version/2/acl" {
		t.Fatalf("requests = %v, want [GET /service/svc-1/version/2/acl]", gotRequests)
	}
	if len(plan.ACL) != 2 {
		t.Fatalf("len(plan.ACL) = %d, want 2", len(plan.ACL))
	}
	if plan.ACL[0].Name.ValueString() != "alpha" || plan.ACL[0].ACLID.ValueString() != "acl-a" || !plan.ACL[0].ForceDestroy.ValueBool() {
		t.Errorf("plan.ACL[0] = %+v, want alpha/acl-a/force_destroy=true", plan.ACL[0])
	}
	if plan.ACL[1].Name.ValueString() != "beta" || plan.ACL[1].ACLID.ValueString() != "acl-b" || plan.ACL[1].ForceDestroy.ValueBool() {
		t.Errorf("plan.ACL[1] = %+v, want beta/acl-b/force_destroy=false", plan.ACL[1])
	}
}

func TestPlanStepsDetectsACLForceDestroyChangeWithPreservedID(t *testing.T) {
	t.Parallel()

	state := &Model{
		ACL: []cdnacl.NestedModel{
			{Name: types.StringValue("alpha"), ACLID: types.StringValue("acl-a"), ForceDestroy: types.BoolValue(false)},
		},
	}
	plan := &Model{
		ACL: []cdnacl.NestedModel{
			{Name: types.StringValue("alpha"), ACLID: types.StringValue("acl-a"), ForceDestroy: types.BoolValue(true)},
		},
	}

	changed := false
	for _, s := range planSteps(plan, state) {
		if !s.equal() {
			changed = true
			break
		}
	}
	if !changed {
		t.Fatal("expected planSteps to detect ACL force_destroy change even when acl_id is preserved")
	}
}
