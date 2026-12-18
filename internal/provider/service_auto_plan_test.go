// Copyright 2026 Fastly, Inc. All rights reserved.

package provider

import (
	"encoding/json"
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

func newProtocol6Server(t *testing.T) (tfprotov6.ProviderServer, map[string]*tfprotov6.Schema) {
	t.Helper()

	server, err := providerserver.NewProtocol6WithError(New())()
	require.NoError(t, err)

	schemaResp, err := server.GetProviderSchema(t.Context(), &tfprotov6.GetProviderSchemaRequest{})
	require.NoError(t, err)
	require.Empty(t, schemaResp.Diagnostics)

	return server, schemaResp.ResourceSchemas
}

func dynamicValue(t *testing.T, typ tftypes.Type, val tftypes.Value) *tfprotov6.DynamicValue {
	t.Helper()

	dv, err := tfprotov6.NewDynamicValue(typ, val)
	require.NoError(t, err)
	return &dv
}

func buildResourceValue(t *testing.T, objType tftypes.Object, overrides map[string]tftypes.Value) tftypes.Value {
	t.Helper()

	vals := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, attrType := range objType.AttributeTypes {
		if v, ok := overrides[name]; ok {
			vals[name] = v
			continue
		}
		if listType, ok := attrType.(tftypes.List); ok {
			vals[name] = tftypes.NewValue(listType, []tftypes.Value{})
			continue
		}
		vals[name] = tftypes.NewValue(attrType, nil)
	}
	return tftypes.NewValue(objType, vals)
}

func buildBlockElements(t *testing.T, elemType tftypes.Object, items []map[string]any) []tftypes.Value {
	t.Helper()

	elems := make([]tftypes.Value, len(items))
	for i, item := range items {
		fields := make(map[string]tftypes.Value, len(elemType.AttributeTypes))
		for name, fieldType := range elemType.AttributeTypes {
			raw, exists := item[name]
			if !exists || raw == nil {
				fields[name] = tftypes.NewValue(fieldType, nil)
				continue
			}
			fields[name] = toTFValue(t, fieldType, raw)
		}
		elems[i] = tftypes.NewValue(elemType, fields)
	}
	return elems
}

func buildBlockList(t *testing.T, attrType tftypes.Type, items []map[string]any) tftypes.Value {
	t.Helper()

	listType, ok := attrType.(tftypes.List)
	require.True(t, ok, "expected tftypes.List, got %T", attrType)
	elemType, ok := listType.ElementType.(tftypes.Object)
	require.True(t, ok, "expected tftypes.Object element, got %T", listType.ElementType)

	return tftypes.NewValue(listType, buildBlockElements(t, elemType, items))
}

func buildBlockSet(t *testing.T, attrType tftypes.Type, items []map[string]any) tftypes.Value {
	t.Helper()

	setType, ok := attrType.(tftypes.Set)
	require.True(t, ok, "expected tftypes.Set, got %T", attrType)
	elemType, ok := setType.ElementType.(tftypes.Object)
	require.True(t, ok, "expected tftypes.Object element, got %T", setType.ElementType)

	return tftypes.NewValue(setType, buildBlockElements(t, elemType, items))
}

func buildStringMap(t *testing.T, attrType tftypes.Type, entries map[string]string) tftypes.Value {
	t.Helper()

	mapType, ok := attrType.(tftypes.Map)
	require.True(t, ok, "expected tftypes.Map, got %T", attrType)
	require.True(t, mapType.ElementType.Is(tftypes.String), "expected map of strings, got %s", mapType.ElementType)

	vals := make(map[string]tftypes.Value, len(entries))
	for k, v := range entries {
		vals[k] = tftypes.NewValue(tftypes.String, v)
	}
	return tftypes.NewValue(mapType, vals)
}

func requireObjectSchema(t *testing.T, schemas map[string]*tfprotov6.Schema, typeName string) tftypes.Object {
	t.Helper()

	s, ok := schemas[typeName]
	require.True(t, ok, "missing schema for %s", typeName)
	objType, ok := s.ValueType().(tftypes.Object)
	require.True(t, ok, "expected tftypes.Object for %s, got %T", typeName, s.ValueType())
	return objType
}

func extractAttr(t *testing.T, root tftypes.Value, name string) tftypes.Value {
	t.Helper()

	var attrs map[string]tftypes.Value
	require.NoError(t, root.As(&attrs))
	val, ok := attrs[name]
	require.True(t, ok, "missing attribute %q", name)
	return val
}

func requireRequiresReplaceAttr(t *testing.T, got []*tftypes.AttributePath, attrName string) {
	t.Helper()

	want := tftypes.NewAttributePath().WithAttributeName(attrName)
	require.Len(t, got, 1, "expected exactly one RequiresReplace path (%s), got %v", want, got)
	require.True(t, got[0].Equal(want), "expected RequiresReplace path %s, got %s", want, got[0])
}

func toTFValue(t *testing.T, typ tftypes.Type, raw any) tftypes.Value {
	t.Helper()

	if v, ok := raw.(tftypes.Value); ok {
		return v
	}
	switch v := raw.(type) {
	case int:
		return tftypes.NewValue(typ, big.NewFloat(float64(v)))
	case int64:
		return tftypes.NewValue(typ, big.NewFloat(float64(v)))
	case []string:
		listType, ok := typ.(tftypes.List)
		require.True(t, ok, "expected tftypes.List for []string, got %T", typ)
		elems := make([]tftypes.Value, len(v))
		for i, s := range v {
			elems[i] = tftypes.NewValue(tftypes.String, s)
		}
		return tftypes.NewValue(listType, elems)
	default:
		return tftypes.NewValue(typ, raw)
	}
}

// proposeNewValue mimics Terraform Core's objchange.ProposedNewObject for an
// update: configured non-null values take precedence, while null config fields
// inherit prior values by attribute or list index before the Plugin Framework
// runs TransformDefaults and MarkComputedNilsAsUnknown.
func proposeNewValue(t *testing.T, prior, config tftypes.Value) tftypes.Value {
	t.Helper()

	if !config.IsNull() && !config.IsKnown() {
		return config
	}
	if prior.IsNull() || !prior.IsKnown() {
		return config
	}

	switch typ := config.Type().(type) {
	case tftypes.Object:
		if config.IsNull() {
			return prior
		}
		var priorAttrs, configAttrs map[string]tftypes.Value
		require.NoError(t, prior.As(&priorAttrs))
		require.NoError(t, config.As(&configAttrs))
		merged := make(map[string]tftypes.Value, len(typ.AttributeTypes))
		for name := range typ.AttributeTypes {
			merged[name] = proposeNewValue(t, priorAttrs[name], configAttrs[name])
		}
		return tftypes.NewValue(typ, merged)
	case tftypes.List:
		if config.IsNull() {
			return prior
		}
		var priorElems, configElems []tftypes.Value
		require.NoError(t, prior.As(&priorElems))
		require.NoError(t, config.As(&configElems))
		merged := make([]tftypes.Value, len(configElems))
		for i, cfgElem := range configElems {
			if i < len(priorElems) {
				merged[i] = proposeNewValue(t, priorElems[i], cfgElem)
			} else {
				merged[i] = cfgElem
			}
		}
		return tftypes.NewValue(typ, merged)
	default:
		if config.IsNull() {
			return prior
		}
		return config
	}
}

func extractBlockFields(t *testing.T, root tftypes.Value, blockName string) []map[string]tftypes.Value {
	t.Helper()

	var attrs map[string]tftypes.Value
	require.NoError(t, root.As(&attrs))

	var blocks []tftypes.Value
	require.NoError(t, attrs[blockName].As(&blocks))

	result := make([]map[string]tftypes.Value, len(blocks))
	for i, block := range blocks {
		var fields map[string]tftypes.Value
		require.NoError(t, block.As(&fields))
		result[i] = fields
	}
	return result
}

func requireKnownString(t *testing.T, v tftypes.Value, want string) {
	t.Helper()

	require.True(t, v.IsKnown(), "expected known string %q, got unknown", want)
	require.False(t, v.IsNull(), "expected non-null string %q, got null", want)
	var got string
	require.NoError(t, v.As(&got))
	require.Equal(t, want, got)
}

func requireKnownBool(t *testing.T, v tftypes.Value, want bool) {
	t.Helper()

	require.True(t, v.IsKnown(), "expected known bool %t, got unknown", want)
	require.False(t, v.IsNull(), "expected non-null bool %t, got null", want)
	var got bool
	require.NoError(t, v.As(&got))
	require.Equal(t, want, got)
}

func planResource(
	t *testing.T,
	server tfprotov6.ProviderServer,
	typeName string,
	objType tftypes.Object,
	prior, config, proposed tftypes.Value,
	priorPrivate []byte,
) (*tfprotov6.PlanResourceChangeResponse, tftypes.Value) {
	t.Helper()

	resp, err := server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{
		TypeName:         typeName,
		PriorState:       dynamicValue(t, objType, prior),
		Config:           dynamicValue(t, objType, config),
		ProposedNewState: dynamicValue(t, objType, proposed),
		PriorPrivate:     priorPrivate,
	})
	require.NoError(t, err)

	if resp.PlannedState == nil {
		return resp, tftypes.Value{}
	}
	planned, err := resp.PlannedState.Unmarshal(objType)
	require.NoError(t, err)
	return resp, planned
}

