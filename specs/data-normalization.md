# Data normalization and virtual points

Status: Normative  
Scope: Typed JSON values, reflection-to-point conversion, metadata, formulas, and filtering

## Typed values

- **REQ-DATA-001** — Strings are trimmed for emptiness checks. `""`, `--`, and case-insensitive `null` are empty scalar placeholders.
- **REQ-DATA-002** — Integers, counts, UUIDs, and plant identifiers MUST accept compatible JSON strings or numbers. Invalid/null placeholders MUST produce an invalid value without inventing zero; malformed non-placeholder data MAY report a conversion error.
- **REQ-DATA-003** — Unit-value objects accept string, integer, float, or boolean `value` with a `unit`, retain a typed representation, original printable value, validity, device identity, and conversion error state.
- **REQ-DATA-004** — Float values in `W`, `Wh`, `Wp`, or `g` MUST normalize by division by 1000 to `kW`, `kWh`, `kWp`, or `kg`. Lowercase `w` normalizes to `W`. Non-numeric strings remain unchanged and invalid.
- **REQ-DATA-005** — Reactive power spellings `var`, `Var`, `VAr`, `VAR` map 1:1 to `var`; `kvar` variants multiply by 1,000; `Mvar` variants multiply by 1,000,000; lowercase-prefix `mvar` variants divide by 1,000. Prefix case is significant. The final unit MUST be `var` and normalization MUST be idempotent.
- **REQ-DATA-006** — Unit categories include energy, power, reactive power, currency, weight, voltage, current, frequency, resistance, percent, temperature, and duration/date-time. Unknown units remain unclassified rather than guessed.
- **REQ-DATA-007** — Plant timestamps without offsets MUST preserve their wall-clock fields and receive the plant timezone offset. Known IANA timezone is preferred; a valid fixed Sungrow timezone offset is the fallback. Invalid timezone metadata MUST leave the original value unchanged.

## Point construction

- **REQ-DATA-008** — Structured API responses MUST recursively become data entries using JSON names plus point metadata: explicit/derived ID, parent/device, name, unit, update frequency, timestamp, icon, alias/virtual flags, and validity.
- **REQ-DATA-009** — `PointIgnore` fields and invalid aggregate children MUST not be published as standalone points. Arrays marked flatten MUST become one value; data-table fields retain row structure for human output.
- **REQ-DATA-010** — Update frequencies are exactly `instant`, `5mins`, `15mins`, `30mins`, `boot`, `daily`, `monthly`, `yearly`, and `total`.
- **REQ-DATA-011** — Each device's query-device point rows MUST be copied into `virtual.<ps_key>`, falling back to `virtual.<ps_id>` only when the key is absent. Copies MUST retain that device's own source point ID, name, value, unit, timestamp, group, and validity. Identically named points from different devices MUST NOT share or overwrite source values. Copying MUST preserve provenance under `REQ-DATA-025`.
- **REQ-DATA-012** — Device-target virtual builders run only for Energy Storage System devices (`device_type=14`). Canonical plant `pv_power` aggregation is a separate per-plant virtual operation permitted for every plant with a usable `ps_id`. A missing source point MUST skip only dependent virtual points and MUST NOT panic or create a zero-valued substitute.
- **REQ-DATA-013** — An `*_active` virtual is a Boolean created from its source point: `true` exactly when the source's first value is nonzero, otherwise `false`; its unit becomes `--` and value type becomes `Bool`. Copied non-active source values retain their source semantics.

## Virtual power formulas

All formulas use values in compatible normalized units.

