package backend

import (
	"context"
	"maps"

	"github.com/fastly/terraform-provider-fastly-beta/internal/reconcile"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/healthcheck"
	"github.com/fastly/terraform-provider-fastly-beta/internal/service"
	"github.com/fastly/terraform-provider-fastly-beta/internal/validation"

	"github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	fastly "github.com/fastly/go-fastly/v19/fastly"
)

const (
	DefaultPort                = 80
	DefaultAutoLoadbalance     = false
	DefaultBetweenBytesTimeout = 10000
	DefaultConnectTimeout      = 1000
	DefaultFirstByteTimeout    = 15000
	DefaultHealthCheck         = ""
	DefaultMaxConn             = 200
	DefaultMaxLifetime         = 0
	DefaultMaxTLSVersion       = ""
	DefaultMaxUse              = 0
	DefaultMinTLSVersion       = ""
	DefaultOverrideHost        = ""
	DefaultPreferIPv6          = false
	DefaultComputePreferIPv6   = true
	DefaultRequestCondition    = ""
	DefaultShareKey            = ""
	DefaultShield              = ""
	DefaultSSLCACert           = ""
	DefaultSSLCertHostname     = ""
	DefaultSSLCheckCert        = true
	DefaultSSLCiphers          = ""
	DefaultSSLClientCert       = ""
	DefaultSSLClientKey        = ""
	DefaultSSLSNIHostname      = ""
	DefaultSSLEnablePQKEX      = "default"
	DefaultUseSSL              = false
	DefaultWeight              = 100
)

var IAMVendors = []string{"aws"}

type NestedModel struct {
	Name                types.String `tfsdk:"name"`
	Address             types.String `tfsdk:"address"`
	Port                types.Int64  `tfsdk:"port"`
	Comment             types.String `tfsdk:"comment"`
	AutoLoadbalance     types.Bool   `tfsdk:"auto_loadbalance"`
	BetweenBytesTimeout types.Int64  `tfsdk:"between_bytes_timeout"`
	ConnectTimeout      types.Int64  `tfsdk:"connect_timeout"`
	FirstByteTimeout    types.Int64  `tfsdk:"first_byte_timeout"`
	HealthCheck         types.String `tfsdk:"healthcheck"`
	IAMProduct          types.String `tfsdk:"iam_product"`
	IAMRegion           types.String `tfsdk:"iam_region"`
	IAMVendor           types.String `tfsdk:"iam_vendor"`
	Authentication      types.Object `tfsdk:"authentication"`
	KeepaliveTime       types.Int64  `tfsdk:"keepalive_time"`
	MaxConn             types.Int64  `tfsdk:"max_conn"`
	MaxLifetime         types.Int64  `tfsdk:"max_lifetime"`
	MaxTLSVersion       types.String `tfsdk:"max_tls_version"`
	MaxUse              types.Int64  `tfsdk:"max_use"`
	MinTLSVersion       types.String `tfsdk:"min_tls_version"`
	OverrideHost        types.String `tfsdk:"override_host"`
	PreferIPv6          types.Bool   `tfsdk:"prefer_ipv6"`
	RequestCondition    types.String `tfsdk:"request_condition"`
	ShareKey            types.String `tfsdk:"share_key"`
	Shield              types.String `tfsdk:"shield"`
	SSLCACert           types.String `tfsdk:"ssl_ca_cert"`
	SSLCertHostname     types.String `tfsdk:"ssl_cert_hostname"`
	SSLCheckCert        types.Bool   `tfsdk:"ssl_check_cert"`
	SSLCiphers          types.String `tfsdk:"ssl_ciphers"`
	SSLClientCert       types.String `tfsdk:"ssl_client_cert"`
	SSLClientSecrets    types.Object `tfsdk:"ssl_client_secrets"`
	SSLSNIHostname      types.String `tfsdk:"ssl_sni_hostname"`
	UseSSL              types.Bool   `tfsdk:"use_ssl"`
	Weight              types.Int64  `tfsdk:"weight"`
	SSLEnablePQKEX      types.String `tfsdk:"ssl_enable_pq_kex"`
}

