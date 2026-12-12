#!/usr/bin/env bash
# Tests the CI gating: runs the real `Resolve parts` step of
# .github/workflows/detect.yml and the real `Plan jobs` step of
# .github/workflows/ci.yml for a set of changes, and compares the jobs and
# CodeQL languages that run with the expected ones.
#
# Usage: scripts/test-ci-plan.sh   (needs bash, jq, python3)
set -uo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

python3 - > "$tmp/resolve.sh" <<'EOF'
import re
s = open(".github/workflows/detect.yml").read()
def env(name):
    m = re.search(r"          " + name + r": >-\n((?:            .*\n)+)", s)
    return " ".join(l.strip() for l in m.group(1).splitlines())
for n in ("DEPENDENTS", "GO_PATTERNS", "LANGUAGE_KEYS"):
    print(f"export {n}='{env(n)}'")
m = re.search(r"        run: \|\n((?:          .*\n|\n)+)\Z", s)
print("\n".join(l[10:] for l in m.group(1).splitlines()))
print("# parts:", " ".join(re.findall(r'^            "([a-z]+)": \$\{\{ steps\.', s, re.M)))
EOF
python3 - > "$tmp/plan.sh" <<'EOF'
import re
s = open(".github/workflows/ci.yml").read()
i = s.index("- name: Plan jobs\n")
m = re.search(r"        run: \|\n((?:          .*\n|\n)+)", s[i:])
print("\n".join(l[10:] for l in m.group(1).splitlines()))
EOF

# Every part with no matched key.
base=$(sed -n 's/^# parts: //p' "$tmp/resolve.sh" | jq -Rc 'split(" ") | map({key: ., value: []}) | from_entries')
fail=0

# check <name> <jq edit of the matched keys, or `skip` for no detect output>
#       <expected jobs> <expected CodeQL languages> [event] [stack JSON] [base ref]
check() {
  local name=$1 edit=$2 want_jobs=$3 want_langs=$4 event=${5:-pull_request} stack=${6:-null} ref=${7:-main}
  local out="$tmp/out" parts='' patterns='' langs='-' jobs
  if [ "$edit" != skip ]; then
    : > "$out"
    CHANGES=$(jq -c "$edit" <<<"$base") GITHUB_OUTPUT=$out bash "$tmp/resolve.sh" >/dev/null || { echo "FAIL $name: resolve step failed"; fail=1; return; }
    parts=$(sed -n 's/^parts=//p' "$out")
    patterns=$(sed -n 's/^go_patterns=//p' "$out")
    langs=$(sed -n 's/^languages=//p' "$out" | jq -r '[to_entries[] | select(.value) | .key] | join(",")')
  fi
  : > "$out"
  EVENT=$event PARTS=$parts GO_PATTERNS=$patterns STACK=$stack BASE=$ref GITHUB_OUTPUT=$out \
    bash "$tmp/plan.sh" >/dev/null || { echo "FAIL $name: plan step failed"; fail=1; return; }
  # Every job output is exactly true or false: an empty value runs the job.
  if grep -v '^go_patterns=' "$out" | grep -qvE '=(true|false)$'; then
    echo "FAIL $name: a job output is not true or false: $(grep -v '^go_patterns=' "$out" | grep -vE '=(true|false)$' | paste -sd' ' -)"
    fail=1
    return
  fi
  jobs=$(grep '=true' "$out" | cut -d= -f1 | paste -sd, -)
  if [ "$jobs" = "$want_jobs" ] && [ "$langs" = "$want_langs" ]; then
    echo "ok   $name"
  else
    echo "FAIL $name: jobs [$jobs] want [$want_jobs]; languages [$langs] want [$want_langs]"
    fail=1
  fi
}

all_heavy=unit,lint,bpf,docs,licenses,osv_scanner
all_langs=go,c-cpp,python,javascript-typescript,actions

check "C in ebpf runs only the C jobs"     '.ebpf=["c"]'            bpf                                   c-cpp
check "Go in ebpf"                         '.ebpf=["go"]'           unit,lint,bpf,licenses,osv_scanner    go
check "Go in clawkerd"                     '.clawkerd=["go"]'       unit,lint,docs,licenses,osv_scanner   go
check "Go in cli"                          '.cli=["go"]'            unit,lint,docs,licenses,osv_scanner   go
check "Go in shared runs its dependents"   '.shared=["go"]'         unit,lint,docs,licenses,osv_scanner   go
check "embed asset in cli is not Go source" '.cli=["files"]'        unit,lint,docs,licenses,osv_scanner   ''
check "proto in api is Go source"          '.api=["go"]'            unit,lint,docs,licenses,osv_scanner   go
check "go.mod"                             '.build=["go"]'          "$all_heavy,dependency_review"        go
check "Python script"                      '.scripts=["python"]'    ''                                    python
check "docs page"                          '.docs=["files"]'        docs                                  ''
check "plugin template"                    '.plugin=["files"]'      plugin                                ''
check ".golangci.yml"                      '.lintconfig=["files"]'  lint                                  ''
check "osv-scanner.toml"                   '.scanconfig=["files"]'  osv_scanner                           ''
check "license text"                       '.licenses=["files"]'    licenses                              ''
check "release.yml"                        '.workflows=["actions"]' dependency_review                     actions
check "codeql.yml runs every language"     '.codeql=["files"] | .workflows=["actions"]' dependency_review "$all_langs"
check "ci.yml runs every job"              '.ci=["files"] | .workflows=["actions"]' "$all_heavy,dependency_review,plugin" actions
check "README only"                        '.'                      ''                                    ''
check "a detect step with no output"       '.cli=null'              unit,lint,docs,licenses,osv_scanner   "$all_langs"
check "push to main runs no heavy job"     skip                     ''                                    - push
check "merge group runs every heavy job"   skip                     "$all_heavy"                          - merge_group
check "no detect output on a pull request" skip                     "$all_heavy,dependency_review,plugin" -
check "stack top layer runs every heavy job" '.scripts=["python"]'  "$all_heavy"                          python pull_request '{"position":3,"size":3,"base":{"ref":"main"}}' layer2
check "stack layer still gates the cheap jobs" '.plugin=["files"]'  "$all_heavy,plugin"                   ''     pull_request '{"position":3,"size":3,"base":{"ref":"main"}}' layer2
check "stack middle layer runs no heavy job" '.cli=["go"]'          ''                                    go     pull_request '{"position":2,"size":3,"base":{"ref":"main"}}' layer1
check "stack lowest layer runs every heavy job" '.scripts=["python"]' "$all_heavy"                        python pull_request '{"position":1,"size":3,"base":{"ref":"main"}}' main

exit "$fail"
