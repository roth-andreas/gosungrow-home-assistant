import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import vm from "node:vm";
import { fileURLToPath } from "node:url";

const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const assetPath = path.join(repoRoot, "addon", "gosungrow", "assets", "gosungrow-energy-flow-card-v2.js");
const registry = new Map();
const flush = () => new Promise((resolve) => setImmediate(resolve));
const sandbox = {
  console,
  CustomEvent: class CustomEvent { constructor(type, options = {}) { this.type = type; this.detail = options.detail; this.bubbles = Boolean(options.bubbles); this.composed = Boolean(options.composed); } },
  HTMLElement: class HTMLElement {
    attachShadow() {
      this.shadowRoot = {
        innerHTML: "",
        querySelectorAll: () => [],
        querySelector: () => null,
        addEventListener: () => {},
      };
      return this.shadowRoot;
    }
    dispatchEvent() { return true; }
  },
  Intl,
  Math,
  Number,
  Object,
  Promise,
  queueMicrotask,
  String,
  URLSearchParams,
  customElements: {
    define: (name, elementClass) => registry.set(name, elementClass),
    get: (name) => registry.get(name),
  },
  navigator: { language: "en-US" },
  window: { customCards: [], confirm: () => true, location: { reload: () => {} } },
};

vm.createContext(sandbox);
const bundleSource = fs.readFileSync(assetPath, "utf8");
vm.runInContext(bundleSource, sandbox, { filename: assetPath });

const SummaryCard = registry.get("gosungrow-energy-summary-card-v1");
const SourceCard = registry.get("gosungrow-source-mapping-card-v1");
const FlowCard = registry.get("gosungrow-energy-flow-card-v2");
const entityID = "sensor.gosungrow_daily_production";
const metricEntities = {
  production: "sensor.gosungrow_daily_production",
  consumption: "sensor.gosungrow_daily_consumption",
  to_grid: "sensor.gosungrow_daily_to_grid",
  from_grid: "sensor.gosungrow_daily_from_grid",
  to_battery: "sensor.gosungrow_daily_to_battery",
  from_battery: "sensor.gosungrow_daily_from_battery",
};
const summaryMetricKeys = { production: "p13112", consumption: "p13199", to_grid: "p13173", from_grid: "p13147", to_battery: "p13174", from_battery: "p13029" };
function verifiedPolicy(entities) {
  return { mapping_id: "source-test", metrics: Object.fromEntries(Object.entries(entities).map(([key, entity_id]) => [summaryMetricKeys[key], { entity_id, selection_origin: "automatic", verification: "verified", display_decision: "normal", reason: "Source meaning verified" }])) };
}

test("bundle registration is synchronous and idempotent across compatible upgrades", () => {
  assert.deepEqual([...registry.keys()].sort(), [
    "gosungrow-energy-balance-card-v1",
    "gosungrow-energy-flow-card-v2",
    "gosungrow-energy-history-card-v1",
    "gosungrow-energy-summary-card-v1",
    "gosungrow-energy-today-card-v1",
    "gosungrow-history-chart-card-v1",
    "gosungrow-source-mapping-card-v1",
  ]);
  assert.deepEqual(sandbox.window.customCards.map((entry) => entry.type).sort(), [...registry.keys()].sort());

  const upgradeSandbox = { ...sandbox };
  vm.createContext(upgradeSandbox);
  vm.runInContext(bundleSource, upgradeSandbox, { filename: assetPath });
  assert.equal(registry.size, 7);
  assert.equal(sandbox.window.customCards.length, 7);
});

function createCard(now, liveValue) {
  const card = new SummaryCard();
  card._config = {
    buckets: { day: 14, month: 12, year: 5 },
    entities: { production: entityID },
    source_policy: verifiedPolicy({ production: entityID }),
  };
  card._labels = {};
  card._hass = {
    locale: { language: "en-US" },
    states: Number.isFinite(liveValue)
      ? {
          [entityID]: {
            state: String(liveValue),
            attributes: { unit_of_measurement: "kWh" },
          },
        }
      : {},
  };
  card._now = () => new Date(now);
  return card;
}

function createMultiMetricCard(now, liveValues) {
  const card = new SummaryCard();
  card._config = {
    buckets: { day: 14, month: 12, year: 5 },
    entities: metricEntities,
    source_policy: verifiedPolicy(metricEntities),
  };
  card._labels = {};
  card._hass = {
    locale: { language: "en-US" },
    states: Object.fromEntries(
      Object.entries(liveValues)
        .filter(([, value]) => Number.isFinite(value))
        .map(([key, value]) => [
          metricEntities[key],
          {
            state: String(value),
            attributes: { unit_of_measurement: "kWh" },
          },
        ]),
    ),
  };
  card._now = () => new Date(now);
  return card;
}

function stateRow(date, state) {
  return { start: `${date}T00:00:00.000Z`, state };
}

test("automatic unverified daily values are withheld from totals, history and tooltips", async () => {
  const card = createMultiMetricCard("2026-05-17T12:00:00Z", { production: 4, consumption: 9.92 });
  const policy = card._config.source_policy.metrics.p13199;
  Object.assign(policy, { verification: "unverified", display_decision: "withheld", reason: "Daily meaning not verified" });
  card._hass.states[metricEntities.consumption].attributes.unit_of_measurement = "MWh";
  for (const period of ["day", "month", "year"]) {
    card._statsCache[card._cacheKey(period)] = card._parseStatistics(dailyTotals(card, { [metricEntities.production]: [stateRow("2026-05-16", 3)], [metricEntities.consumption]: [stateRow("2026-05-16", 1234)] }), [metricEntities.production, metricEntities.consumption], period);
    const metrics = card._metricDefinitions();
    const consumption = card._metricDisplay(metrics.find((metric) => metric.key === "consumption"), period);
    assert.equal(consumption.available, false);
    assert.match(consumption.warning, /Review Data Sources/);
    const chart = card._chartDisplay(period, metrics);
    assert.equal(chart.series.some((series) => series.key === "consumption"), false);
    assert.equal(card._tooltipRows(chart, 0).some((row) => row.label === "Consumption"), false);
    assert.equal(card._metricDisplay(metrics.find((metric) => metric.key === "production"), period).available, true);
  }
  const requested = [];
  card._statsCache = {};
  card._hass.callWS = async (request) => { requested.push(request); return {}; };
  card._ensureStatistics();
  await Promise.resolve();
  assert.equal(requested.length, 1);
  assert.equal(requested[0].statistic_ids.includes(metricEntities.consumption), false);
});

test("manual unverified daily sources retain warnings, while incompatible ones remain withheld", () => {
  const card = createCard("2026-05-17T12:00:00Z", 0);
  const policy = card._config.source_policy.metrics.p13112;
  Object.assign(policy, { selection_origin: "manual", verification: "unverified", display_decision: "warned" });
  const metric = card._metricDefinitions()[0];
  assert.equal(card._metricDisplay(metric, "day").available, true);
  assert.match(card._metricDisplay(metric, "day").warning, /Unverified manual source/);
  const chart = card._liveChartDisplay("day", [metric]);
  assert.match(chart.series[0].label, /Unverified manual source/);
  assert.match(card._tooltipRows(chart, 0)[0].label, /Unverified manual source/);
  Object.assign(policy, { verification: "incompatible", display_decision: "withheld" });
  assert.equal(card._metricDisplay(metric, "day").available, false);
  assert.equal(card._chartDisplay("day", [metric]).series.length, 0);
  delete card._config.source_policy;
  assert.equal(card._metricDisplay(metric, "day").available, false, "legacy metadata must not imply verified meaning");
});

test("source changes discard stale recorder responses and capture the requested period", async () => {
  const card = new SummaryCard();
  card._now = () => new Date("2026-05-17T12:00:00Z");
  card.setConfig({ entities: { production: entityID }, source_policy: verifiedPolicy({ production: entityID }) });
  const resolvers = [];
  card._hass = { states: {}, callWS: () => new Promise((resolve) => resolvers.push(resolve)) };
  card._period = "month";
  card._ensureStatistics();
  const oldKey = card._cacheKey("month");
  const replacement = "sensor.replacement_daily";
  card.setConfig({ entities: { production: replacement }, source_policy: verifiedPolicy({ production: replacement }) });
  card._period = "year";
  card._ensureStatistics();
  const yearKey = card._cacheKey("year");
  card._period = "day";
  resolvers[0]({ [entityID]: [stateRow("2026-05-16", 999)] });
  resolvers[1]({ [replacement]: [stateRow("2026-05-16", 2)] });
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(card._statsCache[oldKey], undefined);
  assert.ok(card._statsCache[yearKey]);
  assert.ok(card._statsCache[yearKey].buckets.some((bucket) => bucket.key === "2026" && bucket.values[replacement] === 2));
  assert.equal(JSON.stringify(card._statsCache).includes("999"), false);
});

test("plant totals precede complete automatic formulas only while eligible", () => {
  const card = new FlowCard();
  const entity = "sensor.renamed";
  const policy = { entity_id: entity, selection_origin: "automatic", verification: "verified", display_decision: "normal", reason: "verified" };
  const state = { state: "91", last_updated: new Date().toISOString(), attributes: { unit_of_measurement: "W" } };
  card._config = { entities: { load_power: entity }, source_policy: { mapping_id: "site", metrics: { load_power: policy } } };
  card._hass = { states: { [entity]: state } };
  const route = (numericValue) => ({ numericValue, unit: "W", available: true });
  const flows = { pv_to_load_power: route(89), grid_to_load_power: route(0), battery_to_load_power: route(0) };
  const home = () => card._nodeDisplays(flows).home.numericValue;
  assert.equal(home(), 89);
  policy.source_kind = "plant_direct";
  assert.equal(home(), 91);
  state.state = "0";
  assert.equal(home(), 0);
  state.last_updated = new Date(Date.now() - 3600000).toISOString();
  assert.equal(home(), 89);
  state.last_updated = new Date().toISOString();
  assert.equal(home(), 0);
  policy.source_kind = "device";
  assert.equal(home(), 89);
  policy.selection_origin = "manual";
  assert.equal(home(), 0);
  state.state = "unavailable";
  assert.equal(card._nodeDisplays(flows).home.available, false);
});

test("partial directional flows use only a verified direct fallback, including genuine zero", () => {
  const card = new FlowCard();
  card._config = { entities: { solar_power: "sensor.plant_pv", pv_to_load_power: "sensor.one_flow" }, source_policy: { mapping_id: "source-test", metrics: { pv_power: { entity_id: "sensor.plant_pv", selection_origin: "automatic", verification: "verified", display_decision: "normal", reason: "Source meaning verified" } } } };
  // The one observed directional operand cannot stand in for a complete sum.
  card._hass = { states: { "sensor.plant_pv": { state: "0", attributes: { unit_of_measurement: "kW" } }, "sensor.one_flow": { state: "7", attributes: { unit_of_measurement: "kW" } } } };
  let nodes = card._nodeDisplays(card._flowDisplays());
  assert.equal(nodes.solar.available, true);
  assert.equal(nodes.solar.numericValue, 0);
  assert.equal(nodes.home.available, false);
  card._config.source_policy.metrics.pv_power.verification = "unverified";
  card._config.source_policy.metrics.pv_power.display_decision = "withheld";
  nodes = card._nodeDisplays(card._flowDisplays());
  assert.equal(nodes.solar.available, false);
});

test("complete flows convert compatible power units and never infer a legacy battery sign", () => {
  const card = new FlowCard();
  card._config = { entities: { solar_power: "sensor.pv", battery_power: "sensor.legacy_battery" } };
  card._hass = { states: { "sensor.legacy_battery": { state: "4", attributes: { unit_of_measurement: "kW" } } } };
  const display = (numericValue, unit) => ({ numericValue, unit, available: true, numericValid: true });
  const flows = { pv_to_load_power: display(500, "W"), pv_to_grid_power: display(0, "kW"), pv_to_battery_power: display(0.5, "kW"), grid_to_load_power: display(NaN, "kW"), battery_to_load_power: display(NaN, "kW") };
  const nodes = card._nodeDisplays(flows);
  assert.equal(nodes.solar.numericValue, 1000);
  assert.equal(nodes.solar.unit, "W");
  assert.equal(nodes.battery.available, false);
  card._config.automatic_entities = { solar_power: "sensor.automatic" };
  const manualMissing = card._nodeDisplays(flows);
  assert.equal(manualMissing.solar.available, false, "missing manual source must remain authoritative");
});

test("non-numeric manual values stay unavailable without creating a zero", () => {
  const card = new FlowCard();
  card._config = { entities: { solar_power: "sensor.manual" }, automatic_entities: { solar_power: "sensor.automatic" } };
  for (const value of ["unknown", "unavailable", "none", "", "12 garbage", "0x10"]) {
    card._hass = { states: { "sensor.manual": { state: value, attributes: { unit_of_measurement: "kW" } } } };
    const nodes = card._nodeDisplays(card._flowDisplays());
    assert.equal(nodes.solar.available, false, value);
    assert.equal(nodes.solar.formatted, "--", value);
  }
});

test("live flow node values use manually selected sources before directional sums", () => {
  const card = new FlowCard();
  card._config = { entities: {
    solar_power: "sensor.manual_solar",
    load_power: "sensor.manual_load",
    grid_power: "sensor.manual_grid",
    battery_power: "sensor.manual_battery",
  }, automatic_entities: {
    solar_power: "sensor.automatic_solar",
    load_power: "sensor.automatic_load",
    grid_power: "sensor.automatic_grid",
    battery_power: "sensor.automatic_battery",
  } };
  card._hass = { states: {
    "sensor.manual_solar": { state: "7.5", attributes: { unit_of_measurement: "kW" } },
    "sensor.manual_load": { state: "3.8", attributes: { unit_of_measurement: "kW" } },
    "sensor.manual_grid": { state: "-1.2", attributes: { unit_of_measurement: "kW" } },
    "sensor.manual_battery": { state: "2.1", attributes: { unit_of_measurement: "kW" } },
  } };
  const route = (value) => ({ numericValue: value, unit: "kW", formatted: `${value} kW`, available: true });
  const nodes = card._nodeDisplays({
    pv_to_load_power: route(1), pv_to_grid_power: route(2), pv_to_battery_power: route(3),
    grid_to_load_power: route(4), battery_to_load_power: route(5),
  });
  assert.equal(nodes.solar.numericValue, 7.5);
  assert.equal(nodes.home.numericValue, 3.8);
  assert.equal(nodes.grid.numericValue, -1.2);
  assert.equal(nodes.battery.numericValue, 2.1);
});

test("live flow node values fall back to directional sums when direct sources are unavailable", () => {
  const card = new FlowCard();
  card._config = { entities: {} };
  card._hass = { states: {} };
  const route = (value) => ({ numericValue: value, unit: "kW", formatted: `${value} kW`, available: true });
  const nodes = card._nodeDisplays({
    pv_to_load_power: route(1), pv_to_grid_power: route(2), pv_to_battery_power: route(3),
    grid_to_load_power: route(4), battery_to_load_power: route(5),
  });
  assert.equal(nodes.solar.numericValue, 6);
  assert.equal(nodes.home.numericValue, 10);
  assert.equal(nodes.grid.numericValue, 2);
  assert.equal(nodes.battery.numericValue, 2);
});

test("live flow preserves directional sums while configured sources remain automatic", () => {
  const card = new FlowCard();
  card._config = {
    entities: { solar_power: "sensor.automatic_solar" },
    automatic_entities: { solar_power: "sensor.automatic_solar" },
  };
  card._hass = { states: { "sensor.automatic_solar": { state: "9.9", attributes: { unit_of_measurement: "kW" } } } };
  const route = (value) => ({ numericValue: value, unit: "kW", formatted: `${value} kW`, available: true });
  const nodes = card._nodeDisplays({
    pv_to_load_power: route(1), pv_to_grid_power: route(2), pv_to_battery_power: route(3),
    grid_to_load_power: route(4), battery_to_load_power: route(5),
  });
  assert.equal(nodes.solar.numericValue, 6);
});

