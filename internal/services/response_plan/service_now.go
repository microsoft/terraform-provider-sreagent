// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package response_plan

import (
	"context"
	"regexp"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

const (
	serviceNowPlatform = "ServiceNow"

	maxServiceNowAssignmentGroups      = 20
	maxServiceNowAssignmentGroupLength = 256
	maxServiceNowCustomFields          = 20
	maxServiceNowCustomFieldNameLength = 80
	maxServiceNowCustomFieldLength     = 512

	// serviceNowNoImpactedService is the value the server stores in impactedService
	// when ServiceNow filters are set without an impacted service.
	serviceNowNoImpactedService = "00000000000000000000000000000000"
)

var (
	serviceNowCustomFieldNamePattern = regexp.MustCompile(`^u_[A-Za-z0-9_]+$`)
	noSurroundingWhitespacePattern   = regexp.MustCompile(`(?s)^\S(.*\S)?$`)
)

type serviceNowModel struct {
	AssignmentGroups  types.Set    `tfsdk:"assignment_groups"`
	State             types.String `tfsdk:"state"`
	Category          types.String `tfsdk:"category"`
	Subcategory       types.String `tfsdk:"subcategory"`
	ConfigurationItem types.String `tfsdk:"configuration_item"`
	CallerID          types.String `tfsdk:"caller_id"`
	Location          types.String `tfsdk:"location"`
	Impact            types.String `tfsdk:"impact"`
	Urgency           types.String `tfsdk:"urgency"`
	Severity          types.String `tfsdk:"severity"`
	CustomFields      types.Map    `tfsdk:"custom_fields"`
}

var serviceNowAttrTypes = map[string]attr.Type{
	"assignment_groups":  types.SetType{ElemType: types.StringType},
	"state":              types.StringType,
	"category":           types.StringType,
	"subcategory":        types.StringType,
	"configuration_item": types.StringType,
	"caller_id":          types.StringType,
	"location":           types.StringType,
	"impact":             types.StringType,
	"urgency":            types.StringType,
	"severity":           types.StringType,
	"custom_fields":      types.MapType{ElemType: types.StringType},
}

const serviceNowDescription = "ServiceNow incident filters. An incident must match every filter that is set."

var serviceNowStringDescriptions = map[string]string{
	"state":              "ServiceNow incident state value (`state`), for example `1` for New.",
	"category":           "ServiceNow category value (`category`), for example `network`.",
	"subcategory":        "ServiceNow subcategory value (`subcategory`), for example `dns`.",
	"configuration_item": "ServiceNow configuration item (`cmdb_ci`), as a `sys_id` or a display name.",
	"caller_id":          "ServiceNow caller (`caller_id`), as a `sys_id` or a display name.",
	"location":           "ServiceNow location (`location`), as a `sys_id` or a display name.",
	"impact":             "ServiceNow impact value (`impact`), for example `1` for High.",
	"urgency":            "ServiceNow urgency value (`urgency`), for example `1` for High.",
	"severity":           "ServiceNow severity value (`severity`), for example `1` for High.",
}

func noSurroundingWhitespace() validator.String {
	return stringvalidator.RegexMatches(noSurroundingWhitespacePattern, "must not be blank or start or end with whitespace")
}

func serviceNowResourceAttribute() rschema.SingleNestedAttribute {
	attributes := map[string]rschema.Attribute{
		"assignment_groups": rschema.SetAttribute{
			ElementType:         types.StringType,
			Optional:            true,
			MarkdownDescription: "Assignment groups to match, up to 20. Use a `sys_id` for every group or a display name for every group. Conflicts with `impacted_service`.",
			Validators: []validator.Set{
				setvalidator.SizeBetween(1, maxServiceNowAssignmentGroups),
				setvalidator.ValueStringsAre(
					noSurroundingWhitespace(),
					stringvalidator.UTF8LengthAtMost(maxServiceNowAssignmentGroupLength),
				),
			},
		},
		"custom_fields": rschema.MapAttribute{
			ElementType:         types.StringType,
			Optional:            true,
			MarkdownDescription: "Custom incident fields to match, up to 20. Each key is a ServiceNow column name that starts with `u_`, and each value is the exact value to match.",
			Validators: []validator.Map{
				mapvalidator.SizeBetween(1, maxServiceNowCustomFields),
				mapvalidator.KeysAre(
					stringvalidator.RegexMatches(serviceNowCustomFieldNamePattern, "must start with `u_` and contain only letters, digits, and underscores"),
					stringvalidator.LengthAtMost(maxServiceNowCustomFieldNameLength),
				),
				mapvalidator.ValueStringsAre(
					noSurroundingWhitespace(),
					stringvalidator.UTF8LengthAtMost(maxServiceNowCustomFieldLength),
				),
				validators.NonNullMapValues(),
			},
		},
	}
	for name, description := range serviceNowStringDescriptions {
		attributes[name] = rschema.StringAttribute{
			Optional:            true,
			MarkdownDescription: description,
			Validators:          []validator.String{validators.NonBlankString()},
		}
	}
	return rschema.SingleNestedAttribute{
		Optional:            true,
		MarkdownDescription: serviceNowDescription + " Valid only when `incident_platform` is `ServiceNow`. Set at least one filter.",
		Attributes:          attributes,
	}
}

func serviceNowDataSourceAttribute() dschema.SingleNestedAttribute {
	attributes := map[string]dschema.Attribute{
		"assignment_groups": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Assignment groups matched by this response plan.",
		},
		"custom_fields": dschema.MapAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Custom incident fields matched by this response plan, keyed by column name.",
		},
	}
	for name, description := range serviceNowStringDescriptions {
		attributes[name] = dschema.StringAttribute{Computed: true, MarkdownDescription: description}
	}
	return dschema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: serviceNowDescription + " Null when no ServiceNow filter is set.",
		Attributes:          attributes,
	}
}

