'use strict';
// The history view is independent of the live console and works when disconnected.
let historyData = null,
  historyBusy = false,
  historyEpoch = 0,
  historyBefore = 0,
  historyNext = 0,
  historyRadio = '',
  historyArrivals = null,
  unreadBusy = false,
  historyNotifyEnabled = false,
  historyAction = false;
function targetText(t) {
  return t?.identity
    ? `${t.protocol} · ${t.identity} · ${t.kind}${t.address ? ' / ' + t.address : ''}`
    : 'No verified identity';
}
function sameTarget(a, b) {
  return (
    a &&
    b &&
    a.protocol === b.protocol &&
    a.identity === b.identity &&
    a.kind === b.kind &&
    a.address === b.address &&
    !!a.network &&
    a.network === b.network
  );
}
function historyMode() {
  const direct = $('historyMode').value === 'direct',
    meshcore = historyData?.target?.protocol === 'meshcore';
  $('historyPeerLabel').hidden = !direct;
  $('historyChannelLabel').hidden = direct && meshcore;
  $('historyChannel').max = meshcore ? 255 : 7;
  $('historyText').maxLength = meshcore ? 133 : 200;
}
$('historyMode').onchange = () => {
  historyFormFail('');
  historyMode();
};
// A client-side validation error stays in #historyError (role=alert) until the user edits the composer or a send
// succeeds; successful history polls do not clear it.
let historyFormError = '';
function historyFormFail(m) {
  historyFormError = m;
  $('historyError').textContent = m;
}
$('historyCompose').oninput = () => historyFormFail('');
function historyFail(e) {
  $('historyError').textContent = e.message;
}
function renderHistory(d) {
  const t = d.target;
  $('historyTarget').textContent =
    targetText(t) +
    (t.network ? ' · network fingerprint recorded' : ' · network unverified') +
    (d.ready ? ' · connected and synchronized' : ' · offline / not synchronized');
  $('queueMessage').disabled = !t.identity || !t.network || historyAction;
  historyMode();
  $('historyUnread').textContent = `${d.unread} unread in this radio session · ${d.records.length} records on page`;
  const prev = $('historyConversation').value;
  $('historyConversation').replaceChildren(
    new Option('All conversations', ''),
    ...d.conversations.map((c) => new Option(c, c)),
  );
  if (d.conversations.includes(prev)) $('historyConversation').value = prev;
  $('historyRecords').replaceChildren(
    ...d.records.map((m) => {
      const row = document.createElement('div');
      row.className = 'record history-record ' + deliveryClass(m.status);
      const meta = document.createElement('div');
      meta.className = 'history-meta';
      meta.textContent = `${new Date(m.created).toLocaleString()} · ${m.outgoing ? 'Outgoing' : 'Incoming'}${m.unread ? ' · UNREAD' : ''} · ${m.conversation}${!m.outgoing && m.sender ? ' · from ' + m.sender : ''} · ${m.status}`;
      const scope = document.createElement('small');
      scope.textContent = targetText(m.target);
      const text = document.createElement('p');
      text.textContent = m.text;
      row.append(meta, scope, text);
      if (m.status === 'queued') {
        const send = document.createElement('button');
        send.textContent = 'Release to radio';
        send.disabled = historyAction || !d.ready || !sameTarget(t, m.target);
        send.onclick = () => {
          if (
            confirm('Transmit this queued message using the recorded radio? Verify its current channel settings first.')
          )
            historyDo('dispatch', { id: m.id });
        };
        row.append(send);
      }
      if (!['dispatching', 'submitting'].includes(m.status)) {
        const del = document.createElement('button');
        del.textContent = m.status === 'queued' ? 'Cancel draft' : 'Delete local record';
        del.disabled = historyAction;
        del.onclick = () => {
          if (confirm('Delete this local record? This cannot retract a transmitted message.'))
            historyDo('delete', { id: m.id });
        };
        row.append(del);
      }
      return row;
    }),
  );
  $('historyOlder').disabled = !d.next;
  $('historyLatest').disabled = !historyBefore;
}
async function pollHistory(force = false) {
  if (historyBusy || historyAction) return;
  if (historyRadio !== activeRadio) {
    historyRadio = activeRadio;
    historyBefore = 0;
    historyData = null;
    historyEpoch++;
    $('historyRecords').replaceChildren();
    $('queueMessage').disabled = true;
  }
  historyBusy = true;
  const radio = activeRadio,
    epoch = historyEpoch;
  try {
    const params = new URLSearchParams({
      q: $('historySearch').value,
      conversation: $('historyConversation').value,
      current: $('historyCurrent').checked ? '1' : '0',
      limit: '100',
    });
    if (historyBefore) params.set('before', historyBefore);
    const d = await api('history?' + params, undefined, radio);
    if (epoch !== historyEpoch || radio !== activeRadio || historyAction) return;
    historyData = d;
    historyNext = d.next;
    renderHistory(d);
    $('historyError').textContent = historyFormError;
  } catch (e) {
    historyFail(e);
    $('queueMessage').disabled = true;
  } finally {
    historyBusy = false;
  }
}
async function historyDo(action, body) {
  if (historyAction) return;
  historyAction = true;
  historyEpoch++;
  const radio = activeRadio;
  $('queueMessage').disabled = true;
  try {
    await api('history/' + action, body, radio);
    if (action === 'queue' && radio === activeRadio) {
      $('historyText').value = '';
      historyFormFail('');
    }
    historyBefore = 0;
    $('historyError').textContent = historyFormError;
  } catch (e) {
    historyFail(e);
    /* Do not immediately hide a send error on the next successful poll. */ alert(e.message);
  } finally {
    historyAction = false;
    await pollHistory(true);
  }
}
$('historyCompose').onsubmit = (e) => {
  e.preventDefault();
  if (!historyData || historyRadio !== activeRadio) return;
  const target = historyData.target,
    direct = $('historyMode').value === 'direct',
    channel = Number($('historyChannel').value),
    text = $('historyText').value;
  let to = 0,
    peer = '',
    ch = channel;
  if (target.protocol === 'meshtastic') {
    const raw = $('historyPeer')
      .value.trim()
      .replace(/^!|^0x/i, '');
    if (direct && !/^[0-9a-f]{1,8}$/i.test(raw)) {
      historyFormFail('Invalid hexadecimal node ID');
      return;
    }
    to = direct ? parseInt(raw, 16) : 0xffffffff;
  } else if (direct) {
    peer = $('historyPeer').value.trim();
    ch = null;
  }
  historyDo('queue', { target, to, peer, channel: ch, text });
};
function resetHistory() {
  historyEpoch++;
  historyBefore = 0;
  pollHistory(true);
}
$('historySearch').oninput = resetHistory;
$('historyConversation').onchange = resetHistory;
$('historyCurrent').onchange = resetHistory;
$('historyLatest').onclick = resetHistory;
$('historyOlder').onclick = () => {
  if (historyNext) {
    historyEpoch++;
    historyBefore = historyNext;
    pollHistory(true);
  }
};
$('historyRead').onclick = () => {
  if (historyData && historyRadio === activeRadio)
    historyDo('read', { ids: historyData.records.filter((r) => r.unread).map((r) => r.id) });
};
$('historyExport').onclick = () => {
  if (!historyData || historyRadio !== activeRadio) return;
  const a = document.createElement('a');
  a.href = URL.createObjectURL(new Blob([JSON.stringify(historyData.records, null, 2)], { type: 'application/json' }));
  a.download = 'meshbridge-history-' + activeRadio + '.json';
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
};
$('historyNotify').onclick = async () => {
  try {
    if (typeof Notification === 'undefined') throw Error('Browser notifications unavailable');
    if (historyNotifyEnabled) {
      historyNotifyEnabled = false;
      $('historyNotify').textContent = 'Enable browser notifications';
      return;
    }
    if ((await Notification.requestPermission()) !== 'granted') throw Error('Notification permission not granted');
    if (nativeEnabled) {
      await api('notifications', { enabled: false }, 'default');
      nativeEnabled = false;
      await nativeStatus();
    }
    historyArrivals = (await api('history/unread', undefined, 'default')).arrivals;
    historyNotifyEnabled = true;
    $('historyNotify').textContent = 'Disable browser notifications';
  } catch (e) {
    historyFail(e);
  }
};
setInterval(() => pollHistory(), 1500);
pollHistory();

