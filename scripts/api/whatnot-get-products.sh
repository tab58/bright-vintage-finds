#!/usr/bin/env bash
# Smoke test for the Whatnot Seller API "Get Products" endpoint
# (GET /products, read-only, scope read:inventory).
#
# Usage:
#   WHATNOT_API_TOKEN=wn_pat_tk_... scripts/api/whatnot-get-products.sh          # first page, printed
#   LIMIT=5 WHATNOT_API_TOKEN=wn_pat_tk_... scripts/api/whatnot-get-products.sh
#   ALL=1 WHATNOT_API_TOKEN=wn_pat_tk_... scripts/api/whatnot-get-products.sh    # every page, counted
#
# The endpoint is paginated: one call returns at most LIMIT products (API cap
# 50) plus a next_cursor. ALL=1 follows the cursor to the end and prints the
# total and each product's id and title; it needs jq.
#
# This calls the real seller account: Whatnot documents no sandbox.
set -euo pipefail

# Personal access token, from the "Personal access tokens" tab of the Whatnot
# developer dashboard. Enter it here or export WHATNOT_API_TOKEN.
# Do NOT commit this file with a real token in it.
WHATNOT_API_TOKEN="${WHATNOT_API_TOKEN:-}"

BASE_URL="${WHATNOT_BASE_URL:-https://api.whatnot.com/seller-api/rest/v2}"
LIMIT="${LIMIT:-10}" # page size, 1-50
ALL="${ALL:-}"       # non-empty: follow next_cursor through every page

if [[ -z "$WHATNOT_API_TOKEN" ]]; then
  echo "WHATNOT_API_TOKEN is not set: enter it in this script or export it." >&2
  exit 1
fi

body="$(mktemp)"
trap 'rm -f "$body"' EXIT

# fetch <query-string> writes the response to $body and sets $url and $status.
# The header goes through a config on stdin so the token never shows in `ps`.
fetch() {
  url="$BASE_URL/products?$1"
  status="$(
    curl --silent --show-error --max-time 30 \
      --output "$body" --write-out '%{http_code}' \
      --header 'Accept: application/json' \
      --config - \
      "$url" <<EOF
header = "Authorization: Bearer $WHATNOT_API_TOKEN"
EOF
  )"
  if [[ "$status" != "200" ]]; then
    echo "GET $url -> HTTP $status" >&2
    cat "$body" >&2
    echo >&2
    echo "FAIL: expected HTTP 200, got $status" >&2
    exit 1
  fi
}

if [[ -z "$ALL" ]]; then
  fetch "limit=$LIMIT"
  echo "GET $url -> HTTP $status"
  if command -v jq >/dev/null 2>&1; then
    jq . "$body" 2>/dev/null || cat "$body"
    echo "products on this page: $(jq '.data | length' "$body"), more pages: $(jq '.next_cursor != null' "$body")"
  else
    cat "$body"
    echo
  fi
  echo "PASS"
  exit 0
fi

command -v jq >/dev/null 2>&1 || {
  echo "ALL=1 needs jq" >&2
  exit 1
}

total=0
pages=0
cursor=""
while :; do
  query="limit=50"
  if [[ -n "$cursor" ]]; then
    query+="&cursor=$(jq -rn --arg c "$cursor" '$c | @uri')"
  fi
  fetch "$query"
  pages=$((pages + 1))
  count="$(jq '.data | length' "$body")"
  total=$((total + count))
  jq -r '.data[] | "\(.id)\t\(.title)"' "$body"
  cursor="$(jq -r '.next_cursor // ""' "$body")"
  if [[ -z "$cursor" ]]; then
    break
  fi
  # ponytail: stops a server that never ends its cursor chain; raise if the catalog passes 10k products
  if ((pages >= 200)); then
    echo "FAIL: still paging after $pages pages" >&2
    exit 1
  fi
done

echo "total products: $total across $pages page(s)"
echo "PASS"
