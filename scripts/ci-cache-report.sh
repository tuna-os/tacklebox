#!/usr/bin/env bash
# ci-cache-report.sh — report-only snapshot of this repository's Actions cache
# and of the jobs that use it. Writes nothing to GitHub, deletes nothing.
#
#   (a) total cache usage            repos/{repo}/actions/cache/usage
#   (b) every cache entry            repos/{repo}/actions/caches (paginated),
#                                    with totals per key prefix
#   (c) per cache-using job, over the last DAYS days: job count, median and
#       total wall time (minutes), and the cache hit rate read from the
#       "restore build caches" step log ("Cache restored from key" vs
#       "Cache not found"); 'n/a' when no log could be read. Each job also
#       reports how many runs had a restore step (restore_steps) and how many
#       of their logs could be read (logs_read), so an n/a is explained.
#
# The JSON lists by_prefix and jobs before the (long) caches array so a
# head-preview of it shows the acceptance metrics. When the markdown goes to a
# file (GITHUB_STEP_SUMMARY), the Total usage, By key prefix and Jobs sections
# are also printed to stdout so they appear in the job log.
#
# Jobs: ci.yml verify-smoke, bazzite-gnome.yml build-bazzite-gnome,
# bazzite-kde.yml build-bazzite-kde, bazzite-aio.yml build-bazzite-aio,
# poc-artifacts.yml build-poc.
#
# Env:
#   GITHUB_REPOSITORY / GH_REPO  owner/name (required)
#   GH_TOKEN                     token with `actions: read` (gh reads it)
#   DAYS                         job-time window in days, default 14
#   REPORT_JSON                  JSON output path, default cache-report.json
#   REPORT_MD                    markdown output path, default
#                                $GITHUB_STEP_SUMMARY, else stdout
#   REPORT_NOW                   epoch seconds to use as "now" (test seam)
#
# Exit status: 1 if a required listing (usage, caches) fails; 0 otherwise.
# Per-run job and log lookups that fail are skipped and shown as n/a.

set -euo pipefail

REPO=${GITHUB_REPOSITORY:-${GH_REPO:-}}
DAYS=${DAYS:-14}
NOW=${REPORT_NOW:-$(date -u +%s)}
OUT_JSON=${REPORT_JSON:-cache-report.json}
OUT_MD=${REPORT_MD:-${GITHUB_STEP_SUMMARY:-/dev/stdout}}

[ -n "$REPO" ] || {
	echo "::error::GITHUB_REPOSITORY (or GH_REPO) is unset" >&2
	exit 1
}
for v in DAYS NOW; do
	[[ ${!v} =~ ^[0-9]+$ ]] || {
		echo "::error::$v must be a non-negative integer, got '${!v}'" >&2
		exit 1
	}
done

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

SINCE=$(date -u -d "@$((NOW - DAYS * 86400))" +%Y-%m-%dT%H:%M:%SZ)
echo ">>> repo=$REPO days=$DAYS since=$SINCE"

gh api "repos/$REPO/actions/cache/usage" >"$TMP/usage.json"
gh api --paginate "repos/$REPO/actions/caches?per_page=100" >"$TMP/caches.raw"
jq -s '[.[].actions_caches[]?]' "$TMP/caches.raw" >"$TMP/caches.json"

# workflow file : job name
JOBS=(
	"ci.yml:verify-smoke"
	"bazzite-gnome.yml:build-bazzite-gnome"
	"bazzite-kde.yml:build-bazzite-kde"
	"bazzite-aio.yml:build-bazzite-aio"
	"poc-artifacts.yml:build-poc"
)

