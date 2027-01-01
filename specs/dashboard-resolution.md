# Dashboard metric resolution

Status: Normative  
Scope: Placeholder discovery, candidate compatibility, scoring, canonical semantics, ambiguity, and deterministic selection

## Candidate gate

- **REQ-RES-001** — Automatic candidates MUST be `sensor.*` entities with GoSungrow identity. For canonical daily metrics in REQ-RES-021 and canonical plant PV in REQ-RES-016, GoSungrow identity and target affinity MUST use the registry unique ID whenever any registry metadata is available; a renamed, translated, or suffixed entity ID need not contain GoSungrow words or target identifiers. Otherwise the existing GoSungrow entity-ID gate applies, subject to REQ-RES-010. Placeholders retain the form `sensor.gosungrow_virtual_<ps_key|ps_id>_<metric>`.
- **REQ-RES-002** — On multiple targets, the candidate's trusted identity MUST contain the target key or plant ID as a bounded identifier. For canonical daily metrics and canonical plant PV, this is the registry unique ID under REQ-RES-010, not an assumed entity-name spelling. On a single target, an otherwise compatible GoSungrow entity receives weak fallback affinity; this MUST NOT override a conflicting plant identity.
- **REQ-RES-003** — Candidate state MUST be finite numeric and not empty, unknown, unavailable, none, or null. Present units MUST match metric kind; absent units are accepted with a penalty.
- **REQ-RES-004** — Except for the canonical daily metrics in REQ-RES-021 and the plant priorities and eligibility rules in REQ-RES-016 and REQ-RES-023, an exact usable virtual entity by target key, then plant ID, MUST win with score `9999`. Canonical daily metrics MUST satisfy their canonical contract and use REQ-RES-011–013; an exact virtual name MUST NOT bypass canonical eligibility or confidence.

## General scoring

For non-exact candidates the score MUST be additive:

| Factor | Score |
|---|---:|
| target key affinity | +120 |
| plant ID affinity | +90 |
| single-target fallback affinity | +10 |
| exact metric suffix | +240 |
| ordered alias suffix | `214 - 3 × alias index` |
| each required token group | +30 |
| compatible explicit unit | +28 |
| missing unit | -18 |
| each forbidden token | -28 |
| virtual namespace | +16 |
| information namespace | +6 |
| `sensor.gosungrow_` prefix | +8 |
| suffix `_active` | -4 |
| token-only rather than suffix match | -24 |

- **REQ-RES-005** — Candidate must match a suffix alias or every token group. Forbidden tokens penalize legacy matching; canonical semantic contracts reject their forbidden meanings outright.
- **REQ-RES-006** — Ties choose the shorter entity ID; equal-length ties preserve input state order. Diagnostic candidate lists contain the best five unique entities in score-descending, length-ascending, stable-input order.
- **REQ-RES-007** — `p1` is a `p13112` alias and `p24` is a `pv_power` alias only with inverter context established by discovered type 1 or 55, an explicit inverter name, or a virtual key encoding type 1 or 55.
- **REQ-RES-008** — Source preference bonuses use substring matching unless stated otherwise: PV `_pv_power`/`_solar_power`/`_total_dc_power` +48, inverter-context suffix `_p24` +44, `_p83076`/`_p83033`/`_p83002` +18; grid `_p8018`/`_p83032`/`_meter_active_power`/`_meter_ac_power` +42, `_p83549`/`_grid_active_power` +18; daily yield inverter-context suffix `_p1`, `_p83009`, `_yield_today`, or `_today_yield` +48, `_p83022`/`_daily_yield_of_plant` +18, `_p83018`/`_theoretical` -60.

## Metric profiles

The ordered aliases below are normative; tokens are alternatives within `/` groups and all groups are required.