// ComputeNestedModel is NestedModel for Compute services: it omits ssl_enable_pq_kex, which the
// API only honors on CDN services. The API reports post-quantum key exchange as on for Compute,
// so carrying the field would make every Compute backend plan a spurious diff.
type ComputeNestedModel struct {
	Name                types.String `tfsdk:"name"`
	Address             types.String `tfsdk:"address"`
	Port                types.Int64  `tfsdk:"port"`
	Comment             types.String `tfsdk:"comment"`
	AutoLoadbalance     types.Bool   `tfsdk:"auto_loadbalance"`
	BetweenBytesTimeout types.Int64  `tfsdk:"between_bytes_timeout"`
	ConnectTimeout      types.Int64  `tfsdk:"connect_timeout"`
	FirstByteTimeout    types.Int64  `tfsdk:"first_byte_timeout"`
	HealthCheck         types.String `tfsdk:"healthcheck"`
	IAMProduct          types.String `tfsdk:"iam_product"`
	IAMRegion           types.String `tfsdk:"iam_region"`
	IAMVendor           types.String `tfsdk:"iam_vendor"`
	Authentication      types.Object `tfsdk:"authentication"`
	KeepaliveTime       types.Int64  `tfsdk:"keepalive_time"`
	MaxConn             types.Int64  `tfsdk:"max_conn"`
	MaxLifetime         types.Int64  `tfsdk:"max_lifetime"`
	MaxTLSVersion       types.String `tfsdk:"max_tls_version"`
	MaxUse              types.Int64  `tfsdk:"max_use"`
	MinTLSVersion       types.String `tfsdk:"min_tls_version"`
	OverrideHost        types.String `tfsdk:"override_host"`
	PreferIPv6          types.Bool   `tfsdk:"prefer_ipv6"`
	RequestCondition    types.String `tfsdk:"request_condition"`
	ShareKey            types.String `tfsdk:"share_key"`
	Shield              types.String `tfsdk:"shield"`
	SSLCACert           types.String `tfsdk:"ssl_ca_cert"`
	SSLCertHostname     types.String `tfsdk:"ssl_cert_hostname"`
	SSLCheckCert        types.Bool   `tfsdk:"ssl_check_cert"`
	SSLCiphers          types.String `tfsdk:"ssl_ciphers"`
	SSLClientCert       types.String `tfsdk:"ssl_client_cert"`
	SSLClientSecrets    types.Object `tfsdk:"ssl_client_secrets"`
	SSLSNIHostname      types.String `tfsdk:"ssl_sni_hostname"`
	UseSSL              types.Bool   `tfsdk:"use_ssl"`
	Weight              types.Int64  `tfsdk:"weight"`
}

// ToNested widens c to a NestedModel with ssl_enable_pq_kex set to "default", so Compute can reuse the shared
// expand/flatten/equality code.
func (c ComputeNestedModel) ToNested() NestedModel {
	return NestedModel{
		Name: c.Name, Address: c.Address, Port: c.Port, Comment: c.Comment,
		AutoLoadbalance: c.AutoLoadbalance, BetweenBytesTimeout: c.BetweenBytesTimeout,
		ConnectTimeout: c.ConnectTimeout, FirstByteTimeout: c.FirstByteTimeout,
		HealthCheck: c.HealthCheck, KeepaliveTime: c.KeepaliveTime, MaxConn: c.MaxConn,
		IAMProduct: c.IAMProduct, IAMRegion: c.IAMRegion, IAMVendor: c.IAMVendor,
		Authentication: c.Authentication,
		MaxLifetime:    c.MaxLifetime, MaxTLSVersion: c.MaxTLSVersion, MaxUse: c.MaxUse,
		MinTLSVersion: c.MinTLSVersion, OverrideHost: c.OverrideHost, PreferIPv6: c.PreferIPv6,
		RequestCondition: c.RequestCondition, ShareKey: c.ShareKey, Shield: c.Shield,
		SSLCACert: c.SSLCACert, SSLCertHostname: c.SSLCertHostname, SSLCheckCert: c.SSLCheckCert,
		SSLCiphers: c.SSLCiphers, SSLClientCert: c.SSLClientCert,
		SSLClientSecrets: c.SSLClientSecrets, SSLSNIHostname: c.SSLSNIHostname,
		UseSSL: c.UseSSL, Weight: c.Weight,
		SSLEnablePQKEX: types.StringValue(DefaultSSLEnablePQKEX),
	}
}

