package pricing_test

import (
	"context"
	"strings"
	"testing"

	"github.com/DIMO-Network/telemetry-api/internal/graph"
	"github.com/DIMO-Network/telemetry-api/internal/pricing"
	"github.com/vektah/gqlparser/v2/ast"
)

// Every top-level query must be priceable: an unpriced field makes the cost
// calculation fail, and the DCT middleware then skips charging the query.
func TestEveryQueryFieldHasACost(t *testing.T) {
	t.Parallel()

	schema := graph.NewExecutableSchema(graph.Config{}).Schema()
	calc := pricing.NewCostCalculator(*pricing.DefaultPricingConfig())

	for _, field := range schema.Query.Fields {
		if strings.HasPrefix(field.Name, "__") {
			continue // introspection
		}
		op := &ast.OperationDefinition{
			Operation:    ast.Query,
			SelectionSet: ast.SelectionSet{&ast.Field{Name: field.Name, Alias: field.Name, Definition: field}},
		}
		if _, err := calc.CalculateQueryCost(context.Background(), op, nil); err != nil && isUnpriced(err) {
			t.Errorf("query %q has no base cost: %v", field.Name, err)
		}
	}
}

// isUnpriced reports a missing base cost. Fields priced from their arguments
// (signals, events) fail here for want of arguments, which is not what this
// test checks.
func isUnpriced(err error) bool {
	return strings.Contains(err.Error(), "base cost not found for field")
}

// Introspection is free: it must not fail the cost calculation.
func TestIntrospectionIsFree(t *testing.T) {
	t.Parallel()

	calc := pricing.NewCostCalculator(*pricing.DefaultPricingConfig())
	for _, name := range []string{"__type", "__schema", "__typename"} {
		op := &ast.OperationDefinition{
			Operation:    ast.Query,
			SelectionSet: ast.SelectionSet{&ast.Field{Name: name, Alias: name}},
		}
		if _, err := calc.CalculateQueryCost(context.Background(), op, nil); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
