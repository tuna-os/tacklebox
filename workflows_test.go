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

// isoWorkflows build ISOs but no longer publish them anywhere. Publishing to
// GHCR needs packages: write, which these workflows must not hold.
var isoWorkflows = []string{"bazzite-aio", "bazzite-gnome", "bazzite-kde", "poc-artifacts", "pure-iso"}

func TestIsoWorkflowsDoNotPublish(t *testing.T) {
	for _, name := range isoWorkflows {
		data, err := os.ReadFile(filepath.Join(".github", "workflows", name+".yml"))
		if err != nil {
			t.Fatal(err)
		}
		var wf struct {
			Permissions map[string]string `yaml:"permissions"`
			Jobs        map[string]struct {
				Permissions map[string]string `yaml:"permissions"`
			} `yaml:"jobs"`
		}
		if err := yaml.Unmarshal(data, &wf); err != nil {
			t.Fatal(err)
		}
		if wf.Permissions["packages"] == "write" {
			t.Errorf("%s: workflow grants packages: write", name)
		}
		for job, j := range wf.Jobs {
			if j.Permissions["packages"] == "write" {
				t.Errorf("%s: job %s grants packages: write", name, job)
			}
		}
		if strings.Contains(string(data), "oras ") || strings.Contains(string(data), "ci-push-iso") {
			t.Errorf("%s: pushes an ISO artifact", name)
		}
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
