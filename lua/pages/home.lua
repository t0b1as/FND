-- pages/home.lua
local render = require "render"

return function()
    ngx.header["Content-Type"] = "text/html"
    -- "__none__" → header rendert keinen <h1> (eigener Hero unten)
    local t = render.header("__none__", "")

    local status, err = render.api_get("/v1/status")

    if err then
        ngx.print("<p class='error'>" .. t("general.node_offline", {reason=err}) .. "</p>")
        render.footer()
        return
    end

    local nodeId   = (status.node_id or "–")
    local peers    = status.peers or 0
    local rec      = (status.storage and status.storage.records) or {}
    local listings = rec.listing or 0
    local energy   = rec.energy or 0
    local certs    = rec.certificate or 0
    local jobs     = rec.job or 0

    ngx.print(string.format([[
<div class="home-hero home-hero-slim">
  <h1 class="home-sub" style="font-weight:400;letter-spacing:normal;line-height:1.5">%s</h1>
</div>

<a href="/start" id="start-card" class="start-card" style="display:none">
  <div class="sc-ico">]] .. require("icons").svg("star") .. [[</div>
  <div class="sc-main"><div class="sc-title">Erste Schritte</div><div class="sc-sub" id="sc-sub">Node-Wallet, Staking, Sicherung, Benachrichtigungen</div>
    <div class="sc-bar"><div class="sc-fill" id="sc-fill"></div></div></div>
  <div class="sc-arrow">›</div>
</a>
<script>
(function(){
  if (localStorage.getItem('fundus.start.done')) return;
  fetch('/api/v1/admin/backup/status', {credentials:'same-origin'}).then(function(r){
    if (r.status === 403 || r.status === 401) return;   // nur Heimnetz (Betreiber)
    var card = document.getElementById('start-card'); if (card) card.style.display = 'flex';
    return r.json().then(function(b){
      return fetch('/api/v1/chain/status').then(function(x){ return x.json(); }).then(function(c){
        var n = 1 + (b && b.enabled ? 1 : 0) + (c && c.i_am_validator ? 1 : 0) + (c && c.producer_running ? 1 : 0);
        var f = document.getElementById('sc-fill'); if (f) f.style.width = Math.min(100, n / 6 * 100) + 'px';
      });
    });
  }).catch(function(){});
})();
</script>
<script>
(function(){
  // Zahl der Messenger-Kachel: ungelesene Nachrichten, sonst Anzahl Kontakte.
  function setzen(){
    var el = document.getElementById('tile-msg-count'); if (!el) return;
    var un = (window.__msgNotify && window.__msgNotify.unread) || 0;
    if (un > 0) { el.textContent = un; el.style.color = '#ff6b9d'; return; }
    // Sonst die Zahl der Kontakte vom Node (nur wenn angemeldet).
    fetch('/api/v1/messenger/contacts', {credentials:'same-origin'})
      .then(function(r){ return r.ok ? r.json() : null; })
      .then(function(d){
        if (!d) { el.textContent = '–'; return; }
        var list = d.contacts || d.entries || d;
        el.textContent = Array.isArray(list) ? list.length : (typeof list === 'object' ? Object.keys(list).length : 0);
      })
      .catch(function(){ el.textContent = '–'; });
  }
  // Feed-Kachel (R812): sichtbare Beiträge der letzten 24 Stunden.
  // R813: als Funktion, aufgerufen von allesSetzen(). In R812 lief sie sofort –
  // dieses Skript steht aber VOR den Kacheln, die Kachel gab es noch nicht.
  // Derselbe Fehler war bei Drive schon einmal behoben worden (R640).
  function feedZahl(){
    var el = document.getElementById('tile-feed-count'); if (!el) return;
    fetch('/api/v1/feed/count', {credentials:'same-origin'})
      .then(function(r){ return r.ok ? r.json() : null; })
      .then(function(d){ el.textContent = d ? d.count : '–'; })
      .catch(function(){ el.textContent = '–'; });
  }
  // Drive-Kachel: Anzahl offener Fahrtgesuche (R637).
  function driveZahl(){
    var el = document.getElementById('tile-drive-count'); if (!el) return;
    fetch('/api/v1/drive/rides', {credentials:'same-origin'})
      .then(function(r){ return r.ok ? r.json() : null; })
      .then(function(d){
        if (!d) { el.textContent = '–'; return; }
        el.textContent = (d.rides || []).filter(function(x){ return x.status === 'open'; }).length;
      }).catch(function(){ el.textContent = '–'; });
  }
  // R775: Sammelbestellungs-Kachel. Das Feld gibt es seit R696, gefüllt wurde
  // es nie – deshalb stand dort immer nur der Strich.
  //
  // Gezählt werden die OFFENEN Bestellungen: Eine abgesagte oder gelieferte
  // ist für jemanden auf der Startseite ohne Belang, und eine Zahl, die auch
  // Abgeschlossenes mitzählt, wäre irreführend.
  function gbZahl(){
    var el = document.getElementById('tile-gb-count'); if (!el) return;
    fetch('/api/v1/groupbuy', {credentials:'same-origin'})
      .then(function(r){ return r.ok ? r.json() : null; })
      .then(function(d){
        if (!d) { el.textContent = '–'; return; }
        var liste = d.bestellungen || [];
        el.textContent = liste.filter(function(x){ return x.status === 'offen'; }).length;
      }).catch(function(){ el.textContent = '–'; });
  }
  // R640: driveZahl() lief sofort – das Skript steht aber VOR den Kacheln,
  // das Feld gab es da noch nicht und die Funktion brach still ab.
  // R850: Aeronautik-Kachel – Flugzeuge, die gerade empfangen werden.
  function aeroZahl(){
    var el = document.getElementById('tile-aero-count'); if (!el) return;
    fetch('/api/v1/aeronautik/live', {credentials:'same-origin'})
      .then(function(r){ return r.ok ? r.json() : null; })
      .then(function(d){ el.textContent = d && d.quelle !== 'keine' ? (d.flugzeuge || []).length : '–'; })
      .catch(function(){ el.textContent = '–'; });
  }
  function allesSetzen(){ setzen(); driveZahl(); gbZahl(); feedZahl(); aeroZahl(); }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', allesSetzen);
  else allesSetzen();
  setTimeout(allesSetzen, 1200);
})();
</script>
<div class="tile-grid">
  <a href="/listings" class="tile tile-green" data-nav-key="listings" data-nav-zone="landing">
    <div class="tile-glow"></div>
    <div class="tile-icon">]] .. require("icons").svg("listings") .. [[</div>
    <div class="tile-value">%d</div>
    <div class="tile-label">%s</div>
  </a>
  <a href="/energy" class="tile tile-gold wip" data-wip="BETA" data-nav-key="energy" data-nav-zone="landing">
    <div class="tile-glow"></div>
    <div class="tile-icon">]] .. require("icons").svg("energy") .. [[</div>
    <div class="tile-value">%d</div>
    <div class="tile-label">%s</div>
  </a>
  <a href="/aeronautik" class="tile tile-blue" data-nav-key="aeronautik" data-nav-zone="landing">
    <div class="tile-glow"></div>
    <div class="tile-icon">]] .. require("icons").svg("aeronautik") .. [[</div>
    <div class="tile-value" id="tile-aero-count">–</div>
    <div class="tile-label">Aeronautik</div>
  </a>
  <a href="/certificates" class="tile tile-blue wip" data-wip="BETA" data-nav-key="certificates" data-nav-zone="landing">
    <div class="tile-glow"></div>
    <div class="tile-icon">]] .. require("icons").svg("certificates") .. [[</div>
    <div class="tile-value">%d</div>
    <div class="tile-label">%s</div>
  </a>
  <a href="/messenger" class="tile tile-blue" data-nav-key="messenger" data-nav-zone="landing">
    <div class="tile-glow"></div>
    <div class="tile-icon">]] .. require("icons").svg("messenger") .. [[</div>
    <div class="tile-value" id="tile-msg-count">–</div>
    <div class="tile-label">%s</div>
  </a>
  <a href="/feed" class="tile tile-purple" data-nav-key="feed" data-nav-zone="landing">
    <div class="tile-glow"></div>
    <div class="tile-icon">]] .. require("icons").svg("feed") .. [[</div>
    <div class="tile-value" id="tile-feed-count">–</div>
    <div class="tile-label">Feed</div>
  </a>
  <a href="/drive" class="tile tile-cyan" data-nav-key="drive" data-nav-zone="landing">
    <div class="tile-glow"></div>
    <div class="tile-icon">]] .. require("icons").svg("drive") .. [[</div>
    <div class="tile-value" id="tile-drive-count">–</div>
    <div class="tile-label">%s</div>
  </a>
  <a href="/sammelbestellung" class="tile tile-amber wip" data-wip="NEU"
     data-nav-key="groupbuy" data-nav-zone="landing">
    <div class="tile-glow"></div>
    <div class="tile-icon">]] .. require("icons").svg("shop") .. [[</div>
    <div class="tile-value" id="tile-gb-count">–</div>
    <div class="tile-label">%s</div>
  </a>
  <a href="/jobs" class="tile tile-purple wip" data-wip="BETA" data-nav-key="jobs" data-nav-zone="landing">
    <div class="tile-glow"></div>
    <div class="tile-icon">]] .. require("icons").svg("jobs") .. [[</div>
    <div class="tile-value">%d</div>
    <div class="tile-label">%s</div>
  </a>
  <a href="/peers" class="tile tile-cyan">
    <div class="tile-glow"></div>
    <div class="tile-icon">]] .. require("icons").svg("peers") .. [[</div>
    <div class="tile-value">%d</div>
    <div class="tile-label">%s</div>
  </a>
  <a href="/shared" class="tile tile-pink" data-nav-key="files" data-nav-zone="landing">
    <div class="tile-glow"></div>
    <div class="tile-icon">]] .. require("icons").svg("storage") .. [[</div>
    <div class="tile-value">&#10516;</div>
    <div class="tile-label">%s</div>
  </a>
  <a href="/partner" class="tile tile-rose" data-nav-key="partner" data-nav-zone="landing">
    <div class="tile-glow"></div>
    <div class="tile-icon">]] .. require("icons").svg("partner") .. [[</div>
    <div class="tile-value">&#10084;</div>
    <div class="tile-label">%s</div>
  </a>
  <a href="/wallet" class="tile tile-amber">
    <div class="tile-glow"></div>
    <div class="tile-icon">]] .. require("icons").svg("wallet") .. [[</div>
    <div class="tile-value">FND</div>
    <div class="tile-label">%s</div>
  </a>
</div>

<section class="home-node">
  <div class="home-node-head">
    <span class="home-node-dot"></span>
    <span class="home-node-id mono">%s&#8230;</span>
    <span class="home-node-peers">&#8226; %d Peers</span>
  </div>
  <details class="home-addrs">
    <summary>%s</summary>
    <ul class="addr-list">
]],
        t("footer.tagline"),
        listings, t("home.listings_count"),
        energy,   t("home.energy_count"),
        certs,    (t("nav.certificates") or "Zertifikate"),
        (t("nav.messenger") or "Messenger"),
        "Drive",
        "Sammelbestellung",
        jobs,     (t("nav.jobs") or "Jobs"),
        peers,    t("home.peers"),
        (t("nav.files") or "Speicher"),
        (t("nav.partner") or "Partner"),
        (t("nav.wallet") or "Wallet"),
        nodeId:sub(1, 24),
        peers,
        t("home.own_addresses")
    ))

    for _, addr in ipairs(status.addrs or {}) do
        ngx.print("<li><code>" .. render.html_escape(addr) .. "</code></li>")
    end
    ngx.print("</ul></details></section>")

    render.footer()
end
