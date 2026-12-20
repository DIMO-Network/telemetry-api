package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/DIMO-Network/model-garage/pkg/vss"
	"github.com/DIMO-Network/telemetry-api/internal/auth"
	"github.com/DIMO-Network/telemetry-api/internal/config"
	"github.com/DIMO-Network/telemetry-api/internal/graph"
	"github.com/DIMO-Network/telemetry-api/internal/graph/model"
	"github.com/DIMO-Network/telemetry-api/internal/repositories"
	"github.com/DIMO-Network/telemetry-api/internal/service/ch"
	"github.com/DIMO-Network/token-exchange-api/pkg/tokenclaims"
	"github.com/stretchr/testify/require"
)

// sizeFakeCH returns one row per bucket for each of the first dense float
// args, every string arg and every location arg.
type sizeFakeCH struct {
	repositories.CHService
	buckets int
	dense   int
}

func (f sizeFakeCH) GetAggregatedSignals(_ context.Context, _ string, a *model.AggregatedSignalArgs) ([]*ch.AggSignal, error) {
	var out []*ch.AggSignal
	t0 := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	for b := range f.buckets {
		ts := t0.Add(time.Duration(b) * time.Minute)
		for i := range a.FloatArgs[:min(f.dense, len(a.FloatArgs))] {
			out = append(out, &ch.AggSignal{SignalType: ch.FloatType, SignalIndex: uint16(i), Timestamp: ts, ValueNumber: float64(b*7+i) / 3})
		}
		for i := range a.StringArgs {
			out = append(out, &ch.AggSignal{SignalType: ch.StringType, SignalIndex: uint16(i), Timestamp: ts, ValueString: "COMBUSTION"})
		}
		for i := range a.LocationArgs {
			out = append(out, &ch.AggSignal{SignalType: ch.LocType, SignalIndex: uint16(i), Timestamp: ts, ValueLocation: vss.Location{Latitude: 42.331 + float64(b)/1e5, Longitude: -83.046 - float64(b)/1e5, HDOP: 1.25}})
		}
	}
	return out, nil
}

func signalsServer(t *testing.T, fake sizeFakeCH, maxBytes int) http.Handler {
	t.Helper()
	repo, err := repositories.NewRepository(fake, config.Settings{MaxSignalResponseBytes: maxBytes})
	require.NoError(t, err)
	pass := func(ctx context.Context, _ any, next graphql.Resolver) (any, error) { return next(ctx) }
	passPrivs := func(ctx context.Context, _ any, next graphql.Resolver, _ []string) (any, error) { return next(ctx) }
	cfg := graph.Config{Resolvers: &graph.Resolver{BaseRepo: repo}}
	cfg.Directives.RequiresVehicleToken = pass
	cfg.Directives.RequiresAllOfPrivileges = passPrivs
	cfg.Directives.RequiresOneOfPrivilege = passPrivs
	cfg.Directives.IsSignal = pass
	cfg.Directives.HasAggregation = pass
	return newServer(graph.NewExecutableSchema(cfg))
}

// withFullClaim adds a claim with location and non-location privileges:
// signals only queries the fields the claim may read.
func withFullClaim(req *http.Request) *http.Request {
	claim := &auth.TelemetryClaim{}
	claim.Permissions = []string{tokenclaims.PermissionGetNonLocationHistory, tokenclaims.PermissionGetLocationHistory}
	return req.WithContext(context.WithValue(req.Context(), auth.TelemetryClaimContextKey{}, claim))
}

func postSignals(t *testing.T, h http.Handler, selection string) (int, string) {
	t.Helper()
	q := `{ signals(tokenId: 1, interval: "1m", from: "2026-12-17T00:00:00Z", to: "2026-12-18T00:00:00Z") { timestamp ` + selection + ` } }`
	body, err := json.Marshal(map[string]string{"query": q})
	require.NoError(t, err)
	req := withFullClaim(httptest.NewRequest(http.MethodPost, "/query", strings.NewReader(string(body))))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	return rec.Body.Len(), rec.Body.String()
}

// The response size cap must track what gqlgen really writes: a limit 1%
// above the real size serves the query and a limit 1% below refuses it.
// Covers dense and mostly-null floats, strings and locations.
func TestSignalResponseSizeEstimate(t *testing.T) {
	floats := []string{"speed", "powertrainTransmissionTravelledDistance", "exteriorAirTemperature", "lowVoltageBatteryCurrentVoltage", "obdEngineLoad", "powertrainFuelSystemRelativeLevel"}
	var floatSel strings.Builder
	for _, f := range floats {
		fmt.Fprintf(&floatSel, "%s(agg: AVG) ", f)
	}
	tests := []struct {
		name      string
		selection string
		dense     int
	}{
		{"dense floats", floatSel.String(), len(floats)},
		{"mostly null floats", floatSel.String(), 1},
		{"floats with aliases", "a: speed(agg: MAX) b: speed(agg: MIN) " + floatSel.String(), 8},
		{"string and location", `powertrainType(agg: TOP) currentLocationCoordinates(agg: AVG) { latitude longitude hdop }`, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := sizeFakeCH{buckets: 300, dense: tt.dense}
			size, body := postSignals(t, signalsServer(t, fake, 1<<30), tt.selection)
			require.NotContains(t, body, `"errors"`)

			_, body = postSignals(t, signalsServer(t, fake, size*101/100), tt.selection)
			require.NotContains(t, body, `"errors"`, "limit 1%% above the real size %d must pass", size)

			_, body = postSignals(t, signalsServer(t, fake, size*99/100), tt.selection)
			require.Contains(t, body, "use the Fetch API", "limit 1%% below the real size %d must refuse", size)
			require.Contains(t, body, "BAD_REQUEST")
		})
	}
}
