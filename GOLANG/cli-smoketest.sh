#!/bin/bash
#
# cli-smoketest.sh — exercise the command-line front end of every binary
# in the family against the live APIs, the CLI-mode counterpart of
# `make smoketest` (which drives the MCP server).
#
# It runs each read-only tool through `<binary> --json <family> <verb>`,
# checks the process exit status and that stdout parsed as one JSON
# document, and prints PASS / FAIL / SKIP. Writes are covered only in
# --dry-run form. Tools whose backing API is known-unavailable in this
# environment (no Ads developer token, no Maps billing, an invalid Gemini
# key) are asserted to fail with the right error CLASS and counted SKIP.
#
# Needs: the six binaries built (`make build`), network, and the real
# credentials under ~/.config/caravelamcp/. No side effects.
#
# Property/channel inputs are discovered from the account where possible;
# override with GSC_SITE, GA4_PROPERTY, YT_CHANNEL, PSI_URL if discovery
# is not possible or you want a specific target.
set -u
cd "$(dirname "$0")"
BIN=./bin
WS=$BIN/caravelamcp

for b in caravelamcp drivemcp mailmcp mapsmcp; do
	[ -x "$BIN/$b" ] || { echo "missing $BIN/$b — run 'make build' first" >&2; exit 2; }
done

PASS=0 FAIL=0 SKIP=0
FAILED=()

# check <label> -- <cmd...>  : PASS on exit 0 with parseable JSON on stdout.
check() {
	local label="$1"; shift; [ "$1" = "--" ] && shift
	local out rc; out=$("$@" 2>/tmp/cli-smoke.err); rc=$?
	if [ $rc -eq 0 ] && printf '%s' "$out" | jq -e . >/dev/null 2>&1; then
		local shape
		shape=$(printf '%s' "$out" | jq -c 'if type=="object" then (keys|join(",")) elif type=="array" then "array[\(length)]" else type end')
		printf 'PASS  %-40s %s\n' "$label" "${shape:0:82}"
		PASS=$((PASS+1))
	else
		local d; d=$(head -1 /tmp/cli-smoke.err); [ -z "$d" ] && d=$(printf '%s' "$out" | tr -d '\n' | head -c 110)
		printf 'FAIL  %-40s rc=%s %s\n' "$label" "$rc" "${d:0:96}"
		FAIL=$((FAIL+1)); FAILED+=("$label")
	fi
}

# plain <label> -- <cmd...>  : PASS on exit 0 with any non-empty stdout.
plain() {
	local label="$1"; shift; [ "$1" = "--" ] && shift
	local out rc; out=$("$@" 2>/tmp/cli-smoke.err); rc=$?
	if [ $rc -eq 0 ] && [ -n "$out" ]; then
		printf 'PASS  %-40s %s\n' "$label" "$(printf '%s' "$out" | head -1 | head -c 70)"
		PASS=$((PASS+1))
	else
		printf 'FAIL  %-40s rc=%s %s\n' "$label" "$rc" "$(head -1 /tmp/cli-smoke.err | head -c 90)"
		FAIL=$((FAIL+1)); FAILED+=("$label")
	fi
}

# expect_err <label> <want-rc> -- <cmd...>  : PASS(as SKIP) only if the
# command exits with exactly that error-class status.
expect_err() {
	local label="$1" want="$2"; shift 2; [ "$1" = "--" ] && shift
	local out rc; out=$("$@" 2>/tmp/cli-smoke.err); rc=$?
	if [ "$rc" = "$want" ]; then
		printf 'SKIP  %-40s (rc=%s %s)\n' "$label" "$want" "$(printf '%s' "$out" | jq -r '.error.code // "?"' 2>/dev/null)"
		SKIP=$((SKIP+1))
	else
		printf 'FAIL  %-40s rc=%s (wanted %s) %s\n' "$label" "$rc" "$want" "$(head -1 /tmp/cli-smoke.err | head -c 80)"
		FAIL=$((FAIL+1)); FAILED+=("$label")
	fi
}