// ToCompute narrows n to a ComputeNestedModel, dropping ssl_enable_pq_kex.
func (n NestedModel) ToCompute() ComputeNestedModel {
	return ComputeNestedModel{
		Name: n.Name, Address: n.Address, Port: n.Port, Comment: n.Comment,
		AutoLoadbalance: n.AutoLoadbalance, BetweenBytesTimeout: n.BetweenBytesTimeout,
		ConnectTimeout: n.ConnectTimeout, FirstByteTimeout: n.FirstByteTimeout,
		HealthCheck: n.HealthCheck, KeepaliveTime: n.KeepaliveTime, MaxConn: n.MaxConn,
		IAMProduct: n.IAMProduct, IAMRegion: n.IAMRegion, IAMVendor: n.IAMVendor,
		Authentication: n.Authentication,
		MaxLifetime:    n.MaxLifetime, MaxTLSVersion: n.MaxTLSVersion, MaxUse: n.MaxUse,
		MinTLSVersion: n.MinTLSVersion, OverrideHost: n.OverrideHost, PreferIPv6: n.PreferIPv6,
		RequestCondition: n.RequestCondition, ShareKey: n.ShareKey, Shield: n.Shield,
		SSLCACert: n.SSLCACert, SSLCertHostname: n.SSLCertHostname, SSLCheckCert: n.SSLCheckCert,
		SSLCiphers: n.SSLCiphers, SSLClientCert: n.SSLClientCert,
		SSLClientSecrets: n.SSLClientSecrets, SSLSNIHostname: n.SSLSNIHostname,
		UseSSL: n.UseSSL, Weight: n.Weight,
	}
}

var sslClientSecretsAttributeTypes = map[string]attr.Type{
	"ssl_client_key": types.StringType,
}

var authenticationAttributeTypes = map[string]attr.Type{
	"iam_role":        types.StringType,
	"iam_external_id": types.StringType,
}

func NewAuthenticationObject(role, externalID types.String) types.Object {
	return types.ObjectValueMust(
		authenticationAttributeTypes,
		map[string]attr.Value{
			"iam_role":        role,
			"iam_external_id": externalID,
		},
	)
}

func NewSSLClientKeyObject(key types.String) types.Object {
	return types.ObjectValueMust(
		sslClientSecretsAttributeTypes,
		map[string]attr.Value{
			"ssl_client_key": key,
		},
	)
}

func defaultSSLClientSecretsObject() types.Object {
	return NewSSLClientKeyObject(types.StringValue(DefaultSSLClientKey))
}

func objectStringValue(secrets types.Object, name string, fallback string) types.String {
	if secrets.IsNull() || secrets.IsUnknown() {
		return types.StringValue(fallback)
	}

	value, ok := secrets.Attributes()[name]
	if !ok || value == nil || value.IsNull() || value.IsUnknown() {
		return types.StringValue(fallback)
	}

	stringValue, ok := value.(types.String)
	if !ok {
		return types.StringValue(fallback)
	}

	return stringValue
}

func (n NestedModel) SSLClientKey() types.String {
	return objectStringValue(n.SSLClientSecrets, "ssl_client_key", DefaultSSLClientKey)
}

func (n NestedModel) IAMRole() types.String {
	return objectStringValue(n.Authentication, "iam_role", "")
}

func (n NestedModel) IAMExternalID() types.String {
	return objectStringValue(n.Authentication, "iam_external_id", "")
}