echo '[]' >"$TMP/jobs.json"
for spec in "${JOBS[@]}"; do
	wf=${spec%%:*}
	job=${spec#*:}
	echo ">>> $wf / $job"
	logwarned=
	if ! gh api --paginate "repos/$REPO/actions/workflows/$wf/runs?per_page=100&created=%3E%3D$SINCE" \
		--jq '.workflow_runs[] | select(.status == "completed") | .id' >"$TMP/runs.txt" 2>"$TMP/err"; then
		echo "::warning::could not list runs of $wf: $(head -c 200 "$TMP/err")" >&2
		: >"$TMP/runs.txt"
	fi
	: >"$TMP/rows.jsonl"
	while read -r run; do
		[ -n "$run" ] || continue
		gh api --paginate "repos/$REPO/actions/runs/$run/jobs?per_page=100&filter=latest" \
			--jq ".jobs[] | select(.name == \"$job\" and .conclusion != \"skipped\" and .completed_at != null)
			  | {id, started_at, completed_at,
			     restore: ([.steps[]? | select(.name == \"restore build caches\" and .conclusion == \"success\")] | length)}" \
			2>/dev/null >"$TMP/job.jsonl" || continue
		while read -r row; do
			[ -n "$row" ] || continue
			id=$(jq -r .id <<<"$row")
			hit=null
			logread=false
			if [ "$(jq -r .restore <<<"$row")" -gt 0 ]; then
				if gh api --allow-escape-sequences "repos/$REPO/actions/jobs/$id/logs" >"$TMP/log.txt" 2>"$TMP/logerr"; then
					logread=true
					if grep -qi 'Cache restored from key' "$TMP/log.txt"; then
						hit=true
					elif grep -qi 'Cache not found' "$TMP/log.txt"; then
						hit=false
					fi
				elif [ -z "$logwarned" ]; then
					logwarned=1
					echo "::warning::could not read the log of job $id ($wf): $(head -c 200 "$TMP/logerr")" >&2
				fi
			fi
			jq -c --argjson hit "$hit" --argjson logread "$logread" \
				'. + {hit: $hit, log_read: $logread}' <<<"$row" >>"$TMP/rows.jsonl"
		done <"$TMP/job.jsonl"
	done <"$TMP/runs.txt"
	jq -s --arg wf "$wf" --arg job "$job" '
	  def ts: fromdateiso8601;
	  def median: sort | if length == 0 then null
	    elif length % 2 == 1 then .[length / 2 | floor]
	    else (.[length / 2 - 1] + .[length / 2]) / 2 end;
	  def r1: if . == null then null else (. * 10 | round / 10) end;
	  ([.[] | ((.completed_at | ts) - (.started_at | ts)) / 60]) as $m
	  | ([.[] | select(.hit != null)]) as $known
	  | {workflow: $wf, job: $job, count: length,
	     median_min: ($m | median | r1), total_min: (($m | add // 0) | r1),
	     restore_steps: ([.[] | select(.restore > 0)] | length),
	     logs_read: ([.[] | select(.log_read)] | length),
	     hit_samples: ($known | length),
	     hits: ([$known[] | select(.hit)] | length),
	     hit_rate: (if ($known | length) == 0 then null
	                else (([$known[] | select(.hit)] | length) / ($known | length)) end)}' \
		"$TMP/rows.jsonl" >"$TMP/job-summary.json"
	if jq -e '.restore_steps > 0 and .hit_samples == 0' "$TMP/job-summary.json" >/dev/null; then
		echo "::warning::$wf / $job: no cache hit or miss could be read from $(jq -r .restore_steps "$TMP/job-summary.json") restore step log(s)" >&2
	fi
	jq -s '.[0] + [.[1]]' "$TMP/jobs.json" "$TMP/job-summary.json" >"$TMP/jobs.next"
	mv "$TMP/jobs.next" "$TMP/jobs.json"
done

jq -n --slurpfile usage "$TMP/usage.json" --slurpfile caches "$TMP/caches.json" \
	--slurpfile jobs "$TMP/jobs.json" --arg repo "$REPO" --argjson days "$DAYS" \
	--argjson now "$NOW" '
  def gb: . / 1073741824 | (. * 1000 | round) / 1000;
  def prefix:
    . as $k
    | ["tbox-build-cache-", "tbox-bazzite-gnome-cache-", "tbox-bazzite-kde-cache-",
       "tbox-bazzite-cache-", "tbox-poc-cache-"]
    | map(select(. as $p | $k | startswith($p))) | (.[0] // "other");
  $caches[0] as $c
  | {repo: $repo, generated_at: ($now | todate), days: $days,
     usage: {active_caches_size_gb: ($usage[0].active_caches_size_in_bytes | gb),
             active_caches_count: $usage[0].active_caches_count},
     by_prefix: ([$c[] | {p: (.key | prefix), s: .size_in_bytes}]
       | group_by(.p) | map({prefix: .[0].p, count: length, size_gb: (map(.s) | add | gb)})),
     jobs: $jobs[0],
     caches: [$c[] | {key, ref, size_gb: (.size_in_bytes | gb), created_at, last_accessed_at}]}' >"$OUT_JSON"

# Markdown: the full report for $OUT_MD; the three acceptance sections again
# on stdout (before the ">>> wrote" line) unless $OUT_MD already is stdout.
md() { # md full|brief
	jq -r --arg mode "$1" '
	  def pct: if . == null then "n/a" else "\(. * 100 | round)%" end;
	  def v: if . == null then "n/a" else tostring end;
	  def rate: if .hit_samples > 0 then "\(.hit_rate | pct) (\(.hits)/\(.hit_samples))"
	            else "n/a (\(.logs_read)/\(.restore_steps) logs read)" end;
	  def usage: "## Total usage", "",
	    "\(.usage.active_caches_size_gb) GB in \(.usage.active_caches_count) cache(s) (cap 10 GB).", "";
	  def prefixes: "## By key prefix", "", "| Prefix | Entries | GB |", "|---|---:|---:|",
	    (.by_prefix[] | "| `\(.prefix)` | \(.count) | \(.size_gb) |"), "";
	  def entries: "## Cache entries", "", "| Key | Ref | GB | Created | Last accessed |",
	    "|---|---|---:|---|---|",
	    (.caches | sort_by(-.size_gb)[] | "| `\(.key)` | `\(.ref)` | \(.size_gb) | \(.created_at) | \(.last_accessed_at) |"), "";
	  def jobs: "## Jobs using these caches", "",
	    "| Workflow | Job | Jobs | Median min | Total min | Cache hit rate |",
	    "|---|---|---:|---:|---:|---|",
	    (.jobs[] | "| `\(.workflow)` | `\(.job)` | \(.count) | \(.median_min | v) | \(.total_min | v) | \(rate) |"), "";
	  if $mode == "full" then
	    "# Actions cache report: \(.repo)", "",
	    "Generated \(.generated_at); job window \(.days) days.", "",
	    usage, prefixes, entries, jobs
	  else usage, prefixes, jobs end' "$OUT_JSON"
}

md full >>"$OUT_MD"
if [ "$OUT_MD" != /dev/stdout ]; then
	md brief
fi

echo ">>> wrote $OUT_JSON"
