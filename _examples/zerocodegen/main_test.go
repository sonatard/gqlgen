package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func books(t *testing.T, h http.Handler, body string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	h.ServeHTTP(resp, req)
	require.Equal(t, http.StatusOK, resp.Code)
	return resp.Body.String()
}

func TestBooks(t *testing.T) {
	h, err := server("")
	require.NoError(t, err)
	data := books(t, h, `{"query":"{books(filter:{prefix:\"Go\"}){id title}}"}`)
	require.JSONEq(t, `{"data":{"books":[{"id":"1","title":"Go in Action"}]}}`, data)
}

func TestExternalSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema.graphql")
	_, err := server(path)
	require.ErrorIs(t, err, os.ErrNotExist)

	const query = `{"query":"{books(filter:{}){id}}"}`
	writeSchema := func(limit string) {
		sdl := strings.Replace(embeddedSchema, "limit: Int! = 10", "limit: Int! = "+limit, 1)
		require.NoError(t, os.WriteFile(path, []byte(sdl), 0o600))
	}
	writeSchema("1")
	first, err := server(path)
	require.NoError(t, err)
	writeSchema("2")
	second, err := server(path)
	require.NoError(t, err)
	require.JSONEq(t, `{"data":{"books":[{"id":"1"}]}}`, books(t, first, query))
	require.JSONEq(t, `{"data":{"books":[{"id":"1"},{"id":"2"}]}}`, books(t, second, query))
}
