package tacklebox

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

var r2Pattern = regexp.MustCompile(`secrets\.R2_|RCLONE_CONFIG_R2_|R2_BUCKET|R2_ENDPOINT|R2_ACCESS_KEY_ID|R2_SECRET_ACCESS_KEY|\brclone\b|download\.tunaos\.org`)

func TestNoR2InWorkflows(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(".github", "workflows", "*.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no workflow files found")
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(data), "\n") {
			if r2Pattern.MatchString(line) {
				t.Errorf("%s:%d references R2/rclone/download.tunaos.org: %s", filepath.Base(file), i+1, strings.TrimSpace(line))
			}
		}
	}
}

// isoPublishGuard is the first term of the condition of every step that
// pushes an ISO artifact to GHCR. Only main is protected, and a manual run
// can start on any branch. Without this term, such a run replaces the rolling
// -latest tag on ghcr.io/<owner>/tacklebox-iso with an ISO built from that branch.
const isoPublishGuard = "github.ref == 'refs/heads/main' && "

// isoPublishFindings returns one line for each step in the workflow files of
// dir that pushes an ISO artifact to GHCR without packages:write or without a
// condition starting with isoPublishGuard, plus the count of matching steps.
func isoPublishFindings(dir string) (findings []string, steps int, err error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.yml"))
	if err != nil {
		return nil, 0, err
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, 0, err
		}
		var wf struct {
			Permissions map[string]string `yaml:"permissions"`
			Jobs        map[string]struct {
				Permissions map[string]string `yaml:"permissions"`
				Steps       []struct {
					Name string            `yaml:"name"`
					If   string            `yaml:"if"`
					Run  string            `yaml:"run"`
					Env  map[string]string `yaml:"env"`
				} `yaml:"steps"`
			} `yaml:"jobs"`
		}
		if err := yaml.Unmarshal(data, &wf); err != nil {
			return nil, 0, err
		}
		for job, j := range wf.Jobs {
			perms := j.Permissions
			if perms == nil {
				perms = wf.Permissions
			}
			for _, s := range j.Steps {
				isIsoPush := strings.Contains(s.Run, "ci-push-iso-ghcr.sh") ||
					strings.Contains(s.Run, "oras push") ||
					strings.Contains(s.Run, "oras login")
				if !isIsoPush {
					continue
				}
				steps++
				where := filepath.Base(file) + ": job " + job + ", step " + s.Name
				if perms["packages"] != "write" {
					findings = append(findings, where+": missing packages: write permission")
				}
				cond := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(s.If), "${{"), "}}"))
				// An "or" in the condition can make the guard optional.
				if !strings.HasPrefix(cond, isoPublishGuard) || strings.Contains(cond, "||") {
					findings = append(findings, where+": if: "+s.If)
				}
			}
		}
	}
	return findings, steps, nil
}

func TestIsoPublishStepsRunOnMainOnly(t *testing.T) {
	findings, steps, err := isoPublishFindings(filepath.Join(".github", "workflows"))
	if err != nil {
		t.Fatal(err)
	}
	// A check that finds fewer than the 5 ISO workflows proves nothing: the
	// helper or steps moved, and this test must move with them.
	if steps < 5 {
		t.Fatalf("found %d GHCR ISO push steps, expected at least 5; update this test to where ISO publishing is now", steps)
	}
	for _, f := range findings {
		t.Errorf("GHCR ISO push step guard violation: %s", f)
	}
}

// imagePublishGuard is the value of the PUBLISH variable in every job that
// logs in to a registry, pushes the container image or attests it. Only main
// is protected, and a manual run can start on any branch. Without this guard,
// such a run moves the :latest tag of ghcr.io/tuna-os/tacklebox to an image
// built from that branch.
const imagePublishGuard = "${{ github.ref == 'refs/heads/main' || startsWith(github.ref, 'refs/tags/v') }}"

// imagePublishFindings returns one line for each step in the workflow files
// of dir that publishes the container image and can do so on a ref that is
// not main or a release tag, and the number of steps that publish.
func imagePublishFindings(dir string) (findings []string, steps int, err error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.yml"))
	if err != nil {
		return nil, 0, err
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, 0, err
		}
		var wf struct {
			Jobs map[string]struct {
				Env   map[string]any `yaml:"env"`
				Steps []struct {
					Name string         `yaml:"name"`
					Uses string         `yaml:"uses"`
					If   string         `yaml:"if"`
					With map[string]any `yaml:"with"`
				} `yaml:"steps"`
			} `yaml:"jobs"`
		}
		if err := yaml.Unmarshal(data, &wf); err != nil {
			return nil, 0, err
		}
		for job, j := range wf.Jobs {
			for _, s := range j.Steps {
				action, _, _ := strings.Cut(s.Uses, "@")
				where := filepath.Base(file) + ": job " + job + ", step " + s.Name
				switch action {
				case "docker/build-push-action":
					// A build with push off publishes nothing.
					if push, ok := s.With["push"]; !ok || push == false {
						continue
					}
					steps++
					if s.With["push"] != "${{ env.PUBLISH == 'true' }}" {
						findings = append(findings, where+": push does not read PUBLISH")
					}
				case "docker/login-action", "actions/attest-build-provenance":
					steps++
					cond := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(s.If), "${{"), "}}"))
					if cond != "env.PUBLISH == 'true'" {
						findings = append(findings, where+": if: "+s.If)
					}
				default:
					continue
				}
				if j.Env["PUBLISH"] != imagePublishGuard {
					findings = append(findings, where+": the job does not set PUBLISH to the guard")
				}
			}
		}
	}
	return findings, steps, nil
}

func TestImagePublishStepsRunOnMainOrReleaseTagOnly(t *testing.T) {
	findings, steps, err := imagePublishFindings(filepath.Join(".github", "workflows"))
	if err != nil {
		t.Fatal(err)
	}
	// A check that finds no publish step proves nothing: the actions changed
	// or the steps moved, and this test must move with them.
	if steps == 0 {
		t.Fatal("no workflow step logs in, pushes the image or attests it; update this test to where the image is published now")
	}
	for _, f := range findings {
		t.Errorf("image publish step can run on a ref other than main or a release tag: %s", f)
	}
}
