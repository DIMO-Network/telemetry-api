package graph_test

import (
	"context"
	"testing"
	"time"

	"github.com/99designs/gqlgen/client"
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
