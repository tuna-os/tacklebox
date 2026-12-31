package main

import (
	"fmt"
	"log"

	"github.com/tuna-os/tacklebox/internal/oci"
	"github.com/tuna-os/tacklebox/internal/purefs"
)

func kitOf(cfg *pureBuildConfig) *purefs.InstallerKit {
	if cfg.Request == nil {
		return nil
	}
	return cfg.Request.InstallerKit
}

// addInstallerKit puts TunaOS's installer into the live tree of an image that
// has none, and points it at that same image.
func addInstallerKit(cfg *pureBuildConfig, k *purefs.InstallerKit, root *oci.Node, store oci.BlobStore, client *oci.Client, platformDigest string) error {
	if err := purefs.CanHostInstaller(root); err != nil {
		return err
	}
	// Probed before anything is added, from the image's own files.
	layout, err := purefs.ProbeLayout(root, store)
	if err != nil {
		return err
	}
	log.Printf(">>> installs with %s, composefs %t, %s", layout.Bootloader, layout.ComposeFs, layout.Filesystem)

	registry := k.Registry
	if registry == "" {
		registry = purefs.DefaultRegistry
	}
	c := oci.NewClient(registry)
	c.HTTP = client.HTTP
	ref, ok := purefs.LiveOverlayRef(k.Source)
	if !ok {
		return fmt.Errorf("no live overlay for %s", k.Source)
	}
	overlay, _, err := purefs.FetchPinnedPlatformManifest(c, ref, cfg.Platform, k.OverlayDigest)
	if err != nil {
		return fmt.Errorf("installer overlay: %w", err)
	}
	if err := purefs.VerifyLiveOverlayBase(overlay, k.BaseDigest); err != nil {
		return err
	}
	repo, tag, ok := purefs.SplitImageRef(k.Source)
	if !ok {
		return fmt.Errorf("installer kit source %q has no tag", k.Source)
	}
	base, _, err := purefs.FetchPinnedPlatformManifest(c, oci.Ref{Repo: repo, Tag: tag}, cfg.Platform, k.BaseDigest)
	if err != nil {
		return fmt.Errorf("installer overlay base: %w", err)
	}
	skip := make(map[string]bool, len(base.Layers))
	for _, l := range base.Layers {
		skip[l.Digest] = true
	}
	delta := &oci.Node{Type: oci.TypeDir, Mode: 0o755, Children: map[string]*oci.Node{}}
	log.Printf(">>> adding the installer")
	if err := c.UnpackOnto(delta, ref, overlay, store, skip, func(i, n int) {
		fmt.Printf("\r    installer layer %d/%d", i+1, n)
	}); err != nil {
		return fmt.Errorf("installer overlay: %w", err)
	}
	fmt.Println()

	name := k.Name
	if name == "" {
		name = cfg.Request.Image
	}
	if err := purefs.GraftInstallerKit(root, store, delta, name); err != nil {
		return err
	}
	return purefs.WriteInstallerPayload(root, store, &purefs.PayloadSource{
		Image:                  cfg.Request.Image,
		Name:                   k.Name,
		PlatformManifestDigest: platformDigest,
	}, layout)
}
