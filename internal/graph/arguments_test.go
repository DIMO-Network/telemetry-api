package graph

import (
	"context"
	"testing"
	"time"

	"github.com/DIMO-Network/server-garage/pkg/gql/errorhandler"
	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

// A bad interval is the caller's mistake: it comes back coded BAD_REQUEST with
// the parse message, so MaskRawErrors lets it through instead of masking it.
func TestBadIntervalIsCodedBadRequest(t *testing.T) {
	to := time.Now()
	_, err := aggregationArgsFromContext(context.Background(), 1, "1 fortnight", to.Add(-time.Hour), to, nil)
	require.Error(t, err)

	var gqlErr *gqlerror.Error
	require.ErrorAs(t, err, &gqlErr)
	require.Equal(t, errorhandler.CodeBadRequest, errorhandler.ErrCode(gqlErr))
	require.Equal(t, `failed parsing interval: time: unknown unit " fortnight" in duration "1 fortnight"`, gqlErr.Message)
}