func requireNoDiagErrors(t *testing.T, diags []*tfprotov6.Diagnostic) {
	t.Helper()

	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("unexpected error diagnostic: %s: %s", d.Summary, d.Detail)
		}
	}
}

func TestServiceCDNAutoPlanPreservesContainerIDs(t *testing.T) {
	t.Parallel()

	const typeName = "fastly_service_cdn_auto"
	server, schemas := newProtocol6Server(t)
	objType, ok := schemas[typeName].ValueType().(tftypes.Object)
	require.True(t, ok)

	basePrior := func(acls, dicts, dynSnippets, rateLimiters []map[string]any) tftypes.Value {
		return buildResourceValue(t, objType, map[string]tftypes.Value{
			"id":              tftypes.NewValue(tftypes.String, "svc-cdn-1"),
			"name":            tftypes.NewValue(tftypes.String, "cdn-auto-test"),
			"comment":         tftypes.NewValue(tftypes.String, "Managed by Terraform"),
			"force_destroy":   tftypes.NewValue(tftypes.Bool, false),
			"reuse":           tftypes.NewValue(tftypes.Bool, false),
			"active_version":  tftypes.NewValue(tftypes.Number, big.NewFloat(1)),
			"managed_version": tftypes.NewValue(tftypes.Number, big.NewFloat(1)),
			"domain": buildBlockList(t, objType.AttributeTypes["domain"], []map[string]any{
				{"name": "example.com", "comment": "initial"},
			}),
			"acl":             buildBlockList(t, objType.AttributeTypes["acl"], acls),
			"dictionary":      buildBlockList(t, objType.AttributeTypes["dictionary"], dicts),
			"dynamic_snippet": buildBlockList(t, objType.AttributeTypes["dynamic_snippet"], dynSnippets),
			"rate_limiter":    buildBlockList(t, objType.AttributeTypes["rate_limiter"], rateLimiters),
		})
	}

	baseConfig := func(domainComment string, acls, dicts, dynSnippets, rateLimiters []map[string]any) tftypes.Value {
		return buildResourceValue(t, objType, map[string]tftypes.Value{
			"name": tftypes.NewValue(tftypes.String, "cdn-auto-test"),
			"domain": buildBlockList(t, objType.AttributeTypes["domain"], []map[string]any{
				{"name": "example.com", "comment": domainComment},
			}),
			"acl":             buildBlockList(t, objType.AttributeTypes["acl"], acls),
			"dictionary":      buildBlockList(t, objType.AttributeTypes["dictionary"], dicts),
			"dynamic_snippet": buildBlockList(t, objType.AttributeTypes["dynamic_snippet"], dynSnippets),
			"rate_limiter":    buildBlockList(t, objType.AttributeTypes["rate_limiter"], rateLimiters),
		})
	}

	rateLimiterPrior := []map[string]any{{
		"name":                 "rl_login",
		"action":               "log_only",
		"client_key":           []string{"req.http.Fastly-Client-IP"},
		"feature_revision":     1,
		"http_methods":         []string{"POST"},
		"logger_type":          "s3",
		"penalty_box_duration": 5,
		"rate_limiter_id":      "rl-v1-id",
		"rps_limit":            100,
		"window_size":          10,
	}}
	rateLimiterConfig := []map[string]any{{
		"name":                 "rl_login",
		"action":               "log_only",
		"client_key":           []string{"req.http.Fastly-Client-IP"},
		"http_methods":         []string{"POST"},
		"logger_type":          "s3",
		"penalty_box_duration": 5,
		"rps_limit":            100,
		"window_size":          10,
	}}

	t.Run("unrelated domain comment update preserves container IDs and keeps rate_limiter_id unknown", func(t *testing.T) {
		t.Parallel()

		prior := basePrior(
			[]map[string]any{
				{"name": "allowlist", "acl_id": "acl-1", "force_destroy": false},
				{"name": "blocklist", "acl_id": "acl-2", "force_destroy": true},
			},
			[]map[string]any{
				{"name": "config", "dictionary_id": "dict-1", "write_only": false, "force_destroy": false},
				{"name": "secrets", "dictionary_id": "dict-2", "write_only": true, "force_destroy": false},
			},
			[]map[string]any{
				{"name": "dyn_recv", "type": "recv", "priority": 100, "snippet_id": "snip-1"},
			},
			rateLimiterPrior,
		)
		config := baseConfig(
			"updated",
			[]map[string]any{
				{"name": "allowlist"},
				{"name": "blocklist", "force_destroy": true},
			},
			[]map[string]any{
				{"name": "config"},
				{"name": "secrets", "write_only": true},
			},
			[]map[string]any{
				{"name": "dyn_recv", "type": "recv"},
			},
			rateLimiterConfig,
		)

		resp, planned := planResource(t, server, typeName, objType, prior, config, proposeNewValue(t, prior, config), nil)
		requireNoDiagErrors(t, resp.Diagnostics)

		acls := extractBlockFields(t, planned, "acl")
		require.Len(t, acls, 2)
		requireKnownString(t, acls[0]["acl_id"], "acl-1")
		requireKnownString(t, acls[1]["acl_id"], "acl-2")

		dicts := extractBlockFields(t, planned, "dictionary")
		require.Len(t, dicts, 2)
		requireKnownString(t, dicts[0]["dictionary_id"], "dict-1")
		requireKnownString(t, dicts[1]["dictionary_id"], "dict-2")

		snippets := extractBlockFields(t, planned, "dynamic_snippet")
		require.Len(t, snippets, 1)
		requireKnownString(t, snippets[0]["snippet_id"], "snip-1")

		// Rate limiter IDs rotate on every version clone and must stay unknown.
		rls := extractBlockFields(t, planned, "rate_limiter")
		require.Len(t, rls, 1)
		require.False(t, rls[0]["rate_limiter_id"].IsKnown(), "rate_limiter_id must remain unknown across updates")
	})

	t.Run("reorder prepend and rename match by name rather than list index", func(t *testing.T) {
		t.Parallel()

		prior := basePrior(
			[]map[string]any{
				{"name": "allowlist", "acl_id": "acl-1", "force_destroy": false},
				{"name": "blocklist", "acl_id": "acl-2", "force_destroy": false},
			},
			[]map[string]any{
				{"name": "config", "dictionary_id": "dict-1", "write_only": false, "force_destroy": false},
				{"name": "secrets", "dictionary_id": "dict-2", "write_only": true, "force_destroy": false},
			},
			[]map[string]any{
				{"name": "dyn_recv", "type": "recv", "priority": 100, "snippet_id": "snip-1"},
				{"name": "dyn_deliver", "type": "deliver", "priority": 50, "snippet_id": "snip-2"},
			},
			nil,
		)
		config := baseConfig(
			"initial",
			[]map[string]any{
				{"name": "new_acl"},
				{"name": "blocklist"},
				{"name": "allowlist"},
			},
			[]map[string]any{
				{"name": "secrets", "write_only": true},
				{"name": "new_dict"},
				{"name": "config"},
			},
			[]map[string]any{
				{"name": "dyn_deliver", "type": "deliver", "priority": 50},
				{"name": "dyn_renamed", "type": "recv", "priority": 100},
			},
			nil,
		)

		resp, planned := planResource(t, server, typeName, objType, prior, config, proposeNewValue(t, prior, config), nil)
		requireNoDiagErrors(t, resp.Diagnostics)

		acls := extractBlockFields(t, planned, "acl")
		require.Len(t, acls, 3)
		require.False(t, acls[0]["acl_id"].IsKnown(), "prepended ACL must have unknown acl_id")
		requireKnownString(t, acls[1]["acl_id"], "acl-2")
		requireKnownString(t, acls[2]["acl_id"], "acl-1")

		dicts := extractBlockFields(t, planned, "dictionary")
		require.Len(t, dicts, 3)
		requireKnownString(t, dicts[0]["dictionary_id"], "dict-2")
		require.False(t, dicts[1]["dictionary_id"].IsKnown(), "new dictionary must have unknown dictionary_id")
		requireKnownString(t, dicts[2]["dictionary_id"], "dict-1")

		snippets := extractBlockFields(t, planned, "dynamic_snippet")
		require.Len(t, snippets, 2)
		requireKnownString(t, snippets[0]["snippet_id"], "snip-2")
		require.False(t, snippets[1]["snippet_id"].IsKnown(), "renamed dynamic_snippet must have unknown snippet_id")
	})

	t.Run("toggling dictionary write_only leaves dictionary_id unknown while preserving unchanged sibling", func(t *testing.T) {
		t.Parallel()

		prior := basePrior(
			nil,
			[]map[string]any{
				{"name": "toggle_on", "dictionary_id": "dict-1", "write_only": false, "force_destroy": true},
				{"name": "toggle_off", "dictionary_id": "dict-2", "write_only": true, "force_destroy": true},
				{"name": "unchanged", "dictionary_id": "dict-3", "write_only": false, "force_destroy": false},
			},
			nil,
			nil,
		)
		config := baseConfig(
			"initial",
			nil,
			[]map[string]any{
				{"name": "toggle_on", "write_only": true, "force_destroy": true},
				{"name": "toggle_off", "force_destroy": true}, // omitted write_only defaults to false
				{"name": "unchanged"}, // omitted write_only defaults to false
			},
			nil,
			nil,
		)

		resp, planned := planResource(t, server, typeName, objType, prior, config, proposeNewValue(t, prior, config), nil)
		requireNoDiagErrors(t, resp.Diagnostics)

		dicts := extractBlockFields(t, planned, "dictionary")
		require.Len(t, dicts, 3)
		require.False(t, dicts[0]["dictionary_id"].IsKnown(), "write_only false->true must leave dictionary_id unknown")
		require.False(t, dicts[1]["dictionary_id"].IsKnown(), "write_only true->false must leave dictionary_id unknown")
		requireKnownString(t, dicts[2]["dictionary_id"], "dict-3")
	})

	t.Run("toggling force_destroy and updating dynamic_snippet metadata preserve container IDs", func(t *testing.T) {
		t.Parallel()

		prior := basePrior(
			[]map[string]any{
				{"name": "allowlist", "acl_id": "acl-1", "force_destroy": false},
			},
			[]map[string]any{
				{"name": "config", "dictionary_id": "dict-1", "write_only": false, "force_destroy": false},
			},
			[]map[string]any{
				{"name": "dyn_recv", "type": "recv", "priority": 100, "snippet_id": "snip-1"},
			},
			nil,
		)
		config := baseConfig(
			"initial",
			[]map[string]any{
				{"name": "allowlist", "force_destroy": true},
			},
			[]map[string]any{
				{"name": "config", "force_destroy": true},
			},
			[]map[string]any{
				{"name": "dyn_recv", "type": "deliver", "priority": 25},
			},
			nil,
		)

		resp, planned := planResource(t, server, typeName, objType, prior, config, proposeNewValue(t, prior, config), nil)
		requireNoDiagErrors(t, resp.Diagnostics)

		acls := extractBlockFields(t, planned, "acl")
		requireKnownString(t, acls[0]["acl_id"], "acl-1")
		requireKnownBool(t, acls[0]["force_destroy"], true)

		dicts := extractBlockFields(t, planned, "dictionary")
		requireKnownString(t, dicts[0]["dictionary_id"], "dict-1")
		requireKnownBool(t, dicts[0]["force_destroy"], true)

		snippets := extractBlockFields(t, planned, "dynamic_snippet")
		requireKnownString(t, snippets[0]["snippet_id"], "snip-1")
	})

	t.Run("create leaves container IDs unknown", func(t *testing.T) {
		t.Parallel()

		prior := tftypes.NewValue(objType, nil)
		config := baseConfig(
			"initial",
			[]map[string]any{{"name": "allowlist"}},
			[]map[string]any{{"name": "config"}},
			[]map[string]any{{"name": "dyn_recv", "type": "recv"}},
			nil,
		)

		resp, planned := planResource(t, server, typeName, objType, prior, config, config, nil)
		requireNoDiagErrors(t, resp.Diagnostics)

		require.False(t, extractBlockFields(t, planned, "acl")[0]["acl_id"].IsKnown())
		require.False(t, extractBlockFields(t, planned, "dictionary")[0]["dictionary_id"].IsKnown())
		require.False(t, extractBlockFields(t, planned, "dynamic_snippet")[0]["snippet_id"].IsKnown())
	})

	t.Run("verify_moved_cdn_containers guard still blocks unrefreshed plan", func(t *testing.T) {
		t.Parallel()

		prior := basePrior(
			[]map[string]any{{"name": "allowlist", "acl_id": "acl-1", "force_destroy": false}},
			[]map[string]any{{"name": "config", "dictionary_id": "dict-1", "write_only": false, "force_destroy": false}},
			nil,
			nil,
		)
		config := baseConfig(
			"updated",
			[]map[string]any{{"name": "allowlist"}},
			[]map[string]any{{"name": "config"}},
			nil,
			nil,
		)
		privateBytes, err := json.Marshal(map[string][]byte{
			"verify_moved_cdn_containers": []byte("true"),
		})
		require.NoError(t, err)

		resp, _ := planResource(t, server, typeName, objType, prior, config, proposeNewValue(t, prior, config), privateBytes)
		var found bool
		for _, d := range resp.Diagnostics {
			if d.Severity == tfprotov6.DiagnosticSeverityError && d.Summary == "CDN container migration requires refresh" {
				found = true
				break
			}
		}
		require.True(t, found, "expected CDN container migration refresh guard error, got %v", resp.Diagnostics)
	})
}

