# CLAUDE.md

## Project

Restate 3-node cluster running on k3d (local Kubernetes). Raw manifests, no Helm.

## Key paths

- `k3d/config.yaml` — k3d cluster definition (cluster name: `restate-dev`)
- `k8s/restate/` — Restate StatefulSet and services
- `k8s/app/` — cluster-service Deployment and Service
- `apps/cluster-service/` — Go service (Greeter, Counter, DataProcessing)
- `apps/host-client/` — Go client that talks to Restate ingress
- `scripts/` — setup, deploy, verify bash scripts
- `justfile` — all dev commands (`just help` to list)

## Conventions

- **Kubeconfig**: Always use the repo-local `kubeconfig-restate-dev.yaml`. All scripts and the justfile export `KUBECONFIG` to this file. Never modify `~/.kube/config`.
- **Commands**: Use `just <command>` for all operations. Run `just help` to see available commands.
- **No Helm**: Kubernetes resources are raw manifests applied with `kubectl apply`.
- **Docker images**: Built locally and imported into k3d with `k3d image import`.

## Ports

| Port | Purpose |
|------|---------|
| 8080 | Restate HTTP ingress |
| 9070 | Restate admin API |
| 9080 | cluster-service (in-cluster only) |
