package e2e_test

import (
	"context"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/DIMO-Network/cloudevent"
	"github.com/DIMO-Network/model-garage/pkg/vss"
	"github.com/DIMO-Network/telemetry-api/internal/graph/model"
	"github.com/DIMO-Network/telemetry-api/internal/repositories"
	"github.com/DIMO-Network/telemetry-api/internal/service/ch"
	"github.com/stretchr/testify/require"
)

// TestDailyActivitySummaries checks against ClickHouse that each day gets its own signals, locations and event counts,
// over days of 24 and 25 hours, a day without data, and readings and events right at midnight.
func TestDailyActivitySummaries(t *testing.T) {
	const tokenID = 77003
	services := GetTestServices(t)
	subject := cloudevent.ERC721DID{
		ChainID:         services.Settings.ChainID,
		ContractAddress: services.Settings.VehicleNFTAddress,
		TokenID:         big.NewInt(tokenID),
	}.String()

	zone := "America/New_York"
	loc, err := time.LoadLocation(zone)
	require.NoError(t, err)
	midnight := func(day int) time.Time { return time.Date(2025, 11, day, 0, 0, 0, 0, loc) }

	var signals []vss.Signal
	header := cloudevent.CloudEventHeader{Subject: subject, Source: testSource, Producer: testProducer}
	odometer := func(ts time.Time, value float64) {
		signals = append(signals, vss.Signal{CloudEventHeader: header, Data: vss.SignalData{
			Timestamp: ts, Name: vss.FieldPowertrainTransmissionTravelledDistance, ValueNumber: value,
		}})
	}
	location := func(ts time.Time, lat, lng, hdop float64) {
		signals = append(signals, vss.Signal{CloudEventHeader: header, Data: vss.SignalData{
			Timestamp: ts, Name: vss.FieldCurrentLocationCoordinates, ValueLocation: vss.Location{Latitude: lat, Longitude: lng, HDOP: hdop},
		}})
	}
	var events []vss.Event
	event := func(ts time.Time, name string) {
		events = append(events, vss.Event{CloudEventHeader: header, Data: vss.EventData{Name: name, Timestamp: ts}})
	}

	odometer(midnight(1).Add(-time.Microsecond), 50) // before the first day
	event(midnight(1).Add(-time.Microsecond), "event.a")

	odometer(midnight(1), 100)
	odometer(midnight(2).Add(-time.Microsecond), 110)
	event(midnight(1), "event.a")
	event(midnight(2).Add(-time.Microsecond), "event.a")
	location(midnight(1).Add(time.Hour), 0, 0, 0) // (0, 0) is not a location, with or without a fix
	location(midnight(1).Add(2*time.Hour), 0, 0, 1)
	location(midnight(1).Add(3*time.Hour), 10, 20, 1)
	location(midnight(1).Add(4*time.Hour), 11, 21, 1)
	location(midnight(1).Add(5*time.Hour), 0, 0, 1)

	// The clocks go back on the 2nd: it has 25 hours.
	odometer(midnight(2), 120)
	odometer(midnight(2).Add(24*time.Hour+30*time.Minute), 130)
	event(midnight(2).Add(24*time.Hour+30*time.Minute), "event.b")

	// Nothing on the 3rd.

	odometer(midnight(4), 140)
	location(midnight(4).Add(time.Hour), 0, 0, 0)

	odometer(midnight(5), 200) // after the last day
	event(midnight(5), "event.a")
	insertSignal(t, services.CH, signals)
	insertEvent(t, services.CH, events)

	chService, err := ch.NewService(services.Settings)
	require.NoError(t, err)
	repo, err := repositories.NewRepository(chService, services.Settings)
	require.NoError(t, err)

	type day struct {
		start, end time.Time
		odometer   []float64 // first, last
		from, to   model.Location
		events     map[string]int
	}
	want := []day{
		{midnight(1), midnight(2), []float64{100, 110}, model.Location{Latitude: 10, Longitude: 20, Hdop: 1}, model.Location{Latitude: 11, Longitude: 21, Hdop: 1}, map[string]int{"event.a": 2}},
		{midnight(2), midnight(3), []float64{120, 130}, model.Location{}, model.Location{}, map[string]int{"event.b": 1}},
		{midnight(3), midnight(4), nil, model.Location{}, model.Location{}, map[string]int{}},
		{midnight(4), midnight(5), []float64{140, 140}, model.Location{}, model.Location{}, map[string]int{}},
	}
	for name, eventRequests := range map[string][]*model.SegmentEventRequest{
		"all events":   nil,
		"named events": {{Name: "event.b"}, {Name: "event.none"}},
	} {
		t.Run(name, func(t *testing.T) {
			days, err := repo.GetDailyActivity(context.Background(), tokenID, midnight(1), midnight(4), model.DetectionMechanismIgnitionDetection, nil, nil, eventRequests, &zone)
			require.NoError(t, err)
			require.Len(t, days, len(want))
			for i, w := range want {
				msg := fmt.Sprintf("day %d", i)
				got := days[i]
				require.True(t, w.start.Equal(got.Start.Timestamp), msg)
				require.True(t, w.end.Equal(got.End.Timestamp), msg)
				require.Equal(t, w.from, *got.Start.Value, msg)
				require.Equal(t, w.to, *got.End.Value, msg)
				var odometer []float64
				for _, s := range got.Signals {
					require.Equal(t, vss.FieldPowertrainTransmissionTravelledDistance, s.Name, msg)
					odometer = append(odometer, s.Value)
				}
				require.Equal(t, w.odometer, odometer, msg)
				wantEvents := w.events
				if eventRequests != nil {
					wantEvents = map[string]int{"event.b": w.events["event.b"], "event.none": 0}
				}
				gotEvents := map[string]int{}
				for _, e := range got.EventCounts {
					gotEvents[e.Name] = e.Count
				}
				require.Equal(t, wantEvents, gotEvents, msg)
			}
		})
	}
}
