package graph_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/99designs/gqlgen/client"
	"github.com/DIMO-Network/model-garage/pkg/vss"
	"github.com/DIMO-Network/server-garage/pkg/mcpserver"
	"github.com/DIMO-Network/telemetry-api/internal/graph"
	"github.com/DIMO-Network/telemetry-api/internal/graph/model"
	"github.com/DIMO-Network/telemetry-api/internal/service/ch"
	"github.com/DIMO-Network/token-exchange-api/pkg/tokenclaims"
	"github.com/stretchr/testify/require"
)

// configCH records the config that reaches segment detection.
type configCH struct {
	ch.Service
	config *model.SegmentConfig
}

func (f *configCH) GetSegments(_ context.Context, _ string, _, _ time.Time, _ model.DetectionMechanism, config *model.SegmentConfig) ([]*model.Segment, error) {
	f.config = config
	return nil, nil
}

// The detector must know whether the caller wrote minIncreasePercent or got the schema's default.
func TestSegmentsMinIncreasePercentIsExplicit(t *testing.T) {
	const call = `segments(tokenId:7, from:"2025-01-01T00:00:00Z", to:"2025-01-02T00:00:00Z", mechanism:refuel`
	tests := []struct {
		name     string
		query    string
		vars     []client.Option
		value    int
		explicit bool
	}{
		{name: "literal", query: `{` + call + `, config:{minIncreasePercent:10}){duration}}`, value: 10, explicit: true},
		{name: "literal equal to the default", query: `{` + call + `, config:{minIncreasePercent:15}){duration}}`, value: 15, explicit: true},
		{name: "literal without the field", query: `{` + call + `, config:{maxGapSeconds:300}){duration}}`, value: 15},
		{
			name: "config variable", query: `query($c:SegmentConfig){` + call + `, config:$c){duration}}`,
			vars: []client.Option{client.Var("c", map[string]any{"minIncreasePercent": 10})}, value: 10, explicit: true,
		},
		{
			name: "config variable without the field", query: `query($c:SegmentConfig){` + call + `, config:$c){duration}}`,
			vars: []client.Option{client.Var("c", map[string]any{"maxGapSeconds": 300})}, value: 15,
		},
		{
			name: "field variable", query: `query($m:Int){` + call + `, config:{minIncreasePercent:$m}){duration}}`,
			vars: []client.Option{client.Var("m", 10)}, value: 10, explicit: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &configCH{}
			c := signalsClient(t, f, []string{tokenclaims.PermissionGetNonLocationHistory, tokenclaims.PermissionGetLocationHistory})
			var resp map[string]any
			c.MustPost(tt.query, &resp, tt.vars...)
			require.Equal(t, tt.value, *f.config.MinIncreasePercent)
			require.Equal(t, tt.explicit, f.config.MinIncreasePercentIsExplicit)
		})
	}

	t.Run("no config", func(t *testing.T) {
		f := &configCH{}
		c := signalsClient(t, f, []string{tokenclaims.PermissionGetNonLocationHistory, tokenclaims.PermissionGetLocationHistory})
		var resp map[string]any
		c.MustPost(`{`+call+`){duration}}`, &resp)
		require.Nil(t, f.config)
	})
}

// litersCH mimics ClickHouse for a car that reports its fuel in liters only.
type litersCH struct {
	ch.Service
}

func (litersCH) GetAllLatestSignals(context.Context, string, *model.SignalFilter) ([]*vss.Signal, error) {
	fuel, ignition := &vss.Signal{}, &vss.Signal{}
	fuel.Data.Name, fuel.Data.ValueNumber = vss.FieldPowertrainFuelSystemAbsoluteLevel, 56
	ignition.Data.Name, ignition.Data.ValueNumber = vss.FieldIsIgnitionOn, 1
	fuel.Data.Timestamp, ignition.Data.Timestamp = time.Unix(1700000000, 0).UTC(), time.Unix(1700000000, 0).UTC()
	return []*vss.Signal{fuel, ignition}, nil
}

func (litersCH) GetSegments(_ context.Context, _ string, from, _ time.Time, _ model.DetectionMechanism, _ *model.SegmentConfig) ([]*model.Segment, error) {
	return []*model.Segment{{
		Start: &model.SignalLocation{Timestamp: from.Add(time.Hour)},
		End:   &model.SignalLocation{Timestamp: from.Add(2 * time.Hour)},
	}}, nil
}

