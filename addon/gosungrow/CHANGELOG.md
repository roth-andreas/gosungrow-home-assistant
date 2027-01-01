# Changelog

## 4.0.0

**Your solar system, live.** Watch solar, home, grid and battery power change about every 10 seconds, on a dashboard rebuilt from the ground up.

### ⚡ Live data

- Open the dashboard and Live Flow goes live by itself. No setup needed.
- Works for plants with one supported Sungrow hybrid inverter as the only solar producer, in all iSolarCloud regions. Other plants keep the regular updates.
- Runs only while you watch and pauses after 30 minutes. Sensors and history stay on the regular updates. Turn it off with `gosungrow_live_data: false`.

### ✨ New dashboard

- **Live Flow:** See every active power flow with its value, on phones, tablets and wide screens. Now including grid to battery and battery to grid.
- **Today:** See at a glance where your solar power went and where your electricity came from.
- **Energy** (was Aggregates): The same balance per week, month, year and in total.
- **History** (was Trends): Home supply, solar allocation and battery level per day, week or month.
- Travel back through earlier periods, as far as Home Assistant has recorded data.
- One color per quantity everywhere, fully translated into English, German, Swedish and Spanish.

### When you update

- The dashboard updates itself and keeps your source selections. Your own changes to it are replaced unless `dashboard_force_update` is off. Data Sources now opens with the gear on Energy and History.
- **Check your automations:** While the grid charges the battery, `pv_to_battery_power` now counts only solar and `grid_to_load_power` only what the home uses. The rest is in the new `grid_to_battery_power`.
- Measurements such as power and charge level become unavailable after 30 minutes without new data. Energy counters keep their value.
- Live data uses your MQTT broker, and Home Assistant may record when the dashboard was viewed. See the documentation.

### Fixes

- Daily, monthly and yearly totals no longer count the previous day's value again.
- `pv_to_load_power` no longer turns negative while the grid charges the battery.
- The dashboard now follows the Home Assistant system language instead of always using English.
- More sources for feed-in and home consumption today (#24, #33, #35), and support for Home Assistant with its own HTTPS certificate (#31). Please report in the issues whether this helps on your plant.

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
