package app

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/errcode"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/vektah/gqlparser/v2/parser"
)

// querySizeLimit refuses a document that selects more than maxQuerySelections
// fields, counting a fragment's fields every time it is used. It runs before
// validation, so validation and the complexity limit only see documents of a
// bounded size.
type querySizeLimit struct{}

var _ interface {
	graphql.HandlerExtension
	graphql.OperationParameterMutator
} = querySizeLimit{}

// ExtensionName returns the name of this extension.
func (querySizeLimit) ExtensionName() string { return "QuerySizeLimit" }

// Validate accepts any schema.
func (querySizeLimit) Validate(graphql.ExecutableSchema) error { return nil }

// MutateOperationParameters changes nothing; it only checks the query's size.
func (querySizeLimit) MutateOperationParameters(_ context.Context, params *graphql.RawParams) *gqlerror.Error {
	doc, err := parser.ParseQueryWithTokenLimit(&ast.Source{Input: params.Query}, maxQueryTokens)
	if err != nil {
		return nil // The executor parses it again and reports the error.
	}
	gqlErr := checkQuerySize(doc)
	if gqlErr != nil {
		errcode.Set(gqlErr, errcode.ValidationFailed)
	}
	return gqlErr
}

func checkQuerySize(doc *ast.QueryDocument) *gqlerror.Error {
	s := querySizer{fragments: doc.Fragments, sizes: make(map[string]int, len(doc.Fragments))}
	total := 0
	for _, op := range doc.Operations {
		total = min(total+s.selections(op.SelectionSet), maxQuerySelections+1)
	}
	// Fragments are validated on their own too, used or not.
	for _, f := range doc.Fragments {
		total = min(total+s.fragment(f.Name), maxQuerySelections+1)
	}
	if s.cycle != "" {
		return gqlerror.Errorf("Cannot spread fragment %q within itself.", s.cycle)
	}
	if total > maxQuerySelections {
		return gqlerror.Errorf("query selects too many fields; the limit is %d, counting a fragment each time it is used", maxQuerySelections)
	}
	return nil
}

// querySizer counts selections with fragments expanded. Each fragment is
// counted once and its size reused; counts stop at maxQuerySelections+1.
type querySizer struct {
	fragments ast.FragmentDefinitionList
	sizes     map[string]int
	cycle     string
}

// measuring marks a fragment whose size is being worked out.
const measuring = -1

func (s *querySizer) selections(set ast.SelectionSet) int {
	n := 0
	for _, sel := range set {
		n++
		switch sel := sel.(type) {
		case *ast.Field:
			n += s.selections(sel.SelectionSet)
		case *ast.InlineFragment:
			n += s.selections(sel.SelectionSet)
		case *ast.FragmentSpread:
			n += s.fragment(sel.Name)
		}
		n = min(n, maxQuerySelections+1)
	}
	return n
}

func (s *querySizer) fragment(name string) int {
	size, ok := s.sizes[name]
	if ok {
		if size == measuring {
			s.cycle = name
			return 0
		}
		return size
	}
	def := s.fragments.ForName(name)
	if def == nil {
		return 0 // Validation reports it.
	}
	s.sizes[name] = measuring
	size = s.selections(def.SelectionSet)
	s.sizes[name] = size
	return size
}
