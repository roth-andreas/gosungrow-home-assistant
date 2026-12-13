# Build, packaging, and release

Status: Normative  
Scope: Binary/container build, Home Assistant manifest, validation, and publishing

## Requirements

- **REQ-REL-001** — The Go module MUST target the Go version declared in `go.mod`, build with `CGO_ENABLED=0`, and pass `go test ./...`.
- **REQ-REL-002** — The container builder MUST produce a stripped, trimpath Linux `GoSungrow` binary for `amd64` or `arm64`; unsupported target architecture MUST fail.
- **REQ-REL-003** — Runtime image MUST contain CA certificates, timezone data, the binary, `/run.sh`, and dashboard assets. It MUST set `HOME=/data`, `GOSUNGROW_CONFIG=/data/.GoSungrow/config.json`, asset directory `/opt/gosungrow/assets`, and working directory `/data`.
- **REQ-REL-004** — Home Assistant manifest MUST use slug `gosungrow`, automatic boot, service startup, no init, Home Assistant API access, Supervisor API access with role `default` and no broader role, optional MQTT service dependency, writable Home Assistant config mapping, and architectures `aarch64` and `amd64`.
- **REQ-REL-005** — The maintainer sets the package version in `addon/gosungrow/config.yaml` and the binary version in `defaults/const.go` manually. The package version MUST start with the binary version. CI MUST verify this before publishing.
- **REQ-REL-006** — Development validation MUST run spec checks, build the binary, run all Go tests including dashboard resource lifecycle boundaries, run dashboard-card JavaScript and browser integration tests, validate shell syntax, and run the shell tests. Checks, dashboard lifecycle tests, MQTT discovery and upgrade tests, and both architecture builds MUST run in parallel. The regular amd64 build satisfies the image smoke build. CI uses Node.js 22 for frontend tests.
- **REQ-REL-007** — One workflow MUST run only on pushes to `develop` (validate, build and publish) and `main` (promote). After testing on the maintainer’s Home Assistant installation, the maintainer releases by fast-forwarding `main` to the tested commit.
- **REQ-REL-008** — Repository manifest name is `GoSungrow Apps` and points to this repository. Public image naming MUST remain `ghcr.io/<owner>/gosungrow-addon-{arch}`.
- **REQ-REL-009** — Every `develop` push MUST trigger validation without path filters. A newer push MUST cancel superseded validation while allowing publication already in progress to finish.
- **REQ-REL-010** — Promotion MUST verify a successful `develop` push workflow run for the exact `main` commit. Before changing either `latest` tag, CI MUST resolve both manifest-version images from GHCR and verify their commit revision, package version, operating system and target architecture. Promotion MUST use the resolved immutable digests and verify both resulting `latest` digests without rebuilding or rerunning the development test suite.
- **REQ-REL-011** — Development validation MUST run a browser-level managed-dashboard smoke test against a repository-pinned Home Assistant Core fixture and Chromium. The test MUST fetch the registered module, open the managed dashboard, assert all three custom elements are registered, and reject Home Assistant configuration-error cards. The pinned Home Assistant version and fixture configuration MUST be explicit and reviewable in the repository.
- **REQ-REL-012** — Validation MUST exercise the split app deployment topology in which Home Assistant API websocket traffic uses a Supervisor-compatible proxy, `/core/local/...` is unavailable, authenticated `/core/info` advertises the direct Home Assistant scheme and a deliberately arbitrary port, and static `/local/...` verification uses that advertised direct origin. The check MUST cover HTTP and HTTPS metadata, MUST NOT encode port 80 or 8123 as the only expected value, and MUST prove that activation succeeds without sending an authorization credential to the static origin.
- **REQ-REL-013** — Validation MUST exercise a pinned real Home Assistant Core lifecycle that starts without a `www` directory, stages and locally verifies the asset only after Core is ready, proves `/local/...` returns HTTP 404 and is classified `operator_action_required` without resource or dashboard mutation, restarts Core, and proves the next reconciliation receives HTTP 200, validates MIME type and hash, activates the enhanced dashboard, and loads all three custom elements in headless Chromium. Validation MUST retain a separate immediate-success case where `www` exists before Core starts.

- **REQ-REL-014** — Before promoting the plant-tree fallback under REQ-MQTT-027 to stable, verify REQ-ACC-093 on the affected Home Assistant installation. Record the app version, architecture, sanitized tree denial, and evidence that fresh MQTT-backed values reach Home Assistant. A `develop` build MAY be published for this verification after normal CI passes.
- **REQ-REL-015** — Before promoting the dashboard target discovery fallback under REQ-API-037 and REQ-DASH-043–045 to stable, verify REQ-ACC-098 on an affected Home Assistant installation.

## Publication and promotion

- **REQ-REL-016** — A published package version MUST identify a single commit. CI MUST reject a conflicting commit before publication and recheck ownership immediately before writing tags.
- **REQ-REL-017** — CI MUST build each architecture once per successful release cycle using the manifest version. Publication MUST reuse the resulting images. Published version images MUST carry their source commit revision and package version in image metadata. Stable promotion MUST NOT depend on retained GitHub Actions artifacts.
- **REQ-REL-018** — Only after all checks and both builds succeed, `develop` MUST publish both architecture-specific version images concurrently. Both version images MUST be verified before updating either `develop` tag. The `develop` tags MUST be updated concurrently and verified against their corresponding version image digests. Both `latest` tags MUST remain unchanged.
- **REQ-REL-019** — Only `main` MAY update `latest`. After both architecture-specific version images pass promotion verification, CI MUST promote them concurrently by their verified digests, even if the moving `develop` tags have advanced. Promotion MUST preserve all version and `develop` tags.
- **REQ-REL-020** — A missing or unsuccessful matching development run, unavailable verification service, missing version image, invalid digest or inconsistent image metadata for either architecture MUST block promotion of both images before either stable tag is changed. Missing or expired workflow artifacts MUST NOT independently block promotion.
- **REQ-REL-021** — CI MUST NOT modify version files, generate version suffixes, create Git tags or publish SHA tags.
- **REQ-REL-022** — Retries MUST preserve existing version digests. The same commit MAY complete a partial publication by reusing existing matching images. If no version image was published, a corrected commit MAY reuse the version.
- **REQ-REL-023** — Only publication and promotion jobs MAY receive GHCR write access.

## Prohibited behavior

- Publishing when validation fails.
- Publishing an app version inconsistent with the binary version.
- Omitting specifications from the container build context in a way that affects validation; specs need not ship in the runtime image.
