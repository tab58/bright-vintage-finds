package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"main-api/cmd/app/config"
	"main-api/internal/app"
	"main-api/internal/app/domain"
	"main-api/internal/app/ports/fakes"
)

// Object storage is optional, but half-configured storage is a boot error
// rather than a surprise on the owner's first upload.
func TestImageStoreNeedsABucketWhenTheEndpointIsSet(t *testing.T) {
	_, err := imageStore(&config.Config{S3BaseEndpoint: "http://floci:4566"})
	if err == nil {
		t.Fatal("imageStore() = nil error, want a boot error")
	}
	if !strings.Contains(err.Error(), "S3_UPLOAD_BUCKET is required when S3_BASE_ENDPOINT is set") {
		t.Fatalf("imageStore() = %v, want the missing-bucket error", err)
	}
}

// With storage configured, boot pings the bucket (HeadBucket) and fails fast.
// Pointing at a closed port is the cheapest unreachable endpoint there is.
func TestImageStoreFailsFastWhenTheBucketIsUnreachable(t *testing.T) {
	t.Setenv("AWS_REGION", "us-east-1")
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")

	start := time.Now()
	_, err := imageStore(&config.Config{
		S3BaseEndpoint: "http://127.0.0.1:1",
		S3UploadBucket: "uploads",
	})
	if err == nil {
		t.Fatal("imageStore() = nil error, want the unreachable-storage error")
	}
	if !strings.Contains(err.Error(), "failed to reach object storage") {
		t.Fatalf("imageStore() = %v, want the unreachable-storage error", err)
	}
	// The ping is bounded, so a dead endpoint cannot hang the deploy.
	if elapsed := time.Since(start); elapsed > 30*time.Second {
		t.Fatalf("imageStore() took %s; the boot ping should be bounded", elapsed)
	}
}

// A broken seed aborts the boot rather than leaving the process serving an
// inventory with no selling places — the intake screen would look fine and
// then refuse every save.
func TestSeedFailureAbortsTheBoot(t *testing.T) {
	boom := errors.New("relation \"selling_places\" does not exist")
	places := fakes.NewSellingPlaceRepo()
	places.Err = boom

	err := seedBuiltins(app.New(app.Config{
		Items:  fakes.NewItemRepo(),
		Images: fakes.NewItemImageRepo(),
		Labels: fakes.NewLabelRepo(),
		Places: places,
		Owner:  fakes.NewOwnerRepo(),
	}))
	if err == nil {
		t.Fatal("seedBuiltins() = nil, want the seed failure")
	}
	if !errors.Is(err, boom) {
		t.Fatalf("seedBuiltins() = %v, want it to wrap the repository error", err)
	}
	if !strings.Contains(err.Error(), "failed to seed selling places") {
		t.Fatalf("seedBuiltins() = %v, want the boot-time wording", err)
	}
}

// A healthy seed leaves the application ready to serve.
func TestSeedSucceedsOnAFreshDatabase(t *testing.T) {
	places := fakes.NewSellingPlaceRepo()
	application := app.New(app.Config{
		Items:  fakes.NewItemRepo(),
		Images: fakes.NewItemImageRepo(),
		Labels: fakes.NewLabelRepo(),
		Places: places,
		Owner:  fakes.NewOwnerRepo(),
	})
	if err := seedBuiltins(application); err != nil {
		t.Fatalf("seedBuiltins() = %v, want nil", err)
	}
	seeded, err := places.List(context.Background())
	if err != nil {
		t.Fatalf("List() = %v", err)
	}
	if len(seeded) != len(domain.BuiltinSellingPlaces) {
		t.Fatalf("seeded %d places, want %d", len(seeded), len(domain.BuiltinSellingPlaces))
	}
}

// An unopenable database aborts the boot too: without one there is no
// application, and in production that is fatal (BR-OPS-001).
func TestBootstrapFailsOnAnUnusableDatabaseURL(t *testing.T) {
	if _, err := bootstrap(&config.Config{MainDBURL: "://not-a-dsn"}, nil); err == nil {
		t.Fatal("bootstrap() = nil error, want a boot failure")
	}
}
