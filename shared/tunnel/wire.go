// Package tunnel implements the control protocol shared by cloud and gateway.
package tunnel

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"regexp"
	"sync/atomic"
	"time"
)

const (
	Version          = 1
	HandshakeTimeout = 5 * time.Second
	OpenTimeout      = 2 * time.Second
	maxFrame         = 64 << 10
)

var (
	ErrPaused         = errors.New("organization paused")
	ErrRejected       = errors.New("credential or protocol version rejected")
	ErrUnknownService = errors.New("unknown service")
	ValidID           = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,62}$`)
)

type Message struct {
	Data       json.RawMessage `json:"data,omitempty"`
	Type       string          `json:"type"`
	Version    int             `json:"version,omitempty"`
	ID         string          `json:"id,omitempty"`
	Secret     string          `json:"secret,omitempty"`
	Service    string          `json:"service,omitempty"`
	Previous   string          `json:"previous,omitempty"`
	CanUpgrade bool            `json:"canUpgrade,omitempty"`
	Seq        uint64          `json:"seq,omitempty"`
}

func Read(r io.Reader) (Message, error) {
	var n uint32
	if err := binary.Read(r, binary.BigEndian, &n); err != nil {
		return Message{}, err
	}
	if n == 0 || n > maxFrame {
		return Message{}, errors.New("invalid control frame length")
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return Message{}, err
	}
	var m Message
	err := json.Unmarshal(buf, &m)
	return m, err
}

func Write(w io.Writer, m Message) error {
	buf, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(buf) > maxFrame {
		return errors.New("control frame too large")
	}
	frame := binary.BigEndian.AppendUint32(nil, uint32(len(buf)))
	_, err = w.Write(append(frame, buf...))
	return err
}

func ValidSecret(secret string, digest []byte) bool {
	raw, err := base64.RawURLEncoding.DecodeString(secret)
	if err != nil || len(raw) != 32 {
		return false
	}
	got := sha256.Sum256(raw)
	return subtle.ConstantTimeCompare(got[:], digest) == 1
}

// PingLoop is run by cloud. The read deadline spans three periods; a single
// delayed response does not cause a healthy session to be replaced.
func PingLoop(c net.Conn) error {
	done := make(chan struct{})
	defer close(done)
	var sent atomic.Uint64
	go func() {
		tick := time.NewTicker(15 * time.Second)
		defer tick.Stop()
		for {
			c.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := Write(c, Message{Type: "PING", Seq: sent.Add(1)}); err != nil {
				c.SetReadDeadline(time.Now())
				return
			}
			select {
			case <-done:
				return
			case <-tick.C:
			}
		}
	}()
	var previous uint64
	for {
		c.SetReadDeadline(time.Now().Add(45 * time.Second))
		m, err := Read(c)
		if err != nil {
			return err
		}
		if m.Type != "PONG" || m.Seq != previous+1 || m.Seq > sent.Load() {
			return errors.New("unexpected heartbeat response")
		}
		previous = m.Seq
	}
}

func Respond(c net.Conn) error {
	for {
		c.SetDeadline(time.Now().Add(45 * time.Second))
		m, err := Read(c)
		if err != nil {
			return err
		}
		if m.Type != "PING" {
			return errors.New("unexpected control message")
		}
		if err := Write(c, Message{Type: "PONG", Seq: m.Seq}); err != nil {
			return err
		}
	}
}
