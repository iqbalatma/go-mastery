package grpcerrlab

// File ini adalah "kode hasil generate" versi tulisan tangan. Kamu TIDAK perlu mengubahnya.
//
// Di proyek nyata semua ini dihasilkan protoc dari:
//
//	service Backend  { rpc Lookup(LookupRequest) returns (LookupReply); }
//	service Frontend { rpc Get(GetRequest) returns (GetReply); }
//	service Meta     { rpc Ping(PingRequest) returns (PingReply); }
//	service Ticker   { rpc Watch(WatchRequest) returns (stream Tick); }
//
// Pesan di-serialisasi dengan codec JSON bernama CodecName (lihat topik 02-grpc).

import (
	"context"
	"encoding/json"

	"google.golang.org/grpc"
	"google.golang.org/grpc/encoding"
)

// CodecName adalah nama codec JSON di topik ini.
const CodecName = "grpcerrlab-json"

type jsonCodec struct{}

func (jsonCodec) Marshal(v any) ([]byte, error)      { return json.Marshal(v) }
func (jsonCodec) Unmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }
func (jsonCodec) Name() string                       { return CodecName }

func init() { encoding.RegisterCodec(jsonCodec{}) }

// ===== Pesan =====

type LookupRequest struct {
	Key string `json:"key"`
}

type LookupReply struct {
	Value string `json:"value"`
}

type GetRequest struct {
	Key string `json:"key"`
}

type GetReply struct {
	Value string `json:"value"`
}

type PingRequest struct {
	Fail bool `json:"fail"` // true → server mengembalikan error (untuk menguji trailer)
}

type PingReply struct {
	Message string `json:"message"`
}

type WatchRequest struct {
	IntervalMs int64 `json:"interval_ms"`
}

type Tick struct {
	N int64 `json:"n"`
}

// ===== Helper untuk handler unary hasil generate =====

func unary[Req any](srv any, ctx context.Context, dec func(any) error, ic grpc.UnaryServerInterceptor,
	method string, call func(srv any, ctx context.Context, req *Req) (any, error)) (any, error) {
	in := new(Req)
	if err := dec(in); err != nil {
		return nil, err
	}
	if ic == nil {
		return call(srv, ctx, in)
	}
	info := &grpc.UnaryServerInfo{Server: srv, FullMethod: method}
	return ic(ctx, in, info, func(ctx context.Context, req any) (any, error) { return call(srv, ctx, req.(*Req)) })
}

// ===== Backend =====

type BackendServer interface {
	Lookup(context.Context, *LookupRequest) (*LookupReply, error)
}

var BackendServiceDesc = grpc.ServiceDesc{
	ServiceName: "lab.Backend",
	HandlerType: (*BackendServer)(nil),
	Methods: []grpc.MethodDesc{{
		MethodName: "Lookup",
		Handler: func(srv any, ctx context.Context, dec func(any) error, ic grpc.UnaryServerInterceptor) (any, error) {
			return unary(srv, ctx, dec, ic, "/lab.Backend/Lookup", func(srv any, ctx context.Context, in *LookupRequest) (any, error) {
				return srv.(BackendServer).Lookup(ctx, in)
			})
		},
	}},
}

type BackendClient struct{ cc grpc.ClientConnInterface }

func NewBackendClient(cc grpc.ClientConnInterface) *BackendClient { return &BackendClient{cc} }

func (c *BackendClient) Lookup(ctx context.Context, in *LookupRequest, opts ...grpc.CallOption) (*LookupReply, error) {
	out := new(LookupReply)
	if err := c.cc.Invoke(ctx, "/lab.Backend/Lookup", in, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// ===== Frontend =====

type FrontendServer interface {
	Get(context.Context, *GetRequest) (*GetReply, error)
}

var FrontendServiceDesc = grpc.ServiceDesc{
	ServiceName: "lab.Frontend",
	HandlerType: (*FrontendServer)(nil),
	Methods: []grpc.MethodDesc{{
		MethodName: "Get",
		Handler: func(srv any, ctx context.Context, dec func(any) error, ic grpc.UnaryServerInterceptor) (any, error) {
			return unary(srv, ctx, dec, ic, "/lab.Frontend/Get", func(srv any, ctx context.Context, in *GetRequest) (any, error) {
				return srv.(FrontendServer).Get(ctx, in)
			})
		},
	}},
}

type FrontendClient struct{ cc grpc.ClientConnInterface }

func NewFrontendClient(cc grpc.ClientConnInterface) *FrontendClient { return &FrontendClient{cc} }

func (c *FrontendClient) Get(ctx context.Context, in *GetRequest, opts ...grpc.CallOption) (*GetReply, error) {
	out := new(GetReply)
	if err := c.cc.Invoke(ctx, "/lab.Frontend/Get", in, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// ===== Meta =====

type MetaServer interface {
	Ping(context.Context, *PingRequest) (*PingReply, error)
}

var MetaServiceDesc = grpc.ServiceDesc{
	ServiceName: "lab.Meta",
	HandlerType: (*MetaServer)(nil),
	Methods: []grpc.MethodDesc{{
		MethodName: "Ping",
		Handler: func(srv any, ctx context.Context, dec func(any) error, ic grpc.UnaryServerInterceptor) (any, error) {
			return unary(srv, ctx, dec, ic, "/lab.Meta/Ping", func(srv any, ctx context.Context, in *PingRequest) (any, error) {
				return srv.(MetaServer).Ping(ctx, in)
			})
		},
	}},
}

// ===== Ticker =====

type TickerServer interface {
	Watch(*WatchRequest, grpc.ServerStreamingServer[Tick]) error
}

var TickerServiceDesc = grpc.ServiceDesc{
	ServiceName: "lab.Ticker",
	HandlerType: (*TickerServer)(nil),
	Streams: []grpc.StreamDesc{{
		StreamName:    "Watch",
		ServerStreams: true,
		Handler: func(srv any, stream grpc.ServerStream) error {
			m := new(WatchRequest)
			if err := stream.RecvMsg(m); err != nil {
				return err
			}
			return srv.(TickerServer).Watch(m, &grpc.GenericServerStream[WatchRequest, Tick]{ServerStream: stream})
		},
	}},
}

type TickerClient struct{ cc grpc.ClientConnInterface }

func NewTickerClient(cc grpc.ClientConnInterface) *TickerClient { return &TickerClient{cc} }

func (c *TickerClient) Watch(ctx context.Context, in *WatchRequest, opts ...grpc.CallOption) (grpc.ServerStreamingClient[Tick], error) {
	stream, err := c.cc.NewStream(ctx, &TickerServiceDesc.Streams[0], "/lab.Ticker/Watch", opts...)
	if err != nil {
		return nil, err
	}
	x := &grpc.GenericClientStream[WatchRequest, Tick]{ClientStream: stream}
	if err := x.ClientStream.SendMsg(in); err != nil {
		return nil, err
	}
	if err := x.ClientStream.CloseSend(); err != nil {
		return nil, err
	}
	return x, nil
}
