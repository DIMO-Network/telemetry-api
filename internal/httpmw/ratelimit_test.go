package httpmw

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKeyedLimiterPerKey(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := NewKeyedLimiter(5, 10, 1000)
	l.now = func() time.Time { return now }

	for i := range 10 {
		assert.True(t, l.Allow("0xdev-a"), "burst request %d", i)
	}
	assert.False(t, l.Allow("0xdev-a"), "the 11th request in the same instant is over the burst")
	assert.True(t, l.Allow("0xdev-b"), "another key has its own bucket")

	now = now.Add(time.Second)
	for i := range 5 {
		assert.True(t, l.Allow("0xdev-a"), "refilled request %d", i)
	}
	assert.False(t, l.Allow("0xdev-a"), "one second refills 5, no more")
}

func TestKeyedLimiterStaysBounded(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	const maxKeys = 640
	l := NewKeyedLimiter(5, 10, maxKeys)
	l.now = func() time.Time { return now }

	// Every bucket stays hot (each key spends its whole burst), so eviction
	// has to drop in-use buckets too.
	for i := range 20 * maxKeys {
		key := fmt.Sprintf("caller-%d", i)
		for range 10 {
			l.Allow(key)
		}
		if n := l.Len(); n > maxKeys {
			t.Fatalf("after %d keys the limiter tracks %d, over its bound of %d", i+1, n, maxKeys)
		}
	}
	assert.LessOrEqual(t, l.Len(), maxKeys)
	assert.Positive(t, l.Len())
}

// Idle buckets (refilled to their burst) are the first to go when a shard is
// full, so a busy caller keeps its spent bucket and cannot reset its limit by
// waiting for others to arrive.
func TestKeyedLimiterEvictsIdleFirst(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := NewKeyedLimiter(1, 2, 2*limiterShards) // two keys per shard
	l.now = func() time.Time { return now }

	// Find three keys that share a shard.
	keys := []string{"busy"}
	for i := 0; len(keys) < 3; i++ {
		if k := fmt.Sprintf("k%d", i); l.shard(k) == l.shard(keys[0]) {
			keys = append(keys, k)
		}
	}
	busy, idle, newcomer := keys[0], keys[1], keys[2]

	require.True(t, l.Allow(idle))
	now = now.Add(2 * time.Second) // idle refills to its burst
	require.True(t, l.Allow(busy))
	require.True(t, l.Allow(busy))
	require.False(t, l.Allow(busy), "busy has spent its burst")

	require.True(t, l.Allow(newcomer), "the shard is full: the idle bucket makes room")
	require.Equal(t, 2, l.Len())
	require.False(t, l.Allow(busy), "busy kept its spent bucket")
}

func TestKeyedLimiterConcurrent(t *testing.T) {
	l := NewKeyedLimiter(1000, 1000, 100)
	var wg sync.WaitGroup
	for g := range 16 {
		wg.Go(func() {
			for i := range 500 {
				l.Allow(fmt.Sprintf("g%d-%d", g, i%50))
			}
		})
	}
	wg.Wait()
	assert.LessOrEqual(t, l.Len(), 2*limiterShards) // 100 keys rounds up to 2 per shard
}