# --- discover inputs -------------------------------------------------
# Search Analytics needs at least siteFullUser; an unverified property
# returns AUTH. The URL Inspection API needs siteOwner. Discover one of
# each and never pick a siteUnverifiedUser / siteRestrictedUser entry.
_sites=$($WS --json gsc list-sites 2>/dev/null)
GSC_SITE=${GSC_SITE:-$(printf '%s' "$_sites" | jq -r 'first(.siteEntry[] | select(.permissionLevel=="siteOwner" or .permissionLevel=="siteFullUser") | .siteUrl) // empty')}
GSC_OWNED=${GSC_OWNED:-$(printf '%s' "$_sites" | jq -r 'first(.siteEntry[] | select(.permissionLevel=="siteOwner") | .siteUrl) // empty')}
: "${GSC_OWNED:=$GSC_SITE}"
GA4_PROPERTY=${GA4_PROPERTY:-$($WS --json ga4 list-account-summaries 2>/dev/null | jq -r '[.accounts[].property_summaries[]?.property] | map(sub("properties/";"")) | .[0] // empty')}
YT_CHANNEL=${YT_CHANNEL:-UCbRP3c757lWg9M-U7TyEkXA}   # the Go project's channel; any public id works
PSI_URL=${PSI_URL:-https://www.wikipedia.org/}
: "${GSC_SITE:?could not discover a Search Console property; set GSC_SITE}"
SITE_SUB=$(printf '%s' "$GSC_SITE" | sed -E 's#^sc-domain:##; s#^https?://##; s#/.*##' | cut -d. -f1)
OWNED_HOST=${GSC_OWNED#sc-domain:}; OWNED_HOST=${OWNED_HOST#https://}; OWNED_HOST=${OWNED_HOST%/}
echo "# GSC_SITE=$GSC_SITE (fuzzy: $SITE_SUB)  GSC_OWNED=$GSC_OWNED  GA4_PROPERTY=${GA4_PROPERTY:-<none>}"

echo; echo "== navigation (no API) =="
plain  "caravelamcp tree"          -- $WS
plain  "caravelamcp gsc family"    -- $WS gsc
plain  "help gsc search-analytics"  -- $WS help gsc search-analytics
check  "--json manifest"            -- $WS --json
check  "--json gsc manifest"        -- $WS --json gsc
check  "--json help ga4 run-report" -- $WS --json help ga4 run-report
plain  "drivemcp tree"              -- $BIN/drivemcp
plain  "mailmcp gmail family"       -- $BIN/mailmcp gmail
plain  "mapsmcp maps family"        -- $BIN/mapsmcp maps
plain  "--version"                  -- $WS --version

echo; echo "== introspection =="
check  "whoami"                     -- $WS --json whoami
check  "status"                     -- $WS --json status

echo; echo "== gsc =="
check  "gsc list-sites"             -- $WS --json gsc list-sites
check  "gsc search-analytics --site"    -- $WS --json gsc search-analytics --site "$SITE_SUB" --range last-7-days --row-limit 3
check  "gsc search-analytics compare"   -- $WS --json gsc search-analytics --site-url "$GSC_SITE" --range last-28-days --compare-to previous --row-limit 3
check  "gsc search-analytics --fields"  -- $WS --json gsc search-analytics --site-url "$GSC_SITE" --range last-7-days --fields rows.keys,rows.clicks
check  "gsc search-analytics --view"    -- $WS --json gsc search-analytics --site-url "$GSC_SITE" --range last-7-days --view summary --row-limit 50
check  "gsc list-sitemaps"          -- $WS --json gsc list-sitemaps --site-url "$GSC_OWNED"
check  "gsc inspect-url"            -- $WS --json gsc inspect-url --site-url "$GSC_OWNED" --inspection-url "https://${OWNED_HOST}/"
check  "gsc search-analytics-batch" -- $WS --json gsc search-analytics-batch --site-url "$GSC_SITE" --queries-json '[{"range":"last_7_days","dimensions":["query"],"row_limit":2},{"range":"last_28_days","dimensions":["page"],"row_limit":2}]'
check  "gsc inspect-url-batch"      -- $WS --json gsc inspect-url-batch --site-url "$GSC_OWNED" --inspection-urls "https://${OWNED_HOST}/"

echo; echo "== bwt / ga4 / gtm =="
check  "bwt list-sites"             -- $WS --json bwt list-sites
check  "ga4 list-account-summaries" -- $WS --json ga4 list-account-summaries
[ -n "${GA4_PROPERTY:-}" ] && {
	check  "ga4 get-metadata"        -- $WS --json ga4 get-metadata --property-id "$GA4_PROPERTY"
	check  "ga4 run-report"          -- $WS --json ga4 run-report --property-id "$GA4_PROPERTY" --dimensions country --metrics activeUsers --range last-7-days --row-limit 3
	check  "ga4 run-realtime-report" -- $WS --json ga4 run-realtime-report --property-id "$GA4_PROPERTY" --dimensions country --metrics activeUsers
}
check  "gtm list-accounts"          -- $WS --json gtm list-accounts

echo; echo "== trends / psi / youtube =="
check  "trends trending-now"        -- $WS --json trends trending-now --geo BR
check  "trends interest-over-time"  -- $WS --json trends interest-over-time --keywords seo,marketing --geo BR
check  "trends related-queries"     -- $WS --json trends related-queries --keyword seo
check  "psi core-web-vitals"        -- $WS --json psi core-web-vitals --url "$PSI_URL"
check  "psi lighthouse-report"      -- $WS --json psi lighthouse-report --url "$PSI_URL" --categories performance,seo
check  "yt search-videos"           -- $WS --json yt search-videos --query "golang" --max-results 3
check  "yt get-channel-stats"       -- $WS --json yt get-channel-stats --channel-id "$YT_CHANNEL"
check  "yt list-channel-videos"     -- $WS --json yt list-channel-videos --channel-id "$YT_CHANNEL" --max-results 3

echo; echo "== gbp (mock) / gcal =="
check  "gbp list-accounts"          -- $WS --json gbp list-accounts
check  "gcal list-calendars"        -- $WS --json gcal list-calendars

echo; echo "== research / content =="
check  "research topic-gaps"        -- $WS --json research topic-gaps --site-url "$GSC_SITE" --days 90 --min-impressions 20
check  "research seasonality"       -- $WS --json research seasonality --keywords carnaval,"black friday"
check  "content cannibalization"    -- $WS --json content cannibalization --site-url "$GSC_SITE"

echo; echo "== known-unavailable APIs (assert the error class) =="
expect_err "ads list-accessible-customers" 2 -- $WS --json ads list-accessible-customers
expect_err "gemini generate-content"       2 -- $WS --json gemini generate-content --prompt hi
expect_err "mapsmcp maps geocode"          4 -- $BIN/mapsmcp --json maps geocode --address "1600 Amphitheatre Parkway"
expect_err "gsc bad range"                 6 -- $WS --json gsc search-analytics --site-url "$GSC_SITE" --range bogus
expect_err "gsc fuzzy no-match"            5 -- $WS --json gsc list-sitemaps --site zzznope-no-such-site

echo; echo "== drive / gmail (read) =="
check  "drive about"                -- $BIN/drivemcp --json drive about
check  "drive search"              -- $BIN/drivemcp --json drive search "trashed=false"
check  "drive list-folder root"    -- $BIN/drivemcp --json drive list-folder root
check  "drive list-shared-drives" -- $BIN/drivemcp --json drive list-shared-drives
check  "gmail list-labels"        -- $BIN/mailmcp --json gmail list-labels
check  "gmail list-filters"       -- $BIN/mailmcp --json gmail list-filters
check  "gmail get-vacation"       -- $BIN/mailmcp --json gmail get-vacation
check  "gmail search"             -- $BIN/mailmcp --json gmail search "newer_than:30d"
check  "gmail list-drafts"        -- $BIN/mailmcp --json gmail list-drafts

echo; echo "== dry-run (write tools, no API call) =="
check  "gmail send --dry-run"     -- $BIN/mailmcp --json gmail send --to x@y.com --subject t --body b --dry-run
check  "drive upload --dry-run"   -- $BIN/drivemcp --json drive upload --name f.txt --content-text hi --dry-run
check  "gsc submit-sitemap --dry-run" -- $WS --json gsc submit-sitemap --site-url "$GSC_OWNED" --feedpath "https://${OWNED_HOST}/sitemap.xml" --dry-run

echo; echo "============================================================"
echo "PASS=$PASS  FAIL=$FAIL  SKIP=$SKIP"
if [ $FAIL -gt 0 ]; then printf 'FAILED:\n'; printf '  - %s\n' "${FAILED[@]}"; exit 1; fi