func TestServiceComputeAutoPlanPreservesDictionaryID(t *testing.T) {
	t.Parallel()

	const typeName = "fastly_service_compute_auto"
	server, schemas := newProtocol6Server(t)
	objType, ok := schemas[typeName].ValueType().(tftypes.Object)
	require.True(t, ok)

	prior := buildResourceValue(t, objType, map[string]tftypes.Value{
		"id":              tftypes.NewValue(tftypes.String, "svc-compute-1"),
		"name":            tftypes.NewValue(tftypes.String, "compute-auto-test"),
		"comment":         tftypes.NewValue(tftypes.String, "Managed by Terraform"),
		"force_destroy":   tftypes.NewValue(tftypes.Bool, false),
		"reuse":           tftypes.NewValue(tftypes.Bool, false),
		"active_version":  tftypes.NewValue(tftypes.Number, big.NewFloat(1)),
		"managed_version": tftypes.NewValue(tftypes.Number, big.NewFloat(1)),
		"domain": buildBlockList(t, objType.AttributeTypes["domain"], []map[string]any{
			{"name": "compute.example.com", "comment": "initial"},
		}),
		"dictionary": buildBlockList(t, objType.AttributeTypes["dictionary"], []map[string]any{
			{"name": "config", "dictionary_id": "dict-1", "write_only": false, "force_destroy": false},
			{"name": "secrets", "dictionary_id": "dict-2", "write_only": true, "force_destroy": false},
		}),
		"resource_link": buildBlockList(t, objType.AttributeTypes["resource_link"], []map[string]any{
			{"name": "kv_alias", "resource_id": "kv-store-1", "link_id": "link-v1-id"},
		}),
	})

	t.Run("unrelated domain comment update preserves dictionary_id and keeps link_id unknown", func(t *testing.T) {
		t.Parallel()

		config := buildResourceValue(t, objType, map[string]tftypes.Value{
			"name": tftypes.NewValue(tftypes.String, "compute-auto-test"),
			"domain": buildBlockList(t, objType.AttributeTypes["domain"], []map[string]any{
				{"name": "compute.example.com", "comment": "updated"},
			}),
			"dictionary": buildBlockList(t, objType.AttributeTypes["dictionary"], []map[string]any{
				{"name": "config"},
				{"name": "secrets", "write_only": true},
			}),
			"resource_link": buildBlockList(t, objType.AttributeTypes["resource_link"], []map[string]any{
				{"name": "kv_alias", "resource_id": "kv-store-1"},
			}),
		})

		resp, planned := planResource(t, server, typeName, objType, prior, config, proposeNewValue(t, prior, config), nil)
		requireNoDiagErrors(t, resp.Diagnostics)

		dicts := extractBlockFields(t, planned, "dictionary")
		require.Len(t, dicts, 2)
		requireKnownString(t, dicts[0]["dictionary_id"], "dict-1")
		requireKnownString(t, dicts[1]["dictionary_id"], "dict-2")

		// Resource links are version-scoped and unreferenced by child resources, so link_id stays unknown.
		links := extractBlockFields(t, planned, "resource_link")
		require.Len(t, links, 1)
		require.False(t, links[0]["link_id"].IsKnown(), "link_id must remain unknown across updates")
	})

	t.Run("toggling write_only on compute auto leaves dictionary_id unknown", func(t *testing.T) {
		t.Parallel()

		config := buildResourceValue(t, objType, map[string]tftypes.Value{
			"name": tftypes.NewValue(tftypes.String, "compute-auto-test"),
			"domain": buildBlockList(t, objType.AttributeTypes["domain"], []map[string]any{
				{"name": "compute.example.com", "comment": "initial"},
			}),
			"dictionary": buildBlockList(t, objType.AttributeTypes["dictionary"], []map[string]any{
				{"name": "config", "write_only": true},
				{"name": "secrets", "write_only": true},
			}),
			"resource_link": buildBlockList(t, objType.AttributeTypes["resource_link"], []map[string]any{
				{"name": "kv_alias", "resource_id": "kv-store-1"},
			}),
		})

		resp, planned := planResource(t, server, typeName, objType, prior, config, proposeNewValue(t, prior, config), nil)
		requireNoDiagErrors(t, resp.Diagnostics)

		dicts := extractBlockFields(t, planned, "dictionary")
		require.Len(t, dicts, 2)
		require.False(t, dicts[0]["dictionary_id"].IsKnown(), "write_only change must leave dictionary_id unknown")
		requireKnownString(t, dicts[1]["dictionary_id"], "dict-2")
	})
}

