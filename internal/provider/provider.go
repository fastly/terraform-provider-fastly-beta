package provider

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fastly/go-fastly/v19/fastly"

	"github.com/fastly/terraform-provider-fastly-beta/internal/actions/botmanagementcategoryoverridesclear"
	"github.com/fastly/terraform-provider-fastly-beta/internal/actions/computepackageupload"
	"github.com/fastly/terraform-provider-fastly-beta/internal/actions/versionactivate"
	"github.com/fastly/terraform-provider-fastly-beta/internal/actions/versionclone"
	"github.com/fastly/terraform-provider-fastly-beta/internal/actions/versionstage"
	fastlyclient "github.com/fastly/terraform-provider-fastly-beta/internal/client"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/acls"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/airuntimecontrolproviderconnections"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/airuntimecontrolproviders"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/airuntimecontrolvirtualkeys"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/apisecuritydiscoveredoperations"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/apisecurityoperations"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/apisecurityoperationtags"
	auditlogeventmappingdatasource "github.com/fastly/terraform-provider-fastly-beta/internal/datasources/auditlogeventmapping"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/botmanagementbots"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/botmanagementcategories"
	botmanagementworkspacedatasource "github.com/fastly/terraform-provider-fastly-beta/internal/datasources/botmanagementworkspace"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/configstores"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/datacenters"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/dictionaries"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/dnszones"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/domains"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ipranges"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/kvstores"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafaccountrules"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwaflists"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafsignals"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafworkspacealertdatadogintegrations"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafworkspacealertjiraintegrations"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafworkspacealertmailinglistintegrations"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafworkspacealertmicrosoftteamsintegrations"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafworkspacealertopsgenieintegrations"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafworkspacealertpagerdutyintegrations"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafworkspacealertslackintegrations"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafworkspacealertwebhookintegrations"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafworkspacelists"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafworkspaceredactions"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafworkspacerules"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafworkspaces"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafworkspacesignals"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafworkspacetemplatedsignalrules"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafworkspacethresholds"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/ngwafworkspacevirtualpatches"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/packagehash"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/secretstores"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/services"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/serviceversion"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/stagingips"
	tlsactivationdatasource "github.com/fastly/terraform-provider-fastly-beta/internal/datasources/tlsactivation"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/tlsactivationids"
	tlscertificatedatasource "github.com/fastly/terraform-provider-fastly-beta/internal/datasources/tlscertificate"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/tlscertificateids"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/tlsconfiguration"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/tlsconfigurationids"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/tlsdomain"
	tlsplatformcertificatedatasource "github.com/fastly/terraform-provider-fastly-beta/internal/datasources/tlsplatformcertificate"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/tlsplatformcertificateids"
	tlsprivatekeydatasource "github.com/fastly/terraform-provider-fastly-beta/internal/datasources/tlsprivatekey"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/tlsprivatekeyids"
	tlssubscriptiondatasource "github.com/fastly/terraform-provider-fastly-beta/internal/datasources/tlssubscription"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/tlssubscriptionids"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/tsigkeys"
	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/vclsnippets"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/acl"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/aclentries"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/airuntimecontrolproviderconnection"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/airuntimecontrolvirtualkey"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/airuntimecontrolvirtualkeyfailoverpolicy"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/alert"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/apisecurityoperation"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/apisecurityoperationtag"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/auditlogeventmapping"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/backend"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/botmanagementbot"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/botmanagementcategory"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/botmanagementworkspace"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/cachesetting"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/cdnacl"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/cdnaclentries"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/condition"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/configstore"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/configstoreitems"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/customdashboard"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/customvcl"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/dictionary"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/director"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/dnszone"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/domain"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/domainmanagement"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/domainservicelink"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/dynamicsnippetcontent"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/dynamicvclsnippet"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/gzip"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/header"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/healthcheck"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/imageoptimizerdefaultsettings"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/integration"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/kvstore"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingbigquery"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingblobstorage"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingcloudfiles"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingdatadog"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingdigitalocean"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingelasticsearch"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingfos"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingftp"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/logginggcs"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/logginggooglepubsub"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/logginggrafanacloudlogs"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingheroku"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/logginghoneycomb"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/logginghttps"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingkafka"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingkinesis"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingloggly"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/logginglogshuttle"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingnewrelic"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingnewrelicotlp"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingopenstack"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingpapertrail"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggings3"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingscalyr"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingsftp"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingsplunk"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingsumologic"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/loggingsyslog"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafcountrylist"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafiplist"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafrequestrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafsignal"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafsignallist"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafsignalrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafstringlist"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafwildcardlist"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspace"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacealertdatadogintegration"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacealertjiraintegration"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacealertmailinglistintegration"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacealertmicrosoftteamsintegration"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacealertopsgenieintegration"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacealertpagerdutyintegration"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacealertslackintegration"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacealertwebhookintegration"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacecountrylist"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspaceiplist"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspaceratelimitrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspaceredaction"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacerequestrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacesignal"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacesignallist"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacesignalrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacestringlist"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacetemplatedsignalrule"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacethreshold"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacevirtualpatch"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ngwafworkspacewildcardlist"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/objectstorageaccesskey"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/productenablement"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/ratelimiter"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/requestsetting"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/resourcelink"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/responseobject"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/routingconfigauto"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/routingconfigdomainlink"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/secretstore"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/servicecdn"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/servicecdnauto"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/servicecompute"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/servicecomputeauto"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/servicedictionaryitems"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/settings"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/snippet"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/tlsactivation"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/tlscertificate"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/tlsmutualauthentication"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/tlsplatformcertificate"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/tlsprivatekey"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/tlssubscription"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/tlssubscriptionvalidation"
	"github.com/fastly/terraform-provider-fastly-beta/internal/resources/tsigkey"
	"github.com/fastly/terraform-provider-fastly-beta/internal/version"
)

