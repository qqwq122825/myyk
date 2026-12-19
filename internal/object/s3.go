package object

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	"github.com/prometheus/client_golang/prometheus"
)

// S3Options uses an existing dedicated bucket. A blank endpoint uses AWS S3;
// custom endpoints use path-style requests (MinIO). Credentials are injected.
type S3Options struct {
	Bucket, Region, Endpoint, Scope string
	Credentials                     aws.CredentialsProvider
}

type S3Store struct {
	client *s3.Client
	bucket *string
	prefix string
	usage  prometheus.Gauge
	failed prometheus.Counter
}

var _ Store = (*S3Store)(nil)

func NewS3(o S3Options) (*S3Store, error) {
	if o.Bucket == "" || strings.ContainsAny(o.Bucket, "/\\?#@ \t") || o.Region == "" || !valid(o.Scope) || o.Credentials == nil {
		return nil, errors.New("S3 requires a bucket, region, namespace and credentials")
	}
	if o.Endpoint != "" {
		u, err := url.Parse(o.Endpoint)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" ||
			(u.Scheme != "https" && !(u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback())) {
			return nil, errors.New("S3 endpoint must be an HTTPS origin or numeric HTTP loopback")
		}
	}
	httpClient := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	client := s3.NewFromConfig(aws.Config{Region: o.Region, Credentials: aws.NewCredentialsCache(o.Credentials), HTTPClient: httpClient, RetryMaxAttempts: 3,
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired}, func(opts *s3.Options) {
		if o.Endpoint != "" {
			opts.BaseEndpoint = aws.String(strings.TrimSuffix(o.Endpoint, "/"))
			opts.UsePathStyle = true
		}
	})
	return &S3Store{client: client, bucket: aws.String(o.Bucket), prefix: "ykgo/v1/" + hex.EncodeToString([]byte(o.Scope)) + "/"}, nil
}
func (s *S3Store) Register(r prometheus.Registerer) {
	s.failed, s.usage = registerMetrics(r)
}
func (s *S3Store) key(k string) *string { return aws.String(s.prefix + hex.EncodeToString([]byte(k))) }
func s3Code(err error) string {
	var api smithy.APIError
	if errors.As(err, &api) {
		return api.ErrorCode()
	}
	return ""
}
func translate(err error) error {
	switch s3Code(err) {
	case "NoSuchKey", "NotFound":
		return fs.ErrNotExist
	case "PreconditionFailed", "ConditionalRequestConflict":
		return ErrExists
	}
	return err
}
func (s *S3Store) Put(ctx context.Context, k string, data []byte) (err error) {
	defer func() {
		if err != nil && s.failed != nil {
			s.failed.Inc()
		}
	}()
	if !valid(k) || len(data) > MaxSize {
		return fs.ErrInvalid
	}
	// Never substitute a check-then-write for the atomic precondition.
	_, err = s.client.PutObject(ctx, &s3.PutObjectInput{Bucket: s.bucket, Key: s.key(k), Body: bytes.NewReader(data), ContentLength: aws.Int64(int64(len(data))), IfNoneMatch: aws.String("*")})
	if !errors.Is(translate(err), ErrExists) {
		return err
	}
	old, e := s.Get(ctx, k)
	if e != nil {
		return e
	}
	if bytes.Equal(old, data) {
		return nil
	}
	return ErrExists
}
func (s *S3Store) Get(ctx context.Context, k string) ([]byte, error) {
	if !valid(k) {
		return nil, fs.ErrInvalid
	}
	result, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: s.bucket, Key: s.key(k)})
	if err != nil {
		return nil, translate(err)
	}
	defer result.Body.Close()
	data, err := io.ReadAll(io.LimitReader(result.Body, MaxSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxSize {
		return nil, fs.ErrInvalid
	}
	return data, nil
}
func (s *S3Store) Stat(ctx context.Context, k string) (Info, error) {
	if !valid(k) {
		return Info{}, fs.ErrInvalid
	}
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: s.bucket, Key: s.key(k)})
	if err != nil {
		return Info{}, translate(err)
	}
	if out.LastModified == nil || out.ContentLength == nil {
		return Info{}, errors.New("missing S3 metadata")
	}
	return Info{*out.ContentLength, *out.LastModified}, nil
}
func (s *S3Store) Delete(ctx context.Context, k string) error {
	if !valid(k) {
		return fs.ErrInvalid
	}
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: s.bucket, Key: s.key(k)})
	if s3Code(err) == "NoSuchKey" {
		return nil
	}
	return err
}
func (s *S3Store) Grant(k string, ttl time.Duration) (Ticket, error) {
	return grant(s, k, ttl)
}
func (s *S3Store) walk(ctx context.Context, prefix string, visit func(types.Object) error) error {
	pages := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{Bucket: s.bucket, Prefix: s.key(prefix)})
	for pages.HasMorePages() {
		result, err := pages.NextPage(ctx)
		if err != nil {
			return err
		}
		for _, entry := range result.Contents {
			key := aws.ToString(entry.Key)
			if !strings.HasPrefix(key, s.prefix) {
				continue
			}
			raw, e := hex.DecodeString(strings.TrimPrefix(key, s.prefix))
			if e != nil || !valid(string(raw)) || !strings.HasPrefix(string(raw), prefix) || *s.key(string(raw)) != key {
				continue
			}
			if err := visit(entry); err != nil {
				return err
			}
		}
	}
	return nil
}
func (s *S3Store) Sweep(ctx context.Context, prefix string, before time.Time, limit int) (int, error) {
	if !valid(prefix) || limit < 1 || limit > 10000 {
		return 0, fs.ErrInvalid
	}
	n := 0
	err := s.walk(ctx, prefix, func(entry types.Object) error {
		if entry.LastModified == nil || !entry.LastModified.Before(before) {
			return nil
		}
		if aws.ToString(entry.ETag) == "" {
			return errors.New("missing S3 ETag")
		}
		_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: s.bucket, Key: entry.Key, IfMatch: entry.ETag})
		if err != nil {
			return fmt.Errorf("conditional sweep: %w", translate(err))
		}
		n++
		if n == limit {
			return fs.SkipAll
		}
		return nil
	})
	if errors.Is(err, fs.SkipAll) {
		err = nil
	}
	return n, err
}
func (s *S3Store) Usage(ctx context.Context) (int64, error) {
	var total int64
	err := s.walk(ctx, "", func(entry types.Object) error {
		if entry.Size == nil {
			return errors.New("missing S3 size")
		}
		total += *entry.Size
		return nil
	})
	if err == nil && s.usage != nil {
		s.usage.Set(float64(total))
	}
	return total, err
}
