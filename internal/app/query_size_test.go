package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql/introspection"
	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

func querySize(t *testing.T, query string) error {
	t.Helper()
	doc, err := parser.ParseQuery(&ast.Source{Input: query})
	require.NoError(t, err)
	if gqlErr := checkQuerySize(doc); gqlErr != nil {
		return gqlErr
	}
	return nil
}

// nestedFragments has levels fragments that each use the next one twice.
func nestedFragments(levels int, typ, root, leaf string) string {
	var b strings.Builder
	b.WriteString(root)
	for i := range levels {
		fmt.Fprintf(&b, " fragment f%d on %s { ...f%d ...f%d }", i, typ, i+1, i+1)
	}
	fmt.Fprintf(&b, " fragment f%d on %s { %s }", levels, typ, leaf)
	return b.String()
}

func TestQuerySize_CountsFragmentsEachTime(t *testing.T) {
	// 10 uses of a 499-field fragment and the fragment itself: 10*500 + 499.
	over := "{" + strings.Repeat(" ...f", 10) + " } fragment f on Query {" + strings.Repeat(" __typename", 499) + " }"
	require.ErrorContains(t, querySize(t, over), "the limit is 5000")

	// 9 uses: 9*500 + 499 = 4999.
	require.NoError(t, querySize(t, strings.Replace(over, " ...f", "", 1)))
}

// Every request path refuses them, before validation or the complexity limit.
func TestQuerySize_Refused(t *testing.T) {
	const tooMany = "query selects too many fields"
	for name, tc := range map[string]struct{ query, want string }{
		"introspection": {nestedFragments(60, "__Type", "{ __schema { types { ...f0 } } }", "name"), tooMany},
		"type":          {nestedFragments(60, "__Type", `{ __type(name: "Query") { ...f0 } }`, "name"), tooMany},
		"root":          {nestedFragments(60, "Query", "{ ...f0 }", "__typename"), tooMany},
		"unused":        {nestedFragments(60, "Query", "{ __typename }", "__schema { queryType { name } }"), tooMany},
		"cycle":         {"{ ...a } fragment a on Query { ...b } fragment b on Query { ...a ...b }", "within itself"},
	} {
		t.Run(name, func(t *testing.T) {
			rec := postQuery(t, newServer(transportTestSchema()), tc.query)
			require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
			require.Contains(t, rec.Body.String(), tc.want)
			require.Contains(t, rec.Body.String(), "GRAPHQL_VALIDATION_FAILED")

			_, err := limitsExecutor().Execute(context.Background(), tc.query, nil)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestQuerySize_IntrospectionPasses(t *testing.T) {
	require.NoError(t, querySize(t, introspection.Query))
}
