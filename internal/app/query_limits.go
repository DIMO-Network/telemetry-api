package app

import (
	"bytes"
	"io"
	"net/http"

	"github.com/vektah/gqlparser/v2/validator/core"
	"github.com/vektah/gqlparser/v2/validator/rules"
)

const (
	// maxQueryTokens bounds the parser. The largest legitimate query (an MCP
	// time-series call at 100 location signals) is about 1,300 tokens.
	maxQueryTokens = 3000
	// maxValidationErrors is how many validation errors one rule run reports
	// before it collapses the rest into a single summary error.
	maxValidationErrors = 20
	// maxGraphQLBodyBytes is the largest /query and /mcp request body.
	maxGraphQLBodyBytes = 1 << 20
)

// cappedValidationRules returns the default gqlparser rules with each rule's
// error reporting capped at maxValidationErrors, plus one summary error. Without
// the cap a small query can make a rule emit millions of errors.
func cappedValidationRules() *rules.Rules {
	capped := rules.NewRules()
	for name, fn := range rules.NewDefaultRules().GetInner() {
		capped.AddRule(name, func(ev *core.Events, add core.AddErrFunc) {
			// Rules run one at a time on one goroutine, so a plain counter is safe.
			n := 0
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
// as a 400 decode failure.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && r.Body != http.NoBody {
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxGraphQLBodyBytes))
			if err != nil {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		next.ServeHTTP(w, r)
	})
}
