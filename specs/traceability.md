# Requirement traceability

Status: Informative  
Scope: Current implementation and verification ownership

The specification is authoritative; this map helps locate derived artifacts.

## Dashboard source priority and provenance

| Requirements | Verification |
|---|---|
| REQ-RES-004, REQ-RES-023 | Resolver tests under REQ-ACC-117, 123 and 124 cover plant priority, registry identity and regional parity. |
| REQ-SRC-031, REQ-SRC-033 | Mapping and reconciliation tests under REQ-ACC-117–118 and 121–122 cover legacy records, manual choices, pinned defaults and automatic upgrades. |
| REQ-CARD-004–005 | Browser tests under REQ-ACC-118–121 and 124 cover provenance, shared direct bindings, freshness and formula fallback. |
| REQ-DOM-015, REQ-DATA-029, REQ-RES-023, REQ-CARD-020 | REQ-ACC-125–126 require resolver and browser checks for signed plant totals, SOC, direction conflicts and fallback. |
| REQ-SRC-005, REQ-SRC-007, REQ-SRC-033 | REQ-ACC-127 requires resolver and reconciliation checks for directional exclusions, automatic correction and manual preservation. |
| REQ-MQTT-027, REQ-DASH-043–046, REQ-XCUT-024 | REQ-ACC-128 requires MQTT and dashboard recovery checks for inventory handoff and incomplete coverage. |
| REQ-RES-016, REQ-RES-023, REQ-SRC-005–007, REQ-SRC-026 | REQ-ACC-129–136 and 141 require resolver and mapping tests for tier upgrades, exclusion rules, plant isolation and protected selections. |
| REQ-DASH-039, REQ-DASH-044, REQ-SRC-030, REQ-SRC-033 | REQ-ACC-137–140 require runtime, save failure and native/enhanced binding checks. |
| REQ-SRC-001, REQ-SRC-016, REQ-SRC-020, REQ-SRC-028 | REQ-ACC-142–143 require source editor reset, adoption and matcher migration tests. |

## Regional compatibility and plant measurements

| Requirements | Verification |
|---|---|
| REQ-API-039, REQ-DATA-027–029, REQ-MQTT-029 | API decoding and MQTT tests under REQ-ACC-106–110, 113–114 and 116 cover both inverter formats, source ownership, units, scale, filters and regional parity. |
| REQ-DATA-022–024, REQ-MQTT-021 | Plant aggregation and publication tests under REQ-ACC-111 cover native precedence, missing topology and attempt isolation. |
| REQ-RES-023, REQ-SRC-033, REQ-CARD-004–005 | Dashboard resolution and browser tests under REQ-ACC-067, 112–114 and 116 cover direct readings, direction safety, manual selection and fallback. |
| REQ-DASH-047 | Dashboard runtime tests under REQ-ACC-115 cover sanitized attribution and MQTT continuity. |

## Plant-detail collection

| Requirements | Required follow-up evidence and ownership |
|---|---|
| `REQ-API-038`; `REQ-MQTT-028`; `REQ-ACC-102`, `105` | API request and MQTT sync regression tests covering per-plant request profiles, endpoint attribution, collection failure, and independent topology failure. |
| `REQ-DATA-027`; `REQ-HA-023`; `REQ-ACC-103`–`104` | API decoding, cache isolation, normalization, filtering, and MQTT publication tests covering existing configuration, stable entity identity, scope, units, invalid values, and retained state. |

## Source verification and late-availability contract

Status: implemented, with Go, Node, shell, and pinned Home Assistant Core 2026.9.3 browser evidence. Full race validation remains subject to a working CGO compiler environment; no verification against the reporter's live hardware is claimed.

| Requirements | Required follow-up evidence and ownership |
|---|---|
| `REQ-SRC-001`, `008`, `019`, `028`–`030`; `REQ-ACC-060`–`063`, `069` | Source-mapping composition and browser transaction tests: separate selection origin, verification, and availability; honest recommendations; retained unsupported identities; automatic withholding, warned manual values, incompatibility, migration, and stale-save rejection. Owners: `cmd/dashboard_source_mapping.go`, shared daily resolution, bundled source card, corresponding Go/Node tests. |
| `REQ-RES-001`–`002`, `010`, `016`, `022`; `REQ-HA-020`; `REQ-ACC-064`–`065` | MQTT discovery identity through actual HA registry ID, complete template resolution, pruning, recommendations, and bindings; renamed/suffixed canonical PV, wrong-plant and registry conflicts, ambiguity, and preserved pinned/manual choices. Owners: dashboard resolver/composition, MQTT/HA model, and existing integration tests. |
| `REQ-DASH-002`, `011`, `013`, `021`, `027`–`028`, `032`, `039`–`040`; `REQ-ADDON-004`–`005`, `014`; `REQ-ACC-065`–`066` | Deterministic lifecycle and app integration tests: entity arrival after startup retries, fixed coalescing window, serialization, retry/reconnect bounds, missed-transition recovery, unchanged-config no-op, shutdown, disabled installation, no redundant API login, ownership and MQTT isolation. Owners: dashboard lifecycle, HA observation adapter, and app orchestration. |
| `REQ-CARD-004`–`005`, `008`–`012`, `021`; `REQ-ACC-061`–`063`, `067` | Browser/card and native-fallback tests: complete versus partial flow totals, verified direct fallback, real zero, sign compatibility, manual precedence, daily presentation across current/historical periods, warnings, and no recorder mutation. Existing battery status/route cases remain regression guards. |
| `REQ-MQTT-023`, `026`; `REQ-DASH-038`, `041`; `REQ-XCUT-023`; `REQ-ACC-068`, `070` | Correlated sync/reconciliation diagnostic tests: operation-stage evidence, discovery reuse, missing/failed observation, original point metadata, reasons, stable identity/time correlation, deterministic limits/omitted counts, and redaction. No claim of HA discovery or browser display from publication alone. |

