package transport

// Conn is a bidirectional, newline-delimited message channel to a single peer.
type Conn interface {
	ReadMessage() ([]byte, error)
	WriteMessage([]byte) error
	Close() error
}
