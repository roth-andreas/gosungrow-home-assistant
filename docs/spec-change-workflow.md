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

1. Choose an unused package version in `addon/gosungrow/config.yaml`. Keep its prefix aligned with `BinaryVersion` in `defaults/const.go`. Once either architecture is published, only the same commit can complete that version.
2. Push to `develop`. Checks, dashboard and MQTT integration tests and both builds run concurrently. After validation, CI publishes both version images concurrently and verifies them before updating and checking both `develop` tags.
3. Test that version on your Home Assistant installation. Keep the installation evidence required by REQ-REL-014 and REQ-REL-015 where applicable.
4. Fast-forward `main` to the exact tested commit and push. If development has advanced, select the tested commit explicitly. Promotion requires a successful `develop` push run for that commit. Missing or expired build artifacts do not affect promotion. CI resolves both version images in GHCR and checks their revision, version, operating system and architecture. It updates both `latest` tags concurrently using those digests and verifies the results.

The manifest changes as soon as the branch moves. The two registry updates are separate operations. If one fails, rerun the same promotion and verify both tags.
