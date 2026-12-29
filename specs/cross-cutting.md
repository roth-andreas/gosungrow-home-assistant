# Cross-cutting behavior

Status: Normative  
Scope: Error taxonomy, retry eligibility, files, secrets, determinism, and compatibility

## Error classes

- **REQ-XCUT-001** — Configuration errors (missing credentials/host/token, malformed options), incompatible local data, and programming/runtime failures are non-recoverable unless a subsystem explicitly states otherwise.
- **REQ-XCUT-002** — Recoverable remote errors are login state `-1`, login rejection, invalid app key/token, login-required, cannot-login, HTTP 5xx, internal/bad/service-unavailable/gateway-timeout, DNS resolution, network unreachable, connection refused, context deadline, and I/O timeout.
- **REQ-XCUT-003** — Docker DNS is the recoverable subset containing `127.0.0.11:53` plus no-such-host, temporary-name-resolution, or server-misbehaving. It MUST use DNS backoff and MUST NOT establish an authentication-recovery obligation or cause gateway rotation/login refresh by itself. This restriction does not prohibit resuming authentication that was already pending before the DNS failure. Such retries MUST start at the retained recovery anchor after DNS backoff and MUST stop candidate rotation on a first-candidate Docker-DNS failure under REQ-API-008.
- **REQ-XCUT-004** — Recovery is layered. App startup resolves Supervisor MQTT service settings within the pre-launch retry budget in `REQ-ADDON-015`. After broker resolution, iSolarCloud device discovery during MQTT startup performs at most three attempts under `REQ-MQTT-005`. Endpoint recovery performs at most one replay. Live MQTT follows its next-cycle policy. The app wrapper restarts the MQTT process only for classified failures eligible under its restart policy.
- **REQ-XCUT-022** — A recoverable error describes the failed operation and MUST NOT permanently prevent subsequent eligible attempts. Starting a later permitted retry MUST retire blocking error state from the previous attempt without discarding required recovery obligations or diagnostic evidence. A retry failure MUST report its own outcome and classification. Non-recoverable errors MUST retain their existing fatal behavior.

## Files

- **REQ-XCUT-005** — JSON/config/cache writes that replace existing data MUST write a temporary sibling, set requested mode, sync, close, then rename. Temporary files MUST be cleaned on failure; Windows MAY remove the old destination immediately before rename.
- **REQ-XCUT-006** — Parent directories MUST be created with `0755`; normal cached JSON uses the implementation default mode and dashboard state uses `0600`.
- **REQ-XCUT-007** — Removing a nonexistent cache file succeeds. An `unexpected end of JSON input` or JSON syntax error is corruption eligible for cache removal/refetch.
- **REQ-XCUT-008** — Runtime state inside the app MUST live under `/data/.GoSungrow`; assets are read from `/opt/gosungrow/assets`; Home Assistant public assets MUST live only under a config root's `www/gosungrow` and use content-addressed immutable names. Staging remnants and unactivated failed versions MUST be cleaned safely without removing the last verified working version.

## Security and privacy

- **REQ-XCUT-009** — User passwords, session tokens, generated symmetric keys, private keys, Supervisor tokens, and MQTT passwords MUST NOT appear in normal logs, specs, dashboard config, or diagnostics. Public protocol client identifiers and the RSA public key are intentionally specified in [isolarcloud-api.md](isolarcloud-api.md).
- **REQ-XCUT-010** — Any human-readable common request output MUST replace a non-empty token with `<redacted>` and leave an empty token empty.
- **REQ-XCUT-011** — HTTP tracing is diagnostic-only and MUST be documented as potentially sensitive. Dashboard diagnostics are limited to IDs, metadata, state values, reasons, and counts.
- **REQ-XCUT-012** — Dashboard mutations require Home Assistant administrator status and fresh server-side optimistic verification. MQTT runtime selects are not a security boundary.

## Determinism and compatibility

- **REQ-XCUT-013** — Sets exposed in generated files/logs/UI MUST use stable sorting or stable discovery order as specified. Canonical JSON MUST not depend on map iteration.
- **REQ-XCUT-014** — Compatibility aliases and legacy app keys MAY remain only when documented. New behavior MUST prefer canonical meanings and MUST surface unsafe legacy behavior for review.
- **REQ-XCUT-015** — Unknown API fields and unknown MQTT option values SHOULD be preserved when safe; unknown result codes/messages, schemas, and semantic conflicts MUST fail closed.
- **REQ-XCUT-016** — A missing optional capability removes only dependent output. It MUST NOT disable unrelated plants, entities, cards, or synchronization.

## Logging

