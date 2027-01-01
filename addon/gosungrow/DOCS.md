# Home Assistant App: GoSungrow

GoSungrow connects to Sungrow iSolarCloud, publishes MQTT discovery data for Home Assistant, and installs managed dashboards for live flow, energy balance and history.

Exact program behavior is defined by the repository's `specs/` directory; this document is installation and operating guidance.

## Plant readings and HTTP 403

Keep the existing `getPsDetail` entry in `mqtt_endpoints.json`. MQTT now requests `getPsDetailWithPsType` and keeps the existing Home Assistant IDs and topics for equivalent readings. If a reading is missing or cannot be verified, its last retained value may be stale.

If iSolarCloud denies `getPsTreeMenu` during startup or session recovery, collection continues for verified readings. Device-derived PV totals and readings that require unavailable metadata can resume after successful rediscovery. A denial of the plant-detail request itself still fails the sync.

After session recovery, a denied plant tree can still allow dashboard updates through the verified device list. Incomplete coverage defers dashboard changes while MQTT continues.

The plant detail request can provide five plant sensors under `virtual.<ps_id>` across all regions. The fields are `pv_power_map`, `load_power_map`, `power_grid_power_map`, `charging_discharging_power_map` and `battery_level_percent`. Grid and battery power retain their reported signs. A verified plant PV reading can keep the existing PV total current even when tree discovery fails. Inverter readings without a verified unit and scale are skipped.

For new automatic mappings, Live Flow and Power Balance prefer the canonical plant PV total, then direct plant PV. Home consumption, grid exchange, battery power and charge level prefer their verified plant readings. Positive grid power means import and negative means export. Positive plant battery power means discharge and negative means charging. Individual route sensors only describe one direction. Without live data, Live Flow calculates its connections from these plant readings when all are available and fit together. Otherwise it shows the route sensors.

Matcher 7 automatically upgrades PV, home consumption, grid power, battery power and charge level when a higher-priority plant source is uniquely verified. A temporary outage keeps the saved source. Live Flow can use complete directional flows while it is unavailable. An incompatible automatic total stays hidden for review until a verified replacement is available.

Use **Data Sources** to select a manual override or reset it to the current automatic default. Adopting a recommendation keeps the selection automatic. Energy counters retain their existing defaults. Switching entities can change the history shown in a chart. Home Assistant keeps the previous entity’s recorded data.

If dashboard reconciliation fails, check `stage` and `reason` in the log. For example, `incomplete_discovery` means discovery did not complete, while `access_denied` indicates an explicit Home Assistant denial. MQTT continues independently.

## Before You Install

This app requires MQTT.

Before installing `GoSungrow`, make sure Home Assistant already has:

1. a running MQTT broker
2. the `MQTT` integration under `Settings > Devices & services`

For most users, that means installing and starting the `Mosquitto broker` app first. If Home Assistant already uses an external MQTT broker, enter that broker in the optional MQTT settings instead.

## Install

1. Open the Home Assistant App Store.
2. Add this repository as a custom repository:
   - `https://github.com/roth-andreas/gosungrow-home-assistant`
3. Refresh the App Store.
4. Install `GoSungrow`.
5. Enter your `gosungrow_user` and `gosungrow_password`.
6. Start the app.

## Configuration

Required:

- `gosungrow_user`
- `gosungrow_password`

Optional:

- `gosungrow_host`: regional iSolarCloud gateway; leave empty for the default and automatic fallback, or use `https://augateway.isolarcloud.com`, `https://gateway.isolarcloud.com`, `https://gateway.isolarcloud.eu`, `https://gateway.isolarcloud.com.hk`, `https://gateway.isolarcloud.com.cn`, or `https://gateway.isolarcloud.in`
- `mqtt_host`: custom MQTT broker host; leave empty to use the Home Assistant MQTT service
- `mqtt_port`: custom MQTT broker port; defaults to `1883`
- `mqtt_username`: optional username for the custom broker
- `mqtt_password`: optional password for the custom broker
- `gosungrow_live_data` enables on-demand readings in the enhanced flow card (default true).
- `install_dashboard`: create or update the managed dashboard automatically
- `dashboard_force_update`: allow updates to replace your own changes to the managed dashboard (default true); saved source selections are kept
- `dashboard_language`: `auto` (default) or explicit locale (`en`, `de`, `sv`, `es`)
- `debug`: enable verbose logging

