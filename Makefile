.PHONY: help backend-build backend-test backend-lint backend-vet backend-tidy backend-vulncheck backend-ci new-service proto-gen

help:
	@echo "Targets:"
	@echo "  backend-build      go build every module in backend/go.work"
	@echo "  backend-test       go test every module in backend/go.work"
	@echo "  backend-vet        go vet every module in backend/go.work"
	@echo "  backend-lint       golangci-lint run (requires golangci-lint installed)"
	@echo "  backend-vulncheck  govulncheck (requires govulncheck installed)"
	@echo "  backend-tidy       go mod tidy every module in backend/go.work"
	@echo "  backend-ci         vet + build + test (what CI runs)"
	@echo "  new-service NAME=x scaffold backend/services/x from service-template"
	@echo "  proto-gen          regenerate backend/gen/go from proto/ (requires buf)"

# go.work's root has no module of its own, so plain "./..." from
# backend/ doesn't resolve — expand each workspace module's dir instead.
# (awk, not sed: sed's typical "s#...#...#" delimiter is a comment
# character to Make and gets stripped out of this variable's value.)
backend-pkgs = $$(go list -m -f '{{.Dir}}' | awk '{print $$0"/..."}')

backend-build:
	cd backend && go build $(backend-pkgs)

backend-test:
	cd backend && go test $(backend-pkgs)

backend-vet:
	cd backend && go vet $(backend-pkgs)

backend-lint:
	cd backend && golangci-lint run $(backend-pkgs)

backend-vulncheck:
	cd backend && govulncheck $(backend-pkgs)

backend-tidy:
	cd backend/libs && go mod tidy
	for d in backend/services/*/; do (cd "$$d" && go mod tidy); done

backend-ci: backend-vet backend-build backend-test

# See backend/gen/go/README.md for why paths=source_relative is not
# used and why the Go output is committed rather than generated in CI.
proto-gen:
	cd proto && buf generate
	find backend/gen/go -mindepth 1 -maxdepth 1 ! -name go.mod ! -name go.sum ! -name README.md -exec rm -rf {} +
	cp -r proto/gen/go/github.com/borderless/backend/gen/go/. backend/gen/go/
	rm -rf proto/gen
	cd backend/gen/go && go mod tidy
	@echo "Regenerated backend/gen/go — review the diff and commit alongside the .proto change."

new-service:
	@if [ -z "$(NAME)" ]; then echo "usage: make new-service NAME=<service-name>"; exit 1; fi
	@if [ -d "backend/services/$(NAME)" ]; then echo "backend/services/$(NAME) already exists"; exit 1; fi
	cp -r backend/services/service-template backend/services/$(NAME)
	sed -i '' 's/service-template/$(NAME)/g' backend/services/$(NAME)/go.mod backend/services/$(NAME)/main.go backend/services/$(NAME)/README.md
	cd backend/services/$(NAME) && go mod tidy
	cd backend && go work use ./services/$(NAME)
	@echo "Created backend/services/$(NAME) — see its README for next steps."

# --- iOS / design tokens -----------------------------------------------------

tokens: ## Regenerate platform token code from design/tokens.json
	python3 tools/tokens/generate.py

tokens-check: ## Fail if generated token code is stale (used by CI)
	python3 tools/tokens/generate.py --check

ios-project: ## Generate ios/Borderless.xcodeproj from ios/project.yml (needs xcodegen)
	cd ios && xcodegen generate

ios-test: ios-project ## Unit + snapshot tests on the iPhone 16 simulator
	cd ios && xcodebuild test -project Borderless.xcodeproj -scheme Borderless -only-testing:BorderlessTests \
	  -destination 'platform=iOS Simulator,name=iPhone 16' -quiet

ios-ui-test: ios-project ## Drive the real app end to end; screenshots land in the xcresult (iPhone 17 = iOS 26)
	cd ios && rm -rf UITestResults.xcresult && xcodebuild test -project Borderless.xcodeproj -scheme Borderless \
	  -only-testing:BorderlessUITests -destination 'platform=iOS Simulator,name=iPhone 17' \
	  -resultBundlePath UITestResults.xcresult -quiet

icons: ## Fetch any new Phosphor icons in design/icons/icons.json and regenerate platform code
	python3 tools/icons/generate.py --fetch

icons-check: ## Fail if generated icon code is stale (used by CI)
	python3 tools/icons/generate.py --check
