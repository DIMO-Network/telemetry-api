package e2e_test

import (
	"context"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/DIMO-Network/cloudevent"
	"github.com/DIMO-Network/telemetry-api/internal/graph/model"
	"github.com/DIMO-Network/telemetry-api/internal/repositories"
	"github.com/DIMO-Network/telemetry-api/internal/service/ch"
	"github.com/stretchr/testify/require"
)

const paginationTokenID = 77001

// TestSegmentsPagination checks, for every mechanism against ClickHouse, that the segments after a cursor are exactly
// the ones the unpaginated query starts after it, and that following the cursor until a page is short returns each once.
func TestSegmentsPagination(t *testing.T) {
	services := GetTestServices(t)
	conn, err := services.CH.GetClickHouseAsConn()
	require.NoError(t, err)
	subject := cloudevent.ERC721DID{
		ChainID:         services.Settings.ChainID,
		ContractAddress: services.Settings.VehicleNFTAddress,
		TokenID:         big.NewInt(paginationTokenID),
	}.String()

	from := time.Date(2025, 5, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	at := func(d time.Duration) time.Time { return from.Add(d) }

	var signals []testSignal
	add := func(name string, ts time.Time, value float64) {
		signals = append(signals, testSignal{
			Subject: subject, Timestamp: ts, Name: name, ValueNumber: value, Source: testSource, Producer: testProducer,
			CloudEventID: fmt.Sprintf("page-%s-%d", name, ts.UnixNano()),
		})
	}
	var stateChanges []testStateChange
	ignition := func(ts time.Time, state float64) {
		stateChanges = append(stateChanges, testStateChange{
			Subject: subject, SignalName: "isIgnitionOn", Timestamp: ts, NewState: state, PrevState: 1 - state,
			Source: testSource, Producer: testProducer, CloudEventID: fmt.Sprintf("page-ign-%d", ts.UnixNano()), Version: uint64(ts.UnixNano()),
		})
	}

	// Trips: the first one is under way at from, and each has a four-minute pause that does not split it.
	for _, start := range []time.Duration{-10 * time.Minute, 3 * time.Hour, 4 * time.Hour, 9*time.Hour + 10*time.Second, 15 * time.Hour} {
		ignition(at(start), 1)
		ignition(at(start+20*time.Minute), 0)
		ignition(at(start+24*time.Minute), 1)
		ignition(at(start+45*time.Minute), 0)
		for offset := time.Duration(0); offset < 45*time.Minute; offset += 5 * time.Second {
			if offset < 20*time.Minute || offset >= 24*time.Minute {
				add("obdDistanceWithMIL", at(start+offset), 1)
				add("obdEngineLoad", at(start+offset), 1)
			}
		}
	}
	// Idling: every ten seconds for ten minutes.
	for _, start := range []time.Duration{-3 * time.Minute, 5 * time.Hour, 6*time.Hour + 3*time.Second, 11 * time.Hour} {
		for offset := time.Duration(0); offset < 10*time.Minute; offset += 10 * time.Second {
			add("powertrainCombustionEngineSpeed", at(start+offset), 800)
		}
	}
	// Idle engine speed while the car moves (e.g. a hybrid) is not idling.
	for _, start := range []time.Duration{5*time.Hour + 30*time.Minute, 8 * time.Hour, 8*time.Hour + 30*time.Minute} {
		for offset := time.Duration(0); offset < 10*time.Minute; offset += 10 * time.Second {
			add("powertrainCombustionEngineSpeed", at(start+offset), 800)
			if offset%time.Minute == 0 { // too few signals to look like a trip
				add("speed", at(start+offset), 30)
			}
		}
	}
	// Refuels: a level that wobbles while it rises.
	for _, start := range []time.Duration{2 * time.Hour, 7 * time.Hour, 20 * time.Hour} {
		for i, level := range []float64{25, 22, 20, 28, 27, 40, 39, 60, 59, 80, 80, 80, 80, 80, 76} {
			add("powertrainFuelSystemRelativeLevel", at(start+time.Duration(i)*time.Minute), level)
		}
	}
	// Charges: the odometer is only reported when the car parks, up to two hours before it is plugged in, and at the end.
	// The first two sessions, close together at the same odometer, count as one.
	charge := func(start time.Duration, levels ...float64) {
		for i, level := range levels {
			add("powertrainTractionBatteryStateOfChargeCurrent", at(start+time.Duration(i)*10*time.Minute), level)
		}
	}
	for start, parked := range map[time.Duration]time.Duration{1 * time.Hour: 59 * time.Minute, 7 * time.Hour: 5 * time.Hour, 21 * time.Hour: 19 * time.Hour} {
		odometer := 1000 + 50*start.Hours()
		add("powertrainTransmissionTravelledDistance", at(parked), odometer)
		charge(start, 20, 30, 40, 50, 60)
		charge(start+time.Hour, 55, 60, 70, 80, 85)
		add("powertrainTransmissionTravelledDistance", at(start+100*time.Minute), odometer)
		charge(start+3*time.Hour, 60, 40)
	}
	insertTestSignals(t, conn, signals)
	insertTestStateChanges(t, conn, stateChanges)

	chService, err := ch.NewService(services.Settings)
	require.NoError(t, err)
	repo, err := repositories.NewRepository(chService, services.Settings)
	require.NoError(t, err)

	for mechanism, count := range map[model.DetectionMechanism]int{
		model.DetectionMechanismIgnitionDetection:    5,
		model.DetectionMechanismFrequencyAnalysis:    5,
		model.DetectionMechanismChangePointDetection: 5,
		model.DetectionMechanismIdling:               4,
		model.DetectionMechanismRefuel:               3,
		model.DetectionMechanismRecharge:             3,
	} {
		t.Run(mechanism.String(), func(t *testing.T) {
			starts := func(limit *int, after *time.Time) []time.Time {
				segments, err := repo.GetSegments(context.Background(), paginationTokenID, from, to, mechanism, nil, nil, nil, limit, after)
				require.NoError(t, err)
				out := []time.Time{}
				for _, seg := range segments {
					out = append(out, seg.Start.Timestamp.UTC())
				}
				return out
			}
			all := starts(nil, nil)
			require.Len(t, all, count, "%v", all)

			for limit := 1; limit <= 3; limit++ {
				// A page shorter than limit is the last one.
				page := starts(&limit, nil)
				paged := page
				for len(page) == limit {
					page = starts(&limit, &page[limit-1])
					paged = append(paged, page...)
					require.LessOrEqual(t, len(paged), len(all), "segments repeat across pages: %v", paged)
				}
				require.Equal(t, all, paged, "limit %d", limit)
			}

			for cursor := from; cursor.Before(at(8 * time.Hour)); cursor = cursor.Add(11 * time.Minute) {
				want := []time.Time{}
				for _, start := range all {
					if start.After(cursor) {
						want = append(want, start)
					}
				}
				require.Equal(t, want, starts(nil, &cursor), "cursor %s", cursor)
			}
		})
	}
}
