package pgbhub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// ─── Storage: private buckets and signed URLs ────────────────────────────
//
// Buckets are public unless made private. A private bucket's objects are
// readable only with the project's secret key (pgb_sec_...), by project
// members in the console, or through a signed URL; publishable keys never
// read them, and their public URLs answer 404.

// BucketVisibility says who can read a bucket's objects.
type BucketVisibility string

const (
	// BucketPublic: anyone with an object's URL can read it (the default).
	BucketPublic BucketVisibility = "public"
	// BucketPrivate: only the secret key, console members or a signed URL.
	BucketPrivate BucketVisibility = "private"
)

// ErrConfirmPublicRequired is returned by SetBucketVisibility when asked to
// make a bucket public without ConfirmPublic. Nothing is sent.
var ErrConfirmPublicRequired = errors.New("pgbhub: making a bucket public exposes every object in it to anyone with its URL; set ConfirmPublic to proceed")

// SignedURLOptions configures CreateSignedURL. A nil *SignedURLOptions means
// a GET URL with the server's default lifetime (15 minutes).
type SignedURLOptions struct {
	// Method is "GET" (download; the default, also answers HEAD) or "PUT" (upload).
	Method string
	// ExpiresIn is the URL's lifetime, in whole seconds. Zero uses the
	// server default (900s); at most 24h for GET and 1h for PUT.
	ExpiresIn time.Duration
	// ContentType (PUT only) binds the upload to exactly this Content-Type.
	// Needed to allow HTML, SVG, XML or JavaScript uploads.
	ContentType string
}

// SignedURL is a signed URL for one object and one method. Anyone holding
// URL can use it until it expires.
type SignedURL struct {
	URL              string           `json:"url"`
	Path             string           `json:"path"`
	Method           string           `json:"method"`
	Bucket           string           `json:"bucket"`
	FilePath         string           `json:"file_path"`
	ExpiresIn        int              `json:"expires_in"`
	ExpiresAt        int64            `json:"expires_at"` // Unix seconds
	ContentType      string           `json:"content_type"`
	BucketVisibility BucketVisibility `json:"bucket_visibility"`
}

// SignedUploadResult is what a signed PUT returns.
type SignedUploadResult struct {
	Success   bool   `json:"success"`
	Bucket    string `json:"bucket"`
	FilePath  string `json:"file_path"`
	SizeBytes int64  `json:"size_bytes"`
}

// CreateBucketOptions configures CreateBucket. A nil value creates a public bucket.
type CreateBucketOptions struct {
	// Visibility defaults to BucketPublic.
	Visibility BucketVisibility
}

// Bucket is a created bucket.
type Bucket struct {
	Success    bool             `json:"success"`
	Name       string           `json:"bucket"`
	Visibility BucketVisibility `json:"visibility"`
}

// SetBucketVisibilityOptions configures SetBucketVisibility.
type SetBucketVisibilityOptions struct {
	// ConfirmPublic must be true to make a bucket public.
	ConfirmPublic bool
}

// BucketVisibilityChange is the result of SetBucketVisibility.
type BucketVisibilityChange struct {
	Success            bool             `json:"success"`
	Bucket             string           `json:"bucket"`
	Visibility         BucketVisibility `json:"visibility"`
	PreviousVisibility BucketVisibility `json:"previous_visibility"`
	// Note is set when a public bucket went private: copies already cached
	// by browsers or the CDN are not recalled.
	Note string `json:"note,omitempty"`
}

// projectRef is the project bucket calls address: the configured ProjectID,
// otherwise the slug in a https://<slug>.pgbhub.app endpoint.
func (s *StorageClient) projectRef() (string, error) {
	if s.client.projectID != "" {
		return s.client.projectID, nil
	}
	domain := os.Getenv("PGBHUB_PROJECT_DOMAIN")
	if domain == "" {
		domain = "pgbhub.app"
	}
	if u, err := url.Parse(s.client.endpoint); err == nil {
		host := strings.ToLower(u.Hostname())
		if slug := strings.TrimSuffix(host, "."+domain); slug != host && slug != "" && !strings.Contains(slug, ".") {
			return slug, nil
		}
	}
	return "", fmt.Errorf("pgbhub: bucket management needs the project: set Config.ProjectID, PGBHUB_PROJECT_ID, or use the project's address (https://<slug>.pgbhub.app) as the endpoint")
}

