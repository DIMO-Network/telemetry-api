package ch

import (
	"context"
	"testing"

	"github.com/DIMO-Network/telemetry-api/internal/opbudget"
	"github.com/stretchr/testify/require"
)

func TestOverDataPointCapPerCall(t *testing.T) {
	s := &Service{maxDataPoints: 3}
	require.False(t, s.overDataPointCap(nil, 0))
	require.False(t, s.overDataPointCap(nil, 2), "the third row is at the cap")
	require.True(t, s.overDataPointCap(nil, 3), "the fourth row is over it")
}

func TestOverDataPointCapSharedByTheOperation(t *testing.T) {
	s := &Service{maxDataPoints: 3}
	budget := opbudget.From(opbudget.With(context.Background()))
	// Two aliased signals roots in one operation: the first reads 2 rows, the
	// second may read only 1 more.
	require.False(t, s.overDataPointCap(budget, 0))
	require.False(t, s.overDataPointCap(budget, 1))
	require.False(t, s.overDataPointCap(budget, 0))
	require.True(t, s.overDataPointCap(budget, 1))
}

func TestOverDataPointCapDisabled(t *testing.T) {
	s := &Service{}
	require.False(t, s.overDataPointCap(nil, 1_000_000))
}