| Virtual point | Definition | Frequency |
|---|---|---|
| `battery_charge_power` | copy `p13126` | 5 min |
| `battery_discharge_power` | copy `p13150` | 5 min |
| `battery_power` | `signed(discharge p13150, charge p13126)` | 5 min |
| `battery_power_active` | active/state form of `battery_power` | 5 min |
| `battery_to_load_power` | copy discharge `p13150` | 5 min |
| `battery_to_load_power_active` | active/state form | 5 min |
| `battery_to_grid_power_active` | explicit `0` placeholder derived from discharge metadata | 5 min |
| `pv_power` | copy `p13003` | source/instant |
| `pv_power_active` | active/state form | source/instant |
| `pv_to_grid_power` | copy `p13121` | source/instant |
| `pv_to_grid_power_active` | active/state form | source/instant |
| `pv_to_battery_power` | solar share of charging under `REQ-DATA-033` | source/instant |
| `pv_to_battery_power_active` | active/state form | source/instant |
| `pv_to_load_power` | solar remainder under `REQ-DATA-033`, precision 3 | source/instant |
| `pv_to_load_power_active` | active/state form | source/instant |
| `grid_to_load_power` | import remainder under `REQ-DATA-033` | source/instant |
| `grid_to_load_power_active` | active/state form | source/instant |
| `grid_power` | `signed(export p13121, import p13149)` | source/instant |
| `grid_power_active` | active/state form | source/instant |
| `grid_to_battery_power` | grid share of charging under `REQ-DATA-033` | source/instant |
| `grid_to_battery_power_active` | active/state form | source/instant |
| `load_power` | copy `p13119` | source/instant |
| `load_power_active` | active/state form | source/instant |

- **REQ-DATA-033** — Attribute battery charging to its origin. With solar `P` (`p13003`), export `E` (`p13121`), charge `C` (`p13126`) and import `I` (`p13149`) all available: `pv_to_battery_power = min(C, max(0, P − E))`, `grid_to_battery_power = min(I, C − pv_to_battery_power)`, `pv_to_load_power = max(0, P − E − pv_to_battery_power)` and `grid_to_load_power = I − grid_to_battery_power`, each with precision 3. No route may be negative. Solar takes precedence for charging. This is a convention because the source reports only totals. Without all four inputs `pv_to_battery_power` copies `C`, `grid_to_load_power` copies `I`, `grid_to_battery_power` is absent and `pv_to_load_power` is `max(0, P − C − E)` when its three inputs exist. Keep entity identities. Never rewrite recorded history. The net values `grid_power` and `battery_power` always use the unsplit source points.
- **REQ-DATA-014** — Define `signed(lower, upper)` as `-lower` when `lower > 0`, otherwise `upper`. The virtual power table MUST be implemented exactly when all listed inputs exist. Consequently legacy `battery_power` is negative while discharging and otherwise exposes positive charge, whereas `grid_power` is negative while exporting and otherwise exposes positive import. Each base flow that has an active variant MUST produce that variant through `REQ-DATA-013`.

## Virtual energy formulas

| Virtual point | Definition | Frequency |
|---|---|---|
| `battery_discharge_energy` | copy `p13029` | daily |
| `battery_charge_energy` | copy `p13174` | daily |
| `battery_energy` | `signed(charge p13174, discharge p13029)` | daily |
| `battery_energy_active` | active/state form of `battery_energy` | daily |
| `battery_charge_energy_percent` | charge / `p13112` × 100, precision 1 | daily |
| `pv_daily_energy` | copy `p13112` | daily |
| `pv_to_grid_energy` | copy `p13173` | daily |
| `pv_to_grid_energy_percent` | export / production × 100, precision 1 | daily |
| `pv_to_battery_energy` | copy `p13174` | daily |
| `total_daily_energy`, `daily_total_energy`, `total_load_energy` | copy `p13199` | daily |
| `pv_consumption_energy` | `p13112 - p13173 - p13174`, precision 3, using `p13116` metadata | daily |
| `pv_consumption_energy_percent` | direct solar / production × 100, precision 1 | daily |
| `pv_to_load_energy` | `p13199 - p13147`, precision 3, using `p13116` metadata | daily |
| `pv_to_load_energy_percent` | direct solar / total load × 100, precision 1 | daily |
| `pv_daily_energy_percent` | (`p13199 - p13147`) / `p13199` × 100, precision 1 | daily |
| `pv_energy` | `pv_to_load_energy + pv_to_battery_energy + pv_to_grid_energy`, precision 3 | daily |
| `pv_total_energy` | copy `p13134` | daily |
| `grid_to_load_energy` | copy `p13147` | daily |
| `grid_to_load_energy_percent` | import / total load × 100, precision 1 | daily |
| `grid_energy` | `signed(export p13173, import p13147)` | daily |