function createBatteryFlowCard(compact = false, values = {}, units = {}) {
  const card = new FlowCard();
  const readings = {
    solar_power: 3.8, load_power: 5.17, grid_power: -0.43, battery_power: -1.8,
    battery_soc: 100, pv_to_load_power: 3.37, pv_to_grid_power: 0.43,
    pv_to_battery_power: 0, grid_to_load_power: 0, battery_to_load_power: 1.8,
    ...values,
  };
  const entities = Object.fromEntries(Object.keys(readings).map((key) => [key, `sensor.${key}`]));
  card.getBoundingClientRect = () => ({ width: compact ? 390 : 940 });
  card.setConfig({ entities, automatic_entities: { ...entities } });
  card.hass = {
    locale: { language: "en-US" },
    states: Object.fromEntries(Object.entries(readings).filter(([, value]) => value !== null).map(([key, value]) => [
      entities[key], { state: String(value), attributes: { unit_of_measurement: units[key] ?? (key === "battery_soc" ? "%" : "kW") } },
    ])),
  };
  return card;
}

function routeLabel(html, key) {
  return html.match(new RegExp(`class="route-pill[^"]*" data-edge="${key}"[\\s\\S]*?<text[^>]*>([^<]*)<`))?.[1];
}

function isActive(html, key) {
  return new RegExp(`<g class="flow-\\w+" data-edge="${key}">\\s*<path class="edge-active"`).test(html);
}

function batteryDirection(card) {
  return card._batteryDirectionStatus(card._flowDisplays());
}

test("battery value, status and routes stay visible in both layouts", () => {
  for (const compact of [false, true]) {
    const card = createBatteryFlowCard(compact);
    let html = card.shadowRoot.innerHTML;
    assert.match(html, /aria-label="Battery power: 1\.80 kW; Discharging"/);
    assert.match(html, /class="node-status"[^>]*>Discharging<\/text>/);
    assert.match(html, /data-node="home" data-chip="power"[^>]*>5\.17 kW<\/text>/);
    assert.match(html, /data-node="battery" data-chip="power"[^>]*>1\.80 kW<\/text>/);
    assert.match(html, /data-chip="soc"[^>]*>Battery · 100 %<\/text>/);
    assert.equal(routeLabel(html, "battery_to_load_power"), "1.80 kW");
    assert.equal(routeLabel(html, "pv_to_battery_power"), undefined);
    assert.ok(isActive(html, "battery_to_load_power"));
    assert.ok(!isActive(html, "pv_to_battery_power"));

    card._hass.states["sensor.pv_to_battery_power"].state = "1.8";
    card._hass.states["sensor.battery_to_load_power"].state = "0";
    card.hass = card._hass;
    html = card.shadowRoot.innerHTML;
    assert.match(html, /aria-label="Battery power: -1\.80 kW; Battery charging"/);
    assert.equal(routeLabel(html, "pv_to_battery_power"), "1.80 kW");
    assert.equal(routeLabel(html, "battery_to_load_power"), undefined);
    assert.ok(isActive(html, "pv_to_battery_power"));
    assert.ok(!isActive(html, "battery_to_load_power"));
  }
});

test("battery direction covers boundaries, simultaneous flows, and invalid live inputs", () => {
  const cases = [
    [0, 0, "Idle"], [0.01, 0, "Idle"], [0, 0.01, "Idle"], [0.01, 0.01, "Idle"],
    [0, 0.011, "Discharging"], [0.011, 0, "Battery charging"],
    [1, 2, "Discharging"], [2, 1, "Battery charging"], [1, 1, "Balanced flows"],
    [1, 1.005, "Balanced flows"], [null, 0, "Direction unavailable"],
    [0, null, "Direction unavailable"], ["unknown", 0, "Direction unavailable"],
    [0, "unavailable", "Direction unavailable"], ["NaN", 0, "Direction unavailable"],
    ["Infinity", 0, "Direction unavailable"], ["", 0, "Direction unavailable"],
    ["1.8invalid", 0, "Direction unavailable"], [-1, 0, "Direction unavailable"],
  ];
  for (const [charge, discharge, expected] of cases) {
    const card = createBatteryFlowCard(false, { pv_to_battery_power: charge, battery_to_load_power: discharge });
    assert.equal(batteryDirection(card), expected, `${charge}/${discharge}`);
  }
  for (const unit of ["", "W", "kWh", "%"]) {
    assert.equal(batteryDirection(createBatteryFlowCard(false, {}, { pv_to_battery_power: unit })), "Direction unavailable");
  }
  for (const unit of ["W", "kW", "MW"]) {
    assert.equal(batteryDirection(createBatteryFlowCard(false, {}, { pv_to_battery_power: unit, battery_to_load_power: unit })), "Discharging");
  }
});

test("active route labels stay visible for any battery node value", () => {
  const card = createBatteryFlowCard();
  card._config.entities.battery_power = "sensor.manual_battery";
  for (const [state, power] of [["-4.2", "-4.20 kW"], ["1.8", "1.80 kW"], ["unavailable", "--"]]) {
    card._hass.states["sensor.manual_battery"] = { state, attributes: { unit_of_measurement: "kW" } };
    card.hass = card._hass;
    assert.ok(card.shadowRoot.innerHTML.includes(`aria-label="Battery power: ${power}; Discharging"`));
    assert.equal(routeLabel(card.shadowRoot.innerHTML, "battery_to_load_power"), "1.80 kW");
  }
  const simultaneous = createBatteryFlowCard(true, { pv_to_battery_power: 1, battery_to_load_power: 2 }).shadowRoot.innerHTML;
  assert.equal(routeLabel(simultaneous, "pv_to_battery_power"), "1.00 kW");
  assert.equal(routeLabel(simultaneous, "battery_to_load_power"), "2.00 kW");
});

test("home ring shows route shares and leaves an unexplained rest neutral", () => {
  const card = createBatteryFlowCard();
  const watts = (value) => ({ numericValue: value, unit: "W", available: true });
  const shares = (home, solar, battery, grid) => Array.from(card._ringSegments("home", { home }, {
    pv_to_load_power: solar, battery_to_load_power: battery, grid_to_load_power: grid,
  }), ({ color, start, share }) => [color, Math.round(start), Math.round(share)]);
  assert.deepEqual(shares(watts(1000), watts(500), watts(300), watts(200)), [["solar", 0, 50], ["battery", 50, 30], ["import", 80, 20]]);
  assert.deepEqual(shares(watts(1000), watts(500), watts(300), undefined), [["solar", 0, 50], ["battery", 50, 30]]);
  assert.deepEqual(shares(watts(1000), watts(1000), watts(0), watts(1000)), [["solar", 0, 50], ["import", 50, 50]]);
  assert.deepEqual(shares({ available: false, numericValue: NaN, unit: "" }, watts(500)), []);
  const charge = (numericValue, available = true) => Array.from(card._ringSegments("battery", { batterySoc: { numericValue, available } }, {}), ({ share }) => share);
  assert.deepEqual([charge(0), charge(64), charge(100), charge(NaN, false)], [[], [64], [100], []]);
});

test("grid status follows the displayed value and localizes", () => {
  const expected = {
    "en-US": ["Import", "Export", "Idle", "No value"], "de-DE": ["Bezug", "Einspeisung", "Inaktiv", "Kein Wert"],
    "sv-SE": ["Import", "Export", "Inaktiv", "Inget värde"], "es-ES": ["Importación", "Exportación", "Inactiva", "Sin valor"],
    "fr-FR": ["Import", "Export", "Idle", "No value"],
  };
  const card = createBatteryFlowCard();
  card._config.automatic_entities.grid_power = "sensor.other";
  for (const [language, labels] of Object.entries(expected)) {
    card._hass.locale.language = language;
    [0.027, -0.43, 0.0004, "unavailable"].forEach((value, index) => {
      card._hass.states["sensor.grid_power"].state = String(value);
      card.hass = card._hass;
      assert.match(card.shadowRoot.innerHTML, new RegExp(`data-node="grid"[\\s\\S]*?class="node-status"[^>]*>${labels[index]}<`), `${language} ${value}`);
    });
  }
  card._config.labels = { grid_status_unavailable: "Custom" };
  card.hass = card._hass;
  assert.match(card.shadowRoot.innerHTML, />Custom<\/text>/);
});

test("unrelated state updates leave the rendered diagram untouched", () => {
  const card = createBatteryFlowCard();
  let writes = 0, html = card.shadowRoot.innerHTML;
  Object.defineProperty(card.shadowRoot, "innerHTML", { get: () => html, set: (value) => { writes++; html = value; } });
  card._hass.states["sensor.unrelated"] = { state: "1", attributes: {} };
  card.hass = card._hass;
  assert.equal(writes, 0);
  card._hass.states["sensor.battery_to_load_power"].state = "2.5";
  card.hass = card._hass;
  assert.equal(writes, 1);
});

test("battery caption and direction localize, fall back, and escape custom text", () => {
  const card = createBatteryFlowCard();
  for (const [locale, caption, direction] of [
    ["en-US", "Battery power", "Discharging"], ["de-DE", "Batterieleistung", "Entlädt"],
    ["sv-SE", "Batterieffekt", "Urladdar"], ["es-ES", "Potencia de batería", "Descargando"],
    ["fr-FR", "Battery power", "Discharging"],
  ]) {
    card._hass.locale.language = locale;
    card.hass = card._hass;
    assert.ok(card.shadowRoot.innerHTML.includes(`aria-label="${caption}: 1`));
    assert.ok(card.shadowRoot.innerHTML.includes(`>${direction}</text>`));
  }
  card._config.labels = { battery_power_caption: "<Custom battery>", battery_status_discharging: "Custom discharge" };
  card.hass = card._hass;
  assert.match(card.shadowRoot.innerHTML, /&lt;Custom battery&gt;/);
  assert.match(card.shadowRoot.innerHTML, /Custom discharge/);
});

test("Live Flow renders localized battery charging, discharge, and explicit labels", () => {
  const labels = [
    ["en-US", "Battery charging", "Discharging"],
    ["de-DE", "Batterie wird geladen", "Entlädt"],
    ["sv-SE", "Batteriet laddas", "Urladdar"],
    ["es-ES", "Cargando la batería", "Descargando"],
    ["fr-FR", "Battery charging", "Discharging"],
  ];
  for (const compact of [false, true]) {
    for (const [locale, charging, discharging] of labels) {
      const card = createBatteryFlowCard(compact, { pv_to_battery_power: 1.8, battery_to_load_power: 0 });
      card._hass.locale.language = locale;
      const assertStatus = (status) => {
        const html = card.shadowRoot.innerHTML;
        assert.ok(html.includes(`>${status}</text>`), `${locale} visible status: ${status}`);
        const accessibleName = html.match(/data-node="battery"[^>]* aria-label="([^"]+)"/)?.[1];
        assert.ok(accessibleName?.endsWith(`; ${status}`), `${locale} accessible status: ${status}`);
      };
      card.hass = card._hass;
      assertStatus(charging);

      card.setConfig({ ...card._config, labels: { battery_status_charging: "Custom battery status" } });
      assertStatus("Custom battery status");

      card._hass.states["sensor.pv_to_battery_power"].state = "0";
      card._hass.states["sensor.battery_to_load_power"].state = "1.8";
      card.hass = card._hass;
      assertStatus(discharging);
    }
  }
});

test("source mapping card renders automatic and manual status without changing defaults", () => {
  const card = new SourceCard();
  card.setConfig({ schema_version: 1, mapping_id: "target", defaults: { p13112: "sensor.auto" }, overrides: {}, metrics: [{ key: "p13112", group: "today_energy", label: "Solar production today", default: "sensor.auto", selected: "sensor.auto", status: "automatic", candidates: [] }], labels: { groups: { today_energy: "Today's energy" } } });
  card.hass = { user: { is_admin: true }, states: { "sensor.auto": { state: "42.8", attributes: { unit_of_measurement: "kWh", friendly_name: "Automatic solar" } } } };
  assert.match(card.shadowRoot.innerHTML, /Automatic/);
  assert.match(card.shadowRoot.innerHTML, /42\.8 kWh/);
  assert.equal(card._config.defaults.p13112, "sensor.auto");

  card._config.overrides.p13112 = "sensor.manual";
  card._hass.states["sensor.manual"] = { state: "41.9", attributes: { unit_of_measurement: "kWh", friendly_name: "Manual solar" } };
  card._render();
  assert.match(card.shadowRoot.innerHTML, /Manual/);
  assert.match(card.shadowRoot.innerHTML, /title="Manual solar">sensor\.manual/);
  assert.equal(card._config.defaults.p13112, "sensor.auto");
});

test("source mapping card JSON pointers update only declared bindings", () => {
  const card = new SourceCard();
  const dashboard = { views: [{ cards: [{ entity: "sensor.auto" }, { entity: "sensor.other" }] }] };
  assert.equal(card._getPointer(dashboard, "/views/0/cards/0/entity"), "sensor.auto");
  card._setPointer(dashboard, "/views/0/cards/0/entity", "sensor.manual");
  assert.equal(dashboard.views[0].cards[0].entity, "sensor.manual");
  assert.equal(dashboard.views[0].cards[1].entity, "sensor.other");
});

test("source mapping card exposes warning text and admin-only controls", () => {
  const card = new SourceCard();
  card.setConfig({ schema_version: 1, mapping_id: "target", defaults: { p13116: "sensor.direct", p13112: "sensor.production" }, overrides: {}, metrics: [{ key: "p13112", group: "today_energy", label: "Solar production", default: "sensor.production", candidates: [] }, { key: "p13116", group: "today_energy", label: "Direct solar consumption", default: "sensor.direct", validation: { schema_version: 2, rules: [{ type: "not_materially_greater_than", metric: "p13112", relative_tolerance: 0.05, absolute_tolerance: 0.1 }] }, candidates: [] }], labels: { groups: { today_energy: "Today's energy" }, readonly: "Administrators only" } });
  card.hass = { user: { is_admin: false }, states: { "sensor.production": { state: "42.8", attributes: { unit_of_measurement: "kWh" } }, "sensor.direct": { state: "52.6", attributes: { unit_of_measurement: "kWh" } } } };
  assert.match(card.shadowRoot.innerHTML, /Needs review/);
  assert.match(card.shadowRoot.innerHTML, /exceeds solar production/);
  assert.match(card.shadowRoot.innerHTML, /Administrators only/);
  assert.match(card.shadowRoot.innerHTML, /disabled/);
});

function sourceSaveFixture() {
  const config = {
    schema_version: 1,
    matcher_version: 7,
    mapping_id: "source-test",
    dashboard_url_path: "gosungrow",
    defaults: { p13112: "sensor.auto" },
    overrides: {},
    candidates: { p13112: [{ entity_id: "sensor.auto", confidence: "high", reason: "Current automatic match", recommended: true, verification: "verified", compatibility: "compatible" }, { entity_id: "sensor.manual", confidence: "medium", reason: "Compatible same-plant source", recommended: true, verification: "verified", compatibility: "compatible" }] },
    bindings: { p13112: ["/views/0/cards/0/entity", "/views/0/cards/1/entity", "/views/0/cards/0/source_policy/metrics/p13112/entity_id", "/views/0/cards/1/source_policy/metrics/p13112/entity_id"] },
    metrics: [{ key: "p13112", group: "today_energy", label: "Solar production", default: "sensor.auto", confidence: "high", ...verifiedPolicy({ production: "sensor.auto" }).metrics.p13112, validation: { schema_version: 2, rules: [] } }],
    labels: { groups: { today_energy: "Today's energy" } },
  };
  const dashboard = { views: [{ cards: [{ entity: "sensor.auto", source_policy: verifiedPolicy({ production: "sensor.auto" }) }, { entity: "sensor.auto", source_policy: verifiedPolicy({ production: "sensor.auto" }) }, { entity: "sensor.auto" }] }, { cards: [{ type: "custom:gosungrow-source-mapping-card-v1", ...structuredClone(config) }] }] };
  return { config, dashboard };
}

function transactionalWS(dashboard, onSave = () => {}) {
  let current = structuredClone(dashboard);
  return async (request) => {
    if (request.type === "lovelace/config") return structuredClone(current);
    if (request.type === "lovelace/config/save") {
      current = structuredClone(request.config);
      onSave(structuredClone(current));
      return undefined;
    }
    throw new Error(`Unexpected websocket request: ${request.type}`);
  };
}

