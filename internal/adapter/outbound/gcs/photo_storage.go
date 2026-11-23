package gcs

import (
	"context"
	"errors"
	"io"
	"net/url"

	"cloud.google.com/go/storage"
)

type PhotoStorage struct {
	client *storage.Client
	bucket string
}

func NewPhotoStorage(ctx context.Context, bucket string) (*PhotoStorage, error) {
	client, err := storage.NewClient(ctx)
	if err != nil {
		return nil, errors.New("initialize GCS: configure Application Default Credentials")
	}
	return &PhotoStorage{client: client, bucket: bucket}, nil
}

func (s *PhotoStorage) Close() error { return s.client.Close() }

func (s *PhotoStorage) Upload(ctx context.Context, key, contentType string, data []byte) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	writer := s.client.Bucket(s.bucket).Object(key).If(storage.Conditions{DoesNotExist: true}).NewWriter(ctx)
	writer.ContentType = contentType
	writer.CacheControl = "private, max-age=3600"
	writer.ChunkSize = 1 << 20
	if _, err := writer.Write(data); err != nil {
		return "", errors.New("GCS upload failed")
	}
	if err := writer.Close(); err != nil {
		return "", errors.New("GCS upload failed")
	}
	link := url.URL{Scheme: "https", Host: "storage.googleapis.com", Path: "/" + s.bucket + "/" + key}
	return link.String(), nil
}

func (s *PhotoStorage) Delete(ctx context.Context, key string) error {
	err := s.client.Bucket(s.bucket).Object(key).Delete(ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		return nil
	}
	return err
}

// Documents are private and served only after application ownership/admin checks.
func (s *PhotoStorage) Read(ctx context.Context, key string) ([]byte, string, error) {
	reader, err := s.client.Bucket(s.bucket).Object(key).NewReader(ctx)
	if err != nil {
		return nil, "", errors.New("GCS document read failed")
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, (10<<20)+1))
	if err != nil {
		return nil, "", errors.New("GCS document read failed")
	}
	return data, reader.Attrs.ContentType, nil
}
