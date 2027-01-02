package cirecipes

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeReportGH serves the endpoints ci-cache-report.sh reads from files under
// $FAKE_STATE/report: usage.json, caches.json (two pages, as --paginate emits
// them), runs-<workflow>.json, jobs-<run>.json and log-<job>.txt. It honours
// --jq by piping through jq, like the real gh, and refuses job logs unless
// --allow-escape-sequences is passed. FAKE_GH_NO_LOGS makes every log request
// fail.
const fakeReportGH = `#!/bin/bash
S="$FAKE_STATE/report"
echo "gh $*" >> "$FAKE_STATE/calls.log"
path=""; filter=""; escapes=""
while [ $# -gt 0 ]; do
	case "$1" in
	repos/*) path=${1%%\?*} ;;
	--jq) filter=$2; shift ;;
	--allow-escape-sequences) escapes=1 ;;
	esac
	shift
done
emit() { # file
	[ -e "$1" ] || { echo "HTTP 404" >&2; exit 1; }
	if [ -n "$filter" ]; then jq -rc "$filter" "$1"; else cat "$1"; fi
}
case "$path" in
*/actions/cache/usage) emit "$S/usage.json" ;;
*/actions/caches) emit "$S/caches.json" ;;
*/actions/workflows/*/runs) emit "$S/runs-$(basename "$(dirname "$path")").json" ;;
*/actions/runs/*/jobs) emit "$S/jobs-$(basename "$(dirname "$path")").json" ;;
*/actions/jobs/*/logs)
	[ -n "$FAKE_GH_NO_LOGS" ] && { echo "HTTP 403" >&2; exit 1; }
	[ -n "$escapes" ] || { echo "refusing logs with escape sequences; pass --allow-escape-sequences" >&2; exit 1; }
	emit "$S/log-$(basename "$(dirname "$path")").txt"
	;;
*) echo "unexpected path $path" >&2; exit 1 ;;
esac
`

const gib = 1 << 30

type reportJob struct {
	ID       int
	Name     string
	Minutes  int
	Restore  bool   // the "restore build caches" step ran
	Log      string // job log text; empty means no log file
	Skipped  bool
	Finished bool
}

func (e *env) reportWrite(name string, v any) {
	e.t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		e.t.Fatal(err)
	}
	e.write(filepath.Join(e.state, "report", name), string(b)+"\n", 0o644)
}

// seedReport writes a fixture: 3 caches over two pages, and for verify-smoke
// three runs (hit, miss, restore-key hit); every other workflow has no runs.
func (e *env) seedReport(jobs map[int][]reportJob) {
	e.t.Helper()
	e.write(filepath.Join(e.bin, "gh"), fakeReportGH, 0o755)
	e.reportWrite("usage.json", map[string]any{"active_caches_size_in_bytes": 3 * gib, "active_caches_count": 3})
	c := func(key, ref string, size int) map[string]any {
		return map[string]any{"key": key, "ref": ref, "size_in_bytes": size,
			"created_at": "2027-01-01T00:00:00Z", "last_accessed_at": "2027-01-02T00:00:00Z"}
	}
	p1, _ := json.Marshal(map[string]any{"total_count": 3, "actions_caches": []any{
		c("tbox-build-cache-aaaa", "refs/heads/main", gib/2),
		c("tbox-bazzite-gnome-cache-bbbb", "refs/heads/main", 2*gib)}})
	p2, _ := json.Marshal(map[string]any{"total_count": 3, "actions_caches": []any{
		c("setup-go-Linux", "refs/heads/main", gib/2)}})
	e.write(filepath.Join(e.state, "report", "caches.json"), string(p1)+"\n"+string(p2)+"\n", 0o644)

	var runs []map[string]any
	for id, js := range jobs {
		runs = append(runs, map[string]any{"id": id, "status": "completed"})
		var out []map[string]any
		for _, j := range js {
			steps := []map[string]any{{"name": "tacklebox build", "conclusion": "success"}}
			if j.Restore {
				steps = append(steps, map[string]any{"name": "restore build caches", "conclusion": "success"})
			}
			start := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
			jb := map[string]any{"id": j.ID, "name": j.Name, "conclusion": "success", "steps": steps,
				"started_at": start.Format(time.RFC3339), "completed_at": start.Add(time.Duration(j.Minutes) * time.Minute).Format(time.RFC3339)}
			if j.Skipped {
				jb["conclusion"] = "skipped"
			}
			out = append(out, jb)
			if j.Log != "" {
				e.write(filepath.Join(e.state, "report", fmt.Sprintf("log-%d.txt", j.ID)), j.Log, 0o644)
			}
		}
		e.reportWrite(fmt.Sprintf("jobs-%d.json", id), map[string]any{"jobs": out})
	}
	e.reportWrite("runs-ci.yml.json", map[string]any{"workflow_runs": runs})
	e.vars["GITHUB_REPOSITORY"] = "tuna-os/tacklebox"
	e.vars["REPORT_NOW"] = fmt.Sprint(time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC).Unix())
}

