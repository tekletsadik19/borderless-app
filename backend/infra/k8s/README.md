# backend/infra/k8s

**Status: not yet implemented.**

Will hold base Kubernetes manifests/Helm charts (one per service, plus
shared: Linkerd mTLS policy, Kafka/Redpanda, Postgres operator config,
Prometheus/Grafana/OpenTelemetry collector) that `backend/infra/tilt`
deploys locally and that CI/CD promotes to staging/prod on GKE.

See `docs/architecture/ARCHITECTURE.md` §8 (Technology) for the target
stack.
