package command

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"oras.land/oras-go/v2"
	"oras.land/oras-go/v2/content/memory"
)

func TestMigrateOciVersionCopiesLayersWithoutPublishing(t *testing.T) {
	ctx := t.Context()
	source, target := memory.New(), memory.New()
	layer, err := oras.PushBytes(ctx, source, "application/test", []byte("frontend and helm data"))
	if err != nil {
		t.Fatal(err)
	}
	original, err := oras.PackManifest(ctx, source, oras.PackManifestVersion1_1, "application/test", oras.PackManifestOptions{
		Layers:              []ocispec.Descriptor{layer},
		ManifestAnnotations: map[string]string{"w7.cc/auto_publish": "true"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := source.Tag(ctx, original, "1.0"); err != nil {
		t.Fatal(err)
	}
	if err := copyLegacyOciVersion(ctx, source, target, "1.0", "zpk_oci/demo"); err != nil {
		t.Fatal(err)
	}
	migrated, raw, err := oras.FetchBytes(ctx, target, "1.0", oras.DefaultFetchBytesOptions)
	if err != nil {
		t.Fatal(err)
	}
	var manifest ocispec.Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Annotations["w7.cc/auto_publish"] != "" || manifest.Annotations["w7.cc/migrated-from"] != "zpk_oci/demo" {
		t.Fatalf("unexpected annotations: %v", manifest.Annotations)
	}
	if exists, err := target.Exists(ctx, layer); err != nil || !exists {
		t.Fatalf("layer missing: %v", err)
	}
	// Source stays unchanged; reruns skip even if source is no longer available.
	if current, err := source.Resolve(ctx, "1.0"); err != nil || current.Digest != original.Digest {
		t.Fatalf("source changed: %v", err)
	}
	if err := copyLegacyOciVersion(ctx, memory.New(), target, "1.0", "zpk_oci/demo"); err != nil {
		t.Fatal(err)
	}
	if current, err := target.Resolve(ctx, "1.0"); err != nil || current.Digest != migrated.Digest {
		t.Fatalf("target changed: %v", err)
	}
}

type deniedMigrationTarget struct {
	oras.Target
	failure error
}

func (s deniedMigrationTarget) Resolve(context.Context, string) (ocispec.Descriptor, error) {
	return ocispec.Descriptor{}, s.failure
}

func TestMigrateOciVersionMissingAndRemoteFailure(t *testing.T) {
	if err := copyLegacyOciVersion(t.Context(), memory.New(), memory.New(), "missing", "zpk_oci/demo"); !errors.Is(err, commonlogic.OciManifestNotFoundErr) {
		t.Fatalf("expected missing version: %v", err)
	}
	denied := errors.New("registry denied")
	if err := copyLegacyOciVersion(t.Context(), memory.New(), deniedMigrationTarget{Target: memory.New(), failure: denied}, "1.0", "zpk_oci/demo"); !errors.Is(err, denied) {
		t.Fatalf("remote error was hidden: %v", err)
	}
}
