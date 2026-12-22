package app

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
	"github.com/DIMO-Network/telemetry-api/internal/opbudget"
)

// signalsBudget gives every operation its own opbudget.Budget, so the
// signals data point and response size caps and the events cap hold for the
// whole operation: aliasing many root fields in one request does not multiply
// them.
type signalsBudget struct{}

var _ interface {
	graphql.HandlerExtension
	graphql.OperationInterceptor
} = signalsBudget{}

// ExtensionName returns the name of this extension.
func (signalsBudget) ExtensionName() string { return "SignalsOperationBudget" }

// Validate accepts any schema.
func (signalsBudget) Validate(graphql.ExecutableSchema) error { return nil }

// InterceptOperation puts a fresh budget in the operation's context.
func (signalsBudget) InterceptOperation(ctx context.Context, next graphql.OperationHandler) graphql.ResponseHandler {
	return next(opbudget.With(ctx))
}
