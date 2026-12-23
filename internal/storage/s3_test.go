package storage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testAccessKey = "GKtestaccesskey000000000"
	testSecretKey = "super-secret-access-key-value"
	testBucket    = "persefona"
)

func envOf(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func fullEnv() map[string]string {
	return map[string]string{
		"S3_ENDPOINT":          "http://localhost:9001",
		"S3_ACCESS_KEY_ID":     testAccessKey,
		"S3_SECRET_ACCESS_KEY": testSecretKey,
		"S3_BUCKET":            testBucket,
	}
}

func TestConfigFromEnvAbsentMeansNoStorage(t *testing.T) {
	cfg, err := ConfigFromEnv(envOf(map[string]string{"S3_ENDPOINT": "  "}))
	if err != nil || cfg != nil {
		t.Fatalf("expected no storage and no error, got %+v, %v", cfg, err)
	}
}

func TestConfigFromEnvComplete(t *testing.T) {
	cfg, err := ConfigFromEnv(envOf(fullEnv()))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := Config{Endpoint: "localhost:9001", Secure: false, AccessKeyID: testAccessKey, SecretAccessKey: testSecretKey, Bucket: testBucket}
	if *cfg != want {
		t.Fatalf("expected %+v, got %+v", want, *cfg)
	}

	env := fullEnv()
	env["S3_ENDPOINT"] = "https://s3.example.com"
	cfg, err = ConfigFromEnv(envOf(env))
	if err != nil || cfg.Endpoint != "s3.example.com" || !cfg.Secure {
		t.Fatalf("unexpected https config %+v, %v", cfg, err)
	}
}

func TestConfigFromEnvVirtualHostedOptions(t *testing.T) {
	env := fullEnv()
	env["S3_ADDRESSING_STYLE"] = "virtual-hosted"
	env["S3_REGION"] = "test-region"
	cfg, err := ConfigFromEnv(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.VirtualHosted || cfg.Region != "test-region" {
		t.Fatal("explicit addressing and region were ignored")
	}
	env["S3_ADDRESSING_STYLE"] = testSecretKey
	if _, err := ConfigFromEnv(envOf(env)); err == nil {
		t.Fatal("unsupported addressing style was accepted")
	} else {
		assertNoSecrets(t, err)
	}
}

func TestNewFromEnvSignsVirtualHostedURL(t *testing.T) {
	env := fullEnv()
	env["S3_ENDPOINT"] = "https://s3.example.test"
	env["S3_ADDRESSING_STYLE"] = "virtual-hosted"
	env["S3_REGION"] = "test-region"
	store, err := NewFromEnv(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	signed, err := store.client.PresignedGetObject(context.Background(), testBucket, "cover.jpg", time.Minute, nil)
	if err != nil {
		t.Fatal(err)
	}
	if signed.Host != "persefona.s3.example.test" || signed.Path != "/cover.jpg" {
		t.Fatalf("expected bucket in host, got host %q and path %q", signed.Host, signed.Path)
	}
	if !strings.Contains(signed.Query().Get("X-Amz-Credential"), "/test-region/s3/aws4_request") {
		t.Fatal("request was not signed for the configured region")
	}
}

func TestConfigFromEnvPartialFailsClosedWithoutValues(t *testing.T) {
	for _, missing := range []string{"S3_ENDPOINT", "S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY", "S3_BUCKET"} {
		env := fullEnv()
		delete(env, missing)
		cfg, err := ConfigFromEnv(envOf(env))
		if err == nil || cfg != nil {
			t.Fatalf("missing %s: expected error, got %+v", missing, cfg)
		}
		if !strings.Contains(err.Error(), missing) {
			t.Errorf("missing %s: error should name the variable, got %q", missing, err)
		}
		assertNoSecrets(t, err)
	}
}

func TestConfigFromEnvRejectsInvalidEndpoints(t *testing.T) {
	for _, endpoint := range []string{
		"localhost:9001",
		"ftp://localhost:9001",
		"http://",
		"http://GKuser:" + testSecretKey + "@localhost:9001",
		"http://localhost:9001/persefona",
		"http://localhost:9001?x=1",
		"http://localhost:9001#x",
		"://bad",
	} {
		env := fullEnv()
		env["S3_ENDPOINT"] = endpoint
		cfg, err := ConfigFromEnv(envOf(env))
		if err == nil || cfg != nil {
			t.Errorf("%q: expected error", endpoint)
			continue
		}
		assertNoSecrets(t, err)
		if strings.Contains(err.Error(), endpoint) {
			t.Errorf("%q: error must not echo the endpoint: %q", endpoint, err)
		}
	}
}

func TestNewFromEnv(t *testing.T) {
	store, err := NewFromEnv(envOf(nil))
	if err != nil || store != nil {
		t.Fatalf("absent config: expected no store and no error, got %v, %v", store, err)
	}

	partial := fullEnv()
	delete(partial, "S3_BUCKET")
	if store, err := NewFromEnv(envOf(partial)); err == nil || store != nil {
		t.Fatalf("partial config: expected error, got %v", store)
	} else {
		assertNoSecrets(t, err)
	}

	store, err = NewFromEnv(envOf(fullEnv()))
	if err != nil || store == nil {
		t.Fatalf("complete config: expected a store, got %v, %v", store, err)
	}
}

func assertNoSecrets(t *testing.T, err error) {
	t.Helper()
	for _, secret := range []string{testSecretKey, testAccessKey} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error leaked a credential: %q", err)
		}
	}
}

// fakeS3 is a minimal path-style S3 endpoint for one bucket.
type fakeS3 struct {
	mu       sync.Mutex
	objects  map[string][]byte
	types    map[string]string
	requests []string
	fail     bool
	// noBucket answers HeadBucket with 404; deny answers it with 403.
	noBucket bool
	deny     bool
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential="+testAccessKey+"/") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.URL.Query().Has("location") {
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/">garage</LocationConstraint>`)
		return
	}
	if f.fail {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>InternalError</Code><Message>backend secret detail at 10.0.0.9</Message></Error>`)
		return
	}
	if r.Method == http.MethodHead && strings.TrimSuffix(r.URL.Path, "/") == "/"+testBucket {
		switch {
		case f.deny:
			w.WriteHeader(http.StatusForbidden)
		case f.noBucket:
			w.WriteHeader(http.StatusNotFound)
		}
		return
	}
	key, ok := strings.CutPrefix(r.URL.Path, "/"+testBucket+"/")
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	switch r.Method {
	case http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		if strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), "STREAMING-") {
			body = decodeAWSChunked(body)
		}
		f.objects[key] = body
		f.types[key] = r.Header.Get("Content-Type")
		w.Header().Set("ETag", `"etag-`+key+`"`)
	case http.MethodGet, http.MethodHead:
		body, exists := f.objects[key]
		if !exists {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusNotFound)
			if r.Method == http.MethodGet {
				_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>NoSuchKey</Code><Message>missing</Message><Key>`+key+`</Key></Error>`)
			}
			return
		}
		w.Header().Set("Content-Type", f.types[key])
		w.Header().Set("ETag", `"abc123"`)
		w.Header().Set("Last-Modified", "Wed, 02 Dec 2026 10:00:00 GMT")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		if r.Method == http.MethodGet {
			_, _ = w.Write(body)
		}
	case http.MethodDelete:
		delete(f.objects, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// decodeAWSChunked strips the aws-chunked framing ("<hex size>;chunk-
// signature=...\r\n<data>\r\n") that minio-go uses for signed streaming
// uploads over plain HTTP. Real S3 servers, including Garage, decode it.
func decodeAWSChunked(b []byte) []byte {
	out := []byte{}
	for len(b) > 0 {
		header, rest, ok := strings.Cut(string(b), "\r\n")
		if !ok {
			break
		}
		sizeHex, _, _ := strings.Cut(header, ";")
		size, err := strconv.ParseInt(sizeHex, 16, 64)
		if err != nil || size == 0 || int(size) > len(rest) {
			break
		}
		out = append(out, rest[:size]...)
		b = []byte(strings.TrimPrefix(rest[size:], "\r\n"))
	}
	return out
}

func newTestStore(t *testing.T) (*S3Store, *fakeS3) {
	t.Helper()
	fake := &fakeS3{objects: map[string][]byte{}, types: map[string]string{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	env := fullEnv()
	env["S3_ENDPOINT"] = srv.URL
	cfg, err := ConfigFromEnv(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewS3Store(*cfg)
	if err != nil {
		t.Fatal(err)
	}
	return store, fake
}

func TestS3StorePutGetDeleteRoundTrip(t *testing.T) {
	store, fake := newTestStore(t)
	ctx := context.Background()
	key := "articles/42/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/card.jpg"
	data := []byte("\xff\xd8synthetic jpeg bytes\xff\xd9")

	if err := store.Put(ctx, key, data, "image/jpeg"); err != nil {
		t.Fatalf("put: %v", err)
	}
	if fake.types[key] != "image/jpeg" {
		t.Errorf("expected stored content type image/jpeg, got %q", fake.types[key])
	}

	obj, err := store.Get(ctx, key)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	body, err := io.ReadAll(obj.Body)
	_ = obj.Body.Close()
	if err != nil || string(body) != string(data) {
		t.Fatalf("expected original bytes, got %q, %v", body, err)
	}
	if obj.Size != int64(len(data)) || obj.ETag != "abc123" {
		t.Errorf("unexpected object info size=%d etag=%q", obj.Size, obj.ETag)
	}

	if err := store.Delete(ctx, key); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := store.Get(ctx, key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestS3StoreErrorsAreGeneric(t *testing.T) {
	store, fake := newTestStore(t)
	ctx := context.Background()
	fake.fail = true

	key := "articles/42/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/detail.jpg"
	putErr := store.Put(ctx, key, []byte("x"), "image/jpeg")
	// Retries are bounded so a failing backend cannot hold a request for
	// longer than the server timeouts.
	puts := 0
	for _, req := range fake.requests {
		if strings.HasPrefix(req, http.MethodPut) {
			puts++
		}
	}
	if puts < 1 || puts > maxRetries {
		t.Errorf("expected 1..%d PUT attempts, got %d", maxRetries, puts)
	}
	errs := []error{putErr, store.Delete(ctx, key)}
	_, getErr := store.Get(ctx, key)
	errs = append(errs, getErr)
	for i, err := range errs {
		if !errors.Is(err, ErrUnavailable) {
			t.Errorf("%d: expected ErrUnavailable, got %v", i, err)
			continue
		}
		for _, leak := range []string{"secret detail", "10.0.0.9", "127.0.0.1", testSecretKey, testAccessKey, testBucket, key} {
			if strings.Contains(err.Error(), leak) {
				t.Errorf("%d: error leaked %q: %q", i, leak, err)
			}
		}
	}
}

func TestS3StoreCheckBucketRequiresExistenceAndAccess(t *testing.T) {
	cases := map[string]struct {
		configure func(*fakeS3)
		wantErr   bool
	}{
		"exists and accessible": {func(*fakeS3) {}, false},
		"missing bucket":        {func(f *fakeS3) { f.noBucket = true }, true},
		"access denied":         {func(f *fakeS3) { f.deny = true }, true},
		"backend error":         {func(f *fakeS3) { f.fail = true }, true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			store, fake := newTestStore(t)
			tc.configure(fake)

			err := store.CheckBucket(context.Background())
			if tc.wantErr {
				if !errors.Is(err, ErrUnavailable) {
					t.Fatalf("expected ErrUnavailable, got %v", err)
				}
				for _, leak := range []string{"secret detail", "10.0.0.9", "127.0.0.1", testSecretKey, testAccessKey, testBucket} {
					if strings.Contains(err.Error(), leak) {
						t.Errorf("error leaked %q: %q", leak, err)
					}
				}
			} else if err != nil {
				t.Fatalf("expected nil, got %v", err)
			}

			fake.mu.Lock()
			defer fake.mu.Unlock()
			heads := 0
			for _, req := range fake.requests {
				method, path, _ := strings.Cut(req, " ")
				if method != http.MethodGet && method != http.MethodHead {
					t.Errorf("CheckBucket must not write, sent %s", req)
				}
				if method == http.MethodHead && strings.TrimSuffix(path, "/") == "/"+testBucket {
					heads++
				}
			}
			if heads < 1 {
				t.Errorf("expected a HeadBucket request, got %v", fake.requests)
			}
		})
	}
}

func TestS3StoreCheckBucketHonorsContext(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(block) })
	env := fullEnv()
	env["S3_ENDPOINT"] = srv.URL
	cfg, err := ConfigFromEnv(envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewS3Store(*cfg)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	if err := store.CheckBucket(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("CheckBucket ignored the deadline: %v", elapsed)
	}
}

func TestS3StorePutStreamUploadsExactlySizeBytes(t *testing.T) {
	store, fake := newTestStore(t)
	ctx := context.Background()
	key := "annual-reports/7/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a.pdf"
	data := []byte("%PDF-1.7\nsynthetic\n%%EOF\n")

	if err := store.PutStream(ctx, key, io.NewSectionReader(strings.NewReader(string(data)), 0, int64(len(data))), int64(len(data)), "application/pdf"); err != nil {
		t.Fatalf("put stream: %v", err)
	}
	if string(fake.objects[key]) != string(data) || fake.types[key] != "application/pdf" {
		t.Fatalf("unexpected stored object %q (%q)", fake.objects[key], fake.types[key])
	}

	if err := store.PutStream(ctx, key, strings.NewReader(""), 0, "application/pdf"); err == nil {
		t.Fatal("expected an error for a non-positive size")
	}
}
