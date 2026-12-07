package tacklebox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// r2UploadGuard is the first term of the condition of every step that gets
// the R2 write key. Only main is protected, and a manual run can start on any
// branch. Without this term, such a run replaces the rolling -latest.iso that
// download.tunaos.org serves with an ISO built from that branch.
const r2UploadGuard = "github.ref == 'refs/heads/main' && "

// r2UploadFindings returns one line for each step in the workflow files of
// dir that gets the R2 write key and has no condition that starts with
// r2UploadGuard, and the number of steps that get the key.
func r2UploadFindings(dir string) (findings []string, steps int, err error) {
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
				Steps []struct {
					Name string            `yaml:"name"`
					If   string            `yaml:"if"`
					Env  map[string]string `yaml:"env"`
				} `yaml:"steps"`
			} `yaml:"jobs"`
		}
		if err := yaml.Unmarshal(data, &wf); err != nil {
			return nil, 0, err
		}
		for job, j := range wf.Jobs {
			for _, s := range j.Steps {
				if _, ok := s.Env["RCLONE_CONFIG_R2_SECRET_ACCESS_KEY"]; !ok {
					continue
				}
				steps++
				cond := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(s.If), "${{"), "}}"))
				// An "or" in the condition can make the guard optional.
				if !strings.HasPrefix(cond, r2UploadGuard) || strings.Contains(cond, "||") {
					findings = append(findings, filepath.Base(file)+": job "+job+", step "+s.Name+": if: "+s.If)
				}
			}
		}
	}
	return findings, steps, nil
}

func TestR2UploadStepsRunOnMainOnly(t *testing.T) {
	findings, steps, err := r2UploadFindings(filepath.Join(".github", "workflows"))
	if err != nil {
		t.Fatal(err)
	}
	// A check that finds no upload step proves nothing: the key was renamed
	// or the steps moved, and this test must move with them.
	if steps == 0 {
		t.Fatal("no workflow step gets RCLONE_CONFIG_R2_SECRET_ACCESS_KEY; update this test to where the R2 upload is now")
	}
	for _, f := range findings {
		t.Errorf("R2 upload step can run on a branch other than main: %s", f)
	}
}
