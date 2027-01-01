# Changelog

## 4.0.0

- Redesign Live Flow for phones, tablets and wide screens. Text keeps its size, connections no longer cross, and every active connection shows its value on all screen sizes.
- The ring around the home shows the share of solar, battery and grid. The ring around the battery shows the charge level. The grid now shows import or export as text.
- Flow animations continue smoothly when readings change and respect the reduced motion setting.
- Use one color per quantity in Live Flow and the history charts. Chart colors need Home Assistant 2026.6 or later. Calculations, sensors, history and source selections stay unchanged.
- Show grid power that charges the battery as its own line in Live Flow, also in live mode. Live Flow now also shows how solar and battery supply the home together.
- Split battery charging into solar and grid power in the regular sensors. `pv_to_load_power` no longer turns negative while the grid charges the battery, and `grid_to_battery_power` is new. The source reports only totals, so solar counts first. Recorded history stays unchanged.
- Replace the Today tiles with a balance of solar yield and consumption. Show Power Balance, Battery and Daily Energy on the Overview in a chart card with values at any time.
- Replace Aggregates with the Energy page. It shows per week, month, year and in total where the electricity came from and where the solar power went.
- Replace Trends with the History page. It shows the home supply, solar allocation and battery level of a day, week or month.
- Step through earlier days, weeks, months and years on both pages with arrows, back to the first recorded day. Missing values stay visible as gaps. Existing dashboard links keep working.
- Show sources that need a check first in Data Sources and group all others by topic. Open it with the gear on the Energy and History pages.
- Keep the energy summary card with the same colors for your own dashboards, with readable text and bars on phones.
- Fix day, month and year totals counting the closing value of the previous day again. Uncertain days are checked against hourly values. Totals are corrected without changing recorded history.
- Leave out days and hours in which the sensors stood still because no data arrived, instead of counting the last value again. Power and charge level now become unavailable in Home Assistant after 30 minutes without new data.
- Show the same energy amounts for the same day on the Energy and History pages.
- Draw the power charts of a day in History as steps of 15-minute averages and remove the dark outlines. Short peaks appear lower. Energy amounts stay unchanged.
- Start Energy and History with the last 7 days, 30 days or 12 months, so that a new week, month or year is not almost empty. One step back opens the current calendar period.
- Use the same scale for both charts on the Energy page, show each total once above its chart, and place charts beside each other on medium windows to avoid scrolling.
- Keep the grid line visible in Power Balance when it equals consumption, and show the time of the last change above each Overview chart.
- Translate all dashboard texts and view titles into English, German, Swedish and Spanish, also on existing dashboards, and use the same words for consumption, home and battery everywhere.
- Fix the automatic dashboard language. It now follows the language of the Home Assistant system instead of always falling back to English. Set `dashboard_language` to keep English.
- Keep live readings on screen while they are fresh. Live Flow no longer switches to older cloud values for a few seconds after every regular update.
- Show the time of the regular values in Live Flow while live data connects, is interrupted or is unavailable, and show them paler while connecting.
- Match connections and circles in the standard view by using the same plant readings for both where they are available. Sensors stay unchanged.
- Show battery power that flows into the grid on the connection between battery and grid.
- Calculate home consumption in live mode as solar plus battery plus grid, as iSolarCloud does for the plant. It now includes what the inverter itself draws, so circles and connections add up. Sensors stay unchanged.
- Align the heights of Overview cards beside each other on every screen size. Charts use the additional space. A single column keeps its compact heights.
- Fit the Overview into the window without scrolling where it stays readable. Cards use free height on larger windows, and chart legends use two columns where they fit. Phones and low windows scroll as before.
- Fix Live Flow staying on “Connecting” or dropping readings when the browser clock differs from the Home Assistant clock. Live readings still expire after 45 seconds.
- Use the plant readings for feed-in and home consumption today when no better source exists. Both can also be chosen in Data Sources (#24, #33, #35). Saved selections stay unchanged.
- Treat copies of the same daily plant reading as one source, so it no longer stays empty as ambiguous.
- Install the enhanced dashboard when Home Assistant itself uses HTTPS with a certificate for your own domain (#31). Only the check of the local dashboard file accepts this certificate, and the file must match exactly.

## 3.4.3

- Reduce CPU usage during sensor updates by grouping dashboard source checks into five-second windows. MQTT updates continue independently.
- Add a debug summary for each processed window to help diagnose CPU spikes.
- Home Assistant now shows a distinct revision for each development build. No configuration changes are required.

## 3.4.2

- Publish both architectures in parallel and verify stable releases without relying on stored CI artifacts. No Home Assistant configuration changes are required.

## 3.4.1

- Build and test both architectures in parallel and reuse the verified images for stable releases. No configuration changes are required.

## 3.4.0

- Restore live synchronization for installations affected by HTTP 403 on the old iSolarCloud plant detail endpoint (#41). Existing MQTT endpoint settings and sensor IDs remain valid.
- Keep collecting available readings when iSolarCloud denies access to the device tree. The dashboard can recover after login using the verified device list. Some device details and topology-dependent totals may still be unavailable.
- Add plant readings for solar production, home consumption, grid exchange, battery power and charge level where available. Positive grid power means import. Positive battery power means discharge.
- Use the same verified direct power readings in Live Flow and Power Balance. Correct automatic mappings that used a one-way flow as total grid or battery power.
- Automatically upgrade the five live dashboard sources when a higher-priority plant reading is verified. Manual overrides and energy counters keep their selections. Switching sources can change the history shown in a chart. Home Assistant retains the previous sensor's recorded data.
- Report which dashboard update step failed and keep MQTT running if dashboard setup fails.

## 3.3.19

- Restore the 3.3.17 behavior in a new version so installations on 3.3.18 can update through the normal add-on upgrade path.

## 3.3.15

- Add a sanitized iSolarCloud HTTP 403 record with the exact request, gateway, operation, and session origin during startup and live sync (#37).

## 3.3.14

- Fix managed dashboard installation and upgrades on Home Assistant Core 2026.11 by skipping the YAML-only reload action after verifying the registered dashboard module (#34).

## 3.3.12

- Clarify the Live Flow charging status in English, German, Swedish, and Spanish by naming the battery in the label.

## 3.3.11

- Restore the five MQTT runtime controls under a dedicated GoSungrow options device while preserving entity IDs and MQTT topics.
- If existing controls stay under the service after upgrading, reload the MQTT integration once to move them to the options device.

## 3.3.10

- Publish temperature sensors with Home Assistant’s standard Celsius and Fahrenheit units so existing sensors can continue collecting long-term statistics.

## 3.3.8

- Place live battery power beside the battery icon with an explicit caption and localized charging, discharging, idle, balanced, or unavailable direction status.
- Hide duplicate battery route values consistently during charging and discharge while preserving distinct route values and manually selected battery readings.
- Add battery-flow regression coverage and diagnostic guidance for reporting selected sources and live values.

## 3.3.7

- Resolve daily dashboard sources through canonical Sungrow meanings before capability pruning, retaining valid renamed entities and their source-selection bindings.
- Leave missing, ambiguous, or unverified automatic daily sources unresolved instead of falling back to lifetime consumption or feed-in energy; preserve saved choices for explicit review.
- Report final daily-source composition decisions in debug diagnostics and reject source edits when the dashboard matcher version changed after preview.

## 3.3.6

- Recover MQTT synchronization after failed iSolarCloud login sequences without restarting the app, beginning recovery at the last successful gateway.
- Preserve the active session and valid stored authentication when fallback candidates fail, and require fresh authentication before promoting a replacement session.
- Retry authentication and device rediscovery separately while preserving MQTT values, bounded collection retries, and Docker-DNS backoff.

## 3.3.5

- Support complete plant PV aggregation for microinverters using independently discovered producer membership and device-local AC or DC readings.
- Preserve valid native plant totals and existing MQTT state when readings are incomplete or ambiguous; report the aggregation outcome in app logs.
- Prefer canonical plant PV sources for new dashboards, reject grid-phase readings as automatic solar sources, and preserve existing source selections for explicit review.

## 3.3.4

- Add the Indian iSolarCloud gateway to automatic login fallback and allow Home Assistant app users to select a supported regional gateway explicitly.
- Validate configured gateways before dashboard or MQTT startup while preserving the existing Australian default.

## 3.3.3

- Recognize Home Assistant's first-install `/local` bootstrap 404 and explain that one Home Assistant Core restart is required instead of reporting a generic non-recoverable failure.
- Preserve native or existing dashboards, continue MQTT, and automatically promote to enhanced mode after Core registers the staged asset route.

## 3.3.2

- Discover Home Assistant's direct static-resource scheme and port from authenticated Supervisor metadata on every dashboard reconciliation.
- Support managed Core ports 80, 8123, and custom ports without probing or leaking Supervisor credentials to static requests.

## 3.3.1

- Verify dashboard card assets through Home Assistant's direct internal HTTP origin instead of the Supervisor API/WebSocket proxy.
- Keep Supervisor credentials out of static asset requests and report the selected verification route in dashboard lifecycle diagnostics.

## 3.3.0

- Preserve causal failure diagnostics across retries and fallback paths so the most useful root error remains visible.
- Aggregate canonical plant PV output consistently and correct Home Assistant metadata for peak-power sensors.
- Install versioned dashboard assets transactionally, verify the active resource before cleanup, and retain the previous working asset on failure.
- Exercise managed dashboard installation and browser rendering against a pinned Home Assistant Core release in CI.

## 3.2.1

- Highlight safer automatic source recommendations in the Data Sources dialog without changing the active source automatically.
- Place the recommended replacement first and explain the two-step select-and-confirm action in English, German, and Swedish.

## 3.2.0.8

- Match daily energy sources through canonical Sungrow point semantics and Home Assistant entity-registry unique IDs, independent of renamed or translated entity names.
- Preserve installed automatic and manual mappings while offering safer canonical sources for explicit adoption; unsupported calculated direct-solar values remain visible only as warned legacy mappings.
- Show direct solar consumption as unavailable when no native `p13116` or `p83097` source exists, and keep ambiguous calculated values out of new defaults and candidate searches.
- Keep the Data Sources selector stable across live Home Assistant updates, including expanded candidates, search, pending selection, scroll position, and keyboard focus.
- Interpret Data Last Update Time using the plant timezone supplied by Sungrow and publish the resulting instant as RFC 3339.
- Bound iSolarCloud HTTP requests to 60 seconds and add endpoint-aware synchronization progress and duration logs while preserving MQTT state through recoverable timeouts.

## 3.2.0.7

- Add constrained semantic matching for solar power, daily production, grid import/export, and daily home consumption.
- Reject incompatible device roles, directions, phase readings, and lifetime totals for these dashboard metrics.
- Preserve every existing automatic mapping and manual override; safer matches are offered for explicit review instead of silently remapping installed dashboards.
- Use confident semantic matches automatically for newly generated dashboards and keep target bindings isolated when metrics previously shared an entity.

## 3.2.0.6

- Normalize supported Sungrow reactive-power units to Home Assistant's canonical `var` unit before MQTT discovery and state publication.
- Keep reactive-power values, point metadata, entity configuration, and MQTT discovery units aligned to prevent recurring unit-repair prompts.
- Preserve entity identity and all non-reactive sensors unchanged. Existing recorder history is not deleted or rewritten.
- Leave reactive-energy normalization and MQTT discovery lifecycle changes for separately audited follow-ups.

## 3.2.0.5

- Honor Home Assistant language, system, and explicit DMY/MDY/YMD date preferences in Energy Summary chart labels.
- Relabel cached chart buckets when frontend date preferences change without refetching recorder statistics.

## 3.2.0.4

- Add an administrator-only Data Sources view to review automatic dashboard matches and choose persistent overrides.
- Rank compatible candidates by metric, unit, and plant affinity without changing the existing automatic defaults.
- Preserve manual dashboard mappings through restarts, upgrades, and forced dashboard reconciliation.
- Warn when direct solar consumption is physically inconsistent with solar production.
- Add responsive, localized source-selection UI and desktop/mobile preview scenarios.
- Isolate overrides per dashboard target, reject incompatible persisted values, and protect unrelated user edits with a normalized structure hash.
- Use live Home Assistant values for source health, cap candidate payloads, verify saves transactionally, and refresh the Lovelace configuration without reloading Home Assistant.
- Give the Data Sources workspace a full-width responsive layout and shorten shared sensor-name prefixes while retaining complete names for tooltips and accessibility.
- Make manual Live Flow node sources authoritative so Solar, Home, Grid, and Battery selections immediately change their displayed values while automatic sources retain the existing directional calculations.
- Shorten shared sensor-name prefixes in Data Sources rows as well as the configuration dialog while retaining full identity details in tooltips and accessibility labels.

## 3.1.11

- Keep an established MQTT session alive during Docker DNS outages.
- Retry iSolarCloud DNS failures with a capped 15-to-300-second backoff and resume normal syncing automatically after recovery.
- Avoid unnecessary token refreshes, gateway rotation, and process restarts for `127.0.0.11:53` resolver failures.
- Retry initialization when DNS is unavailable at app startup instead of failing on a one-shot login.
- Improve DNS outage and recovery logging and troubleshooting guidance.