Implementation owners are `cmd/dashboard_source_policy.go`, `cmd/dashboard_native_projection.go`, `cmd/dashboard_observer.go`, `cmd/dashboard_runtime.go`, `cmd/dashboard_source_capture.go`, the existing resolver/composition and bundled cards, and `cmdHassio/publication_receipt.go`. Their Go tests, the two Node suites, app startup tests, and `tools/ha-e2e/dashboard_resource_smoke.mjs` cover the scenarios below. User guidance is updated in `README.md` and `addon/gosungrow/DOCS.md`. Existing source-inventory patterns cover these surfaces. The change does not alter aggregation arithmetic, add energy formulas or diagnostic services, delete entities, repair recorder history, or assert verification against the reporter's live hardware.

| Behavioral test | Requirements and evidence |
|---|---|
| `cmd/dashboard_source_policy_test.go` | `REQ-SRC-028`–`031`; `REQ-CARD-005`, `021`; `REQ-ACC-060`–`063`, `072`–`073`: source verification, presentation decisions, and shared serialized policy |
| `cmd/dashboard_native_projection_test.go` | `REQ-SRC-032`; `REQ-DASH-027`, `042`; `REQ-CARD-021`; `REQ-ACC-074`–`075`: restorable native projections, ownership validation, preserved layout, and regenerated bindings |
| Observer tests and synthetic benchmarks | `REQ-DASH-048`–`053`, `REQ-XCUT-025`; `REQ-ACC-181`–`194`, `200`–`203`. Required coverage for indexed updates, eligibility equivalence, deadline handling, bounded refreshes, diagnostics and allocation comparisons |
| Observer and runtime integration tests | `REQ-DASH-039`–`040`, `048`–`052`; `REQ-ACC-066`, `195`–`199`, `204`. Required coverage for shared windows, pending work, recovery, cancellation and MQTT continuity |
| `cmd/dashboard_observer_test.go` | `REQ-DASH-039`–`040`; `REQ-ACC-065`–`066`: relevant Home Assistant events, dedicated observation, bounded reconnect, and cancellation |
| `cmd/dashboard_runtime_test.go` | `REQ-DASH-039`–`040`; `REQ-ADDON-014`; `REQ-ACC-065`–`066`, `071`: serialized reconciliation, coalescing, retries, shutdown, and disabled installation |

### Runtime handoff and serialized-policy completion

Status: implemented. CLI framework, startup-wrapper, composition, source transaction, and native fallback/promotion tests provide coverage for the approved settings and metadata boundaries.

| Requirements | Required follow-up evidence and ownership |
|---|---|
| `REQ-CLI-007`; `REQ-CFG-003`; `REQ-ADDON-002`, `014`; `REQ-ACC-071` | CLI/configuration and app integration tests for false defaults, flag/environment/persisted precedence, explicit true/false app handoff, malformed Boolean handling, disabled-plus-force behavior, independent manual installation, and MQTT tolerance of missing dashboard prerequisites. Owners: CLI/MQTT configuration, app startup, and corresponding tests/documentation. |
| `REQ-SRC-031`; `REQ-CARD-005`, `021`; `REQ-ACC-072`–`073` | Go composition and browser tests for the shared mapping/display policy shape, target and effective-entity agreement, live availability separation, absent/invalid metadata, direct-fallback verification, and atomic policy/binding updates on selection, reset, and recommendation adoption. Owners: source mapping/composition, bundled cards, and existing Go/Node/browser tests. |
| `REQ-DASH-027`, `032`, `042`; `REQ-ACC-074` | Native-fallback and promotion tests for non-rendered mapping retention, preserved defaults/pins/overrides, fresh re-verification, rebuilt candidate/binding paths, source-only structure normalization, unrelated layout protection, and no recorder changes or cross-target leakage. Owners: dashboard lifecycle/native conversion, source extraction, and existing lifecycle/browser tests. |

### Restorable native-card projection completion

Status: implemented. Go projection/ownership tests, Node source-transaction tests, and the pinned Home Assistant browser fixture cover withholding/restoration, preserved layout and series, regenerated bindings, and rejection of invalid ownership metadata.

| Requirements | Required follow-up evidence and ownership |
|---|---|
| `REQ-SRC-032`; `REQ-CARD-021`; `REQ-DASH-027`, `042`; `REQ-ACC-075` | Go projection/ownership tests and browser source-transaction tests for paired native template and relative-path metadata; tile and multi-series graph withholding/restoration; preserved unrelated series and layout; regenerated absolute bindings; atomic verified replacement; shared-entity metric isolation; invalid/stale/cross-target/multiply owned paths; failed-save preservation; template redaction and no hidden-card/helper-entity storage or recorder mutation. Owners: source-policy composition, native rendering, structure normalization, bundled source-save transaction, and existing Go/Node/pinned-browser fixtures. |

## Runtime ownership

