# Build, packaging, and release

Status: Normative  
Scope: Binary/container build, Home Assistant manifest, validation, and publishing

## Requirements

- **REQ-REL-001** — The Go module MUST target the Go version declared in `go.mod`, build with `CGO_ENABLED=0`, and pass `go test ./...`.
- **REQ-REL-002** — The container builder MUST produce a stripped, trimpath Linux `GoSungrow` binary for `amd64` or `arm64`; unsupported target architecture MUST fail.
- **REQ-REL-003** — Runtime image MUST contain CA certificates, timezone data, the binary, `/run.sh`, and dashboard assets. It MUST set `HOME=/data`, `GOSUNGROW_CONFIG=/data/.GoSungrow/config.json`, asset directory `/opt/gosungrow/assets`, and working directory `/data`.
- **REQ-REL-004** — Home Assistant manifest MUST use slug `gosungrow`, automatic boot, service startup, no init, Home Assistant API access, Supervisor API access with role `default` and no broader role, optional MQTT service dependency, writable Home Assistant config mapping, and architectures `aarch64` and `amd64`.
- **REQ-REL-005** — App package version MUST start with the binary version. CI MUST validate this before publishing.
- **REQ-REL-006** — Validation MUST run spec checks, build the binary, run all Go tests including dashboard resource lifecycle boundaries, run dashboard-card JavaScript and browser integration tests, validate shell syntax, and smoke-build the amd64 app image. CI uses Node.js 22 for frontend tests.
- **REQ-REL-007** — Pushes to main/master/test branches, version tags, and relevant pull requests MUST validate. Non-PR successful validation publishes per-architecture images to GHCR with the manifest version; main/master and tags additionally receive `latest`.
- **REQ-REL-008** — Repository manifest name is `GoSungrow Apps` and points to this repository. Public image naming MUST remain `ghcr.io/<owner>/gosungrow-addon-{arch}`.
- **REQ-REL-009** — Specification, assistant skill, contributor contract, engineering-documentation, validation-script, and dashboard-card test changes MUST trigger validation.
- **REQ-REL-010** — Pull-request validation MUST reject normative-spec changes without derived artifacts and product implementation changes without normative-spec changes. Explicit `spec-docs-only` and `behavior-neutral` labels MAY waive the corresponding side only after reviewer confirmation that behavior does not change.
- **REQ-REL-011** — Relevant pull requests and publish validation MUST run a browser-level managed-dashboard smoke test against a repository-pinned Home Assistant Core fixture and Chromium. The test MUST fetch the registered module, open the managed dashboard, assert all three custom elements are registered, and reject Home Assistant configuration-error cards. The pinned Home Assistant version and fixture configuration MUST be explicit and reviewable in the repository.
- **REQ-REL-012** — Validation MUST exercise the split app deployment topology in which Home Assistant API websocket traffic uses a Supervisor-compatible proxy, `/core/local/...` is unavailable, authenticated `/core/info` advertises the direct Home Assistant scheme and a deliberately arbitrary port, and static `/local/...` verification uses that advertised direct origin. The check MUST cover HTTP and HTTPS metadata, MUST NOT encode port 80 or 8123 as the only expected value, and MUST prove that activation succeeds without sending an authorization credential to the static origin. Validation MUST check zero configuration lookups on the existing success paths under `REQ-ACC-037` and use real TLS handshakes for name recovery and certificate rejection under `REQ-ACC-102`.
- **REQ-REL-013** — Validation MUST exercise a pinned real Home Assistant Core lifecycle that starts without a `www` directory, stages and locally verifies the asset only after Core is ready, proves `/local/...` returns HTTP 404 and is classified `operator_action_required` without resource or dashboard mutation, restarts Core, and proves the next reconciliation receives HTTP 200, validates MIME type and hash, activates the enhanced dashboard, and loads all three custom elements in headless Chromium. Validation MUST retain a separate immediate-success case where `www` exists before Core starts.

- **REQ-REL-014** — Before promoting the plant-tree fallback under REQ-MQTT-027 to stable, verify REQ-ACC-093 on the affected Home Assistant installation. Record the app version, architecture, sanitized tree denial, and evidence that fresh MQTT-backed values reach Home Assistant. A `develop` build MAY be published for this verification after normal CI passes.
- **REQ-REL-015** — Before promoting the dashboard target discovery fallback under REQ-API-037 and REQ-DASH-043–045 to stable, verify REQ-ACC-098 on an affected Home Assistant installation.

- **REQ-REL-016** — Before promoting the dashboard TLS hostname recovery in `REQ-DASH-047` to stable, verify two upgrades on Home Assistant OS with a real Supervisor. Start one from an already healthy managed-dashboard installation. Start the other from an existing managed dashboard using direct Core HTTPS with a trusted certificate covering a DNS name in its existing Home Assistant URL configuration and a hostname mismatch on `homeassistant`. For both upgrades, verify that existing settings suffice, the browser loads all three GoSungrow custom elements, saved source selections survive, and MQTT continues publishing. Record the GoSungrow, Home Assistant Core, and Supervisor versions.

## Prohibited behavior

- Publishing when validation fails.
- Publishing an app version inconsistent with the binary version.
- Omitting specifications from the container build context in a way that affects validation; specs need not ship in the runtime image.
