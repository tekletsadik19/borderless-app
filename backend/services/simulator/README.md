# simulator

**Status: superseded, no separate service.**

The latency / failure-rate engine and scenario forcing live in `partner-adapters` (`internal/simulated`) and are
driven from its ops control panel (`internal/ops`, port 8090 locally). A standalone service would only duplicate
that. Load and chaos testing of the money path (#83) should drive those scenarios from a test harness, not a new
service. Remove this directory if nothing needs it.
