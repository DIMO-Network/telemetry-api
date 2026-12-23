package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"text/template"

	"github.com/DIMO-Network/server-garage/pkg/mcpserver"
	"github.com/DIMO-Network/telemetry-api/internal/graph"
	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/lexer"
)

func postQuery(t *testing.T, h http.Handler, query string) *httptest.ResponseRecorder {
	t.Helper()
	body := fmt.Sprintf(`{"query":%q}`, query)
	req := httptest.NewRequest(http.MethodPost, "/query", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func limitsExecutor() mcpserver.GraphQLExecutor {
	return newMCPExecutor(transportTestSchema(), nil)
}

// cappedQuery is the shape from the 2026-12 audit: alternating aliases of two
// different fields under one object conflict pairwise, so validation emits one
// error per pair.
func cappedQuery() string {
	var b strings.Builder
	b.WriteString("{ signalsLatest(tokenId: 1) {")
	for range 300 {
		b.WriteString(" a:lastSeen a:__typename")
	}
	b.WriteString(" } }")
	return b.String()
}

func TestQueryLimits_TokenLimit(t *testing.T) {
	q := "{" + strings.Repeat("__typename ", maxQueryTokens) + "}"

	rec := postQuery(t, newServer(transportTestSchema()), q)
	require.Contains(t, rec.Body.String(), "exceeded token limit")

	_, err := limitsExecutor().Execute(context.Background(), q, nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "exceeded token limit")
}

func TestQueryLimits_ValidationErrorCap(t *testing.T) {
	q := cappedQuery()
	const summary = "too many validation errors; only the first 20 are reported"

	rec := postQuery(t, newServer(transportTestSchema()), q)
	require.Less(t, rec.Body.Len(), 16<<10)
	require.Equal(t, 1, strings.Count(rec.Body.String(), summary))
	var resp struct {
		Errors []struct{ Message string }
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Len(t, resp.Errors, maxValidationErrors+1)
	require.Equal(t, summary, resp.Errors[maxValidationErrors].Message)
	require.Less(t, strings.Index(rec.Body.String(), "fields conflict"), strings.Index(rec.Body.String(), summary))

	_, err := limitsExecutor().Execute(context.Background(), q, nil)
	require.Error(t, err)
	require.Equal(t, maxValidationErrors, strings.Count(err.Error(), "conflict"))
	require.True(t, strings.HasSuffix(err.Error(), summary), err.Error())
}

func TestQueryLimits_BodyCap(t *testing.T) {
	h := limitBody(newServer(transportTestSchema()))
	prefix := `{"query":"{ __typename }","variables":{"x":"`
	for _, size := range []int{maxGraphQLBodyBytes + 1, maxGraphQLBodyBytes * 2} {
		pad := strings.Repeat("a", size-len(prefix)-3)
		body := prefix + pad + `"}}`
		require.Greater(t, len(body), maxGraphQLBodyBytes)

		// Known length and chunked (unknown length) bodies are both refused.
		for _, reader := range []io.Reader{strings.NewReader(body), io.MultiReader(strings.NewReader(body))} {
			req := httptest.NewRequest(http.MethodPost, "/query", reader)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			require.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
		}
	}

	// A request under the cap still works.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/query", bytes.NewReader([]byte(`{"query":"{ __typename }"}`)))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "__typename")
}

func countTokens(t *testing.T, q string) int {
	t.Helper()
	lex := lexer.New(&ast.Source{Input: q})
	n := 0
	for {
		tok, err := lex.ReadToken()
		require.NoError(t, err)
		if tok.Kind == lexer.EOF {
			return n
		}
		n++
	}
}

// The largest legitimate queries are the MCP overrides at 100 entries, every
// one a location signal with an alias. They must pass the parser token limit.
func TestQueryLimits_RealQueryPasses(t *testing.T) {
	tools, err := graph.OverrideMCPTools(graph.MCPTools)
	require.NoError(t, err)

	for _, name := range []string{"telemetry_get_signals_time_series", "telemetry_get_latest_signals"} {
		var tool mcpserver.ToolDefinition
		for _, tl := range tools {
			if tl.Name == name {
				tool = tl
			}
		}
		require.NotEmpty(t, tool.Name)

		reqs := make([]any, 0, 100)
		names := make([]any, 0, 100)
		for i := range 100 {
			if i%2 == 0 {
				reqs = append(reqs, map[string]any{"name": "currentLocationApproximateCoordinates", "agg": "FIRST"})
			} else {
				reqs = append(reqs, map[string]any{"name": "currentLocationCoordinates", "agg": "LAST"})
			}
			names = append(names, "currentLocationCoordinates")
		}
		tmpl, err := template.New(name).Parse(tool.SelectionTemplate)
		require.NoError(t, err)
		var sel strings.Builder
		require.NoError(t, tmpl.Execute(&sel, map[string]any{"signalRequests": reqs, "signalNames": names}))
		q := strings.Replace(tool.Query, mcpserver.SelectionPlaceholder, sel.String(), 1)

		require.Less(t, countTokens(t, q), maxQueryTokens, name)
		require.NoError(t, sizeError(t, q), name)

		// Both entry points get past the parser (they fail later at execution
		// or validation, never on the token limit).
		rec := postQuery(t, newServer(transportTestSchema()), q)
		require.NotContains(t, rec.Body.String(), "exceeded token limit", name)
		_, err = limitsExecutor().Execute(context.Background(), q, nil)
		if err != nil {
			require.NotContains(t, err.Error(), "exceeded token limit", name)
		}
	}
}

// A query that trips two different rules (FieldsOnCorrectType via unknown
// fields, KnownArgumentNames via unknown arguments) is capped in total, not per
// rule, and the counter does not carry over between validations.
func TestQueryLimits_ValidationErrorCapIsTotal(t *testing.T) {
	var b strings.Builder
	b.WriteString("{")
	for i := range 100 {
		fmt.Fprintf(&b, " nope%d", i)
	}
	for i := range 100 {
		fmt.Fprintf(&b, " __typename%d: __typename(bogus: %d)", i, i)
	}
	b.WriteString(" }")

	for range 2 {
		rec := postQuery(t, newServer(transportTestSchema()), b.String())
		var resp struct {
			Errors []struct {
				Message string
				Rule    string
			}
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Len(t, resp.Errors, maxValidationErrors+1)
		require.Equal(t, "too many validation errors; only the first 20 are reported", resp.Errors[maxValidationErrors].Message)
	}
}