type fastlyProvider struct{}

type fastlyProviderModel struct {
	APIToken    types.String `tfsdk:"api_token"`
	APIEndpoint types.String `tfsdk:"api_endpoint"`
}

var httpsURLPattern = regexp.MustCompile(`^https://`)

func resolveAPIEndpoint(configured types.String, env string) (string, error) {
	endpoint := fastly.DefaultEndpoint
	if env != "" {
		endpoint = env
	}
	if !configured.IsNull() && configured.ValueString() != "" {
		endpoint = configured.ValueString()
	}

	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", fmt.Errorf("API endpoint %q must be an absolute https:// URL", endpoint)
	}
	return endpoint, nil
}

func New() provider.Provider {
	return &fastlyProvider{}
}

func (p *fastlyProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "fastly"
}

func (p *fastlyProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"api_token": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The Fastly API token. Can also be set via the FASTLY_API_TOKEN environment variable.",
			},
			"api_endpoint": schema.StringAttribute{
				Optional:    true,
				Description: "The Fastly API server URL. Must use https. Defaults to https://api.fastly.com. Can also be set via the FASTLY_API_URL environment variable; this argument takes precedence over it.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(httpsURLPattern, "must start with https://"),
				},
			},
		},
	}
}

func (p *fastlyProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config fastlyProviderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiToken := os.Getenv("FASTLY_API_TOKEN")
	if !config.APIToken.IsNull() && config.APIToken.ValueString() != "" {
		apiToken = config.APIToken.ValueString()
	}

	if apiToken == "" {
		resp.Diagnostics.AddError(
			"Missing API Token",
			"An API token must be provided via the `api_token` provider configuration or FASTLY_API_TOKEN environment variable.",
		)
		return
	}

	endpoint, err := resolveAPIEndpoint(config.APIEndpoint, os.Getenv("FASTLY_API_URL"))
	if err != nil {
		resp.Diagnostics.AddError("Invalid API endpoint", err.Error())
		return
	}

	client, err := fastly.NewClientForEndpoint(apiToken, endpoint)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create Fastly client", err.Error())
		return
	}

	userAgentPrefix := fmt.Sprintf("terraform-provider-fastly-beta/%s", version.Version)
	data := fastlyclient.NewData(client, userAgentPrefix)

	resp.ResourceData = data
	resp.DataSourceData = data
	resp.ActionData = data
	resp.ListResourceData = data
}