| Metric | Ordered aliases (including the metric itself) | Required token groups | Forbidden |
|---|---|---|---|
| `pv_power` | `pv_power`, `pv_power_map`, `pv_power_active`, `solar_power`, `p13003`, `p24`, `p83076`, `p83076_map`, `p83033`, `p83002`, `total_dc_power`, `dc_power`, `plant_power`, `inverter_ac_power`, `total_active_power`, `active_power` | `pv`/`solar` + `power` | phase A/B/C canonically |
| `load_power` | `load_power`, `load_power_map`, `load_power_active`, `p13119`, `p83106`, `p83106_map`, `house_power`, `consumption_power`, `use_power`, `total_load_power`, `total_active_power`, `active_power` | `load`/`home`/`house`/`consumption`/`use` + `power` | — |
| `grid_power` | `grid_power`, `power_grid_power_map`, `grid_power_active`, `net_grid_power`, `p8018`, `p83032`, `p83549`, `meter_active_power`, `meter_ac_power`, `grid_active_power`, `active_power`, `total_active_power` | `grid`/`meter`/`import`/`export`/`feed`/`purchased` + `power` | `battery` |
| `battery_power` | `battery_power`, `charging_discharging_power_map`, `battery_power_active`, `es_power`, `p83081`, `p83081_map`, `p83128`, `p83128_map`, `total_active_power_of_optical_storage` | `battery`/`soc`/`es`/`storage`/`optical` + `power` | — |
| `pv_to_load_power` | `pv_to_load_power`, `pv_to_load_power_active`, `load_from_pv_power`, `pv_consumption_power` | `pv`/`solar` + `load`/`home`/`house`/`consumption`/`use` + `power` | conflicting direction canonically |
| `pv_to_battery_power` | `pv_to_battery_power`, `pv_to_battery_power_active`, `p13126`, `battery_charge_power` | `pv`/`solar` + `battery`/`es` + `power` | conflicting direction canonically |
| `pv_to_grid_power` | `pv_to_grid_power`, `pv_to_grid_power_active`, `p13121`, `export_power`, `feed_in_power` | `pv`/`solar` + `grid`/`export`/`feed` + `power` | conflicting direction canonically |
| `battery_to_load_power` | `battery_to_load_power`, `battery_to_load_power_active`, `p13150`, `battery_discharge_power` | `battery`/`es` + `load`/`home`/`house`/`consumption`/`use` + `power` | conflicting direction canonically |
| `grid_to_load_power` | `grid_to_load_power`, `grid_to_load_power_active`, `p13149`, `import_power`, `purchased_power` | `grid`/`import`/`purchased` + `load`/`home`/`house`/`consumption`/`use` + `power` | conflicting direction canonically |
| `grid_to_battery_power` | `grid_to_battery_power` | `grid`/`import`/`purchased` + `battery`/`es` + `power` | conflicting direction canonically |
| `p13112` | `p13112`, `p83009`, `yield_today`, `today_yield`, `daily_yield_by_inverter`, `p1`, `p83022`, `p83022y`, `pv_daily_energy`, `daily_pv_yield`, `daily_pv_energy`, `pv_yield`, `daily_yield_of_plant` | `pv`/`solar` + `energy`/`yield`/`production` | import/export/feed/`p13122`/`p13173`/theoretical canonically |
| `p13116` | `p13116`, `p83097`, `p83097_map`, `pv_to_load_energy`, `pv_consumption_energy`, `daily_load_energy_consumption_from_pv` | `pv`/`solar` + `load`/`home`/`house`/`consumption`/`use` + `energy` | calculated aliases canonically |
| `p13174` | `p13174`, `p83120`, `p83120_map`, `p83088`, `p83088_map`, `pv_to_battery_energy`, `battery_charge_energy`, `battery_charging_energy_from_pv`, `daily_battery_charging_energy_from_pv`, `energy_battery_charge`, `es_energy` | `battery`/`es` + `energy` + `charge`/`charging` | discharge canonically |
| `p13173` | `p13173`, `p83119`, `p83119_map`, `pv_to_grid_energy`, `feed_in_energy`, `export_energy`, `energy_feed_in` | `grid`/`export`/`feed` + `energy` | import/purchased/`p83102` canonically |
| `p13147` | `p13147`, `p83102`, `p83102_map`, `grid_to_load_energy`, `grid_import_energy`, `purchased_energy`, `energy_purchased` | `grid`/`import`/`purchased` + `energy` | export/feed/`p83119`/`p83072` canonically |
| `p13199` | `p13199`, `total_daily_energy`, `total_load_energy`, `daily_total_energy`, `load_energy`, `consumption_energy`, `house_energy`, `home_energy`, `daily_consumption_energy` | `load`/`home`/`house`/`consumption`/`use`/`total` + `energy` | `pv`/`grid`/`battery`/`feed`/`export`/`import` |
| `p13029` | `p13029`, `battery_discharge_energy`, `battery_to_load_energy`, `discharge_energy`, `energy_battery_discharge`, `daily_battery_discharge_energy` | `battery`/`es` + `energy` + `discharge`/`discharging` | charge canonically |
| `p13141` | `p13141`, `battery_level_percent`, `p83129`, `p83252`, `battery_soc`, `battery_level`, `battery_charge_percent`, `soc` | `battery`/`soc` + `percent`/`level`/`charge`/`soc` | — |