func (n NestedModel) ModelsEqual(other NestedModel) bool {
	return service.StringValue(n.Name) == service.StringValue(other.Name) &&
		service.StringValue(n.Address) == service.StringValue(other.Address) &&
		service.Int64Value(n.Port) == service.Int64Value(other.Port) &&
		service.StringValue(n.Comment) == service.StringValue(other.Comment) &&
		service.BoolValue(n.AutoLoadbalance) == service.BoolValue(other.AutoLoadbalance) &&
		service.Int64Value(n.BetweenBytesTimeout) == service.Int64Value(other.BetweenBytesTimeout) &&
		service.Int64Value(n.ConnectTimeout) == service.Int64Value(other.ConnectTimeout) &&
		service.Int64Value(n.FirstByteTimeout) == service.Int64Value(other.FirstByteTimeout) &&
		service.StringValue(n.HealthCheck) == service.StringValue(other.HealthCheck) &&
		service.StringValue(n.IAMProduct) == service.StringValue(other.IAMProduct) &&
		service.StringValue(n.IAMRegion) == service.StringValue(other.IAMRegion) &&
		service.StringValue(n.IAMVendor) == service.StringValue(other.IAMVendor) &&
		service.StringValue(n.IAMRole()) == service.StringValue(other.IAMRole()) &&
		service.StringValue(n.IAMExternalID()) == service.StringValue(other.IAMExternalID()) &&
		service.Int64Value(n.KeepaliveTime) == service.Int64Value(other.KeepaliveTime) &&
		service.Int64Value(n.MaxConn) == service.Int64Value(other.MaxConn) &&
		service.Int64Value(n.MaxLifetime) == service.Int64Value(other.MaxLifetime) &&
		service.StringValue(n.MaxTLSVersion) == service.StringValue(other.MaxTLSVersion) &&
		service.Int64Value(n.MaxUse) == service.Int64Value(other.MaxUse) &&
		service.StringValue(n.MinTLSVersion) == service.StringValue(other.MinTLSVersion) &&
		service.StringValue(n.OverrideHost) == service.StringValue(other.OverrideHost) &&
		service.BoolValue(n.PreferIPv6) == service.BoolValue(other.PreferIPv6) &&
		service.StringValue(n.RequestCondition) == service.StringValue(other.RequestCondition) &&
		service.StringValue(n.ShareKey) == service.StringValue(other.ShareKey) &&
		service.StringValue(n.Shield) == service.StringValue(other.Shield) &&
		service.StringValue(n.SSLCACert) == service.StringValue(other.SSLCACert) &&
		service.StringValue(n.SSLCertHostname) == service.StringValue(other.SSLCertHostname) &&
		service.BoolValue(n.SSLCheckCert) == service.BoolValue(other.SSLCheckCert) &&
		service.StringValue(n.SSLCiphers) == service.StringValue(other.SSLCiphers) &&
		service.StringValue(n.SSLClientCert) == service.StringValue(other.SSLClientCert) &&
		service.StringValue(n.SSLClientKey()) == service.StringValue(other.SSLClientKey()) &&
		service.StringValue(n.SSLSNIHostname) == service.StringValue(other.SSLSNIHostname) &&
		service.BoolValue(n.UseSSL) == service.BoolValue(other.UseSSL) &&
		service.Int64Value(n.Weight) == service.Int64Value(other.Weight) &&
		PQKEXMode(n.SSLEnablePQKEX) == PQKEXMode(other.SSLEnablePQKEX)
}

// PQKEXMode normalizes an unset ssl_enable_pq_kex to "default".
func PQKEXMode(v types.String) string {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return DefaultSSLEnablePQKEX
	}
	return v.ValueString()
}

func CommonAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"name": schema.StringAttribute{
			Required:    true,
			Description: "Name for this backend. Must be unique within the service.",
		},
		"address": schema.StringAttribute{
			Required:    true,
			Description: "An IPv4 address, IPv6 address, or hostname for the backend.",
		},
		"port": schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Default:     int64default.StaticInt64(DefaultPort),
			Description: "The port number on which the backend responds. Default `80`.",
		},
		"comment": schema.StringAttribute{
			Optional:    true,
			Description: "Optional comment for the backend.",
		},
		"auto_loadbalance": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     booldefault.StaticBool(DefaultAutoLoadbalance),
			Description: "Whether this backend should be included in automatic load balancing. CDN services only. Default `false`.",
		},
		"between_bytes_timeout": schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Default:     int64default.StaticInt64(DefaultBetweenBytesTimeout),
			Description: "How long to wait between bytes in milliseconds. Default `10000`.",
		},
		"connect_timeout": schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Default:     int64default.StaticInt64(DefaultConnectTimeout),
			Description: "How long to wait for a timeout in milliseconds. Default `1000`.",
		},
		"first_byte_timeout": schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Default:     int64default.StaticInt64(DefaultFirstByteTimeout),
			Description: "How long to wait for the first byte in milliseconds. Default `15000`.",
		},
		"healthcheck": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(DefaultHealthCheck),
			Description: "Name of a defined healthcheck to assign to this backend.",
		},
		"iam_vendor": schema.StringAttribute{
			Optional: true,
			Validators: []validator.String{
				stringvalidator.OneOf(IAMVendors...),
			},
			Description: "Storage vendor used for IAM authentication to this backend. Setting it enables IAM authentication, and the other IAM attributes require it. Valid values are `aws`.",
		},
		"iam_product": schema.StringAttribute{
			Optional: true,
			Validators: []validator.String{
				stringvalidator.LengthAtLeast(1),
				stringvalidator.AlsoRequires(path.MatchRelative().AtParent().AtName("iam_vendor")),
			},
			Description: "Product element used in the IAM signature, for example `s3`.",
		},
		"iam_region": schema.StringAttribute{
			Optional: true,
			Validators: []validator.String{
				stringvalidator.LengthAtLeast(1),
				stringvalidator.AlsoRequires(path.MatchRelative().AtParent().AtName("iam_vendor")),
			},
			Description: "Region used for IAM signing and access, for example `us-east-1`.",
		},
		"authentication": schema.SingleNestedAttribute{
			Optional: true,
			Validators: []validator.Object{
				objectvalidator.AlsoRequires(path.MatchRelative().AtParent().AtName("iam_vendor")),
			},
			Description: "IAM credentials used to authenticate to this backend.",
			Attributes: map[string]schema.Attribute{
				"iam_role": schema.StringAttribute{
					Required: true,
					Validators: []validator.String{
						stringvalidator.LengthAtLeast(1),
					},
					Description: "Fully qualified role supplied by the storage vendor, for example an AWS role ARN.",
				},
				"iam_external_id": schema.StringAttribute{
					Optional:  true,
					Sensitive: true,
					Validators: []validator.String{
						stringvalidator.LengthAtLeast(1),
					},
					Description: "External ID to match when the role's trust policy requires one. Valid values are your customer ID, the service ID, or `<customer_id>-<service_id>`. Your customer ID is used when this is not set.",
				},
			},
		},
		"keepalive_time": schema.Int64Attribute{
			Optional: true,
			Computed: true,
			// Since there is no default for keepalive_time and the API omits the field from both create
			// and read responses when unset, a static default would diverge from what flatten writes to
			// state. UseStateForUnknown preserves the prior state value when the field is omitted from
			// config, preventing (known after apply) drift on unrelated updates.
			PlanModifiers: []planmodifier.Int64{
				int64planmodifier.UseStateForUnknown(),
			},
			Description: "How long in seconds to keep a persistent connection to the backend between requests.",
		},
		"max_conn": schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Default:     int64default.StaticInt64(DefaultMaxConn),
			Description: "Maximum number of connections for this backend. Default `200`.",
		},
		"max_lifetime": schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Default:     int64default.StaticInt64(DefaultMaxLifetime),
			Description: "Maximum time from creation, in milliseconds, that a pooled HTTP keepalive connection is eligible for reuse. `0` is treated as unlimited.",
		},
		"max_tls_version": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(DefaultMaxTLSVersion),
			Description: "Maximum allowed TLS version on SSL connections to this backend.",
		},
		"max_use": schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Default:     int64default.StaticInt64(DefaultMaxUse),
			Description: "Maximum number of requests allowed over a single pooled HTTP keepalive connection. `0` is treated as unlimited.",
		},
		"min_tls_version": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(DefaultMinTLSVersion),
			Description: "Minimum allowed TLS version on SSL connections to this backend.",
		},
		"override_host": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(DefaultOverrideHost),
			Description: "Hostname to override the Host header.",
		},
		"prefer_ipv6": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     booldefault.StaticBool(DefaultPreferIPv6),
			Description: "Prefer IPv6 connections to origins for hostname backends. Default `false` for CDN services.",
		},
		"request_condition": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(DefaultRequestCondition),
			Description: "Name of a request condition which, if met, selects this backend.",
		},
		"share_key": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(DefaultShareKey),
			Description: "Value that, when shared across backends, enables those backends to share the same health check.",
		},
		"shield": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(DefaultShield),
			Description: "POP of the shield designated to reduce inbound load.",
		},
		"ssl_ca_cert": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(DefaultSSLCACert),
			Description: "CA certificate attached to origin.",
		},
		"ssl_cert_hostname": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(DefaultSSLCertHostname),
			Description: "Hostname used for certificate validation. Does not affect SNI.",
		},
		"ssl_check_cert": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     booldefault.StaticBool(DefaultSSLCheckCert),
			Description: "Whether to strictly check SSL certificates. Default `true`.",
		},
		"ssl_ciphers": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(DefaultSSLCiphers),
			Description: "Cipher list for TLS connections to this backend.",
		},
		"ssl_client_cert": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(DefaultSSLClientCert),
			Description: "Client certificate used when connecting to the backend. This is a public certificate and is not marked sensitive; the matching private key belongs in `ssl_client_secrets`.",
		},
		"ssl_client_secrets": schema.SingleNestedAttribute{
			Optional:    true,
			Computed:    true,
			Description: "Sensitive client key value used when connecting to the backend.",
			Attributes: map[string]schema.Attribute{
				"ssl_client_key": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Sensitive:   true,
					Default:     stringdefault.StaticString(DefaultSSLClientKey),
					Description: "Client key used when connecting to the backend.",
				},
			},
		},
		"ssl_sni_hostname": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(DefaultSSLSNIHostname),
			Description: "Hostname used for SNI in the TLS handshake.",
		},
		"ssl_enable_pq_kex": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(DefaultSSLEnablePQKEX),
			Validators:  []validator.String{stringvalidator.OneOf("true", "false", DefaultSSLEnablePQKEX)},
			Description: "Whether to offer post-quantum key exchange for TLS 1.3 connections to this backend. One of `true`, `false`, or `default`. `default` follows the platform default. Default `default`. CDN services only.",
		},
		"use_ssl": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     booldefault.StaticBool(DefaultUseSSL),
			Description: "Whether to use SSL to reach the backend. Default `false`.",
		},
		"weight": schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Default:     int64default.StaticInt64(DefaultWeight),
			Description: "Portion of traffic to send to this backend. Default `100`.",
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

	nameAttr := attrs["name"].(schema.StringAttribute)
	nameAttr.PlanModifiers = []planmodifier.String{
		stringplanmodifier.RequiresReplace(),
	}
	attrs["name"] = nameAttr
	return attrs
}

