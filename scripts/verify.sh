#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"

# Use a local kubeconfig so we never touch the user's ~/.kube/config
export KUBECONFIG="${ROOT_DIR}/kubeconfig-restate-dev.yaml"
if [ ! -f "$KUBECONFIG" ]; then
  echo "ERROR: Kubeconfig not found at ${KUBECONFIG}"
  echo "Run ./scripts/setup-k3d.sh first."
  exit 1
fi

RESTATE_INGRESS="http://localhost:8080"
RESTATE_ADMIN="http://localhost:9070"

PASS=0
FAIL=0

check() {
  local name="$1"
  shift
  echo -n "  $name ... "
  if "$@" >/dev/null 2>&1; then
    echo "PASS"
    PASS=$((PASS + 1))
  else
    echo "FAIL"
    FAIL=$((FAIL + 1))
  fi
}

echo "=== Restate Cluster Verification ==="
echo ""

# 1. Health check
echo "[1/5] Checking Restate health endpoint"
check "GET /health" curl -sf "$RESTATE_ADMIN/health"

# 2. List deployments
echo ""
echo "[2/5] Listing registered deployments"
DEPLOYMENTS=$(curl -sf "$RESTATE_ADMIN/deployments" 2>/dev/null || echo "ERROR")
if [ "$DEPLOYMENTS" != "ERROR" ]; then
  echo "  Deployments response:"
  echo "$DEPLOYMENTS" | python3 -m json.tool 2>/dev/null | sed 's/^/    /'
  echo "  ... PASS"
  PASS=$((PASS + 1))
else
  echo "  Failed to list deployments ... FAIL"
  FAIL=$((FAIL + 1))
fi

# 3. Test Greeter service
echo ""
echo "[3/5] Testing Greeter service"
GREET_RESULT=$(curl -sf -X POST "$RESTATE_INGRESS/Greeter/Greet" \
  -H 'Content-Type: application/json' \
  -d '"Restate"' 2>/dev/null || echo "ERROR")
if [ "$GREET_RESULT" != "ERROR" ]; then
  echo "  Greeter/Greet response: $GREET_RESULT"
  echo "  ... PASS"
  PASS=$((PASS + 1))
else
  echo "  Greeter/Greet call failed ... FAIL"
  FAIL=$((FAIL + 1))
fi

# 4. Test Counter virtual object
echo ""
echo "[4/5] Testing Counter virtual object"
COUNTER_RESULT=$(curl -sf -X POST "$RESTATE_INGRESS/Counter/my-counter/Add" \
  -H 'Content-Type: application/json' \
  -d '1' 2>/dev/null || echo "ERROR")
if [ "$COUNTER_RESULT" != "ERROR" ]; then
  echo "  Counter/my-counter/Add response: $COUNTER_RESULT"
  echo "  ... PASS"
  PASS=$((PASS + 1))
else
  echo "  Counter/my-counter/Add call failed ... FAIL"
  FAIL=$((FAIL + 1))
fi

# 5. Run host client
echo ""
echo "[5/5] Running host client application"
if (cd "$ROOT_DIR/apps/host-client" && go run . 2>&1); then
  echo "  ... PASS"
  PASS=$((PASS + 1))
else
  echo "  Host client failed ... FAIL"
  FAIL=$((FAIL + 1))
fi

# Summary
echo ""
echo "=== Verification Summary ==="
echo "  Passed: $PASS"
echo "  Failed: $FAIL"
echo ""

if [ "$FAIL" -gt 0 ]; then
  echo "Some checks failed. See output above for details."
  exit 1
else
  echo "All checks passed!"
fi
