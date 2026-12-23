package graph

import (
	"regexp"
	"strings"
	"testing"
	"text/template"

	"github.com/DIMO-Network/model-garage/pkg/vss"
	"github.com/DIMO-Network/server-garage/pkg/mcpserver"
	"github.com/DIMO-Network/telemetry-api/internal/graph/model"
	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
	"github.com/vektah/gqlparser/v2/validator"
)

func TestOverrideMCPTools_PatchesBothTools(t *testing.T) {
	out, err := OverrideMCPTools(MCPTools)
	require.NoError(t, err)
	require.Len(t, out, len(MCPTools))

	for _, name := range []string{"telemetry_get_signals_time_series", "telemetry_get_latest_signals"} {
		tool := findTool(t, out, name)
		require.Contains(t, tool.Query, mcpserver.SelectionPlaceholder, "%s query must contain selection placeholder", name)
		require.NotEmpty(t, tool.SelectionTemplate, "%s must have a selection template", name)
		last := tool.Args[len(tool.Args)-1]
		require.True(t, last.ToolOnly, "%s appended arg must be ToolOnly", name)
		require.True(t, last.Required, "%s appended arg must be required", name)
	}
}

func TestOverrideMCPTools_DoesNotMutateInput(t *testing.T) {
	_, err := OverrideMCPTools(MCPTools)
	require.NoError(t, err)

	for _, name := range []string{"telemetry_get_signals_time_series", "telemetry_get_latest_signals"} {
		orig := findTool(t, MCPTools, name)
		require.NotContains(t, orig.Query, mcpserver.SelectionPlaceholder, "generated %s must be untouched", name)
		require.Empty(t, orig.SelectionTemplate)
		for _, a := range orig.Args {
			require.False(t, a.ToolOnly)
		}
	}
}

func TestOverrideMCPTools_ErrorsWhenToolMissing(t *testing.T) {
	var trimmed []mcpserver.ToolDefinition
	for _, tool := range MCPTools {
		if tool.Name == "telemetry_get_signals_time_series" {
			continue
		}
		trimmed = append(trimmed, tool)
	}

	_, err := OverrideMCPTools(trimmed)
	require.Error(t, err, "must fail when an expected tool is missing from generated output")

	_, err = OverrideMCPTools(nil)
	require.Error(t, err)
}

