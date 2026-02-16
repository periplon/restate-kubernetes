# Restate 3-Node Cluster on k3d

A local Kubernetes development environment running a 3-node [Restate](https://restate.dev) cluster on [k3d](https://k3d.io), with two Go example applications demonstrating durable execution patterns.

## Prerequisites

- [k3d](https://k3d.io) v5+
- [kubectl](https://kubernetes.io/docs/tasks/tools/)
- [Go](https://go.dev) 1.23+
- [Docker](https://docs.docker.com/get-docker/)
- `curl` (for service registration and verification)

## Quick Start

### 1. Create the k3d cluster

```bash
./scripts/setup-k3d.sh
```

### 2. Build and deploy everything

```bash
./scripts/deploy.sh
```

This builds the cluster-service Docker image, imports it into k3d, deploys the Restate cluster and application, and registers the service with Restate.

### 3. Verify the deployment

```bash
./scripts/verify.sh
```

### 4. Run the host client

```bash
cd apps/host-client
go run main.go
```

## Architecture

```
┌─────────────────────────────────────────────────┐
│  k3d cluster: restate-dev                       │
│                                                 │
│  ┌───────────┐ ┌───────────┐ ┌───────────┐     │
│  │ restate-0 │ │ restate-1 │ │ restate-2 │     │
│  │ (all roles)│ │ (all roles)│ │ (all roles)│   │
│  └───────────┘ └───────────┘ └───────────┘     │
│       StatefulSet (replication factor 2)        │
│                                                 │
│  ┌─────────────────────────────────┐            │
│  │ cluster-service (Deployment)    │            │
│  │  - Greeter (Service)            │            │
│  │  - Counter (Virtual Object)     │            │
│  │  - DataProcessing (Workflow)    │            │
│  └─────────────────────────────────┘            │
└─────────────────────────────────────────────────┘
        │ :8080 (ingress)    │ :9070 (admin)
        ▼                    ▼
┌─────────────────────────────────────────────────┐
│  Host machine                                   │
│  apps/host-client → http://localhost:8080        │
└─────────────────────────────────────────────────┘
```

### Services

| Service | Type | Description |
|---------|------|-------------|
| Greeter | Service | Stateless handler with durable side effects |
| Counter | Virtual Object | Stateful per-key counter (Add, Get, Reset) |
| DataProcessing | Workflow | Multi-step durable workflow (validate, transform, store) |

## Port Mapping

| Port | Purpose | Access |
|------|---------|--------|
| 8080 | Restate HTTP ingress | `http://localhost:8080` |
| 9070 | Restate admin API | `http://localhost:9070` |
| 9080 | cluster-service (in-cluster only) | `cluster-service.default.svc:9080` |

## Project Structure

```
.
├── k3d/
│   └── config.yaml              # k3d cluster configuration
├── k8s/
│   ├── restate/
│   │   ├── namespace.yaml       # restate namespace
│   │   ├── configmap.yaml       # restate.toml configuration
│   │   ├── statefulset.yaml     # 3-node Restate StatefulSet
│   │   ├── service-headless.yaml
│   │   ├── service-ingress.yaml
│   │   ├── service-admin.yaml
│   │   └── service-nodeport.yaml
│   └── app/
│       ├── deployment.yaml      # cluster-service Deployment
│       └── service.yaml         # cluster-service Service
├── apps/
│   ├── cluster-service/         # In-cluster Go service
│   │   ├── handlers/
│   │   │   ├── greeter.go
│   │   │   ├── counter.go
│   │   │   └── workflow.go
│   │   ├── main.go
│   │   ├── Dockerfile
│   │   ├── go.mod
│   │   └── go.sum
│   └── host-client/             # Host-side Go client
│       ├── main.go
│       ├── go.mod
│       └── go.sum
└── scripts/
    ├── setup-k3d.sh             # Create k3d cluster
    ├── deploy.sh                # Build, deploy, and register
    └── verify.sh                # Health checks and smoke tests
```

## Troubleshooting

**Cluster won't start**: Ensure Docker is running and no other services are using ports 8080 or 9070.

**Pods stuck in Pending**: Check node resources with `kubectl describe nodes`. The Restate pods request 512Mi memory each.

**Restate pods not becoming Ready**: Check logs with `kubectl logs -n restate restate-0`. The cluster needs all 3 nodes to form a quorum.

**Service registration fails**: Ensure the Restate admin API is accessible at `http://localhost:9070` and the cluster-service pod is running. Check with:
```bash
curl http://localhost:9070/health
kubectl get pods
```

**Host client connection refused**: Verify the k3d port mapping is active with `docker ps` and that the Restate ingress is healthy.

**Rebuilding after code changes**:
```bash
# Rebuild and redeploy the cluster-service
docker build -t cluster-service:latest apps/cluster-service/
k3d image import cluster-service:latest -c restate-dev
kubectl rollout restart deployment/cluster-service
```
