#!/usr/bin/env python3
"""Independent reference fixtures for MeshBridge's Meshtastic protocol layer.

Uses the official Python client (PyPI "meshtastic", which ships its own
generated *_pb2 modules) as an implementation independent of MeshBridge's Go
bindings. Run it inside a virtual environment outside the repository:

    python -m venv <scratch>/venv
    <scratch>/venv/Scripts/python -m pip install meshtastic==2.7.11
    <scratch>/venv/Scripts/python -I scripts/meshtastic_reference_fixtures.py generate \
        internal/protocol/meshtastic/testdata/reference_fixtures.json
    <scratch>/venv/Scripts/python -I scripts/meshtastic_reference_fixtures.py verify \
        internal/protocol/meshtastic/testdata/go_encoded.json

generate writes Python-encoded FromRadio/ToRadio messages (hex plus their
proto3 JSON mapping) for the Go tests to decode. verify decodes the bytes
MeshBridge's Go builders produce and checks them against messages built here.
All keys, passwords and locations are obvious test values.
"""

import json
import platform
import sys
from importlib import metadata

from google.protobuf import text_format, unknown_fields
from google.protobuf.json_format import MessageToDict
from meshtastic.protobuf import (
    admin_pb2,
    channel_pb2,
    config_pb2,
    device_ui_pb2,
    mesh_pb2,
    module_config_pb2,
    portnums_pb2,
    telemetry_pb2,
)

EXPECTED_MESHTASTIC = "2.7.11"
LOCAL = 0x12345678
PEER = 0x87654321
PASSKEY = bytes(range(1, 9))
TEST_PSK = bytes(range(16))
PORT_PAYLOADS = {
    portnums_pb2.ADMIN_APP: admin_pb2.AdminMessage,
    portnums_pb2.TELEMETRY_APP: telemetry_pb2.Telemetry,
    portnums_pb2.POSITION_APP: mesh_pb2.Position,
    portnums_pb2.ROUTING_APP: mesh_pb2.Routing,
    portnums_pb2.NODEINFO_APP: mesh_pb2.User,
}

C = config_pb2.Config
M = module_config_pb2.ModuleConfig


def test_config(variant):
    c = C()
    if variant == "device":
        c.device.CopyFrom(C.DeviceConfig(role=C.DeviceConfig.CLIENT_MUTE, rebroadcast_mode=C.DeviceConfig.LOCAL_ONLY,
                                         node_info_broadcast_secs=10800, double_tap_as_button_press=True,
                                         disable_triple_click=True, tzdef="UTC0", led_heartbeat_disabled=True,
                                         buzzer_mode=C.DeviceConfig.NOTIFICATIONS_ONLY))
    elif variant == "position":
        c.position.CopyFrom(C.PositionConfig(position_broadcast_secs=900, position_broadcast_smart_enabled=True,
                                             gps_update_interval=120, position_flags=3,
                                             broadcast_smart_minimum_distance=100,
                                             broadcast_smart_minimum_interval_secs=30,
                                             gps_mode=C.PositionConfig.ENABLED))
    elif variant == "power":
        c.power.CopyFrom(C.PowerConfig(on_battery_shutdown_after_secs=3600, adc_multiplier_override=2.5,
                                       wait_bluetooth_secs=60, min_wake_secs=10, powermon_enables=1 << 40))
    elif variant == "network":
        c.network.CopyFrom(C.NetworkConfig(wifi_enabled=True, wifi_ssid="test-ssid", wifi_psk="test-password",
                                           ntp_server="ntp.example.test", address_mode=C.NetworkConfig.STATIC,
                                           ipv4_config=C.NetworkConfig.IpV4Config(ip=0x0100000A, gateway=0x0101000A,
                                                                                  subnet=0x00FFFFFF, dns=0x0101000A),
                                           rsyslog_server="log.example.test:514", enabled_protocols=1))
    elif variant == "display":
        c.display.CopyFrom(C.DisplayConfig(screen_on_secs=60, auto_screen_carousel_secs=30, flip_screen=True,
                                           units=C.DisplayConfig.IMPERIAL, oled=C.DisplayConfig.OLED_SH1106,
                                           displaymode=C.DisplayConfig.TWOCOLOR, heading_bold=True,
                                           wake_on_tap_or_motion=True,
                                           compass_orientation=C.DisplayConfig.DEGREES_90, use_12h_clock=True,
                                           use_long_node_name=True, enable_message_bubbles=True))
    elif variant == "lora":
        c.lora.CopyFrom(C.LoRaConfig(use_preset=True, modem_preset=C.LoRaConfig.MEDIUM_FAST, region=C.LoRaConfig.US,
                                     hop_limit=3, tx_enabled=True, tx_power=20, channel_num=20,
                                     sx126x_rx_boosted_gain=True, ignore_incoming=[0x01020304],
                                     ignore_mqtt=True, config_ok_to_mqtt=True,
                                     fem_lna_mode=C.LoRaConfig.NOT_PRESENT))
    elif variant == "bluetooth":
        c.bluetooth.CopyFrom(C.BluetoothConfig(enabled=True, mode=C.BluetoothConfig.FIXED_PIN, fixed_pin=123456))
    elif variant == "security":
        c.security.CopyFrom(C.SecurityConfig(public_key=b"\x11" * 32, private_key=b"\x22" * 32,
                                             admin_key=[b"\x33" * 32], serial_enabled=True,
                                             debug_log_api_enabled=True))
    elif variant == "sessionkey":
        c.sessionkey.SetInParent()
    elif variant == "device_ui":
        c.device_ui.CopyFrom(device_ui_pb2.DeviceUIConfig(version=1, screen_brightness=200,
                                                                       screen_timeout=30, theme=1, language=2))
    return c


