package api

import (
	"net/http"

	"github.com/coder/websocket"
)

// accept begins the WebSocket that a request asks for. In a browser the server has no connection to take over:
// the page's end and this one are both made by the worker (web/demo/worker.ts), which names this one in a header.
func accept(_ http.ResponseWriter, r *http.Request, o *websocket.AcceptOptions) (*websocket.Conn, error) {
	c, _, err := websocket.Dial(r.Context(), r.Header.Get("Demo-Socket"), &websocket.DialOptions{Subprotocols: o.Subprotocols})
	return c, err
}