## What Happens On Startup

On a healthy setup, the app:

1. resolves MQTT broker settings
2. installs or updates the managed dashboards when enabled
3. initializes the iSolarCloud session and connects to MQTT
4. publishes entity discovery and state updates
5. reconciles the managed dashboard again shortly after MQTT startup, so fresh installs can remap newly created entities

No Home Assistant restart is required for the managed dashboards.

The dashboard cards are served locally from a content-addressed `/local/gosungrow/` module. GoSungrow verifies the exact file directly through Home Assistant before referencing it; API and WebSocket traffic continue through Supervisor. Static verification sends no Supervisor credential and keeps the previous verified version for rollback. When Home Assistant uses HTTPS itself, its certificate does not match the internal hostname. Only this file check accepts it, and the file must match the expected hash. A browser that was already open during first installation may need one ordinary page reload; a hard refresh is not required.

If the enhanced card module cannot be activated on a fresh installation, GoSungrow installs a native Home Assistant dashboard automatically. Live MQTT-backed metrics remain usable while flow visualization and source editing are temporarily reduced. A later reconciliation promotes the dashboard to enhanced mode without a Home Assistant restart.

## Runtime Controls

The MQTT integration lists the five GoSungrow runtime controls on the **GoSungrow options - Options** device, linked to the GoSungrow service. On upgrade, starting the app replaces the older discovery messages on the same MQTT topics.

If the controls were already registered and still appear under the service device after the app starts, go to **Settings > Devices & services > MQTT** and reload the MQTT integration once. The controls move to the options device and keep their existing entity IDs, including IDs you renamed.

## Reading the Dashboard

**Live Flow** uses two of three available columns alongside Today and fills the available width on smaller screens. It displays individual power readings below 1 kW in whole watts in both standard and live mode. All six connections stay visible, including grid power that charges the battery. A flow activates at the first displayed watt. Gray lines indicate zero or unavailable flow. The ring around the home shows which share comes from solar, battery and grid. Solar is yellow, battery green, grid import blue and feed-in violet, both in Live Flow and in the history charts. Home Assistant sensor units, history and energy totals stay unchanged.

While live data connects, Live Flow shows the regular values paler with their time. Without live data its connections are calculated from the same plant readings as the circles when these fit together. Small differences are losses in the inverter.

**Today** shows where the solar yield went and where the consumption came from. A gray part marks energy that the source readings do not explain. Sungrow reports battery charging and inverter output only as totals. GoSungrow therefore counts solar first when it assigns them to routes.

Charts on the Overview show the time of the last change. Live Flow can be newer in live mode, so values may differ.

**Energy** shows where the electricity came from and where the solar power went. **History** shows how the home was supplied and how the battery level changed. Both start with the days up to today. Use the arrows to open the current calendar week or month and earlier periods, and **Today** to return. Point at a chart to see the values at that time. The arrows end at the first day that Home Assistant has recorded. Missing values stay empty and are named as missing. This includes times in which the sensors stood still because no data arrived.

Energy and History take their energy amounts from the same daily counters, so both show the same numbers for the same day. The charts in History show power, for a day as 15-minute averages, so short peaks appear lower than in the sensor history. The gear on both pages opens Data Sources, which lists the sources that need a check first.

## Correcting Dashboard Data Sources

GoSungrow continues to choose dashboard sensors automatically. If a Sungrow model exposes different point names or meanings, a Home Assistant administrator can open the managed dashboard's **Data Sources** view and override an individual dashboard metric.

- Automatic matching remains the default until an administrator explicitly changes a metric.
- Candidate lists are filtered by plant, measurement type, unit, and usable state, with the strongest matches shown first.
- Values, availability, confidence, and physical-consistency warnings use current Home Assistant state; candidate snapshots are not stored in the dashboard.
- A **Needs review** badge identifies suspicious relationships, such as direct solar consumption exceeding solar production.
- Selecting a candidate is a preview step. The dashboard changes only after **Use this source** succeeds, and failed or stale saves leave the current mapping untouched.
- **Reset to automatic** removes a manual choice at any time.
- Overrides apply only to the managed GoSungrow dashboard. MQTT entities, automations, Home Assistant Energy configuration, and other dashboards are not changed.
- Overrides are stored in the managed dashboard and preserved when GoSungrow updates it. A missing manually selected entity remains visible as unavailable instead of silently changing back.
- Installations with multiple plants or targets are isolated: changing one target cannot rewrite another target that happens to share a plant-level sensor.

