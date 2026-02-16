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

echo "=== Building cluster-service Docker image ==="
docker build -t cluster-service:latest "$ROOT_DIR/apps/cluster-service"

echo "=== Importing image into k3d cluster ==="
k3d image import cluster-service:latest -c restate-dev

echo "=== Applying Restate manifests ==="
kubectl apply -f "$ROOT_DIR/k8s/restate/namespace.yaml"
kubectl apply -f "$ROOT_DIR/k8s/restate/"

echo "=== Waiting for Restate StatefulSet rollout ==="
kubectl rollout status statefulset/restate -n restate --timeout=180s

echo "=== Applying app manifests ==="
kubectl apply -f "$ROOT_DIR/k8s/app/"
kubectl rollout restart deployment/cluster-service

echo "=== Waiting for cluster-service deployment rollout ==="
kubectl rollout status deployment/cluster-service --timeout=60s

echo "=== Registering cluster-service with Restate ==="
RESTATE_READY=false
for i in 1 2 3 4 5 6; do
  if curl -sf http://localhost:9070/health > /dev/null 2>&1; then
    RESTATE_READY=true
    break
  fi
  echo "Waiting for Restate admin API to be ready... (attempt $i/6)"
  sleep 5
done

if [ "$RESTATE_READY" = false ]; then
  echo "ERROR: Restate admin API did not become ready after 30s."
  echo "Check: kubectl -n restate get pods"
  exit 1
fi

curl -sf -X POST http://localhost:9070/deployments \
  -H 'Content-Type: application/json' \
  -d '{"uri": "http://cluster-service.default.svc.cluster.local:9080"}' \
  | python3 -m json.tool

echo ""
echo "=== Deployment complete ==="
echo ""
echo "Restate Admin API: http://localhost:9070"
echo "Restate Ingress:   http://localhost:8080"
echo ""
echo "Next steps:"
echo "  1. Verify: ./scripts/verify.sh"
echo "  2. Run host client: cd apps/host-client && go run ."
