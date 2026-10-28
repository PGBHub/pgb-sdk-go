// Storage: signed URLs (POST /storage/sign), uploads to a signed URL, and
// private buckets (create with a visibility; going public needs
// ConfirmPublic), against httptest.Server.
package pgbhub

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCreateSignedURLDefaultsToGet(t *testing.T) {
	var got map[string]any
	c := fastClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/storage/sign" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("missing auth header")
		}
		got = decodeBody(t, r)
		respond(w, 200, `{"success":true,"url":"https://acme.pgbhub.app/storage/_signed/tok","path":"/storage/_signed/tok","method":"GET","bucket":"receipts","file_path":"2026/inv-1.pdf","expires_in":900,"expires_at":1700000000,"content_type":null,"bucket_visibility":"private"}`)
	}, Config{})
	out, err := c.Storage.CreateSignedURL(context.Background(), "receipts", "/2026/inv-1.pdf", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got["bucket"] != "receipts" || got["path"] != "2026/inv-1.pdf" || got["method"] != "GET" || len(got) != 3 {
		t.Fatalf("body: %v", got)
	}
	if out.URL != "https://acme.pgbhub.app/storage/_signed/tok" || out.ExpiresAt != 1700000000 || out.BucketVisibility != BucketPrivate || out.ContentType != "" {
		t.Fatalf("result: %+v", out)
	}
}

func TestCreateSignedURLPutWithExpiryAndContentType(t *testing.T) {
	var got map[string]any
	c := fastClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = decodeBody(t, r)
		respond(w, 200, `{"url":"u","method":"PUT"}`)
	}, Config{})
	_, err := c.Storage.CreateSignedURL(context.Background(), "uploads", "a.png", &SignedURLOptions{Method: "put", ExpiresIn: 10 * time.Minute, ContentType: "image/png"})
	if err != nil {
		t.Fatal(err)
	}
	if got["method"] != "PUT" || got["expires_in"] != float64(600) || got["content_type"] != "image/png" {
		t.Fatalf("body: %v", got)
	}
}

func TestCreateSignedURLRefusesBadOptionsWithoutARequest(t *testing.T) {
	var hits int32
	c := fastClient(t, func(w http.ResponseWriter, r *http.Request) { atomic.AddInt32(&hits, 1) }, Config{})
	ctx := context.Background()
	if _, err := c.Storage.CreateSignedURL(ctx, "b", "a", &SignedURLOptions{ContentType: "image/png"}); err == nil {
		t.Fatal("ContentType on GET should fail")
	}
	if _, err := c.Storage.CreateSignedURL(ctx, "b", "a", &SignedURLOptions{Method: "DELETE"}); err == nil {
		t.Fatal("DELETE should fail")
	}
	if _, err := c.Storage.CreateSignedURL(ctx, "b", "a", &SignedURLOptions{ExpiresIn: 1500 * time.Millisecond}); err == nil {
		t.Fatal("fractional ExpiresIn should fail")
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatal("no request should be sent")
	}
}

func TestCreateSignedURLServerRefusalIsAPIError(t *testing.T) {
	c := fastClient(t, func(w http.ResponseWriter, r *http.Request) {
		respond(w, 400, `{"error":"Bucket 'nope' not found."}`)
	}, Config{})
	_, err := c.Storage.CreateSignedURL(context.Background(), "nope", "a", nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 400 || apiErr.Message != "Bucket 'nope' not found." {
		t.Fatalf("err: %v", err)
	}
}

func TestUploadToSignedURLSendsBytesWithoutTheKey(t *testing.T) {
	c := fastClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/storage/_signed/tok" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "" {
			t.Errorf("signed upload must not send the API key")
		}
		if r.Header.Get("Content-Type") != "image/png" {
			t.Errorf("content type: %q", r.Header.Get("Content-Type"))
		}
		b, _ := io.ReadAll(r.Body)
		if string(b) != "abc" {
			t.Errorf("body: %q", b)
		}
		respond(w, 200, `{"success":true,"bucket":"uploads","file_path":"a.png","size_bytes":3}`)
	}, Config{})
	out, err := c.Storage.UploadToSignedURL(context.Background(), "/storage/_signed/tok", strings.NewReader("abc"), "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if !out.Success || out.SizeBytes != 3 || out.FilePath != "a.png" {
		t.Fatalf("result: %+v", out)
	}
}

