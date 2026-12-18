package muse

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	maxNoiseChunk    = 65489
	serviceDaemon    = 0
	serviceSentinel  = 1
	defaultNoiseWS   = "wss://hatch.metaaivm.com/v1/noise"
	noiseDialTimeout = 12 * time.Second
	noiseMsg2Timeout = 10 * time.Second
)

var (
	errReadTimeout = errors.New("muse: noise read timeout")
	errNoiseCVM    = errors.New("muse: confidential VM requires web proof flow")
)

// resolveNoiseWSURL mirrors the reference gateway URL resolution:
// public metaaivm/muse/meta hosts get path /v1/noise; anything else
// falls back to the default hatch gateway.
func resolveNoiseWSURL(gatewayURL string) string {
	trimmed := strings.TrimSpace(gatewayURL)
	if trimmed != "" {
		normalized := ""
		switch {
		case strings.HasPrefix(trimmed, "wss://") || strings.HasPrefix(trimmed, "ws://"):
			normalized = trimmed
		case strings.HasPrefix(trimmed, "https://"):
			normalized = "wss://" + strings.TrimPrefix(trimmed, "https://")
		case strings.HasPrefix(trimmed, "http://"):
			normalized = "ws://" + strings.TrimPrefix(trimmed, "http://")
		case strings.Contains(trimmed, "."):
			normalized = "wss://" + trimmed
		}
		if normalized != "" {
			if parsed, err := url.Parse(normalized); err == nil {
				host := strings.ToLower(parsed.Hostname())
				isPublic := host == "hatch.metaaivm.com" ||
					strings.HasSuffix(host, ".metaaivm.com") ||
					strings.HasSuffix(host, ".muse.ai") ||
					strings.HasSuffix(host, ".meta.ai")
				if isPublic {
					path := strings.TrimRight(parsed.Path, "/")
					if path == "" || !strings.HasSuffix(path, "/v1/noise") {
						parsed.Path = "/v1/noise"
					}
					parsed.RawQuery = ""
					return parsed.String()
				}
			}
		}
	}
	return defaultNoiseWS
}

type streamEventKind int

const (
	evResponse streamEventKind = iota
	evBodyChunk
	evReset
)

type streamEvent struct {
	kind     streamEventKind
	streamID uint64
	status   uint64
	body     []byte
	endBody  bool
	code     uint64
	reason   string
}

type noiseConn struct {
	ws           *wsClient
	initiator    *noiseInitiator
	sendNonce    uint64
	recvNonce    uint64
	assemblies   map[uint64]map[int][]byte
	nextStreamID uint64
	subLineBuf   string
	subLines     []string
}

// connectNoise dials the gateway (resolved URL first, default second)
// and runs the Noise XX handshake. A confidential Msg2 payload is
// reported as errNoiseCVM. Both candidates exit through the account's
// egress (M8-C): the fallback is a different gateway host, never a
// different network path — a dead proxy closes both.
func connectNoise(ctx context.Context, creds GatewayCreds) (*noiseConn, error) {
	resolved, err := resolvedEgress(ctx)
	if err != nil {
		return nil, err
	}
	candidates := []string{resolveNoiseWSURL(creds.GatewayURL), defaultNoiseWS}
	var lastErr error
	for i, base := range candidates {
		if i > 0 && base == candidates[0] {
			continue
		}
		u, err := url.Parse(base)
		if err != nil {
			lastErr = err
			continue
		}
		q := u.Query()
		q.Set("vm_id", creds.VMID)
		q.Set("auth_token", creds.AuthToken)
		if creds.NotaryToken != nil {
			q.Set("notary_token", *creds.NotaryToken)
		}
		q.Set("app_id", "hatch-web")
		q.Set("request_id", uuid.NewString())
		u.RawQuery = q.Encode()

		ws, err := dialWS(ctx, u.String(), noiseDialTimeout, resolved)
		if err != nil {
			lastErr = fmt.Errorf("muse: noise ws dial: %w", err)
			continue
		}
		conn, err := handshakeNoise(ctx, ws)
		if err != nil {
			ws.close()
			if errors.Is(err, errNoiseCVM) {
				return nil, err
			}
			lastErr = err
			continue
		}
		return conn, nil
	}
	if lastErr == nil {
		lastErr = errors.New("muse: noise ws connect failed")
	}
	return nil, lastErr
}