// decodeServiceNow returns nil when the object is null or unknown.
func decodeServiceNow(ctx context.Context, value types.Object) (*serviceNowModel, diag.Diagnostics) {
	if value.IsNull() || value.IsUnknown() {
		return nil, nil
	}
	var model serviceNowModel
	diags := value.As(ctx, &model, basetypes.ObjectAsOptions{})
	return &model, diags
}

func applyServiceNow(ctx context.Context, value types.Object, props *client.ResponsePlanProperties) diag.Diagnostics {
	model, diags := decodeServiceNow(ctx, value)
	if model == nil || diags.HasError() {
		return diags
	}

	groups, d := tfconv.StringSetToSorted(ctx, model.AssignmentGroups)
	diags.Append(d...)
	fields := map[string]string{}
	if !model.CustomFields.IsNull() && !model.CustomFields.IsUnknown() {
		diags.Append(model.CustomFields.ElementsAs(ctx, &fields, false)...)
	}
	if diags.HasError() {
		return diags
	}

	props.AssignmentGroups = tfconv.NilIfEmpty(groups)
	props.State = tfconv.OptionalStringPtr(model.State)
	props.Category = tfconv.OptionalStringPtr(model.Category)
	props.Subcategory = tfconv.OptionalStringPtr(model.Subcategory)
	props.ConfigurationItem = tfconv.OptionalStringPtr(model.ConfigurationItem)
	props.CallerID = tfconv.OptionalStringPtr(model.CallerID)
	props.Location = tfconv.OptionalStringPtr(model.Location)
	props.Impact = tfconv.OptionalStringPtr(model.Impact)
	props.Urgency = tfconv.OptionalStringPtr(model.Urgency)
	props.Severity = tfconv.OptionalStringPtr(model.Severity)
	for name, fieldValue := range fields {
		props.CustomFields = append(props.CustomFields, client.ServiceNowCustomField{Field: name, Value: fieldValue})
	}
	sort.Slice(props.CustomFields, func(i, j int) bool { return props.CustomFields[i].Field < props.CustomFields[j].Field })
	return diags
}

