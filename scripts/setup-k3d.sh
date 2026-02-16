#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
CLUSTER_NAME="restate-dev"

# Use a local kubeconfig so we never touch the user's ~/.kube/config
export KUBECONFIG="${REPO_ROOT}/kubeconfig-${CLUSTER_NAME}.yaml"

echo "==> Deleting existing k3d cluster '${CLUSTER_NAME}' (if any)..."
k3d cluster delete "${CLUSTER_NAME}" 2>/dev/null || true

echo "==> Creating k3d cluster '${CLUSTER_NAME}' from config..."
k3d cluster create --config "${REPO_ROOT}/k3d/config.yaml"

echo "==> Waiting for all nodes to be ready..."
kubectl wait --for=condition=Ready nodes --all --timeout=120s

echo "==> Cluster '${CLUSTER_NAME}' is ready!"
kubectl get nodes
echo ""
echo "Kubeconfig written to: ${KUBECONFIG}"
echo "To use manually:  export KUBECONFIG=${KUBECONFIG}"
