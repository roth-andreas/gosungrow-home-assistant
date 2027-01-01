# GoSungrow Home Assistant App

Custom Home Assistant app for Sungrow iSolarCloud.

GoSungrow logs in to iSolarCloud, publishes entities to Home Assistant through MQTT discovery, and installs a ready-made dashboard with live power flow, energy balance and history.

This repository is based on the original [MickMake/GoSungrow](https://github.com/MickMake/GoSungrow) project and is maintained by [Andreas Roth](https://github.com/roth-andreas) with a focused Home Assistant app deployment model.

![Home Assistant App](https://img.shields.io/badge/Home%20Assistant-App-41BDF5?logo=homeassistant&logoColor=white)
![MQTT Required](https://img.shields.io/badge/MQTT-Required-F97316?logo=eclipsemosquitto&logoColor=white)
![Architectures](https://img.shields.io/badge/Arch-aarch64%20%7C%20amd64-16A34A?logo=raspberrypi&logoColor=white)
![Maintained](https://img.shields.io/badge/Maintained%20by-Andreas%20Roth-2563EB)

## Screenshots

<p align="center">
  <img src=".github/assets/dashboard-overview.png" alt="Overview with live power flow and today's energy balance" width="100%" />
</p>
<p align="center">
  <img src=".github/assets/dashboard-energy.png" alt="Energy page with solar yield and consumption" width="49%" />
  <img src=".github/assets/dashboard-history.png" alt="History page with home supply, solar allocation and battery level" width="49%" />
</p>
<p align="center"><sub>Screenshots show example data.</sub></p>

## What You Get

- **Live Flow:** solar, home, grid and battery power at a glance, updated about every 10 seconds on [supported plants](#live-data)
- **Today:** where your solar power went and where your electricity came from
- **Energy:** the same balance per week, month, year and in total
- **History:** home supply, solar allocation and battery level per day, week or month
- Sungrow entities in Home Assistant for your own dashboards and automations
- a dashboard in English, German, Swedish and Spanish, for phones, tablets and wide screens

## Requirements

- Home Assistant installation with app support, on `aarch64` or `amd64`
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
9. Start the app.
10. Open the automatically created `GoSungrow Flow` dashboard from the sidebar.

Already using an external MQTT broker? Skip step 1 and set `mqtt_host`, `mqtt_port`, `mqtt_username` and `mqtt_password` in step 8.

## Configuration

For almost everyone, `gosungrow_user` and `gosungrow_password` are the only settings you need.

| Optional setting | What it does |
|---|---|
| `gosungrow_host` | Selects a regional iSolarCloud server. Indian accounts can use `https://gateway.isolarcloud.in`. |
| `gosungrow_live_data` | Turns live data on or off. On by default. |
| `install_dashboard` | Creates and updates the dashboard automatically. On by default. |
| `dashboard_force_update` | Lets updates replace your own changes to the dashboard. On by default. |
| `dashboard_language` | `auto` follows the Home Assistant system language. Or choose `en`, `de`, `sv` or `es`. |
| `debug` | Writes more detail to the log. |

All settings and troubleshooting are in the [app documentation](addon/gosungrow/DOCS.md).

## Live Data

Open the dashboard as a Home Assistant administrator and Live Flow goes live by itself. This works for plants with one supported Sungrow hybrid inverter as the only solar producer. Other plants keep the regular updates.

Live data runs only while you watch and pauses after 30 minutes. Your sensors and history stay on the regular updates. It uses your MQTT broker, and Home Assistant may record when the dashboard was viewed. See [live readings](addon/gosungrow/DOCS.md#on-demand-live-readings) for details.

## Notes

- This is not a native Home Assistant integration. It needs a working MQTT broker.
- If a value on the dashboard looks wrong, click the gear on Energy or History. There you can check and change the sensor behind each value.
- If you are updating from an older version with more options, open the app configuration once and save it to clear legacy fields.
- If you want to build a dashboard around Home Assistant's official Energy cards, start with [this example](examples/home-assistant-energy-cards.yaml).
- Something not working? Please open an [issue](https://github.com/roth-andreas/gosungrow-home-assistant/issues).

## Credit

- Original GoSungrow reverse engineering and codebase: MickMake
- Home Assistant app packaging and maintenance in this repository: [Andreas Roth](https://github.com/roth-andreas)