type downstreamContainerFixture struct {
	serviceBlock string
	typeName     string
	idAttr       string
	priorID      string
	objType      tftypes.Object
	prior        tftypes.Value
	config       func(t *testing.T, serviceID, containerID tftypes.Value) tftypes.Value
}

func newDownstreamContainerFixtures(t *testing.T, schemas map[string]*tfprotov6.Schema) []downstreamContainerFixture {
	t.Helper()

	const serviceID = "svc-cdn-1"

	aclEntriesType := requireObjectSchema(t, schemas, "fastly_service_cdn_acl_entries")
	dictItemsType := requireObjectSchema(t, schemas, "fastly_service_dictionary_items")
	snippetContentType := requireObjectSchema(t, schemas, "fastly_service_dynamic_snippet_content")

	return []downstreamContainerFixture{
		{
			serviceBlock: "acl",
			typeName:     "fastly_service_cdn_acl_entries",
			idAttr:       "acl_id",
			priorID:      "acl-1",
			objType:      aclEntriesType,
			prior: buildResourceValue(t, aclEntriesType, map[string]tftypes.Value{
				"id":         tftypes.NewValue(tftypes.String, serviceID+"/acl-1"),
				"service_id": tftypes.NewValue(tftypes.String, serviceID),
				"acl_id":     tftypes.NewValue(tftypes.String, "acl-1"),
				"entry": buildBlockSet(t, aclEntriesType.AttributeTypes["entry"], []map[string]any{
					{"id": "entry-1", "ip": "192.0.2.1", "subnet": 32, "negated": false, "comment": "allow"},
				}),
			}),
			config: func(t *testing.T, svcID, containerID tftypes.Value) tftypes.Value {
				t.Helper()

				return buildResourceValue(t, aclEntriesType, map[string]tftypes.Value{
					"service_id": svcID,
					"acl_id":     containerID,
					"entry": buildBlockSet(t, aclEntriesType.AttributeTypes["entry"], []map[string]any{
						{"ip": "192.0.2.1", "subnet": 32, "negated": false, "comment": "allow"},
					}),
				})
			},
		},
		{
			serviceBlock: "dictionary",
			typeName:     "fastly_service_dictionary_items",
			idAttr:       "dictionary_id",
			priorID:      "dict-1",
			objType:      dictItemsType,
			prior: buildResourceValue(t, dictItemsType, map[string]tftypes.Value{
				"id":            tftypes.NewValue(tftypes.String, serviceID+"/dict-1"),
				"service_id":    tftypes.NewValue(tftypes.String, serviceID),
				"dictionary_id": tftypes.NewValue(tftypes.String, "dict-1"),
				"items":         buildStringMap(t, dictItemsType.AttributeTypes["items"], map[string]string{"env": "prod"}),
			}),
			config: func(t *testing.T, svcID, containerID tftypes.Value) tftypes.Value {
				t.Helper()

				return buildResourceValue(t, dictItemsType, map[string]tftypes.Value{
					"service_id":    svcID,
					"dictionary_id": containerID,
					"items":         buildStringMap(t, dictItemsType.AttributeTypes["items"], map[string]string{"env": "prod"}),
				})
			},
		},
		{
			serviceBlock: "dynamic_snippet",
			typeName:     "fastly_service_dynamic_snippet_content",
			idAttr:       "snippet_id",
			priorID:      "snip-1",
			objType:      snippetContentType,
			prior: buildResourceValue(t, snippetContentType, map[string]tftypes.Value{
				"id":              tftypes.NewValue(tftypes.String, serviceID+"/snip-1"),
				"service_id":      tftypes.NewValue(tftypes.String, serviceID),
				"snippet_id":      tftypes.NewValue(tftypes.String, "snip-1"),
				"content":         tftypes.NewValue(tftypes.String, "# dynamic vcl"),
				"manage_snippets": tftypes.NewValue(tftypes.Bool, false),
			}),
			config: func(t *testing.T, svcID, containerID tftypes.Value) tftypes.Value {
				t.Helper()

				return buildResourceValue(t, snippetContentType, map[string]tftypes.Value{
					"service_id": svcID,
					"snippet_id": containerID,
					"content":    tftypes.NewValue(tftypes.String, "# dynamic vcl"),
				})
			},
		},
	}
}

