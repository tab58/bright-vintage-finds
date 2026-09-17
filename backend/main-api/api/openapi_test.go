package api

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"main-api/internal/app/ports/fakes"

	"github.com/tab58/huma-http-server/router"
)

// update rewrites the checked-in document instead of comparing against it:
//
//	go test ./api/ -run TestOpenAPIDocumentIsCurrent -update
var update = flag.Bool("update", false, "rewrite testing/openapi.json")

// specPath is the contract both sides read: this service generates it, and the
// web client's `contract.test.ts` asserts its own calls against it.
var specPath = filepath.Join("..", "testing", "openapi.json")

// The OpenAPI document is the wire contract. Checking it in makes a shape
// change show up as a reviewable diff instead of as a blank screen in the PWA,
// and gives the client something to test against without running this service.
func TestOpenAPIDocumentIsCurrent(t *testing.T) {
	// The fullest wiring there is: with storage, so the photo routes are in.
	srv := NewServer(testConfig(), router.MapAuthInfoBuilder,
		inventoryApp(fakes.NewImageStore("https://storage.example")))

	generated, err := srv.API().OpenAPI().MarshalJSON()
	if err != nil {
		t.Fatalf("OpenAPI().MarshalJSON() = %v", err)
	}
	// Re-indent so the file diffs line by line rather than as one long line.
	var doc any
	if err := json.Unmarshal(generated, &doc); err != nil {
		t.Fatalf("unmarshal generated document: %v", err)
	}
	want, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatalf("marshal generated document: %v", err)
	}
	want = append(want, '\n')

	if *update {
		if err := os.WriteFile(specPath, want, 0o644); err != nil {
			t.Fatalf("write %s: %v", specPath, err)
		}
		t.Logf("wrote %s", specPath)
		return
	}

	got, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("read %s: %v (regenerate with `go test ./api/ -run TestOpenAPIDocumentIsCurrent -update`)", specPath, err)
	}
	if string(got) != string(want) {
		t.Fatalf("%s is stale: the routes changed but the checked-in contract did not.\n"+
			"Regenerate it with `go test ./api/ -run TestOpenAPIDocumentIsCurrent -update`, "+
			"then check the diff against the web client's expectations in "+
			"frontend/public_site/src/api/contract.test.ts", specPath)
	}
}
