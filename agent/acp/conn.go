package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

// Handler serves what a peer sends. HandleRequest runs on its own goroutine
// per request, so a long request (session/prompt) does not hold up the
// connection, and its ctx ends when the connection does. HandleNotification
// runs on the reading goroutine, in wire order, and must not block: ACP's
// ordering guarantees (session/update before the prompt's response) rest on it.
type Handler interface {
	HandleRequest(ctx context.Context, method string, params json.RawMessage) (any, error)
	HandleNotification(ctx context.Context, method string, params json.RawMessage)
}

// admitter is a Handler that sees each request on the reading goroutine, in
// wire order, before the request gets its own goroutine. The returned context
// is the request's. Server uses it to keep held prompts in wire order.
type admitter interface {
	admit(ctx context.Context, method string, params json.RawMessage) context.Context
}

// Direction is which way an observed frame travelled.
type Direction int

// The directions.
const (
	Inbound Direction = iota + 1
	Outbound
)

func (d Direction) String() string {
	if d == Inbound {
		return "in"
	}
	return "out"
}

// ConnOptions configure a Conn.
type ConnOptions struct {
	// Observe, when set, sees every frame exactly as it is on the wire, in
	// wire order per direction: inbound frames on the reading goroutine
	// before they are dispatched, outbound ones before they are written. It
	// must not block or retain frame. A chatstream decoder or a trace hangs
	// here.
	Observe func(dir Direction, frame []byte)
	// OnError, when set, receives protocol errors the connection survives:
	// a frame that does not decode, a response to no outstanding call.
	OnError func(error)
}

// ErrConnClosed is returned by calls on a connection that has ended.
var ErrConnClosed = errors.New("acp: connection closed")

// Conn is one JSON-RPC 2.0 connection over a Transport. It is symmetric: the
// agent and the client role each wrap one, and either side may call, notify
// and serve. Construct it with NewConn and run Serve.
type Conn struct {
	t       Transport
	h       Handler
	opts    ConnOptions
	nextID  atomic.Int64
	writeMu sync.Mutex

	mu      sync.Mutex
	pending map[string]chan Frame
	closed  bool
	err     error

	done     chan struct{}
	serveCtx context.Context
	stop     context.CancelFunc
	reqWG    sync.WaitGroup
}

// NewConn returns a connection over t that dispatches inbound messages to h.
func NewConn(t Transport, h Handler, opts ConnOptions) *Conn {
	ctx, stop := context.WithCancel(context.Background())
	return &Conn{t: t, h: h, opts: opts, pending: map[string]chan Frame{}, done: make(chan struct{}), serveCtx: ctx, stop: stop}
}

// Serve reads and dispatches frames until the transport ends or ctx is done,
// then fails every outstanding call, cancels in-flight inbound requests, waits
// for their handlers and closes the transport. It returns nil on a clean EOF.
// Call it once.
func (c *Conn) Serve(ctx context.Context) error {
	stopWatch := context.AfterFunc(ctx, func() { _ = c.t.Close() })
	defer stopWatch()
	var err error
	for {
		var data []byte
		data, err = c.t.ReadFrame()
		if err != nil {
			break
		}
		if c.opts.Observe != nil {
			c.opts.Observe(Inbound, data)
		}
		c.dispatch(data)
	}
	if errors.Is(err, io.EOF) || c.isClosed() {
		err = nil
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	c.shutdown(err)
	return err
}

func (c *Conn) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func (c *Conn) shutdown(err error) {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
	}
	if c.err == nil {
		c.err = err
	}
	pending := c.pending
	c.pending = map[string]chan Frame{}
	c.mu.Unlock()
	for _, ch := range pending {
		close(ch)
	}
	c.stop()
	c.reqWG.Wait()
	_ = c.t.Close()
	select {
	case <-c.done:
	default:
		close(c.done)
	}
}

// Close ends the connection: the transport is closed, so Serve returns.
func (c *Conn) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return c.t.Close()
}

// Done is closed once Serve has returned and every handler has finished.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err is why the connection ended: nil for a clean EOF or Close.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

func (c *Conn) report(err error) {
	if c.opts.OnError != nil {
		c.opts.OnError(err)
	}
}

