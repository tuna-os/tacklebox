package main

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"

	"github.com/tuna-os/tacklebox/internal/oci"
	"github.com/tuna-os/tacklebox/internal/purefs"
)

func payloadOf(cfg *pureBuildConfig) *purefs.PayloadSource {
	if cfg.Request == nil {
		return nil
	}
	return cfg.Request.Payload
}

// embedPayload downloads the payload image once, keeps its blobs for the
// media's OCI layout, reads how it wants to be installed, and points the live
// system's installer at it. It returns the layout's ISO inputs and the
// media-input.json that binds the installer to them.
func embedPayload(
	cfg *pureBuildConfig,
	p *purefs.PayloadSource,
	liveRoot *oci.Node,
	liveStore oci.BlobStore,
	httpClient *http.Client,
	retainBlob func(digest string, body io.ReadCloser, wantSize int64) (string, error),
	retained map[string]string,
) ([]purefs.IsoInput, []byte, error) {
	registry, repo, tag, err := p.Split()
	if err != nil {
		return nil, nil, err
	}
	c := oci.NewClient(registry)
	c.HTTP = httpClient
	ref := oci.Ref{Repo: repo, Tag: tag}
	manifest, observed, err := purefs.ResolveSourceManifestObserved(c, ref, cfg.Platform, p.PlatformManifestDigest)
	if err != nil {
		return nil, nil, err
	}
	digest := observed.ManifestDigest
	if digest != p.PlatformManifestDigest {
		return nil, nil, fmt.Errorf("resolved manifest %s, want %s", digest, p.PlatformManifestDigest)
	}

	c.RetainLayer = func(d oci.Descriptor, body io.ReadCloser) (io.ReadCloser, error) {
		path, err := retainBlob(d.Digest, body, d.Size)
		if err != nil {
			return nil, err
		}
		return os.Open(path)
	}
	log.Printf(">>> unpacking %d payload layers", len(manifest.Layers))
	probe := &purefs.ProbeStore{}
	tree, err := c.Unpack(ref, manifest, probe, func(i, n int) {
		fmt.Printf("\r    payload layer %d/%d", i+1, n)
	})
	c.RetainLayer = nil
	fmt.Println()
	if err != nil {
		return nil, nil, err
	}
	layout, err := purefs.ProbeLayout(tree, probe)
	if err != nil {
		return nil, nil, err
	}
	log.Printf(">>> payload installs with %s, composefs %t, %s", layout.Bootloader, layout.ComposeFs, layout.Filesystem)
	if err := purefs.WriteInstallerPayload(liveRoot, liveStore, p, layout); err != nil {
		return nil, nil, err
	}

	cfgBody, err := c.Blob(ref, manifest.Config)
	if err != nil {
		return nil, nil, fmt.Errorf("config: %w", err)
	}
	if _, err := retainBlob(manifest.Config.Digest, cfgBody, manifest.Config.Size); err != nil {
		return nil, nil, fmt.Errorf("config: %w", err)
	}
	manifestBytes, err := purefs.FetchManifestBytes(c, ref, digest)
	if err != nil {
		return nil, nil, fmt.Errorf("manifest: %w", err)
	}
	if _, err := retainBlob(digest, io.NopCloser(bytes.NewReader(manifestBytes)), int64(len(manifestBytes))); err != nil {
		return nil, nil, fmt.Errorf("manifest: %w", err)
	}
	inputs, err := purefs.OCILayoutInputs(&fileDigestStore{files: retained}, manifest, digest, manifest.Config.Digest)
	if err != nil {
		return nil, nil, err
	}
	media, err := purefs.WriteMediaInputJSON(p.Image, digest, p.IndexDigest, manifest.Config.Digest,
		purefs.OfflineLayoutLivePath, p.Image, "linux/"+cfg.EffectiveArch, cfg.Request.CatalogVersion, "")
	if err != nil {
		return nil, nil, err
	}
	log.Printf(">>> payload OCI layout embedded (%d layers)", len(manifest.Layers))
	return inputs, media, nil
}
