package acp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// JSON-RPC 2.0 and ACP error codes.
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
	// CodeRequestCancelled is the JSON-RPC "request cancelled" code.
	CodeRequestCancelled = -32800
	// CodeAuthRequired is ACP's "authentication required".
	CodeAuthRequired = -32000
	// CodeResourceNotFound is ACP's "resource not found", used for an unknown
	// session id.
	CodeResourceNotFound = -32002
)

// MaxFrameBytes bounds one inbound frame. A longer line is a protocol error
// that ends the connection: newline-delimited JSON has no way to resynchronise
// inside a frame that never ends.
const MaxFrameBytes = 16 << 20

// ID is a JSON-RPC request id kept as it arrived: a number, a string or null.
// It is compared by its JSON text.
type ID struct{ raw json.RawMessage }

// NumberID returns the id n.
func NumberID(n int64) ID { return ID{raw: json.RawMessage(fmt.Sprint(n))} }

// IsZero reports whether the id is absent (a notification).
func (id ID) IsZero() bool { return len(id.raw) == 0 }

// String is the id's JSON text; a string id keeps its quotes.
func (id ID) String() string { return string(id.raw) }

// MarshalJSON implements json.Marshaler. An absent id is written as null.
func (id ID) MarshalJSON() ([]byte, error) {
	if len(id.raw) == 0 {
		return []byte("null"), nil
	}
	return id.raw, nil
}

// UnmarshalJSON implements json.Unmarshaler. It accepts a number, a string or
// null, and rejects objects, arrays and booleans.
func (id *ID) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return errors.New("acp: empty id")
	}
	switch c := b[0]; {
	case c == '"', c == '-', c >= '0' && c <= '9', bytes.Equal(b, []byte("null")):
	default:
		return fmt.Errorf("acp: id must be a number, a string or null")
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return fmt.Errorf("acp: id: %w", err)
	}
	id.raw = append(json.RawMessage(nil), b...)
	return nil
}

// Error is a JSON-RPC error object. It is also the error type a handler
// returns to choose the code its peer sees; any other error becomes
// CodeInternalError.
type Error struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *Error) Error() string {
	if len(e.Data) > 0 {
		return fmt.Sprintf("acp: rpc error %d: %s (%s)", e.Code, e.Message, e.Data)
	}
	return fmt.Sprintf("acp: rpc error %d: %s", e.Code, e.Message)
}

// NewError returns an *Error with code and message.
func NewError(code int, message string) *Error { return &Error{Code: code, Message: message} }

// ErrMethodNotFound is the error for a method the receiver does not serve.
func ErrMethodNotFound(method string) *Error {
	return &Error{Code: CodeMethodNotFound, Message: "method not found: " + method}
}

// ErrInvalidParams is the error for params that do not decode or validate.
func ErrInvalidParams(msg string) *Error {
	return &Error{Code: CodeInvalidParams, Message: "invalid params: " + msg}
}

// FrameKind classifies a decoded frame.
type FrameKind int

// The frame kinds.
const (
	FrameRequest FrameKind = iota + 1
	FrameNotification
	FrameResponse
)

func (k FrameKind) String() string {
	switch k {
	case FrameRequest:
		return "request"
	case FrameNotification:
		return "notification"
	case FrameResponse:
		return "response"
	}
	return "invalid"
}

// Frame is one decoded JSON-RPC 2.0 message.
type Frame struct {
	Kind   FrameKind
	ID     ID // requests and responses
	Method string
	Params json.RawMessage
	Result json.RawMessage
	Error  *Error
}

type wireFrame struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *ID             `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// DecodeFrame parses one inbound frame (a single JSON-RPC 2.0 object, without
// its newline) and classifies it. It never panics, and an error means the frame
// is not a JSON-RPC 2.0 message this package can act on: the caller answers a
// request it can still identify with CodeInvalidRequest and drops the rest.
// Batches (arrays) are not part of ACP and are rejected.
func DecodeFrame(data []byte) (Frame, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || data[0] != '{' {
		return Frame{}, errors.New("acp: frame is not a JSON object")
	}
	// The id is read raw so that "id": null (which ACP's schema allows on a
	// request) is told apart from an absent id.
	var w struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params"`
		Result  json.RawMessage `json:"result"`
		Error   *Error          `json:"error"`
	}
	if err := json.Unmarshal(data, &w); err != nil {
		return Frame{}, fmt.Errorf("acp: decode frame: %w", err)
	}
	if w.JSONRPC != "2.0" {
		return Frame{}, fmt.Errorf("acp: jsonrpc is %q, want \"2.0\"", w.JSONRPC)
	}
	f := Frame{Method: w.Method, Params: w.Params, Result: w.Result, Error: w.Error}
	hasID := len(w.ID) > 0
	if hasID {
		if err := f.ID.UnmarshalJSON(w.ID); err != nil {
			return Frame{}, err
		}
	}
	if bytes.Equal(bytes.TrimSpace(w.Result), []byte("null")) {
		// "result": null is a result (an empty one), not an absent field.
		f.Result = json.RawMessage("null")
	}
	switch {
	case w.Method != "":
		if w.Result != nil || w.Error != nil {
			return Frame{}, errors.New("acp: a request carries a result or an error")
		}
		if params := bytes.TrimSpace(w.Params); len(params) > 0 && params[0] != '{' && params[0] != '[' && !bytes.Equal(params, []byte("null")) {
			return Frame{}, errors.New("acp: params must be an object or an array")
		}
		if hasID {
			f.Kind = FrameRequest
		} else {
			f.Kind = FrameNotification
		}
	case hasID:
		if (w.Result != nil) == (w.Error != nil) {
			return Frame{}, errors.New("acp: a response needs exactly one of result and error")
		}
		f.Kind = FrameResponse
	default:
		return Frame{}, errors.New("acp: frame has neither a method nor an id")
	}
	return f, nil
}

// encodeRequest, encodeNotification and encodeResponse build outbound frames.
func encodeRequest(id ID, method string, params any) ([]byte, error) {
	p, err := marshalParams(params)
	if err != nil {
		return nil, err
	}
	return json.Marshal(wireFrame{JSONRPC: "2.0", ID: &id, Method: method, Params: p})
}

func encodeNotification(method string, params any) ([]byte, error) {
	p, err := marshalParams(params)
	if err != nil {
		return nil, err
	}
	return json.Marshal(wireFrame{JSONRPC: "2.0", Method: method, Params: p})
}

func encodeResponse(id ID, result any, rerr *Error) ([]byte, error) {
	w := wireFrame{JSONRPC: "2.0", ID: &id}
	if rerr != nil {
		w.Error = rerr
		return json.Marshal(w)
	}
	r, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("acp: encode result: %w", err)
	}
	if bytes.Equal(r, []byte("null")) {
		r = json.RawMessage("{}")
	}
	w.Result = r
	return json.Marshal(w)
}

func marshalParams(params any) (json.RawMessage, error) {
	if params == nil {
		return nil, nil
	}
	if raw, ok := params.(json.RawMessage); ok {
		return raw, nil
	}
	p, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("acp: encode params: %w", err)
	}
	return p, nil
}

// toError maps a handler error onto the wire error.
func toError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return &Error{Code: CodeInternalError, Message: err.Error()}
}