- **REQ-DATA-015** — The virtual energy table MUST be implemented only when every operand exists and is valid.
- **REQ-DATA-016** — Calculated `pv_consumption_energy` and `pv_to_load_energy` are legacy compatibility outputs and MUST be marked/reviewed as calculated when considered for the dashboard; they MUST NOT outrank a native canonical direct-solar point.
- **REQ-DATA-017** — Percentage calculation is `(value / denominator) × 100` rounded to the stated precision. An absent operand omits the percentage; a present numeric zero denominator produces numeric `0` for legacy compatibility.

## Endpoint publication filter

- **REQ-DATA-018** — Default MQTT data selection MUST be: `queryDeviceList` include `virtual.*` and exclude raw device/device-type collections; realtime include `*`; `getPsList` include `virtual.*`; `getPsDetail` include `virtual.*`.

- **REQ-DATA-027** — Normalize `getPsDetailWithPsType` measurements to an existing `getPsDetail` publication path only when point identity, plant or device scope, meaning, period, and unit agree with the existing measurement contract. Use the requested plant for top-level plant readings. A device reading MUST have a `ps_key` that identifies exactly one known device of that plant. Keep top-level `p83102_map` and `p83119_map` distinct as import and export energy respectively, retaining the existing period and unit requirements for the corresponding points. `load_power_map` MUST NOT supply `p83081_map`. Missing, invalid, ambiguous, or semantically incompatible readings MUST be omitted individually. A genuine numeric zero with the required unit is valid. Preserve the actual source endpoint and point under REQ-DATA-025 even when publishing under an existing path.

- **REQ-DATA-028** — For a uniquely inventoried device under REQ-DATA-027, the scalar fields `p13003`, `p13011`, `p13119`, `p13121`, `p13126`, `p13149` and `p13150` in the base block are candidates for the corresponding legacy `<point>_map` measurements. The candidates for `p13141` and `p13142` retain their names. Preserve the normalized point ID without the map suffix. A verified current `queryDeviceList` measurement MUST retain precedence for the same device, point and period. Detail data MAY fill a gap only with verified meaning, unit and scale. Neither a matching key nor a numeric range proves equivalence. In particular, do not infer a percentage conversion from a fractional value alone. Collapse equivalent copies, omit conflicting detail candidates, and preserve source identity and timestamp under REQ-DATA-025. Never combine plant and device scopes.

- **REQ-DATA-029** — Publish valid top-level readings independently under REQ-MQTT-029. `pv_power_map` measures PV production and `load_power_map` measures house consumption. `power_grid_power_map` and `charging_discharging_power_map` carry the reported grid and battery power with the original sign. Accept finite power values with units convertible from `W`, `kW` or `MW`. `battery_level_percent` is plant charge level in percent, valid from 0 through 100 inclusive. Apply REQ-DOM-015 to these two fields automatically for dashboard totals. Preserve raw signs and existing legacy publications. Do not extend these conventions to unidentified sources. Neither `p83081_map` nor `p83128_map` from this endpoint establishes battery power. Missing values MUST NOT become zero.
- **REQ-DATA-019** — When an existing endpoint selection file lacks a default endpoint or required include, defaults MUST be merged in without removing user excludes or includes.
- **REQ-DATA-020** — Only valid points, allowed by endpoint include/exclude patterns, with valid values MAY reach entity publication.

## Canonical plant PV power