def test_module(variant):
    m = M()
    if variant == "mqtt":
        m.mqtt.CopyFrom(M.MQTTConfig(enabled=True, address="mqtt.example.test", username="test-user",
                                     password="test-password", encryption_enabled=True, tls_enabled=True,
                                     root="msh/TEST", map_reporting_enabled=True,
                                     map_report_settings=M.MapReportSettings(publish_interval_secs=3600,
                                                                             position_precision=14,
                                                                             should_report_location=True)))
    elif variant == "serial":
        m.serial.CopyFrom(M.SerialConfig(enabled=True, echo=True, baud=M.SerialConfig.BAUD_115200,
                                         mode=M.SerialConfig.TEXTMSG))
    elif variant == "external_notification":
        m.external_notification.CopyFrom(M.ExternalNotificationConfig(enabled=True, output_ms=1000,
                                                                      alert_message=True, alert_bell_buzzer=True,
                                                                      nag_timeout=60))
    elif variant == "store_forward":
        m.store_forward.CopyFrom(M.StoreForwardConfig(enabled=True, heartbeat=True, records=100,
                                                      history_return_max=25, history_return_window=7200))
    elif variant == "range_test":
        m.range_test.CopyFrom(M.RangeTestConfig(enabled=True, sender=60, save=True, clear_on_reboot=True))
    elif variant == "telemetry":
        m.telemetry.CopyFrom(M.TelemetryConfig(device_update_interval=1800, environment_update_interval=1800,
                                               environment_measurement_enabled=True,
                                               device_telemetry_enabled=True))
    elif variant == "canned_message":
        m.canned_message.CopyFrom(M.CannedMessageConfig(send_bell=True,
                                                        inputbroker_event_cw=M.CannedMessageConfig.UP))
    elif variant == "audio":
        m.audio.CopyFrom(M.AudioConfig(codec2_enabled=True, bitrate=M.AudioConfig.CODEC2_1600))
    elif variant == "remote_hardware":
        m.remote_hardware.CopyFrom(M.RemoteHardwareConfig(available_pins=[
            module_config_pb2.RemoteHardwarePin(gpio_pin=12, name="test-pin",
                                                type=module_config_pb2.DIGITAL_READ)]))
    elif variant == "neighbor_info":
        m.neighbor_info.CopyFrom(M.NeighborInfoConfig(enabled=True, update_interval=21600, transmit_over_lora=True))
    elif variant == "ambient_lighting":
        m.ambient_lighting.CopyFrom(M.AmbientLightingConfig(led_state=True, current=10, red=255, green=128, blue=1))
    elif variant == "detection_sensor":
        m.detection_sensor.CopyFrom(M.DetectionSensorConfig(enabled=True, minimum_broadcast_secs=60,
                                                            name="test-door",
                                                            detection_trigger_type=M.DetectionSensorConfig.RISING_EDGE))
    elif variant == "paxcounter":
        m.paxcounter.CopyFrom(M.PaxcounterConfig(enabled=True, paxcounter_update_interval=900,
                                                 wifi_threshold=-80, ble_threshold=-70))
    elif variant == "statusmessage":
        m.statusmessage.CopyFrom(M.StatusMessageConfig(node_status="test status"))
    elif variant == "traffic_management":
        m.traffic_management.CopyFrom(M.TrafficManagementConfig(enabled=True, rate_limit_window_secs=60))
    elif variant == "tak":
        m.tak.CopyFrom(M.TAKConfig(team=1, role=1))
    return m


