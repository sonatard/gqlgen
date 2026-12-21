package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBooks(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"query":"{books(filter:{prefix:\"Go\"}){id title}}"}`))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	server().ServeHTTP(resp, req)
	require.Equal(t, http.StatusOK, resp.Code)
	require.JSONEq(t, `{"data":{"books":[{"id":"1","title":"Go in Action"}]}}`, resp.Body.String())
}
