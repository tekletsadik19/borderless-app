# backend/gen/go

Generated Go code (protobuf messages + gRPC service stubs) from
`proto/borderless/**`, produced by `buf generate` and **committed**
rather than generated as a CI build step — this keeps `go build`
working for every consumer of this module without requiring `buf` to
be installed, and keeps generated-code diffs visible in PR review the
same way any other change is.

## Regenerating after a proto change

```
make proto-gen
```

(equivalent to `cd proto && buf generate`, then copying `proto/gen/go/**`
here — see the Makefile target for the exact steps.)

**Always commit the result in the same PR as the `.proto` change that
produced it** — a proto change whose generated code isn't regenerated
in the same commit will build against stale stubs.

## Why no `paths=source_relative` in `proto/buf.gen.yaml`

Each `.proto` file's `go_package` option already declares
`github.com/borderless/backend/gen/go/<domain>/v1` — that's both this
module's import path *and* where `buf generate` lays the file out.
`paths=source_relative` would instead mirror `proto/borderless/<domain>/v1`
(an extra `borderless/` directory segment), which would not match the
import paths the generated files use to reference each other. If you
ever see an import path in generated code that doesn't match its
location on disk, this is almost certainly why — check
`proto/buf.gen.yaml`'s comment.