| Requirements | Implementation |
|---|---|
| `REQ-PROD-*`, `REQ-CLI-*` | `main.go`, `cmd/commands.go`, `cmd/cmd_api.go`, `cmd/cmd_mqtt.go`, `cmd/cmd_ha.go` |
| `REQ-DOM-*` | `iSolarCloud/api/const.go`, `iSolarCloud/api/GoStruct/valueTypes/`, `iSolarCloud/plant_pv_power.go`, `cmd/dashboard_*` |
| `REQ-API-*` | `iSolarCloud/api/web.go`, `iSolarCloud/api/crypto.go`, `iSolarCloud/recovery.go`, `iSolarCloud/struct.go`, `iSolarCloud/data.go`, `iSolarCloud/highlevel_ps.go`, endpoint packages |
| `REQ-DATA-*` | `iSolarCloud/api/GoStruct/`, `iSolarCloud/api/struct_data.go`, endpoint `data.go` files, `iSolarCloud/AppService/queryDeviceList/data.go`, `iSolarCloud/plant_pv_power.go` |
| `REQ-MQTT-*` | `cmd/cmd_mqtt.go`, `cmd/sungrow_device_preferences.go`, `cmdHassio/` |
| `REQ-HA-*` | `cmdHassio/config.go`, `struct.go`, `struct_entity.go`, `sensors.go`, `binary_sensor.go`, `select.go`, `options.go`, `funcs.go` |
| `REQ-DASH-*` | `cmd/cmd_ha_install_dashboard.go`, `cmd/dashboard_capability_pruner.go`, `cmd/dashboard_i18n.go`, `cmd/dashboard_ha_locale.go`, dashboard YAML/locales |
| `REQ-RES-*` | `cmd/dashboard_entity_resolver.go`, `cmd/dashboard_semantic_matcher.go`, `cmd/sungrow_device_preferences.go` |
| `REQ-SRC-*` | `cmd/dashboard_source_mapping.go`, bundled card JavaScript |
| `REQ-CARD-*` | `addon/gosungrow/assets/gosungrow-energy-flow-card-v2.js`, dashboard YAML |
| `REQ-ADDON-*` | `addon/gosungrow/config.yaml`, `addon/gosungrow/run.sh` |
| `REQ-XCUT-*` | recovery/client/file code across `iSolarCloud/`, `cmd/`, `cmdHassio/`, and `run.sh` |
| `REQ-REL-*` | `go.mod`, `defaults/const.go`, `repository.yaml`, Dockerfile, app manifest, `.github/workflows/homeassistant-app.yml` |
| `REQ-GOV-*` | `AGENTS.md`, `specs/`, `scripts/check_specs.py`, CI |
| `REQ-COMP-*` | `specs/completeness.md`, `specs/source-inventory.md`, `scripts/check_specs.py`, contributor review |
| `REQ-CFG-*` | CLI framework bindings, `iSolarCloud/api/web.go`, `cmd/cmd_ha_install_dashboard.go`, `addon/gosungrow/run.sh`, Dockerfile |

## Canonical daily dashboard resolution

`cmd/dashboard_daily_resolution.go` carries one canonical daily result through template composition, saved-source preservation, capability pruning, source mapping, and final diagnostics. `cmd/dashboard_entity_resolver.go`, `cmd/dashboard_semantic_matcher.go`, `cmd/dashboard_capability_pruner.go`, `cmd/dashboard_source_mapping.go`, and `cmd/cmd_ha_install_dashboard.go` derive `REQ-RES-001`, `004`, `010`, `015`, `021`–`022`; `REQ-SRC-001`, `005`–`007`, `019`, `027`; and `REQ-DASH-011`, `013`, `038`. The bundled source card verifies matcher-version equality before saving.

| Verification | Requirements and evidence |
|---|---|
| `cmd/dashboard_daily_resolution_test.go` | `REQ-ACC-052`–`057`: real API decoding and MQTT discovery/state identities through the complete dashboard template; renamed/native daily sources, zero, unsafe lifetime/export fallback, partial/absent registry, invalid/stale/ambiguous sources, saved missing/stale selections, separate bindings, and bounded final diagnostics |
| `cmd/dashboard_entity_resolver_test.go`, `cmd/dashboard_semantic_matcher_test.go`, `cmd/dashboard_capability_pruner_test.go`, `cmd/dashboard_source_mapping_test.go` | Canonical eligibility, trusted identity, daily period, scope/confidence, pruning, source recommendations, and compatibility under the updated requirements |
| `tools/preview/gosungrow-source-mapping-card.test.cjs` | `REQ-SRC-019`, `REQ-ACC-056`: matching-version recommendation adoption and selection/reset rejection when the fresh matcher version differs |

User guidance is in `README.md` and `addon/gosungrow/DOCS.md`; release changes are recorded under 3.3.7 in `CHANGELOG.md`. These synthetic cases do not claim verification of a reporter's live hardware. Existing source-inventory patterns classify both new Go artifacts.

## Reliable plant PV aggregation

The approved contract and producer-coverage amendment are derived into normalization, independent discovery, topology validation, plant-scoped aggregation, MQTT publication diagnostics, and dashboard resolution. Specifications remain the behavioral authority. Synthetic API fixtures provide regression evidence; they do not claim verification against the reporter's live plant.

The artifacts below cover `REQ-DOM-005`, `017`; `REQ-DATA-011`, `022`–`026`; `REQ-API-031`–`032`; `REQ-MQTT-021`, `023`–`024`; `REQ-RES-007`, `019`–`020`; and `REQ-ACC-032`, `039`–`045`. User-facing behavior and diagnostic guidance are documented in `README.md` and `addon/gosungrow/DOCS.md`.

| Verification | Evidence |
|---|---|
| API decoding and normalization integration | `iSolarCloud/plant_pv_power_integration_test.go`: own device values, raw/copy provenance, native precedence, alias/conflict safety, null/invalid/zero handling, complete AC/DC coverage, and row-count independence |
| Discovery and topology integration | `iSolarCloud/plant_inventory_test.go`, `iSolarCloud/highlevel_ps_test.go`, and the decoded aggregation tests: independent metadata, intermediate nodes, missing children, cycles, and plant-local UUIDs |
| MQTT publication integration | `cmd/cmd_mqtt_plant_pv_test.go`: actual retained discovery/state serialization with transport completion/failure, filters, retry, retained-state preservation, independent rediscovery, and sorted/bounded safe diagnostics |
| Dashboard composition and compatibility | Decoded MQTT-to-dashboard template/mapping test, type-55 context and nine-producer counts, grid/phase rejection, and the existing pinned/manual upgrade and compatibility tests |