func (c *Conn) dispatch(data []byte) {
	f, err := DecodeFrame(data)
	if err != nil {
		c.report(err)
		// A request that can still be identified gets an answer, so its sender
		// does not wait forever.
		var probe struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		var id ID
		if json.Unmarshal(data, &probe) == nil && probe.Method != "" && len(probe.ID) > 0 && id.UnmarshalJSON(probe.ID) == nil {
			_ = c.respond(id, nil, NewError(CodeInvalidRequest, err.Error()))
		}
		return
	}
	switch f.Kind {
	case FrameResponse:
		c.mu.Lock()
		ch, ok := c.pending[f.ID.String()]
		delete(c.pending, f.ID.String())
		c.mu.Unlock()
		if !ok {
			c.report(fmt.Errorf("acp: response to no outstanding call (id %s)", f.ID))
			return
		}
		ch <- f
	case FrameNotification:
		c.h.HandleNotification(c.serveCtx, f.Method, f.Params)
	case FrameRequest:
		ctx := c.serveCtx
		if a, ok := c.h.(admitter); ok {
			ctx = a.admit(ctx, f.Method, f.Params)
		}
		c.reqWG.Add(1)
		go func() {
			defer c.reqWG.Done()
			result, err := c.h.HandleRequest(ctx, f.Method, f.Params)
			var rerr *Error
			if err != nil {
				rerr = toError(err)
			}
			if werr := c.respond(f.ID, result, rerr); werr != nil {
				c.report(werr)
			}
		}()
	}
}

func (c *Conn) respond(id ID, result any, rerr *Error) error {
	frame, err := encodeResponse(id, result, rerr)
	if err != nil {
		frame, _ = encodeResponse(id, nil, NewError(CodeInternalError, err.Error()))
	}
	return c.write(frame)
}

func (c *Conn) write(frame []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.opts.Observe != nil {
		c.opts.Observe(Outbound, frame)
	}
	return c.t.WriteFrame(frame)
}

// Call sends a request and waits for its response, decoding the result into
// result when it is non-nil. A JSON-RPC error comes back as *Error. When ctx
// ends first the call is abandoned and ctx's error returned; a late response
// is dropped.
func (c *Conn) Call(ctx context.Context, method string, params, result any) error {
	p, err := c.Send(method, params)
	if err != nil {
		return err
	}
	return p.Wait(ctx, result)
}

// Pending is a request that has been written and awaits its response.
type Pending struct {
	c      *Conn
	id     ID
	method string
	ch     chan Frame
}

// ID is the request's id.
func (p *Pending) ID() ID { return p.id }

// Send writes a request and returns once it is on the transport, so a caller
// can tell a request that never left (an error here) from one whose answer
// did not come (an error from Wait).
func (c *Conn) Send(method string, params any) (*Pending, error) {
	id := NumberID(c.nextID.Add(1))
	frame, err := encodeRequest(id, method, params)
	if err != nil {
		return nil, err
	}
	p := &Pending{c: c, id: id, method: method, ch: make(chan Frame, 1)}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, ErrConnClosed
	}
	c.pending[id.String()] = p.ch
	c.mu.Unlock()
	if err := c.write(frame); err != nil {
		c.mu.Lock()
		delete(c.pending, id.String())
		c.mu.Unlock()
		return nil, err
	}
	return p, nil
}

// Wait waits for the response; see Call.
func (p *Pending) Wait(ctx context.Context, result any) error {
	select {
	case f, ok := <-p.ch:
		if !ok {
			return ErrConnClosed
		}
		if f.Error != nil {
			return f.Error
		}
		if result != nil {
			if err := json.Unmarshal(f.Result, result); err != nil {
				return fmt.Errorf("acp: %s: decode result: %w", p.method, err)
			}
		}
		return nil
	case <-ctx.Done():
		p.c.mu.Lock()
		delete(p.c.pending, p.id.String())
		p.c.mu.Unlock()
		return ctx.Err()
	}
}

// Notify sends a notification.
func (c *Conn) Notify(_ context.Context, method string, params any) error {
	frame, err := encodeNotification(method, params)
	if err != nil {
		return err
	}
	if c.isClosed() {
		return ErrConnClosed
	}
	return c.write(frame)
}
