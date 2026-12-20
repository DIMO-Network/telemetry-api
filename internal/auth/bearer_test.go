package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	jwtmiddleware "github.com/auth0/go-jwt-middleware/v2"
	"github.com/auth0/go-jwt-middleware/v2/validator"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

func TestAddClaimHandlerKeepsBearerToken(t *testing.T) {
	var got string
	h := AddClaimHandler(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = BearerToken(r.Context())
	}), common.Address{})

	req := httptest.NewRequest(http.MethodPost, "/query", nil)
	req.Header.Set("Authorization", "Bearer abc.def.ghi")
	claims := &validator.ValidatedClaims{CustomClaims: &TelemetryClaim{}}
	req = req.WithContext(context.WithValue(req.Context(), jwtmiddleware.ContextKey{}, claims))
	h.ServeHTTP(httptest.NewRecorder(), req)
	require.Equal(t, "abc.def.ghi", got)

	// No validated claims (anonymous request): nothing stored.
	got = "unset"
	req = httptest.NewRequest(http.MethodPost, "/query", nil)
	req.Header.Set("Authorization", "Bearer abc.def.ghi")
	h.ServeHTTP(httptest.NewRecorder(), req)
	require.Equal(t, "", got)
}