## Runtime session recovery

The issue #26 requirements are derived into isolated authentication candidates, persistence before session promotion, a retained successful gateway/app-key anchor, operation-error retirement, and separate authentication and device-rediscovery obligations. Both MQTT modes use the same bounded sync cycle; cron mode serializes normal triggers and Docker-DNS deadlines and propagates fatal cycle errors. Synthetic HTTP and MQTT fixtures provide regression evidence without using a live account or the user's token store. User guidance is in `README.md` and `addon/gosungrow/DOCS.md`.

| Test artifact | Governing requirements | Evidence |
|---|---|---|
| `cmd/cmd_api_test.go` | `REQ-API-004`, `033`–`034`; `REQ-CLI-006`; `REQ-ACC-047`, `050` | Configuration persistence before promotion, restoration on write failure, unchanged-token write suppression, and reuse of the winning gateway |
| `iSolarCloud/recovery_test.go` | `REQ-API-007`, `033`–`034`; `REQ-XCUT-003`, `022`; `REQ-ACC-046`–`047`, `050`–`051` | Repeated fresh authentication, retained session/token on failed candidates, cache bypass, persistence failure, pending-auth collection guard, runtime ordering, and first-candidate DNS stop |
| `iSolarCloud/AppService/login/auth_test.go` | `REQ-API-004`–`006`, `033`; `REQ-ACC-047`, `050` | Isolated token paths, missing/corrupt token recovery, forced network authentication, deferred token/login-cache writes, and token-file replacement failure |
| `cmd/cmd_mqtt_test.go` | `REQ-API-028`, `031`–`034`; `REQ-MQTT-014`–`016`, `022`, `025`; `REQ-XCUT-003`, `022`; `REQ-ACC-046`–`051` | Actual HTTP and retained MQTT publication across failed/healthy cycles, DNS request counts and delays, bounded login/collection/endpoint replay, device/metadata retry without redundant login, nonfatal topology refresh, fatal phase propagation, and cron/DNS serialization |

Client ownership is `iSolarCloud/struct.go`, `recovery.go`, `data.go`, `api/web.go`, and `AppService/login/{auth,struct}.go`; orchestration ownership is `cmd/cmd_api.go` and `cmd/cmd_mqtt.go`. No new configuration or persisted recovery-state format is introduced. Bootstrap ordering, wire protocol, entity identity, opaque IDs, dashboard behavior, startup retry limits, and release metadata retain their existing contracts. Validation results are reported separately for the current working tree.

## iSolarCloud HTTP 403 diagnostics

| Verification | Governing requirements |
|---|---|
| Transport and session-origin check in `iSolarCloud/api/web_request_metadata_test.go` and `iSolarCloud/recovery_test.go` | `REQ-API-035`; `REQ-XCUT-024`; `REQ-ACC-087`. Request identity, gateway, session origin including a denied candidate before activation, one record per response, and redaction. |
| Startup and live sync checks in `cmd/cmd_mqtt_test.go` | `REQ-API-035`; `REQ-XCUT-024`; `REQ-ACC-085`–`088`. Phase attribution, logical and wire endpoint identity, successful publication, and bounded recovery. |
| App wrapper checks in `addon/gosungrow/recovery_policy_test.sh` and `addon/gosungrow/configuration_test.sh` | `REQ-API-035`; `REQ-XCUT-024`; `REQ-ACC-088`. Non-recoverable stop and dashboard failure tolerance. |

## MQTT fallback after plant-tree denial

| Verification | Governing requirements |
|---|---|
| Plant-scoped API discovery and transport checks in `iSolarCloud/highlevel_ps_test.go` and `iSolarCloud/api/web_request_metadata_test.go` | `REQ-API-023`, `031`–`032`, `035`–`036`; `REQ-ACC-085`, `089`–`092`. Exact endpoint and status, per-plant request counts, composite plant identity, successful empty trees, and existing failure classification. |
| MQTT startup, rediscovery, and publication checks in `cmd/cmd_mqtt_test.go` and `cmd/cmd_mqtt_plant_pv_test.go` | `REQ-MQTT-004`–`005`, `012`, `016`, `021`–`022`, `025`, `027`; `REQ-HA-016`; `REQ-ACC-089`–`092`. Initial and scheduled publication, active inventory, decoded schema counts and recognized units, preservation of retained messages for points with unverifiable units, healthy-plant metadata, PV suppression and native publication, and later recovery. |
| App wrapper regression checks in `addon/gosungrow/configuration_test.sh` and `addon/gosungrow/recovery_policy_test.sh` | `REQ-API-035`; `REQ-MQTT-027`; `REQ-ACC-088`, `092`. Existing dashboard failure tolerance and terminal handling of other denials. |
| Affected Home Assistant installation release check (planned) | `REQ-REL-014`; `REQ-ACC-093`. Cold add-on startup and scheduled sync publish fresh MQTT-backed values while the tree is denied. |

## Dashboard target fallback after plant-tree denial