- **REQ-XCUT-017** — Logs MUST identify lifecycle step, retry attempt/delay, sync cycle and endpoint, target selection, and actionable failure category. Multi-stage failure diagnostics MUST also identify the first retained failure, terminal stop reason, and selected recovery action. Repeated Docker-DNS remediation guidance SHOULD be emitted once per outage.
- **REQ-XCUT-018** — Successful recovery MUST log outage duration and resumption of the normal schedule.
- **REQ-XCUT-019** — Failure classification MUST remain separate from rendered error text across nested recovery and process boundaries. A later fallback failure MUST NOT replace earlier causal evidence or change the selected recovery action merely because its message contains text associated with another failure category.
- **REQ-XCUT-020** — Resource delivery and rollback diagnostics MUST be bounded and structured around lifecycle metadata. JavaScript bodies, encoded asset URLs, credentials, and tokens MUST never be logged.
- **REQ-XCUT-021** — `operator_action_required` is the stable failure class for a safe local condition that bounded automated retries cannot repair without user action. It MUST preserve its classification through wrapping, MUST NOT trigger login refresh, gateway rotation, Docker-DNS remediation, or a process restart loop, and MUST remain separate from its human-readable guidance. Dashboard reconciliation MAY continue on its existing bounded schedule.

- **REQ-XCUT-023** — Correlated source diagnostics under REQ-DASH-041 and REQ-MQTT-026 MUST extend existing bounded logs without requiring HTTP tracing or introducing a diagnostic service, UI, or public endpoint. They MUST distinguish observed, not-observed, and failed-observation evidence and MUST NOT infer upstream absence or downstream success from another stage. Records MUST use stable measurement identities, explicit UTC observation times, app/matcher versions, and applicable sync/reconciliation identifiers; stage-local identifiers MUST NOT be represented as a shared atomic capture. Diagnostic detail MUST obey the five-candidate-per-metric and 100-normalized-point-per-plant-per-attempt limits with deterministic ordering and omitted counts. Credentials, tokens, raw requests/responses, serial numbers, numeric source measurement values, JavaScript bodies, and private installation payloads MUST NOT appear in this capture. Existing stricter redaction and privacy rules remain applicable. Diagnostic failure MUST NOT interrupt MQTT or authorize any source, entity, recorder, or dashboard mutation.

- **REQ-XCUT-024** — GoSungrow MUST emit one record in normal logs per iSolarCloud HTTP 403 observed under REQ-API-035, even when the enclosing operation continues. Nested error reporting MUST NOT duplicate this record or replace the existing causal summary or restart classification. Each record MUST contain the UTC timestamp of the denial, app version, command without arguments, operation, sync cycle when applicable, logical endpoint, catalog path, numeric HTTP status, gateway, and session origin. The operation MUST distinguish login, startup device discovery, topology, point metadata, live plant lookup, live collection, runtime rediscovery, and dashboard discovery. Use the actual gateway hostname for the Sungrow gateways listed in REQ-API-007 and `custom` for other hosts. Only the specified fields may appear in this record. The record MUST exclude credentials, tokens, plant and device identifiers, upstream request identifiers, arbitrary URL components, headers, and bodies in normal and debug modes and MUST be available with HTTP tracing disabled. When recovered MQTT discovery supplies the dashboard fallback, retain the actual operation of the denial. Reusing the result under REQ-DASH-043 MUST NOT cause another denial record or authentication attempt.

## Temporary dashboard live data

- **REQ-XCUT-026** — Log bounded live transitions for support, subscription, connection, renewal, stale data, fallback and recovery with safe target correlation. Avoid per-packet or per-heartbeat log floods. Even debug and error output MUST omit credentials, tokens, keys, complete topics, raw HTTP or MQTT payloads and personal data. Release temporary resources under REQ-LIVE-009–010 independently of normal recovery. In normal logs identify the active gateway using the hostname convention of REQ-XCUT-024, the stage reached and the specific reason for skipping live data or reverting to standard readings. Distinguish session availability, device eligibility, support, access denial, metadata, broker validation, subscription, connection, decoding, measurement freshness and source eligibility. Use bounded reason categories without raw addresses or payloads. Preserve the dedicated HTTP 403 record under REQ-XCUT-024.

  For each REQ-API-043 attempt log one normal diagnostic with the request service, device types and renewal flag, and presence and JSON type only for sn, uuid and device_code. On receipt of result data report inner code and subscribe_effective_minute as bounded numeric values with JSON type, and topic validity without its content. Distinguish missing, malformed and unavailable evidence. Identify rejection by code, duration, topic, time zone or expiry, retaining existing transport and envelope failure categories. Never log arbitrary field text. Diagnostics MUST NOT change validation, lease deadlines or recovery. At the first fresh snapshot and on changes log bounded per-metric transport decisions distinguishing device scope, topology, alternative proof, missing live inputs and unverified coverage. Report coverage evidence or its rejection cause. Suppress repeated identical decisions and omit readings and device identities. Browser policy remains authoritative for display.

## Prohibited behavior

- Retrying all errors indiscriminately.
- Selecting recovery behavior by searching aggregated human-readable error text.
- Mutating persisted state before an external save has been verified.
- Depending on nondeterministic map order for selection or hashes.

## Dashboard observer diagnostics

- **REQ-XCUT-025** — REQ-DASH-053 summaries MUST use existing debug logging only. Exclude measurement values, entity and plant identifiers, credentials and private payloads. Emit no summary with debug disabled. Diagnostic failure MUST NOT interrupt observation, dashboard processing or MQTT. No new configuration, service or tracing is required.