func NestedBlockSchema() schema.ListNestedBlock {
	return schema.ListNestedBlock{
		Description: "Backends attached to this service.",
		NestedObject: schema.NestedBlockObject{
			Attributes: CommonAttributes(),
		},
	}
}

// ComputeAttributes is CommonAttributes for Compute services, where prefer_ipv6 defaults to true
// and ssl_enable_pq_kex does not exist.
func ComputeAttributes() map[string]schema.Attribute {
	attrs := CommonAttributes()
	delete(attrs, "ssl_enable_pq_kex")
	preferIPv6 := attrs["prefer_ipv6"].(schema.BoolAttribute)
	preferIPv6.Default = booldefault.StaticBool(DefaultComputePreferIPv6)
	preferIPv6.Description = "Prefer IPv6 connections to origins for hostname backends. Default `true` for Compute services."
	attrs["prefer_ipv6"] = preferIPv6
	return attrs
}

func ComputeNestedBlockSchema() schema.ListNestedBlock {
	block := NestedBlockSchema()
	block.NestedObject.Attributes = ComputeAttributes()
	return block
}

type ops struct{}

func (o ops) List(ctx context.Context, client *fastly.Client, serviceID string, version int) ([]*fastly.Backend, error) {
	return client.ListBackends(ctx, &fastly.ListBackendsInput{
		ServiceID:      serviceID,
		ServiceVersion: version,
	})
}

