package compatibility_test

import (
	"bytes"
	"go/parser"
	"go/token"
	"os/exec"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

// TestGeneratorProtocol 直接调用生成插件，检查同一描述符能生成可解析的消息和服务绑定。
func TestGeneratorProtocol(t *testing.T) {
	file := &descriptorpb.FileDescriptorProto{
		Name: proto.String("probe.proto"), Package: proto.String("probe"), Syntax: proto.String("proto3"),
		Options:     &descriptorpb.FileOptions{GoPackage: proto.String("compatibility.local/runtime/probe")},
		MessageType: []*descriptorpb.DescriptorProto{{Name: proto.String("Ping")}},
		Service: []*descriptorpb.ServiceDescriptorProto{{Name: proto.String("Probe"),
			Method: []*descriptorpb.MethodDescriptorProto{{Name: proto.String("Check"), InputType: proto.String(".probe.Ping"), OutputType: proto.String(".probe.Ping")}},
		}},
	}
	request, err := proto.Marshal(&pluginpb.CodeGeneratorRequest{FileToGenerate: []string{"probe.proto"}, ProtoFile: []*descriptorpb.FileDescriptorProto{file}, Parameter: proto.String("paths=source_relative")})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ tool, filename, symbol string }{
		{"protoc-gen-go", "probe.pb.go", "Ping"},
		{"protoc-gen-go-grpc", "probe_grpc.pb.go", "RegisterProbeServer"},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			path, err := exec.LookPath(tc.tool)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(path)
			cmd.Stdin = bytes.NewReader(request)
			data, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			var response pluginpb.CodeGeneratorResponse
			if err := proto.Unmarshal(data, &response); err != nil {
				t.Fatal(err)
			}
			if response.GetError() != "" || len(response.File) != 1 {
				t.Fatalf("generator error %q, files %d", response.GetError(), len(response.File))
			}
			generated := response.File[0]
			if generated.GetName() != tc.filename {
				t.Fatalf("generated %q", generated.GetName())
			}
			syntax, err := parser.ParseFile(token.NewFileSet(), tc.filename, generated.GetContent(), 0)
			if err != nil {
				t.Fatal(err)
			}
			if syntax.Scope.Lookup(tc.symbol) == nil {
				t.Fatalf("missing %s", tc.symbol)
			}
		})
	}
}
