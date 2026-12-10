package filestore

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// fakeTransport is an in-memory S3-shaped endpoint: no sockets, so the
// test runs under sandboxes that forbid listening.
type fakeTransport struct {
	mu        sync.Mutex
	objects   map[string][]byte
	requests  int
	lastAuth  string
	lastHash  string
	lastPath  string
	forbidPut bool
}

func (f *fakeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	f.lastAuth = req.Header.Get("Authorization")
	f.lastHash = req.Header.Get("X-Amz-Content-Sha256")
	f.lastPath = req.URL.Path
	key := strings.TrimPrefix(req.URL.Path, "/muse-lab/")
	respond := func(code int, body []byte) *http.Response {
		return &http.Response{
			StatusCode: code,
			Header:     make(http.Header),
			Body:       io.NopCloser(bytes.NewReader(body)),
			Request:    req,
		}
	}
	switch req.Method {
	case http.MethodPut:
		if f.forbidPut {
			return respond(http.StatusForbidden, []byte("Forbidden")), nil
		}
		body, _ := io.ReadAll(req.Body)
		f.objects[key] = body
		return respond(http.StatusOK, nil), nil
	case http.MethodGet:
		data, ok := f.objects[key]
		if !ok {
			return respond(http.StatusNotFound, []byte("NoSuchKey")), nil
		}
		return respond(http.StatusOK, data), nil
	case http.MethodDelete:
		delete(f.objects, key)
		return respond(http.StatusNoContent, nil), nil
	}
	return respond(http.StatusMethodNotAllowed, nil), nil
}

func newFakeR2(t *testing.T, fake *fakeTransport) *R2 {
	t.Helper()
	fs, err := NewR2("https://r2.example", "muse-lab", "AKIDEXAMPLE", "test-secret")
	if err != nil {
		t.Fatalf("NewR2: %v", err)
	}
	fs.client = &http.Client{Transport: fake}
	return fs
}

func TestR2RoundTripAndSigning(t *testing.T) {
	fake := &fakeTransport{objects: map[string][]byte{}}
	fs := newFakeR2(t, fake)
	ctx := context.Background()
	wsA, wsB := uuid.New(), uuid.New()
	name := uuid.NewString() + ".txt"
	data := []byte("isi lampiran di r2")

	if err := fs.Save(ctx, wsA, name, bytes.NewReader(data)); err != nil {
		t.Fatalf("save: %v", err)
	}
	wantPath := "/muse-lab/" + wsA.String() + "/" + name
	if fake.lastPath != wantPath {
		t.Errorf("PUT path = %q, want %q", fake.lastPath, wantPath)
	}
	if !strings.HasPrefix(fake.lastAuth, "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/") {
		t.Errorf("Authorization = %q, want SigV4 prefix with access key", fake.lastAuth)
	}
	if !strings.Contains(fake.lastAuth, "SignedHeaders=host;x-amz-content-sha256;x-amz-date") {
		t.Errorf("Authorization SignedHeaders missing: %q", fake.lastAuth)
	}
	if fake.lastHash != sha256Hex(data) {
		t.Errorf("X-Amz-Content-Sha256 = %q, want payload hash %q", fake.lastHash, sha256Hex(data))
	}

	rc, err := fs.Open(ctx, wsA, name)
	if err != nil {
		t.Fatalf("open own workspace: %v", err)
	}
	got, _ := io.ReadAll(rc)
	rc.Close()
	if string(got) != string(data) {
		t.Fatalf("round-trip = %q, want %q", got, data)
	}
	if _, err := fs.Open(ctx, wsB, name); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("open other workspace err = %v, want ErrNotExist", err)
	}

	before := fake.requests
	for _, bad := range []string{"../escape.txt", "a/b.txt", "a\\b.txt", "..", ""} {
		if err := fs.Save(ctx, wsA, bad, bytes.NewReader(data)); err == nil {
			t.Errorf("save unsafe name %q accepted", bad)
		}
		if _, err := fs.Open(ctx, wsA, bad); err == nil {
			t.Errorf("open unsafe name %q accepted", bad)
		}
	}
	if fake.requests != before {
		t.Errorf("unsafe names reached the server: requests %d -> %d", before, fake.requests)
	}

	if err := fs.Delete(ctx, wsA, name); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := fs.Open(ctx, wsA, name); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("open after delete err = %v, want ErrNotExist", err)
	}
	if err := fs.Delete(ctx, wsA, name); err != nil {
		t.Fatalf("second delete: %v", err)
	}
}

func TestR2ForbiddenPutSurfacesStatus(t *testing.T) {
	fake := &fakeTransport{objects: map[string][]byte{}, forbidPut: true}
	fs := newFakeR2(t, fake)
	err := fs.Save(context.Background(), uuid.New(), "x.txt", bytes.NewReader([]byte("data")))
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("forbidden put err = %v, want HTTP 403 surfaced", err)
	}
}

func TestNewR2RejectsMissingConfig(t *testing.T) {
	if _, err := NewR2("", "", "", ""); err == nil {
		t.Fatal("NewR2 with empty config accepted")
	} else if !strings.Contains(err.Error(), "R2_ACCESS_KEY_ID") {
		t.Fatalf("error = %q, want it to name R2_ACCESS_KEY_ID", err)
	}
	if got := R2Endpoint("abc123"); got != "https://abc123.r2.cloudflarestorage.com" {
		t.Fatalf("R2Endpoint = %q", got)
	}
}