def packet(port, payload, **kw):
    kw.setdefault("from", PEER)
    p = mesh_pb2.MeshPacket(**{k: v for k, v in kw.items() if k != "from"})
    setattr(p, "from", kw["from"])
    p.decoded.portnum = port
    p.decoded.payload = payload
    return p


def admin_reply(request_id, **admin):
    a = admin_pb2.AdminMessage(session_passkey=PASSKEY, **admin)
    p = packet(portnums_pb2.ADMIN_APP, a.SerializeToString(), to=LOCAL, **{"from": LOCAL})
    p.decoded.request_id = request_id
    return mesh_pb2.FromRadio(packet=p)


def admin_request(request_id, want_response, **admin):
    a = admin_pb2.AdminMessage(**admin)
    p = packet(portnums_pb2.ADMIN_APP, a.SerializeToString(), to=LOCAL, id=request_id, want_ack=True, **{"from": 0})
    p.decoded.want_response = want_response
    return mesh_pb2.ToRadio(packet=p)


def channel(index, role, psk, name):
    return channel_pb2.Channel(index=index, role=role, settings=channel_pb2.ChannelSettings(
        psk=psk, name=name, uplink_enabled=index == 1,
        module_settings=channel_pb2.ModuleSettings(position_precision=13)))


def reference_fixtures():
    f = {}
    f["from_radio_my_info"] = mesh_pb2.FromRadio(id=1, my_info=mesh_pb2.MyNodeInfo(
        my_node_num=LOCAL, reboot_count=3, min_app_version=30200, pio_env="heltec-v3", nodedb_count=2))
    f["from_radio_node_info"] = mesh_pb2.FromRadio(node_info=mesh_pb2.NodeInfo(
        num=PEER, snr=6.25, last_heard=1700000000, channel=0, hops_away=1, is_favorite=True,
        user=mesh_pb2.User(id="!87654321", long_name="Test Node", short_name="TST",
                           hw_model=mesh_pb2.HELTEC_V3, role=config_pb2.Config.DeviceConfig.CLIENT,
                           public_key=b"\x44" * 32),
        position=mesh_pb2.Position(latitude_i=10000000, longitude_i=20000000, altitude=100, time=1700000000),
        device_metrics=telemetry_pb2.DeviceMetrics(battery_level=80, voltage=4.25)))
    for v in config_pb2.Config.DESCRIPTOR.oneofs_by_name["payload_variant"].fields:
        f["from_radio_config_" + v.name] = mesh_pb2.FromRadio(config=test_config(v.name))
    for v in module_config_pb2.ModuleConfig.DESCRIPTOR.oneofs_by_name["payload_variant"].fields:
        f["from_radio_module_config_" + v.name] = mesh_pb2.FromRadio(moduleConfig=test_module(v.name))
    f["from_radio_channel_primary"] = mesh_pb2.FromRadio(channel=channel(0, channel_pb2.Channel.PRIMARY, b"\x01", ""))
    f["from_radio_channel_secondary"] = mesh_pb2.FromRadio(channel=channel(1, channel_pb2.Channel.SECONDARY, TEST_PSK, "Test"))
    f["from_radio_packet_text"] = mesh_pb2.FromRadio(packet=packet(
        portnums_pb2.TEXT_MESSAGE_APP, "Hello mesh ✓".encode(), to=0xFFFFFFFF, channel=1, id=0x0A0B0C0D,
        rx_snr=5.5, rx_rssi=-90, hop_limit=2, hop_start=3))
    f["from_radio_packet_position"] = mesh_pb2.FromRadio(packet=packet(
        portnums_pb2.POSITION_APP, mesh_pb2.Position(latitude_i=-10000000, longitude_i=30000000, altitude=5,
                                                      precision_bits=32).SerializeToString(), to=0xFFFFFFFF, id=7))
    f["from_radio_packet_telemetry"] = mesh_pb2.FromRadio(packet=packet(
        portnums_pb2.TELEMETRY_APP, telemetry_pb2.Telemetry(time=1700000100, device_metrics=telemetry_pb2.DeviceMetrics(
            battery_level=75, voltage=3.75, channel_utilization=12.5, air_util_tx=1.5,
            uptime_seconds=3600)).SerializeToString(), to=0xFFFFFFFF, id=8))
    ack = packet(portnums_pb2.ROUTING_APP, mesh_pb2.Routing(error_reason=mesh_pb2.Routing.NONE).SerializeToString(),
                 to=LOCAL, channel=0, id=9)
    ack.decoded.request_id = 0x11223344
    f["from_radio_packet_routing_ack"] = mesh_pb2.FromRadio(packet=ack)
    nak = packet(portnums_pb2.ROUTING_APP,
                 mesh_pb2.Routing(error_reason=mesh_pb2.Routing.ADMIN_BAD_SESSION_KEY).SerializeToString(),
                 to=LOCAL, id=10)
    nak.decoded.request_id = 0x11223345
    f["from_radio_packet_routing_nak"] = mesh_pb2.FromRadio(packet=nak)
    f["from_radio_admin_get_config_response"] = admin_reply(0x21, get_config_response=test_config("lora"))
    f["from_radio_admin_get_module_config_response"] = admin_reply(0x22, get_module_config_response=test_module("mqtt"))
    f["from_radio_admin_get_channel_response"] = admin_reply(0x23, get_channel_response=channel(
        1, channel_pb2.Channel.SECONDARY, TEST_PSK, "Test"))
    f["from_radio_admin_get_owner_response"] = admin_reply(0x24, get_owner_response=mesh_pb2.User(
        id="!12345678", long_name="Test Owner", short_name="TOWN", hw_model=mesh_pb2.HELTEC_V3,
        is_unmessagable=False))
    f["from_radio_config_complete"] = mesh_pb2.FromRadio(config_complete_id=42)
    f["from_radio_rebooted"] = mesh_pb2.FromRadio(rebooted=True)
    f["to_radio_want_config"] = mesh_pb2.ToRadio(want_config_id=42)
    f["to_radio_heartbeat"] = mesh_pb2.ToRadio(heartbeat=mesh_pb2.Heartbeat())
    text = packet(portnums_pb2.TEXT_MESSAGE_APP, b"Hi", to=0xFFFFFFFF, id=0x12345678, **{"from": 0})
    f["to_radio_text"] = mesh_pb2.ToRadio(packet=text)
    f["to_radio_admin_set_config_passkey"] = admin_request(
        0x11223344, False, session_passkey=PASSKEY,
        set_config=config_pb2.Config(display=config_pb2.Config.DisplayConfig(screen_on_secs=120, flip_screen=True)))
    f["to_radio_admin_get_config"] = admin_request(0x11223346, True, get_config_request=admin_pb2.AdminMessage.LORA_CONFIG)
    return f