| Verification | Governing requirements |
|---|---|
| `cmd/dashboard_target_discovery_test.go`, `iSolarCloud/AppService/getDeviceList/data_test.go` | `REQ-API-037`; `REQ-ACC-095`, `101`. Endpoint and HTTP status gating, per-plant scope and request counts, device-type wire-value validation for live, cached, and reused inventory, and opaque identities. |
| `cmd/dashboard_target_discovery_test.go`, `cmd/dashboard_runtime_test.go`, `cmd/cmd_mqtt_test.go` | `REQ-DASH-002`, `023`, `043`–`046`; `REQ-ACC-094`–`097`, `100`–`101`. Target coverage and selection, preserved views, restart and recovery, zero writes on conflict or invalid inventory, safe diagnostics, and MQTT continuity. |
| `cmd/dashboard_source_mapping_test.go` | `REQ-SRC-001`; `REQ-ACC-099`. Released mapping identity across enhanced and native projections, fallback, restart, and tree recovery, with pinned defaults and accepted overrides preserved. |
| `tools/ha-e2e/dashboard_resource_smoke.mjs`, `TestDashboardFallbackHomeAssistantFixture` | `REQ-DASH-043`; `REQ-ACC-094`. Fresh verified dashboard installation and browser verification against pinned Home Assistant Core under an injected HTTP 403. |
| Affected Home Assistant installation release check (planned) | `REQ-REL-015`; `REQ-ACC-098`. Fresh verified dashboard installation and browser evidence under tree denial. |

## Behavioral tests

| Live verification | Requirements and evidence |
|---|---|
| `cmd/dashboard_live_test.go` | REQ-LIVE-006–010, REQ-LIVE-037–042, REQ-LIVE-050–051, REQ-LIVE-057–060, REQ-DASH-054. Shared demand, pause, retry, temporary metrics and managed configuration. |
| `cmd/dashboard_live_e2e_test.go` | REQ-LIVE-043–048, REQ-ACC-250. Admin MQTT round trip in the isolated Home Assistant fixture. |
| `cmdHassio/dashboard_live_test.go` | REQ-LIVE-045. Demand validation. |
| `iSolarCloud/live_test.go` | REQ-API-040–044, REQ-LIVE-014–020, REQ-LIVE-023–024, REQ-LIVE-030–036. Synthetic cloud, required flags and diagnostic-only switches (REQ-ACC-222–224), lease and redacted subscription diagnostics (REQ-XCUT-026, REQ-ACC-266), broker, framing and identity fixtures. |

Artifact ownership identifies executable evidence; validation results must be reported separately for each working tree.