async function pollUnread() {
  if (unreadBusy) return;
  unreadBusy = true;
  try {
    const d = await api('history/unread', undefined, 'default');
    const old = historyArrivals;
    historyArrivals = d.arrivals;
    document.title = `${d.total ? '(' + d.total + ') ' : ''}MeshBridge`;
    $('allUnread').textContent = `${d.total} unread across all radio histories`;
    if (
      historyNotifyEnabled &&
      old !== null &&
      d.arrivals > old &&
      typeof Notification !== 'undefined' &&
      Notification.permission === 'granted'
    ) {
      try {
        new Notification('MeshBridge', { body: `${d.arrivals - old} new mesh message(s). Open MeshBridge to view.` });
      } catch (e) {
        historyFail(e);
      }
    }
  } catch (e) {
    $('allUnread').textContent = 'Unread totals unavailable';
  } finally {
    unreadBusy = false;
  }
}
setInterval(pollUnread, 1500);
pollUnread();

let nativeEnabled = false,
  nativeBusy = false;
async function nativeStatus() {
  if (nativeBusy) return;
  nativeBusy = true;
  try {
    const d = await api('notifications', undefined, 'default');
    nativeEnabled = d.enabled;
    $('nativeNotify').textContent = nativeEnabled ? 'Disable native notifications' : 'Enable native notifications';
    $('nativeNotify').disabled = false;
    $('nativeNotifyStatus').textContent = d.lastError || '';
  } catch (e) {
    $('nativeNotify').disabled = true;
    $('nativeNotifyStatus').textContent = 'Native notifications unavailable';
  } finally {
    nativeBusy = false;
  }
}
$('nativeNotify').onclick = async () => {
  if (nativeBusy) return;
  nativeBusy = true;
  $('nativeNotify').disabled = true;
  try {
    if (!nativeEnabled && historyNotifyEnabled) {
      historyNotifyEnabled = false;
      $('historyNotify').textContent = 'Enable browser notifications';
    }
    await api('notifications', { enabled: !nativeEnabled }, 'default');
  } catch (e) {
    historyFail(e);
  } finally {
    nativeBusy = false;
    await nativeStatus();
  }
};
setInterval(nativeStatus, 2000);
nativeStatus();