func standardReportJobs() map[int][]reportJob {
	return map[int][]reportJob{
		1: {{ID: 11, Name: "verify-smoke", Minutes: 10, Restore: true, Log: "2027-01-01T12:01:00Z Cache restored from key: tbox-build-cache-aaaa\n"}},
		2: {{ID: 21, Name: "verify-smoke", Minutes: 20, Restore: true, Log: "2027-01-01T12:01:00Z Cache not found for input keys: tbox-build-cache-cccc\n"}},
		3: {{ID: 31, Name: "verify-smoke", Minutes: 30, Restore: true, Log: "Cache restored from key: tbox-build-cache-aaaa\n"},
			{ID: 32, Name: "iso-smoke", Minutes: 99, Restore: true, Log: "Cache restored from key: x\n"}, // not a cache job
			{ID: 33, Name: "verify-smoke", Minutes: 60, Skipped: true}},                                  // skipped: not counted
	}
}

type reportOut struct {
	Usage struct {
		SizeGB float64 `json:"active_caches_size_gb"`
		Count  int     `json:"active_caches_count"`
	} `json:"usage"`
	ByPrefix []struct {
		Prefix string  `json:"prefix"`
		Count  int     `json:"count"`
		SizeGB float64 `json:"size_gb"`
	} `json:"by_prefix"`
	Jobs []struct {
		Workflow     string   `json:"workflow"`
		Job          string   `json:"job"`
		Count        int      `json:"count"`
		MedianMin    *float64 `json:"median_min"`
		TotalMin     *float64 `json:"total_min"`
		RestoreSteps int      `json:"restore_steps"`
		LogsRead     int      `json:"logs_read"`
		HitSamples   int      `json:"hit_samples"`
		Hits         int      `json:"hits"`
		HitRate      *float64 `json:"hit_rate"`
	} `json:"jobs"`
	Caches []struct {
		Key string `json:"key"`
	} `json:"caches"`
}

func (e *env) runReport(extra map[string]string) (out string, rc int, rep reportOut, mdFile string, jsonRaw string) {
	e.t.Helper()
	jsonPath := filepath.Join(e.tmp, "cache-report.json")
	mdPath := filepath.Join(e.tmp, "summary.md")
	vars := map[string]string{"REPORT_JSON": jsonPath, "GITHUB_STEP_SUMMARY": mdPath}
	for k, v := range extra {
		vars[k] = v
	}
	out, rc = e.runEnv(vars, "ci-cache-report.sh")
	jsonRaw = e.read(jsonPath)
	if rc == 0 {
		if err := json.Unmarshal([]byte(jsonRaw), &rep); err != nil {
			e.t.Fatalf("bad json: %v\n%s", err, jsonRaw)
		}
	}
	return out, rc, rep, e.read(mdPath), jsonRaw
}

