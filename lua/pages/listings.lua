-- pages/listings.lua
local render = require "render"

return function()
    ngx.header["Content-Type"] = "text/html"
    render.vorschau({ titel = "Marktplatz", text = "Angebote aus der Nachbarschaft – direkt vom Anbieter, bezahlt mit FND oder PayPal (1 FND = 1 €)." })
    local t = render.header("listing.title_page", "listings")

    -- R959: Vorab-Liste für Suchmaschinen und Browser ohne JavaScript. Die
    -- Netzsuche unten ersetzt sie, sobald sie läuft – ohne sie stünde im HTML
    -- kein einziger Link auf ein Angebot, und Google fände keins.
    local vorab = ""
    local sm = render.api_get("/v1/listings/sitemap?limit=60")
    if sm and type(sm.angebote) == "table" and #sm.angebote > 0 then
        local z = {}
        for _, a in ipairs(sm.angebote) do
            local preis = tonumber(a.price) or 0
            z[#z + 1] = '<li><a href="/listings/' .. ngx.escape_uri(tostring(a.id or "")) .. '">' ..
                render.html_escape(tostring(a.title or "")) .. '</a>' ..
                (preis > 0 and (' <span class="meta">' .. (string.format("%.2f", preis):gsub("%.", ",")) .. ' €</span>') or "") ..
                ((a.category and a.category ~= "") and (' <span class="meta">· ' .. render.html_escape(tostring(a.category)) .. '</span>') or "") ..
                '</li>'
        end
        vorab = '<ul class="vorab-liste" style="list-style:none;padding:0;margin:0;line-height:1.9">' .. table.concat(z) .. '</ul>'
    end
    -- string.format folgt: Prozentzeichen verdoppeln.
    vorab = vorab:gsub("%%", "%%%%")

    -- R971: Hauptüberschrift (Suchmaschinen erwarten genau eine je Seite)
    ngx.print('<h1 style="font-size:1.15rem;margin:0 0 10px">Marktplatz – Angebote aus dem Netz der Nachbarn</h1>')
    ngx.print('<div class="top-bar"><a href="/listings/new" class="btn">' .. t("listing.new") .. '</a><div id="filter-mount"></div></div>')
    -- R657: EIGENER Behälter außerhalb der Filterleiste. Die wird bei jedem
    -- Zeichnen der Ergebnisse komplett neu gebaut – ein Behälter darin wäre
    -- sofort wieder leer, und die Eigenschaftsfilter verschwänden still.
    ngx.print('<div id="attr-filter" style="display:none"></div>')

    -- Suchsteuerung ist in die Filterleiste (bei den Ergebnissen) gewandert.
    -- Versteckte Elemente behalten, damit der bestehende Such-JS-Code sie lesen kann.
    ngx.print(string.format([[
<div style="display:none">
  <input type="text" id="s-q">
  <input type="text" id="s-plz">
  <select id="s-radius"><option value="">%s</option><option value="10">10 km</option><option value="25">25 km</option><option value="50">50 km</option><option value="100">100 km</option></select>
  <select id="s-category"><option value="">%s</option><option value="möbel">%s</option><option value="elektronik">%s</option><option value="kleidung">%s</option><option value="fahrzeug">%s</option><option value="werkzeug">%s</option><option value="haushalt">Haushalt</option><option value="sport">Sport</option><option value="ersatzteile">Ersatzteile</option><option value="zubehör">Zubehör</option><option value="3d-druck">3D-Druck</option><option value="sonstiges">%s</option></select>
  <select id="s-sort"><option value="newest">%s</option><option value="distance">%s</option><option value="price">%s</option></select>
  <input type="checkbox" id="s-wait-complete">
</div>
<div id="results">]] .. vorab .. [[</div>
<script>
const SRCHT = { wait_collecting: "%s", col_title: "%s", col_price: "%s", col_condition: "%s", col_category: "%s", col_distance: "%s" };

let currentSearchId = null;
let pollTimer = null;
let currentSort = 'newest';

async function runSearch() {
    const p = new URLSearchParams();
    const q = document.getElementById('s-q').value.trim();
    const cat = document.getElementById('s-category').value;
    const plz = document.getElementById('s-plz').value.trim();
    const radius = document.getElementById('s-radius').value;
    currentSort = document.getElementById('s-sort').value || 'newest';
    if (q) p.set('q', q);
    if (cat) p.set('category', cat);
    if (plz) p.set('plz', plz);
    if (radius) p.set('radius_km', radius);
    const res = document.getElementById('results');
    res.innerHTML = '<p class="muted">%s</p>';
    if (pollTimer) { clearInterval(pollTimer); pollTimer = null; }
    const waitComplete = document.getElementById('s-wait-complete').checked;
    try {
        // Netzwerkweite Suche: lokale Treffer sofort, dann Netz-Treffer pollen
        const r = await fetch('/api/v1/search?' + p.toString());
        const d = await r.json();
        currentSearchId = d.search_id;

        if (waitComplete) {
            // Modus „komplette Netzantwort": NICHT nach jedem Poll rendern,
            // sondern Antworten sammeln und erst am Ende EINMAL korrekt sortiert
            // anzeigen. Reihenfolge/Filter sind dann vollständig statt vorläufig.
            res.innerHTML = '<p class="muted">' + SRCHT.wait_collecting + '</p>';
            let polls = 0;
            let latest = d.hits || [];
            pollTimer = setInterval(async () => {
                polls++;
                try {
                    const rr = await fetch('/api/v1/search/results?id=' + currentSearchId);
                    const dd = await rr.json();
                    latest = dd.hits || latest;
                } catch(e) {}
                if (polls >= 8) { // etwas länger warten für Vollständigkeit
                    clearInterval(pollTimer); pollTimer = null;
                    renderResults(sortHits(latest)); // einmal, vollständig sortiert
                }
            }, 1000);
        } else {
            // Progressiver Modus: Treffer erscheinen sofort und wachsen live.
            renderResults(sortHits(d.hits || []));
            let polls = 0;
            pollTimer = setInterval(async () => {
                polls++;
                try {
                    const rr = await fetch('/api/v1/search/results?id=' + currentSearchId);
                    const dd = await rr.json();
                    updateResults(sortHits(dd.hits || [])); // nur bei Änderung neu zeichnen
                } catch(e) {}
                if (polls >= 6) { clearInterval(pollTimer); pollTimer = null; }
            }, 1000);
        }
    } catch(e) {
        res.innerHTML = '<p class="error">' + e.message + '</p>';
    }
}

function sortHits(hits) {
    const h = hits.slice();
    if (currentSort === 'distance') {
        h.sort((a,b) => (a.distance_km==null?1e9:a.distance_km) - (b.distance_km==null?1e9:b.distance_km));
    } else if (currentSort === 'price') {
        h.sort((a,b) => (a.price_min||0) - (b.price_min||0));
    }
    return h;
}
let _allResults = [];   // gefilterte, sortierte Ergebnisse (angezeigt)
let _unfiltered = [];   // alle Ergebnisse (vor Filtern)
let _catFilter  = '';   // aktiver Kategoriefilter
let _condFilter = '';   // aktiver Zustandsfilter
let _priceFilter = '';  // max. Preis (leer = alle)
let _textFilter = '';   // aktiver Volltextfilter (lokal)

// Filterleiste oben neben "Neues Angebot" rendern.
function renderFilterBar() {
    const mount = document.getElementById('filter-mount');
    if (!mount) return;
    const radiusVal = document.getElementById('s-radius') ? document.getElementById('s-radius').value : '';
    mount.innerHTML =
        '<input type="text" class="filter-text" placeholder="Titel/Beschreibung filtern…" value="'+esc(_textFilter)+'" oninput="filterByText(this.value)">' +
        '<select class="filter-cat" onchange="filterByCategory(this.value)">'+categoryOptions()+'</select>'+        '<select class="filter-cond" onchange="filterByCondition(this.value)">'+conditionOptions()+'</select>' +
        '<input type="number" class="filter-price" min="0" placeholder="max €" value="'+esc(_priceFilter)+'" oninput="filterByPrice(this.value)">' +
        '<input type="number" class="filter-radius" min="0" placeholder="km" value="'+esc(radiusVal)+'" onchange="setRadius(this.value)" title="Umkreis in km">' +
        '<select class="filter-sort" onchange="setSortFromSelect(this.value)">' +
            '<option value="newest"'+(_sortCol==='newest'?' selected':'')+'>Neueste</option>' +
            '<option value="distance"'+(_sortCol==='distance'?' selected':'')+'>Entfernung</option>' +
            '<option value="price"'+(_sortCol==='price'?' selected':'')+'>Preis</option>' +
            '<option value="title"'+(_sortCol==='title'?' selected':'')+'>Titel</option>' +
        '</select>';
}
function filterByPrice(v) { _priceFilter = v || ''; applyFilters(); }
function setRadius(km) {
    const r = document.getElementById('s-radius');
    if (r) {
        // Passenden Options-Wert setzen oder eine neue Option hinzufügen.
        let found = false;
        for (const o of r.options) { if (o.value === String(km)) { found = true; break; } }
        if (!found && km) { const o = document.createElement('option'); o.value = String(km); o.text = km+' km'; r.appendChild(o); }
        r.value = km ? String(km) : '';
    }
    runSearch(); // neue Netzwerksuche mit geändertem Radius
}
let _currentPage = 1;   // aktuelle Seite
const PER_PAGE = 16;    // Anzeigen pro Seite (R624: passt zum 4x4-Raster)

// Kategorie-Optionen aus den vorhandenen Ergebnissen (nur was wirklich da ist).
function categoryOptions() {
    const cats = new Set();
    for (const it of _unfiltered) { if (it.category) cats.add(it.category); }
    let opts = '<option value="">Alle Kategorien</option>';
    for (const c of Array.from(cats).sort()) {
        const sel = (c === _catFilter) ? ' selected' : '';
        opts += '<option value="'+esc(c)+'"'+sel+'>'+esc(c)+'</option>';
    }
    return opts;
}
function conditionOptions() {
    const conds = new Set();
    for (const it of _unfiltered) { if (it.condition) conds.add(it.condition); }
    let opts = '<option value="">Alle Zustände</option>';
    for (const c of Array.from(conds).sort()) {
        const sel = (c === _condFilter) ? ' selected' : '';
        opts += '<option value="'+esc(c)+'"'+sel+'>'+esc(c)+'</option>';
    }
    return opts;
}
// Kombinierte lokale Filterung (Text + Kategorie + Zustand).
function applyFilters() {
    const tf = _textFilter.toLowerCase().trim();
    const maxP = parseFloat(_priceFilter);
    const favs = _favOnly ? favSet() : null;
    _allResults = _unfiltered.filter(it => {
        if (favs && !favs.has(it.id)) return false;
        if (_catFilter && it.category !== _catFilter) return false;
        if (_condFilter && it.condition !== _condFilter) return false;
        if (!isNaN(maxP) && (parseFloat(it.price_min)||0) > maxP) return false;
        if (tf) {
            const hay = ((it.title||'') + ' ' + (it.description||'') + ' ' + (it.category||'')).toLowerCase();
            if (!hay.includes(tf)) return false;
        }
        if (!attrPasst(it)) return false;   // R652
        return true;
    });
    applySortAndRender();
}
// ── Eigenschaftsfilter für Fahrzeuge und Immobilien (R652) ────────────────
// Die Felder kommen aus demselben Schema wie das Formular. Angezeigt werden sie
// nur, wenn eine Kategorie gewählt ist, die welche hat.
let _attrSchema = null, _attrFilter = {}, _sortKey = '';

async function attrSchemaHolen(){
  if (_attrSchema) return _attrSchema;
  try {
    const r = await fetch('/api/v1/listings/attrs');
    const d = await r.json();
    _attrSchema = d.schema || {};
  } catch(e) { _attrSchema = {}; }
  return _attrSchema;
}

function attrPasst(it){
  const keys = Object.keys(_attrFilter);
  if (!keys.length) return true;
  const a = it.attrs || {};
  for (const k of keys) {
    const f = _attrFilter[k];
    if (f === '' || f == null) continue;
    if (k.endsWith('__min') || k.endsWith('__max')) {
      const basis = k.slice(0, -5);
      const z = parseFloat(a[basis]);
      if (isNaN(z)) return false;              // Angabe fehlt
      if (k.endsWith('__min') && z < parseFloat(f)) return false;
      if (k.endsWith('__max') && z > parseFloat(f)) return false;
      continue;
    }
    const v = a[k];
    if (v == null) return false;
    if (typeof v === 'boolean') { if (String(v) !== String(f)) return false; continue; }
    if (String(v).toLowerCase().indexOf(String(f).toLowerCase()) < 0) return false;
  }
  return true;
}

function attrFilterSetzen(key, wert){
  if (wert === '' || wert == null) delete _attrFilter[key];
  else _attrFilter[key] = wert;
  applyFilters();
}

function sortSetzen(key){ _sortKey = key || ''; applyFilters(); }

// Zeichnet die Filterfelder zur gewählten Kategorie.
let _attrFilterKat = null;   // für welche Kategorie die Felder gerade stehen

async function attrFilterZeichnen(erzwingen){
  const box = document.getElementById('attr-filter');
  if (!box) return;
  // R657: Nur bei Kategoriewechsel neu aufbauen. Sonst würden die Felder bei
  // jedem Zeichnen der Ergebnisse ersetzt – und jede gerade getroffene Auswahl
  // wäre wieder leer, während der Filter im Hintergrund weiter gilt.
  if (!erzwingen && _attrFilterKat === _catFilter) return;
  _attrFilterKat = _catFilter;
  const schema = await attrSchemaHolen();
  const alle = schema[_catFilter] || [];
  let felder = alle.filter(function(f){ return f.filter; });  // R657: wird unten gefiltert
  if (!felder.length) { box.innerHTML = ''; box.style.display = 'none'; _attrFilter = {}; return; }
  box.style.display = '';

  // Ausstattungsmerkmale (R656) getrennt behandeln: als Haken „nur mit", nicht
  // als 59 Auswahlfelder. Ein nicht gesetzter Haken heißt „egal".
  const merkmale = felder.filter(function(f){ return f.type === 'bool' && f.key.indexOf('eq_') === 0; });
  felder = felder.filter(function(f){ return merkmale.indexOf(f) < 0; });

  const teile = felder.map(function(f){
    const einheit = f.unit ? ' <span class="attr-einheit">(' + f.unit + ')</span>' : '';
    if (f.type === 'bool') {
      return '<label><span class="attr-name">' + esc(f.label) + '</span>' +
        '<select onchange="attrFilterSetzen(\'' + f.key + '\', this.value)">' +
        '<option value="">egal</option><option value="true">ja</option><option value="false">nein</option>' +
        '</select></label>';
    }
    if (f.type === 'select') {
      const opts = ['<option value="">alle</option>'].concat((f.options||[]).map(function(o){
        return '<option value="' + esc(o) + '">' + esc(o) + '</option>'; })).join('');
      return '<label><span class="attr-name">' + esc(f.label) + '</span>' +
        '<select onchange="attrFilterSetzen(\'' + f.key + '\', this.value)">' + opts + '</select></label>';
    }
    // Monat/Jahr im Filter als Jahr von–bis (R658): Der Typ war hier nicht
    // bekannt und landete im Freitextzweig – im Feld stand „enthält …“.
    if (f.type === 'number' || f.type === 'monthyear') {
      return '<label><span class="attr-name">' + esc(f.label) + einheit + '</span>' +
        '<span class="attr-paar">' +
        '<input type="number" step="any" placeholder="von" ' +
        'oninput="attrFilterSetzen(\'' + f.key + '__min\', this.value)">' +
        '<input type="number" step="any" placeholder="bis" ' +
        'oninput="attrFilterSetzen(\'' + f.key + '__max\', this.value)">' +
        '</span></label>';
    }
    return '<label><span class="attr-name">' + esc(f.label) + '</span>' +
      '<input type="text" placeholder="enthält …" ' +
      'oninput="attrFilterSetzen(\'' + f.key + '\', this.value)"></label>';
  });

  // Sortierung: Preis plus die Felder, die sich dafür eignen.
  const sortierbar = alle.filter(function(f){ return f.sort; });
  let sortOpts = '<option value="">Preis aufsteigend</option>' +
                 '<option value="-price">Preis absteigend</option>';
  sortierbar.forEach(function(f){
    sortOpts += '<option value="' + f.key + '">' + esc(f.label) + ' aufsteigend</option>' +
                '<option value="-' + f.key + '">' + esc(f.label) + ' absteigend</option>';
  });
  teile.push('<label><span class="attr-name">Sortierung</span>' +
             '<select onchange="sortSetzen(this.value)">' + sortOpts + '</select></label>');

  let html = '<div class="attr-filter">' + teile.join('') + '</div>';
  if (merkmale.length) {
    const haken = merkmale.map(function(f){
      return '<label class="eq-haken"><input type="checkbox" ' +
             'onchange="attrFilterSetzen(\'' + f.key + '\', this.checked ? \'true\' : \'\')"> ' +
             esc(f.label) + '</label>';
    }).join('');
    html += '<details class="eq-filter"><summary>Ausstattung (' + merkmale.length + ')</summary>' +
            '<div class="eq-raster">' + haken + '</div></details>';
  }
  box.innerHTML = html;
}

function filterByCategory(cat) {
  _catFilter = cat || '';
  _attrFilter = {}; _sortKey = '';   // R652: Filter gehören zur Kategorie
  attrFilterZeichnen(true);
  applyFilters();
}
function filterByCondition(cond) { _condFilter = cond || ''; applyFilters(); }
function filterByText(txt) {
    _textFilter = txt || '';
    applyFilters();
    const inp = document.querySelector('.filter-text');
    if (inp) { inp.focus(); inp.setSelectionRange(inp.value.length, inp.value.length); }
}

// Signatur der Trefferliste: nur neu zeichnen, wenn sich wirklich etwas
// geändert hat (sonst flackerte die Seite mobil im Sekundentakt beim Polling).
let _lastSig = '';
function hitsSig(items) {
    return (items || []).map(function(h){ return (h.id || h.listing_id || h.title || '') + '@' + (h.price_min || ''); }).join('|');
}
// updateResults: neue Netz-Treffer übernehmen, Filter/Seite dabei behalten.
function updateResults(items) {
    const sig = hitsSig(items);
    if (sig === _lastSig) return;
    if (!_unfiltered.length) { renderResults(items); return; }
    _lastSig = sig;
    _unfiltered = items || [];
    const page = _currentPage;
    applyFilters();
    if (page > 1 && page !== _currentPage) { _currentPage = page; renderResultsPage(); }
}
function renderResults(items) {
    // items sind bereits sortiert; global halten fürs Paging + Filter.
    _lastSig = hitsSig(items);
    _unfiltered = items || [];
    _catFilter = '';
    _condFilter = '';
    _textFilter = '';
    _allResults = _unfiltered.slice();
    _currentPage = 1;
    renderResultsPage();
}

function renderResultsPage() {
    const res = document.getElementById('results');
    const items = _allResults;
    if (!items.length) {
        // Leere Liste mit Symbol und Handlungsvorschlag (R581)
        res.innerHTML = '<div class="empty-hint" data-empty="listings" data-cta="Neues Angebot einstellen" data-href="/listings/new">%s</div>';
        return;
    }

    const totalPages = Math.max(1, Math.ceil(items.length / PER_PAGE));
    if (_currentPage > totalPages) _currentPage = totalPages;
    const start = (_currentPage - 1) * PER_PAGE;
    const pageItems = items.slice(start, start + PER_PAGE);

    // Filterleiste oben (neben Neues Angebot) rendern.
    renderFilterBar();
    attrFilterZeichnen();   // R657: Eigenschaftsfilter zur gewählten Kategorie
    let html = renderChips() + renderViewToggle();
    if (_view === 'grid') {
        html += '<div class="hit-grid">';
        for (const it of pageItems) html += renderHitCard(it);
        html += '</div>';
        if (totalPages > 1) {
            html += '<div class="pager">';
            html += '<button class="pager-btn" ' + (_currentPage <= 1 ? 'disabled' : '') + ' onclick="gotoPage(' + (_currentPage-1) + ')">‹ Zurück</button>';
            html += '<span class="pager-info">Seite ' + _currentPage + ' / ' + totalPages + ' · ' + items.length + ' Anzeigen</span>';
            html += '<button class="pager-btn" ' + (_currentPage >= totalPages ? 'disabled' : '') + ' onclick="gotoPage(' + (_currentPage+1) + ')">Weiter ›</button>';
            html += '</div>';
        }
        res.innerHTML = html;
        upgradeThumbs(res);
        return;
    }
    html += '<table class="record-table"><thead><tr>' +
        '<th></th>' +
        '<th class="sortable" onclick="sortByColumn(\'title\')">'+SRCHT.col_title+sortArrow('title')+'</th>' +
        '<th class="sortable" onclick="sortByColumn(\'price\')">'+SRCHT.col_price+sortArrow('price')+'</th>' +
        '<th>'+SRCHT.col_condition+'</th>' +
        '<th class="sortable" onclick="sortByColumn(\'category\')">'+SRCHT.col_category+sortArrow('category')+'</th>' +
        '<th class="sortable" onclick="sortByColumn(\'distance\')">'+SRCHT.col_distance+sortArrow('distance')+'</th></tr></thead><tbody>';
    for (const it of pageItems) {
        const dist = (it.distance_km) ? (it.distance_km + ' km') : '–';
        const price = it.price_min ? ((parseFloat(it.price_max) > parseFloat(it.price_min) ? 'ab ' : '') + parseFloat(it.price_min).toFixed(2) + ' FND') : '–';
        // Auch in der Liste über die Angebots-ID nachschärfen (R626).
        let thumb = '';
        const gross = it.id ? ('/api/v1/listings/' + encodeURIComponent(it.id) + '/thumb') : '';
        if (gross) {
            const q = _sharpReady[gross] ? gross : (it.thumbnail || gross);
            const w = (!_sharpReady[gross] && it.thumbnail) ? (' data-hq="' + gross + '"') : '';
            thumb = '<img src="' + q + '"' + w + ' class="hit-thumb" loading="lazy" alt="' + esc(it.title || '') + '">';
        } else if (it.thumbnail) {
            thumb = '<img src="' + it.thumbnail + '" class="hit-thumb" loading="lazy" alt="' + esc(it.title || '') + '">';
        } else {
            thumb = '<div class="hit-thumb hit-thumb-ph">🎬</div>';
        }
        const src = (it.from_peer && it.from_peer !== 'local') ? ' <span class="hit-remote" title="aus dem Netzwerk">·</span>' : '';
        const isSold = !!it.sold;
        const soldBadge = isSold ? ' <span class="sold-badge">VERKAUFT</span>' : '';
        const rowStyle = isSold ? 'cursor:pointer;opacity:0.5' : 'cursor:pointer';
        html += '<tr onclick="location.href=\'/listings/' + it.id + '\'" style="' + rowStyle + '">' +
            '<td class="cell-thumb">' + thumb + '</td>' +
            '<td data-label="' + SRCHT.col_title + '">' + esc(it.title || '–') + src + soldBadge + '</td>' +
            '<td data-label="' + SRCHT.col_price + '">' + price + '</td>' +
            '<td data-label="' + SRCHT.col_condition + '">' + esc(it.condition || '–') + '</td>' +
            '<td data-label="' + SRCHT.col_category + '">' + esc(it.category || '–') + '</td>' +
            '<td data-label="' + SRCHT.col_distance + '">' + dist + '</td></tr>';
    }
    html += '</tbody></table>';

    // Seitennavigation nur, wenn mehr als eine Seite existiert.
    if (totalPages > 1) {
        html += '<div class="pager">';
        html += '<button class="pager-btn" ' + (_currentPage <= 1 ? 'disabled' : '') + ' onclick="gotoPage(' + (_currentPage-1) + ')">‹ Zurück</button>';
        html += '<span class="pager-info">Seite ' + _currentPage + ' / ' + totalPages + ' · ' + items.length + ' Anzeigen</span>';
        html += '<button class="pager-btn" ' + (_currentPage >= totalPages ? 'disabled' : '') + ' onclick="gotoPage(' + (_currentPage+1) + ')">Weiter ›</button>';
        html += '</div>';
    }
    res.innerHTML = html;
    upgradeThumbs(res); // R622: fehlte hier – in der Listenansicht und beim
                        // Blättern blieben die unscharfen Platzhalter stehen.
}

// ── Bildraster, Chips, Favoriten (R552) ─────────────────────────────────────
let _view = localStorage.getItem('fundus.listings.view') || 'grid';
function setView(v){ _view = v; localStorage.setItem('fundus.listings.view', v); renderResultsPage(); }
function favSet(){ try { return new Set(JSON.parse(localStorage.getItem('fundus.favs') || '[]')); } catch(e){ return new Set(); } }
function toggleFav(ev, id){
    ev.preventDefault(); ev.stopPropagation();
    const f = favSet(); if (f.has(id)) f.delete(id); else f.add(id);
    localStorage.setItem('fundus.favs', JSON.stringify(Array.from(f)));
    if (_favOnly) applyFilters(); else renderResultsPage();
}
let _favOnly = false;
function setFavOnly(on){ _favOnly = !!on; applyFilters(); }
function renderViewToggle(){
    return '<div class="view-toggle">' +
        '<button class="vt' + (_view === 'grid' ? ' on' : '') + '" onclick="setView(\'grid\')" title="Raster">▦</button>' +
        '<button class="vt' + (_view === 'list' ? ' on' : '') + '" onclick="setView(\'list\')" title="Liste">☰</button></div>';
}
function renderChips(){
    const cats = {};
    for (const it of _unfiltered) { const c = (it.category || '').trim(); if (c) cats[c] = (cats[c] || 0) + 1; }
    const names = Object.keys(cats).sort(function(a, b){ return cats[b] - cats[a]; }).slice(0, 12);
    let h = '<div class="chips">';
    h += '<button class="chip' + (!_catFilter && !_favOnly ? ' on' : '') + '" onclick="setFavOnly(false);filterByCategory(\'\')">Alle</button>';
    h += '<button class="chip chip-fav' + (_favOnly ? ' on' : '') + '" onclick="setFavOnly(!_favOnly)">♥ Favoriten</button>';
    for (const c of names) {
        h += '<button class="chip' + (_catFilter === c ? ' on' : '') + '" onclick="setFavOnly(false);filterByCategory(\'' + esc(c).replace(/'/g, '') + '\')">' + esc(c) + ' <span class="chip-n">' + cats[c] + '</span></button>';
    }
    return h + '</div>';
}
// Scharfe Thumbnails nachladen und erst beim fertigen Laden einsetzen –
// so flackert nichts, wenn der Node sie gerade erst erzeugt.
// R625: Das Nachladen hängt NICHT mehr an einzelnen Kacheln. Die Übersicht
// wird mehrfach neu gezeichnet, während Ergebnisse weiterer Nodes eintreffen –
// dabei verschwanden die Kacheln, auf die die Warteschlange zeigte, und es
// blieb bei den wenigen Bildern, die zufällig dazwischen fertig wurden.
// Jetzt wird je ADRESSE geladen und das Ergebnis gemerkt; beim Zeichnen wird
// ein bereits geladenes Bild sofort verwendet, auch nach jedem Neuaufbau.
const _sharpReady = {};      // Adresse → fertig geladen
const _sharpSeen  = {};      // Adresse → schon in der Warteschlange
let _thumbQueue = [], _thumbActive = 0;
const THUMB_PARALLEL = 4;

function upgradeThumbs(root){
    const box = root || document;
    box.querySelectorAll('img[data-hq]').forEach(function(img){
        const url = img.getAttribute('data-hq');
        if (!url) return;
        if (_sharpReady[url]) { img.src = url; img.removeAttribute('data-hq'); return; }
        if (!_sharpSeen[url]) { _sharpSeen[url] = true; _thumbQueue.push({ url: url, versuche: 0 }); }
    });
    pumpThumbQueue();
}

// Ein fertiges Bild auf ALLE Kacheln anwenden, die darauf warten.
function applySharp(url){
    _sharpReady[url] = true;
    document.querySelectorAll('img[data-hq="' + CSS.escape(url) + '"]').forEach(function(img){
        img.src = url; img.removeAttribute('data-hq');
    });
}

function pumpThumbQueue(){
    while (_thumbActive < THUMB_PARALLEL && _thumbQueue.length) {
        const job = _thumbQueue.shift();
        _thumbActive++;
        const hq = new Image();
        let erledigt = false;
        const fertig = function(nochmal){
            if (erledigt) return;
            erledigt = true;
            clearTimeout(timer);
            hq.onload = hq.onerror = null;
            if (nochmal && job.versuche < 3) { job.versuche++; _thumbQueue.push(job); }
            _thumbActive--;
            pumpThumbQueue();
        };
        // Grosszügige Frist: Der Node muss das Bild ggf. erst aus dem Netz holen.
        const timer = setTimeout(function(){ hq.src = ''; fertig(true); }, 30000);
        hq.onload  = function(){ applySharp(job.url); fertig(false); };
        hq.onerror = function(){ fertig(false); }; // nicht auffindbar: nicht erneut
        hq.src = job.url;
    }
}

function renderHitCard(it){
    const favs = favSet();
    const price = it.price_min ? ((parseFloat(it.price_max) > parseFloat(it.price_min) ? 'ab ' : '') + parseFloat(it.price_min).toFixed(2).replace('.', ',') + ' FND') : '–';
    // Das im Angebot gespeicherte Vorschaubild ist nur 200 px groß (vom Browser
    // beim Hochladen erzeugt) – es dient als sofortiger Platzhalter, während das
    // scharfe Thumbnail des Nodes nachlädt.
    // R626: Das scharfe Bild wird über die ANGEBOTS-ID angefordert. Der Node
    // schlägt den Bild-Hash selbst nach – vorher hing es daran, dass der Hash
    // im Suchergebnis steht, was bei Treffern anderer Nodes nicht sicher ist.
    let img = '';
    const big = it.id ? ('/api/v1/listings/' + encodeURIComponent(it.id) + '/thumb') : '';
    if (big) {
        const quelle = _sharpReady[big] ? big : (it.thumbnail || big);
        const warte = (!_sharpReady[big] && it.thumbnail) ? (' data-hq="' + big + '"') : '';
        img = '<img src="' + quelle + '"' + warte + ' loading="lazy" alt="' + esc(it.title || '') + '">';
    } else if (it.thumbnail) {
        img = '<img src="' + it.thumbnail + '" loading="lazy" alt="' + esc(it.title || '') + '">';
    } else {
        img = '<div class="hc-ph">' + ((window.FUNDUS_ICONS || {}).listings || '') + '</div>';
    }
    const meta = [it.category ? esc(it.category) : '', it.distance_km ? it.distance_km + ' km' : '', it.condition ? esc(it.condition) : ''].filter(Boolean).join(' · ');
    return '<a class="hit-card' + (it.sold ? ' sold' : '') + '" href="/listings/' + it.id + '">' +
        '<div class="hc-img">' + img +
        '<button class="hc-fav' + (favs.has(it.id) ? ' on' : '') + '" onclick="toggleFav(event,\'' + it.id + '\')" title="Merken">♥</button>' +
        (it.sold ? '<span class="sold-badge hc-sold">VERKAUFT</span>' : '') +
        '<span class="hc-price">' + price + '</span></div>' +
        '<div class="hc-title">' + esc(it.title || '–') + '</div>' +
        '<div class="hc-meta">' + meta + '</div></a>';
}

function gotoPage(p) {
    const totalPages = Math.max(1, Math.ceil(_allResults.length / PER_PAGE));
    _currentPage = Math.min(Math.max(1, p), totalPages);
    renderResultsPage();
    document.getElementById('results').scrollIntoView({ behavior: 'smooth', block: 'start' });
}

// Sortierung per Spaltentitel-Klick. Erneuter Klick kehrt die Richtung um.
let _sortCol = 'distance';
let _sortDir = 1; // 1 = aufsteigend, -1 = absteigend
function sortArrow(col) {
    if (_sortCol !== col) return '';
    return _sortDir > 0 ? ' ▲' : ' ▼';
}
function sortByColumn(col) {
    if (_sortCol === col) { _sortDir = -_sortDir; } else { _sortCol = col; _sortDir = 1; }
    applySortAndRender();
}
function setSortFromSelect(col) {
    if (_sortCol === col) { _sortDir = -_sortDir; } else { _sortCol = col; _sortDir = (col === 'newest') ? -1 : 1; }
    applySortAndRender();
}
function applySortAndRender() {
    // Eigenschaftssortierung hat Vorrang, wenn eine gewählt ist (R652).
    if (_sortKey) {
        const ab = _sortKey.charAt(0) === '-';
        const key = ab ? _sortKey.slice(1) : _sortKey;
        const zahl = function(it){
            if (key === 'price') return parseFloat(it.price_min);
            return parseFloat((it.attrs || {})[key]);
        };
        _allResults.sort(function(a, b){
            const x = zahl(a), y = zahl(b);
            const ox = !isNaN(x), oy = !isNaN(y);
            if (ox !== oy) return ox ? -1 : 1;   // ohne Angabe ans Ende
            if (ox && x !== y) return ab ? (y - x) : (x - y);
            return (a.id || '').localeCompare(b.id || '');
        });
        _currentPage = 1;
        renderResultsPage();
        return;
    }
    const d = _sortDir;
    _allResults.sort((a, b) => {
        let av, bv;
        switch (_sortCol) {
            case 'price':    av = parseFloat(a.price_min)||0; bv = parseFloat(b.price_min)||0; break;
            case 'distance': {
                const ad = parseFloat(a.distance_km), bd = parseFloat(b.distance_km);
                av = isNaN(ad) ? 1e9 : ad;
                bv = isNaN(bd) ? 1e9 : bd;
                break;
            }
            case 'title':    return d * (a.title||'').localeCompare(b.title||'');
            case 'category': return d * (a.category||'').localeCompare(b.category||'');
            case 'newest': {
                av = a.created_at ? new Date(a.created_at).getTime() : 0;
                bv = b.created_at ? new Date(b.created_at).getTime() : 0;
                break;
            }
            default:         av = 0; bv = 0;
        }
        return d * (av - bv);
    });
    _currentPage = 1;
    renderResultsPage();
}
function esc(s) {
    return String(s).replace(/[<>&"']/g, c => ({'<':'&lt;','>':'&gt;','&':'&amp;','"':'&quot;',"'":'&#39;'}[c]));
}
runSearch(); // initial alle laden
</script>
]],
        t("listing.any_distance"),
        t("listing.all_categories"),
        t("listing.category.furniture"), t("listing.category.electronics"),
        t("listing.category.clothing"), t("listing.category.vehicle"),
        t("listing.category.tools"), t("listing.category.other"),
        t("listing.sort_newest"), t("listing.sort_distance"), t("listing.sort_price"),
        t("general.wait_collecting"),
        t("listing.col_title"), t("listing.col_price"),
        t("listing.col_condition"), t("listing.col_category"),
        t("listing.col_distance"),
        t("general.loading"),
        t("general.no_results")
    ))

    render.footer()
end
