package repositories_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/DIMO-Network/telemetry-api/internal/graph/model"
	"github.com/DIMO-Network/telemetry-api/internal/repositories"
	"github.com/DIMO-Network/telemetry-api/internal/service/ch"
	"github.com/stretchr/testify/require"
	gomock "go.uber.org/mock/gomock"
)

// testSegment returns a segment from start to end; a zero end makes it ongoing.
func testSegment(start, end time.Time) *model.Segment {
	seg := &model.Segment{Start: &model.SignalLocation{Timestamp: start}, IsOngoing: end.IsZero()}
	if !end.IsZero() {
		seg.End = &model.SignalLocation{Timestamp: end}
		seg.Duration = int(end.Sub(start).Seconds())
	}
	return seg
}

// setupDailyActivity returns a repository whose detector finds segments and whose summaries are all empty.
func setupDailyActivity(t *testing.T, segments ...*model.Segment) *repositories.Repository {
	t.Helper()
	mocks := setupMocks(t)
	mocks.CHService.EXPECT().GetSegments(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(segments, nil)
	mocks.CHService.EXPECT().GetAggregatedSignalsForRanges(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	mocks.CHService.EXPECT().GetEventCountsForRanges(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return([]*ch.EventCountForRange{}, nil).AnyTimes()
	mocks.CHService.EXPECT().GetAggregatedSignals(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	mocks.CHService.EXPECT().GetEventCounts(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	repo, err := repositories.NewRepository(mocks.CHService, baseSettings)
	require.NoError(t, err)
	return repo
}

func TestGetDailyActivityOngoingSegmentCountsToNow(t *testing.T) {
	now := time.Now().UTC()
	// A zone where it is around noon now, so the trip and hours of today still to come share a local day.
	// Etc/GMT names have the sign inverted: Etc/GMT-5 is UTC+5.
	zone := fmt.Sprintf("Etc/GMT%+d", now.Hour()-12)
	repo := setupDailyActivity(t, testSegment(now.Add(-20*time.Minute), time.Time{}))

	days, err := repo.GetDailyActivity(context.Background(), 1, now, now, model.DetectionMechanismIgnitionDetection, nil, nil, nil, &zone)
	require.NoError(t, err)
	require.Len(t, days, 1)
	require.Equal(t, 1, days[0].SegmentCount)
	require.InDelta(t, 20*60, days[0].Duration, 30)
}

func TestGetDailyActivitySegmentAcrossMidnight(t *testing.T) {
	day := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	repo := setupDailyActivity(t, testSegment(day.Add(-10*time.Minute), day.Add(30*time.Minute)))

	days, err := repo.GetDailyActivity(context.Background(), 1, day.AddDate(0, 0, -1), day, model.DetectionMechanismIgnitionDetection, nil, nil, nil, nil)
	require.NoError(t, err)
	require.Len(t, days, 2)
	require.Equal(t, 10*60, days[0].Duration)
	require.Equal(t, 30*60, days[1].Duration)
}

// A trip that ends at midnight has no time in the day that starts then.
func TestGetDailyActivitySegmentEndsAtMidnight(t *testing.T) {
	day := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	trip := testSegment(day.Add(-20*time.Minute), day)
	trip.End.Value = &model.Location{Latitude: 1, Longitude: 2}
	repo := setupDailyActivity(t, trip)

	days, err := repo.GetDailyActivity(context.Background(), 1, day.AddDate(0, 0, -1), day, model.DetectionMechanismIgnitionDetection, nil, nil, nil, nil)
	require.NoError(t, err)
	require.Len(t, days, 2)
	require.Equal(t, 1, days[0].SegmentCount)
	require.Equal(t, 20*60, days[0].Duration)
	require.Zero(t, days[1].SegmentCount)
	require.Zero(t, days[1].Duration)
	require.Equal(t, &model.Location{}, days[1].End.Value, "the empty day must not take the trip's location")
}

func TestGetDailyActivityAcrossClockChange(t *testing.T) {
	tests := []struct {
		name     string
		zone     string
		from, to string
		days     int
		lengths  map[string]time.Duration // days that are not 24 hours long
	}{
		{"spring forward", "America/Detroit", "2025-03-07", "2025-03-11", 5, map[string]time.Duration{"2025-03-09": 23 * time.Hour}},
		{"fall back", "America/Detroit", "2025-10-31", "2025-11-04", 5, map[string]time.Duration{"2025-11-02": 25 * time.Hour}},
		{"last day falls back", "America/Detroit", "2025-10-31", "2025-11-02", 3, map[string]time.Duration{"2025-11-02": 25 * time.Hour}},
		{"midnight skipped west of UTC", "America/Santiago", "2025-09-05", "2025-09-09", 5, map[string]time.Duration{"2025-09-07": 23 * time.Hour}},
		{"midnight skipped east of UTC", "Africa/Cairo", "2025-04-23", "2025-04-27", 5, map[string]time.Duration{"2025-04-25": 23 * time.Hour}},
		{"longest range ending on a 25-hour day", "America/Detroit", "2025-10-02", "2025-11-02", 32, map[string]time.Duration{"2025-11-02": 25 * time.Hour}},
		{"longest range containing a 25-hour day", "America/Detroit", "2025-10-10", "2025-11-10", 32, map[string]time.Duration{"2025-11-02": 25 * time.Hour}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loc, err := time.LoadLocation(tt.zone)
			require.NoError(t, err)
			from, err := time.ParseInLocation(time.DateTime, tt.from+" 12:00:00", loc)
			require.NoError(t, err)
			to, err := time.ParseInLocation(time.DateTime, tt.to+" 12:00:00", loc)
			require.NoError(t, err)

			// A half-hour trip from 23:15 on the last day.
			lastTrip := time.Date(to.Year(), to.Month(), to.Day(), 23, 15, 0, 0, loc)
			repo := setupDailyActivity(t, testSegment(lastTrip, lastTrip.Add(30*time.Minute)))
			days, err := repo.GetDailyActivity(context.Background(), 1, from, to, model.DetectionMechanismIgnitionDetection, nil, nil, nil, &tt.zone)
			require.NoError(t, err)
			require.Len(t, days, tt.days)
			for i, day := range days {
				date := from.AddDate(0, 0, i).Format(time.DateOnly)
				start := day.Start.Timestamp.In(loc)
				require.Equal(t, date, start.Format(time.DateOnly))
				length, ok := tt.lengths[date]
				if !ok {
					length = 24 * time.Hour
				}
				require.Equal(t, length, day.End.Timestamp.Sub(start), date)
				if i > 0 {
					require.Equal(t, days[i-1].End.Timestamp, day.Start.Timestamp, date)
				}
			}
			require.Equal(t, 30*60, days[len(days)-1].Duration)
		})
	}
}

// Detectors look back before the range and clip a segment that began earlier to the start of the range.
func TestGetSegmentsAfterIsExclusive(t *testing.T) {
	from := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 7)
	trips := []time.Time{from.Add(-5 * time.Minute), from.Add(30 * time.Hour), from.Add(30*time.Hour + 40*time.Minute), from.Add(60 * time.Hour)}
	const tripLength = 30 * time.Minute

	mechanisms := []model.DetectionMechanism{
		model.DetectionMechanismFrequencyAnalysis,
		model.DetectionMechanismChangePointDetection,
		model.DetectionMechanismIdling,
		model.DetectionMechanismRefuel,
		model.DetectionMechanismRecharge,
	}
	for _, mechanism := range mechanisms {
		t.Run(mechanism.String(), func(t *testing.T) {
			mocks := setupMocks(t)
			mocks.CHService.EXPECT().GetSegments(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), mechanism, gomock.Any()).
				DoAndReturn(func(_ context.Context, _ string, from, to time.Time, _ model.DetectionMechanism, _ *model.SegmentConfig) ([]*model.Segment, error) {
					var out []*model.Segment
					for _, start := range trips {
						end := start.Add(tripLength)
						if !end.After(from) {
							continue
						}
						if start.Before(from) {
							start = from
						}
						out = append(out, testSegment(start, end))
					}
					return out, nil
				}).AnyTimes()
			mocks.CHService.EXPECT().GetAggregatedSignalsForRanges(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
			mocks.CHService.EXPECT().GetEventCountsForRanges(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
			repo, err := repositories.NewRepository(mocks.CHService, baseSettings)
			require.NoError(t, err)

			starts := func(after *time.Time) []time.Time {
				segments, err := repo.GetSegments(context.Background(), 1, from, to, mechanism, nil, nil, nil, nil, after)
				require.NoError(t, err)
				out := []time.Time{}
				for _, seg := range segments {
					out = append(out, seg.Start.Timestamp)
				}
				return out
			}
			all := starts(nil)
			require.Equal(t, []time.Time{from, trips[1], trips[2], trips[3]}, all)
			for i, cursor := range all {
				require.Equal(t, all[i+1:], starts(&cursor), "cursor at segment %d", i)
				midTrip := cursor.Add(10 * time.Minute)
				require.Equal(t, all[i+1:], starts(&midTrip), "cursor inside segment %d", i)
				justBefore := cursor.Add(-time.Second)
				require.Equal(t, all[i:], starts(&justBefore), "cursor just before segment %d", i)
			}
		})
	}
}

// An idling page is short only when there are no more idling segments, however many moving ones are in between.
func TestGetSegmentsIdlingPageIsFull(t *testing.T) {
	from := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	// 500 detected segments, of which only these are standing still.
	still := map[time.Time]bool{}
	for _, i := range []int{3, 210, 211, 499} {
		still[from.Add(time.Duration(i)*20*time.Minute)] = true
	}
	mocks := setupMocks(t)
	mocks.CHService.EXPECT().GetSegments(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(context.Context, string, time.Time, time.Time, model.DetectionMechanism, *model.SegmentConfig) ([]*model.Segment, error) {
			var out []*model.Segment
			for i := range 500 {
				start := from.Add(time.Duration(i) * 20 * time.Minute)
				out = append(out, testSegment(start, start.Add(10*time.Minute)))
			}
			return out, nil
		}).AnyTimes()
	summarized := 0
	mocks.CHService.EXPECT().GetAggregatedSignalsForRanges(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, ranges []ch.TimeRange, globalFrom, globalTo time.Time, floatArgs []model.FloatSignalArgs, _ []model.LocationSignalArgs) ([]*ch.AggSignalForRange, error) {
			if len(floatArgs) > 1 {
				summarized += len(ranges)
			}
			var out []*ch.AggSignalForRange
			for i, tr := range ranges {
				require.False(t, tr.From.Before(globalFrom) || tr.To.After(globalTo))
				speed := 30.0
				if still[tr.From] {
					speed = 0
				}
				out = append(out, &ch.AggSignalForRange{SegIndex: i, SignalType: ch.FloatType, SignalIndex: 0, ValueNumber: speed})
			}
			return out, nil
		}).AnyTimes()
	mocks.CHService.EXPECT().GetEventCountsForRanges(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	repo, err := repositories.NewRepository(mocks.CHService, baseSettings)
	require.NoError(t, err)

	for limit, want := range map[int]int{1: 1, 3: 3, 4: 4, 5: 4} {
		summarized = 0
		segments, err := repo.GetSegments(context.Background(), 1, from, from.AddDate(0, 0, 8), model.DetectionMechanismIdling, nil, nil, nil, &limit, nil)
		require.NoError(t, err)
		require.Len(t, segments, want, "limit %d", limit)
		for _, seg := range segments {
			require.True(t, still[seg.Start.Timestamp])
		}
		require.LessOrEqual(t, summarized, limit, "only the page itself gets the full summary")
	}
}
