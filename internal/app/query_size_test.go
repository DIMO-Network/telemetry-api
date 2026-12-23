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

func sizeError(t *testing.T, query string) error {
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
	// 10 uses of a 99-field fragment and the fragment itself: 10*100 + 99.
	over := "{" + strings.Repeat(" ...f", 10) + " } fragment f on Query {" + strings.Repeat(" __typename", 99) + " }"
	require.ErrorContains(t, sizeError(t, over), "the limit is 1000")

	// 9 uses: 9*100 + 99 = 999.
	require.NoError(t, sizeError(t, strings.Replace(over, " ...f", "", 1)))
}

func TestQuerySize_FragmentDepth(t *testing.T) {
	inline := func(levels int) string {
		return "{" + strings.Repeat("... { ", levels) + "__typename" + strings.Repeat(" }", levels) + "}"
	}
	require.NoError(t, sizeError(t, inline(5)))
	require.ErrorContains(t, sizeError(t, inline(6)), "the limit is 5 levels")

	// Fields in between don't reset the count, and named fragments count too.
	require.ErrorContains(t, sizeError(t, `{ ...a } fragment a on Query { ... { __schema { ... { types { ...b } } } } }
		fragment b on __Type { ... { ofType { ... { name } } } }`), "the limit is 5 levels")
}

// Every request path refuses them, before validation or the complexity limit.
func TestQuerySize_Refused(t *testing.T) {
	const (
		tooMany = "query selects too many fields"
		tooLong = "query has a name of 101 characters"
		tooDeep = "query nests fragments too deeply"
	)
	for name, tc := range map[string]struct{ query, want string }{
		"introspection": {nestedFragments(60, "__Type", "{ __schema { types { ...f0 } } }", "name"), tooDeep},
		"type":          {nestedFragments(60, "__Type", `{ __type(name: "Query") { ...f0 } }`, "name"), tooDeep},
		"root":          {nestedFragments(60, "Query", "{ ...f0 }", "__typename"), tooDeep},
		"unused":        {nestedFragments(60, "Query", "{ __typename }", "__schema { queryType { name } }"), tooDeep},
		"wide":          {"{ __schema { queryType {" + strings.Repeat(" name", 1000) + "} } }", tooMany},
		"deep":          {"{ __schema {" + strings.Repeat("... {", 60) + "queryType { name }" + strings.Repeat("}", 60) + "} }", tooDeep},
		"long field":    {"{ " + strings.Repeat("a", 101) + " }", tooLong},
		"long alias":    {"{ " + strings.Repeat("a", 101) + ": __typename }", tooLong},
		"long argument": {"{ signalsLatest(" + strings.Repeat("a", 101) + ": 1) { lastSeen } }", tooLong},
		"same name":     {"{ __typename } fragment f on Query { __typename } fragment f on Query {" + strings.Repeat("... {", 60) + "__typename" + strings.Repeat("}", 60) + "}", tooDeep},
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

func TestQuerySize_LongestNamePasses(t *testing.T) {
	rec := postQuery(t, newServer(transportTestSchema()), "{ "+strings.Repeat("a", maxNameLength)+": __typename }")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

func TestQuerySize_IntrospectionPasses(t *testing.T) {
	require.NoError(t, sizeError(t, introspection.Query))
}
