// Package storage is the S3-compatible object storage (Garage locally) that
// holds generated image variants. Errors returned from this package are
// generic: they never contain credentials, the endpoint, the bucket, object
// keys or raw S3 error responses, so callers may log them.
package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

var (
	ErrNotFound    = errors.New("object not found")
	ErrUnavailable = errors.New("object storage is unavailable")

	errInvalidEndpoint = errors.New("S3_ENDPOINT must be an http(s) URL with a host and without credentials, path, query or fragment")
	errInvalidConfig   = errors.New("invalid S3 storage configuration")
	errInvalidStyle    = errors.New("S3_ADDRESSING_STYLE must be path or virtual-hosted")
	errInvalidSize     = errors.New("object size must be positive")
)

// maxRetries bounds the attempts per S3 request (minio-go defaults to 10 with
// exponential backoff), keeping failures well inside the server timeouts.
const maxRetries = 2

// envNames are the storage variables, following the local Resot convention.
var envNames = []string{"S3_ENDPOINT", "S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY", "S3_BUCKET"}

// Config is the validated object storage configuration. Endpoint is
// host[:port]; Secure reports whether it is reached over HTTPS.
type Config struct {
	Endpoint        string
	Secure          bool
	AccessKeyID     string
	SecretAccessKey string
	Bucket          string
	Region          string
	VirtualHosted   bool
}

// ConfigFromEnv reads the S3 variables with getenv. When none is set it
// returns nil and no error, so the API can run without image storage. When
// only some are set it fails closed. Errors name variables, never values.
func ConfigFromEnv(getenv func(string) string) (*Config, error) {
	values := make(map[string]string, len(envNames))
	missing := []string{}
	for _, name := range envNames {
		v := strings.TrimSpace(getenv(name))
		values[name] = v
		if v == "" {
			missing = append(missing, name)
		}
	}
	style := strings.TrimSpace(getenv("S3_ADDRESSING_STYLE"))
	region := strings.TrimSpace(getenv("S3_REGION"))
	if style != "" && style != "path" && style != "virtual-hosted" {
		return nil, errInvalidStyle
	}
	if len(missing) == len(envNames) && style == "" && region == "" {
		return nil, nil
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("S3 storage is partially configured; missing %s", strings.Join(missing, ", "))
	}

	endpoint, secure, err := parseEndpoint(values["S3_ENDPOINT"])
	if err != nil {
		return nil, err
	}
	return &Config{
		Endpoint:        endpoint,
		Secure:          secure,
		AccessKeyID:     values["S3_ACCESS_KEY_ID"],
		SecretAccessKey: values["S3_SECRET_ACCESS_KEY"],
		Bucket:          values["S3_BUCKET"],
		Region:          region,
		VirtualHosted:   style == "virtual-hosted",
	}, nil
}

// parseEndpoint accepts scheme://host[:port] with an optional trailing slash.
func parseEndpoint(raw string) (string, bool, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.Hostname() == "" ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || strings.Contains(raw, "#") {
		return "", false, errInvalidEndpoint
	}
	switch u.Scheme {
	case "https":
		return u.Host, true, nil
	case "http":
		return u.Host, false, nil
	default:
		return "", false, errInvalidEndpoint
	}
}

// Object is a stored object being read. The caller must close Body.
type Object struct {
	Body        io.ReadCloser
	Size        int64
	ContentType string
	ETag        string
}

// S3Store reads and writes objects of one bucket.
type S3Store struct {
	client *minio.Client
	bucket string
}

// NewS3Store uses path-style addressing unless virtual-hosted is requested.
func NewS3Store(cfg Config) (*S3Store, error) {
	lookup := minio.BucketLookupPath
	if cfg.VirtualHosted {
		lookup = minio.BucketLookupDNS
	}
	client, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:        credentials.NewStaticV4(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		Secure:       cfg.Secure,
		BucketLookup: lookup,
		Region:       cfg.Region,
		MaxRetries:   maxRetries,
	})
	if err != nil {
		return nil, errInvalidConfig
	}
	return &S3Store{client: client, bucket: cfg.Bucket}, nil
}

// NewFromEnv returns the configured store, or nil without error when no S3
// variable is set. Partial or invalid configuration is an error.
func NewFromEnv(getenv func(string) string) (*S3Store, error) {
	cfg, err := ConfigFromEnv(getenv)
	if err != nil || cfg == nil {
		return nil, err
	}
	return NewS3Store(*cfg)
}

func (s *S3Store) Put(ctx context.Context, key string, data []byte, contentType string) error {
	_, err := s.client.PutObject(ctx, s.bucket, key, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		return mapError(err)
	}
	return nil
}

// PutStream uploads exactly size bytes read from r. With a known size
// minio-go streams the object (in parts above 16 MiB) instead of buffering it
// whole; an r that is also an io.ReaderAt (such as an *io.SectionReader over
// a file) is read part by part, and a failed multipart upload is aborted.
func (s *S3Store) PutStream(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	if size <= 0 {
		return errInvalidSize
	}
	_, err := s.client.PutObject(ctx, s.bucket, key, r, size, minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		return mapError(err)
	}
	return nil
}

func (s *S3Store) Get(ctx context.Context, key string) (*Object, error) {
	obj, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, mapError(err)
	}
	info, err := obj.Stat()
	if err != nil {
		_ = obj.Close()
		return nil, mapError(err)
	}
	return &Object{Body: obj, Size: info.Size, ContentType: info.ContentType, ETag: info.ETag}, nil
}

func (s *S3Store) Delete(ctx context.Context, key string) error {
	if err := s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{}); err != nil {
		return mapError(err)
	}
	return nil
}

// CheckBucket succeeds only when the bucket exists and the credentials may
// access it (S3 HeadBucket via BucketExists). It writes nothing.
func (s *S3Store) CheckBucket(ctx context.Context) error {
	exists, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil || !exists {
		return ErrUnavailable
	}
	return nil
}

// mapError drops the raw S3 error, which can contain the endpoint, bucket,
// key and backend details.
func mapError(err error) error {
	if minio.ToErrorResponse(err).Code == "NoSuchKey" {
		return ErrNotFound
	}
	return ErrUnavailable
}
