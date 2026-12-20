package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/DIMO-Network/telemetry-api/internal/opbudget"
	"github.com/stretchr/testify/require"
)

func TestSignalsBudgetGivesEveryOperationAFreshBudget(t *testing.T) {
	var seen []*opbudget.Budget
	next := func(ctx context.Context) graphql.ResponseHandler {
		seen = append(seen, opbudget.From(ctx))
		return nil
	}
	signalsBudget{}.InterceptOperation(context.Background(), next)
	signalsBudget{}.InterceptOperation(context.Background(), next)
	require.Len(t, seen, 2)
	require.NotNil(t, seen[0])
	require.NotNil(t, seen[1])
	require.NotSame(t, seen[0], seen[1])
}

type recordingTarget struct{ used []graphql.HandlerExtension }

func (r *recordingTarget) Use(e graphql.HandlerExtension)               { r.used = append(r.used, e) }
func (r *recordingTarget) SetErrorPresenter(graphql.ErrorPresenterFunc) {}

func TestSharedExtensionsIncludeTheSignalsBudget(t *testing.T) {
	var target recordingTarget
	configureGQLExtensions(&target, nil, nil, nil)
	found := false
	for _, e := range target.used {
		if _, ok := e.(signalsBudget); ok {
			found = true
		}
	}
	require.True(t, found, "the HTTP server and the MCP executor must both give operations a budget")
}

// Two aliased signals roots in one request share the response size cap: a
// cap that fits one root's response, but not two, serves a single root and
// refuses the second alias. Without the budget each root got the full cap.
func TestAliasedSignalsRootsShareTheSizeCap(t *testing.T) {
	fake := sizeFakeCH{buckets: 300, dense: 1}
	one, body := postSignals(t, signalsServer(t, fake, 1<<30), "speed(agg: AVG)")
	require.NotContains(t, body, `"errors"`)
	limit := one * 3 / 2

	twoRoots := func(h http.Handler) string {
		q := `{ a: signals(tokenId: 1, interval: "1m", from: "2026-12-17T00:00:00Z", to: "2026-12-18T00:00:00Z") { timestamp speed(agg: AVG) } ` +
			`b: signals(tokenId: 1, interval: "1m", from: "2026-12-17T00:00:00Z", to: "2026-12-18T00:00:00Z") { timestamp speed(agg: AVG) } }`
		b, err := json.Marshal(map[string]string{"query": q})
		require.NoError(t, err)
		req := withFullClaim(httptest.NewRequest(http.MethodPost, "/query", strings.NewReader(string(b))))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)
		return rec.Body.String()
	}

	withBudget := signalsServer(t, fake, limit).(*handler.Server)
	withBudget.Use(signalsBudget{})
	_, body = postSignals(t, withBudget, "speed(agg: AVG)")
	require.NotContains(t, body, `"errors"`, "one root fits the cap")
	body = twoRoots(withBudget)
	require.Contains(t, body, "use the Fetch API", "the second alias must be refused")
	require.Contains(t, body, "BAD_REQUEST")

	body = twoRoots(signalsServer(t, fake, limit))
	require.NotContains(t, body, `"errors"`, "without the budget the cap is per root")
}