| Test artifact | Governing requirements |
|---|---|
| `cmd/cmd_api_test.go` | `REQ-API-002`, `007`–`009`; `REQ-XCUT-002`–`004`; `REQ-CFG-001` |
| `cmd/failure_class_test.go` | `REQ-ADDON-008`–`012`; `REQ-XCUT-019`, `021`; `REQ-ACC-028`, `038` |
| `iSolarCloud/recovery_test.go` | `REQ-API-007`–`009`, `028`–`029`; `REQ-XCUT-002`–`004`, `017`, `019`; `REQ-ACC-002`, `029` |
| `iSolarCloud/highlevel_ps_test.go` | `REQ-API-022`–`024`, `031`–`032`; `REQ-ACC-032`, `044` |
| `iSolarCloud/api/web_timeout_test.go` | `REQ-API-001`, `016`; `REQ-ACC-003` |
| `iSolarCloud/api/web_request_metadata_test.go` | `REQ-API-012`, `014`; `REQ-CFG-004`; `REQ-ACC-025` |
| `iSolarCloud/api/struct_request_test.go` | `REQ-API-006`; `REQ-XCUT-009`–`010`; `REQ-ACC-004` |
| `iSolarCloud/AppService/login/auth_test.go` | `REQ-API-004`–`006`; `REQ-ACC-001` |
| `iSolarCloud/AppService/getPsList/funcs_test.go` | `REQ-DOM-002`–`003`; `REQ-API-022` |
| `iSolarCloud/AppService/getDeviceList/data_test.go` | `REQ-DOM-002`–`003`, `005`; `REQ-API-032` |
| `iSolarCloud/AppService/queryDeviceRealTimeDataByPsKeys/data_test.go` | `REQ-API-021`; `REQ-DOM-002`–`003` |
| `iSolarCloud/AppService/queryDeviceList/data_test.go` | `REQ-DATA-011`–`017`, `025`; `REQ-ACC-007`, `039`–`041` |
| `iSolarCloud/plant_pv_power_test.go` | `REQ-DOM-013`, `016`–`017`; `REQ-DATA-021`–`024`; `REQ-ACC-031` |
| `iSolarCloud/plant_pv_power_integration_test.go` | `REQ-DATA-011`, `021`–`026`; `REQ-API-031`–`032`; `REQ-ACC-039`–`041`, `044`–`045` |
| `iSolarCloud/plant_inventory_test.go` | `REQ-DOM-005`; `REQ-API-032`; `REQ-DATA-023`–`024`; `REQ-ACC-041` |
| `cmd/cmd_mqtt_plant_pv_test.go` | `REQ-MQTT-013`, `021`–`024`; `REQ-HA-020`; `REQ-API-032`; `REQ-RES-007`, `019`–`020`; `REQ-ACC-032`, `039`, `041`–`045` |
| `iSolarCloud/AppService/getPsDetail/timezone_test.go` | `REQ-DATA-007`; `REQ-ACC-008` |
| `iSolarCloud/api/GoStruct/valueTypes/integers_test.go` | `REQ-DATA-001`–`003`; `REQ-ACC-005` |
| `iSolarCloud/api/GoStruct/valueTypes/psid_test.go` | `REQ-DOM-002`–`003`; `REQ-ACC-005` |
| `iSolarCloud/api/GoStruct/valueTypes/uuid_test.go` | `REQ-DATA-001`–`003` |
| `iSolarCloud/api/GoStruct/valueTypes/uv_test.go` | `REQ-DATA-004`–`006`, `011`, `025`; `REQ-HA-012`; `REQ-ACC-006` |
| `iSolarCloud/api/GoStruct/valueTypes/float_test.go` | `REQ-DATA-002`; `REQ-ACC-041`; JSON parser fuzzing |
| `iSolarCloud/api/GoStruct/output/file_test.go` | `REQ-XCUT-005`–`007` |
| `cmdHassio/options_test.go` | `REQ-MQTT-019`–`020` |
| `cmdHassio/options_test.go` (discovery serialization) | `REQ-MQTT-004`, `020`; `REQ-HA-017`, `022`; `REQ-ACC-077`. Five startup payloads, stable IDs and topics, retained discovery, and shared device fields |
| `cmd/cmd_mqtt_options_e2e_test.go`, `tools/ha-e2e/mqtt_options_smoke.sh` | `REQ-HA-022`; `REQ-ACC-077`–`079`. Pinned Home Assistant Core and Mosquitto verify fresh registration and command/state round trip, retained discovery replacement, and registry identity preservation |
| `cmdHassio/struct_entity_test.go` | `REQ-HA-008`–`014`, `019`–`020`; `REQ-ACC-011`, `030`, `042` |
| `cmd/cmd_mqtt_test.go` | `REQ-MQTT-005`–`024`; `REQ-DATA-018`–`026`; `REQ-API-032`; `REQ-ACC-009`–`010`, `032`, `039`–`044`, `011`, `076`; `REQ-HA-013`, `021` (temperature discovery and state publication, retained discovery refresh, and text readings with irradiance units) |
| `cmd/cmd_ha_install_dashboard_test.go` | `REQ-DASH-001`–`037`; `REQ-RES-019`; `REQ-REL-004`, `012`–`013`; `REQ-XCUT-021`; `REQ-ACC-012`, `018`–`019`, `033`–`035`, `037`–`038`, `042`. Covers fresh registration and replacement with the YAML-only reload action advertised. `TestFallbackDashboardJSONRoundTrip` checks hash stability for empty bindings after JSON serialization (REQ-DASH-024, REQ-DASH-031). |
| `cmd/dashboard_test_helpers_test.go` | shared fixtures for `REQ-DASH-*`, `REQ-RES-*`, and `REQ-SRC-*` tests |
| `cmd/dashboard_entity_resolver_test.go` | `REQ-RES-001`–`009`, `016`–`020`; `REQ-DOM-005`, `017`; `REQ-ACC-013`, `031`, `042` |
| `cmd/dashboard_semantic_matcher_test.go` | `REQ-RES-007`, `010`–`015`, `019`–`020`, `025`; `REQ-DOM-005`; `REQ-ACC-013`, `042` |
| `cmd/dashboard_capability_pruner_test.go` | `REQ-DASH-011`–`013`; `REQ-ACC-014` |
| `cmd/dashboard_source_mapping_test.go` | `REQ-SRC-001`–`016`, `026`, `REQ-DASH-027`; `REQ-ACC-015`–`017`, `019`, `031`, `042` |
| `cmd/dashboard_i18n_test.go` | `REQ-DASH-010`, `014`–`016`; `REQ-CARD-020`, `026`, `028`; `REQ-ACC-018`, `059`, `275`–`276`. Chart colors, generated charging and grid status labels in all four locales and English fallback |
| `tools/preview/gosungrow-source-mapping-card.test.cjs` | `REQ-SRC-017`–`025`; `REQ-CARD-001`–`002` |
| `tools/test_energy_summary_card.mjs` | `REQ-CARD-003`–`020`, `026`–`029`; `REQ-ACC-020`–`022`, `058`–`059`, `272`–`275`: layout, route labels, ring shares, grid and battery direction, manual values, unavailable inputs, transitions, localization, and accessible identity |
| Live Flow battery layout review (wide and compact) | `REQ-CARD-019`; `REQ-ACC-058`–`059`: browser review of name, power, direction status, SOC, and active route labels without overlap, including all supported locales. The pinned browser smoke checks charging labels and English fallback in both layouts |
| `tools/ha-e2e/dashboard_resource_smoke.mjs`, `tools/ha-e2e/local_route_bootstrap.mjs`, `tools/ha-e2e/local_route_bootstrap.sh` | `REQ-CARD-018`; `REQ-DASH-033`, `037`; `REQ-REL-011`, `013`; `REQ-ACC-033`, `036`, `038`. Chromium verifies that storage registration and read-back load the module without a YAML reload. |
| `addon/gosungrow/recovery_policy_test.sh` | `REQ-ADDON-008`–`012`; `REQ-XCUT-019`, `021`; `REQ-ACC-028`, `038` |
| `addon/gosungrow/configuration_test.sh` | `REQ-ADDON-001`–`002`, `013`, `015`–`016`; `REQ-CFG-003`; `REQ-PROD-004`; `REQ-XCUT-004`, `009`, `017`; `REQ-ACC-023`, `080`–`083` |
| Home Assistant OS MQTT cold-boot check | `REQ-ADDON-015`–`016`; `REQ-ACC-084`. Real Supervisor registration and first retained publication during the original app invocation |

## Non-test verification

The issue #15 battery layout review exercised 48 combinations: wide/compact layouts, four supported locales, and discharge, charge, idle, balanced, unavailable, and manual-source states. Browser bounding-box checks found no overlap or clipping of the battery power, caption, or direction status. Wide discharge and compact charge screenshots were visually reviewed; generated screenshots remain under ignored `tools/preview/screenshots/issue-15/`. These synthetic checks do not claim verification against the reporter's live hardware. Current working-tree validation results are reported separately.

