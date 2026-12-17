package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/executor"
	"github.com/DIMO-Network/server-garage/pkg/gql/errorhandler"
	"github.com/DIMO-Network/server-garage/pkg/mcpserver"
	"github.com/DIMO-Network/telemetry-api/internal/auth"
	"github.com/DIMO-Network/telemetry-api/internal/dtcmiddleware"
	"github.com/DIMO-Network/telemetry-api/internal/graph"
	"github.com/DIMO-Network/telemetry-api/internal/graph/model"
	"github.com/DIMO-Network/telemetry-api/internal/pricing"
	"github.com/DIMO-Network/telemetry-api/internal/queryRecorder"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

// secretText is what a raw ClickHouse failure looks like: an internal address
// and driver detail a caller must never see.
const secretText = "clickhouse [dial] 10.0.3.7:9440: i/o timeout"

// stubQuery answers availableSignals with the error resolverErr gives.
type stubQuery struct {
	graph.QueryResolver
	resolverErr func(ctx context.Context) error
}

func (q stubQuery) AvailableSignals(ctx context.Context, _ int, _ *model.SignalFilter) ([]string, error) {
	if q.resolverErr != nil {
		return nil, q.resolverErr(ctx)
	}
	return []string{"speed"}, nil
}

type stubRoot struct {
	graph.ResolverRoot
	query graph.QueryResolver
}

func (r stubRoot) Query() graph.QueryResolver { return r.query }

// newStubSchema builds the real schema with availableSignals answered by
// resolverErr and @requiresVehicleToken refusing with directiveErr.
func newStubSchema(resolverErr func(context.Context) error, directiveErr error) graphql.ExecutableSchema {
	cfg := graph.Config{Resolvers: stubRoot{
		ResolverRoot: &graph.Resolver{},
		query:        stubQuery{resolverErr: resolverErr},
	}}
	cfg.Directives.RequiresVehicleToken = func(ctx context.Context, _ any, next graphql.Resolver) (any, error) {
		if directiveErr != nil {
			return nil, directiveErr
		}
		return next(ctx)
	}
	cfg.Directives.RequiresAllOfPrivileges = auth.AllOfPrivilegeCheck
	cfg.Directives.RequiresOneOfPrivilege = auth.OneOfPrivilegeCheck
	cfg.Directives.IsSignal = noOp
	cfg.Directives.HasAggregation = noOp
	return graph.NewExecutableSchema(cfg)
}

type presentedError struct {
	Message    string         `json:"message"`
	Extensions map[string]any `json:"extensions"`
}

type gqlResponse struct {
	Errors []presentedError `json:"errors"`
}

const availableSignalsQuery = `{ availableSignals(tokenId: 1) }`

// entryPoints runs a query through each GraphQL entry point the app serves,
// configured exactly as New configures them, and returns the raw response body.
var entryPoints = map[string]func(t *testing.T, ctx context.Context, es graphql.ExecutableSchema) []byte{
	"http": func(t *testing.T, ctx context.Context, es graphql.ExecutableSchema) []byte {
		srv := newServer(es)
		configureGQLExtensions(srv, dtcmiddleware.NewDCT(nil, &pricing.CostCalculator{}), queryRecorder.New(), nil)

		body, err := json.Marshal(map[string]string{"query": availableSignalsQuery})
		require.NoError(t, err)
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/query", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec.Body.Bytes()
	},
	"mcp": func(t *testing.T, ctx context.Context, es graphql.ExecutableSchema) []byte {
		exec := mcpserver.NewGQLGenExecutor(es, func(e *executor.Executor) {
			configureGQLExtensions(e, dtcmiddleware.NewDCT(nil, &pricing.CostCalculator{}), queryRecorder.New(), nil)
		})
		out, err := exec.Execute(ctx, availableSignalsQuery, nil)
		require.NoError(t, err)
		return out
	},
}

