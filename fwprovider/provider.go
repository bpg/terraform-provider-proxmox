/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package fwprovider

import (
	"context"
	"fmt"
	"net"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/access"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/acme"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/backup"
	cephstatus "github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/ceph/status"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/cpumodel"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/firewall"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/ha"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/hardwaremapping"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/metrics"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/options"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/replication"
	sdnapplier "github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/sdn/applier"
	sdncontroller "github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/sdn/controller"
	sdnfabric "github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/sdn/fabric"
	sdnfabricnode "github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/sdn/fabric_node"
	sdnsubnet "github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/sdn/subnet"
	sdnvnet "github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/sdn/vnet"
	sdnzone "github.com/bpg/terraform-provider-proxmox/fwprovider/cluster/sdn/zone"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/config"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/nodes"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/nodes/apt"
	cephfs "github.com/bpg/terraform-provider-proxmox/fwprovider/nodes/ceph/fs"
	cephmds "github.com/bpg/terraform-provider-proxmox/fwprovider/nodes/ceph/mds"
	cephpool "github.com/bpg/terraform-provider-proxmox/fwprovider/nodes/ceph/pool"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/nodes/clonedvm"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/nodes/cloudinitbootstrap"
	nodeconfig "github.com/bpg/terraform-provider-proxmox/fwprovider/nodes/config"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/nodes/datastores"
	diskzfs "github.com/bpg/terraform-provider-proxmox/fwprovider/nodes/disks/zfs"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/nodes/file"
	nodefirewall "github.com/bpg/terraform-provider-proxmox/fwprovider/nodes/firewall"
	nodeHardware "github.com/bpg/terraform-provider-proxmox/fwprovider/nodes/hardware"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/nodes/network"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/nodes/vm"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/pools"
	"github.com/bpg/terraform-provider-proxmox/fwprovider/storage"
	"github.com/bpg/terraform-provider-proxmox/proxmox"
	"github.com/bpg/terraform-provider-proxmox/proxmox/api"
	"github.com/bpg/terraform-provider-proxmox/proxmox/cluster"
	proxmoxnodes "github.com/bpg/terraform-provider-proxmox/proxmox/nodes"
	"github.com/bpg/terraform-provider-proxmox/proxmox/ssh"
	"github.com/bpg/terraform-provider-proxmox/utils"
)

// Ensure the implementation satisfies the expected interfaces.
var _ provider.Provider = &proxmoxProvider{}

// New is a helper function to simplify provider server and testing implementation.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &proxmoxProvider{
			version: version,
		}
	}
}

type proxmoxProvider struct {
	// version is set to the provider version on release, "dev" when the
	// provider is built and ran locally, and "test" when running acceptance
	// testing.
	version string
}

// proxmoxProviderModel maps provider schema data.
type proxmoxProviderModel struct {
	Endpoint            types.String `tfsdk:"endpoint"`
	APIHeaders          types.Map    `tfsdk:"api_headers"`
	CAFile              types.String `tfsdk:"ca_file"`
	Insecure            types.Bool   `tfsdk:"insecure"`
	MinTLS              types.String `tfsdk:"min_tls"`
	AuthTicket          types.String `tfsdk:"auth_ticket"`
	CSRFPreventionToken types.String `tfsdk:"csrf_prevention_token"`
	APIToken            types.String `tfsdk:"api_token"`
	OTP                 types.String `tfsdk:"otp"`
	Username            types.String `tfsdk:"username"`
	Password            types.String `tfsdk:"password"`

	SSH []struct {
		Agent           types.Bool   `tfsdk:"agent"`
		AgentSocket     types.String `tfsdk:"agent_socket"`
		AgentForwarding types.Bool   `tfsdk:"agent_forwarding"`
		PrivateKey      types.String `tfsdk:"private_key"`
		Password        types.String `tfsdk:"password"`
		Username        types.String `tfsdk:"username"`
		Socks5Server    types.String `tfsdk:"socks5_server"`
		Socks5Username  types.String `tfsdk:"socks5_username"`
		Socks5Password  types.String `tfsdk:"socks5_password"`
		RootTicket      types.Bool   `tfsdk:"root_ticket"`

		NodeAddressSource types.String `tfsdk:"node_address_source"`

		Nodes []struct {
			Name    types.String `tfsdk:"name"`
			Address types.String `tfsdk:"address"`
			Port    types.Int64  `tfsdk:"port"`
		} `tfsdk:"node"`
	} `tfsdk:"ssh"`
	TmpDir         types.String `tfsdk:"tmp_dir"`
	RandomVMIDs    types.Bool   `tfsdk:"random_vm_ids"`
	RandomVMIDStat types.Int64  `tfsdk:"random_vm_id_start"`
	RandomVMIDEnd  types.Int64  `tfsdk:"random_vm_id_end"`
}

