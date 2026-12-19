package object

import (
	"bytes"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
)

func TestS3Endpoint(t *testing.T) {
	o := S3Options{Bucket: "test", Scope: "scope", Region: "us-east-1", Credentials: credentials.NewStaticCredentialsProvider("test", "test", "")}
	for _, v := range []string{"http://example.invalid", "https://user@example.invalid", "https://example.invalid/path", "https://example.invalid?k=v"} {
		o.Endpoint = v
		if _, err := NewS3(o); err == nil {
			t.Fatal("unsafe endpoint accepted")
		}
	}
}

func TestS3Contract(t *testing.T) {
	endpoint := os.Getenv("YK_TEST_MINIO")
	if endpoint == "" {
		t.Skip("run scripts/verify-transports.py")
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() != "127.0.0.1" {
		t.Fatal("test only accepts a disposable loopback MinIO")
	}
	o := S3Options{Bucket: "yk-" + uuid.NewString(), Region: "us-east-1", Scope: "one", Endpoint: endpoint,
		Credentials: credentials.NewStaticCredentialsProvider(os.Getenv("YK_TEST_MINIO_ID"), os.Getenv("YK_TEST_MINIO_SECRET"), "")}
	ctx := t.Context()
	a, err := NewS3(o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: a.bucket}); err != nil {
		t.Fatal(err)
	}
	b, err := NewS3(o)
	if err != nil {
		t.Fatal(err)
	}
	exercise(t, a, b)
	if err = a.Put(ctx, "oversize", make([]byte, MaxSize+1)); !errors.Is(err, fs.ErrInvalid) {
		t.Fatal("oversize", err)
	}
	if _, err = b.Stat(ctx, "a/k"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("stat missing", err)
	}
	o.Scope = "other"
	other, err := NewS3(o)
	if err != nil {
		t.Fatal(err)
	}
	if err = other.Put(ctx, "q/a", []byte("isolated")); err != nil {
		t.Fatal(err)
	}
	data := bytes.Repeat([]byte{0, 255}, MaxSize/2)
	if err = a.Put(ctx, "q/a", data); err != nil {
		t.Fatal(err)
	}
	if got, err := b.Get(ctx, "q/a"); err != nil || !bytes.Equal(got, data) {
		t.Fatal("binary mismatch", err)
	}
	if err = a.Put(ctx, "q/../中文", nil); err != nil {
		t.Fatal(err)
	}
	if n, err := a.Sweep(ctx, "q/", time.Time{}, 10); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if n, err := a.Sweep(ctx, "q/", time.Now().Add(time.Minute), 1); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if n, err := b.Sweep(ctx, "q/", time.Now().Add(time.Minute), 10); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if n, err := other.Usage(ctx); err != nil || n != 8 {
		t.Fatal("namespace leaked", n, err)
	}
	if err = other.Delete(ctx, "q/a"); err != nil {
		t.Fatal(err)
	}
	if _, err = a.client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: a.bucket}); err != nil {
		t.Fatal(err)
	}
	t.Log("MinIO: immutable put, read through second client, stat, ticket expiry, 8 MiB, bounded sweep, namespace isolation and idempotent delete")
}
