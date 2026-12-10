package filestore

// Cloudflare R2 (S3-compatible) FileStore. Objects are keyed
// {workspaceID}/{storedName} in a private bucket; this adapter is the
// only path to the bytes, so the API's workspace ACL stays the gate —
// the bucket itself must never be served publicly (no public dev URL,
// no public custom domain).
//
// Signing is AWS Signature Version 4 over region "auto", implemented
// with the standard library only; request bodies are buffered because
// uploads are already capped at 10 MiB by the application layer and
// SigV4 needs the payload hash up front.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// R2 reaches the S3 API at https://{accountID}.r2.cloudflarestorage.com.
const r2DefaultEndpoint = "https://%s.r2.cloudflarestorage.com"

type R2 struct {
	endpoint    string
	bucket      string
	accessKeyID string
	secretKey   string
	region      string
	client      *http.Client
	now         func() time.Time
}

// R2Endpoint builds the S3 API endpoint for an R2 account id.
func R2Endpoint(accountID string) string {
	return fmt.Sprintf(r2DefaultEndpoint, accountID)
}

// NewR2 constructs an R2-backed store. All fields are required; the
// error names the missing fields (never their values).
func NewR2(endpoint, bucket, accessKeyID, secretAccessKey string) (*R2, error) {
	var missing []string
	if strings.TrimSpace(endpoint) == "" {
		missing = append(missing, "endpoint (R2_ACCOUNT_ID)")
	}
	if strings.TrimSpace(bucket) == "" {
		missing = append(missing, "bucket (R2_BUCKET)")
	}
	if strings.TrimSpace(accessKeyID) == "" {
		missing = append(missing, "access key id (R2_ACCESS_KEY_ID)")
	}
	if strings.TrimSpace(secretAccessKey) == "" {
		missing = append(missing, "secret access key (R2_SECRET_ACCESS_KEY)")
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("filestore r2: missing %s", strings.Join(missing, ", "))
	}
	return &R2{
		endpoint: strings.TrimRight(endpoint, "/"), bucket: bucket,
		accessKeyID: accessKeyID, secretKey: secretAccessKey,
		region: "auto", client: http.DefaultClient, now: time.Now,
	}, nil
}

// objectURI returns the request path and escapes each key segment.
func (r *R2) objectURI(key string) string {
	segments := strings.Split(key, "/")
	for i, seg := range segments {
		segments[i] = url.PathEscape(seg)
	}
	return "/" + r.bucket + "/" + strings.Join(segments, "/")
}

func r2ObjectKey(workspaceID uuid.UUID, storedName string) (string, error) {
	if storedName == "" || storedName != storedNameBase(storedName) || strings.Contains(storedName, "..") {
		return "", fmt.Errorf("filestore: unsafe stored name %q", storedName)
	}
	return workspaceID.String() + "/" + storedName, nil
}

func storedNameBase(name string) string {
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		return name[i+1:]
	}
	return name
}

func hmacSHA256(key, data []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(data)
	return h.Sum(nil)
}

// sign applies SigV4 to req with the given payload hash.
func (r *R2) sign(req *http.Request, payloadHash string, now time.Time) {
	now = now.UTC()
	date := now.Format("20060102")
	req.Header.Set("X-Amz-Date", now.Format("20060102T150405Z"))
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	signedHeaders := []string{"host", "x-amz-content-sha256", "x-amz-date"}
	sort.Strings(signedHeaders)
	var canonicalHeaders strings.Builder
	for _, h := range signedHeaders {
		v := req.Host
		if h != "host" {
			v = strings.TrimSpace(req.Header.Get(h))
		}
		fmt.Fprintf(&canonicalHeaders, "%s:%s\n", h, v)
	}
	canonicalURI := req.URL.EscapedPath()
	canonicalRequest := strings.Join([]string{
		req.Method, canonicalURI, "", canonicalHeaders.String(),
		strings.Join(signedHeaders, ";"), payloadHash,
	}, "\n")
	scope := fmt.Sprintf("%s/%s/s3/aws4_request", date, r.region)
	stringToSign := "AWS4-HMAC-SHA256\n" + req.Header.Get("X-Amz-Date") + "\n" + scope + "\n" +
		sha256Hex([]byte(canonicalRequest))
	kDate := hmacSHA256([]byte("AWS4"+r.secretKey), []byte(date))
	kRegion := hmacSHA256(kDate, []byte(r.region))
	kService := hmacSHA256(kRegion, []byte("s3"))
	kSigning := hmacSHA256(kService, []byte("aws4_request"))
	signature := hex.EncodeToString(hmacSHA256(kSigning, []byte(stringToSign)))
	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		r.accessKeyID, scope, strings.Join(signedHeaders, ";"), signature))
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (r *R2) do(ctx context.Context, method, key string, body []byte) (*http.Response, error) {
	payloadHash := sha256Hex(body)
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, r.endpoint+r.objectURI(key), reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.ContentLength = int64(len(body))
	}
	r.sign(req, payloadHash, r.now())
	return r.client.Do(req)
}

func r2StatusError(op string, resp *http.Response) error {
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	resp.Body.Close()
	return fmt.Errorf("filestore r2 %s: HTTP %d: %s", op, resp.StatusCode, strings.TrimSpace(string(snippet)))
}

func (r *R2) Save(ctx context.Context, workspaceID uuid.UUID, storedName string, rd io.Reader) error {
	key, err := r2ObjectKey(workspaceID, storedName)
	if err != nil {
		return err
	}
	data, err := io.ReadAll(rd)
	if err != nil {
		return err
	}
	resp, err := r.do(ctx, http.MethodPut, key, data)
	if err != nil {
		return fmt.Errorf("filestore r2 save: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return r2StatusError("save", resp)
	}
	io.Copy(io.Discard, resp.Body)
	return nil
}

func (r *R2) Open(ctx context.Context, workspaceID uuid.UUID, storedName string) (io.ReadCloser, error) {
	key, err := r2ObjectKey(workspaceID, storedName)
	if err != nil {
		return nil, err
	}
	resp, err := r.do(ctx, http.MethodGet, key, nil)
	if err != nil {
		return nil, fmt.Errorf("filestore r2 open: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, fmt.Errorf("filestore: %w", os.ErrNotExist)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, r2StatusError("open", resp)
	}
	return resp.Body, nil
}

func (r *R2) Delete(ctx context.Context, workspaceID uuid.UUID, storedName string) error {
	key, err := r2ObjectKey(workspaceID, storedName)
	if err != nil {
		return err
	}
	resp, err := r.do(ctx, http.MethodDelete, key, nil)
	if err != nil {
		return fmt.Errorf("filestore r2 delete: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil // idempotent, mirrors the local store
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return r2StatusError("delete", resp)
	}
	io.Copy(io.Discard, resp.Body)
	return nil
}

var _ interface {
	Save(context.Context, uuid.UUID, string, io.Reader) error
	Open(context.Context, uuid.UUID, string) (io.ReadCloser, error)
	Delete(context.Context, uuid.UUID, string) error
} = (*R2)(nil)
