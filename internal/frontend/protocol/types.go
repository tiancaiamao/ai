package protocol

const acpProtocolVersion = 1

type Conn interface {
	ReadMessage() ([]byte, error)
	WriteMessage([]byte) error
	Close() error
}
type acpContentBlock struct {
	Type     string               `json:"type"`
	Text     string               `json:"text"`
	URI      string               `json:"uri"`
	Resource *acpEmbeddedResource `json:"resource"`
}
type acpEmbeddedResource struct {
	URI  string `json:"uri"`
	Text string `json:"text"`
}
