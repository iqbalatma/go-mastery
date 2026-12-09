package grpclab

// File ini adalah "kode hasil generate" versi tulisan tangan. Kamu TIDAK perlu mengubahnya.
//
// Di proyek nyata, protoc-gen-go menghasilkan tipe pesan (HelloRequest, Number, ...) dan
// protoc-gen-go-grpc menghasilkan interface server, ServiceDesc, dan client dari file .proto:
//
//	service Calculator {
//	  rpc Range(RangeRequest)          returns (stream Number);  // server streaming
//	  rpc Sum(stream Number)           returns (SumReply);       // client streaming
//	  rpc RunningTotal(stream Number)  returns (stream Number);  // bidi streaming
//	}
//
// Karena kita tidak menjalankan protoc, pesan di-serialisasi dengan codec JSON yang
// didaftarkan ke registry gRPC dengan nama CodecName. Klien memilihnya lewat
// grpc.CallContentSubtype(CodecName), server otomatis memilih codec dari header
// content-type "application/grpc+grpclab-json".

import (
	"context"
	"encoding/json"

	"google.golang.org/grpc"
	"google.golang.org/grpc/encoding"
)

// CodecName adalah nama codec JSON yang dipakai di topik ini (harus unik di registry).
const CodecName = "grpclab-json"

type jsonCodec struct{}

func (jsonCodec) Marshal(v any) ([]byte, error)      { return json.Marshal(v) }
func (jsonCodec) Unmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }
func (jsonCodec) Name() string                       { return CodecName }

func init() { encoding.RegisterCodec(jsonCodec{}) }

// ===== Pesan =====

type HelloRequest struct {
	Name string `json:"name"`
}

type HelloReply struct {
	Message string `json:"message"`
}

type RangeRequest struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

type Number struct {
	Value int64 `json:"value"`
}

type SumReply struct {
	Total int64 `json:"total"`
	Count int64 `json:"count"`
}

// ===== Service Calculator (biasanya di-generate) =====

// CalculatorServer adalah interface yang harus diimplementasikan server.
type CalculatorServer interface {
	Range(*RangeRequest, grpc.ServerStreamingServer[Number]) error
	Sum(grpc.ClientStreamingServer[Number, SumReply]) error
	RunningTotal(grpc.BidiStreamingServer[Number, Number]) error
}

func _Calculator_Range_Handler(srv any, stream grpc.ServerStream) error {
	m := new(RangeRequest)
	if err := stream.RecvMsg(m); err != nil {
		return err
	}
	return srv.(CalculatorServer).Range(m, &grpc.GenericServerStream[RangeRequest, Number]{ServerStream: stream})
}

func _Calculator_Sum_Handler(srv any, stream grpc.ServerStream) error {
	return srv.(CalculatorServer).Sum(&grpc.GenericServerStream[Number, SumReply]{ServerStream: stream})
}

func _Calculator_RunningTotal_Handler(srv any, stream grpc.ServerStream) error {
	return srv.(CalculatorServer).RunningTotal(&grpc.GenericServerStream[Number, Number]{ServerStream: stream})
}

// CalculatorServiceDesc didaftarkan dengan s.RegisterService(&CalculatorServiceDesc, impl).
var CalculatorServiceDesc = grpc.ServiceDesc{
	ServiceName: "lab.Calculator",
	HandlerType: (*CalculatorServer)(nil),
	Streams: []grpc.StreamDesc{
		{StreamName: "Range", Handler: _Calculator_Range_Handler, ServerStreams: true},
		{StreamName: "Sum", Handler: _Calculator_Sum_Handler, ClientStreams: true},
		{StreamName: "RunningTotal", Handler: _Calculator_RunningTotal_Handler, ServerStreams: true, ClientStreams: true},
	},
	Metadata: "calculator.proto",
}

// CalculatorClient adalah client yang biasanya di-generate.
type CalculatorClient struct {
	cc grpc.ClientConnInterface
}

func NewCalculatorClient(cc grpc.ClientConnInterface) *CalculatorClient {
	return &CalculatorClient{cc: cc}
}

func (c *CalculatorClient) Range(ctx context.Context, in *RangeRequest, opts ...grpc.CallOption) (grpc.ServerStreamingClient[Number], error) {
	stream, err := c.cc.NewStream(ctx, &CalculatorServiceDesc.Streams[0], "/lab.Calculator/Range", opts...)
	if err != nil {
		return nil, err
	}
	x := &grpc.GenericClientStream[RangeRequest, Number]{ClientStream: stream}
	if err := x.ClientStream.SendMsg(in); err != nil {
		return nil, err
	}
	if err := x.ClientStream.CloseSend(); err != nil {
		return nil, err
	}
	return x, nil
}

func (c *CalculatorClient) Sum(ctx context.Context, opts ...grpc.CallOption) (grpc.ClientStreamingClient[Number, SumReply], error) {
	stream, err := c.cc.NewStream(ctx, &CalculatorServiceDesc.Streams[1], "/lab.Calculator/Sum", opts...)
	if err != nil {
		return nil, err
	}
	return &grpc.GenericClientStream[Number, SumReply]{ClientStream: stream}, nil
}

func (c *CalculatorClient) RunningTotal(ctx context.Context, opts ...grpc.CallOption) (grpc.BidiStreamingClient[Number, Number], error) {
	stream, err := c.cc.NewStream(ctx, &CalculatorServiceDesc.Streams[2], "/lab.Calculator/RunningTotal", opts...)
	if err != nil {
		return nil, err
	}
	return &grpc.GenericClientStream[Number, Number]{ClientStream: stream}, nil
}