func newCDNAutoContainerPrior(t *testing.T, objType tftypes.Object) tftypes.Value {
	t.Helper()

	return buildResourceValue(t, objType, map[string]tftypes.Value{
		"id":              tftypes.NewValue(tftypes.String, "svc-cdn-1"),
		"name":            tftypes.NewValue(tftypes.String, "cdn-auto-test"),
		"comment":         tftypes.NewValue(tftypes.String, "Managed by Terraform"),
		"force_destroy":   tftypes.NewValue(tftypes.Bool, false),
		"reuse":           tftypes.NewValue(tftypes.Bool, false),
		"active_version":  tftypes.NewValue(tftypes.Number, big.NewFloat(1)),
		"managed_version": tftypes.NewValue(tftypes.Number, big.NewFloat(1)),
		"domain": buildBlockList(t, objType.AttributeTypes["domain"], []map[string]any{
			{"name": "example.com", "comment": "initial"},
		}),
		"acl": buildBlockList(t, objType.AttributeTypes["acl"], []map[string]any{
			{"name": "allowlist", "acl_id": "acl-1", "force_destroy": false},
		}),
		"dictionary": buildBlockList(t, objType.AttributeTypes["dictionary"], []map[string]any{
			{"name": "config", "dictionary_id": "dict-1", "write_only": false, "force_destroy": true},
		}),
		"dynamic_snippet": buildBlockList(t, objType.AttributeTypes["dynamic_snippet"], []map[string]any{
			{"name": "dyn_recv", "type": "recv", "priority": 100, "snippet_id": "snip-1"},
		}),
	})
}