Daily production, direct solar consumption, grid import/export, and home consumption use verified Sungrow measurement meanings before the dashboard decides which metrics to display. Renaming or translating an entity does not remove a valid source. An unverified automatic daily source stays selected for review, but its current value, history and tooltips are withheld. An otherwise usable unverified manual choice remains displayed with a persistent warning. Proven incompatible values remain withheld in both modes. Data Sources and native fallback cards explain what needs review; recorder history is never deleted or rewritten.

Previously selected sources remain selected, including missing or temporarily stale manual sources. A preserved source that cannot be verified shows **Needs review** and is not presented as a recommendation. Select an eligible safer recommendation and choose **Use this source** to adopt it; enabling force update does not adopt recommendations. Source changes update presentation policy, native-card projections and entity bindings together, then re-read the saved dashboard before reporting success. A stale dialog must be reloaded before saving. Only the replacement's history is used after a source change.

### Dashboard CPU diagnostics

With `install_dashboard` enabled, the observer groups relevant Home Assistant events into fixed five-second windows. MQTT publication continues independently. To investigate CPU spikes, briefly enable `debug` and capture the `Dashboard observer` summaries around one complete sync, including the following window. Then disable debug logging.

Compare `events_received`, `relevant_events` and `distinct_entities` with `eligibility_evaluations` and `snapshot_refreshes`. Each window performs at most one full observer evaluation and one full snapshot refresh. Ordinary reading changes can require neither. `reconciliation_requested` indicates a request for a dashboard check. `processing_time` excludes the collection wait and measures elapsed work time, not CPU utilization. Include the app version, hardware and whether the load drops between syncs. Remove private details from any accompanying logs.

With `debug` enabled, the dashboard's daily-source diagnostics report the final effective source, whether it is canonical, pinned, manual, or unavailable, the eligible candidate count, the reason, and the number of display bindings. These describe the configuration actually composed, including sources rejected before display; no HTTP tracing is needed.

For multi-inverter and microinverter plants, GoSungrow publishes a canonical PV source when it can use a native plant total or build a complete sum from compatible producer readings. Its default entity name is `sensor.gosungrow_virtual_<plant-id>_pv_power`; the actual Home Assistant name may be renamed or suffixed. Registry identity finds the actual entity without renaming or deleting it. AC and DC readings are never mixed, and incomplete device topology does not produce a partial total. New dashboards select an eligible aggregate automatically. Existing manual selections remain unchanged; an older pinned automatic device source is marked for review and offered the plant aggregate as the preferred replacement.

When `install_dashboard` is enabled, startup reconciliation keeps its sequential 30/90/180/300-second schedule. The MQTT runtime also watches relevant Home Assistant changes after that schedule ends. It coalesces changes for five seconds, serializes dashboard updates, and retries transient availability failures after 30/90/300 seconds. Ordinary numeric updates do not regenerate dashboards. Reconnection refreshes observations; unchanged eligibility does not trigger a save. Disabling installation stops all automatic dashboard work, while missing prerequisites or dashboard failures leave MQTT running.

Standalone `mqtt run` and `mqtt sync` default to `--dashboard-enabled=false` and `--dashboard-force-update=false`. Explicit flags override environment and persisted settings; malformed Boolean values are errors. The app passes its current choices explicitly, including false. Manual `ha install-dashboard` keeps its independent options.

Type-55 microinverters are recognized without requiring “inverter” in their names. A device sum must cover every producer leaf in the discovered inventory, not just every device present in the latest response. Missing, null, or invalid readings suppress the new total; a genuine zero is valid. A verified native plant total can still be used when device coverage or topology is unavailable. Grid phases do not contribute, and a controller name alone does not establish a PV producer.

Look for the info-level `Plant PV aggregation:` line in the app log. It reports the plant, cycle, final outcome, source, expected/received producer counts, valid AC/DC counts, and reason. For example, `expected=9 received=8 reason=missing_contributors` means one discovered leaf lacks a recognized reading. `published` means the applicable MQTT operations completed; `filtered` identifies an endpoint filter or unknown parent, and `publication_failed` indicates a broker operation failed. An unknown expected count means completeness could not be established. Suppression leaves the last retained MQTT state untouched, so it may be stale.

