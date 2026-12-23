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