func newCDNAutoContainerConfig(
	t *testing.T,
	objType tftypes.Object,
	domainComment string,
	acl, dict, dynSnippet map[string]any,
) tftypes.Value {
	t.Helper()

	return buildResourceValue(t, objType, map[string]tftypes.Value{
		"name": tftypes.NewValue(tftypes.String, "cdn-auto-test"),
		"domain": buildBlockList(t, objType.AttributeTypes["domain"], []map[string]any{
			{"name": "example.com", "comment": domainComment},
		}),
		"acl":             buildBlockList(t, objType.AttributeTypes["acl"], []map[string]any{acl}),
		"dictionary":      buildBlockList(t, objType.AttributeTypes["dictionary"], []map[string]any{dict}),
		"dynamic_snippet": buildBlockList(t, objType.AttributeTypes["dynamic_snippet"], []map[string]any{dynSnippet}),
	})
}

func TestServiceCDNAutoDomainCommentUpdatePlansDownstreamNoOp(t *testing.T) {
	t.Parallel()

	const serviceType = "fastly_service_cdn_auto"
	server, schemas := newProtocol6Server(t)
	serviceObjType := requireObjectSchema(t, schemas, serviceType)
	fixtures := newDownstreamContainerFixtures(t, schemas)

	servicePrior := newCDNAutoContainerPrior(t, serviceObjType)
	serviceConfig := newCDNAutoContainerConfig(
		t,
		serviceObjType,
		"updated",
		map[string]any{"name": "allowlist"},
		map[string]any{"name": "config", "force_destroy": true},
		map[string]any{"name": "dyn_recv", "type": "recv"},
	)

	serviceResp, servicePlanned := planResource(
		t, server, serviceType, serviceObjType,
		servicePrior, serviceConfig, proposeNewValue(t, servicePrior, serviceConfig), nil,
	)
	requireNoDiagErrors(t, serviceResp.Diagnostics)
	require.Empty(t, serviceResp.RequiresReplace, "domain comment edit must update service in place")
	require.False(t, servicePlanned.Equal(servicePrior), "domain comment edit must plan a service update")
	requireKnownString(t, extractBlockFields(t, servicePlanned, "domain")[0]["comment"], "updated")
	require.False(t, extractAttr(t, servicePlanned, "active_version").IsKnown(), "service update must leave active_version unknown")
	require.False(t, extractAttr(t, servicePlanned, "managed_version").IsKnown(), "service update must leave managed_version unknown")

	plannedServiceID := extractAttr(t, servicePlanned, "id")
	requireKnownString(t, plannedServiceID, "svc-cdn-1")

	for _, fx := range fixtures {
		t.Run(fx.typeName, func(t *testing.T) {
			t.Parallel()

			plannedContainerID := extractBlockFields(t, servicePlanned, fx.serviceBlock)[0][fx.idAttr]
			requireKnownString(t, plannedContainerID, fx.priorID)

			cfg := fx.config(t, plannedServiceID, plannedContainerID)
			resp, planned := planResource(
				t, server, fx.typeName, fx.objType,
				fx.prior, cfg, proposeNewValue(t, fx.prior, cfg), nil,
			)
			requireNoDiagErrors(t, resp.Diagnostics)
			require.Empty(t, resp.RequiresReplace, "%s must not require replacement on unrelated service update", fx.typeName)
			require.True(t, planned.Equal(fx.prior), "%s must plan a no-op when %s is preserved", fx.typeName, fx.idAttr)
		})
	}
}