func (p *proxmoxProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "proxmox_virtual_environment"
	resp.Version = p.version
}

func (p *proxmoxProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		// Attributes specified in alphabetical order.
		Attributes: map[string]schema.Attribute{
			// NOTE: the description must stay identical to the SDK provider's `api_headers`
			// attribute, otherwise tf6muxserver rejects the mismatching provider schemas.
			"api_headers": schema.MapAttribute{
				Description: "Additional HTTP headers to send with every Proxmox VE API request. " +
					"Useful when the API is behind an authenticating reverse proxy, e.g. Cloudflare Access. " +
					"Headers managed by the provider or by the HTTP client, such as `Authorization`, are rejected. " +
					"Can also be sourced from `PROXMOX_VE_API_HEADERS` as a comma-separated list of `Name=Value` pairs.",
				ElementType: types.StringType,
				Optional:    true,
				Sensitive:   true,
			},
			"api_token": schema.StringAttribute{
				Description: "The API token for the Proxmox VE API.",
				Optional:    true,
				Sensitive:   true,
			},
			"auth_ticket": schema.StringAttribute{
				Description: "The pre-authenticated Ticket for the Proxmox VE API.",
				Optional:    true,
				Sensitive:   true,
			},
			"csrf_prevention_token": schema.StringAttribute{
				Description: "The pre-authenticated CSRF Prevention Token for the Proxmox VE API.",
				Optional:    true,
				Sensitive:   true,
			},
			"endpoint": schema.StringAttribute{
				Description: "The endpoint for the Proxmox VE API.",
				Optional:    true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"ca_file": schema.StringAttribute{
				Description: "Path to a PEM file of trusted certificates for this API connection. Replaces system roots.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"insecure": schema.BoolAttribute{
				Description: "Whether to skip the TLS verification step.",
				Optional:    true,
			},
			"min_tls": schema.StringAttribute{
				Description: "The minimum required TLS version for API calls." +
					"Supported values: `1.0|1.1|1.2|1.3`. Defaults to `1.3`.",
				Optional: true,
			},
			"otp": schema.StringAttribute{
				Description: "The one-time password for the Proxmox VE API.",
				Optional:    true,
				DeprecationMessage: "The `otp` attribute is deprecated and will be removed in a future release. " +
					"Please use the `api_token` attribute instead.",
			},
			"password": schema.StringAttribute{
				Description: "The password for the Proxmox VE API.",
				Optional:    true,
				Sensitive:   true,
			},
			"random_vm_ids": schema.BoolAttribute{
				Description: "Whether to generate random VM / Container IDs.",
				Optional:    true,
			},
			"random_vm_id_start": schema.Int64Attribute{
				Description: "The starting number for random VM / Container IDs.",
				Optional:    true,
				Validators:  []validator.Int64{int64validator.Between(100, 999999999)},
			},
			"random_vm_id_end": schema.Int64Attribute{
				Description: "The ending number for random VM / Container IDs.",
				Optional:    true,
				Validators:  []validator.Int64{int64validator.Between(100, 999999999)},
			},
			"tmp_dir": schema.StringAttribute{
				Description: "The alternative temporary directory.",
				Optional:    true,
			},
			"username": schema.StringAttribute{
				Description: "The username for the Proxmox VE API.",
				Optional:    true,
			},
		},
		Blocks: map[string]schema.Block{
			// have to define it as a list due to backwards compatibility
			"ssh": schema.ListNestedBlock{
				Description: "The SSH configuration for the Proxmox nodes.",
				Validators: []validator.List{
					listvalidator.SizeAtMost(1),
				},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"agent": schema.BoolAttribute{
							Description: "Whether to use the SSH agent for authentication. Takes precedence over " +
								"the `private_key` and `password` fields. Defaults to the value of the " +
								"`PROXMOX_VE_SSH_AGENT` environment variable, or `false` if not set.",
							Optional: true,
						},
						"agent_socket": schema.StringAttribute{
							Description: "The path to the SSH agent socket. " +
								"Defaults to the value of the `SSH_AUTH_SOCK` " +
								"environment variable.",
							Optional: true,
						},
						"agent_forwarding": schema.BoolAttribute{
							Description: "Whether to enable SSH agent forwarding. Defaults to the value of the " +
								"`PROXMOX_VE_SSH_AGENT_FORWARDING` environment variable, or `false` if not set.",
							Optional: true,
						},
						"password": schema.StringAttribute{
							Description: "The password used for the SSH connection. " +
								"Defaults to the value of the `password` field of the " +
								"`provider` block when using username/password authentication. " +
								"Default has no effect when using API token authentication, " +
								"as there is no password to inherit. " +
								"Can also be sourced from `PROXMOX_VE_SSH_PASSWORD`.",
							Optional:  true,
							Sensitive: true,
						},
						"private_key": schema.StringAttribute{
							Description: "The unencrypted private key (in PEM format) used for the SSH connection. " +
								"Defaults to the value of the `PROXMOX_VE_SSH_PRIVATE_KEY` environment variable.",
							Optional:  true,
							Sensitive: true,
						},
						"root_ticket": schema.BoolAttribute{
							Description: "Whether to run API calls under `/nodes/{node}/` with a `root@pam` ticket minted on that " +
								"node over SSH, so an API token can perform `root@pam`-only operations. Those calls then run " +
								"as `root@pam`, bypassing the token's permissions. Requires an SSH connection as `root`. " +
								"Defaults to the value of the `PROXMOX_VE_SSH_ROOT_TICKET` environment variable, " +
								"or `false` if not set.",
							Optional: true,
						},
						"socks5_password": schema.StringAttribute{
							Description: "The password for the SOCKS5 proxy server. " +
								"Defaults to the value of the `PROXMOX_VE_SSH_SOCKS5_PASSWORD` environment variable.",
							Optional:  true,
							Sensitive: true,
						},
						"socks5_server": schema.StringAttribute{
							Description: "The address:port of the SOCKS5 proxy server. " +
								"Defaults to the value of the `PROXMOX_VE_SSH_SOCKS5_SERVER` environment variable.",
							Optional: true,
						},
						"socks5_username": schema.StringAttribute{
							Description: "The username for the SOCKS5 proxy server. " +
								"Defaults to the value of the `PROXMOX_VE_SSH_SOCKS5_USERNAME` environment variable.",
							Optional: true,
						},
						"node_address_source": schema.StringAttribute{
							Description: "The method used to resolve node IP addresses for SSH connections. " +
								"Set to `dns` to skip the Proxmox API-based resolution and use local DNS instead. " +
								"DNS resolution prefers IPv4 but falls back to IPv6 if no IPv4 addresses are available. " +
								"Useful in multi-subnet environments where the API may return an inaccessible IP. " +
								"Defaults to `api`.",
							Optional: true,
							Validators: []validator.String{
								stringvalidator.OneOf("api", "dns"),
							},
						},
						"username": schema.StringAttribute{
							Description: "The username used for the SSH connection. " +
								"Defaults to the value of the `username` field of the " +
								"`provider` block.",
							Optional: true,
						},
					},
					Blocks: map[string]schema.Block{
						"node": schema.ListNestedBlock{
							Description: "Overrides for SSH connection configuration for a Proxmox VE node.",
							NestedObject: schema.NestedBlockObject{
								Attributes: map[string]schema.Attribute{
									"address": schema.StringAttribute{
										Description: "The address of the Proxmox VE node.",
										Required:    true,
									},
									"name": schema.StringAttribute{
										Description: "The name of the Proxmox VE node.",
										Required:    true,
									},
									"port": schema.Int64Attribute{
										Description: "The port of the Proxmox VE node.",
										Optional:    true,
										Validators:  []validator.Int64{int64validator.Between(1, 65535)},
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (p *proxmoxProvider) Configure(
	ctx context.Context,
	req provider.ConfigureRequest,
	resp *provider.ConfigureResponse,
) {
	tflog.Info(ctx, "Configuring the Framework Proxmox provider...")

	// Retrieve provider data from configuration
	var cfg proxmoxProviderModel

	diags := req.Config.Get(ctx, &cfg)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	// If practitioner provided a configuration value for any of the
	// attributes, it must be a known value.

	if cfg.Endpoint.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("endpoint"),
			"Unknown Proxmox VE API Endpoint",
			"The provider cannot create the Proxmox VE API client as there is an unknown configuration value "+
				"for the API endpoint. Either target apply the source of the value first, set the value statically in "+
				"the configuration, or use the PROXMOX_VE_ENDPOINT environment variable.",
		)
	}

	const unknownAPIHeadersDetail = "The provider cannot create the Proxmox VE API client as there is an unknown " +
		"configuration value for the API headers. Either target apply the source of the value first, set the value " +
		"statically in the configuration, or use the PROXMOX_VE_API_HEADERS environment variable."

	// Silently sending no headers would turn every API call into an authentication failure.
	if cfg.APIHeaders.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("api_headers"), "Unknown Proxmox VE API Headers", unknownAPIHeadersDetail)
	}

	// A known map can still hold unknown or null values, which ElementsAs rejects with a generic conversion error.
	for name, value := range cfg.APIHeaders.Elements() {
		if value.IsUnknown() {
			resp.Diagnostics.AddAttributeError(
				path.Root("api_headers").AtMapKey(name), "Unknown Proxmox VE API Headers", unknownAPIHeadersDetail,
			)
		}

		if value.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("api_headers").AtMapKey(name),
				"Invalid Proxmox VE API Headers",
				fmt.Sprintf("The value of the API header %q is null. Set a value or remove the header.", name),
			)
		}
	}

	if resp.Diagnostics.HasError() {
		return
	}

	// Default values to environment variables, but override
	// with Terraform configuration value if set.

	// Check environment variables
	endpoint := utils.GetAnyStringEnv("PROXMOX_VE_ENDPOINT")
	caFile := utils.GetAnyStringEnv("PROXMOX_VE_CA_FILE")
	insecure := utils.GetAnyBoolEnv("PROXMOX_VE_INSECURE")
	minTLS := utils.GetAnyStringEnv("PROXMOX_VE_MIN_TLS")
	authTicket := utils.GetAnyStringEnv("PROXMOX_VE_AUTH_TICKET")
	csrfPreventionToken := utils.GetAnyStringEnv("PROXMOX_VE_CSRF_PREVENTION_TOKEN")
	apiToken := utils.GetAnyStringEnv("PROXMOX_VE_API_TOKEN")
	username := utils.GetAnyStringEnv("PROXMOX_VE_USERNAME")
	password := utils.GetAnyStringEnv("PROXMOX_VE_PASSWORD")

	if !cfg.APIToken.IsNull() {
		apiToken = cfg.APIToken.ValueString()
	}

	if !cfg.Endpoint.IsNull() {
		endpoint = cfg.Endpoint.ValueString()
	}

	if cfg.CAFile.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("ca_file"), "Unknown API Certificate File",
			"The path to the API trust bundle must be known before connecting.")

		return
	}

	if !cfg.CAFile.IsNull() {
		caFile = cfg.CAFile.ValueString()
	}

	if !cfg.Insecure.IsNull() {
		insecure = cfg.Insecure.ValueBool()
	}

	if !cfg.MinTLS.IsNull() {
		minTLS = cfg.MinTLS.ValueString()
	}

	if !cfg.AuthTicket.IsNull() {
		authTicket = cfg.AuthTicket.ValueString()
	}

	if !cfg.CSRFPreventionToken.IsNull() {
		csrfPreventionToken = cfg.CSRFPreventionToken.ValueString()
	}

	if !cfg.APIToken.IsNull() {
		apiToken = cfg.APIToken.ValueString()
	}

	if !cfg.Username.IsNull() {
		username = cfg.Username.ValueString()
	}

	if !cfg.Password.IsNull() {
		password = cfg.Password.ValueString()
	}

	// The configuration wins wholesale, including an explicit empty map, so the environment
	// variable is only parsed - and only able to fail - when the attribute is absent.
	var apiHeaders map[string]string

	if cfg.APIHeaders.IsNull() {
		var headersErr error

		apiHeaders, headersErr = utils.GetAnyStringMapEnv("PROXMOX_VE_API_HEADERS")
		if headersErr != nil {
			resp.Diagnostics.AddError("Invalid PROXMOX_VE_API_HEADERS Value", headersErr.Error())
		}
	} else {
		apiHeaders = make(map[string]string, len(cfg.APIHeaders.Elements()))
		resp.Diagnostics.Append(cfg.APIHeaders.ElementsAs(ctx, &apiHeaders, false)...)
	}

	if endpoint == "" {
		resp.Diagnostics.AddAttributeError(
			path.Root("endpoint"),
			"Missing Proxmox VE API Endpoint",
			"The provider cannot create the Proxmox VE API client as there is a missing or empty value for the API endpoint. "+
				"Set the host value in the configuration or use the PROXMOX_VE_ENDPOINT environment variable. "+
				"If either is already set, ensure the value is not empty.",
		)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	// Create the Proxmox VE API client

	creds, err := api.NewCredentials(username, password, "", apiToken, authTicket, csrfPreventionToken)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to create Proxmox VE API credentials",
			err.Error(),
		)
	}

	conn, err := api.NewConnectionWithCA(
		endpoint,
		insecure,
		minTLS,
		apiHeaders,
		caFile,
	)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to create Proxmox VE API connection",
			err.Error(),
		)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	apiClient, err := api.NewClient(creds, conn)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to create Proxmox VE API client",
			err.Error(),
		)
	}

	sshUsername := utils.GetAnyStringEnv("PROXMOX_VE_SSH_USERNAME")
	sshPassword := utils.GetAnyStringEnv("PROXMOX_VE_SSH_PASSWORD")
	sshAgent := utils.GetAnyBoolEnv("PROXMOX_VE_SSH_AGENT")
	sshAgentForwarding := utils.GetAnyBoolEnv("PROXMOX_VE_SSH_AGENT_FORWARDING")
	sshPrivateKey := utils.GetAnyStringEnv("PROXMOX_VE_SSH_PRIVATE_KEY")
	sshAgentSocket := utils.GetAnyStringEnv("SSH_AUTH_SOCK", "PROXMOX_VE_SSH_AUTH_SOCK")
	sshSocks5Server := utils.GetAnyStringEnv("PROXMOX_VE_SSH_SOCKS5_SERVER")
	sshSocks5Username := utils.GetAnyStringEnv("PROXMOX_VE_SSH_SOCKS5_USERNAME")
	sshSocks5Password := utils.GetAnyStringEnv("PROXMOX_VE_SSH_SOCKS5_PASSWORD")
	sshRootTicket := utils.GetAnyBoolEnv("PROXMOX_VE_SSH_ROOT_TICKET")
	nodeOverrides := map[string]ssh.ProxmoxNode{}

	//nolint: nestif
	if len(cfg.SSH) > 0 {
		if !cfg.SSH[0].Username.IsNull() {
			sshUsername = cfg.SSH[0].Username.ValueString()
		}

		if !cfg.SSH[0].Password.IsNull() {
			sshPassword = cfg.SSH[0].Password.ValueString()
		}

		if !cfg.SSH[0].Agent.IsNull() {
			sshAgent = cfg.SSH[0].Agent.ValueBool()
		}

		if !cfg.SSH[0].AgentSocket.IsNull() {
			sshAgentSocket = cfg.SSH[0].AgentSocket.ValueString()
		}

		if !cfg.SSH[0].AgentForwarding.IsNull() {
			sshAgentForwarding = cfg.SSH[0].AgentForwarding.ValueBool()
		}

		if !cfg.SSH[0].PrivateKey.IsNull() {
			sshPrivateKey = cfg.SSH[0].PrivateKey.ValueString()
		}

		if !cfg.SSH[0].Socks5Server.IsNull() {
			sshSocks5Server = cfg.SSH[0].Socks5Server.ValueString()
		}

		if !cfg.SSH[0].Socks5Username.IsNull() {
			sshSocks5Username = cfg.SSH[0].Socks5Username.ValueString()
		}

		if !cfg.SSH[0].Socks5Password.IsNull() {
			sshSocks5Password = cfg.SSH[0].Socks5Password.ValueString()
		}

		if !cfg.SSH[0].RootTicket.IsNull() {
			sshRootTicket = cfg.SSH[0].RootTicket.ValueBool()
		}

		for _, n := range cfg.SSH[0].Nodes {
			nodePort := int32(n.Port.ValueInt64())
			if nodePort == 0 {
				nodePort = 22
			}

			nodeOverrides[n.Name.ValueString()] = ssh.ProxmoxNode{
				Address: n.Address.ValueString(),
				Port:    nodePort,
			}
		}
	}

	if sshUsername == "" && creds.UserCredentials != nil {
		sshUsername = strings.Split(creds.UserCredentials.Username, "@")[0]
	}

	if sshPassword == "" && creds.UserCredentials != nil {
		sshPassword = creds.UserCredentials.Password
	}

	var nodeResolver ssh.NodeResolver

	nodeAddressSource := "api"
	if len(cfg.SSH) > 0 && !cfg.SSH[0].NodeAddressSource.IsNull() {
		nodeAddressSource = cfg.SSH[0].NodeAddressSource.ValueString()
	}

	switch nodeAddressSource {
	case "dns":
		nodeResolver = &resolverWithOverrides{
			inner:     &dnsResolver{},
			overrides: nodeOverrides,
		}
	default:
		nodeResolver = &resolverWithOverrides{
			inner:     &apiResolver{c: apiClient},
			overrides: nodeOverrides,
		}
	}

	sshClient, err := ssh.NewClient(
		sshUsername, sshPassword, sshAgent, sshAgentSocket, sshAgentForwarding, sshPrivateKey,
		sshSocks5Server, sshSocks5Username, sshSocks5Password,
		nodeResolver,
	)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to create Proxmox VE SSH client",
			err.Error(),
		)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	// The node resolver keeps the unwrapped client on purpose: resolving a node address is itself a
	// call under /nodes/{node}/, which would mint a ticket, which would resolve the node again.
	if sshRootTicket {
		apiClient, err = api.NewRootTicketClient(apiClient, sshClient)
		if err != nil {
			resp.Diagnostics.AddError(
				"Unable to create Proxmox VE root@pam ticket client",
				err.Error(),
			)

			return
		}
	}

	// Intentionally use 'PROXMOX_VE_TMPDIR' with 'TMP' instead of 'TEMP', to match os.TempDir's use of $TMPDIR
	tmpDirOverride := utils.GetAnyStringEnv("PROXMOX_VE_TMPDIR", "PM_VE_TMPDIR")

	if !cfg.TmpDir.IsNull() {
		tmpDirOverride = cfg.TmpDir.ValueString()
	}

	client := proxmox.NewClient(apiClient, sshClient, tmpDirOverride)

	resp.ResourceData = config.Resource{
		Client: client,
		IDGenerator: cluster.NewIDGenerator(
			client.Cluster(),
			cluster.IDGeneratorConfig{
				RandomIDs:    cfg.RandomVMIDs.ValueBool(),
				RandomIDStat: int(cfg.RandomVMIDStat.ValueInt64()),
				RandomIDEnd:  int(cfg.RandomVMIDEnd.ValueInt64()),
			},
		),
	}

	resp.DataSourceData = config.DataSource{
		Client: client,
	}
}