def payload_message(msg):
    """Returns the decoded protobuf carried in MeshPacket.decoded.payload, if any."""
    if not msg.HasField("packet") or not msg.packet.HasField("decoded"):
        return None
    cls = PORT_PAYLOADS.get(msg.packet.decoded.portnum)
    if cls is None:
        return None
    inner = cls()
    inner.ParseFromString(msg.packet.decoded.payload)
    return inner


def has_unknown(m):
    """True if m or any nested message carries fields unknown to the Python schema."""
    if len(unknown_fields.UnknownFieldSet(m)):
        return True
    for fd, value in m.ListFields():
        if fd.message_type is None:
            continue
        values = value if fd.is_repeated else [value]
        if any(has_unknown(v) for v in values):
            return True
    return False


def to_dict(m):
    return MessageToDict(m, preserving_proto_field_name=True)


def versions():
    return {
        "meshtastic": metadata.version("meshtastic"),
        "protobuf": metadata.version("protobuf"),
        "python": platform.python_version(),
    }


def generate(path):
    v = versions()
    if v["meshtastic"] != EXPECTED_MESHTASTIC:
        sys.exit(f"meshtastic {v['meshtastic']} installed; fixtures are pinned to {EXPECTED_MESHTASTIC}")
    out = {"generator": "scripts/meshtastic_reference_fixtures.py", "versions": v,
           "protobufs_commit": "da60cee584c6dc1efbb4a3809b98666505179b85", "fixtures": []}
    for name, msg in reference_fixtures().items():
        entry = {"name": name, "type": msg.DESCRIPTOR.full_name, "hex": msg.SerializeToString().hex(),
                 "json": to_dict(msg)}
        inner = payload_message(msg)
        if inner is not None:
            entry["payload_type"] = inner.DESCRIPTOR.full_name
            entry["payload_json"] = to_dict(inner)
        out["fixtures"].append(entry)
    with open(path, "w", encoding="utf-8", newline="\n") as fh:
        json.dump(out, fh, indent=1, ensure_ascii=False, sort_keys=True)
        fh.write("\n")
    print(f"wrote {len(out['fixtures'])} fixtures with {v}")