No HTTP tracing is needed. Debug-level aggregation detail is limited to 100 sorted metadata records plus an omitted count, without measurement values, serial numbers, credentials, or raw payloads. If your dashboard already has a pinned or manual PV source, review the plant-total recommendation in **Data sources** and select it if appropriate; the app will not silently replace your choice.

For a source-assignment report, enable `debug` briefly and capture a sync plus dashboard reconciliation. Share the `Plant PV aggregation:`, `Dashboard source point:`, `Dashboard source points:`, `Dashboard source observation:` and `Dashboard source candidate:` records with the affected Data Sources entries. They include app/matcher versions, UTC times, stable source identities, publication outcomes, registry observation, verification and binding decisions. Discovery reuse is distinct from a new publication. MQTT completion, Home Assistant observation and dashboard binding are separate stages; none proves browser display or arithmetic correctness. Missing candidates do not prove that the API supplies no measurement. Point detail is capped at 100 records per plant and attempt, and candidate detail at five per metric, with no numeric source values or HTTP tracing required.

Non-administrator users can inspect the selected sources but cannot modify them.

## Notes

- Runtime state is stored in `/data/.GoSungrow`.
- The managed dashboard state is stored in `/data/.GoSungrow/dashboard_state.json`.
- If no entities appear, verify MQTT first.
- The app uses the standard iSolarCloud host unless `gosungrow_host` selects a supported regional gateway. Indian accounts can select `https://gateway.isolarcloud.in`.
- Managed dashboard text follows the language of the Home Assistant system (fallback: English).
- If you are updating from an older version with more options, open the app configuration once and save it to clear legacy fields.

## Troubleshooting MQTT Startup

With `mqtt_host` empty, GoSungrow gets the broker address and credentials from the Home Assistant Supervisor MQTT service. It waits up to two minutes for registration or a temporary Supervisor failure to clear. When `mqtt_host` is set, GoSungrow uses the custom broker settings from the options file Home Assistant prepares at startup, even if the Supervisor options API is unavailable.

If registration is still unavailable when startup stops, check the Mosquitto broker log for successful service registration with Supervisor, then start GoSungrow again. For an external broker, enter its host, port, and any required credentials in the app configuration. If the GoSungrow log reports access denial or invalid service data, check Supervisor access or the settings published by the broker app.

For support, include the GoSungrow, Supervisor, and broker logs from the same boot. Redact credentials and tokens before sharing.

## Troubleshooting iSolarCloud HTTP 403

If an iSolarCloud request returns HTTP 403, share the `iSolarCloud HTTP denial:` line from the normal GoSungrow app log. It identifies the version, UTC time, operation, endpoint and request path, gateway, and session origin. Live sync records also identify the cycle. A `candidate` session was issued by iSolarCloud and was still being validated. A `fresh` session had already become active in the running process. Keep HTTP tracing disabled for this capture.

If `getPsTreeMenu` returns HTTP 403 during MQTT startup or after session recovery, GoSungrow continues collecting data for the affected plant. Readings with verified units, valid counts, and a verified plant-reported PV total can still update. Readings that require unavailable metadata and PV totals calculated from individual devices keep any previously retained values until a fresh value can be verified.

## Troubleshooting DNS Errors

Temporary login and regional-gateway failures after MQTT initialization do not require restarting GoSungrow. Each permitted retry makes a new attempt, beginning authentication at the last successfully authenticated gateway when authentication is pending. Failed alternative gateways leave the retained session intact. Collection resumes after fresh authentication and device rediscovery succeed; failed attempts do not advance the last successful refresh time or replace retained MQTT values. Local authentication-file or configuration-write failures are reported as errors and prevent the candidate session from becoming active.

Direct Docker-DNS failures during collection retry the active gateway without starting a login or regional-gateway search. If authentication was already pending before DNS failed, that obligation remains pending and resumes on its recovery gateway after DNS backoff.

When GoSungrow classifies the startup failure as Docker DNS, Docker's internal resolver cannot resolve the first iSolarCloud gateway. The request did not reach Sungrow, so changing iSolarCloud credentials will not help.

