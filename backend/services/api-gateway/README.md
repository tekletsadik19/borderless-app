# api-gateway

**Status: superseded, no service to build.**

The public edge is the GKE Gateway (`backend/infra/k8s/components/api-gateway`): it terminates TLS, applies
Cloud Armor, and routes by service path (and `/ws`) to each mobile-facing service's own bearer-authenticated
HTTP front (`backend/libs/mobilefront`, port 8081), where identity-auth checks the token on every request.
A separate Go gateway would add a hop and a second place that trusts tokens, so none is planned.

Revisit only if a cross-service concern appears that cannot live at the edge or in `libs/mobilefront`
(request aggregation, per-user rate limits across services).