func (p *proxmoxProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		access.NewACLResource,
		access.NewACLShortResource, // proxmox_acl
		access.NewRealmLDAPResource,
		access.NewRealmLDAPShortResource, // proxmox_realm_ldap
		access.NewRealmOpenIDResource,
		access.NewRealmOpenIDShortResource, // proxmox_realm_openid
		access.NewRealmSyncResource,
		access.NewRealmSyncShortResource, // proxmox_realm_sync
		access.NewUserTokenResource,
		access.NewUserTokenShortResource, // proxmox_user_token
		acme.NewACMEAccountResource,
		acme.NewACMEAccountShortResource, // proxmox_acme_account
		acme.NewACMEPluginResource,
		acme.NewACMEPluginShortResource, // proxmox_acme_dns_plugin
		apt.NewRepositoryResource,
		apt.NewShortRepositoryResource,
		apt.NewStandardRepositoryResource,
		apt.NewShortStandardRepositoryResource,
		backup.NewResource,
		cephfs.NewCephFSResource,
		cephmds.NewCephMDSResource,
		cephpool.NewCephPoolResource,
		cloudinitbootstrap.NewResource,
		clonedvm.NewResource,
		clonedvm.NewShortResource,
		cpumodel.NewResource,
		diskzfs.NewZFSPoolResource,
		firewall.NewSecurityGroupResource, // proxmox_cluster_firewall_security_group
		ha.NewHAGroupResource,
		ha.NewHAGroupShortResource, // proxmox_hagroup
		ha.NewHAResourceResource,
		ha.NewHAResourceShortResource, // proxmox_haresource
		ha.NewHARuleResource,
		ha.NewHARuleShortResource, // proxmox_harule
		hardwaremapping.NewDirResource,
		hardwaremapping.NewDirResourceShort, // proxmox_hardware_mapping_dir
		hardwaremapping.NewPCIResource,
		hardwaremapping.NewPCIResourceShort, // proxmox_hardware_mapping_pci
		hardwaremapping.NewUSBResource,
		hardwaremapping.NewUSBResourceShort, // proxmox_hardware_mapping_usb
		metrics.NewMetricsServerResource,
		metrics.NewMetricsServerShortResource,
		network.NewApplierResource,
		network.NewLinuxBondResource,
		network.NewLinuxBridgeResource,
		network.NewShortLinuxBridgeResource,
		network.NewLinuxVLANResource,
		network.NewShortLinuxVLANResource,
		network.NewOVSBondResource,
		network.NewOVSBridgeResource,
		network.NewOVSIntPortResource,
		nodes.NewACMECertificateResource,
		nodes.NewShortACMECertificateResource,
		nodes.NewDownloadFileResource,
		nodes.NewShortDownloadFileResource,
		nodes.NewOCIImageResource,
		nodes.NewShortOCIImageResource,
		nodeconfig.NewNodeConfigResource,
		nodefirewall.NewNodeFirewallOptionsResource,
		nodefirewall.NewShortNodeFirewallOptionsResource,
		options.NewClusterOptionsResource,
		options.NewClusterOptionsShortResource,
		pools.NewPoolMembershipResource,
		pools.NewShortPoolMembershipResource,
		sdnapplier.NewResource,
		sdnapplier.NewShortResource,
		sdnsubnet.NewResource,
		sdnsubnet.NewShortResource,
		sdnvnet.NewResource,
		sdnvnet.NewShortResource,
		sdnzone.NewEVPNResource,
		sdnzone.NewEVPNShortResource,
		sdnzone.NewQinQResource,
		sdnzone.NewQinQShortResource,
		sdnzone.NewSimpleResource,
		sdnzone.NewSimpleShortResource,
		sdnzone.NewVLANResource,
		sdnzone.NewVLANShortResource,
		sdnzone.NewVXLANResource,
		sdnzone.NewVXLANShortResource,
		sdnfabric.NewOpenFabricResource,
		sdnfabric.NewOpenFabricShortResource,
		sdnfabric.NewOSPFResource,
		sdnfabric.NewOSPFShortResource,
		sdnfabricnode.NewOpenFabricResource,
		sdnfabricnode.NewOpenFabricShortResource,
		sdnfabricnode.NewOSPFResource,
		sdnfabricnode.NewOSPFShortResource,
		sdncontroller.NewBGPResource,     // proxmox_sdn_controller_bgp
		sdncontroller.NewEVPNResource,    // proxmox_sdn_controller_evpn
		storage.NewCephFSStorageResource, // proxmox_storage_cephfs
		storage.NewCIFSStorageResource,
		storage.NewCIFSStorageShortResource,
		storage.NewDirectoryStorageResource,
		storage.NewDirectoryStorageShortResource,
		storage.NewLVMPoolStorageResource,
		storage.NewLVMPoolStorageShortResource,
		storage.NewLVMThinPoolStorageResource,
		storage.NewLVMThinPoolStorageShortResource,
		storage.NewNFSStorageResource,
		storage.NewNFSStorageShortResource,
		storage.NewProxmoxBackupServerStorageResource,
		storage.NewProxmoxBackupServerStorageShortResource,
		storage.NewRBDStorageResource,
		storage.NewZFSPoolStorageResource,
		storage.NewZFSPoolStorageShortResource,
		vm.NewResource,
		vm.NewShortResource,
		replication.NewResource,
		replication.NewShortResource,
	}
}

