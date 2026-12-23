package app

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/errcode"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/vektah/gqlparser/v2/lexer"
	"github.com/vektah/gqlparser/v2/parser"
)

// querySizeLimit refuses a document that selects more than maxQuerySelections
// fields, counting a fragment's fields every time it is used, that nests
// fragments deeper than maxFragmentDepth, or that has a name longer than
// maxNameLength. It runs before validation, so that
// validation, the complexity limit and field collection, whose cost grows
// faster than the query, only see small documents.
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
	src := &ast.Source{Input: params.Query}
	doc, err := parser.ParseQueryWithTokenLimit(src, maxQueryTokens)
	if err != nil {
		return nil // The executor parses it again and reports the error.
	}
	gqlErr := checkNameLengths(src)
	if gqlErr == nil {
		gqlErr = checkQuerySize(doc)
	}
	if gqlErr != nil {
		errcode.Set(gqlErr, errcode.ValidationFailed)
	}
	return gqlErr
}

// checkNameLengths checks every name in a document that parses: fields,
// aliases, fragments, types, arguments, variables, directives, enum values.
func checkNameLengths(src *ast.Source) *gqlerror.Error {
	lex := lexer.New(src)
	for {
		tok, err := lex.ReadToken()
		if err != nil || tok.Kind == lexer.EOF {
			return nil
		}
		if tok.Kind == lexer.Name && len(tok.Value) > maxNameLength {
			return gqlerror.Errorf("query has a name of %d characters; the limit is %d", len(tok.Value), maxNameLength)
		}
	}
}

func checkQuerySize(doc *ast.QueryDocument) *gqlerror.Error {
	s := querySizer{fragments: doc.Fragments, sizes: make(map[string]querySize, len(doc.Fragments))}
	var total querySize
	for _, op := range doc.Operations {
		total = total.with(s.selections(op.SelectionSet))
	}
	// Fragments are validated on their own too: unused ones, and each one of
	// those that share a name.
	for _, f := range doc.Fragments {
		total = total.with(s.selections(f.SelectionSet).inFragment())
	}
	switch {
	case s.cycle != "":
		return gqlerror.Errorf("Cannot spread fragment %q within itself.", s.cycle)
	case total.depth > maxFragmentDepth:
		return gqlerror.Errorf("query nests fragments too deeply; the limit is %d levels", maxFragmentDepth)
	case total.selections > maxQuerySelections:
		return gqlerror.Errorf("query selects too many fields; the limit is %d, counting a fragment each time it is used", maxQuerySelections)
	}
	return nil
}

// querySize is the size of a part of a query with its fragments expanded.
type querySize struct {
	selections int // capped at maxQuerySelections+1
	depth      int // the most fragments, named or inline, inside each other
}

// with adds a part next to this one.
func (q querySize) with(part querySize) querySize {
	return querySize{min(q.selections+part.selections, maxQuerySelections+1), max(q.depth, part.depth)}
}

// inFragment is the size of a fragment with this content.
func (q querySize) inFragment() querySize {
	return querySize{q.selections, q.depth + 1}
}

// querySizer measures selections. Each fragment is measured once and its size
// reused.
type querySizer struct {
	fragments ast.FragmentDefinitionList
	sizes     map[string]querySize
	cycle     string
}

// measuring marks a fragment whose size is being worked out.
var measuring = querySize{selections: -1}

func (s *querySizer) selections(set ast.SelectionSet) querySize {
	var size querySize
	for _, sel := range set {
		size = size.with(querySize{selections: 1})
		switch sel := sel.(type) {
		case *ast.Field:
			size = size.with(s.selections(sel.SelectionSet))
		case *ast.InlineFragment:
			size = size.with(s.selections(sel.SelectionSet).inFragment())
		case *ast.FragmentSpread:
			size = size.with(s.fragment(sel.Name))
		}
	}
	return size
}

func (s *querySizer) fragment(name string) querySize {
	if size, ok := s.sizes[name]; ok {
		if size == measuring {
			s.cycle = name
			return querySize{}
		}
		return size
	}
	def := s.fragments.ForName(name)
	if def == nil {
		return querySize{} // Validation reports it.
	}
	s.sizes[name] = measuring
	size := s.selections(def.SelectionSet).inFragment()
	s.sizes[name] = size
	return size
}