A failed regional-gateway search may also contain a later `127.0.0.11:53` message. In that case, GoSungrow keeps the earlier login or gateway failure, reports the first failure and terminal stop reason, and uses normal remote recovery instead of claiming a general Docker-DNS outage. Check the complete ordered summary to distinguish credentials or regional-server selection from a direct DNS failure.

After MQTT has initialized, GoSungrow keeps MQTT connected and retries iSolarCloud after 15, 30, 60, 120, and then every 300 seconds. Power and charge level become unavailable in Home Assistant after 30 minutes without new data, so that charts show a gap. Energy counters retain their last published values. Normal syncing resumes automatically when DNS recovers. If DNS is already unavailable during startup, the app wrapper keeps retrying initialization with a capped delay.

Suggested checks:

1. In Home Assistant, check `Settings > System > Network` and make sure DNS points to a reliable resolver.
2. If you use Pi-hole, AdGuard, a router DNS proxy, VPN DNS, or custom firewall rules, verify that the Home Assistant host can resolve the selected gateway, such as `gateway.isolarcloud.in`, `gateway.isolarcloud.eu`, or `augateway.isolarcloud.com`.
3. Check whether other apps also report lookups through `127.0.0.11:53`; that indicates a host-level DNS problem.
4. Restart Home Assistant OS or the Docker host if its embedded resolver remains unhealthy. Restarting only GoSungrow may coincide with recovery, but it cannot repair Docker DNS.

Do not configure a fixed iSolarCloud IP address. The HTTPS certificate and Sungrow's routing depend on the hostname.

## Troubleshooting Dashboard Cards

GoSungrow verifies stored dashboard resources by reading back the exact JavaScript module registration. An already-open browser may need one ordinary refresh.

Dashboard lifecycle logs report the asset phase, short canonical URL, verification route, Supervisor metadata outcome and discovered port/TLS setting, response status and MIME type, resource action, dashboard mode, rollback, and cleanup result. `supervisor-core-info` is expected for the Home Assistant app; `websocket-origin` is expected for standalone CLI connections. If the dashboard remains in native fallback mode, check the metadata outcome and confirm that Home Assistant can serve `/local/gosungrow/` JavaScript with status 200 and a JavaScript content type. Do not add a CDN or data-URL resource manually; GoSungrow will retry discovery and activation during reconciliation.

On a first installation, Home Assistant may have started before its `www` directory existed and may return HTTP 404 even though GoSungrow staged the asset correctly. When diagnostics show `static_route=home-assistant-static-route-unavailable` and failure class `operator_action_required`, restart **Home Assistant Core** once. Restarting only the GoSungrow app is insufficient. GoSungrow keeps MQTT running, preserves the existing dashboard or native fallback, and retries enhanced-card activation automatically.

## Troubleshooting Startup JSON Errors

After a sudden power loss, Home Assistant storage can occasionally contain an empty or truncated GoSungrow cache file. If startup logs show `unexpected end of JSON input`, restart the add-on once. GoSungrow removes empty cache files at startup and treats corrupt token or API response cache files as stale data, then logs in and fetches fresh data again.

## Battery power in Live Flow

The reading inside the battery circle is the battery power. The charge level and direction are shown next to it, and the ring around the circle shows the charge level. For automatic values calculated from directional flows, positive means net discharge and negative means net charge. The published legacy MQTT `battery_power` sensor uses the opposite sign. A manually selected battery sensor keeps its own value and sign.

The direction text follows the verified direct battery reading. Opposing flow evidence shows Direction unavailable. Without a verified direct reading it uses the solar-to-battery and battery-to-home flows. It shows Battery charging, Discharging, Idle, Balanced flows, or Direction unavailable. The German, Swedish, and Spanish charging labels are **Batterie wird geladen**, **Batteriet laddas**, and **Cargando la batería**. Every active connection shows its own value on all screen sizes, even when it equals the battery reading.

When reporting a battery flow problem, capture the Live Flow display and the Data Sources selections for Battery power, Solar to battery power, and Battery to home power together. Include each selected entity ID, its current value and unit, whether it is automatic or manual, and the displayed battery value and direction. Use Home Assistant entity details to capture live values; avoid sharing credentials or tokens.

## On-demand live readings

