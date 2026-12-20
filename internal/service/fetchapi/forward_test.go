package fetchapi

import (
	"context"
	"testing"

	"github.com/DIMO-Network/telemetry-api/internal/auth"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

func TestForwardBearerToken(t *testing.T) {
	var got metadata.MD
	invoker := func(ctx context.Context, _ string, _, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
		got, _ = metadata.FromOutgoingContext(ctx)
		return nil
	}

	require.NoError(t, ForwardBearerToken(auth.WithBearerToken(context.Background(), "abc.def.ghi"), "/m", nil, nil, nil, invoker))
	require.Equal(t, []string{"Bearer abc.def.ghi"}, got.Get("authorization"))

	got = nil
	require.NoError(t, ForwardBearerToken(context.Background(), "/m", nil, nil, nil, invoker))
	require.Empty(t, got.Get("authorization"), "no token, nothing sent")
}
