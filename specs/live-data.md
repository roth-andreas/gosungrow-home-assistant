# Dashboard-only Sungrow live data

Status: Normative

Scope: Temporary enhanced energy flow presentation in demand-driven sessions

## Demand and scope

- **REQ-LIVE-001** — Only the managed enhanced energy flow card in an enabled dashboard served by `mqtt run` MAY request temporary Sungrow measurements. Apply REQ-CFG-007 and REQ-CLI-008. Startup, installation, REST discovery, summaries, native mode and background work alone MUST NOT initiate any live cloud operation.
- **REQ-LIVE-002** — The card MUST be connected, on the current dashboard view, at least partly visible in the viewport, in a visible document, with a registered unambiguous target and authorized channel. All conditions are required.
- **REQ-LIVE-003** — Unless paused under REQ-LIVE-057 through REQ-LIVE-060, the card MUST request immediately on entry into this state and every 30 seconds while eligible. On losing eligibility stop requests, detach listeners and clear the temporary display. Re-entry MUST request immediately unless paused under REQ-LIVE-057–060.
- **REQ-LIVE-004** — Without demand the normal pipeline MUST remain available with unchanged login, REST schedules, cache, discovery, publication, dashboard and recovery semantics. Live failures MUST NOT block startup, change LastRefresh or trigger a calendar transition.
- **REQ-LIVE-005** — Demand MUST be keyed by the existing REQ-SRC-001 mapping ID and resolved against current registered targets. Reject unknown, removed, ambiguous and mismatched mappings. Preserve opaque plant and device identities throughout.

## Viewers and expiry

- **REQ-LIVE-006** — Use one temporary random non-personal viewer ID per open browser context. Multiple cards for the same target in that context MUST share their demand while any is eligible.
- **REQ-LIVE-007** — Accept only valid non-retained active signals under REQ-LIVE-043–049. Each refresh MUST replace that viewer's deadline with receipt time plus 90 seconds using elapsed time. The browser cannot supply a deadline.
- **REQ-LIVE-008** — Expire viewers independently at their deadline. Concurrent viewers, page reloads and re-entry during a valid lease MUST reuse one subscription per target, including an in-flight setup.
- **REQ-LIVE-009** — On the last expiry stop cloud reception for the target, unsubscribe locally, discard temporary values and viewers, cancel setup, retries and renewals and close unused cloud connections. Server subscriptions MAY expire naturally. Do not send an unverified cancellation command.
- **REQ-LIVE-010** — On shutdown, disablement, target removal or session replacement cancel obsolete work and reject late results. On session replacement rebuild only for still valid demand. Process restart MUST require a new signal.

## Eligibility

- **REQ-LIVE-011** — Only uniquely discovered type 14 devices with usable plant ID, device key, serial, UUID and device code belonging to the target qualify. Missing or conflicting evidence MUST exclude only that target.
- **REQ-LIVE-012** — Reuse the active authenticated REST session, including its actual gateway, token and app key, for any of the six gateways in REQ-ADDON-013. Require no separate region setting or login. Never change gateway to obtain live support.
- **REQ-LIVE-013** — On first eligible demand check support, obtain point metadata, obtain broker configuration, ensure temporary activation under REQ-LIVE-062, then request the subscription under REQ-API-040–044. Recheck demand before each operation and after awaits. Use the same sequence, MQTT protocol, packet decoding and point mapping for all six gateways.
- **REQ-LIVE-014** — Require affirmative value 1 for both `is_support_live_data` and `is_support_second_level`. Numeric 1 and string "1" qualify. Log the two support flags and `second_level_switch` once per successful support response under REQ-XCUT-026 as 1, 0, missing (including null) or other. Only explicit numeric or string zero for `second_level_switch` triggers REQ-LIVE-062. Other values preserve normal setup. Ignore `is_support_second_switch_set`. Never alter equipment settings or switch off live data. Apply these checks independently of region.
- **REQ-LIVE-015** — A negative or missing required support flag or explicit access denial MUST leave the standard view intact. Suppress further attempts for that target until regular rediscovery or process restart and require demand then. A transport failure is not negative capability evidence. Neither the region nor a rejected broker address alone establishes negative device capability.

## Sungrow transport

