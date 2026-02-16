# Restate on Kubernetes — local development commands
#
# All kubectl/k3d commands use a repo-local kubeconfig to avoid
# interfering with the user's ~/.kube/config.

set dotenv-load := false

cluster_name := "restate-dev"
kubeconfig   := justfile_directory() / "kubeconfig-" + cluster_name + ".yaml"

export KUBECONFIG := kubeconfig

# List available commands
[group('help')]
help:
    @just --list --unsorted

# ─── Cluster lifecycle ────────────────────────────────────────────

# Create k3d cluster (recreates if it already exists)
[group('cluster')]
create:
    ./scripts/setup-k3d.sh

# Delete k3d cluster and remove local kubeconfig
[group('cluster')]
destroy:
    k3d cluster delete {{ cluster_name }} 2>/dev/null || true
    rm -f {{ kubeconfig }}

# Show cluster status (nodes, pods across all namespaces)
[group('cluster')]
status:
    @echo "Cluster: {{ cluster_name }}"
    @echo "Kubeconfig: {{ kubeconfig }}"
    @echo ""
    kubectl get nodes
    @echo ""
    kubectl get pods -A

# ─── Build & deploy ──────────────────────────────────────────────

# Build, import, and deploy everything
[group('deploy')]
deploy:
    ./scripts/deploy.sh

# Build cluster-service Docker image
[group('deploy')]
build:
    docker build -t cluster-service:latest apps/cluster-service

# Import cluster-service image into k3d
[group('deploy')]
import: build
    k3d image import cluster-service:latest -c {{ cluster_name }}

# Apply all Kubernetes manifests (without rebuild)
[group('deploy')]
apply:
    kubectl apply -f k8s/restate/namespace.yaml
    kubectl apply -f k8s/restate/
    kubectl apply -f k8s/app/

# Register cluster-service deployment with Restate
[group('deploy')]
register:
    curl -s -X POST http://localhost:9070/deployments \
      -H 'Content-Type: application/json' \
      -d '{"uri": "http://cluster-service.default.svc.cluster.local:9080"}' \
      | python3 -m json.tool

# ─── Verify & test ───────────────────────────────────────────────

# Run full verification suite
[group('verify')]
verify:
    ./scripts/verify.sh

# Check Restate health endpoint
[group('verify')]
health:
    curl -sf http://localhost:9070/health && echo " OK"

# List registered Restate deployments
[group('verify')]
deployments:
    curl -sf http://localhost:9070/deployments | python3 -m json.tool

# Run the host-client Go application
[group('verify')]
host-client:
    cd apps/host-client && go run .

# Open Restate UI in default browser
[group('verify')]
ui:
    open http://localhost:9070

# ─── Kubernetes helpers ──────────────────────────────────────────

# Stream logs from Restate pods
[group('k8s')]
logs *args='-f':
    kubectl logs -n restate -l app=restate {{ args }}

# Open a shell in a Restate pod
[group('k8s')]
shell pod='restate-0':
    kubectl exec -it -n restate {{ pod }} -- sh

# Show all pods in the restate namespace
[group('k8s')]
pods:
    kubectl get pods -n restate -o wide

# Port-forward Restate admin API (9070) and ingress (8080)
[group('k8s')]
port-forward:
    @echo "Admin API: http://localhost:9070"
    @echo "Ingress:   http://localhost:8080"
    @echo "(ports are already mapped via k3d loadbalancer — this is a fallback)"
    kubectl port-forward -n restate svc/restate-ingress 8080:8080 &
    kubectl port-forward -n restate svc/restate-admin 9070:9070

# Show pod restart history (events for kills, pulls, starts)
[group('k8s')]
restarts:
    kubectl get events -n restate --sort-by='.lastTimestamp' --field-selector='involvedObject.kind=Pod' -o custom-columns='TIME:.lastTimestamp,POD:.involvedObject.name,REASON:.reason,MESSAGE:.message'

# Print the export command for using kubectl outside of just
[group('k8s')]
kubeconfig:
    @echo "export KUBECONFIG={{ kubeconfig }}"

# ─── Test ───────────────────────────────────────────────────────

# Run chaos tests against the running cluster
[group('test')]
chaos *args='':
    cd tests/chaos && go test -v -timeout 5m -count=1 {{ args }}

# Run stress tests and generate HTML report
[group('test')]
stress *args='':
    cd tests/stress && go run . {{ args }}

# ─── Cleanup ─────────────────────────────────────────────────────

# Remove all generated artifacts (kubeconfig, docker images)
[group('cleanup')]
clean: destroy
    docker rmi cluster-service:latest 2>/dev/null || true
