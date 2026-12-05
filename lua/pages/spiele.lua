-- Spiele (R956): Liste der vom Betreiber eingespielten Spiele und die
-- Spielseite. Öffentlich, auch ohne Anmeldung. Ein Spiel läuft abgeschottet im
-- iframe (sandbox ohne allow-same-origin) – es sieht weder Sitzung noch Wallet.
local render = require "render"

return function(cap)
    -- Der Router übergibt die Treffer des Musters; ohne Klammer ist das der ganze Pfad.
    local id = type(cap) == "table" and cap[1] or nil
    if id and not id:match("^[a-z0-9][a-z0-9%-]+$") then id = nil end
    render.header("Spiele", "spiele")
    ngx.print([==[
<style>
.sp { max-width:1100px; margin:0 auto; }
.sp h1 { font-size:20px; margin:4px 0 12px; }
.sp-liste { display:grid; grid-template-columns:repeat(auto-fill,minmax(240px,1fr)); gap:12px; }
.sp-karte { display:block; background:var(--surface,#161a22); border:1px solid var(--border,#2a2f3a); border-radius:12px; padding:16px; color:inherit; text-decoration:none; }
.sp-karte:hover { border-color:var(--green,#3ddc84); }
.sp-karte .n { font-size:17px; font-weight:700; }
.sp-karte .v { font-size:12px; color:var(--text-dim,#9aa0b4); margin-top:2px; }
.sp-karte .b { font-size:13px; margin-top:8px; line-height:1.45; }
.sp-leer { color:var(--text-dim,#9aa0b4); font-size:14px; }
.sp-kopf { display:flex; align-items:center; gap:10px; flex-wrap:wrap; margin:0 0 8px; }
.sp-kopf h1 { margin:0; flex:1; min-width:0; }
.sp-kopf a, .sp-kopf button { font-size:13px; }
.sp-rahmen { width:100%; height:calc(100vh - 150px); min-height:420px; border:0; border-radius:10px; background:#000; display:block; }
.sp-hinweis { font-size:12px; color:var(--text-dim,#9aa0b4); margin-top:6px; }
</style>
<div class="sp" id="sp" data-id="]==] .. (id or "") .. [==[">
  <div id="sp-inhalt" class="sp-leer">Lade …</div>
</div>
<script>
(function(){
  var wurzel = document.getElementById('sp'), id = wurzel.getAttribute('data-id'), box = document.getElementById('sp-inhalt');
  function esc(t){ return String(t == null ? '' : t).replace(/[&<>"]/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]; }); }
  fetch('/api/v1/spiele', {credentials:'same-origin'}).then(function(r){ return r.json(); }).then(function(d){
    var l = (d && d.spiele) || [];
    if (id) {
      var s = l.filter(function(x){ return x.id === id; })[0];
      if (!s) { box.innerHTML = 'Dieses Spiel gibt es auf diesem Node nicht. <a href="/spiele">Zur Übersicht</a>'; return; }
      var quelle = '/api/v1/spiele/d/' + encodeURIComponent(s.id) + '/';
      box.className = '';
      box.innerHTML = '<div class="sp-kopf"><h1>' + esc(s.name) + '</h1>' +
        '<a href="/spiele">Alle Spiele</a>' +
        '<button type="button" class="btn-sm" id="sp-voll">Vollbild</button>' +
        '<a href="' + quelle + '" target="_blank" rel="noopener">Eigenes Fenster</a></div>' +
        '<iframe class="sp-rahmen" id="sp-rahmen" src="' + quelle + '" sandbox="allow-scripts allow-pointer-lock" allow="fullscreen; autoplay; gamepad" allowfullscreen title="' + esc(s.name) + '"></iframe>' +
        '<div class="sp-hinweis">Ins Spiel klicken, damit die Tasten ankommen.' + (s.bestenliste ? ' Bestzeiten gelten im ganzen Fundus-Netz – jeder Node prüft sie anhand der Aufzeichnung der Fahrt.' : '') + '</div>';
      var rahmen = document.getElementById('sp-rahmen');
      rahmen.addEventListener('load', function(){ try { rahmen.focus(); } catch(e){} });
      document.getElementById('sp-voll').onclick = function(){
        var f = rahmen.requestFullscreen || rahmen.webkitRequestFullscreen;
        if (f) { try { f.call(rahmen); rahmen.focus(); } catch(e){} }
      };
      document.title = s.name + ' – Fundus';
      return;
    }
    if (!l.length) { box.textContent = 'Auf diesem Node ist noch kein Spiel eingespielt. Der Betreiber kann unter Einstellungen → Spiele eines hochladen.'; return; }
    box.className = '';
    box.innerHTML = '<h1>Spiele</h1><div class="sp-liste">' + l.map(function(s){
      return '<a class="sp-karte" href="/spiele/' + encodeURIComponent(s.id) + '"><div class="n">' + esc(s.name) + '</div>' +
        '<div class="v">' + (s.version ? 'Version ' + esc(s.version) : '') + (s.bestenliste ? (s.version ? ' · ' : '') + 'Bestenliste im Netz' : '') + '</div>' +
        (s.beschreibung ? '<div class="b">' + esc(s.beschreibung) + '</div>' : '') + '</a>';
    }).join('') + '</div>';
  }).catch(function(){ box.textContent = 'Spiele konnten nicht geladen werden.'; });
})();
</script>
]==])
    render.footer()
end