- **REQ-LIVE-016** — Use only broker credentials and configuration obtained from the current authenticated session. Keep them in memory. Never reuse local HA broker credentials for Sungrow or vice versa. Bind the selected broker, credentials and public key to the session that returned them.
- **REQ-LIVE-017** — Select the first valid WSS URL from the current response. Check `mqtt_url` first, then `mqtt_url_list` in response order. Skip invalid candidates. If none qualifies, keep the standard view and report the reason under REQ-XCUT-026.

  - Require a valid DNS hostname that is a subdomain of `isolarcloud.com`, `isolarcloud.eu`, `isolarcloud.com.hk`, `isolarcloud.com.cn` or `isolarcloud.in`, the parent domains of the gateways in REQ-ADDON-013. Match case-insensitively at a DNS label boundary. The broker and active gateway MAY use different listed domains.
  - Use the returned decimal port in the range 1–65535. Default to 443 only when the port is omitted. Normalize an empty path or `/` to `/mqtt` and preserve `/mqtt`. Reject all other paths.
  - Reject userinfo, query strings, fragments, redirects and non-WSS transports. Apply REQ-LIVE-018 to the selected host before sending broker credentials.
- **REQ-LIVE-018** — Validate the TLS chain and hostname. Use MQTT 3.1.1 over WebSocket subprotocol `mqtt`, a unique client ID per connection and a clean session.
- **REQ-LIVE-019** — Use `mqtt_username` and `mqtt_password` from the configuration. Missing credentials, unusable public key or missing approved broker MUST prevent connection. Do not substitute account credentials. Use these credentials only with the broker selected under REQ-LIVE-017, including when regions share a broker.
- **REQ-LIVE-020** — Subscribe at QoS 0 only to the exact non-empty returned topic. Reject wildcard, NUL, shared or invalid MQTT topics. Verify subscription success before accepting traffic.
- **REQ-LIVE-021** — Never publish application data to Sungrow. Reject retained messages, unrelated topics, obsolete subscriptions and foreign device data.
- **REQ-LIVE-022** — Cloud connections MUST be independent of the HA MQTT client, its last will, identity, options and retained messages. Do not interrupt other targets when one fails.

## Subscription lifecycle

- **REQ-LIVE-023** — Request a new subscription using `is_renew=0`. Require outer success, inner code 1, a valid topic and a positive finite `subscribe_effective_minute`. No implicit unlimited or default lifetime.
- **REQ-LIVE-024** — Schedule renewal at 90% of the last confirmed duration from the corresponding request start using elapsed time. With ten minutes this is nine minutes. At most one subscription operation per target may be in flight.
- **REQ-LIVE-025** — Renew with `is_renew=1` only with valid demand and a signal at most 30 seconds old. If older, wait for a fresh signal. If the confirmed lease has expired, request a new subscription instead.
- **REQ-LIVE-026** — Only a successful response with valid duration and topic extends validity. A failed renewal MUST NOT extend the prior deadline. Continue valid reception until expiry or failure and use bounded recovery while demand remains.
- **REQ-LIVE-027** — For an unchanged topic retain the working connection. On change, subscribe to the new topic successfully before switching and removing the old one. Never apply the same measurement twice.
- **REQ-LIVE-028** — At expiry invalidate the old subscription and its cached display. No late result may revive expired demand or extend the session limit.
- **REQ-LIVE-029** — A successful API response or connection alone MUST NOT assert live status. Require an accepted current measurement.

## Message validation

- **REQ-LIVE-030** — Limit each MQTT payload to 2 MiB before decoding. Accept standard or URL-safe Base64 with or without valid trailing padding. Reject malformed or empty input.
- **REQ-LIVE-031** — Use the supplied `mqtt_rsa_public_key` for the legacy public RSA block operation, including the observed 512-bit format. Derive block width from the modulus. Require whole blocks and at most 128 blocks.
- **REQ-LIVE-032** — For each block require an integer below the modulus. Apply the public exponent modulo the modulus at full block width. Require PKCS#1 type 1 framing (00 01, at least eight FF bytes, 00, payload). Any failure rejects the entire message.
- **REQ-LIVE-033** — Concatenate unpadded bytes in order and require one complete UTF-8 JSON object. No partial or speculative decoding. This compatibility operation does not replace authenticated TLS.
- **REQ-LIVE-034** — Validate the topic-to-device binding and reported `psId`, `sn` and `dataList[].devCode`, `devType` against discovery. Use only uniquely matched device groups. Do not assign by position or numeric similarity.
- **REQ-LIVE-035** — Require a valid `msgTime` in YYYYMMDDhhmmss plant-local time, resolved using the plant time zone. Reject ambiguous times, inconsistent group times and future or expired readings.
- **REQ-LIVE-036** — Read `dataList[].data[]` entries by original `id` and `val` using REQ-DATA-030. Invalid individual readings MUST NOT suppress independent valid ones. Omit conflicting duplicate IDs.

## Temporary state

