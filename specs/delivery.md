# Build, packaging, and release

Status: Normative  
Scope: Binary/container build, Home Assistant manifest, validation, and publishing

## Requirements

- **REQ-REL-001** — The Go module MUST target the Go version declared in `go.mod`, build with `CGO_ENABLED=0`, and pass `go test ./...`.
- **REQ-REL-002** — The container builder MUST produce a stripped, trimpath Linux `GoSungrow` binary for `amd64` or `arm64`; unsupported target architecture MUST fail.
- **REQ-REL-003** — Runtime image MUST contain CA certificates, timezone data, the binary, `/run.sh`, and dashboard assets. It MUST set `HOME=/data`, `GOSUNGROW_CONFIG=/data/.GoSungrow/config.json`, asset directory `/opt/gosungrow/assets`, and working directory `/data`.
- **REQ-REL-004** — Home Assistant manifest MUST use slug `gosungrow`, automatic boot, service startup, no init, Home Assistant API access, Supervisor API access with role `default` and no broader role, optional MQTT service dependency, writable Home Assistant config mapping, and architectures `aarch64` and `amd64`.
- **REQ-REL-005** — The maintainer MUST select the product version manually using the `MAJOR.MINOR.PATCH` format. The binary version MUST contain exactly this product version. The Home Assistant package version MUST equal the product version or append `-dev.N`, where `N` is a positive decimal integer without leading zeros. CI MUST validate the complete relationship before publication.
- **REQ-REL-006** — Development validation MUST run spec checks, build the binary, run all Go tests including dashboard resource lifecycle boundaries, run dashboard-card JavaScript and browser integration tests, validate shell syntax, and run the shell tests. Checks, dashboard lifecycle tests, MQTT discovery and upgrade tests, and both architecture builds MUST run in parallel. The regular amd64 build satisfies the image smoke build. CI uses Node.js 22 for frontend tests.
- **REQ-REL-007** — One workflow MUST run only on pushes to `develop` and `main`. Development pushes MAY publish development or final package versions. Stable promotion MUST require a final package version without a development suffix. The maintainer releases by fast-forwarding `main` to the successfully validated and manually tested final-version commit.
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
- **REQ-REL-019** — Only `main` MAY update `latest`. Promotion MUST reject any package version containing a development suffix before modifying registry tags. After both architecture-specific final-version images pass verification, CI MUST promote them concurrently by their verified digests. Promotion MUST preserve all version and `develop` tags.
- **REQ-REL-020** — A missing or unsuccessful matching development run, unavailable verification service, missing version image, invalid digest or inconsistent image metadata for either architecture MUST block promotion of both images before either stable tag is changed. Missing or expired workflow artifacts MUST NOT independently block promotion.
- **REQ-REL-021** — Version changes MUST be performed locally under maintainer control. Local tooling MAY update the development revision or prepare an explicitly selected product version. CI MUST NOT modify version files, generate version suffixes, create Git tags or publish SHA tags.
- **REQ-REL-022** — Retries MUST preserve existing version digests. The same commit MAY complete a partial publication by reusing existing matching images. If no version image was published, a corrected commit MAY reuse the version.
- **REQ-REL-023** — Only publication and promotion jobs MAY receive GHCR write access.

## Local development versions

- **REQ-REL-024** — Advancing an existing development package version MUST increment its numeric revision by exactly one while preserving the product version and binary version. Revision advancement MUST support transitions across decimal digit boundaries.
- **REQ-REL-025** — Starting a new development cycle MUST require an explicitly selected product version greater than the current product version. The binary version MUST be updated to the selected product version and the package version MUST be initialized to `<product-version>-dev.1`.
- **REQ-REL-026** — Preparing a stable release MUST remove only the development suffix from the current development package version and preserve the binary version. The resulting final-version commit MUST pass normal development validation and publication before stable promotion.
- **REQ-REL-027** — Local version operations MUST validate their inputs and existing version relationship before writing. Invalid, inconsistent or unsupported transitions MUST fail without modifying version files. Version operations MUST preserve unrelated file contents and MUST NOT independently commit, push or publish changes.
- **REQ-REL-028** — Published development package versions MUST remain installable as distinct Home Assistant updates through the existing development repository. Successive development revisions and the final package version MUST preserve the app slug, repository identity, configuration and persistent data. Version parsing MUST support quoted and unquoted manifest version strings.

## Prohibited behavior

- Publishing when validation fails.
- Publishing an app version inconsistent with the binary version.
- Omitting specifications from the container build context in a way that affects validation; specs need not ship in the runtime image.
