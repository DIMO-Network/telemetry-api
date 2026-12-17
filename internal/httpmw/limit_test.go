package httpmw

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func ok() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
}

func hit(h http.Handler, caller string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/query", nil)
	if caller != "" {
		r.Header.Set("X-Test-Caller", caller)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func testLimit() RateLimit {
	return RateLimit{
		PerSecond: 0.5, Burst: 2,
		Key: func(r *http.Request) string { return r.Header.Get("X-Test-Caller") },
	}
}

func TestRateLimitBurstThen429(t *testing.T) {
	h := testLimit().Middleware()(ok())

	require.Equal(t, http.StatusOK, hit(h, "sub-a").Code)
	require.Equal(t, http.StatusOK, hit(h, "sub-a").Code)
	w := hit(h, "sub-a")
	require.Equal(t, http.StatusTooManyRequests, w.Code)
	require.Equal(t, "2", w.Header().Get("Retry-After"))

	// Another caller has its own bucket.
	require.Equal(t, http.StatusOK, hit(h, "sub-b").Code)
}

func TestRateLimitSkipsAnonymous(t *testing.T) {
	h := testLimit().Middleware()(ok())
	for range 20 {
		require.Equal(t, http.StatusOK, hit(h, "").Code)
	}
}

func TestRateLimitReject(t *testing.T) {
	l := testLimit()
	l.Burst = 1
	l.Reject = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }
	h := l.Middleware()(ok())
	require.Equal(t, http.StatusOK, hit(h, "sub-a").Code)
	w := hit(h, "sub-a")
	require.Equal(t, http.StatusTeapot, w.Code)
	require.Equal(t, "2", w.Header().Get("Retry-After"), "Retry-After is set before Reject runs")
}

func TestRateLimitOff(t *testing.T) {
	l := testLimit()
	l.PerSecond = 0
	h := l.Middleware()(ok())
	for range 100 {
		require.Equal(t, http.StatusOK, hit(h, "sub-a").Code)
	}
}

func TestRetryAfter(t *testing.T) {
	require.Equal(t, "1", RateLimit{PerSecond: 50}.RetryAfter())
	require.Equal(t, "4", RateLimit{PerSecond: 0.25}.RetryAfter())
	require.Equal(t, "1", RateLimit{}.RetryAfter())
}

func TestParseRateLimit(t *testing.T) {
	for name, tc := range map[string]struct {
		rps, burst string
		wantRPS    float64
		wantBurst  int
		wantErr    bool
	}{
		"defaults":           {"", "", 50, 150, false},
		"set":                {"5", "7", 5, 7, false},
		"fractional":         {"0.5", "", 0.5, 150, false},
		"off":                {"0", "", 0, 150, false},
		"zero burst derives": {"3", "0", 3, 6, false},
		"spaces":             {" 4 ", " 9 ", 4, 9, false},
		"negative rps":       {"-1", "", 0, 0, true},
		"malformed rps":      {"five", "", 0, 0, true},
		"inf":                {"Inf", "", 0, 0, true},
		"nan":                {"NaN", "", 0, 0, true},
		"negative burst":     {"1", "-2", 0, 0, true},
		"malformed burst":    {"1", "1.5", 0, 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			rps, burst, err := ParseRateLimit(tc.rps, tc.burst, 50, 150)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantRPS, rps)
			require.Equal(t, tc.wantBurst, burst)
		})
	}
}
