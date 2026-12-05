// Package s3 — файлы записей для конвейера: скачать исходник, положить результаты.
package s3

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/usecase"
	s3client "github.com/St1cky1/tiho-recorder/backend/internal/platform/s3"
)

// Store реализует usecase.Objects.
type Store struct {
	client *s3.Client
	bucket string
}

var _ usecase.Objects = (*Store)(nil)

// New создаёт хранилище. Соединение не проверяется: для этого есть Ping.
func New(cfg s3client.Config) *Store {
	return &Store{client: s3client.NewClient(cfg), bucket: cfg.Bucket}
}

// Ping проверяет, что хранилище отвечает и корзина есть.
func (s *Store) Ping(ctx context.Context) error {
	_, err := s.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: &s.bucket})
	return err
}

func (s *Store) Download(ctx context.Context, key, path string) (err error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: &key})
	if s3client.IsNotFound(err) {
		return usecase.ErrObjectNotFound
	}
	if err != nil {
		return err
	}
	defer func() { _ = out.Body.Close() }()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) //nolint:gosec // путь во временной папке задачи
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	_, err = io.Copy(f, out.Body)
	return err
}

func (s *Store) Upload(ctx context.Context, key, path, contentType string) (int64, error) {
	f, err := os.Open(path) //nolint:gosec // путь во временной папке задачи
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	_, err = s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: &s.bucket, Key: &key, Body: f, ContentLength: aws.Int64(st.Size()), ContentType: &contentType,
	})
	return st.Size(), err
}

func (s *Store) Put(ctx context.Context, key string, data []byte, contentType string) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: &s.bucket, Key: &key, Body: bytes.NewReader(data), ContentLength: aws.Int64(int64(len(data))), ContentType: &contentType,
	})
	return err
}