func (o ops) GetName(api *fastly.Backend) string {
	return fastly.ToValue(api.Name)
}

func (o ops) Delete(ctx context.Context, client *fastly.Client, serviceID string, version int, name string) error {
	return client.DeleteBackend(ctx, &fastly.DeleteBackendInput{
		ServiceID:      serviceID,
		ServiceVersion: version,
		Name:           name,
	})
}

func (o ops) Create(ctx context.Context, client *fastly.Client, serviceID string, version int, desired NestedModel) (*fastly.Backend, error) {
	input := BuildCreateInput(serviceID, version, desired)
	return client.CreateBackend(ctx, input)
}

func (o ops) Equal(desired NestedModel, remote *fastly.Backend) bool {
	remoteModel := FlattenToNestedModel(remote)
	return desired.ModelsEqual(remoteModel)
}

func (o ops) Update(ctx context.Context, client *fastly.Client, serviceID string, version int, desired NestedModel) (*fastly.Backend, error) {
	input := BuildUpdateInput(serviceID, version, desired)
	return client.UpdateBackend(ctx, input)
}

func (o ops) ToModel(api *fastly.Backend) NestedModel {
	return FlattenToNestedModel(api)
}

var reconciler = &reconcile.Resource[NestedModel, fastly.Backend]{
	Ops: ops{},
	GetName: func(m NestedModel) string {
		return service.StringValue(m.Name)
	},
	Sortable: true,
}

func ReadForVersion(ctx context.Context, client *fastly.Client, serviceID string, version int) ([]NestedModel, error) {
	return reconciler.ReadForVersion(ctx, client, serviceID, version)
}

func Reconcile(ctx context.Context, client *fastly.Client, serviceID string, version int, desired []NestedModel) error {
	return reconciler.Run(ctx, client, serviceID, version, desired)
}

// CreateOrUpdate creates or updates every backend in desired without deleting any. Split out from
// Reconcile so a caller can defer deletion until after director has been reconciled - a director
// referencing a backend by name blocks that backend's deletion until the director no longer
// references it. See servicecdnauto's Update for the full ordering.
func CreateOrUpdate(ctx context.Context, client *fastly.Client, serviceID string, version int, desired []NestedModel) error {
	return reconciler.CreateOrUpdate(ctx, client, serviceID, version, desired)
}

// DeleteRemoved deletes backends missing from desired. See CreateOrUpdate's doc comment for why
// this is split out.
func DeleteRemoved(ctx context.Context, client *fastly.Client, serviceID string, version int, desired []NestedModel) error {
	return reconciler.DeleteRemoved(ctx, client, serviceID, version, desired)
}

func Equal(a, b []NestedModel) bool {
	return reconcile.ModelsEqual(a, b, func(m NestedModel) string { return service.StringValue(m.Name) }, NestedModel.ModelsEqual, true)
}

// preserveExplicitEmptySSLClientSecrets distinguishes an explicitly configured
// empty object from an omitted object when the API returns no client credentials.
// Never carry forward nonempty credentials: an API redaction must remain visible
// as drift rather than silently retaining a potentially stale secret.
func preserveExplicitEmptySSLClientSecrets(current, previous NestedModel) NestedModel {
	if !current.SSLClientSecrets.IsNull() || previous.SSLClientSecrets.IsNull() || previous.SSLClientSecrets.IsUnknown() {
		return current
	}
	attrs := previous.SSLClientSecrets.Attributes()
	key, ok := attrs["ssl_client_key"].(types.String)
	if !ok || key.IsNull() || key.IsUnknown() || key.ValueString() != "" {
		return current
	}
	current.SSLClientSecrets = previous.SSLClientSecrets
	return current
}