- **REQ-LIVE-037** — Keep only the latest valid target snapshot in memory. Compare measurement instants, not arrival order. Ignore duplicate and regressing timestamps. Equal values with a later time count as new data.
- **REQ-LIVE-038** — Do not fill gaps from earlier packets, another device, HA history or REST. Switch the entire diagram to standard when a newer decoded snapshot lacks any required input or proof. Clear the last live presentation immediately and retain measurement ordering.
- **REQ-LIVE-039** — Expire temporary values at 45 seconds without advancing measurement time or when the measurement itself is 45 seconds old, whichever occurs first. Replayed data MUST NOT reset freshness.
- **REQ-LIVE-040** — Only a fully validated, newer snapshot with the complete node set under REQ-DATA-031 qualifies. While it is fresh under REQ-LIVE-039 it stays displayed when regular sensor states arrive. Their Home Assistant time is the time of publication and does not prove a newer measurement.
- **REQ-LIVE-041** — On expiry immediately restore normal presentation and report stale while recovery is pending. Do not wait for the next HA state change.
- **REQ-LIVE-042** — Never write live values to persistent caches, HA states, statistics, historical series, dashboard configuration or discovery. Do not mutate the underlying HA state objects.

## Local dashboard channel

- **REQ-LIVE-043** — Use the existing authenticated HA connection for MQTT subscription and publishing through the configured local broker. No direct browser broker connection, additional public port, new credentials, implicit privilege elevation or cloud access from the browser. Require the current user's existing authorization for the target and operations. In v1 only HA administrators with both MQTT operations available may request live data. Ordinary users MUST retain the normal dashboard without a demand or error loop.
- **REQ-LIVE-044** — Use exactly `GoSungrow/live/v1/<mapping_id>/demand` from card to app and sibling topics `data` and `status` from app to card, QoS 0, non-retained, without discovery. Only authorized parties may access their target. A mapping ID or viewer ID is not a credential. Require a trusted local broker with topic ACLs restricting demand and responses to authorized participants. HA checks browser privileges. The app checks registered targets. Never infer per-plant authorization from a shared broker identity.
- **REQ-LIVE-045** — Demand is a JSON object with numeric `schema: 1`, `action: "active"` and non-empty temporary string `viewer`. Ignore malformed, unsupported and retained requests. Never accept device identifiers, endpoints or subscription destinations from demand.
- **REQ-LIVE-046** — Data is a JSON object with numeric `schema: 2` on the existing channel (configuration, demand and status stay at 1), ISO 8601 `measured_at`, `received_at` and `sent_at` including offset, and `metrics` keyed by canonical dashboard metric. Transfer only eligible finite numeric values in kW or percent for `battery_soc`. Require pv_power, grid_power, battery_power, battery_soc and load_power. Allow only the optional pv_to_load_power, pv_to_grid_power, pv_to_battery_power, battery_to_load_power, battery_to_grid_power, grid_to_load_power and grid_to_battery_power under REQ-DATA-031. battery_to_grid_power is display-only and has no entity. Map wire `battery_soc` to policy `p13141` and card `battery_soc`. Omit absent values. Set `sent_at` from the app clock at every transmission, including repeats of an unchanged measurement.
- **REQ-LIVE-047** — Status is a JSON object with numeric `schema: 1` and `status` from REQ-CARD-023. Send current status on demand and transitions. During the mandatory pause report `standard` with `paused_until` (ISO 8601 with offset) so every viewer observes the same restart deadline. The card applies local source restrictions before deciding whether to display the whole live diagram. Share only fresh data with active viewers, including on join. Never send credentials, cloud topics, raw packets or personal identifiers.
- **REQ-LIVE-048** — The card MUST subscribe to scoped responses before requesting data, ignore unsupported, stale, malformed, retained and wrong-target responses and recompute presentation eligibility locally. Losing the channel clears temporary display and stops heartbeats until eligible again.
- **REQ-LIVE-064** — The card MUST determine measurement age without comparing browser and app clocks. Age is `sent_at` minus `measured_at` plus the browser time elapsed since receipt. Accept data only when `measured_at` ≤ `received_at` ≤ `sent_at` and its age is below 45 seconds, and apply the same age to expiry under REQ-LIVE-039. A correction of the browser clock MUST NOT extend the lifetime of a measurement, and time during device sleep MUST count. Transfer time between app and browser is not included in the age.
- **REQ-LIVE-049** — Unavailable permissions or channel support MUST preserve the standard dashboard without requesting broader access. Verify the HA transport with ordinary users, broker access control and Recorder on develop. Recording a demand event within REQ-LIVE-061 MUST NOT prevent activation. If scoped access or history isolation beyond that exception cannot be achieved, keep the channel off and return for specification review.

## Recovery