- **REQ-RES-009** — Directional power profiles are: PV→load, PV→battery (`p13126`), PV→grid (`p13121`), battery→load (`p13150`), grid→load (`p13149`); their tokens MUST mention both endpoints and power.

## Canonical daily matching

- **REQ-RES-010** — Registry unique ID MUST be used for canonical daily and canonical plant-PV matching when any registry metadata is available; entity ID is used only when registry data is globally unavailable, and the result is unverified/non-confident. The same trusted identity MUST govern candidate membership, target affinity, canonical matching, and override compatibility. When registry metadata is globally available but absent or mismatched for an individual entity, that entity MUST NOT regain canonical eligibility through its entity ID. A canonical-looking name without registry verification MUST NOT establish a new confident canonical recommendation.
- **REQ-RES-011** — Canonical terminal IDs and base scores are: `p13112` 1000 plant, `p83022` 980 plant, `p83009` 920 inverter, `p1` 900 inverter, verified yield aliases 880/870; `p13116` 1000 plant, `p83097` 980 plant; `p13173` 1000, `p83119` 980, `p83072` (plant feed-in energy today) 960, export aliases 950/940/930; `p13147` 1000, `p83102` 980, import aliases 950/940/930; `p13199` 1000, `p83118` (plant daily load consumption) 980, verified daily-total/load aliases 960 down to 910.
- **REQ-RES-012** — Canonical plant scope gains +80 and inverter role gains +30. Candidates sort score descending, then the plant copy preferred by REQ-RES-025, then entity ID ascending.
- **REQ-RES-013** — Canonical match is confident only when registry metadata exists and the winner leads the next non-equivalent result by at least 20, unless there is only one/equivalent duplicate. Copies under REQ-RES-025 count as equivalent. Inverter-scoped `p13112` additionally requires exactly one inverter in the target plant.
- **REQ-RES-014** — A legacy semantic winner is confident with one candidate, a lead of at least 20, or an equivalent `_2` duplicate having equal state/unit.
- **REQ-RES-015** — Verified native daily point identifiers enumerated in REQ-RES-011 establish their documented daily period without requiring a daily word in the entity ID or a `last_reset`. Other daily identities require one of `_today`, `today_`, `_daily`, `daily_`, `_p13112`, `_p13116`, `_p13147`, `_p13173`, `_p13199`, or a valid RFC3339 `last_reset` between 6 hours in the future and 48 hours old. A friendly name MUST NOT establish or veto canonical meaning.
- **REQ-RES-025** — iSolarCloud can deliver one native plant point through several endpoints, so Home Assistant can hold several entities for it. Two canonical daily candidates are copies of one measurement when their registry unique IDs end in the same native point from REQ-RES-011 and both name the same plant as owner, either by its `ps_id` or by the key of a known type-11 device. Their values MAY differ because endpoints refresh at different times. Prefer the copy published at `virtual.<ps_id>`. Points of inverters, other devices or other plants are never copies. Without registry metadata no copies can be established.

## Canonical live PV matching

- **REQ-RES-016** — For `pv_power`, a usable verified canonical plant aggregate identified by the stable discovery unique ID derived under REQ-HA-003 and REQ-HA-020 MUST outrank an exact target-key virtual and every scored device candidate. Its default entity name is `sensor.gosungrow_virtual_<ps_id>_pv_power`, but registry identity MUST resolve its actual HA entity ID even when renamed or suffixed. It MUST satisfy the plant identity, finite numeric state, power-unit compatibility, and live freshness requirements. Conflicting non-equivalent canonical candidates MUST remain unresolved rather than win through name spelling or lexical ordering. A `_2` suffix alone proves neither equivalence nor incompatibility; existing equivalence rules remain applicable. Missing registry verification remains governed by REQ-RES-010, and automatic upgrades of saved PV selections by REQ-SRC-026.
- **REQ-RES-017** — Without the canonical plant entity, multiple distinct producer-device candidates make every single-device `pv_power` result non-confident. No one producer may become the automatic plant default; a single producer remains eligible under the existing scoring rules.
- **REQ-RES-018** — PV candidate diagnostics MUST distinguish canonical plant aggregate, device AC, device DC, mixed-basis rejection, and incomplete-contributor rejection. Candidate ordering remains deterministic under `REQ-RES-006`.
- **REQ-RES-019** — Inverter-like diagnostic counts include types 1, 14, and 55, plus unknown-role devices explicitly named as inverters. Plant, meter, and communication roles MUST be excluded regardless of name. Such counts MUST NOT be presented as proof of aggregation completeness.
- **REQ-RES-020** — Automatic PV resolution MUST reject grid-channel and phase-power candidates regardless of their units, current values, or plant affinity. Existing accepted manual selections remain governed by the override compatibility rules.

