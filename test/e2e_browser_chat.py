"""Browser end-to-end chat suite (gate runtime-chat-validation, browser portion).

Builds the real browser host (go build ./cmd/meshbridge) unless --exe is given,
runs it on temporary profile/history databases with the Meshtastic and MeshCore
simulators, and drives the real UI in Chromium through the DOM. The API is read
only to assert final state.

  python test/e2e_browser_chat.py [--exe PATH] [--axe PATH/axe.min.js]
                                  [--evidence DIR] [--chromium PATH]

Requires Playwright for Python and a Chromium build (Playwright's bundled one
or --chromium / CHROMIUM). --axe (or AXE_CORE) must point to axe-core 4.14.1
(axe.min.js); it is not vendored. Simulators prove UI and service behaviour
only, not firmware, RF or native WebView2 behaviour.
"""
import argparse
import json
import re
import sys
import tempfile
import time
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from e2e.harness import (Host, add_radio, build_host, connect, disconnect, download_json, mc_send_channel,  # noqa: E402
                         mc_send_direct, mt_send, open_ui, queue_draft, redact, row, rows, select_radio, settle,
                         wait_alert, wait_synced)
from playwright.sync_api import expect, sync_playwright  # noqa: E402

AXE_VERSION = '4.14.1'
# Simulator nodes and labels: docs/DEVICE-SETTINGS.md ("Simulated Meshtastic radio") and docs/MESHCORE.md ("Simulator").
MT_LOCAL, MT_PEER, MT_CHATTY = '12345678', '87654321', '13572468'
MT_OFFLINE, MT_DISTANT, MT_UNKNOWN = '0badc0de', '0d15ea5e', '0000beef'
MT_ACKING = {int(MT_PEER, 16), int(MT_CHATTY, 16)}   # nodes that return a destination ACK
MT_SUBMITTED = 'submitted to transport'                # live label for a send with no routing reply
MT_DEST_ACK = 'acknowledged by destination'
MT_IMPLICIT = 'relayed (implicit acknowledgment; delivery unconfirmed)'
MT_MAX_RETX = 'routing failed: MAX_RETRANSMIT'
MC_PEER = '22' * 32           # simulator "Demo peer" contact key
MC_NO_ACK, MC_LATE, MC_DUP, MC_DM = 'a1' * 32, 'a2' * 32, 'a3' * 32, 'a4' * 32
MC_UNKNOWN = 'ab' * 32        # well-formed key that is not a saved contact
MC_REPLY = 'Demo channel reply'
MC_ACKED, MC_TIMEOUT, MC_LATE_ACK = 'mesh acknowledged', 'ACK timeout; delivery unconfirmed', 'mesh acknowledged after ACK timeout'
TEST_CHANNEL_KEY = '00112233445566778899aabbccddeeff'  # synthetic test key for a simulator slot
MT_BCAST_HISTORY = MT_SUBMITTED  # docs/DEVICE-SETTINGS.md: history mirrors the driver status for a broadcast
# The two documented never-delivered labels of a broadcast (session / history). Which one history shows is
# checked exactly, once, by test_12; elsewhere a broadcast must show one of these two and nothing else.
MT_BCAST_LABELS = (MT_SUBMITTED, MT_BCAST_HISTORY)


def heard(text):
    """Chatty peer's channel reply to a Meshtastic channel post."""
    return 'Chatty peer heard: ' + text


def unsolicited(n):
    """Chatty peer's DM after every 4th text frame the simulator receives on one connection."""
    return f'Unsolicited #{n} from Chatty peer'
FORBIDDEN_KEYS = re.compile(r'psk|secret|passkey|password|passphrase|pin|private', re.IGNORECASE)
CTX = {}        # browser, exe, evidence
EVIDENCE = {'tests': {}, 'axe': {}, 'keyboard': {}}


def keys(value):
    """Every object key in a JSON document."""
    if isinstance(value, dict):
        for k, v in value.items():
            yield k
            yield from keys(v)
    elif isinstance(value, list):
        for v in value:
            yield from keys(v)


def texts(records):
    return sorted(r['text'] for r in records)


