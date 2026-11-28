// Package wire is the gRPC contract between the collector and the browser:
//
//	service agentscope.v1.Scope {
//	  rpc Snapshot(Empty) returns (model.Snapshot);          // unary
//	  rpc Watch(Empty)    returns (stream model.Snapshot);   // server-streaming
//	}
//
// The messages are the JSON form of model.Snapshot, carried by a gRPC codec
// named "json" that both ends force, so there is no protoc step and the schema
// is the Go type. The transport in the browser is a WebSocket
// (github.com/grpc-transports/websocket), whose js/wasm client is the same
// code as the native one: the wasm UI speaks the same gRPC a terminal client
// does.
package wire

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-agentsync/agentscope/who"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/encoding"
	"google.golang.org/grpc/mem"
	"google.golang.org/grpc/status"
)

// Service and method names.
const (
	ServiceName    = "agentscope.v1.Scope"
	methodSnapshot = "/" + ServiceName + "/Snapshot"
	methodWatch    = "/" + ServiceName + "/Watch"
	methodRename   = "/" + ServiceName + "/Rename"
	methodSetColor = "/" + ServiceName + "/SetColor"
	methodSetPrefs = "/" + ServiceName + "/SetPrefs"
	methodWho      = "/" + ServiceName + "/Who"
)

// WhoRequest asks who holds a resource (owner/repo) and who is queued for it,
// or what a session (an id prefix) holds and awaits.
type WhoRequest struct {
	Query string `json:"query"`
}

// Whoer is the optional part of a Scope that answers Who; the Hub is one. It
// returns who.ErrNotFound, who.ErrUnreadable or who.ErrBadQuery, which travel
// as the gRPC codes NotFound, Unavailable and InvalidArgument.
type Whoer interface {
	Who(ctx context.Context, query string) (who.Result, error)
}

func whoStatus(err error) error {
	switch {
	case errors.Is(err, who.ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, who.ErrBadQuery):
		return status.Error(codes.InvalidArgument, err.Error())
	}
	return status.Error(codes.Unavailable, err.Error())
}

// SetPrefsRequest asks the server to keep the viewer's theme ("light", "dark",
// "system" or "") and language (a tag or "" for automatic): a write to
// settings.toml, by the serve process, which refuses anything else.
type SetPrefsRequest struct {
	Theme string `json:"theme"`
	Lang  string `json:"lang"`
}

// SetColorRequest asks the server to give the account with the key a colour
// (Color "" restores the automatic one): a write to account-colors.toml, by the
// serve process, which refuses anything but #rrggbb.
type SetColorRequest struct {
	Key   string `json:"key"`
	Color string `json:"color"`
}

// RenameRequest asks the server to give the account with the key a display name
// (Name "" removes it): the one write the UI makes, to accounts.toml, by the
// serve process.
type RenameRequest struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// MaxMessage bounds one message in either direction.
const MaxMessage = 16 << 20

// Empty is the request of both methods.
type Empty struct{}

// codec is the JSON codec both ends force.
type codec struct{}

// Codec is the codec to force on a server or a client of this service.
var Codec encoding.CodecV2 = codec{}

func (codec) Name() string { return "json" }

func (codec) Marshal(v any) (mem.BufferSlice, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return mem.BufferSlice{mem.SliceBuffer(b)}, nil
}

// Unmarshal decodes exactly one JSON value and refuses trailing data.
func (codec) Unmarshal(data mem.BufferSlice, v any) error {
	b := data.Materialize()
	dec := json.NewDecoder(bytes.NewReader(b))
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("wire: trailing data after the JSON value")
	}
	return nil
}

// Scope is the server side of the service.
type Scope interface {
	Snapshot(ctx context.Context) (model.Snapshot, error)
	Watch(ctx context.Context, send func(model.Snapshot) error) error
	Rename(ctx context.Context, key, name string) error
	SetColor(ctx context.Context, key, color string) error
	SetPrefs(ctx context.Context, theme, lang string) error
}

