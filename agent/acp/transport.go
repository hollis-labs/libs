package acp

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"sync"
)

// Transport carries whole frames between two peers. A frame is one JSON-RPC
// message without framing: the transport adds and strips whatever delimits
// messages on its medium. Stdio uses newline-delimited JSON
// ([NewStdioTransport]); a message-oriented medium such as a WebSocket maps a
// frame to one text message and needs no delimiter. That is the whole seam: a
// Conn knows nothing else about the medium.
//
// ReadFrame is called from one goroutine; WriteFrame may be called from many
// and must write each frame whole. Close unblocks a pending ReadFrame and is
// safe to call more than once.
type Transport interface {
	// ReadFrame returns the next frame. io.EOF means the peer closed cleanly.
	ReadFrame() ([]byte, error)
	// WriteFrame writes one frame. frame holds no newline.
	WriteFrame(frame []byte) error
	Close() error
}

// ErrFrameTooLarge is returned by a stdio ReadFrame for a line longer than
// MaxFrameBytes.
var ErrFrameTooLarge = errors.New("acp: frame exceeds MaxFrameBytes")

type stdioTransport struct {
	r       *bufio.Reader
	w       io.Writer
	closers []io.Closer

	writeMu   sync.Mutex
	closeOnce sync.Once
	closeErr  error
}

// NewStdioTransport returns a newline-delimited JSON transport reading frames
// from r and writing them to w: an agent passes os.Stdin and os.Stdout, a
// client the child's stdout and stdin. Close closes r and w when they are
// io.Closers. Blank lines are skipped.
func NewStdioTransport(r io.Reader, w io.Writer) Transport {
	t := &stdioTransport{r: bufio.NewReaderSize(r, 64<<10), w: w}
	if c, ok := r.(io.Closer); ok {
		t.closers = append(t.closers, c)
	}
	if c, ok := w.(io.Closer); ok {
		t.closers = append(t.closers, c)
	}
	return t
}

func (t *stdioTransport) ReadFrame() ([]byte, error) {
	for {
		line, err := t.readLine()
		if len(bytes.TrimSpace(line)) > 0 {
			return line, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// readLine reads one line without its newline, bounded by MaxFrameBytes. A
// final line without a newline is returned with io.EOF on the next call.
func (t *stdioTransport) readLine() ([]byte, error) {
	var line []byte
	for {
		chunk, err := t.r.ReadSlice('\n')
		if len(line)+len(chunk) > MaxFrameBytes+1 {
			return nil, ErrFrameTooLarge
		}
		line = append(line, chunk...)
		switch {
		case err == nil:
			return bytes.TrimRight(line, "\r\n"), nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF) && len(line) > 0:
			return line, nil
		default:
			return nil, err
		}
	}
}

func (t *stdioTransport) WriteFrame(frame []byte) error {
	if bytes.IndexByte(frame, '\n') >= 0 {
		return errors.New("acp: frame contains a newline")
	}
	buf := make([]byte, 0, len(frame)+1)
	buf = append(append(buf, frame...), '\n')
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	if _, err := t.w.Write(buf); err != nil {
		return fmt.Errorf("acp: write frame: %w", err)
	}
	return nil
}

func (t *stdioTransport) Close() error {
	t.closeOnce.Do(func() {
		var errs []error
		for _, c := range t.closers {
			if err := c.Close(); err != nil {
				errs = append(errs, err)
			}
		}
		t.closeErr = errors.Join(errs...)
	})
	return t.closeErr
}
