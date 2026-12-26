package compatibility_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/rest/pathvar"
	"github.com/zeromicro/go-zero/rest/router"
	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
)

// TestRESTToRPC 通过同一次请求验证 HTTP 路由、RPC 响应、JSON 编码与错误映射。
func TestRESTToRPC(t *testing.T) {
	rpc := startHealthRPC(t)
	routes := router.NewRouter()
	err := routes.Handle(http.MethodGet, "/health/:service", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
		defer cancel()
		reply, err := rpc.Check(ctx, &healthpb.HealthCheckRequest{Service: pathvar.Vars(req)["service"]})
		if status.Code(err) == codes.NotFound {
			http.NotFound(w, req)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		body, err := protojson.Marshal(reply)
		if err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write(body); err != nil {
			t.Error(err)
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(routes)
	t.Cleanup(server.Close)
	for _, tc := range []struct {
		service string
		code    int
	}{{"compatibility", 200}, {"missing", 404}} {
		t.Run(tc.service, func(t *testing.T) {
			res, err := server.Client().Get(server.URL + "/health/" + tc.service)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(res.Body)
			if closeErr := res.Body.Close(); closeErr != nil {
				t.Error(closeErr)
			}
			if err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != tc.code {
				t.Fatalf("HTTP %d, want %d", res.StatusCode, tc.code)
			}
			if tc.code == 200 {
				var got healthpb.HealthCheckResponse
				if err := protojson.Unmarshal(body, &got); err != nil {
					t.Fatal(err)
				}
				if got.GetStatus() != healthpb.HealthCheckResponse_SERVING {
					t.Fatalf("RPC status %v", got.GetStatus())
				}
			}
		})
	}
}
