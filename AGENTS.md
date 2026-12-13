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
- App version must start with the binary version.
- The maintainer selects the version manually. Test release decisions with `python -m unittest discover -s scripts -p 'test_*.py'`.
- Before release, also smoke-build the app image as described in `specs/delivery.md`.