func (p *fastlyProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		acl.NewResource,
		aclentries.NewResource,
		airuntimecontrolproviderconnection.NewResource,
		airuntimecontrolvirtualkey.NewResource,
		airuntimecontrolvirtualkeyfailoverpolicy.NewResource,
		aclentries.NewLegacyResource,
		alert.NewResource,
		apisecurityoperation.NewResource,
		apisecurityoperationtag.NewResource,
		backend.NewResource,
		botmanagementbot.NewResource,
		botmanagementcategory.NewResource,
		botmanagementworkspace.NewResource,
		cachesetting.NewResource,
		cdnacl.NewResource,
		cdnaclentries.NewResource,
		cdnaclentries.NewLegacyResource,
		condition.NewResource,
		configstore.NewResource,
		configstoreitems.NewResource,
		configstoreitems.NewLegacyResource,
		customdashboard.NewResource,
		dictionary.NewResource,
		director.NewResource,
		dnszone.NewResource,
		domain.NewResource,
		domainmanagement.NewResource,
		domainservicelink.NewResource,
		gzip.NewResource,
		header.NewResource,
		healthcheck.NewResource,
		imageoptimizerdefaultsettings.NewResource,
		loggingbigquery.NewResource,
		loggingblobstorage.NewResource,
		loggingcloudfiles.NewResource,
		loggingdatadog.NewResource,
		loggingdigitalocean.NewResource,
		loggingfos.NewResource,
		loggingelasticsearch.NewResource,
		loggingftp.NewResource,
		logginggcs.NewResource,
		logginggooglepubsub.NewResource,
		logginggrafanacloudlogs.NewResource,
		loggingheroku.NewResource,
		logginghoneycomb.NewResource,
		logginghttps.NewResource,
		loggingkafka.NewResource,
		loggingkinesis.NewResource,
		loggingloggly.NewResource,
		logginglogshuttle.NewResource,
		loggingnewrelic.NewResource,
		loggingnewrelicotlp.NewResource,
		loggingopenstack.NewResource,
		loggingpapertrail.NewResource,
		loggings3.NewResource,
		loggingscalyr.NewResource,
		loggingsftp.NewResource,
		loggingsplunk.NewResource,
		loggingsumologic.NewResource,
		loggingsyslog.NewResource,
		integration.NewResource,
		auditlogeventmapping.NewResource,
		kvstore.NewResource,
		customvcl.NewResource,
		snippet.NewResource,
		dynamicvclsnippet.NewResource,
		dynamicsnippetcontent.NewResource,
		ngwafcountrylist.NewResource,
		ngwafiplist.NewResource,
		ngwafrequestrule.NewResource,
		ngwafsignal.NewResource,
		ngwafsignallist.NewResource,
		ngwafsignalrule.NewResource,
		ngwafstringlist.NewResource,
		ngwafwildcardlist.NewResource,
		ngwafworkspacealertdatadogintegration.NewResource,
		ngwafworkspacealertjiraintegration.NewResource,
		ngwafworkspacealertmailinglistintegration.NewResource,
		ngwafworkspacealertmicrosoftteamsintegration.NewResource,
		ngwafworkspacealertopsgenieintegration.NewResource,
		ngwafworkspacealertpagerdutyintegration.NewResource,
		ngwafworkspacealertslackintegration.NewResource,
		ngwafworkspacealertwebhookintegration.NewResource,
		ngwafworkspace.NewResource,
		ngwafworkspacecountrylist.NewResource,
		ngwafworkspaceiplist.NewResource,
		ngwafworkspaceratelimitrule.NewResource,
		ngwafworkspaceredaction.NewResource,
		ngwafworkspacerequestrule.NewResource,
		ngwafworkspacesignal.NewResource,
		ngwafworkspacesignallist.NewResource,
		ngwafworkspacesignalrule.NewResource,
		ngwafworkspacestringlist.NewResource,
		ngwafworkspacetemplatedsignalrule.NewResource,
		ngwafworkspacethreshold.NewResource,
		ngwafworkspacevirtualpatch.NewResource,
		ngwafworkspacewildcardlist.NewResource,
		objectstorageaccesskey.NewResource,
		productenablement.NewFanoutResource,
		productenablement.NewBrotliCompressionResource,
		productenablement.NewImageOptimizerResource,
		productenablement.NewOriginInspectorResource,
		productenablement.NewDomainInspectorResource,
		productenablement.NewWebsocketsResource,
		productenablement.NewLogExplorerInsightsResource,
		productenablement.NewAPIDiscoveryResource,
		productenablement.NewBotManagementResource,
		productenablement.NewDDoSProtectionResource,
		productenablement.NewNGWAFResource,
		productenablement.NewAIAcceleratorResource,
		productenablement.NewAIRuntimeControlResource,
		productenablement.NewDomainResearchResource,
		productenablement.NewObjectStorageResource,
		ratelimiter.NewResource,
		requestsetting.NewResource,
		responseobject.NewResource,
		resourcelink.NewResource,
		routingconfigauto.NewResource,
		routingconfigdomainlink.NewResource,
		secretstore.NewResource,
		servicecdn.NewResource,
		servicecdnauto.NewResource,
		servicecompute.NewResource,
		servicecomputeauto.NewResource,
		servicedictionaryitems.NewResource,
		settings.NewResource,
		tlsactivation.NewResource,
		tlscertificate.NewResource,
		tlsmutualauthentication.NewResource,
		tlsplatformcertificate.NewResource,
		tlsprivatekey.NewResource,
		tlssubscription.NewResource,
		tlssubscriptionvalidation.NewResource,
		tsigkey.NewResource,
	}
}

