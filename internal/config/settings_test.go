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
