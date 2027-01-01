const goSungrowFlowMetrics = { solar_power: "pv_power", load_power: "load_power", grid_power: "grid_power", battery_power: "battery_power", battery_soc: "p13141", pv_to_load_power: "pv_to_load_power", pv_to_battery_power: "pv_to_battery_power", pv_to_grid_power: "pv_to_grid_power", grid_to_load_power: "grid_to_load_power", grid_to_battery_power: "grid_to_battery_power", battery_to_load_power: "battery_to_load_power" };
const goSungrowSummaryMetrics = { production: "p13112", consumption: "p13199", to_grid: "p13173", from_grid: "p13147", to_battery: "p13174", from_battery: "p13029" };
const goSungrowTodayMetrics = { production: "p13112", pv_to_home: "p13116", pv_to_battery: "p13174", feed_in: "p13173", consumption: "p13199", battery_discharge: "p13029", grid_import: "p13147", battery_soc: "p13141" };
const goSungrowMetricKeys = new Set([goSungrowFlowMetrics, goSungrowSummaryMetrics, goSungrowTodayMetrics].flatMap(Object.values));
const goSungrowFiniteNumber = (value) => /^[+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?$/i.test(String(value ?? "").trim()) && Number.isFinite(Number(value)) ? Number(value) : NaN;
const goSungrowValidSourceKind = (kind) => kind === undefined || ["plant_direct", "plant_canonical", "device", "unknown"].includes(kind);
function goSungrowSourceDecision(config, metric, entity, required = false) {
  const source = config?.source_policy;
  const policy = source?.metrics?.[metric];
  if (!source && !required) return "normal";
  if (!goSungrowMetricKeys.has(metric) || typeof source?.mapping_id !== "string" || !source.mapping_id.trim() || !policy || !goSungrowValidSourceKind(policy.source_kind) || policy.entity_id !== entity || typeof policy.entity_id !== "string" || !["automatic", "manual"].includes(policy.selection_origin) || typeof policy.reason !== "string" || !policy.reason.trim()) return "withheld";
  if (policy.verification === "verified" && policy.display_decision === "normal") return "normal";
  if (policy.verification === "unverified" && policy.selection_origin === "manual" && policy.display_decision === "warned") return "warned";
  return "withheld";
}

const goSungrowLiveMaxAge = 45000;
const goSungrowChannels = new Map();
const goSungrowPauses = new Map();
let goSungrowViewer;
function goSungrowNewViewer() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), n => n.toString(16).padStart(2, "0")).join("");
}
function goSungrowInstant(value) {
  return typeof value === "string" && /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)$/.test(value) ? Date.parse(value) : NaN;
}

// Share one HA subscription pair and heartbeat across visible cards.
class GoSungrowLiveChannel {
  constructor(id, hass) {
    this.id = id;
    this.hass = hass;
    this.connection = hass.connection;
    this.prefix = "GoSungrow/live/v1/" + id + "/";
    this.cards = new Set();
    this.off = [];
    this.status = "connecting";
    this.last = 0;
    this.pause = goSungrowPauses.get(id);
    this.viewer = goSungrowViewer ||= goSungrowNewViewer();
  }
  render() { this.cards.forEach(card => card._render()); }
  // Add only elapsed browser time to the age reported by the app. The larger
  // clock counts device sleep and ignores a browser clock set back.
  age() {
    const {age, ticks, clock} = this.received;
    return age + Math.max(performance.now() - ticks, Date.now() - clock);
  }
  clear(status) {
    clearTimeout(this.expiry);
    this.data = null;
    this.status = status;
    this.render();
  }
  close() {
    this.closed = true;
    clearInterval(this.interval);
    clearTimeout(this.expiry);
    clearTimeout(this.restartTimer);
    this.off.splice(0).forEach(unsub => Promise.resolve().then(unsub).catch(() => {}));
    this.data = null;
  }
  async start() {
    if (this.pause) return this.waitForRestart();
    try {
      for (const kind of ["status", "data"]) {
        const topic = this.prefix + kind;
        const unsub = await this.connection.subscribeMessage(
          event => this.receive(kind, event), {type: "mqtt/subscribe", topic, qos: 0});
        if (this.closed) return await unsub();
        this.off.push(unsub);
      }
      this.interval = setInterval(() => this.request(), 30000);
      await this.request();
    } catch { this.failed(); }
  }
  failed() {
    this.close();
    this.clear("standard");
  }
  async request() {
    if (this.closed || this.pause || !this.cards.size || document.visibilityState !== "visible") return;
    try {
      await this.hass.callService("mqtt", "publish", {topic: this.prefix + "demand", qos: 0, retain: false,
        payload: JSON.stringify({schema: 1, action: "active", viewer: this.viewer})});
    } catch { this.failed(); }
  }
  waitForRestart() {
    this.close();
    this.clear("standard");
    this.restartTimer = setTimeout(() => this.render(), Math.max(0, this.pause - Date.now()));
  }
  receive(kind, event) {
    if (this.closed || event?.topic !== this.prefix + kind || event.retain || event.retained) return;
    let msg;
    try { msg = JSON.parse(event.payload); } catch { return; }
    if (msg?.schema !== (kind === "data" ? 2 : 1)) return;
    if (kind === "status") {
      if (msg.status === "standard" && "paused_until" in msg) {
        const until = goSungrowInstant(msg.paused_until);
        if (!Number.isFinite(until)) return;
        this.pause = until;
        goSungrowPauses.set(this.id, until);
        this.waitForRestart();
      } else if (["standard", "connecting", "stale"].includes(msg.status)) this.clear(msg.status);
      return;
    }
    const at = goSungrowInstant(msg.measured_at), received = goSungrowInstant(msg.received_at), sent = goSungrowInstant(msg.sent_at);
    const age = sent - at;
    if (!(at > this.last && at <= received && received <= sent && age < goSungrowLiveMaxAge)) return;
    const required = ["pv_power","grid_power","battery_power","battery_soc","load_power"];
    const routes = ["pv_to_load_power","pv_to_grid_power","pv_to_battery_power","grid_to_load_power","grid_to_battery_power","battery_to_load_power","battery_to_grid_power"];
    if (!required.every(key => Number.isFinite(msg.metrics?.[key])) ||
        !Object.entries(msg.metrics).every(([key,n]) => (required.includes(key) || routes.includes(key)) &&
          Number.isFinite(n) && (n >= 0 || key === "battery_power" || key === "grid_power")) ||
        msg.metrics.battery_soc > 100) return;
    this.data = msg.metrics;
    this.last = at;
    this.received = {age, ticks: performance.now(), clock: Date.now()};
    clearTimeout(this.expiry);
    this.expiry = setTimeout(() => this.clear("stale"), goSungrowLiveMaxAge - age);
    this.render();
  }
}

function goSungrowWatts(value, unit) {
  if (unit === "W") return value;
  if (unit === "kW") return value * 1000;
  if (unit === "MW") return value * 1e6;
  return NaN;
}