func (p *fastlyProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		acls.NewDataSource,
		airuntimecontrolproviderconnections.NewDataSource,
		airuntimecontrolproviders.NewDataSource,
		airuntimecontrolvirtualkeys.NewDataSource,
		apisecuritydiscoveredoperations.NewDataSource,
		apisecurityoperations.NewDataSource,
		apisecurityoperationtags.NewDataSource,
		botmanagementbots.NewDataSource,
		botmanagementcategories.NewDataSource,
		botmanagementworkspacedatasource.NewDataSource,
		configstores.NewDataSource,
		datacenters.NewDataSource,
		dictionaries.NewDataSource,
		dnszones.NewDataSource,
		domains.NewDataSource,
		ipranges.NewDataSource,
		kvstores.NewDataSource,
		ngwafaccountrules.NewDataSource,
		ngwaflists.NewDataSource,
		ngwafsignals.NewDataSource,
		ngwafworkspacealertdatadogintegrations.NewDataSource,
		ngwafworkspacealertjiraintegrations.NewDataSource,
		ngwafworkspacealertmailinglistintegrations.NewDataSource,
		ngwafworkspacealertmicrosoftteamsintegrations.NewDataSource,
		ngwafworkspacealertopsgenieintegrations.NewDataSource,
		ngwafworkspacealertpagerdutyintegrations.NewDataSource,
		ngwafworkspacealertslackintegrations.NewDataSource,
		ngwafworkspacealertwebhookintegrations.NewDataSource,
		ngwafworkspacelists.NewDataSource,
		ngwafworkspaceredactions.NewDataSource,
		ngwafworkspacerules.NewDataSource,
		ngwafworkspaces.NewDataSource,
		ngwafworkspacesignals.NewDataSource,
		ngwafworkspacetemplatedsignalrules.NewDataSource,
		ngwafworkspacethresholds.NewDataSource,
		ngwafworkspacevirtualpatches.NewDataSource,
		packagehash.NewDataSource,
		secretstores.NewDataSource,
		auditlogeventmappingdatasource.NewDataSource,
		services.NewDataSource,
		serviceversion.NewDataSource,
		stagingips.NewDataSource,
		tlsactivationdatasource.NewDataSource,
		tlsactivationids.NewDataSource,
		tlscertificatedatasource.NewDataSource,
		tlscertificateids.NewDataSource,
		tlsconfiguration.NewDataSource,
		tlsconfigurationids.NewDataSource,
		tlsdomain.NewDataSource,
		tlsplatformcertificatedatasource.NewDataSource,
		tlsplatformcertificateids.NewDataSource,
		tlsprivatekeydatasource.NewDataSource,
		tlsprivatekeyids.NewDataSource,
		tlssubscriptiondatasource.NewDataSource,
		tlssubscriptionids.NewDataSource,
		tsigkeys.NewDataSource,
		vclsnippets.NewDataSource,
	}
}

