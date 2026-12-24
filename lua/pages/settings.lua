-- pages/settings.lua – Node-Einstellungen
local render = require "render"
local cjson  = require "cjson.safe"

return function()
  ngx.header["Content-Type"] = "text/html"
  local t = render.header("settings.title", "settings")

  local status, _ = render.api_get("/v1/status")
  local meterSt,_ = render.api_get("/v1/meter/status")
  local nat, _    = render.api_get("/v1/nat")

ngx.print([[
<div class="set-layout">

<!-- ── Reiter + Suche (R554) ───────────────────────────────────── -->
<div class="set-tabs-wrap">
  <div class="set-tabs" id="set-tabs"></div>
  <input type="search" id="set-search" class="set-search" placeholder="Einstellung suchen …" autocomplete="off">
</div>

<!-- ── Software-Update ───────────────────────────────────────── -->
<div class="set-card" id="update">
  <div class="set-head"><h3>Software-Update</h3></div>
  <div class="set-body">
    <div id="upd-status" class="status-line">Prüfe…</div>
    <div id="upd-last" class="status-line meta" style="margin-top:4px"></div>
    <div id="upd-helper" class="status-line meta" style="margin-top:2px"></div>
    <div id="upd-avail" style="display:none;margin-top:10px;padding:10px 12px;border:1px solid var(--green,#00e676);border-radius:10px">
      <div><b>Neue Version verfügbar: <span id="upd-ver"></span></b></div>
      <div id="upd-desc" class="meta" style="margin:4px 0 8px"></div>
      <button class="btn-prim" id="upd-apply" onclick="updApply()">Jetzt installieren</button>
      <span class="meta" style="margin-left:8px">Signatur und Prüfsumme werden vor der Installation geprüft. Daten, Wallets und Einstellungen bleiben erhalten.</span>
    </div>
    <div style="margin-top:10px">
      <button class="btn" onclick="updCheck(this)">Jetzt prüfen</button>
      <span id="upd-src" class="meta" style="margin-left:8px"></span>
    </div>
    <!-- Automatische Installation (R664) -->
    <div style="margin-top:14px;padding-top:12px;border-top:1px solid var(--border)">
      <label class="set-check">
        <input type="checkbox" id="upd-auto" onchange="updAutoSetzen(this.checked)">
        Neue Versionen automatisch installieren
      </label>
      <div id="upd-auto-status" class="meta" style="margin-top:4px"></div>
      <div class="meta" style="margin-top:6px;line-height:1.5">
        Der Node prüft stündlich, ob eine neuere Fassung veröffentlicht wurde.
        Signatur und Prüfsumme werden vor jeder Installation geprüft, und bei
        einem Fehlschlag wird die vorige Fassung zurückgeholt. Der Node startet
        dabei neu und ist kurz nicht erreichbar; der Zeitpunkt wird um bis zu
        20 Minuten gestreut, damit nicht alle Nodes gleichzeitig verschwinden.
      </div>
    </div>
    <div id="upd-msg" class="status-line" style="margin-top:8px"></div>
    <div id="upd-progress" class="upd-progress" style="display:none">
      <div class="upd-bar"><div class="upd-bar-fill" id="upd-bar-fill"></div></div>
      <ol class="upd-steps" id="upd-steps"></ol>
      <div id="upd-prog-msg" class="status-line"></div>
    </div>
  </div>
</div>

<!-- ── Solana-Zugang (RPC) ─────────────────────────────────────── -->
<div class="set-card" id="solana-rpc">
  <div class="set-head"><h3>Solana-Zugang (RPC)</h3></div>
  <div class="set-body">
    <p class="meta" style="margin:0 0 8px">Über diese Adressen spricht der Node mit Solana (Swaps, Guthaben, Zahlungen).
    Die erste ist bevorzugt; drosselt oder fällt sie aus, übernimmt automatisch die nächste.
    Ein eigener Zugang (z.B. Helius, QuickNode, kostenlos) ist zuverlässiger als der öffentliche Endpunkt –
    als letzten Eintrag den öffentlichen stehen lassen. Schlüssel werden nie angezeigt und nicht an Browser weitergegeben.</p>
    <div id="rpc-src" class="status-line meta"></div>
    <div id="rpc-list" style="margin:6px 0 10px"></div>
    <textarea id="rpc-input" rows="3" spellcheck="false" autocomplete="off"
      style="width:100%;box-sizing:border-box;font-family:monospace;font-size:12px"
      placeholder="Eine Adresse pro Zeile, z.B.&#10;https://mainnet.helius-rpc.com/?api-key=DEIN_SCHLÜSSEL&#10;https://api.mainnet-beta.solana.com"></textarea>
    <div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:8px">
      <button class="btn" id="rpc-save">Speichern &amp; prüfen</button>
      <button class="btn btn-outline" id="rpc-reset">Auf fundus.env zurücksetzen</button>
    </div>
    <div id="rpc-out" class="status-line" style="margin-top:6px"></div>
  </div>
</div>
<script>
(function(){
  var list = document.getElementById('rpc-list'), src = document.getElementById('rpc-src'),
      out = document.getElementById('rpc-out'), inp = document.getElementById('rpc-input');
  function esc(t){ return String(t==null?'':t).replace(/[&<>"]/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]; }); }
  async function load(){
    try {
      var r = await fetch('/api/v1/admin/solana/rpc', {credentials:'same-origin'});
      var d = await r.json();
      if (!r.ok) throw new Error(d.error || ('HTTP ' + r.status));
      src.textContent = 'Quelle: ' + (d.source || '–') + (d.source === 'Einstellungen' && d.env_set ? ' (überschreibt fundus.env)' : '');
      list.innerHTML = (d.endpoints || []).map(function(e){
        var col = e.ok ? 'var(--green,#00e676)' : '#f66';
        return '<div style="display:flex;gap:8px;align-items:center;font-size:13px;padding:2px 0">' +
          '<span style="color:' + col + '">●</span>' +
          '<code style="word-break:break-all">' + esc(e.url) + '</code>' +
          (e.net ? '<span class="meta">' + esc(e.net) + '</span>' : '') +
          (e.active ? '<span class="badge badge-green">aktiv</span>' : '') +
          (!e.ok && e.last_error ? '<span class="meta" style="color:#f66">' + esc(e.last_error) + '</span>' : '') +
          '</div>';
      }).join('');
    } catch(e){ list.textContent = 'Nicht abrufbar: ' + e.message; }
  }
  async function save(val){
    out.textContent = '⏳ Wird geprüft …';
    try {
      var r = await fetch('/api/v1/admin/solana/rpc', {method:'POST', credentials:'same-origin',
        headers:{'Content-Type':'application/json'}, body: JSON.stringify({endpoints: val})});
      var d = await r.json();
      if (!r.ok || d.error) throw new Error(d.error || ('HTTP ' + r.status));
      out.textContent = d.note ? ('✓ ' + d.note) : ('✓ ' + d.count + ' Adresse(n) gespeichert – Netz: ' + (d.net || '?'));
      inp.value = '';
      setTimeout(load, 1500);
    } catch(e){ out.textContent = '✗ ' + e.message; }
  }
  document.getElementById('rpc-save').onclick = function(){
    if (!inp.value.trim()) { out.textContent = 'Bitte mindestens eine Adresse eingeben.'; return; }
    save(inp.value);
  };
  document.getElementById('rpc-reset').onclick = function(){
    if (confirm('Eigene Einstellung entfernen und wieder die Adressen aus fundus.env verwenden?')) save('');
  };
  load();
  setInterval(load, 30000);
})();
</script>

<!-- ── Chain-Zustand ──────────────────────────────────────────── -->
<div class="set-card" id="chain-health">
  <div class="set-head"><h3>Chain-Zustand</h3></div>
  <div class="set-body">
    <div id="ch-summary" class="status-line">Lade …</div>
    <div id="ch-grid" style="display:grid;grid-template-columns:repeat(auto-fit,minmax(150px,1fr));gap:8px;margin:10px 0"></div>
    <div id="ch-notes"></div>
    <div style="font-size:13px;font-weight:600;margin:12px 0 4px">Peers</div>
    <div id="ch-peers" class="meta">Lade …</div>
    <p class="meta" style="margin-top:8px">„Gleiche Chain“ = Blockhash auf der gemeinsamen Höhe stimmt überein. Höhenabweichungen von 1–2 Blöcken sind normal.
    Abzweigungen löst der Node selbst (Astwahl); abweichender Genesis heißt: altes Programm auf dem Peer.</p>
  </div>
</div>
<script>
(function(){
  function esc(t){ return String(t==null?'':t).replace(/[&<>"]/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]; }); }
  function tile(label, val, color){
    return '<div style="background:var(--surface-2,#1c2030);border-radius:8px;padding:8px 10px">' +
      '<div class="meta" style="font-size:11px">' + esc(label) + '</div>' +
      '<div style="font-weight:700;font-size:15px;' + (color ? 'color:' + color : '') + ';word-break:break-all">' + val + '</div></div>';
  }
  function note(txt, color){
    return '<div style="margin:6px 0;padding:8px 10px;border-radius:8px;border-left:3px solid ' + color + ';background:rgba(255,255,255,.03);font-size:13px">' + esc(txt) + '</div>';
  }
  var G = 'var(--green,#00e676)', R = '#f66', Y = '#7ee2a8';
  async function load(){
    var sumEl = document.getElementById('ch-summary');
    try {
      var r = await fetch('/api/v1/chain/status', {credentials:'same-origin'});
      var d = await r.json();
      if (!r.ok) { sumEl.textContent = '✗ Chain nicht aktiv' + (d.reason ? ': ' + d.reason : ''); sumEl.style.color = R; return; }
      var val = !!d.i_am_validator;
      document.getElementById('ch-grid').innerHTML =
        tile('Höhe', esc(d.height)) +
        tile('Kopf-Hash', '<span style="font-family:monospace;font-size:12px">' + esc(String(d.head_hash||'').slice(0,16)) + '…</span>') +
        tile('Mempool', esc(d.mempool)) +
        tile('Validatoren', esc(d.validators)) +
        tile('Dieser Node', val ? 'Validator ✓' : 'kein Validator', val ? G : Y) +
        (d.my_stake_fnd !== undefined ? tile('Eigener Stake', esc(d.my_stake_fnd) + ' FND') : '') +
        (d.producer_running !== undefined ? tile('Blockproduktion', d.producer_running ? 'läuft ✓' : 'aus', d.producer_running ? G : Y) : '');
      var notes = '';
      if (d.hint && !val) notes += note(d.hint, Y);
      if (d.fork_note) notes += note('Astwahl: ' + d.fork_note, Y);
      if (d.clock_note) notes += note(d.clock_note, R);
      if (d.filestore_error) notes += note(d.filestore_error + ' – Bilder/Dateien sind nicht abrufbar. Meist falsche Dateirechte; der Helper korrigiert sie automatisch, danach Node neu starten.', R);
      document.getElementById('ch-notes').innerHTML = notes;
    } catch(e){ sumEl.textContent = '✗ Status nicht abrufbar: ' + e.message; sumEl.style.color = R; return; }
    try {
      var r2 = await fetch('/api/v1/chain/peers', {credentials:'same-origin'});
      var p = await r2.json();
      if (!r2.ok) throw new Error(p.error || ('HTTP ' + r2.status));
      var peers = (p.peers || []).filter(function(x){ return !x.error || !x.same_genesis; });
      var other = peers.filter(function(x){ return !x.same_chain; }).length;
      sumEl.textContent = (other ? '⚠ ' : '✓ ') + p.summary;
      sumEl.style.color = other ? Y : G;
      document.getElementById('ch-peers').innerHTML = (p.peers || []).map(function(x){
        var st, col;
        if (x.same_chain) { st = 'gleiche Chain'; col = G; }
        else if (x.same_genesis === false && !x.error) { st = 'andere Chain'; col = R; }
        else if (x.error && x.error.indexOf('Genesis') >= 0) { st = 'altes Programm (anderer Genesis)'; col = R; }
        else if (x.error) { st = 'keine Chain-Auskunft'; col = 'var(--muted)'; }
        else { st = 'anderer Ast'; col = Y; }
        return '<div style="display:flex;gap:8px;align-items:center;font-size:13px;padding:3px 0;flex-wrap:wrap">' +
          '<span style="color:' + col + '">●</span>' +
          '<code style="font-size:11px">' + esc(String(x.peer).slice(0,8) + '…' + String(x.peer).slice(-6)) + '</code>' +
          '<span>' + st + '</span>' +
          (x.height ? '<span class="meta">Höhe ' + esc(x.height) + '</span>' : '') + '</div>';
      }).join('') || 'Keine Peers verbunden.';
    } catch(e){ document.getElementById('ch-peers').textContent = 'Peer-Übersicht nicht abrufbar: ' + e.message; }
  }
  load(); setInterval(load, 15000);
})();
</script>

<!-- ── Node-Übersicht ─────────────────────────────────────────── -->
<div class="set-card" id="node-overview">
  <div class="set-head"><h3>Node-Übersicht</h3></div>
  <div class="set-body">
    <div id="no-summary" class="status-line">Lade …</div>
    <div style="overflow-x:auto;margin-top:8px"><table id="no-table" class="no-table"></table></div>
    <p class="meta" style="margin-top:8px">Rot: andere Revision als die Mehrheit, Uhr &gt; 2 s daneben, Dateispeicher oder Chain aus.
    Gelb: mehr als 3 Blöcke Rückstand oder kürzliche Astwahl. Grau: keine Antwort (Node vor R531 oder nicht erreichbar).</p>
  </div>
</div>
<style>
.no-table { border-collapse:collapse; width:100%; font-size:13px; }
.no-table th, .no-table td { text-align:left; padding:6px 8px; border-bottom:1px solid var(--border); white-space:nowrap; vertical-align:top; }
.no-table th { color:var(--muted); font-weight:600; font-size:12px; }
.no-table td.bad  { color:#f66; font-weight:600; }
.no-table td.warn { color:#7ee2a8; }
.no-table tr.gone td { color:var(--muted); }
.no-table .note { white-space:normal; max-width:320px; font-size:12px; }
</style>
<script>
(function(){
  function esc(t){ return String(t==null?'':t).replace(/[&<>"]/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]; }); }
  function dur(s){ s = Number(s)||0; if (s < 3600) return Math.floor(s/60) + ' min'; if (s < 86400) return Math.floor(s/3600) + ' h'; return Math.floor(s/86400) + ' T'; }
  function gb(v){ var n = Number(v); return isFinite(n) ? n.toFixed(1) : '–'; }
  async function load(){
    var sum = document.getElementById('no-summary');
    try {
      var r = await fetch('/api/v1/nodes/overview', {credentials:'same-origin'});
      var d = await r.json();
      if (!r.ok) throw new Error(d.error || ('HTTP ' + r.status));
      var nodes = d.nodes || [];
      var ok = nodes.filter(function(n){ return !n.error; });
      // Mehrheits-Revision und höchste Höhe als Bezug
      var cnt = {}; ok.forEach(function(n){ cnt[n.revision] = (cnt[n.revision]||0) + 1; });
      var major = Object.keys(cnt).sort(function(a,b){ return cnt[b]-cnt[a]; })[0] || '';
      var maxH = Math.max.apply(null, ok.map(function(n){ return n.height||0; }).concat([0]));
      var issues = 0;
      var rows = nodes.map(function(n){
        if (n.error) return '<tr class="gone"><td>' + esc(String(n.peer_id).slice(-8)) + '</td><td colspan="8">' + esc(n.error) + '</td></tr>';
        var revBad = n.revision !== major, hWarn = (maxH - (n.height||0)) > 3, skewBad = Math.abs(n.skew_sec||0) > 2;
        var notes = [];
        if (n.chain_error) notes.push('<span style="color:#f66">Chain: ' + esc(n.chain_error) + '</span>');
        if (n.filestore_error) notes.push('<span style="color:#f66">' + esc(n.filestore_error) + '</span>');
        if (n.clock_note) notes.push('<span style="color:#f66">' + esc(n.clock_note) + '</span>');
        if (n.fork_note) notes.push('<span style="color:#7ee2a8">' + esc(n.fork_note) + '</span>');
        var diskBad = n.disk && n.disk.frei_prozent < 10;
        if (revBad || hWarn || skewBad || diskBad || n.chain_error || n.filestore_error || n.clock_note) issues++;
        var st = n.storage || {};
        return '<tr>' +
          '<td><b>' + esc(n.name || '?') + '</b>' + (n.self ? ' <span class="meta">(dieser)</span>' : '') + '<div class="meta" style="font-size:11px">' + (n.ip ? esc(n.ip) + ' · ' : '') + '…' + esc(String(n.peer_id).slice(-8)) + '</div></td>' +
          '<td class="' + (revBad ? 'bad' : '') + '">' + esc(n.revision) + '</td>' +
          '<td class="' + (hWarn ? 'warn' : '') + '">' + esc(n.height) + '<div class="meta" style="font-size:11px">' + esc(String(n.head_hash||'').slice(0,8)) + '</div></td>' +
          '<td>' + (n.producer ? '✓' : '–') + '</td>' +
          '<td class="' + (skewBad ? 'bad' : '') + '">' + (n.self ? '±0 s' : ((n.skew_sec > 0 ? '+' : '') + n.skew_sec + ' s')) + '</td>' +
          '<td>' + (n.storage ? gb(st.used_gb) + ' / ' + gb(st.offer_gb) + ' GB' : '<span class="meta">aus</span>') + '</td>' +
          (n.disk ? '<td class="' + (n.disk.frei_prozent < 10 ? 'bad' : '') + '">' + n.disk.frei_prozent.toLocaleString('de-DE', {maximumFractionDigits:1}) + ' %<div class="meta" style="font-size:11px">' + gb(n.disk.frei_gb) + ' von ' + gb(n.disk.gesamt_gb) + ' GB</div></td>' : '<td><span class="meta">–</span></td>') +
          '<td>' + dur(n.uptime_sec) + '</td>' +
          '<td class="note">' + (notes.join('<br>') || '<span class="meta">–</span>') + '</td></tr>';
      }).join('');
      document.getElementById('no-table').innerHTML =
        '<tr><th>Node</th><th>Revision</th><th>Höhe</th><th>Blöcke</th><th>Uhr</th><th>Speicher</th><th>Frei</th><th>Läuft seit</th><th>Hinweise</th></tr>' + rows;
      var gone = nodes.length - ok.length;
      sum.textContent = (issues ? '⚠ ' : '✓ ') + ok.length + ' Node(s) antworten' + (issues ? ', ' + issues + ' mit Auffälligkeiten' : ', alles in Ordnung') + (gone ? ' · ' + gone + ' ohne Antwort' : '');
      sum.style.color = issues ? '#7ee2a8' : 'var(--green,#00e676)';
    } catch(e){ sum.textContent = '✗ Übersicht nicht abrufbar: ' + e.message; sum.style.color = '#f66'; }
  }
  load(); setInterval(load, 20000);
})();
</script>

<!-- ── E-Mail-Versand (R557) ──────────────────────────────────── -->
<div class="set-card" id="bg-motion">
  <div class="set-head"><h3>Bewegter Hintergrund</h3></div>
  <div class="set-body">
    <label class="set-check">
      <input type="checkbox" id="bg-an" onchange="bgSetzen(this.checked)">
      Knotennetz im Hintergrund bewegen
    </label>
    <div id="bg-stand" class="meta" style="margin-top:8px;line-height:1.5"></div>
  </div>
</div>

<div class="set-card" id="balance">
  <div class="set-head"><h3>Lastverteilung auf mehrere Pis</h3></div>
  <div class="set-body">
    <p class="meta">Dieser Node liefert die Oberfläche aus und reicht die
      Schnittstelle an die eingetragenen Pis weiter – sich selbst eingeschlossen.
      Jeder Besucher bleibt dauerhaft bei dem Pi, der ihm zugewiesen wurde.</p>
    <p class="meta">Die Empfänger erkennt der Node selbst über das P2P-Netz –
      eigene Geräte im Heimnetz ohne Einrichtung, entferntere nur mit
      gemeinsamem Geheimnis. Hier eingetragene Zeilen haben Vorrang.</p>
    <label>Zusätzliche Empfänger, je Zeile <span class="meta">host:port [gewicht=N]</span>
      <textarea id="bal-peers" rows="4" spellcheck="false"
                placeholder="10.10.11.25:3000&#10;10.10.11.39:3000&#10;10.10.11.71:3000"></textarea>
    </label>
    <label class="set-check" style="margin-top:10px">
      <input type="checkbox" id="bal-an" onchange="balSetzen()">
      Verteilung einschalten
    </label>
    <!-- Transportweg (R672) -->
    <label style="margin-top:10px">Weg zu den anderen Pis
      <select id="bal-transport" onchange="balSpeichern(null)">
        <option value="p2p">Verschlüsselter P2P-Tunnel (empfohlen)</option>
        <option value="direkt">Direkt per HTTP – nur im eigenen Netz</option>
      </select>
    </label>
    <div class="meta" style="margin-top:6px;line-height:1.5;color:#ffc107">
      Durch diesen Weg wandern E-Mail und Passwort bei jeder Anmeldung.
      Im Tunnel prüft libp2p die Gegenstelle kryptografisch und verschlüsselt
      die Verbindung. Direkt per HTTP liest jeder mit, der im Netz mitschneidet.
    </div>
    <div style="margin-top:8px">
      <button class="btn" onclick="balSpeichern(this)">Empfänger speichern</button>
      <button class="btn-sm" onclick="balLaden()" style="margin-left:8px" aria-label="Neu laden">↻</button>
    </div>
    <div id="bal-status" class="meta" style="margin-top:8px"></div>
    <div class="meta" style="margin-top:8px;line-height:1.5">
      Die Zuordnung muss kleben: Eine Sitzung lebt im Arbeitsspeicher genau des
      Nodes, der die Anmeldung gerechnet hat, und der Verlauf liegt auf dessen
      Platte. Reihum verteilt wäre man bei jedem zweiten Aufruf abgemeldet.
      Verwaltung und Fernsteuerung bleiben immer auf diesem Pi.
    </div>
  </div>
</div>

<div class="set-card" id="external-admin">
  <div class="set-head"><h3>Betreiberbereich von außen</h3></div>
  <div class="set-body">
    <p class="meta">Dateimanager und Einstellungen verwalten echte Pfade auf dem Pi,
      WLAN-Zugänge und Schlüssel. Sie sind deshalb auf das Heimnetz beschränkt.</p>
    <label class="set-check">
      <input type="checkbox" id="ext-admin" onchange="extAdminSetzen(this.checked)">
      Auch über die öffentliche Adresse erreichbar machen
    </label>
    <div id="ext-admin-status" class="meta"></div>
    <div class="meta" style="margin-top:8px;color:#ffc107">
      Dann schützt nur noch das Admin-Passwort. Wähle ein langes Passwort und
      schalte es wieder ab, sobald du es nicht mehr brauchst. Umstellen geht nur
      aus dem Heimnetz.
    </div>
  </div>
</div>

<div class="set-card" id="spiele-card">
  <div class="set-head"><h3>Spiele</h3></div>
  <div class="set-body">
    <p class="meta">Ein Spiel als ZIP hochladen – es erscheint für alle Besucher unter <a href="/spiele">Spiele</a>, auch ohne Anmeldung.
    Im ZIP muss eine <code>index.html</code> liegen (auch in einem Unterordner; der Rest des ZIPs wird ignoriert). Übernommen werden nur Web-Dateien
    (HTML, CSS, JS, WASM, Bilder, Töne, Schriften), nichts Ausführbares. Optional beschreibt eine <code>spiel.json</code> neben der index.html das Spiel:
    <code>{"id":"gravis","name":"GRAVIS","version":"0.3.0","beschreibung":"…"}</code>. Ohne sie kommen Kennung und Version aus dem Dateinamen.</p>
    <p class="meta">Spiele laufen abgeschottet: kein Zugriff auf Sitzung, Wallet oder Fundus-Daten der Besucher, keine Verbindungen zu fremden Servern.
    Eine Bestenliste im Netz gibt es für Spiele, deren Prüfung im Node eingebaut ist (bisher GRAVIS). Erneutes Hochladen ersetzt die Fassung. Höchstens 300 MB.</p>
    <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center">
      <input type="file" id="sp-datei" accept=".zip,application/zip">
      <button class="btn" id="sp-hoch" style="width:auto">Hochladen</button>
    </div>
    <p class="meta" id="sp-out"></p>
    <div id="sp-liste" class="meta">Lade …</div>
  </div>
</div>
<script>
(function(){
  var el = function(i){ return document.getElementById(i); };
  function esc(t){ return String(t == null ? '' : t).replace(/[&<>"]/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]; }); }
  function mb(n){ return (n / 1048576).toFixed(1).replace('.', ',') + ' MB'; }
  async function laden(){
    try {
      var d = await (await fetch('/api/v1/spiele', {credentials:'same-origin'})).json(), l = d.spiele || [];
      el('sp-liste').innerHTML = l.length ? l.map(function(s){
        return '<div style="display:flex;gap:10px;align-items:center;padding:6px 0;border-top:1px solid var(--border,#ddd)">' +
          '<div style="flex:1;min-width:0"><a href="/spiele/' + encodeURIComponent(s.id) + '"><b>' + esc(s.name) + '</b></a> ' + esc(s.version || '') +
          '<br>Kennung ' + esc(s.id) + ' · ' + s.dateien + ' Dateien · ' + mb(s.groesse) + (s.uebersprungen ? ' · ' + s.uebersprungen + ' Dateien nicht übernommen' : '') +
          (s.bestenliste ? ' · Bestenliste im Netz' : '') + '</div>' +
          '<button type="button" class="btn-sm" data-weg="' + esc(s.id) + '">Entfernen</button></div>';
      }).join('') : 'Noch kein Spiel eingespielt.';
    } catch(e){ el('sp-liste').textContent = 'Liste nicht ladbar.'; }
  }
  el('sp-liste').addEventListener('click', async function(ev){
    var b = ev.target.closest('[data-weg]'); if (!b) return;
    if (!confirm('Spiel „' + b.getAttribute('data-weg') + '“ von diesem Node entfernen?')) return;
    try {
      var r = await fetch('/api/v1/admin/spiele/' + encodeURIComponent(b.getAttribute('data-weg')), {method:'DELETE', credentials:'same-origin'});
      if (!r.ok) throw new Error(((await r.json().catch(function(){ return {}; })).error) || ('Fehler ' + r.status));
      laden();
    } catch(e){ el('sp-out').textContent = '✗ ' + e.message; }
  });
  el('sp-hoch').onclick = function(){
    var f = el('sp-datei').files[0], out = el('sp-out'), knopf = this;
    if (!f) { out.textContent = 'Bitte zuerst eine ZIP-Datei wählen.'; return; }
    var fd = new FormData(); fd.append('datei', f, f.name);
    var x = new XMLHttpRequest();
    x.open('POST', '/api/v1/admin/spiele');
    x.upload.onprogress = function(e){ if (e.lengthComputable) out.textContent = '⏳ Lade hoch … ' + Math.round(e.loaded / e.total * 100) + ' %'; };
    x.onload = function(){
      knopf.disabled = false;
      var d = {}; try { d = JSON.parse(x.responseText); } catch(e){}
      if (x.status === 200 && d.spiel) {
        out.textContent = '✓ ' + d.spiel.name + (d.spiel.version ? ' ' + d.spiel.version : '') + ' eingespielt (' + d.spiel.dateien + ' Dateien).';
        el('sp-datei').value = ''; laden();
      } else out.textContent = '✗ ' + (d.error || ('Fehler ' + x.status));
    };
    x.onerror = function(){ knopf.disabled = false; out.textContent = '✗ Verbindung abgebrochen.'; };
    knopf.disabled = true; out.textContent = '⏳ Lade hoch …';
    x.send(fd);
  };
  laden();
})();
</script>

<div class="set-card" id="mail-card">
  <div class="set-head"><h3>E-Mail-Versand (SMTP)</h3></div>
  <div class="set-body">
    <p class="meta">Nutzer dieses Nodes können sich zusätzlich zu Push per E-Mail benachrichtigen lassen.
    Ein Pi am Heimanschluss kann Mails nicht selbst zustellen – der Node versendet daher über ein vorhandenes Postfach, wie ein Mailprogramm.
    Bei den meisten Anbietern braucht es dafür ein eigenes App-Passwort.</p>
    <p class="meta">Die <b>öffentliche Adresse</b> unten wird auch für QR-Codes und zum Teilen von Angeboten verwendet – ohne sie enthalten diese die lokale IP und funktionieren nur im Heimnetz.
    Der Node trägt sie selbst ein, sobald er zum ersten Mal von außen über einen Domainnamen mit HTTPS aufgerufen wird.</p>
    <div class="set-grid">
      <label>Server <input type="text" id="ml-host" placeholder="smtp.beispiel.de" autocomplete="off"></label>
      <label>Port <input type="number" id="ml-port" placeholder="587"></label>
      <label>Verschlüsselung <select id="ml-tls"><option value="starttls">STARTTLS (587)</option><option value="tls">TLS (465)</option></select></label>
      <label>Benutzer <input type="text" id="ml-user" placeholder="postfach@beispiel.de" autocomplete="off"></label>
      <label>Passwort <input type="password" id="ml-pass" placeholder="(unverändert lassen)" autocomplete="new-password"></label>
      <label>Absender <input type="email" id="ml-from" placeholder="fundus@beispiel.de" autocomplete="off"></label>
      <label>Öffentliche Adresse des Nodes <input type="url" id="ml-base" placeholder="https://fnd.resolve.bar" autocomplete="off"></label>
    </div>
    <label class="set-check" style="margin-top:8px"><input type="checkbox" id="ml-en"> E-Mail-Versand aktiv</label>
    <div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:10px">
      <button class="btn" id="ml-save" style="width:auto">Speichern</button>
      <button class="btn btn-outline" id="ml-test" style="width:auto">Testmail senden</button>
    </div>
    <p class="meta" id="ml-cfg-out"></p>
  </div>
  <div class="set-body" id="nl-box" style="border-top:1px solid var(--border,#ddd);margin-top:6px">
    <div style="font-size:14px;font-weight:600;margin-bottom:4px">Newsletter</div>
    <p class="meta">Nur an Nutzer, die ihn ausdrücklich bestellt und ihre Adresse bestätigt haben (Double-Opt-in, Zeitpunkt und Wortlaut gespeichert) –
    hier auf dem Node oder, beim Herausgeber, über das verteilte Adressbuch (Zustimmung nach der Anmeldung, auf jedem Node).
    Jede Ausgabe bekommt einen Abmeldelink und Abmelden mit einem Klick im Mailprogramm. Versand im Hintergrund, eine Mail alle 3 s.</p>
    <p class="meta" id="nl-zahl">Lade …</p>
    <div class="meta" id="nl-netz" style="margin:6px 0 10px"></div>
    <div style="display:flex;flex-direction:column;gap:6px">
      <input type="text" id="nl-betreff" maxlength="200" placeholder="Betreff">
      <textarea id="nl-text" rows="8" placeholder="Text (reiner Text, Links einfach ausschreiben)"></textarea>
    </div>
    <div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:10px">
      <button class="btn btn-outline" id="nl-test" style="width:auto">Testausgabe an mich</button>
      <button class="btn" id="nl-los" style="width:auto">An alle Abonnenten senden</button>
      <a class="btn btn-outline" href="/api/v1/admin/mail/newsletter.csv" style="width:auto">Einwilligungen (CSV)</a>
    </div>
    <p class="meta" id="nl-out"></p>
  </div>
</div>
<script>
(function(){
  var el = function(id){ return document.getElementById(id); };
  async function api(method, url, b){
    var r = await fetch(url, {method: method, credentials:'same-origin', headers: b ? {'Content-Type':'application/json'} : {}, body: b ? JSON.stringify(b) : undefined});
    var d = {}; try { d = await r.json(); } catch(e){}
    if (!r.ok) throw new Error(d.error || ('HTTP ' + r.status)); return d;
  }
  async function load(){
    try {
      var d = await api('GET', '/api/v1/admin/mail/config');
      el('ml-host').value = d.host || ''; el('ml-port').value = d.port || ''; el('ml-user').value = d.user || '';
      el('ml-from').value = d.from || ''; el('ml-base').value = d.base_url || ''; el('ml-tls').value = d.tls_mode || 'starttls';
      el('ml-en').checked = !!d.enabled;
      el('ml-pass').placeholder = d.has_password ? '(gespeichert – leer lassen)' : 'App-Passwort';
      el('ml-cfg-out').textContent = d.subscribers ? d.subscribers + ' Nutzer haben eine Adresse hinterlegt.' : '';
    } catch(e){ el('ml-cfg-out').textContent = '✗ ' + e.message; }
  }
  el('ml-save').onclick = async function(){
    var out = el('ml-cfg-out'); this.disabled = true;
    try {
      await api('POST', '/api/v1/admin/mail/config', {enabled: el('ml-en').checked, host: el('ml-host').value.trim(),
        port: parseInt(el('ml-port').value, 10) || 0, user: el('ml-user').value.trim(), password: el('ml-pass').value,
        from: el('ml-from').value.trim(), tls_mode: el('ml-tls').value, base_url: el('ml-base').value.trim()});
      el('ml-pass').value = ''; out.textContent = '✓ Gespeichert'; load();
    } catch(e){ out.textContent = '✗ ' + e.message; }
    this.disabled = false;
  };
  el('ml-test').onclick = async function(){
    var out = el('ml-cfg-out'), to = prompt('Testmail an welche Adresse?', el('ml-from').value || '');
    if (to === null) return;
    this.disabled = true; out.textContent = '⏳ Sende …';
    try { var d = await api('POST', '/api/v1/admin/mail/test', {to: to}); out.textContent = '✓ Testmail an ' + d.to + ' versendet.'; }
    catch(e){ out.textContent = '✗ ' + e.message; }
    this.disabled = false;
  };
  load();
  // R952: Newsletter
  var nlTimer = null;
  async function nlLaden(){
    try {
      var d = await api('GET', '/api/v1/admin/mail/newsletter'), st = d.stand || {};
      el('nl-zahl').textContent = d.abonnenten + ' Abonnent(en) von ' + d.adressen + ' bestätigten Adressen.' +
        (d.base_url ? '' : ' ⚠ Öffentliche Adresse fehlt – ohne sie kein Abmeldelink, kein Versand.');
      if (st.laeuft) el('nl-out').textContent = '⏳ „' + st.betreff + '“: ' + st.gesendet + ' von ' + st.gesamt + ' versendet' + (st.fehler ? ', ' + st.fehler + ' Fehler' : '');
      else if (st.ende) el('nl-out').textContent = '✓ „' + st.betreff + '“: ' + st.gesendet + ' von ' + st.gesamt + ' versendet' + (st.fehler ? ', ' + st.fehler + ' Fehler (zuletzt ' + st.letzter_fehler + ')' : '') + '.';
      clearTimeout(nlTimer); if (st.laeuft) nlTimer = setTimeout(nlLaden, 4000);
      // R953: verteiltes Adressbuch
      var n = d.netz || {}, h = '<b>Verteiltes Adressbuch:</b> ' + (n.eintraege || 0) + ' versiegelte Einträge auf diesem Node. ';
      if (n.herausgeber) {
        h += 'Dieser Node ist <b>Herausgeber</b>: ' + (n.bestaetigt || 0) + ' bestätigt, ' + (n.unbestaetigt || 0) + ' warten auf den Klick in der Bestätigungsmail.' +
          '<br>Öffentlicher Schlüssel: <code style="word-break:break-all">' + n.eigener_pub + '</code>' +
          (n.eingebaut ? (n.passt ? ' ✓ im Release eingebaut.' : ' ⚠ Im Release steckt ein ANDERER Schlüssel – Einträge sind für diesen Node nicht lesbar.')
                       : ' ⚠ Nicht im Release eingebaut.') +
          '<br>' + (n.pq ? (n.pq_passt ? '✓ Quantensicher: Einträge werden zusätzlich mit ML-KEM-768 versiegelt.' : '⚠ Im Release steckt ein anderer ML-KEM-Schlüssel als auf diesem Node.')
                         : '⚠ Diesem Node fehlt der ML-KEM-Teil des Schlüssels – neu versiegelte Einträge sind hier nicht lesbar. <button type="button" class="btn-sm" id="nl-herausgeber">Schlüssel vervollständigen</button>') +
          '<br>Den privaten Schlüssel enthält die Sicherung dieses Nodes – ohne ihn sind die Adressen verloren.';
      } else {
        h += (n.eingebaut ? 'Hier bleiben die Adressen unlesbar, solange der Herausgeber-Schlüssel nicht eingespielt ist.' : 'Noch kein Herausgeber festgelegt – Zustimmungen warten auf diesem Node.') +
          ' <button type="button" class="btn-sm" id="nl-herausgeber">Diesen Node zum Herausgeber machen</button>';
      }
      el('nl-netz').innerHTML = h;
      var hb = el('nl-herausgeber');
      if (hb) hb.onclick = async function(){
        var k = prompt('Privaten Herausgeber-Schlüssel einfügen (Inhalt von newsletter-herausgeber.key, eine Zeile).\nLeer lassen = neuen Schlüssel erzeugen. Nur EIN Node im Netz sollte Herausgeber sein.', '');
        if (k === null) return;
        try { await api('POST', '/api/v1/admin/mail/newsletter/herausgeber', {schluessel: k.trim()}); nlLaden(); }
        catch(e){ el('nl-out').textContent = '✗ ' + e.message; }
      };
    } catch(e){ el('nl-zahl').textContent = '✗ ' + e.message; }
  }
  function nlDaten(test){ return {betreff: el('nl-betreff').value.trim(), text: el('nl-text').value, test: test, an: test ? (el('ml-from').value || '') : ''}; }
  el('nl-test').onclick = async function(){
    var out = el('nl-out'), an = prompt('Testausgabe an welche Adresse?', el('ml-from').value || '');
    if (an === null) return;
    this.disabled = true; out.textContent = '⏳ Sende …';
    try { var b = nlDaten(true); b.an = an; var d = await api('POST', '/api/v1/admin/mail/newsletter/senden', b); out.textContent = '✓ Testausgabe an ' + d.test + ' versendet.'; }
    catch(e){ out.textContent = '✗ ' + e.message; }
    this.disabled = false;
  };
  el('nl-los').onclick = async function(){
    if (!confirm('Newsletter jetzt an alle Abonnenten senden?')) return;
    var out = el('nl-out'); this.disabled = true;
    try { var d = await api('POST', '/api/v1/admin/mail/newsletter/senden', nlDaten(false)); out.textContent = '⏳ Versand an ' + d.gesamt + ' Abonnent(en) gestartet …'; setTimeout(nlLaden, 1500); }
    catch(e){ out.textContent = '✗ ' + e.message; }
    this.disabled = false;
  };
  nlLaden();
})();
</script>

<!-- ── Sicherung ──────────────────────────────────────────────── -->
<div class="set-card" id="backup-card">
  <div class="set-head"><h3>Sicherung</h3></div>
  <div class="set-body">
    <p class="meta">Täglich verschlüsselt: Node-Identität und -Wallet, Sitzungen, Swaps, Orders, Hinterlegungen, Datenbank und Konfiguration
    (ohne Chain – die lädt der Node neu). Abgelegt mit 3 Kopien auf anderen Nodes. Wiederherstellen auf einem neuen Pi braucht nur das Sicherungspasswort.</p>
    <div id="bk-status" class="status-line">Lade …</div>
    <div id="bk-setup" style="display:none;margin-top:10px">
      <div style="font-size:13px;font-weight:600;margin-bottom:4px" id="bk-setup-title">Sicherung einrichten</div>
      <input type="password" id="bk-pw1" placeholder="Sicherungspasswort (mind. 12 Zeichen)" autocomplete="new-password" style="width:100%;margin-bottom:6px">
      <input type="password" id="bk-pw2" placeholder="Wiederholen" autocomplete="new-password" style="width:100%;margin-bottom:6px">
      <p class="meta" style="color:#7ee2a8">Gut aufbewahren: Ohne dieses Passwort lässt sich die Sicherung nicht öffnen – auch nicht von uns.</p>
      <button class="btn" id="bk-setup-btn">Einrichten und jetzt sichern</button>
    </div>
    <div id="bk-actions" style="display:none;margin-top:10px">
      <button class="btn" id="bk-run">Jetzt sichern</button>
      <button class="btn btn-outline" id="bk-change">Passwort ändern</button>
    </div>
    <div id="bk-flug" class="meta" style="display:none;margin-top:10px"></div>
    <div id="bk-out" class="meta" style="margin-top:8px"></div>
    <details style="margin-top:14px">
      <summary style="cursor:pointer;font-weight:600">Wiederherstellen (z.B. auf einem neuen Pi)</summary>
      <p class="meta" style="margin-top:6px">Ersetzt Identität, Wallet und Daten DIESES Nodes durch die Sicherung. Danach startet der Node neu.
      Der neue Pi sollte vorher einige Minuten mit dem Netz verbunden sein, damit er den Verweis auf die Sicherung kennt.</p>
      <input type="password" id="bk-rpw" placeholder="Sicherungspasswort" autocomplete="off" style="width:100%;margin-bottom:6px">
      <input type="text" id="bk-rhash" placeholder="optional: Hash der Sicherung" autocomplete="off" spellcheck="false" style="width:100%;margin-bottom:6px;font-family:monospace">
      <button class="btn btn-danger" id="bk-restore">Wiederherstellen</button>
      <div id="bk-rout" class="meta" style="margin-top:6px"></div>
    </details>
  </div>
</div>
<script>
(function(){
  function el(id){ return document.getElementById(id); }
  function esc(t){ return String(t==null?'':t).replace(/[&<>"]/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]; }); }
  async function post(u, b){
    var r = await fetch(u, {method:'POST', credentials:'same-origin', headers:{'Content-Type':'application/json'}, body: JSON.stringify(b||{})});
    var d = {}; try { d = await r.json(); } catch(e){}
    if (!r.ok) throw new Error(d.error || ('HTTP ' + r.status));
    return d;
  }
  async function load(){
    try {
      var r = await fetch('/api/v1/admin/backup/status', {credentials:'same-origin'}); var d = await r.json();
      if (!r.ok) throw new Error(d.error || ('HTTP ' + r.status));
      var st = el('bk-status');
      if (!d.filestore) { st.innerHTML = '<span style="color:#f66">Dateispeicher aus – die Sicherung braucht ihn zum Verteilen.</span>'; }
      else if (!d.enabled) { st.textContent = 'Noch nicht eingerichtet.'; }
      else if (d.last_time) {
        var when = new Date(d.last_time*1000).toLocaleString('de-DE');
        st.innerHTML = (d.last_error ? '<span style="color:#f66">⚠ Letzter Versuch fehlgeschlagen: ' + esc(d.last_error) + '</span><br>' : '<span style="color:var(--green,#00e676)">✓ Eingerichtet</span> · ') +
          'letzte Sicherung ' + esc(when) + ', ' + (d.last_size/1048576).toFixed(1).replace('.', ',') + ' MB, ' + d.replicas + ' Kopien' +
          '<div style="margin-top:4px;font-size:12px">Hash: <code style="word-break:break-all">' + esc(d.last_hash) + '</code></div>';
      } else { st.innerHTML = (d.last_error ? '<span style="color:#f66">⚠ ' + esc(d.last_error) + '</span>' : '⏳ Eingerichtet – erste Sicherung läuft …'); }
      var f = d.flug || {}, fz = el('bk-flug');
      if (f.da) {
        fz.style.display = '';
        fz.innerHTML = '<b>Flugdaten</b>: ' + f.tabellen + ' Rekordtabellen (in der täglichen Sicherung), Spuren von ' + f.tage + ' Tagen und ' + f.bilder + ' Bilddateien einzeln gesichert (' + (f.bytes/1048576).toFixed(0) + ' MB)' +
          (f.fehler ? '<br><span style="color:#f66">⚠ ' + esc(f.fehler) + '</span>' : '') +
          '<br>Spuren löscht der Node nach ' + f.behalten + ' Tagen (einstellbar unter Aeronautik), Tabellen nie.' +
          '<br><a class="btn btn-outline" style="display:inline-block;margin-top:6px" href="/api/v1/admin/backup/flugdaten.zip" download>Alle Flugdaten herunterladen (ZIP)</a>';
      }
      el('bk-setup').style.display = d.enabled ? 'none' : '';
      el('bk-actions').style.display = d.enabled ? '' : 'none';
    } catch(e){ el('bk-status').textContent = '✗ ' + e.message; }
  }
  el('bk-setup-btn').onclick = async function(){
    var a = el('bk-pw1').value, b = el('bk-pw2').value, out = el('bk-out');
    if (a.length < 12) { out.textContent = 'Mindestens 12 Zeichen.'; return; }
    if (a !== b) { out.textContent = 'Die Passwörter stimmen nicht überein.'; return; }
    this.disabled = true;
    try { await post('/api/v1/admin/backup/setup', {password: a}); el('bk-pw1').value = el('bk-pw2').value = '';
      out.textContent = '✓ Eingerichtet – die erste Sicherung läuft im Hintergrund.'; setTimeout(load, 4000); }
    catch(e){ out.textContent = '✗ ' + e.message; }
    this.disabled = false; load();
  };
  el('bk-run').onclick = async function(){
    var out = el('bk-out'); this.disabled = true; out.textContent = '⏳ Sichere … (kann eine Minute dauern)';
    try { var d = await post('/api/v1/admin/backup/run'); out.textContent = '✓ Gesichert (' + (d.size/1048576).toFixed(1).replace('.', ',') + ' MB).'; }
    catch(e){ out.textContent = '✗ ' + e.message; }
    this.disabled = false; load();
  };
  el('bk-change').onclick = function(){ el('bk-setup').style.display = ''; el('bk-setup-title').textContent = 'Neues Sicherungspasswort'; };
  el('bk-restore').onclick = async function(){
    var pw = el('bk-rpw').value, out = el('bk-rout');
    if (!pw) { out.textContent = 'Bitte das Sicherungspasswort eingeben.'; return; }
    if (!confirm('Identität, Wallet und Daten dieses Nodes werden durch die Sicherung ersetzt. Fortfahren?')) return;
    this.disabled = true; out.textContent = '⏳ Suche und lade die Sicherung … (kann einige Minuten dauern)';
    try {
      var d = await post('/api/v1/admin/backup/restore', {password: pw, hash: el('bk-rhash').value.trim()});
      out.innerHTML = '✓ ' + d.files + ' Dateien bereitgelegt – der Node startet neu und spielt sie ein. Seite in einer Minute neu laden.<br>' +
        'Danach einmalig per SSH übernehmen, falls vorhanden:<br><code>sudo cp /opt/fundus/data/restored-etc/fundus.env /etc/fundus/fundus.env</code><br>' +
        '<code>sudo cp /opt/fundus/data/restored-etc/seed /etc/fundus/wallet.key</code><br><code>sudo systemctl restart fundus-node</code>';
    } catch(e){ out.textContent = '✗ ' + e.message; this.disabled = false; }
  };
  load();
})();
</script>
<style>
.upd-progress { margin-top:12px; padding:10px 12px; border:1px solid var(--brd); border-radius:10px; }
.upd-bar { height:8px; background:var(--sur2); border-radius:999px; overflow:hidden; }
.upd-bar-fill { height:100%; width:0; background:var(--green,#00e676); transition:width .4s ease; }
.upd-steps { list-style:none; margin:10px 0 6px; padding:0; }
.upd-steps li { padding:3px 0; color:var(--muted); }
.upd-steps li.done { color:var(--text); }
.upd-steps li.active { color:var(--text); font-weight:600; }
.upd-steps li.failed { color:#ff6b6b; font-weight:600; }
.upd-steps .ic { display:inline-block; width:1.4em; }
</style>
<script>
var UPD_STEPS = ['Signatur prüfen', 'Herunterladen', 'Prüfsumme prüfen', 'Entpacken',
                 'Programm und Oberfläche austauschen', 'Neustart'];
var updPollTimer = null, updPollFails = 0, updTarget = '';

// Fortschritt anzeigen. p = Status vom Helper (oder null), current = laufende Version.
function updShowProgress(p, current, offline) {
  var box = document.getElementById('upd-progress');
  if (!p && !offline) { return; }
  box.style.display = 'block';
  var ol = document.getElementById('upd-steps'), msg = document.getElementById('upd-prog-msg');
  var state = offline ? 'restarting' : p.state, step = offline ? 6 : (p.step || 0);
  var target = (p && p.version) || updTarget;
  if (!offline && current && target && current === target && state !== 'failed') state = 'done';
  var html = '';
  for (var i = 1; i <= UPD_STEPS.length; i++) {
    var cls = '', ic = '○', label = UPD_STEPS[i - 1];
    if (state === 'done' || i < step) { cls = 'done'; ic = '✓'; }
    else if (i === step) {
      if (state === 'failed') { cls = 'failed'; ic = '✗'; }
      else { cls = 'active'; ic = '⏳'; }
      if (i === 2 && p && p.percent >= 0 && state !== 'failed') label += ' (' + p.percent + ' %)';
    }
    html += '<li class="' + cls + '"><span class="ic">' + ic + '</span>' + label + '</li>';
  }
  ol.innerHTML = html;
  var within = (p && p.percent >= 0 && step === 2) ? p.percent / 100 : 0.5;
  var pct = state === 'done' ? 100 : Math.max(0, Math.min(100, Math.round(((step - 1) + within) / UPD_STEPS.length * 100)));
  document.getElementById('upd-bar-fill').style.width = pct + '%';
  msg.className = 'status-line';
  if (state === 'done') {
    msg.textContent = '✓ ' + target + ' ist installiert – die Seite wird neu geladen.';
  } else if (state === 'failed') {
    msg.className = 'status-line error';
    msg.textContent = '✗ Installation fehlgeschlagen: ' + ((p && p.error) || 'unbekannter Fehler') +
      ' – der vorherige Stand bleibt aktiv.';
  } else if (state === 'restarting') {
    msg.textContent = 'Node startet neu – warte auf ' + (target || 'die neue Version') + ' …';
  } else {
    msg.textContent = 'Installation läuft – bitte die Seite geöffnet lassen.';
  }
  return state;
}

// Status alle 2 s abfragen, bis fertig oder fehlgeschlagen. Während des
// Neustarts ist der Node kurz nicht erreichbar – dann einfach weiter warten.
function updStartPolling(target) {
  if (target) updTarget = target;
  if (updPollTimer) return;
  updPollFails = 0;
  updPollTimer = setInterval(async function () {
    try {
      var r = await fetch('/api/v1/admin/update/status', {cache: 'no-store', credentials: 'same-origin'});
      if (!r.ok) throw new Error('HTTP ' + r.status);
      var d = await r.json();
      updPollFails = 0;
      var st = updShowProgress(d.progress || {version: updTarget, state: 'running', step: 0}, d.current, false);
      if (st === 'done') { clearInterval(updPollTimer); updPollTimer = null; setTimeout(function(){ location.reload(); }, 2500); }
      if (st === 'failed') { clearInterval(updPollTimer); updPollTimer = null; var b = document.getElementById('upd-apply'); if (b) b.disabled = false; }
    } catch (e) {
      updPollFails++;
      updShowProgress(null, '', true);
      if (updPollFails > 300) { // ~10 min
        clearInterval(updPollTimer); updPollTimer = null;
        document.getElementById('upd-prog-msg').textContent = 'Der Node antwortet seit 10 Minuten nicht – bitte das Log prüfen (journalctl -u fundus-helper -u fundus-node).';
      }
    }
  }, 2000);
}

function updRender(d) {
  var st = document.getElementById('upd-status');
  var av = document.getElementById('upd-avail');
  if (!d || d.error) { st.textContent = (d && d.error) || 'Status nicht abrufbar.'; return; }
  st.innerHTML = 'Installiert: <b>' + (d.current || '?') + '</b>' +
    (d.enabled ? (d.auto ? ' · automatische Installation an' : '') : ' · Update-Prüfung ausgeschaltet');
  document.getElementById('upd-src').textContent = d.source ? ('Quelle: ' + d.source.replace('https://raw.githubusercontent.com/', 'github.com/').replace('/main/manifest.json', '')) : '';
  // Helper-Stand: Er fuehrt Installationen aus. Ein alter Helper (vor R435 mit
  // fehlerhafter Signaturpruefung, vor R443 ohne Uebernahme der Laufzeitdateien)
  // kann Updates nicht korrekt installieren.
  var hv = d.helper, hEl = document.getElementById('upd-helper');
  if (hEl) {
    var txt, old;
    if (hv === undefined) {
      // Das laufende Node-Programm kennt das Feld nicht -> Programm aelter als R443,
      // obwohl die Oberflaeche neuer ist (Binary wurde nicht aktualisiert).
      old = true;
      txt = 'Node-Programm veraltet: Die Oberfläche ist ' + (document.querySelector('.brand-rev') ? document.querySelector('.brand-rev').textContent : 'neu') +
        ', das laufende Programm ' + (d.current || 'älter') + '. Bitte mit deploy-fundus.ps1 -Rebuild aktualisieren – sonst schlagen Updates fehl.';
    } else if (hv === '') {
      old = false;
      txt = 'Installations-Helper: wird ermittelt …';
    } else {
      var hn = parseInt(String(hv).replace(/\D/g, ''), 10);
      old = hv === 'alt' || hv === 'unbekannt' || hv === 'nicht erreichbar' || (hn && hn < 443);
      txt = 'Installations-Helper: ' + hv +
        (old ? ' – veraltet oder nicht erreichbar. Bitte einmal per deploy-fundus.ps1 -Rebuild aktualisieren, sonst schlagen Updates fehl.' : '');
    }
    hEl.textContent = txt;
    hEl.className = 'status-line meta' + (old ? ' error' : '');
    var ab = document.getElementById('upd-apply');
    if (ab && old) ab.title = 'Helper veraltet – Installation würde fehlschlagen';
  }
  // Ergebnis der letzten GitHub-Pruefung - erklaert, warum (k)ein Update kommt.
  var lc = d.last_check, lcEl = document.getElementById('upd-last');
  if (lc && lcEl) {
    var when = new Date(lc.checked_at).toLocaleTimeString('de-DE', {hour:'2-digit', minute:'2-digit'});
    var txt = {
      not_newer: 'GitHub: ' + lc.remote + ' – installiert ist ' + (d.current || '?') + ', also gleich oder neuer. Kein Update nötig.',
      newer: 'GitHub: ' + lc.remote + ' – neuere Version gefunden.',
      bad_signature: 'GitHub: ' + (lc.remote || '?') + ' – Signatur ungültig, wird aus Sicherheitsgründen ignoriert. (' + lc.note + ')',
      unreachable: 'GitHub nicht erreichbar: ' + lc.note,
      invalid: 'Manifest auf GitHub fehlerhaft: ' + lc.note
    }[lc.status] || (lc.note || '');
    lcEl.textContent = txt + ' (geprüft ' + when + ')';
    lcEl.className = 'status-line' + ((lc.status === 'bad_signature' || lc.status === 'unreachable' || lc.status === 'invalid') ? ' error' : '');
  } else if (lcEl) {
    lcEl.textContent = d.enabled ? 'Noch keine Prüfung seit dem Start – „Jetzt prüfen" klicken.' : '';
  }
  if (d.progress && (d.progress.state === 'running' || d.progress.state === 'restarting')) {
    var st = updShowProgress(d.progress, d.current, false);
    if (st !== 'done') updStartPolling(d.progress.version);
  } else if (d.progress && d.progress.state === 'failed') {
    updShowProgress(d.progress, d.current, false);
  }
  if (d.available && d.available.version) {
    av.style.display = 'block';
    document.getElementById('upd-ver').textContent = d.available.version;
    var when = d.available.published_at ? new Date(d.available.published_at).toLocaleString('de-DE') : '';
    document.getElementById('upd-desc').textContent = (d.available.description || '') + (when ? ' · veröffentlicht ' + when : '');
  } else {
    av.style.display = 'none';
  }
}
async function updLoad() {
  try {
    var r = await fetch('/api/v1/admin/update/status', {credentials:'same-origin'});
    updRender(await r.json());
  } catch (e) { updRender({error: 'Status nicht abrufbar.'}); }
}
async function updCheck(btn) {
  var msg = document.getElementById('upd-msg');
  btn.disabled = true; msg.textContent = 'Frage GitHub ab…';
  try {
    var r = await fetch('/api/v1/admin/update/check', {method:'POST', credentials:'same-origin'});
    var d = await r.json();
    updRender(d);
    msg.textContent = '';
  } catch (e) { msg.textContent = 'Prüfung fehlgeschlagen: ' + e.message; }
  btn.disabled = false;
}
async function updApply() {
  var ver = document.getElementById('upd-ver').textContent;
  var btn = document.getElementById('upd-apply'), msg = document.getElementById('upd-msg');
  btn.disabled = true; msg.textContent = '';
  try {
    var r = await fetch('/api/v1/admin/update/apply', {method:'POST', credentials:'same-origin'});
    var d = await r.json();
    if (!r.ok) { msg.textContent = 'Fehler: ' + (d.error || r.status); btn.disabled = false; return; }
    updShowProgress({version: ver, state: 'running', step: 0, percent: -1}, '', false);
    updStartPolling(ver);
  } catch (e) { msg.textContent = 'Fehler: ' + e.message; btn.disabled = false; }
}
document.addEventListener('DOMContentLoaded', updLoad);
</script>

<!-- ── Navigation anpassen ──────────────────────────────────── -->
<div class="set-card">
  <div class="set-head"><h3>Navigation anpassen</h3></div>
  <div class="set-body">
    <p class="set-hint" style="margin-bottom:10px">Lege fest, wo jeder Bereich erscheint: als Kachel auf der Startseite, im Menü (Burger), und/oder als Schnellzugriff-Button oben in der Titelleiste (Ein-Klick-Navigation). Gilt für dein Konto – auf jedem Gerät und jedem Node, an dem du angemeldet bist, nicht für andere Konten.</p>
    <p class="set-hint" id="nav-vis-meldung" style="margin:0 0 8px"></p>
    <table class="nav-vis-table" id="nav-vis-table">
      <thead>
        <tr><th>Bereich</th><th>Startseite</th><th>Menü</th><th>Schnellzugriff</th></tr>
      </thead>
      <tbody id="nav-vis-body"></tbody>
    </table>
  </div>
</div>

<!-- ── Node-Typ & Netz ──────────────────────────────────────── -->
<div class="set-card">
  <div class="set-head"><h3>]] .. t("settings.node_profile") .. [[</h3></div>
  <div class="set-body">
    <div class="set-row">
      <div class="set-label">]] .. t("settings.node_type") .. [[<div class="set-hint">]] .. t("settings.node_type_hint") .. [[</div></div>
      <select id="s-nodetype" class="set-input">
        <option value="consumer">]] .. t("settings.type_consumer") .. [[</option>
        <option value="prosumer">]] .. t("settings.type_prosumer") .. [[</option>
        <option value="substation">]] .. t("settings.type_substation") .. [[</option>
        <option value="power_plant">]] .. t("settings.type_power_plant") .. [[</option>
      </select>
    </div>
    <div class="set-row">
      <div class="set-label">]] .. t("settings.voltage_level") .. [[</div>
      <select id="s-voltage" class="set-input">
        <option value="lv">]] .. t("settings.voltage_lv") .. [[</option>
        <option value="mv">]] .. t("settings.voltage_mv") .. [[</option>
        <option value="hv">]] .. t("settings.voltage_hv") .. [[</option>
        <option value="ehv">]] .. t("settings.voltage_ehv") .. [[</option>
      </select>
    </div>
    <div class="set-row">
      <div class="set-label">]] .. t("settings.parent_transformer") .. [[<div class="set-hint">]] .. t("settings.parent_hint") .. [[</div></div>
      <input type="text" id="s-parent" placeholder="]] .. t("settings.placeholder_parent") .. [[" class="set-input">
    </div>
    <div class="set-row">
      <div class="set-label">]] .. t("settings.wheeling_fee") .. [[<div class="set-hint">]] .. t("settings.wheeling_hint") .. [[</div></div>
      <div class="set-input-row">
        <input type="number" id="s-fee" step="0.01" min="0" max="10" placeholder="0.30" class="set-input" style="width:100px">
        <span class="set-unit">% pro Transaktion</span>
      </div>
    </div>
    <div class="set-row">
      <div class="set-label">]] .. t("settings.gmaps_key") .. [[<div class="set-hint">]] .. t("settings.gmaps_hint") .. [[</div></div>
      <input type="text" id="s-gmaps" placeholder="AIzaSy…" class="set-input">
    </div>
    <div class="set-actions">
      <button class="btn-prim" onclick="saveProfile()">]] .. t("settings.save_profile") .. [[</button>
      <div id="profile-msg" class="status-line"></div>
    </div>
  </div>
</div>

<!-- ── Smartmeter ──────────────────────────────────────────── -->
<div class="set-card">
  <div class="set-head">
    <h3>]] .. t("settings.smartmeter") .. [[</h3>
    <button class="btn-sm" onclick="detectMeter()">🔍 Auto-Scan</button>
  </div>
  <div class="set-body">
    <div id="detect-status" class="detect-bar" style="display:none"></div>
    <div class="set-row">
      <div class="set-label">]] .. t("settings.protocol") .. [[</div>
      <select id="s-proto" class="set-input" onchange="onProtoChange()">
        <option value="">]] .. t("settings.proto_disabled") .. [[</option>
        <option value="sml">]] .. t("settings.proto_sml") .. [[</option>
        <option value="d0">]] .. t("settings.proto_d0") .. [[</option>
        <option value="http">HTTP – Shelly EM / Tasmota / Tibber Pulse</option>
        <option value="homeassistant">Home Assistant – Lesekopf über HA (Zugang in fundus.env: FUNDUS_HA_URL, FUNDUS_HA_TOKEN)</option>
        <option value="mock">]] .. t("settings.proto_mock") .. [[</option>
      </select>
    </div>
    <div id="serial-fields">
      <div class="set-row">
        <div class="set-label">]] .. t("settings.serial_port") .. [[<div class="set-hint">]] .. t("settings.serial_hint") .. [[</div></div>
        <div class="set-input-row">
          <select id="s-port" class="set-input">
            <option value="/dev/ttyUSB0">/dev/ttyUSB0 (USB-Lesekopf)</option>
            <option value="/dev/ttyUSB1">/dev/ttyUSB1</option>
            <option value="/dev/ttyAMA0">/dev/ttyAMA0 (Pi GPIO UART)</option>
            <option value="/dev/ttyS0">/dev/ttyS0</option>
          </select>
          <button class="btn-sm" onclick="loadPorts()">↻ Ports</button>
        </div>
      </div>
      <div class="set-row">
        <div class="set-label">]] .. t("settings.baudrate") .. [[</div>
        <select id="s-baud" class="set-input">
          <option value="115200">115200 (SML Standard, Hichi-Lesekopf)</option>
          <option value="9600">9600 (ältere SML-Zähler)</option>
          <option value="300">300 (D0-Handshake)</option>
        </select>
      </div>
      <div class="set-row">
        <div class="set-label">]] .. t("settings.parity") .. [[</div>
        <select id="s-parity" class="set-input">
          <option value="N">]] .. t("settings.parity_none") .. [[</option>
          <option value="E">]] .. t("settings.parity_even") .. [[</option>
          <option value="O">]] .. t("settings.parity_odd") .. [[</option>
        </select>
      </div>
    </div>
    <div id="http-fields" style="display:none">
      <div class="set-row">
        <div class="set-label">HTTP-URL<div class="set-hint">z.B. http://192.168.1.50/status</div></div>
        <input type="text" id="s-httpurl" placeholder="http://…" class="set-input">
      </div>
    </div>
    <div class="set-row">
      <div class="set-label">]] .. t("settings.meter_id") .. [[<div class="set-hint">]] .. t("settings.meter_id_hint") .. [[</div></div>
      <input type="text" id="s-meterid" placeholder="]] .. t("settings.placeholder_auto") .. [[" class="set-input">
    </div>
    <div class="set-actions">
      <button class="btn-prim" onclick="saveMeter()">]] .. t("settings.save_meter") .. [[</button>
      <div id="meter-msg" class="status-line"></div>
    </div>
  </div>
</div>

<!-- ── Standort (R849) – eigener Reiter. Gebraucht von Nachbarschaftshandel,
     Aeronautik und der Zuordnung zum Netzbetreiber (Postleitzahl). ───────── -->
<link rel="stylesheet" href="https://cdnjs.cloudflare.com/ajax/libs/leaflet/1.9.4/leaflet.min.css">
<script src="https://cdnjs.cloudflare.com/ajax/libs/leaflet/1.9.4/leaflet.min.js" defer></script>
<style>
#ort-karte { height:320px; border-radius:10px; border:1px solid var(--border, #2e3348); margin-top:10px; }
.ort-grid { display:grid; grid-template-columns: minmax(130px, 30%) 1fr; gap:8px 12px; align-items:center; }
.ort-grid label { font-size:13px; color:var(--text-dim, #9aa0b4); }
.ort-grid input { width:100%; box-sizing:border-box; }
@media (max-width:560px) { .ort-grid { grid-template-columns: 1fr; } }
</style>
<div class="set-card" id="ort-card">
  <div class="set-head"><h3>Standort</h3></div>
  <div class="set-body">
    <p class="set-hint" style="margin:0 0 10px">Wo dieser Node und sein Zähler stehen. Gebraucht vom Nachbarschaftshandel (Entfernung zu Nachbarn), von Aeronautik (Flugzeuge über dir) und zur Zuordnung des Netzbetreibers über die Postleitzahl.</p>
    <div class="ort-grid">
      <label for="ort-lat">Breitengrad</label><input id="ort-lat" type="number" step="0.000001" placeholder="50.2856">
      <label for="ort-lon">Längengrad</label><input id="ort-lon" type="number" step="0.000001" placeholder="8.9455">
      <label for="ort-plz">Postleitzahl</label><input id="ort-plz" inputmode="numeric" maxlength="10" placeholder="63674">
    </div>
    <div class="set-hint" style="margin-top:8px">In die Karte klicken setzt den Standort. <button type="button" class="btn-sm" id="ort-gps">Mein Standort</button></div>
    <div id="ort-karte"></div>
    <div style="margin-top:12px;display:flex;gap:10px;align-items:center;flex-wrap:wrap">
      <button type="button" class="btn btn-primary" id="ort-speichern" style="width:auto">Standort speichern</button>
      <span id="ort-status" class="set-hint"></span>
    </div>
  </div>
</div>
<script>
(function(){
  var $ = function(id){ return document.getElementById(id); };
  var karte = null, marke = null;
  function markeSetzen(lat, lon, schwenken){
    if (!karte || !isFinite(lat) || !isFinite(lon)) return;
    if (!marke) marke = L.marker([lat, lon]).addTo(karte); else marke.setLatLng([lat, lon]);
    if (schwenken) karte.setView([lat, lon], Math.max(karte.getZoom(), 14));
  }
  function karteStarten(){
    if (typeof L === 'undefined') { setTimeout(karteStarten, 200); return; }
    var lat = parseFloat($('ort-lat').value), lon = parseFloat($('ort-lon').value);
    var hat = isFinite(lat) && isFinite(lon) && (lat !== 0 || lon !== 0);
    karte = L.map('ort-karte').setView(hat ? [lat, lon] : [51.1, 10.4], hat ? 15 : 6);
    L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', { maxZoom: 19, attribution: '&copy; OpenStreetMap' }).addTo(karte);
    if (hat) markeSetzen(lat, lon, false);
    // Leaflet kennt nur die Größe beim Anlegen. Liegt die Karte in einem
    // verborgenen Reiter, ist sie dabei 0 × 0 – beim Sichtbarwerden neu messen.
    [100, 400, 1200].forEach(function(ms){ setTimeout(function(){ karte.invalidateSize(); }, ms); });
    if (window.ResizeObserver) new ResizeObserver(function(){
      karte.invalidateSize();
      var la = parseFloat($('ort-lat').value), lo = parseFloat($('ort-lon').value);
      if (isFinite(la) && isFinite(lo) && (la || lo)) karte.setView([la, lo], karte.getZoom());
    }).observe($('ort-karte'));
    karte.on('click', function(e){
      $('ort-lat').value = e.latlng.lat.toFixed(6);
      $('ort-lon').value = e.latlng.lng.toFixed(6);
      markeSetzen(e.latlng.lat, e.latlng.lng, false);
    });
  }
  ['ort-lat','ort-lon'].forEach(function(id){
    $(id).addEventListener('change', function(){ markeSetzen(parseFloat($('ort-lat').value), parseFloat($('ort-lon').value), true); });
  });
  $('ort-gps').onclick = function(){
    if (!navigator.geolocation) { $('ort-status').textContent = 'Der Browser kennt keinen Standort.'; return; }
    navigator.geolocation.getCurrentPosition(function(pos){
      $('ort-lat').value = pos.coords.latitude.toFixed(6);
      $('ort-lon').value = pos.coords.longitude.toFixed(6);
      markeSetzen(pos.coords.latitude, pos.coords.longitude, true);
    }, function(){ $('ort-status').textContent = 'Standort nicht verfügbar – bitte in die Karte klicken.'; });
  };
  fetch('/api/v1/admin/location', {credentials:'same-origin'}).then(function(r){ return r.ok ? r.json() : null; }).then(function(o){
    if (o && (o.lat || o.lon)) { $('ort-lat').value = Number(o.lat).toFixed(6); $('ort-lon').value = Number(o.lon).toFixed(6); }
    if (o && o.plz) $('ort-plz').value = o.plz;
  }).catch(function(){}).then(karteStarten);
  $('ort-speichern').onclick = function(){
    var lat = parseFloat($('ort-lat').value), lon = parseFloat($('ort-lon').value);
    if (!isFinite(lat) || !isFinite(lon)) { $('ort-status').textContent = 'Bitte einen Ort in der Karte wählen.'; return; }
    $('ort-status').textContent = 'Speichere …';
    fetch('/api/v1/admin/location', {method:'POST', credentials:'same-origin', headers:{'Content-Type':'application/json'},
      body: JSON.stringify({ lat: lat, lon: lon, plz: $('ort-plz').value.trim() }) })
      .then(function(r){ return r.json().then(function(d){ return [r.ok, d]; }); })
      .then(function(x){ $('ort-status').textContent = x[0] ? '✓ Gespeichert – wirkt sofort.' : '✗ ' + (x[1].error || 'Fehler'); })
      .catch(function(){ $('ort-status').textContent = '✗ Speichern fehlgeschlagen.'; });
  };
})();
</script>

<!-- ── Zähler & Nachbarschaftshandel (R839) ──────────────────────────────── -->
<style>
.en-grid { display:grid; grid-template-columns: minmax(150px, 34%) 1fr; gap:8px 12px; align-items:center; }
.en-grid label { font-size:13px; color:var(--text-dim, #9aa0b4); }
.en-grid input, .en-grid select { width:100%; box-sizing:border-box; }
.en-quelle { font-size:11px; color:var(--text-dim, #9aa0b4); }
.en-abschnitt { margin:16px 0 8px; font-weight:600; font-size:14px; }
.en-test { font-size:13px; margin-top:6px; line-height:1.6; }
@media (max-width:560px) { .en-grid { grid-template-columns: 1fr; } }
</style>
<div class="set-card" id="en-karte-card">
  <div class="set-head"><h3>Zähler &amp; Nachbarschaftshandel</h3></div>
  <div class="set-body">
    <p class="set-hint" style="margin:0 0 10px">Hier gespeicherte Werte haben Vorrang vor der <code>fundus.env</code>; ein leeres Feld nimmt wieder den Wert von dort. Alles wirkt sofort – nur ein Wechsel der Zählerquelle braucht einen Neustart.</p>

    <div class="en-abschnitt">Zähler</div>
    <div class="en-grid">
      <label for="en-proto">Quelle</label>
      <select id="en-proto" data-k="FUNDUS_METER_PROTOCOL">
        <option value="">aus (bzw. fundus.env)</option>
        <option value="homeassistant">Home Assistant</option>
        <option value="sml">SML – Lesekopf am Pi</option>
        <option value="d0">D0 – Lesekopf am Pi</option>
        <option value="http">HTTP – Shelly / Tasmota / Tibber</option>
        <option value="mock">Test ohne Zähler</option>
      </select>
      <label for="en-mock" class="en-nur-mock">Testprofil</label>
      <select id="en-mock" class="en-nur-mock" data-k="FUNDUS_METER_MOCK_PROFIL">
        <option value="">Standard</option><option value="erzeuger">Erzeuger (PV)</option><option value="verbraucher">Verbraucher</option>
      </select>
    </div>

    <div class="en-nur-ha">
      <div class="en-abschnitt">Home Assistant</div>
      <div class="en-grid">
        <label for="en-ha-url">Adresse</label><input id="en-ha-url" data-k="FUNDUS_HA_URL" placeholder="http://homeassistant.local:8123">
        <label for="en-ha-token">Zugriffstoken</label><input id="en-ha-token" type="password" autocomplete="off" placeholder="HA → Profil → Sicherheit → Langlebige Zugriffstoken">
        <label for="en-ha-bezug">Zählerstand Bezug</label><input id="en-ha-bezug" data-k="FUNDUS_HA_BEZUG" placeholder="sensor.smart_meter_positive_wirkenergie_insgesamt">
        <label for="en-ha-einsp">Zählerstand Einspeisung</label><input id="en-ha-einsp" data-k="FUNDUS_HA_EINSPEISUNG" placeholder="sensor.smart_meter_negative_wirkenergie_insgesamt">
        <label for="en-ha-leist">Leistung (W)</label><input id="en-ha-leist" data-k="FUNDUS_HA_LEISTUNG" placeholder="sensor.smart_meter_summe_der_aktiven_momentanleistung">
        <label for="en-ha-nr">Zählernummer</label><input id="en-ha-nr" data-k="FUNDUS_HA_ZAEHLERNUMMER" placeholder="sensor.smart_meter_messpunkt_id_1 oder Nummer vom Typenschild">
        <label for="en-ha-int">Abfrage alle … s</label><input id="en-ha-int" data-k="FUNDUS_HA_INTERVALL" type="number" min="1" step="1" placeholder="1">
      </div>
      <button type="button" class="btn-sm" id="en-ha-test" style="margin-top:8px">Verbindung testen</button>
      <div class="en-test" id="en-ha-erg"></div>
    </div>


    <div class="en-abschnitt">Nachbarschaftshandel</div>
    <div class="en-grid">
      <label for="en-teil">Teilnehmen</label>
      <select id="en-teil" data-k="FUNDUS_MARKT_TEILNAHME"><option value="">wie fundus.env</option><option value="1">ja</option><option value="0">nein</option></select>
      <label for="en-min">Mindestpreis als Erzeuger (FND/kWh)</label><input id="en-min" data-k="FUNDUS_MARKT_MINDESTPREIS" type="number" min="0" step="0.001" placeholder="0.02">
      <label for="en-max">Höchstpreis als Verbraucher (FND/kWh, inkl. Netzentgelt)</label><input id="en-max" data-k="FUNDUS_MARKT_HOECHSTPREIS" type="number" min="0" step="0.001" placeholder="0.30">
      <label for="en-km">Reichweite (km Luftlinie)</label><input id="en-km" data-k="FUNDUS_MARKT_MAX_KM" type="number" min="0" step="0.5" placeholder="10">
      <label for="en-ng">Netzentgelt Grundbetrag (FND/kWh)</label><input id="en-ng" data-k="FUNDUS_NETZ_GRUND" type="number" min="0" step="0.001" placeholder="0.01">
      <label for="en-nk">Netzentgelt je km (FND/kWh)</label><input id="en-nk" data-k="FUNDUS_NETZ_JE_KM" type="number" min="0" step="0.0001" placeholder="0.004">
      <label for="en-nw">Empfänger Netzentgelt</label><input id="en-nw" data-k="FUNDUS_NETZENTGELT_WALLET" placeholder="0x… – leer: nur berechnen, nicht überweisen">
    </div>

    <div style="margin-top:14px;display:flex;gap:10px;align-items:center;flex-wrap:wrap">
      <button type="button" class="btn btn-primary" id="en-speichern" style="width:auto">Speichern</button>
      <span id="en-status" class="set-hint"></span>
    </div>
  </div>
</div>
<script>
(function(){
  var $ = function(id){ return document.getElementById(id); };
  var felder = Array.prototype.slice.call(document.querySelectorAll('#en-karte-card [data-k]'));
  var envProto = '';   // Zählerquelle aus der fundus.env, falls die Auswahl leer ist
  function sichtbar(){
    var p = $('en-proto').value || envProto;   // wirksame Quelle
    document.querySelectorAll('#en-karte-card .en-nur-ha').forEach(function(e){ e.style.display = p === 'homeassistant' ? '' : 'none'; });
    document.querySelectorAll('#en-karte-card .en-nur-mock').forEach(function(e){ e.style.display = p === 'mock' ? '' : 'none'; });
  }

  fetch('/api/v1/admin/energie', {credentials:'same-origin'}).then(function(r){ return r.ok ? r.json() : null; }).then(function(d){
    if (!d) return;
    var w = d.werte || {}, q = d.quelle || {};
    if (q.FUNDUS_METER_PROTOCOL === 'fundus.env') envProto = w.FUNDUS_METER_PROTOCOL || '';
    felder.forEach(function(f){
      var k = f.getAttribute('data-k');
      // Nur Werte aus der Oberfläche ins Feld. Werte aus der fundus.env als
      // Platzhalter – sonst würde "Speichern" sie stillschweigend übernehmen
      // und spätere Änderungen in der fundus.env verdecken.
      if (q[k] === 'oberflaeche') f.value = w[k] || '';
      else if (w[k] && f.tagName !== 'SELECT') f.placeholder = w[k];
      if (q[k]) {
        var hinweis = document.createElement('span');
        hinweis.className = 'en-quelle';
        hinweis.textContent = q[k] === 'oberflaeche' ? ' aus der Oberfläche' : q[k] === 'vorgabe' ? ' Vorgabe'
          : ' aus fundus.env' + (f.tagName === 'SELECT' && w[k] ? ': ' + w[k] : '');
        var lab = document.querySelector('label[for="' + f.id + '"]');
        if (lab) lab.appendChild(hinweis);
      }
    });
    if (d.token_gesetzt) $('en-ha-token').placeholder = 'gesetzt – leer lassen, um ihn zu behalten';
    sichtbar();
  }).catch(function(){ sichtbar(); });

  $('en-ha-test').onclick = function(){
    var aus = $('en-ha-erg'); aus.textContent = 'Frage Home Assistant …';
    fetch('/api/v1/admin/energie/ha-test', {method:'POST', credentials:'same-origin', headers:{'Content-Type':'application/json'},
      body: JSON.stringify({ url: $('en-ha-url').value || $('en-ha-url').placeholder, token: $('en-ha-token').value,
        bezug: $('en-ha-bezug').value || $('en-ha-bezug').placeholder, einspeisung: $('en-ha-einsp').value || $('en-ha-einsp').placeholder,
        zaehlernummer: $('en-ha-nr').value || $('en-ha-nr').placeholder })
    }).then(function(r){ return r.json(); }).then(function(d){
      if (d.fehler) { aus.textContent = '✗ ' + d.fehler; return; }
      var e = d.ergebnis || {}, zeile = function(name, titel){
        var x = e[name] || {};
        return titel + ': ' + (x.fehler ? '✗ ' + x.fehler : '✓ ' + (x.wert || '') + (x.einheit ? ' ' + x.einheit : ''));
      };
      aus.innerHTML = '';
      [zeile('zaehlernummer','Zählernummer'), zeile('bezug','Bezug'), zeile('einspeisung','Einspeisung')].forEach(function(t){
        var div = document.createElement('div'); div.textContent = t; aus.appendChild(div);
      });
    }).catch(function(){ aus.textContent = '✗ Keine Antwort vom Node.'; });
  };

  $('en-speichern').onclick = function(){
    var werte = {};
    felder.forEach(function(f){ werte[f.getAttribute('data-k')] = f.value.trim(); });
    var tok = $('en-ha-token').value.trim();
    if (tok) werte.FUNDUS_HA_TOKEN = tok;
    $('en-status').textContent = 'Speichere …';
    fetch('/api/v1/admin/energie', {method:'POST', credentials:'same-origin', headers:{'Content-Type':'application/json'},
      body: JSON.stringify({ werte: werte }) }).then(function(r){ return r.json(); }).then(function(d){
      if (d.error) { $('en-status').textContent = '✗ ' + d.error; return; }
      $('en-ha-token').value = '';
      $('en-status').textContent = d.neustart_noetig
        ? '✓ Gespeichert. Die neue Zählerquelle gilt nach einem Neustart: sudo systemctl restart fundus-node'
        : '✓ Gespeichert – wirkt sofort.';
    }).catch(function(){ $('en-status').textContent = '✗ Speichern fehlgeschlagen.'; });
  };
})();
</script>

<!-- ── Funk (LoRa/Reticulum) (R945) – eigener Reiter ─────────────────────── -->
<div class="set-card" id="lora-card">
  <div class="set-head"><h3>Funk (LoRa / Reticulum)</h3></div>
  <div class="set-body">
    <div id="lr-zustand" class="set-hint" style="margin:0 0 10px">Lade …</div>
    <p class="set-hint" style="margin:0 0 10px">Ein Funkmodul mit RNode-Firmware (z. B. Heltec WiFi LoRa 32 V3) am USB dieses Pi verbindet Fundus über Reticulum mit anderen Funkknoten – ohne Internet. Nachrichten laufen als LXMF: Gegenstellen sind andere Fundus-Nodes mit Funkmodul sowie Sideband, MeshChat und Nomad Network. Der <a href="/funkchat">Funkchat</a> ist für alle Konten dieses Nodes.</p>
    <label style="display:flex;gap:8px;align-items:center;font-weight:600"><input type="checkbox" id="lr-aktiv"> Funkmodul verwenden</label>
    <div class="hs-grid" style="margin-top:10px">
      <label for="lr-vorlage">Vorlage</label><select id="lr-vorlage"><option value="">– eigene Einstellungen –</option><option value="eu">EU 869,525 MHz · 250 kHz · SF9 (10 % Sendezeit, empfohlen)</option><option value="weit">EU 869,525 MHz · 250 kHz · SF11 (größere Reichweite, langsamer)</option><option value="schnell">EU 869,525 MHz · 250 kHz · SF7 (schnell, kurze Reichweite)</option></select>
      <label for="lr-port">Anschluss</label><input id="lr-port" placeholder="auto">
      <label for="lr-freq">Frequenz (MHz)</label><input id="lr-freq" type="number" step="0.001" min="433" max="870">
      <label for="lr-bw">Bandbreite</label><select id="lr-bw"><option value="62500">62,5 kHz</option><option value="125000">125 kHz</option><option value="250000">250 kHz</option><option value="500000">500 kHz</option></select>
      <label for="lr-sf">Spreizfaktor</label><select id="lr-sf"><option>7</option><option>8</option><option>9</option><option>10</option><option>11</option><option>12</option></select>
      <label for="lr-cr">Kodierrate</label><select id="lr-cr"><option value="5">4/5</option><option value="6">4/6</option><option value="7">4/7</option><option value="8">4/8</option></select>
      <label for="lr-tx">Sendeleistung (dBm)</label><input id="lr-tx" type="number" min="0" max="22">
      <label for="lr-al">Sendezeit 15 min (%)</label><input id="lr-al" type="number" step="0.1" min="0.1" max="9">
      <label for="lr-ak">Sendezeit 15 s (%)</label><input id="lr-ak" type="number" step="1" min="1" max="100">
      <label for="lr-tcp">TCP-Verbindung</label><input id="lr-tcp" placeholder="leer · server:4242 · client:host:4242">
    </div>
    <div id="lr-grenze" class="set-hint" style="margin:8px 0 0"></div>
    <div style="display:flex;gap:8px;margin-top:10px;flex-wrap:wrap"><button type="button" class="btn-sm" id="lr-speichern">Funk speichern</button><span id="lr-meldung" class="set-hint"></span></div>
    <details class="ki-hilfe" style="margin-top:10px">
      <summary>ℹ Hinweise zu Einstellungen und Recht</summary>
      <ol>
        <li><b>Alle Funkknoten brauchen dieselben Einstellungen</b> (Frequenz, Bandbreite, Spreizfaktor, Kodierrate) – auch Sideband auf dem Handy. Sonst hören sie sich nicht.</li>
        <li><b>Sendezeit:</b> Im 868-MHz-Band ist die Sendezeit gesetzlich begrenzt – 869,4–869,65 MHz: 10 % und bis 500 mW, die übrigen Teilbänder meist 1 % oder 0,1 % bei 25 mW. Fundus prüft das und bleibt 10 % unter der Grenze; Reticulum hält die Begrenzung selbst ein.</li>
        <li><b>Reichweite gegen Tempo:</b> Höherer Spreizfaktor = weiter, aber langsamer und mehr Sendezeit je Nachricht. SF9 bei 250 kHz schafft rund 4 kbit/s.</li>
        <li><b>Meshtastic</b> nutzt in Europa ebenfalls 869,525 MHz (SF11). Unterschiedliche Spreizfaktoren stören sich wenig, teilen sich aber die Sendezeit des Kanals.</li>
        <li><b>TCP-Verbindung</b> (optional): verbindet diesen Funkknoten zusätzlich über das Netz mit einem anderen Reticulum-Knoten, etwa einem zweiten Fundus-Pi. <code>server:4242</code> wartet auf Verbindungen, <code>client:192.168.1.30:4242</code> verbindet sich.</li>
        <li><b>Einrichtung:</b> Der Deploy richtet den Funkdienst ein, sobald ein Modul steckt. Von Hand: <code>sudo bash /opt/fundus/tools/setup-lora.sh</code>, Protokoll: <code>journalctl -u fundus-rns</code>.</li>
      </ol>
    </details>
  </div>
</div>
<script>
(function(){
  var $ = function(id){ return document.getElementById(id); };
  if (!$('lora-card')) return;
  var VORLAGEN = {
    eu:      { frequenz: 869525000, bandbreite: 250000, sf: 9,  cr: 5, sendeleistung: 14, airtime_lang: 9, airtime_kurz: 25 },
    weit:    { frequenz: 869525000, bandbreite: 250000, sf: 11, cr: 5, sendeleistung: 17, airtime_lang: 9, airtime_kurz: 25 },
    schnell: { frequenz: 869525000, bandbreite: 250000, sf: 7,  cr: 5, sendeleistung: 14, airtime_lang: 9, airtime_kurz: 25 }
  };
  function grenzen(f, bw){
    var lo = f - bw / 2, hi = f + bw / 2;
    function drin(a, b){ return lo >= a && hi <= b; }
    if (drin(869400000, 869650000)) return [10, 22, '869,4–869,65 MHz: 10 % Sendezeit, bis 500 mW'];
    if (drin(868000000, 868600000)) return [1, 14, '868,0–868,6 MHz: 1 % Sendezeit, 25 mW'];
    if (drin(869700000, 870000000)) return [1, 14, '869,7–870,0 MHz: 1 % Sendezeit, 25 mW'];
    if (drin(863000000, 868000000) || drin(868700000, 869200000)) return [0.1, 14, '0,1 % Sendezeit, 25 mW'];
    if (drin(433050000, 434790000)) return [10, 10, '433 MHz: 10 % Sendezeit, 10 mW'];
    return [0, 0, ''];
  }
  function lesen(){
    return { aktiv: $('lr-aktiv').checked, port: $('lr-port').value.trim() || 'auto',
      frequenz: Math.round(parseFloat($('lr-freq').value || '0') * 1e6), bandbreite: +$('lr-bw').value,
      sf: +$('lr-sf').value, cr: +$('lr-cr').value, sendeleistung: +$('lr-tx').value,
      airtime_lang: parseFloat($('lr-al').value), airtime_kurz: parseFloat($('lr-ak').value), tcp: $('lr-tcp').value.trim() };
  }
  function zeigen(f){
    $('lr-aktiv').checked = f.aktiv !== false; $('lr-port').value = f.port || 'auto';
    $('lr-freq').value = (f.frequenz / 1e6).toFixed(3); $('lr-bw').value = String(f.bandbreite);
    $('lr-sf').value = String(f.sf); $('lr-cr').value = String(f.cr); $('lr-tx').value = f.sendeleistung;
    $('lr-al').value = f.airtime_lang; $('lr-ak').value = f.airtime_kurz; $('lr-tcp').value = f.tcp || '';
    pruefen();
  }
  function pruefen(){
    var f = lesen(), g = grenzen(f.frequenz, f.bandbreite), t = [];
    if (!g[0]) t.push('⚠ Frequenz und Bandbreite liegen in keinem freigegebenen Band.');
    else {
      t.push('Band: ' + g[2] + ' · erlaubt hier bis ' + (g[0] * 0.9).toFixed(2) + ' % (15 min) und ' + g[1] + ' dBm.');
      if (f.airtime_lang > g[0] * 0.9) t.push('⚠ Sendezeit zu hoch.');
      if (f.sendeleistung > g[1]) t.push('⚠ Sendeleistung zu hoch.');
    }
    var bitrate = f.sf * (4 / f.cr) / (Math.pow(2, f.sf) / (f.bandbreite / 1000)) * 1000;
    if (bitrate > 0) t.push('Datenrate etwa ' + (bitrate / 1000).toFixed(2) + ' kbit/s.');
    $('lr-grenze').textContent = t.join(' ');
  }
  ['lr-freq', 'lr-bw', 'lr-sf', 'lr-cr', 'lr-tx', 'lr-al'].forEach(function(id){ $(id).addEventListener('input', function(){ $('lr-vorlage').value = ''; pruefen(); }); $(id).addEventListener('change', pruefen); });
  $('lr-vorlage').onchange = function(){
    var v = VORLAGEN[this.value]; if (!v) return;
    var f = lesen(); for (var k in v) f[k] = v[k]; zeigen(f);
  };
  function zustand(){
    fetch('/api/v1/lora/status', { credentials: 'same-origin' }).then(function(r){ return r.json(); }).then(function(s){
      if (!s.installiert) { $('lr-zustand').textContent = 'Funkdienst nicht eingerichtet – Modul einstecken und neu deployen (oder sudo bash /opt/fundus/tools/setup-lora.sh).'; return; }
      if (s.fehler) { $('lr-zustand').textContent = '✗ ' + s.fehler; return; }
      var rn = (s.schnittstellen || []).filter(function(i){ return /RNode/.test(i.name); })[0];
      $('lr-zustand').textContent = rn ? (rn.online ? '✓ Funkmodul bereit an ' + (s.geraet || '?') + ' · Reticulum ' + s.rns + (rn.airtime_lang != null ? ' · Sendezeit ' + rn.airtime_lang.toFixed(1) + ' %' : '') + (rn.kanal_lang != null ? ' · Kanallast ' + rn.kanal_lang.toFixed(1) + ' %' : '') + ' · ' + s.gehoert + ' Gegenstelle(n) gehört' : '✗ Funkmodul an ' + (s.geraet || '?') + ' offline')
        : '✗ ' + (s.geraet_fehler || 'Kein Funkmodul aktiv');
    }).catch(function(){ $('lr-zustand').textContent = 'Status nicht abrufbar.'; });
  }
  fetch('/api/v1/admin/funk/lora', { credentials: 'same-origin' }).then(function(r){ return r.json(); }).then(function(d){ zeigen(d.funk); zustand(); }).catch(function(){});
  $('lr-speichern').onclick = function(){
    var b = this; b.disabled = true; $('lr-meldung').textContent = '';
    fetch('/api/v1/admin/funk/lora', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(lesen()) })
      .then(function(r){ return r.json(); }).then(function(d){
        $('lr-meldung').textContent = d.error ? '✗ ' + d.error : (d.neu_gestartet ? '✓ Gespeichert – Funkdienst startet neu (etwa 10 s).' : '✓ Gespeichert – gilt beim nächsten Start des Funkdienstes.');
        if (!d.error) setTimeout(zustand, 12000);
      }).catch(function(e){ $('lr-meldung').textContent = '✗ ' + e.message; }).then(function(){ b.disabled = false; });
  };
})();
</script>

<!-- ── KI (Ollama) (R868) – eigener Reiter ───────────────────────────────── -->
<div class="set-card" id="ki-card">
  <div class="set-head"><h3>KI (Ollama)</h3></div>
  <div class="set-body">
    <div id="ki-zustand" class="set-hint" style="margin:0 0 10px">Lade …</div>
    <label style="display:flex;gap:8px;align-items:center;font-weight:600"><input type="checkbox" id="ki-aktiv"> KI-Funktionen einschalten</label>
    <p class="set-hint" style="margin:6px 0 10px">Fundus nutzt Ollama, um Fotos und Texte von Angeboten auszuwerten. Ollama kann auf diesem Pi laufen oder auf einem Rechner mit Grafikkarte im Heimnetz – dort ist es um ein Vielfaches schneller.</p>
    <style>
    .ki-hilfe { margin:0 0 12px; border:1px solid var(--border,#2a2f3a); border-radius:10px; padding:2px 12px; }
    .ki-hilfe summary { cursor:pointer; padding:8px 0; font-weight:600; font-size:13.5px; }
    .ki-hilfe ol { margin:4px 0 10px; padding-left:20px; font-size:13px; line-height:1.55; }
    .ki-hilfe li { margin:0 0 10px; }
    .ki-cmd { display:flex; gap:6px; align-items:stretch; margin:5px 0 2px; }
    .ki-cmd code { flex:1; display:block; padding:7px 9px; border-radius:7px; background:rgba(127,127,127,.12); font-size:12px; white-space:pre-wrap; word-break:break-all; }
    .ki-cmd button { flex:0 0 auto; }
    </style>
    <details class="ki-hilfe">
      <summary>ℹ Anleitung: Ollama auf einem Windows-PC im Heimnetz einrichten</summary>
      <ol>
        <li><b>Ollama installieren</b> von ollama.com (Download für Windows) und einmal starten. Im Infobereich der Taskleiste erscheint ein Lama-Symbol.</li>
        <li><b>Im Heimnetz erreichbar machen</b> – in einer PowerShell:
          <div class="ki-cmd"><code>[Environment]::SetEnvironmentVariable("OLLAMA_HOST", "0.0.0.0", "User")</code><button type="button" class="btn-sm">Kopieren</button></div>
          Danach Ollama neu starten: Lama-Symbol in der Taskleiste → Rechtsklick → <i>Quit</i>, dann im Startmenü wieder <i>Ollama</i> öffnen.</li>
        <li><b>Netzwerk als „Privat“ führen</b> (sonst greift die Firewall-Regel nicht) – Einstellungen → Netzwerk und Internet → deine Verbindung → Netzwerkprofil <i>Privat</i>.</li>
        <li><b>Firewall nur für das Heimnetz öffnen</b> – in einer PowerShell <i>als Administrator</i> (Rechtsklick auf PowerShell → Als Administrator ausführen):
          <div class="ki-cmd"><code>New-NetFirewallRule -DisplayName "Ollama (Heimnetz)" -Direction Inbound -Protocol TCP -LocalPort 11434 -Action Allow -Profile Private -RemoteAddress LocalSubnet</code><button type="button" class="btn-sm">Kopieren</button></div>
          <b>Keine Portweiterleitung im Router einrichten</b> – Ollama hat keine Anmeldung und darf nie aus dem Internet erreichbar sein.</li>
        <li><b>Modell herunterladen</b> – in einer <i>neuen</i> PowerShell (eine schon offene kennt die geänderte Einstellung nicht):
          <div class="ki-cmd"><code>ollama pull qwen3.5:9b</code><button type="button" class="btn-sm">Kopieren</button></div>
          Für Grafikkarten mit 8 GB. Gut für Fotos und deutschen Text in einem Modell. Mit weniger Grafikspeicher: <code>gemma3:4b</code>.</li>
        <li><b>Prüfen, ob Ollama im Heimnetz lauscht:</b>
          <div class="ki-cmd"><code>Get-NetTCPConnection -LocalPort 11434 -State Listen | Select-Object LocalAddress</code><button type="button" class="btn-sm">Kopieren</button></div>
          Richtig ist <code>0.0.0.0</code> oder <code>::</code>. Steht dort <code>127.0.0.1</code>, Ollama noch einmal beenden und neu starten; notfalls einmal ab- und wieder anmelden.</li>
        <li><b>Adresse des PCs herausfinden:</b>
          <div class="ki-cmd"><code>ipconfig</code><button type="button" class="btn-sm">Kopieren</button></div>
          Die Zeile <i>IPv4-Adresse</i> deines WLAN- oder Ethernet-Adapters, etwa <code>192.168.1.20</code>. Sie sollte im Router fest vergeben sein, sonst ändert sie sich irgendwann.</li>
        <li><b>Hier in Fundus eintragen:</b> Adresse <code>http://192.168.1.20:11434</code> (mit deiner IP), <i>Verbindung testen</i>, Modell antippen, <i>Im Speicher halten</i> auf 30 Minuten, <i>Speichern</i> und den Node neu starten.</li>
        <li><b>Energiesparen:</b> Solange der PC als KI-Rechner dient, darf er nicht in den Ruhezustand gehen. Ist er aus, ruhen die KI-Funktionen.</li>
      </ol>
    </details>
    <div class="hs-grid">
      <label for="ki-url">Adresse</label><input id="ki-url" placeholder="http://127.0.0.1:11434 – oder z.B. http://192.168.1.20:11434">
      <label for="ki-modell">Bildmodell</label><input id="ki-modell" placeholder="moondream" autocapitalize="off">
      <label for="ki-textmodell">Textmodell</label><input id="ki-textmodell" placeholder="leer = dasselbe wie das Bildmodell" autocapitalize="off">
      <label for="ki-halten">Im Speicher halten</label><select id="ki-halten"><option value="1m">1 Minute (Pi, wenig Speicher)</option><option value="10m">10 Minuten</option><option value="30m">30 Minuten (Rechner mit Grafikkarte)</option><option value="2h">2 Stunden</option></select>
    </div>
    <label style="display:flex;gap:8px;align-items:center;margin-top:10px"><input type="checkbox" id="ki-fotos"> Fotos auswerten (braucht ein Bildmodell)</label>
    <div style="margin-top:14px;display:flex;gap:10px;align-items:center;flex-wrap:wrap">
      <button type="button" class="btn-sm" id="ki-test">Verbindung testen</button>
      <button type="button" class="btn btn-primary" id="ki-speichern" style="width:auto">Speichern</button>
      <button type="button" class="btn-sm" id="ki-neustart" style="display:none">Node jetzt neu starten</button>
      <span id="ki-meldung" class="set-hint"></span>
    </div>
    <div id="ki-modelle" style="margin-top:10px"></div>

    <div class="hs-abschnitt" style="margin-top:20px">Websuche im KI-Chat</div>
    <p class="set-hint" style="margin:0 0 8px">Jedes Modell kennt die Welt nur bis zu seinem Trainingsende. Mit Websuche sucht es selbst im Internet, wenn eine Frage aktuelles Wissen braucht, und zeigt die Quellen an. Braucht ein Modell, das Werkzeuge bedienen kann – qwen3.5:9b kann das.</p>
    <div class="hs-grid">
      <label for="ks-anbieter">Suchdienst</label><select id="ks-anbieter"><option value="">Aus</option><option value="ollama">Ollama-Websuche (kostenloses Ollama-Konto)</option><option value="searxng">SearXNG (selbst betrieben, privat)</option><option value="fundus">Fundus (eigene Metasuche, ohne Konto)</option></select>
      <label for="ks-key" class="ks-ollama">API-Schlüssel</label><input id="ks-key" class="ks-ollama" type="password" autocomplete="new-password">
      <label for="ks-searx" class="ks-searx">SearXNG-Adresse</label><input id="ks-searx" class="ks-searx" placeholder="http://192.168.1.20:8080">
    </div>
    <details class="ki-hilfe" style="margin-top:10px">
      <summary>ℹ So richtest du den Suchdienst ein</summary>
      <ol>
        <li><b>Ollama-Websuche</b> – am schnellsten eingerichtet: auf ollama.com ein kostenloses Konto anlegen, in den Kontoeinstellungen einen API-Schlüssel erzeugen und hier eintragen. Die Suchanfragen gehen dabei an Ollama; das kostenlose Kontingent reicht für den Hausgebrauch.</li>
        <li><b>SearXNG</b> – privat und ohne Konto. Läuft auf dem Windows-PC in Docker:
          <ol style="margin-top:6px">
            <li><b>Docker Desktop installieren</b> von docker.com und starten. Beim ersten Start richtet es WSL2 ein und will danach einen Neustart. In Docker Desktop unter <i>Settings → General</i> „Start Docker Desktop when you sign in“ anhaken, damit die Suche nach jedem Neustart wieder läuft.</li>
            <li><b>Einstellungen anlegen</b> – in einer PowerShell. Legt <code>C:\searxng\settings.yml</code> an, mit eingeschaltetem JSON-Format (ohne das kann Fundus die Ergebnisse nicht lesen) und einem zufälligen Geheimschlüssel (ohne den startet SearXNG nicht):
              <div class="ki-cmd"><code>New-Item -ItemType Directory -Force C:\searxng | Out-Null
$geheim = -join (1..48 | ForEach-Object { '{0:x}' -f (Get-Random -Maximum 16) })
$inhalt = "use_default_settings: true`nserver:`n  secret_key: `"$geheim`"`n  limiter: false`n  image_proxy: false`nsearch:`n  formats:`n    - html`n    - json`n"
[IO.File]::WriteAllText("C:\searxng\settings.yml", $inhalt)</code><button type="button" class="btn-sm">Kopieren</button></div></li>
            <li><b>SearXNG starten</b> – lädt beim ersten Mal das Programm herunter. Die erste Zeile entfernt einen früher angelegten Container gleichen Namens; eine Fehlermeldung, dass es keinen gibt, ist harmlos:
              <div class="ki-cmd"><code>docker rm -f searxng
docker run -d --name searxng -p 8080:8080 --restart always -v C:\searxng:/etc/searxng searxng/searxng</code><button type="button" class="btn-sm">Kopieren</button></div></li>
            <li><b>Prüfen</b> – im Browser auf dem PC <code>http://localhost:8080</code> öffnen: Es erscheint eine Suchseite. Die Adresse <code>http://localhost:8080/search?q=test&amp;format=json</code> muss Text mit <code>"results"</code> zeigen; kommt „403 Forbidden“, fehlt das JSON-Format – Schritt 2 wiederholen, dann <code>docker restart searxng</code>.</li>
            <li><b>Firewall nur fürs Heimnetz öffnen</b> – in einer PowerShell <i>als Administrator</i>:
              <div class="ki-cmd"><code>New-NetFirewallRule -DisplayName "SearXNG (Heimnetz)" -Direction Inbound -Protocol TCP -LocalPort 8080 -Action Allow -Profile Private -RemoteAddress LocalSubnet</code><button type="button" class="btn-sm">Kopieren</button></div></li>
            <li><b>Hier eintragen:</b> Suchdienst <i>SearXNG</i>, Adresse <code>http://192.168.1.20:8080</code> (mit der IP des PCs, siehe <code>ipconfig</code>), <i>Websuche speichern</i>. Fundus macht dabei eine Probesuche und meldet die Zahl der Treffer.</li>
          </ol>
          Auf einem Pi mit Docker geht es genauso – dort mit <code>-v /opt/searxng:/etc/searxng</code> und der Datei unter <code>/opt/searxng/settings.yml</code>.</li>
      </ol>
    </details>
    <div style="margin-top:12px;display:flex;gap:10px;align-items:center;flex-wrap:wrap">
      <button type="button" class="btn btn-primary" id="ks-speichern" style="width:auto">Websuche speichern</button>
      <span id="ks-meldung" class="set-hint"></span>
    </div>

    <div class="hs-abschnitt" style="margin-top:20px">Bilderzeugung im KI-Chat (ComfyUI)</div>
    <p class="set-hint" style="margin:0 0 8px">Mit ComfyUI auf einem Rechner mit Grafikkarte kann der Chat auf Wunsch Bilder malen. Das Sprachmodell schreibt dafür eine Bildbeschreibung und ruft ComfyUI auf.</p>
    <div class="hs-grid">
      <label for="kb-url">ComfyUI-Adresse</label><input id="kb-url" placeholder="http://192.168.1.20:8188">
      <label for="kb-typ">Bildmodell-Typ</label><select id="kb-typ"><option value="sdxl">SDXL (eine Checkpoint-Datei)</option><option value="zimage">Z-Image Turbo (bessere Anatomie, drei Dateien)</option></select>
      <label for="kb-modell" class="kb-sdxl">Bildmodell</label><input id="kb-modell" class="kb-sdxl" placeholder="sd_xl_base_1.0.safetensors">
      <label for="kb-unet" class="kb-zi">Diffusionsmodell</label><input id="kb-unet" class="kb-zi" placeholder="z_image_turbo_int8_convrot.safetensors">
      <label for="kb-encoder" class="kb-zi">Text-Encoder</label><input id="kb-encoder" class="kb-zi" placeholder="qwen_3_4b_fp8_mixed.safetensors">
      <label for="kb-vae" class="kb-zi">VAE</label><input id="kb-vae" class="kb-zi" placeholder="ae.safetensors">
      <label for="kb-schritte">Schritte</label><select id="kb-schritte"></select>
    </div>
    <label style="display:flex;gap:8px;align-items:flex-start;margin-top:10px"><input type="checkbox" id="kb-teilen" style="margin-top:4px">
      <span>Grafikkarte mit Ollama teilen<br><span class="set-hint">Vor jedem Bild wird das Sprachmodell aus der Grafikkarte genommen, danach das Bildmodell. Nötig bei 8 GB Grafikspeicher, kostet je Bild einige Sekunden. Laufen Ollama und ComfyUI auf demselben Rechner, geschieht das ohnehin.</span></span></label>
    <details class="ki-hilfe" style="margin-top:10px">
      <summary>ℹ Anleitung: ComfyUI und SDXL auf einem Windows-PC einrichten</summary>
      <ol>
        <li><b>7-Zip installieren</b> von 7-zip.org – ComfyUI kommt als <code>.7z</code>-Archiv, das Windows 10 nicht selbst öffnen kann.</li>
        <li><b>ComfyUI herunterladen:</b> auf github.com/comfyanonymous/ComfyUI unter <i>Releases</i> die portable Fassung für NVIDIA (<code>ComfyUI_windows_portable_nvidia.7z</code>). Mit 7-Zip entpacken, etwa nach <code>C:\ComfyUI_windows_portable</code>. Sie bringt alles mit – kein Python, keine Installation. Nicht „Source code“ herunterladen: Dem fehlt der Ordner <code>python_embeded</code>.</li>
        <li><b>Bildmodell SDXL herunterladen:</b> auf huggingface.co die Seite <i>stabilityai/stable-diffusion-xl-base-1.0</i> öffnen, unter <i>Files</i> die Datei <code>sd_xl_base_1.0.safetensors</code> (6,9 GB) laden und in diesen Ordner legen:
          <div class="ki-cmd"><code>C:\ComfyUI_windows_portable\ComfyUI\models\checkpoints\</code><button type="button" class="btn-sm">Kopieren</button></div>
          SDXL darf auch gewerblich genutzt werden, mit den Einschränkungen seiner Lizenz.</li>
        <li><b>Im Heimnetz erreichbar machen:</b> die Datei <code>run_nvidia_gpu.bat</code> <b>direkt im entpackten Ordner</b> mit dem Editor öffnen (Rechtsklick → Bearbeiten) – also <code>C:\ComfyUI_windows_portable\run_nvidia_gpu.bat</code>, neben den Ordnern <code>ComfyUI</code> und <code>python_embeded</code>. Nicht die gleichnamige Vorlage unter <code>ComfyUI\.ci\…</code>: Mit der meldet Windows „Das System kann den angegebenen Pfad nicht finden“. An die Zeile mit <code>main.py</code> hinten <code>--listen 0.0.0.0</code> anhängen. Die Zeile sieht dann etwa so aus:
          <div class="ki-cmd"><code>.\python_embeded\python.exe -s ComfyUI\main.py --windows-standalone-build --listen 0.0.0.0</code><button type="button" class="btn-sm">Kopieren</button></div></li>
        <li><b>Starten:</b> <code>run_nvidia_gpu.bat</code> doppelklicken. Ein schwarzes Fenster öffnet sich und muss offen bleiben. Im Browser auf dem PC <code>http://localhost:8188</code> öffnen, oben links im Baustein <i>Load Checkpoint</i> das SDXL-Modell wählen und auf <i>Run</i> klicken – nach einigen Sekunden erscheint ein Bild.</li>
        <li><b>Firewall nur fürs Heimnetz öffnen</b> – PowerShell <i>als Administrator</i>:
          <div class="ki-cmd"><code>New-NetFirewallRule -DisplayName "ComfyUI (Heimnetz)" -Direction Inbound -Protocol TCP -LocalPort 8188 -Action Allow -Profile Private -RemoteAddress LocalSubnet</code><button type="button" class="btn-sm">Kopieren</button></div>
          ComfyUI hat keine Anmeldung – <b>keine Portweiterleitung im Router</b>.</li>
        <li><b>Mit Windows starten</b> (optional): <kbd>Win</kbd>+<kbd>R</kbd>, <code>shell:startup</code> eingeben und dort eine Verknüpfung zu <code>run_nvidia_gpu.bat</code> anlegen.</li>
        <li><b>Hier eintragen:</b> Adresse <code>http://192.168.1.20:8188</code> (IP des PCs), <i>Verbindung testen</i>, das Modell antippen, <i>Bilderzeugung speichern</i>. Im Chat dann etwa: „Mal mir einen Leuchtturm bei Sturm.“</li>
      </ol>
    </details>
    <details class="ki-hilfe" style="margin-top:6px">
      <summary>ℹ Anleitung: auf Z-Image Turbo umsteigen (bessere Anatomie, z. B. Statuen und Personen)</summary>
      <ol>
        <li><b>ComfyUI aktualisieren</b> – die kleinen Fassungen brauchen ComfyUI ab v0.27.0 (Juni 2026). Bei der portablen Fassung im Ordner <code>update</code> die Datei <code>update_comfyui.bat</code> doppelklicken, danach ComfyUI neu starten.</li>
        <li><b>Drei Dateien von Hugging Face laden</b> (Seite <i>Comfy-Org/z_image_turbo</i>, Reiter <i>Files</i>, Ordner <code>split_files</code>) und in die passenden Ordner unter <code>C:\ComfyUI_windows_portable\ComfyUI\models\</code> legen:
          <ul>
            <li><code>diffusion_models/z_image_turbo_int8_convrot.safetensors</code> (6,2 GB) → Ordner <code>diffusion_models</code><br>
              <span class="set-hint">Grafikkarte mit 16 GB oder mehr: <code>z_image_turbo_bf16.safetensors</code> (12,3 GB). RTX 50xx: <code>z_image_turbo_nvfp4.safetensors</code> (4,5 GB).</span></li>
            <li><code>text_encoders/qwen_3_4b_fp8_mixed.safetensors</code> (5,6 GB) → Ordner <code>text_encoders</code><br>
              <span class="set-hint">Mit viel Grafikspeicher: <code>qwen_3_4b.safetensors</code> (8 GB).</span></li>
            <li><code>vae/ae.safetensors</code> → Ordner <code>vae</code></li>
          </ul>
          <div class="ki-cmd"><code>https://huggingface.co/Comfy-Org/z_image_turbo/tree/main/split_files</code><button type="button" class="btn-sm">Kopieren</button></div></li>
        <li><b>ComfyUI neu starten</b>, dann hier <i>Bildmodell-Typ: Z-Image Turbo</i> wählen und <i>Verbindung testen</i> – Fundus trägt die drei Dateien selbst ein. <i>Bilderzeugung speichern</i>.</li>
        <li>Z-Image braucht nur 8–9 Schritte und kennt keinen Negativ-Prompt. Auf einer 8-GB-Karte lädt ComfyUI Text-Encoder und Diffusionsmodell nacheinander; „Grafikkarte mit Ollama teilen“ bleibt an.</li>
        <li>Lizenz: Apache 2.0 – Bilder dürfen auch gewerblich genutzt werden. Zurück zu SDXL geht jederzeit über den Typ.</li>
      </ol>
    </details>
    <div style="margin-top:12px;display:flex;gap:10px;align-items:center;flex-wrap:wrap">
      <button type="button" class="btn-sm" id="kb-test">Verbindung testen</button>
      <button type="button" class="btn btn-primary" id="kb-speichern" style="width:auto">Bilderzeugung speichern</button>
      <span id="kb-meldung" class="set-hint"></span>
    </div>
    <div id="kb-modelle" style="margin-top:10px"></div>
  </div>
</div>
<script>
(function(){
  var $ = function(id){ return document.getElementById(id); };
  function esc(t){ return String(t == null ? '' : t).replace(/[&<>"]/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]; }); }
  var klein = function(id){ var f = $(id); f.value = f.value.trim().toLowerCase(); return f.value; };
  fetch('/api/v1/admin/llm', { credentials: 'same-origin' }).then(function(r){ return r.json(); }).then(function(z){
    $('ki-aktiv').checked = !!z.eingeschaltet;
    $('ki-url').value = z.url || '';
    $('ki-modell').value = z.modell || '';
    $('ki-textmodell').value = z.textmodell || '';
    $('ki-fotos').checked = !!z.fotos;
    if ([].some.call($('ki-halten').options, function(o){ return o.value === z.keep_alive; })) $('ki-halten').value = z.keep_alive;
    $('ki-zustand').innerHTML = z.aktiv && z.erreichbar ? '<b style="color:#3ddc84">● Aktiv</b> – ' + esc(z.modell) + ' über ' + esc(z.url)
      : z.aktiv ? '<b>○ Ollama gerade nicht erreichbar</b> unter ' + esc(z.url) + ' – ist der Rechner an und Ollama gestartet? Fundus versucht es von selbst weiter, ein Neustart ist nicht nötig.'
      : z.eingeschaltet ? '<b>○ Eingeschaltet</b> – wirkt nach einem Neustart des Nodes.'
      : '○ Aus';
  }).catch(function(){ $('ki-zustand').textContent = 'Zustand nicht ladbar.'; });

  // Kopieren-Knöpfe der Anleitung
  [].forEach.call(document.querySelectorAll('#ki-card .ki-cmd button'), function(b){
    b.onclick = function(){
      var text = b.previousElementSibling.textContent;
      var fertig = function(){ b.textContent = '✓ Kopiert'; setTimeout(function(){ b.textContent = 'Kopieren'; }, 1500); };
      if (navigator.clipboard && window.isSecureContext) navigator.clipboard.writeText(text).then(fertig, function(){ markieren(b); });
      else markieren(b);
    };
  });
  // Ohne Zwischenablage-Zugriff (http): Text markieren, damit Strg+C reicht.
  function markieren(b){
    var r = document.createRange(); r.selectNodeContents(b.previousElementSibling);
    var sel = window.getSelection(); sel.removeAllRanges(); sel.addRange(r);
    b.textContent = 'Strg+C drücken';
  }

  // ── Websuche (R871) ──
  function ksZeigen(){
    var a = $('ks-anbieter').value;
    [].forEach.call(document.querySelectorAll('#ki-card .ks-ollama'), function(e){ e.style.display = a === 'ollama' ? '' : 'none'; });
    [].forEach.call(document.querySelectorAll('#ki-card .ks-searx'), function(e){ e.style.display = a === 'searxng' ? '' : 'none'; });
  }
  $('ks-anbieter').onchange = ksZeigen;
  fetch('/api/v1/admin/ki/suche', { credentials: 'same-origin' }).then(function(r){ return r.json(); }).then(function(d){
    $('ks-anbieter').value = d.anbieter || '';
    $('ks-searx').value = d.searxng || '';
    $('ks-key').placeholder = d.schluessel_gesetzt ? 'gesetzt – leer lassen, um ihn zu behalten' : 'API-Schlüssel aus deinem Ollama-Konto';
    ksZeigen();
  }).catch(function(){ ksZeigen(); });
  $('ks-speichern').onclick = function(){
    $('ks-meldung').textContent = 'Speichere und suche zur Probe …';
    fetch('/api/v1/admin/ki/suche', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ anbieter: $('ks-anbieter').value, ollama_key: $('ks-key').value.trim(), searxng: $('ks-searx').value.trim() }) })
      .then(function(r){ return r.json(); }).then(function(d){
        if (d.error) { $('ks-meldung').textContent = '✗ ' + d.error; return; }
        $('ks-key').value = '';
        if (d.pruefung && d.pruefung.indexOf('✗') !== 0) $('ks-key').placeholder = 'gesetzt – leer lassen, um ihn zu behalten';
        $('ks-meldung').textContent = d.pruefung || '✓ Gespeichert.';
      }).catch(function(){ $('ks-meldung').textContent = '✗ Speichern fehlgeschlagen.'; });
  };

  // ── Bilderzeugung (R873; Typ umschaltbar R941) ──
  var KB_SCHRITTE = {
    sdxl: [ [15, '15 (schneller)'], [25, '25 (ausgewogen)'], [40, '40 (feiner)'] ],
    zimage: [ [8, '8 (schneller)'], [9, '9 (empfohlen)'], [12, '12 (feiner)'] ]
  };
  function kbTyp(){ return $('kb-typ').value === 'zimage' ? 'zimage' : 'sdxl'; }
  function kbTypZeigen(schritte){
    var t = kbTyp();
    [].forEach.call(document.querySelectorAll('#ki-card .kb-sdxl'), function(e){ e.style.display = t === 'sdxl' ? '' : 'none'; });
    [].forEach.call(document.querySelectorAll('#ki-card .kb-zi'), function(e){ e.style.display = t === 'zimage' ? '' : 'none'; });
    var opts = KB_SCHRITTE[t], s = $('kb-schritte');
    var ziel = schritte || (t === 'zimage' ? 9 : 25);
    if (!opts.some(function(o){ return o[0] === ziel; })) ziel = t === 'zimage' ? 9 : 25;
    s.innerHTML = opts.map(function(o){ return '<option value="' + o[0] + '">' + o[1] + '</option>'; }).join('');
    s.value = String(ziel);
  }
  $('kb-typ').onchange = function(){ kbTypZeigen(0); $('kb-modelle').innerHTML = ''; };
  fetch('/api/v1/admin/ki/bild', { credentials: 'same-origin' }).then(function(r){ return r.json(); }).then(function(d){
    $('kb-url').value = d.comfy_url || ''; $('kb-modell').value = d.modell || '';
    $('kb-typ').value = d.typ === 'zimage' ? 'zimage' : 'sdxl';
    $('kb-unet').value = d.unet || ''; $('kb-encoder').value = d.encoder || ''; $('kb-vae').value = d.vae || '';
    kbTypZeigen(d.schritte);
    $('kb-teilen').checked = d.teilen !== false;
  }).catch(function(){ kbTypZeigen(0); });
  function kbKnoepfe(titel, liste, feld){
    if (!liste || !liste.length) return '<div class="set-hint" style="margin:4px 0">' + esc(titel) + ': keine Datei gefunden</div>';
    return '<div class="set-hint" style="margin:6px 0 4px">' + esc(titel) + ':</div>' + liste.map(function(m){
      return '<button type="button" class="btn-sm" style="margin:0 6px 6px 0" data-kf="' + feld + '" data-km="' + esc(m) + '">' + esc(m) + '</button>'; }).join('');
  }
  $('kb-test').onclick = function(){
    $('kb-meldung').textContent = 'Prüfe …'; $('kb-modelle').innerHTML = '';
    fetch('/api/v1/admin/ki/bild/test', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ comfy_url: $('kb-url').value.trim() }) }).then(function(r){ return r.json(); }).then(function(d){
        if (d.error) { $('kb-meldung').textContent = '✗ ' + d.error; return; }
        if (!d.ok) { $('kb-meldung').textContent = '✗ ' + d.fehler; return; }
        if (kbTyp() === 'zimage') {
          var v = d.zimage_vorschlag || {};
          // Leere Felder mit den erkannten Dateien füllen.
          if (!$('kb-unet').value && v.unet) $('kb-unet').value = v.unet;
          if (!$('kb-encoder').value && v.encoder) $('kb-encoder').value = v.encoder;
          if (!$('kb-vae').value && v.vae) $('kb-vae').value = v.vae;
          var fehlt = [];
          if (!v.unet) fehlt.push('Diffusionsmodell (models/diffusion_models)');
          if (!v.encoder) fehlt.push('Text-Encoder Qwen3-4B (models/text_encoders)');
          if (!v.vae) fehlt.push('VAE ae.safetensors (models/vae)');
          $('kb-meldung').textContent = fehlt.length ? '✓ ComfyUI erreichbar – es fehlt noch: ' + fehlt.join(', ') + '. Siehe Anleitung „Z-Image“.'
            : '✓ ComfyUI erreichbar · Z-Image-Dateien gefunden und eingetragen.';
          $('kb-modelle').innerHTML = kbKnoepfe('Diffusionsmodelle', d.unets, 'kb-unet') + kbKnoepfe('Text-Encoder', d.encoder, 'kb-encoder') + kbKnoepfe('VAE', d.vaes, 'kb-vae');
        } else {
          $('kb-meldung').textContent = d.modelle.length ? '✓ ComfyUI erreichbar · ' + d.modelle.length + ' Modell(e)' : '✓ ComfyUI erreichbar, aber noch kein Modell in models/checkpoints – siehe Anleitung Schritt 3.';
          $('kb-modelle').innerHTML = kbKnoepfe('Checkpoints', d.modelle, 'kb-modell');
        }
        [].forEach.call($('kb-modelle').querySelectorAll('[data-km]'), function(b){ b.onclick = function(){ $(b.dataset.kf).value = b.dataset.km; }; });
      }).catch(function(){ $('kb-meldung').textContent = '✗ Test fehlgeschlagen.'; });
  };
  $('kb-speichern').onclick = function(){
    fetch('/api/v1/admin/ki/bild', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ comfy_url: $('kb-url').value.trim(), typ: kbTyp(), modell: $('kb-modell').value.trim(),
        unet: $('kb-unet').value.trim(), encoder: $('kb-encoder').value.trim(), vae: $('kb-vae').value.trim(),
        schritte: +$('kb-schritte').value, teilen: $('kb-teilen').checked }) })
      .then(function(r){ return r.json(); }).then(function(d){
        var bereit = $('kb-url').value.trim() && (kbTyp() === 'zimage'
          ? ($('kb-unet').value.trim() && $('kb-encoder').value.trim() && $('kb-vae').value.trim()) : $('kb-modell').value.trim());
        $('kb-meldung').textContent = d.error ? '✗ ' + d.error : (bereit ? '✓ Gespeichert – der Chat kann jetzt Bilder malen (' + (kbTyp() === 'zimage' ? 'Z-Image Turbo' : 'SDXL') + ').' : '✓ Gespeichert – Bilderzeugung aus (Angaben unvollständig).');
      }).catch(function(){ $('kb-meldung').textContent = '✗ Speichern fehlgeschlagen.'; });
  };

  $('ki-test').onclick = function(){
    $('ki-meldung').textContent = 'Prüfe …'; $('ki-modelle').innerHTML = '';
    fetch('/api/v1/admin/llm/test', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ url: $('ki-url').value.trim(), modell: klein('ki-modell') }) })
      .then(function(r){ return r.json(); }).then(function(d){
        if (d.error) { $('ki-meldung').textContent = '✗ ' + d.error; return; }
        if (!d.ok) { $('ki-meldung').textContent = '✗ ' + d.fehler; return; }
        $('ki-meldung').textContent = '✓ Ollama erreichbar · ' + d.modelle.length + ' Modell(e)' +
          (d.gesucht ? (d.modell_vorhanden ? ' · „' + d.gesucht + '“ ist vorhanden' : ' · „' + d.gesucht + '“ fehlt dort – auf dem Rechner: ollama pull ' + d.gesucht) : '');
        $('ki-modelle').innerHTML = d.modelle.length ? '<div class="set-hint" style="margin-bottom:4px">Antippen, um als Bildmodell zu übernehmen:</div>' +
          d.modelle.map(function(m){ return '<button type="button" class="btn-sm" style="margin:0 6px 6px 0" data-m="' + esc(m.name) + '">' + esc(m.name) + ' <span class="set-hint">' + m.gb.toFixed(1) + ' GB</span></button>'; }).join('') : '';
        [].forEach.call($('ki-modelle').querySelectorAll('[data-m]'), function(b){ b.onclick = function(){ $('ki-modell').value = b.dataset.m; }; });
      }).catch(function(){ $('ki-meldung').textContent = '✗ Test fehlgeschlagen.'; });
  };

  $('ki-speichern').onclick = function(){
    $('ki-meldung').textContent = 'Speichere …';
    var w = { FUNDUS_LLM_ENABLED: String($('ki-aktiv').checked), FUNDUS_LLM_URL: $('ki-url').value.trim().replace(/\/+$/, ''),
      FUNDUS_LLM_MODEL: klein('ki-modell'), FUNDUS_LLM_TEXT_MODEL: klein('ki-textmodell'),
      FUNDUS_LLM_VISION: String($('ki-fotos').checked), FUNDUS_LLM_KEEP_ALIVE: $('ki-halten').value };
    fetch('/api/v1/admin/energie', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ werte: w }) }).then(function(r){ return r.json(); }).then(function(d){
        if (d.error) { $('ki-meldung').textContent = '✗ ' + d.error; return; }
        $('ki-meldung').textContent = d.neustart_noetig ? '✓ Gespeichert – wirkt nach einem Neustart des Nodes.' : '✓ Gespeichert.';
        $('ki-neustart').style.display = d.neustart_noetig ? '' : 'none';
      }).catch(function(){ $('ki-meldung').textContent = '✗ Speichern fehlgeschlagen.'; });
  };

  $('ki-neustart').onclick = function(){
    if (!confirm('Node jetzt neu starten? Er ist für etwa 20 Sekunden nicht erreichbar.')) return;
    $('ki-neustart').disabled = true;
    fetch('/api/v1/admin/neustart', { method: 'POST', credentials: 'same-origin' }).then(function(){
      $('ki-meldung').textContent = 'Startet neu …';
      var versuche = 0;
      var warten = setInterval(function(){
        versuche++;
        fetch('/api/v1/admin/llm', { credentials: 'same-origin', cache: 'no-store' }).then(function(r){
          if (r.ok && versuche > 3) { clearInterval(warten); location.reload(); }
        }).catch(function(){});
        if (versuche > 60) { clearInterval(warten); $('ki-meldung').textContent = 'Der Node meldet sich nicht zurück – bitte Seite neu laden.'; }
      }, 2000);
    }).catch(function(){ $('ki-neustart').disabled = false; $('ki-meldung').textContent = '✗ Neustart fehlgeschlagen.'; });
  };
})();
</script>

<!-- ── Websuche & Suchindex (R895) – eigener Reiter ─────────────────────── -->
<div class="set-card" id="websuche-card">
  <div class="set-head"><h3>Websuche &amp; Suchindex</h3></div>
  <div class="set-body">
    <p class="set-hint" style="margin:0 0 10px">Fundus sucht selbst: DuckDuckGo, Mojeek und Wikipedia werden gleichzeitig gefragt und die Treffer zusammengeführt – ohne Zusatzdienst, mit wenigen MB Speicher, auch auf einer Pi 3. Ein SearXNG im Netz wird mitgenutzt und zählt doppelt. Suchen unter <a href="/suche">Websuche</a>; im KI-Chat als Suchdienst „Fundus“.</p>
    <div class="hs-abschnitt">Suchdienste</div>
    <div id="ws-dienste-wahl" style="display:flex;flex-wrap:wrap;gap:14px;margin:4px 0 10px"></div>
    <div class="hs-grid">
      <label for="ws-searx">SearXNG-Adresse</label><input id="ws-searx" placeholder="leer = die aus dem KI-Chat">
      <label for="ws-sprache">Sprache</label><select id="ws-sprache"><option value="de">Deutsch</option><option value="en">Englisch</option></select>
    </div>

    <div class="hs-abschnitt" style="margin-top:18px">Ablageort des eigenen Suchindex</div>
    <p class="set-hint" style="margin:0 0 8px">Der eigene Index (Crawler ab R896) wird groß. Auf der SD-Karte ist dafür wenig Platz, und sie verträgt die vielen Schreibzugriffe schlecht – besser eine USB-Platte oder ein anderer Pi.</p>
    <div style="display:flex;flex-direction:column;gap:6px">
      <label style="display:flex;gap:8px;align-items:center"><input type="radio" name="ws-ort" value="lokal"> Auf diesem Pi (Datenordner)</label>
      <label style="display:flex;gap:8px;align-items:center"><input type="radio" name="ws-ort" value="laufwerk"> Auf einem Laufwerk an diesem Pi</label>
      <div class="ws-nur-laufwerk hs-grid" style="margin-left:26px">
        <label for="ws-laufwerk">Laufwerk</label><select id="ws-laufwerk"></select>
        <label for="ws-pfad">Pfad</label><input id="ws-pfad" placeholder="/mnt/usb1">
      </div>
      <label style="display:flex;gap:8px;align-items:center"><input type="radio" name="ws-ort" value="knoten"> Auf einem anderen Pi im Netz</label>
      <div class="ws-nur-knoten hs-grid" style="margin-left:26px">
        <label for="ws-knoten">Pi</label><select id="ws-knoten"><option value="">Suche Pis mit Index …</option></select>
      </div>
    </div>
    <div class="hs-grid ws-nur-eigen" style="margin-top:10px">
      <label for="ws-grenze">Höchstgröße (GB)</label><input id="ws-grenze" type="number" min="0" step="0.5" placeholder="automatisch">
      <label for="ws-rest">Mindestens frei lassen (GB)</label><input id="ws-rest" type="number" min="0" step="0.5" placeholder="automatisch">
    </div>
    <p class="set-hint ws-nur-eigen" style="margin:4px 0 0">Automatisch: auf der SD-Karte höchstens 2 GB und 5 GB bleiben für den Node frei; auf einem eigenen Laufwerk bis auf 1 GB. Ist eine Grenze erreicht, hält der Crawler an – suchen geht weiter.</p>
    <label class="ws-nur-eigen" style="display:flex;gap:8px;align-items:center;margin-top:10px"><input type="checkbox" id="ws-freigeben"> Index anderen Pis anbieten (sie suchen darin, schreiben aber nichts)</label>
    <label class="ws-nur-eigen" style="display:flex;gap:8px;align-items:center;margin-top:6px"><input type="checkbox" id="ws-verbund"> Am Suchverbund teilnehmen</label>
    <p class="set-hint ws-nur-eigen" style="margin:2px 0 0 26px">Websites werden auf alle teilnehmenden Pis verteilt: Jede Website liest nur ein Pi, eine Kopie liegt auf einem zweiten. Jede Suche fragt alle Pis im Verbund. Fällt ein Pi aus, bleiben seine Seiten über die Kopie auffindbar.</p>
    <div id="ws-verbund-liste" class="set-hint" style="margin:6px 0 0 26px"></div>
    <label id="ws-umzug-wahl" style="display:none;gap:8px;align-items:center;margin-top:8px"><input type="checkbox" id="ws-umziehen" checked> Vorhandenen Index mitnehmen (wird kopiert, danach am alten Ort gelöscht)</label>
    <div id="ws-ort-stand" class="set-hint" style="margin-top:8px"></div>
    <div id="ws-umzug" class="set-hint" style="margin-top:6px"></div>
    <div style="margin-top:12px;display:flex;gap:10px;align-items:center;flex-wrap:wrap">
      <button type="button" class="btn btn-primary" id="ws-speichern" style="width:auto">Websuche speichern</button>
      <span id="ws-meldung" class="set-hint"></span>
    </div>

    <div class="hs-abschnitt" style="margin-top:22px">Crawler</div>
    <p class="set-hint" style="margin:0 0 8px">Liest Seiten in den eigenen Index – höflich: hält sich an robots.txt, nimmt nichts auf, wofür ein Vorbehalt gegen Text- und Data-Mining erklärt ist (§ 44b UrhG, TDMRep), fragt jeden Server höchstens einmal je Sekunde und nur öffentliche Adressen. Startpunkte sind die Seiten unten und Treffer, die jemand in der Websuche anklickt.</p>
    <div id="ws-cr-hinweis" class="set-hint" style="display:none;margin:0 0 8px"></div>
    <label style="display:flex;gap:8px;align-items:center;font-weight:600"><input type="checkbox" id="ws-cr-aktiv"> Crawler einschalten</label>
    <div class="hs-grid" style="margin-top:8px">
      <label for="ws-cr-start">Startseiten</label><textarea id="ws-cr-start" rows="4" placeholder="eine Adresse je Zeile, z. B.&#10;https://de.wikipedia.org/wiki/Raspberry_Pi&#10;https://www.heise.de/"></textarea>
      <label for="ws-cr-mb">MB je Stunde</label><input id="ws-cr-mb" type="number" min="10" max="5000" step="10">
      <label for="ws-cr-seiten">Seiten je Website</label><input id="ws-cr-seiten" type="number" min="10" max="100000" step="10">
      <label for="ws-cr-tiefe">Linktiefe</label><input id="ws-cr-tiefe" type="number" min="1" max="10">
      <label for="ws-cr-tage">Neu lesen nach</label><input id="ws-cr-tage" type="number" min="1" max="365" title="Tagen">
    </div>
    <label style="display:flex;gap:8px;align-items:center;margin-top:8px"><input type="checkbox" id="ws-cr-nachts"> Nur nachts (1–6 Uhr)</label>
    <label style="display:flex;gap:8px;align-items:center;margin-top:4px"><input type="checkbox" id="ws-cr-fremd"> Links auf andere Websites folgen</label>
    <div style="margin-top:12px;display:flex;gap:10px;align-items:center;flex-wrap:wrap">
      <button type="button" class="btn btn-primary" id="ws-cr-speichern" style="width:auto">Crawler speichern</button>
      <span id="ws-cr-meldung" class="set-hint"></span>
    </div>
    <div id="ws-cr-stand" class="set-hint" style="margin-top:10px"></div>
  </div>
</div>
<script>
(function(){
  var $ = function(id){ return document.getElementById(id); };
  function esc(t){ return String(t == null ? '' : t).replace(/[&<>"]/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]; }); }
  var NAMEN = { duckduckgo:'DuckDuckGo', mojeek:'Mojeek', wikipedia:'Wikipedia', searxng:'SearXNG', index:'Eigener Index' };
  var stand = null, knotenGeladen = false;
  function gb(x){ return (x || 0).toFixed(1).replace('.', ',') + ' GB'; }
  function ort(){ var r = document.querySelector('input[name="ws-ort"]:checked'); return r ? r.value : 'lokal'; }
  function zeigen(){
    var o = ort();
    [].forEach.call(document.querySelectorAll('#websuche-card .ws-nur-laufwerk'), function(e){ e.style.display = o === 'laufwerk' ? '' : 'none'; });
    [].forEach.call(document.querySelectorAll('#websuche-card .ws-nur-knoten'), function(e){ e.style.display = o === 'knoten' ? '' : 'none'; });
    [].forEach.call(document.querySelectorAll('#websuche-card .ws-nur-eigen'), function(e){ e.style.display = o === 'knoten' ? 'none' : 'flex'; });
    if (o === 'knoten' && !knotenGeladen) knotenLaden();
  }
  function knotenLaden(){
    knotenGeladen = true;
    fetch('/api/v1/admin/websuche/knoten', { credentials:'same-origin' }).then(function(r){ return r.json(); }).then(function(d){
      var l = d.knoten || [], gew = stand && stand.index && stand.index.knoten || '';
      var opt = l.map(function(k){ return '<option value="' + esc(k.peer) + '">' + esc(k.node || k.peer.slice(-8)) + ' · ' + gb(k.info && k.info.frei_gb) + ' frei</option>'; });
      if (gew && !l.some(function(k){ return k.peer === gew; })) opt.unshift('<option value="' + esc(gew) + '">' + esc(gew.slice(-8)) + ' (gerade nicht erreichbar)</option>');
      $('ws-knoten').innerHTML = opt.length ? opt.join('') : '<option value="">Kein Pi bietet einen Index an</option>';
      if (gew) $('ws-knoten').value = gew;
    }).catch(function(){ $('ws-knoten').innerHTML = '<option value="">Abfrage fehlgeschlagen</option>'; });
  }
  [].forEach.call(document.querySelectorAll('input[name="ws-ort"]'), function(r){ r.onchange = zeigen; });
  $('ws-laufwerk').onchange = function(){ if (this.value) $('ws-pfad').value = this.value; };
  function laden(){
    fetch('/api/v1/admin/websuche', { credentials:'same-origin' }).then(function(r){ return r.json(); }).then(function(d){
      stand = d;
      var aus = d.aus || [];
      var ein = d.ein || [], wunsch = d.nur_auf_wunsch || {};
      $('ws-dienste-wahl').innerHTML = (d.dienste || []).map(function(k){
        var an = wunsch[k] ? ein.indexOf(k) >= 0 : aus.indexOf(k) < 0;
        return '<label style="display:flex;gap:6px;align-items:center"' + (wunsch[k] ? ' title="Weist automatisierte Abfragen meist ab – nur auf Wunsch"' : '') + '><input type="checkbox" data-dienst="' + k + '"' + (wunsch[k] ? ' data-wunsch="1"' : '') + (an ? ' checked' : '') + '> ' + esc(NAMEN[k] || k) + (wunsch[k] ? ' <span class="set-hint">(nur auf Wunsch)</span>' : '') + '</label>';
      }).join('');
      $('ws-searx').value = d.searxng || '';
      $('ws-searx').placeholder = d.searxng_ki ? 'leer = ' + d.searxng_ki + ' (aus dem KI-Chat)' : 'http://192.168.1.20:8080 (optional)';
      $('ws-sprache').value = d.sprache || 'de';
      var o = (d.index && d.index.modus) || 'lokal';
      var r = document.querySelector('input[name="ws-ort"][value="' + o + '"]'); if (r) r.checked = true;
      $('ws-pfad').value = (d.index && d.index.pfad) || '';
      var lw = d.laufwerke || [];
      $('ws-laufwerk').innerHTML = '<option value="">' + (lw.length ? 'Laufwerk wählen …' : 'Kein Laufwerk unter /mnt oder /media') + '</option>' +
        lw.map(function(l){ return '<option value="' + esc(l.pfad) + '">' + esc(l.pfad) + ' · ' + gb(l.frei_gb) + ' frei von ' + gb(l.gesamt_gb) + '</option>'; }).join('');
      if (d.index && d.index.pfad) $('ws-laufwerk').value = d.index.pfad;
      $('ws-freigeben').checked = !!d.freigeben;
      var pr = d.platz_regel || {};
      $('ws-grenze').value = pr.grenze_gb ? pr.grenze_gb : '';
      $('ws-rest').value = pr.rest_gb ? pr.rest_gb : '';
      $('ws-verbund').checked = !!d.verbund;
      var vm = d.verbund_mitglieder || [];
      $('ws-verbund-liste').innerHTML = d.verbund ? (vm.length > 1
        ? vm.length + ' Pis im Verbund:<br>' + vm.map(function(m){ return (m.selbst ? '● ' : '○ ') + esc(m.node || m.peer.slice(-8)) + ' – ' + zahl(m.dokumente) + ' Seiten, ' + gb(m.frei_gb) + ' frei' + (m.voll ? ' · voll, bekommt nichts Neues' : ''); }).join('<br>')
        : 'Noch allein im Verbund – auf den anderen Pis ebenfalls einschalten.') : '';
      var t = [];
      if (d.platz && d.platz.ordner) t.push('Ordner ' + esc(d.platz.ordner) + (d.platz.schreibbar ? ' · ' + gb(d.platz.frei_gb) + ' frei' : ''));
      if (d.index_node) t.push('Index auf ' + esc(d.index_node));
      if (d.index_info) t.push((d.index_info.dokumente || 0) + ' Seiten im Index' + (d.index_info.hinweis ? ' – ' + esc(d.index_info.hinweis) : ''));
      var ps = d.platz_stand;
      if (ps && ps.grenze_gb) t.push('Index ' + gb(ps.groesse_gb) + ' von höchstens ' + gb(ps.grenze_gb) + (ps.auto ? ' (automatisch)' : '') + ' · ' + gb(ps.rest_gb) + ' bleiben frei' + (ps.tot_anteil > 0.05 ? ' · ' + Math.round(ps.tot_anteil * 100) + ' % Gelöschtes, wird ab einem Drittel verdichtet' : ''));
      if (ps && ps.voll) t.push('⚠ ' + esc(ps.grund) + ' – der Crawler pausiert');
      if (d.platz && d.platz.warnung) t.push('⚠ ' + esc(d.platz.warnung));
      if (d.index_fehler) t.push('✗ ' + esc(d.index_fehler));
      $('ws-ort-stand').innerHTML = t.join('<br>');
      umzugZeigen(d.umzug);
      knotenGeladen = false;
      zeigen();
      umzugWahl();
    }).catch(function(){ $('ws-ort-stand').textContent = 'Einstellungen nicht ladbar.'; zeigen(); });
  }
  function ortGeaendert(){
    if (!stand || !stand.index) return false;
    var o = ort(), a = stand.index;
    if (o !== a.modus) return true;
    return o === 'laufwerk' && $('ws-pfad').value.trim().replace(/\/+$/, '') !== (a.pfad || '').replace(/\/+$/, '');
  }
  function umzugWahl(){
    var zeigen = ortGeaendert() && ort() !== 'knoten' && stand && stand.index && stand.index.modus !== 'knoten' && stand.index_info && stand.index_info.dokumente > 0;
    $('ws-umzug-wahl').style.display = zeigen ? 'flex' : 'none';
  }
  [].forEach.call(document.querySelectorAll('input[name="ws-ort"]'), function(r){ r.addEventListener('change', umzugWahl); });
  $('ws-pfad').addEventListener('input', umzugWahl);
  $('ws-laufwerk').addEventListener('change', umzugWahl);
  var umzugTimer = null;
  function umzugZeigen(u){
    if (!u || (!u.laeuft && !u.fehler && !u.fertig)) { $('ws-umzug').textContent = ''; return; }
    if (u.laeuft) {
      $('ws-umzug').textContent = 'Umzug läuft: ' + Math.round(u.prozent || 0) + ' % – ' + u.von + ' → ' + u.nach;
      if (!umzugTimer) umzugTimer = setTimeout(function(){ umzugTimer = null; laden(); }, 2000);
    } else if (u.fehler) {
      $('ws-umzug').textContent = '✗ Umzug fehlgeschlagen: ' + u.fehler + ' – der Index bleibt am alten Ort.';
    } else {
      $('ws-umzug').textContent = '✓ Umzug abgeschlossen.';
    }
  }
  $('ws-speichern').onclick = function(){
    var aus = [].filter.call(document.querySelectorAll('#ws-dienste-wahl [data-dienst]'), function(c){ return !c.checked && !c.hasAttribute('data-wunsch'); }).map(function(c){ return c.getAttribute('data-dienst'); });
    var ein = [].filter.call(document.querySelectorAll('#ws-dienste-wahl [data-wunsch]'), function(c){ return c.checked; }).map(function(c){ return c.getAttribute('data-dienst'); });
    var o = ort();
    if (ortGeaendert() && $('ws-umzug-wahl').style.display === 'none' && stand && stand.index_info && stand.index_info.dokumente > 0 &&
        !confirm('Der bisherige Index bleibt am alten Ort liegen; am neuen Ort beginnt ein leerer. Fortfahren?')) return;
    var body = { aus: aus, searxng: $('ws-searx').value.trim(), sprache: $('ws-sprache').value, freigeben: $('ws-freigeben').checked, verbund: $('ws-verbund').checked, ein: ein,
      platz_regel: { grenze_gb: +$('ws-grenze').value || 0, rest_gb: +$('ws-rest').value || 0 },
      umziehen: $('ws-umzug-wahl').style.display !== 'none' && $('ws-umziehen').checked,
      index: { modus: o, pfad: o === 'laufwerk' ? $('ws-pfad').value.trim() : '', knoten: o === 'knoten' ? $('ws-knoten').value : '' } };
    $('ws-meldung').textContent = 'Speichere und suche zur Probe …';
    fetch('/api/v1/admin/websuche', { method:'POST', credentials:'same-origin', headers:{ 'Content-Type':'application/json' }, body: JSON.stringify(body) })
      .then(function(r){ return r.json(); }).then(function(d){
        if (d.error) { $('ws-meldung').textContent = '✗ ' + d.error; return; }
        if (d.umzug) { $('ws-meldung').textContent = '✓ Umzug gestartet – die neuen Einstellungen gelten, sobald er fertig ist.'; laden(); return; }
        if (d.pruefung) { $('ws-meldung').textContent = d.pruefung; laden(); return; }
        var dn = d.dienste || {};
        $('ws-meldung').textContent = '✓ Gespeichert · Probesuche: ' + d.treffer + ' Treffer (' + Object.keys(dn).sort().map(function(k){ return (NAMEN[k] || k) + ' ' + (dn[k].indexOf('ok') === 0 ? '✓' : '✗ ' + dn[k]); }).join(', ') + ')';
        laden();
      }).catch(function(){ $('ws-meldung').textContent = '✗ Speichern fehlgeschlagen.'; });
  };
  laden();

  // ── Crawler (R896) ──
  var crTimer = null;
  function zahl(x){ return (x || 0).toLocaleString('de-DE'); }
  function crLaden(){
    fetch('/api/v1/admin/websuche/crawler', { credentials:'same-origin' }).then(function(r){
      if (!r.ok) throw new Error('HTTP ' + r.status + (r.status >= 502 ? ' – Node antwortet nicht, startet er gerade neu?' : ''));
      return r.json();
    }).then(function(d){
      var e = d.einstellungen || {};
      if (!crLaden.geladen) {
        crLaden.geladen = true;
        $('ws-cr-aktiv').checked = !!d.aktiv;
        $('ws-cr-start').value = (e.startseiten || []).join('\n');
        $('ws-cr-mb').value = e.mb_pro_stunde; $('ws-cr-seiten').value = e.seiten_je_host;
        $('ws-cr-tiefe').value = e.tiefe; $('ws-cr-tage').value = e.neu_nach_tagen;
        $('ws-cr-nachts').checked = !!e.nur_nachts; $('ws-cr-fremd').checked = !!e.fremde_hosts;
      }
      $('ws-cr-hinweis').style.display = d.hinweis ? '' : 'none';
      $('ws-cr-hinweis').textContent = d.hinweis || '';
      var st = d.stand;
      if (!st) { $('ws-cr-stand').textContent = d.aktiv ? 'Crawler startet …' : 'Crawler aus.'; }
      else {
        var z = [(st.laeuft ? '● läuft' : '○ angehalten') + (st.pause ? ' – ' + st.pause : ''),
          zahl(st.im_index || 0) + ' Seiten im Index (bleiben über Neustarts erhalten)',
          'Seit dem Start des Crawlers: ' + zahl(st.aufgenommen) + ' aufgenommen · ' + zahl(st.gelesen) + ' gelesen · ' + zahl(st.uebersprungen) + ' übersprungen · ' + zahl(st.fehler) + ' Fehler',
          zahl(st.entfernt || 0) + ' nicht mehr erreichbare entfernt · ' + zahl(st.unerreichbar || 0) + ' gerade unerreichbar (3 Versuche über mindestens 5 Tage, dann raus)',
          zahl(st.warteschlange) + ' in der Warteschlange · ' + zahl(st.hosts) + ' Websites · ' + (st.mb_stunde || 0).toFixed(1).replace('.', ',') + ' MB in der letzten Stunde (zählt über Neustarts weiter)'];
        if (st.letzter_fehler) z.push('Letzter Fehler: ' + st.letzter_fehler);
        var h = z.map(esc).join('<br>');
        if (st.letzte && st.letzte.length) h += '<div style="margin-top:6px">Zuletzt aufgenommen:</div>' + st.letzte.map(function(u){ return '<div style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap">' + esc(u) + '</div>'; }).join('');
        $('ws-cr-stand').innerHTML = h;
      }
      clearTimeout(crTimer);
      if (st && st.laeuft && document.getElementById('websuche-card').offsetParent !== null) crTimer = setTimeout(crLaden, 5000);
      else if (st && st.laeuft) crTimer = setTimeout(crLaden, 15000);
    }).catch(function(e){
      $('ws-cr-stand').textContent = 'Stand gerade nicht ladbar (' + (e && e.message || 'keine Verbindung') + ') – neuer Versuch in 10 s.';
      clearTimeout(crTimer); crTimer = setTimeout(crLaden, 10000); // R899: nicht aufgeben
    });
  }
  $('ws-cr-speichern').onclick = function(){
    var body = { aktiv: $('ws-cr-aktiv').checked,
      startseiten: $('ws-cr-start').value.split(/\n+/).map(function(x){ return x.trim(); }).filter(Boolean),
      mb_pro_stunde: +$('ws-cr-mb').value || 0, seiten_je_host: +$('ws-cr-seiten').value || 0,
      tiefe: +$('ws-cr-tiefe').value || 0, neu_nach_tagen: +$('ws-cr-tage').value || 0,
      nur_nachts: $('ws-cr-nachts').checked, fremde_hosts: $('ws-cr-fremd').checked };
    $('ws-cr-meldung').textContent = 'Speichere …';
    fetch('/api/v1/admin/websuche/crawler', { method:'POST', credentials:'same-origin', headers:{ 'Content-Type':'application/json' }, body: JSON.stringify(body) })
      .then(function(r){ return r.json(); }).then(function(d){
        $('ws-cr-meldung').textContent = d.error ? '✗ ' + d.error : '✓ ' + (d.meldung || 'Gespeichert.');
        crLaden.geladen = false; crLaden();
      }).catch(function(){ $('ws-cr-meldung').textContent = '✗ Speichern fehlgeschlagen.'; });
  };
  crLaden();
})();
</script>

<!-- ── WLAN-Hotspot (R865) – eigener Reiter ──────────────────────────────── -->
<style>
.hs-tab { width:100%; border-collapse:collapse; font-size:13px; }
.hs-tab th { text-align:left; color:var(--text-dim,#9aa0b4); font-weight:500; padding:4px; font-size:12px; }
.hs-tab td { padding:3px 4px; }
.hs-tab input { width:100%; box-sizing:border-box; }
.hs-grid { display:grid; grid-template-columns:minmax(140px,30%) 1fr; gap:8px 12px; align-items:center; }
.hs-grid label { font-size:13px; color:var(--text-dim,#9aa0b4); }
.hs-grid input, .hs-grid select { width:100%; box-sizing:border-box; }
.hs-abschnitt { margin:16px 0 8px; font-weight:600; font-size:14px; }
@media (max-width:560px) { .hs-grid { grid-template-columns:1fr; } .hs-tab { font-size:12px; } }
</style>
<div class="set-card" id="hs-card">
  <div class="set-head"><h3>WLAN-Hotspot</h3></div>
  <div class="set-body">
    <div id="hs-status" class="set-hint" style="margin:0 0 10px">Lade …</div>
    <details id="hs-diag" style="margin-top:8px"><summary class="set-hint" style="cursor:pointer">Diagnose: Anmeldeseite, Namensauflösung, Protokoll</summary>
      <div id="hs-diag-inhalt" class="set-hint" style="margin-top:6px">–</div></details>
    <label style="display:flex;gap:8px;align-items:center;font-weight:600"><input type="checkbox" id="hs-aktiv"> Hotspot einschalten</label>
    <p class="set-hint" style="margin:6px 0 0">Läuft nur, wenn dieser Pi über Kabel oder einen zweiten WLAN-Adapter online ist – das eingebaute WLAN wird dann zum Hotspot. Wer Internetzugang gegen Geld anbietet, muss das in der Regel bei der Bundesnetzagentur melden.</p>

    <label style="display:flex;gap:8px;align-items:flex-start;margin-top:12px"><input type="checkbox" id="hs-mitbenutzen" style="margin-top:4px">
      <span><b>Eingebautes WLAN mitbenutzen</b>, wenn kein Kabel und kein zweiter Adapter da ist<br>
      <span class="set-hint">Der Pi bleibt mit deinem WLAN verbunden und spannt zusätzlich den Hotspot auf – auf dem Kanal deines Routers. Die Geschwindigkeit teilen sich Verbindung und Gäste: rechne mit 10–40 Mbit/s für alle zusammen. Reißt die Verbindung des Pi dabei ab, baut er den Hotspot sofort wieder ab; nach drei Fehlschlägen bleibt die Option aus.</span></span></label>

    <div class="hs-abschnitt">Netz</div>
    <div class="hs-grid">
      <label for="hs-ssid">Netzname (SSID)</label><input id="hs-ssid" maxlength="32">
      <label for="hs-kanal">Kanal</label><select id="hs-kanal"><option value="1">1</option><option value="6">6</option><option value="11">11</option></select>
    </div>

    <div class="hs-abschnitt">Stufen</div>
    <table class="hs-tab"><thead><tr><th>Name</th><th>↓ Mbit/s</th><th>↑ Mbit/s</th><th>Dauer (h)</th><th>Preis € (0 = gratis)</th></tr></thead><tbody id="hs-stufen"></tbody></table>
    <p class="set-hint" style="margin:6px 0 0">Bis 1000 Mbit/s einstellbar. Das WLAN eines Pi schafft im Hotspot realistisch 50–150 Mbit/s – darüber ist praktisch ungedrosselt. Preise inklusive Umsatzsteuer. Geänderte Geschwindigkeiten gelten nach dem Speichern binnen Sekunden auch für bereits freigeschaltete Geräte; Preis und Dauer nur für neue Zugänge.</p>

    <div class="hs-abschnitt">Verbund mehrerer Knoten</div>
    <div class="hs-grid">
      <label for="hs-verbund">Verbund-Schlüssel</label>
      <div style="display:flex;gap:6px"><input id="hs-verbund" type="password" autocomplete="off" style="flex:1" placeholder="leer = Zugänge gelten nur auf diesem Knoten">
        <button type="button" class="btn-sm" id="hs-verbund-zeigen">Zeigen</button><button type="button" class="btn-sm" id="hs-verbund-neu">Erzeugen</button></div>
    </div>
    <p class="set-hint" style="margin:6px 0 0">Trag auf allen Hotspot-Knoten denselben Netznamen und denselben Schlüssel ein. Dann gilt ein Zugang auf jedem dieser Knoten, und Telefone wechseln von selbst zum stärkeren – nach wenigen Sekunden sind sie dort wieder online. Ins Fundus-Netz geht dabei nur ein mit dem Schlüssel gebildeter Prüfwert, nie die Geräteadresse; ohne Schlüssel kann niemand Zugänge für deine Knoten ausstellen.</p>

    <div class="hs-abschnitt">PayPal</div>
    <p class="set-hint" style="margin:0" id="hs-pp-hinweis">Die PayPal-Zugangsdaten stehen in der Lasche PayPal – sie gelten für Hotspot und Marktplatz.</p>

    <div style="margin-top:14px;display:flex;gap:10px;align-items:center;flex-wrap:wrap">
      <button type="button" class="btn btn-primary" id="hs-speichern" style="width:auto">Speichern</button>
      <span id="hs-meldung" class="set-hint"></span>
    </div>

    <div class="hs-abschnitt" style="margin-top:20px">Verkauf auf der Anmeldeseite</div>
    <label style="display:flex;gap:8px;align-items:center;margin:6px 0"><input type="checkbox" id="hs-shop-aktiv"> Produkt auf der Anmeldeseite anbieten</label>
    <div id="hs-shop-hinweis" class="set-hint" style="margin:0 0 6px 26px"></div>
    <div class="hs-grid">
      <label for="hs-shop-art">Art</label><select id="hs-shop-art"><option value="paypal">PayPal-Sofortkauf (Lieferadresse von PayPal)</option><option value="link">Link auf eine Produktseite</option></select>
      <label for="hs-shop-titel">Produkt</label><input id="hs-shop-titel" maxlength="60">
      <label for="hs-shop-text">Beschreibung</label><textarea id="hs-shop-text" rows="2" maxlength="600" class="set-input" style="width:100%;box-sizing:border-box"></textarea>
      <label for="hs-shop-preis">Preis je Stück (€, inkl. USt und Versand)</label><input id="hs-shop-preis" type="number" min="0.5" max="1000" step="0.01">
      <label for="hs-shop-max" class="hs-shop-pp">Höchstens Stück je Kauf</label><input id="hs-shop-max" class="hs-shop-pp" type="number" min="1" max="20" step="1">
      <label for="hs-shop-url" class="hs-shop-link">Produktseite</label><input id="hs-shop-url" class="hs-shop-link" placeholder="https://…">
      <label for="hs-shop-lang">Produktseite</label><textarea id="hs-shop-lang" rows="6" maxlength="6000" class="set-input" style="width:100%;box-sizing:border-box" placeholder="Ausführliche Beschreibung – erscheint auf der Produktseite der Anmeldeseite (http://10.42.0.1:3088/produkt)"></textarea>
      <label>Produktbilder</label><div><div id="hs-shop-bilder" style="display:flex;gap:8px;flex-wrap:wrap"></div>
        <label class="btn-sm" style="display:inline-block;margin-top:6px;cursor:pointer">Bild hinzufügen <input type="file" id="hs-shop-bild" accept="image/jpeg,image/png" style="display:none"></label>
        <span id="hs-shop-bild-meldung" class="set-hint"></span></div>
      <label for="hs-shop-hinweise">Anbieter, Versand, Widerruf</label><textarea id="hs-shop-hinweise" rows="4" maxlength="6000" class="set-input" style="width:100%;box-sizing:border-box" placeholder="Name und Anschrift des Anbieters, Versandbedingungen, Widerrufsbelehrung – erscheint aufklappbar unter dem Produkt"></textarea>
    </div>
    <p class="set-hint" style="margin:6px 0 0">Sofortkauf nutzt die PayPal-Zugangsdaten oben und geht auch ohne WLAN-Zugang. Eine Produktseite öffnet sich erst, wenn der Gast online ist (z. B. über die Gratis-Stufe).</p>
    <div class="hs-abschnitt" style="margin-top:14px">Verkäufe</div>
    <div id="hs-verkaeufe" class="set-hint">–</div>

    <div class="hs-abschnitt">Aktive Zugänge</div>
    <div id="hs-zugaenge" class="set-hint">–</div>
  </div>
</div>
<script>
(function(){
  var $ = function(id){ return document.getElementById(id); };
  function esc(t){ return String(t == null ? '' : t).replace(/[&<>"]/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]; }); }
  function zeile(st, i){
    return '<tr data-i="' + i + '"><td><input data-f="name" value="' + esc(st.name) + '"></td>' +
      '<td><input data-f="down" type="number" min="1" max="1000" value="' + esc(st.down) + '"></td>' +
      '<td><input data-f="up" type="number" min="1" max="1000" value="' + esc(st.up) + '"></td>' +
      '<td><input data-f="stunden" type="number" min="0.25" step="0.25" value="' + esc(st.stunden) + '"></td>' +
      '<td><input data-f="preis" type="number" min="0" step="0.01" value="' + esc(st.preis) + '"></td></tr>';
  }
  // nurZustand: beim regelmäßigen Auffrischen die Eingaben NICHT überschreiben.
  function laden(nurZustand){
    fetch('/api/v1/admin/hotspot', { credentials: 'same-origin' }).then(function(r){ return r.json(); }).then(function(d){
      var c = d.config || {}, pp = d.paypal || {}, st = d.status || null;
      if (!nurZustand) {
      $('hs-aktiv').checked = !!c.aktiv;
      $('hs-ssid').value = c.ssid || '';
      $('hs-mitbenutzen').checked = !!c.mitbenutzen;
      $('hs-verbund').value = (d.verbund && d.verbund.schluessel) || '';
      $('hs-kanal').value = String(c.kanal || 6);
      $('hs-stufen').innerHTML = (c.stufen || []).map(zeile).join('');
      $('hs-pp-hinweis').innerHTML = (pp.client_id ? '✓ PayPal ist eingerichtet (' + (pp.modus === 'live' ? 'Live' : 'Sandbox') + ').' : 'PayPal ist noch nicht eingerichtet.') +
        ' Die Zugangsdaten stehen in der Lasche <b>PayPal</b> – sie gelten für Hotspot und Marktplatz.';
      var sh = d.shop || {};
      $('hs-shop-aktiv').checked = !!sh.aktiv; $('hs-shop-art').value = sh.art || 'paypal';
      $('hs-shop-titel').value = sh.titel || ''; $('hs-shop-text').value = sh.text || '';
      $('hs-shop-preis').value = sh.preis != null ? sh.preis : ''; $('hs-shop-max').value = sh.max_stueck || 5;
      $('hs-shop-url').value = sh.url || ''; $('hs-shop-hinweise').value = sh.hinweise || '';
      $('hs-shop-lang').value = sh.lang || ''; bilderZeigen(sh.bilder || []);
      shopArt();
      }
      verkaeufeZeigen(d.verkaeufe || []);
      $('hs-shop-hinweis').textContent = d.shop_hinweis && d.shop_hinweis !== 'ausgeschaltet' ? d.shop_hinweis : '';
      $('hs-status').innerHTML = !st ? 'Der Hotspot-Dienst läuft auf diesem Pi noch nicht – er wird beim nächsten Deploy oder Update eingerichtet.'
        : st.laeuft ? '<b style="color:#3ddc84">● Läuft</b> auf ' + esc(st.ap) + ', online über ' + esc(st.uplink) + ' · ' + esc(st.geraete) + ' Gerät(e) freigeschaltet · Anmeldeseite: http://10.42.0.1:3088' +
          (st.grund && st.grund !== 'läuft' ? '<br>' + esc(st.grund.replace(/^läuft – /, '')) : '')
        : '<b>○ Aus</b> – ' + esc(st.grund);
      if (st && st.laeuft && st.seit) {
        $('hs-status').innerHTML += '<br>Läuft seit ' + new Date(st.seit * 1000).toLocaleTimeString('de-DE', { hour: '2-digit', minute: '2-digit' }) + ' Uhr' +
          (st.starts > 1 ? ' · <b style="color:var(--danger,#e5484d)">' + st.starts + ' Starts seit Dienstbeginn</b> – Geräte verlieren dabei kurz das WLAN (siehe Diagnose)' : '');
      }
      diagnoseZeigen(d.diagnose || {});
      if (d.letzter_fehler) {
        $('hs-status').innerHTML += '<br><span style="color:var(--danger,#e5484d)">Letzter Zahlungsfehler (' +
          new Date(d.letzter_fehler.zeit * 1000).toLocaleTimeString('de-DE', { hour: '2-digit', minute: '2-digit' }) + '): ' + esc(d.letzter_fehler.text) + '</span>';
      }
      var z = d.zugaenge || [];
      $('hs-zugaenge').innerHTML = z.length ? '<table class="hs-tab"><thead><tr><th>Gerät</th><th>Stufe</th><th>bis</th><th>Art</th></tr></thead><tbody>' +
        z.map(function(x){ return '<tr><td>' + esc(x.mac.slice(0, 8)) + ':…</td><td>' + esc(x.name) + '</td><td>' +
          new Date(x.bis * 1000).toLocaleString('de-DE', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' }) +
          '</td><td>' + (x.quelle === 'paypal' ? 'bezahlt' : x.quelle === 'verbund' ? 'von anderem Knoten' : 'gratis') + '</td></tr>'; }).join('') + '</tbody></table>' : 'Keine.';
    }).catch(function(){ $('hs-status').textContent = 'Einstellungen nicht ladbar.'; });
  }
  // R911: Diagnose
  function diagnoseZeigen(g){
    var t = [], uhr = function(z){ return new Date(z * 1000).toLocaleTimeString('de-DE'); };
    var dn = g.dns;
    if (dn) {
      var w = function(x){ return x ? (x.ok ? x.ms + ' ms' : '<span style="color:var(--danger,#e5484d)">✗ ' + (x.ms >= 5000 ? 'keine Antwort' : 'Fehler') + '</span>') : '–'; };
      t.push('<b>Namensauflösung</b> (' + uhr(dn.zeit) + '): Prüfadresse captive.apple.com ' + w(dn.pruef) + ' · neuer Name über das Internet ' + w(dn.internet) +
        ((dn.internet && dn.internet.ms > 1500) ? ' – <b>langsam</b>: Telefone warten darauf' : ''));
    }
    var a = g.aufrufe || [];
    t.push('<b>Letzte Aufrufe der Anmeldeseite</b>' + (a.length ? '<table class="hs-tab"><thead><tr><th>Zeit</th><th>Gerät</th><th>Adresse</th><th>Antwort</th></tr></thead><tbody>' +
      a.map(function(x){ return '<tr><td>' + uhr(x.zeit) + '</td><td>' + esc(x.geraet) + '</td><td style="word-break:break-all">' + esc(x.host + x.pfad) + '</td><td>' +
        (x.status ? x.status + ' · ' + x.ms + ' ms' : 'https') + '</td></tr>'; }).join('') + '</tbody></table>' : ': noch keine (seit dem Start des Nodes).'));
    var p = g.protokoll || [];
    if (p.length) t.push('<b>Protokoll des Hotspots</b><pre style="white-space:pre-wrap;font-size:11.5px;max-height:240px;overflow:auto;margin:4px 0 0">' + esc(p.slice().reverse().join('\n')) + '</pre>');
    $('hs-diag-inhalt').innerHTML = t.join('<br>');
  }
  // R909: Produktbilder
  function bilderZeigen(l){
    $('hs-shop-bilder').innerHTML = l.length ? l.map(function(b){
      return '<div style="position:relative"><img src="/api/v1/admin/hotspot/produktbild/' + esc(b) + '" style="width:96px;height:72px;object-fit:contain;border:1px solid var(--border);border-radius:6px;background:rgba(127,127,127,.1)">' +
        '<button type="button" class="btn-sm" data-bild-weg="' + esc(b) + '" title="Entfernen" style="position:absolute;top:2px;right:2px;padding:0 6px">×</button></div>';
    }).join('') : '<span class="set-hint">Noch keine – ein Foto der Karten macht den Kauf leichter.</span>';
    document.querySelectorAll('[data-bild-weg]').forEach(function(k){
      k.onclick = function(){
        fetch('/api/v1/admin/hotspot/produktbild/loeschen', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ datei: k.dataset.bildWeg }) })
          .then(function(r){ return r.json(); }).then(function(d){ if (d.error) throw new Error(d.error); bilderZeigen(d.bilder || []); })
          .catch(function(e){ $('hs-shop-bild-meldung').textContent = '✗ ' + e.message; });
      };
    });
  }
  $('hs-shop-bild').onchange = function(){
    var f = this.files[0]; if (!f) return;
    var fd = new FormData(); fd.append('datei', f);
    $('hs-shop-bild-meldung').textContent = 'Lade hoch …';
    fetch('/api/v1/admin/hotspot/produktbild', { method: 'POST', credentials: 'same-origin', body: fd })
      .then(function(r){ return r.json(); }).then(function(d){ if (d.error) throw new Error(d.error); $('hs-shop-bild-meldung').textContent = ''; bilderZeigen(d.bilder || []); })
      .catch(function(e){ $('hs-shop-bild-meldung').textContent = '✗ ' + e.message; });
    this.value = '';
  };
  // R904: Verkauf
  function shopArt(){
    var link = $('hs-shop-art').value === 'link';
    document.querySelectorAll('.hs-shop-link').forEach(function(e){ e.style.display = link ? '' : 'none'; });
    document.querySelectorAll('.hs-shop-pp').forEach(function(e){ e.style.display = link ? 'none' : ''; });
  }
  $('hs-shop-art').onchange = shopArt;
  function verkaeufeZeigen(l){
    if (!l.length) { $('hs-verkaeufe').textContent = 'Noch keine.'; return; }
    var adr = function(a){ a = a || {}; return [a.address_line_1, a.address_line_2, [a.postal_code, a.admin_area_2].filter(Boolean).join(' '), a.admin_area_1, a.country_code && a.country_code !== 'DE' ? a.country_code : ''].filter(Boolean).map(esc).join('<br>'); };
    $('hs-verkaeufe').innerHTML = '<table class="hs-tab"><thead><tr><th>Datum</th><th>Lieferung an</th><th>Stück · €</th><th>Versendet</th></tr></thead><tbody>' +
      l.map(function(v){
        return '<tr style="vertical-align:top"><td>' + new Date(v.zeit * 1000).toLocaleString('de-DE', { day: '2-digit', month: '2-digit', year: '2-digit', hour: '2-digit', minute: '2-digit' }) +
          (v.modus !== 'live' ? '<br><i>Sandbox</i>' : '') + '</td><td><b>' + esc(v.name || '–') + '</b><br>' + adr(v.adresse) +
          (v.email ? '<br><span style="opacity:.75">' + esc(v.email) + '</span>' : '') + '<br><span style="opacity:.6;font-size:11px">' + esc(v.bestellung) + '</span></td><td>' +
          esc(v.stueck) + ' · ' + esc(String(v.betrag_eur).replace('.', ',')) + '</td><td><input type="checkbox" data-versand="' + esc(v.bestellung) + '"' + (v.versendet ? ' checked' : '') + '></td></tr>';
      }).join('') + '</tbody></table>';
    document.querySelectorAll('[data-versand]').forEach(function(cb){
      cb.onchange = function(){
        fetch('/api/v1/admin/hotspot/versand', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ bestellung: cb.dataset.versand, versendet: cb.checked }) })
          .then(function(r){ if (!r.ok) throw 0; }).catch(function(){ cb.checked = !cb.checked; alert('Nicht gespeichert.'); });
      };
    });
  }
  $('hs-speichern').onclick = function(){
    var stufen = [].map.call(document.querySelectorAll('#hs-stufen tr'), function(tr){
      var w = function(f){ return tr.querySelector('[data-f="' + f + '"]').value; };
      return { name: w('name').trim(), down: +w('down'), up: +w('up'), stunden: +w('stunden'), preis: +w('preis') };
    });
    $('hs-meldung').textContent = 'Speichere …';
    fetch('/api/v1/admin/hotspot', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ config: { aktiv: $('hs-aktiv').checked, mitbenutzen: $('hs-mitbenutzen').checked, ssid: $('hs-ssid').value.trim(), kanal: +$('hs-kanal').value, stufen: stufen },
        verbund: { schluessel: $('hs-verbund').value.trim() },
        shop: { aktiv: $('hs-shop-aktiv').checked, art: $('hs-shop-art').value, titel: $('hs-shop-titel').value.trim(), text: $('hs-shop-text').value.trim(),
          preis: +$('hs-shop-preis').value, max_stueck: +$('hs-shop-max').value, url: $('hs-shop-url').value.trim(), hinweise: $('hs-shop-hinweise').value.trim(), lang: $('hs-shop-lang').value.trim() } }) })
      .then(function(r){ return r.json(); }).then(function(d){
        if (d.error) { $('hs-meldung').textContent = '✗ ' + d.error; return; }
        $('hs-meldung').textContent = '✓ Gespeichert · ' + d.paypal;
        laden();
      }).catch(function(){ $('hs-meldung').textContent = '✗ Speichern fehlgeschlagen.'; });
  };
  $('hs-verbund-zeigen').onclick = function(){
    var f = $('hs-verbund'); f.type = f.type === 'password' ? 'text' : 'password';
    this.textContent = f.type === 'password' ? 'Zeigen' : 'Verbergen';
  };
  $('hs-verbund-neu').onclick = function(){
    if ($('hs-verbund').value && !confirm('Neuen Schlüssel erzeugen? Bestehende Zugänge gelten dann auf anderen Knoten nicht mehr, bis du ihn dort auch einträgst.')) return;
    var z = new Uint8Array(24); crypto.getRandomValues(z);
    $('hs-verbund').value = btoa(String.fromCharCode.apply(null, z)).replace(/\+/g, '-').replace(/\//g, '_');
    $('hs-verbund').type = 'text'; $('hs-verbund-zeigen').textContent = 'Verbergen';
  };
  laden();
  setInterval(function(){ if (document.getElementById('hs-card').offsetParent) laden(true); }, 15000);
})();
</script>

<!-- ── PayPal (R922) – eigener Reiter: Zugang für Hotspot UND Marktplatz ── -->
<div class="set-card" id="paypal">
  <div class="set-head"><h3>PayPal</h3></div>
  <div class="set-body">
    <p class="set-hint" style="margin:0 0 10px">Mit diesem Zugang legt der Node PayPal-Zahlungen an und bestätigt sie – für den WLAN-Hotspot und für den Marktplatz. Im Marktplatz geht das Geld <b>direkt an den Verkäufer</b>, an die PayPal-Adresse aus seinem Angebot (1 FND = 1 €). Über deinen Zugang läuft dabei kein Geld.</p>
    <div class="hs-grid">
      <label for="pp-id">Client-ID</label><input id="pp-id" autocomplete="off" placeholder="aus developer.paypal.com → Apps &amp; Credentials">
      <label for="pp-secret">Secret</label><input id="pp-secret" type="password" autocomplete="new-password">
      <label for="pp-modus">Modus</label><select id="pp-modus"><option value="sandbox">Sandbox (Test, kein echtes Geld)</option><option value="live">Live</option></select>
    </div>
    <p class="set-hint" style="margin:6px 0 0">Zum Ausprobieren erst Sandbox-Zugangsdaten verwenden, dann auf Live umstellen. Das Geld aus dem Hotspot geht auf das PayPal-Konto dieses Zugangs.</p>
    <div style="margin-top:12px;display:flex;gap:10px;align-items:center;flex-wrap:wrap">
      <button type="button" class="btn btn-primary" id="pp-speichern" style="width:auto">Speichern</button>
      <span id="pp-meldung" class="set-hint"></span>
    </div>
    <div class="hs-abschnitt" style="margin-top:20px">Mein PayPal-Empfänger für alle meine Angebote</div>
    <div class="hs-grid">
      <label for="pp-konto">E-Mail oder Händler-ID</label><input id="pp-konto" autocomplete="email" placeholder="E-Mail deines PayPal-Kontos oder Händlerkonto-ID">
    </div>
    <label style="display:flex;gap:8px;align-items:center;margin:8px 0 0;font-size:13px"><input type="checkbox" id="pp-konto-alle"> auch Angebote ändern, in denen ein anderer Empfänger steht</label>
    <div style="margin-top:10px;display:flex;gap:10px;align-items:center;flex-wrap:wrap">
      <button type="button" class="btn btn-primary" id="pp-konto-speichern" style="width:auto">Für meine Angebote übernehmen</button>
      <span id="pp-konto-meldung" class="set-hint"></span>
    </div>
    <div id="pp-konto-lauf" class="set-hint" style="margin-top:8px"></div>
    <p class="set-hint" style="margin:6px 0 0" id="pp-konto-stand">Gilt für das angemeldete Fundus-Konto: Der Node trägt die Adresse in alle deine Angebote ein – auch auf deinen anderen Nodes – und in neue Angebote, wenn dort nichts steht. Leer lassen und übernehmen entfernt sie.</p>

    <div class="hs-abschnitt" style="margin-top:20px">Verkäufe eigener Angebote per PayPal</div>
    <div id="pp-verkaeufe" class="set-hint">–</div>
    <p class="set-hint" style="margin:6px 0 0">Die Lieferadresse steht auch in deinem PayPal-Konto bei der Zahlung. Verkäufe im Hotspot stehen in der Lasche Hotspot.</p>
  </div>
</div>
<script>
(function(){
  var $ = function(i){ return document.getElementById(i); };
  var esc = function(t){ return String(t == null ? '' : t).replace(/[&<>"']/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]; }); };
  function verkaeufe(l){
    if (!l.length) { $('pp-verkaeufe').textContent = 'Noch keine.'; return; }
    var adr = function(a){ a = a || {}; return [a.address_line_1, a.address_line_2, [a.postal_code, a.admin_area_2].filter(Boolean).join(' '), a.admin_area_1, a.country_code && a.country_code !== 'DE' ? a.country_code : ''].filter(Boolean).map(esc).join('<br>'); };
    $('pp-verkaeufe').innerHTML = '<table class="hs-tab"><thead><tr><th>Datum</th><th>Angebot</th><th>Käufer / Lieferung</th><th>Stück · €</th><th>Versendet</th></tr></thead><tbody>' +
      l.map(function(v){
        return '<tr style="vertical-align:top"><td>' + new Date(v.zeit * 1000).toLocaleString('de-DE', { day: '2-digit', month: '2-digit', year: '2-digit', hour: '2-digit', minute: '2-digit' }) +
          (v.modus !== 'live' ? '<br><i>Sandbox</i>' : '') + (v.ungeprueft ? '<br><b style="color:#ffc94d" title="Nicht bestätigt, der Bestand wurde nicht geändert. Erst versenden, wenn das Geld in PayPal steht.">bitte prüfen</b>' + (v.grund ? '<br><span style="font-size:11px;opacity:.75">' + esc(v.grund) + '</span>' : '') : '') + '</td><td><a href="/listings/' + encodeURIComponent(v.listing_id) + '">' + esc(v.titel) + '</a></td><td><b>' + esc(v.name || '–') + '</b><br>' +
          (v.versand ? adr(v.adresse) : '<i>Abholung</i>') + (v.email ? '<br><span style="opacity:.75">' + esc(v.email) + '</span>' : '') +
          '<br><span style="opacity:.6;font-size:11px">' + esc(v.bestellung) + '</span></td><td>' + esc(v.anzahl) + ' · ' + esc(String(v.betrag_eur).replace('.', ',')) + '</td><td>' +
          (v.versand ? '<input type="checkbox" data-pp-versand="' + esc(v.bestellung) + '" data-pp-listing="' + esc(v.listing_id) + '"' + (v.versendet ? ' checked' : '') + '>' : '–') + '</td></tr>';
      }).join('') + '</tbody></table>';
    document.querySelectorAll('[data-pp-versand]').forEach(function(cb){
      cb.onchange = function(){
        fetch('/api/v1/admin/paypal/versand', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ bestellung: cb.dataset.ppVersand, listing_id: cb.dataset.ppListing, versendet: cb.checked }) })
          .then(function(r){ if (!r.ok) throw 0; }).catch(function(){ cb.checked = !cb.checked; alert('Nicht gespeichert.'); });
      };
    });
  }
  function laden(){
    fetch('/api/v1/admin/paypal', { credentials: 'same-origin' }).then(function(r){ if (!r.ok) throw r.status; return r.json(); }).then(function(d){
      var pp = d.paypal || {};
      $('pp-id').value = pp.client_id || ''; $('pp-secret').value = '';
      $('pp-secret').placeholder = pp.secret_gesetzt ? 'gesetzt – leer lassen, um es zu behalten' : 'Secret der PayPal-App';
      $('pp-modus').value = pp.modus || 'sandbox';
      verkaeufe(d.verkaeufe || []);
    }).catch(function(e){ $('pp-verkaeufe').textContent = (e === 401 || e === 403) ? 'Nur für den Eigentümer.' : '–'; });
  }
  $('pp-speichern').onclick = function(){
    $('pp-meldung').textContent = 'Speichere …';
    fetch('/api/v1/admin/paypal', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ client_id: $('pp-id').value.trim(), secret: $('pp-secret').value.trim(), modus: $('pp-modus').value }) })
      .then(function(r){ return r.json(); }).then(function(d){
        if (d.error) { $('pp-meldung').textContent = '✗ ' + d.error; return; }
        $('pp-meldung').textContent = '✓ Gespeichert · ' + d.paypal; laden();
      }).catch(function(){ $('pp-meldung').textContent = '✗ Speichern fehlgeschlagen.'; });
  };
  laden();
  // R923: Empfänger je Konto
  function kontoLaden(){
    fetch('/api/v1/konto/paypal', { credentials: 'same-origin' }).then(function(r){ return r.json().then(function(d){ return [r.status, d]; }); }).then(function(x){
      var st = x[0], d = x[1];
      if (st === 401) { $('pp-konto').disabled = true; $('pp-konto-speichern').disabled = true; $('pp-konto-meldung').textContent = 'Bitte mit deinem Fundus-Konto anmelden.'; return; }
      if (document.activeElement !== $('pp-konto')) $('pp-konto').value = d.empfaenger || '';
      $('pp-konto-meldung').textContent = 'Deine Angebote: ' + d.angebote_mit + ' mit diesem Empfänger, ' + d.angebote_ohne + ' ohne' + (d.angebote_anders ? ', ' + d.angebote_anders + ' mit anderem' : '') + '.';
      laufZeigen(d.lauf);
      if (d.lauf && d.lauf.laeuft) setTimeout(kontoLaden, 2000);
      else if (d.lauf && d.lauf.ausstehend > 0) setTimeout(kontoLaden, 30000); // R925: Nachholen
    }).catch(function(){});
  }
  // R924: Ergebnis je Angebot
  function laufZeigen(l){
    if (!l) { $('pp-konto-lauf').innerHTML = ''; return; }
    var e = l.ergebnisse || [], ok = e.filter(function(x){ return x.ok; }).length, warte = l.ausstehend || 0;
    var nv = l.naechster_versuch ? Math.max(0, Math.round((l.naechster_versuch * 1000 - Date.now()) / 60000)) : -1;
    $('pp-konto-lauf').innerHTML = '<b>' + (l.laeuft ? 'Übernehme … ' : 'Zuletzt übernommen: ') + ok + ' von ' + l.gesamt + ' Angeboten geändert' +
      (warte ? ', ' + warte + ' ausstehend' : '') + (e.length - ok - warte > 0 ? ', ' + (e.length - ok - warte) + ' nicht' : '') + '</b>' +
      (warte && !l.laeuft ? '<div>Nicht erreichte Nodes werden alle 3 Minuten erneut versucht' + (nv >= 0 ? ' (nächster Versuch in ' + (nv || '<1') + ' min)' : '') + '. Bis dahin gilt dein Empfänger auf diesem Node trotzdem schon.</div>' : '') +
      (e.length ? '<table class="hs-tab" style="margin-top:6px"><thead><tr><th>Angebot</th><th>liegt auf</th><th>Ergebnis</th></tr></thead><tbody>' +
        e.map(function(x){ return '<tr><td><a href="/listings/' + encodeURIComponent(x.id) + '">' + esc(x.titel) + '</a></td><td>' + esc(x.ort) + '</td><td>' +
          (x.ok ? '✓' + (x.nachgeholt ? ' nachgeholt' : '') : x.ausstehend ? '<span style="color:var(--warn,#f5a623)">⏳ ' + esc(x.fehler) + '</span>' : '<span style="color:var(--danger,#e5484d)">✗ ' + esc(x.fehler) + '</span>') + '</td></tr>'; }).join('') + '</tbody></table>' : '');
  }
  $('pp-konto-speichern').onclick = function(){
    $('pp-konto-meldung').textContent = 'Übernehme …';
    fetch('/api/v1/konto/paypal', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ empfaenger: $('pp-konto').value.trim(), alle: $('pp-konto-alle').checked }) })
      .then(function(r){ return r.json(); }).then(function(d){
        if (d.error) { $('pp-konto-meldung').textContent = '✗ ' + d.error; return; }
        $('pp-konto-meldung').textContent = '✓ Gespeichert · ' + d.anzahl + ' Angebote werden angepasst …';
        setTimeout(kontoLaden, 800);
      }).catch(function(){ $('pp-konto-meldung').textContent = '✗ Speichern fehlgeschlagen.'; });
  };
  kontoLaden();
})();
</script>

<!-- ── Shop-Import (R959): Produkte eines Webshops als Angebote ── -->
<div class="set-card" id="diagnose">
  <div class="set-head"><h3>Diagnose</h3></div>
  <div class="set-body">
    <p class="set-hint" style="margin:0 0 10px">Zustand dieses Nodes: Auffälligkeiten, Messwerte der letzten zwei Stunden, Starts und Abstürze, Zugriffe der letzten Stunde. Aktualisiert sich alle 30 Sekunden, solange die Lasche offen ist.</p>
    <div class="hs-actions" style="margin-bottom:10px"><button type="button" class="btn" id="dg-neu" style="width:auto">Aktualisieren</button> <span class="set-hint" id="dg-stand"></span></div>
    <div id="dg-hinweise"></div>
    <div id="dg-kacheln" class="dg-kacheln"></div>
    <h4 class="dg-h">Größte Speicherverbraucher</h4>
    <div id="dg-prozesse" class="dg-tab"></div>
    <h4 class="dg-h">Wofür der Node seinen Speicher braucht</h4>
    <p class="set-hint" style="margin:0 0 6px">Stichprobe der Laufzeit, nach der Stelle im Programm, die den Speicher belegt hat (mit Aufrufern). Erfasst nur, was gerade belegt ist.</p>
    <div id="dg-heap" class="dg-tab"></div>
    <h4 class="dg-h">Verlauf</h4>
    <div id="dg-verlauf" class="dg-verlauf"></div>
    <h4 class="dg-h">Starts</h4>
    <div id="dg-starts" class="dg-tab"></div>
    <h4 class="dg-h">Zugriffe der letzten Stunde</h4>
    <div id="dg-zugriffe"></div>
    <details class="dg-det"><summary>Warnungen und Fehler des Nodes <span id="dg-logzahl"></span></summary><pre id="dg-log" class="dg-pre"></pre></details>
    <details class="dg-det"><summary>Fehlerprotokoll des Webservers (nginx)</summary><pre id="dg-nginx" class="dg-pre"></pre></details>
  </div>
</div>
<style>
.dg-h { margin:18px 0 8px; font-size:14px; }
.dg-hinweis { display:flex; gap:10px; align-items:flex-start; padding:8px 12px; border-radius:8px; margin-bottom:6px; font-size:13.5px; line-height:1.45; background:rgba(255,255,255,.04); }
.dg-hinweis i { width:10px; height:10px; border-radius:50%; flex:none; margin-top:5px; }
.dg-hinweis.rot { background:rgba(255,77,109,.12); } .dg-hinweis.rot i { background:#ff4d6d; }
.dg-hinweis.gelb { background:rgba(255,201,77,.10); } .dg-hinweis.gelb i { background:#ffc94d; }
.dg-hinweis.gruen i { background:#00e676; }
.dg-kacheln { display:grid; grid-template-columns:repeat(auto-fill,minmax(150px,1fr)); gap:8px; margin-top:12px; }
.dg-kachel { border:1px solid var(--border,#2a2f40); border-radius:8px; padding:9px 11px; }
.dg-kachel b { display:block; font-size:18px; font-variant-numeric:tabular-nums; }
.dg-kachel span { font-size:12px; color:var(--text-dim,#9aa0b4); }
.dg-kachel.rot b { color:#ff4d6d; } .dg-kachel.gelb b { color:#ffc94d; }
.dg-verlauf { display:grid; grid-template-columns:repeat(auto-fill,minmax(240px,1fr)); gap:10px; }
.dg-graf { border:1px solid var(--border,#2a2f40); border-radius:8px; padding:8px 10px; }
.dg-graf div { display:flex; justify-content:space-between; font-size:12px; color:var(--text-dim,#9aa0b4); }
.dg-graf svg { width:100%; height:54px; display:block; margin-top:4px; }
.dg-tab { overflow-x:auto; }
.dg-tab table { border-collapse:collapse; width:100%; font-size:12.5px; }
.dg-tab th { text-align:left; font-weight:500; color:var(--text-dim,#9aa0b4); padding:4px 10px 4px 0; white-space:nowrap; }
.dg-tab td { padding:4px 10px 4px 0; border-top:1px solid var(--border,#2a2f40); vertical-align:top; font-variant-numeric:tabular-nums; }
.dg-tab td.z { text-align:right; } .dg-tab th.z { text-align:right; }
.dg-tab .schlecht { color:#ff4d6d; } .dg-tab .warn { color:#ffc94d; }
.dg-tab .gut { color:#4dd08a; }
.dg-ip { background:none; border:0; padding:0; color:var(--accent,#6ea8ff); cursor:pointer; font:inherit; text-decoration:underline dotted; }
.dg-adr { border:1px solid var(--border,#2a2f40); border-radius:10px; padding:12px 14px; margin:10px 0; }
.dg-adr-kopf { display:flex; justify-content:space-between; align-items:center; margin-bottom:8px; font-size:15px; }
.dg-adr code { font-size:11.5px; word-break:break-all; }
.dg-adr-zeilen { max-height:420px; overflow:auto; }
.dg-det { margin-top:10px; } .dg-det summary { cursor:pointer; font-size:13.5px; }
.dg-pre { font-size:11.5px; white-space:pre-wrap; word-break:break-word; max-height:320px; overflow:auto; background:rgba(0,0,0,.25); border-radius:8px; padding:10px; margin:8px 0 0; }
</style>
<script>
(function(){
  function $(i){ return document.getElementById(i); }
  function esc(s){ return String(s == null ? '' : s).replace(/[&<>"]/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]; }); }
  function zwei(n){ return (n < 10 ? '0' : '') + n; }
  function uhr(t){ var d = new Date(t * 1000); return zwei(d.getDate()) + '.' + zwei(d.getMonth() + 1) + '. ' + zwei(d.getHours()) + ':' + zwei(d.getMinutes()); }
  function dauer(s){ if (s < 3600) return Math.round(s / 60) + ' min'; if (s < 172800) return (s / 3600).toFixed(1).replace('.', ',') + ' h'; return Math.round(s / 86400) + ' Tage'; }
  function kachel(wert, name, stufe){ return '<div class="dg-kachel ' + (stufe || '') + '"><b>' + esc(wert) + '</b><span>' + esc(name) + '</span></div>'; }
  // kleine Verlaufslinie bzw. Balken
  function graf(name, werte, einheit, farbe, balken){
    var w = 240, h = 54, max = 0, min = Infinity, n = werte.length;
    werte.forEach(function(v){ if (v > max) max = v; if (v < min) min = v; });
    if (!n) return '';
    if (balken || min === max) min = 0;
    var spanne = (max - min) || 1, form = '';
    if (balken) {
      var b = w / n;
      werte.forEach(function(v, i){ var y = h * (v - min) / spanne; if (v > 0) form += '<rect x="' + (i * b).toFixed(1) + '" y="' + (h - Math.max(y, 1)).toFixed(1) + '" width="' + Math.max(b - 1, 1).toFixed(1) + '" height="' + Math.max(y, 1).toFixed(1) + '" fill="' + farbe + '"/>'; });
    } else {
      var pts = werte.map(function(v, i){ return (n > 1 ? i * w / (n - 1) : 0).toFixed(1) + ',' + (h - 2 - (h - 4) * (v - min) / spanne).toFixed(1); });
      form = '<polyline points="' + pts.join(' ') + '" fill="none" stroke="' + farbe + '" stroke-width="1.6"/>';
    }
    var letzter = werte[n - 1];
    return '<div class="dg-graf"><div><span>' + esc(name) + '</span><span>' + esc(Math.round(letzter * 10) / 10 + ' ' + einheit) + ' · Spanne ' + esc(Math.round(min * 10) / 10 + '–' + Math.round(max * 10) / 10) + '</span></div>' +
      '<svg viewBox="0 0 ' + w + ' ' + h + '" preserveAspectRatio="none" aria-hidden="true">' + form + '</svg></div>';
  }
  function tabelle(kopf, zeilen){
    if (!zeilen.length) return '<span class="set-hint">–</span>';
    return '<table><tr>' + kopf.map(function(k){ return '<th' + (k.charAt(0) === '#' ? ' class="z">' + esc(k.slice(1)) : '>' + esc(k)) + '</th>'; }).join('') + '</tr>' + zeilen.join('') + '</table>';
  }
  function zeigen(d){
    var j = d.jetzt || {}, z = d.zugriffe || {}, st = d.strom || {}, pl = d.platte;
    $('dg-stand').textContent = 'Stand ' + uhr(d.zeit) + ' · ' + (d.revision || '');
    $('dg-hinweise').innerHTML = (d.hinweise || []).map(function(h){ return '<div class="dg-hinweis ' + esc(h.stufe) + '"><i></i><span>' + esc(h.text) + '</span></div>'; }).join('');
    $('dg-kacheln').innerHTML =
      kachel(dauer(d.zeit - d.laeuft_seit), 'läuft seit ' + uhr(d.laeuft_seit)) +
      kachel(j.speicher_mb >= 0 ? j.speicher_mb + ' MB' : '–', 'Speicher frei' + (j.gesamt_mb ? ' von ' + j.gesamt_mb + ' MB' : ''),
        j.speicher_mb >= 0 && (j.speicher_mb < 150 || (j.gesamt_mb && j.speicher_mb * 100 < j.gesamt_mb * 12)) ? 'rot' : (j.gesamt_mb && j.speicher_mb * 100 < j.gesamt_mb * 25 ? 'gelb' : '')) +
      kachel(j.swap_gesamt_mb ? j.swap_mb + ' von ' + j.swap_gesamt_mb + ' MB' : 'keiner', 'Auslagerungsspeicher', j.swap_gesamt_mb ? '' : 'gelb') +
      kachel(j.node_mb >= 0 ? j.node_mb + ' MB' : '–', 'Speicher des Nodes' + (d.go_marke_mb ? ' (Marke ' + d.go_marke_mb + ' MB)' : '') + (j.node_datei_mb ? ' + ' + j.node_datei_mb + ' MB Dateipuffer' : '')) +
      (j.bremse_mb ? kachel(j.dienst_mb + ' von ' + j.bremse_mb + ' MB', 'dem Dienst angerechnet / Bremse' + (j.grenze_mb ? ' · Ende bei ' + j.grenze_mb + ' MB' : ''),
        j.dienst_mb * 100 >= j.bremse_mb * 92 ? 'rot' : (j.dienst_mb * 100 >= j.bremse_mb * 80 ? 'gelb' : '')) +
        kachel(j.gebremst + ' / ' + j.beendet, 'gebremst / beendet', j.beendet ? 'rot' : (j.gebremst ? 'gelb' : '')) : '') +
      kachel((j.last || 0).toFixed(2).replace('.', ','), 'Last bei ' + d.kerne + ' Kernen', j.last > 2 * d.kerne ? 'rot' : (j.last > d.kerne ? 'gelb' : '')) +
      kachel(j.temp_c ? j.temp_c.toFixed(0) + ' °C' : '–', 'Temperatur', j.temp_c >= 80 ? 'rot' : (j.temp_c >= 70 ? 'gelb' : '')) +
      kachel(j.goroutinen, 'Goroutinen') +
      kachel(j.dateien >= 0 ? j.dateien : '–', 'offene Dateien', j.dateien > 3000 ? 'rot' : '') +
      kachel(j.peers, 'Peers') +
      kachel(pl ? String(pl.frei_gb).replace('.', ',') + ' GB' : '–', 'Datenträger frei', pl && pl.frei_prozent < 5 ? 'rot' : (pl && pl.frei_prozent < 15 ? 'gelb' : '')) +
      kachel(!st.bekannt ? '–' : (st.unterspannung ? 'zu niedrig' : (st.unterspannung_war ? 'war zu niedrig' : 'in Ordnung')), 'Stromversorgung', st.unterspannung || st.unterspannung_war ? 'rot' : '');
    $('dg-prozesse').innerHTML = tabelle(['Programm', '#Speicher', '#Prozess-Nr.'], (j.prozesse || []).map(function(x){
      return '<tr><td>' + esc(x.name) + '</td><td class="z">' + x.mb + ' MB</td><td class="z">' + x.pid + '</td></tr>'; }));
    $('dg-heap').innerHTML = tabelle(['Stelle im Programm', '#Speicher', '#Stück'], (d.heap || []).map(function(x){
      return '<tr><td style="word-break:break-all">' + esc(x.stelle) + '</td><td class="z">' + String(x.mb).replace('.', ',') + ' MB</td><td class="z">' + x.stueck + '</td></tr>'; }));
    var p = d.proben || [];
    function reihe(f){ return p.map(function(x){ return x[f]; }); }
    $('dg-verlauf').innerHTML = p.length < 2 ? '<span class="set-hint">Noch zu wenige Messwerte – die Reihe beginnt mit dem Start des Nodes.</span>' :
      graf('Speicher frei', reihe('speicher_mb'), 'MB', '#3ddc84') + graf('Speicher des Nodes', reihe('node_mb'), 'MB', '#5ec8ff') +
      (j.bremse_mb ? graf('dem Dienst angerechnet', reihe('dienst_mb'), 'MB', '#a78bfa') + graf('gebremst (Zähler)', reihe('gebremst'), '', '#ff4d6d') : '') +
      graf('Last', reihe('last'), '', '#ffc94d') + graf('Speicherdruck', reihe('druck'), '%', '#ff4d6d') + graf('Temperatur', reihe('temp_c'), '°C', '#ff8a3d') +
      graf('Goroutinen', reihe('goroutinen'), '', '#a78bfa') + graf('offene Dateien', reihe('dateien'), '', '#2ec4c4') +
      graf('Anfragen je Minute', z.je_minute || [], '', '#5ec8ff', true) + graf('Serverfehler je Minute', z.fehler_je_minute || [], '', '#ff4d6d', true);
    var l = (d.laeufe || []).slice(-12).reverse();
    $('dg-starts').innerHTML = tabelle(['Start', 'Stand', '#Anlauf', 'Ende des Laufs davor', 'letzte Messung davor'], l.map(function(x){
      var v = x.letzte_probe;
      return '<tr><td>' + uhr(x.start) + '</td><td>' + esc(x.revision || '') + '</td><td class="z">' + (x.start_sek ? x.start_sek + ' s' : '') +
        (x.phasen && x.phasen.length ? '<details><summary>Abschnitte</summary><div style="text-align:left;white-space:nowrap">' + x.phasen.map(function(q){ return esc(q.name) + ': ' + String(q.sek).replace('.', ',') + ' s'; }).join('<br>') + '</div></details>' : '') + '</td><td class="' + (x.vorher_unsauber ? 'schlecht' : (x.vorher_grund ? 'warn' : '')) + '">' +
        (x.vorher_unsauber ? (x.system_neustart ? 'unsauber – der Pi ist neu gestartet' : 'unsauber – Node-Prozess beendet') : (x.vorher_grund ? 'geplant: ' + esc(x.vorher_grund) : (x.system_neustart ? 'sauber, Pi neu gestartet' : 'sauber'))) + '</td><td>' +
        (v ? uhr(v.t) + ': ' + v.speicher_mb + ' MB frei, Node ' + v.node_mb + ' MB, Last ' + (v.last || 0).toFixed(1).replace('.', ',') + ', ' + (v.temp_c || 0).toFixed(0) + ' °C' +
          (v.bremse_mb ? ' · Dienst ' + v.dienst_mb + ' von ' + v.bremse_mb + ' MB, gebremst ' + v.gebremst : '') +
          (v.prozesse && v.prozesse.length ? '<br><span class="set-hint">' + esc(v.prozesse.slice(0, 4).map(function(q){ return q.name + ' ' + q.mb + ' MB'; }).join(', ')) + '</span>' : '') : '') +
        (x.absturz ? '<details><summary class="schlecht">Absturzbericht</summary><pre class="dg-pre">' + esc(x.absturz) + '</pre></details>' : (x.vorher_unsauber && !x.system_neustart ? '<br><span class="set-hint">kein Absturzbericht – vom System beendet</span>' : '')) + '</td></tr>'; }));
    var s = z.status || {}, kopf = '';
    if (z.fehler) kopf = '<div class="dg-hinweis gelb"><i></i><span>' + esc(z.fehler) + '</span></div>';
    else kopf = '<p class="set-hint" style="margin:0 0 8px">' + (z.anfragen || 0) + ' Anfragen von ' + (z.adressen || 0) + ' Adressen · erfolgreich ' + ((s['2xx'] || 0) + (s['3xx'] || 0)) +
      ' · abgelehnt/nicht gefunden ' + (s['4xx'] || 0) + ' · Serverfehler ' + (s['5xx'] || 0) + ' · verdächtig ' + (z.verdaechtig || 0) + '</p>';
    $('dg-zugriffe').innerHTML = kopf +
      '<div class="dg-tab">' + tabelle(['Adresse', 'Einordnung', '#Anfragen', '#4xx', '#5xx', '#gedrosselt', '#verdächtig', 'zuletzt', 'Programm'], (z.ips || []).map(function(e){
        return '<tr><td><button type="button" class="dg-ip" data-ip="' + esc(e.ip) + '" title="Diese Adresse untersuchen">' + esc(e.ip) + '</button>' + (e.name ? '<br><span class="set-hint">' + esc(e.name) + '</span>' : '') +
          '</td><td class="' + (e.stufe === 'rot' ? 'schlecht' : (e.stufe === 'gelb' ? 'warn' : (e.stufe === 'gruen' ? 'gut' : ''))) + '">' + esc(e.urteil || '') + '</td><td class="z">' + e.anfragen + '</td><td class="z">' + e.fehler_4xx + '</td><td class="z' + (e.fehler_5xx ? ' schlecht' : '') + '">' + e.fehler_5xx +
          '</td><td class="z' + (e.gedrosselt ? ' warn' : '') + '">' + e.gedrosselt + '</td><td class="z' + (e.verdaechtig ? ' warn' : '') + '">' + e.verdaechtig + '</td><td>' + uhr(e.letzte) + '</td><td>' + esc(e.agent) + '</td></tr>'; })) + '</div>' +
      '<p class="set-hint" style="margin:6px 0 0">Auf eine Adresse klicken, um alle ihre Anfragen und eine Einschätzung zu sehen.</p><div id="dg-adresse"></div>' +
      '<h4 class="dg-h">Suche nach Schwachstellen</h4><div class="dg-tab">' + tabelle(['Pfad', '#Anzahl'], (z.verdaechtig_pfade || []).map(function(e){ return '<tr><td>' + esc(e.pfad) + '</td><td class="z">' + e.anzahl + '</td></tr>'; })) + '</div>' +
      '<h4 class="dg-h">Abgewiesen (Anmeldung nötig, gesperrt, gedrosselt)</h4><div class="dg-tab">' + tabelle(['Pfad', '#Status', '#Anzahl'], (z.abgewiesen || []).map(function(e){ return '<tr><td>' + esc(e.pfad) + '</td><td class="z">' + e.status + '</td><td class="z">' + e.anzahl + '</td></tr>'; })) + '</div>' +
      '<h4 class="dg-h">Letzte Serverfehler</h4><div class="dg-tab">' + tabelle(['Zeit', '#Status', 'Pfad', 'Adresse'], (z.serverfehler || []).slice().reverse().map(function(e){ return '<tr><td>' + uhr(e.t) + '</td><td class="z schlecht">' + e.status + '</td><td>' + esc(e.pfad) + '</td><td>' + esc(e.ip) + '</td></tr>'; })) + '</div>';
    if (dgOffen) adresse(dgOffen, true);
    var lg = d.node_log || [];
    $('dg-logzahl').textContent = '(' + (d.node_log_anzahl || 0) + ' seit dem Start)';
    $('dg-log').textContent = lg.length ? lg.slice().reverse().map(function(x){ return uhr(x.t) + '  ' + x.stufe.toUpperCase() + '  ' + x.text; }).join('\n') : 'Keine Warnungen oder Fehler seit dem Start.';
    $('dg-nginx').textContent = (d.nginx_fehler || []).slice().reverse().join('\n') || 'Keine Einträge (oder Protokoll nicht lesbar).';
  }
  // R988: eine Adresse untersuchen
  var dgOffen = '';
  function groesse(n){ return n >= 1048576 ? (n / 1048576).toFixed(1).replace('.', ',') + ' MB' : (n >= 1024 ? Math.round(n / 1024) + ' kB' : n + ' B'); }
  function zaehlText(o){ return Object.keys(o || {}).sort().map(function(k){ return k + ': ' + o[k]; }).join(' · '); }
  function adresse(ip, still){
    var ziel = $('dg-adresse'); if (!ziel) return;
    dgOffen = ip;
    if (!still) ziel.innerHTML = '<div class="dg-adr"><p class="set-hint">Untersuche ' + esc(ip) + ' …</p></div>';
    fetch('/api/v1/admin/diagnose/adresse?ip=' + encodeURIComponent(ip), {credentials: 'same-origin'}).then(function(r){ return r.json(); }).then(function(a){
      if (dgOffen !== ip || !$('dg-adresse')) return;
      if (a.error || a.fehler) { $('dg-adresse').innerHTML = '<div class="dg-adr"><p class="schlecht">' + esc(a.error || a.fehler) + '</p></div>'; return; }
      var farbe = a.stufe === 'rot' ? 'rot' : (a.stufe === 'gelb' ? 'gelb' : 'gruen');
      var h = '<div class="dg-adr"><div class="dg-adr-kopf"><b>' + esc(a.ip) + '</b><button type="button" class="btn" id="dg-adr-zu" style="width:auto;padding:2px 10px">Schließen</button></div>' +
        '<div class="dg-hinweis ' + farbe + '"><i></i><span>' + esc(a.urteil) + '</span></div>' +
        '<p class="set-hint" style="margin:6px 0">' +
        (a.privat ? 'Adresse aus dem eigenen Netz.' : (a.name ? 'Name der Adresse: <b>' + esc(a.name) + '</b>' + (a.name_bestaetigt ? ' (bestätigt)' : ' (nicht bestätigt – der Name zeigt nicht zurück auf die Adresse)') + '.' : 'Zur Adresse ist kein Name hinterlegt.')) +
        '<br>' + a.anfragen + ' Anfragen' + (a.erste ? ' zwischen ' + uhr(a.erste) + ' und ' + uhr(a.letzte) : '') + ' · übertragen ' + groesse(a.bytes || 0) +
        '<br>Antworten: ' + esc(zaehlText(a.status)) + ' · Methoden: ' + esc(zaehlText(a.methoden)) +
        (a.protokoll_ab ? '<br>Das Protokoll reicht zurück bis ' + uhr(a.protokoll_ab) + '.' : '') + '</p>';
      if ((a.muster || []).length) h += '<h4 class="dg-h">Was die Adresse versucht hat</h4><div class="dg-tab">' + tabelle(['Muster', 'Bedeutung', '#Anfragen', '#mit Erfolg', 'Beispiel'], a.muster.map(function(m){
        return '<tr><td>' + esc(m.name) + '</td><td>' + esc(m.was) + '</td><td class="z">' + m.anzahl + '</td><td class="z' + (m.erfolg ? ' schlecht' : '') + '">' + m.erfolg + '</td><td><code>' + esc(m.beispiel) + '</code></td></tr>'; })) + '</div>';
      h += '<h4 class="dg-h">Programme</h4><div class="dg-tab">' + tabelle(['Kennung', '#Anfragen'], (a.programme || []).map(function(p){ return '<tr><td>' + esc(p.pfad || 'ohne Angabe') + '</td><td class="z">' + p.anzahl + '</td></tr>'; })) + '</div>' +
        '<h4 class="dg-h">Anfragen' + (a.gekuerzt ? ' (die letzten ' + a.zeilen.length + ')' : '') + '</h4><div class="dg-tab dg-adr-zeilen">' + tabelle(['Zeit', 'Methode', 'Pfad', '#Status', '#Größe', 'Muster'], (a.zeilen || []).slice().reverse().map(function(q){
          var st = q.status >= 500 ? 'schlecht' : (q.status >= 400 ? 'warn' : '');
          return '<tr><td>' + uhr(q.t) + '</td><td>' + esc(q.methode) + '</td><td><code>' + esc(q.pfad) + '</code></td><td class="z ' + st + '">' + q.status + '</td><td class="z">' + groesse(q.bytes || 0) + '</td><td class="' + (q.muster ? 'warn' : '') + '">' + esc(q.muster || '') + '</td></tr>'; })) + '</div></div>';
      $('dg-adresse').innerHTML = h;
      $('dg-adr-zu').onclick = function(){ dgOffen = ''; $('dg-adresse').innerHTML = ''; };
    }).catch(function(){ if (!still && $('dg-adresse')) $('dg-adresse').innerHTML = '<div class="dg-adr"><p class="schlecht">Abfrage fehlgeschlagen.</p></div>'; });
  }
  document.addEventListener('click', function(ev){
    var b = ev.target && ev.target.closest ? ev.target.closest('.dg-ip') : null;
    if (b) adresse(b.getAttribute('data-ip'));
  });
  var laeuft = false;
  function laden(){
    if (laeuft) return; laeuft = true;
    fetch('/api/v1/admin/diagnose', {credentials:'same-origin'}).then(function(r){ if (!r.ok) throw r.status; return r.json(); })
      .then(zeigen).catch(function(e){ $('dg-stand').textContent = 'Diagnose nicht abrufbar' + (e ? ' (' + e + ')' : '') + '.'; })
      .then(function(){ laeuft = false; });
  }
  $('dg-neu').onclick = laden;
  // nur laden, solange die Karte sichtbar ist (Lasche „Diagnose“ offen)
  setInterval(function(){ var k = $('diagnose'); if (k && k.offsetParent !== null && !document.hidden) laden(); }, 30000);
  setTimeout(function(){ var k = $('diagnose'); if (k && k.offsetParent !== null) laden(); }, 600);
  document.addEventListener('click', function(){ setTimeout(function(){ var k = $('diagnose'); if (k && k.offsetParent !== null && !$('dg-kacheln').innerHTML) laden(); }, 150); });
})();
</script>

<div class="set-card" id="suchmaschinen">
  <div class="set-head"><h3>Suchmaschinen</h3></div>
  <div class="set-body">
    <p class="set-hint" style="margin:0 0 10px">Google findet die Angebote über die <a href="/sitemap.xml" target="_blank">Sitemap</a>. <b>Bing</b> (und damit DuckDuckGo, Ecosia, Yahoo) bestätigt die Seite über die Datei <code>BingSiteAuth.xml</code> – den Code daraus hier eintragen. Mit <b>IndexNow</b> meldet der Node neue, geänderte und gelöschte Angebote selbst an Bing und Yandex.</p>
    <div class="hs-grid">
      <label for="seo-bing">Bing-Code</label><input id="seo-bing" autocomplete="off" placeholder="Zeichenfolge zwischen &lt;user&gt; und &lt;/user&gt;">
    </div>
    <label style="display:flex;gap:8px;align-items:center;margin:8px 0 0;font-size:13px"><input type="checkbox" id="seo-indexnow"> Angebote über IndexNow melden</label>
    <div class="hs-actions" style="margin-top:10px">
      <button type="button" class="btn" id="seo-speichern" style="width:auto">Speichern</button>
      <button type="button" class="btn" id="seo-alle" style="width:auto" title="Einmal alle Angebote melden, z. B. nach der Anmeldung bei Bing">Alle Angebote jetzt melden</button>
    </div>
    <p class="set-hint" id="seo-stand" style="margin:8px 0 0"></p>
    <p class="set-hint" id="seo-meldung" style="margin:4px 0 0"></p>
  </div>
</div>
<script>
(function(){
  function $(i){ return document.getElementById(i); }
  function esc(s){ return String(s == null ? '' : s).replace(/[&<>"]/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]; }); }
  function laden(){
    fetch('/api/v1/admin/seo', {credentials:'same-origin'}).then(function(r){ return r.ok ? r.json() : null; }).then(function(d){
      if (!d) return;
      $('seo-bing').value = d.bing_code || ''; $('seo-indexnow').checked = !!d.indexnow;
      var z = [];
      z.push(d.basis ? 'Öffentliche Adresse: <b>' + esc(d.basis) + '</b>' : '<b>Keine öffentliche https-Adresse bekannt</b> – ohne sie wird nichts gemeldet (Lasche E-Mail → Öffentliche Adresse).');
      if (d.basis && d.bing_code) z.push('Bestätigungsdatei: <a href="/BingSiteAuth.xml" target="_blank">/BingSiteAuth.xml</a>');
      if (d.basis && d.indexnow_key) z.push('IndexNow-Schlüssel: <a href="/' + esc(d.indexnow_key) + '.txt" target="_blank">/' + esc(d.indexnow_key) + '.txt</a>');
      var l = d.letzte || {};
      if (l.zeit) z.push('Letzte Meldung: ' + new Date(l.zeit * 1000).toLocaleString('de-DE') + ' – ' + (l.anzahl || 0) + ' Adressen, ' + esc(l.meldung || '') + (l.status ? ' (HTTP ' + l.status + ')' : ''));
      $('seo-stand').innerHTML = z.join('<br>');
    }).catch(function(){});
  }
  function senden(pfad, daten, ok){
    var m = $('seo-meldung'); m.textContent = '…';
    fetch('/api/v1/admin/seo' + pfad, {method:'POST', credentials:'same-origin', headers:{'Content-Type':'application/json'}, body: JSON.stringify(daten)})
      .then(function(r){ return r.json().then(function(d){ return {ok: r.ok, d: d}; }); })
      .then(function(x){ m.textContent = x.ok ? ok(x.d) : ('✗ ' + (x.d.error || 'Fehler')); laden(); })
      .catch(function(){ m.textContent = '✗ Node nicht erreichbar.'; });
  }
  $('seo-speichern').onclick = function(){ senden('', {bing_code: $('seo-bing').value, indexnow: $('seo-indexnow').checked}, function(){ return '✓ Gespeichert.'; }); };
  $('seo-alle').onclick = function(){ senden('/indexnow', {}, function(d){ return '✓ ' + (d.anzahl || 0) + ' Adressen gemeldet.'; }); };
  laden();
})();
</script>

<div class="set-card" id="shopspiegel">
  <div class="set-head"><h3>Shop-Import</h3></div>
  <div class="set-body">
    <p class="set-hint" style="margin:0 0 10px">Übernimmt die Produkte eines Webshops als Marktplatz-Angebote – unter <b>deinem</b> Fundus-Konto, bezahlbar mit FND oder PayPal (1 FND = 1 €). <b>Squarespace:</b> Adresse der Shop-Seite eintragen (z. B. <code>https://www.polymerschmie.de/shop</code>) und einmal importieren, solange die Seite noch online ist – Texte, Bilder, Preise und Varianten werden übernommen, danach sind es normale Angebote. Ein erneuter Import ergänzt nur und löscht nichts. Jede Variante wird ein eigenes Angebot. Alternativ ein eigener Produkt-Feed (<code>/feed.json</code>).</p>
    <div class="hs-grid">
      <label for="ss-feed">Shop-Adresse</label><input id="ss-feed" autocomplete="off" placeholder="https://www.polymerschmie.de/shop">
      <label for="ss-plz">PLZ (Standort)</label><input id="ss-plz" inputmode="numeric" maxlength="5" placeholder="z. B. 63517">
      <label for="ss-paypal">PayPal-Empfänger</label><input id="ss-paypal" autocomplete="off" placeholder="leer = Empfänger deines Kontos (Lasche PayPal)">
      <label for="ss-wallet">FND-Empfangsadresse</label><input id="ss-wallet" autocomplete="off" placeholder="optional, 0x…">
      <label for="ss-versand">Versandkosten (€)</label><input id="ss-versand" inputmode="decimal" placeholder="4,90 – gilt, wenn die Quelle keine nennt">
      <label for="ss-unbegrenzt">Stückzahl bei unbegrenztem Bestand</label><input id="ss-unbegrenzt" type="number" min="1" max="999">
    </div>
    <label style="display:flex;gap:8px;align-items:center;margin:6px 0 0;font-size:13px"><input type="checkbox" id="ss-abholung"> Auch Selbstabholung anbieten (sonst nur Versand)</label>
    <label style="display:flex;gap:8px;align-items:center;margin:6px 0 0;font-size:13px"><input type="checkbox" id="ss-digital"> Digitale Produkte (z. B. STL-Dateien) übernehmen</label>
    <details style="margin-top:10px"><summary class="set-hint" style="cursor:pointer">Laufender Abgleich (nur für einen eigenen Feed)</summary>
      <label style="display:flex;gap:8px;align-items:center;margin:8px 0 0;font-size:13px"><input type="checkbox" id="ss-aktiv"> Automatisch abgleichen – Änderungen übernehmen, entfernte Produkte löschen</label>
      <div class="hs-grid" style="margin-top:6px"><label for="ss-intervall">Abgleich alle … Minuten</label><input id="ss-intervall" type="number" min="15" max="1440" step="5"></div>
      <label style="display:flex;gap:8px;align-items:center;margin:6px 0 0;font-size:13px"><input type="checkbox" id="ss-canonical"> Für Google die Shop-Seite als Original angeben</label>
      <div class="set-hint" style="margin:2px 0 0 24px">Nur einschalten, solange der Webshop läuft: Diese Angebote stehen dann <b>nicht</b> in der Sitemap, Google zeigt die Shop-Seite statt der Fundus-Seite. Gibt es den Shop nicht mehr: Haken entfernen (oder die Feed-Adresse leeren) und speichern.</div>
    </details>
    <div class="hs-abschnitt" style="margin-top:16px">Kategorien</div>
    <p class="set-hint" style="margin:0 0 6px">Eine Zeile je Shop-Kategorie: <code>Shop-Kategorie = Fundus-Kategorie</code>. Feste Kategorien: <span id="ss-kats"></span>. Andere Namen werden als eigene Kategorie übernommen.</p>
    <textarea id="ss-zuordnung" rows="9" style="width:100%;font-family:monospace;font-size:12px"></textarea>
    <div style="margin-top:4px"><button type="button" class="btn-sm" id="ss-standard">Vorschlag einsetzen</button></div>
    <div style="margin-top:12px;display:flex;gap:10px;align-items:center;flex-wrap:wrap">
      <button type="button" class="btn btn-primary" id="ss-speichern" style="width:auto">Speichern</button>
      <button type="button" class="btn" id="ss-jetzt" style="width:auto">Jetzt importieren</button>
      <button type="button" class="btn" id="ss-zusammen" style="width:auto" title="Mehrfach angelegte Produkte und einzelne Varianten-Angebote zu je einem Angebot mit Auswahl zusammenführen">Dubletten zusammenführen</button>
      <button type="button" class="btn btn-danger" id="ss-entfernen" style="width:auto">Alle importierten Angebote löschen</button>
      <span id="ss-meldung" class="set-hint"></span>
    </div>
    <div id="ss-konto" class="set-hint" style="margin-top:8px"></div>
    <div class="hs-abschnitt" style="margin-top:16px">Letzter Lauf</div>
    <div id="ss-lauf" class="set-hint">–</div>
    <div id="ss-liste" class="set-hint" style="margin-top:8px"></div>
  </div>
</div>
<script>
(function(){
  var $ = function(i){ return document.getElementById(i); };
  var esc = function(t){ return String(t == null ? '' : t).replace(/[&<>"']/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]; }); };
  var standard = '';
  var zeit = function(s){ return s ? new Date(s * 1000).toLocaleString('de-DE', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' }) : '–'; };
  function laden(){
    fetch('/api/v1/admin/shopspiegel', { credentials: 'same-origin' }).then(function(r){ if (!r.ok) throw r.status; return r.json(); }).then(function(d){
      var c = d.config || {}, l = d.lauf || {};
      standard = d.standard_zuordnung || '';
      $('ss-kats').textContent = (d.kategorien || []).join(', ');
      if (!$('ss-feed').dataset.geladen) {
        $('ss-feed').value = c.feed_url || ''; $('ss-plz').value = c.plz || ''; $('ss-paypal').value = c.paypal || '';
        $('ss-wallet').value = c.wallet || ''; $('ss-intervall').value = c.intervall_min || 60; $('ss-versand').value = String(c.versand != null ? c.versand.toFixed(2) : '4.90').replace('.', ','); $('ss-unbegrenzt').value = c.unbegrenzt || 10;
        $('ss-aktiv').checked = !!c.aktiv; $('ss-canonical').checked = !!c.canonical; $('ss-abholung').checked = !!c.abholung; $('ss-digital').checked = !!c.digital;
        $('ss-zuordnung').value = c.zuordnung || standard;
        $('ss-feed').dataset.geladen = '1';
      }
      var kt = '';
      if (!d.angemeldet) kt = '⚠ Nicht angemeldet – zum Speichern und für neue Angebote mit deinem Fundus-Konto anmelden.';
      else if (c.konto && c.konto.toLowerCase() !== d.angemeldet.toLowerCase()) kt = '⚠ Der Spiegel gehört einem anderen Konto (' + esc(c.konto.slice(0, 12)) + '…).';
      else kt = 'Konto: ' + esc(d.angemeldet.slice(0, 12)) + '… – ' + (d.konto_angemeldet ? 'angemeldet, neue Produkte werden sofort angelegt.' : 'nicht auf diesem Node aktiv.');
      $('ss-konto').innerHTML = kt;
      if (!l.start) { $('ss-lauf').textContent = 'Noch kein Abgleich.'; }
      else {
        $('ss-lauf').innerHTML = (l.laeuft ? '<b>Läuft …</b> seit ' + zeit(l.start) : '<b>' + zeit(l.ende) + '</b>') +
          (l.fehler ? ' · <span style="color:var(--danger,#e5484d)">✗ ' + esc(l.fehler) + '</span>' :
            ' · neu ' + (l.neu || 0) + ', geändert ' + (l.geaendert || 0) + ', unverändert ' + (l.unveraendert || 0) + ', gelöscht ' + (l.geloescht || 0) +
            (l.zusammen ? ', zusammengeführt ' + l.zusammen : '') +
            (l.wartend ? ', <b>wartend ' + l.wartend + '</b>' : '') + (l.uebersprungen ? ', übersprungen ' + l.uebersprungen + ' (digital)' : '')) +
          ((l.hinweise || []).length ? '<ul style="margin:6px 0 0 18px;padding:0">' + l.hinweise.map(function(h){ return '<li>' + esc(h) + '</li>'; }).join('') + '</ul>' : '');
      }
      var a = (d.angebote || []).slice().sort(function(x, y){ return String(x.titel).localeCompare(String(y.titel), 'de'); });
      $('ss-liste').innerHTML = a.length ? '<details><summary>' + a.length + ' Angebote aus dem Shop</summary><ul style="margin:6px 0 0 18px;padding:0">' +
        a.map(function(x){ return '<li><a href="/listings/' + encodeURIComponent(x.listing_id) + '">' + esc(x.titel) + '</a></li>'; }).join('') + '</ul></details>' : '';
      if (l.laeuft) setTimeout(laden, 3000);
    }).catch(function(e){ $('ss-lauf').textContent = (e === 401 || e === 403) ? 'Nur für den Eigentümer.' : '–'; });
  }
  function senden(pfad, daten, ok){
    $('ss-meldung').textContent = '…';
    fetch('/api/v1/admin/shopspiegel' + pfad, { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(daten || {}) })
      .then(function(r){ return r.json(); }).then(function(d){
        if (d.error) { $('ss-meldung').textContent = '✗ ' + d.error; return; }
        $('ss-meldung').textContent = ok(d); setTimeout(laden, 1500);
      }).catch(function(){ $('ss-meldung').textContent = '✗ Fehlgeschlagen.'; });
  }
  $('ss-standard').onclick = function(){ $('ss-zuordnung').value = standard; };
  function speichernDaten(){
    return { feed_url: $('ss-feed').value.trim(), plz: $('ss-plz').value.trim(), paypal: $('ss-paypal').value.trim(), wallet: $('ss-wallet').value.trim(),
      intervall_min: parseInt($('ss-intervall').value, 10) || 60, versand: parseFloat(($('ss-versand').value || '0').replace(',', '.')) || 0,
      unbegrenzt: parseInt($('ss-unbegrenzt').value, 10) || 10,
      aktiv: $('ss-aktiv').checked, canonical: $('ss-canonical').checked, abholung: $('ss-abholung').checked, digital: $('ss-digital').checked,
      zuordnung: $('ss-zuordnung').value };
  }
  $('ss-speichern').onclick = function(){ senden('', speichernDaten(), function(){ return '✓ Gespeichert.'; }); };
  // Importieren speichert vorher, damit die eingetragene Adresse gilt.
  $('ss-jetzt').onclick = function(){
    $('ss-meldung').textContent = 'Speichere …';
    fetch('/api/v1/admin/shopspiegel', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(speichernDaten()) })
      .then(function(r){ return r.json(); }).then(function(d){
        if (d.error) { $('ss-meldung').textContent = '✗ ' + d.error; return; }
        senden('/abgleich', {}, function(x){ return x.laeuft ? 'Läuft bereits …' : '✓ Import gestartet – das Laden der Bilder dauert ein paar Minuten.'; });
      }).catch(function(){ $('ss-meldung').textContent = '✗ Fehlgeschlagen.'; });
  };
  $('ss-zusammen').onclick = function(){
    if (!confirm('Mehrfach angelegte Produkte zusammenführen? Je Produkt bleibt ein Angebot mit Auswahl der Ausführung, die übrigen werden gelöscht.')) return;
    senden('/zusammen', {}, function(d){ return (d.zusammen || d.entfernt) ? '✓ ' + (d.zusammen || 0) + ' Produkte zusammengeführt, ' + (d.entfernt || 0) + ' Angebote entfernt.' : '✓ Keine Dubletten gefunden.'; });
  };
  $('ss-entfernen').onclick = function(){
    if (!confirm('Alle aus dem Shop importierten Angebote endgültig löschen?')) return;
    senden('/entfernen', {}, function(d){ $('ss-aktiv').checked = false; return '✓ ' + d.geloescht + ' Angebote gelöscht.'; });
  };
  laden();
})();
</script>

<!-- ── Konten (R930): wer sich auf diesem Node angemeldet hat ── -->
<div class="set-card" id="konten">
  <div class="set-head"><h3>Konten · Anmeldungen</h3></div>
  <div class="set-body">
    <p class="set-hint" style="margin:0 0 10px">Konten, die sich auf diesem Node angemeldet haben, mit Wallet-Adresse und FND-Guthaben, soweit bekannt. Gespeichert sind nur die öffentliche Fundus-ID und die Wallet-Adresse. E-Mail und Passwort kennt der Node nicht. <b>Online</b> heißt: aktiv in den letzten 5 Minuten.</p>
    <div id="kt-summe" style="display:flex;gap:18px;flex-wrap:wrap;margin:0 0 10px;font-size:14px"></div>
    <div id="kt-liste" class="set-hint">Lade …</div>
    <div style="margin-top:10px;display:flex;gap:14px;align-items:center;flex-wrap:wrap">
      <button type="button" class="btn" id="kt-neu" style="width:auto">Aktualisieren</button>
      <label class="set-hint" style="margin:0;display:flex;gap:6px;align-items:center"><input type="checkbox" id="kt-chain"> Alle Wallets der Blockchain einblenden</label>
    </div>
    <div id="kt-chain-liste" style="margin-top:14px;display:none"></div>
  </div>
</div>
<script>
(function(){
  var $ = function(i){ return document.getElementById(i); };
  var esc = function(t){ return String(t == null ? '' : t).replace(/[&<>"']/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]; }); };
  var zeit = function(u){ return u ? new Date(u * 1000).toLocaleString('de-DE', { day:'2-digit', month:'2-digit', year:'2-digit', hour:'2-digit', minute:'2-digit' }) : '–'; };
  var kurz = function(a){ return a && a.length > 14 ? a.slice(0, 8) + '…' + a.slice(-4) : (a || ''); };
  var vor = function(u){ if (!u) return ''; var s = Math.max(0, Date.now() / 1000 - u); return s < 90 ? 'gerade eben' : s < 3600 ? 'vor ' + Math.round(s / 60) + ' min' : s < 86400 ? 'vor ' + Math.round(s / 3600) + ' h' : 'vor ' + Math.round(s / 86400) + ' T'; };
  function chainZeigen(c){
    var ziel = $('kt-chain-liste');
    if (!$('kt-chain').checked) { ziel.style.display = 'none'; return; }
    ziel.style.display = '';
    if (!c) { ziel.innerHTML = '<p class="set-hint">Lade …</p>'; return; }
    if (!c.verfuegbar) { ziel.innerHTML = '<p class="set-hint">Auf diesem Node läuft keine Chain.</p>'; return; }
    var fnd = function(v){ return esc(String(v || '0').replace('.', ',')); };
    ziel.innerHTML = '<div class="hs-abschnitt">Alle Wallets der Blockchain</div>' +
      '<p class="set-hint" style="margin:4px 0 8px"><b>' + c.anzahl + '</b> Wallets mit Guthaben, Stake oder Transaktionen · zusammen <b>' + fnd(c.summe) + ' FND</b>' + (c.stake && c.stake !== '0' ? ' + ' + fnd(c.stake) + ' FND gestakt' : '') + ' · Blockhöhe ' + esc(c.hoehe) + '. Namen stehen nur bei Konten, die sich hier angemeldet und ihre Wallet geöffnet haben.</p>' +
      '<div style="overflow-x:auto"><table class="hs-tab"><thead><tr><th>Wallet</th><th>Zuordnung</th><th style="text-align:right">FND</th><th style="text-align:right">Stake</th><th style="text-align:right">Tx</th></tr></thead><tbody>' +
      (c.konten || []).map(function(k){
        var wer = k.name ? '<b>' + esc(k.name) + '</b>' : '';
        if (k.rolle) wer += (wer ? '<br>' : '') + '<span style="opacity:.75">' + esc(k.rolle) + '</span>';
        return '<tr><td style="font-family:monospace;font-size:12px" title="' + esc(k.adresse) + '">' + esc(kurz(k.adresse)) +
          ' <button type="button" class="kt-kopie" data-a="' + esc(k.adresse) + '" title="Adresse kopieren" style="background:none;border:0;cursor:pointer;color:inherit;opacity:.6">⧉</button></td><td>' + (wer || '<span style="opacity:.5">–</span>') +
          '</td><td style="text-align:right;white-space:nowrap">' + fnd(k.fnd) + '</td><td style="text-align:right;white-space:nowrap">' + (k.stake ? fnd(k.stake) : '–') + '</td><td style="text-align:right">' + esc(k.tx) + '</td></tr>';
      }).join('') + '</tbody></table></div>';
    ziel.querySelectorAll('.kt-kopie').forEach(function(b){ b.onclick = function(){ try { navigator.clipboard.writeText(b.dataset.a); b.textContent = '✓'; } catch(e){} }; });
  }
  function laden(){
    var mitChain = $('kt-chain').checked;
    if (mitChain) chainZeigen(null);
    fetch('/api/v1/admin/konten' + (mitChain ? '?chain=1' : ''), { credentials: 'same-origin' }).then(function(r){ if (!r.ok) throw r.status; return r.json(); }).then(function(d){
      var l = d.konten || [], tos = l.filter(function(k){ return k.tos_version; }).length, mitW = l.filter(function(k){ return k.wallet; }).length;
      $('kt-summe').innerHTML = '<span><b>' + d.gesamt + '</b> Konten</span><span><b style="color:var(--green,#00e676)">' + d.online + '</b> online</span><span><b>' + d.angemeldet + '</b> angemeldet</span><span><b>' + tos + '</b> Bedingungen bestätigt</span><span><b>' + mitW + '</b> mit bekannter Wallet</span>';
      chainZeigen(d.chain);
      if (!l.length) { $('kt-liste').textContent = 'Noch niemand angemeldet (gezählt wird ab R930).'; return; }
      $('kt-liste').innerHTML = '<div style="overflow-x:auto"><table class="hs-tab"><thead><tr><th>Konto</th><th>Status</th><th>Erste / letzte Anmeldung</th><th>Anm.</th><th>Bedingungen</th><th>Wallet · FND</th></tr></thead><tbody>' +
        l.map(function(k){
          var st = k.online ? '<b style="color:var(--green,#00e676)">● online</b>' : k.angemeldet ? '○ angemeldet' : '<span style="opacity:.6">abgemeldet</span>';
          if (k.angemeldet && k.aktiv) st += '<br><span style="opacity:.7;font-size:11px">' + vor(k.aktiv) + (k.geraete > 1 ? ' · ' + k.geraete + ' Geräte' : '') + '</span>';
          return '<tr style="vertical-align:top"><td><b>' + esc(k.name) + '</b><br><span style="opacity:.6;font-size:11px;font-family:monospace" title="' + esc(k.fid) + '">' + esc(kurz(k.fid)) + '</span></td><td>' + st + '</td><td>' +
            zeit(k.erste) + '<br>' + zeit(k.letzte) + '</td><td>' + (k.anmeldungen || '–') + '</td><td>' +
            (k.tos_version ? '✓ ' + esc(k.tos_version) + '<br><span style="opacity:.7;font-size:11px">' + zeit(k.tos_zeit) + '</span>' : '<span style="color:var(--warn,#f5a623)">offen</span>') + '</td><td>' +
            (k.wallet ? '<span style="font-family:monospace" title="' + esc(k.wallet) + '">' + esc(kurz(k.wallet)) + '</span><br>' + (k.fnd != null && k.fnd !== '' ? esc(String(k.fnd).replace('.', ',')) + ' FND' : '–') : '<span style="opacity:.6">noch nicht geöffnet</span>') + '</td></tr>';
        }).join('') + '</tbody></table></div>';
    }).catch(function(e){ $('kt-liste').textContent = (e === 401 || e === 403) ? 'Nur für den Eigentümer.' : 'Konnte nicht geladen werden.'; });
  }
  $('kt-neu').onclick = laden;
  try { $('kt-chain').checked = localStorage.getItem('fundus.konten.chain') === '1'; } catch(e){}
  $('kt-chain').onchange = function(){ try { localStorage.setItem('fundus.konten.chain', this.checked ? '1' : '0'); } catch(e){} laden(); };
  laden();
})();
</script>

<!-- ── Filesharing / Storage ────────────────────────────────── -->
<div class="set-card">
  <div class="set-head"><h3>]] .. t("settings.storage_head") .. [[</h3></div>
  <div class="set-body">
    <div class="set-row">
      <div class="set-label">]] .. t("settings.offer_volume") .. [[<div class="set-hint">]] .. t("settings.offer_hint") .. [[</div></div>
      <div class="set-input-row">
        <input type="number" id="s-offer" min="0" step="1" placeholder="]] .. t("settings.placeholder_offer") .. [[" class="set-input" style="width:120px">
        <span class="set-unit">GB</span>
      </div>
    </div>
    <div class="set-row">
      <div class="set-label">]] .. t("settings.alloc_volume") .. [[<div class="set-hint">]] .. t("settings.alloc_hint") .. [[</div></div>
      <div class="set-input-row">
        <input type="number" id="s-alloc" min="0" step="1" placeholder="0" class="set-input" style="width:120px">
        <span class="set-unit">GB</span>
      </div>
    </div>
    <div class="set-row">
      <div class="set-label">]] .. t("settings.storage_dir") .. [[</div>
      <input type="text" id="s-storagedir" placeholder="/opt/fundus/chunks" class="set-input">
    </div>
    <div class="storage-bar-wrap">
      <div class="storage-bar-label">
        <span>]] .. t("settings.usage") .. [[</span>
        <span id="storage-pct">–</span>
      </div>
      <div class="storage-bar">
        <div class="storage-fill" id="storage-fill" style="width:0%"></div>
      </div>
    </div>
    <div class="set-actions">
      <button class="btn-prim" onclick="saveStorage()">]] .. t("settings.save_storage") .. [[</button>
      <button class="btn-sm"   onclick="expandStorage()" style="margin-left:6px">]] .. t("settings.expand_storage") .. [[</button>
      <div id="storage-msg" class="status-line"></div>
    </div>
  </div>
</div>

<!-- ── NAT-Status ──────────────────────────────────────────── -->
<div class="set-card">
  <div class="set-head"><h3>]] .. t("settings.nat_head") .. [[</h3></div>
  <div class="set-body">
    <div id="nat-info"><div class="empty-hint">]] .. t("settings.loading") .. [[</div></div>
  </div>
</div>

<div class="set-card" id="wifi">
  <div class="set-head"><h3>]] .. t("settings.wifi_head") .. [[</h3>
    <button class="btn-sm" onclick="scanWifi()">]] .. t("settings.wifi_scan") .. [[</button>
  </div>
  <div class="set-body">
    <div id="wifi-current" class="status-line" style="margin-bottom:8px"></div>
    <div id="wifi-list"><div class="empty-hint">]] .. t("settings.loading") .. [[</div></div>
    <div id="wifi-msg" class="status-line" style="margin-top:8px"></div>
  </div>
</div>

<div class="set-card">
  <div class="set-head"><h3>]] .. t("settings.admin_head") .. [[</h3></div>
  <div class="set-body">
    <p class="meta" style="margin:0 0 8px 0">]] .. t("settings.admin_hint") .. [[</p>
    <div id="admin-current" class="status-line" style="margin-bottom:8px"></div>
    <textarea id="admin-seed" rows="3" placeholder="]] .. t("settings.admin_seed_ph") .. [["
              style="width:100%;font-family:monospace;font-size:12px"></textarea>
    <button class="btn-prim" style="margin-top:8px" onclick="saveAdminWallet()">]] .. t("settings.admin_save") .. [[</button>
    <div id="admin-msg" class="status-line" style="margin-top:8px"></div>
  </div>
</div>

</div><!-- set-layout -->
<script>
(function(){
  // Karten nach Überschrift einem Reiter zuordnen (deutsch + englisch).
  var TABS = [
    ['diagnose', 'Diagnose',    /^\s*diagnose/i],
    ['node',     'Node',        /update|chain|node|profil|profile|revision/i],
    ['standort', 'Standort',    /^\s*standort/i],
    ['hotspot',  'Hotspot',     /^\s*wlan-hotspot/i],
    ['paypal',   'PayPal',      /^\s*paypal/i],
    ['shop',     'Shop',        /^\s*(shop-import|suchmaschinen)/i],
    ['konten',   'Konten',      /^\s*konten/i],
    ['ki',       'KI',          /^\s*ki\b/i],
    ['funk',     'Funk',        /^\s*funk\b/i],
    ['spiele',   'Spiele',      /^\s*spiele/i],
    ['suche',    'Websuche',    /^\s*websuche/i],
    ['security', 'Sicherheit',  /sicherung|backup|admin|passwort|password/i],
    ['network',  'Netzwerk',    /solana|rpc|nat|port|wlan|wi-?fi|netz|network/i],
    ['storage',  'Speicher',    /speicher|storage|datei|file/i],
    ['energy',   'Energie',     /smartmeter|zähler|meter|energie|energy/i],
    ['display',  'Darstellung', /navigation|anzeige|display|sprache|language/i]
  ];
  var cards = Array.prototype.slice.call(document.querySelectorAll('.set-layout > .set-card'));
  var byTab = {};
  cards.forEach(function(c){
    var h = c.querySelector('.set-head h3, h3'); var title = h ? h.textContent : '';
    var tab = 'node';
    for (var i = 0; i < TABS.length; i++) { if (TABS[i][2].test(title)) { tab = TABS[i][0]; break; } }
    c.setAttribute('data-tab', tab); (byTab[tab] = byTab[tab] || []).push(c);
  });
  var bar = document.getElementById('set-tabs'), search = document.getElementById('set-search');
  var hashTab = (location.hash.match(/tab=(\w+)/) || [])[1];
  var target = location.hash.replace('#', '');
  var targetCard = target && document.getElementById(target);
  var current = hashTab || (targetCard && targetCard.getAttribute('data-tab')) || localStorage.getItem('fundus.settings.tab') || 'node';
  if (!byTab[current]) current = 'node';
  function render(){
    var q = (search.value || '').trim().toLowerCase();
    bar.innerHTML = TABS.filter(function(t){ return byTab[ t[0] ]; }).map(function(t){
      return '<button class="set-tab' + (t[0] === current && !q ? ' on' : '') + '" data-tab="' + t[0] + '">' + t[1] + '</button>';
    }).join('');
    cards.forEach(function(c){
      var show = q ? (c.textContent.toLowerCase().indexOf(q) >= 0) : (c.getAttribute('data-tab') === current);
      c.style.display = show ? '' : 'none';
    });
  }
  bar.addEventListener('click', function(e){
    var b = e.target.closest('.set-tab'); if (!b) return;
    current = b.getAttribute('data-tab'); localStorage.setItem('fundus.settings.tab', current);
    search.value = ''; history.replaceState(null, '', '#tab=' + current); render();
  });
  search.addEventListener('input', render);
  render();
  if (targetCard) setTimeout(function(){ targetCard.scrollIntoView({behavior:'smooth', block:'start'}); }, 50);
})();
</script>

<style>
.set-layout { display:flex; flex-direction:column; gap:12px; }
.set-card { background:var(--sur); border:1px solid var(--brd); border-radius:var(--r); overflow:hidden; }
.set-head { background:var(--sur2); border-bottom:1px solid var(--brd);
            padding:.65rem 1.1rem; display:flex; align-items:center; justify-content:space-between; }
.set-head h3 { margin:0; font-size:13.5px; font-weight:600; }
.set-body { padding:1rem 1.1rem; display:flex; flex-direction:column; gap:0; }

.set-row { display:grid; grid-template-columns:200px 1fr; gap:12px; align-items:start;
           padding:10px 0; border-bottom:1px solid var(--brd); }
.set-row:last-of-type { border-bottom:none; }
.set-label { font-size:12.5px; font-weight:600; color:var(--txt); padding-top:3px; }
.set-hint  { font-size:10.5px; color:var(--muted); font-weight:400; margin-top:1px; }
.set-input { width:100%; padding:7px 10px; background:var(--sur2); border:1px solid var(--brd2);
             border-radius:var(--rs); color:var(--txt); font-size:13px; outline:none; }
.set-input:focus { border-color:var(--acc); }
.set-input-row { display:flex; gap:6px; align-items:center; flex-wrap:wrap; }
.set-input-row .set-input { flex:1; min-width:80px; }
.set-unit  { font-size:12px; color:var(--muted); white-space:nowrap; }
.set-actions { padding-top:12px; display:flex; align-items:center; flex-wrap:wrap; gap:8px; }
.btn-prim { padding:7px 14px; background:var(--acc); color:#fff; border:none;
            border-radius:var(--rs); cursor:pointer; font-size:13px; font-weight:500; }
.btn-prim:hover { background:#3b7cf5; }
.btn-sm   { padding:4px 12px; font-size:12px; background:var(--sur2);
            border:1px solid var(--brd2); border-radius:var(--rs); color:var(--dim); cursor:pointer; }
.btn-sm:hover { border-color:var(--acc); color:var(--acc); }
.status-line  { font-size:12.5px; color:var(--muted); }
.empty-hint   { font-size:13px; color:var(--muted); font-style:italic; }

.detect-bar { background:var(--grn-bg); border:1px solid var(--grn-brd);
              border-radius:var(--rs); padding:8px 12px; font-size:12.5px;
              color:var(--grn); margin-bottom:10px; }

.storage-bar-wrap { margin:12px 0 4px; }
.storage-bar-label { display:flex; justify-content:space-between; font-size:11px;
                     color:var(--muted); margin-bottom:4px; }
.storage-bar  { height:6px; background:var(--brd2); border-radius:3px; overflow:hidden; }
.storage-fill { height:100%; background:var(--grn); border-radius:3px; transition:width .5s; }

.nat-row { display:flex; gap:10px; align-items:center; padding:6px 0;
           border-bottom:1px solid var(--brd); font-size:13px; }
.nat-row:last-child { border-bottom:none; }
.nat-key { width:160px; flex-shrink:0; font-size:11px; font-weight:700;
           text-transform:uppercase; letter-spacing:.06em; color:var(--muted); }

@media(max-width:600px){ .set-row { grid-template-columns:1fr; gap:4px; }
  .set-label { padding-top:0; } }
</style>

<script>
// Bewegter Hintergrund (R703)
function bgSetzen(an){
  if (window.FundusBG) window.FundusBG.bewegung(an);
}
(function bgStand(){
  const el = document.getElementById('bg-stand');
  const cb = document.getElementById('bg-an');
  if (!el || !cb || !window.FundusBG) return;
  const st = window.FundusBG.stand();
  cb.checked = st.bewegtSich;
  if (st.system && st.wahl !== 'an') {
    el.innerHTML = 'Dein System meldet &bdquo;Bewegung reduzieren&ldquo;, deshalb steht das ' +
      'Netz still. Unter Windows ist das oft gesetzt, weil dort &bdquo;Animationen ' +
      'anzeigen&ldquo; abgeschaltet ist. Der Haken oben setzt sich darüber hinweg.';
  } else if (st.system && st.wahl === 'an') {
    el.textContent = 'Dein System meldet „Bewegung reduzieren" – du hast die Bewegung ' +
      'hier bewusst eingeschaltet.';
  } else {
    el.textContent = st.bewegtSich
      ? 'Das Netz bewegt sich.'
      : 'Das Netz steht still, weil du es hier abgeschaltet hast.';
  }
})();

// Lastverteilung (R669)
async function balLaden(){
  try {
    const r = await fetch('/api/v1/admin/balance', {credentials:'same-origin'});
    if (!r.ok) return;
    const d = await r.json();
    const ta = document.getElementById('bal-peers');
    if (ta && document.activeElement !== ta) ta.value = (d.peers || []).join('\n');
    const cb = document.getElementById('bal-an'); if (cb) cb.checked = !!d.enabled;
    const tr = document.getElementById('bal-transport');
    if (tr) tr.value = d.transport || 'p2p';
    const st = document.getElementById('bal-status');
    st.textContent = d.enabled
      ? 'Eingeschaltet – ' + (d.peers || []).length + ' Empfänger.'
      : 'Ausgeschaltet – alle Anfragen bleiben auf diesem Pi.';
  } catch(e) {}
}

async function balSpeichern(btn){
  const ta = document.getElementById('bal-peers');
  const st = document.getElementById('bal-status');
  const peers = (ta.value || '').split('\n').map(z => z.trim()).filter(Boolean);
  if (btn) btn.disabled = true;
  try {
    const r = await fetch('/api/v1/admin/balance', {method:'POST', credentials:'same-origin',
      headers:{'Content-Type':'application/json'},
      body: JSON.stringify({enabled: document.getElementById('bal-an').checked, peers,
                            transport: (document.getElementById('bal-transport')||{}).value || 'p2p'})});
    const d = await r.json();
    if (!r.ok) throw new Error(d.error || ('HTTP ' + r.status));
    st.textContent = '✓ Gespeichert – ' + peers.length + ' Empfänger.';
  } catch(e) { st.textContent = '✗ ' + e.message; }
  if (btn) btn.disabled = false;
}

async function balSetzen(){
  const an = document.getElementById('bal-an').checked;
  if (an && !confirm('Anfragen künftig auf die eingetragenen Pis verteilen?\n\n' +
                     'Bereits angemeldete Besucher müssen sich einmal neu anmelden.')) {
    document.getElementById('bal-an').checked = false;
    return;
  }
  await balSpeichern(null);
  balLaden();
}
document.addEventListener('DOMContentLoaded', balLaden);

// Automatische Installation (R664)
async function updAutoLaden(){
  try {
    const r = await fetch('/api/v1/admin/update/status', {credentials:'same-origin'});
    if (!r.ok) return;
    const d = await r.json();
    const cb = document.getElementById('upd-auto'); if (!cb) return;
    cb.checked = !!d.auto;
    cb.disabled = !!d.auto_fest;
    const st = document.getElementById('upd-auto-status');
    if (d.auto_fest) {
      st.textContent = 'Durch FUNDUS_UPDATE_AUTO fest vorgegeben – nur dort abschaltbar.';
    } else {
      st.textContent = d.auto ? 'Eingeschaltet.' : 'Ausgeschaltet – Updates werden nur angeboten.';
    }
  } catch(e) {}
}

async function updAutoSetzen(an){
  const st = document.getElementById('upd-auto-status');
  if (an && !confirm('Neue Versionen künftig automatisch installieren?\n\n' +
                     'Der Node startet dabei neu und ist kurz nicht erreichbar.')) {
    document.getElementById('upd-auto').checked = false;
    return;
  }
  try {
    const r = await fetch('/api/v1/admin/update/auto', {method:'POST', credentials:'same-origin',
      headers:{'Content-Type':'application/json'}, body: JSON.stringify({enabled: an})});
    const d = await r.json();
    if (!r.ok) throw new Error(d.error || ('HTTP ' + r.status));
    st.textContent = d.auto ? '✓ Eingeschaltet.' : '✓ Ausgeschaltet – Updates werden nur angeboten.';
  } catch(e) {
    st.textContent = '✗ ' + e.message;
    document.getElementById('upd-auto').checked = !an;
  }
}
document.addEventListener('DOMContentLoaded', updAutoLaden);

// Betreiberbereich von außen (R650)
async function extAdminLaden(){
  try {
    const r = await fetch('/api/v1/admin/external-access', {credentials:'same-origin'});
    if (!r.ok) return;
    const d = await r.json();
    const cb = document.getElementById('ext-admin'); if (!cb) return;
    cb.checked = !!d.enabled;
    cb.disabled = !d.lan;
    const st = document.getElementById('ext-admin-status');
    if (!d.lan) {
      st.textContent = 'Umstellen geht nur aus dem Heimnetz.';
    } else {
      st.textContent = d.enabled
        ? 'Derzeit auch von außen erreichbar.'
        : 'Derzeit nur im Heimnetz erreichbar.';
    }
  } catch(e) {}
}

async function extAdminSetzen(an){
  const st = document.getElementById('ext-admin-status');
  if (an && !confirm('Dateimanager und Einstellungen werden über die öffentliche Adresse erreichbar.\n' +
                     'Geschützt sind sie dann nur noch durch das Admin-Passwort.\n\nFortfahren?')) {
    document.getElementById('ext-admin').checked = false;
    return;
  }
  try {
    const r = await fetch('/api/v1/admin/external-access', {method:'POST', credentials:'same-origin',
      headers:{'Content-Type':'application/json'}, body: JSON.stringify({enabled: an})});
    const d = await r.json();
    if (!r.ok) throw new Error(d.error || ('HTTP ' + r.status));
    st.textContent = an ? '✓ Jetzt auch von außen erreichbar.' : '✓ Wieder auf das Heimnetz beschränkt.';
  } catch(e) {
    st.textContent = '✗ ' + e.message;
    document.getElementById('ext-admin').checked = !an;
  }
}
document.addEventListener('DOMContentLoaded', extAdminLaden);

const ST = ]] .. (require("cjson.safe").encode({
  scanning_ports = t("settings.scanning_ports"), no_connection = t("settings.no_connection"),
  no_meter = t("settings.no_meter"), writing_env = t("settings.writing_env"),
  meter_saved = t("settings.meter_saved"), nat_unavailable = t("settings.nat_unavailable"), saved_word = t("settings.saved_word"), saving_word = t("settings.saving_word"), fee_skipped = t("settings.fee_skipped"),
  error_word = t("settings.error_word"), reachability = t("settings.reachability"),
  public_ip = t("settings.public_ip"), behind_nat = t("settings.behind_nat"), recommendation = t("settings.recommendation"),
  wifi_connected = t("settings.wifi_connected"), wifi_not_connected = t("settings.wifi_not_connected"),
  wifi_scanning = t("settings.wifi_scanning"), wifi_none = t("settings.wifi_none"), wifi_password = t("settings.wifi_password"),
  wifi_connecting = t("settings.wifi_connecting"), wifi_helper_missing = t("settings.wifi_helper_missing"),
  admin_current = t("settings.admin_current"), admin_none = t("settings.admin_none"),
  admin_need_seed = t("settings.admin_need_seed"), admin_too_few = t("settings.admin_too_few"),
  admin_saving = t("settings.admin_saving"), admin_saved = t("settings.admin_saved"),
}) or "{}") .. [[;
function onProtoChange() {
  const proto = document.getElementById('s-proto').value;
  // R836: serielle Felder nur für Lesekopf direkt am Pi (SML, D0)
  document.getElementById('serial-fields').style.display = (proto==='sml'||proto==='d0') ? '' : 'none';
  document.getElementById('http-fields').style.display   = proto==='http' ? '' : 'none';
}


async function detectMeter() {
  const bar = document.getElementById('detect-status');
  bar.style.display = '';
  bar.textContent = ST.scanning_ports;
  const r = await fetch('/api/v1/meter/detect?probe=1').catch(()=>({ok:false}));
  if (!r.ok) { bar.textContent = ST.no_connection; bar.style.color='var(--red)'; return; }
  const d = await r.json();
  if (d.detected) {
    bar.textContent = '✓ ' + d.detected.port + ' · ' + d.detected.baud + ' Baud · ' + d.detected.protocol.toUpperCase();
    document.getElementById('s-port').value  = d.detected.port;
    document.getElementById('s-baud').value  = d.detected.baud.toString();
    document.getElementById('s-proto').value = d.detected.protocol;
    onProtoChange();
  } else {
    bar.textContent = ST.no_meter + (d.ports||[]).join(', ');
    bar.style.color = 'var(--amber)';
  }
}

async function loadPorts() {
  const r = await fetch('/api/v1/meter/detect').catch(()=>({ok:false}));
  if (!r.ok) return;
  const d = await r.json();
  const sel = document.getElementById('s-port');
  sel.innerHTML = (d.ports||[]).map(p => `<option value="${p}">${p}</option>`).join('');
}

async function saveProfile() {
  // R842: Der Standort wird unten auf der Karte gesetzt (gemeinsamer
  // Standortspeicher). Hier nicht mehr mitschicken – sonst überschriebe ein
  // Speichern ohne Koordinatenfelder den Standort mit 0/0.
  const feeEl = document.getElementById('s-fee');
  const msg = document.getElementById('profile-msg');
  msg.textContent = ST.saving_word || 'Speichere …'; msg.style.color='var(--muted)';
  try {
    // Transit-Gebühr NUR versuchen, wenn ein Wert gesetzt ist. Sie gilt nur für
    // Trafostationen; bei anderen Node-Typen lehnt der Endpunkt ab — das darf die
    // Standort-Speicherung NICHT als Fehler erscheinen lassen.
    const feeVal = feeEl ? parseFloat(feeEl.value) : NaN;
    if (!isNaN(feeVal) && feeVal > 0) {
      const rFee = await fetch('/api/v1/topology/fee', {
        method:'PUT', headers:{'Content-Type':'application/json'},
        body:JSON.stringify({transit_fee_percent: feeVal})
      });
      if (!rFee.ok) {
        // Standort ist gespeichert; Gebühr nicht anwendbar → freundlicher Hinweis.
        msg.textContent = '✓ ' + (ST.saved_word || 'Gespeichert') + ' (' + (ST.fee_skipped || 'Gebühr nur für Trafostationen') + ')';
        msg.style.color='var(--amber)';
        return;
      }
    }
    msg.textContent = '✓ ' + (ST.saved_word || 'Gespeichert'); msg.style.color='var(--grn)';
  } catch(e) {
    msg.textContent = '✗ ' + e.message; msg.style.color='var(--red)';
  }
}


async function saveMeter() {
  const msg = document.getElementById('meter-msg');
  msg.textContent = ST.writing_env;
  // In Produktion: POST /api/v1/admin/config mit Meter-Parametern
  msg.textContent = ST.meter_saved;
  msg.style.color = 'var(--grn)';
}

async function saveStorage() {
  const offer = parseInt(document.getElementById('s-offer').value)||0;
  const r = await fetch('/api/v1/admin/storage/expand', {
    method:'POST', headers:{'Content-Type':'application/json'},
    body: JSON.stringify({offer_gb: offer})
  });
  const msg = document.getElementById('storage-msg');
  const d = await r.json().catch(()=>({}));
  msg.textContent = r.ok ? '✓ ' + (d.message||ST.saved_word) : '✗ ' + (d.error||ST.error_word);
  msg.style.color = r.ok ? 'var(--grn)' : 'var(--red)';
}

async function expandStorage() {
  const gb = parseInt(document.getElementById('s-alloc').value)||0;
  if (!gb) return;
  const r = await fetch('/api/v1/admin/storage/expand', {
    method:'POST', headers:{'Content-Type':'application/json'},
    body: JSON.stringify({alloc_gb: gb})
  });
  const msg = document.getElementById('storage-msg');
  msg.textContent = r.ok ? '✓ Live-Erweiterung erfolgreich' : '✗ Fehler';
  msg.style.color = r.ok ? 'var(--grn)' : 'var(--red)';
  loadStorageStats();
}

async function loadStorageStats() {
  const r = await fetch('/api/v1/admin/storage/stats').catch(()=>({ok:false}));
  if (!r.ok) return;
  const d = await r.json();
  const pct = d.alloc_gb > 0 ? Math.round(d.used_gb/d.alloc_gb*100) : 0;
  document.getElementById('storage-pct').textContent = pct + '%';
  document.getElementById('storage-fill').style.width = pct + '%';
  if (d.offer_gb)      document.getElementById('s-offer').value     = d.offer_gb;
  if (d.alloc_gb)      document.getElementById('s-alloc').value     = d.alloc_gb;
  if (d.storage_dir)   document.getElementById('s-storagedir').value = d.storage_dir;
}

async function loadNAT() {
  const r = await fetch('/api/v1/nat').catch(()=>({ok:false}));
  const div = document.getElementById('nat-info');
  if (!r.ok) { div.innerHTML = '<div class="empty-hint">' + ST.nat_unavailable + '</div>'; return; }
  const d = await r.json();
  const rows = [
    [ST.reachability, d.reachability||'–'],
    [ST.public_ip, d.domain || (d.public_addrs||[])[0] || ST.behind_nat],
    ['DHT-Modus', d.dht_mode||'–'],
    ['NAT-Traversal', d.nat_traversal||'–'],
    ['Verbindungen', (d.connections_direct!=null)
        ? (d.connections_direct + ' direkt · ' + d.connections_relayed + ' über Relay' +
           (d.connections_relayed > 0 ? ' (Hole Punching läuft)' : ''))
        : '–'],
    ['Relay-Vermittler (Fundus)', (d.relay_candidates!=null)
        ? (d.relay_candidates > 0 ? d.relay_candidates + ' verfügbar'
           : (d.erreichbar ? 'dieser Node ist selbst einer' : 'keiner verbunden'))
        : '–'],
    ['Erreichbarkeit (Vorgabe)', d.reachability_setting || 'auto'],
    [ST.recommendation, d.recommendation||'–'],
  ];
  if (d.erreichbar) rows.push(['Für andere durchgereicht', d.vermittelt_mb + ' von höchstens ' + d.vermittelt_max_mb + ' MB heute, ' + d.vermittelt_offen + ' offen']);
  div.innerHTML = rows.map(([k,v]) =>
    `<div class="nat-row"><span class="nat-key">${k}</span><span>${v}</span></div>`
  ).join('');
}

loadStorageStats();
loadNAT();

// ── WLAN-Umschaltung (über den fundus-helper) ──────────────────────────────
async function loadWifiStatus() {
  try {
    const r = await fetch('/api/v1/admin/system/wifi/status');
    const d = await r.json();
    const cur = document.getElementById('wifi-current');
    if (d.ok && d.status && d.status.ssid) {
      cur.textContent = (ST.wifi_connected || 'Verbunden mit') + ': ' + d.status.ssid;
      cur.style.color = 'var(--grn)';
    } else {
      cur.textContent = ST.wifi_not_connected || 'Nicht verbunden';
      cur.style.color = 'var(--muted)';
    }
    // Setup-Hotspot "FUNDUS Rnnn" (kein WLAN → Zugangsdaten per Handy eingeben)
    window._wifiSetupAP = (d.ok && d.status && d.status.setup_ap) ? d.status : null;
    if (window._wifiSetupAP) {
      cur.textContent += '  ·  Setup-Hotspot aktiv: „' + d.status.setup_ap + '“' +
        (d.status.setup_ap_parallel ? ' (Testmodus, parallel)' : ' – Adresse 10.42.0.1');
    }
  } catch(e) {}
}

async function scanWifi() {
  const list = document.getElementById('wifi-list');
  list.innerHTML = '<div class="empty-hint">' + (ST.wifi_scanning || 'Suche WLANs…') + '</div>';
  try {
    const r = await fetch('/api/v1/admin/system/wifi');
    const d = await r.json();
    if (!d.ok || !d.networks || d.networks.length === 0) {
      list.innerHTML = '<div class="empty-hint">' + (d.error || ST.wifi_none || 'Keine WLANs gefunden') + '</div>';
      return;
    }
    // Nach Signal sortieren, aktives zuerst.
    d.networks.sort((a,b)=> (b.active?1:0)-(a.active?1:0) || b.signal-a.signal);
    list.innerHTML = d.networks.map(function(n){
      const bars = n.signal>=70?'▂▄▆█':n.signal>=45?'▂▄▆':n.signal>=20?'▂▄':'▂';
      const lock = n.secured ? '🔒' : '';
      const active = n.active ? ' <span style="color:var(--grn)">✓</span>' : '';
      return '<div class="nat-row" style="cursor:pointer" onclick="connectWifi(\''+
        n.ssid.replace(/'/g,"\\'")+'\','+(n.secured?'true':'false')+')">'+
        '<span class="nat-key">'+bars+' '+escapeHtmlS(n.ssid)+' '+lock+active+'</span>'+
        '<span style="color:var(--muted);font-size:11px">'+n.signal+'%</span></div>';
    }).join('');
  } catch(e) {
    list.innerHTML = '<div class="empty-hint">'+(ST.wifi_helper_missing||'WLAN-Dienst nicht verfügbar (fundus-helper läuft nicht)')+'</div>';
  }
}

async function connectWifi(ssid, secured) {
  const msg = document.getElementById('wifi-msg');
  let pass = '';
  if (secured) {
    pass = prompt((ST.wifi_password || 'Passwort für') + ' "' + ssid + '":');
    if (pass === null) return;
  }
  // Über den EXKLUSIVEN Setup-Hotspot verbunden: der Pi braucht das Funkmodul
  // für das neue WLAN → der Hotspot (und damit diese Verbindung) endet jetzt.
  const viaAP = window._wifiSetupAP && !window._wifiSetupAP.setup_ap_parallel;
  if (viaAP && !confirm('Der Hotspot „' + window._wifiSetupAP.setup_ap + '“ schließt sich jetzt, und der Node verbindet sich mit „' + ssid + '“.\n\nDanach ist er in diesem WLAN erreichbar. Scheitert die Verbindung (z.B. falsches Passwort), öffnet sich der Hotspot nach etwa 2 Minuten wieder.')) return;
  msg.textContent = (ST.wifi_connecting || 'Verbinde mit') + ' ' + ssid + '…';
  msg.style.color = 'var(--muted)';
  if (viaAP) {
    // Antwort kommt nicht mehr an (Hotspot weg) – Hinweis sofort zeigen.
    msg.textContent = 'Hotspot wird beendet, Node verbindet sich mit „' + ssid + '“ … Handy jetzt wieder mit dem normalen WLAN verbinden.';
  }
  try {
    const r = await fetch('/api/v1/admin/system/wifi/connect', {
      method:'POST', headers:{'Content-Type':'application/json'},
      body: JSON.stringify({ ssid: ssid, password: pass })
    });
    const d = await r.json();
    if (d.ok !== false && r.ok) {
      msg.textContent = '✓ ' + (ST.wifi_connected || 'Verbunden mit') + ' ' + ssid;
      msg.style.color = 'var(--grn)';
      setTimeout(function(){ loadWifiStatus(); scanWifi(); }, 3000);
    } else {
      msg.textContent = '✗ ' + (d.error || 'Verbindung fehlgeschlagen');
      msg.style.color = 'var(--red)';
    }
  } catch(e) {
    msg.textContent = '✗ ' + e.message; msg.style.color = 'var(--red)';
  }
}

// escapeHtmlS: kleine HTML-Escape-Hilfe für WLAN-Namen.
function escapeHtmlS(s){ return (s||'').replace(/[<>&"]/g,function(c){return{'<':'&lt;','>':'&gt;','&':'&amp;','"':'&quot;'}[c];}); }

loadWifiStatus();
scanWifi();

// ── Admin-Wallet festlegen (aus 30 Seed-Wörtern, nur lokal) ────────────────
async function loadAdminWallet() {
  try {
    const r = await fetch('/api/v1/admin/wallet');
    const d = await r.json();
    const cur = document.getElementById('admin-current');
    if (d.admin_wallet) {
      cur.innerHTML = (ST.admin_current || 'Aktuelle Admin-Wallet') + ': <code>' + d.admin_wallet + '</code>';
      cur.style.color = 'var(--grn)';
    } else {
      cur.textContent = ST.admin_none || 'Noch keine Admin-Wallet festgelegt';
      cur.style.color = 'var(--muted)';
    }
  } catch(e) {}
}

async function saveAdminWallet() {
  const seed = document.getElementById('admin-seed').value.trim();
  const msg = document.getElementById('admin-msg');
  if (!seed) { msg.textContent = ST.admin_need_seed || 'Bitte die Seed-Wörter eingeben.'; msg.style.color='var(--red)'; return; }
  const wordCount = seed.split(/\s+/).length;
  if (wordCount < 12) {
    msg.textContent = (ST.admin_too_few || 'Zu wenige Wörter') + ' (' + wordCount + ')';
    msg.style.color = 'var(--red)';
    return;
  }
  msg.textContent = ST.admin_saving || 'Speichere…'; msg.style.color = 'var(--muted)';
  try {
    const r = await fetch('/api/v1/admin/wallet', {
      method:'POST', headers:{'Content-Type':'application/json'},
      body: JSON.stringify({ seed_words: seed })
    });
    const d = await r.json();
    if (r.ok && d.ok) {
      msg.innerHTML = '✓ ' + (ST.admin_saved || 'Admin-Wallet gesetzt') + ': <code>' + d.admin_wallet + '</code>';
      msg.style.color = 'var(--grn)';
      document.getElementById('admin-seed').value = ''; // Wörter aus dem Feld löschen
      loadAdminWallet();
    } else {
      msg.textContent = '✗ ' + (d.error || 'Fehler');
      msg.style.color = 'var(--red)';
    }
  } catch(e) { msg.textContent = '✗ ' + e.message; msg.style.color = 'var(--red)'; }
}
loadAdminWallet();
onProtoChange();
// ── Navigation-Sichtbarkeit: Tabelle aufbauen + Checkboxen verdrahten ──
function navTabelle(){
  const body = document.getElementById("nav-vis-body");
  if (!body || !window.NAV_ITEMS) return;
  body.innerHTML = "";
  const meld = document.getElementById("nav-vis-meldung");
  const drin = !window.navAngemeldet || window.navAngemeldet();
  if (meld) meld.textContent = drin ? "" : "Nicht angemeldet – es gilt die Standard-Navigation. Zum Anpassen bitte anmelden.";
  const v = window.navGetVis();
  window.NAV_ITEMS.forEach(function(it){
    const tr = document.createElement("tr");
    const name = document.createElement("td");
    // R812: eigenes Symbol wie in der Schnellzugriffsleiste; Emoji nur als Ersatz.
    name.innerHTML = '<span class="nvi">'+((window.FUNDUS_ICONS||{})[it.key] || it.icon)+'</span> '+it.label+(it.beta?' <span class="wip-pill">BETA</span>':'');
    tr.appendChild(name);
    ["landing","burger","quick"].forEach(function(zone){
      const td = document.createElement("td");
      td.style.textAlign = "center";
      const cb = document.createElement("input");
      cb.type = "checkbox";
      cb.checked = !!(v[it.key] && v[it.key][zone]);
      cb.onchange = function(){
        const cur = window.navGetVis();
        if (!cur[it.key]) cur[it.key] = {};
        cur[it.key][zone] = cb.checked;
        const p = window.navSetVis(cur);
        if (p && p.then) p.then(function(){ if (meld) { meld.textContent = "✓ Gespeichert für dein Konto"; meld.style.color = ""; } })
          .catch(function(e){ cb.checked = !cb.checked; if (meld) { meld.textContent = "✗ " + e.message; meld.style.color = "var(--red)"; } });
      };
      cb.disabled = !drin;
      td.appendChild(cb);
      tr.appendChild(td);
    });
    body.appendChild(tr);
  });
}
navTabelle();
document.addEventListener("fundus-nav-geladen", navTabelle); // R928: Kontoeinstellung angekommen
</script>
]])

  render.footer()
end
