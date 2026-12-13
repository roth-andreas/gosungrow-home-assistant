#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/../.."
export MSYS_NO_PATHCONV=1

core_image=${HA_CORE_IMAGE:-ghcr.io/home-assistant/home-assistant:2026.10.4}
broker_image=eclipse-mosquitto:2.0.22

run_case() (
  local scenario=$1
  local fixture="gosungrow-options-${scenario}-${RANDOM}-${RANDOM}"
  local core="${fixture}-core" broker="${fixture}-broker"

  cleanup() {
    local status=$?
    if [ "$status" -ne 0 ]; then
      docker logs "$core" >&2 || true
      docker logs "$broker" >&2 || true
    fi
    docker rm -fv "$core" "$broker" >/dev/null 2>&1 || true
    docker network rm "$fixture" >/dev/null 2>&1 || true
    return "$status"
  }
  trap cleanup EXIT

  docker network create "$fixture" >/dev/null
  docker run -d --name "$broker" --network "$fixture" --network-alias mqtt \
    -p 127.0.0.1::1883 --entrypoint /bin/sh "$broker_image" \
    -c 'printf "topic deny GoSungrow/live/v1/source-ffffffffffff/#\ntopic readwrite #\n" >/tmp/smoke.acl; printf "listener 1883\nallow_anonymous true\nacl_file /tmp/smoke.acl\n" >/tmp/smoke.conf; exec mosquitto -c /tmp/smoke.conf' >/dev/null
  local recorder='default_config:
counter:
  fixture_changes:
    initial: 0
automation:
  - alias: Count regular power changes
    triggers:
      - trigger: state
        entity_id: sensor.gosungrow_fixture_power
    actions:
      - action: counter.increment
        target:
          entity_id: counter.fixture_changes'
  case "$scenario" in
    retained) recorder+=$'\nrecorder:\n  purge_keep_days: 2' ;;
    registry) recorder+=$'\nrecorder:\n  exclude:\n    event_types: [call_service]' ;;
  esac
  docker run -d --name "$core" --network "$fixture" -p 127.0.0.1::8123 \
    -e FIXTURE_CONFIG="$recorder" --entrypoint /bin/sh "$core_image" \
    -c 'echo "$FIXTURE_CONFIG" > /config/configuration.yaml; exec /init' >/dev/null

  HA_E2E_MQTT_CORE_URL="http://$(docker port "$core" 8123/tcp)" \
  HA_E2E_MQTT_BROKER_ADDR="$(docker port "$broker" 1883/tcp)" \
  HA_E2E_MQTT_CASE="$scenario" \
    go test ./cmd -run '^TestRuntimeSelectHomeAssistant$' -count=1 -v -timeout 5m
  # The test reads the disposable database only after Recorder has committed.
  sleep 6
  docker exec "$core" sh -c 'test "$(cat /config/configuration.yaml)" = "$FIXTURE_CONFIG"'
  docker exec -i "$core" python - "$scenario" <<'PY'
import json
import sqlite3
import sys

scenario = sys.argv[1]
db = sqlite3.connect("file:/config/home-assistant_v2.db?mode=ro", uri=True)
prefix = "GoSungrow/live/v1/source-90f6e5f6d7d2/"
viewer = "0123456789abcdef0123456789abcdef"
events = db.execute("""
    SELECT t.event_type, d.shared_data FROM events e
    JOIN event_types t USING(event_type_id) JOIN event_data d USING(data_id)
    WHERE d.shared_data LIKE ? OR d.shared_data LIKE ? OR d.shared_data LIKE ?
    """, ("%GoSungrow/live/v1/%", "%"+viewer+"%", "%measured_at%")).fetchall()
expected = 0 if scenario in ("registry", "control") else 3
assert len(events) == expected, (len(events), expected)
for kind, raw in events:
    event = json.loads(raw)
    assert kind == "call_service"
    assert set(event) == {"domain", "service", "service_data"}, sorted(event)
    assert event["domain"] == "mqtt" and event["service"] == "publish"
    data = event["service_data"]
    assert set(data) == {"topic", "qos", "retain", "payload"}, sorted(data)
    assert data["topic"] == prefix+"demand" and data["retain"] is False
    assert type(data["qos"]) is int and data["qos"] == 0
    payload = json.loads(data["payload"])
    assert type(payload["schema"]) is int
    assert payload == {"schema": 1, "action": "active", "viewer": viewer}
for table, column in [("state_attributes","shared_attrs"), ("states_meta","entity_id"), ("statistics_meta","statistic_id")]:
    for marker in ("source-90f6e5f6d7d2", viewer, "measured_at"):
        assert not db.execute(f"SELECT 1 FROM {table} WHERE {column} LIKE ?", ("%"+marker+"%",)).fetchone(), table
history = db.execute("""
    SELECT m.entity_id, s.state FROM states s JOIN states_meta m USING(metadata_id)
    WHERE m.entity_id LIKE 'sensor.gosungrow%' ORDER BY s.state_id
    """).fetchall()
# Service availability varies with the pre-existing discovery and restart cases.
service_ids = {"sensor.gosungrow_service_gosungrow", "sensor.gosungrow_service_gosungrow_service"}
measurements = [(k, v) for k, v in history if k not in service_ids]
assert measurements == [("sensor.gosungrow_fixture_power", v) for v in ("1.2", "2.4")], measurements
changes = db.execute("""
    SELECT state FROM states JOIN states_meta USING(metadata_id)
    WHERE states_meta.entity_id='counter.fixture_changes' ORDER BY state_id DESC LIMIT 1
""").fetchone()
assert changes == ("2",), changes
for table in ("statistics", "statistics_short_term"):
    rows = db.execute(f"""
        SELECT m.statistic_id, s.mean FROM {table} s JOIN statistics_meta m ON m.id=s.metadata_id
        WHERE m.statistic_id LIKE 'sensor.gosungrow%'""")
    for entity, mean in rows:
        assert entity == "sensor.gosungrow_fixture_power" and 1.2 <= mean <= 2.4
print("Recorder checks passed", scenario, len(events))
PY
)

wait_all() {
  local pid status=0
  for pid in "$@"; do
    wait "$pid" || status=1
  done
  return "$status"
}

pids=()
for image in "$core_image" "$broker_image"; do
  (docker image inspect "$image" >/dev/null 2>&1 || docker pull "$image") &
  pids+=("$!")
done
wait_all "${pids[@]}"

pids=()
for scenario in fresh retained registry control; do
  run_case "$scenario" 2>&1 | sed "s/^/[$scenario] /" &
  pids+=("$!")
done
wait_all "${pids[@]}"
