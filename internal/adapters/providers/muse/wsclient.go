package muse

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC6455 accept-key hash, not a security primitive here
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/egress"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// Minimal RFC6455 WebSocket client sufficient for the muse gateway:
// HTTP upgrade with optional TLS, masked binary writes, and frame
// reads with fragmentation reassembly. Server frames arrive unmasked.

var errWSClosed = errors.New("muse: websocket closed")

type wsClient struct {
	conn net.Conn
	r    *bufio.Reader
}

func wsAcceptKey(key string) string {
	h := sha1.New() //nolint:gosec // protocol constant per RFC6455
	io.WriteString(h, key+"258EAFA5-E914-47DA-95CA-C5AB0DC85B11")
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// dialWS performs the client handshake against rawURL (ws:// or
// wss://), dialing through the account's resolved egress (M8-C):
// HTTP CONNECT or SOCKS5 tunnel when a proxy is configured — target
// hostname resolved at the proxy — explicit direct otherwise.
// Environment proxies are never consulted. A dead proxy fails here;
// there is no direct retry.
func dialWS(ctx context.Context, rawURL string, timeout time.Duration, resolved *ports.ResolvedEgress) (*wsClient, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		if u.Scheme == "wss" || u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	addr := net.JoinHostPort(host, port)
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := egress.DialContext(dialCtx, resolved, "tcp", addr)
	if err != nil {
		return nil, err
	}
	if u.Scheme == "wss" || u.Scheme == "https" {
		tlsCfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
		tlsConn := tls.Client(conn, tlsCfg)
		if err := tlsConn.HandshakeContext(dialCtx); err != nil {
			conn.Close()
			if resolved.IsProxy() {
				return nil, egress.WrapTransportError(resolved, err)
			}
			return nil, err
		}
		conn = tlsConn
	}
	c := &wsClient{conn: conn, r: bufio.NewReader(conn)}
	if err := c.handshake(u); err != nil {
		conn.Close()
		return nil, err
	}
	return c, nil
}

func (c *wsClient) handshake(u *url.URL) error {
	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		return err
	}
	key := base64.StdEncoding.EncodeToString(keyBytes)
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	var b strings.Builder
	fmt.Fprintf(&b, "GET %s HTTP/1.1\r\n", path)
	fmt.Fprintf(&b, "Host: %s\r\n", u.Host)
	b.WriteString("Upgrade: websocket\r\n")
	b.WriteString("Connection: Upgrade\r\n")
	fmt.Fprintf(&b, "Sec-WebSocket-Key: %s\r\n", key)
	b.WriteString("Sec-WebSocket-Version: 13\r\n")
	b.WriteString("\r\n")
	if _, err := io.WriteString(c.conn, b.String()); err != nil {
		return err
	}
	statusLine, err := c.r.ReadString('\n')
	if err != nil {
		return err
	}
	if !strings.Contains(statusLine, "101") {
		return fmt.Errorf("muse: websocket upgrade refused: %s", strings.TrimSpace(statusLine))
	}
	wantAccept := wsAcceptKey(key)
	for {
		line, err := c.r.ReadString('\n')
		if err != nil {
			return err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			return nil
		}
		if strings.HasPrefix(strings.ToLower(line), "sec-websocket-accept:") {
			got := strings.TrimSpace(line[len("sec-websocket-accept:"):])
			if got != wantAccept {
				return errors.New("muse: websocket accept key mismatch")
			}
		}
	}
}

func (c *wsClient) setReadDeadline(t time.Time) {
	_ = c.conn.SetReadDeadline(t)
}

// writeBinary sends one masked binary message (FIN set).
func (c *wsClient) writeBinary(payload []byte) error {
	mask := make([]byte, 4)
	if _, err := rand.Read(mask); err != nil {
		return err
	}
	var hdr []byte
	hdr = append(hdr, 0x82) // FIN + binary
	l := len(payload)
	switch {
	case l < 126:
		hdr = append(hdr, byte(l)|0x80)
	case l <= 0xffff:
		hdr = append(hdr, 126|0x80, byte(l>>8), byte(l))
	default:
		hdr = append(hdr, 127|0x80)
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(l))
		hdr = append(hdr, ext[:]...)
	}
	hdr = append(hdr, mask...)
	masked := make([]byte, l)
	for i := range payload {
		masked[i] = payload[i] ^ mask[i%4]
	}
	if _, err := c.conn.Write(hdr); err != nil {
		return err
	}
	_, err := c.conn.Write(masked)
	return err
}

func (c *wsClient) writeControl(opcode byte, payload []byte) error {
	mask := make([]byte, 4)
	if _, err := rand.Read(mask); err != nil {
		return err
	}
	hdr := []byte{0x80 | opcode, byte(len(payload)) | 0x80}
	hdr = append(hdr, mask...)
	masked := make([]byte, len(payload))
	for i := range payload {
		masked[i] = payload[i] ^ mask[i%4]
	}
	if _, err := c.conn.Write(hdr); err != nil {
		return err
	}
	_, err := c.conn.Write(masked)
	return err
}

// readMessage returns the next complete binary message, reassembling
// fragments and answering pings. A read timeout surfaces as a net
// timeout error so callers can distinguish idle from fatal.
func (c *wsClient) readMessage() ([]byte, error) {
	var assembled []byte
	for {
		opcode, payload, fin, err := c.readFrame()
		if err != nil {
			return nil, err
		}
		switch opcode {
		case 0x2: // binary
			if fin {
				return payload, nil
			}
			assembled = append(assembled, payload...)
		case 0x0: // continuation
			assembled = append(assembled, payload...)
			if fin {
				return assembled, nil
			}
		case 0x9: // ping
			_ = c.writeControl(0xA, payload)
		case 0xA: // pong
			continue
		case 0x8: // close
			return nil, errWSClosed
		default:
			continue
		}
	}
}

func (c *wsClient) readFrame() (opcode byte, payload []byte, fin bool, err error) {
	raw := make([]byte, 2)
	if _, err := io.ReadFull(c.r, raw); err != nil {
		return 0, nil, false, err
	}
	fin = raw[0]&0x80 != 0
	opcode = raw[0] & 0x0f
	masked := raw[1]&0x80 != 0
	length := uint64(raw[1] & 0x7f)
	switch length {
	case 126:
		ext := make([]byte, 2)
		if _, err := io.ReadFull(c.r, ext); err != nil {
			return 0, nil, false, err
		}
		length = uint64(binary.BigEndian.Uint16(ext))
	case 127:
		ext := make([]byte, 8)
		if _, err := io.ReadFull(c.r, ext); err != nil {
			return 0, nil, false, err
		}
		length = binary.BigEndian.Uint64(ext)
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(c.r, mask[:]); err != nil {
			return 0, nil, false, err
		}
	}
	payload = make([]byte, length)
	if _, err := io.ReadFull(c.r, payload); err != nil {
		return 0, nil, false, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return opcode, payload, fin, nil
}

func (c *wsClient) close() {
	_ = c.writeControl(0x8, []byte{})
	_ = c.conn.Close()
}