func TestCacheReportComputesUsagePrefixesAndJobs(t *testing.T) {
	e := newEnv(t)
	e.seedReport(standardReportJobs())
	out, rc, rep, _, _ := e.runReport(nil)
	if rc != 0 {
		t.Fatalf("rc=%d: %s", rc, out)
	}
	if rep.Usage.SizeGB != 3 || rep.Usage.Count != 3 {
		t.Errorf("usage = %+v, want 3 GB in 3", rep.Usage)
	}
	want := map[string]float64{"tbox-build-cache-": 0.5, "tbox-bazzite-gnome-cache-": 2, "other": 0.5}
	if len(rep.ByPrefix) != len(want) {
		t.Fatalf("by_prefix = %+v", rep.ByPrefix)
	}
	for _, p := range rep.ByPrefix {
		if w, ok := want[p.Prefix]; !ok || p.SizeGB != w || p.Count != 1 {
			t.Errorf("prefix %+v, want size %v", p, w)
		}
	}
	if len(rep.Caches) != 3 {
		t.Errorf("caches = %d entries, want 3 (both pages)", len(rep.Caches))
	}
	if len(rep.Jobs) != 5 {
		t.Fatalf("jobs = %d, want the 5 cache-using jobs", len(rep.Jobs))
	}
	j := rep.Jobs[0]
	if j.Workflow != "ci.yml" || j.Job != "verify-smoke" {
		t.Fatalf("first job = %s/%s", j.Workflow, j.Job)
	}
	// 10, 20 and 30 minutes: the iso-smoke and the skipped job do not count.
	if j.Count != 3 || j.MedianMin == nil || *j.MedianMin != 20 || j.TotalMin == nil || *j.TotalMin != 60 {
		t.Errorf("verify-smoke count/median/total = %d/%v/%v, want 3/20/60", j.Count, j.MedianMin, j.TotalMin)
	}
	// Two hits (one of them unprefixed by a timestamp) and one miss.
	if j.HitSamples != 3 || j.Hits != 2 || j.HitRate == nil || *j.HitRate < 0.66 || *j.HitRate > 0.67 {
		t.Errorf("verify-smoke hits = %d/%d rate %v, want 2/3", j.Hits, j.HitSamples, j.HitRate)
	}
	if j.RestoreSteps != 3 || j.LogsRead != 3 {
		t.Errorf("restore_steps/logs_read = %d/%d, want 3/3", j.RestoreSteps, j.LogsRead)
	}
	for _, o := range rep.Jobs[1:] {
		if o.Count != 0 || o.HitRate != nil || o.MedianMin != nil {
			t.Errorf("%s/%s has no runs but reports %+v", o.Workflow, o.Job, o)
		}
	}
}

func TestCacheReportJSONListsAcceptanceMetricsBeforeCaches(t *testing.T) {
	e := newEnv(t)
	e.seedReport(standardReportJobs())
	out, rc, _, _, raw := e.runReport(nil)
	if rc != 0 {
		t.Fatalf("rc=%d: %s", rc, out)
	}
	var keys []string
	dec := json.NewDecoder(strings.NewReader(raw))
	if _, err := dec.Token(); err != nil { // opening brace
		t.Fatal(err)
	}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, k.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	idx := map[string]int{}
	for i, k := range keys {
		idx[k] = i
	}
	if idx["caches"] != len(keys)-1 || idx["by_prefix"] > idx["caches"] || idx["jobs"] > idx["caches"] {
		t.Fatalf("top-level key order %v: caches must come last", keys)
	}
}