- **REQ-LIVE-062** — Automatically check closed devices on eligible demand only, before initial subscription, never during renewal. Use REQ-API-040 plant checks. If fully open, continue. If pending, only observe. If closed and idle, allow one plant-wide temporary activation attempt per continuous demand session, shared across viewers and retained across retries and session replacement. No repeat switch on failure. Poll counts at two-second intervals for up to three minutes until fully open. Abort on cancellation, invalid evidence, timeout or denial, retaining standard readings and bounded activation diagnostics under REQ-XCUT-026. Respect REQ-LIVE-008–010 and REQ-LIVE-015. Never actively deactivate.
- **REQ-LIVE-063** — Once per continuous target demand, after initial lease acceptance start an optional HTTP snapshot alongside MQTT connection without blocking it. Warm start immediately. After local activation use the first plant ten-second boundary at or after the switch request plus three seconds, immediately if past. Try at most three times two seconds apart while awaiting live data. Stop on first eligible snapshot, valid MQTT data, cancellation, replacement or lease loss. Never restart on renewal or reconnect. Use the newest complete single-device observation in the response satisfying REQ-DATA-030–032 and REQ-LIVE-035–041, at most 15 seconds old at acceptance and no earlier than the switch request second if activated. Keep in memory only, use the existing live channel and freshness rules. MQTT continues independently, with priority over pending HTTP and no duplicate or regressing presentation. Snapshot failure MUST NOT change MQTT recovery, watchdog, regular history or configuration.
- **REQ-LIVE-050** — For transient setup, connection or subscription failures retry after sequential delays 15, 30, 60, 120, then 300 seconds repeatedly. Never retry without demand. REQ-LIVE-014–015 take precedence.
- **REQ-LIVE-051** — Reset retry delay only on a fresh accepted reading. Repeated viewer signals MUST NOT restart backoff or create additional retries.
- **REQ-LIVE-052** — Start the 45-second no-data watchdog when subscribed. On timeout, disconnect or invalidated subscription restore the regular display and recover with the same bounded schedule. A single invalid packet alone is not a disconnect.
- **REQ-LIVE-053** — Channel failures MUST NOT exit the runtime, restart the app, force login or rotate gateways. Preserve normal REST, Docker DNS, local MQTT, discovery and dashboard recovery.
- **REQ-LIVE-054** — Use only the existing session recovery authority for confirmed shared session invalidation. Do not start a parallel login loop. Discard session-bound material on replacement. When normal recovery replaces the session or changes the active gateway, apply REQ-LIVE-010 and repeat REQ-LIVE-013 with the new session only for still-valid demand.
- **REQ-LIVE-055** — Isolate retries, messages and shutdown by target. Cancel outstanding work on loss of demand. No stale callback may publish or start another operation.
- **REQ-LIVE-056** — Apply REQ-XCUT-026 to all live lifecycle diagnostics including validation and recovery failures.

## Continuous use limit

- **REQ-LIVE-057** — Limit each target to 30 minutes per continuous live session from the first accepted demand. Reconnects, additional viewers, reloads during the session and renewals MUST NOT reset this deadline.
- **REQ-LIVE-058** — At the limit stop live reception and renewal, clear temporary measurements, restore standard values and start a five-minute minimum pause. Suppress automatic restart by ongoing heartbeats.
- **REQ-LIVE-059** — During the pause the card MUST indicate the pause and disable restart. After the pause require a deliberate restart action or reopening the view. Merely returning from background or scrolling an already open view MUST NOT restart it.
- **REQ-LIVE-060** — During a forced pause and until deliberate re-entry, the app MUST ignore continuous demand from the expired viewing session. On deliberate restart or reopening after the pause use a fresh viewer identity. Maintain this coordination in memory only. GoSungrow MUST NOT persist viewer identifiers or restore demand or session state from recorded events. Only Home Assistant may record the temporary viewer ID under REQ-LIVE-061.

## Recorder exception for dashboard demand

- **REQ-LIVE-061** — Home Assistant Recorder MAY automatically store `call_service` events for the card's `mqtt.publish` demand requests, including the initial request and subsequent heartbeats. The exception covers only the local demand topic including its mapping ID, QoS 0 and retain false under REQ-LIVE-044, the three payload fields `schema`, `action` and temporary random `viewer` under REQ-LIVE-006 and REQ-LIVE-045, and event metadata added automatically by Home Assistant. Live measurements, status messages, raw cloud data, Sungrow credentials, tokens and keys MUST remain outside Recorder. REQ-LIVE-042 and REQ-HA-024 continue to apply. GoSungrow MUST NOT change Recorder settings or retention, or depend on event recording.

## Prohibited behavior

- Starting a cloud lease just because the feature is enabled or a managed dashboard exists.
- Using a viewer identifier as authorization, extending a session without fresh demand or silently restarting after the continuous-use limit.
- Routing temporary data into normal MQTT sensor topics, Recorder, discovery, configuration or dashboards for other targets.
- Sending broker credentials to a browser, changing device switches outside REQ-LIVE-062 or relying on a server cancellation operation.
