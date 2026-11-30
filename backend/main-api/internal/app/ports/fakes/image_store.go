package fakes

import (
	"context"
	"io"
	"time"

	"main-api/internal/app/domain"
	"main-api/internal/app/ports"
)

var _ ports.ImageStore = (*FakeImageStore)(nil)

// FakeImageStore is an in-memory ports.ImageStore. Uploaded bytes are kept so
// a test can show the whole file reached storage, and Deleted records the
// objects removed.
type FakeImageStore struct {
	Err error
	// PresignErr fails only URL generation, the one storage call that runs on
	// every read path.
	PresignErr error

	// BeforeDelete and AfterDelete script an interleaving around one object
	// removal: the first runs with the object still present, the second once it
	// is gone. A test stages "a concurrent request committed between the bytes
	// going and the row going" by mutating the fake repositories from inside
	// one of them, instead of racing goroutines.
	BeforeDelete func(bucket, key string)
	AfterDelete  func(bucket, key string)

	BucketName string
	Objects    map[string][]byte
	Deleted    []string
}

// NewImageStore returns an empty store writing to the named bucket.
func NewImageStore(bucket string) *FakeImageStore {
	return &FakeImageStore{BucketName: bucket, Objects: map[string][]byte{}}
}

func (s *FakeImageStore) Bucket() string { return s.BucketName }

func (s *FakeImageStore) Upload(_ context.Context, bucket, key string, r io.Reader) error {
	if s.Err != nil {
		return s.Err
	}
	body, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.Objects[bucket+"/"+key] = body
	return nil
}

// ViewURL returns a deterministic stand-in for a presigned URL.
func (s *FakeImageStore) ViewURL(_ context.Context, bucket, key string, ttl time.Duration) (string, error) {
	if s.Err != nil {
		return "", s.Err
	}
	if s.PresignErr != nil {
		return "", s.PresignErr
	}
	// The two lifetimes the application asks for: a page view, and a link
	// Whatnot downloads a photo from.
	if ttl != domain.PresignTTL && ttl != domain.WhatnotMediaTTL {
		return "", domain.Internal("unexpected presign ttl", nil)
	}
	return "https://storage.test/" + bucket + "/" + key, nil
}

func (s *FakeImageStore) Delete(_ context.Context, bucket, key string) error {
	if s.Err != nil {
		return s.Err
	}
	if s.BeforeDelete != nil {
		s.BeforeDelete(bucket, key)
	}
	delete(s.Objects, bucket+"/"+key)
	s.Deleted = append(s.Deleted, bucket+"/"+key)
	if s.AfterDelete != nil {
		s.AfterDelete(bucket, key)
	}
	return nil
}
