package opbudget

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFromWithoutBudget(t *testing.T) {
	require.Nil(t, From(context.Background()))
}

func TestWithGivesEachOperationItsOwnBudget(t *testing.T) {
	a := From(With(context.Background()))
	b := From(With(context.Background()))
	require.NotNil(t, a)
	require.NotNil(t, b)
	require.NotSame(t, a, b)

	require.EqualValues(t, 3, a.AddRows(3))
	require.EqualValues(t, 1, b.AddRows(1))
	require.EqualValues(t, 10, a.AddBytes(10))
	require.EqualValues(t, 3, a.AddRows(0), "rows and bytes are counted apart")
}

func TestBudgetIsSafeForConcurrentFields(t *testing.T) {
	b := From(With(context.Background()))
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			for range 1000 {
				b.AddRows(1)
				b.AddBytes(2)
			}
		})
	}
	wg.Wait()
	require.EqualValues(t, 50_000, b.AddRows(0))
	require.EqualValues(t, 100_000, b.AddBytes(0))
}