If access to the plant tree is denied, live readings can still cover one hybrid inverter with optional WiNet-S adapters. Discovery and the regular plant query must agree on every device. Each metric also needs its own matching points. Check `stage=source` for the decision per metric. For example, `missing_query_points` means the plant query lacked required point IDs and `missing_live_inputs` means the current live packet lacked usable inputs. These checks affect only the temporary display. Manual choices and recorded history stay unchanged.

For subscription troubleshooting, look for `stage=subscription` with `service=reqSecondDataSubscribe`. New requests use `is_renew=0` and renewals use `1`. The log shows identifier types only. A typical successful result includes `reason=accepted`, `code=number:1`, `subscribe_effective_minute=number:10` and `topic=valid`. Quoted numbers use the prefix `string:`. A rejected result identifies the failing field. Unavailable fields mean no usable result data reached validation. An accepted subscription still needs an MQTT connection and fresh readings.

The enhanced flow card requests temporary readings for supported type 14 hybrid inverters. This requires managed dashboards, a Home Assistant administrator with MQTT subscribe and publish permissions, and a visible card in a foreground tab. Other users keep the regular dashboard. Set `gosungrow_live_data: false` to disable the feature, or use `--live-data=false` on the CLI.

Live data uses the gateway selected by the regular login, including after automatic recovery. All six supported gateways use the same procedure. No separate region setting is needed. Actual availability depends on the device and cloud service. The cloud may return a shared WSS broker under another supported Sungrow domain.

If the card stays on Standard, check the app log for `Dashboard live`. The `gateway` field identifies the active REST host. The `stage` and `reason` fields distinguish device support, broker validation, connection, data freshness and source eligibility. For example, `no_valid_wss_broker` means the cloud response supplied no acceptable secure broker. Regular updates continue independently. At `stage=support`, both `is_support_live_data` and `is_support_second_level` must be 1. When `second_level_switch=0`, visible dashboard demand can automatically request plant-wide live data once per continuous session after support, remote availability, time limits and device counts pass. The app checks pending activation every two seconds for up to three minutes. Look for `stage=activation` in the logs. Missing switch information preserves the normal subscription attempt. GoSungrow never sends an off command. The cloud controls expiry. Other users may share this activation. The card shows Live only after fresh, eligible readings arrive.

Use a trusted local MQTT broker. Restrict each `GoSungrow/live/v1/<mapping_id>/` topic group with broker ACLs. Home Assistant needs write access to `demand` and read access to `data` and `status`. GoSungrow needs the opposite permissions. Deny unrelated clients access. A shared broker identity cannot distinguish individual users. Disable the feature if these restrictions cannot be applied.

While MQTT connects, the dashboard may fetch a 30-second window of device readings from iSolarCloud up to three times, two seconds apart. For an already active plant the first request starts immediately after subscription approval. After an activation request the app targets three seconds after the next ten-second measurement boundary. It accepts a complete reading at most 15 seconds old. MQTT takes over without replaying duplicate or older measurements. Startup snapshots stay in memory and never enter Home Assistant history. Look for `stage=snapshot reason=accepted` when this speeds up startup.

A dot identifies live values. The diagram switches as a whole. A single verified hybrid must provide all inputs together. Home consumption is PV plus battery plus grid, as in the plant reading from iSolarCloud. It therefore includes what the inverter itself draws or loses. PV shows DC generation. Arrows are calculated from the same packet. When PV and battery supply the house together, PV counts first. An incomplete packet or a manual flow source keeps the regular diagram. Other cards, history and sensors stay on regular updates. If live reception fails or a reading reaches 45 seconds of age, the card returns to regular values.

The card requests data immediately and sends a heartbeat every 30 seconds while visible. Sungrow sends readings independently, about every 10 seconds in testing. Viewers share one cloud subscription per target. Reception ends 90 seconds after the last signal. After 30 minutes there is a mandatory five-minute pause. Use the restart button or reopen the view after the pause.

Home Assistant Recorder may store the initial `mqtt.publish` service event and heartbeats, including the mapping ID, a random temporary viewer ID and Home Assistant event metadata. These events can reveal when the dashboard was viewed. Your Recorder settings determine retention. GoSungrow leaves those settings unchanged and never restores sessions from recorded events. Live readings and status messages stay out of Recorder. Sensor history and statistics continue to use regular API updates.
