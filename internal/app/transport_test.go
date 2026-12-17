package app

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/DIMO-Network/telemetry-api/internal/graph"
	"github.com/stretchr/testify/require"
)

func transportTestSchema() graphql.ExecutableSchema {
	return graph.NewExecutableSchema(graph.Config{Resolvers: &graph.Resolver{}})
}

// The schema has no Subscription type, so the GraphQL endpoint must not accept
// a WebSocket upgrade: an open socket would only hold a connection and a
// goroutine per client.
func TestServer_RefusesWebSocketUpgrade(t *testing.T) {
	srv := httptest.NewServer(newServer(transportTestSchema()))
	t.Cleanup(srv.Close)

	for _, proto := range []string{"graphql-transport-ws", "graphql-ws"} {
		req, err := http.NewRequest(http.MethodGet, srv.URL+"/query", nil)
		require.NoError(t, err)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Sec-WebSocket-Version", "13")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		req.Header.Set("Sec-WebSocket-Protocol", proto)

		resp, err := srv.Client().Do(req)
		require.NoError(t, err)
		_ = resp.Body.Close()
		require.NotEqual(t, http.StatusSwitchingProtocols, resp.StatusCode, proto)
		require.Equal(t, http.StatusBadRequest, resp.StatusCode, proto)
	}
}

// The schema has no Upload scalar, so multipart bodies are refused rather than
// parsed (multipart parsing can spool parts to disk).
func TestServer_RefusesMultipart(t *testing.T) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	require.NoError(t, mw.WriteField("operations", `{"query":"{ __typename }"}`))
	require.NoError(t, mw.WriteField("map", `{}`))
	require.NoError(t, mw.Close())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/query", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	newServer(transportTestSchema()).ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

// The transports the server keeps still work.
func TestServer_KeepsGETAndPOST(t *testing.T) {
	rec := httptest.NewRecorder()
	newServer(transportTestSchema()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/query?query={__typename}", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"__typename":"Query"`)

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/query", bytes.NewBufferString(`{"query":"{ __typename }"}`))
	req.Header.Set("Content-Type", "application/json")
	newServer(transportTestSchema()).ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"__typename":"Query"`)
}
