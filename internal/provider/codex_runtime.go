package provider

import (
	"context"
	"net"
	"regexp"
	"slices"
	"strings"

	"github.com/caltra-dev/terraform-provider-caltra/internal/caltra"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

var (
	_ resource.Resource                   = (*codexResource)(nil)
	_ resource.ResourceWithConfigure      = (*codexResource)(nil)
	_ resource.ResourceWithImportState    = (*codexResource)(nil)
	_ resource.ResourceWithValidateConfig = (*codexResource)(nil)
)

// A workspace and owner are immutable. Updates replace the runtime configuration
// without reconfiguring sessions that already captured their own settings.
type codexResource struct{ resourceClient }

type codexModel struct {
	ID                      types.String `tfsdk:"id"`
	WorkspaceID             types.String `tfsdk:"workspace_id"`
	PrincipalID             types.String `tfsdk:"principal_id"`
	Name                    types.String `tfsdk:"name"`
	Instructions            types.String `tfsdk:"instructions"`
	AutoNameSessions        types.Bool   `tfsdk:"auto_name_sessions"`
	Model                   types.String `tfsdk:"model"`
	ReasoningEffort         types.String `tfsdk:"reasoning_effort"`
	WebSearch               types.String `tfsdk:"web_search"`
	SubagentsEnabled        types.Bool   `tfsdk:"subagents_enabled"`
	MaxConcurrentSubagents  types.Int64  `tfsdk:"max_concurrent_subagents"`
	ProgrammaticToolCalling types.Bool   `tfsdk:"programmatic_tool_calling"`
	Environment             types.Object `tfsdk:"environment"`
}

type environmentModel struct {
	Size        types.String `tfsdk:"size"`
	ComputerUse types.Bool   `tfsdk:"computer_use"`
	Network     types.Object `tfsdk:"network"`
}
type networkModel struct {
	Access         types.String `tfsdk:"access"`
	AllowedDomains types.Set    `tfsdk:"allowed_domains"`
}

var networkTypes = map[string]attr.Type{"access": types.StringType, "allowed_domains": types.SetType{ElemType: types.StringType}}
var environmentTypes = map[string]attr.Type{"size": types.StringType, "computer_use": types.BoolType, "network": types.ObjectType{AttrTypes: networkTypes}}

func (r *codexResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_codex_runtime"
}

func (r *codexResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	owner := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Required: true, Description: description, Validators: []validator.String{uuidValidator{}}, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}}
	}
	flag := func(value bool, description string) schema.BoolAttribute {
		return schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(value), Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Manage an OpenAI Codex runtime for an existing workspace principal. New settings apply to new sessions.",
		Attributes: map[string]schema.Attribute{
			"id":                        schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"workspace_id":              owner("Caltra workspace UUID."),
			"principal_id":              owner("Workspace tenant principal UUID of an active user or agent identity."),
			"name":                      schema.StringAttribute{Required: true},
			"instructions":              schema.StringAttribute{Optional: true, Description: "Main instruction override. Omit to inherit the identity instructions."},
			"auto_name_sessions":        flag(false, "Generate session titles automatically."),
			"model":                     schema.StringAttribute{Required: true, Description: "Model from the deployment's OpenAI Agents catalog."},
			"reasoning_effort":          schema.StringAttribute{Optional: true},
			"web_search":                schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("disabled"), Description: "disabled, cached, or live."},
			"subagents_enabled":         flag(false, "Allow the agent to delegate work."),
			"max_concurrent_subagents":  schema.Int64Attribute{Optional: true, Description: "Concurrency limit when subagents are enabled."},
			"programmatic_tool_calling": flag(true, "Enable programmatic tool calling."),
		},
		Blocks: map[string]schema.Block{
			"environment": schema.SingleNestedBlock{
				Description: "Optional OpenAI-hosted sandbox. Omit for no sandbox.",
				Attributes: map[string]schema.Attribute{
					"size":         schema.StringAttribute{Optional: true, Description: "small, medium, or large."},
					"computer_use": flag(false, "Enable desktop tools. A network allowlist never grants website approval."),
				},
				Blocks: map[string]schema.Block{
					"network": schema.SingleNestedBlock{
						Description: "Outbound network policy. Omission blocks outbound access.",
						Attributes: map[string]schema.Attribute{
							"access":          schema.StringAttribute{Optional: true, Description: "disabled, restricted, or enabled."},
							"allowed_domains": schema.SetAttribute{Optional: true, Computed: true, ElementType: types.StringType, Default: setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})), Description: "For restricted access only, 1–100 exact lowercase DNS hostnames."},
						},
					},
				},
			},
		},
	}
}

var domainPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func (r *codexResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m codexModel
	d := &resp.Diagnostics
	d.Append(req.Config.Get(ctx, &m)...)
	if d.HasError() {
		return
	}
	choice := func(v types.String, values ...string) {
		if !v.IsUnknown() && !v.IsNull() && !slices.Contains(values, v.ValueString()) {
			d.AddError("Invalid Codex option", "Choose one of "+strings.Join(values, ", ")+".")
		}
	}
	choice(m.WebSearch, "disabled", "cached", "live")
	choice(m.ReasoningEffort, "none", "minimal", "low", "medium", "high", "xhigh", "max")
	if !m.MaxConcurrentSubagents.IsNull() && !m.MaxConcurrentSubagents.IsUnknown() {
		n := m.MaxConcurrentSubagents.ValueInt64()
		if n < 1 || n > 4294967295 || (!m.SubagentsEnabled.IsUnknown() && !m.SubagentsEnabled.ValueBool()) {
			d.AddError("Invalid subagent limit", "Enable subagents and choose a limit between 1 and 4294967295.")
		}
	}
	if m.Environment.IsUnknown() || m.Environment.IsNull() {
		return
	}
	var env environmentModel
	d.Append(m.Environment.As(ctx, &env, objectOptions)...)
	if d.HasError() {
		return
	}
	if env.Size.IsNull() {
		d.AddError("Sandbox size required", "Set size inside environment.")
	}
	choice(env.Size, "small", "medium", "large")
	if env.Network.IsUnknown() {
		return
	}
	var network networkModel
	if !env.Network.IsNull() {
		d.Append(env.Network.As(ctx, &network, objectOptions)...)
	}
	if d.HasError() || network.Access.IsUnknown() {
		return
	}
	if !env.Network.IsNull() && network.Access.IsNull() {
		d.AddError("Network access required", "Set access inside network.")
	}
	choice(network.Access, "disabled", "restricted", "enabled")
	if env.ComputerUse.ValueBool() && (network.Access.IsNull() || network.Access.ValueString() == "disabled") {
		d.AddError("Computer use needs network access", "Configure a restricted or enabled network.")
	}
	if network.AllowedDomains.IsUnknown() {
		return
	}
	domains := network.AllowedDomains.Elements()
	if (network.Access.ValueString() == "restricted") != (len(domains) > 0) || len(domains) > 100 {
		d.AddError("Invalid network allowlist", "Provide 1–100 domains for restricted access. Omit domains for other modes.")
	}
	for _, v := range domains {
		if v.IsUnknown() {
			continue
		}
		host := v.(types.String).ValueString()
		if len(host) > 253 || !domainPattern.MatchString(host) || net.ParseIP(host) != nil {
			d.AddError("Invalid allowed domain", "Use exact lowercase DNS hostnames without wildcards, protocols, paths, or ports.")
		}
	}
}

var objectOptions = basetypes.ObjectAsOptions{}

func (m codexModel) settings(ctx context.Context, d *diag.Diagnostics) caltra.CodexSettings {
	result := caltra.CodexSettings{
		WorkspaceID: m.WorkspaceID.ValueString(), PrincipalID: m.PrincipalID.ValueString(), Name: m.Name.ValueString(),
		Instructions: m.Instructions.ValueStringPointer(), AutoNameSessions: m.AutoNameSessions.ValueBool(),
		Model: m.Model.ValueString(), ReasoningEffort: m.ReasoningEffort.ValueStringPointer(), WebSearch: m.WebSearch.ValueString(),
		SubagentsEnabled: m.SubagentsEnabled.ValueBool(), MaxConcurrentSubagents: m.MaxConcurrentSubagents.ValueInt64Pointer(),
		ProgrammaticToolCalling: m.ProgrammaticToolCalling.ValueBool(),
	}
	if !m.Environment.IsNull() {
		var env environmentModel
		d.Append(m.Environment.As(ctx, &env, objectOptions)...)
		network := caltra.CodexNetwork{Access: "disabled", AllowedDomains: []string{}}
		if !env.Network.IsNull() {
			var n networkModel
			d.Append(env.Network.As(ctx, &n, objectOptions)...)
			network.Access = n.Access.ValueString()
			d.Append(n.AllowedDomains.ElementsAs(ctx, &network.AllowedDomains, false)...)
			slices.Sort(network.AllowedDomains)
		}
		result.Environment = &caltra.CodexEnvironment{Size: env.Size.ValueString(), ComputerUse: env.ComputerUse.ValueBool(), Network: network}
	}
	return result
}