| Verification | Requirements |
|---|---|
| `python scripts/check_specs.py` | `REQ-GOV-003`, `006`, `010`; `REQ-REL-006`, `009` |
| `go test ./...` plus the reviewed Go diff | `REQ-PROD-*`, `REQ-DOM-*`, `REQ-API-*`, `REQ-DATA-*`, `REQ-MQTT-*`, `REQ-HA-*`, `REQ-DASH-*`, `REQ-RES-*`, `REQ-SRC-*`, `REQ-CARD-*`, `REQ-CLI-*`, `REQ-XCUT-*`, and their `REQ-ACC-*` scenarios |
| Both Node.js test files above | `REQ-SRC-017`–`025`, `REQ-CARD-*`, frontend acceptance requirements |
| `bash -n addon/gosungrow/run.sh` | `REQ-ADDON-*` |
| Docker smoke build, app-manifest review, and pinned Core lifecycle test | `REQ-REL-002`–`004`, `006`, `012`–`013` |
| source/configuration inventory checks in `scripts/check_specs.py` | `REQ-COMP-005`–`009`, `REQ-CFG-004`, `REQ-ACC-027` |
| Approved change review on `develop` and drift checks | `REQ-GOV-004`, `011`–`012` and `REQ-ACC-026` |
| Development workflow checks (planned) | `REQ-REL-005`–`009`, `011`–`013`, `017`–`018`, `023` and `REQ-ACC-144`–`148`, `154`–`155`, `159` |
| Concurrent publication, partial retry and stable promotion checks (planned) | `REQ-REL-007`, `010`, `016`–`023` and `REQ-ACC-144`, `149`–`153`, `156`–`159`, `162` |
| GitHub run and GHCR metadata verification without retained artifacts, service failures and promotion by resolved digest (planned) | `REQ-REL-010`, `017`, `019`–`020` and `REQ-ACC-150`–`151`, `156`, `160`–`161`, `163` |
| Local version transitions and parsing tests (planned) | `REQ-REL-005`, `021`, `024`–`028` and `REQ-ACC-164`–`171`, `179`–`180` |
| Development publication and final-version promotion checks (planned) | `REQ-REL-005`, `007`, `019`, `021`, `026` and `REQ-ACC-145`, `149`, `159`, `172`–`173` |
| Home Assistant Supervisor update verification (planned) | `REQ-REL-028` and `REQ-ACC-174`–`176` |
| Assistant-managed publication review (planned) | `REQ-GOV-014`, `REQ-REL-024` and `REQ-ACC-177`–`178` |
| reviewed implementation diff | requirements without a narrower automated artifact; `REQ-COMP-001`–`004`, `007`–`010` |

## Dashboard-only live measurements (LIVE-DATA-02)

Status: approved specification scope. Verification below is planned, not evidence of a deployed HA channel. Verify admin delivery, non-admin fallback, topic ACLs and Recorder on develop. Include managed live_data opt-in, SOC mapping and standard routes in flow-card tests.

| Requirements | Derived owners and verification |
|---|---|
| REQ-PROD-011, REQ-CFG-007, REQ-CLI-008, REQ-ADDON-017, REQ-DASH-054, REQ-LIVE-001–010 | App options and wrapper, CLI lifecycle, managed dashboard and flow card. Shell, Go and browser tests for defaults, visibility, shared leases and target isolation under REQ-ACC-205–220. |
| REQ-API-040–044, REQ-LIVE-011–022, REQ-LIVE-030–036, REQ-DOM-018, REQ-DATA-030–032 | iSolarCloud transport and normalization. Go tests with synthetic endpoint, TLS, RSA and measurement fixtures under REQ-ACC-221–230 and REQ-ACC-246–247. |
| REQ-LIVE-023–029, REQ-LIVE-037–042, REQ-LIVE-050–056, REQ-XCUT-026 | Session and runtime coordination. Simulated-time Go tests for renewal, loss, recovery, cancellation and redaction under REQ-ACC-231–240. |
| REQ-LIVE-043–049, REQ-LIVE-060–061, REQ-MQTT-030, REQ-HA-024 | Local MQTT and dashboard transport. Broker tests and HA browser/Recorder checks under REQ-ACC-216, REQ-ACC-220 and REQ-ACC-241–244, REQ-ACC-250. Verify the demand event exception, measurement isolation, restart and Recorder configuration independence under REQ-ACC-255–258. |
| REQ-CARD-022–025, REQ-RES-024, REQ-SRC-034, REQ-LIVE-057–060 | Atomic live diagram, home and routes (REQ-DATA-031, REQ-LIVE-038, REQ-LIVE-046, REQ-ACC-246–248) in dashboard_live_session.go and the flow card, covered by dashboard_live_test.go and browser/card tests. REQ-DATA-032 and REQ-ACC-247 coverage and diagnostics in iSolarCloud/live_test.go and cmd/dashboard_live_test.go. Go, Node, simulated-time and browser tests under REQ-ACC-245–254. |
| REQ-LIVE-012–017, REQ-LIVE-019, REQ-LIVE-054, REQ-API-042, REQ-API-044, REQ-XCUT-026 | Regional session reuse, broker selection and diagnostics in iSolarCloud and the dashboard live runtime. Synthetic API, transport, recovery and redaction tests under REQ-ACC-221, REQ-ACC-225 and REQ-ACC-259–266. |

REQ-ACC-267, REQ-ACC-268 and REQ-ACC-269 cover REQ-CARD-022, REQ-CARD-003, REQ-CARD-006, REQ-CARD-007, REQ-CARD-024 and REQ-DASH-010 via tools/test_energy_summary_card.mjs and manual responsive Home Assistant verification.

REQ-CARD-026, REQ-CARD-027, REQ-CARD-028 and REQ-CARD-029: the flow card in `addon/gosungrow/assets/gosungrow-energy-flow-card-v2.js` and chart colors in `addon/gosungrow/assets/home-assistant-sungrow-flow.yaml`. REQ-ACC-272 and REQ-ACC-273 also require the browser check in `tools/ha-e2e/dashboard_resource_smoke.mjs` and responsive review with the dashboard preview.