// Register registers s on gs.
func Register(gs grpc.ServiceRegistrar, s Scope) {
	gs.RegisterService(&grpc.ServiceDesc{
		ServiceName: ServiceName,
		HandlerType: (*Scope)(nil),
		Methods: []grpc.MethodDesc{{
			MethodName: "Who",
			Handler: func(srv any, ctx context.Context, dec func(any) error, ic grpc.UnaryServerInterceptor) (any, error) {
				var in WhoRequest
				if err := dec(&in); err != nil {
					return nil, err
				}
				call := func(ctx context.Context, req any) (any, error) {
					w, ok := srv.(Whoer)
					if !ok {
						return nil, status.Error(codes.Unimplemented, "wire: this server does not answer who")
					}
					res, err := w.Who(ctx, req.(*WhoRequest).Query)
					if err != nil {
						return nil, whoStatus(err)
					}
					return &res, nil
				}
				if ic == nil {
					return call(ctx, &in)
				}
				return ic(ctx, &in, &grpc.UnaryServerInfo{Server: srv, FullMethod: methodWho}, call)
			},
		}, {
			MethodName: "Rename",
			Handler: func(srv any, ctx context.Context, dec func(any) error, ic grpc.UnaryServerInterceptor) (any, error) {
				var in RenameRequest
				if err := dec(&in); err != nil {
					return nil, err
				}
				call := func(ctx context.Context, req any) (any, error) {
					r := req.(*RenameRequest)
					return &Empty{}, srv.(Scope).Rename(ctx, r.Key, r.Name)
				}
				if ic == nil {
					return call(ctx, &in)
				}
				return ic(ctx, &in, &grpc.UnaryServerInfo{Server: srv, FullMethod: methodRename}, call)
			},
		}, {
			MethodName: "SetColor",
			Handler: func(srv any, ctx context.Context, dec func(any) error, ic grpc.UnaryServerInterceptor) (any, error) {
				var in SetColorRequest
				if err := dec(&in); err != nil {
					return nil, err
				}
				call := func(ctx context.Context, req any) (any, error) {
					r := req.(*SetColorRequest)
					return &Empty{}, srv.(Scope).SetColor(ctx, r.Key, r.Color)
				}
				if ic == nil {
					return call(ctx, &in)
				}
				return ic(ctx, &in, &grpc.UnaryServerInfo{Server: srv, FullMethod: methodSetColor}, call)
			},
		}, {
			MethodName: "SetPrefs",
			Handler: func(srv any, ctx context.Context, dec func(any) error, ic grpc.UnaryServerInterceptor) (any, error) {
				var in SetPrefsRequest
				if err := dec(&in); err != nil {
					return nil, err
				}
				call := func(ctx context.Context, req any) (any, error) {
					r := req.(*SetPrefsRequest)
					return &Empty{}, srv.(Scope).SetPrefs(ctx, r.Theme, r.Lang)
				}
				if ic == nil {
					return call(ctx, &in)
				}
				return ic(ctx, &in, &grpc.UnaryServerInfo{Server: srv, FullMethod: methodSetPrefs}, call)
			},
		}, {
			MethodName: "Snapshot",
			Handler: func(srv any, ctx context.Context, dec func(any) error, ic grpc.UnaryServerInterceptor) (any, error) {
				var in Empty
				if err := dec(&in); err != nil {
					return nil, err
				}
				call := func(ctx context.Context, _ any) (any, error) {
					snap, err := srv.(Scope).Snapshot(ctx)
					return &snap, err
				}
				if ic == nil {
					return call(ctx, &in)
				}
				return ic(ctx, &in, &grpc.UnaryServerInfo{Server: srv, FullMethod: methodSnapshot}, call)
			},
		}},
		Streams: []grpc.StreamDesc{{
			StreamName:    "Watch",
			ServerStreams: true,
			Handler: func(srv any, stream grpc.ServerStream) error {
				var in Empty
				if err := stream.RecvMsg(&in); err != nil {
					return err
				}
				return srv.(Scope).Watch(stream.Context(), func(s model.Snapshot) error { return stream.SendMsg(&s) })
			},
		}},
	}, s)
}

// ServerOptions are the grpc.ServerOption a server of this service needs.
func ServerOptions() []grpc.ServerOption {
	return []grpc.ServerOption{
		grpc.ForceServerCodecV2(Codec),
		grpc.MaxRecvMsgSize(1 << 20), // requests are empty
		grpc.MaxSendMsgSize(MaxMessage),
	}
}

// DialOptions are the grpc.DialOption a client of this service needs, besides
// the transport.
func DialOptions() []grpc.DialOption {
	return []grpc.DialOption{
		grpc.WithDefaultCallOptions(grpc.ForceCodecV2(Codec), grpc.MaxCallRecvMsgSize(MaxMessage)),
	}
}