// Preserve an omitted network block only when it means exactly the server's
// disabled policy. An out-of-band change to access must still appear in a plan.
func (m codexModel) state(ctx context.Context, remote caltra.CodexRuntime, d *diag.Diagnostics) codexModel {
	result := codexModel{
		ID: types.StringValue(remote.ID), WorkspaceID: types.StringValue(remote.WorkspaceID), PrincipalID: types.StringValue(remote.PrincipalID),
		Name: types.StringValue(remote.Name), Instructions: types.StringPointerValue(remote.Instructions), AutoNameSessions: types.BoolValue(remote.AutoNameSessions),
		Model: types.StringValue(remote.Model), ReasoningEffort: types.StringPointerValue(remote.ReasoningEffort), WebSearch: types.StringValue(remote.WebSearch),
		SubagentsEnabled: types.BoolValue(remote.SubagentsEnabled), MaxConcurrentSubagents: types.Int64PointerValue(remote.MaxConcurrentSubagents),
		ProgrammaticToolCalling: types.BoolValue(remote.ProgrammaticToolCalling), Environment: types.ObjectNull(environmentTypes),
	}
	if env := remote.Environment; env != nil {
		var prior environmentModel
		if !m.Environment.IsNull() && !m.Environment.IsUnknown() {
			d.Append(m.Environment.As(ctx, &prior, objectOptions)...)
		}
		network := types.ObjectNull(networkTypes)
		if !prior.Network.IsNull() || env.Network.Access != "disabled" || len(env.Network.AllowedDomains) > 0 {
			domains, diags := types.SetValueFrom(ctx, types.StringType, env.Network.AllowedDomains)
			d.Append(diags...)
			n, diags := types.ObjectValueFrom(ctx, networkTypes, networkModel{Access: types.StringValue(env.Network.Access), AllowedDomains: domains})
			d.Append(diags...)
			network = n
		}
		obj, diags := types.ObjectValueFrom(ctx, environmentTypes, environmentModel{Size: types.StringValue(env.Size), ComputerUse: types.BoolValue(env.ComputerUse), Network: network})
		d.Append(diags...)
		result.Environment = obj
	}
	return result
}

func (r *codexResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.save(ctx, req.Plan, "", &resp.State, &resp.Diagnostics)
}
func (r *codexResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var prior codexModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if !resp.Diagnostics.HasError() {
		r.save(ctx, req.Plan, prior.ID.ValueString(), &resp.State, &resp.Diagnostics)
	}
}
func (r *codexResource) save(ctx context.Context, plan tfsdk.Plan, id string, state *tfsdk.State, d *diag.Diagnostics) {
	var m codexModel
	d.Append(plan.Get(ctx, &m)...)
	if d.HasError() {
		return
	}
	settings := m.settings(ctx, d)
	if d.HasError() {
		return
	}
	var saved caltra.CodexRuntime
	var err error
	if id == "" {
		saved, err = r.client.CreateCodexRuntime(ctx, settings)
	} else {
		saved, err = r.client.UpdateCodexRuntime(ctx, id, settings)
	}
	if err != nil {
		d.AddError("Could not save the Codex runtime", err.Error())
		return
	}
	r.store(ctx, m, id, saved, state, d)
}

func (r *codexResource) store(ctx context.Context, prior codexModel, id string, remote caltra.CodexRuntime, state *tfsdk.State, d *diag.Diagnostics) {
	if !validUUID(remote.ID) || (id != "" && remote.ID != id) || !validUUID(remote.WorkspaceID) || !validUUID(remote.PrincipalID) || remote.Model == "" {
		d.AddError("Invalid Codex runtime response", "Caltra returned an incomplete or mismatched runtime.")
		return
	}
	updated := prior.state(ctx, remote, d)
	if !d.HasError() {
		d.Append(state.Set(ctx, updated)...)
	}
}
func (r *codexResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior codexModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := prior.ID.ValueString()
	remote, err := r.client.CodexRuntime(ctx, id)
	if caltra.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read the Codex runtime", err.Error())
		return
	}
	r.store(ctx, prior, id, remote, &resp.State, &resp.Diagnostics)
}
func (r *codexResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var prior codexModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteCodexRuntime(ctx, prior.ID.ValueString()); err != nil && !caltra.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not delete the Codex runtime", err.Error())
	}
}
func (r *codexResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !validUUID(req.ID) {
		resp.Diagnostics.AddError("Invalid Codex runtime import ID", "Provide the runtime UUID.")
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
