#!/bin/bash
# Lists the security advisories other S3-compatible implementations
# published recently, as "Advisories of other implementations" in AGENTS.md
# asks: a flaw found in one implementation of the S3 API is a question to
# ask of this one. Prints a JSON array of {ids, title, body}; the weekly
# s3-advisories workflow turns each element into an issue, once per id.
#
# The sources are in .github/s3-advisories.yml: GitHub repository security
# advisories, and a keyword search of the NVD for projects that only get a
# CVE. A CVE that an advisory of the first kind names is not listed twice.
# Needs gh, curl, yq and jq (mise.toml).
#
#   DAYS   how far back to look (default 30, at most 120: the NVD's limit
#          on a date range). Wider than the week between runs so that a
#          failed run loses nothing.
#   TODAY  the date to look back from (default: today, UTC)
set -euo pipefail

DAYS=${DAYS:-30}
TODAY=${TODAY:-$(date -u +%F)}
if ! [[ "$DAYS" =~ ^[0-9]+$ ]] || [ "$DAYS" -lt 1 ] || [ "$DAYS" -gt 120 ]; then
    echo "error: DAYS must be a number from 1 to 120" >&2
    exit 1
fi
since=$(date -u -d "$TODAY - $DAYS days" +%F)

cd "$(dirname "$0")/../.."   # repo root
watchlist=.github/s3-advisories.yml

# Text written by another project goes into an issue: an "@name" in it
# would notify that account.
defs='
    def plain: gsub("[\\r\\n]+"; " ") | gsub("@"; "(at)");
    def clip($n): if length > $n then .[0:$n] + "..." else . end;
    def matches($e): ($e.match // "") as $m | $m == "" or test($m; "i");
    def triage:
        "This was published for another implementation of the S3 API. Check whether the gateway has the same class of flaw "
        + "(AGENTS.md, \"Advisories of other implementations\"), and close this issue with the conclusion: not applicable and why, "
        + "or not affected and what prevents it, naming the code and the tests that show it. Where the class concerns something the gateway does, pin it with a test even when it is not affected.\n\n"
        + "If the gateway is affected, do not describe it here: open a draft security advisory in this repository instead.";
'

github_advisories() {
    yq -o=json '.repos // []' "$watchlist" | jq -c '.[]' | while read -r entry; do
        repo=$(jq -r .repo <<<"$entry")
        gh api --paginate --slurp "repos/$repo/security-advisories?state=published&per_page=100" \
            | jq --argjson e "$entry" --arg since "$since" "$defs"'
                [ .[][]
                  | select(.published_at != null and .published_at[0:10] >= $since)
                  | select(.summary | matches($e))
                  | ([.ghsa_id, .cve_id] | map(select(. != null))) as $ids
                  | { ids: $ids,
                      title: "Advisory \($ids | join(" / ")) in \($e.repo): \(.summary | plain | clip(120))",
                      body: ("\(.html_url)\n\n"
                        + "- Project: \($e.repo)\n"
                        + "- Severity: \(.severity // "unknown")\n"
                        + "- Published: \(.published_at[0:10])\n\n"
                        + "> \(.summary | plain)\n\n" + triage) } ]'
    done | jq -s 'add // []'
}

nvd_cves() {
    yq -o=json '.keywords // []' "$watchlist" | jq -c '.[]' | while read -r entry; do
        keyword=$(jq -r .keyword <<<"$entry")
        curl -fsS --retry 5 --retry-delay 10 --retry-all-errors -G https://services.nvd.nist.gov/rest/json/cves/2.0 \
            --data-urlencode "keywordSearch=$keyword" \
            --data-urlencode "pubStartDate=${since}T00:00:00.000Z" \
            --data-urlencode "pubEndDate=${TODAY}T23:59:59.999Z" \
            | jq --argjson e "$entry" "$defs"'
                [ .vulnerabilities[].cve
                  | select(.vulnStatus != "Rejected")
                  | ([.descriptions[] | select(.lang == "en") | .value] | first // "") as $text
                  | select($text | matches($e))
                  | ([.metrics[]?[]?.cvssData.baseSeverity | select(. != null)] | first // "unknown" | ascii_downcase) as $severity
                  | { ids: [.id],
                      title: "Advisory \(.id) (\($e.keyword)): \($text | plain | clip(120))",
                      body: ("https://nvd.nist.gov/vuln/detail/\(.id)\n\n"
                        + "- Found by: NVD keyword `\($e.keyword)`\n"
                        + "- Severity: \($severity)\n"
                        + "- Published: \(.published[0:10])\n\n"
                        + "> \($text | plain | clip(600))\n\n" + triage) } ]'
        sleep 6   # the NVD allows five requests in 30 seconds without a key
    done | jq -s 'add // []'
}

jq -n --argjson github "$(github_advisories)" --argjson nvd "$(nvd_cves)" '
    ($github | map(.ids[]) | unique) as $known
    | $github + ($nvd | unique_by(.ids[0]) | map(select(.ids[0] as $id | $known | index($id) | not)))
    | sort_by(.ids[0])'
