package uber

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// La hora de un pedido programado solo viene en la forma v1: leerla por v2 la pierde.
func TestFetchScheduleReadsTheV1Order(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "token") {
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
			return
		}
		paths = append(paths, r.Method+" "+r.URL.EscapedPath())
		_, _ = w.Write([]byte(`{"order":{"id":"ped-1"}}`))
	}))
	defer srv.Close()
	c := clienteContra(t, srv)
	if _, err := c.FetchSchedule(context.Background(), "ped-1"); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 || paths[0] != "GET /v1/delivery/order/ped-1" {
		t.Fatalf("pidió %v", paths)
	}
	for _, bad := range []string{"", ".."} {
		if _, err := c.FetchSchedule(context.Background(), bad); err == nil {
			t.Errorf("aceptó el id %q", bad)
		}
	}
}