def go_expectations():
    """Messages the Go builders must produce (see TestGoEncodedFixtures)."""
    psk_channel = channel_pb2.Channel(index=1, role=channel_pb2.Channel.SECONDARY,
                                      settings=channel_pb2.ChannelSettings(psk=TEST_PSK, name="Test"))
    e = {
        "go_want_config": mesh_pb2.ToRadio(want_config_id=42),
        "go_heartbeat": mesh_pb2.ToRadio(heartbeat=mesh_pb2.Heartbeat()),
        "go_text_broadcast": mesh_pb2.ToRadio(packet=packet(portnums_pb2.TEXT_MESSAGE_APP, b"Hi", to=0xFFFFFFFF,
                                                            id=0x12345678, **{"from": 0})),
        "go_text_direct": mesh_pb2.ToRadio(packet=packet(portnums_pb2.TEXT_MESSAGE_APP, "Grüße ✓".encode(),
                                                         to=PEER, id=0x01020304, channel=2, want_ack=True,
                                                         **{"from": 0})),
        "go_get_config_display": admin_request(0x101, True, get_config_request=admin_pb2.AdminMessage.DISPLAY_CONFIG),
        "go_get_module_config_mqtt": admin_request(0x102, True,
                                                   get_module_config_request=admin_pb2.AdminMessage.MQTT_CONFIG),
        "go_get_channel_1": admin_request(0x103, True, get_channel_request=2),
        "go_get_owner": admin_request(0x104, True, get_owner_request=True),
        "go_set_config_display_passkey": admin_request(0x105, False, session_passkey=PASSKEY, set_config=config_pb2.Config(
            display=config_pb2.Config.DisplayConfig(screen_on_secs=120, flip_screen=True))),
        "go_set_module_config_telemetry": admin_request(0x106, False, session_passkey=PASSKEY,
                                                        set_module_config=module_config_pb2.ModuleConfig(
                                                            telemetry=M.TelemetryConfig(device_update_interval=1800))),
        "go_set_channel_1": admin_request(0x107, False, session_passkey=PASSKEY, set_channel=psk_channel),
        "go_set_owner": admin_request(0x108, False, session_passkey=PASSKEY,
                                      set_owner=mesh_pb2.User(long_name="Test Node", short_name="TST")),
        "go_begin_edit": admin_request(0x109, False, session_passkey=PASSKEY, begin_edit_settings=True),
        "go_commit_edit": admin_request(0x10A, False, session_passkey=PASSKEY, commit_edit_settings=True),
    }
    return e


def split_payload(msg):
    """Separates an embedded payload so that byte order inside it is not compared."""
    inner = payload_message(msg)
    outer = type(msg)()
    outer.CopyFrom(msg)
    if inner is not None:
        outer.packet.decoded.payload = b""
    return outer, inner


def verify(path):
    print(f"versions: {versions()}")
    with open(path, encoding="utf-8") as fh:
        doc = json.load(fh)
    expected = go_expectations()
    seen, failures = set(), 0
    for fx in doc["fixtures"]:
        name = fx["name"]
        seen.add(name)
        cls = {"meshtastic.ToRadio": mesh_pb2.ToRadio, "meshtastic.FromRadio": mesh_pb2.FromRadio}[fx["type"]]
        got = cls()
        got.ParseFromString(bytes.fromhex(fx["hex"]))
        want = expected.get(name)
        ok = want is not None
        if ok:
            g_outer, g_inner = split_payload(got)
            w_outer, w_inner = split_payload(want)
            ok = g_outer == w_outer and g_inner == w_inner and not has_unknown(got) \
                and (g_inner is None or not has_unknown(g_inner))
        failures += not ok
        print(f"{'PASS' if ok else 'FAIL'} {name} ({len(fx['hex']) // 2} bytes)")
        print("  " + text_format.MessageToString(got, as_one_line=True))
        inner = payload_message(got)
        if inner is not None:
            print("  payload " + inner.DESCRIPTOR.full_name + ": " + text_format.MessageToString(inner, as_one_line=True))
    for name in sorted(set(expected) - seen):
        failures += 1
        print(f"FAIL {name} missing from {path}")
    print(f"{len(seen)} Go-encoded messages checked, {failures} failures")
    return 1 if failures else 0


if __name__ == "__main__":
    if len(sys.argv) != 3 or sys.argv[1] not in ("generate", "verify"):
        sys.exit(__doc__)
    if sys.argv[1] == "generate":
        generate(sys.argv[2])
    else:
        sys.exit(verify(sys.argv[2]))