func TestCacheReportPrintsAcceptanceSectionsToStdoutBeforeWroteLine(t *testing.T) {
	e := newEnv(t)
	e.seedReport(standardReportJobs())
	out, rc, _, md, _ := e.runReport(nil)
	if rc != 0 {
		t.Fatalf("rc=%d: %s", rc, out)
	}
	wrote := strings.Index(out, ">>> wrote ")
	if wrote < 0 {
		t.Fatalf("no wrote line:\n%s", out)
	}
	for _, want := range []string{"## Total usage", "3 GB in 3 cache(s)", "## By key prefix",
		"| `tbox-bazzite-gnome-cache-` | 1 | 2 |", "## Jobs using these caches",
		"| `ci.yml` | `verify-smoke` | 3 | 20 | 60 | 67% (2/3) |"} {
		at := strings.Index(out, want)
		if at < 0 || at > wrote {
			t.Errorf("stdout lacks %q before the wrote line:\n%s", want, out)
		}
		if !strings.Contains(md, want) {
			t.Errorf("step summary lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(out, "## Cache entries") {
		t.Errorf("the long entry table belongs in the summary only:\n%s", out)
	}
	if !strings.Contains(md, "## Cache entries") || !strings.Contains(md, "`setup-go-Linux`") {
		t.Errorf("step summary lacks the entry table:\n%s", md)
	}
}

func TestCacheReportWithStdoutSummaryDoesNotRepeatSections(t *testing.T) {
	e := newEnv(t)
	e.seedReport(standardReportJobs())
	out, rc, _, _, _ := e.runReport(map[string]string{"GITHUB_STEP_SUMMARY": "", "REPORT_MD": "/dev/stdout"})
	if rc != 0 {
		t.Fatalf("rc=%d: %s", rc, out)
	}
	if n := strings.Count(out, "## Total usage"); n != 1 {
		t.Fatalf("## Total usage printed %d times, want 1:\n%s", n, out)
	}
	if !strings.Contains(out, "## Cache entries") {
		t.Errorf("stdout report lacks the entry table:\n%s", out)
	}
}

func TestCacheReportExplainsAnUnreadableHitRate(t *testing.T) {
	e := newEnv(t)
	e.seedReport(standardReportJobs())
	out, rc, rep, md, _ := e.runReport(map[string]string{"FAKE_GH_NO_LOGS": "1"})
	if rc != 0 {
		t.Fatalf("unreadable logs must not fail the report: rc=%d %s", rc, out)
	}
	j := rep.Jobs[0]
	if j.HitSamples != 0 || j.HitRate != nil || j.RestoreSteps != 3 || j.LogsRead != 0 {
		t.Errorf("job = %+v, want no samples, 3 restore steps, 0 logs read", j)
	}
	if !strings.Contains(md, "n/a (0/3 logs read)") {
		t.Errorf("summary does not explain the n/a:\n%s", md)
	}
	if !strings.Contains(out, "could not read the log of job") || !strings.Contains(out, "no cache hit or miss could be read") {
		t.Errorf("no warning about the unreadable logs:\n%s", out)
	}
	if n := strings.Count(out, "could not read the log of job"); n != 1 {
		t.Errorf("log warning printed %d times for one job, want once", n)
	}
}

func TestCacheReportLeavesRunsWithoutARestoreStepOutOfTheHitRate(t *testing.T) {
	e := newEnv(t)
	e.seedReport(map[int][]reportJob{
		1: {{ID: 11, Name: "verify-smoke", Minutes: 8, Restore: false},
			{ID: 12, Name: "verify-smoke", Minutes: 12, Restore: true, Log: "unrelated output\n"}},
	})
	out, rc, rep, _, _ := e.runReport(nil)
	if rc != 0 {
		t.Fatalf("rc=%d: %s", rc, out)
	}
	j := rep.Jobs[0]
	if j.Count != 2 || j.RestoreSteps != 1 || j.LogsRead != 1 || j.HitSamples != 0 || j.HitRate != nil {
		t.Errorf("job = %+v, want 2 jobs, 1 restore step, 1 log read, no hit samples", j)
	}
}

func TestCacheReportFailsWhenTheListingFails(t *testing.T) {
	e := newEnv(t)
	e.seedReport(standardReportJobs())
	if out, rc, _, _, _ := e.runReport(map[string]string{"FAKE_STATE": filepath.Join(e.tmp, "nowhere")}); rc == 0 {
		t.Fatalf("a failed listing was swallowed: %s", out)
	}
}

func TestCacheReportRejectsBadInput(t *testing.T) {
	e := newEnv(t)
	e.seedReport(standardReportJobs())
	if out, rc, _, _, _ := e.runReport(map[string]string{"DAYS": "two"}); rc == 0 {
		t.Errorf("DAYS=two accepted: %s", out)
	}
	e2 := newEnv(t)
	e2.seedReport(standardReportJobs())
	delete(e2.vars, "GITHUB_REPOSITORY")
	if out, rc, _, _, _ := e2.runReport(nil); rc == 0 {
		t.Errorf("a missing repository was accepted: %s", out)
	}
}