func TestServiceCDNAutoUnknownContainerIDRequiresDownstreamReplace(t *testing.T) {
	t.Parallel()

	const serviceType = "fastly_service_cdn_auto"
	server, schemas := newProtocol6Server(t)
	serviceObjType := requireObjectSchema(t, schemas, serviceType)
	fixtures := newDownstreamContainerFixtures(t, schemas)

	t.Run("service plan leaving container ID unknown forces downstream replace", func(t *testing.T) {
		t.Parallel()

		servicePrior := newCDNAutoContainerPrior(t, serviceObjType)

		cases := []struct {
			name         string
			acl          map[string]any
			dict         map[string]any
			dynSnippet   map[string]any
			replacedType string
		}{
			{
				name:         "acl rename",
				acl:          map[string]any{"name": "allowlist_v2"},
				dict:         map[string]any{"name": "config", "force_destroy": true},
				dynSnippet:   map[string]any{"name": "dyn_recv", "type": "recv"},
				replacedType: "fastly_service_cdn_acl_entries",
			},
			{
				name:         "dictionary rename",
				acl:          map[string]any{"name": "allowlist"},
				dict:         map[string]any{"name": "config_v2", "force_destroy": true},
				dynSnippet:   map[string]any{"name": "dyn_recv", "type": "recv"},
				replacedType: "fastly_service_dictionary_items",
			},
			{
				name:         "dictionary write_only toggle",
				acl:          map[string]any{"name": "allowlist"},
				dict:         map[string]any{"name": "config", "write_only": true, "force_destroy": true},
				dynSnippet:   map[string]any{"name": "dyn_recv", "type": "recv"},
				replacedType: "fastly_service_dictionary_items",
			},
			{
				name:         "dynamic_snippet rename",
				acl:          map[string]any{"name": "allowlist"},
				dict:         map[string]any{"name": "config", "force_destroy": true},
				dynSnippet:   map[string]any{"name": "dyn_recv_v2", "type": "recv"},
				replacedType: "fastly_service_dynamic_snippet_content",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				serviceConfig := newCDNAutoContainerConfig(t, serviceObjType, "initial", tc.acl, tc.dict, tc.dynSnippet)
				serviceResp, servicePlanned := planResource(
					t, server, serviceType, serviceObjType,
					servicePrior, serviceConfig, proposeNewValue(t, servicePrior, serviceConfig), nil,
				)
				requireNoDiagErrors(t, serviceResp.Diagnostics)
				require.Empty(t, serviceResp.RequiresReplace)

				plannedServiceID := extractAttr(t, servicePlanned, "id")
				requireKnownString(t, plannedServiceID, "svc-cdn-1")

				for _, fx := range fixtures {
					plannedContainerID := extractBlockFields(t, servicePlanned, fx.serviceBlock)[0][fx.idAttr]
					cfg := fx.config(t, plannedServiceID, plannedContainerID)
					resp, planned := planResource(
						t, server, fx.typeName, fx.objType,
						fx.prior, cfg, proposeNewValue(t, fx.prior, cfg), nil,
					)
					requireNoDiagErrors(t, resp.Diagnostics)

					if fx.typeName == tc.replacedType {
						require.False(t, plannedContainerID.IsKnown(), "expected %s.%s to be planned unknown", fx.serviceBlock, fx.idAttr)
						requireRequiresReplaceAttr(t, resp.RequiresReplace, fx.idAttr)
						require.False(t, extractAttr(t, planned, fx.idAttr).IsKnown(), "planned %s.%s must remain unknown", fx.typeName, fx.idAttr)
						continue
					}

					requireKnownString(t, plannedContainerID, fx.priorID)
					require.Empty(t, resp.RequiresReplace, "unaffected %s must not require replacement", fx.typeName)
					require.True(t, planned.Equal(fx.prior), "unaffected %s must plan a no-op", fx.typeName)
				}
			})
		}
	})

	t.Run("direct unknown container ID forces downstream replace", func(t *testing.T) {
		t.Parallel()

		knownServiceID := tftypes.NewValue(tftypes.String, "svc-cdn-1")
		unknownContainerID := tftypes.NewValue(tftypes.String, tftypes.UnknownValue)

		for _, fx := range fixtures {
			t.Run(fx.typeName, func(t *testing.T) {
				t.Parallel()

				cfg := fx.config(t, knownServiceID, unknownContainerID)
				resp, planned := planResource(
					t, server, fx.typeName, fx.objType,
					fx.prior, cfg, proposeNewValue(t, fx.prior, cfg), nil,
				)
				requireNoDiagErrors(t, resp.Diagnostics)
				requireRequiresReplaceAttr(t, resp.RequiresReplace, fx.idAttr)
				require.False(t, extractAttr(t, planned, fx.idAttr).IsKnown(), "planned %s.%s must remain unknown", fx.typeName, fx.idAttr)
			})
		}
	})
}
