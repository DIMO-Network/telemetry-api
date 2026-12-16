package app

import (
	"context"
	"sync"

	"github.com/99designs/gqlgen/graphql"
	"github.com/rs/zerolog"
)

// maxDeniedPathSamples caps how many denied field paths one log line lists.
const maxDeniedPathSamples = 5

// deniedFields collects the fields of one response that were refused for missing
// privileges. Fields resolve concurrently, so it is locked.
type deniedFields struct {
	mu       sync.Mutex
	count    int
	messages map[string]int
	paths    []string
}

type deniedFieldsKey struct{}

// recordDeniedField adds a refused field to the response's collection and reports
// whether there was one to add it to (false outside a request, e.g. in tests).
func recordDeniedField(ctx context.Context, message, path string) bool {
	d, ok := ctx.Value(deniedFieldsKey{}).(*deniedFields)
	if !ok {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.count++
	d.messages[message]++
	if len(d.paths) < maxDeniedPathSamples {
		d.paths = append(d.paths, path)
	}
	return true
}

// deniedFieldLogger logs one line per response for the fields it refused, instead
// of one line per field: a query asking for 10k fields it may not read used to
// write 10k error lines.
type deniedFieldLogger struct{}

var _ interface {
	graphql.HandlerExtension
	graphql.ResponseInterceptor
} = deniedFieldLogger{}

func (deniedFieldLogger) ExtensionName() string                   { return "DeniedFieldLogger" }
func (deniedFieldLogger) Validate(graphql.ExecutableSchema) error { return nil }

func (deniedFieldLogger) InterceptResponse(ctx context.Context, next graphql.ResponseHandler) *graphql.Response {
	d := &deniedFields{messages: map[string]int{}}
	resp := next(context.WithValue(ctx, deniedFieldsKey{}, d))

	d.mu.Lock()
	defer d.mu.Unlock()
	if d.count > 0 {
		zerolog.Ctx(ctx).Warn().
			Int("deniedFields", d.count).
			Any("deniedReasons", d.messages).
			Strs("deniedPathSamples", d.paths).
			Msg("unauthorized: fields refused for missing privileges")
	}
	return resp
}