- **REQ-DATA-021** — A canonical plant PV result MUST be emitted at `virtual.<ps_id>.pv_power` with name `Plant PV Power`, unit `kW`, update frequency `5mins`, precision three, and the oldest timestamp among selected contributors.
- **REQ-DATA-022** — Native plant candidates MUST originate from API measurements and have verified plant scope: the source device is type 11, its key equals the plant ID, or an absent device key is associated with the verified requested plant. Candidate precedence remains `p83076`, `p83076_map`, `p83033`, `p83002`, `plant_power`, `pv_power`, then `solar_power`. Use the first valid power-compatible candidate from the plant-scoped query-device snapshot. If none qualifies, use a verified top-level `pv_power_map` under REQ-DATA-029 from the same synchronization attempt before considering device sums. Never add device values to a native total. An unchanged API copy remains native regardless of its normalized namespace; calculated and Boolean derivatives MUST NOT qualify.
- **REQ-DATA-023** — Without a valid native plant total, expected producers and their contribution basis MUST be determined as follows:

  - Expected producers MUST be established from device discovery and discovered point metadata before examining current numeric values. Every inventoried type-1 or type-55 device MUST remain expected even when its readings are absent or invalid.
  - Other devices qualify only through approved DC point metadata, or approved AC point metadata plus an inventoried device name containing `inverter`, case-insensitive. Plant, meter, and communication roles MUST be excluded.
  - AC precedence is `p24`, `inverter_ac_power`, `total_active_power`, then `active_power`. Types 1 and 55 establish explicit inverter context without requiring the word `inverter` in a point name. DC precedence is `total_dc_power`, then `dc_power`.
  - Using the complete valid topology from `REQ-API-031`, an expected producer is a leaf exactly when it has no other expected producer descendant. Traversal MAY pass through non-producing devices. Leaves MUST be determined before examining readings; a missing child reading MUST NOT make its parent a replacement contributor.
  - For each basis, the first valid power-compatible measurement in precedence order MUST be selected; equal-ranked candidates use original source point ID, then original source endpoint, in lexicographic order. At most one measurement per expected leaf MUST contribute.
  - Complete valid AC coverage across all expected leaves MUST win; otherwise complete valid DC coverage MUST win. Incomplete or mixed AC/DC coverage MUST NOT produce a total.

- **REQ-DATA-024** — Device-sum contributors MUST belong to one plant and one successful plant-scoped query-device collection attempt, be finite, and have units convertible from `W`, `kW`, or `MW` to `kW`. Device-sum completeness MUST be established by coverage of the independently discovered expected producer-leaf identities under `REQ-DATA-023`, not by matching row counts. A usable inventory and complete valid topology are prerequisites for device sums. Missing expected contributors, unresolved identity conflicts, conflicting copies, incomplete measurement coverage, incompatible units, or invalid values MUST omit the aggregate when no complete valid basis exists. Previous-cycle values, retained MQTT states, zero substitution, and mixed AC/DC sums MUST NOT repair missing coverage. Genuine numeric zero remains valid. A verified native plant total from either successful plant-scoped response under REQ-DATA-022 in the current attempt does not require inventory, topology, or complete device-reading coverage; its own origin, plant scope, numeric validity, and unit compatibility remain mandatory.
- **REQ-DATA-025** — Normalization MUST preserve original API endpoint, plant identity, device identity, point identity, timestamp, numeric validity, and relevant discovery metadata. A raw field named `value` MUST retain its enclosing API `point_id` as measurement identity. Copying or namespace changes MUST preserve API origin; arithmetic and Boolean transformations MUST remain distinguishable as derived. Raw/copy representations of one measurement MUST count once. Conflicting representations of the same source measurement MUST make that candidate unusable. Provenance MUST NOT change existing MQTT identities.
- **REQ-DATA-026** — Candidate classification MUST use original source point ID first. When that ID is unrecognized, an API `point_name` MAY identify only the readable aliases listed in `REQ-DATA-022`–`023`, after trimming, lowercasing, and replacing runs of whitespace or hyphens with `_`. Display names generated by Home Assistant MUST NOT establish meaning. Recognized ID/name conflicts and phase-specific or grid-specific metadata MUST reject the candidate. Unknown meanings MUST remain unsupported.

## Temporary live measurements

- **REQ-DATA-030** — For display only, the following catalog MUST govern original IDs, semantics, raw units and one-time coefficients. Require consistent target metadata. Omit unsupported, conflicting, missing or non-finite readings independently. Accept numeric strings and genuine zero. Convert W to kW for display transport, never apply a display conversion twice. Preserve negative AC power and validate converted SOC in 0–100 inclusive. Do not infer scale from magnitude.