func handshakeNoise(ctx context.Context, ws *wsClient) (*noiseConn, error) {
	initiator, err := newNoiseInitiator()
	if err != nil {
		return nil, err
	}
	msg1, err := initiator.writeMsg1()
	if err != nil {
		return nil, errNoiseHandshake
	}
	if err := ws.writeBinary(msg1); err != nil {
		return nil, err
	}
	ws.setReadDeadline(time.Now().Add(noiseMsg2Timeout))
	msg2, err := ws.readMessage()
	if err != nil {
		return nil, err
	}
	payload2, err := initiator.readMsg2(msg2)
	if err != nil {
		return nil, errNoiseHandshake
	}
	if Msg2Confidential(payload2) {
		return nil, errNoiseCVM
	}
	msg3, err := initiator.writeMsg3()
	if err != nil {
		return nil, errNoiseHandshake
	}
	if err := ws.writeBinary(msg3); err != nil {
		return nil, err
	}
	if err := initiator.intoTransportMode(); err != nil {
		return nil, err
	}
	return &noiseConn{
		ws:           ws,
		initiator:    initiator,
		assemblies:   make(map[uint64]map[int][]byte),
		nextStreamID: 2,
	}, nil
}

func (c *noiseConn) allocStreamID() uint64 {
	id := c.nextStreamID
	c.nextStreamID++
	return id
}

// encryptRequest mirrors encrypt_noise_request: HTTP-like protobuf
// request wrapped in a service frame, chunked at maxNoiseChunk with
// a random chunk id, each chunk encrypted with the next send nonce.
func (c *noiseConn) encryptRequest(streamID, service uint64, verb, path string, body []byte) ([][]byte, error) {
	app := &pbWriter{}
	app.string(1, verb).string(2, path)
	app.bytes(3, (&pbWriter{}).string(1, "Accept-Encoding").string(2, "identity").finish())
	if verb != "GET" || len(body) > 0 {
		app.bytes(3, (&pbWriter{}).string(1, "content-type").string(2, "application/json").finish())
	}
	if len(body) > 0 {
		app.bytes(4, body)
	}
	appBytes := app.bool(5, true).finish()
	serviceFrame := (&pbWriter{}).uint(1, streamID).bytes(2, appBytes).finish()
	srWriter := &pbWriter{}
	if service != 0 {
		srWriter.uint(1, service)
	}
	serviceReq := srWriter.bytes(2, serviceFrame).finish()

	total := (len(serviceReq) + maxNoiseChunk - 1) / maxNoiseChunk
	if total < 1 {
		total = 1
	}
	var chunkIDBytes [8]byte
	if _, err := rand.Read(chunkIDBytes[:]); err != nil {
		return nil, err
	}
	chunkID := binary.BigEndian.Uint64(chunkIDBytes[:])
	frames := make([][]byte, 0, total)
	for i := 0; i < total; i++ {
		start := i * maxNoiseChunk
		end := (i + 1) * maxNoiseChunk
		if end > len(serviceReq) {
			end = len(serviceReq)
		}
		plain := (&pbWriter{}).
			uint(1, chunkID).
			uint(2, uint64(i)).
			uint(3, uint64(total)).
			bytes(4, serviceReq[start:end]).
			finish()
		ct, err := c.initiator.encryptTransport(c.sendNonce, plain)
		if err != nil {
			return nil, err
		}
		c.sendNonce++
		frames = append(frames, ct)
	}
	return frames, nil
}

