package app

import (
	"net/http"
	"strings"

	"github.com/DIMO-Network/telemetry-api/internal/auth"
	"github.com/DIMO-Network/telemetry-api/internal/httpmw"
	"github.com/ethereum/go-ethereum/common"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var rateLimitedTotal = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "telemetry_requests_rate_limited_total",
	Help: "HTTP requests refused (429) by the per-subject rate limit, by endpoint.",
}, []string{"endpoint"})

// rateLimitedBody is the 429 body: GraphQL-shaped, so GraphQL clients surface
// it like any other error.
const rateLimitedBody = `{"errors":[{"message":"rate limit exceeded","extensions":{"code":"TOO_MANY_REQUESTS"}}]}` + "\n"

// tokenSubject is the rate-limit key, from the verified JWT. token-exchange
// sets sub to the developer license address the token was issued to (the
// identity DCX billing and query recording use), so every vehicle token of one
// license shares one bucket. Tokens for the DIMO mobile app instead all carry
// the same non-address sub ("dimo-driver"); keying on it alone would put every
// app user in one bucket, so a sub that is not an address is keyed together
// with the token's asset (the vehicle or account). Requests without verified
// claims (CheckJWT lets anonymous requests through) get "" and are not
// limited.
func tokenSubject(r *http.Request) string {
	claims, ok := auth.GetValidatedClaims(r.Context())
	if !ok {
		return ""
	}
	sub := claims.RegisteredClaims.Subject
	if common.IsHexAddress(sub) {
		return "license:" + strings.ToLower(sub)
	}
	asset := ""
	if tc, ok := claims.CustomClaims.(*auth.TelemetryClaim); ok {
		asset = tc.Asset
	}
	return "subject:" + sub + "|" + asset
}

// newSubjectRateLimit is the per-subject limit for one endpoint: perSecond
// requests a second with bursts of burst, per pod. perSecond <= 0 is off.
// Run it after CheckJWT so the subject it keys on is verified.
func newSubjectRateLimit(endpoint string, perSecond float64, burst int) func(http.Handler) http.Handler {
	rejected := rateLimitedTotal.WithLabelValues(endpoint)
	return httpmw.RateLimit{
		PerSecond: perSecond,
		Burst:     burst,
		Key:       tokenSubject,
		Reject: func(w http.ResponseWriter, _ *http.Request) {
			rejected.Inc()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(rateLimitedBody))
		},
	}.Middleware()
}
