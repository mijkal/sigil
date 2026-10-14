package ws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"nhooyr.io/websocket"
)

// A failed write must cancel the connection context. If it does not, the read
// loop stays blocked on a peer that is gone, the client stays registered, and
// every broadcast to it logs "client send buffer full" forever.
func TestWriteLoopFailureCancelsContext(t *testing.T) {
	accepted := make(chan *websocket.Conn, 1)
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Errorf("accept: %v", err)
			return
		}
		accepted <- c
		<-r.Context().Done()
	}))
	defer hs.Close()

	cc, _, err := websocket.Dial(context.Background(), "ws"+hs.URL[len("http"):], nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer cc.CloseNow()
	conn := <-accepted
	conn.CloseNow() // every later write on this side fails

	s := &Server{log: zerolog.Nop()}
	client := &Client{ID: "ws_test", conn: conn, send: make(chan outFrame, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan struct{})
	go func() { s.writeLoop(ctx, cancel, client); close(done) }()
	client.send <- outFrame{data: []byte("x")}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("writeLoop did not return after a failed write")
	}
	if ctx.Err() == nil {
		t.Fatal("writeLoop returned on a failed write without cancelling the context")
	}
}