// TestOverrideMCPTools_TemplatesRenderValidGraphQL renders each override's
// selection template with representative arguments, splices it into the query,
// and checks the result parses as GraphQL.
func TestOverrideMCPTools_TemplatesRenderValidGraphQL(t *testing.T) {
	out, err := OverrideMCPTools(MCPTools)
	require.NoError(t, err)

	cases := []struct {
		toolName string
		args     map[string]any
	}{
		{
			toolName: "telemetry_get_signals_time_series",
			args: map[string]any{
				"signalRequests": []any{
					map[string]any{"name": "speed", "agg": "AVG"},
					map[string]any{"name": "powertrainTractionBatteryStateOfChargeCurrent", "agg": "LAST"},
				},
			},
		},
		{
			toolName: "telemetry_get_latest_signals",
			args: map[string]any{
				"signalNames": []any{"speed", "powertrainTractionBatteryStateOfChargeCurrent"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.toolName, func(t *testing.T) {
			tool := findTool(t, out, tc.toolName)

			tmpl, err := template.New(tc.toolName).Parse(tool.SelectionTemplate)
			require.NoError(t, err)
			var buf strings.Builder
			require.NoError(t, tmpl.Execute(&buf, tc.args))

			query := strings.Replace(tool.Query, mcpserver.SelectionPlaceholder, buf.String(), 1)
			_, parseErr := parser.ParseQuery(&ast.Source{Input: query})
			require.Nil(t, parseErr, "rendered query must parse: %s", query)

			require.Contains(t, buf.String(), "speed")
			require.Contains(t, buf.String(), "powertrainTractionBatteryStateOfChargeCurrent")
		})
	}
}

// TestOverrideMCPTools_LocationSignalsValidateAgainstSchema reproduces the
// 2026-08-03 production failures: location signals passed to the time-series
// and latest tools rendered selections without subfields, and the executor
// rejected them with "must have a selection of subfields". Parsing alone
// can't catch that, so rendered queries must validate against the schema.
func TestOverrideMCPTools_LocationSignalsValidateAgainstSchema(t *testing.T) {
	out, err := OverrideMCPTools(MCPTools)
	require.NoError(t, err)

	cases := []struct {
		toolName string
		args     map[string]any
	}{
		{
			toolName: "telemetry_get_signals_time_series",
			args: map[string]any{
				"signalRequests": []any{
					map[string]any{"name": "speed", "agg": "AVG"},
					map[string]any{"name": "currentLocationCoordinates", "agg": "LAST"},
					map[string]any{"name": "currentLocationApproximateCoordinates", "agg": "FIRST"},
				},
			},
		},
		{
			toolName: "telemetry_get_latest_signals",
			args: map[string]any{
				"signalNames": []any{"speed", "currentLocationCoordinates", "currentLocationApproximateCoordinates"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.toolName, func(t *testing.T) {
			tool := findTool(t, out, tc.toolName)

			tmpl, err := template.New(tc.toolName).Option("missingkey=error").Parse(tool.SelectionTemplate)
			require.NoError(t, err)
			var buf strings.Builder
			require.NoError(t, tmpl.Execute(&buf, tc.args))

			query := strings.Replace(tool.Query, mcpserver.SelectionPlaceholder, buf.String(), 1)
			doc, parseErr := parser.ParseQuery(&ast.Source{Input: query})
			require.Nil(t, parseErr, "rendered query must parse: %s", query)

			errs := validator.ValidateWithRules(parsedSchema, doc, nil)
			require.Empty(t, errs, "rendered query must validate against the schema: %s", query)
		})
	}
}

// TestOverrideMCPTools_RepeatedSignalGetsAliases reproduces the 2026-12-18
// production failures: requesting lowVoltageBatteryCurrentVoltage with two
// aggregations rendered two unaliased fields with different arguments, which
// the executor rejects ("fields conflict because they have differing
// arguments"). Repeated names must be aliased <name>_<AGG>; names requested
// once keep their plain key.
func TestOverrideMCPTools_RepeatedSignalGetsAliases(t *testing.T) {
	out, err := OverrideMCPTools(MCPTools)
	require.NoError(t, err)
	tool := findTool(t, out, "telemetry_get_signals_time_series")

	args := map[string]any{
		"signalRequests": []any{
			map[string]any{"name": "lowVoltageBatteryCurrentVoltage", "agg": "MIN"},
			map[string]any{"name": "speed", "agg": "AVG"},
			map[string]any{"name": "lowVoltageBatteryCurrentVoltage", "agg": "MAX"},
			map[string]any{"name": "currentLocationCoordinates", "agg": "FIRST"},
			map[string]any{"name": "currentLocationCoordinates", "agg": "LAST"},
		},
	}

	tmpl, err := template.New(tool.Name).Option("missingkey=error").Parse(tool.SelectionTemplate)
	require.NoError(t, err)
	var buf strings.Builder
	require.NoError(t, tmpl.Execute(&buf, args))
	sel := buf.String()

	query := strings.Replace(tool.Query, mcpserver.SelectionPlaceholder, sel, 1)
	doc, parseErr := parser.ParseQuery(&ast.Source{Input: query})
	require.Nil(t, parseErr, "rendered query must parse: %s", query)
	errs := validator.ValidateWithRules(parsedSchema, doc, nil)
	require.Empty(t, errs, "rendered query must validate against the schema: %s", query)

	require.Contains(t, sel, "lowVoltageBatteryCurrentVoltage_MIN: lowVoltageBatteryCurrentVoltage(agg: MIN)")
	require.Contains(t, sel, "lowVoltageBatteryCurrentVoltage_MAX: lowVoltageBatteryCurrentVoltage(agg: MAX)")
	require.Contains(t, sel, "currentLocationCoordinates_FIRST: currentLocationCoordinates(agg: FIRST) "+locationSelection)
	require.Contains(t, sel, "currentLocationCoordinates_LAST: currentLocationCoordinates(agg: LAST) "+locationSelection)
	require.Contains(t, sel, " speed(agg: AVG)")
	require.NotContains(t, sel, "speed_AVG")
}

func findTool(t *testing.T, tools []mcpserver.ToolDefinition, name string) mcpserver.ToolDefinition {
	t.Helper()
	for _, tool := range tools {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("tool %q not found", name)
	return mcpserver.ToolDefinition{}
}

// Every signal resolves to exactly the unit its schema description states, and to none when it states none.
func TestSignalUnitsMatchSchema(t *testing.T) {
	unitInDescription := regexp.MustCompile(`Unit: '([^']+)'`)
	withUnit := 0
	for _, field := range parsedSchema.Types["SignalCollection"].Fields {
		if field.Directives.ForName("isSignal") == nil {
			continue
		}
		var want *string
		if m := unitInDescription.FindStringSubmatch(field.Description); m != nil {
			want = &m[1]
			withUnit++
		}
		require.Equal(t, want, model.SignalUnit(field.Name), field.Name)
		if field.Name == model.ApproximateCoordinatesField {
			continue // derived, never stored
		}
		signal := &vss.Signal{}
		signal.Data.Name = field.Name
		require.Equal(t, want, model.SignalToLatestSignal(signal).Units, field.Name)
	}
	require.Len(t, model.SignalUnits, withUnit)
	require.NotZero(t, withUnit)
}

// Tools that return signal values tell the model how to read them.
func TestMCPToolDescriptionsExplainValues(t *testing.T) {
	tools, err := OverrideMCPTools(MCPTools)
	require.NoError(t, err)
	const differentAges, unknownLocation = "different ages", "0,0"
	for name, phrases := range map[string][]string{
		"telemetry_get_signals_time_series": {unknownLocation},
		"telemetry_get_latest_signals":      {unknownLocation, differentAges},
		"telemetry_get_signals_snapshot":    {unknownLocation, differentAges},
		"telemetry_get_trip_segments":       {unknownLocation, "`duration` is in seconds", "oldest first", "`limit` keeps the oldest"},
		"telemetry_get_daily_activity":      {"`duration` is in seconds"},
	} {
		description := findTool(t, tools, name).Description
		for _, phrase := range append(phrases, "bare numbers", "telemetry_get_schema", "powertrainFuelSystemAbsoluteLevel is liters, not percent") {
			require.Contains(t, description, phrase, name)
		}
	}
}