REQ-LIVE-062, REQ-API-040 and REQ-ACC-270: `iSolarCloud/live_activation.go`, `iSolarCloud/live_api.go`, `iSolarCloud/api/live.go`, `iSolarCloud/api/web.go` and `cmd/dashboard_live_session.go`, covered by `iSolarCloud/live_test.go` and `cmd/dashboard_live_test.go`.

REQ-LIVE-063, REQ-API-045 and REQ-ACC-271: `iSolarCloud/live_snapshot.go`, `iSolarCloud/live_api.go`, `iSolarCloud/live_activation.go`, `iSolarCloud/live_measurements.go` and `cmd/dashboard_live_session.go`, covered by `iSolarCloud/live_test.go` and `cmd/dashboard_live_test.go`.

REQ-LIVE-064, REQ-LIVE-046 and REQ-ACC-277: `cmd/dashboard_live_session.go` and the flow card in `addon/gosungrow/assets/gosungrow-energy-flow-card-v2.js`, covered by `cmd/dashboard_live_test.go` and `tools/test_energy_summary_card.mjs`.

REQ-DATA-033, REQ-DATA-031, REQ-ACC-278 and REQ-ACC-309: `iSolarCloud/AppService/queryDeviceList/data.go` and `cmd/dashboard_live_session.go`, covered by `iSolarCloud/AppService/queryDeviceList/data_test.go` and `cmd/dashboard_live_test.go`.

REQ-CARD-008, REQ-CARD-030, REQ-CARD-031, REQ-CARD-032, REQ-CARD-033, REQ-ACC-279, REQ-ACC-280, REQ-ACC-281 and REQ-ACC-283: `addon/gosungrow/assets/gosungrow-energy-flow-card-v2.js` and `addon/gosungrow/assets/home-assistant-sungrow-flow.yaml`, covered by `tools/test_energy_summary_card.mjs`, `tools/ha-e2e/dashboard_resource_smoke.mjs` and responsive review with the dashboard preview. Withholding and native fallback in `cmd/dashboard_native_projection.go` and `cmd/dashboard_asset_lifecycle.go` are covered by their Go tests.

REQ-DASH-015, REQ-DASH-016 and REQ-ACC-282: `cmd/dashboard_ha_locale.go`, `cmd/dashboard_i18n.go` and `cmd/dashboard_source_policy.go`, covered by `cmd/dashboard_i18n_test.go`.

REQ-CARD-010, REQ-ACC-284, REQ-ACC-285 and REQ-ACC-286: `addon/gosungrow/assets/gosungrow-energy-flow-card-v2.js`, covered by `tools/test_energy_summary_card.mjs` and responsive review.

REQ-DASH-055 and REQ-ACC-287: `cmd/dashboard_i18n.go`, `cmd/dashboard_target_discovery.go` and `addon/gosungrow/assets/dashboard-locales/`, covered by `cmd/dashboard_i18n_test.go`.

REQ-CARD-034, REQ-LIVE-040 and REQ-ACC-288 to REQ-ACC-290: `addon/gosungrow/assets/gosungrow-energy-flow-card-v2.js` and `cmd/dashboard_live_session.go`, covered by `tools/test_energy_summary_card.mjs` and `cmd/dashboard_live_test.go`.

REQ-CARD-035 to REQ-CARD-037 and REQ-ACC-291 to REQ-ACC-293: `addon/gosungrow/assets/gosungrow-energy-flow-card-v2.js`, covered by `tools/test_energy_summary_card.mjs` and responsive review.

REQ-CARD-038 to REQ-CARD-041, REQ-SRC-035, REQ-ACC-294 to REQ-ACC-298, REQ-ACC-300 and REQ-ACC-305: `addon/gosungrow/assets/gosungrow-energy-flow-card-v2.js`, covered by `tools/test_energy_summary_card.mjs`, `tools/preview/gosungrow-source-mapping-card.test.cjs` and responsive review.

REQ-DASH-008, REQ-DASH-010, REQ-DASH-016, REQ-DASH-032 and REQ-ACC-299: `addon/gosungrow/assets/home-assistant-sungrow-flow.yaml`, `cmd/dashboard_i18n.go`, `cmd/dashboard_pages.go` and `cmd/dashboard_asset_lifecycle.go`, covered by `cmd/dashboard_pages_test.go` and `cmd/dashboard_i18n_test.go`.

REQ-CARD-009, REQ-CARD-010, REQ-CARD-012, REQ-ACC-284 and REQ-ACC-301 to REQ-ACC-303: `addon/gosungrow/assets/gosungrow-energy-flow-card-v2.js` and `addon/gosungrow/assets/home-assistant-sungrow-flow.yaml`, covered by `tools/test_energy_summary_card.mjs` and responsive review.

REQ-MQTT-031, REQ-HA-004 and REQ-ACC-304: `cmd/cmd_mqtt.go` and `cmdHassio/sensors.go`, covered by `cmdHassio/sensors_expiry_test.go` and `cmd/mqtt_expiry_test.go`.

REQ-RES-011 to REQ-RES-013, REQ-RES-025, REQ-SRC-001, REQ-SRC-007, REQ-ACC-306 and REQ-ACC-307: `cmd/dashboard_semantic_matcher.go` and `cmd/dashboard_daily_resolution.go`, covered by `cmd/dashboard_semantic_matcher_test.go` and `cmd/dashboard_daily_resolution_test.go`.

REQ-DASH-035, REQ-DASH-036, REQ-ACC-037 and REQ-ACC-308: `cmd/dashboard_asset_lifecycle.go`, covered by `cmd/cmd_ha_install_dashboard_test.go`.
