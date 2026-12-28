package tunnel

import (
	"bytes"
	"encoding/binary"
	"io"
	"reflect"
	"testing"
)

// OPEN_OK and the first HTTP bytes may arrive in the same transport read.
func TestReadLeavesPayloadOnStream(t *testing.T) {
	var stream bytes.Buffer
	want := Message{Type: "OPEN_OK"}
	if err := Write(&stream, want); err != nil {
		t.Fatal(err)
	}
	stream.WriteString("HTTP/1.1")
	got, err := Read(&stream)
	if err != nil || !reflect.DeepEqual(got, want) || stream.String() != "HTTP/1.1" {
		t.Fatalf("message=%v err=%v remaining=%q", got, err, stream.String())
	}
}

func TestInvalidControlFrame(t *testing.T) {
	for _, length := range []uint32{0, maxFrame + 1} {
		header := binary.BigEndian.AppendUint32(nil, length)
		if _, err := Read(bytes.NewReader(header)); err == nil || err == io.EOF {
			t.Fatalf("frame length %d: expected length rejection, got %v", length, err)
		}
	}
}