func MatchOrder(items, order []NestedModel) []NestedModel {
	matched := reconcile.MatchOrder(items, order, func(m NestedModel) string { return service.StringValue(m.Name) })
	previousByName := make(map[string]NestedModel, len(order))
	for _, item := range order {
		previousByName[service.StringValue(item.Name)] = item
	}
	for i, item := range matched {
		if previous, ok := previousByName[service.StringValue(item.Name)]; ok {
			matched[i] = preserveExplicitEmptySSLClientSecrets(item, previous)
		}
	}
	return matched
}

type computeOps struct{ ops }

func (o computeOps) Create(ctx context.Context, client *fastly.Client, serviceID string, version int, desired ComputeNestedModel) (*fastly.Backend, error) {
	return o.ops.Create(ctx, client, serviceID, version, desired.ToNested())
}

func (o computeOps) Equal(desired ComputeNestedModel, remote *fastly.Backend) bool {
	// Compare through ToModel so the API's own ssl_enable_pq_kex value for Compute doesn't read as drift.
	return desired.ToNested().ModelsEqual(o.ToModel(remote).ToNested())
}

func (o computeOps) Update(ctx context.Context, client *fastly.Client, serviceID string, version int, desired ComputeNestedModel) (*fastly.Backend, error) {
	input := BuildUpdateInput(serviceID, version, desired.ToNested())
	// The API rejects any ssl_enable_pq_kex in a Compute update, even an explicit null.
	input.SSLEnablePQKEX = nil
	return client.UpdateBackend(ctx, input)
}

func (o computeOps) ToModel(api *fastly.Backend) ComputeNestedModel {
	return o.ops.ToModel(api).ToCompute()
}

var computeReconciler = &reconcile.Resource[ComputeNestedModel, fastly.Backend]{
	Ops: computeOps{},
	GetName: func(m ComputeNestedModel) string {
		return service.StringValue(m.Name)
	},
	Sortable: true,
}

func ComputeReadForVersion(ctx context.Context, client *fastly.Client, serviceID string, version int) ([]ComputeNestedModel, error) {
	return computeReconciler.ReadForVersion(ctx, client, serviceID, version)
}

func ComputeReconcile(ctx context.Context, client *fastly.Client, serviceID string, version int, desired []ComputeNestedModel) error {
	return computeReconciler.Run(ctx, client, serviceID, version, desired)
}

func ComputeEqual(a, b []ComputeNestedModel) bool {
	return reconcile.ModelsEqual(a, b, func(m ComputeNestedModel) string { return service.StringValue(m.Name) }, func(x, y ComputeNestedModel) bool { return x.ToNested().ModelsEqual(y.ToNested()) }, true)
}

func ComputeMatchOrder(items, order []ComputeNestedModel) []ComputeNestedModel {
	matched := MatchOrder(widen(items), widen(order))
	out := make([]ComputeNestedModel, len(matched))
	for i, m := range matched {
		out[i] = m.ToCompute()
	}
	return out
}

func widen(in []ComputeNestedModel) []NestedModel {
	out := make([]NestedModel, len(in))
	for i, m := range in {
		out[i] = m.ToNested()
	}
	return out
}

// ValidateHealthcheckReferences rejects a healthcheck naming a health check block absent from config.
func ValidateHealthcheckReferences(backends []NestedModel, healthchecks []healthcheck.NestedModel) error {
	healthcheckNames := validation.NameSet(healthchecks, func(h healthcheck.NestedModel) types.String { return h.Name })

	return validation.SingleRef(backends, "backend", func(m NestedModel) types.String { return m.Name },
		func(m NestedModel) types.String { return m.HealthCheck },
		"healthcheck", "healthcheck", healthcheckNames)
}

// ValidateConditionReferences rejects a request_condition naming a condition block absent from config.
func ValidateConditionReferences(backends []NestedModel, conditionNames map[string]struct{}) error {
	return validation.SingleRef(backends, "backend", func(m NestedModel) types.String { return m.Name },
		func(m NestedModel) types.String { return m.RequestCondition },
		"request_condition", "condition", conditionNames)
}
