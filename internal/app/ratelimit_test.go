package app

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DIMO-Network/telemetry-api/internal/auth"
	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/require"
)

// testIssuer serves a JWKS and signs tokens the JWT middleware accepts.
type testIssuer struct {
	srv    *httptest.Server
	signer jose.Signer
}

func newTestIssuer(t *testing.T) *testIssuer {
	t.Helper()
	sk, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	jwk := jose.JSONWebKey{Key: sk.Public(), KeyID: "test", Algorithm: string(jose.RS256), Use: "sig"}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: sk},
		&jose.SignerOptions{ExtraHeaders: map[jose.HeaderKey]any{"kid": "test"}})
	require.NoError(t, err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{jwk}})
	}))
	t.Cleanup(srv.Close)
	return &testIssuer{srv: srv, signer: signer}
}

func (i *testIssuer) token(t *testing.T, sub, asset string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"aud":   []string{"dimo.zone"},
		"exp":   9722006230,
		"iat":   1721833430,
		"iss":   i.srv.URL,
		"sub":   sub,
		"asset": asset,
	})
	require.NoError(t, err)
	jws, err := i.signer.Sign(b)
	require.NoError(t, err)
	tok, err := jws.CompactSerialize()
	require.NoError(t, err)
	return tok
}

const (
	licenseA = "0x1111111111111111111111111111111111111111"
	licenseB = "0x2222222222222222222222222222222222222222"
	vehicle1 = "did:erc721:137:0xbA5738a18d83D41847dfFbDC6101d37C69c9B0cF:1"
	vehicle2 = "did:erc721:137:0xbA5738a18d83D41847dfFbDC6101d37C69c9B0cF:2"
)

// The limiter sits behind the real JWT middleware, as in New: verified
// subjects are limited, each in its own bucket; anonymous requests are not.
func TestSubjectRateLimitBehindJWT(t *testing.T) {
	iss := newTestIssuer(t)
	jwtMW, err := auth.NewJWTMiddleware(iss.srv.URL, iss.srv.URL+"/keys")
	require.NoError(t, err)
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h := jwtMW.CheckJWT(newSubjectRateLimit("test", 1, 1)(ok))

	send := func(tok string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/query", strings.NewReader(`{"query":"{__typename}"}`))
		if tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// Two vehicles of license A share A's bucket.
	require.Equal(t, http.StatusOK, send(iss.token(t, licenseA, vehicle1)).Code)
	w := send(iss.token(t, licenseA, vehicle2))
	require.Equal(t, http.StatusTooManyRequests, w.Code)
	require.Equal(t, "1", w.Header().Get("Retry-After"))
	require.Equal(t, "application/json", w.Header().Get("Content-Type"))
	require.JSONEq(t, rateLimitedBody, w.Body.String())

	// License B is unaffected.
	require.Equal(t, http.StatusOK, send(iss.token(t, licenseB, vehicle1)).Code)

	// Mobile app tokens share one non-address sub; each asset is its own bucket.
	require.Equal(t, http.StatusOK, send(iss.token(t, "dimo-driver", vehicle1)).Code)
	require.Equal(t, http.StatusOK, send(iss.token(t, "dimo-driver", vehicle2)).Code)
	require.Equal(t, http.StatusTooManyRequests, send(iss.token(t, "dimo-driver", vehicle1)).Code)

	// No token: not limited here (the edge's per-IP limit covers it).
	for range 5 {
		require.Equal(t, http.StatusOK, send("").Code)
	}
}

func TestTokenSubjectAddressCase(t *testing.T) {
	iss := newTestIssuer(t)
	jwtMW, err := auth.NewJWTMiddleware(iss.srv.URL, iss.srv.URL+"/keys")
	require.NoError(t, err)
	var got string
	h := jwtMW.CheckJWT(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = tokenSubject(r) }))
	r := httptest.NewRequest(http.MethodPost, "/query", nil)
	r.Header.Set("Authorization", "Bearer "+iss.token(t, "0xAbCdEf0000000000000000000000000000000001", vehicle1))
	h.ServeHTTP(httptest.NewRecorder(), r)
	require.Equal(t, "license:0xabcdef0000000000000000000000000000000001", got)
}
