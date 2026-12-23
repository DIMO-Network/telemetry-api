package e2e_test

import (
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/99designs/gqlgen/client"
	"github.com/DIMO-Network/cloudevent"
	"github.com/DIMO-Network/token-exchange-api/pkg/tokenclaims"
	"github.com/stretchr/testify/require"
)

// TestRefuelMinIncreasePercent covers a fill from 50% to 65%: found only when the caller asks for less than 15 points.
func TestRefuelMinIncreasePercent(t *testing.T) {
	const tokenID = 77002
	services := GetTestServices(t)
	conn, err := services.CH.GetClickHouseAsConn()
	require.NoError(t, err)
	subject := cloudevent.ERC721DID{
		ChainID:         services.Settings.ChainID,
		ContractAddress: services.Settings.VehicleNFTAddress,
		TokenID:         big.NewInt(tokenID),
	}.String()

	start := time.Date(2025, 5, 1, 10, 0, 0, 0, time.UTC)
	var signals []testSignal
	for i, level := range []float64{52, 50, 50, 55, 60, 65, 65, 65, 65, 65, 65, 64} {
		signals = append(signals, testSignal{
			Subject: subject, Timestamp: start.Add(time.Duration(i) * time.Minute), Name: "powertrainFuelSystemRelativeLevel", ValueNumber: level,
			Source: testSource, Producer: testProducer, CloudEventID: fmt.Sprintf("small-refuel-%d", i),
		})
	}
	insertTestSignals(t, conn, signals)

	telemetryClient := NewGraphQLServer(t, services.Settings)
	token := services.Auth.CreateVehicleToken(t, tokenID, []string{tokenclaims.PermissionGetNonLocationHistory, tokenclaims.PermissionGetLocationHistory})
	for config, count := range map[string]int{
		``:                                  0,
		`config: {maxGapSeconds: 300}`:      0,
		`config: {minIncreasePercent: 10}`:  1,
		`config: {minIncreasePercent: 16}`:  0,
		`config: {minIncreasePercent: 100}`: 0,
	} {
		var resp struct {
			Segments []struct{ Duration int }
		}
		err := telemetryClient.Post(fmt.Sprintf(`{ segments(tokenId: %d, from: "2025-05-01T09:00:00Z", to: "2025-05-01T11:00:00Z", mechanism: refuel, %s) { duration } }`, tokenID, config),
			&resp, client.AddHeader("Authorization", "Bearer "+token))
		require.NoError(t, err)
		require.Len(t, resp.Segments, count, "%q", config)
	}
}