class ChatE2E(unittest.TestCase):
    def setUp(self):
        self.log = []
        self.tmp = tempfile.TemporaryDirectory(prefix='mb-e2e-')
        self.addCleanup(self.tmp.cleanup)
        self.data = Path(self.tmp.name)
        self.context = CTX['browser'].new_context(accept_downloads=True)
        self.addCleanup(self.context.close)
        self.pages, self.hosts = [], []
        self.addCleanup(self._stop_hosts)

    def _stop_hosts(self):
        for h in self.hosts:
            try:
                h.stop()
            except AssertionError as e:
                self.log.append('host stop failure: ' + str(e))
        EVIDENCE['tests'].setdefault(self.id(), {})['log'] = self.log
        EVIDENCE['tests'][self.id()]['dialogs'] = [d for p in self.pages for d in p.dialogs.seen]

    def host(self):
        h = Host(CTX['exe'], self.data, self.log).start()
        self.hosts.append(h)
        return h

    def page(self, host):
        p = open_ui(self.context, host)
        self.pages.append(p)
        return p

    def tearDown(self):
        errors = [e for p in self.pages for e in p.errors]
        self.assertEqual(errors, [], 'uncaught page errors')

    def assert_mt_frames(self, page, sent):
        """The Meshtastic simulator DMs "Unsolicited #n" after every 4th text frame it receives on a
        connection, so with `sent` sends exactly sent // 4 such DMs prove no extra frame reached it
        whenever sent % 4 == 3 (any extra frame would complete the next group of four)."""
        settle()
        for n in range(1, sent // 4 + 1):
            expect(row(page, unsolicited(n))).to_have_count(1)
        expect(row(page, unsolicited(sent // 4 + 1))).to_have_count(0)

    def assert_one(self, page, text, settle_first=True):
        """Exactly one history row with this body (after allowing duplicates to arrive)."""
        expect(row(page, text)).to_have_count(1, timeout=10000)
        if settle_first:
            settle()
            expect(row(page, text)).to_have_count(1)

    def assert_no_false_delivery(self, records):
        """Delivery is claimed only for an ACK the simulator really sent, by the node that sent it."""
        for r in records:
            s, proto = r['status'], r['target']['protocol']
            self.assertNotRegex(s, r'(?<!un)delivered|delivery confirmed', r)
            if 'acknowledg' not in s:
                continue
            self.assertTrue(r['outgoing'], r)
            if proto == 'meshcore':
                self.assertEqual(r['channel'], None, r)  # channel sends are never acknowledged
                self.assertIn(s, (MC_ACKED, MC_LATE_ACK), r)
                self.assertNotEqual(r['peer'], MC_NO_ACK, r)
            elif s == MT_IMPLICIT:
                self.assertEqual(r['to'], int(MT_DISTANT, 16), r)  # relay heard: never shown as delivered
            else:
                self.assertEqual(s, MT_DEST_ACK, r)
                self.assertIn(r['to'], MT_ACKING, r)  # only a node that acknowledges

    # 1 ------------------------------------------------------------------
    def test_01_multi_radio_isolation(self):
        """Meshtastic x2 and MeshCore at once; traffic never crosses radios."""
        h = self.host()
        page = self.page(h)
        for rid, proto in (('mt', 'meshtastic'), ('mt2', 'meshtastic'), ('mc', 'meshcore')):
            add_radio(page, rid)
            connect(page, proto)
        for rid in ('mt', 'mt2', 'mc'):
            expect(page.locator(f'#radio option[value="{rid}"]')).to_contain_text('connected')
        select_radio(page, 'mt')
        wait_synced(page, 'meshtastic')
        mt_send(page, 'iso-mt')
        self.assert_one(page, 'Echo: iso-mt', settle_first=False)
        self.assert_one(page, heard('iso-mt'), settle_first=False)
        select_radio(page, 'mc')
        wait_synced(page, 'meshcore')
        mc_send_channel(page, 'iso-mc')
        self.assert_one(page, MC_REPLY)
        self.assert_one(page, 'iso-mc', settle_first=False)
        expect(page.locator('#coreMessages')).not_to_contain_text('iso-mt')
        expect(rows(page)).to_have_count(2)
        for rid in ('mt2', 'mt'):
            select_radio(page, rid)
            wait_synced(page, 'meshtastic')
            page.locator('#historyCurrent').uncheck()
            expect(page.locator('#messages')).not_to_contain_text('iso-mc')
            expect(page.locator('#historyRecords')).not_to_contain_text(MC_REPLY)
            page.locator('#historyCurrent').check()
        select_radio(page, 'mt2')
        page.locator('#historyCurrent').uncheck()
        expect(page.locator('#historyUnread')).to_contain_text('0 unread in this radio session · 0 records on page')
        expect(page.locator('#messages')).not_to_contain_text('iso-mt')
        select_radio(page, 'mt')
        expect(rows(page)).to_have_count(3)
        expect(page.locator('#historyUnread')).to_contain_text('2 unread in this radio session')
        expect(page.locator('#allUnread')).to_have_text('3 unread across all radio histories')
        # Final state.
        self.assertEqual(texts(h.history('mt')), sorted(['iso-mt', 'Echo: iso-mt', heard('iso-mt')]))
        self.assertEqual(h.history('mt2'), [])
        self.assertEqual(texts(h.history('mc')), [MC_REPLY, 'iso-mc'])
        self.assertEqual(h.get('state', 'mt2')['messages'], [])
        self.assertEqual(sorted(m['text'] for m in h.get('state', 'mt')['messages']),
                         sorted(['iso-mt', 'Echo: iso-mt', heard('iso-mt')]))
        mc = h.get('state', 'mc')['meshcore']
        self.assertEqual(sorted(m['text'] for m in mc['messages']), [MC_REPLY, 'iso-mc'])
        self.assertEqual(h.get('history/unread')['byRadio'], {'mt': 2, 'mc': 1})

    # 2 ------------------------------------------------------------------
    def test_02_meshtastic_delivery_labels(self):
        """Broadcast, destination ACK, implicit ACK and routing failure labels in the live view and
        history; incoming echoes and channel replies; exactly one frame per send."""
        h = self.host()
        page = self.page(h)
        connect(page, 'meshtastic')

        def sent(text, to, label):
            """The live view shows exactly one outgoing line for text, with this label."""
            line = f'Sent !{MT_LOCAL} → !{to} [{label}] ch 0: {text}'
            expect(page.locator('#messages > .record').filter(has_text=re.compile('^' + re.escape(line) + '$'))).to_have_count(1, timeout=10000)

        def meta(text, value):
            expect(row(page, text).locator('.history-meta')).to_contain_text(value, timeout=10000)

        # 1 broadcast: no ACK; Demo peer echoes as a DM, Chatty peer replies on the channel.
        mt_send(page, 'mt-bcast')
        sent('mt-bcast', 'ffffffff', MT_SUBMITTED)
        self.assert_one(page, 'Echo: mt-bcast', settle_first=False)
        self.assert_one(page, heard('mt-bcast'))
        expect(row(page, 'mt-bcast').locator('.history-meta')).to_have_text(
            re.compile(r' · Outgoing · channel:0 · (' + '|'.join(map(re.escape, MT_BCAST_LABELS)) + ')$'))
        meta('Echo: mt-bcast', f'Incoming · UNREAD · node:{MT_PEER} · from {MT_PEER} · received')
        meta(heard('mt-bcast'), f'Incoming · UNREAD · channel:0 · from {MT_CHATTY} · received')
        # 2, 3 destination ACK from Demo peer and Chatty peer, each followed by that node's echo.
        for text, node in (('mt-direct', MT_PEER), ('mt-chatty', MT_CHATTY)):
            mt_send(page, text, to='!' + node)
            sent(text, node, MT_DEST_ACK)
            meta(text, f'Outgoing · node:{node} · {MT_DEST_ACK}')
            self.assert_one(page, 'Echo: ' + text, settle_first=False)
            meta('Echo: ' + text, f'Incoming · UNREAD · node:{node} · from {node} · received')
        # 4 implicit ACK (relay heard): never delivered, no echo. 4th frame -> unsolicited DM #1.
        mt_send(page, 'mt-distant', to='!' + MT_DISTANT)
        sent('mt-distant', MT_DISTANT, MT_IMPLICIT)
        meta('mt-distant', f'Outgoing · node:{MT_DISTANT} · {MT_IMPLICIT}')
        self.assert_one(page, unsolicited(1), settle_first=False)
        meta(unsolicited(1), f'Incoming · UNREAD · node:{MT_CHATTY} · from {MT_CHATTY} · received')
        # 5, 6 routing failure for the offline node and an unknown ID.
        for text, node in (('mt-offline', MT_OFFLINE), ('mt-unknown', MT_UNKNOWN)):
            mt_send(page, text, to='!' + node)
            sent(text, node, MT_MAX_RETX)
            meta(text, f'Outgoing · node:{node} · {MT_MAX_RETX}')
        # 7 outbox direct message, explicit release, destination ACK.
        queue_draft(page, 'mt-outbox-direct', mode='direct', peer=MT_PEER)
        meta('mt-outbox-direct', 'queued')
        page.dialogs.next(True)
        row(page, 'mt-outbox-direct').get_by_role('button', name='Release to radio').click()
        self.assert_one(page, 'Echo: mt-outbox-direct', settle_first=False)
        sent('mt-outbox-direct', MT_PEER, MT_DEST_ACK)
        meta('mt-outbox-direct', f'Outgoing · node:{MT_PEER} · {MT_DEST_ACK}')
        self.assert_mt_frames(page, 7)  # 7 sends: unsolicited #1 only, no #2
        for text in ('mt-distant', 'mt-offline', 'mt-unknown'):
            expect(row(page, 'Echo: ' + text)).to_have_count(0)
        expect(page.locator('#historyUnread')).to_contain_text('6 unread in this radio session')
        # Failure paths: malformed node IDs are refused before anything is saved or sent.
        queue_draft(page, 'mt-bad-direct', mode='direct', peer='xyz')
        expect(page.locator('#historyError')).to_have_text('Invalid hexadecimal node ID')
        page.locator('#to').fill('zz')
        page.locator('#message').fill('mt-bad-live')
        page.locator('#chatSend').click()
        expect(page.locator('#error')).to_have_text('Invalid hexadecimal node ID')
        self.assert_mt_frames(page, 7)
        records = h.history('default')
        self.assertIn(next(r['status'] for r in records if r['text'] == 'mt-bcast'), MT_BCAST_LABELS)
        expected = {'mt-direct': MT_DEST_ACK, 'mt-chatty': MT_DEST_ACK,
                    'mt-distant': MT_IMPLICIT, 'mt-offline': MT_MAX_RETX, 'mt-unknown': MT_MAX_RETX,
                    'mt-outbox-direct': MT_DEST_ACK}
        incoming = ['Echo: mt-bcast', heard('mt-bcast'), 'Echo: mt-direct', 'Echo: mt-chatty', unsolicited(1),
                    'Echo: mt-outbox-direct']
        self.assertEqual({r['text']: r['status'] for r in records if r['outgoing'] and r['text'] != 'mt-bcast'}, expected)
        self.assertEqual(sorted(r['text'] for r in records if not r['outgoing']), sorted(incoming))
        self.assertEqual({r['status'] for r in records if not r['outgoing']}, {'received'})
        self.assertEqual(len(records), 1 + len(expected) + len(incoming))  # nothing duplicated in history
        self.assert_no_false_delivery(records)
        live = h.get('state')['messages']
        for t in ['mt-bcast', *expected]:
            self.assertEqual(sum(m['text'] == t and m['outgoing'] for m in live), 1, t)
        for t in incoming:
            self.assertEqual(sum(m['text'] == t for m in live), 1, t)
        self.assertEqual(h.get('history/unread')['byRadio'], {'default': 6})

    # 3 ------------------------------------------------------------------
    def test_03_meshcore_direct_channel_labels(self):
        """Channel (unconfirmed) and direct (ACK) labels, unknown and ambiguous contacts refused."""
        h = self.host()
        page = self.page(h)
        connect(page, 'meshcore')
        mc_send_channel(page, 'mc-chan')
        expect(page.locator('#coreMessages')).to_contain_text('Sent channel 0 [radio accepted; delivery unconfirmed] mc-chan')
        self.assert_one(page, MC_REPLY)
        expect(row(page, 'mc-chan').locator('.history-meta')).to_contain_text('Outgoing · channel:0 · radio accepted; delivery unconfirmed')
        expect(row(page, MC_REPLY).locator('.history-meta')).to_contain_text('Incoming · UNREAD · channel:0 · received')
        mc_send_direct(page, 'mc-direct')
        expect(row(page, 'mc-direct').locator('.history-meta')).to_contain_text(f'peer:{MC_PEER} · mesh acknowledged')
        expect(page.locator('#coreMessages')).to_contain_text(f'Sent {MC_PEER} [mesh acknowledged] mc-direct')
        queue_draft(page, 'mc-outbox-direct', mode='direct', peer=MC_PEER.upper())
        expect(row(page, 'mc-outbox-direct').locator('.history-meta')).to_contain_text('queued')
        page.dialogs.next(True)
        row(page, 'mc-outbox-direct').get_by_role('button', name='Release to radio').click()
        expect(row(page, 'mc-outbox-direct').locator('.history-meta')).to_contain_text('mesh acknowledged')
        # Unknown full key: saved, then refused at release; labelled failed, never delivered.
        queue_draft(page, 'mc-unknown', mode='direct', peer=MC_UNKNOWN)
        page.dialogs.next(True)
        row(page, 'mc-unknown').get_by_role('button', name='Release to radio').click()
        expect(row(page, 'mc-unknown').locator('.history-meta')).to_contain_text('send failed or uncertain; review before resending')
        wait_alert(page, 'unknown contact or ambiguous public-key prefix')
        # Ambiguous key prefix: refused, nothing saved.
        queue_draft(page, 'mc-prefix', mode='direct', peer=MC_PEER[:12])
        wait_alert(page, 'full contact key required')
        expect(row(page, 'mc-prefix')).to_have_count(0)
        settle()
        expect(row(page, MC_REPLY)).to_have_count(1)  # one channel frame sent, one reply
        records = h.history('default')
        self.assertEqual(texts(records), sorted(['mc-chan', MC_REPLY, 'mc-direct', 'mc-outbox-direct', 'mc-unknown']))
        self.assert_no_false_delivery(records)
        state = {r['text']: r['status'] for r in records}
        self.assertEqual(state['mc-chan'], 'radio accepted; delivery unconfirmed')
        self.assertEqual(state['mc-direct'], 'mesh acknowledged')
        self.assertEqual(state['mc-outbox-direct'], 'mesh acknowledged')
        self.assertEqual(state['mc-unknown'], 'send failed or uncertain; review before resending')
        core = h.get('state')['meshcore']
        self.assertEqual(core['acks'], {k: 0 for k in core['acks']}, 'no duplicate, unknown, late or timed-out ACKs')
        live = [m['text'] for m in core['messages'] if m['outgoing']]
        for t in ('mc-chan', 'mc-direct', 'mc-outbox-direct'):
            self.assertEqual(live.count(t), 1, t)
        self.assertNotIn('mc-prefix', live)

    # 4 ------------------------------------------------------------------
    def test_04_history_search_unread_delete_export(self):
        h = self.host()
        page = self.page(h)
        connect(page, 'meshtastic')
        for t in ('alpha one', 'beta two', 'alpha three'):
            mt_send(page, t)
            expect(row(page, 'Echo: ' + t)).to_have_count(1, timeout=10000)
            expect(row(page, heard(t))).to_have_count(1, timeout=10000)
        add_radio(page, 'mc')
        connect(page, 'meshcore')
        mc_send_channel(page, 'core one')
        self.assert_one(page, MC_REPLY)
        expect(page.locator('#allUnread')).to_have_text('7 unread across all radio histories')
        expect(page).to_have_title('(7) MeshBridge')
        expect(page.locator('#historyUnread')).to_contain_text('1 unread in this radio session')
        select_radio(page, 'default')
        expect(page.locator('#historyUnread')).to_have_text('6 unread in this radio session · 9 records on page')
        # Search by text and by delivery state; conversation filter.
        page.locator('#historySearch').fill('alpha')
        expect(rows(page)).to_have_count(6)  # 2 sent, 2 echoes, 2 channel replies
        page.locator('#historySearch').fill('received')
        expect(rows(page)).to_have_count(6)
        page.locator('#historySearch').fill('no-such-message')
        expect(rows(page)).to_have_count(0)
        page.locator('#historySearch').fill('')
        expect(rows(page)).to_have_count(9)
        page.locator('#historyConversation').select_option('channel:0')
        expect(rows(page)).to_have_count(6)  # 3 sent + 3 incoming channel replies; echoes are DMs
        expect(rows(page).filter(has_text='Incoming')).to_have_count(3)
        expect(page.locator('#historyRecords')).not_to_contain_text('Echo:')
        page.locator('#historyConversation').select_option(f'node:{MT_PEER}')
        expect(rows(page)).to_have_count(3)
        page.locator('#historyConversation').select_option('')
        expect(rows(page)).to_have_count(9)
        # Mark read affects this radio only.
        page.locator('#historyRead').click()
        expect(page.locator('#historyUnread')).to_contain_text('0 unread in this radio session')
        expect(page.locator('#allUnread')).to_have_text('1 unread across all radio histories')
        expect(page.locator('#historyRecords')).not_to_contain_text('UNREAD')
        # Delete with confirmation: dismiss keeps, accept removes.
        page.dialogs.next(False)
        row(page, 'beta two').get_by_role('button', name='Delete local record').click()
        settle(2)
        expect(row(page, 'beta two')).to_have_count(1)
        page.dialogs.next(True)
        row(page, 'beta two').get_by_role('button', name='Delete local record').click()
        expect(row(page, 'beta two')).to_have_count(0)
        expect(rows(page)).to_have_count(8)
        confirms = [m for kind, m, _ in page.dialogs.seen if kind == 'confirm']
        self.assertEqual(confirms, ['Delete this local record? This cannot retract a transmitted message.'] * 2)
        # Export: matches the displayed page, this radio only, nothing deleted, no secrets.
        name, exported = download_json(page, '#historyExport')
        self.assertEqual(name, 'meshbridge-history-default.json')
        shown = rows(page).locator('p').all_inner_texts()
        self.assertEqual([r['text'] for r in exported], shown)
        self.assertEqual({r['radio'] for r in exported}, {'default'})
        self.assertNotIn('beta two', [r['text'] for r in exported])
        self.assertFalse([k for k in keys(exported) if FORBIDDEN_KEYS.search(k)])
        # Reported-settings exports labelled "(redacted)" carry no secret fields.
        _, mt_report = download_json(page, '#mtReport')
        self.assertFalse([k for k in keys(mt_report) if FORBIDDEN_KEYS.search(k)], mt_report)
        self.assertIn('excludes secrets', mt_report['scope'])
        self.assertEqual([c['keyMode'] for c in mt_report['channels']], ['well-known shorthand'])
        select_radio(page, 'mc')
        wait_synced(page, 'meshcore')
        _, mc_report = download_json(page, '#coreReport')
        self.assertFalse([k for k in keys(mc_report) if FORBIDDEN_KEYS.search(k)], mc_report)
        self.assertNotIn('123456', json.dumps(mc_report))  # simulated BLE PIN
        self.assertNotIn('Public', json.dumps(mc_report))  # channel slot names/keys are not reported
        EVIDENCE['tests'].setdefault(self.id(), {})['exportKeys'] = sorted(set(keys(exported)))
        # Final state.
        self.assertNotIn('beta two', texts(h.history('default')))
        self.assertEqual(h.get('history/unread')['byRadio'], {'mc': 1})

    # 5 ------------------------------------------------------------------
    def test_05_offline_outbox_restart_manual_release(self):
        """Queue offline, restart the host, reconnect without auto-send, then release explicitly."""
        h1 = self.host()
        page = self.page(h1)
        page.locator('#protocol').select_option('meshtastic')
        page.locator('#profileName').fill('qa-mt')
        page.locator('#saveProfile').click()
        expect(page.locator('#profiles')).to_have_value('qa-mt')
        connect(page, 'meshtastic')
        mt_send(page, 'before-restart')
        self.assert_one(page, 'Echo: before-restart', settle_first=False)
        mt_send(page, 'to-delete')
        expect(row(page, 'Echo: to-delete')).to_have_count(1, timeout=10000)
        page.dialogs.next(True)
        row(page, 'to-delete').get_by_role('button', name='Delete local record').click()
        expect(row(page, 'to-delete')).to_have_count(0)
        disconnect(page)
        expect(page.locator('#chatSend')).to_be_disabled()
        queue_draft(page, 'offline-draft')
        expect(row(page, 'offline-draft').locator('.history-meta')).to_contain_text('channel:0 · queued')
        expect(row(page, 'offline-draft').get_by_role('button', name='Release to radio')).to_be_disabled()
        add_radio(page, 'mc')
        connect(page, 'meshcore')
        disconnect(page)
        expect(page.locator('#coreSend')).to_be_disabled()
        queue_draft(page, 'offline-core')
        expect(row(page, 'offline-core').locator('.history-meta')).to_contain_text('queued')
        page.close()
        h1.stop()
        # Restart on the same databases.
        h2 = self.host()
        page = self.page(h2)
        expect(page.locator('#profiles option', has_text='qa-mt')).to_have_count(1)
        page.locator('#profiles').select_option('qa-mt')
        expect(page.locator('#protocol')).to_have_value('meshtastic')
        expect(page.locator('#historyTarget')).to_contain_text('offline')
        for t in ('before-restart', 'Echo: before-restart', 'offline-draft'):
            expect(row(page, t)).to_have_count(1)
        expect(row(page, 'to-delete')).to_have_count(0)
        expect(row(page, 'Echo: to-delete')).to_have_count(1)
        release = row(page, 'offline-draft').get_by_role('button', name='Release to radio')
        expect(release).to_be_disabled()
        connect(page, 'meshtastic')
        settle(3)  # nothing is sent automatically on reconnect
        expect(row(page, 'offline-draft').locator('.history-meta')).to_contain_text('queued')
        expect(row(page, 'Echo: offline-draft')).to_have_count(0)
        expect(row(page, heard('offline-draft'))).to_have_count(0)
        expect(release).to_be_enabled()
        page.dialogs.next(False)
        release.click()
        settle(2)
        expect(row(page, 'offline-draft').locator('.history-meta')).to_contain_text('queued')
        expect(row(page, 'Echo: offline-draft')).to_have_count(0)
        page.dialogs.next(True)
        release.click()
        self.assert_one(page, 'Echo: offline-draft')
        self.assert_one(page, heard('offline-draft'), settle_first=False)
        expect(row(page, 'offline-draft').locator('.history-meta')).to_have_text(
            re.compile(r' · Outgoing · channel:0 · (' + '|'.join(map(re.escape, MT_BCAST_LABELS)) + ')$'))
        # Re-adding the session ID shows its history; still no automatic send.
        add_radio(page, 'mc')
        expect(row(page, 'offline-core').locator('.history-meta')).to_contain_text('queued')
        connect(page, 'meshcore')
        settle(3)
        expect(row(page, MC_REPLY)).to_have_count(0)
        expect(row(page, 'offline-core').locator('.history-meta')).to_contain_text('queued')
        page.dialogs.next(True)
        row(page, 'offline-core').get_by_role('button', name='Release to radio').click()
        self.assert_one(page, MC_REPLY)
        expect(row(page, 'offline-core').locator('.history-meta')).to_contain_text('radio accepted; delivery unconfirmed')
        confirms = [m for kind, m, _ in page.dialogs.seen if kind == 'confirm']
        self.assertEqual(len(confirms), 3)
        self.assertTrue(all(m.startswith('Transmit this queued message using the recorded radio?') for m in confirms))
        # Final state.
        self.assertEqual([p['name'] for p in h2.get('profiles')], ['qa-mt'])
        st = {r['text']: r['status'] for r in h2.history('default')}
        self.assertNotIn('to-delete', st)
        self.assertIn(st['offline-draft'], MT_BCAST_LABELS)
        self.assertEqual(sum(m['text'] == 'offline-draft' for m in h2.get('state')['messages']), 1)
        self.assertEqual({r['text']: r['status'] for r in h2.history('mc')}['offline-core'], 'radio accepted; delivery unconfirmed')

    # 6 ------------------------------------------------------------------
    def test_06_wrong_radio_and_stale_identity_refused(self):
        h = self.host()
        page = self.page(h)
        # A draft bound to a Meshtastic identity cannot be released after the radio becomes MeshCore.
        add_radio(page, 'alpha')
        connect(page, 'meshtastic')
        queue_draft(page, 'alpha-draft')
        expect(row(page, 'alpha-draft').get_by_role('button', name='Release to radio')).to_be_enabled()
        disconnect(page)
        connect(page, 'meshcore')
        expect(page.locator('#historyTarget')).to_contain_text('meshcore')
        expect(row(page, 'alpha-draft')).to_have_count(0)  # current-identity filter
        page.locator('#historyCurrent').uncheck()
        expect(row(page, 'alpha-draft').get_by_role('button', name='Release to radio')).to_be_disabled()
        page.locator('#historyCurrent').check()
        # Two radios with identical identity and fingerprint: a draft on one is not visible or releasable on the other.
        add_radio(page, 'twinA')
        connect(page, 'meshtastic')
        queue_draft(page, 'twin-draft')
        add_radio(page, 'twinB')
        connect(page, 'meshtastic')
        page.locator('#historyCurrent').uncheck()
        expect(page.locator('#historyUnread')).to_contain_text('0 records on page')
        page.locator('#historyCurrent').check()
        # Stale identity: a second tab changes the radio while this tab still shows the old target.
        add_radio(page, 'stale')
        connect(page, 'meshtastic')
        expect(page.locator('#historyTarget')).to_contain_text(f'meshtastic · {MT_LOCAL}')
        held = []
        page.route(lambda url: url.split('?')[0].endswith('/api/history'), lambda route: held.append(route))
        page.wait_for_timeout(2000)  # the next history poll is now held, freezing the rendered target
        other = self.page(h)
        select_radio(other, 'stale')
        disconnect(other)
        connect(other, 'meshcore')
        page.locator('#historyText').fill('stale-draft')
        page.locator('#queueMessage').click()
        wait_alert(page, 'radio identity changed; refresh')
        self.assertEqual([m for kind, m, _ in page.dialogs.seen if kind == 'alert'], ['radio identity changed; refresh'])
        page.unroute_all(behavior='ignoreErrors')
        for r in held:
            try:
                r.abort()
            except Exception:
                pass
        # Final state.
        self.assertEqual([r['status'] for r in h.history('alpha')], ['queued'])
        self.assertEqual(h.history('twinB'), [])
        self.assertEqual([r['status'] for r in h.history('twinA')], ['queued'])
        self.assertNotIn('stale-draft', texts(h.history('stale')))
        self.assertEqual(h.get('state', 'alpha')['meshcore']['messages'], [])

    # 7 ------------------------------------------------------------------
    def test_07_network_change_blocks_release_reconnect(self):
        """A MeshCore channel slot write changes the network proof; old drafts stay queued."""
        h = self.host()
        page = self.page(h)
        connect(page, 'meshcore')
        queue_draft(page, 'net-draft')
        release = row(page, 'net-draft').get_by_role('button', name='Release to radio')
        expect(release).to_be_enabled()
        before = h.get('history')['target']['network']
        page.locator('#settingsIndex').fill('1')
        page.locator('#readChannel').click()
        expect(page.locator('#writeChannel')).to_be_enabled(timeout=10000)
        page.locator('#settingsName').fill('qa-slot')
        page.locator('#settingsKey').fill(TEST_CHANNEL_KEY)
        page.dialogs.next(True)
        page.locator('#writeChannel').click()
        expect(page.locator('#settingsResult')).to_contain_text('Verified slot 1: qa-slot', timeout=10000)
        # The draft no longer matches the current identity: hidden by the filter, not releasable when shown.
        expect(row(page, 'net-draft')).to_have_count(0, timeout=10000)
        page.locator('#historyCurrent').uncheck()
        expect(release).to_be_disabled()
        settle()
        expect(release).to_be_disabled()
        expect(row(page, 'net-draft').locator('.history-meta')).to_contain_text('queued')
        expect(row(page, MC_REPLY)).to_have_count(0)
        changed = h.get('history')['target']['network']
        self.assertNotEqual(before, changed)
        self.assertNotIn(TEST_CHANNEL_KEY, page.content())
        # Reconnect: the simulator restarts with its original slots, so the recorded proof matches again.
        disconnect(page)
        expect(page.locator('#coreSend')).to_be_disabled()
        expect(release).to_be_disabled()
        connect(page, 'meshcore')
        settle(3)
        expect(row(page, 'net-draft').locator('.history-meta')).to_contain_text('queued')
        expect(row(page, MC_REPLY)).to_have_count(0)
        expect(release).to_be_enabled()
        page.dialogs.next(True)
        release.click()
        self.assert_one(page, MC_REPLY)
        self.assertEqual(h.get('history')['target']['network'], before)
        self.assertEqual({r['text']: r['status'] for r in h.history('default')}['net-draft'], 'radio accepted; delivery unconfirmed')
        EVIDENCE['tests'].setdefault(self.id(), {})['settingsResult'] = page.locator('#settingsResult').inner_text()

    # 8 ------------------------------------------------------------------
    def test_08_accessibility_axe(self):
        axe = Path(CTX['axe']).read_text(encoding='utf-8')
        h = self.host()
        page = self.page(h)
        found = {}

        def audit(view):
            if not page.evaluate('() => !!window.axe'):
                page.evaluate(axe)
            self.assertEqual(page.evaluate('() => axe.version'), AXE_VERSION)
            found[view] = page.evaluate('''() => axe.run(document).then(r => {
                const pick = list => list.map(v => ({id: v.id, impact: v.impact, tags: v.tags, nodes: v.nodes.length,
                                                     targets: v.nodes.slice(0, 8).map(n => n.target.join(' '))}));
                return {violations: pick(r.violations), incomplete: pick(r.incomplete), passes: r.passes.length};
            })''')

        audit('initial-disconnected')
        connect(page, 'meshtastic')
        mt_send(page, 'a11y-mt')
        expect(row(page, 'Echo: a11y-mt')).to_have_count(1, timeout=10000)
        queue_draft(page, 'a11y-draft')
        audit('meshtastic-chat-history-outbox')
        add_radio(page, 'mc')
        connect(page, 'meshcore')
        mc_send_channel(page, 'a11y-mc')
        expect(row(page, MC_REPLY)).to_have_count(1, timeout=10000)
        audit('meshcore-chat-history')
        EVIDENCE['axe'] = found
        blocking = [(view, v['id'], v['impact'], v['nodes'], v['targets']) for view, r in found.items()
                    for v in r['violations'] if v['impact'] in ('serious', 'critical')]
        self.assertEqual(blocking, [], 'serious/critical axe violations')

    # 9 ------------------------------------------------------------------
    def test_09_keyboard_only(self):
        h = self.host()
        page = self.page(h)
        stops = []

        def focused():
            return page.evaluate('''() => { const e = document.activeElement; if (!e || e === document.body) return null;
                const s = getComputedStyle(e); const label = e.labels && e.labels[0] ? e.labels[0].innerText.trim().split('\\n')[0] : '';
                return {tag: e.tagName.toLowerCase(), id: e.id, name: (e.getAttribute('aria-label') || label || e.innerText || '').trim().slice(0, 40),
                        focusVisible: e.matches(':focus-visible'), outline: s.outlineStyle + ' ' + s.outlineWidth, shadow: s.boxShadow}; }''')

        def tab_to(predicate, limit=120):
            for _ in range(limit):
                page.keyboard.press('Tab')
                f = focused()
                if f is None:
                    continue
                f['visible'] = f['focusVisible'] and (f['outline'].split()[0] not in ('none', 'hidden') and f['outline'].split()[1] != '0px' or f['shadow'] != 'none')
                stops.append(f)
                if predicate(f):
                    return f
            self.fail(f'focus target not reached; stops: {stops[-10:]}')

        page.locator('body').click(position={'x': 1, 'y': 1})
        tab_to(lambda f: f['id'] == 'protocol')
        page.keyboard.type('m')  # first option starting with "M": Meshtastic
        expect(page.locator('#protocol')).to_have_value('meshtastic')
        tab_to(lambda f: f['tag'] == 'button' and f['name'] == 'Connect')
        page.keyboard.press('Enter')
        wait_synced(page, 'meshtastic')
        tab_to(lambda f: f['id'] == 'message')
        page.keyboard.type('keyboard-only')
        page.keyboard.press('Enter')
        expect(row(page, 'Echo: keyboard-only')).to_have_count(1, timeout=10000)
        expect(page.locator('#messages')).to_contain_text('[submitted to transport] ch 0: keyboard-only')
        tab_to(lambda f: f['id'] == 'historyText')
        page.keyboard.type('keyboard-draft')
        page.keyboard.press('Enter')
        expect(row(page, 'keyboard-draft').locator('.history-meta')).to_contain_text('queued')
        for target in ('historySearch', 'historyRead', 'historyExport'):
            tab_to(lambda f, t=target: f['id'] == t)
        EVIDENCE['keyboard'] = {'stops': stops}
        invisible = [s for s in stops if not s['visible']]
        self.assertEqual(invisible, [], 'focused controls without a visible focus indicator')
        reached = {s['id'] for s in stops}
        for required in ('radio', 'protocol', 'message', 'historyText', 'historySearch', 'historyRead', 'historyExport'):
            self.assertIn(required, reached)
        status = {r['text']: r['status'] for r in h.history('default')}
        self.assertEqual(sorted(status), sorted(['Echo: keyboard-only', heard('keyboard-only'), 'keyboard-draft', 'keyboard-only']))
        self.assertIn(status['keyboard-only'], MT_BCAST_LABELS)
        self.assertEqual(status['keyboard-draft'], 'queued')

    # 10 -----------------------------------------------------------------
    def test_10_incoming_messages_and_unread(self):
        """Incoming Meshtastic channel posts and DMs and an incoming MeshCore DM update the per-radio
        and all-radio unread counts step by step; mark read clears one radio at a time."""
        h = self.host()
        page = self.page(h)
        connect(page, 'meshtastic')

        def unread(this_radio, total):
            expect(page.locator('#historyUnread')).to_contain_text(f'{this_radio} unread in this radio session', timeout=10000)
            expect(page.locator('#allUnread')).to_have_text(f'{total} unread across all radio histories', timeout=10000)

        unread(0, 0)
        for n, text in enumerate(('in-1', 'in-2', 'in-3'), start=1):
            mt_send(page, text)
            expect(row(page, heard(text)).locator('.history-meta')).to_contain_text(
                f'Incoming · UNREAD · channel:0 · from {MT_CHATTY} · received', timeout=10000)
            expect(row(page, 'Echo: ' + text).locator('.history-meta')).to_contain_text(
                f'Incoming · UNREAD · node:{MT_PEER} · from {MT_PEER} · received')
            unread(2 * n, 2 * n)
        expect(page.locator('#messages')).to_contain_text(f'Received !{MT_CHATTY} → !ffffffff [received] ch 0: {heard("in-1")}')
        mt_send(page, 'in-4', to='!' + MT_DISTANT)  # 4th frame: unsolicited DM, no echo
        expect(row(page, unsolicited(1)).locator('.history-meta')).to_contain_text(
            f'Incoming · UNREAD · node:{MT_CHATTY} · from {MT_CHATTY} · received', timeout=10000)
        expect(page.locator('#messages')).to_contain_text(f'Received !{MT_CHATTY} → !{MT_LOCAL} [received] ch 0: {unsolicited(1)}')
        unread(7, 7)
        self.assert_mt_frames(page, 4)
        page.locator('#historyConversation').select_option(f'node:{MT_CHATTY}')
        expect(rows(page)).to_have_count(1)
        page.locator('#historyConversation').select_option('')
        # MeshCore: a direct message to "Sim DM reply" is acknowledged, then the contact replies.
        add_radio(page, 'mc')
        connect(page, 'meshcore')
        unread(0, 7)
        mc_send_direct(page, 'mc-dm', contact_name='Sim DM reply')
        expect(row(page, 'mc-dm').locator('.history-meta')).to_contain_text(f'Outgoing · peer:{MC_DM} · {MC_ACKED}', timeout=10000)
        expect(row(page, 'Reply: mc-dm').locator('.history-meta')).to_contain_text(f'Incoming · UNREAD · peer:{MC_DM}', timeout=10000)
        expect(page.locator('#coreMessages')).to_contain_text(f'Received {MC_DM} [received] Reply: mc-dm')
        self.assert_one(page, 'Reply: mc-dm')
        unread(1, 8)
        expect(page).to_have_title('(8) MeshBridge')
        page.locator('#historyRead').click()
        unread(0, 7)
        select_radio(page, 'default')
        unread(7, 7)
        page.locator('#historyRead').click()
        unread(0, 0)
        expect(page).to_have_title('MeshBridge')
        # Final state.
        self.assertEqual(h.get('history/unread')['total'], 0)
        core = h.get('state', 'mc')['meshcore']
        self.assertEqual([m['text'] for m in core['messages'] if m['outgoing']], ['mc-dm'])
        self.assertEqual([m['text'] for m in core['messages'] if not m['outgoing']], ['Reply: mc-dm'])
        self.assertEqual(core['acks'], {k: 0 for k in core['acks']})
        mt = h.history('default')
        self.assertEqual(sorted(r['text'] for r in mt if r['outgoing']), ['in-1', 'in-2', 'in-3', 'in-4'])
        self.assertEqual(sorted(r['text'] for r in mt if not r['outgoing']),
                         sorted([f(t) for t in ('in-1', 'in-2', 'in-3') for f in (heard, lambda x: 'Echo: ' + x)] + [unsolicited(1)]))
        self.assert_no_false_delivery(mt + h.history('mc'))

    # 11 -----------------------------------------------------------------
    def test_11_meshcore_ack_outcomes(self):
        """ACK timeout, late ACK and duplicate ACK labels in the live view and history, with the ACK
        counters; one outgoing frame per send."""
        h = self.host()
        page = self.page(h)
        connect(page, 'meshcore')
        sends = (('ack-none', 'Sim no-ACK', MC_NO_ACK), ('ack-late', 'Sim late-ACK', MC_LATE),
                 ('ack-dup', 'Sim duplicate-ACK', MC_DUP), ('ack-normal', 'Demo peer', MC_PEER))
        for text, contact, _ in sends:
            mc_send_direct(page, text, contact_name=contact)
            expect(row(page, text)).to_have_count(1, timeout=10000)

        def live(text, key, label, timeout=5000):
            line = f'Sent {key} [{label}] {text}'
            expect(page.locator('#coreMessages > .record').filter(has_text=re.compile('^' + re.escape(line) + '$'))).to_have_count(1, timeout=timeout)

        live('ack-none', MC_NO_ACK, 'radio accepted; awaiting ACK')
        live('ack-dup', MC_DUP, MC_ACKED)
        live('ack-normal', MC_PEER, MC_ACKED)
        live('ack-none', MC_NO_ACK, MC_TIMEOUT, timeout=16000)
        live('ack-late', MC_LATE, MC_TIMEOUT, timeout=16000)  # the timeout is shown before the late ACK
        live('ack-late', MC_LATE, MC_LATE_ACK, timeout=20000)
        for text, _, key in sends:
            label = {'ack-none': MC_TIMEOUT, 'ack-late': MC_LATE_ACK}.get(text, MC_ACKED)
            expect(row(page, text).locator('.history-meta')).to_contain_text(f'Outgoing · peer:{key} · {label}', timeout=10000)
        settle(3)
        live('ack-none', MC_NO_ACK, MC_TIMEOUT)  # a timed-out message is never later credited
        live('ack-dup', MC_DUP, MC_ACKED)
        # Final state.
        core = h.get('state')['meshcore']
        self.assertEqual(core['acks'], {'early': 0, 'duplicate': 1, 'unknown': 0, 'late': 1, 'timedOut': 2,
                                        'ambiguous': 0, 'overflowed': 0})
        outgoing = [m['text'] for m in core['messages'] if m['outgoing']]
        self.assertEqual(sorted(outgoing), sorted(t for t, _, _ in sends))  # one record per send
        self.assertEqual([m for m in core['messages'] if not m['outgoing']], [])
        records = h.history('default')
        self.assertEqual({r['text']: r['status'] for r in records},
                         {'ack-none': MC_TIMEOUT, 'ack-late': MC_LATE_ACK, 'ack-dup': MC_ACKED, 'ack-normal': MC_ACKED})
        self.assert_no_false_delivery(records)

    # 12 -----------------------------------------------------------------
    def test_12_broadcast_history_label_matches_docs(self):
        """docs/DEVICE-SETTINGS.md: a broadcast is `submitted to transport` in both the session and
        history (the driver status reaches history before Store.Finish; the Finish label is only a
        fallback when no driver status exists). Exact match: never a delivery claim."""
        h = self.host()
        page = self.page(h)
        connect(page, 'meshtastic')
        mt_send(page, 'label-bcast')
        expect(page.locator('#messages')).to_contain_text(f'[{MT_SUBMITTED}] ch 0: label-bcast')
        self.assert_one(page, heard('label-bcast'), settle_first=False)
        self.assertEqual({r['text']: r['status'] for r in h.history('default')}['label-bcast'], MT_BCAST_HISTORY)


class Recorder(unittest.TextTestResult):
    def _record(self, test, outcome, detail=''):
        entry = EVIDENCE['tests'].setdefault(test.id(), {})
        entry.update(outcome=outcome, seconds=round(time.time() - self._started, 1), detail=redact(detail)[-4000:])

    def startTest(self, test):
        self._started = time.time()
        super().startTest(test)

    def addSuccess(self, test):
        super().addSuccess(test)
        self._record(test, 'PASS')

    def addFailure(self, test, err):
        super().addFailure(test, err)
        self._record(test, 'FAIL', self._exc_info_to_string(err, test))

    def addError(self, test, err):
        super().addError(test, err)
        self._record(test, 'ERROR', self._exc_info_to_string(err, test))

    def addSkip(self, test, reason):
        super().addSkip(test, reason)
        self._record(test, 'SKIP', reason)


def main():
    import os
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('--exe', help='prebuilt meshbridge executable (default: go build into a temp dir)')
    ap.add_argument('--axe', default=os.environ.get('AXE_CORE'), help=f'path to axe-core {AXE_VERSION} axe.min.js')
    ap.add_argument('--chromium', default=os.environ.get('CHROMIUM'), help='Chromium executable (default: Playwright bundled)')
    ap.add_argument('--evidence', help='directory for the JSON results file')
    ap.add_argument('tests', nargs='*', help='optional test method names')
    args = ap.parse_args()
    if not args.axe or not Path(args.axe).is_file():
        ap.error(f'--axe (or AXE_CORE) must name axe-core {AXE_VERSION} axe.min.js')
    with tempfile.TemporaryDirectory(prefix='mb-e2e-build-') as build:
        CTX['exe'] = args.exe or build_host(build)
        CTX['axe'] = args.axe
        version = __import__('subprocess').check_output([str(CTX['exe']), '-version'], text=True).strip()
        with sync_playwright() as pw:
            launch = {'executable_path': args.chromium} if args.chromium else {}
            CTX['browser'] = pw.chromium.launch(**launch)
            EVIDENCE['environment'] = {'hostVersion': version, 'chromium': CTX['browser'].version,
                                       'python': sys.version.split()[0], 'axe': AXE_VERSION}
            loader = unittest.TestLoader()
            suite = (unittest.TestSuite(ChatE2E(t) for t in args.tests) if args.tests
                     else loader.loadTestsFromTestCase(ChatE2E))
            result = unittest.TextTestRunner(verbosity=2, resultclass=Recorder).run(suite)
            CTX['browser'].close()
    print('\nScenario results:')
    for name, entry in EVIDENCE['tests'].items():
        print(f"  {entry.get('outcome', '?'):5} {entry.get('seconds', '')!s:>6}s  {name.rsplit('.', 1)[-1]}")
    for view, r in EVIDENCE['axe'].items():
        summary = lambda vs: ', '.join(f"{v['id']}({v['impact']})x{v['nodes']}" for v in vs) or 'none'  # noqa: E731
        print(f"  axe {view}: violations {summary(r['violations'])}; needs review {summary(r['incomplete'])}")
    if args.evidence:
        out = Path(args.evidence)
        out.mkdir(parents=True, exist_ok=True)
        (out / 'results.json').write_text(redact(json.dumps(EVIDENCE, indent=2, default=str)), encoding='utf-8')
    ok = result.wasSuccessful() and not result.skipped
    print('E2E browser chat suite:', 'PASS' if ok else 'FAIL')
    return 0 if ok else 1


if __name__ == '__main__':
    sys.exit(main())