func (s *StorageClient) bucketsPath(bucket, action string) (string, error) {
	ref, err := s.projectRef()
	if err != nil {
		return "", err
	}
	p := "/api/v1/projects/" + url.PathEscape(ref) + "/storage/buckets"
	if bucket != "" {
		p += "/" + url.PathEscape(bucket) + action
	}
	return p, nil
}

// CreateSignedURL mints a signed URL for one object: GET to download it
// (also from a private bucket) or PUT to upload it. It calls POST
// /storage/sign on the project's address and needs the project's secret
// key, so call it on a server and hand out only the URL.
func (s *StorageClient) CreateSignedURL(ctx context.Context, bucket, path string, opts *SignedURLOptions) (*SignedURL, error) {
	if opts == nil {
		opts = &SignedURLOptions{}
	}
	method := strings.ToUpper(opts.Method)
	if method == "" {
		method = http.MethodGet
	}
	if method != http.MethodGet && method != http.MethodPut {
		return nil, fmt.Errorf("pgbhub: CreateSignedURL method must be GET or PUT, not %q", opts.Method)
	}
	if opts.ContentType != "" && method != http.MethodPut {
		return nil, errors.New("pgbhub: CreateSignedURL ContentType applies only to PUT (upload) URLs")
	}
	body := map[string]any{"bucket": bucket, "path": strings.TrimLeft(path, "/"), "method": method}
	if opts.ExpiresIn != 0 {
		secs := int64(opts.ExpiresIn / time.Second)
		if secs <= 0 || opts.ExpiresIn%time.Second != 0 {
			return nil, errors.New("pgbhub: CreateSignedURL ExpiresIn must be a positive whole number of seconds")
		}
		body["expires_in"] = secs
	}
	if opts.ContentType != "" {
		body["content_type"] = opts.ContentType
	}
	var out SignedURL
	if err := s.client.doRequest(ctx, http.MethodPost, "/storage/sign", body, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UploadToSignedURL PUTs body to a signed upload URL from CreateSignedURL.
// No API key is sent: the URL is the credential. If the URL was minted with
// a ContentType, pass the same one. A relative URL (/storage/_signed/...)
// is resolved against the client's endpoint. Never retried.
func (s *StorageClient) UploadToSignedURL(ctx context.Context, signedURL string, body io.Reader, contentType string) (*SignedUploadResult, error) {
	target := signedURL
	if strings.HasPrefix(target, "/") {
		target = s.client.endpoint + target
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, newAPIError(resp, data)
	}
	var out SignedUploadResult
	if len(data) > 0 {
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, err
		}
	}
	return &out, nil
}

// CreateBucket creates a bucket, public unless opts asks for BucketPrivate.
// Needs the project's secret key (or an account key with storage rights).
func (s *StorageClient) CreateBucket(ctx context.Context, name string, opts *CreateBucketOptions) (*Bucket, error) {
	visibility := BucketPublic
	if opts != nil && opts.Visibility != "" {
		visibility = opts.Visibility
	}
	if visibility != BucketPublic && visibility != BucketPrivate {
		return nil, fmt.Errorf("pgbhub: bucket visibility must be %q or %q, not %q", BucketPublic, BucketPrivate, visibility)
	}
	path, err := s.bucketsPath("", "")
	if err != nil {
		return nil, err
	}
	var out Bucket
	if err := s.client.doRequest(ctx, http.MethodPost, path, map[string]any{"name": name, "visibility": visibility}, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetBucketVisibility makes a bucket private or public. Going private is
// enforced within seconds, but copies a browser or the CDN already fetched
// are not recalled. Going public exposes every object in the bucket, so it
// needs opts.ConfirmPublic; without it ErrConfirmPublicRequired is returned
// and nothing is sent.
func (s *StorageClient) SetBucketVisibility(ctx context.Context, name string, visibility BucketVisibility, opts *SetBucketVisibilityOptions) (*BucketVisibilityChange, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("pgbhub: SetBucketVisibility needs a bucket name")
	}
	body := map[string]any{"visibility": visibility}
	switch visibility {
	case BucketPrivate:
	case BucketPublic:
		if opts == nil || !opts.ConfirmPublic {
			return nil, ErrConfirmPublicRequired
		}
		body["confirm_public"] = true
	default:
		return nil, fmt.Errorf("pgbhub: bucket visibility must be %q or %q, not %q", BucketPublic, BucketPrivate, visibility)
	}
	path, err := s.bucketsPath(name, "/visibility")
	if err != nil {
		return nil, err
	}
	var out BucketVisibilityChange
	if err := s.client.doRequest(ctx, http.MethodPost, path, body, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