func (p *proxmoxProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewVersionDataSource,
		NewShortVersionDataSource,
		acme.NewACMEAccountDataSource,
		acme.NewACMEAccountShortDataSource, // proxmox_acme_account
		acme.NewACMEAccountsDataSource,
		acme.NewACMEAccountsShortDataSource, // proxmox_acme_accounts
		acme.NewACMEPluginDataSource,
		acme.NewACMEPluginShortDataSource, // proxmox_acme_plugin
		acme.NewACMEPluginsDataSource,
		acme.NewACMEPluginsShortDataSource, // proxmox_acme_plugins
		apt.NewRepositoryDataSource,
		apt.NewShortRepositoryDataSource,
		apt.NewStandardRepositoryDataSource,
		apt.NewShortStandardRepositoryDataSource,
		backup.NewDataSource,
		cephstatus.NewDataSource, // proxmox_ceph_status
		datastores.NewDataSource,
		datastores.NewShortDataSource,
		firewall.NewSecurityGroupsDataSource, // proxmox_cluster_firewall_security_groups
		nodeconfig.NewNodeConfigDataSource,
		nodeHardware.NewPCIDataSource,
		ha.NewHAGroupDataSource,
		ha.NewHAGroupShortDataSource, // proxmox_hagroup
		ha.NewHAGroupsDataSource,
		ha.NewHAGroupsShortDataSource, // proxmox_hagroups
		ha.NewHAResourceDataSource,
		ha.NewHAResourceShortDataSource, // proxmox_haresource
		ha.NewHAResourcesDataSource,
		ha.NewHAResourcesShortDataSource, // proxmox_haresources
		hardwaremapping.NewDataSource,
		hardwaremapping.NewDataSourceShort, // proxmox_hardware_mappings
		hardwaremapping.NewDirDataSource,
		hardwaremapping.NewDirDataSourceShort, // proxmox_hardware_mapping_dir
		hardwaremapping.NewPCIDataSource,
		hardwaremapping.NewPCIDataSourceShort, // proxmox_hardware_mapping_pci
		hardwaremapping.NewUSBDataSource,
		hardwaremapping.NewUSBDataSourceShort, // proxmox_hardware_mapping_usb
		metrics.NewMetricsServerDatasource,
		metrics.NewMetricsServerShortDatasource,
		file.NewFileDataSource,
		file.NewShortFileDataSource,
		file.NewListDataSource,
		sdnsubnet.NewDataSource,
		sdnsubnet.NewShortDataSource,
		sdnvnet.NewDataSource,
		sdnvnet.NewShortDataSource,
		sdnvnet.NewVNetsDataSource,
		sdnvnet.NewShortVNetsDataSource,
		sdnzone.NewEVPNDataSource,
		sdnzone.NewEVPNShortDataSource,
		sdnzone.NewQinQDataSource,
		sdnzone.NewQinQShortDataSource,
		sdnzone.NewSimpleDataSource,
		sdnzone.NewSimpleShortDataSource,
		sdnzone.NewVLANDataSource,
		sdnzone.NewVLANShortDataSource,
		sdnzone.NewVXLANDataSource,
		sdnzone.NewVXLANShortDataSource,
		sdnzone.NewZonesDataSource,
		sdnzone.NewZonesShortDataSource,
		sdnfabric.NewOpenFabricDataSource,
		sdnfabric.NewOpenFabricShortDataSource,
		sdnfabric.NewOSPFDataSource,
		sdnfabric.NewOSPFShortDataSource,
		sdnfabricnode.NewOpenFabricDataSource,
		sdnfabricnode.NewOpenFabricShortDataSource,
		sdnfabricnode.NewOSPFDataSource,
		sdnfabricnode.NewOSPFShortDataSource,
		sdncontroller.NewBGPControllerDataSource,  // proxmox_sdn_controller_bgp
		sdncontroller.NewEVPNControllerDataSource, // proxmox_sdn_controller_evpn
		vm.NewDataSource,
		vm.NewShortDataSource,
		replication.NewDataSource,
		replication.NewShortDataSource,
		replication.NewReplicationsDataSource,
		replication.NewReplicationsShortDataSource,
	}
}

