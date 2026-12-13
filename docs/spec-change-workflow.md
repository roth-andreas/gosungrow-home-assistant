# Specification change workflow

`specs/` is the product-logic source of truth. The workflow separates product decisions from implementation while keeping the accepted contract and code atomic.

## Example

Start a planning turn:

```text
$plan-spec-change Change MQTT polling so a transient plant failure does not prevent successful plants from publishing. Retry each failed plant once after 10 seconds.
```

The planning skill reads only the specification system. It returns an exact, read-only approval packet with requirement IDs, wording changes, acceptance scenarios, non-goals, base commit, and fingerprints. It changes no files and never inspects source.

Review the packet. If it is correct, reply in the same conversation:

```text
do this
```

Verify that approval is current before writing. Apply the contract with `$act-spec-change`, derive the implementation plan with `$plan-spec-change-implementation` and apply the approved changes with `$act-spec-change-implementation`. Keep tests and traceability aligned and run repository validation.

## End state

When the implementation turn finishes successfully:

- normative specs, acceptance scenarios, source, tests, traceability and required docs are together on `develop`;
- the completion report lists requirement IDs, files, and validation results;
- no push, commit, pull request, or merge occurs unless explicitly requested.

If the repository drifted or implementation exposes a missing decision, work stops. The assistant reports the exact conflict or proposes exact spec wording and asks for a fresh planning/approval cycle; it does not invent the missing logic.

## Release from develop

The maintainer selects the product version in `defaults/const.go`. The package in `addon/gosungrow/config.yaml` uses that version with an optional positive development revision. Run these commands from the repository root. They only operate on local files.

| Command | Example result |
|---|---|
| `python scripts/version.py` | Display both versions, channel and revision without editing |
| `python scripts/version.py start 3.5.0` | Start a newer product version with binary `3.5.0` and package `3.5.0-dev.1` |
| `python scripts/version.py dev` | Advance `3.5.0-dev.1` to `3.5.0-dev.2` without changing the binary version |
| `python scripts/version.py stable` | Remove the development suffix locally to prepare `3.5.0` |

1. Prepare one package version per publication. An assistant-managed commit and push advances an active revision once unless the intended version is already prepared. Ordinary Git pushes do not edit files. Once either architecture is published, only the same commit can complete that version.
2. Push to `develop`. Checks, dashboard and MQTT integration tests and both builds run concurrently. After validation, CI publishes both version images concurrently and verifies them before updating and checking both `develop` tags.
3. Test through the existing Home Assistant development repository. For each new test build, advance the revision and repeat publication. When ready, prepare the final package with `stable`, commit it, push to `develop` and test that final build too. If a published final build needs corrections, select a newer product version. Keep the installation evidence required by REQ-REL-014 and REQ-REL-015 where applicable.
4. Fast-forward `main` to the exact tested commit and push. If development has advanced, select the tested commit explicitly. Promotion requires a successful `develop` push run for that commit. Missing or expired build artifacts do not affect promotion. CI resolves both version images in GHCR and checks their revision, version, operating system and architecture. It updates both `latest` tags concurrently using those digests and verifies the results.

The manifest changes as soon as the branch moves. The two registry updates are separate operations. If one fails, rerun the same promotion and verify both tags.

## Supervisor update verification

For REQ-ACC-174 through REQ-ACC-176, use the same Supervisor installation and development repository. Verify that updates are offered and install from `3.5.0-dev.1` to `3.5.0-dev.2`, from `3.5.0-dev.9` to `3.5.0-dev.10`, and from a development revision to `3.5.0`. After each update check the slug, repository identity, saved configuration and persistent data. Core-only tests cannot verify these installation steps.