## Complete canonical composition

- **REQ-RES-021** — Canonical daily metrics are `p13112`, `p13116`, `p13173`, `p13147`, and `p13199`. Their automatic resolution MUST enforce canonical identity, target affinity, metric meaning, direction, daily period, applicable scope restrictions, numeric validity, unit compatibility, freshness under REQ-SRC-010, and confidence under REQ-RES-013. Legacy alias, token, suffix, or exact-entity matching MUST NOT supply a fallback that fails this contract. Without a confident eligible canonical candidate, the automatic source MUST remain unresolved; saved selections remain governed by REQ-SRC-005, 007, 013, and 014.
- **REQ-RES-022** — Every target-specific template metric MUST retain its original metric and placeholder identity through canonical resolution, including when legacy matching finds nothing. For canonical daily metrics and canonical plant PV, the same final resolution outcome, candidates, confidence, verification, display decision, and reason MUST govern capability pruning, generated defaults and recommendations, source candidates, binding construction, override validation, and diagnostic traces. A successful legacy match or unchanged default entity-name spelling MUST NOT be a prerequisite for considering a canonical source. Saved selection retention MUST remain distinct from permission to display its values under REQ-SRC-028–030.
- **REQ-RES-023** — For new automatic defaults, upgrades under REQ-SRC-007 and recommendations in every region, apply the following order before exact-device matching under REQ-RES-004. For PV, prefer the verified canonical plant total under REQ-RES-016, then the same plant's direct `pv_power_map`, then an eligible inverter source under REQ-RES-017. For home consumption, prefer the same plant's direct `load_power_map`, then the existing eligible consumption sensor, then other compatible sources under the existing ranking rules. For grid, battery and SOC (`p13141`), prefer the same plant's `power_grid_power_map`, `charging_discharging_power_map` and `battery_level_percent` respectively, then eligible existing sources for the same quantity. If no eligible candidate remains, leave the metric unresolved.

  Grid and battery totals require verified bidirectional meaning and compatible presentation signs under REQ-DOM-015. Apply this gate before exact, alias, generic and scored automatic matching and recommendations. Single-direction readings including `p13149`, `p13121`, `p13126` and `p13150` remain eligible for their respective routes only within these live metrics. A generic active-power match alone cannot verify net exchange.

  Direct readings under REQ-DATA-029 require matching registry unique ID and plant ownership, a fresh finite value and compatible power units or a valid SOC percentage under REQ-DATA-029. Apply REQ-RES-010 to all five direct readings. For an automatic upgrade, the new source MUST uniquely qualify for a strictly higher plant priority tier than the saved source. Only canonical plant PV and the five direct plant readings above qualify as upgrade destinations. Require verified registry identity, same-plant ownership, compatible meaning, units and direction, and a fresh finite in-range value. A score increase or name match alone MUST NOT establish a higher tier. Preserve the existing duplicate equivalence rules. If the ordering cannot be established or candidates conflict, retain the selection and flag ambiguity for review. Never attribute a plant total to an individual inverter. Reject unrelated aliases under REQ-DATA-029 even when their names match. This restriction does not invalidate verified sources from other endpoints.

## Temporary dashboard live data

- **REQ-RES-024** — Apply REQ-RES-023 before temporary presentation. Keep rankings, verified scope, eligibility, units and direction intact. Allow a live value only for a comparable automatic source with the same target and meaning. Require REQ-DATA-032 proof for all nodes together, including automatic pinned defaults. Never substitute one device for an incomplete plant total.

## Prohibited behavior

- Resolving a candidate only because it has a plausible current value.
- Silently choosing one of several equally plausible non-equivalent candidates.
- Canonically accepting a renamed entity by entity ID when registry metadata is available but mismatched.
