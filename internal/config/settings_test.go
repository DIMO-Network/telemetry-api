package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSubjectRateLimit(t *testing.T) {
	rps, burst, err := Settings{}.SubjectRateLimit()
	require.NoError(t, err)
	require.InDelta(t, DefaultSubjectRateLimitPerSecond, rps, 0)
	require.Equal(t, DefaultSubjectRateLimitBurst, burst)

	rps, _, err = Settings{SubjectRateLimitPerSecond: "0"}.SubjectRateLimit()
	require.NoError(t, err)
	require.Zero(t, rps, "0 turns the limit off")

	_, _, err = Settings{SubjectRateLimitPerSecond: "-1"}.SubjectRateLimit()
	require.Error(t, err)
	_, _, err = Settings{SubjectRateLimitBurst: "-5"}.SubjectRateLimit()
	require.Error(t, err)
}

func TestSignalBucketLimit(t *testing.T) {
	if got := (Settings{}).SignalBucketLimit(); got != DefaultMaxSignalBuckets {
		t.Fatalf("unset: got %d, want %d", got, DefaultMaxSignalBuckets)
	}
	if got := (Settings{MaxSignalBuckets: -5}).SignalBucketLimit(); got != DefaultMaxSignalBuckets {
		t.Fatalf("negative: got %d, want default", got)
	}
	if got := (Settings{MaxSignalBuckets: 50_000}).SignalBucketLimit(); got != 50_000 {
		t.Fatalf("override: got %d, want 50000", got)
	}
}

func TestSignalDataPointLimit(t *testing.T) {
	if got := (Settings{}).SignalDataPointLimit(); got != DefaultMaxSignalDataPoints {
		t.Fatalf("unset: got %d, want %d", got, DefaultMaxSignalDataPoints)
	}
	if got := (Settings{MaxSignalDataPoints: -1}).SignalDataPointLimit(); got != DefaultMaxSignalDataPoints {
		t.Fatalf("negative: got %d, want default", got)
	}
	if got := (Settings{MaxSignalDataPoints: 1_000}).SignalDataPointLimit(); got != 1_000 {
		t.Fatalf("override: got %d, want 1000", got)
	}
}

func TestSignalResponseByteLimit(t *testing.T) {
	if got := (Settings{}).SignalResponseByteLimit(); got != DefaultMaxSignalResponseBytes {
		t.Fatalf("unset: got %d, want %d", got, DefaultMaxSignalResponseBytes)
	}
	if got := (Settings{MaxSignalResponseBytes: -1}).SignalResponseByteLimit(); got != DefaultMaxSignalResponseBytes {
		t.Fatalf("negative: got %d, want default", got)
	}
	if got := (Settings{MaxSignalResponseBytes: 2_000}).SignalResponseByteLimit(); got != 2_000 {
		t.Fatalf("override: got %d, want 2000", got)
	}
}

func TestEventLimit(t *testing.T) {
	require.Equal(t, 10_000, Settings{}.EventLimit())
	require.Equal(t, DefaultMaxEvents, Settings{MaxEvents: -1}.EventLimit())
	require.Equal(t, 500, Settings{MaxEvents: 500}.EventLimit())
}