type apiResolver struct {
	c api.Client
}

func (r *apiResolver) Resolve(ctx context.Context, nodeName string) (ssh.ProxmoxNode, error) {
	nc := &proxmoxnodes.Client{Client: r.c, NodeName: nodeName}

	networkDevices, err := nc.ListNetworkInterfaces(ctx)
	if err != nil {
		return ssh.ProxmoxNode{}, fmt.Errorf("failed to list network devices of node %q: %w", nc.NodeName, err)
	}

	nodeAddress := ""

	// try IPv4 address on the interface with IPv4 gateway
	tflog.Debug(ctx, "Attempting to find interfaces with both a static IPV4 address and gateway.")

	for _, d := range networkDevices {
		if d.Gateway != nil && d.Address != nil {
			nodeAddress = *d.Address
			break
		}
	}

	if nodeAddress == "" {
		// fallback 1: try IPv6 address on the interface with IPv6 gateway
		tflog.Debug(ctx, "Attempting to find interfaces with both a static IPV6 address and gateway.")

		for _, d := range networkDevices {
			if d.Gateway6 != nil && d.Address6 != nil {
				nodeAddress = *d.Address6
				break
			}
		}
	}

	if nodeAddress == "" {
		// fallback 2: use first interface with any IPv4 address
		tflog.Debug(ctx, "Attempting to find interfaces with at least a static IPV4 address.")

		for _, d := range networkDevices {
			if d.Address != nil {
				nodeAddress = *d.Address
				break
			}
		}
	}

	if nodeAddress == "" {
		// fallback 3: do a good old DNS lookup
		tflog.Debug(ctx, fmt.Sprintf("Attempting a DNS lookup of node %q.", nc.NodeName))

		resolver := &net.Resolver{}

		ips, err := resolver.LookupIPAddr(ctx, nodeName)
		if err == nil {
			for _, ip := range ips {
				if ipv4 := ip.IP.To4(); ipv4 != nil {
					nodeAddress = ipv4.String()
					break
				}
			}
		} else {
			tflog.Debug(ctx, fmt.Sprintf("Failed to do a DNS lookup of the node: %s", err.Error()))
		}
	}

	if nodeAddress == "" {
		return ssh.ProxmoxNode{}, fmt.Errorf("failed to determine the IP address of node \"%s\"", nc.NodeName)
	}

	nodeAddressParts := strings.Split(nodeAddress, "/")
	node := ssh.ProxmoxNode{Address: nodeAddressParts[0], Port: 22}

	return node, nil
}

