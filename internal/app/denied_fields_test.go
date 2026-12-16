package app

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/DIMO-Network/telemetry-api/internal/auth"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

// A response that refuses many fields logs one line, not one per field, and each
// field still gets its error.
func TestDeniedFieldsLoggedOncePerResponse(t *testing.T) {
	var logs bytes.Buffer
	ctx := zerolog.New(&logs).WithContext(context.Background())

	const fields = 500
	presented := make([]*gqlerror.Error, fields)
	deniedFieldLogger{}.InterceptResponse(ctx, func(ctx context.Context) *graphql.Response {
		var wg sync.WaitGroup
		for i := range fields {
			wg.Go(func() {
				err := gqlerror.WrapPath(ast.Path{ast.PathName("signalsLatest"), ast.PathIndex(i)}, auth.MissingPrivilegeError("privilege:GetLocationHistory"))
				presented[i] = errorPresenter(ctx, err)
			})
		}
		wg.Wait()
		return &graphql.Response{}
	})

	for _, e := range presented {
		require.NotNil(t, e)
		require.Contains(t, e.Message, "privilege:GetLocationHistory")
	}
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	require.Len(t, lines, 1, logs.String())
	require.Contains(t, lines[0], `"deniedFields":500`)
	require.Contains(t, lines[0], `"level":"warn"`)
}

// Outside a request (no collector) the error is still logged, as before.
func TestDeniedFieldOutsideResponseIsLogged(t *testing.T) {
	var logs bytes.Buffer
	ctx := zerolog.New(&logs).WithContext(context.Background())
	_ = errorPresenter(ctx, gqlerror.WrapPath(ast.Path{ast.PathName("x")}, auth.MissingPrivilegeError("privilege:GetLocationHistory")))
	require.Contains(t, logs.String(), "privilege:GetLocationHistory")
}

// Responses without refused fields log nothing extra.
func TestNoDeniedFieldsNoLine(t *testing.T) {
	var logs bytes.Buffer
	ctx := zerolog.New(&logs).WithContext(context.Background())
	deniedFieldLogger{}.InterceptResponse(ctx, func(context.Context) *graphql.Response { return &graphql.Response{} })
	require.Empty(t, logs.String())
}