| Original point | Meaning | Raw unit | Coefficient |
|---|---|---|---|
| p13003 | Total DC power | W | 1 |
| p13007 | Grid frequency | Hz | 1 |
| p13008, p13009, p13010 | Phase A, B, C current respectively | A | 1 |
| p13011 | Total active AC power | W | 1 |
| p13121 | Feed-in | W | 1 |
| p13126 | Battery charging | W | 1 |
| p13138 | Battery voltage | V | 1 |
| p13139 | Battery current | A | 1 |
| p13140 | Battery capacity | Wh | 1 |
| p13141 | Battery SOC | dimensionless | 100 to percent |
| p13149 | Grid import | W | 1 |
| p13150 | Battery discharge | W | 1 |
| p13157, p13158, p13159 | Phase A, B, C voltage respectively | V | 1 |

Announced p18038 and p18079 have no automatic live mapping. Use signed AC only under REQ-DATA-031.

- **REQ-DATA-031** — Only complete inputs from one device and one live measurement may feed a temporary calculation. In common power units compute grid as import minus export and battery as discharge minus charge. Preserve legacy signs and all regular REQ-DATA-012–014 and REQ-DATA-021–026 results. For the temporary flow diagram require a single verified hybrid covering the plant and DC under REQ-DATA-032 and all seven points together. Compute home = signed AC p13011 + import p13149 − export p13121. Keep DC p13003 separate. Reject negative home, negative DC or directional inputs, simultaneous import/export or simultaneous charge/discharge. Zero is valid. Do not mix in REST, estimate losses or calibrate.

  Use only the six connections of the flow diagram. Battery-to-grid shares the connection between grid and battery in the opposite direction. With negative AC the inverter draws power: assign home to grid-to-home. When the battery charges, also assign the magnitude of AC to grid-to-battery and DC to PV-to-battery. With nonnegative AC assign import to grid-to-home and charge to PV-to-battery when PV is present. With PV and no discharge assign export to PV-to-grid and AC minus export to PV-to-home. With discharge assign export to PV-to-grid up to PV and the remaining export to battery-to-grid. PV-to-home is then the smaller of PV and AC, less export and not below zero, and battery-to-home is the rest of AC minus export. Assigning PV before the battery is a convention for the shared inverter output. Omit routes without such an assignment, including AC output with neither PV nor discharge. Inactive routes may be omitted. Never invent zero for unknowns or infer a destination from net power alone.
- **REQ-DATA-032** — Device DC production may represent the plant with a verified complete topology establishing the sole matching expected producer and a compatible DC basis, or the limited alternative below. For other plant totals require verified plant coverage. Do not aggregate incomplete or mixed snapshots. Keep standard sources where coverage is uncertain.

  For temporary display only, when the tree is unavailable due to REQ-MQTT-027, allow independent verification from the current verified discovery inventory and the successful unfiltered plant-wide queryDeviceList snapshot from the same synchronization. Require exact agreement on unique nonempty opaque plant/device identities and types, exactly one matching type 14 and only optional type 22 communication adapters. Reject conflicts, partial or failed observations, other devices and ambiguous identities. Neither rowCount nor a single list establishes completeness. Re-evaluate on each sync and discard obsolete evidence. Never infer hierarchy or change regular aggregation. Require matching point IDs on that inverter in the plant query for each metric independently (13003 for DC, 13011 and both grid points for home, 13141 for SOC, both 13149 and 13121 for grid, both 13150 and 13126 for battery), plus REQ-DATA-030–031 for the live reading. Never use query values in live calculations.

## Prohibited behavior

- Creating dependent virtual data when a source point is absent.
- Treating the legacy calculated direct-solar aliases as verified native `p13116`.
- Converting unknown unit spellings by case-insensitive prefix guessing.
- Mixing AC and DC contributors in plant `pv_power`.
- Summing a native or parent aggregate together with its producer leaves.
- Publishing a partial producer sum as complete plant production.
