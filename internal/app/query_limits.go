package app

import (
	"bytes"
	"errors"
	"io"
	"net/http"

	"github.com/vektah/gqlparser/v2/validator/core"
	"github.com/vektah/gqlparser/v2/validator/rules"
)

const (
	// maxQueryTokens bounds the parser. The largest legitimate query (an MCP
	// time-series call at 100 location signals) is about 1,300 tokens.
	maxQueryTokens = 3000
	// maxQuerySelections bounds the fields a query selects with its fragments
	// expanded. The longest known query, introspection with every option on,
	// selects fewer than 500.
	maxQuerySelections = 1000
	// maxFragmentDepth bounds fragments inside fragments, with or without
	// fields between them. Introspection uses 3 levels.
	maxFragmentDepth = 5
	// maxNameLength bounds every name in a query, aliases included: they are
	// repeated in results and errors. The longest signal name has 57 characters.
	maxNameLength = 100
	// maxValidationErrors is how many validation errors one rule run reports
	// before it collapses the rest into a single summary error.
	maxValidationErrors = 20
	// maxGraphQLBodyBytes is the largest /query and /mcp request body.
	maxGraphQLBodyBytes = 1 << 20
)

// cappedValidationRules returns the default gqlparser rules with error
// reporting capped at maxValidationErrors in total across all rules, plus one
// summary error. Without the cap a small query can make a rule emit millions of
// errors. gqlgen calls this once per validation (the executor's rules func runs
// for each uncached parse), so the counter is scoped to one document. Rules
// register observers and errors are raised during a single-goroutine Walk, so a
// plain int shared by the wrapped rules is safe.
func cappedValidationRules() *rules.Rules {
	n := 0
	capped := rules.NewRules()
	for name, fn := range rules.NewDefaultRules().GetInner() {
		capped.AddRule(name, func(ev *core.Events, add core.AddErrFunc) {
			fn(ev, func(opts ...core.ErrorOption) {
				n++
				switch {
				case n <= maxValidationErrors:
					add(opts...)
				case n == maxValidationErrors+1:
					add(core.Message("too many validation errors; only the first %d are reported", maxValidationErrors))
				}
			})
		})
	}
	return capped
}

// limitBody refuses request bodies over maxGraphQLBodyBytes with 413. The body
// is read up front (at most the cap) because gqlgen reports a body read error
// as a 400 decode failure. Other read errors (client abort, timeout) are 400.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && r.Body != http.NoBody {
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxGraphQLBodyBytes))
			if err != nil {
				var tooBig *http.MaxBytesError
				if errors.As(err, &tooBig) {
					http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				} else {
					http.Error(w, "couldn't read request body", http.StatusBadRequest)
				}
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		next.ServeHTTP(w, r)
	})
}