func (c *noiseConn) sendRequest(streamID, service uint64, verb, path string, body []byte) error {
	frames, err := c.encryptRequest(streamID, service, verb, path, body)
	if err != nil {
		return err
	}
	for _, f := range frames {
		if err := c.ws.writeBinary(f); err != nil {
			return err
		}
	}
	return nil
}

func isTimeoutErr(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// readNextEvent reads and decrypts frames until one complete service
// event is assembled or the timeout elapses (errReadTimeout).
func (c *noiseConn) readNextEvent(timeout time.Duration) (streamEvent, error) {
	deadline := time.Now().Add(timeout)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return streamEvent{}, errReadTimeout
		}
		c.ws.setReadDeadline(deadline)
		raw, err := c.ws.readMessage()
		if err != nil {
			if isTimeoutErr(err) {
				return streamEvent{}, errReadTimeout
			}
			return streamEvent{}, err
		}
		plain, err := c.initiator.decryptTransport(c.recvNonce, raw)
		if err != nil {
			return streamEvent{}, fmt.Errorf("muse: noise decrypt: %w", err)
		}
		c.recvNonce++
		nf, err := pbDecode(plain)
		if err != nil {
			continue
		}
		chunkID := pbUint(nf, 1, 0)
		idx := int(pbUint(nf, 2, 0))
		total := int(pbUint(nf, 3, 1))
		part := pbBytes(nf, 4)

		var whole []byte
		if total <= 1 {
			whole = part
		} else {
			entry, ok := c.assemblies[chunkID]
			if !ok {
				entry = make(map[int][]byte)
				c.assemblies[chunkID] = entry
			}
			entry[idx] = append([]byte(nil), part...)
			if len(entry) < total {
				continue
			}
			for i := 0; i < total; i++ {
				whole = append(whole, entry[i]...)
			}
			delete(c.assemblies, chunkID)
		}

		sr, err := pbDecode(whole)
		if err != nil {
			continue
		}
		sfBytes := pbBytes(sr, 1)
		if sfBytes == nil {
			continue
		}
		sf, err := pbDecode(sfBytes)
		if err != nil {
			continue
		}
		streamID := pbUint(sf, 1, 0)
		if rBytes := pbBytes(sf, 3); rBytes != nil {
			if rf, err := pbDecode(rBytes); err == nil {
				return streamEvent{
					kind: evResponse, streamID: streamID,
					status: pbUint(rf, 1, 200), body: pbBytes(rf, 3),
					endBody: pbUint(rf, 4, 0) != 0,
				}, nil
			}
		} else if bcBytes := pbBytes(sf, 4); bcBytes != nil {
			if bf, err := pbDecode(bcBytes); err == nil {
				return streamEvent{
					kind: evBodyChunk, streamID: streamID,
					body: pbBytes(bf, 1), endBody: pbUint(bf, 2, 0) != 0,
				}, nil
			}
		} else if rstBytes := pbBytes(sf, 5); rstBytes != nil {
			if rst, err := pbDecode(rstBytes); err == nil {
				return streamEvent{
					kind: evReset, streamID: streamID,
					code: pbUint(rst, 1, 0), reason: string(pbBytes(rst, 2)),
				}, nil
			}
		}
	}
}

// pushSubBytes appends streamed bytes to the NDJSON line buffer and
// queues complete lines, mirroring the reference splitter (including
// the trailing-complete-JSON flush).
func (c *noiseConn) pushSubBytes(data []byte) {
	if len(data) == 0 {
		return
	}
	c.subLineBuf += strings.ToValidUTF8(string(data), "�")
	for {
		pos := strings.Index(c.subLineBuf, "\n")
		if pos < 0 {
			break
		}
		line := strings.TrimSpace(c.subLineBuf[:pos])
		c.subLineBuf = c.subLineBuf[pos+1:]
		if line != "" {
			c.subLines = append(c.subLines, line)
		}
	}
	trimmed := strings.TrimSpace(c.subLineBuf)
	if trimmed != "" && strings.HasSuffix(trimmed, "}") && json.Valid([]byte(trimmed)) {
		c.subLines = append(c.subLines, trimmed)
		c.subLineBuf = ""
	}
}

