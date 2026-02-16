# Prompt: Deploy a 3-Node Restate Cluster on k3d with Go Example Apps

## Objective

Set up a local Kubernetes development environment using **k3d** and deploy a **3-node Restate cluster** (https://www.restate.dev/) using raw Kubernetes manifests (no Helm, no operator). Then create two Go example applications that exercise Restate's durable execution features: one running on the **host machine** and one running **inside the k8s cluster**.

---

## Part 1: k3d Cluster Setup

Create a k3d cluster configuration and setup script.

### Requirements

- Cluster name: `restate-dev`
- Map the following host ports for accessing Restate from the host:
  - `8080` → Restate HTTP ingress (for invoking services)
  - `9070` → Restate admin API (for registration and UI)
- Use k3d's `--port` flag to expose these via a load balancer
- Single k3d server node is fine (the 3-node cluster refers to Restate pods, not k8s nodes)
- Create a k3d config file at `k3d/config.yaml` for reproducibility
- Create a setup script at `scripts/setup-k3d.sh` that:
  1. Deletes existing cluster if present
  2. Creates the cluster from config
  3. Waits for the cluster to be ready

### k3d Config Example Structure

```yaml
apiVersion: k3d.io/v1alpha5
kind: Simple
metadata:
  name: restate-dev
servers: 1
agents: 2
ports:
  - port: 8080:8080
    nodeFilters: [loadbalancer]
  - port: 9070:9070
    nodeFilters: [loadbalancer]
```

---

## Part 2: Restate 3-Node Cluster Kubernetes Manifests

Create Kubernetes manifests to deploy a 3-node Restate cluster. Place all manifests under `k8s/restate/`.

### Architecture Overview

Restate uses these internal components:
- **Metadata servers** (Raft-based consensus) — need odd count for quorum, all 3 nodes should run this role
- **Log servers** — durable log storage via Bifrost
- **Workers** — process partitions and invoke handlers
- **HTTP ingress** — entry point for external requests
- **Admin** — management API and UI

For a 3-node cluster with `default-replication = 2`:
- Minimum nodes: `2 * 2 - 1 = 3`
- Can tolerate 1 node failure

### Restate Server Ports

| Port | Purpose |
|------|---------|
| 8080 | HTTP ingress (service invocations) |
| 9070 | Admin API and UI |
| 5122 | Node-to-node communication + metrics |

### Manifests to Create

#### 1. `k8s/restate/namespace.yaml`
- Create namespace `restate`

#### 2. `k8s/restate/configmap.yaml`
- ConfigMap named `restate-config` containing a `restate.toml` file
- Key configuration:

```toml
cluster-name = "restate-k3d"
allow-bootstrap = true
default-replication = 2
bootstrap-num-partitions = 16

roles = [
  "worker",
  "admin",
  "metadata-server",
  "log-server",
  "http-ingress",
]

[metadata-client]
addresses = [
  "http://restate-0.restate-headless.restate.svc.cluster.local:5122/",
  "http://restate-1.restate-headless.restate.svc.cluster.local:5122/",
  "http://restate-2.restate-headless.restate.svc.cluster.local:5122/",
]

[admin]
bind-address = "0.0.0.0:9070"

[ingress]
bind-address = "0.0.0.0:8080"
```

- **Important**: Each pod gets its `node-name` set via the `RESTATE_NODE_NAME` env var from the pod's hostname (which StatefulSet sets to `restate-0`, `restate-1`, `restate-2`). Do NOT put `node-name` in the shared ConfigMap.

#### 3. `k8s/restate/statefulset.yaml`
- StatefulSet named `restate` with 3 replicas
- Container image: `docker.restate.dev/restatedev/restate:latest` (pin to a specific version like `1.5` if available)
- Set env var `RESTATE_NODE_NAME` from `metadata.name` (pod name) using the downward API field `metadata.name`
- Set env var `RESTATE_ADVERTISED_ADDRESS` to `http://$(RESTATE_NODE_NAME).restate-headless.restate.svc.cluster.local:5122/` — use an init container or construct it carefully since env var interpolation in k8s is limited. Alternative: use `RESTATE_ADVERTISED__ADDRESS` env var override or mount a per-pod script.
- Mount the ConfigMap as `/etc/restate/restate.toml` and pass `--config-file=/etc/restate/restate.toml`
- Ports: 8080, 9070, 5122
- VolumeClaimTemplate for persistent storage: 5Gi per node at `/restate-data`
- Resource requests: 512Mi memory, 250m CPU
- Resource limits: 1Gi memory, 1 CPU
- Readiness probe: HTTP GET on port 9070 path `/health`
- Liveness probe: HTTP GET on port 9070 path `/health`
- `podManagementPolicy: Parallel` for faster startup

#### 4. `k8s/restate/service-headless.yaml`
- Headless Service (`clusterIP: None`) named `restate-headless`
- Used for StatefulSet DNS-based pod discovery
- Ports: 5122 (node), 8080 (ingress), 9070 (admin)

#### 5. `k8s/restate/service-ingress.yaml`
- ClusterIP Service named `restate-ingress`
- Selects all restate pods
- Port 8080 → 8080
- This is what in-cluster services use to reach Restate

#### 6. `k8s/restate/service-admin.yaml`
- ClusterIP Service named `restate-admin`
- Port 9070 → 9070
- Used for service registration and admin UI

#### 7. `k8s/restate/service-nodeport.yaml` (or use Ingress)
- NodePort Service to expose ingress (8080) and admin (9070) to the host via k3d's port mapping
- Alternatively, use k3d's built-in Traefik ingress — but NodePort is simpler for dev

### Handling `advertised-address` Per Pod

Since each Restate node must advertise its own unique address, use this approach:

```yaml
env:
  - name: POD_NAME
    valueFrom:
      fieldRef:
        fieldPath: metadata.name
  - name: RESTATE_NODE_NAME
    valueFrom:
      fieldRef:
        fieldPath: metadata.name
  - name: RESTATE_ADVERTISED_ADDRESS
    value: "http://$(POD_NAME).restate-headless.restate.svc.cluster.local:5122/"
```

Note: Kubernetes **does** support `$(VAR)` interpolation in env values when the referenced var is defined earlier in the list. This is the cleanest approach.

---

## Part 3: Go Example App — Host-Side Client

Create a Go application at `apps/host-client/` that runs on the **host machine** (outside k8s) and exercises Restate through the ingress endpoint at `http://localhost:8080`.

### Requirements

- Use the Restate Go SDK: `github.com/restatedev/sdk-go`
- Use the ingress client: `github.com/restatedev/sdk-go/ingress`
- The app should:
  1. **Call a service** (the in-cluster greeter) via the ingress client
  2. **Call a virtual object** to demonstrate stateful key-based access
  3. **Start a workflow** and poll for its result
  4. Print results to stdout

### Structure

```
apps/host-client/
├── go.mod
├── go.sum
└── main.go
```

### Example Code Sketch

```go
package main

import (
    "context"
    "fmt"
    "log"

    restate "github.com/restatedev/sdk-go/ingress"
)

func main() {
    client := restate.NewClient("http://localhost:8080")

    // 1. Call the Greeter service
    greeting, err := restate.Service[string, string](
        client, "Greeter", "Greet",
    ).Request(context.Background(), "World")
    if err != nil {
        log.Fatalf("Greeter call failed: %v", err)
    }
    fmt.Printf("Greeter response: %s\n", greeting)

    // 2. Call a VirtualObject (Counter)
    count, err := restate.Object[string, int64](
        client, "Counter", "my-counter", "Add",
    ).Request(context.Background(), "increment")
    if err != nil {
        log.Fatalf("Counter call failed: %v", err)
    }
    fmt.Printf("Counter value: %d\n", count)

    // 3. Start a workflow
    _, err = restate.Workflow[map[string]string, string](
        client, "DataProcessing", "job-001", "Run",
    ).Request(context.Background(), map[string]string{"input": "data"})
    if err != nil {
        log.Fatalf("Workflow call failed: %v", err)
    }
    fmt.Println("Workflow completed successfully")
}
```

---

## Part 4: Go Example App — In-Cluster Service

Create a Go application at `apps/cluster-service/` that runs **inside the k8s cluster** and registers itself as a Restate service endpoint.

### Requirements

- Implements three handler types to demonstrate Restate's capabilities:
  1. **Greeter** (Service) — stateless greeter with a durable side effect (e.g., log a timestamp)
  2. **Counter** (Virtual Object) — stateful counter per key with get/add/reset handlers
  3. **DataProcessing** (Workflow) — multi-step workflow with durable steps (validate → transform → store)
- Listens on port `9080` for Restate handler discovery and invocations
- Dockerfile at `apps/cluster-service/Dockerfile` — multi-stage build with `golang:1.23` builder and `gcr.io/distroless/static-debian12` runtime
- Kubernetes manifests at `k8s/app/`:
  - `deployment.yaml` — single replica
  - `service.yaml` — ClusterIP on port 9080

### Structure

```
apps/cluster-service/
├── go.mod
├── go.sum
├── main.go
├── handlers/
│   ├── greeter.go      # Service type
│   ├── counter.go      # Virtual Object type
│   └── workflow.go     # Workflow type
└── Dockerfile
```

### Key Implementation Details

**main.go** — Register all handlers and start the Restate HTTP server:

```go
package main

import (
    "log"

    "github.com/restatedev/sdk-go/server"
    "example.com/cluster-service/handlers"
)

func main() {
    srv := server.NewRestate().
        Bind(restate.Reflect(handlers.Greeter{})).
        Bind(restate.Reflect(handlers.Counter{})).
        Bind(restate.Reflect(handlers.DataProcessing{}))

    if err := srv.Start(context.Background(), ":9080"); err != nil {
        log.Fatal(err)
    }
}
```

**handlers/counter.go** — Virtual Object with state:

```go
type Counter struct{}

func (Counter) Add(ctx restate.ObjectContext, value int64) (int64, error) {
    current, err := restate.GetAs[int64](ctx, "count")
    // ... increment and set state
    restate.SetAs(ctx, "count", current+value)
    return current + value, nil
}
```

**handlers/workflow.go** — Multi-step durable workflow:

```go
type DataProcessing struct{}

func (DataProcessing) Run(ctx restate.WorkflowContext, input map[string]string) (string, error) {
    // Step 1: Validate
    validated, err := restate.RunAs[bool](ctx, func(ctx restate.RunContext) (bool, error) {
        return validate(input), nil
    })
    // Step 2: Transform
    // Step 3: Store
    return "completed", nil
}
```

### Kubernetes Manifests for the App

**`k8s/app/deployment.yaml`**:
- Image built and loaded into k3d: `cluster-service:latest`
- `imagePullPolicy: Never` (since we load the image via `k3d image import`)
- Port 9080
- Env vars as needed

**`k8s/app/service.yaml`**:
- ClusterIP Service on port 9080
- Name: `cluster-service`

---

## Part 5: Registration and Orchestration Script

Create a script at `scripts/deploy.sh` that orchestrates the full deployment:

```bash
#!/bin/bash
set -euo pipefail

echo "=== Step 1: Build cluster-service Docker image ==="
docker build -t cluster-service:latest apps/cluster-service/

echo "=== Step 2: Import image into k3d ==="
k3d image import cluster-service:latest -c restate-dev

echo "=== Step 3: Deploy Restate cluster ==="
kubectl apply -f k8s/restate/

echo "=== Step 4: Wait for Restate to be ready ==="
kubectl -n restate rollout status statefulset/restate --timeout=120s

echo "=== Step 5: Deploy the in-cluster service ==="
kubectl apply -f k8s/app/

echo "=== Step 6: Wait for service to be ready ==="
kubectl -n default rollout status deployment/cluster-service --timeout=60s

echo "=== Step 7: Register the in-cluster service with Restate ==="
# Wait a bit for service to be fully up
sleep 5
curl -X POST http://localhost:9070/deployments \
  -H 'Content-Type: application/json' \
  -d '{"uri": "http://cluster-service.default.svc.cluster.local:9080"}'

echo ""
echo "=== Deployment complete ==="
echo "Restate Admin UI: http://localhost:9070"
echo "Restate Ingress:  http://localhost:8080"
echo ""
echo "Run the host client:"
echo "  cd apps/host-client && go run ."
```

---

## Part 6: Verification Script

Create `scripts/verify.sh` to check everything is working:

```bash
#!/bin/bash

echo "=== Checking Restate cluster health ==="
curl -s http://localhost:9070/health | jq .

echo ""
echo "=== Listing registered deployments ==="
curl -s http://localhost:9070/deployments | jq .

echo ""
echo "=== Testing Greeter service ==="
curl -s http://localhost:8080/Greeter/Greet \
  -H 'Content-Type: application/json' \
  -d '"World"'

echo ""
echo "=== Testing Counter virtual object ==="
curl -s http://localhost:8080/Counter/my-counter/Add \
  -H 'Content-Type: application/json' \
  -d '1'

echo ""
echo "=== Running host client ==="
cd apps/host-client && go run .
```

---

## Directory Structure Summary

```
restate-kubernetes/
├── plan/
│   └── prompt.md              # This file
├── scripts/
│   ├── setup-k3d.sh           # Create k3d cluster
│   ├── deploy.sh              # Full deployment orchestration
│   └── verify.sh              # Health checks and smoke tests
├── k3d/
│   └── config.yaml            # k3d cluster configuration
├── k8s/
│   ├── restate/
│   │   ├── namespace.yaml
│   │   ├── configmap.yaml     # restate.toml
│   │   ├── statefulset.yaml   # 3 replicas
│   │   ├── service-headless.yaml
│   │   ├── service-ingress.yaml
│   │   ├── service-admin.yaml
│   │   └── service-nodeport.yaml
│   └── app/
│       ├── deployment.yaml
│       └── service.yaml
├── apps/
│   ├── host-client/           # Go app running on host
│   │   ├── go.mod
│   │   ├── go.sum
│   │   └── main.go
│   └── cluster-service/       # Go app running in k8s
│       ├── go.mod
│       ├── go.sum
│       ├── main.go
│       ├── handlers/
│       │   ├── greeter.go
│       │   ├── counter.go
│       │   └── workflow.go
│       └── Dockerfile
├── .gitignore
└── README.md
```

---

## Key Gotchas and Notes

1. **Restate env var syntax**: Nested config uses `__` (double underscore). E.g., `RESTATE_ADMIN__BIND_ADDRESS` maps to `admin.bind-address` in TOML.

2. **advertised-address**: Each node MUST advertise its own unique reachable address. Use `$(POD_NAME)` interpolation in the StatefulSet env.

3. **k3d image import**: After building Docker images locally, you must import them into k3d with `k3d image import <image> -c <cluster>`. Set `imagePullPolicy: Never` in the deployment.

4. **Service registration**: Restate needs to be told about service endpoints via the admin API (`POST /deployments`). The URI must be reachable **from inside the Restate pods**, so use the Kubernetes service DNS name (e.g., `http://cluster-service.default.svc.cluster.local:9080`).

5. **Host-to-cluster connectivity**: k3d maps host ports to the k3d load balancer. The NodePort services must use the same ports that k3d exposes.

6. **Restate cluster bootstrap**: The first node to start with `allow-bootstrap = true` will initialize the cluster. Subsequent nodes join via the metadata-client addresses. All nodes can have `allow-bootstrap = true` — only the first one actually bootstraps.

7. **Storage**: The StatefulSet uses PersistentVolumeClaims. k3d provides a default local-path StorageClass. Each Restate node stores its RocksDB state in `/restate-data`.

8. **Restate Go SDK packages**:
   - `github.com/restatedev/sdk-go` — core SDK (Context types, state, etc.)
   - `github.com/restatedev/sdk-go/server` — HTTP server for hosting handlers
   - `github.com/restatedev/sdk-go/ingress` — client for calling services via Restate ingress

9. **Replication factor 2 with 3 nodes**: Writes commit when 2 of 3 log servers acknowledge. The cluster survives 1 node failure. Partition processors run as leader + follower for fast failover.

10. **Port 5122 serves dual purpose**: Inter-node communication AND Prometheus metrics (at `/metrics` path).
