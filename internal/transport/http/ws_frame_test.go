package httpapi

import (
	"bufio"
	"bytes"
	"fmt"
	"net"
	"testing"
	"time"
)

func TestWSAcceptKeyRFC6455Vector(t *testing.T) {
	got := wsAcceptKey("dGhlIHNhbXBsZSBub25jZQ==")
	want := "s3pPLMBiTxaQ9kYGzzhZRbK+xOo="
	if got != want {
		t.Fatalf("accept = %q, want RFC6455 vector %q", got, want)
	}
}

func TestWSFrameRoundTrip(t *testing.T) {
	for _, size := range []int{0, 5, 125, 126, 200, 65535, 65536, 70000} {
		t.Run(fmt.Sprintf("size_%d", size), func(t *testing.T) {
			left, right := net.Pipe()
			defer left.Close()
			defer right.Close()
			payload := bytes.Repeat([]byte("x"), size)
			writer := &wsConn{conn: left}
			reader := &wsConn{conn: right, br: bufio.NewReader(right)}
			writeErr := make(chan error, 1)
			go func() { writeErr <- writer.writeFrame(wsOpcodeText, payload) }()
			_ = right.SetReadDeadline(time.Now().Add(5 * time.Second))
			opcode, got, err := reader.readFrame()
			if err != nil {
				t.Fatalf("readFrame size %d: %v", size, err)
			}
			if werr := <-writeErr; werr != nil {
				t.Fatalf("writeFrame size %d: %v", size, werr)
			}
			if opcode != wsOpcodeText {
				t.Fatalf("opcode = %d, want text(%d)", opcode, wsOpcodeText)
			}
			if !bytes.Equal(got, payload) {
				t.Fatalf("payload size %d: got %d bytes mismatch", size, len(got))
			}
		})
	}
}

func TestWSReadMaskedClientFrame(t *testing.T) {
	// Masked text frame "hi" with mask key 01 02 03 04:
	// 'h'=0x68^0x01=0x69, 'i'=0x69^0x02=0x6b.
	frame := []byte{0x81, 0x82, 0x01, 0x02, 0x03, 0x04, 0x69, 0x6b}
	c := &wsConn{br: bufio.NewReader(bytes.NewReader(frame))}
	opcode, payload, err := c.readFrame()
	if err != nil {
		t.Fatalf("readFrame: %v", err)
	}
	if opcode != wsOpcodeText || string(payload) != "hi" {
		t.Fatalf("frame = opcode %d payload %q, want text/hi", opcode, payload)
	}
}

func TestWSReadFragmentHeaderPing(t *testing.T) {
	// Unmasked ping frame with payload "abc".
	frame := []byte{0x89, 0x03, 'a', 'b', 'c'}
	c := &wsConn{br: bufio.NewReader(bytes.NewReader(frame))}
	opcode, payload, err := c.readFrame()
	if err != nil {
		t.Fatalf("readFrame: %v", err)
	}
	if opcode != wsOpcodePing || string(payload) != "abc" {
		t.Fatalf("frame = opcode %d payload %q, want ping/abc", opcode, payload)
	}
}

func TestWSFrameTooLargeRejected(t *testing.T) {
	// 127-form length announcing wsMaxPayload+1 bytes.
	frame := []byte{0x81, 0xFF, 0, 0, 0, 0, 0, 0x10, 0x01, 0x00} // 0x100001 = 1048577
	c := &wsConn{br: bufio.NewReader(bytes.NewReader(frame))}
	if _, _, err := c.readFrame(); err == nil {
		t.Fatalf("oversized frame accepted, want rejection")
	}
}