func TestUploadToSignedURLRefusal(t *testing.T) {
	c := fastClient(t, func(w http.ResponseWriter, r *http.Request) {
		respond(w, 415, `{"error":"This content type can only be uploaded through a signed URL minted for it (content_type)."}`)
	}, Config{})
	_, err := c.Storage.UploadToSignedURL(context.Background(), c.endpoint+"/storage/_signed/tok", strings.NewReader("<svg/>"), "image/svg+xml")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 415 {
		t.Fatalf("err: %v", err)
	}
}

func TestCreateBucketDefaultsToPublic(t *testing.T) {
	var got map[string]any
	c := fastClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/projects/prj_1/storage/buckets" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		got = decodeBody(t, r)
		respond(w, 201, `{"success":true,"bucket":"assets","visibility":"public"}`)
	}, Config{ProjectID: "prj_1"})
	out, err := c.Storage.CreateBucket(context.Background(), "assets", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got["name"] != "assets" || got["visibility"] != "public" {
		t.Fatalf("body: %v", got)
	}
	if out.Name != "assets" || out.Visibility != BucketPublic {
		t.Fatalf("result: %+v", out)
	}
}

func TestCreatePrivateBucket(t *testing.T) {
	var got map[string]any
	c := fastClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = decodeBody(t, r)
		respond(w, 201, `{"success":true,"bucket":"receipts","visibility":"private"}`)
	}, Config{ProjectID: "prj_1"})
	if _, err := c.Storage.CreateBucket(context.Background(), "receipts", &CreateBucketOptions{Visibility: BucketPrivate}); err != nil {
		t.Fatal(err)
	}
	if got["visibility"] != "private" {
		t.Fatalf("body: %v", got)
	}
}

func TestBucketCallsFindTheProject(t *testing.T) {
	t.Setenv("PGBHUB_PROJECT_ID", "")
	c := NewClient(Config{Endpoint: "https://acme.pgbhub.app", APIKey: "k"})
	if ref, err := c.Storage.projectRef(); err != nil || ref != "acme" {
		t.Fatalf("ref %q err %v", ref, err)
	}
	c = NewClient(Config{Endpoint: "https://console.pgbhub.com", APIKey: "k"})
	if _, err := c.Storage.CreateBucket(context.Background(), "x", nil); err == nil || !strings.Contains(err.Error(), "ProjectID") {
		t.Fatalf("err: %v", err)
	}
}

func TestSetBucketVisibilityPrivate(t *testing.T) {
	var got map[string]any
	c := fastClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/projects/prj_1/storage/buckets/receipts/visibility" {
			t.Errorf("path %s", r.URL.Path)
		}
		got = decodeBody(t, r)
		respond(w, 200, `{"success":true,"bucket":"receipts","visibility":"private","previous_visibility":"public","note":"n"}`)
	}, Config{ProjectID: "prj_1"})
	out, err := c.Storage.SetBucketVisibility(context.Background(), "receipts", BucketPrivate, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["visibility"] != "private" {
		t.Fatalf("body: %v", got)
	}
	if out.PreviousVisibility != BucketPublic || out.Note != "n" {
		t.Fatalf("result: %+v", out)
	}
}

func TestSetBucketVisibilityPublicNeedsConfirmation(t *testing.T) {
	var hits int32
	var got map[string]any
	c := fastClient(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		got = decodeBody(t, r)
		respond(w, 200, `{"success":true}`)
	}, Config{ProjectID: "prj_1"})
	ctx := context.Background()
	for _, opts := range []*SetBucketVisibilityOptions{nil, {ConfirmPublic: false}} {
		if _, err := c.Storage.SetBucketVisibility(ctx, "assets", BucketPublic, opts); !errors.Is(err, ErrConfirmPublicRequired) {
			t.Fatalf("err: %v", err)
		}
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatal("nothing should be sent without ConfirmPublic")
	}
	if _, err := c.Storage.SetBucketVisibility(ctx, "assets", BucketPublic, &SetBucketVisibilityOptions{ConfirmPublic: true}); err != nil {
		t.Fatal(err)
	}
	if got["visibility"] != "public" || got["confirm_public"] != true {
		t.Fatalf("body: %v", got)
	}
}
