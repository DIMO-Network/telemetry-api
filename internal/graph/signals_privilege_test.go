package graph_test

import (
	"context"
	"math"
	"math/big"
	"net/http"
	"testing"
	"time"

	"github.com/99designs/gqlgen/client"
	gql "github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/DIMO-Network/cloudevent"
	"github.com/DIMO-Network/model-garage/pkg/vss"
	"github.com/DIMO-Network/telemetry-api/internal/auth"
	"github.com/DIMO-Network/telemetry-api/internal/config"
	"github.com/DIMO-Network/telemetry-api/internal/graph"
	"github.com/DIMO-Network/telemetry-api/internal/graph/model"
	"github.com/DIMO-Network/telemetry-api/internal/repositories"
	"github.com/DIMO-Network/telemetry-api/internal/service/ch"
	"github.com/DIMO-Network/token-exchange-api/pkg/tokenclaims"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

// circleCH mimics ClickHouse for a vehicle parked at (40, -75): a location row
// comes back only when the signal's inCircle filter contains that point.
type circleCH struct {
	ch.Service
	locationRequests int
}

func (f *circleCH) GetAggregatedSignals(_ context.Context, _ string, a *model.AggregatedSignalArgs) ([]*ch.AggSignal, error) {
	var out []*ch.AggSignal
	for i, l := range a.LocationArgs {
		f.locationRequests++
		if l.Filter == nil || l.Filter.InCircle == nil {
			continue
		}
		c := l.Filter.InCircle
		if math.Abs(c.Center.Latitude-40) < c.Radius/111 && math.Abs(c.Center.Longitude+75) < c.Radius/85 {
			out = append(out, &ch.AggSignal{
				SignalType:    ch.LocType,
				SignalIndex:   uint16(i),
				Timestamp:     time.Unix(1700000000, 0).UTC(),
				ValueLocation: vss.Location{Latitude: 40, Longitude: -75},
			})
		}
	}
	return out, nil
}

func signalsClient(t *testing.T, f repositories.CHService, permissions []string) *client.Client {
	t.Helper()
	veh := common.HexToAddress("0xbA5738a18d83D41847dfFbDC6101d37C69c9B0cF")
	repo, err := repositories.NewRepository(f, config.Settings{VehicleNFTAddress: veh, ChainID: 137})
	require.NoError(t, err)
	cfg := graph.Config{Resolvers: &graph.Resolver{BaseRepo: repo}}
	cfg.Directives.RequiresVehicleToken = auth.NewVehicleTokenCheck(veh, 137)
	cfg.Directives.RequiresAllOfPrivileges = auth.AllOfPrivilegeCheck
	cfg.Directives.RequiresOneOfPrivilege = auth.OneOfPrivilegeCheck
	noop := func(ctx context.Context, _ any, next gql.Resolver) (any, error) { return next(ctx) }
	cfg.Directives.IsSignal = noop
	cfg.Directives.HasAggregation = noop
	srv := handler.New(graph.NewExecutableSchema(cfg))
	srv.AddTransport(transport.POST{})
	claim := &auth.TelemetryClaim{AssetDID: cloudevent.ERC721DID{ChainID: 137, ContractAddress: veh, TokenID: big.NewInt(7)}}
	claim.Permissions = permissions
	return client.New(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), auth.TelemetryClaimContextKey{}, claim)))
	}))
}

func countBuckets(c *client.Client, lat, lng float64) int {
	var resp struct{ Signals []struct{ Timestamp string } }
	_ = c.Post(`query($lat:Float!,$lng:Float!){ signals(tokenId:7, interval:"24h", from:"2023-11-14T00:00:00Z", to:"2023-11-15T00:00:00Z"){ timestamp currentLocationCoordinates(agg:FIRST, filter:{inCircle:{center:{latitude:$lat,longitude:$lng},radius:1}}){latitude} } }`,
		&resp, client.Var("lat", lat), client.Var("lng", lng))
	return len(resp.Signals)
}

// A filter on a signal the token cannot read must not reach the query: with an
// approximate-only token, the buckets returned must not depend on whether the
// vehicle is inside the circle.
func TestSignalsFilterOnUnauthorizedFieldIsNotQueried(t *testing.T) {
	f := &circleCH{}
	c := signalsClient(t, f, []string{tokenclaims.PermissionGetApproximateLocation})
	require.Equal(t, 0, countBuckets(c, 40.001, -75.001))
	require.Equal(t, 0, countBuckets(c, 10, 10))
	require.Zero(t, f.locationRequests, "exact location was queried for an approximate-only token")
}

func TestSignalsFilterOnAuthorizedFieldIsQueried(t *testing.T) {
	f := &circleCH{}
	c := signalsClient(t, f, []string{tokenclaims.PermissionGetLocationHistory})
	require.Equal(t, 1, countBuckets(c, 40.001, -75.001))
	require.Equal(t, 0, countBuckets(c, 10, 10))
}

// nowhereCH mimics ClickHouse for a vehicle whose stored location is (0, 0), which means it has none.
type nowhereCH struct{ ch.Service }

func (*nowhereCH) GetLatestSignals(context.Context, string, *model.LatestSignalsArgs) ([]*vss.Signal, error) {
	return []*vss.Signal{{Data: vss.SignalData{Name: vss.FieldCurrentLocationCoordinates, Timestamp: time.Unix(1700000000, 0).UTC()}}}, nil
}

func (*nowhereCH) GetAggregatedSignals(_ context.Context, _ string, a *model.AggregatedSignalArgs) ([]*ch.AggSignal, error) {
	return []*ch.AggSignal{{SignalType: ch.LocType, SignalIndex: 0, Timestamp: time.Unix(1700000000, 0).UTC()}}, nil
}

// The approximate location of a vehicle without one must stay (0, 0): snapped to a cell center it looks like a real place.
func TestApproximateLocationKeepsUnknown(t *testing.T) {
	c := signalsClient(t, &nowhereCH{}, []string{tokenclaims.PermissionGetApproximateLocation})
	type location struct{ Latitude, Longitude float64 }
	var latest struct {
		SignalsLatest struct {
			CurrentLocationApproximateCoordinates struct{ Value location }
		}
	}
	c.MustPost(`{ signalsLatest(tokenId:7){ currentLocationApproximateCoordinates{ value{ latitude longitude } } } }`, &latest)
	require.Equal(t, location{}, latest.SignalsLatest.CurrentLocationApproximateCoordinates.Value)

	var series struct {
		Signals []struct {
			CurrentLocationApproximateCoordinates location
		}
	}
	c.MustPost(`{ signals(tokenId:7, interval:"24h", from:"2023-11-14T00:00:00Z", to:"2023-11-15T00:00:00Z"){ currentLocationApproximateCoordinates(agg:LAST){ latitude longitude } } }`, &series)
	require.Len(t, series.Signals, 1)
	require.Equal(t, location{}, series.Signals[0].CurrentLocationApproximateCoordinates)
}