func serviceNowFromAPI(ctx context.Context, props client.ResponsePlanProperties) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	null := types.ObjectNull(serviceNowAttrTypes)

	model := serviceNowModel{
		AssignmentGroups:  types.SetNull(types.StringType),
		State:             tfconv.NormalizeOptionalString(props.State),
		Category:          tfconv.NormalizeOptionalString(props.Category),
		Subcategory:       tfconv.NormalizeOptionalString(props.Subcategory),
		ConfigurationItem: tfconv.NormalizeOptionalString(props.ConfigurationItem),
		CallerID:          tfconv.NormalizeOptionalString(props.CallerID),
		Location:          tfconv.NormalizeOptionalString(props.Location),
		Impact:            tfconv.NormalizeOptionalString(props.Impact),
		Urgency:           tfconv.NormalizeOptionalString(props.Urgency),
		Severity:          tfconv.NormalizeOptionalString(props.Severity),
		CustomFields:      types.MapNull(types.StringType),
	}
	if len(props.AssignmentGroups) > 0 {
		groups, d := types.SetValueFrom(ctx, types.StringType, props.AssignmentGroups)
		diags.Append(d...)
		model.AssignmentGroups = groups
	}
	if len(props.CustomFields) > 0 {
		values := make(map[string]string, len(props.CustomFields))
		for _, field := range props.CustomFields {
			values[field.Field] = field.Value
		}
		fields, d := types.MapValueFrom(ctx, types.StringType, values)
		diags.Append(d...)
		model.CustomFields = fields
	}
	if diags.HasError() {
		return null, diags
	}

	object, d := types.ObjectValueFrom(ctx, serviceNowAttrTypes, model)
	diags.Append(d...)
	if diags.HasError() {
		return null, diags
	}
	for _, value := range object.Attributes() {
		if !value.IsNull() {
			return object, diags
		}
	}
	return null, diags
}

// configuredImpactedService hides the impactedService value that the server
// derives from ServiceNow filters, so it never shows up as drift.
func configuredImpactedService(props client.ResponsePlanProperties) types.String {
	if props.IncidentPlatform == serviceNowPlatform {
		derived := props.ImpactedService != nil && *props.ImpactedService == serviceNowNoImpactedService
		if len(props.AssignmentGroups) > 0 || derived {
			return types.StringNull()
		}
	}
	return tfconv.NormalizeOptionalString(props.ImpactedService)
}

func validateServiceNowConfig(ctx context.Context, config ResponsePlanResourceModel) diag.Diagnostics {
	serviceNow, diags := decodeServiceNow(ctx, config.ServiceNow)
	if serviceNow == nil || diags.HasError() {
		return diags
	}
	if !config.IncidentPlatform.IsNull() && !config.IncidentPlatform.IsUnknown() && config.IncidentPlatform.ValueString() != serviceNowPlatform {
		diags.AddAttributeError(
			path.Root("service_now"),
			"Unsupported ServiceNow Filter Attribute",
			`Attribute "service_now" is only valid when "incident_platform" is "ServiceNow".`,
		)
	}
	hasFilter := false
	for _, value := range config.ServiceNow.Attributes() {
		hasFilter = hasFilter || !value.IsNull()
	}
	if !hasFilter {
		diags.AddAttributeError(
			path.Root("service_now"),
			"Missing ServiceNow Filter",
			`Set at least one filter in "service_now", or remove the attribute.`,
		)
	}
	if !serviceNow.AssignmentGroups.IsNull() && !serviceNow.AssignmentGroups.IsUnknown() &&
		!config.ImpactedService.IsNull() && !config.ImpactedService.IsUnknown() {
		diags.AddAttributeError(
			path.Root("impacted_service"),
			"Conflicting ServiceNow Filters",
			`Attributes "impacted_service" and "service_now.assignment_groups" cannot both be set, because the server replaces "impacted_service" with the first assignment group.`,
		)
	}
	return diags
}
