//go:build !js

package api

import "github.com/coder/websocket"

// accept begins the WebSocket that a request asks for.
var accept = websocket.Accept
