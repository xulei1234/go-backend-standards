package compatibility_test

import (
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func TestProtobufContract(t *testing.T) {
	const id int64 = 9007199254740993
	encoded, err := protojson.Marshal(wrapperspb.Int64(id))
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != `"9007199254740993"` {
		t.Fatalf("ID encoding: %s", encoded)
	}
	for _, number := range []*int32{nil, proto.Int32(0)} {
		original := &descriptorpb.FieldDescriptorProto{Number: number}
		data, err := proto.Marshal(original)
		if err != nil {
			t.Fatal(err)
		}
		var result descriptorpb.FieldDescriptorProto
		if err := proto.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}
		if !proto.Equal(original, &result) {
			t.Fatalf("field presence changed: %v", &result)
		}
	}
}