func TestRawErrorsAreMasked(t *testing.T) {
	tests := []struct {
		name         string
		resolverErr  func(context.Context) error
		directiveErr error
		wantMessage  string
		wantCode     string
	}{
		{
			name: "raw resolver error",
			resolverErr: func(context.Context) error {
				return fmt.Errorf("failed querying clickhouse: %w", errors.New(secretText))
			},
			wantMessage: errorhandler.InternalErrorMessage,
			wantCode:    errorhandler.CodeInternalServerError,
		},
		{
			name:         "raw directive error",
			directiveErr: fmt.Errorf("dial tcp 10.0.3.7:9440: connect: connection refused: %s", secretText),
			wantMessage:  errorhandler.InternalErrorMessage,
			wantCode:     errorhandler.CodeInternalServerError,
		},
		{
			name: "coded error passes unchanged",
			resolverErr: func(ctx context.Context) error {
				return errorhandler.NewBadRequestErrorWithMsg(ctx, errors.New(secretText), "interval is not a positive integer")
			},
			wantMessage: "interval is not a positive integer",
			wantCode:    errorhandler.CodeBadRequest,
		},
		{
			name: "coded error wrapped in raw text passes as the inner error",
			resolverErr: func(ctx context.Context) error {
				return fmt.Errorf("%s: %w", secretText, errorhandler.NewBadRequestErrorWithMsg(ctx, nil, "limit must be between 1 and 200"))
			},
			wantMessage: "limit must be between 1 and 200",
			wantCode:    errorhandler.CodeBadRequest,
		},
		{
			name:         "unauthorized keeps its message",
			directiveErr: auth.MissingPrivilegeError("privilege:GetLocationHistory"),
			wantMessage:  "unauthorized: missing required privilege(s) privilege:GetLocationHistory",
			wantCode:     errorhandler.CodeUnauthorized,
		},
		{
			name: "client disconnect is still REQUEST_CANCELED",
			resolverErr: func(context.Context) error {
				return fmt.Errorf("failed querying clickhouse: %w", context.Canceled)
			},
			wantMessage: "request canceled by client",
			wantCode:    "REQUEST_CANCELED",
		},
	}
	for entry, run := range entryPoints {
		for _, tt := range tests {
			t.Run(entry+"/"+tt.name, func(t *testing.T) {
				var logs bytes.Buffer
				ctx := zerolog.New(&logs).WithContext(context.Background())

				body := run(t, ctx, newStubSchema(tt.resolverErr, tt.directiveErr))

				require.NotContains(t, string(body), "10.0.3.7", "raw error reached the client: %s", body)
				require.NotContains(t, string(body), "clickhouse", "raw error reached the client: %s", body)
				var resp gqlResponse
				require.NoError(t, json.Unmarshal(body, &resp), string(body))
				require.Len(t, resp.Errors, 1, string(body))
				require.True(t, strings.HasPrefix(resp.Errors[0].Message, tt.wantMessage), "message %q", resp.Errors[0].Message)
				require.Equal(t, tt.wantCode, resp.Errors[0].Extensions["code"], string(body))

				// The original error is still logged for us.
				if tt.wantCode == errorhandler.CodeInternalServerError {
					require.Contains(t, logs.String(), "10.0.3.7")
				}
			})
		}
	}
}

// A refused field still goes through the once-per-response denied-field log on
// both entry points, not one error line per field.
func TestUnauthorizedStillDedupedAfterMasking(t *testing.T) {
	for entry, run := range entryPoints {
		t.Run(entry, func(t *testing.T) {
			var logs bytes.Buffer
			ctx := zerolog.New(&logs).WithContext(context.Background())

			_ = run(t, ctx, newStubSchema(nil, auth.MissingPrivilegeError("privilege:GetLocationHistory")))

			var denied, errLines int
			for line := range strings.SplitSeq(strings.TrimSpace(logs.String()), "\n") {
				if strings.Contains(line, `"deniedFields":1`) {
					denied++
				}
				if strings.Contains(line, `"level":"error"`) && strings.Contains(line, "privilege:GetLocationHistory") {
					errLines++
				}
			}
			require.Equal(t, 1, denied, logs.String())
			require.Zero(t, errLines, logs.String())
		})
	}
}

// What errorPresenter matches on survives masking: the UnauthorizedError and
// context.Canceled stay in the masked error's chain.
func TestMaskKeepsErrorChain(t *testing.T) {
	ctx := context.Background()

	masked := maskRawErrors.Mask(ctx, fmt.Errorf("directive: %w", auth.MissingPrivilegeError("privilege:GetVINCredential")))
	var unauthorized auth.UnauthorizedError
	require.ErrorAs(t, masked, &unauthorized)
	var gqlErr *gqlerror.Error
	require.ErrorAs(t, masked, &gqlErr)
	require.Equal(t, "unauthorized: missing required privilege(s) privilege:GetVINCredential", gqlErr.Message)
	require.Equal(t, errorhandler.CodeUnauthorized, errorhandler.ErrCode(gqlErr))

	masked = maskRawErrors.Mask(ctx, fmt.Errorf("failed querying clickhouse: %w", context.Canceled))
	require.ErrorIs(t, masked, context.Canceled)
	require.Equal(t, "REQUEST_CANCELED", errorhandler.ErrCode(errorPresenter(ctx, masked)))
}