test("source mapping selection remains pending until the explicit save action", () => {
  const card = new SourceCard();
  const { config } = sourceSaveFixture();
  card.setConfig(config);
  card._pendingEntity = "sensor.manual";
  assert.equal(card._selected(card._metrics()[0]), "sensor.auto");
  assert.equal(card._config.overrides.p13112, undefined);
  assert.match(card._dialog(card._metrics()[0]), /data-commit="p13112"/);
});

test("source mapping save mutates exactly its bindings and commits only after websocket success", async () => {
  const card = new SourceCard();
  const { config, dashboard } = sourceSaveFixture();
  let saved;
  const events = [];
  card.setConfig(config);
  card.dispatchEvent = (event) => { events.push(event.type); return true; };
  card.hass = { user: { is_admin: true }, states: { "sensor.auto": { state: "4", attributes: { unit_of_measurement: "kWh" } }, "sensor.manual": { state: "5", attributes: { unit_of_measurement: "kWh" } } }, callWS: transactionalWS(dashboard, (config) => { saved = config; }) };
  await card._save("p13112", "sensor.manual");
  await Promise.resolve();
  assert.equal(saved.views[0].cards[0].entity, "sensor.manual");
  assert.equal(saved.views[0].cards[1].entity, "sensor.manual");
  assert.equal(saved.views[0].cards[2].entity, "sensor.auto");
  assert.equal(saved.views[1].cards[0].overrides.p13112, "sensor.manual");
  assert.equal(dashboard.views[0].cards[0].entity, "sensor.auto");
  assert.equal(card._config.overrides.p13112, "sensor.manual");
  assert.equal(card._config.metrics[0].confidence, "medium");
  assert.deepEqual(events, ["hass-notification", "config-refresh"]);
});

test("source mapping reset restores automatic and removes the override transactionally", async () => {
  const card = new SourceCard();
  const { config, dashboard } = sourceSaveFixture();
  config.overrides.p13112 = "sensor.manual";
  Object.assign(config.metrics[0], { entity_id: "sensor.manual", selection_origin: "manual" });
  dashboard.views[0].cards[0].entity = "sensor.manual";
  dashboard.views[0].cards[1].entity = "sensor.manual";
  dashboard.views[1].cards[0].overrides.p13112 = "sensor.manual";
  Object.assign(dashboard.views[1].cards[0].metrics[0], { entity_id: "sensor.manual", selection_origin: "manual" });
  for (const display of dashboard.views[0].cards.slice(0, 2)) Object.assign(display.source_policy.metrics.p13112, { entity_id: "sensor.manual", selection_origin: "manual" });
  let saved;
  card.setConfig(config);
  card.hass = { user: { is_admin: true }, states: { "sensor.auto": { state: "4", attributes: { unit_of_measurement: "kWh" } }, "sensor.manual": { state: "5", attributes: { unit_of_measurement: "kWh" } } }, callWS: transactionalWS(dashboard, (config) => { saved = config; }) };
  await card._save("p13112", null);
  assert.equal(saved.views[0].cards[0].entity, "sensor.auto");
  assert.equal(saved.views[0].cards[1].entity, "sensor.auto");
  assert.equal(saved.views[1].cards[0].overrides.p13112, undefined);
  assert.equal(card._config.overrides.p13112, undefined);
  assert.equal(card._config.metrics[0].confidence, "high");
});

test("source mapping rejects stale and non-candidate saves without local mutation", async () => {
  for (const mode of ["stale", "non-candidate"]) {
    const card = new SourceCard();
    const { config, dashboard } = sourceSaveFixture();
    if (mode === "stale") dashboard.views[0].cards[0].entity = "sensor.changed";
    card.setConfig(config);
    let saveCalls = 0;
    card.hass = { user: { is_admin: true }, states: {}, callWS: async (request) => { if (request.type === "lovelace/config/save") saveCalls += 1; return structuredClone(dashboard); } };
    await card._save("p13112", mode === "non-candidate" ? "sensor.injected" : "sensor.manual");
    assert.equal(saveCalls, 0, mode);
    assert.equal(JSON.stringify(card._config.overrides), "{}", mode);
  }
});

test("source mapping rejects stale defaults, overrides, and bindings", async () => {
  for (const field of ["defaults", "overrides", "bindings"]) {
    const card = new SourceCard();
    const { config, dashboard } = sourceSaveFixture();
    const mapping = dashboard.views[1].cards[0];
    if (field === "defaults") mapping.defaults.p13112 = "sensor.changed";
    if (field === "overrides") mapping.overrides.p13112 = "sensor.changed";
    if (field === "bindings") mapping.bindings.p13112 = ["/views/0/cards/99/entity"];
    card.setConfig(config);
    let saveCalls = 0;
    card.hass = { user: { is_admin: true }, states: {}, callWS: async (request) => { if (request.type === "lovelace/config/save") saveCalls += 1; return structuredClone(dashboard); } };
    await card._save("p13112", "sensor.manual");
    assert.equal(saveCalls, 0, field);
    assert.equal(JSON.stringify(card._config.overrides), "{}", field);
  }
});

test("source mapping read-only mode never calls the websocket API", async () => {
  const card = new SourceCard();
  const { config } = sourceSaveFixture();
  card.setConfig(config);
  let calls = 0;
  card.hass = { user: { is_admin: false }, states: {}, callWS: async () => { calls += 1; } };
  await card._save("p13112", "sensor.manual");
  assert.equal(calls, 0);
  assert.equal(JSON.stringify(card._config.overrides), "{}");
});

test("source mapping warned selection requires explicit confirmation", async () => {
  const card = new SourceCard();
  const { config } = sourceSaveFixture();
  card.setConfig(config);
  let calls = 0;
  card.hass = { user: { is_admin: true }, states: {}, callWS: async () => { calls += 1; } };
  sandbox.window.confirm = () => false;
  await card._save("p13112", "sensor.manual");
  sandbox.window.confirm = () => true;
  assert.equal(calls, 0);
  assert.equal(JSON.stringify(card._config.overrides), "{}");
});

test("source mapping Escape closes the dialog and restores the configured focus target", async () => {
  const card = new SourceCard();
  let prevented = false;
  let focused = false;
  card._activeMetric = { key: "p13112" };
  card._pendingEntity = "sensor.manual";
  card._lastFocus = { focus: () => { focused = true; } };
  card._trapDialogKeys({ key: "Escape", preventDefault: () => { prevented = true; } });
  await Promise.resolve();
  assert.equal(prevented, true);
  assert.equal(card._activeMetric, null);
  assert.equal(card._pendingEntity, null);
  assert.equal(focused, true);
});

test("source mapping authorization and save failures keep local state unchanged", async () => {
  for (const failureAt of ["read", "save"]) {
    const card = new SourceCard();
    const { config, dashboard } = sourceSaveFixture();
    card.setConfig(config);
    card.hass = { user: { is_admin: true }, states: { "sensor.manual": { state: "5", attributes: { unit_of_measurement: "kWh" } } }, callWS: async (request) => { if (failureAt === "read" || request.type === "lovelace/config/save") throw new Error("Not authorized"); return structuredClone(dashboard); } };
    await card._save("p13112", "sensor.manual");
    assert.equal(JSON.stringify(card._config.overrides), "{}", failureAt);
    assert.match(card._notice, /Not authorized/);
  }
});

test("source mapping candidate values and warnings follow live Home Assistant state", () => {
  const card = new SourceCard();
  card.setConfig({ schema_version: 1, mapping_id: "target", defaults: { p13112: "sensor.production", p13116: "sensor.direct" }, overrides: {}, metrics: [{ key: "p13112", group: "today_energy", default: "sensor.production", candidates: [] }, { key: "p13116", group: "today_energy", default: "sensor.direct", candidates: [{ entity_id: "sensor.direct", reason: "Compatible" }], validation: { schema_version: 2, rules: [{ type: "not_materially_greater_than", metric: "p13112", relative_tolerance: 0.05, absolute_tolerance: 0.1 }] } }], labels: { groups: { today_energy: "Today" } } });
  card.hass = { user: { is_admin: true }, states: { "sensor.production": { state: "42.8", attributes: { unit_of_measurement: "kWh" } }, "sensor.direct": { state: "52.6", attributes: { unit_of_measurement: "kWh", friendly_name: "Live direct solar" } } } };
  assert.equal(card._status(card._metric("p13116")), "needs_review");
  assert.match(card._candidate(card._metric("p13116"), card._metric("p13116").candidates[0]), /Live direct solar/);
  assert.match(card._candidate(card._metric("p13116"), card._metric("p13116").candidates[0]), /52\.6/);
  card._hass.states["sensor.direct"].state = "40";
  assert.equal(card._status(card._metric("p13116")), "automatic");
  delete card._hass.states["sensor.direct"];
  assert.equal(card._status(card._metric("p13116")), "unavailable");
});