// unaryJSON sends one request on a fresh stream and collects its
// response body until end_body, buffering subscribe bytes from other
// streams (mirrors the reference unary_json).
func (c *noiseConn) unaryJSON(service uint64, verb, path string, body []byte, timeout time.Duration) (uint64, any, error) {
	targetSID := c.allocStreamID()
	if err := c.sendRequest(targetSID, service, verb, path, body); err != nil {
		return 0, nil, err
	}
	status := uint64(200)
	var respBody []byte
	deadline := time.Now().Add(timeout)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return 0, nil, fmt.Errorf("muse: noise unary %s timeout", path)
		}
		ev, err := c.readNextEvent(remaining)
		if err != nil {
			return 0, nil, err
		}
		switch ev.kind {
		case evResponse:
			if ev.streamID == targetSID {
				status = ev.status
				respBody = append(respBody, ev.body...)
				if ev.endBody {
					var val any
					_ = json.Unmarshal(respBody, &val)
					return status, val, nil
				}
			} else {
				c.pushSubBytes(ev.body)
			}
		case evBodyChunk:
			if ev.streamID == targetSID {
				respBody = append(respBody, ev.body...)
				if ev.endBody {
					var val any
					_ = json.Unmarshal(respBody, &val)
					return status, val, nil
				}
			} else {
				c.pushSubBytes(ev.body)
			}
		case evReset:
			if ev.streamID == targetSID {
				return 0, nil, fmt.Errorf("muse: noise unary %s reset code=%d reason=%s", path, ev.code, ev.reason)
			}
		}
	}
}

// fetchPendingApprovalDetail mirrors the reference sentinel check:
// GET /approvals on the sentinel service; returns the first pending
// approval's ID and human summary. Any transport/parse failure
// reports found=false (reference logs and continues).
func (c *noiseConn) fetchPendingApprovalDetail() (string, string, bool) {
	status, val, err := c.unaryJSON(serviceSentinel, "GET", "/approvals", nil, 8*time.Second)
	if err != nil || status < 200 || status >= 300 {
		return "", "", false
	}
	arr := pendingApprovalArray(val)
	for _, item := range arr {
		m, _ := item.(map[string]any)
		if m == nil {
			continue
		}
		st, _ := m["status"].(string)
		if st == "" {
			st = "pending"
		}
		if strings.ToLower(st) != "pending" {
			continue
		}
		aid, _ := m["approval_id"].(string)
		if strings.TrimSpace(aid) == "" {
			continue
		}
		summary := ""
		for _, k := range []string{"summary", "action_summary", "title", "description"} {
			if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
				summary = strings.TrimSpace(s)
				break
			}
		}
		return strings.TrimSpace(aid), summary, true
	}
	return "", "", false
}

func (c *noiseConn) fetchPendingApproval() bool {
	_, _, found := c.fetchPendingApprovalDetail()
	return found
}

func pendingApprovalArray(val any) []any {
	probe := func(m map[string]any) []any {
		for _, k := range []string{"pending_approvals", "pending", "approvals", "items"} {
			if arr, ok := m[k].([]any); ok {
				return arr
			}
		}
		return nil
	}
	if m, ok := val.(map[string]any); ok {
		if arr := probe(m); arr != nil {
			return arr
		}
		if data, ok := m["data"].(map[string]any); ok {
			return probe(data)
		}
		return nil
	}
	if arr, ok := val.([]any); ok {
		return arr
	}
	return nil
}

func (c *noiseConn) close() {
	if c.ws != nil {
		c.ws.close()
	}
}
