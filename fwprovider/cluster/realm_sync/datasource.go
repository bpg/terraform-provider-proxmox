/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package realm_sync

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/bpg/terraform-provider-proxmox/fwprovider/config"
	"github.com/bpg/terraform-provider-proxmox/proxmox/cluster/realm_sync"
)

var (
	_ datasource.DataSource              = &realmSyncJobsDataSource{}
	_ datasource.DataSourceWithConfigure = &realmSyncJobsDataSource{}
)

type realmSyncJobsDataSource struct {
	client *realm_sync.Client
}

// realmSyncJobsDataSourceModel is the top-level model for the realm sync jobs data source.
type realmSyncJobsDataSourceModel struct {
	ID   types.String                 `tfsdk:"id"`
	Jobs []realmSyncJobDataSourceItem `tfsdk:"jobs"`
}

// NewDataSource creates a new realm sync jobs data source.
func NewDataSource() datasource.DataSource {
	return &realmSyncJobsDataSource{}
}

func (d *realmSyncJobsDataSource) Metadata(
	_ context.Context,
	_ datasource.MetadataRequest,
	resp *datasource.MetadataResponse,
) {
	resp.TypeName = "proxmox_realm_sync_jobs"
}

func (d *realmSyncJobsDataSource) Configure(
	_ context.Context,
	req datasource.ConfigureRequest,
	resp *datasource.ConfigureResponse,
) {
	if req.ProviderData == nil {
		return
	}

	cfg, ok := req.ProviderData.(config.DataSource)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected DataSource Configure Type",
			fmt.Sprintf("Expected config.DataSource, got: %T", req.ProviderData),
		)

		return
	}

	d.client = cfg.Client.Cluster().RealmSyncJobs()
}

func (d *realmSyncJobsDataSource) Schema(
	_ context.Context,
	_ datasource.SchemaRequest,
	resp *datasource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		Description: "Retrieves the list of cluster-wide realm sync jobs.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Unique identifier for this data source.",
				Computed:    true,
			},
			"jobs": schema.ListNestedAttribute{
				Description: "List of realm sync jobs.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Description: "Unique identifier of the realm sync job.",
							Computed:    true,
						},
						"realm": schema.StringAttribute{
							Description: "The authentication realm synchronized by the job.",
							Computed:    true,
						},
						"schedule": schema.StringAttribute{
							Description: "The sync schedule in systemd calendar event format.",
							Computed:    true,
						},
						"scope": schema.StringAttribute{
							Description: "What is synchronized.",
							Computed:    true,
						},
						"remove_vanished": schema.StringAttribute{
							Description: "What is removed when a user or group vanishes during a sync.",
							Computed:    true,
						},
						"enable_new": schema.BoolAttribute{
							Description: "Whether newly synced users are enabled immediately.",
							Computed:    true,
						},
						"enabled": schema.BoolAttribute{
							Description: "Whether the realm sync job is enabled.",
							Computed:    true,
						},
						"comment": schema.StringAttribute{
							Description: "Description of the realm sync job.",
							Computed:    true,
						},
						"last_run": schema.Int64Attribute{
							Description: "Timestamp of the last job execution, in seconds since the UNIX epoch.",
							Computed:    true,
						},
						"next_run": schema.Int64Attribute{
							Description: "Timestamp of the next planned job execution, in seconds since the UNIX epoch.",
							Computed:    true,
						},
					},
				},
			},
		},
	}
}

func (d *realmSyncJobsDataSource) Read(
	ctx context.Context,
	_ datasource.ReadRequest,
	resp *datasource.ReadResponse,
) {
	jobs, err := d.client.List(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to Read Realm Sync Jobs", err.Error())

		return
	}

	var state realmSyncJobsDataSourceModel

	state.ID = types.StringValue("realm_sync_jobs")
	state.Jobs = make([]realmSyncJobDataSourceItem, len(jobs))

	for i, job := range jobs {
		state.Jobs[i].fromAPI(job)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