function goSungrowPower(value, unit, locale) {
  const watts = goSungrowWatts(value, unit);
  if (!Number.isFinite(watts)) return null;
  if (Math.abs(watts) < 1000) {
    const rounded = Math.sign(watts) * Math.round(Math.abs(watts));
    return new Intl.NumberFormat(locale).format(rounded || 0) + " W";
  }
  return new Intl.NumberFormat(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(watts / 1000) + " kW";
}

// One color per quantity, shared with the history charts in the dashboard template.
const goSungrowColors = { solar: "#e8a200", battery: "#16a765", gridImport: "#3b86f0", gridExport: "#8b67e0", home: "#87919a", discharge: "#0e7c7b" };
const goSungrowDashLength = 60;
const goSungrowFlowStyles = `
  :host {
    display: block;
    --flow-solar: ${goSungrowColors.solar};
    --flow-battery: ${goSungrowColors.battery};
    --flow-import: ${goSungrowColors.gridImport};
    --flow-export: ${goSungrowColors.gridExport};
    --flow-home: ${goSungrowColors.home};
    --flow-surface: var(--ha-card-background, var(--card-background-color, #fff));
  }
  ha-card { display: block; overflow: hidden; }
  .title { padding: 10px 12px 0; font-size: 15px; font-weight: 600; color: var(--primary-text-color); }
  .stage { display: block; width: 100%; height: auto; }
  text { text-anchor: middle; font-variant-numeric: tabular-nums; fill: var(--primary-text-color); }

  .flow-solar, .node-solar { --flow-color: var(--flow-solar); }
  .flow-battery, .node-battery { --flow-color: var(--flow-battery); }
  .flow-import, .node-import { --flow-color: var(--flow-import); }
  .flow-export, .node-export { --flow-color: var(--flow-export); }
  .node-home { --flow-color: var(--flow-home); }

  .edge-base, .edge-active, .edge-flow, .ring-share { fill: none; }
  .edge-base { stroke: var(--secondary-text-color, #89919b); stroke-opacity: 0.52; stroke-width: 2; stroke-linecap: round; }
  .edge-active, .edge-flow { stroke: var(--flow-color); stroke-linecap: round; transition: stroke-width 300ms ease; }
  .edge-active { stroke-opacity: 0.42; }
  .edge-flow { stroke-dasharray: 12 ${goSungrowDashLength - 12}; }
  @keyframes gosungrow-flow { to { stroke-dashoffset: -${goSungrowDashLength}; } }
  @media (prefers-reduced-motion: no-preference) {
    .edge-flow { animation: gosungrow-flow 1s linear infinite; }
  }
  @media (prefers-reduced-motion: reduce) {
    .edge-active, .edge-flow { transition: none; }
  }

  .route-pill rect { fill: var(--flow-surface); }
  .route-pill text { font-size: 14px; font-weight: 500; }
  @supports (color: color-mix(in srgb, red, blue)) {
    .route-pill text { fill: color-mix(in srgb, var(--flow-color) 55%, var(--primary-text-color)); }
  }

  .waiting .node-value, .waiting .route-pill text, .waiting .edge-active, .waiting .edge-flow, .waiting .ring-share { opacity: 0.65; }

  .node-button[data-entity] { cursor: pointer; }
  .node-ring { fill: var(--flow-surface); stroke: var(--divider-color, #87919a); stroke-width: 3; }
  .node-button[data-node="home"] .node-ring, .node-button[data-node="battery"] .node-ring { stroke-width: 5; }
  .ring-share { stroke: var(--flow-color); stroke-width: 5; }
  .node-icon { fill: none; stroke: var(--flow-color); stroke-width: 1.8; stroke-linecap: round; stroke-linejoin: round; }
  .node-value { font-weight: 500; }
  .node-value.idle, .node-status { fill: var(--secondary-text-color); }
  .node-label { font-size: 15px; font-weight: 500; }
  .node-status { font-size: 14px; }

  .live-strip { display: flex; flex-wrap: wrap; min-height: 40px; align-items: center; justify-content: center; gap: 4px 10px; font-size: 14px; line-height: 20px; text-align: center; }
  .live-restart { font: inherit; border: 1px solid currentColor; border-radius: 14px; padding: 5px 10px; color: var(--primary-color); background: transparent; cursor: pointer; }
  .live-restart:disabled { opacity: 0.55; cursor: default; }
`;

// Update rendered DOM in place so running animations survive state changes.
function goSungrowPatch(current, next) {
  const before = [...current.childNodes], after = [...next.childNodes];
  after.forEach((node, index) => {
    const old = before[index];
    if (!old) current.append(node);
    else if (old.nodeName !== node.nodeName) old.replaceWith(node);
    else if (old.nodeType !== Node.ELEMENT_NODE) {
      if (old.nodeValue !== node.nodeValue) old.nodeValue = node.nodeValue;
    } else {
      for (const { name } of [...old.attributes]) if (!node.hasAttribute(name)) old.removeAttribute(name);
      for (const { name, value } of node.attributes) if (old.getAttribute(name) !== value) old.setAttribute(name, value);
      goSungrowPatch(old, node);
    }
  });
  before.slice(after.length).forEach((node) => node.remove());
}

// Cards beside each other in a sections view end at the same height, and the view
// fits into the window where this stays readable. Every card adds `_grow` pixels
// to its own content, so its natural height stays known. `_give` is the height
// that its drawing can lose.
const goSungrowRows = {
  cards: new Set(),
  join(card) {
    if (!this.cards.size) window.addEventListener?.("resize", this.resized);
    this.cards.add(card);
    if (typeof ResizeObserver !== "undefined") {
      this.observer ||= new ResizeObserver(() => this.schedule());
      this.observer.observe(card);
      const view = this.parent(card, "hui-sections-view");
      if (view) this.observer.observe(view);
    }
    this.schedule();
  },
  leave(card) {
    this.cards.delete(card);
    this.observer?.unobserve(card);
    if (!this.cards.size) {
      this.observer?.disconnect();
      window.removeEventListener?.("resize", this.resized);
    }
    this.schedule();
  },
  resized: () => goSungrowRows.schedule(),
  schedule() {
    if (this.frame || typeof requestAnimationFrame === "undefined") return;
    this.frame = requestAnimationFrame(() => {
      this.frame = 0;
      this.align();
    });
  },
  parent(card, name) {
    let node = card;
    while (node && node.localName !== name) node = node.assignedSlot || node.parentNode || node.host;
    return node;
  },
  align() {
    const views = new Map();
    const places = [...this.cards].map((card) => {
      const { top, height, width } = card.getBoundingClientRect();
      const { grid_options: grid, layout_options: layout } = card._config || {};
      const fixed = Number(grid?.rows ?? layout?.grid_rows) > 0;
      return { card, top, width, natural: height - (card._grow || 0), view: fixed ? null : this.parent(card, "hui-sections-view") };
    }).filter(({ width }) => width > 0);
    for (const place of places) {
      if (!place.view) continue;
      if (!views.has(place.view)) views.set(place.view, []);
      const rows = views.get(place.view);
      const row = rows.find(({ top }) => Math.abs(top - place.top) < 2);
      if (row) row.places.push(place);
      else rows.push({ top: place.top, places: [place] });
    }
    for (const [view, rows] of views) {
      for (const row of rows) {
        row.height = row.natural = Math.max(...row.places.map(({ natural }) => natural));
        row.smallest = Math.max(...row.places.map(({ card, natural }) => natural - (card._give || 0)));
        row.places.forEach((place) => { place.row = row; });
      }
      if (rows.some((row) => row.places.length > 1)) this.fit(view, rows);
    }
    for (const { card, natural, row } of places) {
      const grow = row ? Math.round(row.height - natural) : 0;
      if (grow === (card._grow || 0)) continue;
      card._grow = grow;
      card._render();
    }
  },
  // Changes the row heights so that the view ends at the bottom of the window.
  fit(view, rows) {
    const sections = [...view.shadowRoot?.querySelectorAll("hui-section") || []]
      .map((element) => ({ element, box: element.getBoundingClientRect(), grow: 0, give: 0 }))
      .filter(({ box }) => box.height > 0);
    for (const row of rows) {
      for (const { card } of row.places) {
        const section = sections.find(({ element }) => element === this.parent(card, "hui-section"));
        if (!section || section.row) return;
        Object.assign(section, { row, grow: card._grow || 0, give: card._give || 0 });
      }
    }
    if (!sections.length) return;
    let bottom = Math.max(...sections.map(({ box }) => box.bottom)) + window.scrollY;
    const flexible = rows.filter((row) => {
      const top = sections.find((section) => section.row === row).box.top;
      const beside = sections.filter(({ box }) => Math.abs(box.top - top) < 2);
      const own = beside.filter((section) => section.row === row);
      const natural = Math.max(...beside.map(({ box, grow }) => box.height - grow));
      bottom -= Math.max(...beside.map(({ box }) => box.height)) - natural;
      const smallest = Math.max(...own.map(({ box, grow, give }) => box.height - grow - give));
      return beside.every((section) => section.row === row || section.box.height <= smallest);
    });
    const style = getComputedStyle(view);
    const space = (name) => parseFloat(style.getPropertyValue(name)) || 0;
    const footer = view.shadowRoot.querySelector("hui-view-footer")?.getBoundingClientRect().height || 0;
    const free = Math.floor(document.documentElement.clientHeight - bottom - footer - space("--row-gap") - space("--safe-area-inset-bottom"));
    const sum = (value) => flexible.reduce((total, row) => total + value(row), 0);
    const spare = sum((row) => row.natural - row.smallest);
    if (free < -spare || !flexible.length) return;
    for (const row of flexible) {
      row.height += free < 0
        ? Math.floor(free * (row.natural - row.smallest) / spare)
        : Math.floor(row.natural * Math.min(0.3, free / sum(({ natural }) => natural)));
    }
  },
};

class GoSungrowEnergyFlowCard extends HTMLElement {
  connectedCallback() {
    if (typeof ResizeObserver !== "undefined") {
      this._sizeObserver = new ResizeObserver(() => {
        if (this._renderedWidth !== this._width()) this._render();
      });
      this._sizeObserver.observe(this);
    }
    goSungrowRows.join(this);
    this._openedAt = Date.now();
    this._visibility = () => this._syncLive();
    document.addEventListener("visibilitychange", this._visibility);
    if (typeof IntersectionObserver !== "undefined") {
      this._observer = new IntersectionObserver(entries => {
        const entry = entries[entries.length - 1];
        this._visible = entry.isIntersecting && entry.intersectionRatio > 0;
        this._syncLive();
      });
      this._observer.observe(this);
    }
  }

  disconnectedCallback() {
    document.removeEventListener("visibilitychange", this._visibility);
    this._sizeObserver?.disconnect();
    goSungrowRows.leave(this);
    this._observer?.disconnect();
    this._visible = false;
    this._leaveLive();
  }

  _leaveLive() {
    const channel = this._live;
    if (!channel) return;
    this._live = null;
    channel.cards.delete(this);
    if (!channel.cards.size) {
      channel.close();
      if (goSungrowChannels.get(channel.id) === channel) goSungrowChannels.delete(channel.id);
    }
    this._render();
  }

  _syncLive() {
    const cfg = this._config?.live_data, hass = this._hass;
    const id = this._config?.source_policy?.mapping_id;
    if (!this.isConnected || !this._visible || document.visibilityState !== "visible" ||
        cfg?.schema !== 1 || cfg.enabled !== true || !/^source-[a-f0-9]{12}$/.test(id) ||
        hass?.user?.is_admin !== true || !hass.connection?.subscribeMessage || hass.connected === false ||
        !hass.callService || !hass.services?.mqtt?.publish || typeof crypto === "undefined" || !crypto.getRandomValues) {
      return this._leaveLive();
    }
    if (this._live?.id === id && this._live.connection === hass.connection) return;
    this._leaveLive();
    let channel = goSungrowChannels.get(id);
    if (channel?.connection !== hass.connection) channel = null;
    if (goSungrowPauses.get(id) <= this._openedAt) return this._restartLive(id);
    this._live = channel || new GoSungrowLiveChannel(id, hass);
    this._live.cards.add(this);
    if (!channel) {
      goSungrowChannels.set(id, this._live);
      this._live.start();
    }
    this._render();
  }

  _restartLive(id) {
    if (Date.now() < goSungrowPauses.get(id)) return;
    goSungrowPauses.delete(id);
    goSungrowViewer = goSungrowNewViewer();
    const cards = new Set(goSungrowChannels.get(id)?.cards || []);
    cards.add(this);
    cards.forEach(card => card._leaveLive());
    cards.forEach(card => card._syncLive());
  }

  _liveDiagram() {
    const channel = this._live;
    if (!channel?.data || channel.age() >= goSungrowLiveMaxAge) return null;
    const nodes = {}, flows = {};
    const nodeKeys = {solar_power:"solar",load_power:"home",grid_power:"grid",battery_power:"battery",battery_soc:"batterySoc"};
    for (const [key,metric] of Object.entries(goSungrowFlowMetrics)) {
      const policy = this._config.source_policy.metrics?.[metric];
      const entity = this._config.entities[key];
      const auto = this._config.automatic_entities?.[key];
      if ((auto && auto !== entity) || policy?.selection_origin === "manual" ||
          (policy && goSungrowSourceDecision(this._config, metric, entity, true) !== "normal")) return null;
      const node = nodeKeys[key];
      const soc = key === "battery_soc";
      const value = channel.data[soc ? key : metric];
      if (!node) {
        if (Number.isFinite(value)) flows[key] = this._displayFromValue(value, "kW", null, true);
        continue;
      }
      if (!Number.isFinite(value) || policy?.selection_origin !== "automatic" ||
          !(policy.source_kind === "device" || policy.source_kind === "plant_direct" ||
            (node === "solar" && policy.source_kind === "plant_canonical"))) return null;
      const direct = this._entityDisplay(key);
      if (!direct.available || (soc ? direct.unit !== "%" : !this._validPowerDisplay(direct))) return null;
      nodes[node] = this._displayFromValue(value, soc ? "%" : "kW", null, true);
    }
    const exported = channel.data.battery_to_grid_power;
    if (Number.isFinite(exported)) flows.battery_to_grid_power = this._displayFromValue(exported, "kW", null, true);
    nodes.batteryStatus = this._batteryDirectionStatus({}, nodes.battery);
    return {nodes, flows};
  }

  _liveIndicator() {
    const c = this._live;
    if (!c) return "";
    const status = c.pause ? "pause" : c.data ? (this._showLive ? "live" : "standard") : c.status;
    const time = this._showLive ? " · " + new Date(c.last).toLocaleTimeString(this._locale()) : c.pause ? "" : this._valuesFrom();
    const label = this._escape(this._label("live_" + status, status) + time);
    const button = c.pause ? `<button type="button" class="live-restart" ${Date.now() < c.pause ? "disabled" : ""}>${this._escape(this._label("live_restart", "Restart live data"))}</button>` : "";
    return `<div class="live-strip"><span role="status" title="${this._showLive ? this._escape(this._label("live_calculated", "Calculated home and flows")) : ""}">${this._showLive ? "• " : ""}${label}</span>${button}</div>`;
  }


  // Home Assistant keeps the time of the last change of a regular value.
  _valuesFrom() {
    const times = ["solar_power", "load_power", "grid_power", "battery_power"].filter((key) => this._entityDisplay(key).available)
      .map((key) => Date.parse(this._hass.states[this._config.entities[key]].last_updated)).filter(Number.isFinite);
    if (!times.length) return "";
    const time = new Intl.DateTimeFormat(this._locale(), { hour: "2-digit", minute: "2-digit" }).format(Math.max(...times));
    return ` · ${this._label("live_values_from", "Values from")} ${time}`;
  }

  static getStubConfig() {
    return {
      type: "custom:gosungrow-energy-flow-card-v2",
      title: "Live Energy Flow",
      entities: {
        solar_power: "sensor.example_solar_power",
        load_power: "sensor.example_load_power",
        battery_power: "sensor.example_battery_power",
        battery_soc: "sensor.example_battery_soc",
        grid_power: "sensor.example_grid_power",
        pv_to_load_power: "sensor.example_pv_to_load_power",
        pv_to_battery_power: "sensor.example_pv_to_battery_power",
        pv_to_grid_power: "sensor.example_pv_to_grid_power",
        battery_to_load_power: "sensor.example_battery_to_load_power",
        grid_to_load_power: "sensor.example_grid_to_load_power",
        grid_to_battery_power: "sensor.example_grid_to_battery_power",
      },
    };
  }

  setConfig(config) {
    if (!config || !config.entities) {
      throw new Error("Missing required config.entities");
    }
    this._config = config;
    this._syncLive();
    if (!this.shadowRoot) {
      this.attachShadow({ mode: "open" });
      this.shadowRoot.addEventListener("click", (event) => this._handleClick(event));
    }
    this._render();
  }

  set hass(hass) {
    this._hass = hass;
    this._syncLive();
    this._render();
  }

  getCardSize() {
    return 9;
  }

  getGridOptions() {
    return {
      rows: "auto",
      columns: "full",
      min_columns: 6,
    };
  }

  _render() {
    if (!this.shadowRoot || !this._config) {
      return;
    }

    this._renderedWidth = this._width();
    const layout = this._layout(this._renderedWidth);
    this._give = layout.compact ? 0 : 40;
    const live = this._liveDiagram();
    this._showLive = Boolean(live);
    const flows = live?.flows ?? this._plantFlows() ?? this._flowDisplays();
    const nodes = live?.nodes ?? this._nodeDisplays(flows);
    // Battery and grid share one connection, the active direction is drawn.
    const exporting = this._activeWatts(flows.battery_to_grid_power) > 0;
    const edges = Object.entries(layout.edges).map(([key, edge]) => exporting && key === "grid_to_battery_power"
      ? ["battery_to_grid_power", layout.batteryToGrid] : [key, edge]);
    const waiting = !live && this._live?.status === "connecting";

    const markup = `
      <style>${goSungrowFlowStyles}</style>
      <ha-card>
        ${this._config.title ? `<div class="title">${this._escape(this._config.title)}</div>` : ""}
        ${Object.entries(this._config.source_policy?.metrics || {}).filter(([, policy]) => policy.display_decision !== "normal").map(([metric, policy]) => `<div class="title" role="note">${this._escape(this._label(`source_metric_${metric}`, "Data Sources"))}: ${this._escape(this._label(policy.display_decision === "warned" ? "source_manual_unverified" : "source_withheld", policy.display_decision === "warned" ? "Unverified manual source. Review Data Sources." : "Source withheld. Review Data Sources."))}</div>`).join("")}
        ${this._liveIndicator()}
        <div class="shell${layout.compact ? " compact" : ""}${waiting ? " waiting" : ""}"${layout.compact && this._grow ? ` style="padding-block:${(this._grow / 2).toFixed(1)}px"` : ""}>
          <svg class="stage" viewBox="0 0 ${layout.width} ${layout.height}">
            ${edges.map(([key, edge]) => this._renderEdge(key, edge, flows[key])).join("")}
            ${Object.entries(layout.nodes).map(([key, node]) => this._renderNode(key, node, nodes, flows, layout)).join("")}
            ${edges.map(([key, edge]) => this._renderEdgeLabel(key, edge, flows[key])).join("")}
          </svg>
        </div>
      </ha-card>
    `;
    if (markup === this._markup) return;
    this._markup = markup;

    if (this.shadowRoot.firstElementChild) {
      const next = document.createElement("template");
      next.innerHTML = markup;
      goSungrowPatch(this.shadowRoot, next.content);
    } else {
      this.shadowRoot.innerHTML = markup;
    }
    this.shadowRoot.querySelectorAll(".edge-flow").forEach((path) => {
      const motion = path.getAnimations?.().find((animation) => animation.animationName === "gosungrow-flow");
      motion?.updatePlaybackRate(Number(path.dataset.speed) / goSungrowDashLength);
    });
  }

  _handleClick(event) {
    if (event.target.closest(".live-restart")) {
      if (this._live?.pause) this._restartLive(this._live.id);
      return;
    }
    const entityId = event.target.closest(".node-button[data-entity]")?.getAttribute("data-entity");
    if (entityId) this._fire("hass-more-info", { entityId });
  }

  _width() {
    return Math.round(this.getBoundingClientRect?.().width || this.clientWidth || window.innerWidth || 940);
  }

  // The stage uses real pixels, so text keeps its size at every card width.
  _layout(width) {
    const compact = width < 700;
    const height = compact ? 476 : 390 + (this._grow || 0);
    const center = width / 2;
    const r = compact ? 44 : 48;
    const homeRadius = compact ? 58 : 66;
    const baseline = compact ? height - 96 : height - 100;
    const spread = compact ? center - 50 : Math.min(340, center - 80);
    const solar = { x: center, y: 76, r };
    const home = { x: center, y: compact ? 243 : baseline, r: homeRadius };
    const grid = { x: center - spread, y: baseline, r };
    const battery = { x: center + spread, y: baseline, r };

    const gap = 7;
    // Every connection is one cubic curve; its label sits on the curve at t.
    const point = (coordinates) => coordinates.map((n) => n.toFixed(1)).join(" ");
    const edge = (color, a, b, c, d, t = 0.5) => {
      const at = (axis) => (1 - t) ** 3 * a[axis] + 3 * (1 - t) ** 2 * t * b[axis] + 3 * (1 - t) * t ** 2 * c[axis] + t ** 3 * d[axis];
      return { color, path: `M${point(a)} C${point(b)} ${point(c)} ${point(d)}`, labelX: at(0), labelY: at(1) };
    };
    const straight = (color, a, d) => edge(color, a, a, d, d);
    const fromSolar = (color, side, target) => edge(color,
      [solar.x + side * (r + gap), solar.y],
      [solar.x + (target.x - solar.x) * 0.75, solar.y],
      [target.x, solar.y + (target.y - solar.y) * 0.2],
      [target.x, target.y - r - gap]);
    // On narrow cards the outer nodes reach home from below, side by side.
    const toHome = (color, side, source) => {
      const start = [source.x - side * (r + gap), source.y];
      if (!compact) return straight(color, start, [home.x + side * (homeRadius + gap), home.y]);
      const x = home.x + side * 24;
      // Center the label between the outer node and the middle of the card.
      const labelX = (source.x - side * r + center) / 2;
      const t = 1 - Math.cbrt((labelX - x) / (start[0] - x));
      return edge(color, start, [x, source.y], [x, source.y - 8], [x, home.y + Math.sqrt(homeRadius ** 2 - 24 ** 2) + gap], t);
    };

    // The grid charges the battery below home, on narrow cards along the bottom.
    const drop = compact ? 33 : 102;
    const inset = compact ? 24 : Math.min(220, spread * 0.65);
    const reach = (r + gap) * 0.9, dip = (r + gap) * 0.436;
    const below = [
      [grid.x + reach, baseline + dip], [grid.x + reach + inset, baseline + drop],
      [battery.x - reach - inset, baseline + drop], [battery.x - reach, baseline + dip]];

    return {
      compact, width, height,
      nodes: { solar, grid, home, battery },
      edges: {
        pv_to_grid_power: fromSolar("export", -1, grid),
        pv_to_load_power: straight("solar", [solar.x, solar.y + r + gap], [home.x, home.y - homeRadius - gap]),
        pv_to_battery_power: fromSolar("battery", 1, battery),
        grid_to_load_power: toHome("import", -1, grid),
        grid_to_battery_power: edge("import", ...below),
        battery_to_load_power: toHome("battery", 1, battery),
      },
      batteryToGrid: edge("export", ...[...below].reverse()),
    };
  }

  // Installations without this source keep the formulas without the route.
  _gridCharge(flows) {
    return this._config?.entities?.grid_to_battery_power ? [flows.grid_to_battery_power] : [];
  }

  _nodeDisplays(flows) {
    const gridCharge = this._gridCharge(flows);
    const direct = {
      solar: this._entityDisplay("solar_power"),
      grid: this._entityDisplay("grid_power"),
      home: this._entityDisplay("load_power"),
      battery: this._entityDisplay("battery_power"),
      batterySoc: this._entityDisplay("battery_soc"),
    };

    const computed = {
      solar: this._computedPower("solar_power", [flows.pv_to_load_power, flows.pv_to_grid_power, flows.pv_to_battery_power], [1, 1, 1], direct.solar),
      grid: this._computedPower("grid_power", [flows.grid_to_load_power, flows.pv_to_grid_power, ...gridCharge], [1, -1, 1], direct.grid),
      home: this._computedPower("load_power", [flows.pv_to_load_power, flows.grid_to_load_power, flows.battery_to_load_power], [1, 1, 1], direct.home),
      battery: this._computedPower("battery_power", [flows.battery_to_load_power, flows.pv_to_battery_power, ...gridCharge], [1, -1, -1], direct.battery),
    };

    return {
      solar: this._manualNodeDisplay("solar_power", direct.solar, computed.solar),
      grid: this._manualNodeDisplay("grid_power", direct.grid, computed.grid),
      home: this._manualNodeDisplay("load_power", direct.home, computed.home),
      battery: this._manualNodeDisplay("battery_power", direct.battery, computed.battery),
      batterySoc: direct.batterySoc,
      batteryStatus: this._batteryDirectionStatus(flows, direct.battery),
    };
  }

  _manualNodeDisplay(key, direct, automaticDisplay) {
    const configured = this._config?.entities?.[key];
    const automatic = this._config?.automatic_entities?.[key];
    const manuallySelected = this._config?.source_policy?.metrics?.[goSungrowFlowMetrics[key]]?.selection_origin === "manual" || (configured && automatic && configured.toLowerCase() !== automatic.toLowerCase());
    return manuallySelected ? direct : automaticDisplay;
  }

  _computedPower(key, operands, signs, direct) {
    const metric = goSungrowFlowMetrics[key];
    const policy = this._config?.source_policy?.metrics?.[metric];
    const plant = (key === "solar_power" && policy?.source_kind === "plant_canonical") ||
      policy?.source_kind === "plant_direct";
    const entity = this._config?.entities?.[key];
    const eligible = this._validPowerDisplay(direct) &&
      goSungrowSourceDecision(this._config, metric, entity, true) === "normal";
    if (eligible && (plant || key === "grid_power" || key === "battery_power")) return direct;
    if (operands.every((display) => this._validPowerDisplay(display) && display.numericValue >= 0)) {
      const units = { W: 1, kW: 1000, MW: 1000000 };
      const unit = operands[0].unit;
      const value = operands.reduce((sum, display, i) => sum + signs[i] * display.numericValue * units[display.unit] / units[unit], 0);
      return this._displayFromValue(value, unit, null, true);
    }
    if (eligible) return direct;
    return { formatted: "--", numericValue: NaN, available: false, numericValid: false, unit: "" };
  }

  // Plant totals and route sensors come from different requests. Routes derived
  // from the totals match the nodes (REQ-CARD-034).
  _plantFlows() {
    const entities = this._config.entities, source = this._config.source_policy?.metrics || {};
    const automatic = (key) => source[goSungrowFlowMetrics[key]]?.selection_origin === "automatic" &&
      (!this._config.automatic_entities?.[key] || this._config.automatic_entities[key].toLowerCase() === entities[key].toLowerCase()) &&
      goSungrowSourceDecision(this._config, goSungrowFlowMetrics[key], entities[key], true) === "normal";
    const routes = Object.keys(goSungrowFlowMetrics).filter((key) => key.includes("_to_") && entities[key]);
    if (!routes.every(automatic)) return null;
    const watts = (key) => {
      const kind = source[goSungrowFlowMetrics[key]]?.source_kind;
      const display = this._entityDisplay(key);
      const plant = kind === "plant_direct" || (key === "solar_power" && kind === "plant_canonical");
      return entities[key] && automatic(key) && plant && this._validPowerDisplay(display) ? goSungrowWatts(display.numericValue, display.unit) : NaN;
    };
    const solar = watts("solar_power"), home = watts("load_power"), grid = watts("grid_power");
    const battery = entities.battery_power ? watts("battery_power") : 0;
    const gap = Math.abs(solar + grid + battery - home);
    if (!(solar >= 0 && home >= 0 && gap <= Math.max(50, home * 0.05))) return null;

    const exported = Math.max(0, -grid), imported = Math.max(0, grid), charge = Math.max(0, -battery), discharge = Math.max(0, battery);
    const solarToGrid = Math.min(solar, exported);
    const solarToBattery = Math.min(charge, solar - solarToGrid);
    const gridToBattery = Math.min(imported, charge - solarToBattery);
    const gridToHome = Math.min(home, imported - gridToBattery);
    const rest = home - gridToHome;
    const solarToHome = discharge ? Math.min(rest, solar - solarToGrid - solarToBattery) : solar ? rest : 0;
    return Object.fromEntries(Object.entries({
      pv_to_grid_power: solarToGrid,
      pv_to_load_power: solarToHome,
      pv_to_battery_power: solarToBattery,
      grid_to_load_power: gridToHome,
      grid_to_battery_power: gridToBattery,
      battery_to_load_power: discharge ? rest - solarToHome : 0,
      battery_to_grid_power: Math.min(discharge, exported - solarToGrid),
    }).map(([key, value]) => [key, this._displayFromValue(value, "W", null, true)]));
  }

  _flowDisplays() {
    return {
      pv_to_grid_power: this._entityDisplay("pv_to_grid_power"),
      pv_to_load_power: this._entityDisplay("pv_to_load_power"),
      pv_to_battery_power: this._entityDisplay("pv_to_battery_power"),
      grid_to_load_power: this._entityDisplay("grid_to_load_power"),
      grid_to_battery_power: this._entityDisplay("grid_to_battery_power"),
      battery_to_load_power: this._entityDisplay("battery_to_load_power"),
    };
  }

  _validPowerDisplay(display) {
    return Boolean(display?.available && display.numericValid !== false &&
      Number.isFinite(display.numericValue) && ["W", "kW", "MW"].includes(display.unit));
  }

  _batteryDirectionStatus(flows, battery) {
    const charges = [flows.pv_to_battery_power, ...this._gridCharge(flows)];
    const discharge = flows.battery_to_load_power;
    let status = "unavailable";
    if ([...charges, discharge].every((display) => this._validPowerDisplay(display) &&
        display.unit === discharge.unit && display.numericValue >= 0)) {
      const charge = charges.reduce((sum, { numericValue }) => sum + numericValue, 0);
      const net = discharge.numericValue - charge;
      status = net > 0.01 ? "discharging" : net < -0.01 ? "charging" :
        charge <= 0.01 && discharge.numericValue <= 0.01 ? "idle" : "balanced";
    }
    if (battery && this._validPowerDisplay(battery) &&
        goSungrowSourceDecision(this._config, "battery_power", this._config.entities?.battery_power, true) === "normal") {
      const power = battery.numericValue;
      const conflict = (power > 0 && status === "charging") || (power < 0 && status === "discharging");
      status = conflict ? "unavailable" : power > 0 ? "discharging" : power < 0 ? "charging" : "idle";
    }
    return this._label(`battery_status_${status}`, {
      charging: "Battery charging", discharging: "Discharging", idle: "Idle",
      balanced: "Balanced flows", unavailable: "Direction unavailable",
    }[status]);
  }

  _activeWatts(display) {
    if (!this._validPowerDisplay(display)) return 0;
    const watts = Math.abs(goSungrowWatts(display.numericValue, display.unit));
    return Math.round(watts) >= 1 ? watts : 0;
  }

  _renderEdge(key, edge, display) {
    const kilowatts = this._activeWatts(display) / 1000;
    if (!kilowatts) {
      return `<g data-edge="${key}"><path class="edge-base" d="${edge.path}"></path></g>`;
    }
    const width = (2.5 + Math.min(kilowatts, 6) * 0.9).toFixed(2);
    const speed = (18 + 34 * Math.sqrt(kilowatts)).toFixed(1);
    return `
      <g class="flow-${edge.color}" data-edge="${key}">
        <path class="edge-active" d="${edge.path}" stroke-width="${width}"></path>
        <path class="edge-flow" d="${edge.path}" stroke-width="${width}" data-speed="${speed}"></path>
      </g>`;
  }

  _renderEdgeLabel(key, edge, display) {
    if (!this._activeWatts(display)) return "";
    const width = display.formatted.length * 7.2 + 8;
    return `
      <g class="route-pill flow-${edge.color}" data-edge="${key}" transform="translate(${edge.labelX.toFixed(1)} ${edge.labelY.toFixed(1)})">
        <rect x="${(-width / 2).toFixed(1)}" y="-11" width="${width.toFixed(1)}" height="22" rx="11"></rect>
        <text dy="5">${this._escape(display.formatted)}</text>
      </g>
    `;
  }

  _renderNode(key, node, displays, flows, layout) {
    const { x, y, r } = node;
    const display = displays[key];
    const entityId = this._entityIdForNode(key);
    const label = this._label({ solar: "node_pv", grid: "node_grid", home: "node_home", battery: "node_battery" }[key], key);
    const color = key === "grid" ? (display.numericValue < 0 ? "export" : "import") : key;
    const ring = this._ringSegments(key, displays, flows);
    const size = Math.max(13.5, Math.min(key === "home" ? 23 : 17, (2 * r - 16) / (display.formatted.length * 0.56))).toFixed(1);

    let caption = "", details = "", identity = "";
    if (key === "solar") {
      caption = `<text class="node-label" data-node-label="solar" x="${x}" y="${y - r - 9}">${this._escape(label)}</text>`;
    } else if (key === "home") {
      caption = `<text class="node-label" data-node-label="home" x="${x}" y="${y + 40}">${this._escape(label)}</text>`;
    } else {
      const status = key === "battery" ? displays.batteryStatus : this._gridDirectionStatus(display);
      const name = key === "battery" ? `${label} · ${displays.batterySoc.formatted}` : label;
      // Long texts move inward at the card edge instead of being cut off.
      const half = Math.max(name.length * 7.9, status.length * 7.2) / 2 + 4;
      const textX = Math.max(half, Math.min(layout.width - half, x)).toFixed(1);
      caption = `<text class="node-label" data-node-label="${key}"${key === "battery" ? ` data-chip="soc"` : ""} x="${textX}" y="${y + r + 21}">${this._escape(name)}</text>`;
      details = `<text class="node-status" x="${textX}" y="${y + r + 40}">${this._escape(status)}</text>`;
      if (key === "battery") identity = `${this._label("battery_power_caption", "Battery power")}: ${display.formatted}; ${status}`;
    }
    const lift = key === "home" ? -11 : 0;
    return `
      <g class="node-button node-${color}" data-node="${key}" ${entityId ? `data-entity="${this._escape(entityId)}"` : identity ? "" : `role="presentation"`} ${identity ? `role="img" aria-label="${this._escape(identity)}"` : ""}>
        ${identity ? `<title>${this._escape(identity)}</title>` : ""}
        <circle class="node-ring" cx="${x}" cy="${y}" r="${r - 2.5}"></circle>
        ${ring.map(({ color: segment, start, share }) => `<circle class="ring-share flow-${segment}" cx="${x}" cy="${y}" r="${r - 2.5}" pathLength="100" stroke-dasharray="${share.toFixed(2)} ${(100 - share).toFixed(2)}" stroke-dashoffset="${(-start).toFixed(2)}" transform="rotate(-90 ${x} ${y})"></circle>`).join("")}
        <g class="node-icon" transform="translate(${x - 13} ${y + lift - 29}) scale(1.083)">${this._nodeIcon(key)}</g>
        <text class="node-value${this._activeWatts(display) ? "" : " idle"}" data-node="${key}" data-chip="power" x="${x}" y="${y + lift + (key === "home" ? 25 : 21)}" style="font-size:${size}px">${this._escape(display.formatted)}</text>
        ${caption}
        ${details}
      </g>
    `;
  }

  // Home shows where its power comes from, battery its state of charge.
  _ringSegments(key, displays, flows) {
    if (key === "battery") {
      const soc = displays.batterySoc;
      return soc.available && soc.numericValue > 0 ? [{ color: "battery", start: 0, share: soc.numericValue }] : [];
    }
    if (key !== "home" || !this._validPowerDisplay(displays.home)) return [];
    const sources = [["solar", "pv_to_load_power"], ["battery", "battery_to_load_power"], ["import", "grid_to_load_power"]]
      .map(([color, flow]) => ({ color, watts: this._activeWatts(flows[flow]) }))
      .filter(({ watts }) => watts);
    const total = Math.max(this._activeWatts(displays.home), sources.reduce((sum, { watts }) => sum + watts, 0));
    let start = 0;
    return sources.map(({ color, watts }) => {
      const segment = { color, start, share: watts / total * 100 };
      start += segment.share;
      return segment;
    });
  }

  _gridDirectionStatus(grid) {
    const status = !this._validPowerDisplay(grid) ? "unavailable" :
      !this._activeWatts(grid) ? "idle" : grid.numericValue > 0 ? "import" : "export";
    return this._label(`grid_status_${status}`, status);
  }

  _nodeIcon(key) {
    return {
      solar: `<circle cx="12" cy="12" r="4.2"></circle><path d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M5.3 18.7l1.4-1.4M17.3 6.7l1.4-1.4"></path>`,
      home: `<path d="M3.5 11.5 12 4l8.5 7.5M6 9.8V20h12V9.8M10 20v-5.5h4V20"></path>`,
      battery: `<rect x="6.5" y="5" width="11" height="16" rx="2.5"></rect><path d="M10 2.8h4M12.6 9l-2.4 4h3.6l-2.4 4"></path>`,
      grid: `<path d="M12 3 7 21M12 3l5 18M5 8.5h14M6.5 13h11M9.5 12l5.7 6M14.5 12l-5.7 6"></path>`,
    }[key];
  }

  _entityIdForNode(key) {
    const mapping = {
      solar: "solar_power",
      grid: "grid_power",
      home: "load_power",
      battery: "battery_power",
    };
    return this._config?.entities?.[mapping[key]] || "";
  }

  _entityDisplay(key) {
    const entityId = this._config?.entities?.[key];
    const stateObj = entityId && this._hass ? this._hass.states[entityId] : null;
    const unit = stateObj?.attributes?.unit_of_measurement || "";

    if (!stateObj || goSungrowSourceDecision(this._config, goSungrowFlowMetrics[key], entityId) === "withheld") {
      return { formatted: "--", numericValue: 0, unit: "", available: false };
    }

    const stamp = stateObj.last_updated || stateObj.last_changed;
    const age = stamp ? Date.now() - Date.parse(stamp) : 0;
    if (!Number.isFinite(age) || age > 1800000 || age < -300000) return { formatted: "--", numericValue: NaN, numericValid: false, unit, available: false };

    const numericValue = goSungrowFiniteNumber(stateObj.state);
    if (!Number.isFinite(numericValue) || (key === "battery_soc" && (numericValue < 0 || numericValue > 100))) {
      return { formatted: "--", numericValue: NaN, unit, available: false, numericValid: false };
    }

    return {
      formatted: this._formatNumber(numericValue, unit),
      numericValue,
      numericValid: Number.isFinite(Number(stateObj.state)) && String(stateObj.state).trim() !== "",
      unit,
      available: true,
    };
  }

  _displayFromValue(value, unit, fallback, useComputed) {
    if (!useComputed) {
      return fallback;
    }

    return {
      formatted: this._formatNumber(value, unit || fallback?.unit || ""),
      numericValue: value,
      unit: unit || fallback?.unit || "",
      available: true,
    };
  }

  _formatNumber(value, unit) {
    const power = goSungrowPower(value, unit, this._locale());
    if (power) return power;
    if (unit === "%") {
      return `${new Intl.NumberFormat(this._locale(), {
        minimumFractionDigits: 0,
        maximumFractionDigits: 0,
      }).format(value)} ${unit}`;
    }

    return `${new Intl.NumberFormat(this._locale(), {
      minimumFractionDigits: 2,
      maximumFractionDigits: 2,
    }).format(value)}${unit ? ` ${unit}` : ""}`;
  }

  _locale() {
    return this._hass?.locale?.language || navigator.language || "en-US";
  }

  _label(key, fallback) {
    const configLabel = this._config?.labels?.[key];
    if (typeof configLabel === "string" && configLabel.trim() !== "") {
      return configLabel;
    }

    const locale = this._locale().toLowerCase().replaceAll("_", "-");
    const locales = this._labelsByLocale();
    const candidates = [locale];
    if (locale.includes("-")) {
      candidates.push(locale.split("-")[0]);
    }
    candidates.push("en");

    for (const candidate of candidates) {
      const table = locales[candidate];
      if (!table) {
        continue;
      }
      const localized = table[key];
      if (typeof localized === "string" && localized.trim() !== "") {
        return localized;
      }
    }
    return fallback;
  }

  _labelsByLocale() {
    return {
      en: {
        live_connecting: "Connecting …",
        live_live: "Live",
        live_values_from: "Values from",
        live_calculated: "Home consumption and flows are calculated",
        live_standard: "Standard",
        live_stale: "Standard · Live interrupted",
        live_pause: "Live display paused",
        live_restart: "Restart live data",
        node_pv: "PV",
        node_grid: "Grid",
        node_home: "Home",
        node_battery: "Battery",
        battery_power_caption: "Battery power",
        battery_status_charging: "Battery charging",
        battery_status_discharging: "Discharging",
        battery_status_idle: "Idle",
        battery_status_balanced: "Balanced flows",
        battery_status_unavailable: "Direction unavailable",
        grid_status_import: "Import",
        grid_status_export: "Export",
        grid_status_idle: "Idle",
        grid_status_unavailable: "No value",
      },
      sv: {
        live_connecting: "Ansluter …",
        live_live: "Live",
        live_values_from: "Värden från",
        live_calculated: "Husförbrukning och energiflöden beräknas",
        live_standard: "Standard",
        live_stale: "Standard · Live avbruten",
        live_pause: "Livevisning pausad",
        live_restart: "Starta om livedata",
        node_pv: "PV",
        node_grid: "Nät",
        node_home: "Hem",
        node_battery: "Batteri",
        battery_power_caption: "Batterieffekt",
        battery_status_charging: "Batteriet laddas",
        battery_status_discharging: "Urladdar",
        battery_status_idle: "Inaktiv",
        battery_status_balanced: "Balanserade flöden",
        battery_status_unavailable: "Riktning ej tillgänglig",
        grid_status_import: "Import",
        grid_status_export: "Export",
        grid_status_idle: "Inaktiv",
        grid_status_unavailable: "Inget värde",
      },
      de: {
        live_connecting: "Verbinde …",
        live_live: "Live",
        live_values_from: "Werte von",
        live_calculated: "Hausverbrauch und Energieflüsse sind berechnet",
        live_standard: "Standard",
        live_stale: "Standard · Live unterbrochen",
        live_pause: "Live-Anzeige pausiert",
        live_restart: "Live-Daten erneut starten",
        node_pv: "PV",
        node_grid: "Netz",
        node_home: "Haus",
        node_battery: "Batterie",
        battery_power_caption: "Batterieleistung",
        battery_status_charging: "Batterie wird geladen",
        battery_status_discharging: "Entlädt",
        battery_status_idle: "Inaktiv",
        battery_status_balanced: "Ausgeglichene Flüsse",
        battery_status_unavailable: "Richtung nicht verfügbar",
        grid_status_import: "Bezug",
        grid_status_export: "Einspeisung",
        grid_status_idle: "Inaktiv",
        grid_status_unavailable: "Kein Wert",
      },
      es: {
        live_connecting: "Conectando …",
        live_live: "En vivo",
        live_values_from: "Valores de las",
        live_calculated: "Consumo del hogar y flujos calculados",
        live_standard: "Estándar",
        live_stale: "Estándar · En vivo interrumpido",
        live_pause: "Vista en vivo pausada",
        live_restart: "Reiniciar datos en vivo",
        node_pv: "Solar",
        node_grid: "Red",
        node_home: "Casa",
        node_battery: "Batería",
        battery_power_caption: "Potencia de batería",
        battery_status_charging: "Cargando la batería",
        battery_status_discharging: "Descargando",
        battery_status_idle: "Inactiva",
        battery_status_balanced: "Flujos equilibrados",
        battery_status_unavailable: "Dirección no disponible",
        grid_status_import: "Importación",
        grid_status_export: "Exportación",
        grid_status_idle: "Inactiva",
        grid_status_unavailable: "Sin valor",
      },
    };
  }

  _escape(value) {
    return String(value)
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;")
      .replaceAll("'", "&#39;");
  }

  _fire(type, detail) {
    this.dispatchEvent(
      new CustomEvent(type, {
        detail,
        bubbles: true,
        composed: true,
      }),
    );
  }
}

const goSungrowBaseStyles = `
  :host { display: block; }
  ha-card { display: block; padding: 16px; color: var(--primary-text-color); font-variant-numeric: tabular-nums; }
  button { font: inherit; color: inherit; background: none; border: 0; padding: 0; text-align: left; cursor: pointer; }
  button:focus-visible, svg:focus-visible { outline: 2px solid var(--primary-color); outline-offset: 2px; }
  .note { font-size: 14px; color: var(--secondary-text-color); }
  .value { color: var(--primary-text-color); font-weight: 500; white-space: nowrap; }
`;

// Shared behavior of the today card, the history chart card and the page cards.
class GoSungrowBaseCard extends HTMLElement {
  setConfig(config) {
    this._config = config;
    if (!this.shadowRoot) {
      this.attachShadow({ mode: "open" });
      this.shadowRoot.addEventListener("click", (event) => {
        const entityId = event.target.closest("[data-entity]")?.getAttribute("data-entity");
        if (entityId) this.dispatchEvent(new CustomEvent("hass-more-info", { detail: { entityId }, bubbles: true, composed: true }));
      });
    }
    this._render();
  }

  set hass(hass) {
    this._hass = hass;
    this._render();
  }

  connectedCallback() { goSungrowRows.join(this); }
  disconnectedCallback() { goSungrowRows.leave(this); }

  getGridOptions() { return { rows: "auto", columns: "full", min_columns: 6 }; }

  _paint(body) {
    const markup = `<style>${goSungrowBaseStyles}${this.constructor.styles}</style><ha-card>${body}</ha-card>`;
    if (markup === this._markup) return;
    this._markup = markup;
    const next = document.createElement("template");
    next.innerHTML = markup;
    goSungrowPatch(this.shadowRoot, next.content);
  }

  _label(key, fallback) {
    const label = this._config.labels?.[key];
    return typeof label === "string" && label.trim() ? label : fallback;
  }

  _locale() { return this._hass?.locale?.language || navigator.language || "en-US"; }

  _number(value, digits) {
    return new Intl.NumberFormat(this._locale(), { minimumFractionDigits: digits, maximumFractionDigits: digits }).format(value);
  }

  _energy(kilowattHours) {
    const size = Math.abs(kilowattHours);
    return `${this._number(kilowattHours, size >= 100 ? 0 : size >= 10 ? 1 : 2)} kWh`;
  }

  _escape(value) {
    return String(value).replace(/[&<>"']/g, (char) => `&#${char.charCodeAt(0)};`);
  }

  _notices() {
    return Object.entries(this._config.source_policy?.metrics || {}).filter(([, policy]) => policy.display_decision !== "normal")
      .map(([metric, policy]) => {
        const warned = policy.display_decision === "warned";
        const notice = this._label(warned ? "source_manual_unverified" : "source_withheld", warned ? "Unverified manual source. Review Data Sources." : "Source withheld. Review Data Sources.");
        return `<div class="note" role="note">${this._escape(`${this._label(`source_metric_${metric}`, metric)}: ${notice}`)}</div>`;
      }).join("");
  }
}

class GoSungrowEnergyTodayCard extends GoSungrowBaseCard {
  static getStubConfig() {
    return {
      type: "custom:gosungrow-energy-today-card-v1",
      entities: Object.fromEntries(Object.keys(goSungrowTodayMetrics).map((key) => [key, `sensor.example_${key}`])),
    };
  }

  static styles = `
    section + section { margin-top: calc(22px + var(--spread, 0px)); }
    .head { display: flex; justify-content: space-between; gap: 8px; width: 100%; font-size: 16px; font-weight: 500; }
    .bar { display: flex; gap: 3px; height: 22px; margin-top: 8px; border-radius: 6px; overflow: hidden; background: var(--divider-color, #87919a55); }
    .bar i { border-radius: 3px; }
    section { container-type: inline-size; }
    .parts { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px 12px; margin-top: 10px; font-size: 14px; color: var(--secondary-text-color); }
    .parts.four { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .parts .value { display: block; font-size: 15px; }
    @container (max-width: 330px) {
      .parts, .parts.four { grid-template-columns: minmax(0, 1fr); }
      .parts .value { float: right; }
    }
    .swatch { display: inline-block; width: 9px; height: 9px; border-radius: 3px; margin-right: 6px; }
    .note { margin-bottom: 10px; }
  `;

  setConfig(config) {
    if (!config?.entities) throw new Error("Missing required config.entities");
    super.setConfig(config);
  }

  getCardSize() { return 6; }

  // Energy is returned in kWh, the state of charge in percent.
  _reading(key) {
    const entity = this._config.entities[key];
    if (!entity) return null;
    const decision = goSungrowSourceDecision(this._config, goSungrowTodayMetrics[key], entity);
    const state = decision === "withheld" ? null : this._hass?.states?.[entity];
    const factor = (key === "battery_soc" ? { "%": 1 } : { Wh: 0.001, kWh: 1, MWh: 1000 })[state?.attributes?.unit_of_measurement];
    let value = goSungrowFiniteNumber(state?.state) * factor;
    if (value < 0 || (key === "battery_soc" && value > 100)) value = NaN;
    return { entity, decision, value };
  }

  _balance(key, name, parts) {
    const total = this._reading(key);
    const shown = parts.map(([part, label, color]) => ({ label, color, ...this._reading(part) })).filter(({ entity }) => entity);
    if (!total && !shown.length) return "";
    const sum = shown.reduce((result, { value }) => result + (value || 0), 0);
    const rest = shown.length === parts.length && shown.every(({ value }) => Number.isFinite(value)) ? total?.value - sum : 0;
    if (rest >= 0.05) shown.push({ label: this._label("not_assigned", "Not assigned"), color: "var(--secondary-text-color)", value: rest });
    return this._block(total, name, (value) => this._energy(value), Math.max(total?.value || 0, sum), shown);
  }

  _block(total, name, format, length, parts) {
    const text = ({ value } = {}) => Number.isFinite(value) ? format(value) : "–";
    const target = (reading) => reading?.entity ? `data-entity="${this._escape(reading.entity)}"` : "disabled";
    return `
      <section>
        <button type="button" class="head" ${target(total)}><span>${this._escape(name)}</span><span class="value">${this._escape(text(total || {}))}</span></button>
        <div class="bar" aria-hidden="true">${parts.filter(({ value }) => value > 0).map(({ value, color }) => `<i style="width:${(value / length * 100).toFixed(2)}%;background:${color}"></i>`).join("")}</div>
        ${total === parts[0] ? "" : `<div class="parts${parts.length === 4 ? " four" : ""}">${parts.map((part) => `
          <button type="button" ${target(part)}><span class="swatch" style="background:${part.color}"></span>${this._escape(part.label)}<span class="value">${this._escape(text(part))}</span></button>`).join("")}</div>`}
      </section>`;
  }

  _render() {
    if (!this.shadowRoot) return;
    const { solar, battery, gridImport, gridExport } = goSungrowColors;
    const soc = this._reading("battery_soc");
    if (soc) soc.color = battery;
    const blocks = [
      this._balance("production", this._label("production", "PV Yield"), [
        ["pv_to_home", this._label("pv_to_home", "Direct To Home"), solar],
        ["pv_to_battery", this._label("pv_to_battery", "Into Battery"), battery],
        ["feed_in", this._label("feed_in", "Feed-in"), gridExport],
      ]),
      this._balance("consumption", this._label("consumption", "Consumption"), [
        ["pv_to_home", this._label("solar_to_home", "Direct From Solar"), solar],
        ["battery_discharge", this._label("battery_discharge", "Out Of Battery"), battery],
        ["grid_import", this._label("grid_import", "Grid Import"), gridImport],
      ]),
      soc ? this._block(soc, this._label("battery_soc", "Battery Level"), (value) => `${this._number(value, 0)} %`, 100, [soc]) : "",
    ].filter(Boolean);
    const grow = this._grow || 0;
    this._give = 8 * (blocks.length - 1);
    const style = blocks.length > 1 ? `--spread:${(grow / (blocks.length - 1)).toFixed(1)}px` : `padding-bottom:${grow.toFixed(1)}px`;
    this._paint(`${this._notices()}<div${grow ? ` style="${style}"` : ""}>${blocks.join("")}</div>`);
  }
}

const goSungrowHour = 3600000;

function goSungrowAxis(low, high) {
  const rough = ((high - low) || 1) / 4;
  const power = 10 ** Math.floor(Math.log10(rough));
  const step = [1, 2, 5, 10].find((factor) => factor * power >= rough) * power;
  return { low: Math.floor(low / step + 1e-9) * step, high: Math.max(step, Math.ceil(high / step - 1e-9) * step), step };
}

// An unchanged state is recorded once. A value therefore holds until shortly
// before the next one instead of drifting towards it.
const goSungrowHold = 300000;

class GoSungrowHistoryChartCard extends GoSungrowBaseCard {
  _give = 60;

  static getStubConfig() {
    return {
      type: "custom:gosungrow-history-chart-card-v1",
      hours_to_show: 24,
      entities: [{ entity: "sensor.example_solar_power", name: "Solar", color: goSungrowColors.solar, fill: true }],
    };
  }

  static styles = `
    .top { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 0 12px; font-size: 14px; color: var(--secondary-text-color); }
    .chart { display: block; width: 100%; margin-top: 4px; touch-action: pan-y; }
    .chart text { font-size: 13px; fill: var(--secondary-text-color); }
    .grid { stroke: var(--divider-color, #87919a55); }
    .mark { stroke: var(--secondary-text-color); stroke-opacity: 0.6; }
    .cursor { stroke: var(--secondary-text-color); stroke-dasharray: 3 5; }
    .line { fill: none; stroke-width: 2.2; stroke-linejoin: round; stroke-linecap: round; }
    .line.wide { stroke-width: 6; stroke-opacity: 0.55; }
    .line.dotted { stroke-dasharray: 1 5; }
    .area { fill-opacity: 0.16; }
    .dot { stroke: var(--ha-card-background, var(--card-background-color, #fff)); stroke-width: 2; }
    .legend { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 13em), 1fr)); gap: 5px 24px; margin-top: 12px; font-size: 15px; color: var(--secondary-text-color); }
    .legend button { display: flex; align-items: center; gap: 8px; width: 100%; }
    .legend i { flex: none; width: 16px; border-top: 3px solid; }
    .legend i.wide { border-top-width: 6px; opacity: 0.55; }
    .legend i.dotted { border-top-style: dotted; }
    .legend .value { margin-left: auto; }
  `;

  setConfig(config) {
    if (!Array.isArray(config?.entities) || !config.entities.length) throw new Error("Missing required config.entities");
    this._series = config.entities.map((entry) => typeof entry === "string" ? { entity: entry } : entry);
    const key = JSON.stringify([this._series.map(({ entity }) => entity), config.hours_to_show]);
    if (key !== this._key) {
      this._key = key;
      this._history = null;
      this._request = null;
      this._failed = false;
      this._fetchedAt = 0;
    }
    const first = !this.shadowRoot;
    super.setConfig(config);
    if (first) {
      this.shadowRoot.addEventListener("pointermove", (event) => this._select(event));
      this.shadowRoot.addEventListener("pointerdown", (event) => this._select(event));
      this.shadowRoot.addEventListener("keydown", (event) => this._step(event));
      this.shadowRoot.addEventListener("focusout", () => this._clear());
      this.addEventListener("pointerleave", () => this._clear());
    }
    this._schedule();
  }

  // Home Assistant reports every state change, most concern other entities.
  set hass(hass) {
    const previous = this._hass;
    if (previous?.locale === hass?.locale && this._series?.every(({ entity }) => previous?.states?.[entity] === hass?.states?.[entity])) this._hass = hass;
    else super.hass = hass;
    this._schedule();
  }

  connectedCallback() {
    super.connectedCallback();
    this._visible = typeof IntersectionObserver === "undefined";
    if (!this._visible) {
      this._intersection = new IntersectionObserver((entries) => {
        this._visible = entries[entries.length - 1].isIntersecting;
        this._schedule();
      });
      this._intersection.observe(this);
    }
    if (typeof ResizeObserver !== "undefined") {
      this._resize = new ResizeObserver(() => { if (this._renderedWidth !== this._width()) this._render(); });
      this._resize.observe(this);
    }
    this._onVisibility = () => this._schedule();
    document.addEventListener("visibilitychange", this._onVisibility);
    this._schedule();
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    document.removeEventListener("visibilitychange", this._onVisibility);
    this._intersection?.disconnect();
    this._resize?.disconnect();
    clearTimeout(this._timer);
    this._visible = false;
  }

  getCardSize() { return 5; }

  _span() { return (Number(this._config.hours_to_show) > 0 ? Number(this._config.hours_to_show) : 24) * goSungrowHour; }
  _now() { return Date.now(); }
  _width() { return Math.max(200, (this.shadowRoot?.querySelector?.("ha-card")?.clientWidth || this.clientWidth || 480) - 32); }

  // Fetch when due and only while the card can be seen.
  _schedule() {
    clearTimeout(this._timer);
    if (!this.isConnected || !this._visible || document.visibilityState === "hidden" || !this._hass?.callWS || this._request) return;
    const wait = this._fetchedAt + Math.max(10, Number(this._config.refresh_interval) || 60) * 1000 - this._now();
    if (wait > 0) this._timer = setTimeout(() => this._schedule(), wait);
    else this._fetch();
  }

  async _fetch() {
    const now = this._now();
    const request = this._request = {};
    this._fetchedAt = now;
    let history = null;
    try {
      history = await this._hass.callWS({
        type: "history/history_during_period",
        start_time: new Date(now - this._span()).toISOString(),
        end_time: new Date(now).toISOString(),
        entity_ids: [...new Set(this._series.map(({ entity }) => entity))],
        minimal_response: true,
        no_attributes: true,
      });
    } catch { /* The card shows a notice and keeps the values it already has. */ }
    if (this._request !== request) return;
    this._request = null;
    this._failed = !history;
    if (history) this._history = history;
    this._render();
    this._schedule();
  }

  // One unit per chart: kW for power, kWh for energy, otherwise the unit itself.
  _unit(entity) {
    const unit = this._hass?.states?.[entity]?.attributes?.unit_of_measurement;
    if (["W", "kW", "MW"].includes(unit)) return { name: "kW", factor: { W: 0.001, kW: 1, MW: 1000 }[unit] };
    if (["Wh", "kWh", "MWh"].includes(unit)) return { name: "kWh", factor: { Wh: 0.001, kWh: 1, MWh: 1000 }[unit] };
    return unit ? { name: unit, factor: 1 } : null;
  }

  // Points in time order, a NaN value marks a gap.
  _points(entity, factor, start, end) {
    const rows = (this._history?.[entity] || []).map((row) => ({ at: (row.lu ?? row.lc) * 1000, value: goSungrowFiniteNumber(row.s) * factor }));
    const state = this._hass?.states?.[entity];
    const changed = Date.parse(state?.last_updated || state?.last_changed);
    if (state && (!rows.length || changed > rows[rows.length - 1].at)) rows.push({ at: changed || end, value: goSungrowFiniteNumber(state.state) * factor });
    return rows.filter(({ at }) => at <= end).map(({ at, value }) => ({ at: Math.max(at, start), value }));
  }

  _valueAt(points, at) {
    let value = NaN;
    for (const point of points) {
      if (point.at > at) break;
      value = point.value;
    }
    return value;
  }

  // Runs of drawable corners; every value holds until shortly before the next.
  _runs(points, end) {
    const runs = [];
    let run = null;
    points.forEach(({ at, value }, index) => {
      if (!Number.isFinite(value)) { run = null; return; }
      if (!run) runs.push(run = []);
      run.push([at, value]);
      const next = points[index + 1];
      const until = !next ? end : Number.isFinite(next.value) ? next.at - goSungrowHold : next.at;
      if (until > at) run.push([until, value]);
    });
    return runs;
  }

  _format(value, unit) {
    if (!Number.isFinite(value)) return "–";
    if (unit === "kW") return goSungrowPower(value, unit, this._locale());
    if (unit === "kWh") return this._energy(value);
    return `${this._number(value, unit === "%" ? 0 : 2)} ${unit}`;
  }

  _axis(series, unit) {
    if (unit === "%") return { low: 0, high: 100, step: 25 };
    const values = series.flatMap(({ runs }) => runs.flat().map(([, value]) => value));
    return goSungrowAxis(Math.min(0, ...values), Math.max(0, ...values));
  }

  _select(event) {
    const chart = event.target.closest?.(".chart");
    if (!chart || !this._plot) return this._clear();
    const { left, width, start, end } = this._plot;
    const x = event.clientX - chart.getBoundingClientRect().left;
    this._setCursor(start + (x - left) / width * (end - start));
  }

  _step(event) {
    if (!event.target.closest?.(".chart") || !this._plot) return;
    const { start, end } = this._plot;
    const targets = { ArrowLeft: (this._cursor ?? end) - goSungrowHour / 4, ArrowRight: (this._cursor ?? end) + goSungrowHour / 4, Home: start, End: end };
    if (event.key === "Escape") this._clear();
    if (!(event.key in targets)) return;
    event.preventDefault();
    this._setCursor(targets[event.key]);
  }

  _setCursor(at) {
    this._cursor = Math.max(this._plot.start, Math.min(this._plot.end, at));
    this._render();
  }

  _clear() {
    if (this._cursor === undefined) return;
    this._cursor = undefined;
    this._render();
  }

  // Home Assistant keeps the time of the last change, not of the last reading.
  _lastChange(series) {
    const times = series.filter(({ points }) => Number.isFinite(points[points.length - 1]?.value))
      .map(({ entity }) => Date.parse(this._hass.states[entity]?.last_updated)).filter(Number.isFinite);
    return times.length ? Math.max(...times) : NaN;
  }

  _time(at, now) {
    const options = { hour: "2-digit", minute: "2-digit" };
    if (new Date(at).toDateString() !== new Date(now).toDateString()) options.weekday = "short";
    return new Intl.DateTimeFormat(this._locale(), options).format(at);
  }

  _lineStyle({ dotted, wide }) { return wide ? "wide" : dotted ? "dotted" : ""; }

  _render() {
    if (!this.shadowRoot || !this._hass) return;
    this._renderedWidth = this._width();
    // Whole minutes keep the drawing unchanged between unrelated updates.
    const end = Math.ceil(this._now() / 60000) * 60000, start = end - this._span();
    const units = this._series.map(({ entity }) => this._unit(entity));
    const unit = units.find(Boolean)?.name || "";
    const series = this._series.map((entry, index) => {
      const points = units[index]?.name === unit ? this._points(entry.entity, units[index].factor, start, end) : [];
      return { ...entry, points, runs: this._history ? this._runs(points, end) : [] };
    });
    const cursor = this._cursor === undefined ? undefined : Math.max(start, this._cursor);
    const at = cursor ?? end;
    const title = (entry) => entry.name || this._hass.states[entry.entity]?.attributes?.friendly_name || entry.entity;
    const legend = series.map((entry) => {
      const value = this._valueAt(entry.points, at);
      const color = value < 0 && entry.negative_color || entry.color;
      return `<button type="button" data-entity="${this._escape(entry.entity)}"><i class="${this._lineStyle(entry)}" style="border-color:${this._escape(color)}"></i><span>${this._escape(title(entry))}</span><span class="value">${this._escape(this._format(value, unit))}</span></button>`;
    }).join("");
    const label = cursor === undefined ? this._label("period", "Last 24 hours") : this._time(cursor, end);
    const changed = this._lastChange(series);
    this._paint(`
      ${this._failed ? `<div class="note" role="status">${this._escape(this._label("unavailable", "History unavailable"))}</div>` : ""}
      <div class="top"><span>${Number.isFinite(changed) ? this._escape(`${this._label("last_change", "Last change")} ${this._time(changed, end)}`) : ""}</span><span>${this._escape(unit ? `${unit}, ${label}` : label)}</span></div>
      ${this._chart(series, unit, start, end, cursor, series.map(title).join(", "))}
      <div class="legend">${legend}</div>`);
  }

  _chart(series, unit, start, end, cursor, names) {
    const width = this._renderedWidth, height = 220 + Math.round(this._grow || 0), top = 10, bottom = height - 24;
    const { low, high, step } = this._axis(series, unit);
    const digits = Math.max(0, -Math.floor(Math.log10(step) + 1e-9));
    const ticks = Array.from({ length: Math.round((high - low) / step) + 1 }, (_, index) => low + index * step);
    const texts = ticks.map((tick) => this._number(Math.abs(tick) < step / 2 ? 0 : tick, digits));
    const left = Math.max(...texts.map((text) => text.length)) * 7.4 + 10, right = width - 8;
    this._plot = { left, width: right - left, start, end };
    const x = (at) => (left + (at - start) / (end - start) * (right - left)).toFixed(1);
    const y = (value) => (bottom - (value - low) / (high - low) * (bottom - top)).toFixed(1);
    const zero = y(0);

    const grid = ticks.map((tick, index) => `<path class="${low < 0 && Math.abs(tick) < step / 2 ? "mark" : "grid"}" d="M${left} ${y(tick)}H${right}"></path><text x="${left - 8}" y="${Number(y(tick)) + 4}" text-anchor="end">${this._escape(texts[index])}</text>`);
    const midnight = new Date(end).setHours(0, 0, 0, 0);
    if (this._config.day_marker && midnight > start) grid.push(`<path class="mark" data-day d="M${x(midnight)} ${top}V${bottom}"></path>`);
    const every = Math.max(1, Math.ceil((end - start) / goSungrowHour / 4));
    const tick = new Date(start);
    tick.setMinutes(0, 0, 0);
    for (; tick.getTime() <= end; tick.setHours(tick.getHours() + 1)) {
      const position = Number(x(tick.getTime()));
      if (tick.getHours() % every || position < left + 18 || position > right - 18) continue;
      grid.push(`<text x="${position}" y="${height - 5}" text-anchor="middle">${this._escape(new Intl.DateTimeFormat(this._locale(), { hour: "2-digit", minute: "2-digit" }).format(tick))}</text>`);
    }

    const areas = [], wide = [], lines = [], dots = [];
    for (const entry of series) {
      const paths = entry.runs.map((run) => run.map(([at, value], index) => `${index ? "L" : "M"}${x(at)} ${y(value)}`).join(""));
      const color = this._escape(entry.color);
      if (entry.fill) entry.runs.forEach((run, index) => areas.push(`<path class="area" style="fill:${color}" d="${paths[index]}L${x(run[run.length - 1][0])} ${zero}L${x(run[0][0])} ${zero}Z"></path>`));
      const draw = (stroke, clip = "") => `<path class="line ${this._lineStyle(entry)}" style="stroke:${this._escape(stroke)}" d="${paths.join("")}"${clip}></path>`;
      if (paths.length) (entry.wide ? wide : lines).unshift(entry.negative_color && low < 0 ? draw(entry.color, ` clip-path="url(#above)"`) + draw(entry.negative_color, ` clip-path="url(#below)"`) : draw(entry.color));
      const value = this._valueAt(entry.points, cursor ?? end);
      if (paths.length && Number.isFinite(value)) dots.push(`<circle class="dot" style="fill:${this._escape(value < 0 && entry.negative_color || entry.color)}" cx="${x(cursor ?? end)}" cy="${y(value)}" r="4"></circle>`);
    }
    return `
      <svg class="chart" style="height:${height}px" viewBox="0 0 ${width} ${height}" tabindex="0" role="img" aria-label="${this._escape(`${names}, ${this._label("period", "Last 24 hours")}`)}">
        <defs><clipPath id="above"><rect width="${width}" height="${zero}"></rect></clipPath><clipPath id="below"><rect y="${zero}" width="${width}" height="${height}"></rect></clipPath></defs>
        ${grid.join("")}${areas.join("")}${wide.join("")}${lines.join("")}
        ${cursor === undefined ? "" : `<path class="cursor" d="M${x(cursor)} ${top}V${bottom}"></path>`}
        ${dots.join("")}
      </svg>`;
  }
}

function goSungrowStatisticRows(rows) {
  return (rows || [])
    .map(({ start, ...row }) => ({ start: new Date(start).getTime(), ...Object.fromEntries(["min", "max", "state", "change", "sum"].map((type) => [type, goSungrowFiniteNumber(row[type])])) }))
    .filter(({ start }) => Number.isFinite(start))
    .sort((left, right) => left.start - right.start);
}

// The source corrects a closing value slightly after midnight.
const goSungrowKept = (value, close) => close > 0 && value >= close && value <= close * 1.1;
const goSungrowStood = ({ min, max }) => max > 0 && min === max;

// Days whose `max` can stem from the day before.
function goSungrowUncertainDays(rows, today) {
  let close = Infinity, sure = false;
  return rows.filter((row) => {
    const { start, max } = row;
    if (start >= today || !Number.isFinite(max)) return false;
    const uncertain = max > 0 && !goSungrowStood(row) && (sure ? goSungrowKept(max, close) : max <= close * 1.1);
    close = max;
    sure = !uncertain;
    return uncertain;
  });
}

// Energy of each day from daily rows, and from hourly rows where they exist.
// `kept` holds the closing value that a counter may still show today.
function goSungrowDailyTotals(daily, hourly, today) {
  const totals = {}, kept = {}, interrupted = new Set();
  for (const [id, rows] of Object.entries(daily)) {
    const hours = new Map();
    for (const hour of hourly[id] || []) {
      const day = goSungrowPeriodStart("day", hour.start);
      hours.set(day, [...(hours.get(day) || []), hour]);
    }
    totals[id] = new Map();
    let close = 0;
    for (const row of rows) {
      const { start, min, max, state, change, sum } = row;
      const day = goSungrowPeriodStart("day", start);
      const counter = Number.isFinite(max);
      if (day >= today) {
        kept[id] = (counter ? min < close : change !== 0 || state < close) ? 0 : close;
        break;
      }
      const own = counter && hours.get(day) || [];
      let value = counter ? max : Number.isFinite(state) ? state : sum;
      let last = own.length ? own[own.length - 1].max : value;
      if (counter ? goSungrowStood(row) : change === 0 && state > 0 && state === close) value = NaN;
      else if (own.length && goSungrowKept(max, close)) {
        const restart = own.findIndex((hour) => hour.min < close);
        const later = own.slice(restart + 1);
        if (restart < 0) value = NaN;
        else if (later.length) value = Math.max(...later.map((hour) => hour.max));
        else value = last = own[restart].min;
      }
      if (Number.isNaN(value)) interrupted.add(day);
      else totals[id].set(day, value);
      close = last;
    }
    kept[id] ??= close;
  }
  // A counter at zero shows the interruption only through the others.
  for (const days of Object.values(totals)) for (const day of interrupted) if (days.get(day) === 0) days.delete(day);
  return { totals, kept };
}

// `request` reads statistics of some entities between two times.
async function goSungrowDailyEnergy(request, entities, start, end, today) {
  if (!entities.length) return { totals: {}, kept: {} };
  const read = async (ids, ...range) => {
    const response = await request(ids, ...range, ["min", "max", "state", "change", "sum"]);
    return Object.fromEntries(ids.map((id) => [id, goSungrowStatisticRows(response?.[id])]));
  };
  const daily = await read(entities, goSungrowPeriodMove("day", start, -1), end, "day");
  const months = new Map();
  for (const [id, rows] of Object.entries(daily)) {
    for (const row of goSungrowUncertainDays(rows, today)) {
      const key = goSungrowPeriodStart("month", row.start);
      const month = months.get(key) || { ids: new Set(), from: row.start, to: row.start };
      month.ids.add(id);
      month.from = Math.min(month.from, row.start);
      month.to = Math.max(month.to, row.start);
      months.set(key, month);
    }
  }
  const hourly = {};
  for (const part of await Promise.all([...months.values()].map(({ ids, from, to }) => read([...ids], from, goSungrowPeriodMove("day", to, 1), "hour")))) {
    for (const [id, rows] of Object.entries(part)) hourly[id] = [...(hourly[id] || []), ...rows].sort((left, right) => left.start - right.start);
  }
  return goSungrowDailyTotals(daily, hourly, today);
}

const goSungrowStep = 300000;
const goSungrowQuarter = 3 * goSungrowStep;
const goSungrowIcons = {
  back: "M15.4 7.4 14 6l-6 6 6 6 1.4-1.4L10.8 12z",
  forward: "M8.6 16.6 10 18l6-6-6-6-1.4 1.4L13.2 12z",
  sources: "M12 15.5A3.5 3.5 0 0 1 8.5 12 3.5 3.5 0 0 1 12 8.5a3.5 3.5 0 0 1 3.5 3.5 3.5 3.5 0 0 1-3.5 3.5m7.43-2.53c.04-.32.07-.64.07-.97s-.03-.66-.07-1l2.11-1.63c.19-.15.24-.42.12-.64l-2-3.46c-.12-.22-.39-.31-.61-.22l-2.49 1c-.52-.39-1.06-.73-1.69-.98l-.37-2.65A.506.506 0 0 0 14 2h-4c-.25 0-.46.18-.5.42l-.37 2.65c-.63.25-1.17.59-1.69.98l-2.49-1c-.22-.09-.49 0-.61.22l-2 3.46c-.13.22-.07.49.12.64L4.57 11c-.04.34-.07.67-.07 1s.03.65.07.97l-2.11 1.66c-.19.15-.25.42-.12.64l2 3.46c.12.22.39.3.61.22l2.49-1.01c.52.4 1.06.74 1.69.99l.37 2.65c.04.24.25.42.5.42h4c.25 0 .46-.18.5-.42l.37-2.65c.63-.26 1.17-.59 1.69-.99l2.49 1.01c.22.08.49 0 .61-.22l2-3.46c.12-.22.07-.49-.12-.64z",
};
const goSungrowIcon = (name) => `<svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><path d="${goSungrowIcons[name]}"></path></svg>`;

// Home Assistant names the first weekday or leaves it to the language.
function goSungrowFirstWeekday(locale) {
  const chosen = ["sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"].indexOf(locale?.first_weekday);
  if (chosen >= 0) return chosen;
  try {
    const language = new Intl.Locale(locale?.language || navigator.language);
    return (language.getWeekInfo?.() || language.weekInfo).firstDay % 7;
  } catch {
    return 1;
  }
}

function goSungrowPeriodStart(period, at, firstWeekday = 1) {
  const date = new Date(at);
  date.setHours(0, 0, 0, 0);
  if (period === "week") date.setDate(date.getDate() - (date.getDay() - firstWeekday + 7) % 7);
  if (period === "month" || period === "year") date.setDate(1);
  if (period === "year") date.setMonth(0);
  return date.getTime();
}

function goSungrowPeriodMove(period, start, count) {
  const date = new Date(start);
  if (period === "year") date.setFullYear(date.getFullYear() + count);
  else if (period === "month") date.setMonth(date.getMonth() + count);
  else date.setDate(date.getDate() + count * (period === "week" ? 7 : 1));
  return date.getTime();
}

// Shared behavior of the history and the energy page: choosing a period, moving
// through periods, loading their statistics and fitting into the window.
const goSungrowCounters = Object.fromEntries(Object.entries(goSungrowTodayMetrics).filter(([field]) => field !== "battery_soc"));
const goSungrowInterruption = 6;
const goSungrowHomeRoutes = ["pv_to_load_power", "battery_to_load_power", "grid_to_load_power"];

class GoSungrowPeriodCard extends GoSungrowBaseCard {
  _period = this.constructor.periods[0];
  _extra = 0;

  static styles = `
    ha-card { background: none; border: 0; box-shadow: none; padding: 16px clamp(16px, 2vw, 50px); }
    .page { display: grid; gap: 16px; max-width: 1920px; margin: 0 auto; }
    .tools { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; }
    .periods { display: inline-flex; padding: 3px; border-radius: 10px; background: var(--card-background-color, #1c1c1c); border: 1px solid var(--divider-color, #87919a55); }
    .periods button { min-height: 40px; padding: 0 16px; border-radius: 7px; font-size: 15px; font-weight: 500; color: var(--secondary-text-color); text-align: center; }
    .periods button[aria-pressed="true"] { color: var(--primary-text-color); background: var(--divider-color, #87919a55); }
    .steps { display: flex; align-items: center; gap: 4px; }
    .when { min-width: 170px; font-size: 17px; font-weight: 500; text-align: center; }
    .round { flex: none; display: grid; place-items: center; width: 44px; height: 44px; border-radius: 50%; }
    .round:disabled { opacity: 0.3; cursor: default; }
    .icon { width: 26px; fill: currentColor; }
    .plain { min-height: 40px; padding: 0 16px; border-radius: 10px; font-weight: 500; background: var(--card-background-color, #1c1c1c); border: 1px solid var(--divider-color, #87919a55); }
    .gear { margin-left: auto; color: var(--secondary-text-color); }
    .charts { display: grid; gap: 20px 40px; }
    .wide .charts { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .wide .full { grid-column: 1 / -1; }
    section { min-width: 0; }
    .top { display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 14px; min-height: 28px; font-size: 14px; color: var(--secondary-text-color); }
    .top h2 { margin: 0; font-size: 16px; font-weight: 500; color: var(--primary-text-color); }
    .top button .value { margin-left: 6px; font-size: 18px; }
    .top .unit { margin-left: auto; }
    .stacked section:not(.full) .top::before { order: 1; flex-basis: 100%; content: ""; }
    .stacked section:not(.full) .top > :not(h2, .unit) { order: 2; }
    .stacked section:not(.full) .top h2 { flex: 1; }
    .chart { display: block; width: 100%; margin-top: 4px; touch-action: pan-y; }
    .chart text { font-size: 13px; fill: var(--secondary-text-color); }
    .chart .none { font-size: 15px; }
    .grid { stroke: var(--divider-color, #87919a55); }
    .cursor { stroke: var(--secondary-text-color); stroke-dasharray: 3 5; }
    .level { fill: none; stroke-width: 2.2; stroke-linejoin: round; }
    .legend { display: flex; flex-wrap: wrap; gap: 6px 30px; margin-top: 10px; font-size: 15px; color: var(--secondary-text-color); }
    .legend button { display: flex; align-items: center; gap: 8px; }
    .legend i { flex: none; width: 11px; height: 11px; border-radius: 3px; }
    .narrow .periods { flex: 1; }
    .narrow .periods button { flex: 1; padding: 0 4px; }
    .narrow .steps { order: 1; width: 100%; }
    .narrow .when { flex: 1; min-width: 0; }
    .narrow .legend { display: grid; }
    .narrow .legend .value { margin-left: auto; }
  `;

  setConfig(config) {
    if (!config?.entities) throw new Error("Missing required config.entities");
    const sources = JSON.stringify([config.entities, config.source_policy]);
    if (sources !== this._sources) {
      this._sources = sources;
      this._store = { periods: new Map() };
    }
    const first = !this.shadowRoot;
    super.setConfig(config);
    if (first) {
      this.shadowRoot.addEventListener("click", (event) => this._press(event));
      this.shadowRoot.addEventListener("pointermove", (event) => this._select(event));
      this.shadowRoot.addEventListener("pointerdown", (event) => this._select(event));
      this.shadowRoot.addEventListener("keydown", (event) => this._key(event));
      this.shadowRoot.addEventListener("focusout", () => this._point());
      this.addEventListener("pointerleave", () => this._point());
    }
    this._schedule();
  }

  // Most state changes concern other entities.
  set hass(hass) {
    const previous = this._hass;
    if (previous && previous.locale === hass?.locale && Object.values(this._config?.entities || {}).every((entity) => previous.states?.[entity] === hass?.states?.[entity])) this._hass = hass;
    else super.hass = hass;
    this._schedule();
  }

  connectedCallback() {
    this._visible = typeof IntersectionObserver === "undefined";
    if (!this._visible) {
      this._intersection = new IntersectionObserver((entries) => {
        this._visible = entries[entries.length - 1].isIntersecting;
        this._schedule();
      });
      this._intersection.observe(this);
    }
    this._onResize = () => {
      if (this._frame || typeof requestAnimationFrame === "undefined") return;
      this._frame = requestAnimationFrame(() => {
        this._frame = 0;
        if (this._width() !== this._drawnWidth) this._render();
        this._fit();
      });
    };
    if (typeof ResizeObserver !== "undefined") {
      this._resize = new ResizeObserver(this._onResize);
      this._resize.observe(this);
    }
    this._onVisibility = () => this._schedule();
    window.addEventListener?.("resize", this._onResize);
    document.addEventListener("visibilitychange", this._onVisibility);
    this._schedule();
  }

  disconnectedCallback() {
    window.removeEventListener?.("resize", this._onResize);
    document.removeEventListener("visibilitychange", this._onVisibility);
    this._intersection?.disconnect();
    this._resize?.disconnect();
    clearTimeout(this._timer);
    this._visible = false;
  }

  getCardSize() { return 12; }
  _now() { return Date.now(); }
  _width() { return this.shadowRoot?.querySelector?.(".page")?.clientWidth || 800; }
  _wide() { return this._drawnWidth >= 840; }
  _chartWidth(full) { return this._wide() && !full ? (this._drawnWidth - 40) / 2 : this._drawnWidth; }

  // Charts beside each other take the height that the window leaves or lacks.
  _fit() {
    const page = this.shadowRoot?.querySelector?.(".page")?.getBoundingClientRect();
    if (!page?.width) return;
    let extra = 0;
    if (this._wide()) {
      const natural = page.height - this._extra;
      const free = Math.floor(document.documentElement.clientHeight - page.top - window.scrollY - natural - 17);
      extra = Math.max(this.constructor.smallest, Math.min(500, free));
    }
    if (extra === this._extra) return;
    this._extra = extra;
    this._render();
  }

  // Configured fields with their entity, without withheld sources.
  _fields() {
    return Object.entries(this.constructor.metrics)
      .map(([field, metric]) => ({ field, entity: this._config.entities[field], metric }))
      .filter(({ entity, metric }) => entity && goSungrowSourceDecision(this._config, metric, entity) !== "withheld");
  }

  // Without a chosen time, week, month and year show the days up to today.
  _range() {
    const now = this._now();
    const today = goSungrowPeriodStart("day", now);
    const tomorrow = goSungrowPeriodMove("day", today, 1);
    const period = this._period;
    if (period === "total") return { period, key: "total", start: this._store.oldest ?? today, end: tomorrow, latest: true };
    const recent = { week: () => goSungrowPeriodMove("day", today, -6), month: () => goSungrowPeriodMove("day", today, -29), year: () => goSungrowPeriodMove("month", goSungrowPeriodStart("month", now), -11) }[period];
    if (this._at === undefined && recent) {
      const start = recent();
      return { period, key: `${period}:latest:${start}`, start, end: tomorrow, latest: true, recent: true };
    }
    const first = goSungrowFirstWeekday(this._hass?.locale);
    const at = this._at === undefined ? now : Math.max(this._at, this._store.oldest ?? this._at);
    const start = Math.min(goSungrowPeriodStart(period, now, first), goSungrowPeriodStart(period, at, first));
    return { period, key: `${period}:${start}`, start, end: goSungrowPeriodMove(period, start, 1), latest: !recent && start === today };
  }

  _press(event) {
    const button = event.target.closest("button");
    if (!button) return;
    const { period, step, now, sources } = button.dataset;
    const range = this._range();
    if (period) {
      // The other kind of period shows the same time.
      if (!range.latest) this._at = range.start;
      this._period = period;
      if (this._range().latest) this._at = undefined;
    } else if (step) {
      // The current calendar period comes before the days up to today.
      this._at = range.recent ? this._now() : goSungrowPeriodMove(range.period, range.start, Number(step));
      if (this._at > this._now() || this._range().latest) this._at = undefined;
    } else if (now !== undefined) this._at = undefined;
    else if (sources !== undefined) {
      history.pushState(null, "", `/${location.pathname.split("/")[1]}/${this._config.sources_path}`);
      window.dispatchEvent(new CustomEvent("location-changed", { detail: { replace: false } }));
      return;
    } else return;
    this._cursor = undefined;
    this._render();
    this._schedule();
  }

  // Load what the shown period lacks and only while the card can be seen.
  _schedule() {
    clearTimeout(this._timer);
    if (!this.isConnected || !this._visible || document.visibilityState === "hidden" || !this._hass?.callWS || !this._fields().length) return;
    const range = this._range();
    const entry = this._store.periods.get(range.key);
    if (entry?.pending) return;
    if (entry && !entry.failed && range.end <= entry.at - goSungrowHour) return;
    const wait = entry ? entry.at + (entry.failed ? 60000 : goSungrowStep) - this._now() : 0;
    if (wait > 0) this._timer = setTimeout(() => this._schedule(), wait);
    else this._fetch(range);
  }

  async _fetch(range) {
    const store = this._store;
    const entry = store.periods.get(range.key) || {};
    store.periods.set(range.key, entry);
    entry.pending = true;
    entry.at = this._now();
    try {
      const oldest = this._findOldest(store);
      if (range.period === "total") range = { ...range, start: await oldest };
      else oldest.catch(() => {});
      entry.data = await this._load(range);
      entry.failed = false;
    } catch {
      entry.failed = true;
    }
    entry.pending = false;
    if (store !== this._store) return;
    this._render();
    this._schedule();
  }

  // The first day with statistics: first its month, then the day itself.
  _findOldest(store) {
    store.search ||= (async () => {
      const first = (response) => Math.min(...Object.values(response || {}).flat().map(({ start }) => new Date(start).getTime()).filter(Number.isFinite));
      const month = first(await this._statistics(this._entities(), 0, this._now(), "month", ["max", "state"]));
      const day = Number.isFinite(month) ? first(await this._statistics(this._entities(), month, month + 32 * 24 * goSungrowHour, "day", ["max", "state"])) : NaN;
      store.oldest = goSungrowPeriodStart("day", Number.isFinite(day) ? day : this._now());
      if (store === this._store) this._render();
      return store.oldest;
    })();
    store.search.catch(() => { store.search = null; });
    return store.search;
  }

  _entities(fields = this._fields()) { return [...new Set(fields.map(({ entity }) => entity))]; }

  _statistics(ids, start, end, period, types) {
    return this._hass.callWS({
      type: "recorder/statistics_during_period",
      start_time: new Date(start).toISOString(),
      end_time: new Date(end).toISOString(),
      statistic_ids: ids,
      period,
      types,
      units: { energy: "kWh", power: "kW" },
    });
  }

  _date(at, options) { return new Intl.DateTimeFormat(this._locale(), options).format(at); }
  _year(at) { return new Date(at).getFullYear() === new Date(this._now()).getFullYear() ? {} : { year: "numeric" }; }

  _dayName(at) {
    const day = { day: "numeric", month: "long" };
    const ago = Math.round((goSungrowPeriodStart("day", this._now()) - at) / 24 / goSungrowHour);
    if (ago > 1) return this._date(at, { weekday: "short", ...day, ...this._year(at) });
    const name = new Intl.RelativeTimeFormat(this._locale(), { numeric: "auto" }).format(-ago, "day");
    return `${name.charAt(0).toLocaleUpperCase(this._locale())}${name.slice(1)}, ${this._date(at, day)}`;
  }

  _periodName({ period, start, end, recent }) {
    if (recent) return period === "year" ? this._label("last_months", "Last 12 months") : this._label("last_days", "Last {count} days").replace("{count}", { week: 7, month: 30 }[period]);
    if (period === "day") return this._dayName(start);
    if (period === "month") return this._date(start, { month: "long", year: "numeric" });
    if (period === "year") return this._date(start, { year: "numeric" });
    if (period === "total") return this._label("since", "Since {date}").replace("{date}", this._date(start, { day: "numeric", month: "long", year: "numeric" }));
    const last = goSungrowPeriodMove("day", end, -1);
    return new Intl.DateTimeFormat(this._locale(), { day: "numeric", month: "long", ...this._year(start), ...this._year(last) }).formatRange(start, last);
  }

  _tools(range) {
    const names = { day: "Day", week: "Week", month: "Month", year: "Year", total: "Total" };
    const step = (direction, key, fallback, icon, disabled) => `<button type="button" class="round" data-step="${direction}" aria-label="${this._escape(this._label(key, fallback))}"${disabled ? " disabled" : ""}>${goSungrowIcon(icon)}</button>`;
    const total = range.period === "total";
    return `
      <div class="tools">
        <div class="periods">${this.constructor.periods.map((period) => `<button type="button" data-period="${period}" aria-pressed="${period === range.period}">${this._escape(this._label(`period_${period}`, names[period]))}</button>`).join("")}</div>
        <div class="steps">
          ${step(-1, "previous", "Previous period", "back", total || range.start <= this._store.oldest)}
          <span class="when" aria-live="polite">${this._escape(this._periodName(range))}</span>
          ${step(1, "next", "Next period", "forward", range.latest)}
          ${range.latest ? "" : `<button type="button" class="plain" data-now>${this._escape(this._label("today", "Today"))}</button>`}
        </div>
        ${this._config.sources_path ? `<button type="button" class="round gear" data-sources aria-label="${this._escape(this._label("sources", "Data Sources"))}" title="${this._escape(this._label("sources", "Data Sources"))}">${goSungrowIcon("sources")}</button>` : ""}
      </div>`;
  }

  _render() {
    if (!this.shadowRoot || !this._hass) return;
    this._drawnWidth = this._width();
    const range = this._range();
    const entry = this._store.periods.get(range.key) || {};
    const { body, incomplete } = this._content(range, entry.data);
    const note = (text) => `<div class="note" role="status">${this._escape(text)}</div>`;
    this._paint(`
      <div class="page${this._wide() ? " wide" : this._drawnWidth < 600 ? " narrow" : ""}${this._chartWidth() < 640 ? " stacked" : ""}">
        ${this._tools(range)}
        ${this._notices()}
        ${entry.failed ? note(this._label("failed", "Statistics unavailable")) : ""}
        ${incomplete ? note(this._label("incomplete", "Some values are missing in this period.")) : ""}
        ${body}
      </div>`);
  }

  _select(event) {
    const chart = event.target.closest?.(".chart");
    if (!chart) return this._point();
    const { left, right } = chart.dataset;
    const ratio = (event.clientX - chart.getBoundingClientRect().left - left) / (right - left);
    this._point(this._pick(Math.max(0, Math.min(1, ratio))));
  }

  _key(event) {
    if (!event.target.closest?.(".chart")) return;
    if (event.key === "Escape") this._point();
    const last = this._count - 1;
    const target = { ArrowLeft: (this._cursor ?? last + 1) - 1, ArrowRight: (this._cursor ?? last) + 1, Home: 0, End: last }[event.key];
    if (target === undefined) return;
    event.preventDefault();
    this._point(Math.max(0, Math.min(last, target)));
  }

  // The cursor is the index of a time slot or a bar.
  _point(index) {
    if (index === this._cursor || index < 0) return;
    this._cursor = index;
    this._render();
  }

  _section(title, head, unit, chart, parts, full = false) {
    const { entity, name = "", value = "", note = "" } = head;
    const total = `<span>${this._escape(name)}</span>${value ? `<span class="value">${this._escape(value)}</span>` : ""}`;
    return `
      <section${full ? ` class="full"` : ""}>
        <div class="top"><h2>${this._escape(title)}</h2>${entity ? `<button type="button" data-entity="${this._escape(entity)}">${total}</button>` : `<span>${total}</span>`}${note ? `<span>${this._escape(note)}</span>` : ""}<span class="unit">${this._escape(unit)}</span></div>
        ${chart}
        ${parts.length ? `<div class="legend">${parts.map(({ entity, color, label, text }) => `<button type="button" ${entity ? `data-entity="${this._escape(entity)}"` : "disabled"}><i style="background:${color}"></i><span>${this._escape(label)}</span><span class="value">${this._escape(text)}</span></button>`).join("")}</div>` : ""}
      </section>`;
  }

  // Frame, scale and labels of a chart. `draw` receives the two scales.
  _plot({ width, height, high, step, name, empty, labels, draw }) {
    const top = 10, bottom = height - 24;
    const digits = Math.max(0, -Math.floor(Math.log10(step) + 1e-9));
    const ticks = Array.from({ length: Math.round(high / step) + 1 }, (_, index) => index * step);
    const texts = ticks.map((tick) => this._number(tick, digits));
    const left = Math.ceil(Math.max(3, ...texts.map((text) => text.length)) * 7.4 + 10), right = Math.floor(width - 6);
    const x = (ratio) => left + ratio * (right - left);
    const y = (value) => bottom - value / high * (bottom - top);
    const axis = ticks.map((tick, index) => `<path class="grid" d="M${left} ${y(tick).toFixed(1)}H${right}"></path><text x="${left - 8}" y="${(y(tick) + 4).toFixed(1)}" text-anchor="end">${this._escape(texts[index])}</text>`).join("");
    return `
      <svg class="chart" style="height:${height}px" viewBox="0 0 ${width} ${height}" data-left="${left}" data-right="${right}" tabindex="0" role="img" aria-label="${this._escape(name)}">
        ${axis}
        ${labels.map(({ ratio, text }) => `<text x="${x(ratio).toFixed(1)}" y="${height - 5}" text-anchor="middle">${this._escape(text)}</text>`).join("")}
        ${empty ? `<text class="none" x="${x(0.5).toFixed(1)}" y="${(top + bottom) / 2}" text-anchor="middle">${this._escape(this._label("no_data", "No values in this period"))}</text>` : draw(x, y, top, bottom)}
      </svg>`;
  }

  // Energy of the daily counters, the same on every page.
  _daily(range) {
    const now = this._now();
    const counters = this._fields().filter(({ field }) => field in goSungrowCounters);
    return goSungrowDailyEnergy((...request) => this._statistics(...request), this._entities(counters), range.start, Math.min(range.end, now), goSungrowPeriodStart("day", now));
  }

  _live(entity, kept) {
    const state = this._hass.states?.[entity];
    const value = goSungrowFiniteNumber(state?.state) * { Wh: 0.001, kWh: 1, MWh: 1000 }[state?.attributes?.unit_of_measurement];
    return value >= 0 && !goSungrowKept(value, kept) ? value : NaN;
  }

  _balances() {
    const { solar, battery, gridImport, gridExport } = goSungrowColors;
    return [
      { total: "consumption", name: this._label("consumption", "Consumption"), parts: [
        ["pv_to_home", "pv_to_load_power", this._label("solar_to_home", "Direct From Solar"), solar],
        ["battery_discharge", "battery_to_load_power", this._label("battery_discharge", "Out Of Battery"), battery],
        ["grid_import", "grid_to_load_power", this._label("grid_import", "Grid Import"), gridImport],
      ] },
      { total: "production", name: this._label("production", "PV Yield"), parts: [
        ["pv_to_home", "pv_to_load_power", this._label("pv_to_home", "Direct To Home"), solar],
        ["pv_to_battery", "pv_to_battery_power", this._label("pv_to_battery", "Into Battery"), battery],
        ["feed_in", "pv_to_grid_power", this._label("feed_in", "Feed-in"), gridExport],
      ] },
    ].map((balance) => ({ ...balance, rest: `${balance.total}_rest`, parts: balance.parts
      .map(([field, power, label, color]) => ({ field, power, label, color, entity: this._config.entities[power] || this._config.entities[field] }))
      .filter(({ entity }) => entity) }))
      .filter(({ parts, total }) => parts.length || this._config.entities[total]);
  }

  // Every day of the period up to today with its values and remainders.
  _days(range, daily) {
    if (!daily) return [];
    const today = goSungrowPeriodStart("day", this._now());
    const counters = this._fields().filter(({ field }) => field in goSungrowCounters);
    const days = [];
    for (let at = range.start; at < range.end && at <= today; at = goSungrowPeriodMove("day", at, 1)) {
      const values = Object.fromEntries(counters.map(({ field, entity }) => [field, at === today ? this._live(entity, daily.kept[entity]) : daily.totals[entity]?.get(at) ?? NaN]));
      for (const { total, rest, parts } of this._balances()) {
        const value = values[total] - parts.reduce((sum, { field }) => sum + values[field], 0);
        values[rest] = value >= 0.05 ? value : NaN;
      }
      days.push({ at, completed: at < today, values });
    }
    return days;
  }

  _sum(days, field) {
    const values = days.map((day) => day.values[field]).filter(Number.isFinite);
    return values.length ? values.reduce((sum, value) => sum + value, 0) : NaN;
  }

  _amount(value) { return Number.isFinite(value) ? this._energy(value) : "–"; }

  // Total of the period and its average over completed days.
  _total({ name, total }, days) {
    const completed = days.filter((day) => day.completed && Number.isFinite(day.values[total]));
    return {
      entity: this._config.entities[total], name, value: this._amount(this._sum(days, total)),
      note: completed.length > 1 ? this._label("average", "Ø {value} per day").replace("{value}", this._energy(this._sum(completed, total) / completed.length)) : "",
    };
  }

  _parts({ parts, rest }, days, shown = days) {
    return [...parts, { field: rest, label: this._label("not_assigned", "Not assigned"), color: "var(--secondary-text-color)" }]
      .filter(({ entity, field }) => entity || Number.isFinite(this._sum(days, field)))
      .map((part) => ({ ...part, text: this._amount(this._sum(shown, part.field)) }));
  }

  // Nothing is missing before the first recorded day.
  _gaps(days) {
    const counters = this._fields().filter(({ field }) => field in goSungrowCounters);
    return days.some(({ values }) => Object.values(values).some(Number.isFinite))
      && days.some(({ at, completed, values }) => completed && at >= (this._store.oldest ?? 0) && counters.some(({ field }) => !Number.isFinite(values[field])));
  }
}

class GoSungrowEnergyHistoryCard extends GoSungrowPeriodCard {
  static periods = ["day", "week", "month"];
  static metrics = Object.fromEntries(["pv_to_load_power", "battery_to_load_power", "grid_to_load_power", "pv_to_battery_power", "pv_to_grid_power", "battery_soc"].map((field) => [field, goSungrowFlowMetrics[field]]).concat(Object.entries(goSungrowCounters)));
  static smallest = -165;

  static getStubConfig() {
    return {
      type: "custom:gosungrow-energy-history-card-v1",
      entities: Object.fromEntries(Object.keys(this.metrics).map((field) => [field, `sensor.example_${field}`])),
    };
  }

  async _load(range) {
    const now = this._now(), margin = goSungrowInterruption * goSungrowHour;
    const end = Math.min(range.end, now);
    const entities = this._entities(this._curves());
    const [hours, steps, daily] = await Promise.all([
      entities.length ? this._statistics(entities, range.start - margin, Math.min(range.end + margin, now), "hour", ["mean", "min", "max"]) : {},
      entities.length && range.period === "day" ? this._statistics(entities, range.start, end, "5minute", ["mean"]) : {},
      this._daily(range),
    ]);
    return { slots: this._slots(range.start, end, hours, steps), daily };
  }

  _curves() { return this._fields().filter(({ field }) => !(field in goSungrowCounters)); }

  // Home Assistant repeats the last value while GoSungrow is interrupted. Home
  // use never stands still in all its routes for that long.
  _interrupted(hours) {
    const times = new Map();
    for (const { field, entity } of this._curves().filter(({ field }) => goSungrowHomeRoutes.includes(field))) {
      for (const row of hours?.[entity] || []) {
        const at = new Date(row.start).getTime();
        times.set(at, [...(times.get(at) || []), { field, min: row.min, max: row.max }]);
      }
    }
    const interrupted = new Set();
    let run = [], last;
    for (const [at, routes] of [...times].sort(([left], [right]) => left - right)) {
      const still = routes.every(({ min, max }) => Number.isFinite(min) && min === max) && routes.some(({ max }) => max > 0);
      const values = still ? JSON.stringify(routes) : undefined;
      if (!still || values !== last || at !== run[run.length - 1] + goSungrowHour) run = [];
      last = values;
      if (still) run.push(at);
      if (run.length >= goSungrowInterruption) run.forEach((hour) => interrupted.add(hour));
    }
    return interrupted;
  }

  // Averages in time order. An hour with 5-minute values is shown in quarters.
  _slots(start, end, hours, steps) {
    const fields = this._curves();
    const read = (response) => Object.fromEntries(fields.map(({ field, entity }) => [field, new Map((response?.[entity] || [])
      .map((row) => [new Date(row.start).getTime(), goSungrowFiniteNumber(row.mean)]))]));
    const hourly = read(hours), fine = read(steps);
    const quarter = (field, at) => {
      const known = [0, 1, 2].map((index) => fine[field].get(at + index * goSungrowStep)).filter(Number.isFinite);
      return known.length ? known.reduce((sum, value) => sum + value, 0) / known.length : NaN;
    };
    const interrupted = this._interrupted(hours);
    const slots = [];
    for (let hour = Math.floor(start / goSungrowHour) * goSungrowHour; hour < end; hour += goSungrowHour) {
      const quarters = [0, 1, 2, 3].map((index) => hour + index * goSungrowQuarter);
      const detailed = new Set(fields.map(({ field }) => field).filter((field) => quarters.some((at) => Number.isFinite(quarter(field, at)))));
      const missing = interrupted.has(hour);
      for (const at of detailed.size ? quarters : [hour]) {
        const slot = { start: Math.max(start, at), end: at + (detailed.size ? goSungrowQuarter : goSungrowHour), hourly: !detailed.size, values: {} };
        if (slot.end <= start || slot.start >= end) continue;
        for (const { field } of fields) {
          const value = missing ? NaN : (detailed.has(field) ? quarter(field, at) : hourly[field].get(hour)) ?? NaN;
          slot.values[field] = field === "battery_soc" ? value : Math.max(0, value);
        }
        slots.push(slot);
      }
    }
    // Home Assistant completes the latest averages with a delay.
    const filled = ({ values }) => Object.values(values).some(Number.isFinite);
    while (slots.length && !filled(slots[slots.length - 1]) && slots[slots.length - 1].end > end - 2 * goSungrowHour) slots.pop();
    const last = slots[slots.length - 1];
    const measured = Math.max(...Object.values(fine).flatMap((values) => [...values.keys()])) + goSungrowStep;
    if (last && measured > last.start) last.end = Math.min(last.end, measured);
    return slots;
  }

  _pick(ratio) {
    const { start, end } = this._shown;
    const at = start + ratio * (end - start);
    return this._slotsShown.reduce((best, slot, index) => slot.start <= at ? index : best, 0);
  }

  _content(range, { slots = [], daily } = {}) {
    this._shown = range;
    this._slotsShown = slots;
    this._count = slots.length;
    const slot = slots[this._cursor];
    const days = this._days(range, daily);
    const duration = (list) => list.reduce((sum, { start, end }) => sum + end - start, 0);
    const known = (field) => slots.filter(({ values }) => Number.isFinite(values[field]));
    const time = { hour: "2-digit", minute: "2-digit" };
    const when = slot && this._date(slot.start, range.period === "day" ? time : { weekday: "short", day: "numeric", ...time });
    const power = (value) => Number.isFinite(value) ? goSungrowPower(value, "kW", this._locale()) : "–";
    const durations = [["quarter_averages", "15-minute averages", false], ["hour_averages", "Hourly averages", true]]
      .filter(([, , hourly]) => range.period === "day" && slots.some((entry) => entry.hourly === hourly && Object.values(entry.values).some(Number.isFinite)))
      .map(([key, fallback]) => this._label(key, fallback)).join(" · ");
    const supply = this._balances().map((balance) => {
      const title = balance.total === "consumption" ? this._label("home_supply", "Home Supply") : this._label("solar_allocation", "Solar Allocation");
      const curves = balance.parts.filter((part) => this._config.entities[part.power]).map((part) => ({ ...part, field: part.power }));
      if (!curves.length) return "";
      const finite = slot ? curves.map(({ field }) => slot.values[field]).filter(Number.isFinite) : [];
      const head = slot ? { name: `${when} · ${balance.name}`, value: power(finite.length ? finite.reduce((sum, value) => sum + value, 0) : NaN) } : this._total(balance, days);
      const parts = slot ? curves.map((part) => ({ ...part, text: power(slot.values[part.field]) })) : this._parts(balance, days);
      return this._section(title, { ...head, note: durations || head.note }, "kW", this._area(range, curves, `${title}, ${this._periodName(range)}, ${head.name} ${head.value}`), parts);
    });
    const level = this._config.entities.battery_soc;
    const levels = known("battery_soc").map(({ values }) => values.battery_soc);
    const percent = (value) => Number.isFinite(value) ? `${this._number(value, 0)} %` : "–";
    const levelName = this._label("battery_level", "Battery Level");
    const levelText = slot ? `${when} · ${percent(slot.values.battery_soc)}`
      : levels.length ? this._label("between", "Between {low} and {high} %").replace("{low}", this._number(Math.min(...levels), 0)).replace("{high}", this._number(Math.max(...levels), 0)) : "–";
    const expected = slots.filter(({ end }) => end > (this._store.oldest ?? 0));
    const curves = this._curves();
    return {
      incomplete: this._gaps(days) || curves.some(({ field }) => known(field).length) && curves.some(({ field }) => duration(expected) - duration(known(field)) >= 0.05 * duration(expected)),
      body: `<div class="charts">${[
        ...supply,
        level ? this._section(levelName, { name: levelText }, "%", this._area(range, [{ field: "battery_soc", color: goSungrowColors.battery }], `${levelName}, ${this._periodName(range)}, ${levelText}`, true), [], true) : "",
      ].join("")}</div>`,
    };
  }

  _labels({ period, start, end }, width) {
    const ratio = (at) => (at - start) / (end - start);
    const labels = [];
    if (period === "day") {
      const every = width > 1000 ? 3 : 6;
      for (const at = new Date(start); at.getTime() < end; at.setHours(at.getHours() + every)) {
        if (at.getTime() > start) labels.push({ ratio: ratio(at.getTime()), text: this._date(at, { hour: "2-digit", minute: "2-digit" }) });
      }
      return labels;
    }
    const days = Math.round((end - start) / 24 / goSungrowHour);
    const every = Math.ceil(30 * days / width);
    for (let day = 0; day < days; day += every) {
      const at = goSungrowPeriodMove("day", start, day), next = goSungrowPeriodMove("day", at, 1);
      const number = this._date(at, { day: "numeric" });
      labels.push({ ratio: ratio((at + next) / 2), text: period === "month" ? number : width < 420 ? this._date(at, { weekday: "short" }) : `${this._date(at, { weekday: "short" })} ${number}` });
    }
    return labels;
  }

  _area(range, parts, name, level = false) {
    const width = this._chartWidth(level);
    const height = this._wide() ? Math.round(level ? 170 + this._extra * 0.4 : 250 + this._extra * 0.6) : level ? 150 : 200;
    const runs = [];
    let run = null;
    this._slotsShown.forEach((slot) => {
      if (!parts.some(({ field }) => Number.isFinite(slot.values[field]))) { run = null; return; }
      if (!run) runs.push(run = []);
      run.push(slot);
    });
    const value = (slot, { field }) => slot.values[field] || 0;
    const highest = Math.max(0, ...runs.flat().map((slot) => parts.reduce((sum, part) => sum + value(slot, part), 0)));
    const { high, step } = level ? { high: 100, step: 25 } : goSungrowAxis(0, highest || 1);
    return this._plot({
      width, height, high, step, name, empty: !runs.length && this._store.periods.get(range.key)?.data,
      labels: this._labels(range, width),
      draw: (x, y, top, bottom) => {
        const position = (at) => x((at - range.start) / (range.end - range.start)).toFixed(1);
        // A value stands for its whole slot: as a level step in the stacks of a day,
        // otherwise centered, and extended to the ends of a run.
        const points = (slots, sums) => (range.period === "day" && !level
          ? slots.flatMap(({ start, end }, index) => [[start, sums[index]], [end, sums[index]]])
          : [[slots[0].start, sums[0]], ...slots.map((slot, index) => [(slot.start + slot.end) / 2, sums[index]]), [slots[slots.length - 1].end, sums[sums.length - 1]]])
          .map(([at, sum]) => `${position(at)} ${y(sum).toFixed(1)}`);
        const areas = [], lines = [];
        for (const slots of runs) {
          let base = slots.map(() => 0);
          for (const part of parts) {
            const sums = slots.map((slot, index) => base[index] + value(slot, part));
            const edge = points(slots, sums).join("L");
            areas.push(`<path class="area" style="fill:${part.color};fill-opacity:${level ? 0.16 : 0.85}" d="M${edge}L${points(slots, base).reverse().join("L")}Z"></path>`);
            if (level) lines.push(`<path class="level" style="stroke:${part.color}" d="M${edge}"></path>`);
            base = sums;
          }
        }
        const slot = this._slotsShown[this._cursor];
        return `${areas.join("")}${lines.join("")}${slot ? `<path class="cursor" d="M${position((slot.start + slot.end) / 2)} ${top}V${bottom}"></path>` : ""}`;
      },
    });
  }
}

class GoSungrowEnergyBalanceCard extends GoSungrowPeriodCard {
  static periods = ["week", "month", "year", "total"];
  static metrics = goSungrowCounters;
  static smallest = -200;

  static getStubConfig() {
    return {
      type: "custom:gosungrow-energy-balance-card-v1",
      entities: Object.fromEntries(Object.keys(this.metrics).map((field) => [field, `sensor.example_${field}`])),
    };
  }

  _load(range) { return this._daily(range); }

  _buckets(range, days) {
    const unit = { year: "month", total: "year" }[range.period] || "day";
    const buckets = [];
    for (let at = goSungrowPeriodStart(unit, range.start); at < range.end; at = goSungrowPeriodMove(unit, at, 1)) {
      const end = goSungrowPeriodMove(unit, at, 1);
      buckets.push({ at, unit, days: days.filter((day) => day.at >= at && day.at < end) });
    }
    return buckets;
  }

  _pick(ratio) { return Math.min(this._count - 1, Math.floor(ratio * this._count)); }

  _content(range, daily) {
    const days = this._days(range, daily);
    const buckets = this._buckets(range, days);
    this._count = buckets.length;
    const bucket = buckets[this._cursor];
    const shown = bucket ? bucket.days : days;
    const when = bucket && (bucket.unit === "day" ? this._dayName(bucket.at) : this._date(bucket.at, bucket.unit === "month" ? { month: "long", ...this._year(bucket.at) } : { year: "numeric" }));
    const per = { year: ["per_month", "kWh per month"], total: ["per_year", "kWh per year"] }[range.period] || ["per_day", "kWh per day"];
    const balances = this._balances().map((balance) => {
      const parts = this._parts(balance, days, shown);
      return { ...balance, parts, stacks: buckets.map(({ days: own }) => parts.map(({ field, color }) => ({ color, value: this._sum(own, field) })).filter(({ value }) => value > 0)) };
    });
    // Equal heights stand for equal amounts in both charts.
    const highest = Math.max(0, ...balances.flatMap(({ stacks }) => stacks.map((stack) => stack.reduce((sum, { value }) => sum + value, 0))));
    return {
      incomplete: this._gaps(days),
      body: `<div class="charts">${balances.map((balance) => {
        const title = balance.total === "consumption" ? this._label("consumption_sources", "Where did the electricity come from?") : this._label("solar_use", "Where did the solar power go?");
        const head = bucket ? { entity: this._config.entities[balance.total], name: `${when} · ${balance.name}`, value: this._amount(this._sum(shown, balance.total)) } : this._total(balance, days);
        const empty = daily && !days.some(({ values }) => balance.parts.some(({ field }) => Number.isFinite(values[field])));
        return this._section(title, head, this._label(...per), this._bars(buckets, balance.stacks, highest, `${title} ${this._periodName(range)}, ${head.name} ${head.value}`, empty), balance.parts);
      }).join("")}</div>`,
    };
  }

  _bars(buckets, stacks, highest, name, empty) {
    const width = this._chartWidth();
    const height = this._wide() ? 380 + this._extra : 230;
    const { high, step } = goSungrowAxis(0, highest || 1);
    const space = (width - 50) / buckets.length;
    const label = ({ at, unit }) => {
      if (unit === "year") return this._date(at, { year: "numeric" });
      if (unit === "month") return this._date(at, { month: space < 38 ? "narrow" : "short" });
      const number = this._date(at, { day: "numeric" });
      if (buckets.length > 7) return number;
      return space < 60 ? this._date(at, { weekday: "short" }) : `${this._date(at, { weekday: "short" })} ${number}`;
    };
    const every = buckets.length > 12 ? Math.ceil(24 / space) : 1;
    return this._plot({
      width, height, high, step, name, empty,
      labels: buckets.map((bucket, index) => ({ ratio: (index + 0.5) / buckets.length, text: label(bucket) })).filter((_, index) => index % every === 0),
      draw: (x, y) => stacks.map((stack, index) => {
        const slot = x(1 / buckets.length) - x(0);
        const size = Math.min(56, slot * 0.68);
        const left = x((index + 0.5) / buckets.length) - size / 2;
        let base = 0;
        const bars = stack.map(({ value, color }, position) => {
          const lower = y(base) - (position ? 2 : 0);
          base += value;
          const tall = Math.max(1, lower - y(base));
          const round = position === stack.length - 1 ? Math.min(4, size / 2, tall) : 0;
          return `<path style="fill:${color}" d="M${left.toFixed(1)} ${lower.toFixed(1)}v${(round - tall).toFixed(1)}q0 ${-round} ${round} ${-round}h${(size - 2 * round).toFixed(1)}q${round} 0 ${round} ${round}v${(tall - round).toFixed(1)}z"></path>`;
        }).join("");
        return `<g${this._cursor === undefined || this._cursor === index ? "" : ` opacity="0.45"`}>${bars}</g>`;
      }).join(""),
    });
  }
}

const goSungrowSummaryMargin = { top: 16, right: 12, bottom: 34, left: 52 };
const goSungrowSummaryBars = { minimumBar: 5, barGap: 1, groupGap: 8 };

class GoSungrowEnergySummaryCard extends HTMLElement {
  static getStubConfig() {
    return {
      type: "custom:gosungrow-energy-summary-card-v1",
      title: "Energy Summary",
      buckets: { day: 14, month: 12, year: 5 },
      entities: {
        production: "sensor.example_pv_yield",
        consumption: "sensor.example_consumption",
        to_grid: "sensor.example_to_grid",
        from_grid: "sensor.example_from_grid",
        to_battery: "sensor.example_to_battery",
        from_battery: "sensor.example_from_battery",
      },
    };
  }

  constructor() {
    super();
    this._period = "day";
    this._statsCache = {};
    this._pendingKey = "";
  }

  connectedCallback() {
    if (typeof ResizeObserver === "undefined") return;
    this._resize = new ResizeObserver(() => { if (this._chartWidth !== this._width()) this._render(); });
    this._resize.observe(this);
  }

  disconnectedCallback() {
    this._resize?.disconnect();
  }

  // The chart uses real pixels, so its text keeps its size at every width.
  _width() {
    return Math.max(240, Math.round(this.getBoundingClientRect?.().width || 720) - 56);
  }

  setConfig(config) {
    if (!config || !config.entities) {
      throw new Error("Missing required config.entities");
    }
    const sourceKey = JSON.stringify([config.entities, config.source_policy]);
    if (sourceKey !== this._sourceKey) {
      this._sourceGeneration = (this._sourceGeneration || 0) + 1;
      this._statsCache = {};
      this._pendingKey = "";
      this._sourceKey = sourceKey;
    }
    this._config = config;
    this._labels = config.labels || {};
    if (!this.shadowRoot) {
      this.attachShadow({ mode: "open" });
    }
    this._render();
  }

  set hass(hass) {
    this._hass = hass;
    this._render();
    this._ensureStatistics();
  }

  getCardSize() {
    return 6;
  }

  getGridOptions() {
    return {
      rows: 6,
      columns: "full",
      min_rows: 5,
      min_columns: 6,
    };
  }

  _render() {
    if (!this.shadowRoot || !this._config) {
      return;
    }

    const period = this._period || "day";
    const values = this._metricDefinitions().map((metric) => this._metricDisplay(metric, period));
    if (!values.some((metric) => metric.key === this._selected)) this._selected = "";
    const chart = this._fittingChart(this._chartDisplay(period, values.filter((metric) => !this._selected || metric.key === this._selected)));
    const title = this._label("title", this._config.title || "");
    const focused = this.shadowRoot.activeElement;
    const focus = ["data-period", "data-metric"].filter((name) => focused?.hasAttribute?.(name)).map((name) => `[${name}="${focused.getAttribute(name)}"]`)[0];
    const status = this._statisticsStatus(period);

    this.shadowRoot.innerHTML = `
      <style>
        :host {
          display: block;
        }

        ha-card {
          display: block;
          overflow: hidden;
          background: var(--card-background-color, #1f1f1f);
          border-radius: var(--ha-card-border-radius, 12px);
        }

        .summary {
          padding: 14px 16px 16px;
        }

        .topbar {
          display: flex;
          align-items: center;
          justify-content: space-between;
          gap: 12px;
          margin-bottom: 14px;
        }

        .title {
          min-width: 0;
          color: var(--primary-text-color);
          font-size: 16px;
          font-weight: 650;
          overflow: hidden;
          text-overflow: ellipsis;
          white-space: nowrap;
        }

        .periods {
          box-sizing: border-box;
          display: inline-grid;
          grid-template-columns: repeat(3, minmax(54px, 1fr));
          flex: 0 0 auto;
          padding: 3px;
          border-radius: 9px;
          background: rgba(148, 163, 184, 0.12);
          border: 1px solid rgba(148, 163, 184, 0.14);
        }

        button {
          appearance: none;
          min-width: 0;
          height: 30px;
          padding: 0 10px;
          color: var(--secondary-text-color);
          background: transparent;
          border: 0;
          border-radius: 7px;
          font: inherit;
          font-size: 14px;
          font-weight: 650;
          cursor: pointer;
        }

        button.active {
          color: var(--primary-text-color);
          background: var(--card-background-color, rgba(255,255,255,0.08));
          box-shadow: 0 1px 3px rgba(0, 0, 0, 0.2);
        }

        .metrics {
          display: grid;
          grid-template-columns: repeat(3, minmax(0, 1fr));
          gap: 10px;
        }

        button.metric {
          height: auto;
          text-align: left;
          white-space: normal;
          min-width: 0;
          padding: 12px;
          border-radius: 8px;
          background: rgba(148, 163, 184, 0.09);
          border: 1px solid rgba(148, 163, 184, 0.1);
        }

        button.metric[aria-pressed="true"] {
          border-color: var(--primary-text-color);
        }

        button:focus-visible {
          outline: 2px solid var(--primary-color);
          outline-offset: 2px;
        }

        .metric-name {
          display: flex;
          align-items: center;
          gap: 7px;
          min-width: 0;
          color: var(--secondary-text-color);
          font-size: 14px;
          font-weight: 600;
        }

        .dot {
          width: 8px;
          height: 8px;
          border-radius: 50%;
          flex: 0 0 auto;
        }

        .metric-value {
          margin-top: 8px;
          color: var(--primary-text-color);
          font-size: 20px;
          font-weight: 750;
          line-height: 1.1;
          font-variant-numeric: tabular-nums;
          white-space: nowrap;
        }

        .metric-value.unavailable {
          color: var(--secondary-text-color);
          font-size: 15px;
          font-weight: 650;
          white-space: normal;
        }

        .status {
          margin-top: 10px;
          color: var(--secondary-text-color);
          font-size: 14px;
        }

        .chart-wrap {
          position: relative;
          margin-top: 14px;
          padding: 12px 10px 10px;
          border-radius: 8px;
          background: rgba(15, 23, 42, 0.16);
          border: 1px solid rgba(148, 163, 184, 0.1);
        }

        .chart {
          display: block;
          width: 100%;
          height: auto;
        }

        .axis,
        .chart-empty {
          fill: var(--secondary-text-color);
          font-size: 13px;
        }

        .gridline {
          stroke: rgba(148, 163, 184, 0.16);
          stroke-width: 1;
        }

        .bar {
          opacity: 0.9;
          transition: filter 120ms ease, opacity 120ms ease;
        }

        .bar[data-bucket-index] {
          cursor: pointer;
        }

        .bar[data-bucket-index]:hover,
        .bar[data-bucket-index]:focus-visible {
          filter: brightness(1.14);
          opacity: 1;
          outline: none;
        }

        .bar.empty {
          opacity: 0;
        }

        .chart-tooltip {
          position: absolute;
          z-index: 2;
          min-width: 190px;
          max-width: min(260px, calc(100% - 16px));
          padding: 10px 11px;
          color: var(--primary-text-color);
          background: var(--card-background-color, rgba(17, 24, 39, 0.96));
          border: 1px solid rgba(148, 163, 184, 0.2);
          border-radius: 8px;
          box-shadow: 0 10px 28px rgba(0, 0, 0, 0.32);
          pointer-events: none;
          transform: translate3d(0, 0, 0);
        }

        .chart-tooltip.hidden {
          display: none;
        }

        .tooltip-title {
          margin-bottom: 7px;
          font-size: 14px;
          font-weight: 750;
        }

        .tooltip-row {
          display: grid;
          grid-template-columns: 8px minmax(0, 1fr) auto;
          align-items: center;
          gap: 7px;
          min-width: 0;
          font-size: 13px;
          line-height: 1.45;
        }

        .tooltip-row .dot {
          width: 8px;
          height: 8px;
        }

        .tooltip-name {
          min-width: 0;
          overflow: hidden;
          color: var(--secondary-text-color);
          text-overflow: ellipsis;
          white-space: nowrap;
        }

        .tooltip-value {
          color: var(--primary-text-color);
          font-variant-numeric: tabular-nums;
          font-weight: 700;
          white-space: nowrap;
        }

        .legend {
          display: flex;
          flex-wrap: wrap;
          gap: 8px 14px;
          margin-top: 8px;
        }

        .legend-item {
          display: inline-flex;
          align-items: center;
          gap: 6px;
          min-width: 0;
          color: var(--secondary-text-color);
          font-size: 13px;
          font-weight: 600;
        }

        @media (max-width: 720px) {
          .topbar {
            align-items: stretch;
            flex-direction: column;
          }

          .periods {
            width: 100%;
          }

          .metrics {
            grid-template-columns: repeat(2, minmax(0, 1fr));
          }
        }
      </style>
      <ha-card>
        <div class="summary">
          <div class="topbar">
            ${title ? `<div class="title">${this._escape(title)}</div>` : ""}
            <div class="periods" role="tablist">
              ${this._renderPeriodButton("day", period)}
              ${this._renderPeriodButton("month", period)}
              ${this._renderPeriodButton("year", period)}
            </div>
          </div>
          <div class="metrics">
            ${values.map((metric) => this._renderMetric(metric)).join("")}
          </div>
          ${this._renderChart(chart)}
          ${status ? `<div class="status">${this._escape(status)}</div>` : ""}
        </div>
      </ha-card>
    `;

    this.shadowRoot.querySelectorAll("button[data-period]").forEach((button) => {
      button.addEventListener("click", () => {
        const nextPeriod = button.getAttribute("data-period");
        if (!nextPeriod || nextPeriod === this._period) {
          return;
        }
        this._period = nextPeriod;
        this._render();
        this._ensureStatistics();
      });
    });
    this.shadowRoot.querySelectorAll("button[data-metric]").forEach((button) => {
      button.addEventListener("click", () => {
        const key = button.getAttribute("data-metric");
        this._selected = key === this._selected ? "" : key;
        this._render();
      });
    });
    this._bindChartTooltip(chart);
    if (focus) this.shadowRoot.querySelector(focus)?.focus();
  }

  _renderPeriodButton(period, activePeriod) {
    const label = this._label(`period_${period}`, period);
    const active = period === activePeriod;
    return `
      <button type="button" data-period="${this._escape(period)}" class="${active ? "active" : ""}" role="tab" aria-selected="${active ? "true" : "false"}">
        ${this._escape(label)}
      </button>
    `;
  }

  _renderMetric(metric) {
    const valueClass = metric.available ? "metric-value" : "metric-value unavailable";
    return `
      <button type="button" class="metric" data-metric="${this._escape(metric.key)}" aria-pressed="${metric.key === this._selected}">
        <div class="metric-name">
          <span class="dot" style="background:${metric.color};"></span>
          <span>${this._escape(metric.label)}</span>
        </div>
        <div class="${valueClass}">${this._escape(metric.display)}</div>
        ${metric.warning ? `<div class="status">${this._escape(metric.warning)}</div>` : ""}
      </button>
    `;
  }

  // Bars stay wide enough to compare. Older buckets give way first.
  _fittingChart(chart) {
    const { minimumBar, barGap, groupGap } = goSungrowSummaryBars;
    const width = this._width() - goSungrowSummaryMargin.left - goSungrowSummaryMargin.right;
    const count = Math.max(1, Math.floor(width / (chart.series.length * (minimumBar + barGap) - barGap + groupGap)));
    return { buckets: chart.buckets.slice(-count), series: chart.series.map((series) => ({ ...series, values: series.values.slice(-count) })) };
  }

  _renderChart(chart) {
    const width = this._chartWidth = this._width();
    const height = 230;
    const margin = goSungrowSummaryMargin;
    const plotWidth = width - margin.left - margin.right;
    const plotHeight = height - margin.top - margin.bottom;

    if (!chart || chart.series.length === 0 || chart.buckets.length === 0) {
      return `
        <div class="chart-wrap">
          <svg class="chart" viewBox="0 0 ${width} ${height}">
            <text class="chart-empty" x="${width / 2}" y="${height / 2}" text-anchor="middle">${this._escape(this._label("no_statistics", "No statistics yet"))}</text>
          </svg>
        </div>
      `;
    }

    const values = chart.series.flatMap((series) => series.values).filter((value) => Number.isFinite(value));
    const max = Math.max(...values, 1);
    const yMax = this._niceMax(max);
    const ticks = [0, 0.25, 0.5, 0.75, 1].map((ratio) => yMax * ratio);
    const grid = ticks
      .map((tick) => {
        const y = margin.top + plotHeight - (tick / yMax) * plotHeight;
        return `
          <line class="gridline" x1="${margin.left}" y1="${y.toFixed(1)}" x2="${width - margin.right}" y2="${y.toFixed(1)}"></line>
          <text class="axis" x="${margin.left - 8}" y="${(y + 4).toFixed(1)}" text-anchor="end">${this._escape(this._formatAxis(tick, yMax))}</text>
        `;
      })
      .join("");

    const groupWidth = plotWidth / Math.max(chart.buckets.length, 1);
    const { barGap, groupGap } = goSungrowSummaryBars;
    const barWidth = (groupWidth - groupGap - barGap * (chart.series.length - 1)) / chart.series.length;
    const bars = chart.buckets
      .map((bucket, bucketIndex) => {
        const groupX = margin.left + bucketIndex * groupWidth + groupGap / 2;
        return chart.series
          .map((series, seriesIndex) => {
            const value = series.values[bucketIndex];
            if (!Number.isFinite(value)) {
              return `<rect class="bar empty" x="0" y="0" width="0" height="0"></rect>`;
            }
            const heightValue = Math.max(0, (value / yMax) * plotHeight);
            const x = groupX + seriesIndex * (barWidth + barGap);
            const y = margin.top + plotHeight - heightValue;
            const label = `${bucket.label}, ${series.label}, ${this._formatEnergy(value, this._dayValue(this._entity(series.key)).unit || "kWh")}`;
            return `<rect class="bar" data-bucket-index="${bucketIndex}" data-series-key="${this._escape(series.key)}" tabindex="0" role="img" aria-label="${this._escape(label)}" x="${x.toFixed(1)}" y="${y.toFixed(1)}" width="${barWidth.toFixed(1)}" height="${heightValue.toFixed(1)}" rx="2" fill="${series.color}"></rect>`;
          })
          .join("");
      })
      .join("");

    const every = Math.ceil(46 / groupWidth);
    const labels = chart.buckets
      .map((bucket, index) => {
        if ((chart.buckets.length - 1 - index) % every) return "";
        const x = margin.left + index * groupWidth + groupWidth / 2;
        return `<text class="axis" x="${x.toFixed(1)}" y="${height - 10}" text-anchor="middle">${this._escape(bucket.label)}</text>`;
      })
      .join("");

    const legend = chart.series
      .map((series) => `
        <span class="legend-item">
          <span class="dot" style="background:${series.color};"></span>
          <span>${this._escape(series.label)}</span>
        </span>
      `)
      .join("");

    return `
      <div class="chart-wrap">
        <svg class="chart" viewBox="0 0 ${width} ${height}">
          ${grid}
          ${bars}
          ${labels}
        </svg>
        <div class="chart-tooltip hidden" role="tooltip"></div>
        <div class="legend">${legend}</div>
      </div>
    `;
  }

  _bindChartTooltip(chart) {
    if (!this.shadowRoot) {
      return;
    }
    const tooltip = this.shadowRoot.querySelector(".chart-tooltip");
    const bars = this.shadowRoot.querySelectorAll(".bar[data-bucket-index]");
    if (!tooltip || !bars.length) {
      return;
    }

    bars.forEach((bar) => {
      const bucketIndex = Number.parseInt(bar.getAttribute("data-bucket-index"), 10);
      if (!Number.isFinite(bucketIndex)) {
        return;
      }
      bar.addEventListener("pointerenter", (event) => this._showChartTooltip(event, chart, bucketIndex));
      bar.addEventListener("pointermove", (event) => this._showChartTooltip(event, chart, bucketIndex));
      bar.addEventListener("pointerleave", () => this._hideChartTooltip());
      bar.addEventListener("focus", (event) => this._showChartTooltip(event, chart, bucketIndex));
      bar.addEventListener("blur", () => this._hideChartTooltip());
    });
  }

  _tooltipRows(chart, bucketIndex) {
    const bucket = chart?.buckets?.[bucketIndex];
    if (!bucket) {
      return [];
    }
    return chart.series
      .map((series) => {
        const value = series.values?.[bucketIndex];
        if (!Number.isFinite(value)) {
          return null;
        }
        const entityID = this._entity(series.key);
        return {
          key: series.key,
          label: series.label,
          color: series.color,
          value,
          display: this._formatEnergy(value, this._dayValue(entityID).unit || "kWh"),
        };
      })
      .filter(Boolean);
  }

  _showChartTooltip(event, chart, bucketIndex) {
    const tooltip = this.shadowRoot?.querySelector(".chart-tooltip");
    const wrapper = this.shadowRoot?.querySelector(".chart-wrap");
    const bucket = chart?.buckets?.[bucketIndex];
    const rows = this._tooltipRows(chart, bucketIndex);
    if (!tooltip || !wrapper || !bucket || rows.length === 0) {
      return;
    }

    tooltip.innerHTML = `
      <div class="tooltip-title">${this._escape(bucket.label)}</div>
      ${rows
        .map((row) => `
          <div class="tooltip-row">
            <span class="dot" style="background:${row.color};"></span>
            <span class="tooltip-name">${this._escape(row.label)}</span>
            <span class="tooltip-value">${this._escape(row.display)}</span>
          </div>
        `)
        .join("")}
    `;
    tooltip.classList.remove("hidden");

    const wrapperRect = wrapper.getBoundingClientRect();
    const tooltipRect = tooltip.getBoundingClientRect();
    const targetRect = event.currentTarget?.getBoundingClientRect?.();
    const pointerX = Number.isFinite(event.clientX)
      ? event.clientX - wrapperRect.left
      : targetRect
        ? targetRect.left + targetRect.width / 2 - wrapperRect.left
        : wrapperRect.width / 2;
    const pointerY = Number.isFinite(event.clientY)
      ? event.clientY - wrapperRect.top
      : targetRect
        ? targetRect.top - wrapperRect.top
        : wrapperRect.height / 2;
    const padding = 8;
    const left = Math.min(Math.max(pointerX + 12, padding), Math.max(padding, wrapperRect.width - tooltipRect.width - padding));
    const top = Math.min(Math.max(pointerY - tooltipRect.height - 10, padding), Math.max(padding, wrapperRect.height - tooltipRect.height - padding));
    tooltip.style.left = `${left}px`;
    tooltip.style.top = `${top}px`;
  }

  _hideChartTooltip() {
    const tooltip = this.shadowRoot?.querySelector(".chart-tooltip");
    if (!tooltip) {
      return;
    }
    tooltip.classList.add("hidden");
  }

  _metricDefinitions() {
    return [
      { key: "production", label: this._label("name_production", "Production"), color: goSungrowColors.solar },
      { key: "consumption", label: this._label("name_consumption", "Consumption"), color: goSungrowColors.home },
      { key: "to_grid", label: this._label("name_to_grid", "To Grid"), color: goSungrowColors.gridExport },
      { key: "from_grid", label: this._label("name_from_grid", "From Grid"), color: goSungrowColors.gridImport },
      { key: "to_battery", label: this._label("name_to_battery", "To Battery"), color: goSungrowColors.battery },
      { key: "from_battery", label: this._label("name_from_battery", "From Battery"), color: goSungrowColors.discharge },
    ].filter((metric) => this._entity(metric.key) || this._config?.source_policy?.metrics?.[goSungrowSummaryMetrics[metric.key]]);
  }

  _metricDisplay(metric, period) {
    const entityID = this._entity(metric.key);
    const decision = this._sourceDecision(metric.key);
    const source = decision === "withheld" ? { value: NaN } : period === "day" ? this._dayValue(entityID) : this._headlineStatValue(period, entityID);
    const available = Number.isFinite(source.value);
    return {
      ...metric,
      available,
      display: available ? this._formatEnergy(source.value, source.unit) : this._label("unavailable", "Unavailable"),
      warning: decision === "normal" ? "" : this._label(decision === "warned" ? "source_manual_unverified" : "source_withheld", decision === "warned" ? "Unverified manual source. Review Data Sources." : "Source withheld. Review Data Sources."),
    };
  }

  _entity(key) {
    const value = this._config?.entities?.[key];
    return typeof value === "string" ? value.trim() : "";
  }

  _sourceDecision(key) {
    return goSungrowSourceDecision(this._config, goSungrowSummaryMetrics[key], this._entity(key), true);
  }

  _dayValue(entityID) {
    const state = this._hass?.states?.[entityID];
    if (!state) {
      return { value: NaN, unit: "kWh" };
    }
    return {
      value: ["Wh", "kWh", "MWh"].includes(state.attributes?.unit_of_measurement) ? goSungrowFiniteNumber(state.state) : NaN,
      unit: state.attributes?.unit_of_measurement || "kWh",
    };
  }

  _headlineStatValue(period, entityID) {
    const key = this._bucketKey(period, this._now());
    return { value: this._currentBuckets(period).find((bucket) => bucket.key === key)?.values[entityID] ?? NaN, unit: this._dayValue(entityID).unit };
  }

  // Completed days with today's live value.
  _currentBuckets(period) {
    const { buckets, kept } = this._statsCache[this._cacheKey(period)] || {};
    if (!buckets) return [];
    const current = this._bucketKey(period, this._now());
    return buckets.map((bucket) => {
      if (bucket.key !== current) return bucket;
      const values = { ...bucket.values };
      for (const entityID of Object.keys(kept)) {
        const { value } = this._dayValue(entityID);
        if (value < kept[entityID]) kept[entityID] = 0;
        if (Number.isFinite(value) && !goSungrowKept(value, kept[entityID])) values[entityID] = (values[entityID] ?? 0) + value;
      }
      return { ...bucket, values };
    });
  }

  _chartDisplay(period, metrics) {
    metrics = metrics.filter((metric) => this._sourceDecision(metric.key) !== "withheld");
    const buckets = this._localizedBuckets(period, this._populatedBuckets(this._currentBuckets(period)));
    const series = metrics
      .map((metric) => {
        const entityID = this._entity(metric.key);
        const values = buckets.map((bucket) => bucket.values?.[entityID]);
        if (!values.some((value) => Number.isFinite(value))) {
          return null;
        }
        return {
          key: metric.key,
          label: this._sourceDecision(metric.key) === "warned" ? `${metric.label} (${this._label("source_unverified", "Unverified manual source")})` : metric.label,
          color: metric.color,
          values,
        };
      })
      .filter(Boolean);
    if (series.length === 0 && period === "day") {
      return this._liveChartDisplay(period, metrics);
    }
    return { buckets, series };
  }

  _liveChartDisplay(period, metrics) {
    metrics = metrics.filter((metric) => this._sourceDecision(metric.key) !== "withheld");
    const now = this._now();
    const bucket = {
      key: this._bucketKey(period, now),
      start: now.getTime(),
      values: {},
    };
    const series = metrics
      .map((metric) => {
        const entityID = this._entity(metric.key);
        const source = this._dayValue(entityID);
        if (!Number.isFinite(source.value)) {
          return null;
        }
        bucket.values[entityID] = source.value;
        return {
          key: metric.key,
          label: this._sourceDecision(metric.key) === "warned" ? `${metric.label} (${this._label("source_unverified", "Unverified manual source")})` : metric.label,
          color: metric.color,
          values: [source.value],
        };
      })
      .filter(Boolean);
    return { buckets: series.length > 0 ? this._localizedBuckets(period, [bucket]) : [], series };
  }

  _populatedBuckets(buckets) {
    return buckets.filter((bucket) => {
      const values = Object.values(bucket.values || {});
      return values.some((value) => Number.isFinite(value));
    });
  }

  _localizedBuckets(period, buckets) {
    return buckets.map((bucket) => {
      const date = new Date(bucket.start);
      return {
        ...bucket,
        label: Number.isNaN(date.getTime()) ? bucket.label || bucket.key : this._bucketLabel(period, date),
      };
    });
  }

  _statisticsStatus(period) {
    const key = this._cacheKey(period);
    if (this._pendingKey === key) {
      return "";
    }
    if (this._statsCache[key]?.failed) {
      return this._label("statistics_unavailable", "Statistics unavailable");
    }
    if (this._hasLiveMetricValues()) {
      return "";
    }
    if (this._statsCache[key]) {
      return "";
    }
    return this._label("statistics_unavailable", "Statistics unavailable");
  }

  _hasLiveMetricValues() {
    return this._metricDefinitions().filter((metric) => this._sourceDecision(metric.key) !== "withheld").some((metric) => {
      const entityID = this._entity(metric.key);
      return Number.isFinite(this._dayValue(entityID).value);
    });
  }

  _ensureStatistics() {
    if (!this._hass || typeof this._hass.callWS !== "function") {
      return;
    }
    const period = this._period;
    const generation = this._sourceGeneration;
    const key = this._cacheKey(period);
    const cache = this._statsCache[key];
    if (this._pendingKey === key || cache && !(cache.failed && this._now().getTime() - cache.at >= 60000)) {
      return;
    }

    const range = this._periodRange(period);
    const entityIDs = [...new Set(this._metricDefinitions().filter((metric) => this._sourceDecision(metric.key) !== "withheld").map((metric) => this._entity(metric.key)).filter(Boolean))];
    if (entityIDs.length === 0) {
      return;
    }

    this._pendingKey = key;
    const request = (ids, start, end, unit, types) => this._hass.callWS({
      type: "recorder/statistics_during_period",
      start_time: new Date(start).toISOString(),
      end_time: new Date(end).toISOString(),
      statistic_ids: ids,
      period: unit,
      types,
    });
    goSungrowDailyEnergy(request, entityIDs, range.start.getTime(), range.end.getTime(), goSungrowPeriodStart("day", range.end))
      .then((daily) => {
        if (generation === this._sourceGeneration) this._statsCache[key] = this._parseStatistics(daily, entityIDs, period);
      })
      .catch(() => {
        if (generation === this._sourceGeneration) this._statsCache[key] = { failed: true, at: this._now().getTime() };
      })
      .finally(() => {
        if (generation === this._sourceGeneration && this._pendingKey === key) {
          this._pendingKey = "";
        }
        this._render();
      });
  }

  _periodRange(period) {
    const now = this._now();
    const start = new Date(now);
    const count = this._bucketCount(period);
    if (period === "day") {
      start.setDate(start.getDate() - count + 1);
    } else if (period === "month") {
      start.setDate(1);
      start.setMonth(start.getMonth() - count + 1);
    } else {
      start.setMonth(0, 1);
      start.setFullYear(start.getFullYear() - count + 1);
    }
    start.setHours(0, 0, 0, 0);
    return { start, end: now };
  }

  _cacheKey(period) {
    const range = this._periodRange(period);
    return `${this._sourceGeneration || 0}:${period}:${this._bucketCount(period)}:${range.start.toISOString().slice(0, 10)}`;
  }

  _bucketCount(period) {
    const defaults = { day: 14, month: 12, year: 5 };
    const configured = Number.parseInt(this._config?.buckets?.[period], 10);
    if (Number.isFinite(configured) && configured > 0 && configured <= 60) {
      return configured;
    }
    return defaults[period] || 12;
  }

  _parseStatistics({ totals, kept }, entityIDs, period) {
    const buckets = this._emptyBuckets(period);
    const bucketByKey = Object.fromEntries(buckets.map((bucket) => [bucket.key, bucket]));
    for (const entityID of entityIDs) {
      for (const [day, value] of totals[entityID]) {
        const bucket = bucketByKey[this._bucketKey(period, new Date(day))];
        if (bucket && Number.isFinite(value)) bucket.values[entityID] = (bucket.values[entityID] ?? 0) + value;
      }
    }
    return { buckets, kept };
  }

  _emptyBuckets(period) {
    const now = this._now();
    const count = this._bucketCount(period);
    const buckets = [];
    for (let offset = count - 1; offset >= 0; offset -= 1) {
      const date = new Date(now);
      if (period === "day") {
        date.setDate(date.getDate() - offset);
      } else if (period === "month") {
        date.setDate(1);
        date.setMonth(date.getMonth() - offset);
      } else {
        date.setMonth(0, 1);
        date.setFullYear(date.getFullYear() - offset);
      }
      date.setHours(0, 0, 0, 0);
      buckets.push({
        key: this._bucketKey(period, date),
        start: date.getTime(),
        values: {},
      });
    }
    return buckets;
  }

  _bucketKey(period, date) {
    const year = date.getFullYear();
    const month = String(date.getMonth() + 1).padStart(2, "0");
    const day = String(date.getDate()).padStart(2, "0");
    if (period === "day") {
      return `${year}-${month}-${day}`;
    }
    if (period === "month") {
      return `${year}-${month}`;
    }
    return String(year);
  }

  _bucketLabel(period, date) {
    if (period === "day") {
      return this._formatDayMonth(date);
    }
    const options = period === "month" ? { month: "short" } : { year: "2-digit" };
    const formatter = this._dateFormatter(options);
    if (formatter) {
      return formatter.format(date);
    }
    return period === "month" ? String(date.getMonth() + 1) : String(date.getFullYear()).slice(-2);
  }

  _formatDayMonth(date) {
    const preference = this._dateFormatPreference();
    const formatter = this._dateFormatter({ day: "2-digit", month: "2-digit" });
    if (!formatter) {
      const day = String(date.getDate()).padStart(2, "0");
      const month = String(date.getMonth() + 1).padStart(2, "0");
      return preference === "DMY" ? `${day}/${month}` : `${month}/${day}`;
    }
    if (preference === "language" || preference === "system") {
      return formatter.format(date);
    }

    const parts = formatter.formatToParts(date);
    const day = parts.find((part) => part.type === "day")?.value;
    const month = parts.find((part) => part.type === "month")?.value;
    const separator = parts.find((part) => part.type === "literal")?.value || "/";
    if (!day || !month) {
      return formatter.format(date);
    }
    return preference === "DMY" ? `${day}${separator}${month}` : `${month}${separator}${day}`;
  }

  _dateFormatPreference() {
    const preference = this._hass?.locale?.date_format;
    return ["language", "system", "DMY", "MDY", "YMD"].includes(preference) ? preference : "language";
  }

  _dateFormatter(options) {
    const locale = this._dateFormatPreference() === "system" ? undefined : this._locale();
    try {
      return new Intl.DateTimeFormat(locale, options);
    } catch (_) {
      try {
        const fallbackLocale = typeof navigator !== "undefined" && navigator.language ? navigator.language : "en-US";
        return new Intl.DateTimeFormat(fallbackLocale, options);
      } catch (_) {
        return null;
      }
    }
  }

  _formatEnergy(value, unit) {
    const normalizedUnit = unit || "kWh";
    const decimals = Math.abs(value) >= 100 ? 0 : Math.abs(value) >= 10 ? 1 : 2;
    try {
      return `${new Intl.NumberFormat(this._locale(), {
        minimumFractionDigits: decimals,
        maximumFractionDigits: decimals,
      }).format(value)} ${normalizedUnit}`;
    } catch (_) {
      return `${value.toFixed(decimals)} ${normalizedUnit}`;
    }
  }

  _formatAxis(value, max) {
    const digits = max >= 40 ? 0 : max >= 4 ? 1 : 2;
    return new Intl.NumberFormat(this._locale(), { minimumFractionDigits: digits, maximumFractionDigits: digits }).format(value);
  }

  _niceMax(value) {
    if (!Number.isFinite(value) || value <= 0) {
      return 1;
    }
    const exponent = Math.floor(Math.log10(value));
    const magnitude = Math.pow(10, exponent);
    const normalized = value / magnitude;
    const nice = normalized <= 1 ? 1 : normalized <= 2 ? 2 : normalized <= 5 ? 5 : 10;
    return nice * magnitude;
  }

  _label(key, fallback) {
    const value = this._labels?.[key];
    if (typeof value === "string" && value.trim() !== "") {
      return value;
    }
    return fallback;
  }

  _locale() {
    return this._hass?.locale?.language || this._hass?.language || navigator.language || "en-US";
  }

  _now() {
    return new Date();
  }

  _escape(value) {
    return String(value)
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;")
      .replaceAll("'", "&#39;");
  }
}

// The history chart card is projected like a native history graph.
const goSungrowNativeTypes = ["tile", "entities", "history-graph", "custom:gosungrow-history-chart-card-v1"];

class GoSungrowSourceMappingCard extends HTMLElement {
  static getStubConfig() {
    return { type: "custom:gosungrow-source-mapping-card-v1", schema_version: 1, mapping_id: "preview" };
  }

  constructor() {
    super();
    this.attachShadow({ mode: "open" });
    this._config = {};
    this._hass = null;
    this._activeMetric = null;
    this._search = "";
    this._busy = false;
    this._notice = "";
    this._lastFocus = null;
    this._lastFocusMetric = null;
    this._pendingEntity = null;
    this._expandedOther = new Set();
    this._expandedGroups = new Set();
    this._dialogScroll = 0;
    this._dialogFocus = null;
  }

  setConfig(config) {
    if (!config || Number(config.schema_version || 1) !== 1) throw new Error("Unsupported GoSungrow source mapping schema");
    this._config = JSON.parse(JSON.stringify(config));
    this._render();
  }

  set hass(hass) {
    this._captureDialogState();
    this._hass = hass;
    this._render();
    queueMicrotask(() => this._restoreDialogState());
  }

  getCardSize() { return 8; }

  getGridOptions() { return { columns: 12, min_columns: 6 }; }

  connectedCallback() { this._render(); }

  _label(key, fallback) { return this._config?.labels?.[key] || fallback; }
  _isAdmin() { return Boolean(this._hass?.user?.is_admin); }
  _metrics() { return Array.isArray(this._config?.metrics) ? this._config.metrics : []; }
  _candidates(metric) { return this._config?.candidates?.[metric.key] || metric.candidates || []; }
  _selected(metric) { return this._config?.overrides?.[metric.key] || metric.selected || metric.default; }
  _state(entityID) { return entityID && this._hass?.states?.[entityID] ? this._hass.states[entityID] : null; }

  _numericState(entityID) {
    const state = this._state(entityID);
    if (!state || ["unknown", "unavailable", ""].includes(String(state.state ?? "").toLowerCase())) return null;
    const value = goSungrowFiniteNumber(state.state);
    return Number.isFinite(value) ? value : null;
  }

  _metric(key) { return this._metrics().find((metric) => metric.key === key); }

  _matchReviewWarning(metric, selectedEntity) {
    const current = this._selected(metric);
    if (selectedEntity === current && metric?.display_decision !== "normal" && metric?.verification) return this._label(metric.display_decision === "warned" ? "source_manual_unverified" : "source_withheld", metric.display_decision === "warned" ? "Unverified manual source. Review Data Sources." : "Source withheld. Review Data Sources.");
    if (metric?.native_unavailable && selectedEntity === current) return this._label("source_native_unavailable", "Native source unavailable");
    if (metric?.unsupported_calculated && selectedEntity === current) return this._label("source_unsupported_calculated", "Unsupported calculated source");
    if (!metric?.needs_review || this._config?.overrides?.[metric.key] || selectedEntity !== this._selected(metric)) return "";
    return metric.recommendation
      ? this._label("source_match_update", "A safer automatic source is available.")
      : this._label("source_match_unverified", "The current automatic source could not be verified.");
  }

  _warning(metric, selectedEntity = this._selected(metric)) {
    if (selectedEntity !== this._selected(metric) && this._candidates(metric).find((candidate) => candidate.entity_id === selectedEntity)?.verification === "unverified") return this._label("source_manual_unverified", "Unverified manual source. Review Data Sources.");
    const matchWarning = this._matchReviewWarning(metric, selectedEntity);
    if (matchWarning) return matchWarning;
    if (this._numericState(selectedEntity) === null) return this._label("source_unavailable_warning", "The selected entity is unavailable or non-numeric.");
    const validation = metric?.validation;
    if (Number(validation?.schema_version) !== 2 || !Array.isArray(validation?.rules)) return "";
    for (const rule of validation.rules) {
      if (rule?.type === "freshness") {
        const state = this._state(selectedEntity);
        const updated = Date.parse(state?.last_updated || state?.last_changed || "");
        if (Number.isFinite(updated) && (updated > Date.now() + 300000 || Date.now() - updated > Number(rule.max_age_seconds || 0) * 1000)) {
          return this._label("source_stale_warning", "The selected entity has not updated recently.");
        }
        continue;
      }
      if (rule?.type !== "not_materially_greater_than") continue;
      const referenceMetric = this._metric(rule.metric);
      const energy = (entity) => { const value = this._numericState(entity); const scale = { Wh: 0.001, kWh: 1, MWh: 1000 }[this._state(entity)?.attributes?.unit_of_measurement]; return value !== null && scale ? value * scale : null; };
      const value = energy(selectedEntity);
      const reference = referenceMetric ? energy(this._selected(referenceMetric)) : null;
      if (value === null || reference === null) continue;
      const relative = Number(rule.relative_tolerance || 0);
      const absolute = Number(rule.absolute_tolerance || 0);
      if (value > reference * (1 + relative) + absolute) {
        return this._label("source_physical_warning", "Selected value ({value}) exceeds solar production ({reference}). Review this source.")
          .replace("{value}", this._formatLiveValue(selectedEntity))
          .replace("{reference}", this._formatLiveValue(this._selected(referenceMetric)));
      }
    }
    return "";
  }

  _formatLiveValue(entityID) {
    const state = this._state(entityID);
    if (!state) return this._label("unavailable", "Unavailable");
    const power = goSungrowPower(goSungrowFiniteNumber(state.state), state.attributes?.unit_of_measurement, this._hass?.locale?.language || this._hass?.language);
    if (power) return power;
    if (typeof this._hass?.formatEntityState === "function") {
      try { return this._hass.formatEntityState(state); } catch (_) { /* fall through to raw HA state */ }
    }
    const unit = state.attributes?.unit_of_measurement || "";
    return `${state.state}${unit ? ` ${unit}` : ""}`;
  }

  _displayValue(metric) {
    if (metric?.display_decision === "withheld") return this._label("source_withheld", "Source withheld. Review Data Sources.");
    if (this._numericState(this._selected(metric)) === null) return this._label("unavailable", "Unavailable");
    const state = this._state(this._selected(metric));
    const value = state?.state;
    if (value === undefined || value === null || ["unknown", "unavailable", ""].includes(String(value).toLowerCase())) return this._label("unavailable", "Unavailable");
    return this._formatLiveValue(this._selected(metric));
  }

  _status(metric) {
    if (this._numericState(this._selected(metric)) === null) return "unavailable";
    if (this._warning(metric)) return "needs_review";
    if (this._config?.overrides?.[metric.key]) return "manual";
    return "automatic";
  }

  _statusLabel(status) {
    return { automatic: this._label("automatic", "Automatic"), manual: this._label("manual", "Manual"), needs_review: this._label("needs_review", "Needs review"), unavailable: this._label("unavailable", "Unavailable") }[status] || status;
  }

  _count(key, fallback, count) { return this._label(key, fallback).replace("{count}", count); }

  _render() {
    if (!this.shadowRoot) return;
    const focus = this._focusedControl();
    const groups = this._config?.labels?.groups || {};
    const names = { live_power: "Live power", today_energy: "Today's energy", battery: "Battery", energy_summary: "Energy summary" };
    const entries = this._metrics().map((metric) => ({ metric, status: this._status(metric) }));
    const fine = entries.filter(({ status }) => status === "automatic" || status === "manual");
    const review = entries.filter((entry) => !fine.includes(entry));
    const sections = Object.keys(names).map((group) => {
      const own = fine.filter(({ metric }) => metric.group === group);
      if (!own.length) return "";
      const count = own.length === 1 ? this._label("count_one", "1 source") : this._count("count_many", "{count} sources", own.length);
      return `<details class="panel group" data-group="${group}" ${this._expandedGroups.has(group) ? "open" : ""}><summary><ha-icon class="chevron" icon="mdi:chevron-right"></ha-icon><strong>${this._escape(groups[group] || names[group])}</strong><span>${this._escape(count)}</span><ha-icon class="fine" icon="mdi:check-circle"></ha-icon></summary>${own.map((entry) => this._row(entry)).join("")}</details>`;
    }).join("");
    this.shadowRoot.innerHTML = `<style>${this._styles()}</style><ha-card>
      ${entries.length ? this._summary(fine, review) : `<div class="empty">${this._escape(this._label("unavailable", "Unavailable"))}</div>`}
      ${!this._isAdmin() ? `<div class="readonly"><ha-icon icon="mdi:lock-outline"></ha-icon>${this._escape(this._label("readonly", "Only Home Assistant administrators can change data sources."))}</div>` : ""}
      ${review.map((entry) => this._review(entry)).join("")}
      ${sections}
      ${this._notice ? `<div class="toast" role="status">${this._escape(this._notice)}</div>` : ""}
    </ha-card>${this._activeMetric ? this._dialog(this._activeMetric) : ""}`;
    this._wire();
    if (focus && !this._activeMetric) this.shadowRoot.querySelector(focus)?.focus();
  }

  _focusedControl() {
    const { metric, group } = this.shadowRoot.activeElement?.dataset || {};
    const parent = this.shadowRoot.activeElement?.parentElement?.dataset?.group;
    return metric && !this._activeMetric ? `.change[data-metric="${metric}"]` : group || parent ? `[data-group="${group || parent}"] > summary` : "";
  }

  _summary(fine, review) {
    const manual = fine.filter(({ status }) => status === "manual").length;
    const title = !review.length ? this._count("all_fine", "All {count} sources are fine", fine.length)
      : review.length === 1 ? this._label("check_one", "Check 1 source") : this._count("check_many", "Check {count} sources", review.length);
    const text = review.length ? this._count("others_fine", "Other sources in order: {count}", fine.length)
      : manual ? this._count("some_manual", "Selected manually: {count}. There is nothing to do.", manual) : this._label("all_automatic", "Assigned automatically. There is nothing to do.");
    return `<div class="summary ${review.length ? "review" : "fine"}"><ha-icon icon="${review.length ? "mdi:alert" : "mdi:check-circle"}"></ha-icon><div><h2>${this._escape(title)}</h2><p>${this._escape(text)}</p></div></div>`;
  }

  _change(metric, key, fallback, kind = "") {
    const label = this._label(key, fallback);
    return `<button class="change ${kind}" data-metric="${this._escape(metric.key)}" ${!this._isAdmin() ? "disabled" : ""} aria-label="${this._escape(`${label}: ${metric.label || metric.key}`)}">${this._escape(label)}</button>`;
  }

  // A source that needs a decision, with its reason.
  _review({ metric, status }) {
    const selected = this._selected(metric);
    return `<article class="panel problem"><div><strong>${this._escape(metric.label || metric.key)}</strong><p><span class="state">${this._escape(this._statusLabel(status))}:</span> ${this._escape(this._warning(metric))}</p>${selected ? `<code>${this._escape(selected)}</code>` : ""}</div>${this._change(metric, "choose", "Choose source", "primary")}</article>`;
  }

  _row({ metric, status }) {
    const selected = this._selected(metric);
    return `<article class="metric"><div><strong>${this._escape(metric.label || metric.key)}</strong> <span class="value">${this._escape(this._displayValue(metric))}</span><p>${this._escape(this._statusLabel(status))} · <code title="${this._escape(this._state(selected)?.attributes?.friendly_name || selected)}">${this._escape(selected)}</code></p></div>${this._change(metric, "change", "Change")}</article>`;
  }

  _dialog(metric) {
    const candidates = this._candidates(metric);
    const query = this._search.trim().toLowerCase();
    const filtered = candidates.filter((candidate) => {
      const friendly = this._state(candidate.entity_id)?.attributes?.friendly_name || "";
      return !query || `${friendly} ${candidate.entity_id} ${candidate.device || ""}`.toLowerCase().includes(query);
    });
    const ranked = [...filtered].sort((left, right) =>
      Number(right.entity_id === metric.recommendation) - Number(left.entity_id === metric.recommendation));
    const recommended = ranked.filter((candidate) => candidate.selectable !== false && candidate.compatibility === "compatible" && (candidate.recommended || candidate.entity_id === metric.recommendation)).slice(0, 5);
    const other = filtered.filter((candidate) => !recommended.includes(candidate));
    const warning = this._warning(metric, this._pendingEntity || this._selected(metric));
    const changed = Boolean(this._pendingEntity && this._pendingEntity !== this._selected(metric));
    const recommendationVisible = Boolean(metric.recommendation && filtered.some((candidate) => candidate.entity_id === metric.recommendation));
    return `<div class="scrim" data-close="true"><div class="dialog" role="dialog" aria-modal="true" aria-labelledby="source-dialog-title">
      <div class="dialog-head"><div><div class="eyebrow">${this._escape(this._label("configure", "Configure"))}</div><h2 id="source-dialog-title">${this._escape(metric.label || metric.key)}</h2></div><button class="icon-button close" aria-label="${this._escape(this._label("cancel", "Cancel"))}"><ha-icon icon="mdi:close"></ha-icon></button></div>
      ${recommendationVisible ? `<div class="recommendation-help"><ha-icon icon="mdi:shield-check-outline"></ha-icon><div><strong>${this._escape(this._label("source_recommended_automatic", "Recommended automatic source"))}</strong><span>${this._escape(this._label("source_recommendation_help", "Select the highlighted source below, then choose Use this source."))}</span></div></div>` : warning ? `<div class="dialog-warning"><ha-icon icon="mdi:alert-circle-outline"></ha-icon><div><strong>${this._escape(this._label("needs_review", "Needs review"))}</strong><span>${this._escape(warning)}</span></div></div>` : ""}
      <label class="search"><ha-icon icon="mdi:magnify"></ha-icon><input type="search" value="${this._escape(this._search)}" placeholder="${this._escape(this._label("search", "Search entities"))}" aria-label="${this._escape(this._label("search", "Search entities"))}"></label>
      <div class="candidate-scroll"><h3>${this._escape(this._label("recommended", "Recommended"))}</h3>${recommended.map((candidate) => this._candidate(metric, candidate, filtered)).join("") || `<div class="empty">${this._escape(this._label("source_native_unavailable", "Native source unavailable"))}</div>`}
      ${other.length ? `<details data-other-metric="${this._escape(metric.key)}" ${query || this._expandedOther.has(metric.key) ? "open" : ""}><summary>${this._escape(this._label("other", "Other compatible entities"))}<span>${other.length}</span></summary>${other.map((candidate) => this._candidate(metric, candidate, filtered)).join("")}</details>` : ""}</div>
      <div class="dialog-actions">${this._config?.overrides?.[metric.key] ? `<button class="reset" data-reset="${this._escape(metric.key)}" ${this._busy ? "disabled" : ""}>${this._escape(this._label("reset", "Reset to automatic"))}</button>` : ""}<button class="cancel">${this._escape(this._label("cancel", "Cancel"))}</button><button class="use-source" data-commit="${this._escape(metric.key)}" ${!changed || this._busy ? "disabled" : ""}>${this._escape(this._label("use_source", "Use this source"))}</button></div>
    </div></div>`;
  }

  _candidate(metric, candidate, peers = this._candidates(metric)) {
    const selected = (this._pendingEntity || this._selected(metric)) === candidate.entity_id;
    const recommendedUpdate = metric.recommendation === candidate.entity_id;
    const state = this._state(candidate.entity_id);
    const friendly = state?.attributes?.friendly_name || candidate.entity_id;
    const peerNames = peers.map((entry) => this._state(entry.entity_id)?.attributes?.friendly_name || entry.entity_id);
    const peerIDs = peers.map((entry) => entry.entity_id);
    const displayName = this._compactCandidateText(friendly, peerNames, 76);
    const displayID = this._compactCandidateText(candidate.entity_id, peerIDs, 68, true);
    const value = (metric.display_decision === "withheld" && candidate.entity_id === this._selected(metric)) || this._numericState(candidate.entity_id) === null ? this._label("unavailable", "Unavailable") : this._formatLiveValue(candidate.entity_id);
    const accessible = `${recommendedUpdate ? `${this._label("source_recommended_automatic", "Recommended automatic source")}; ` : ""}${friendly}; ${candidate.entity_id}; ${value}`;
    const disabled = candidate.selectable === false;
    const semantic = [...new Set([candidate.canonical_point, candidate.period, candidate.scope, candidate.role, candidate.provenance].filter(Boolean))].join(" · ");
    const reason = recommendedUpdate
      ? this._label("source_recommended_automatic", "Recommended automatic source")
      : candidate.reason || candidate.source || this._label("source_compatible", "Compatible source");
    return `<button class="candidate ${recommendedUpdate ? "recommended-update" : ""} ${selected ? "selected" : ""}" data-select="${this._escape(candidate.entity_id)}" data-metric="${this._escape(metric.key)}" aria-label="${this._escape(accessible)}" ${disabled ? "disabled" : ""}>
      <span class="radio"><span></span></span><span class="candidate-main">${recommendedUpdate ? `<span class="recommendation-badge"><ha-icon icon="mdi:shield-check-outline"></ha-icon>${this._escape(reason)}</span>` : ""}<strong title="${this._escape(friendly)}">${this._escape(displayName)}</strong><code title="${this._escape(candidate.entity_id)}">${this._escape(displayID)}</code><small>${this._escape([candidate.device, candidate.point_id].filter(Boolean).join(" · "))}</small>${recommendedUpdate ? "" : `<small>${this._escape(reason)}</small>`}${semantic ? `<small>${this._escape(semantic)}</small>` : ""}</span><span class="candidate-value">${this._escape(value)}</span>
    </button>`;
  }

  _compactCandidateText(value, peers, limit = 72, identifier = false) {
    const full = String(value || "");
    const values = [...new Set((peers || []).map((entry) => String(entry || "")).filter(Boolean))];
    let compact = full;
    if (values.length > 1) {
      const lower = values.map((entry) => entry.toLocaleLowerCase());
      let length = 0;
      while (lower.every((entry) => entry[length] && entry[length] === lower[0][length])) length += 1;
      const separators = identifier ? "_.-/: " : " _.-/:()";
      while (length > 0 && !separators.includes(full[length - 1])) length -= 1;
      if (length >= (identifier ? 10 : 4)) compact = full.slice(length).replace(/^[\s_.\-/:()]+/, "");
    }
    if (!compact) compact = full;
    if (compact.length <= limit) return compact;
    const suffix = compact.slice(-(limit - 1)).replace(/^[^\s_.\-/:()]*[\s_.\-/:()]+/, "");
    return `…${suffix || compact.slice(-(limit - 1))}`;
  }

  _wire() {
    this.shadowRoot.querySelectorAll("button[data-metric]:not([data-select])").forEach((button) => button.addEventListener("click", () => { this._lastFocus = button; this._lastFocusMetric = button.dataset.metric; this._activeMetric = this._metrics().find((metric) => metric.key === button.dataset.metric); this._pendingEntity = this._selected(this._activeMetric); this._search = ""; this._render(); queueMicrotask(() => this.shadowRoot.querySelector(".dialog .close")?.focus()); }));
    this.shadowRoot.querySelector(".close")?.addEventListener("click", () => this._close());
    this.shadowRoot.querySelector(".cancel")?.addEventListener("click", () => this._close());
    this.shadowRoot.querySelector(".scrim")?.addEventListener("click", (event) => { if (event.target?.dataset?.close) this._close(); });
    this.shadowRoot.querySelector("input[type=search]")?.addEventListener("input", (event) => { this._search = event.target.value; this._render(); queueMicrotask(() => { const input = this.shadowRoot.querySelector("input[type=search]"); input?.focus(); input?.setSelectionRange(this._search.length, this._search.length); }); });
    this.shadowRoot.querySelectorAll("[data-select]").forEach((button) => button.addEventListener("click", () => { const entity = button.dataset.select; this._pendingEntity = entity; this._render(); queueMicrotask(() => [...this.shadowRoot.querySelectorAll("[data-select]")].find((entry) => entry.dataset.select === entity)?.focus()); }));
    this.shadowRoot.querySelectorAll("details[data-group]").forEach((details) => details.addEventListener("toggle", () => {
      if (details.open) this._expandedGroups.add(details.dataset.group); else this._expandedGroups.delete(details.dataset.group);
    }));
    this.shadowRoot.querySelector("details[data-other-metric]")?.addEventListener("toggle", (event) => {
      const key = event.currentTarget.dataset.otherMetric;
      if (event.currentTarget.open) this._expandedOther.add(key); else this._expandedOther.delete(key);
    });
    this.shadowRoot.querySelector(".candidate-scroll")?.addEventListener("scroll", (event) => { this._dialogScroll = event.currentTarget.scrollTop; }, { passive: true });
    this.shadowRoot.querySelector("[data-commit]")?.addEventListener("click", (event) => this._save(event.currentTarget.dataset.commit, this._pendingEntity));
    this.shadowRoot.querySelector("[data-reset]")?.addEventListener("click", (event) => this._save(event.currentTarget.dataset.reset, null));
    this.shadowRoot.querySelector(".dialog")?.addEventListener("keydown", (event) => this._trapDialogKeys(event));
  }

  _close() { this._activeMetric = null; this._pendingEntity = null; this._search = ""; this._dialogScroll = 0; this._dialogFocus = null; this._render(); queueMicrotask(() => ([...this.shadowRoot.querySelectorAll("button[data-metric]:not([data-select])")].find((button) => button.dataset.metric === this._lastFocusMetric) || this._lastFocus)?.focus()); }

  _trapDialogKeys(event) {
    if (event.key === "Escape") { event.preventDefault(); this._close(); return; }
    if (event.key !== "Tab") return;
    const focusable = [...this.shadowRoot.querySelectorAll(".dialog button:not([disabled]), .dialog input, .dialog summary")];
    if (!focusable.length) return;
    const first = focusable[0], last = focusable[focusable.length - 1];
    if (event.shiftKey && this.shadowRoot.activeElement === first) { event.preventDefault(); last.focus(); }
    else if (!event.shiftKey && this.shadowRoot.activeElement === last) { event.preventDefault(); first.focus(); }
  }

  _captureDialogState() {
    if (!this._activeMetric || !this.shadowRoot) return;
    const active = this.shadowRoot.activeElement;
    this._dialogFocus = active?.matches?.("input[type=search]") ? { type: "search", start: active.selectionStart, end: active.selectionEnd }
      : active?.dataset?.select ? { type: "candidate", entity: active.dataset.select }
        : active?.classList?.contains("use-source") ? { type: "commit" }
          : null;
    this._dialogScroll = this.shadowRoot.querySelector(".candidate-scroll")?.scrollTop || this._dialogScroll;
  }

  _restoreDialogState() {
    if (!this._activeMetric || !this.shadowRoot) return;
    const scroller = this.shadowRoot.querySelector(".candidate-scroll");
    if (scroller) scroller.scrollTop = this._dialogScroll;
    if (!this._dialogFocus) return;
    let target = null;
    if (this._dialogFocus.type === "search") target = this.shadowRoot.querySelector("input[type=search]");
    if (this._dialogFocus.type === "candidate") target = [...this.shadowRoot.querySelectorAll("[data-select]")].find((entry) => entry.dataset.select === this._dialogFocus.entity);
    if (this._dialogFocus.type === "commit") target = this.shadowRoot.querySelector(".use-source");
    target?.focus();
    if (this._dialogFocus.type === "search" && target?.setSelectionRange) target.setSelectionRange(this._dialogFocus.start, this._dialogFocus.end);
  }

  async _save(metricKey, entityID) {
    if (this._busy || !this._isAdmin() || !this._hass?.callWS) return;
    const metric = this._metrics().find((entry) => entry.key === metricKey);
    if (!metric) return;
    const warning = entityID ? this._warning(metric, entityID) : "";
    if (warning && !window.confirm(`${warning}\n\n${this._label("source_confirm_warning", "Use this source anyway?")}`)) return;
    this._busy = true;
    try {
      const dashboard = await this._hass.callWS({ type: "lovelace/config", url_path: this._config.dashboard_url_path, force: true });
      const card = this._findMappingCard(dashboard, this._config.mapping_id);
      const stale = () => new Error(this._label("source_stale", "Dashboard changed; reload and try again."));
      const validMetric = (entry, mapping) => goSungrowMetricKeys.has(entry.key) && goSungrowValidSourceKind(entry.source_kind) && Number(entry.validation?.schema_version) === 2 && ["automatic", "manual"].includes(entry.selection_origin) && ["verified", "unverified", "incompatible"].includes(entry.verification) && (entry.display_decision === "withheld" || entry.display_decision === "normal" && entry.verification === "verified" || entry.display_decision === "warned" && entry.verification === "unverified" && entry.selection_origin === "manual") && typeof entry.reason === "string" && entry.reason.trim() !== "" && entry.entity_id === (mapping.overrides?.[entry.key] || mapping.defaults?.[entry.key] || "") && entry.selection_origin === (mapping.overrides?.[entry.key] ? "manual" : "automatic");
      if (!card || Number(card.schema_version) !== 1 || card.matcher_version !== 8 || card.matcher_version !== this._config.matcher_version || !this._sameMap(card.defaults, this._config.defaults) || !this._sameMap(card.pinned_defaults, this._config.pinned_defaults) || !this._sameMap(card.overrides || {}, this._config.overrides || {}) || !this._sameMap(card.recommendations || {}, this._config.recommendations || {}) || !this._sameValue(card.bindings, this._config.bindings) || !this._sameValue(card.metrics, this._config.metrics) || !this._sameValue(card.candidates, this._config.candidates) || !Array.isArray(card.metrics) || !card.metrics.every((entry) => validMetric(entry, card))) throw stale();
      this._validateDisplayPolicies(dashboard, card);
      if (entityID) {
        const cardMetric = Array.isArray(card.metrics) ? card.metrics.find((entry) => entry.key === metricKey) : null;
        const localCandidates = this._candidates(metric);
        const cardCandidates = card.candidates?.[metricKey] || cardMetric?.candidates || [];
        const allowedLocally = localCandidates.some((candidate) => candidate.entity_id === entityID && candidate.selectable !== false);
        const allowed = allowedLocally && cardCandidates.some((candidate) => candidate.entity_id === entityID && candidate.selectable !== false);
        if (!allowed) throw new Error(this._label("source_incompatible", "This entity is no longer an available compatible source."));
      }
      const oldEntity = card.overrides?.[metricKey] || card.defaults?.[metricKey];
      const nextEntity = entityID || card.defaults?.[metricKey];
      const adoptRecommendation = Boolean(entityID && !card.overrides?.[metricKey] && card.recommendations?.[metricKey] === entityID);
      const paths = card.bindings?.[metricKey] || [];
      if (paths.length && !this._displayCards(dashboard, card.mapping_id).some(({ card: display }) => display.source_policy.metrics?.[metricKey])) throw stale();
      for (const path of paths) {
        if (this._getPointer(dashboard, path) !== oldEntity) throw stale();
      }
      const nextDashboard = this._clone(dashboard);
      const nextCard = this._findMappingCard(nextDashboard, this._config.mapping_id);
      for (const path of paths) this._setPointer(nextDashboard, path, nextEntity);
      nextCard.overrides = { ...(nextCard.overrides || {}) };
      const nextMetric = Array.isArray(nextCard.metrics) ? nextCard.metrics.find((entry) => entry.key === metricKey) : null;
      const nextCandidate = (nextCard.candidates?.[metricKey] || nextMetric?.candidates || []).find((candidate) => candidate.entity_id === nextEntity);
      if (!nextMetric) throw stale();
      if (adoptRecommendation && nextCandidate?.verification !== "verified") throw stale();
      if (entityID) {
        const state = this._state(entityID);
        const unit = state?.attributes?.unit_of_measurement;
        const units = metricKey === "p13141" ? ["%"] : metricKey.endsWith("power") ? ["W", "kW", "MW"] : ["Wh", "kWh", "MWh"];
        const updated = state?.last_updated || state?.last_changed;
        const age = updated ? Date.now() - Date.parse(updated) : 0;
        const maxAge = metricKey.endsWith("power") || metricKey === "p13141" ? 1800000 : 129600000;
        if (this._numericState(entityID) === null || !units.includes(unit) || !Number.isFinite(age) || age < -300000 || age > maxAge || !["verified", "unverified"].includes(nextCandidate?.verification)) throw new Error(this._label("source_incompatible", "This entity is no longer an available compatible source."));
        const freshWarning = this._warning(metric, entityID);
        if (freshWarning && freshWarning !== warning && !window.confirm(`${freshWarning}\n\n${this._label("source_confirm_warning", "Use this source anyway?")}`)) return;
      }
      if (adoptRecommendation) {
        nextCard.defaults = { ...(nextCard.defaults || {}), [metricKey]: nextEntity };
        nextCard.pinned_defaults = { ...(nextCard.pinned_defaults || {}), [metricKey]: nextEntity };
        nextCard.recommendations = { ...(nextCard.recommendations || {}) };
        delete nextCard.recommendations[metricKey];
        delete nextCard.overrides[metricKey];
        if (nextMetric) {
          nextMetric.default = nextEntity;
          delete nextMetric.recommendation;
          delete nextMetric.recommendation_reason;
          delete nextMetric.needs_review;
          delete nextMetric.unsupported_calculated;
          delete nextMetric.native_unavailable;
        }
      } else if (entityID) nextCard.overrides[metricKey] = entityID;
      else delete nextCard.overrides[metricKey];
      const origin = nextCard.overrides?.[metricKey] ? "manual" : "automatic";
      const verification = nextCandidate?.verification || "unverified";
      const decision = verification === "verified" ? "normal" : verification === "unverified" && origin === "manual" ? "warned" : "withheld";
      const policyReason = decision === "normal" ? this._label("source_meaning_verified", "Source meaning verified") : this._label(decision === "warned" ? "source_manual_unverified" : "source_withheld", decision === "warned" ? "Unverified manual source. Review Data Sources." : "Source withheld. Review Data Sources.");
      if (!goSungrowValidSourceKind(nextCandidate?.source_kind)) throw stale();
      nextMetric.source_kind = nextCandidate?.source_kind ?? "unknown";
      Object.assign(nextMetric, { entity_id: nextEntity || "", selection_origin: origin, verification, display_decision: decision, reason: policyReason, selected: nextEntity, confidence: nextCandidate?.confidence });
      for (const { card: display, path: cardPath } of this._displayCards(nextDashboard, nextCard.mapping_id)) {
        const source = display.source_policy;
        if (!source.metrics?.[metricKey]) continue;
        source.metrics[metricKey] = this._policyFields(nextMetric);
        if (adoptRecommendation && display.automatic_entities) {
          for (const [key, metric] of Object.entries(goSungrowFlowMetrics)) if (metric === metricKey && key in display.automatic_entities) display.automatic_entities[key] = nextEntity;
        }
        if ("native_template" in source || "native_bindings" in source) {
          const projected = this._projectNative(source);
          for (const [key, relative] of Object.entries(projected.bindings)) nextCard.bindings[key] = [...(nextCard.bindings[key] || []).filter((path) => !path.startsWith(`${cardPath}/`)), ...relative.map((path) => cardPath + path)];
          this._setPointer(nextDashboard, cardPath, projected.card);
        }
      }
      this._validateDisplayPolicies(nextDashboard, nextCard);
      const beforeSave = await this._hass.callWS({ type: "lovelace/config", url_path: this._config.dashboard_url_path, force: true });
      if (!this._sameValue(beforeSave, dashboard)) throw stale();
      await this._hass.callWS({ type: "lovelace/config/save", url_path: this._config.dashboard_url_path, config: nextDashboard });
      const verifiedDashboard = await this._hass.callWS({ type: "lovelace/config", url_path: this._config.dashboard_url_path, force: true });
      const verifiedCard = this._findMappingCard(verifiedDashboard, this._config.mapping_id);
      const persistedEntity = verifiedCard?.overrides?.[metricKey] || verifiedCard?.defaults?.[metricKey];
      const verifiedPaths = nextCard.bindings?.[metricKey] || [];
      this._validateDisplayPolicies(verifiedDashboard, verifiedCard || {});
      if (persistedEntity !== nextEntity || !this._sameValue(verifiedDashboard, nextDashboard) || verifiedPaths.some((path) => this._getPointer(verifiedDashboard, path) !== nextEntity)) {
        throw new Error(this._label("source_save_error", "Could not save the data source. Check your administrator access and connection, then try again."));
      }
      this._config = this._clone(verifiedCard);
      this._notice = adoptRecommendation ? this._label("source_adopted", "Automatic source updated.") : this._label("saved", "Data source saved.");
      this._activeMetric = null;
      this._pendingEntity = null;
      this._render();
      this.dispatchEvent(new CustomEvent("hass-notification", { bubbles: true, composed: true, detail: { message: this._notice } }));
      queueMicrotask(() => this._refreshDashboardView());
    } catch (error) {
      this._notice = error?.message || this._label("source_save_error", "Could not save the data source. Check your administrator access and connection, then try again.");
      this._render();
    } finally { this._busy = false; }
  }

  _findMappingCard(value, mappingID) {
    if (!value || typeof value !== "object") return null;
    if (!Array.isArray(value) && value.type === "custom:gosungrow-source-mapping-card-v1" && value.mapping_id === mappingID) return value;
    for (const entry of Object.values(value)) { const found = this._findMappingCard(entry, mappingID); if (found) return found; }
    return null;
  }

  _displayCards(dashboard, mappingID) {
    const cards = [];
    const walk = (value, path = "") => {
      if (!value || typeof value !== "object") return;
      if (value.source_policy && (mappingID === null || value.source_policy.mapping_id === mappingID)) cards.push({ card: value, path });
      for (const [key, child] of Object.entries(value)) {
        if (["source_policy", "gosungrow_source_mapping"].includes(key)) continue;
        walk(child, `${path}/${key.replaceAll("~", "~0").replaceAll("/", "~1")}`);
      }
    };
    walk(dashboard);
    return cards;
  }

  _projectNative(source) {
    const fail = () => { throw new Error(this._label("source_stale", "Dashboard changed; reload and try again.")); };
    const template = source?.native_template;
    const owned = source?.native_bindings;
    if (!source?.mapping_id || !template || !owned || !goSungrowNativeTypes.includes(template.type) || Array.isArray(owned)) fail();
    const safe = (value) => !value || typeof value !== "object" || Object.entries(value).every(([key, child]) => !["source_policy", "gosungrow_source_mapping", "native_template", "native_bindings", "state", "attributes", "access_token", "password", "credentials", "raw_payload"].includes(key.toLowerCase()) && safe(child));
    if (!safe(template)) fail();
    const rendered = this._clone(template);
    const owners = new Set();
    const blocked = new Set();
    const warnings = [];
    let blockedTile = false;
    for (const metric of Object.keys(owned).sort()) {
      const policy = source.metrics?.[metric];
      const paths = owned[metric];
      if (!goSungrowMetricKeys.has(metric) || !policy || !Array.isArray(paths) || !paths.length || typeof policy.reason !== "string" || !policy.reason.trim() || !["automatic", "manual"].includes(policy.selection_origin) || !["verified", "unverified", "incompatible"].includes(policy.verification)) fail();
      const decision = goSungrowSourceDecision({ source_policy: source }, metric, policy.entity_id, true);
      if (decision !== policy.display_decision && policy.display_decision !== "withheld") fail();
      for (const path of paths) {
        if (typeof path !== "string" || owners.has(path) || this._getPointer(template, path) !== policy.entity_id || !(template.type === "tile" ? path === "/entity" : /^\/entities\/(0|[1-9]\d*)(\/entity)?$/.test(path))) fail();
        owners.add(path);
        if (decision === "withheld") {
          if (path === "/entity") blockedTile = true;
          else blocked.add(Number(path.split("/")[2]));
        }
      }
      if (decision !== "normal") {
        const text = (value) => typeof value === "string" ? value.trim() : "";
        const rowName = paths.map((path) => path.startsWith("/entities/") ? text(template.entities?.[Number(path.split("/")[2])]?.name) : "").find(Boolean);
        const label = text(template.name) || rowName || text(template.title);
        warnings.push(`${label ? label + ": " : ""}${policy.reason || ""}`);
      }
    }
    const indexMap = new Map();
    if (Array.isArray(rendered.entities)) rendered.entities = rendered.entities.filter((_, i) => { if (blocked.has(i)) return false; indexMap.set(i, indexMap.size); return true; });
    const visible = !blockedTile && (!Array.isArray(rendered.entities) || rendered.entities.length > 0);
    let result = rendered;
    let prefix = "";
    if (warnings.length) {
      result = { type: "vertical-stack", cards: [{ type: "markdown", content: warnings.join("\n\n") }] };
      if (visible) { result.cards.push(rendered); prefix = "/cards/1"; }
      if ("layout_options" in rendered) { result.layout_options = rendered.layout_options; delete rendered.layout_options; }
    }
    result.source_policy = source;
    const bindings = {};
    for (const metric of Object.keys(owned).sort()) {
      const paths = [`/source_policy/metrics/${metric}/entity_id`];
      for (const path of owned[metric]) {
        paths.push(`/source_policy/native_template${path}`);
        if (!visible) continue;
        let renderedPath = path;
        if (path !== "/entity") {
          const parts = path.split("/");
          const index = indexMap.get(Number(parts[2]));
          if (index === undefined) continue;
          parts[2] = String(index);
          renderedPath = parts.join("/");
        }
        paths.push(prefix + renderedPath);
      }
      bindings[metric] = paths;
    }
    return { card: result, bindings };
  }

  _validateDisplayPolicies(dashboard, mapping) {
    const allCards = this._displayCards(dashboard, null).sort((left, right) => right.path.length - left.path.length);
    const ownership = new Map();
    for (const { card, path } of allCards.filter(({ card }) => card.source_policy.mapping_id === mapping.mapping_id)) {
      const source = card.source_policy;
      for (const [key, policy] of Object.entries(source.metrics || {})) {
        const metric = mapping.metrics?.find((entry) => entry.key === key);
        if (!metric || !this._sameValue(policy, this._policyFields(metric))) throw new Error(this._label("source_stale", "Dashboard changed; reload and try again."));
      }
      if ("native_template" in source || "native_bindings" in source) {
        const projection = this._projectNative(source);
        if (!this._sameValue(projection.card, card)) throw new Error(this._label("source_stale", "Dashboard changed; reload and try again."));
        ownership.set(path, projection.bindings);
      } else if (card.type === "vertical-stack" || goSungrowNativeTypes.includes(card.type) && Object.values(source.metrics || {}).some((policy) => policy.display_decision !== "normal")) {
        throw new Error(this._label("source_stale", "Dashboard changed; reload and try again."));
      } else {
        const metrics = {
          "custom:gosungrow-energy-flow-card-v2": goSungrowFlowMetrics,
          "custom:gosungrow-energy-today-card-v1": goSungrowTodayMetrics,
          "custom:gosungrow-energy-history-card-v1": GoSungrowEnergyHistoryCard.metrics,
          "custom:gosungrow-energy-balance-card-v1": GoSungrowEnergyBalanceCard.metrics,
          "custom:gosungrow-energy-summary-card-v1": goSungrowSummaryMetrics,
        }[card.type] || {};
        const owned = {};
        for (const key of Object.keys(source.metrics || {})) {
          owned[key] = [`/source_policy/metrics/${key}/entity_id`, ...Object.entries(metrics).filter(([, metric]) => metric === key).map(([field]) => `/entities/${field}`)];
          if (Object.keys(source.metrics).length === 1 && "entity" in card) owned[key].push("/entity");
        }
        ownership.set(path, owned);
      }
    }
    const stale = () => new Error(this._label("source_stale", "Dashboard changed; reload and try again."));
    for (const [key, paths] of Object.entries(mapping.bindings || {})) {
      if (!Array.isArray(paths)) throw stale();
      for (const path of paths) {
        if (typeof path !== "string") throw stale();
        const owner = allCards.find((entry) => path.startsWith(`${entry.path}/`));
        if (!owner || !ownership.get(owner.path)?.[key]?.includes(path.slice(owner.path.length))) throw stale();
      }
    }
    for (const [path, metrics] of ownership) for (const [key, relative] of Object.entries(metrics)) {
      const paths = mapping.bindings?.[key] || [];
      if (relative.some((part) => !paths.includes(path + part))) throw stale();
    }
  }

  _policyFields(metric) {
    const keys = ["entity_id", "selection_origin", "verification", "display_decision", "reason"];
    if (metric.source_kind !== undefined) keys.push("source_kind");
    return Object.fromEntries(keys.map((key) => [key, metric[key]]));
  }

  _pointerParts(path) { return String(path).split("/").slice(1).map((part) => part.replaceAll("~1", "/").replaceAll("~0", "~")); }
  _getPointer(root, path) { return this._pointerParts(path).reduce((value, key) => value?.[key], root); }
  _setPointer(root, path, next) { const parts = this._pointerParts(path); const key = parts.pop(); const parent = parts.reduce((value, part) => value?.[part], root); if (!parent || key === undefined) throw new Error("Dashboard changed; reload and try again."); parent[key] = next; }
  _clone(value) { return JSON.parse(JSON.stringify(value)); }
  _stable(value) {
    if (Array.isArray(value)) return value.map((entry) => this._stable(entry));
    if (value && typeof value === "object") return Object.fromEntries(Object.keys(value).sort().map((key) => [key, this._stable(value[key])]));
    return value ?? null;
  }
  _sameValue(left, right) { return JSON.stringify(this._stable(left)) === JSON.stringify(this._stable(right)); }
  _sameMap(left, right) {
    const normalize = (value) => Object.fromEntries(Object.entries(value || {}).sort(([a], [b]) => a.localeCompare(b)));
    return this._sameValue(normalize(left), normalize(right));
  }
  _refreshDashboardView() {
    this.dispatchEvent(new CustomEvent("config-refresh", { bubbles: true, composed: true }));
  }
  _escape(value) { return String(value ?? "").replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;").replaceAll("'", "&#39;"); }

  _styles() { return `
    ha-card{display:block}
    .recommendation-help{display:flex;gap:10px;align-items:center;margin:0 clamp(16px,3vw,22px) 14px;padding:11px 13px;border:1px solid color-mix(in srgb,var(--success-color,#22c55e) 48%,transparent);border-radius:12px;background:color-mix(in srgb,var(--success-color,#22c55e) 12%,transparent);color:var(--primary-text-color);font-size:13px}.recommendation-help>ha-icon{color:var(--success-color,#22c55e)}.recommendation-help div{display:grid;gap:2px}.recommendation-help span{color:var(--secondary-text-color)}.candidate.recommended-update.recommended-update{border-color:color-mix(in srgb,var(--success-color,#22c55e) 72%,var(--divider-color));box-shadow:inset 4px 0 var(--success-color,#22c55e);background:color-mix(in srgb,var(--success-color,#22c55e) 9%,transparent)}.candidate.recommended-update.recommended-update:hover,.candidate.recommended-update.recommended-update.selected{border-color:var(--success-color,#22c55e);background:color-mix(in srgb,var(--success-color,#22c55e) 14%,transparent)}.candidate-main .recommendation-badge{display:flex;align-items:center;gap:5px;width:max-content;max-width:100%;margin-bottom:3px;color:var(--success-color,#22c55e);font-size:13px;font-weight:750;line-height:1.25;white-space:normal}.recommendation-badge ha-icon{--mdc-icon-size:16px;flex:0 0 auto}
    :host{display:block;color:var(--primary-text-color);font-family:var(--paper-font-body1_-_font-family,system-ui,sans-serif)}ha-card{position:relative}.readonly,.dialog-warning{display:flex;gap:10px;align-items:center;border-radius:12px;padding:11px 13px;margin:0 0 16px;background:color-mix(in srgb,var(--warning-color,#f59e0b) 12%,transparent);color:var(--primary-text-color);font-size:13px}.icon-button,.cancel,.reset{min-height:44px;border:0;border-radius:12px;padding:0 14px;background:var(--secondary-background-color);color:var(--primary-text-color);font:inherit;font-weight:600;cursor:pointer}button:focus-visible,input:focus-visible,summary:focus-visible{outline:3px solid color-mix(in srgb,var(--primary-color) 55%,transparent);outline-offset:2px}.scrim{position:fixed;inset:0;z-index:9999;display:grid;place-items:center;padding:20px;background:rgba(0,0,0,.58);backdrop-filter:blur(3px)}.dialog{display:flex;flex-direction:column;width:min(680px,calc(100vw - 32px));max-height:min(780px,calc(100vh - 40px));border-radius:22px;background:var(--card-background-color);box-shadow:0 24px 80px rgba(0,0,0,.36);overflow:hidden}.dialog-head{display:flex;justify-content:space-between;gap:16px;padding:22px 22px 12px}.dialog-head h2{margin:3px 0 0;font-size:22px}.eyebrow{font-size:13px;text-transform:uppercase;letter-spacing:.08em;color:var(--primary-color);font-weight:700}.icon-button{width:44px;padding:0}.dialog-warning{margin:0 22px 14px}.dialog-warning div{display:grid;gap:2px}.dialog-warning span{font-size:13px;color:var(--secondary-text-color)}.search{display:flex;align-items:center;gap:9px;margin:0 22px 12px;border:1px solid var(--divider-color);border-radius:12px;padding:0 12px;min-height:46px;background:var(--secondary-background-color)}.search input{flex:1;min-width:0;border:0;background:transparent;color:var(--primary-text-color);font:inherit;outline:0}.candidate-scroll{overflow:auto;padding:0 22px 16px}.candidate-scroll h3{font-size:13px;color:var(--secondary-text-color);margin:10px 0}.candidate{display:grid;grid-template-columns:22px minmax(0,1fr) auto;align-items:center;gap:11px;width:100%;min-height:70px;text-align:left;border:1px solid var(--divider-color);border-radius:14px;padding:11px 13px;margin:8px 0;background:transparent;color:var(--primary-text-color);cursor:pointer}.candidate:hover,.candidate.selected{border-color:var(--primary-color);background:color-mix(in srgb,var(--primary-color) 8%,transparent)}.radio{display:grid;place-items:center;width:18px;height:18px;border:2px solid var(--secondary-text-color);border-radius:50%}.selected .radio{border-color:var(--primary-color)}.selected .radio span{width:9px;height:9px;border-radius:50%;background:var(--primary-color)}.candidate-main{display:grid;min-width:0;gap:2px}.candidate-main strong,.candidate-main code,.candidate-main small{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.candidate-main code{font-size:13px;color:var(--secondary-text-color)}.candidate-main small{font-size:13px;color:var(--secondary-text-color)}.candidate-value{text-align:right;font-weight:700}.candidate-value small{display:block;color:var(--secondary-text-color);font-weight:400}details summary{display:flex;justify-content:space-between;cursor:pointer;padding:12px 2px;color:var(--secondary-text-color);font-size:13px;font-weight:600}.dialog-actions{display:flex;justify-content:flex-end;gap:9px;padding:14px 22px 20px;border-top:1px solid var(--divider-color)}.reset{margin-right:auto;color:var(--error-color,#ef4444)}.toast{position:sticky;bottom:10px;margin:16px auto 0;width:max-content;max-width:90%;padding:10px 14px;border-radius:999px;background:var(--primary-text-color);color:var(--card-background-color);font-size:13px;box-shadow:0 8px 24px rgba(0,0,0,.22)}.empty{padding:20px;color:var(--secondary-text-color);text-align:center}
    @media(max-width:600px){ha-card{padding:16px;border-radius:16px}.scrim{place-items:end center;padding:0}.dialog{width:100%;max-height:92vh;border-radius:22px 22px 0 0}.dialog-head,.candidate-scroll{padding-left:16px;padding-right:16px}.search,.dialog-warning{margin-left:16px;margin-right:16px}.dialog-actions{padding:12px 16px 18px;flex-wrap:wrap}.reset{width:100%;margin:0;order:2}.cancel{margin-left:auto}.candidate{grid-template-columns:20px minmax(0,1fr)}.candidate-value{grid-column:2;text-align:left}}
    .use-source{min-height:44px;border:0;border-radius:12px;padding:0 16px;background:var(--primary-color);color:var(--text-primary-color,#fff);font:inherit;font-weight:700;cursor:pointer}.use-source:disabled,button:disabled{opacity:.48;cursor:not-allowed}

    ha-card{max-width:960px;margin:0 auto;padding:24px clamp(16px,3vw,50px);overflow:visible;background:none;border:0;box-shadow:none;font-size:15px}
    .summary{display:flex;gap:16px;align-items:center;padding:18px 20px;border:1px solid;border-radius:14px}.summary ha-icon{--mdc-icon-size:32px;flex:none}.summary h2{margin:0;font-size:19px;font-weight:500}.summary p{margin:2px 0 0;color:var(--secondary-text-color)}
    .summary.fine{border-color:color-mix(in srgb,var(--success-color,#16a765) 40%,transparent);background:color-mix(in srgb,var(--success-color,#16a765) 12%,transparent)}.summary.fine ha-icon,.group .fine{color:var(--success-color,#16a765)}
    .summary.review{border-color:color-mix(in srgb,var(--warning-color,#f59e0b) 50%,transparent);background:color-mix(in srgb,var(--warning-color,#f59e0b) 12%,transparent)}.summary.review ha-icon{color:var(--warning-color,#f59e0b)}.state{color:var(--primary-text-color);font-weight:500}
    .readonly{margin:12px 0 0}
    .panel{margin-top:12px;border:1px solid var(--divider-color);border-radius:14px;background:var(--card-background-color)}
    .panel strong{font-size:16px;font-weight:500}.panel p{margin:3px 0 0;color:var(--secondary-text-color);font-size:14px}.panel code{font-size:13px;overflow-wrap:anywhere;color:var(--secondary-text-color)}
    .problem,.metric{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:14px;align-items:center;padding:13px 18px}.problem{border-color:color-mix(in srgb,var(--warning-color,#f59e0b) 45%,transparent)}.metric{border-top:1px solid var(--divider-color)}.metric strong{font-size:15px;font-weight:400}.metric .value{font-weight:500;white-space:nowrap}
    .group summary{display:flex;align-items:center;justify-content:flex-start;gap:12px;min-height:56px;box-sizing:border-box;padding:0 18px;color:var(--primary-text-color);font-weight:400;list-style:none}.group summary::-webkit-details-marker{display:none}.group summary strong{min-width:0;overflow-wrap:anywhere}.group summary ha-icon{flex:none}.group summary span{margin-left:auto;white-space:nowrap;color:var(--secondary-text-color);font-size:15px}.group .fine{--mdc-icon-size:20px}.chevron{color:var(--secondary-text-color)}.group[open] .chevron{transform:rotate(90deg)}
    .change{min-height:44px;border:0;border-radius:10px;padding:0 16px;background:var(--secondary-background-color);color:var(--primary-text-color);font:inherit;font-weight:500;cursor:pointer}.change.primary{background:var(--primary-color);color:var(--text-primary-color,#fff)}
    @media(max-width:600px){.problem{grid-template-columns:minmax(0,1fr)}.metric{gap:10px;padding:12px 14px}.change{padding:0 12px}.group summary{gap:8px;padding:0 12px}}
    .candidate-main strong{white-space:normal;display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;line-height:1.3}.candidate-main code{direction:ltr}.candidate-main strong,.candidate-main code{overflow-wrap:anywhere}
    @media(max-width:600px){ha-card{padding:16px}}
  `; }
}

const goSungrowElements = [
  ["gosungrow-energy-flow-card-v2", GoSungrowEnergyFlowCard],
  ["gosungrow-energy-today-card-v1", GoSungrowEnergyTodayCard],
  ["gosungrow-history-chart-card-v1", GoSungrowHistoryChartCard],
  ["gosungrow-energy-history-card-v1", GoSungrowEnergyHistoryCard],
  ["gosungrow-energy-balance-card-v1", GoSungrowEnergyBalanceCard],
  ["gosungrow-energy-summary-card-v1", GoSungrowEnergySummaryCard],
  ["gosungrow-source-mapping-card-v1", GoSungrowSourceMappingCard],
];
for (const [name, constructor] of goSungrowElements) {
  if (!customElements.get(name)) customElements.define(name, constructor);
}

window.customCards = window.customCards || [];
const goSungrowCardMetadata = [{
  type: "gosungrow-energy-flow-card-v2",
  name: "GoSungrow Energy Flow Card v2",
  description: "Custom Sungrow energy flow card with Energy dashboard-inspired layout.",
}, {
  type: "gosungrow-energy-today-card-v1",
  name: "GoSungrow Energy Today Card",
  description: "Where today's solar energy went and where today's consumption came from.",
}, {
  type: "gosungrow-history-chart-card-v1",
  name: "GoSungrow History Chart Card",
  description: "History chart in the GoSungrow dashboard colors with values at any time.",
}, {
  type: "gosungrow-energy-history-card-v1",
  name: "GoSungrow History Page",
  description: "Home supply, solar allocation and battery level by day, week or month.",
}, {
  type: "gosungrow-energy-balance-card-v1",
  name: "GoSungrow Energy Page",
  description: "Where electricity came from and where solar power went by week, month, year or in total.",
}, {
  type: "gosungrow-source-mapping-card-v1",
  name: "GoSungrow Data Sources",
  description: "Review automatic dashboard matches and choose persistent source overrides.",
}, {
  type: "gosungrow-energy-summary-card-v1",
  name: "GoSungrow Energy Summary Card",
  description: "Day, month, and year energy aggregates for GoSungrow sensors.",
}];
for (const metadata of goSungrowCardMetadata) {
  if (!window.customCards.some((entry) => entry && entry.type === metadata.type)) window.customCards.push(metadata);
}
