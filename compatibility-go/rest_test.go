package compatibility_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zeromicro/go-zero/rest/pathvar"
	"github.com/zeromicro/go-zero/rest/router"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func TestRESTContract(t *testing.T) {
	r := router.NewRouter()
	err := r.Handle(http.MethodGet, "/orders/:id", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, err := protojson.Marshal(wrapperspb.String(pathvar.Vars(req)["id"]))
		if err != nil {
			t.Error(err)
			return
		}
		if _, err := w.Write(body); err != nil {
			t.Error(err)
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(r)
	t.Cleanup(server.Close)
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/orders/9007199254740993", 200},
		{"POST", "/orders/9007199254740993", 405},
		{"GET", "/unknown", 404},
	} {
		req, err := http.NewRequest(tc.method, server.URL+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != tc.status {
			t.Fatalf("%s %s: HTTP %d", tc.method, tc.path, resp.StatusCode)
		}
		if tc.status == 200 && string(body) != `"9007199254740993"` {
			t.Fatalf("unexpected ID: %s", body)
		}
		if tc.status == 405 && resp.Header.Get("Allow") != "GET" {
			t.Fatalf("Allow: %q", resp.Header.Get("Allow"))
		}
	}
}
