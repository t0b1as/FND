-- pages/wallet.lua – Wallet & Identität
local render = require "render"
local cjson  = require "cjson.safe"

return function()
  ngx.header["Content-Type"] = "text/html"
  local t = render.header("wallet.title", "wallet")

  local identity, _ = render.api_get("/v1/identity/me")
  local addr = identity and identity.wallet_address or ""
  if addr == "" then
    -- Wallet noch nicht geöffnet/hinterlegt (seit R456 nicht mehr beim Login).
    -- NIE die Fundus-ID zeigen: gleiches Format, FND dorthin wären verloren.
    addr = "– (Wallet noch nicht geöffnet: Menü oben rechts → „Wallet öffnen“)"
  end

ngx.print(string.format([[
<div class="wallet-layout">

<!-- ── Identität ───────────────────────────────────────────── -->
<div class="w-card">
  <div class="w-head"><h3>%s</h3></div>
  <div class="w-body">
    <div class="id-row">
      <span class="id-label">]] .. t("wallet.address") .. [[</span>
      <span class="id-val mono copyable" id="top-wal-address" onclick="copy(this)">%s</span>
    </div>
    <div class="id-row">
      <span class="id-label">]] .. t("wallet.crypto_stack") .. [[</span>
      <span class="id-val" id="krypto-stack">Argon2id → secp256k1 · Ed25519 · X25519 + ML-KEM-768 · XChaCha20-Poly1305 · BLAKE3-256</span>
    </div>
  </div>
</div>

<!-- ── FND Balance ─────────────────────────────────────────── -->
<div class="w-card">
  <div class="w-head" style="display:flex;align-items:center;gap:10px"><h3 style="margin:0">FND Balance</h3>
    <label class="w-auto" title="Beim Öffnen der Seite die eigene Wallet nur zum Ansehen anzeigen" style="margin-left:auto;font-size:12.5px;color:var(--muted);display:flex;align-items:center;gap:6px;cursor:pointer">
      <input type="checkbox" id="wal-auto" style="width:16px;height:16px;accent-color:var(--grn)"> automatisch zeigen</label>
    <button type="button" id="wal-auge" class="btn-sm" title="Beträge ausblenden" aria-label="Beträge ausblenden" aria-pressed="false">👁</button>
  </div>
  <div class="w-body">
    <div class="balance-row">
      <div class="bal-block">
        <span class="bal-label">]] .. t("wallet.available") .. [[</span>
        <span class="bal-val" id="bal-free">–</span>
        <span class="bal-unit">FND</span>
      </div>
      <div class="bal-block">
        <span class="bal-label">]] .. t("wallet.in_escrow") .. [[</span>
        <span class="bal-val" id="bal-escrow">–</span>
        <span class="bal-unit">FND</span>
      </div>
    </div>
    <div id="bal-eingehend" class="w-hint" style="display:none;margin-top:6px"></div>
  </div>
</div>

<div class="w-card">
  <details class="w-earn">
    <summary><h3 style="display:inline">]] .. t("wallet.earn_title") .. [[</h3></summary>
    <div class="w-body">
      <p class="w-earn-intro">]] .. t("wallet.earn_intro") .. [[</p>
      <div class="w-earn-item">
        <div class="w-earn-h">💾 ]] .. t("wallet.earn_transfer_h") .. [[</div>
        <div class="w-earn-d">]] .. t("wallet.earn_transfer_d") .. [[</div>
      </div>
      <div class="w-earn-item">
        <div class="w-earn-h">📦 ]] .. t("wallet.earn_hosting_h") .. [[</div>
        <div class="w-earn-d">]] .. t("wallet.earn_hosting_d") .. [[</div>
      </div>
      <div class="w-earn-item">
        <div class="w-earn-h">⚙️ ]] .. t("wallet.earn_fee_h") .. [[</div>
        <div class="w-earn-d">]] .. t("wallet.earn_fee_d") .. [[</div>
      </div>
      <p class="w-earn-note">]] .. t("wallet.earn_note") .. [[</p>
    </div>
  </details>
</div>

</div><!-- wallet-layout -->

<style>
.wallet-layout { display:flex; flex-direction:column; gap:12px; }
.w-earn summary { cursor:pointer; padding:.65rem 1.1rem; background:var(--sur2); border-bottom:1px solid var(--brd); list-style:none; user-select:none; }
.w-earn summary::-webkit-details-marker { display:none; }
.w-earn summary h3 { margin:0; }
.w-earn summary::before { content:"▸ "; color:var(--muted); }
.w-earn[open] summary::before { content:"▾ "; }
.w-earn-intro { font-size:13px; color:var(--txt); margin:0 0 12px; line-height:1.5; }
.w-earn-item { margin:10px 0; padding:10px 12px; background:var(--sur2); border-radius:8px; }
.w-earn-h { font-size:13px; font-weight:600; color:var(--txt); margin-bottom:3px; }
.w-earn-d { font-size:12.5px; color:var(--muted); line-height:1.5; }
.w-earn-note { font-size:11.5px; color:var(--muted); margin:12px 0 0; font-style:italic; line-height:1.45; }
.w-card { background:var(--sur); border:1px solid var(--brd); border-radius:var(--r); overflow:hidden; }
.w-head { background:var(--sur2); border-bottom:1px solid var(--brd); padding:.65rem 1.1rem;
          display:flex; align-items:center; justify-content:space-between; }
.w-head h3 { margin:0; font-size:13.5px; font-weight:600; }
.w-body { padding:1rem 1.1rem; }

.id-row { display:flex; align-items:baseline; gap:10px; padding:7px 0;
          border-bottom:1px solid var(--brd); font-size:13px; }
.id-row:last-child { border-bottom:none; }
.id-label { width:120px; flex-shrink:0; font-size:11px; font-weight:700;
            text-transform:uppercase; letter-spacing:.06em; color:var(--dim); }
.id-val { flex:1; font-size:12.5px; color:var(--txt); word-break:break-all; }
.id-val.mono { font-family:var(--mono); font-size:11px; color:var(--grn); }
.copyable { cursor:pointer; }
.copyable:hover { color:var(--acc); }

.inline-form { display:flex; gap:8px; flex-wrap:wrap; }
.inline-form input, .w-body input[type=text], .w-body input[type=number], .w-body input[type=password] {
  flex:1; min-width:140px; padding:10px 12px; background:var(--bg);
  border:1px solid var(--brd2); border-radius:var(--rs); color:var(--txt);
  font-size:14px; outline:none; transition:border-color .15s, box-shadow .15s; }
.inline-form input:focus, .w-body input:focus {
  border-color:var(--grn); box-shadow:0 0 0 3px rgba(0,230,118,0.12); }
.w-body input::placeholder { color:var(--muted); }
.btn-prim { padding:10px 18px; background:var(--green-dim,#00c853); color:#062b16; border:1px solid var(--acc);
            border-radius:var(--rs); cursor:pointer; font-size:14px; font-weight:600;
            min-height:40px; transition:background .15s, transform .05s; }
.btn-prim:hover { background:var(--grn); box-shadow:0 0 16px rgba(79,142,247,0.45); }
.btn-prim:active { transform:translateY(1px); }
.btn-prim:disabled { opacity:.4; cursor:not-allowed; }
.btn-sm { padding:8px 14px; font-size:13px; background:var(--sur2); border:1px solid var(--brd2);
          border-radius:var(--rs); color:var(--txt); cursor:pointer; min-height:36px;
          font-weight:500; transition:border-color .15s, color .15s; }
.btn-sm:hover { border-color:var(--acc); color:var(--acc); }

.balance-row { display:flex; gap:12px; flex-wrap:wrap; }
.bal-block { flex:1; min-width:130px; display:flex; flex-direction:column; gap:4px;
             background:var(--sur2); border:1px solid var(--brd); border-radius:var(--rs);
             padding:12px 14px; }
.bal-label { font-size:10.5px; font-weight:700; text-transform:uppercase;
             letter-spacing:.07em; color:var(--dim); }
.bal-val   { font-size:1.35rem; font-weight:800; line-height:1.15; color:var(--txt);
             font-family:var(--mono); word-break:break-all; }
.bal-unit  { font-size:11px; color:var(--muted); }

.escrow-row { display:flex; align-items:center; gap:10px; padding:8px 0;
              border-bottom:1px solid var(--brd); font-size:12.5px; }
.escrow-row:last-child { border-bottom:none; }
.escrow-id   { font-family:var(--mono); font-size:10px; color:var(--muted); }
.escrow-amt  { font-weight:700; color:var(--amber); }
.escrow-status { font-size:11px; padding:1px 7px; border-radius:9999px; font-weight:600; }
.es-funded   { background:rgba(126,226,168,.1); color:var(--amber); border:1px solid rgba(126,226,168,.3); }
.es-released { background:rgba(0,230,118,.1); color:var(--grn);   border:1px solid rgba(0,230,118,.3); }
.es-disputed { background:rgba(240,82,82,.1); color:var(--red);   border:1px solid rgba(240,82,82,.3); }

.status-line { margin-top:8px; font-size:12.5px; color:var(--muted); }
.empty-hint  { font-size:13px; color:var(--muted); font-style:italic; }
@media(max-width:600px){ .balance-row { flex-direction:column; } }
</style>

<script>
const WT = ]] .. (require("cjson.safe").encode({
  loading = t("wallet.loading"), no_connection = t("wallet.no_connection"),
  no_open_escrows = t("wallet.no_open_escrows"),
  error = t("wallet.error"),
  enter_key_or_addr = t("wallet.enter_key_or_addr"), invalid_address = t("wallet.invalid_address"),
  opened_readonly = t("wallet.opened_readonly"), deriving = t("wallet.deriving"), opened = t("wallet.opened"), error_word = t("wallet.error_word"),
  es_funded = t("wallet.es_funded"), es_released = t("wallet.es_released"), es_disputed = t("wallet.es_disputed"),
  es_cancel_requested = t("wallet.es_cancel_requested"), es_refunded = t("wallet.es_refunded"),
  balance_loading = t("wallet.balance_loading"), readonly_hint = t("wallet.readonly_hint"),
  balance_unavailable = t("wallet.balance_unavailable"),
  seed_wrong_pass = t("wallet.seed_wrong_pass"), seed_pass_set = t("wallet.seed_pass_set"),
  seed_pass_removed = t("wallet.seed_pass_removed"), seed_recreate_confirm = t("wallet.seed_recreate_confirm"),
  seed_recreated = t("wallet.seed_recreated"),
  seed_enc_tooshort = t("wallet.seed_enc_tooshort"), seed_encrypt_confirm = t("wallet.seed_encrypt_confirm"),
  seed_encrypted_ok = t("wallet.seed_encrypted_ok"), wallet_unlocked = t("wallet.wallet_unlocked"),
  enter_recipient_amount = t("wallet.enter_recipient_amount"), sending = t("wallet.sending"),
  sent_tx = t("wallet.sent_tx"), enter_addr_amount = t("wallet.enter_addr_amount"),
  fee_added = t("wallet.fee_added"), fee_inclusive = t("wallet.fee_inclusive"),
  fee_hint_added = t("wallet.fee_hint_added"), fee_hint_inclusive = t("wallet.fee_hint_inclusive"),
  open_first = t("wallet.open_first"),
  minting = t("wallet.minting"), minted_tx = t("wallet.minted_tx"),
  payout_saving = t("wallet.payout_saving"), payout_saved = t("wallet.payout_saved"),
  stake_title = t("wallet.stake_title"), stake_validators = t("wallet.stake_validators"), stake_you_are = t("wallet.stake_you_are"), stake_you_not = t("wallet.stake_you_not"), stake_min = t("wallet.stake_min"), stake_sending = t("wallet.stake_sending"), stake_ok = t("wallet.stake_ok"), stake_unstaked = t("wallet.stake_unstaked"),
}) or "{}") .. [[;
async function copy(el) {
  await navigator.clipboard.writeText(el.textContent).catch(()=>{});
  const orig = el.style.color;
  el.style.color = 'var(--grn)';
  setTimeout(() => el.style.color = orig, 800);
}

async function loadEscrows() {
  const list = document.getElementById('escrow-list');
  list.innerHTML = '<div class="empty-hint">' + WT.loading + '</div>';
  const r = await fetch('/api/v1/escrow?all=1').catch(()=>({ok:false}));
  if (!r.ok) { list.innerHTML = '<div class="empty-hint">' + WT.no_connection + '</div>'; return; }
  const d = await r.json();
  const escrows = d.escrows || [];
  if (!escrows.length) { list.innerHTML = '<div class="empty-hint">' + WT.no_open_escrows + '</div>'; return; }
  const statusMap = {funded:'es-funded',released:'es-released',disputed:'es-disputed',refunded:'es-released'};
  const labelMap  = {funded:WT.es_funded,released:WT.es_released,disputed:WT.es_disputed,
                     cancel_requested:WT.es_cancel_requested,refunded:WT.es_refunded};
  // R572: Aktionen je Rolle – vorher gab es nur die Statusanzeige, Storno war
  // nur unmittelbar nach dem Kauf erreichbar und nach dem Neuladen weg.
  list.innerHTML = escrows.map(e => {
    const id = e.escrow_id || '';
    // Bewerten (R609): Der Link steckte bisher nur im Kaufvertrag.
    let acts = '<a class="btn-sm" href="/api/v1/contracts/' + id + '/html" target="_blank">📄 Vertrag</a>' +
               '<a class="btn-sm" href="/ratings?escrow=' + id + '">⭐ Bewerten</a>';
    if (e.role === 'buyer' && e.status === 'funded') {
      acts = '<button class="btn-sm" onclick="escAction(\'' + id + '\',\'confirm\')">✅ Ware OK</button>' +
             '<button class="btn-sm btn-danger" onclick="escAction(\'' + id + '\',\'cancel\')">↩ Storno</button>' + acts;
    } else if (e.role === 'buyer' && e.status === 'cancel_requested') {
      acts = '<button class="btn-sm" onclick="escReturn(\'' + id + '\')">📦 Rücksendung eintragen</button>' + acts;
    } else if (e.role === 'seller' && e.status === 'return_submitted') {
      acts = '<button class="btn-sm" onclick="escAction(\'' + id + '\',\'confirm-return\')">✅ Rückerhalt bestätigen</button>' + acts;
    }
    return '<div class="escrow-row">' +
      '<span class="escrow-id">#' + id.slice(0, 10) + '…</span>' +
      '<span class="escrow-amt">' + (e.amount_fnd || 0).toFixed(2) + ' FND</span>' +
      '<span class="escrow-status ' + (statusMap[e.status] || 'es-funded') + '">' + (labelMap[e.status] || e.status) + '</span>' +
      '<span class="escrow-role">' + (e.role === 'buyer' ? 'Kauf' : 'Verkauf') + '</span>' +
      '<span class="escrow-acts">' + acts + '</span></div>';
  }).join('');
}

// Aktion auf einer Hinterlegung ausführen (Storno, Erhalt, Rückerhalt).
async function escAction(id, what) {
  const texte = { confirm: 'Ware als in Ordnung bestätigen? Danach wird der Betrag ausgezahlt.',
                  cancel: 'Storno beantragen? Du schickst die Ware zurück, der Betrag wird dann erstattet.',
                  'confirm-return': 'Rückerhalt bestätigen? Der Betrag geht zurück an den Käufer.' };
  if (!confirm(texte[what] || 'Fortfahren?')) return;
  try {
    const r = await fetch('/api/v1/escrow/' + encodeURIComponent(id) + '/' + what, { method: 'POST', credentials: 'same-origin' });
    const d = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(d.error || ('HTTP ' + r.status));
    if (window.fundusToast) fundusToast('✓ Gespeichert – wird mit dem nächsten Block wirksam.');
    setTimeout(loadEscrows, 6000);
  } catch (e) { alert('✗ ' + e.message); }
}

// Rücksendung mit Sendungsnummer eintragen.
async function escReturn(id) {
  const t = prompt('Sendungsnummer der Rücksendung (Beleg für den Verkäufer):');
  if (t === null || !t.trim()) return;
  try {
    const r = await fetch('/api/v1/escrow/' + encodeURIComponent(id) + '/return', {
      method: 'POST', credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ tracking: t.trim() })
    });
    const d = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(d.error || ('HTTP ' + r.status));
    if (window.fundusToast) fundusToast('✓ Eingetragen.');
    setTimeout(loadEscrows, 6000);
  } catch (e) { alert('✗ ' + e.message); }
}

// Beim Laden: offene Escrows der eingeloggten Identität versuchen (still bei 401).
loadEscrows().catch(()=>{});
</script>
]],
  t("wallet.identity"),
  addr
))

  -- FND-Wallet-Sektion (Adresse aus Seed/Email+PW, Transfer, Test-Mint).
  -- Roher Block (kein string.format) → kein %-Escaping nötig.
  ngx.print([==[
<div class="wallet-layout" style="margin-top:12px">
<div class="w-card">
  <div class="w-head"><h3>]==] .. t("wallet.earnings_title") .. [==[</h3>
    <button class="btn-sm" onclick="loadEarnings()" title="Aktualisieren">&#8635;</button>
  </div>
  <div class="w-body">
    <div id="wallet-locked-banner" class="seed-warn" style="display:none">
      <strong>]==] .. t("wallet.wallet_locked_title") .. [==[</strong>
      <p>]==] .. t("wallet.wallet_locked_hint") .. [==[</p>
      <input type="password" id="unlock-pass" placeholder="]==] .. t("wallet.seed_pass_ph") .. [==[" style="margin-bottom:6px">
      <button class="btn-sm" onclick="unlockWallet()">]==] .. t("wallet.wallet_unlock_btn") .. [==[</button>
      <div id="unlock-out" class="status-line"></div>
    </div>
    <div id="earnings-box" class="earn-grid">
      <div class="earn-cell"><span class="earn-num" id="earn-pending">–</span><span class="earn-lbl">]==] .. t("wallet.earn_pending") .. [==[</span></div>
      <div class="earn-cell"><span class="earn-num" id="earn-pending-fnd">–</span><span class="earn-lbl">]==] .. t("wallet.earn_pending_fnd") .. [==[</span></div>
      <div class="earn-cell"><span class="earn-num" id="earn-pending-ufnd">–</span><span class="earn-lbl">]==] .. t("wallet.earn_pending_ufnd") .. [==[</span></div>
      <div class="earn-cell"><span class="earn-num" id="earn-fetch">–</span><span class="earn-lbl">]==] .. t("wallet.earn_fetch_mb") .. [==[</span></div>
      <div class="earn-cell"><span class="earn-num" id="earn-hosting">–</span><span class="earn-lbl">]==] .. t("wallet.earn_hosting_cnt") .. [==[</span></div>
    </div>
    <div id="earn-status" class="status-line"></div>
    <div id="reward-target" class="w-hint" style="margin-top:8px"></div>
    <div id="reward-actions" style="display:none;margin-top:6px">
      <button class="btn-sm btn-prim" onclick="rewardToMyWallet()">Einnahmen an meine Wallet</button>
      <button class="btn-sm" onclick="rewardToNode()">Zurück auf Node-Wallet</button>
      <div id="reward-out" class="status-line"></div>
    </div>
    <div id="seed-backup" style="display:none">
      <div class="seed-warn">
        <strong>]==] .. t("wallet.seed_backup_title") .. [==[</strong>
        <p>]==] .. t("wallet.seed_backup_hint") .. [==[</p>
        <code class="seed-words"></code>
        <button class="btn-sm" onclick="confirmSeedBackup()" style="margin-top:10px">]==] .. t("wallet.seed_confirm_btn") .. [==[</button>
      </div>
    </div>
    <button class="btn-sm" id="earn-open-node" onclick="openNodeWallet()" style="margin-top:8px;display:none">]==] .. t("wallet.open_node_wallet") .. [==[</button>
    <div id="node-wal-state" class="w-open" style="display:none;margin-top:8px"></div>
    <details class="w-payout" style="margin-top:10px">
      <summary>]==] .. t("wallet.stake_title") .. [==[</summary>
      <div style="padding:10px 0">
        <p class="w-hint">]==] .. t("wallet.stake_hint") .. [==[</p>
        <div id="stake-status" class="status-line" style="margin-bottom:8px"></div>
        <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">
          <input type="number" id="stake-amount" min="10" step="1" placeholder="]==] .. t("wallet.stake_amount_ph") .. [==[" style="flex:1;min-width:120px">
          <button class="btn-sm btn-prim" onclick="doStake()">]==] .. t("wallet.stake_btn") .. [==[</button>
          <button class="btn-sm" onclick="doUnstake()">]==] .. t("wallet.unstake_btn") .. [==[</button>
        </div>
        <div id="stake-out" class="status-line" style="margin-top:6px"></div>
      </div>
    </details>
    <details class="w-payout" style="margin-top:10px">
      <summary>]==] .. t("wallet.payout_title") .. [==[</summary>
      <div style="padding:10px 0">
        <p class="w-hint">]==] .. t("wallet.payout_hint") .. [==[</p>
        <input type="text" id="payout-target" placeholder="]==] .. t("wallet.payout_target_ph") .. [==[" style="margin-bottom:6px">
        <div class="fee-mode-row" style="margin:8px 0;font-size:12.5px">
          <label style="margin-right:14px;cursor:pointer">
            <input type="radio" name="payout-mode" value="" checked onchange="payoutModeChanged()"> ]==] .. t("wallet.payout_mode_off") .. [==[
          </label>
          <label style="margin-right:14px;cursor:pointer">
            <input type="radio" name="payout-mode" value="threshold" onchange="payoutModeChanged()"> ]==] .. t("wallet.payout_mode_threshold") .. [==[
          </label>
          <label style="cursor:pointer">
            <input type="radio" name="payout-mode" value="interval" onchange="payoutModeChanged()"> ]==] .. t("wallet.payout_mode_interval") .. [==[
          </label>
        </div>
        <div id="payout-threshold-row" style="display:none;margin-bottom:6px">
          <input type="number" id="payout-threshold" min="0" step="1" placeholder="]==] .. t("wallet.payout_threshold_ph") .. [==[">
        </div>
        <div id="payout-interval-row" style="display:none;margin-bottom:6px">
          <input type="number" id="payout-interval" min="0" step="0.5" placeholder="]==] .. t("wallet.payout_interval_ph") .. [==[">
        </div>
        <button class="btn-sm btn-prim" onclick="savePayout()">]==] .. t("wallet.payout_save") .. [==[</button>
        <div id="payout-out" class="status-line"></div>
      </div>
    </details>
    <details class="seed-manage" style="margin-top:10px">
      <summary>]==] .. t("wallet.seed_manage_title") .. [==[</summary>
      <div style="padding:10px 0">
        <p class="w-hint">]==] .. t("wallet.seed_manage_hint") .. [==[</p>
        <input type="password" id="seed-reveal-pass" placeholder="]==] .. t("wallet.seed_pass_ph") .. [==[" style="margin-bottom:6px">
        <button class="btn-sm" onclick="revealSeed()">]==] .. t("wallet.seed_reveal_btn") .. [==[</button>
        <div id="seed-reveal-out" class="seed-words" style="display:none;margin-top:8px"></div>
        <hr style="border:none;border-top:1px solid var(--brd);margin:12px 0">
        <p class="w-hint">]==] .. t("wallet.seed_setpass_hint") .. [==[</p>
        <input type="password" id="seed-new-pass" placeholder="]==] .. t("wallet.seed_newpass_ph") .. [==[" style="margin-bottom:6px">
        <button class="btn-sm" onclick="setSeedPass()">]==] .. t("wallet.seed_setpass_btn") .. [==[</button>
        <div id="seed-pass-out" class="status-line"></div>
        <hr style="border:none;border-top:1px solid var(--brd);margin:12px 0">
        <p class="w-hint">]==] .. t("wallet.seed_encrypt_hint") .. [==[</p>
        <input type="password" id="seed-enc-pass" placeholder="]==] .. t("wallet.seed_encpass_ph") .. [==[" style="margin-bottom:6px">
        <button class="btn-warn" onclick="encryptSeed()">]==] .. t("wallet.seed_encrypt_btn") .. [==[</button>
        <div id="seed-enc-out" class="status-line"></div>
        <hr style="border:none;border-top:1px solid var(--brd);margin:12px 0">
        <p class="w-hint" style="color:var(--warning)">]==] .. t("wallet.seed_recreate_warn") .. [==[</p>
        <button class="btn-warn" onclick="recreateWallet()">]==] .. t("wallet.seed_recreate_btn") .. [==[</button>
        <div id="seed-recreate-out" class="status-line"></div>
      </div>
    </details>
    <p class="w-hint">]==] .. t("wallet.earnings_hint") .. [==[</p>
  </div>
</div>
<div class="w-card">
  <div class="w-head"><h3>]==] .. t("wallet.create_open") .. [==[</h3></div>
  <div class="w-body">
    <p class="w-hint">Mit Schlüssel (30 Wörter oder E-Mail+Passwort) öffnest du
    die Wallet voll — die Adresse wird daraus automatisch berechnet, Senden ist
    möglich. Ohne Schlüssel, nur mit Adresse, öffnet sie read-only (ansehen/
    empfangen). Der Seed wird nur an deinen eigenen Node gesendet, dort einmalig
    zum Signieren genutzt und sofort verworfen.</p>
    <div class="w-label">]==] .. t("wallet.with_key") .. [==[</div>
    <div class="w-tabs">
      <button id="tab-words" class="w-tab active" onclick="walTab('words')">30 Wörter</button>
      <button id="tab-emailpw" class="w-tab" onclick="walTab('emailpw')">]==] .. t("wallet.tab_emailpw") .. [==[</button>
    </div>
    <div id="pane-words" class="w-pane">
      <textarea id="wal-words" rows="3" placeholder="30 Wörter, durch Leerzeichen getrennt"></textarea>
    </div>
    <div id="pane-emailpw" class="w-pane" style="display:none">
      <input type="email" id="wal-email" placeholder="]==] .. t("wallet.ph_email") .. [==[">
      <input type="password" id="wal-pass" placeholder="]==] .. t("wallet.ph_password") .. [==[">
      <label class="w-gen"><input type="checkbox" id="wal-newwords"> Neue 30 Wörter generieren &amp; anzeigen</label>
    </div>
    <div class="w-or">— oder —</div>
    <div class="w-label">]==] .. t("wallet.addr_only") .. [==[</div>
    <input type="text" id="wal-addr" placeholder="]==] .. t("wallet.ph_address") .. [==[">
    <button class="btn-prim" onclick="walDerive()">]==] .. t("wallet.open_wallet") .. [==[</button>
    <div id="wal-derive-out" class="status-line"></div>
    <div id="wal-open-state" class="w-open" style="display:none"></div>
    <div id="wal-words-backup" class="w-backup" style="display:none"></div>
  </div>
</div>

<div class="w-card">
  <div class="w-head"><h3>]==] .. t("wallet.transfer_title") .. [==[</h3></div>
  <div class="w-body">
    <input type="text" id="wal-to" placeholder="]==] .. t("wallet.ph_recipient") .. [==[">
    <input type="number" id="wal-amount" placeholder="]==] .. t("wallet.ph_amount") .. [==[" step="0.0001" min="0" oninput="walUpdateFeeHint()">
    <div class="fee-mode-row" style="margin:6px 0;font-size:12.5px">
      <label style="margin-right:14px;cursor:pointer">
        <input type="radio" name="wal-fee-mode" value="added" checked onchange="walUpdateFeeHint()"> ]==] .. t("wallet.fee_added") .. [==[
      </label>
      <label style="cursor:pointer">
        <input type="radio" name="wal-fee-mode" value="inclusive" onchange="walUpdateFeeHint()"> ]==] .. t("wallet.fee_inclusive") .. [==[
      </label>
    </div>
    <div id="wal-fee-hint" class="w-hint" style="margin:4px 0"></div>
    <button class="btn-prim" onclick="walTransfer()">]==] .. t("wallet.send") .. [==[</button>
    <div id="wal-transfer-out" class="status-line"></div>
    <p class="w-hint">]==] .. t("wallet.sign_note") .. [==[</p>
  </div>
</div>

<div class="w-card">
  <div class="w-head">
    <h3>]==] .. t("wallet.open_escrows") .. [==[</h3>
    <button class="btn-sm" onclick="loadEscrows()" aria-label="Neu laden">↻</button>
  </div>
  <div class="w-body">
    <div id="escrow-list"><div class="empty-hint">]==] .. t("wallet.loading") .. [==[</div></div>
  </div>
</div>
</div><!-- wallet-layout -->

<style>

/* R823: Letzte Bewegungen */
.wv-zeile { display:flex; align-items:center; gap:10px; padding:8px 0; border-bottom:1px solid var(--brd, #2e3348); }
.wv-zeile:last-child { border-bottom:none; }
.wv-links { flex:1; min-width:0; }
.wv-titel { font-size:14px; color:var(--text); display:flex; align-items:center; gap:6px; flex-wrap:wrap; }
.wv-meta { font-size:11.5px; color:var(--muted); margin-top:2px; }
.wv-meta code { font-size:11px; white-space:nowrap; }
.wv-betrag { font-variant-numeric:tabular-nums; font-weight:600; white-space:nowrap; font-size:14px; }
.wv-plus { color:var(--grn); }
.wv-minus { color:#ff8a80; }
.wv-marke { font-size:10.5px; font-weight:600; padding:1px 7px; border-radius:9px; letter-spacing:.02em; }
.wv-belohnung { background:rgba(0,230,118,.15); color:var(--grn); border:1px solid rgba(0,230,118,.4); }
.wv-gebuehr { background:rgba(255,255,255,.06); color:var(--muted); border:1px solid var(--brd, #2e3348); }
/* R822: Beträge ausblenden – weichgezeichnet statt entfernt, damit die
   Seite nicht springt. Wer auf den Bildschirm schaut, liest nichts ab. */
.wal-verborgen .bal-val, .wal-verborgen .bal-geheim { filter: blur(8px); user-select: none; }
.w-pane input:not([type=checkbox]), .w-pane textarea, #wal-to, #wal-amount, #wal-mint-to, #wal-mint-amount, #wal-addr {
  width:100%; margin:4px 0; padding:8px; border:1px solid var(--brd);
  border-radius:8px; background:var(--bg,#111); color:var(--txt); font-size:13px; }
.w-label { font-size:12px; color:var(--muted); margin:8px 0 4px; font-weight:600; }
.w-or { text-align:center; font-size:11.5px; color:var(--muted); margin:10px 0 2px; }
.w-gen { display:flex; align-items:center; gap:8px; font-size:12.5px; color:var(--muted); margin-top:6px; }
.w-gen input[type=checkbox] { width:16px; height:16px; flex:0 0 auto; margin:0; }
.w-tabs { display:flex; gap:6px; margin:4px 0 10px; }
.w-tab { padding:7px 14px; font-size:13px; font-weight:600; cursor:pointer;
  background:var(--sur2); color:var(--muted); border:1px solid var(--brd);
  border-radius:8px; transition:background .15s, color .15s, border-color .15s; }
.w-tab:hover { color:var(--txt); border-color:var(--brd2); }
.w-tab.active { background:var(--accent-bg,rgba(120,120,255,.12)); color:var(--txt);
  border-color:var(--green); }
.earn-grid { display:flex; gap:10px; flex-wrap:wrap; }
.earn-cell { flex:1; min-width:90px; display:flex; flex-direction:column; gap:2px;
  padding:10px 12px; background:var(--sur2); border-radius:8px; text-align:center; }
.earn-num { font-size:20px; font-weight:700; color:var(--green); font-family:var(--mono,monospace); }
.earn-lbl { font-size:11px; color:var(--muted); }
@keyframes earnFlash { 0% { transform:scale(1.25); color:var(--grn,#00e676); } 100% { transform:scale(1); } }
.earn-flash { animation:earnFlash .6s ease-out; }
.seed-warn { margin:10px 0; padding:12px 14px; background:rgba(0,230,118,.1);
  border:1px solid var(--warning); border-radius:8px; }
.seed-warn strong { color:var(--warning); font-size:13px; }
.seed-warn p { font-size:12px; color:var(--muted); margin:4px 0 8px; line-height:1.5; }
.seed-words { display:block; padding:10px; background:var(--sur2); border-radius:6px;
  font-family:monospace; font-size:13px; line-height:1.7; word-spacing:3px;
  color:var(--txt); word-break:break-word; }
.seed-manage summary { cursor:pointer; font-size:13px; font-weight:600; color:var(--txt);
  padding:6px 0; user-select:none; }
.seed-manage summary:hover { color:var(--green); }
.w-backup { margin-top:8px; padding:10px; background:rgba(0,230,118,.08);
  border:1px solid rgba(0,230,118,.3); border-radius:8px; font-size:13px;
  word-break:break-word; font-family:monospace; }
.w-open { margin-top:8px; padding:10px; background:rgba(0,230,118,.07);
  border:1px solid rgba(0,230,118,.3); border-radius:8px; font-size:12.5px;
  word-break:break-word; }
.w-hint { font-size:12px; color:var(--muted); margin:6px 0 0; }

/* Deutlich sichtbare Umrandung für Buttons + Eingabefelder im Wallet-Bereich
   (wie die Ergebnis-Karten .w-open/.w-backup). Überschreibt das border:none der
   Basis-Buttons. */
.w-body .btn-prim, .w-body .btn-warn {
  border:1px solid var(--acc) !important; margin-top:6px;
  box-shadow:0 0 0 1px rgba(56,124,255,.12); }
.w-body .btn-warn {
  background:rgba(0,230,118,.12); color:var(--txt);
  border-color:rgba(0,230,118,.55) !important;
  box-shadow:0 0 0 1px rgba(0,230,118,.12); }
.w-body .btn-warn:hover { background:rgba(0,230,118,.2); }
.w-body input:not([type=checkbox]), .w-body textarea {
  border:1px solid var(--brd2); }
.w-body input:not([type=checkbox]):focus, .w-body textarea:focus {
  border-color:var(--acc); outline:none; }
/* Jede Eingabe/Aktion klarer als Gruppe absetzen */
.w-pane { padding:8px; border:1px solid var(--brd); border-radius:8px;
  background:rgba(255,255,255,.02); margin-bottom:4px; }
</style>

<script>
function walTab(which){
  ['words','emailpw'].forEach(function(m){
    document.getElementById('tab-'+m).classList.toggle('active', which===m);
    document.getElementById('pane-'+m).style.display = which===m ? 'block':'none';
  });
}
function walKeyMode(){
  return document.getElementById('tab-words').classList.contains('active') ? 'words' : 'emailpw';
}
function walHasKey(){
  if (walKeyMode()==='words') {
    return document.getElementById('wal-words').value.trim().length > 0;
  }
  return document.getElementById('wal-email').value.trim().length > 0
      && document.getElementById('wal-pass').value.length > 0;
}
function walSeedBody(){
  if (walKeyMode()==='words') {
    const w = document.getElementById('wal-words').value.trim().split(/\s+/).filter(Boolean);
    return { words: w };
  }
  return {
    email: document.getElementById('wal-email').value.trim(),
    password: document.getElementById('wal-pass').value
  };
}
async function walDerive(){
  const out = document.getElementById('wal-derive-out');
  // Automatik: Schlüssel vorhanden → voll ableiten; sonst Adresse → read-only.
  if (!walHasKey()) {
    const a = document.getElementById('wal-addr').value.trim();
    if (!a) {
      out.textContent=WT.enter_key_or_addr;
      out.style.color='var(--red)'; return;
    }
    if (!/^0x[0-9a-fA-F]{40}$/.test(a)) {
      out.textContent=WT.invalid_address; out.style.color='var(--red)'; return;
    }
    out.innerHTML=WT.opened_readonly+'<code>'+a+'</code>'; out.style.color='var(--grn)';
    window.walOpenAddress = a;
    window.walReadOnly = true;
    { const mt = document.getElementById('wal-mint-to'); if (mt) mt.value = a; }
    await walShowBalance(a);
    return;
  }
  window.walReadOnly = false;
  out.textContent = WT.deriving; out.style.color = 'var(--muted)';
  try {
    const body = walSeedBody();
    const r = await fetch('/api/v1/wallet/derive', {
      method:'POST', headers:{'Content-Type':'application/json'},
      body: JSON.stringify(body)
    });
    const d = await r.json();
    if (!r.ok) { out.textContent = '✗ ' + (d.error||WT.error_word); out.style.color='var(--red)'; return; }
    out.innerHTML = WT.opened + '<code>' + d.address + '</code>';
    out.style.color = 'var(--grn)';
    // Wallet als geöffnet markieren: Adresse merken, Balance laden, Felder vorbelegen.
    window.walOpenAddress = d.address;
    { const mt = document.getElementById('wal-mint-to'); if (mt) mt.value = d.address; }
    await walShowBalance(d.address);
    if (d.words && d.words.length) {
      const bk = document.getElementById('wal-words-backup');
      bk.style.display = 'block';
      bk.innerHTML = '<strong>]==] .. t("wallet.your_words") .. [==[</strong><br>' + d.words.join(' ');
    }
  } catch(e){ out.textContent = '✗ ' + e.message; out.style.color='var(--red)'; }
}
// Auto-Update: pollt die Chain-Höhe; steigt sie (= neuer Block, evtl. mit einer
// Tx an die geöffnete Wallet), wird die Balance neu geladen. Effizient, weil die
// Balance nur bei echten Blöcken neu abgefragt wird, nicht im festen Takt.
let walLastHeight = -1;
async function walHeightWatch(){
  if (!window.walOpenAddress) return;
  try {
    const r = await fetch('/api/v1/chain/status');
    if (!r.ok) return;
    const d = await r.json();
    if (typeof d.height === 'number' && d.height !== walLastHeight) {
      const first = walLastHeight < 0;
      walLastHeight = d.height;
      if (!first) { await walShowBalance(window.walOpenAddress); } // nur bei Änderung
    }
  } catch(e){ /* offline: stiller Retry beim nächsten Tick */ }
}
setInterval(walHeightWatch, 5000);

// Nur schreiben, wenn sich der Inhalt ändert – verhindert Flackern bei den
// regelmäßigen Aktualisierungen (seit R489 alle 5 s ein neuer Block).
function wSetHTML(el, html){
  if (!el) return;
  if (el._wh !== html) { el.innerHTML = html; el._wh = html; }
}
// ── Eigene Wallet automatisch zeigen (R822) ───────────────────────────────
// Der Node kennt die Adresse der Anmeldung. Kontostand und Hinterlegungen
// stehen öffentlich auf der Chain – sie anzuzeigen braucht keinen Schlüssel
// und gibt nichts preis. SENDEN verlangt weiterhin den Schlüssel
// (walReadOnly bleibt gesetzt, walTransfer prüft das).
const WAL_LS_AUTO = 'fundus_wallet_auto', WAL_LS_AUGE = 'fundus_wallet_verborgen';
function walLs(k, v){ try { if (v === undefined) return localStorage.getItem(k); localStorage.setItem(k, v); } catch(e){ return null; } }
function walFmt(n){ return Number(n||0).toLocaleString('de-DE', {minimumFractionDigits:4, maximumFractionDigits:4}); }
async function walEigeneHinterlegungen(){
  const ein = document.getElementById('bal-eingehend');
  try {
    const r = await fetch('/api/v1/escrow', {credentials:'same-origin'});
    if (!r.ok) return;
    const d = await r.json();
    let gesperrt = 0, eingehend = 0, n = 0;
    (d.escrows || []).forEach(function(e){
      if (e.status === 'closed') return;
      if (e.role === 'buyer') gesperrt += Number(e.amount_fnd || 0);
      else { eingehend += Number(e.amount_fnd || 0); n++; }
    });
    const el = document.getElementById('bal-escrow'); if (el) el.textContent = walFmt(gesperrt);
    if (ein) {
      ein.style.display = n ? '' : 'none';
      ein.innerHTML = n ? 'Eingehend aus ' + n + (n === 1 ? ' Verkauf' : ' Verkäufen') + ' in Hinterlegung: <strong class="bal-geheim">' + walFmt(eingehend) + ' FND</strong>' : '';
    }
  } catch(e) {}
}
function walAugeSetzen(verborgen){
  document.body.classList.toggle('wal-verborgen', verborgen);
  const b = document.getElementById('wal-auge');
  if (b) { b.textContent = verborgen ? '🙈' : '👁'; b.setAttribute('aria-pressed', verborgen ? 'true' : 'false');
           b.title = verborgen ? 'Beträge zeigen' : 'Beträge ausblenden'; b.setAttribute('aria-label', b.title); }
}
async function walAutoOeffnen(){
  // walletauth.js lädt die Anmeldung nachträglich – kurz darauf warten.
  for (let i = 0; i < 40 && !(window.WALLET && window.WALLET.loaded); i++) await new Promise(function(r){ setTimeout(r, 125); });
  const addr = window.WALLET && window.WALLET.address;
  if (!addr || !/^0x[0-9a-fA-F]{40}$/.test(addr)) return;   // nie die Fundus-ID als Wallet
  if (window.walOpenAddress) return;                            // schon von Hand geöffnet
  window.walOpenAddress = addr;
  window.walReadOnly = true;
  await walShowBalance(addr);
}
(function(){
  const auto = document.getElementById('wal-auto');
  const an = walLs(WAL_LS_AUTO) !== '0';        // ab Werk an
  if (auto) {
    auto.checked = an;
    auto.addEventListener('change', function(){ walLs(WAL_LS_AUTO, auto.checked ? '1' : '0'); if (auto.checked) walAutoOeffnen(); });
  }
  walAugeSetzen(walLs(WAL_LS_AUGE) === '1');
  const auge = document.getElementById('wal-auge');
  if (auge) auge.addEventListener('click', function(){
    const v = !document.body.classList.contains('wal-verborgen');
    walLs(WAL_LS_AUGE, v ? '1' : '0'); walAugeSetzen(v);
  });
  if (an) walAutoOeffnen();
})();

// ── Letzte Bewegungen (R823) ──────────────────────────────────────────────
// Aus dem Transaktionsindex des Nodes. Belohnungen und Gebühren sind eigens
// markiert; die Gebühr einer eigenen Transaktion steht als eigene Zeile.
var WAL_ARTEN = {
  ueberweisung:        ['Überweisung', ''],
  gebuehr:             ['Transaktion', 'gebuehr'],
  gebuehr_einnahme:    ['Gebühreneinnahme', 'belohnung'],
  belohnung_validator: ['Validator-Anteil an Gebühren', 'belohnung'],
  belohnung_vorhaltung:['Vorhaltung und Übertragung', 'belohnung'],
  pq_schluessel:       ['Quantensicherer Schlüssel hinterlegt', ''],
  stake:               ['Stake gebunden', ''],
  unstake:             ['Stake gelöst', ''],
  stake_freigabe:      ['Stake freigegeben', ''],
  slash:               ['Stake entzogen', 'gebuehr'],
  sol_gutschrift:      ['SOL-Einzahlung', ''],
  hinterlegung:        ['Hinterlegung', ''],
  freigabe:            ['Freigabe aus Hinterlegung', ''],
  erstattung:          ['Erstattung', ''],
  tausch:              ['Tausch (HTLC)', ''],
  sonstiges:           ['Buchung', '']
};
// var statt let: wird schon vom automatischen Öffnen (weiter oben) gelesen,
// let wäre dort noch nicht angelegt.
var walVerlaufAdr = '', walVerlaufWeiter = '', walVerlaufNurErste = true;
function walVerlaufKarte(){
  let k = document.getElementById('wal-verlauf');
  if (k) return k;
  const nach = document.getElementById('bal-free');
  const karte = nach && nach.closest('.w-card');
  if (!karte) return null;
  karte.insertAdjacentHTML('afterend',
    '<div class="w-card" id="wal-verlauf"><div class="w-head"><h3>Letzte Bewegungen</h3></div>' +
    '<div class="w-body"><div id="wal-verlauf-stand" class="w-hint" style="display:none"></div>' +
    '<div id="wal-verlauf-liste"></div>' +
    '<button type="button" class="btn-sm" id="wal-verlauf-mehr" style="display:none;margin-top:8px">Ältere anzeigen</button></div></div>');
  document.getElementById('wal-verlauf-mehr').onclick = function(){ walVerlaufLaden(walVerlaufAdr, false); };
  return document.getElementById('wal-verlauf');
}
function walZeit(t){
  t = Number(t || 0);
  if (!t) return '';
  const d = new Date(t > 1e12 ? t : t * 1000);   // Sekunden oder Millisekunden
  return d.toLocaleDateString('de-DE', {day:'2-digit', month:'2-digit', year:'2-digit'}) + ' ' +
         d.toLocaleTimeString('de-DE', {hour:'2-digit', minute:'2-digit'});
}
function walKurz(a){ return a ? a.slice(0, 6) + '…' + a.slice(-4) : ''; }
function walEsc(t){ return String(t == null ? '' : t).replace(/[&<>"]/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]; }); }
async function walVerlaufLaden(addr, neu){
  if (!walVerlaufKarte()) return;
  if (neu) { walVerlaufAdr = addr; walVerlaufWeiter = ''; walVerlaufNurErste = true; }
  const liste = document.getElementById('wal-verlauf-liste');
  try {
    const q = '/api/v1/wallet/verlauf?address=' + encodeURIComponent(addr.toLowerCase()) +
              (!neu && walVerlaufWeiter ? '&vor=' + encodeURIComponent(walVerlaufWeiter) : '');
    const r = await fetch(q, {credentials:'same-origin'});
    if (!r.ok) return;
    const d = await r.json();
    const zeilen = (d.eintraege || []).map(function(e){
      const art = WAL_ARTEN[e.art] || WAL_ARTEN.sonstiges;
      const betrag = Number(e.fnd || 0);
      const plus = betrag > 0;
      let titel = art[0];
      if (e.art === 'ueberweisung') titel = plus ? 'Eingang' : 'Überweisung';
      const gegen = e.gegen ? (plus ? ' von ' : ' an ') + '<code title="' + walEsc(e.gegen) + '">' + walKurz(e.gegen) + '</code>' : '';
      const marke = art[1] === 'belohnung' ? '<span class="wv-marke wv-belohnung">Belohnung</span>'
                  : art[1] === 'gebuehr' ? '<span class="wv-marke wv-gebuehr">Gebühr</span>' : '';
      return '<div class="wv-zeile">' +
        '<div class="wv-links"><div class="wv-titel">' + walEsc(titel) + marke + '</div>' +
        '<div class="wv-meta">' + walZeit(e.t) + ' · Block ' + Number(e.h || 0).toLocaleString('de-DE') + gegen + '</div></div>' +
        '<div class="wv-betrag bal-geheim ' + (plus ? 'wv-plus' : 'wv-minus') + '">' + (plus ? '+' : '−') +
          Math.abs(betrag).toLocaleString('de-DE', {minimumFractionDigits:4, maximumFractionDigits:4}) + ' FND</div></div>';
    }).join('');
    if (neu) liste.innerHTML = zeilen || '<div class="w-hint">Noch keine Bewegungen.</div>';
    else { liste.insertAdjacentHTML('beforeend', zeilen); walVerlaufNurErste = false; }
    walVerlaufWeiter = d.weiter || '';
    document.getElementById('wal-verlauf-mehr').style.display = walVerlaufWeiter ? '' : 'none';
    // Solange der Index aufgebaut wird, den Fortschritt zeigen.
    const st = d.stand || {}, sEl = document.getElementById('wal-verlauf-stand');
    if (st.chain && st.bis + 5 < st.chain) {
      sEl.style.display = '';
      sEl.textContent = 'Verlauf wird aufgebaut: Block ' + Number(st.bis).toLocaleString('de-DE') + ' von ' +
        Number(st.chain).toLocaleString('de-DE') + ' (' + Math.floor(st.bis * 100 / st.chain) + ' %) – ältere Bewegungen folgen.';
    } else if (st.fehler) {
      sEl.style.display = ''; sEl.textContent = 'Verlauf vorübergehend unvollständig: ' + st.fehler;
    } else sEl.style.display = 'none';
  } catch(e) {}
}

async function walShowBalance(addr){
  const el = document.getElementById('wal-open-state');
  el.style.display = 'block';
  if (el.dataset.addr !== addr) { el.innerHTML = WT.balance_loading; el._wh = null; el.dataset.addr = addr; }
  const setTop = (id,v) => { const e=document.getElementById(id); if(e) e.textContent=v; };
  // Obere Adresse sofort auf die geöffnete Wallet setzen (unabhängig vom Saldo).
  setTop('top-wal-address', addr);
  // R823: Bewegungen mitführen – neu bei Adresswechsel, sonst nur die erste
  // Seite, solange niemand ältere aufgeklappt hat.
  if (addr !== walVerlaufAdr) walVerlaufLaden(addr, true);
  else if (walVerlaufNurErste) walVerlaufLaden(addr, true);
  try {
    const r = await fetch('/api/v1/wallet/balance?address=' + encodeURIComponent(addr));
    const d = await r.json();
    if (r.ok) {
      const fnd = (d.fnd!==undefined && d.fnd!==null) ? d.fnd : '?';
      wSetHTML(el, '<strong>]==] .. t("wallet.opened_wallet") .. [==[</strong> <code>' + addr +
        '</code><br>]==] .. t("wallet.balance_label") .. [==[ <strong class="bal-geheim">' + fnd + ' FND</strong>');
      // Obere Felder auf die geöffnete Wallet umstellen: freier Saldo aus der
      // nativen Chain. Escrow/Pending sind für eine geöffnete Fremdadresse nicht
      // ermittelbar → auf "–" setzen, damit keine irreführende 0 erscheint.
      const num = parseFloat(d.fnd);
      setTop('bal-free', isNaN(num) ? '?' : num.toLocaleString('de-DE', {minimumFractionDigits:4, maximumFractionDigits:4}));
      setTop('bal-escrow', '–');
      // R822: Für die EIGENE Wallet ist der Betrag ermittelbar – über die
      // Hinterlegungen der Anmeldung. Für fremde Adressen bleibt "–".
      if (window.WALLET && window.WALLET.address && addr.toLowerCase() === window.WALLET.address.toLowerCase()) {
        await walEigeneHinterlegungen();
      } else {
        const ein = document.getElementById('bal-eingehend'); if (ein) ein.style.display = 'none';
      }
    } else {
      wSetHTML(el, '<strong>]==] .. t("wallet.opened_wallet") .. [==[</strong> <code>' + addr +
        '</code><br><span style="color:var(--muted)">' + WT.balance_unavailable + (d.error||'Chain offline') + ')</span>');
    }
  } catch(e){
    wSetHTML(el, '<strong>]==] .. t("wallet.opened_wallet") .. [==[</strong> <code>' + addr + '</code>');
  }
}
function walFeeMode(){
  const el = document.querySelector('input[name="wal-fee-mode"]:checked');
  return el ? el.value : 'added';
}
function walUpdateFeeHint(){
  const hint = document.getElementById('wal-fee-hint');
  if (!hint) return;
  const amount = parseFloat(document.getElementById('wal-amount').value);
  if (!(amount>0)) { hint.textContent=''; return; }
  const FEE = 0.018;
  if (walFeeMode()==='inclusive'){
    const net = amount/(1+FEE);
    hint.textContent = WT.fee_hint_inclusive
      .replace('{total}', amount.toFixed(4))
      .replace('{net}', net.toFixed(4))
      .replace('{fee}', (amount-net).toFixed(4));
  } else {
    const fee = amount*FEE;
    hint.textContent = WT.fee_hint_added
      .replace('{net}', amount.toFixed(4))
      .replace('{total}', (amount+fee).toFixed(4))
      .replace('{fee}', fee.toFixed(4));
  }
}
async function walTransfer(){
  const out = document.getElementById('wal-transfer-out');
  if (window.walReadOnly || !walHasKey()) {
    out.textContent=WT.readonly_hint;
    out.style.color='var(--red)'; return;
  }
  const to = document.getElementById('wal-to').value.trim();
  const amount = parseFloat(document.getElementById('wal-amount').value);
  if (!to || !(amount>0)) { out.textContent=WT.enter_recipient_amount; out.style.color='var(--red)'; return; }
  out.textContent = WT.sending; out.style.color='var(--muted)';
  try {
    const body = Object.assign(walSeedBody(), { to, amount, fee_mode: walFeeMode() });
    const r = await fetch('/api/v1/wallet/transfer', {
      method:'POST', headers:{'Content-Type':'application/json'},
      body: JSON.stringify(body)
    });
    const d = await r.json();
    if (!r.ok) { out.textContent='✗ '+(d.error||WT.error_word); out.style.color='var(--red)'; return; }
    out.innerHTML = WT.sent_tx + '<code>'+d.tx_hash+'</code>' +
      (d.payee_note ? '<br><span class="meta">ℹ ' + String(d.payee_note).replace(/[<>&]/g, '') + '</span>' : '');
    out.style.color='var(--grn)';
    if (window.fundusBalanceChanged) { window.fundusBalanceChanged(); }       // sofort + nach dem nächsten Block
    else if (window.walOpenAddress) { await walShowBalance(window.walOpenAddress); }
  } catch(e){ out.textContent='✗ '+e.message; out.style.color='var(--red)'; }
}
// "Guthaben geändert" (Senden, Staken, Swap – auch aus anderen Tabs): Anzeigen auffrischen.
window.addEventListener('fundus:balances', function(){
  if (window.walOpenAddress) { walShowBalance(window.walOpenAddress).catch(function(){}); }
  if (window.nodeWalletAddr) { openNodeWallet().catch(function(){}); loadStakeStatus().catch(function(){}); }
});
async function walMint(){
  const out = document.getElementById('wal-mint-out');
  const toEl = document.getElementById('wal-mint-to');
  const amtEl = document.getElementById('wal-mint-amount');
  if (!out || !toEl || !amtEl) return; // Mint-Bereich nicht vorhanden
  if (window.walReadOnly || !walHasKey()) {
    out.textContent=WT.readonly_hint;
    out.style.color='var(--red)'; return;
  }
  const to = toEl.value.trim();
  const amount = parseFloat(amtEl.value);
  if (!to || !(amount>0)) { out.textContent=WT.enter_addr_amount; out.style.color='var(--red)'; return; }
  out.textContent = WT.minting; out.style.color='var(--muted)';
  try {
    const body = Object.assign(walSeedBody(), { to, amount });
    const r = await fetch('/api/v1/wallet/mint', {
      method:'POST', headers:{'Content-Type':'application/json'},
      body: JSON.stringify(body)
    });
    const d = await r.json();
    if (!r.ok) { out.textContent='✗ '+(d.error||WT.error_word); out.style.color='var(--red)'; return; }
    out.innerHTML = WT.minted_tx + '<code>'+d.tx_hash+'</code>';
    out.style.color='var(--grn)';
    if (window.walOpenAddress) { await walShowBalance(window.walOpenAddress); }
  } catch(e){ out.textContent='✗ '+e.message; out.style.color='var(--red)'; }
}

// Verdienst-Übersicht laden: offene Quittungen, ausgelieferte MB, gehostete Chunks.
async function loadEarnings(){
  const status = document.getElementById('earn-status');
  try {
    const r = await fetch('/api/v1/files/earnings');
    const d = await r.json();
    if (!d.enabled) {
      if (status) { status.textContent = 'Filesharing nicht aktiv.'; status.style.color='var(--muted)'; }
      return;
    }
    // Gesperrte Wallet (verschlüsselte Seed, noch nicht entsperrt) → Banner zeigen.
    const lockBanner = document.getElementById('wallet-locked-banner');
    if (lockBanner) lockBanner.style.display = d.wallet_locked ? 'block' : 'none';
    // Wert setzen und bei Änderung kurz aufblitzen lassen (fühlt sich wie ein
    // Live-Update an, ohne echtes Server-Push).
    const setVal = (id, val) => {
      const el = document.getElementById(id);
      if (!el) return;
      const s = String(val);
      if (el.textContent !== s && el.textContent !== '–') {
        el.classList.remove('earn-flash');
        void el.offsetWidth; // Reflow erzwingen, damit die Animation neu startet
        el.classList.add('earn-flash');
      }
      el.textContent = s;
    };
    setVal('earn-pending', d.pending_count || 0);
    // Offener FND-Gegenwert: uFND → FND (1 FND = 1e9 uFND).
    const pfnd = (d.pending_ufnd || 0) / 1e9;
    setVal('earn-pending-fnd', pfnd < 1 ? pfnd.toFixed(4) : pfnd.toFixed(2));
    // Roher uFND-Wert zusätzlich (mit Tausender-Trennung, weil große Zahl).
    setVal('earn-pending-ufnd', (d.pending_ufnd || 0).toLocaleString('de-DE'));
    const mb = (d.fetch_bytes || 0) / (1024*1024);
    setVal('earn-fetch', mb.toFixed(mb < 10 ? 2 : 0));
    setVal('earn-hosting', d.hosting_entries || 0);
    // Node-Wallet-Adresse merken. Verdienst-Ansicht automatisch laden (statt nur
    // einen Button zu zeigen), damit der Betreiber sein Guthaben sofort sieht.
    if (d.node_address) {
      window.nodeWalletAddr = d.node_address;
      const btn = document.getElementById('earn-open-node');
      if (btn) btn.style.display = 'inline-block';
      openNodeWallet();       // Saldo direkt anzeigen (darf refreshen)
      loadStakeStatus();      // Validator-Status anzeigen
      // Payout-Config nur EINMAL laden, nicht bei jedem 3s-Refresh — sonst würde
      // sie überschreiben, was der Betreiber gerade eintippt.
      if (!window.payoutLoaded) {
        window.payoutLoaded = true;
        loadPayoutConfig();
      }
    }
    // Neu erzeugte Seed-Wörter: wenn der Node meldet, dass welche zur Sicherung
    // bereitstehen, über den dedizierten Endpunkt laden (verbraucht sie NICHT).
    if (d.seed_pending) {
      showSeedBackup();
    }
    if (status) {
      if (!d.signing_active) {
        status.textContent = 'Hinweis: Kein Wallet-Schlüssel konfiguriert — es werden keine Quittungen ausgestellt.';
        status.style.color='var(--warning)';
      } else {
        status.textContent = '';
      }
    }
  } catch(e){
    if (status) { status.textContent = '✗ '+e.message; status.style.color='var(--red)'; }
  }
}
loadEarnings().catch(()=>{});
setInterval(()=>loadEarnings().catch(()=>{}), 3000);

// Node-Wallet (automatisch erzeugt) read-only öffnen: zeigt Adresse + Saldo.
// Diese Wallet verdient die Storage-Rewards. Sie hat keine Seed-Wörter (der
// Node-Schlüssel ist zufällig erzeugt), daher nur Ansicht, kein Seed-Export.
// Node-Wallet (automatisch erzeugt) read-only anzeigen: Adresse + Saldo direkt
// in der Verdienst-Karte (nicht im entfernten Öffnen-Bereich).
// Validator-Status laden: bin ich im Set? Wie viele Validatoren insgesamt?
async function loadStakeStatus(){
  const el = document.getElementById('stake-status');
  if (!el) return;
  try {
    const r = await fetch('/api/v1/chain/status');
    if (!r.ok) return;
    const d = await r.json();
    const n = d.validators || 0;
    const me = window.nodeWalletAddr ? (d.validator_addrs||[]).map(a=>a.toLowerCase()).indexOf(window.nodeWalletAddr.toLowerCase()) >= 0 : false;
    wSetHTML(el, WT.stake_validators + ': <strong>' + n + '</strong> &middot; ' +
      (me ? '<span style="color:var(--grn)">' + WT.stake_you_are + '</span>'
          : '<span style="color:var(--muted)">' + WT.stake_you_not + '</span>') +
      (d.my_stake_fnd !== undefined ? ' &middot; Stake: <strong>' + d.my_stake_fnd + ' FND</strong>' : '') +
      (!me && d.hint ? '<div style="margin-top:6px;color:var(--warning,#7ee2a8);font-size:13px">' +
        String(d.hint).replace(/[&<>]/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;'}[c]; }) + '</div>' : ''));
  } catch(e){}
}

// Staken: Node-Wallet sperrt FND als Validator-Einsatz.
async function doStake(){
  const out = document.getElementById('stake-out');
  const amt = parseFloat(String(document.getElementById('stake-amount').value).replace(',', '.')) || 0;
  if (!(amt > 0)){ if(out){ out.textContent = WT.stake_min; out.style.color='var(--red)'; } return; }
  function say(t, c){ if (out){ out.textContent = t; out.style.color = c; } }
  // Vorher: aktueller Stake (Summe zählt – nachlegen ist erlaubt)
  let before = 0;
  try { const st = await (await fetch('/api/v1/chain/status')).json(); before = parseFloat(st.my_stake_fnd) || 0; } catch(e){}
  if (before + amt < 10){ say('Hinweis: Validator ab insgesamt 10 FND Stake – nach diesem Stake wären es ' + (before + amt) + ' FND.', 'var(--warning,#7ee2a8)'); }
  else say(WT.stake_sending, 'var(--muted)');
  try {
    const r = await fetch('/api/v1/wallet/stake', {
      method:'POST', headers:{'Content-Type':'application/json'},
      body: JSON.stringify({ amount_fnd: amt })
    });
    const d = await r.json();
    if (!r.ok){ say('✗ ' + (d.error || WT.error_word), 'var(--red)'); return; }
    window.fundusBalanceChanged && window.fundusBalanceChanged();
    // Auf Bestätigung warten: steht der Stake nach einem Block wirklich auf der Chain?
    say('⏳ Stake gesendet – warte auf Bestätigung im nächsten Block …', 'var(--muted)');
    for (let i = 0; i < 12; i++){
      await new Promise(function(res){ setTimeout(res, 2500); });
      try {
        const st = await (await fetch('/api/v1/chain/status')).json();
        const now = parseFloat(st.my_stake_fnd) || 0;
        if (now > before + 1e-9){
          say('✓ Stake bestätigt: ' + now + ' FND gestakt' + (st.i_am_validator ? ' – dieser Node ist Validator.' : ' – Validator ab 10 FND, Aufnahme ins Set mit dem nächsten Block.'), 'var(--grn)');
          loadStakeStatus(); return;
        }
      } catch(e){}
    }
    say('✗ Nach 30 s nicht auf der Chain bestätigt. Mögliche Gründe: die Validatoren sind nicht erreichbar (Einstellungen → Chain-Zustand), oder dieser Node liegt auf einem anderen Ast. Das Guthaben ist nicht verloren – die Transaktion wurde nicht ausgeführt.', 'var(--red)');
    loadStakeStatus();
  } catch(e){ say('✗ ' + e.message, 'var(--red)'); }
}

// Unstaken: gestakte FND freigeben (Sperrfrist bis zur Rückzahlung).
async function doUnstake(){
  const out = document.getElementById('stake-out');
  const amt = parseFloat(document.getElementById('stake-amount').value) || 0;
  if (amt <= 0){ if(out){ out.textContent = WT.stake_min; out.style.color='var(--red)'; } return; }
  if (out){ out.textContent = WT.stake_sending; out.style.color='var(--muted)'; }
  try {
    const r = await fetch('/api/v1/wallet/unstake', {
      method:'POST', headers:{'Content-Type':'application/json'},
      body: JSON.stringify({ amount_fnd: amt })
    });
    const d = await r.json();
    if (r.ok){
      if (out){ out.textContent = WT.stake_unstaked; out.style.color='var(--grn)'; }
      setTimeout(loadStakeStatus, 2000); window.fundusBalanceChanged && window.fundusBalanceChanged();
    } else {
      if (out){ out.textContent = '✗ ' + (d.error || WT.error_word); out.style.color='var(--red)'; }
    }
  } catch(e){ if(out){ out.textContent = '✗ ' + e.message; out.style.color='var(--red)'; } }
}

// Node-Wallet (automatisch erzeugt) read-only anzeigen: Adresse + Saldo direkt
// in der Verdienst-Karte (nicht im entfernten Öffnen-Bereich).
async function openNodeWallet(){
  if (!window.nodeWalletAddr) return;
  const el = document.getElementById('node-wal-state');
  if (!el) return;
  const addr = window.nodeWalletAddr;
  el.style.display = 'block';
  if (!el._wh) { el.innerHTML = WT.balance_loading; el._wh = null; }
  try {
    const r = await fetch('/api/v1/wallet/balance?address=' + encodeURIComponent(addr));
    const d = await r.json();
    if (r.ok) {
      const fnd = (d.fnd!==undefined && d.fnd!==null) ? d.fnd : '?';
      wSetHTML(el, '<strong>]==] .. t("wallet.node_wallet_label") .. [==[</strong> <code>' + addr +
        '</code><br>]==] .. t("wallet.balance_label") .. [==[ <strong>' + fnd + ' FND</strong>');
    } else {
      wSetHTML(el, '<code>' + addr + '</code><br><span style="color:var(--muted)">' +
        WT.balance_unavailable + (d.error||'Chain offline') + ')</span>');
    }
  } catch(e){
    wSetHTML(el, '<code>' + addr + '</code>');
  }
}

// Auto-Payout: Modus-Wechsel blendet die passenden Felder ein.
function payoutMode(){
  const el = document.querySelector('input[name="payout-mode"]:checked');
  return el ? el.value : '';
}
function payoutModeChanged(){
  const mode = payoutMode();
  const tr = document.getElementById('payout-threshold-row');
  const ir = document.getElementById('payout-interval-row');
  if (tr) tr.style.display = (mode === 'threshold') ? 'block' : 'none';
  if (ir) ir.style.display = (mode === 'interval') ? 'block' : 'none';
}

// Auto-Payout-Einstellung vom Server laden und ins Formular schreiben.
async function loadPayoutConfig(){
  try {
    const r = await fetch('/api/v1/wallet/payout');
    if (!r.ok) return;
    const d = await r.json();
    if (!d.enabled) return;
    const t = document.getElementById('payout-target');
    const th = document.getElementById('payout-threshold');
    const iv = document.getElementById('payout-interval');
    if (t)  t.value  = d.target || '';
    const radio = document.querySelector('input[name="payout-mode"][value="' + (d.mode||'') + '"]');
    if (radio) radio.checked = true;
    if (th && d.threshold_fnd) th.value = d.threshold_fnd;
    if (iv && d.interval_hrs)  iv.value = d.interval_hrs;
    payoutModeChanged();
  } catch(e){}
}

// Auto-Payout-Einstellung speichern.
async function savePayout(){
  const out = document.getElementById('payout-out');
  const target = document.getElementById('payout-target').value.trim();
  const mode = payoutMode();
  const body = { target: target, mode: mode, threshold_fnd: 0, interval_hrs: 0, min_fnd: 0 };
  if (mode === 'threshold') body.threshold_fnd = parseFloat(document.getElementById('payout-threshold').value) || 0;
  if (mode === 'interval')  body.interval_hrs  = parseFloat(document.getElementById('payout-interval').value) || 0;
  if (out){ out.textContent = WT.payout_saving; out.style.color='var(--muted)'; }
  try {
    const r = await fetch('/api/v1/wallet/payout', {
      method: 'POST',
      headers: {'Content-Type':'application/json'},
      body: JSON.stringify(body)
    });
    const d = await r.json();
    if (r.ok){
      if (out){ out.textContent = WT.payout_saved; out.style.color='var(--grn)'; }
    } else {
      if (out){ out.textContent = '✗ ' + (d.error || WT.error_word); out.style.color='var(--red)'; }
    }
  } catch(e){
    if (out){ out.textContent = '✗ ' + e.message; out.style.color='var(--red)'; }
  }
}

// Vorhandene Klartext-Seed mit Passwort verschlüsseln (Migration).
async function encryptSeed(){
  const pass = document.getElementById('seed-enc-pass').value;
  const out = document.getElementById('seed-enc-out');
  if (pass.length < 8){ out.textContent = WT.seed_enc_tooshort; out.style.color='var(--warning)'; return; }
  if (!confirm(WT.seed_encrypt_confirm)) return;
  try {
    const r = await fetch('/api/v1/files/node-seed/encrypt', {
      method:'POST', headers:{'Content-Type':'application/json'},
      body: JSON.stringify({password: pass})
    });
    const d = await r.json();
    out.textContent = d.ok ? WT.seed_encrypted_ok : ('✗ '+(d.error||''));
    out.style.color = d.ok ? 'var(--grn)' : 'var(--red)';
  } catch(e){ out.textContent = '✗ ' + e.message; }
}

// Gesperrte (verschlüsselte) Wallet zur Laufzeit entsperren.
async function unlockWallet(){
  const pass = document.getElementById('unlock-pass').value;
  const out = document.getElementById('unlock-out');
  try {
    const r = await fetch('/api/v1/files/node-seed/unlock', {
      method:'POST', headers:{'Content-Type':'application/json'},
      body: JSON.stringify({password: pass})
    });
    const d = await r.json();
    if (d.ok){
      out.textContent = WT.wallet_unlocked; out.style.color='var(--grn)';
      loadEarnings().catch(()=>{}); // Banner verschwindet, Werte laden
    } else {
      out.textContent = '✗ ' + (d.error||WT.seed_wrong_pass); out.style.color='var(--red)';
    }
  } catch(e){ out.textContent = '✗ ' + e.message; }
}
async function revealSeed(){
  const pass = document.getElementById('seed-reveal-pass').value;
  const out = document.getElementById('seed-reveal-out');
  try {
    const r = await fetch('/api/v1/files/node-seed/reveal', {
      method:'POST', headers:{'Content-Type':'application/json'},
      body: JSON.stringify({password: pass})
    });
    const d = await r.json();
    if (d.words && d.words.length) {
      out.textContent = d.words.join(' ');
      out.style.display = 'block';
    } else if (d.error) {
      out.textContent = '✗ ' + (d.protected ? WT.seed_wrong_pass : d.error);
      out.style.display = 'block';
      out.style.color = 'var(--warning)';
    }
  } catch(e){ out.textContent = '✗ ' + e.message; out.style.display='block'; }
}

// Anzeige-Passwort setzen/ändern/entfernen (leer = entfernen).
async function setSeedPass(){
  const pass = document.getElementById('seed-new-pass').value;
  const out = document.getElementById('seed-pass-out');
  try {
    const r = await fetch('/api/v1/files/node-seed/password', {
      method:'POST', headers:{'Content-Type':'application/json'},
      body: JSON.stringify({password: pass})
    });
    const d = await r.json();
    out.textContent = d.ok ? (d.protected ? WT.seed_pass_set : WT.seed_pass_removed) : ('✗ '+(d.error||''));
    out.style.color = d.ok ? 'var(--grn)' : 'var(--red)';
  } catch(e){ out.textContent = '✗ ' + e.message; }
}

// Wallet komplett neu erstellen (alte Adresse + Guthaben unwiderruflich weg).
async function recreateWallet(){
  if (!confirm(WT.seed_recreate_confirm)) return;
  const out = document.getElementById('seed-recreate-out');
  try {
    const r = await fetch('/api/v1/files/node-seed/recreate', {
      method:'POST', headers:{'Content-Type':'application/json'},
      body: JSON.stringify({confirm: 'NEU ERSTELLEN'})
    });
    const d = await r.json();
    if (d.ok) {
      out.innerHTML = WT.seed_recreated + ' <code>' + d.address + '</code>';
      out.style.color = 'var(--grn)';
      document.getElementById('seed-reveal-out').textContent = d.words.join(' ');
      document.getElementById('seed-reveal-out').style.display = 'block';
    } else {
      out.textContent = '✗ ' + (d.error||''); out.style.color = 'var(--red)';
    }
  } catch(e){ out.textContent = '✗ ' + e.message; }
}
// ── Einnahmen-Ziel (Speicher-/Transfer-Verdienst) ─────────────────────────
// Die Node-Wallet wird mit 128 MiB abgeleitet – ihre Seed-Wörter ergeben in der
// Nutzer-Wallet (256 MiB, wie fnd-wallet) eine ANDERE Adresse. Deshalb lassen
// sich die Einnahmen direkt an die eigene Wallet leiten.
async function loadRewardTarget(){
  const box = document.getElementById('reward-target');
  if (!box) return;
  try {
    const r = await fetch('/api/v1/files/reward-info', {credentials:'same-origin'});
    const d = await r.json();
    if (!d.enabled) { box.textContent = ''; return; }
    box.innerHTML = 'Einnahmen gehen an: <b class="mono">' + d.reward_address + '</b>' +
      (d.redirected ? ' (umgeleitet – Node-Wallet: <span class="mono">' + d.node_address + '</span>)'
                    : ' (Node-Wallet – ihre Seed-Wörter öffnen sie nur mit der Node-Ableitung, nicht in der normalen Wallet)');
    document.getElementById('reward-actions').style.display = 'block';
  } catch(e){}
}
async function setRewardTarget(addr){
  const out = document.getElementById('reward-out');
  try {
    const r = await fetch('/api/v1/files/reward-addr', {method:'POST', credentials:'same-origin',
      headers:{'Content-Type':'application/json'}, body: JSON.stringify({address: addr})});
    const d = await r.json();
    if (!r.ok || d.error) throw new Error(d.error || ('HTTP ' + r.status));
    out.textContent = '✓ Einnahmen gehen jetzt an ' + d.reward_address;
    loadRewardTarget();
  } catch(e){ out.textContent = '✗ ' + e.message + (String(e.message).indexOf('401') >= 0 ? ' (nur für den Betreiber)' : ''); }
}
function rewardToMyWallet(){
  const w = (window.WALLET && window.WALLET.address) || '';
  if (!w) { alert('Bitte zuerst oben rechts im Menü „Wallet öffnen“ (und am besten hinterlegen).'); return; }
  if (!confirm('Künftige Speicher-/Transfer-Einnahmen dieses Nodes an\n' + w + '\nleiten? Bisherige Einnahmen bleiben auf der Node-Wallet (per Auto-Payout übertragbar).')) return;
  setRewardTarget(w);
}
function rewardToNode(){
  if (!confirm('Einnahmen wieder an die Node-Wallet leiten?')) return;
  setRewardTarget('');
}
document.addEventListener('DOMContentLoaded', loadRewardTarget);

async function showSeedBackup(){
  const box = document.getElementById('seed-backup');
  if (!box || box.dataset.loaded === '1') return;
  try {
    const r = await fetch('/api/v1/files/node-seed');
    const d = await r.json();
    if (!d.available || !d.words) return;
    box.querySelector('.seed-words').textContent = d.words.join(' ');
    box.style.display = 'block';
    box.dataset.loaded = '1';
  } catch(e){ /* still ignorieren, nächster Poll versucht es erneut */ }
}

// Bestätigen, dass die Wörter gesichert wurden → Box ausblenden, Node leert sie.
async function confirmSeedBackup(){
  try { await fetch('/api/v1/files/node-seed/confirm', {method:'POST'}); } catch(e){}
  const box = document.getElementById('seed-backup');
  if (box) box.style.display = 'none';
}
</script>
]==])

  -- ── Adressbuch (R553): FND- und Solana-Adressen, pro Nutzer, mit Bearbeiten ──
  ngx.print([==[
<!-- R811: steht AUSSERHALB von .wallet-layout (die Karten darüber bekommen
     ihren Abstand von dort, gap:12px) – deshalb hier derselbe Abstand von Hand. -->
<div class="w-card" id="pq-card" style="margin-top:12px;display:none">
  <div class="w-head"><h3>Quantensichere Unterschrift</h3></div>
  <div style="font-size:13px;line-height:1.5" id="pq-text"></div>
</div>
<script>
(function(){
  // R957: Stand der Umstellung auf die doppelte Unterschrift (secp256k1 + ML-DSA-65).
  fetch('/api/v1/chain/pq', {credentials:'same-origin'}).then(function(r){ return r.ok ? r.json() : null; }).then(function(d){
    if (!d) return;
    // R962: Der Krypto-Stack oben zeigt die zweite Unterschrift, sobald sie gilt.
    var ks = document.getElementById('krypto-stack');
    if (ks && d.aktiv) ks.textContent = ks.textContent.replace('secp256k1', 'secp256k1 + ML-DSA-65');
    var t = document.getElementById('pq-text'), w = d.wallet, z = [];
    function zeile(x){ var p = document.createElement('div'); p.textContent = x; t.appendChild(p); }
    if (!d.aktiv) zeile('Ab Block ' + d.ab_block.toLocaleString('de-DE') + ' unterschreibt jede Wallet zusätzlich mit ML-DSA-65 (jetzt Block ' + d.hoehe.toLocaleString('de-DE') + '). Dein Schlüssel wird dann selbsttätig hinterlegt.');
    else zeile('Aktiv seit Block ' + d.ab_block.toLocaleString('de-DE') + '. Geschützte Konten im Netz: ' + d.konten + '.');
    if (w) {
      if (w.hinterlegt && w.bereit && !w.hinweis) zeile('✓ Diese Wallet ist geschützt: Jede Transaktion braucht beide Unterschriften.');
      else if (w.unterwegs) zeile('⏳ Dein Schlüssel wird gerade auf der Chain hinterlegt.');
      else if (d.aktiv && w.bereit && !w.hinterlegt) zeile('Dein Schlüssel wird hinterlegt, sobald die Wallet Guthaben hat.');
      if (w.hinweis) zeile('⚠ ' + w.hinweis);
      if (w.fehler) zeile('✗ ' + w.fehler);
    }
    document.getElementById('pq-card').style.display = '';
  }).catch(function(){});
})();
</script>

<div class="w-card" id="addrbook-card" style="margin-top:12px">
  <div class="w-head"><h3>Adressbuch</h3></div>
  <div class="w-body">
    <p class="meta">Empfangsadressen für Überweisungen und Verkäufe – FND (0x…) und Solana. Von außen sieht jeder nur seine eigenen Einträge.</p>
    <div id="ab2-list" class="meta">Lade …</div>
    <div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:10px">
      <input type="text" id="ab2-addr" placeholder="Adresse (0x… oder Solana)" autocomplete="off" spellcheck="false" style="flex:2;min-width:220px">
      <input type="text" id="ab2-desc" placeholder="Beschreibung" autocomplete="off" style="flex:1;min-width:140px">
      <button class="btn" id="ab2-add" style="width:auto">Hinzufügen</button>
    </div>
    <p class="meta" id="ab2-out"></p>
  </div>
</div>
<style>
.ab-row { display:flex; align-items:center; gap:8px; padding:8px 0; border-bottom:1px solid var(--border); }
.ab-row .ab-kind { font-size:11px; font-weight:700; padding:2px 8px; border-radius:999px; background:var(--green-bg); color:var(--green); flex-shrink:0; }
.ab-row .ab-kind.sol { background:rgba(79,142,247,.15); color:#4f8ef7; }
.ab-row .ab-main { flex:1; min-width:0; }
.ab-row .ab-desc { font-weight:600; }
.ab-row .ab-addr { font-family:monospace; font-size:12px; color:var(--muted); word-break:break-all; }
.ab-row input { width:100%; margin:2px 0; }
.ab-row .ab-btns { display:flex; gap:4px; flex-shrink:0; }
.ab-row .ab-btns .btn-sm { width:auto; padding:4px 8px; }
</style>
<script>
(function(){
  var el = function(id){ return document.getElementById(id); };
  function esc(t){ return String(t==null?'':t).replace(/[&<>"']/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]; }); }
  async function api(method, url, body){
    var r = await fetch(url, {method: method, credentials:'same-origin', headers: body ? {'Content-Type':'application/json'} : {}, body: body ? JSON.stringify(body) : undefined});
    var d = {}; try { d = await r.json(); } catch(e){}
    if (!r.ok) throw new Error(d.error || ('HTTP ' + r.status)); return d;
  }
  async function load(){
    var box = el('ab2-list');
    try {
      var d = await api('GET', '/api/v1/addressbook');
      var list = d.entries || [];
      if (!list.length) { box.innerHTML = '<div class="empty-hint">Noch keine Adressen. Füge unten die erste hinzu.</div>'; return; }
      box.innerHTML = list.map(function(e){
        return '<div class="ab-row" data-id="' + esc(e.id) + '">' +
          '<span class="ab-kind ' + (e.kind === 'sol' ? 'sol' : '') + '">' + (e.kind === 'sol' ? 'SOL' : 'FND') + '</span>' +
          '<div class="ab-main"><div class="ab-desc">' + esc(e.description || '(ohne Beschreibung)') + '</div><div class="ab-addr">' + esc(e.address) + '</div></div>' +
          '<div class="ab-btns"><button class="btn-sm" data-act="edit" aria-label="Bearbeiten">✎</button><button class="btn-sm" data-act="copy" aria-label="In die Zwischenablage kopieren">📋</button><button class="btn-sm btn-danger" data-act="del" aria-label="Schließen">✕</button></div></div>';
      }).join('');
    } catch(e){ box.textContent = e.message === 'Bitte zuerst anmelden.' ? 'Bitte zuerst anmelden – dann siehst du dein Adressbuch.' : '✗ ' + e.message; }
  }
  el('ab2-list').addEventListener('click', async function(ev){
    var btn = ev.target.closest('button[data-act]'); if (!btn) return;
    var row = btn.closest('.ab-row'), id = row.getAttribute('data-id'), out = el('ab2-out');
    var addr = row.querySelector('.ab-addr') ? row.querySelector('.ab-addr').textContent : '';
    if (btn.dataset.act === 'copy') { try { await navigator.clipboard.writeText(addr); out.textContent = '✓ Adresse kopiert'; } catch(e){} return; }
    if (btn.dataset.act === 'del') { if (!confirm('Eintrag löschen?')) return; try { await api('DELETE', '/api/v1/addressbook/' + id); load(); } catch(e){ out.textContent = '✗ ' + e.message; } return; }
    if (btn.dataset.act === 'edit') {
      var desc = row.querySelector('.ab-desc').textContent.replace('(ohne Beschreibung)', '');
      row.querySelector('.ab-main').innerHTML = '<input type="text" class="ab-e-desc" value="' + esc(desc) + '" placeholder="Beschreibung"><input type="text" class="ab-e-addr" value="' + esc(addr) + '" spellcheck="false">';
      row.querySelector('.ab-btns').innerHTML = '<button class="btn-sm" data-act="save" aria-label="Bestätigen">✓</button><button class="btn-sm" data-act="cancel" aria-label="Schließen">✕</button>';
      return;
    }
    if (btn.dataset.act === 'cancel') { load(); return; }
    if (btn.dataset.act === 'save') {
      try { await api('PUT', '/api/v1/addressbook/' + id, {description: row.querySelector('.ab-e-desc').value, address: row.querySelector('.ab-e-addr').value.trim()}); out.textContent = '✓ Gespeichert'; load(); }
      catch(e){ out.textContent = '✗ ' + e.message; }
    }
  });
  el('ab2-add').onclick = async function(){
    var a = el('ab2-addr').value.trim(), d = el('ab2-desc').value.trim(), out = el('ab2-out');
    if (!a) { out.textContent = 'Bitte eine Adresse eingeben.'; return; }
    try { await api('POST', '/api/v1/addressbook', {address: a, description: d}); el('ab2-addr').value = ''; el('ab2-desc').value = ''; out.textContent = '✓ Hinzugefügt'; load(); }
    catch(e){ out.textContent = '✗ ' + e.message; }
  };
  load();
})();
</script>
]==])

  render.footer()
end