var _ ssh.NodeResolver = (*dnsResolver)(nil)

type dnsResolver struct{}

func (r *dnsResolver) Resolve(ctx context.Context, nodeName string) (ssh.ProxmoxNode, error) {
	tflog.Debug(ctx, fmt.Sprintf("Resolving node %q address via DNS lookup", nodeName))

	resolver := &net.Resolver{}

	ips, err := resolver.LookupIPAddr(ctx, nodeName)
	if err != nil {
		return ssh.ProxmoxNode{}, fmt.Errorf("failed to resolve node %q via DNS: %w", nodeName, err)
	}

	// Prefer IPv4, fall back to IPv6
	for _, ip := range ips {
		if ipv4 := ip.IP.To4(); ipv4 != nil {
			return ssh.ProxmoxNode{Address: ipv4.String(), Port: 22}, nil
		}
	}

	if len(ips) > 0 {
		return ssh.ProxmoxNode{Address: ips[0].IP.String(), Port: 22}, nil
	}

	return ssh.ProxmoxNode{}, fmt.Errorf("DNS lookup for node %q returned no addresses", nodeName)
}

type resolverWithOverrides struct {
	inner     ssh.NodeResolver
	overrides map[string]ssh.ProxmoxNode
}

func (r *resolverWithOverrides) Resolve(ctx context.Context, nodeName string) (ssh.ProxmoxNode, error) {
	if node, ok := r.overrides[nodeName]; ok {
		return node, nil
	}

	return r.inner.Resolve(ctx, nodeName)
}