test("source mapping candidate labels remove shared prefixes while preserving full accessible identity", () => {
  const card = new SourceCard();
  const candidates = [
    { entity_id: "sensor.gosungrow_5072099_14_1_1_overview_pv_power" },
    { entity_id: "sensor.gosungrow_5072099_14_1_1_overview_total_dc_power" },
  ];
  card.setConfig({ schema_version: 1, mapping_id: "target", defaults: { pv: candidates[0].entity_id }, candidates: { pv: candidates }, metrics: [{ key: "pv", group: "live_power", default: candidates[0].entity_id }], labels: { groups: { live_power: "Live" } } });
  card.hass = { user: { is_admin: true }, states: {
    [candidates[0].entity_id]: { state: "1.2", attributes: { friendly_name: "GoSungrow 5072099 roof inverter overview PV power", unit_of_measurement: "kW" } },
    [candidates[1].entity_id]: { state: "1.1", attributes: { friendly_name: "GoSungrow 5072099 roof inverter overview total DC power", unit_of_measurement: "kW" } },
  } };
  const html = card._candidate(card._metrics()[0], candidates[1], candidates);
  assert.match(html, />total DC power<\/strong>/);
  assert.match(html, /title="GoSungrow 5072099 roof inverter overview total DC power"/);
  assert.match(html, /aria-label="GoSungrow 5072099 roof inverter overview total DC power; sensor\.gosungrow_/);
  assert.doesNotMatch(html, />GoSungrow 5072099 roof inverter overview total DC power<\/strong>/);
});

test("source mapping page sums up, lists problems first and keeps groups open", () => {
  const card = new SourceCard();
  const ids = { pv_power: "sensor.roof_pv", load_power: "sensor.roof_load", p13112: "sensor.roof_yield" };
  card.setConfig({
    schema_version: 1, mapping_id: "target", defaults: ids, overrides: {},
    metrics: Object.entries(ids).map(([key, entity]) => ({ key, group: key === "p13112" ? "today_energy" : "live_power", label: `Label ${key}`, default: entity })),
  });
  const states = Object.fromEntries(Object.values(ids).map((id) => [id, { state: "4.2", attributes: { friendly_name: `Name ${id}`, unit_of_measurement: "kW" } }]));
  const update = (next = {}) => { card.hass = { user: { is_admin: true }, states: { ...states, ...next } }; return card.shadowRoot.innerHTML; };
  let html = update();
  assert.match(html, /All 3 sources are fine/);
  assert.match(html, /Assigned automatically/);
  assert.match(html, /2 sources<\/span>/);
  assert.match(html, /1 source<\/span>/);
  assert.ok(!html.includes(" open>"));
  assert.match(html, /title="Name sensor\.roof_pv">sensor\.roof_pv<\/code>/);

  card._expandedGroups.add("live_power");
  card._config.overrides.pv_power = ids.pv_power;
  html = update();
  assert.match(html, /Selected manually: 1/);
  assert.match(html, /data-group="live_power" open>/);

  html = update({ [ids.p13112]: undefined });
  assert.match(html, /Check 1 source</);
  assert.match(html, /Other sources in order: 2/);
  assert.match(html, /Unavailable:<\/span> The selected entity is unavailable or non-numeric\./);
  assert.ok(html.indexOf("Label p13112") < html.indexOf("Label pv_power"));
  assert.ok(!html.includes('data-group="today_energy"'));
});

test("source mapping verifies the persisted dashboard before changing local state", async () => {
  const card = new SourceCard();
  const { config, dashboard } = sourceSaveFixture();
  card.setConfig(config);
  card.hass = { user: { is_admin: true }, states: { "sensor.manual": { state: "5", attributes: { unit_of_measurement: "kWh" } } }, callWS: async (request) => request.type === "lovelace/config" ? structuredClone(dashboard) : undefined };
  await card._save("p13112", "sensor.manual");
  assert.equal(card._config.overrides.p13112, undefined);
  assert.match(card._notice, /Could not save/);
});

test("source mapping requests a native Lovelace configuration refresh", () => {
  const card = new SourceCard();
  const events = [];
  card.dispatchEvent = (event) => { events.push(event); return true; };
  card._refreshDashboardView();
  assert.equal(events.length, 1);
  assert.equal(events[0].type, "config-refresh");
  assert.equal(events[0].bubbles, true);
  assert.equal(events[0].composed, true);
});

test("source mapping stale warning follows live timestamps and clears after an update", () => {
  const card = new SourceCard();
  card.setConfig({ schema_version: 1, mapping_id: "target", defaults: { pv_power: "sensor.power" }, overrides: {}, metrics: [{ key: "pv_power", group: "live_power", default: "sensor.power", validation: { schema_version: 2, rules: [{ type: "freshness", max_age_seconds: 1800 }] } }], labels: { groups: { live_power: "Live power" } } });
  card.hass = { user: { is_admin: true }, states: { "sensor.power": { state: "3.2", last_updated: new Date(Date.now() - 3600000).toISOString(), attributes: { unit_of_measurement: "kW" } } } };
  assert.equal(card._status(card._metric("pv_power")), "needs_review");
  assert.match(card._warning(card._metric("pv_power")), /not updated recently/);
  card._hass.states["sensor.power"].last_updated = new Date().toISOString();
  assert.equal(card._status(card._metric("pv_power")), "automatic");
});

function maxRow(date, max) {
  return { start: `${date}T00:00:00.000Z`, max };
}

function timestampRow(date, sum) {
  return { start: new Date(`${date}T00:00:00.000Z`).getTime(), sum };
}

function dailyTotals(card, daily, hourly = {}) {
  const clean = (rows) => Object.fromEntries(Object.entries(rows).map(([id, list]) => [id, sandbox.goSungrowStatisticRows(list)]));
  return sandbox.goSungrowDailyTotals(clean(daily), clean(hourly), sandbox.goSungrowPeriodStart("day", card._now()));
}

function chartFor(card, period, rows = []) {
  const cache = card._parseStatistics(dailyTotals(card, { [entityID]: rows }), [entityID], period);
  card._statsCache[card._cacheKey(period)] = cache;
  return card._chartDisplay(period, card._metricDefinitions());
}

function values(chart) {
  return Array.from(chart.buckets, (bucket) => bucket.values[entityID]);
}

function bucketKeys(chart) {
  return Array.from(chart.buckets, (bucket) => bucket.key);
}

test("fresh install shows one live bucket for day, month, and year", () => {
  const card = createCard("2026-05-16T12:00:00.000Z", 7);

  assert.deepEqual(values(card._chartDisplay("day", card._metricDefinitions())), [7]);
  for (const period of ["day", "month", "year"]) {
    const chart = chartFor(card, period);
    assert.equal(chart.buckets.length, 1);
    assert.deepEqual(values(chart), [7]);
    assert.equal(card._headlineStatValue(period, entityID).value, 7);
  }
});

test("a failed request never shows today's value as a month or year", async () => {
  const card = createCard("2026-05-16T12:00:00.000Z", 7);
  let fail = true, requests = 0;
  card._render = () => {};
  card._hass.callWS = async () => { requests += 1; if (fail) throw new Error("offline"); return { [entityID]: [stateRow("2026-05-15", 5)] }; };
  card._period = "month";
  card._ensureStatistics();
  await flush();
  const metric = card._metricDefinitions()[0];
  assert.equal(card._metricDisplay(metric, "month").available, false);
  assert.equal(card._chartDisplay("month", [metric]).series.length, 0);
  assert.equal(card._statisticsStatus("month"), "Statistics unavailable");
  card._ensureStatistics();
  await flush();
  assert.equal(requests, 1);
  fail = false;
  card._now = () => new Date("2026-05-16T12:01:00.000Z");
  card._ensureStatistics();
  await flush();
  assert.equal(card._headlineStatValue("month", entityID).value, 12);
  card._hass.states[entityID].state = "9";
  assert.equal(card._headlineStatValue("month", entityID).value, 14);
  assert.deepEqual(values(card._chartDisplay("month", [metric])), [14]);
});

test("daily bucket labels follow Home Assistant language date ordering", () => {
  const date = new Date(2026, 6, 21, 12);
  const card = createCard("2026-07-21T12:00:00.000Z", 7);

  card._hass.locale = { language: "en-US", date_format: "language" };
  assert.equal(card._bucketLabel("day", date), "07/21");

  card._hass.locale = { language: "en-GB", date_format: "language" };
  assert.equal(card._bucketLabel("day", date), "21/07");
});

test("explicit Home Assistant date preferences override language ordering", () => {
  const date = new Date(2026, 6, 21, 12);
  const card = createCard("2026-07-21T12:00:00.000Z", 7);

  for (const [language, dateFormat, expected] of [
    ["en-US", "DMY", "21/07"],
    ["en-GB", "MDY", "07/21"],
    ["en-GB", "YMD", "07/21"],
  ]) {
    card._hass.locale = { language, date_format: dateFormat };
    assert.equal(card._bucketLabel("day", date), expected);
  }
});

test("system, missing, and invalid locale preferences have deterministic fallbacks", () => {
  const date = new Date(2026, 6, 21, 12);
  const card = createCard("2026-07-21T12:00:00.000Z", 7);

  card._hass.locale = { language: "en-GB", date_format: "system" };
  assert.equal(
    card._bucketLabel("day", date),
    new Intl.DateTimeFormat(undefined, { day: "2-digit", month: "2-digit" }).format(date),
  );

  card._hass.locale = { language: "en-US" };
  assert.equal(card._bucketLabel("day", date), "07/21");

  card._hass.locale = { language: "invalid_locale", date_format: "DMY" };
  assert.equal(card._bucketLabel("day", date), "21/07");
});

test("month and year bucket labels remain localized", () => {
  const date = new Date(2026, 6, 21, 12);
  const card = createCard("2026-07-21T12:00:00.000Z", 7);
  card._hass.locale = { language: "de-DE", date_format: "DMY" };

  assert.equal(card._bucketLabel("month", date), new Intl.DateTimeFormat("de-DE", { month: "short" }).format(date));
  assert.equal(card._bucketLabel("year", date), new Intl.DateTimeFormat("de-DE", { year: "2-digit" }).format(date));
});

test("cached chart buckets relabel after a date preference change without refetching statistics", () => {
  const card = createCard("2026-05-17T12:00:00.000Z", 3);
  card._hass.locale = { language: "en-US", date_format: "language" };
  const initial = chartFor(card, "day", [stateRow("2026-05-16", 7)]);
  assert.deepEqual(Array.from(initial.buckets, (bucket) => bucket.label), ["05/16", "05/17"]);

  let requests = 0;
  card.hass = {
    ...card._hass,
    locale: { language: "en-US", date_format: "DMY" },
    callWS: () => {
      requests += 1;
      return Promise.resolve({});
    },
  };

  const relabeled = card._chartDisplay("day", card._metricDefinitions());
  assert.deepEqual(Array.from(relabeled.buckets, (bucket) => bucket.label), ["16/05", "17/05"]);
  assert.equal(requests, 0);
});

test("month and year combine completed recorder days with today's live value", () => {
  const card = createCard("2026-05-16T12:00:00.000Z", 3);
  const rows = [
    stateRow("2026-05-14", 10),
    stateRow("2026-05-15", 14),
    stateRow("2026-05-16", 100),
  ];

  assert.deepEqual(values(chartFor(card, "month", rows)), [27]);
  assert.equal(card._headlineStatValue("month", entityID).value, 27);

  assert.deepEqual(values(chartFor(card, "year", rows)), [27]);
  assert.equal(card._headlineStatValue("year", entityID).value, 27);
});

test("current day recorder rows are ignored and replaced by live daily state", () => {
  const card = createCard("2026-05-16T12:00:00.000Z", 3);
  const rows = [
    stateRow("2026-05-15", 10),
    stateRow("2026-05-16", 100),
  ];

  assert.deepEqual(values(chartFor(card, "day", rows)), [10, 3]);
  assert.equal(card._headlineStatValue("day", entityID).value, 3);
});

test("second day keeps the first completed recorder day when no baseline exists", () => {
  const card = createCard("2026-05-17T12:00:00.000Z", 3);
  const rows = [
    stateRow("2026-05-16", 7),
    stateRow("2026-05-17", 100),
  ];

  const dayChart = chartFor(card, "day", rows);
  assert.deepEqual(bucketKeys(dayChart), ["2026-05-16", "2026-05-17"]);
  assert.deepEqual(values(dayChart), [7, 3]);

  const monthChart = chartFor(card, "month", rows);
  assert.deepEqual(bucketKeys(monthChart), ["2026-05"]);
  assert.deepEqual(values(monthChart), [10]);
  assert.equal(card._headlineStatValue("month", entityID).value, 10);

  const yearChart = chartFor(card, "year", rows);
  assert.deepEqual(bucketKeys(yearChart), ["2026"]);
  assert.deepEqual(values(yearChart), [10]);
  assert.equal(card._headlineStatValue("year", entityID).value, 10);
});

test("recorder rows with Home Assistant millisecond timestamps are parsed", () => {
  const card = createCard("2026-05-17T12:00:00.000Z", 3);
  const rows = [
    timestampRow("2026-05-16", 7),
    timestampRow("2026-05-17", 100),
  ];

  const dayChart = chartFor(card, "day", rows);
  assert.deepEqual(bucketKeys(dayChart), ["2026-05-16", "2026-05-17"]);
  assert.deepEqual(values(dayChart), [7, 3]);

  const monthChart = chartFor(card, "month", rows);
  assert.deepEqual(values(monthChart), [10]);
});

test("daily recorder max is preferred for accumulating daily sensors", () => {
  const card = createCard("2026-05-17T12:00:00.000Z", 4);
  const rows = [
    { ...maxRow("2026-05-16", 23), state: 22.8, sum: 5.5 },
    { ...maxRow("2026-05-17", 99), state: 99, sum: 99 },
  ];

  const dayChart = chartFor(card, "day", rows);
  assert.deepEqual(bucketKeys(dayChart), ["2026-05-16", "2026-05-17"]);
  assert.deepEqual(values(dayChart), [23, 4]);

  const monthChart = chartFor(card, "month", rows);
  assert.deepEqual(values(monthChart), [27]);
  assert.equal(card._headlineStatValue("month", entityID).value, 27);
});

// Rows in the form that Home Assistant returns for daily counters. A counter of
// the class `measurement` has no state, one of the class `total` no max.
const counterDay = (date, min, max) => ({ start: Date.parse(`${date}T00:00:00Z`), min, max });
const counterHours = (date, ...hours) => hours.map(([min, max], index) => ({ start: Date.parse(`${date}T00:00:00Z`) + index * 3600000, min, max }));
const totalDay = (date, state, change) => ({ start: Date.parse(`${date}T00:00:00Z`), state, change, sum: 100 });

test("a value carried over midnight does not replace the day's own total", () => {
  const card = createCard("2026-12-24T12:00:00.000Z", 3);
  const totals = (daily, hourly = []) => Array.from(dailyTotals(card, { a: daily }, { a: hourly }).totals.a.values());
  // Each day starts with the closing value of the day before.
  const daily = [counterDay("2026-12-20", 0, 3), counterDay("2026-12-21", 0, 3), counterDay("2026-12-22", 0, 0.7), counterDay("2026-12-23", 0, 0.9)];
  const hourly = [...counterHours("2026-12-20", [0, 0.7], [0, 0], [0, 3]), ...counterHours("2026-12-21", [0, 3], [0, 0], [0, 0.7]), ...counterHours("2026-12-22", [0, 0.7], [0, 0], [0, 0.3])];
  assert.deepEqual(totals(daily, hourly), [3, 0.7, 0.3, 0.9]);
  assert.deepEqual(Array.from(sandbox.goSungrowUncertainDays(sandbox.goSungrowStatisticRows(daily), Date.parse("2026-12-24T00:00:00Z")), ({ start }) => new Date(start).getUTCDate()), [20, 21, 22]);
  assert.deepEqual(totals([counterDay("2026-12-20", 0, 1.9), counterDay("2026-12-21", 0, 2)], counterHours("2026-12-21", [0, 2], [0, 0])), [1.9, 0], "late correction and an empty day");
  assert.deepEqual(totals([counterDay("2026-12-20", 0, 1.9), counterDay("2026-12-21", 0, 1.9)], counterHours("2026-12-21", [0, 0.1], [0.1, 1.9])), [1.9, 1.9], "the same total on two days");
  assert.deepEqual(totals([counterDay("2026-12-20", 0, 1.9), counterDay("2026-12-21", 0, 5)]), [1.9, 5]);
  assert.deepEqual(totals([counterDay("2026-12-20", 0, 1.9), counterDay("2026-12-22", 0, 1.9)], counterHours("2026-12-22", [0, 0.1], [0.1, 1.9])), [1.9, 1.9], "a missing day before");
  assert.deepEqual(totals([counterDay("2026-12-20", 0, 1.9), counterDay("2026-12-21", 0, 1.9)]), [1.9, 1.9], "no hourly rows");
  assert.deepEqual(totals([totalDay("2026-12-20", 1.9, 1.9), totalDay("2026-12-21", 1.2, 1.2)]), [1.9, 1.2]);
});

test("counters that stood still during an interruption have no value", () => {
  const card = createCard("2026-11-19T12:00:00.000Z", 3);
  const still = (...dates) => dates.map((date) => counterDay(date, 5.7, 5.7));
  const { totals } = dailyTotals(card, {
    consumption: [counterDay("2026-11-02", 0, 9), counterDay("2026-11-03", 0, 9), ...still("2026-11-04", "2026-11-16"), counterDay("2026-11-17", 3.2, 5.7), counterDay("2026-11-18", 0, 8)],
    feed_in: [counterDay("2026-11-02", 0, 0), counterDay("2026-11-03", 0, 0), counterDay("2026-11-04", 0, 0), counterDay("2026-11-16", 0, 0), counterDay("2026-11-17", 0, 0), counterDay("2026-11-18", 0, 0)],
    discharge: [totalDay("2026-11-03", 0.6, 0.6), totalDay("2026-11-04", 0.6, 0), totalDay("2026-11-16", 0.6, 0), totalDay("2026-11-17", 1, 1), totalDay("2026-11-18", 1, 1)],
  }, {
    consumption: [...counterHours("2026-11-03", [0, 9], [0, 2], [2, 5.7]), ...counterHours("2026-11-17", [5.7, 5.7], [5.7, 5.7], [3.2, 5.7], [3.2, 4.1], [4.1, 4.8])],
  });
  const read = (id) => Object.fromEntries(Array.from(totals[id], ([day, value]) => [new Date(day).getUTCDate(), value]));
  assert.deepEqual(read("consumption"), { 2: 9, 3: 5.7, 17: 4.8, 18: 8 });
  assert.deepEqual(read("feed_in"), { 2: 0, 3: 0, 17: 0, 18: 0 });
  assert.deepEqual(read("discharge"), { 3: 0.6, 17: 1, 18: 1 });
});

test("today counts only after its counter started anew", () => {
  const card = createCard("2026-12-24T00:20:00.000Z", 3);
  const show = (today = []) => { card._statsCache = {}; return chartFor(card, "day", [counterDay("2026-12-23", 0, 3), ...today]); };
  assert.deepEqual(values(show()), [3], "still the value of yesterday");
  assert.deepEqual(values(show([counterDay("2026-12-24", 3, 3)])), [3], "interrupted since yesterday");
  assert.deepEqual(values(show([counterDay("2026-12-24", 0, 3)])), [3, 3]);
  show();
  card._hass.states[entityID].state = "0.1";
  assert.deepEqual(values(card._chartDisplay("day", card._metricDefinitions())), [3, 0.1]);
  card._hass.states[entityID].state = "3";
  assert.deepEqual(values(card._chartDisplay("day", card._metricDefinitions())), [3, 3]);
});

test("aggregate bars stay readable and axis values are localized", () => {
  const card = createCard("2026-05-18T12:00:00.000Z", 3);
  const chart = (series, buckets) => ({ buckets: Array.from({ length: buckets }, (_, key) => ({ key })), series: Array.from({ length: series }, () => ({ values: Array.from({ length: buckets }, (_, key) => key) })) });
  card._width = () => 330;
  const narrow = card._fittingChart(chart(6, 14));
  assert.ok(narrow.buckets.length >= 5 && narrow.buckets.length < 14);
  assert.equal(narrow.buckets.at(-1).key, 13);
  assert.deepEqual([...narrow.series[0].values], [...narrow.buckets].map(({ key }) => key));
  assert.equal(card._fittingChart(chart(1, 14)).buckets.length, 14);
  card._hass.locale = { language: "de-DE" };
  assert.equal(card._formatAxis(1000, 2000), "1.000");
  assert.equal(card._formatAxis(2.5, 5), "2,5");
  assert.equal(card._formatAxis(0.25, 1), "0,25");
  assert.match(card._renderMetric({ key: "production", label: "x", display: "1", available: true }), /<button[^>]*aria-pressed="false"/);
});

test("month boundary keeps previous month total and starts current month from live day", () => {
  const card = createCard("2026-06-01T12:00:00.000Z", 2);
  const rows = [
    stateRow("2026-05-29", 0),
    stateRow("2026-05-30", 4),
    stateRow("2026-05-31", 9),
    stateRow("2026-06-01", 99),
  ];

  const chart = chartFor(card, "month", rows);
  assert.deepEqual(bucketKeys(chart), ["2026-05", "2026-06"]);
  assert.deepEqual(values(chart), [13, 2]);
  assert.equal(card._headlineStatValue("month", entityID).value, 2);
});

test("year boundary keeps previous year total and starts current year from live day", () => {
  const card = createCard("2027-01-01T12:00:00.000Z", 2);
  const rows = [
    stateRow("2026-12-30", 0),
    stateRow("2026-12-31", 5),
    stateRow("2027-01-01", 99),
  ];

  const chart = chartFor(card, "year", rows);
  assert.deepEqual(bucketKeys(chart), ["2026", "2027"]);
  assert.deepEqual(values(chart), [5, 2]);
  assert.equal(card._headlineStatValue("year", entityID).value, 2);
});

test("missing live state and no recorder rows leaves the chart empty", () => {
  const card = createCard("2026-05-16T12:00:00.000Z", NaN);
  const chart = card._chartDisplay("month", card._metricDefinitions());

  assert.equal(chart.buckets.length, 0);
  assert.equal(chart.series.length, 0);
  assert.equal(card._statisticsStatus("month"), "Statistics unavailable");
});

test("recorder requests use daily statistics for every view", () => {
  const card = createCard("2026-05-16T12:00:00.000Z", 3);
  let request;
  card._period = "year";
  card._hass.callWS = (nextRequest) => {
    request = nextRequest;
    return Promise.resolve({});
  };

  card._ensureStatistics();

  assert.equal(request.period, "day");
  assert.deepEqual(Array.from(request.types), ["min", "max", "state", "change", "sum"]);
});

test("rendered bars expose bucket metadata and keyboard focus", () => {
  const card = createCard("2026-05-16T12:00:00.000Z", 7);
  card._hass.locale = { language: "en-US", date_format: "DMY" };
  const chart = card._chartDisplay("day", card._metricDefinitions());
  const markup = card._renderChart(chart);

  assert.match(markup, /data-bucket-index="0"/);
  assert.match(markup, /data-series-key="production"/);
  assert.match(markup, /tabindex="0"/);
  assert.match(markup, /role="img"/);
  assert.match(markup, /aria-label="16\/05, Production, 7\.00 kWh"/);
  assert.match(markup, />16\/05<\/text>/);
  assert.match(markup, /class="chart-tooltip hidden"/);
});

test("tooltip heading uses the same localized bucket label as the axis", () => {
  const card = createCard("2026-05-16T12:00:00.000Z", 7);
  card._hass.locale = { language: "en-US", date_format: "DMY" };
  const chart = card._chartDisplay("day", card._metricDefinitions());
  const tooltip = {
    innerHTML: "",
    classList: { remove() {} },
    getBoundingClientRect: () => ({ width: 120, height: 60 }),
    style: {},
  };
  const wrapper = {
    getBoundingClientRect: () => ({ left: 0, top: 0, width: 720, height: 230 }),
  };
  card.shadowRoot = {
    querySelector: (selector) => (selector === ".chart-tooltip" ? tooltip : selector === ".chart-wrap" ? wrapper : null),
  };

  card._showChartTooltip({ clientX: 100, clientY: 100 }, chart, 0);

  assert.match(tooltip.innerHTML, /class="tooltip-title">16\/05<\/div>/);
});

test("tooltip rows include all configured metrics with color, label, and formatted value", () => {
  const card = createMultiMetricCard("2026-05-16T12:00:00.000Z", {
    production: 12.34,
    consumption: 8.9,
    to_grid: 1.2,
    from_grid: 0.4,
    to_battery: 2.5,
    from_battery: 3.6,
  });
  const chart = card._chartDisplay("day", card._metricDefinitions());
  const rows = card._tooltipRows(chart, 0);

  assert.equal(rows.length, 6);
  assert.deepEqual(
    Array.from(rows, (row) => row.label),
    ["Production", "Consumption", "To Grid", "From Grid", "To Battery", "From Battery"],
  );
  assert.deepEqual(
    Array.from(rows, (row) => row.color),
    ["#e8a200", "#87919a", "#8b67e0", "#3b86f0", "#16a765", "#0e7c7b"],
  );
  assert.deepEqual(
    Array.from(rows, (row) => row.display),
    ["12.3 kWh", "8.90 kWh", "1.20 kWh", "0.40 kWh", "2.50 kWh", "3.60 kWh"],
  );
});

test("tooltip rows omit missing bucket values", () => {
  const card = createMultiMetricCard("2026-05-16T12:00:00.000Z", {
    production: 12.34,
    to_grid: 1.2,
  });
  const chart = card._chartDisplay("day", card._metricDefinitions());
  const rows = card._tooltipRows(chart, 0);

  assert.deepEqual(
    Array.from(rows, (row) => row.label),
    ["Production", "To Grid"],
  );
});

test("verified plant totals drive signed nodes and battery direction independently of routes", () => {
  const card = new FlowCard();
  const metrics = {}, entities = {}, states = {};
  card._config = { entities, source_policy: { mapping_id: "plant", metrics } };
  card._hass = { states };
  const flow = numericValue => ({ numericValue, unit: "W", available: true, numericValid: true });
  const flows = { pv_to_load_power: flow(0), grid_to_load_power: flow(0), pv_to_grid_power: flow(0),
    battery_to_load_power: flow(0), pv_to_battery_power: flow(0) };
  for (const [solar, grid, battery, home, status] of [
    [89, 2, 0, 91, "Idle"], [0, -2, 176, 174, "Discharging"], [800, -200, -300, 300, "Battery charging"]
  ]) {
    for (const [key, value] of Object.entries({solar_power: solar, grid_power: grid, battery_power: battery, load_power: home})) {
      const entity = entities[key] = "sensor." + key;
      metrics[key === "solar_power" ? "pv_power" : key] = { entity_id: entity, source_kind: "plant_direct",
        selection_origin: "automatic", verification: "verified", display_decision: "normal", reason: "verified" };
      states[entity] = { state: String(value), attributes: { unit_of_measurement: "W" } };
    }
    const nodes = card._nodeDisplays(flows);
    assert.deepEqual([nodes.solar, nodes.grid, nodes.battery, nodes.home].map(n => n.numericValue), [solar, grid, battery, home]);
    assert.equal(nodes.batteryStatus, status);
  }
  flows.battery_to_load_power = flow(100);
  assert.equal(card._nodeDisplays(flows).batteryStatus, "Direction unavailable");
});

test("matcher 7 reset uses the upgraded plant default across all live bindings", async () => {
  const { config, dashboard } = sourceSaveFixture();
  const key = "load_power";
  const direct = "sensor.load_power_map";
  const manual = "sensor.manual";
  const policy = { entity_id: manual, selection_origin: "manual", verification: "verified", display_decision: "normal", source_kind: "device", reason: "verified" };
  config.defaults = { [key]: direct };
  config.pinned_defaults = { ...config.defaults };
  config.overrides = { [key]: manual };
  config.candidates = { [key]: [{ entity_id: direct, verification: "verified", source_kind: "plant_direct", confidence: "high", compatibility: "compatible" }] };
  config.metrics = [{ key, group: "live_power", default: direct, ...policy, validation: { schema_version: 2, rules: [] } }];
  config.bindings = { [key]: config.bindings.p13112.map(path => path.replace("p13112", key)) };
  dashboard.views[1].cards[0] = { type: "custom:gosungrow-source-mapping-card-v1", ...structuredClone(config) };
  for (const display of dashboard.views[0].cards.slice(0, 2)) {
    display.entity = manual;
    display.source_policy.metrics = { [key]: { ...policy } };
  }
  const card = new SourceCard();
  card.setConfig(config);
  let saved;
  card.hass = { user: { is_admin: true }, states: { [direct]: { state: "0", attributes: { unit_of_measurement: "kW" } } },
    callWS: transactionalWS(dashboard, value => { saved = value; }) };
  await card._save(key, null);
  for (const path of config.bindings[key]) assert.equal(card._getPointer(saved, path), direct);
  assert.equal(card._config.metrics[0].source_kind, "plant_direct");
  assert.equal(card._config.metrics[0].selection_origin, "automatic");
});

function liveCardConfig(states) {
  const policy = {entity_id:"sensor.soc", selection_origin:"automatic", verification:"verified",
    display_decision:"normal", source_kind:"device", reason:"verified"};
  const cfg = {entities:{battery_soc:"sensor.soc"}, live_data:{schema:1,enabled:true},
    source_policy:{mapping_id:"source-0123456789ab",metrics:{p13141:policy}}};
  for (const [key,metric] of Object.entries({solar_power:"pv_power",grid_power:"grid_power",battery_power:"battery_power",load_power:"load_power"})) {
    const entity = "sensor."+key;
    cfg.entities[key]=entity;
    states[entity]={state:"9",attributes:{unit_of_measurement:"kW"}};
    cfg.source_policy.metrics[metric]={...policy,entity_id:entity};
  }
  return cfg;
}

test("admin demand is visible, shared, transient and respects the restart barrier", async () => {
  const events = {}, calls = [], timers = new Map();
  let time = Date.now(), viewer = 0;
  Object.assign(sandbox, {
    Date: class extends Date { static now() { return time; } },
    performance: {now: () => time},
    crypto: {getRandomValues: b => b.fill(++viewer)},
    document: {visibilityState:"visible", addEventListener(){}, removeEventListener(){}},
    setInterval(fn, ms) { timers.set(fn, ms); return fn; },
    setTimeout(fn, ms) { timers.set(fn, ms); return fn; },
    clearInterval: fn => timers.delete(fn), clearTimeout: fn => timers.delete(fn),
  });
  const flush = () => new Promise(resolve => setImmediate(resolve));
  const prefix = "GoSungrow/live/v1/source-0123456789ab/";
  const hass = {
    user:{is_admin:false}, services:{mqtt:{publish:{}}},
    connection:{async subscribeMessage(fn, {topic}) {
      events[topic] = fn;
      return () => { if (events[topic] === fn) delete events[topic]; };
    }},
    async callService(domain, service, body) {
      assert.equal(domain, "mqtt"); assert.equal(service, "publish");
      assert.deepEqual(Object.keys(body).sort(), ["payload","qos","retain","topic"]);
      assert.equal(body.topic, prefix+"demand"); assert.equal(body.retain, false);
      assert.equal(body.qos, 0);
      const payload = JSON.parse(body.payload);
      assert.deepEqual(payload, {schema:1, action:"active", viewer:payload.viewer});
      assert.match(payload.viewer, /^[a-f0-9]{32}$/);
      assert.equal(Object.keys(events).length, 2);
      calls.push(JSON.parse(body.payload));
    },
    states: {"sensor.soc":{state:"80", attributes:{unit_of_measurement:"%"}}},
    locale:{language:"de"}
  };
  const cfg = liveCardConfig(hass.states), policy = cfg.source_policy.metrics.p13141;
  const cards = [new FlowCard(),new FlowCard()];
  for (const card of cards) {
    card.isConnected = true; card.connectedCallback(); card._visible = true;
    card.setConfig(cfg); card.hass = hass;
  }
  await flush(); assert.equal(calls.length, 0);
  hass.user.is_admin = true;
  cards.forEach(card => card.hass = hass);
  await flush(); assert.equal(calls.length, 1);
  const c = cards[0];
  const send = (kind, body, retain=false) => events[prefix+kind]({topic:prefix+kind, retain, payload: JSON.stringify({schema:1,...body})});
  const data = {schema:2,metrics:{battery_soc:2.2,pv_power:1,grid_power:-0.3,battery_power:0,load_power:0.6,pv_to_grid_power:0.3,pv_to_load_power:0.6},measured_at:new Date(time-1000).toISOString(),received_at:new Date(time).toISOString(),sent_at:new Date(time).toISOString()};
  send("data", data, true); assert.equal(c._showLive,false);
  send("data", {...data,schema:1}); assert.equal(c._showLive,false);
  send("data", {...data,metrics:{battery_soc:42}}); assert.equal(c._showLive,false);
  send("data", data);
  assert.match(c.shadowRoot.innerHTML,/• Live/);
  assert.equal(c._liveDiagram().nodes.home.numericValue,0.6);
  assert.equal(c._liveDiagram().flows.pv_to_grid_power.numericValue,0.3);
  assert.match(c.shadowRoot.innerHTML, /data-edge="pv_to_battery_power"><path class="edge-base"/);
  assert.ok(!isActive(c.shadowRoot.innerHTML, "pv_to_battery_power"));
  assert.equal(c._liveDiagram().flows.pv_to_battery_power, undefined);
  assert.equal(c._liveDiagram().nodes.batterySoc.numericValue,2.2);
  time += 1000;
  send("data", {...data, measured_at: new Date(time - 1000).toISOString(), received_at: new Date(time).toISOString(), sent_at: new Date(time).toISOString(), metrics: {
    battery_soc: 16, pv_power: 0, grid_power: 0.001, battery_power: 0.153, load_power: 0.154,
    grid_to_load_power: 0.001, battery_to_load_power: 0.153,
  }});
  const { grid, home, battery } = c._liveDiagram().nodes;
  assert.deepEqual([grid.formatted, home.formatted, battery.formatted], ["1 W", "154 W", "153 W"]);
  assert.equal(hass.states["sensor.soc"].state,"80");
  policy.selection_origin = "manual"; assert.equal(c._liveDiagram(),null);
  policy.selection_origin = "automatic";
  for (const [fn,ms] of [...timers]) if (ms===30000) await fn();
  assert.equal(calls.length,2);
  assert.deepEqual(calls[0], calls[1]);
  for (const [fn,ms] of [...timers]) if (ms===44000) fn();
  assert.match(c.shadowRoot.innerHTML,/Live unterbrochen/);
  cards[1].disconnectedCallback();
  send("status",{status:"standard",paused_until:new Date(time+300000).toISOString()});
  assert.match(c.shadowRoot.innerHTML,/live-restart" disabled/);
  time += 301000;
  c._visible = false; c._syncLive(); c._visible = true; c._syncLive();
  await flush(); assert.equal(calls.length,2);
  c._restartLive(cfg.source_policy.mapping_id); await flush();
  assert.equal(calls.length,3); assert.notEqual(calls[0].viewer,calls[2].viewer);
  sandbox.document.visibilityState="hidden"; c._syncLive(); await flush();
  assert.equal(Object.keys(events).length,0); assert.equal(c._live,null);
  c.disconnectedCallback();
});

test("live age is independent of the offset between app and browser clocks", async () => {
  const start = Date.parse("2026-12-30T12:00:00Z"), transfer = 20;
  // The app clock is the true time. The browser has a wall clock and a tick counter.
  let app = start, offset = 0, asleep = 0, timers = new Map(), viewer = 0;
  Object.assign(sandbox, {
    Date: class extends Date { static now() { return app + offset; } },
    performance: {now: () => app - start - asleep},
    crypto: {getRandomValues: b => b.fill(++viewer)},
    document: {visibilityState:"visible", addEventListener(){}, removeEventListener(){}},
    setInterval: () => 0, clearInterval() {},
    setTimeout(fn, ms) { timers.set(fn, app + ms); return fn; }, clearTimeout: fn => timers.delete(fn),
  });
  const iso = ms => new Date(ms).toISOString();
  const advance = ms => {
    app += ms;
    for (const [fn, due] of [...timers]) if (due <= app) { timers.delete(fn); fn(); }
  };
  const open = async () => {
    const events = {}, states = {"sensor.soc":{state:"80", attributes:{unit_of_measurement:"%"}}};
    timers = new Map();
    const card = new FlowCard();
    card.isConnected = true; card.connectedCallback(); card._visible = true;
    card.setConfig(liveCardConfig(states));
    card.hass = {user:{is_admin:true}, services:{mqtt:{publish:{}}}, locale:{language:"de"}, states, async callService() {},
      connection:{async subscribeMessage(fn, {topic}) { events[topic] = fn; return () => {}; }}};
    await new Promise(resolve => setImmediate(resolve));
    const topic = "GoSungrow/live/v1/source-0123456789ab/data";
    const send = (pv, times) => {
      const payload = JSON.stringify({schema:2, metrics:{battery_soc:50,pv_power:pv,grid_power:0,battery_power:0,load_power:pv}, ...times});
      advance(transfer);
      events[topic]({topic, retain:false, payload});
    };
    const shown = () => { card._render(); return card._liveDiagram()?.nodes.solar.numericValue; };
    return {card, send, shown};
  };

  for (offset of [0, -250, 250, -5000, 5000, -60000, 60000]) {
    const {card, send, shown} = await open();
    let measured;
    for (const pv of [1, 2, 3]) {
      advance(10000);
      measured = app - 2000;
      send(pv, {measured_at:iso(measured), received_at:iso(app), sent_at:iso(app)});
      assert.equal(shown(), pv, `reading ${pv} with browser offset ${offset}`);
    }
    // A repeat must not move the expiry.
    advance(30000);
    send(4, {measured_at:iso(measured), received_at:iso(measured + 2000), sent_at:iso(app)});
    assert.equal(shown(), 3);
    advance(measured + 45000 + transfer - 1 - app);
    assert.equal(shown(), 3, `early expiry with browser offset ${offset}`);
    advance(1);
    assert.equal(shown(), undefined, `late expiry with browser offset ${offset}`);
    assert.match(card.shadowRoot.innerHTML, /Live unterbrochen/);
    card.disconnectedCallback();
  }

  offset = -250;
  const invalid = await open();
  for (const times of [
    {measured_at:iso(app - 45000), received_at:iso(app - 44000), sent_at:iso(app)},
    {measured_at:iso(app - 2000), received_at:iso(app)},
    {measured_at:iso(app - 2000), received_at:iso(app), sent_at:iso(app - 1)},
    {measured_at:iso(app + 1), received_at:iso(app), sent_at:iso(app + 2)},
  ]) {
    invalid.send(1, times);
    assert.equal(invalid.shown(), undefined);
  }
  invalid.card.disconnectedCallback();

  // Neither a browser clock set back nor device sleep may extend the lifetime.
  for (const change of [() => { offset -= 3600000; }, () => { asleep += 43000; }]) {
    offset = 0;
    const {card, send, shown} = await open();
    send(1, {measured_at:iso(app - 2000), received_at:iso(app), sent_at:iso(app)});
    assert.equal(shown(), 1);
    change();
    timers.clear(); // Cover the age check without the expiry timer.
    advance(43000);
    assert.equal(shown(), undefined);
    card.disconnectedCallback();
  }
});

test("individual power formatting preserves precision until display", () => {
  const card = new FlowCard();
  card._locale = () => "de-DE";
  for (const [value, expected] of [[0, "0 W"], [-0.0001, "0 W"], [-0.0525, "-53 W"],
    [0.163, "163 W"], [0.9996, "1.000 W"], [1, "1,00 kW"], [-1, "-1,00 kW"]]) {
    assert.equal(card._formatNumber(value, "kW"), expected);
  }
  assert.equal(card._formatNumber(1250, "W"), "1,25 kW");
  assert.equal(card._formatNumber(0.25, "kWh"), "0,25 kWh");
  assert.equal(card._formatNumber(27, "%"), "27 %");
});

test("flow keeps strokes outside nodes and labels on their connection at every width", () => {
  const card = new FlowCard();
  assert.equal(card.getGridOptions().rows, "auto");
  for (const width of [320, 390, 699, 700, 940, 1366]) {
    card.getBoundingClientRect = () => ({ width });
    const layout = card._layout(card._width());
    assert.equal(layout.compact, width < 700);
    const { solar, home, grid, battery } = layout.nodes;
    assert.ok(home.r > solar.r && solar.x === home.x && solar.y < home.y);
    assert.ok(grid.x < home.x && battery.x > home.x && grid.y === battery.y);
    assert.equal(grid.y > home.y, layout.compact);
    for (const node of Object.values(layout.nodes)) assert.ok(node.x - node.r >= 0 && node.x + node.r <= width);
    const strokeRadius = (2.5 + 6 * 0.9) / 2;
    for (const [key, edge] of Object.entries(layout.edges)) {
      const [x0, y0, x1, y1, x2, y2, x3, y3] = edge.path.match(/[\d.]+/g).map(Number);
      for (let t = 0; t <= 1; t += 0.02) {
        const at = (a, b, c, d) => (1 - t) ** 3 * a + 3 * (1 - t) ** 2 * t * b + 3 * (1 - t) * t ** 2 * c + t ** 3 * d;
        const x = at(x0, x1, x2, x3), y = at(y0, y1, y2, y3);
        for (const [name, node] of Object.entries(layout.nodes)) {
          assert.ok(Math.hypot(x - node.x, y - node.y) >= node.r + strokeRadius, `${width} ${key} touches ${name}`);
        }
      }
    }
  }
});

test("flow retains six paths and activates at the first displayed watt", () => {
  for (const compact of [false, true]) {
    const card = createBatteryFlowCard(compact);
    assert.equal(card.shadowRoot.innerHTML.match(/<g[^>]* data-edge="\w+"><path class="edge-base"|<path class="edge-active"/g).length, 6);
    const key = "grid_to_load_power";
    const edge = card._layout(card._width()).edges[key];
    for (const watts of [null, 0, 0.49, 0.5, 1, 5, 10, 1500]) {
      for (const unit of ["W", "kW"]) {
        const value = unit === "W" ? watts : watts / 1000;
        const display = watts === null ? undefined : card._displayFromValue(value, unit, null, true);
        const html = card._renderEdge(key, edge, display);
        assert.equal(html.includes("edge-flow"), watts >= 0.5);
        assert.equal(html.includes("edge-base"), !(watts >= 0.5));
        assert.equal(Boolean(card._renderEdgeLabel(key, edge, display)), watts >= 0.5);
      }
    }
    const speed = (watts) => Number(card._renderEdge(key, edge, card._displayFromValue(watts, "W", null, true)).match(/data-speed="([\d.]+)"/)[1]);
    assert.ok(speed(100) < speed(1000) && speed(1000) < speed(5000));
    assert.equal(card._displayFromValue(-0.001, "kW", null, true).formatted, "-1 W");
  }
});

test("grid charging is an operand and a labeled route only where it is configured", () => {
  const power = (value) => ({ state: String(value), attributes: { unit_of_measurement: "kW" } });
  const values = { pv_to_load_power: 0, pv_to_battery_power: 0, pv_to_grid_power: 0, grid_to_load_power: 1.8, grid_to_battery_power: 1.2, battery_to_load_power: 0 };
  for (const configured of [true, false]) {
    const entities = Object.fromEntries(Object.keys(values).filter((key) => configured || key !== "grid_to_battery_power").map((key) => [key, `sensor.${key}`]));
    const card = new FlowCard();
    card._config = { entities };
    card._hass = { locale: { language: "en-US" }, states: Object.fromEntries(Object.entries(values).map(([key, value]) => [`sensor.${key}`, power(value)])) };
    const flows = card._flowDisplays();
    const nodes = card._nodeDisplays(flows);
    assert.equal(nodes.home.formatted, "1.80 kW");
    assert.equal(nodes.grid.formatted, configured ? "3.00 kW" : "1.80 kW");
    assert.equal(nodes.battery.formatted, configured ? "-1.20 kW" : "0 W");
    assert.equal(nodes.batteryStatus, configured ? "Battery charging" : "Idle");
    const edge = card._layout(900).edges.grid_to_battery_power;
    assert.equal(edge.color, "import");
    assert.equal(card._renderEdgeLabel("grid_to_battery_power", edge, flows.grid_to_battery_power).includes("1.20 kW"), configured);
  }
});

const plantKinds = { solar_power: "pv_power", load_power: "load_power", grid_power: "grid_power", battery_power: "battery_power" };
const routeKeys = ["pv_to_load_power", "pv_to_grid_power", "pv_to_battery_power", "grid_to_load_power", "grid_to_battery_power", "battery_to_load_power"];

// Plant totals and route sensors with their own values, as in a managed dashboard.
function plantCard(nodes, { units = {}, stamp } = {}) {
  const values = { ...nodes, battery_soc: 50, ...Object.fromEntries(routeKeys.map((key) => [key, 0.111])) };
  const metrics = {}, entities = {}, states = {};
  for (const [key, value] of Object.entries(values)) {
    const metric = key === "battery_soc" ? "p13141" : plantKinds[key] || key;
    entities[key] = `sensor.${key}`;
    metrics[metric] = { entity_id: entities[key], selection_origin: "automatic", verification: "verified", display_decision: "normal", source_kind: key.includes("_to_") ? "device" : "plant_direct", reason: "verified" };
    states[entities[key]] = { state: String(value), last_updated: stamp, attributes: { unit_of_measurement: key === "battery_soc" ? "%" : units[key] || "kW" } };
  }
  const card = new FlowCard();
  card._config = { entities, source_policy: { mapping_id: "source-0123456789ab", metrics } };
  card._hass = { locale: { language: "en-US" }, states };
  return card;
}
const plantWatts = (card) => Object.fromEntries(Object.entries(card._plantFlows()).map(([key, { numericValue }]) => [key, Math.round(numericValue)]));

test("standard routes follow the plant readings shown in the nodes", () => {
  const routes = (solar, home, grid, battery) => {
    const all = plantWatts(plantCard({ solar_power: solar, load_power: home, grid_power: grid, battery_power: battery }));
    return Object.fromEntries(Object.entries(all).filter(([, watts]) => watts));
  };
  assert.deepEqual(routes(0, 1.26, -0.005, 1.27), { battery_to_load_power: 1260, battery_to_grid_power: 5 });
  assert.deepEqual(routes(5, 1, -2, -2), { pv_to_grid_power: 2000, pv_to_battery_power: 2000, pv_to_load_power: 1000 });
  assert.deepEqual(routes(1, 2, 3, -2), { pv_to_battery_power: 1000, grid_to_battery_power: 1000, grid_to_load_power: 2000 });
  assert.deepEqual(routes(3, 2, -6, 5), { pv_to_grid_power: 3000, battery_to_grid_power: 3000, battery_to_load_power: 2000 });
  const mixed = plantCard({ solar_power: 800, load_power: 1, grid_power: 0.2, battery_power: 0 }, { units: { solar_power: "W" } });
  assert.equal(plantWatts(mixed).pv_to_load_power, 800);
  const noBattery = plantCard({ solar_power: 2, load_power: 0.5, grid_power: -1.5 });
  assert.equal(plantWatts(noBattery).pv_to_load_power, 500);

  let seed = 7;
  const random = (limit) => (seed = seed * 16807 % 2147483647) % limit;
  for (let round = 0; round < 2000; round += 1) {
    const solar = random(2) * random(8000), battery = (random(3) - 1) * random(5000), loss = random(50);
    const home = random(6000), grid = home + loss - solar - battery;
    const card = plantCard({ solar_power: solar / 1000, load_power: home / 1000, grid_power: grid / 1000, battery_power: battery / 1000 });
    const flows = card._plantFlows();
    const sum = (...keys) => keys.reduce((total, key) => total + flows[key].numericValue, 0);
    assert.ok(Object.values(flows).every(({ numericValue }) => numericValue >= 0));
    const supplied = sum("pv_to_load_power", "grid_to_load_power", "battery_to_load_power");
    // Without solar and discharge nothing but a loss can remain unexplained.
    assert.ok(Math.abs(supplied - home) < 0.01 || (!solar && battery <= 0 && home - supplied <= 50), JSON.stringify({ solar, battery, home, grid, supplied }));
  }
});

test("standard routes keep their sensors when the plant readings cannot explain them", () => {
  const nodes = { solar_power: 0, load_power: 1, grid_power: 1, battery_power: 0 };
  const changes = {
    "contradicting balance": (card) => { card._hass.states["sensor.load_power"].state = "1.3"; },
    "manual route": (card) => { card._config.source_policy.metrics.pv_to_load_power.selection_origin = "manual"; },
    "manual node": (card) => { card._config.source_policy.metrics.load_power.selection_origin = "manual"; },
    "changed automatic source": (card) => { card._config.automatic_entities = { grid_to_load_power: "sensor.other" }; },
    "withheld route": (card) => { Object.assign(card._config.source_policy.metrics.pv_to_load_power, { verification: "unverified", display_decision: "withheld" }); },
    "missing reading": (card) => { card._hass.states["sensor.battery_power"].state = "unavailable"; },
    "device reading": (card) => { card._config.source_policy.metrics.grid_power.source_kind = "device"; },
  };
  assert.ok(plantCard(nodes)._plantFlows());
  for (const [name, change] of Object.entries(changes)) {
    const card = plantCard(nodes);
    change(card);
    assert.equal(card._plantFlows(), null, name);
  }
});

test("battery export uses the shared connection in the opposite direction", () => {
  for (const width of [390, 1100]) {
    const card = plantCard({ solar_power: 0, load_power: 1, grid_power: -2, battery_power: 3 });
    card.shadowRoot = { innerHTML: "", querySelectorAll: () => [] };
    card._width = () => width;
    card._render();
    const html = card.shadowRoot.innerHTML, layout = card._layout(width);
    assert.match(html, /class="flow-export" data-edge="battery_to_grid_power"/);
    assert.ok(!html.includes('data-edge="grid_to_battery_power"'));
    assert.ok(html.includes("2.00 kW"));
    assert.equal(new Set(html.match(/data-edge="\w+"/g)).size, 6);
    const ends = (path) => path.match(/[\d.]+ [\d.]+/g);
    assert.deepEqual([...ends(layout.batteryToGrid.path)].reverse(), [...ends(layout.edges.grid_to_battery_power.path)]);
  }
});

test("opening, live, regular updates and interruption never mix or drop a fresh view", async () => {
  const start = Date.parse("2027-01-01T12:00:00Z"), timers = new Map();
  let now = start;
  const saved = { Date: sandbox.Date, performance: sandbox.performance, setTimeout: sandbox.setTimeout, clearTimeout: sandbox.clearTimeout, setInterval: sandbox.setInterval, clearInterval: sandbox.clearInterval, document: sandbox.document, crypto: sandbox.crypto };
  Object.assign(sandbox, {
    Date: class extends Date { static now() { return now; } },
    performance: { now: () => now },
    crypto: { getRandomValues: (bytes) => bytes.fill(9) },
    document: { visibilityState: "visible", addEventListener() {}, removeEventListener() {} },
    setInterval: () => 0, clearInterval() {},
    setTimeout(fn, ms) { timers.set(fn, now + ms); return fn; }, clearTimeout: (fn) => timers.delete(fn),
  });
  const advance = (ms) => { now += ms; for (const [fn, due] of [...timers]) if (due <= now) { timers.delete(fn); fn(); } };
  const iso = (at) => new Date(at).toISOString();
  const card = plantCard({ solar_power: 0, load_power: 0.8, grid_power: 0, battery_power: 0.8 }, { stamp: iso(start - 240000) });
  const { _config: config, _hass: base } = card, events = {};
  config.live_data = { schema: 1, enabled: true };
  base.locale.language = "de";
  base.states["sensor.battery_to_load_power"].state = "0.65";
  card.isConnected = true;
  card.connectedCallback();
  card._visible = true;
  card.setConfig(config);
  card.hass = { ...base, user: { is_admin: true }, services: { mqtt: { publish: {} } }, async callService() {},
    connection: { async subscribeMessage(fn, { topic }) { events[topic.split("/").pop()] = fn; return () => {}; } } };
  await new Promise((resolve) => setImmediate(resolve));
  const html = () => card.shadowRoot.innerHTML;
  const shown = (key) => { const live = card._liveDiagram(); const flows = live?.flows ?? card._plantFlows(); return [(live?.nodes ?? card._nodeDisplays(flows)).home.formatted, flows[key].formatted]; };
  const packet = (home) => events.data({ topic: "GoSungrow/live/v1/source-0123456789ab/data", payload: JSON.stringify({ schema: 2, measured_at: iso(now - 2000), received_at: iso(now), sent_at: iso(now),
    metrics: { battery_soc: 1, pv_power: 0, load_power: home, grid_power: -0.005, battery_power: home + 0.01, battery_to_load_power: home, battery_to_grid_power: 0.005, grid_to_load_power: 0 } }) });
  const regular = (key, value) => { base.states[`sensor.${key}`] = { ...base.states[`sensor.${key}`], state: String(value), last_updated: iso(now) }; card.hass = { ...card._hass, states: { ...base.states } }; };

  const time = new Intl.DateTimeFormat("de", { hour: "2-digit", minute: "2-digit" }).format(start - 240000);
  assert.ok(html().includes(`Verbinde … · Werte von ${time}`));
  assert.match(html(), /class="shell[^"]* waiting"/);
  assert.deepEqual(shown("battery_to_load_power"), ["800 W", "800 W"]);

  advance(5000);
  packet(1.26);
  assert.match(html(), /• Live/);
  assert.doesNotMatch(html(), / waiting"|Werte von/);
  for (const [key, value] of [["load_power", 0.9], ["battery_power", 0.9], ["battery_to_load_power", 0.7]]) {
    advance(1000);
    regular(key, value);
    assert.match(html(), /• Live/, key);
    assert.deepEqual(shown("battery_to_load_power"), ["1,26 kW", "1,26 kW"]);
  }
  packet(1.3);
  assert.deepEqual(shown("battery_to_load_power"), ["1,30 kW", "1,30 kW"]);

  advance(43000);
  assert.match(html(), /Live unterbrochen · Werte von/);
  assert.doesNotMatch(html(), / waiting"/);
  assert.deepEqual(shown("battery_to_load_power"), ["900 W", "900 W"]);
  for (const [language, text] of [["en", "Values from"], ["sv", "Värden från"], ["es", "Valores de las"]]) {
    card._hass.locale = { language };
    assert.ok(card._liveIndicator().includes(text), language);
  }
  card.disconnectedCallback();
  Object.assign(sandbox, saved);
});

const TodayCard = registry.get("gosungrow-energy-today-card-v1");
const ChartCard = registry.get("gosungrow-history-chart-card-v1");
const render = (card) => { let body = ""; card.shadowRoot = {}; card._paint = (markup) => { body = markup; }; card._render(); return body; };

function todayCard(values, { units = {}, source_policy } = {}) {
  const card = new TodayCard();
  card._config = { entities: Object.fromEntries(Object.keys(values).map((key) => [key, `sensor.${key}`])), source_policy };
  card._hass = { locale: { language: "en-US" }, states: Object.fromEntries(Object.entries(values).map(([key, value]) => [`sensor.${key}`, { state: String(value), attributes: { unit_of_measurement: units[key] || (key === "battery_soc" ? "%" : "kWh") } }])) };
  return render(card);
}
const shares = (body) => [...body.matchAll(/<i style="width:([\d.]+)%/g)].map((match) => Number(match[1]));

test("today's balance shows shares, an honest remainder and the charge level", () => {
  const body = todayCard({ production: 10, pv_to_home: 4, pv_to_battery: 3000, feed_in: 2, consumption: 6, battery_discharge: 3, grid_import: 5, battery_soc: 64 }, { units: { pv_to_battery: "Wh" } });
  assert.deepEqual(shares(body), [40, 30, 20, 10, 33.33, 25, 41.67, 64]);
  assert.equal(body.match(/Not assigned/g).length, 1);
  assert.match(body, /Not assigned<span class="value">1\.00 kWh/);
  assert.match(body, /Consumption<\/span><span class="value">6\.00 kWh/);
  assert.match(body, /64 %/);
});

test("today's balance keeps missing, zero and withheld values apart", () => {
  const missing = todayCard({ production: 10, pv_to_home: "unavailable", pv_to_battery: 0, feed_in: 2 });
  assert.match(missing, /Direct To Home<span class="value">–/);
  assert.match(missing, /Into Battery<span class="value">0\.00 kWh/);
  assert.ok(!missing.includes("Not assigned"));
  assert.ok(!missing.includes("Battery Level") && !missing.includes("Out Of Battery"));
  const policy = (metric, decision) => ({ [metric]: { entity_id: { p13112: "sensor.production", p13173: "sensor.feed_in" }[metric], selection_origin: "automatic", verification: decision === "normal" ? "verified" : "unverified", display_decision: decision, reason: "Review" } });
  const withheld = todayCard({ production: 10, feed_in: 2 }, { source_policy: { mapping_id: "source-test", metrics: { ...policy("p13112", "normal"), ...policy("p13173", "withheld") } } });
  assert.match(withheld, /Source withheld/);
  assert.match(withheld, /Feed-in<span class="value">–/);
  assert.deepEqual(shares(withheld), []);
});

function chartCard(entities, history, states, now, config = {}) {
  const card = new ChartCard();
  card._now = () => now;
  card._width = () => 500;
  card._series = entities;
  card._config = { entities, hours_to_show: 24, ...config };
  card._history = history;
  card._hass = { locale: { language: "en-US" }, states };
  return card;
}

test("history chart holds values, breaks gaps, converts units and splits the sign", () => {
  const now = Date.parse("2026-05-16T12:00:00Z"), hour = 3600, at = (hours) => now / 1000 - hours * hour;
  const card = chartCard([{ entity: "sensor.grid", name: "Grid", color: "#3b86f0", negative_color: "#8b67e0" }, { entity: "sensor.pv", name: "PV", color: "#e8a200", fill: true }],
    { "sensor.grid": [{ s: "2", lu: at(24) }, { s: "unavailable", lu: at(12) }, { s: "-1", lu: at(6) }], "sensor.pv": [{ s: "0", lu: at(24) }, { s: "3000", lu: at(2) }] },
    { "sensor.grid": { state: "-1", attributes: { unit_of_measurement: "kW" }, last_updated: new Date(at(6) * 1000).toISOString() }, "sensor.pv": { state: "3000", attributes: { unit_of_measurement: "W" }, last_updated: new Date(at(2) * 1000).toISOString() } }, now);
  const points = card._points("sensor.grid", 1, now - 24 * 3600000, now);
  const runs = card._runs(points, now);
  assert.equal(runs.length, 2);
  assert.deepEqual(JSON.parse(JSON.stringify(runs[0])), [[now - 24 * 3600000, 2], [now - 12 * 3600000, 2]]);
  const pv = card._runs(card._points("sensor.pv", 0.001, now - 24 * 3600000, now), now)[0];
  assert.deepEqual(JSON.parse(JSON.stringify(pv.slice(0, 3))), [[now - 24 * 3600000, 0], [now - 2 * 3600000 - 300000, 0], [now - 2 * 3600000, 3]]);
  let body = render(card);
  assert.match(body, /url\(#below\)/);
  assert.match(body, /border-color:#8b67e0"><\/i><span>Grid<\/span><span class="value">-1\.00 kW/);
  assert.match(body, /PV<\/span><span class="value">3\.00 kW/);
  card._cursor = now - 20 * 3600000;
  body = render(card);
  assert.match(body, /Grid<\/span><span class="value">2\.00 kW/);
  assert.match(body, /PV<\/span><span class="value">0 W/);
});

test("history chart keeps a covered source visible and names the last change", () => {
  const now = Date.parse("2026-05-16T12:00:00Z"), at = (hours) => new Date(now - hours * 3600000).toISOString();
  const states = { "sensor.home": { state: "2", attributes: { unit_of_measurement: "kW" }, last_updated: at(1) }, "sensor.grid": { state: "2", attributes: { unit_of_measurement: "kW" }, last_updated: at(2) } };
  const card = chartCard([{ entity: "sensor.home", name: "Consumption", color: "#87919a", wide: true }, { entity: "sensor.grid", name: "Grid", color: "#3b86f0" }], {}, states, now);
  let body = render(card);
  assert.ok(body.indexOf('class="line wide"') < body.indexOf('style="stroke:#3b86f0"'));
  assert.equal(body.match(/class="line wide"/g).length, 1);
  assert.ok(body.includes(`Last change ${card._time(now - 3600000, now)}`));
  states["sensor.home"].last_updated = states["sensor.grid"].last_updated = at(48);
  assert.match(render(card), /Last change [A-Z][a-z]{2}/);
  states["sensor.home"].last_updated = states["sensor.grid"].last_updated = undefined;
  assert.doesNotMatch(render(card), /Last change/);
});

test("history chart fetches only its visible entities and reports missing history", async () => {
  const now = Date.now(), requests = [];
  const card = chartCard([{ entity: "sensor.soc", name: "SOC", color: "#16a765" }], null, { "sensor.soc": { state: "50", attributes: { unit_of_measurement: "%" }, last_updated: new Date(now).toISOString() } }, now);
  sandbox.document = { visibilityState: "visible" };
  sandbox.setTimeout = () => 1;
  sandbox.clearTimeout = () => {};
  card._fetchedAt = 0;
  card.isConnected = true;
  card._render = () => {};
  card._hass.callWS = async (request) => { requests.push(request); throw new Error("no history"); };
  card._visible = false;
  card._schedule();
  assert.equal(requests.length, 0);
  card._visible = true;
  card._schedule();
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(requests.length, 1);
  assert.equal(requests[0].type, "history/history_during_period");
  assert.deepEqual([...requests[0].entity_ids], ["sensor.soc"]);
  delete card._render;
  const body = render(card);
  assert.match(body, /History unavailable/);
  assert.match(body, /50 %/);
  assert.ok(!body.includes('class="line'));
});

test("cards beside each other in a sections view end at the same height", () => {
  const rows = vm.runInContext("goSungrowRows", sandbox);
  const before = new Set(rows.cards);
  rows.cards.clear();
  const view = (localName) => ({ localName });
  const place = (parent, top, natural, config = {}) => {
    const card = { parentNode: { host: parent }, _config: config, renders: 0, _render() { this.renders += 1; }, natural,
      getBoundingClientRect() { return { top, width: 300, height: this.natural + (this._grow || 0) }; } };
    rows.cards.add(card);
    return card;
  };
  const overview = view("hui-sections-view");
  const grow = (...cards) => cards.map((card) => card._grow || 0);
  const [balance, battery, daily] = [place(overview, 500, 367), place(overview, 500.4, 301), place(overview, 500, 389)];
  const alone = place(overview, 900, 250), masonry = place(view("hui-masonry-view"), 500, 100), other = place(view("hui-sections-view"), 500, 700);
  const fixed = place(overview, 500, 900, { grid_options: { rows: 6 } });
  rows.align();
  assert.deepEqual(grow(balance, battery, daily, alone, masonry, other, fixed), [22, 88, 0, 0, 0, 0, 0]);
  const renders = battery.renders;
  rows.align();
  assert.equal(battery.renders, renders, "settled heights cause no further work");
  daily.natural = 340;
  rows.align();
  assert.deepEqual(grow(balance, battery, daily), [0, 66, 27]);
  rows.cards.delete(balance);
  rows.cards.delete(daily);
  rows.align();
  assert.deepEqual(grow(battery), [0]);
  rows.cards.clear();
  before.forEach((card) => rows.cards.add(card));
});

test("additional height goes to the drawing and the spacing, not to the values", () => {
  const now = Date.parse("2026-05-16T12:00:00Z");
  const chart = chartCard([{ entity: "sensor.soc", name: "SOC", color: "#16a765" }], {}, { "sensor.soc": { state: "50", attributes: { unit_of_measurement: "%" }, last_updated: new Date(now).toISOString() } }, now);
  assert.match(render(chart), /style="height:220px" viewBox="0 0 500 220"/);
  chart._grow = 88;
  assert.match(render(chart), /style="height:308px" viewBox="0 0 500 308"/);
  const today = new TodayCard();
  today._config = { entities: { production: "sensor.a", consumption: "sensor.b", battery_soc: "sensor.c" } };
  today._hass = { states: {} };
  assert.doesNotMatch(render(today), /--spread:/);
  today._grow = 50;
  assert.match(render(today), /--spread:25\.0px/);
  today._config = { entities: { production: "sensor.a" } };
  assert.match(render(today), /padding-bottom:50\.0px/);
});

test("a sections view fits into the window where this stays readable", () => {
  const rows = vm.runInContext("goSungrowRows", sandbox);
  const before = new Set(rows.cards), saved = {};
  for (const name of ["window", "document", "getComputedStyle"]) saved[name] = sandbox[name];
  const heading = 36, gap = 24, first = 80;
  // Sections of two rows: [natural height, height the drawing can lose].
  const overview = (windowHeight, [upper, lower], { scrollY = 0, own, stacked } = {}) => {
    rows.cards.clear();
    const view = { localName: "hui-sections-view" }, layout = [];
    const section = (row, natural, give, managed = true) => {
      const element = { localName: "hui-section", parentNode: { host: view } };
      const cards = managed ? [{ parentNode: element, _config: {}, _give: give, _render() {} }] : [];
      layout.push({ element, row, natural, cards });
      cards.forEach((card) => rows.cards.add(card));
    };
    upper.forEach(([natural, give]) => section(0, natural, give));
    lower.forEach(([natural, give]) => section(1, natural, give));
    if (own) section(0, own, 0, false);
    const height = (entry) => heading + entry.natural + (entry.cards[0]?._grow || 0);
    const rowHeight = (row) => Math.max(...layout.filter((entry) => entry.row === row).map(height));
    const top = (row) => first - scrollY + (row ? rowHeight(0) + gap : 0);
    const box = (start, size) => ({ top: start, bottom: start + size, height: size, width: 300 });
    for (const entry of layout) {
      entry.element.getBoundingClientRect = () => box(top(entry.row), height(entry));
      entry.cards.forEach((card) => { card.getBoundingClientRect = () => box(top(entry.row) + heading, height(entry) - heading); });
    }
    if (stacked) {
      const card = { parentNode: layout[0].element, _config: {}, _render() {}, getBoundingClientRect: () => box(2000, 100) };
      rows.cards.add(card);
    }
    view.shadowRoot = { querySelectorAll: () => layout.map(({ element }) => element), querySelector: () => null };
    sandbox.window = { scrollY };
    sandbox.document = { documentElement: { clientHeight: windowHeight } };
    sandbox.getComputedStyle = () => ({ getPropertyValue: (name) => name === "--row-gap" ? ` ${gap}px` : "" });
    rows.align();
    const result = layout.filter(({ cards }) => cards.length).map(({ cards }) => cards[0]._grow || 0);
    rows.align();
    assert.deepEqual(layout.filter(({ cards }) => cards.length).map(({ cards }) => cards[0]._grow || 0), result, "heights settle");
    return { grow: result, end: top(1) + scrollY + rowHeight(1) + gap };
  };
  const plant = [[[400, 40], [380, 16]], [[340, 60], [300, 60]]];
  // Natural end: 80 + 436 + 24 + 376 + 24 = 940; the smallest heights save 40 and 60.
  assert.deepEqual(overview(940, plant), { grow: [0, 20, 0, 40], end: 940 });
  assert.equal(overview(900, plant).end, 900);
  assert.deepEqual(overview(844, plant), { grow: [-36, -16, -60, -20], end: 844 });
  assert.deepEqual(overview(700, plant), { grow: [0, 20, 0, 40], end: 940 }, "scrolls with natural heights");
  assert.ok(Math.abs(overview(1040, plant).end - 1040) <= 2);
  assert.deepEqual(overview(3000, plant).grow, [120, 140, 102, 142], "grows up to the limit");
  assert.deepEqual(overview(900, plant, { scrollY: 30 }), overview(900, plant), "independent of scrolling");
  assert.deepEqual(overview(2000, [[[400, 40]], [[340, 60]]]).grow, [0, 0], "single column");
  assert.deepEqual(overview(3000, plant, { own: 600 }).grow, [0, 20, 102, 142], "other content decides the upper row");
  assert.deepEqual(overview(3000, plant, { stacked: true }).grow, [0, 20, 0, 40], "several cards in one section");
  Object.assign(sandbox, saved);
  rows.cards.clear();
  before.forEach((card) => rows.cards.add(card));
});

test("drawings lose height without touching their text", () => {
  const now = Date.parse("2026-05-16T12:00:00Z");
  const chart = chartCard([{ entity: "sensor.soc", name: "SOC", color: "#16a765" }], {}, { "sensor.soc": { state: "50", attributes: { unit_of_measurement: "%" }, last_updated: new Date(now).toISOString() } }, now);
  chart._grow = -chart._give;
  assert.match(render(chart), /style="height:160px"/);
  const flow = new FlowCard();
  for (const grow of [-40, 0, 120]) {
    flow._grow = grow;
    const { nodes, height } = flow._layout(1000);
    assert.equal(height, 390 + grow);
    assert.deepEqual([nodes.solar.r, nodes.home.r, nodes.grid.r], [48, 66, 48]);
    assert.ok(nodes.home.y - nodes.home.r - nodes.solar.y - nodes.solar.r >= 50, "room for the label");
    assert.equal(flow._layout(400).height, 476);
  }
});

const HistoryPage = registry.get("gosungrow-energy-history-card-v1");
const EnergyPage = registry.get("gosungrow-energy-balance-card-v1");

function inTimeZone(zone, run) {
  const before = process.env.TZ;
  process.env.TZ = zone;
  try { return run(); } finally { if (before === undefined) delete process.env.TZ; else process.env.TZ = before; }
}

function pageCard(Card, now, { fields = Object.keys(Card.metrics), states = {}, locale = { language: "en-US", first_weekday: "monday" }, answer = async () => ({}) } = {}) {
  const card = new Card(), requests = [];
  card._now = () => new Date(now).getTime();
  card._config = { entities: Object.fromEntries(fields.map((field) => [field, `sensor.${field}`])) };
  card._store = { periods: new Map() };
  card._hass = { locale, states, callWS: async (request) => { requests.push(request); return answer(request); } };
  card._visible = card.isConnected = true;
  card._schedule = () => {};
  return Object.assign(card, { requests });
}
const press = (card, dataset) => card._press({ target: { closest: () => ({ dataset }) } });
const legend = (body, label) => body.match(new RegExp(`<span>${label}</span><span class="value">([^<]+)<`))?.[1];

test("pages move through local periods and stop at both ends", () => {
  inTimeZone("Europe/Berlin", () => {
    const card = pageCard(HistoryPage, "2027-01-01T12:00:00+01:00");
    const name = () => card._periodName(card._range());
    const shown = () => { const { start, end, latest } = card._range(); return [new Date(start).toDateString(), (end - start) / 3600000, latest]; };
    assert.deepEqual(shown(), ["Fri Jan 01 2027", 24, true]);
    assert.equal(name(), "Today, January 1");
    press(card, { step: "-1" });
    assert.equal(name(), "Yesterday, December 31");
    press(card, { step: "-1" });
    assert.match(name(), /Wed.*December 30.*2026/);
    press(card, { period: "week" });
    assert.deepEqual(shown(), ["Mon Dec 28 2026", 168, false]);
    press(card, { step: "-1" });
    press(card, { period: "month" });
    assert.deepEqual(shown(), ["Tue Dec 01 2026", 744, false]);

    // The days up to today come after the current calendar period.
    press(card, { now: "" });
    assert.deepEqual(shown(), ["Thu Dec 03 2026", 720, true]);
    assert.equal(name(), "Last 30 days");
    press(card, { step: "-1" });
    assert.equal(name(), "January 2027");
    press(card, { step: "-1" });
    assert.equal(name(), "December 2026");
    press(card, { step: "1" });
    assert.equal(name(), "January 2027");
    press(card, { step: "1" });
    assert.deepEqual(shown(), ["Thu Dec 03 2026", 720, true]);
    press(card, { period: "week" });
    assert.deepEqual(shown(), ["Sat Dec 26 2026", 168, true]);
    assert.equal(name(), "Last 7 days");
    card._hass.locale = { language: "en-US", first_weekday: "sunday" };
    press(card, { step: "-1" });
    assert.equal(shown()[0], "Sun Dec 27 2026");
    press(card, { now: "" });
    press(card, { period: "day" });
    assert.equal(name(), "Today, January 1");

    const energy = pageCard(EnergyPage, "2027-01-01T12:00:00+01:00");
    press(energy, { period: "year" });
    assert.equal(new Date(energy._range().start).toDateString(), "Sun Feb 01 2026");
    assert.equal(energy._buckets(energy._range(), []).length, 12);
    press(energy, { step: "-1" });
    assert.equal(energy._periodName(energy._range()), "2027");

    for (const [day, hours] of [["2026-03-29T12:00:00+02:00", 23], ["2026-10-25T12:00:00+01:00", 25]]) assert.equal((({ start, end }) => (end - start) / 3600000)(pageCard(HistoryPage, day)._range()), hours);

    const limited = pageCard(HistoryPage, "2027-01-01T12:00:00+01:00");
    limited._store.oldest = new Date("2026-12-31T00:00:00+01:00").getTime();
    const arrows = () => [...render(limited).matchAll(/data-step="(-?1)"[^>]*?( disabled)?>/g)].map((match) => Boolean(match[2]));
    assert.deepEqual(arrows(), [false, true]);
    press(limited, { step: "-1" });
    assert.deepEqual(arrows(), [true, false]);
    limited._now = () => new Date("2027-01-02T00:01:00+01:00").getTime();
    press(limited, { now: "" });
    assert.equal(limited._range().start, new Date("2027-01-02T00:00:00+01:00").getTime());
  });
});

test("history page draws hours without detail, keeps gaps and takes amounts from the counters", () => {
  const start = Date.parse("2026-07-20T00:00:00Z"), hour = 3600000;
  const states = Object.fromEntries(Object.entries({ consumption: 9.7, pv_to_home: 1, battery_discharge: 0.5, grid_import: 8.1 }).map(([field, value]) => [`sensor.${field}`, { state: String(value), attributes: { unit_of_measurement: "kWh" } }]));
  const card = pageCard(HistoryPage, start + 6 * hour, { states });
  const hourly = (values) => values.flatMap((mean, index) => mean === null ? [] : [{ start: start + index * hour, mean, min: mean - 1, max: mean + 1 }]);
  const hours = { "sensor.pv_to_load_power": hourly([1, 1, null, 0, 1, 1]), "sensor.battery_to_load_power": hourly([-0.5, 0, null, 0, 0, 0]), "sensor.battery_soc": hourly([50, 40, null, 30, 20, 10]) };
  const steps = { "sensor.pv_to_load_power": Array.from({ length: 6 }, (_, index) => ({ start: start + hour + index * 300000, mean: 2 })) };
  const slots = card._slots(start, start + 6 * hour, hours, steps);
  assert.equal(slots.length, 5 + 4);
  assert.ok(Number.isNaN(slots[3].values.pv_to_load_power) && slots[3].values.battery_soc === 40);
  const range = card._range();
  card._store.periods.set(range.key, { data: { slots, daily: { totals: {}, kept: {} } }, at: 0 });
  let body = render(card);
  assert.match(body, /Consumption<\/span><span class="value">9\.70 kWh/);
  assert.equal(legend(body, "Direct From Solar"), "1.00 kWh");
  assert.equal(legend(body, "Out Of Battery"), "0.50 kWh");
  assert.equal(legend(body, "Grid Import"), "8.10 kWh");
  assert.equal(legend(body, "Not assigned"), "0.10 kWh");
  assert.equal(legend(body, "Feed-in"), "–");
  assert.doesNotMatch(body, /≈/);
  assert.match(body, /Between 10 and 50 %/);
  assert.ok(body.indexOf("Some values are missing") < body.indexOf("Home Supply"));
  assert.equal(body.match(/class="level"/g).length, 2);

  card._key({ key: "End", preventDefault() {}, target: { closest: () => true } });
  body = render(card);
  assert.equal(legend(body, "Direct From Solar"), "1.00 kW");
  assert.match(body, /05:00 AM · 10 %/);
  assert.equal(body.match(/class="cursor"/g).length, 3);

  const plain = pageCard(HistoryPage, start, { fields: ["pv_to_load_power", "grid_to_load_power", "pv_to_grid_power"] });
  assert.doesNotMatch(render(plain), /Battery/);
  plain._store.periods.set(plain._range().key, { data: { slots: [], daily: { totals: {}, kept: {} } }, at: 0 });
  assert.match(render(plain), /No values in this period/);
});

test("history page shows a day in level steps of quarter hours without outlines", () => {
  const start = Date.parse("2026-07-20T00:00:00Z"), hour = 3600000, step = 300000;
  const fields = ["pv_to_load_power", "pv_to_battery_power", "pv_to_grid_power", "battery_soc"];
  const rows = (values) => values.flatMap((mean, index) => mean === null ? [] : [{ start: start + hour + index * step, mean }]);
  const hours = Object.fromEntries(fields.map((field) => [`sensor.${field}`, [{ start, mean: 1, min: 0, max: 2 }]]));
  // One missing value, a change of direction, a gap and a running quarter hour.
  const steps = {
    "sensor.pv_to_load_power": rows([1, null, 2, 3, 3, 3, null, null, null, 1]),
    "sensor.pv_to_battery_power": rows([3, null, 3, 3, 0, 0, null, null, null, 0]),
    "sensor.pv_to_grid_power": rows([0, null, 0, 0, 3, 3, null, null, null, 0]),
  };
  const show = (hours, steps, period = "day") => {
    const card = pageCard(HistoryPage, start + 2 * hour, { fields });
    card._period = period;
    const slots = card._slots(start, start + 2 * hour, hours, steps);
    card._store.periods.set(card._range().key, { data: { slots, daily: { totals: {}, kept: {} } }, at: 0 });
    return { slots, body: render(card) };
  };
  const { slots, body } = show(hours, steps);
  assert.deepEqual([...slots].map((slot) => [(slot.start - start) / step, (slot.end - start) / step]), [[0, 12], [12, 15], [15, 18], [18, 21], [21, 22]]);
  assert.deepEqual([...slots].map(({ values }) => values.pv_to_load_power), [1, 1.5, 3, NaN, 1]);
  assert.deepEqual([slots[2].values.pv_to_battery_power, slots[2].values.pv_to_grid_power], [1, 2]);
  assert.equal(body.match(/15-minute averages · Hourly averages/g).length, 2);

  const areas = (body) => [...body.matchAll(/<path class="area" style="[^"]*fill-opacity:0\.85" d="M([^Z]*)Z"/g)].map((match) => match[1].split("L").map((point) => point.split(" ").map(Number)));
  const sloped = (points) => points.some(([x, y], index) => index && x !== points[index - 1][0] && y !== points[index - 1][1]);
  assert.equal(areas(body).length, 2 * 4);
  assert.ok(!areas(body).some(sloped));
  assert.doesNotMatch(body, /class="part"|\.part \{/);

  assert.match(show({}, steps).body, /<span>15-minute averages<\/span>/);
  assert.match(show(hours, {}).body, /<span>Hourly averages<\/span>/);
  const week = show({ "sensor.pv_to_load_power": [1, 2].map((mean, index) => ({ start: start + index * hour, mean, min: 0, max: 3 })) }, {}, "week").body;
  assert.ok(areas(week).some(sloped));
  assert.doesNotMatch(week, /averages/);
});

test("history page leaves out the constant values of an interruption", async () => {
  const hour = 3600000, from = Date.parse("2026-11-03T16:00:00Z"), until = Date.parse("2026-11-17T12:00:00Z");
  const frozen = { pv_to_load_power: 2.259, battery_to_load_power: 0, grid_to_load_power: 0.137, pv_to_battery_power: 0.141, pv_to_grid_power: 0, battery_soc: 86 };
  const answer = (lost) => async ({ start_time, end_time, period, statistic_ids }) => period !== "hour" ? {} : Object.fromEntries(statistic_ids.filter((id) => id !== lost).map((id) => {
    const rows = [], field = id.slice(7);
    for (let start = Date.parse(start_time); start < Date.parse(end_time); start += hour) {
      const value = frozen[field], still = start >= from && start < until;
      rows.push(still ? { start, mean: value + 1e-9, min: value, max: value } : { start, mean: 0.5, min: 0.4, max: 0.6 });
    }
    return [id, rows];
  }));
  const show = async (at, options) => {
    const card = pageCard(HistoryPage, "2026-12-01T12:00:00Z", options);
    card._at = Date.parse(at);
    const { slots } = await card._load(card._range());
    return slots.filter(({ values }) => Number.isFinite(values.pv_to_load_power) || Number.isFinite(values.battery_soc)).length;
  };
  for (const lost of [undefined, "sensor.battery_to_load_power"]) {
    assert.equal(await show("2026-11-10T00:00:00Z", { answer: answer(lost) }), 0);
    assert.equal(await show("2026-11-03T00:00:00Z", { answer: answer(lost) }), 16);
    assert.equal(await show("2026-11-17T00:00:00Z", { answer: answer(lost) }), 12);
  }

  const card = pageCard(HistoryPage, "2026-12-01T12:00:00Z");
  const routes = (count, values) => Object.fromEntries(Object.entries(values).map(([field, value]) => [`sensor.${field}`, Array.from({ length: count }, (_, index) => ({ start: from + index * hour, min: value, max: value + (field === "moving" ? index : 0) }))]));
  assert.equal(card._interrupted(routes(5, frozen)).size, 0);
  assert.equal(card._interrupted(routes(6, frozen)).size, 6);
  assert.equal(card._interrupted(routes(30, { pv_to_load_power: 0, battery_to_load_power: 0, grid_to_load_power: 0 })).size, 0);
  const moving = { ...routes(30, { pv_to_load_power: 0, battery_to_load_power: 0 }), "sensor.grid_to_load_power": Array.from({ length: 30 }, (_, index) => ({ start: from + index * hour, min: 0.2, max: 0.3 })) };
  assert.equal(card._interrupted(moving).size, 0);
});

test("energy page keeps the daily totals, follows today and explains the rest", async () => {
  const now = "2026-07-23T12:00:00Z", day = (index) => Date.parse(`2026-07-${index}T00:00:00Z`);
  const states = {};
  const live = (values) => Object.entries(values).forEach(([field, value]) => { states[`sensor.${field}`] = { state: String(value), attributes: { unit_of_measurement: field === "grid_import" ? "Wh" : "kWh" } }; });
  live({ consumption: 4, pv_to_home: 1, battery_discharge: 1, grid_import: 2000, production: 5, pv_to_battery: 3, feed_in: 1 });
  const totals = { consumption: [9, 10, 11, 8], pv_to_home: [1, 4, 4, 3], battery_discharge: [1, 3, 3, 3], grid_import: [1, 2, 3, 1], production: [5, 9, 9, 9], pv_to_battery: [1, 5, 5, 5], feed_in: [1, 0, 0, 0] };
  const answer = async ({ statistic_ids, period }) => period === "day" ? Object.fromEntries(statistic_ids.map((id) => [id, totals[id.slice(7)].map((max, index) => ({ start: day(19 + index), min: 0, max }))])) : {};
  const card = pageCard(EnergyPage, now, { states, answer });
  card._at = card._now();
  await card._fetch(card._range());
  const request = card.requests.find(({ period }) => period === "day");
  assert.equal(request.start_time, "2026-07-19T00:00:00.000Z");
  assert.deepEqual([...request.types], ["min", "max", "state", "change", "sum"]);
  assert.equal(request.units.energy, "kWh");
  let body = render(card);
  assert.match(body, /Consumption<\/span><span class="value">33\.0 kWh<\/span><\/button><span>Ø 9\.67 kWh per day/);
  assert.equal(legend(body, "Direct From Solar"), "12.0 kWh");
  assert.equal(legend(body, "Grid Import"), "8.00 kWh");
  assert.equal(legend(body, "Not assigned"), "3.00 kWh");
  live({ consumption: 6 });
  assert.match(render(card), /class="value">35\.0 kWh/);
  card._point(0);
  body = render(card);
  assert.match(body, /July 20 · Consumption 10\.0 kWh/);
  assert.equal(legend(body, "Not assigned"), "1.00 kWh");
  card._point();

  card._hass.callWS = async () => { throw new Error("offline"); };
  await card._fetch(card._range());
  body = render(card);
  assert.match(body, /Statistics unavailable/);
  assert.match(body, /class="value">35\.0 kWh/);
  press(card, { period: "month" });
  await card._fetch(card._range());
  body = render(card);
  assert.match(body, /Statistics unavailable/);
  assert.match(body, /Consumption<\/span><span class="value">–/);
});

test("energy page applies the shared rule for values carried over midnight", async () => {
  const rows = [totalDay("2026-07-20", 1.9, 1.9), totalDay("2026-07-21", 1.2, 1.2)];
  const card = pageCard(EnergyPage, "2026-07-23T12:00:00Z", { fields: ["production"], answer: async () => ({ "sensor.production": rows }) });
  const data = await card._load(card._range());
  assert.deepEqual([...data.totals["sensor.production"].values()], [1.9, 1.2]);
});

test("pages load visible periods once, renew the current one and drop replaced sources", async () => {
  let now = Date.parse("2026-07-23T12:00:00Z");
  const policy = { mapping_id: "source-test", metrics: { p13112: { entity_id: "sensor.production", selection_origin: "automatic", verification: "verified", display_decision: "normal", reason: "Verified" }, p13199: { entity_id: "sensor.consumption", selection_origin: "automatic", verification: "unverified", display_decision: "withheld", reason: "Review" } } };
  const card = pageCard(EnergyPage, now, { fields: ["production", "consumption"], answer: async ({ start_time, period }) => period === "month" ? { a: [{ start: "2026-05-01T00:00:00Z" }] } : start_time.startsWith("2026-05-01") ? { a: [{ start: Date.parse("2026-05-09T00:00:00Z") }] } : {} });
  card._now = () => now;
  card._config.source_policy = policy;
  delete card._schedule;
  sandbox.document = { visibilityState: "visible" };
  sandbox.setTimeout = () => 1;
  sandbox.clearTimeout = () => {};
  card._visible = false;
  card._schedule();
  assert.equal(card.requests.length, 0);
  card._visible = true;
  card._schedule();
  await flush();
  assert.equal(card.requests.length, 3);
  assert.ok(card.requests.every(({ statistic_ids }) => statistic_ids.length === 1 && statistic_ids[0] === "sensor.production"));
  assert.equal(new Date(card._store.oldest).toISOString(), "2026-05-09T00:00:00.000Z");
  card._schedule();
  now += 299000;
  card._schedule();
  await flush();
  assert.equal(card.requests.length, 3);
  now += 2000;
  card._schedule();
  await flush();
  assert.equal(card.requests.length, 4);
  press(card, { step: "-1" });
  press(card, { step: "-1" });
  await flush();
  assert.ok(card._range().end <= now);
  const loaded = card.requests.length;
  now += 3600000;
  card._schedule();
  await flush();
  assert.equal(card.requests.length, loaded);

  const store = card._store;
  const pending = card._fetch({ ...card._range(), key: "week:old" });
  card._store = { periods: new Map() };
  await pending;
  assert.ok(store.periods.has("week:old") && !card._store.periods.size);
});