func litersAggregates(floatArgs []model.FloatSignalArgs) *ch.AggSignal {
	i := slices.IndexFunc(floatArgs, func(a model.FloatSignalArgs) bool { return a.Name == vss.FieldPowertrainFuelSystemAbsoluteLevel })
	return &ch.AggSignal{SignalType: ch.FloatType, SignalIndex: uint16(i), ValueNumber: 56}
}

func (litersCH) GetAggregatedSignals(_ context.Context, _ string, args *model.AggregatedSignalArgs) ([]*ch.AggSignal, error) {
	return []*ch.AggSignal{litersAggregates(args.FloatArgs)}, nil
}

func (litersCH) GetAggregatedSignalsForRanges(_ context.Context, _ string, _ []ch.TimeRange, _, _ time.Time, floatArgs []model.FloatSignalArgs, _ []model.LocationSignalArgs) ([]*ch.AggSignalForRange, error) {
	agg := litersAggregates(floatArgs)
	return []*ch.AggSignalForRange{{SignalType: agg.SignalType, SignalIndex: agg.SignalIndex, ValueNumber: agg.ValueNumber}}, nil
}

func (litersCH) GetEventCounts(context.Context, string, time.Time, time.Time, []string) ([]*ch.EventCount, error) {
	return nil, nil
}

func (litersCH) GetEventCountsForRanges(context.Context, string, []ch.TimeRange, []string) ([]*ch.EventCountForRange, error) {
	return nil, nil
}

// The MCP tools must say next to the reading that 56 is liters, or a model takes it for percent.
func TestMCPToolsReturnUnitWithReading(t *testing.T) {
	query := func(tool string) string {
		i := slices.IndexFunc(graph.MCPTools, func(d mcpserver.ToolDefinition) bool { return d.Name == tool })
		require.GreaterOrEqual(t, i, 0)
		return graph.MCPTools[i].Query
	}
	c := signalsClient(t, &litersCH{}, []string{tokenclaims.PermissionGetNonLocationHistory, tokenclaims.PermissionGetLocationHistory})
	rangeVars := []client.Option{
		client.Var("tokenId", 7), client.Var("from", "2025-01-01T00:00:00Z"), client.Var("to", "2025-01-01T12:00:00Z"),
		client.Var("mechanism", "ignitionDetection"),
		client.Var("signalRequests", []map[string]any{{"name": vss.FieldPowertrainFuelSystemAbsoluteLevel, "agg": "LAST"}}),
	}
	wantAgg := []any{map[string]any{"name": vss.FieldPowertrainFuelSystemAbsoluteLevel, "agg": "LAST", "value": 56.0, "units": "l"}}

	t.Run("snapshot", func(t *testing.T) {
		var resp struct {
			SignalsSnapshot struct {
				LastSeen any
				Signals  []map[string]any
			}
		}
		c.MustPost(query("telemetry_get_signals_snapshot"), &resp, client.Var("tokenId", 7))
		require.Len(t, resp.SignalsSnapshot.Signals, 2)
		fuel, ignition := resp.SignalsSnapshot.Signals[0], resp.SignalsSnapshot.Signals[1]
		require.Equal(t, 56.0, fuel["valueNumber"])
		require.Equal(t, "l", fuel["units"])
		require.Contains(t, ignition, "units")
		require.Nil(t, ignition["units"], "a flag has no unit")
	})
	t.Run("trip segments", func(t *testing.T) {
		var resp struct{ Segments []map[string]any }
		c.MustPost(query("telemetry_get_trip_segments"), &resp, rangeVars...)
		require.Len(t, resp.Segments, 1)
		require.Equal(t, wantAgg, resp.Segments[0]["signals"])
	})
	t.Run("daily activity", func(t *testing.T) {
		var resp struct{ DailyActivity []map[string]any }
		c.MustPost(query("telemetry_get_daily_activity"), &resp, rangeVars...)
		require.Len(t, resp.DailyActivity, 1)
		require.Equal(t, wantAgg, resp.DailyActivity[0]["signals"])
		require.Equal(t, map[string]any{"timestamp": "2025-01-01T00:00:00Z"}, resp.DailyActivity[0]["start"])
		require.Equal(t, map[string]any{"timestamp": "2025-01-02T00:00:00Z"}, resp.DailyActivity[0]["end"])
	})
}
