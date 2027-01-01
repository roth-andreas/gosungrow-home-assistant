# GoSungrow Home Assistant App

Custom Home Assistant app for Sungrow iSolarCloud.

The authoritative behavioral contract for the program is [`specs/README.md`](specs/README.md). This README is user-facing guidance; changes to program behavior are specified there first.

GoSungrow logs in to iSolarCloud, publishes entities to Home Assistant through MQTT discovery, and installs managed dashboards for live flow, energy balance and history.

This repository is based on the original [MickMake/GoSungrow](https://github.com/MickMake/GoSungrow) project and is maintained by [Andreas Roth](https://github.com/roth-andreas) with a focused Home Assistant app deployment model.

![Home Assistant App](https://img.shields.io/badge/Home%20Assistant-App-41BDF5?logo=homeassistant&logoColor=white)
![MQTT Required](https://img.shields.io/badge/MQTT-Required-F97316?logo=eclipsemosquitto&logoColor=white)
![Architectures](https://img.shields.io/badge/Arch-aarch64%20%7C%20amd64-16A34A?logo=raspberrypi&logoColor=white)
![Maintained](https://img.shields.io/badge/Maintained%20by-Andreas%20Roth-2563EB)

## Screenshots

<p align="center">
  <img src=".github/assets/dashboard-overview.png" alt="GoSungrow overview dashboard" width="49%" />
  <img src=".github/assets/dashboard-history.png" alt="GoSungrow history page with example data" width="49%" />
</p>

## Requirements

- Home Assistant installation with app support
- a working MQTT broker and the Home Assistant `MQTT` integration
- an iSolarCloud account
- outbound network access from Home Assistant to iSolarCloud

## Quick Start

1. Install and start the `Mosquitto broker` app in Home Assistant.
2. Confirm `MQTT` appears under `Settings > Devices & services`.
3. Go to `Settings > Apps > App Store`.
4. Open the three dots menu in the top-right corner and choose `Repositories`.
5. Click `+ Add repository` and paste:

   ```text
   https://github.com/roth-andreas/gosungrow-home-assistant
   ```

6. Click `Add`, then return to the `App Store`.
7. Search for `GoSungrow`, open it, and click `Install`.
8. Open the `Configuration` tab and enter your `gosungrow_user` and `gosungrow_password`.
9. Make sure MQTT is available:
   - For the Home Assistant Mosquitto broker, install/start Mosquitto and enable the MQTT integration.
   - For an external broker, set `mqtt_host`, `mqtt_port`, `mqtt_username`, and `mqtt_password`.
10. Start the app.
11. Open the automatically created `GoSungrow Flow` dashboards from the sidebar.

For almost everyone, the only app settings you need are:

- `gosungrow_user`
- `gosungrow_password`
- `gosungrow_host` (optional): supported regional iSolarCloud gateway; Indian accounts can select `https://gateway.isolarcloud.in`

## What You Get

- MQTT-discovered Sungrow entities in Home Assistant
- one stable plant-level live PV entity that uses a native plant total or a complete AC/DC sum across producer devices
- a managed `Overview` dashboard for live flow and daily summary
- a managed `Energy` page that compares solar yield and consumption per week, month, year or in total
- a managed `History` page to step through earlier days, weeks and months
- support for `aarch64` and `amd64`

## Configuration

Required:

- `gosungrow_user`
- `gosungrow_password`

Optional:

- `install_dashboard`
- `dashboard_language` (`auto`, `en`, `de`, `sv`, `es`)
- `debug`

Everything else is handled internally by the app:

- the standard iSolarCloud host
- the required app key
- Home Assistant MQTT service wiring
- the managed dashboard URL and title
- dashboard language follows the language of the Home Assistant system (fallback: English)

The app documentation is in `addon/gosungrow/DOCS.md`.

## On-demand live readings

With managed dashboards enabled, Home Assistant administrators can see temporary readings from supported hybrid inverters across all six configured gateway regions while the enhanced flow card is visible. GoSungrow reuses the active REST session and selects a secure MQTT broker from the cloud response. A dot marks each live value. The entire flow diagram uses a single live measurement or falls back to regular updates. History, statistics and sensors stay on regular updates.

The `gosungrow_live_data` option defaults to true. Use a trusted MQTT broker with restricted topic access. Recorder may store technical requests, including a random viewer ID. See [live data, broker permissions and Recorder](addon/gosungrow/DOCS.md#on-demand-live-readings) for details.

## Notes

- GoSungrow needs a working MQTT broker. With `mqtt_host` empty, it waits up to two minutes at startup for the Home Assistant Supervisor MQTT service. Set `mqtt_host` to use a custom broker directly.
- Temporary iSolarCloud login or gateway failures recover automatically on later sync attempts. GoSungrow retains the last successful gateway and MQTT values, authenticates again when required, and refreshes device discovery before publishing resumes.
- The app manages its own dashboard automatically.
- Daily values with unverified automatic sources are withheld, including their history and tooltips. Otherwise usable unverified manual selections keep a persistent warning; proven incompatible values remain withheld. Selections stay available in **Data Sources** for review. Adopting a verified replacement uses its own history and leaves recorder data untouched.
- Multi-inverter plants use the canonical plant PV source when GoSungrow can establish a complete, single-basis total. Its default name is `sensor.gosungrow_virtual_<plant-id>_pv_power`; registry identity also finds renamed or suffixed entities. Automatic live sources upgrade when a higher-priority plant reading is verified. Manual selections remain unchanged.
- While dashboard installation is enabled, the app watches relevant Home Assistant changes throughout its lifetime. Sources that appear after startup are reconsidered automatically, with serialized updates and bounded retries. Home Assistant observation does not force an iSolarCloud login.
- If iSolarCloud denies access to a plant tree, the app can use verified device inventory to install or refresh the dashboard. Dashboard updates wait when any target cannot be verified. Eligible readings continue updating through MQTT.
- Microinverters (type 55) are included. Device sums require every independently discovered producer leaf; missing readings never become zero or a partial total. The `Plant PV aggregation:` info log explains publication or suppression without enabling HTTP tracing.
- If you are updating from an older version with more options, open the app configuration once and save it to clear legacy fields.
- The repository also includes `examples/home-assistant-energy-cards.yaml` if you want to build a dashboard around Home Assistant's official Energy cards.

## Credit

- Original GoSungrow reverse engineering and codebase: MickMake
- Home Assistant app packaging and maintenance in this repository: [Andreas Roth](https://github.com/roth-andreas)

## Dashboard power display

Live Flow uses two of three available columns alongside Today and fills the available width on smaller screens. GoSungrow displays individual power readings below 1 kW in whole watts in both standard and live mode. All six connections stay visible, including grid power that charges the battery. A flow activates at the first displayed watt. Gray lines indicate zero or unavailable flow. The ring around the home shows which share comes from solar, battery and grid. Solar is yellow, battery green, grid import blue and feed-in violet, both in Live Flow and in the history charts. Chart colors need Home Assistant 2026.6 or later. Older versions keep their own chart colors. Home Assistant sensor units, history and energy totals stay unchanged.

Today shows where the solar yield went and where the consumption came from. A gray part marks energy that the source readings do not explain. Sungrow reports battery charging and inverter output only as totals. GoSungrow therefore counts solar first when it assigns them to routes.

While live data connects, Live Flow shows the regular values paler with their time. Without live data its connections are calculated from the same plant readings as the circles when these fit together. Small differences are losses in the inverter.

Charts on the Overview show the time of the last change. Live Flow can be newer in live mode, so values may differ.

Energy shows where the electricity came from and where the solar power went. History shows how the home was supplied and how the battery level changed. Both start with the days up to today. Use the arrows to open the current calendar week or month and earlier periods, and **Today** to return. Point at a chart to see the values at that time. The arrows end at the first day that Home Assistant has recorded. Missing values stay empty and are named as missing. This includes times in which the sensors stood still because no data arrived.

Energy and History take their energy amounts from the same daily counters, so both show the same numbers for the same day. The charts in History show power, for a day as 15-minute averages, so short peaks appear lower than in the sensor history. The gear on both pages opens Data Sources, which lists the sources that need a check first.

## Battery power in Live Flow

The reading inside the battery circle is the battery power. The charge level and direction are shown next to it, and the ring around the circle shows the charge level. For automatic values calculated from directional flows, positive means net discharge and negative means net charge. The published legacy MQTT `battery_power` sensor uses the opposite sign. A manually selected battery sensor keeps its own value and sign.

Automatic node totals require every directional operand to be valid and have compatible power units. With incomplete flows, a verified direct source can supply the node; otherwise it stays unavailable. The legacy battery sensor is not used as an automatic fallback with the wrong sign. A missing manual source stays unavailable rather than falling back to another value.

The direction text uses the solar-to-battery and battery-to-home flows independently of the selected battery reading. It shows Charging, Discharging, Idle, Balanced flows, or Direction unavailable. Every active connection shows its own value on all screen sizes, even when it equals the battery reading.

When reporting a battery flow problem, capture the Live Flow display and the Data Sources selections for Battery power, Solar to battery power, and Battery to home power together. Include each selected entity ID, its current value and unit, whether it is automatic or manual, and the displayed battery value and direction. Use Home Assistant entity details to capture live values; avoid sharing credentials or tokens.