func (p *fastlyProvider) ListResources(_ context.Context) []func() list.ListResource {
	return []func() list.ListResource{
		airuntimecontrolproviderconnection.NewListResource,
		airuntimecontrolvirtualkey.NewListResource,
		backend.NewListResource,
		botmanagementbot.NewListResource,
		botmanagementcategory.NewListResource,
		botmanagementworkspace.NewListResource,
		cachesetting.NewListResource,
		cdnacl.NewListResource,
		cdnaclentries.NewListResource,
		condition.NewListResource,
		dictionary.NewListResource,
		director.NewListResource,
		domain.NewListResource,
		gzip.NewListResource,
		header.NewListResource,
		healthcheck.NewListResource,
		imageoptimizerdefaultsettings.NewListResource,
		ngwafworkspace.NewListResource,
		ngwafsignal.NewListResource,
		ngwafworkspacesignal.NewListResource,
		ngwafworkspaceredaction.NewListResource,
		ngwafworkspacethreshold.NewListResource,
		ngwafworkspacevirtualpatch.NewListResource,
		ngwafrequestrule.NewListResource,
		ngwafsignalrule.NewListResource,
		ngwafworkspacerequestrule.NewListResource,
		ngwafworkspacesignalrule.NewListResource,
		ngwafworkspacetemplatedsignalrule.NewListResource,
		ngwafworkspaceratelimitrule.NewListResource,
		ngwafworkspacealertdatadogintegration.NewListResource,
		ngwafworkspacealertjiraintegration.NewListResource,
		ngwafworkspacealertmailinglistintegration.NewListResource,
		ngwafworkspacealertmicrosoftteamsintegration.NewListResource,
		ngwafworkspacealertopsgenieintegration.NewListResource,
		ngwafworkspacealertpagerdutyintegration.NewListResource,
		ngwafworkspacealertslackintegration.NewListResource,
		ngwafworkspacealertwebhookintegration.NewListResource,
		ngwafcountrylist.NewListResource,
		ngwafiplist.NewListResource,
		ngwafsignallist.NewListResource,
		ngwafstringlist.NewListResource,
		ngwafwildcardlist.NewListResource,
		ngwafworkspacecountrylist.NewListResource,
		ngwafworkspaceiplist.NewListResource,
		ngwafworkspacesignallist.NewListResource,
		ngwafworkspacestringlist.NewListResource,
		ngwafworkspacewildcardlist.NewListResource,
		loggingbigquery.NewListResource,
		loggingblobstorage.NewListResource,
		loggingcloudfiles.NewListResource,
		loggingdatadog.NewListResource,
		loggingdigitalocean.NewListResource,
		loggingfos.NewListResource,
		loggingelasticsearch.NewListResource,
		loggingftp.NewListResource,
		logginggcs.NewListResource,
		logginggooglepubsub.NewListResource,
		logginggrafanacloudlogs.NewListResource,
		loggingheroku.NewListResource,
		logginghoneycomb.NewListResource,
		logginghttps.NewListResource,
		loggingkafka.NewListResource,
		loggingkinesis.NewListResource,
		loggingloggly.NewListResource,
		logginglogshuttle.NewListResource,
		loggingnewrelic.NewListResource,
		loggingnewrelicotlp.NewListResource,
		customvcl.NewListResource,
		loggingopenstack.NewListResource,
		loggingpapertrail.NewListResource,
		ratelimiter.NewListResource,
		requestsetting.NewListResource,
		responseobject.NewListResource,
		resourcelink.NewListResource,
		loggings3.NewListResource,
		loggingscalyr.NewListResource,
		loggingsftp.NewListResource,
		loggingsplunk.NewListResource,
		loggingsumologic.NewListResource,
		loggingsyslog.NewListResource,
		servicecdn.NewListResource,
		servicecompute.NewListResource,
		settings.NewListResource,
	}
}

func (p *fastlyProvider) Actions(_ context.Context) []func() action.Action {
	return []func() action.Action{
		versionclone.NewAction,
		versionactivate.NewAction,
		versionstage.NewAction,
		computepackageupload.NewAction,
		botmanagementcategoryoverridesclear.NewAction,
	}
}
