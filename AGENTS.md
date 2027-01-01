# GoSungrow agent and contributor contract

## Specifications are authoritative

The normative product contract is [`specs/README.md`](specs/README.md). Before changing behavior, read its change protocol and the applicable specifications.

- Change the specification before or with behavior-changing code.
- Always stay on the currently active branch.
- Develop directly on `develop`. Keep the specification and its derived changes together. After a successful development run and manual Home Assistant verification, release by fast-forwarding `main` to that exact commit.
- Treat code and tests as derived artifacts; update them when they disagree with an accepted requirement.
- Do not turn accidental implementation behavior into a requirement without an explicit decision.
- Update `specs/traceability.md` when requirements, source ownership, or tests change.
- Run `python scripts/check_specs.py`, `go test ./...`, both JavaScript tests named in `specs/README.md`, and `bash -n addon/gosungrow/run.sh`.

## Approved change workflow

1. Invoke `$plan-spec-change <requested behavior>` for a read-only, fingerprinted approval packet. It may read product logic only from `specs/` and changes nothing.
2. Review the exact requirement and acceptance changes.
3. After approval in the same conversation, reject drift before writing. Use `$act-spec-change` for the specs, `$plan-spec-change-implementation` for the derived plan and `$act-spec-change-implementation` for approved implementation and validation.
4. If implementation requires logic absent from `specs/`, stop and propose a precise spec amendment; never invent the decision in source.

See [`docs/spec-change-workflow.md`](docs/spec-change-workflow.md) for an example. Do not merge a behavior-changing spec independently from its implementation.

## Repository map

- App startup: `addon/gosungrow/run.sh`
- CLI and orchestration: `cmd/`
- Home Assistant MQTT model: `cmdHassio/`
- iSolarCloud client and normalization: `iSolarCloud/`
- Dashboard template/cards/locales: `addon/gosungrow/assets/`
- App/version metadata: `addon/gosungrow/config.yaml`, `defaults/const.go`
- CI/publishing: `.github/workflows/homeassistant-app.yml`

## Working constraints

- Preserve dashboard-failure tolerance and layered network/session recovery.
- Preserve opaque composite `ps_id`/`ps_key` values.
- Keep private Home Assistant experiments and generated screenshots under ignored paths.
- Test version and release decisions with `python -m unittest discover -s scripts -p 'test_*.py'`.
- Before release, also smoke-build the app image as described in `specs/delivery.md`.

## User documentation

- Program behavior is specified in `specs/` first. The README is user-facing guidance only.
- `README.md` is for people who want to know what the app does and how to install it. Keep it short and in plain language. Do not add requirement IDs, log fields, point names, matching rules or recovery details.
- Put operating details and troubleshooting in `addon/gosungrow/DOCS.md`.
- Change the README only when installation, a setting or something users see on the dashboard changes.
- README screenshots show the current dashboard without names, addresses, plant IDs or other devices.

## Preparing development publications

- Read the current versions with `python scripts/version.py`. The maintainer chooses the product version. Only start a new cycle with an explicitly selected newer version (`python scripts/version.py start X.Y.Z`) and only prepare a final package on explicit request (`python scripts/version.py stable`).
- For an assistant-managed commit and push of a **new** development build, advance an active `X.Y.Z-dev.N` once per publication with `python scripts/version.py dev`. Never advance for implementation or a commit alone. An explicitly requested valid version takes precedence.
- Before advancing, check the working tree, index, local commits ahead of the remote, and publication status for both architectures. Keep an already prepared, intended unpublished version, including a locally committed one. A failed lookup does not prove a version is free. Do not select a new product version if no cycle is active.
- Retry a failed publication with the same version where permitted by REQ-REL-022. Once either version image exists, only its owning commit can complete that version.
- Before an authorized fast-forward to `main`, check the exact tested commit has a final package version and a successful development run. Never promote a development suffix.
