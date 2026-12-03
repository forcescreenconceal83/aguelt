package finam

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"golang.org/x/net/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

type wsData struct {
	AccountID string   `json:"account_id,omitempty"`
	Symbol    string   `json:"symbol,omitempty"`
	Symbols   []string `json:"symbols,omitempty"`
}

type wsRequest struct {
	Action string `json:"action"`
	Type   string `json:"type"`
	Data   wsData `json:"data"`
	Token  string `json:"token"`
}

type wsEnvelope struct {
	Type         string          `json:"type"`
	Subscription string          `json:"subscription_type"`
	Payload      json.RawMessage `json:"payload"`
	Event        struct {
		Name string `json:"event"`
	} `json:"event_info"`
	Error struct {
		Code int    `json:"code"`
		Type string `json:"type"`
	} `json:"error_info"`
}

// Only change transport if gRPC failed before the first response. Once a
// stream has started, report breaks to the feed so it can clear quotes and
// disarm confirmation. Never retry a callback or a trading command.
func subscribe[T any, P interface {
	*T
	proto.Message
}](ctx context.Context, c *Client, method string, req wsRequest,
	open func() (grpc.ServerStreamingClient[T], error), emit func(*T) error) error {
	stream, err := open()
	started := false
	for err == nil {
		var msg *T
		msg, err = stream.Recv()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			started = true
			if callbackErr := emit(msg); callbackErr != nil {
				return callbackErr
			}
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !started && c.wsURL != "" && status.Code(err) == codes.Unavailable {
		return c.subscribeWS(ctx, req, func(raw json.RawMessage) error {
			msg := new(T)
			if !decodeWS(raw, P(msg)) {
				return status.Error(codes.Unavailable, "WebSocket: invalid data")
			}
			return emit(msg)
		})
	}
	if errors.Is(err, io.EOF) {
		return io.EOF
	}
	return rpcError(method, err)
}

// Account and viewport subscriptions have independent cancellation and retry
// lifetimes. One connection per active stream, never one per instrument.
func (c *Client) subscribeWS(ctx context.Context, req wsRequest, emit func(json.RawMessage) error) error {
	if req.Type != "QUOTES" && req.Type != "ACCOUNT" && req.Type != "ORDER_BOOK" {
		return status.Error(codes.PermissionDenied, "WebSocket: unsupported subscription")
	}
	// Reuse only the short-lived token already authorized for this exact
	// gRPC read. Keep its deadline, including across token renewal.
	md, _ := metadata.FromOutgoingContext(ctx)
	auth := md.Get("authorization")
	if len(auth) != 1 || !strings.HasPrefix(auth[0], "Bearer ") || len(auth[0]) <= len("Bearer ") {
		return ErrInvalidSession
	}
	req.Token = strings.TrimPrefix(auth[0], "Bearer ")
	req.Action = "SUBSCRIBE"
	conf, err := websocket.NewConfig(c.wsURL, "https://api.finam.ru/")
	if err != nil {
		return errors.New("WebSocket: invalid endpoint")
	}
	conf.Header.Set("Authorization", req.Token)
	// Do not return or log raw socket errors, payloads, headers or URLs.
	unavailable := func() error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return status.Error(codes.Unavailable, "WebSocket: stream unavailable")
	}
	start, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	conn, err := conf.DialContext(start)
	if err != nil {
		return unavailable()
	}
	defer func() {
		conn.SetWriteDeadline(time.Now().Add(time.Second))
		conn.Close()
	}()
	conn.MaxPayloadBytes = 4 << 20
	deadline, _ := start.Deadline()
	conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Now()) })
	defer stop()
	subscribed, received := false, false
	for {
		// Check after changing the deadline too, in case cancellation
		// raced with the transition from handshake to streaming.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var frame wsEnvelope
		if err := websocket.JSON.Receive(conn, &frame); err != nil || ctx.Err() != nil {
			return unavailable()
		}
		switch frame.Type {
		case "EVENT":
			switch frame.Event.Name {
			case "HANDSHAKE_SUCCESS":
				if subscribed || websocket.JSON.Send(conn, req) != nil {
					return unavailable()
				}
				subscribed = true
			case "CONNECTION_CLOSED":
				return unavailable()
			}
		case "ERROR":
			switch {
			case frame.Error.Code == 4029 || frame.Error.Code == 4030:
				return status.Error(codes.ResourceExhausted, "WebSocket: limit")
			case frame.Error.Type == "UNAUTHENTICATED" || frame.Error.Type == "PERMISSION_DENIED":
				return status.Error(codes.PermissionDenied, "WebSocket: access denied")
			}
			return unavailable()
		case "DATA":
			if !subscribed || frame.Subscription != req.Type {
				return unavailable()
			}
			if !received {
				// Cancellation and token expiry both interrupt Receive via
				// AfterFunc. Avoid a socket timeout racing the context.
				conn.SetDeadline(time.Time{})
				received = true
			}
			if err := emit(frame.Payload); err != nil {
				return err
			}
		}
	}
}

// The live endpoint can send protobuf JSON inside a JSON string. The public
// examples also show an object with plain strings for Decimal fields.
func decodeWS(raw json.RawMessage, dst proto.Message) bool {
	if len(raw) > 0 && raw[0] == '"' {
		var text string
		if json.Unmarshal(raw, &text) != nil {
			return false
		}
		raw = []byte(text)
	}
	options := protojson.UnmarshalOptions{DiscardUnknown: true}
	if options.Unmarshal(raw, dst) == nil {
		return true
	}
	var object map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&object) != nil || dec.Decode(new(any)) != io.EOF {
		return false
	}
	wrapDecimals(object, dst.ProtoReflect().Descriptor())
	buf, err := json.Marshal(object)
	return err == nil && options.Unmarshal(buf, dst) == nil
}

func wrapDecimals(object map[string]any, desc protoreflect.MessageDescriptor) {
	for key, value := range object {
		field := desc.Fields().ByJSONName(key)
		if field == nil {
			field = desc.Fields().ByName(protoreflect.Name(key))
		}
		if field == nil || field.Message() == nil {
			continue
		}
		switch v := value.(type) {
		case string:
			if field.Message().FullName() == "google.type.Decimal" {
				object[key] = map[string]string{"value": v}
			}
		case map[string]any:
			wrapDecimals(v, field.Message())
		case []any:
			for _, entry := range v {
				item, _ := entry.(map[string]any)
				wrapDecimals(item, field.Message())
			}
		}
	}
}
