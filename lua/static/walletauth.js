// walletauth.js — zentrale Wallet-Identität für alle Bereiche.
// Eine einzige Login-Session (E-Mail+Passwort ODER Wallet-Seed → FundusID), die
// über Marktplatz, Partner, Messenger und alle Nodes hinweg gilt. Der Schlüssel
// liegt nur serverseitig im RAM (Session), das Frontend hält nur einen HttpOnly-
// Cookie. Login einmal → überall erkannt.

(function(){
  window.WALLET = { fundusID: null, address: null, pubKey: null, loaded: false };

  // Session-Status vom Server holen (/identity/me nutzt den HttpOnly-Cookie).
  // ── Präsenz ("im Netz online") auf JEDER Seite, solange angemeldet ─────────
  // Früher nur auf der Messenger-Seite: wer woanders angemeldet war, fehlte in
  // den Online-Listen. "Für andere sichtbar" (Messenger) wird respektiert.
  let presenceTimer = null;
  function presenceVisible(){
    try { return localStorage.getItem("fundus-msg-visible") !== "0"; } catch(e){ return true; }
  }
  async function walletPresence(online){
    if (!window.WALLET || !window.WALLET.fundusID) return;
    try {
      await fetch("/api/v1/messenger/presence", {method:"POST", credentials:"same-origin",
        headers:{"Content-Type":"application/json"}, body: JSON.stringify({online: online})});
    } catch(e){}
  }
  window.walletPresence = walletPresence;
  function walletPresenceTick(){
    const inn = !!(window.WALLET && window.WALLET.fundusID);
    if (!inn){ if (presenceTimer){ clearInterval(presenceTimer); presenceTimer = null; } return; }
    if (presenceTimer) return;
    // Aktive Sitzungen meldet der NODE als online. Unsichtbar-Wunsch deshalb
    // bei jedem Seitenaufruf mitteilen, sonst gälte man bei Aktivität als online.
    walletPresence(presenceVisible());
    presenceTimer = setInterval(function(){ if (presenceVisible()) walletPresence(true); }, 120000);
  }

  window.walletRefresh = async function(force){
    try {
      const d = await window.fundusMe(!!force);
      if (d){
        window.WALLET = { fundusID: d.fundus_id, address: d.wallet_address || "", linked: !!d.wallet_linked,
                          displayName: d.display_name || "", avatarHash: d.avatar_hash || "", pubKey: d.ed25519_pub_key, loaded: true };
      } else {
        window.WALLET = { fundusID: null, address: null, pubKey: null, loaded: true };
      }
    } catch(e){
      window.WALLET = { fundusID: null, address: null, pubKey: null, loaded: true };
    }
    window.walletRenderBadge();
    walletPresenceTick(); // angemeldet → im Netz als online melden (alle Seiten)
    setTimeout(function(){ if (window.nlPruefen) window.nlPruefen(); }, 600); // R953
    // Andere Seiten (z.B. Messenger) über Login/Logout informieren.
    try { window.dispatchEvent(new CustomEvent('wallet-changed', { detail: window.WALLET })); } catch(e){}
  };

  // Login: E-Mail+Passwort ODER Seed-Wörter → Session.
  window.walletLogin = async function(opts){
    const body = {};
    if (opts.email) { body.email = opts.email; body.password = opts.password; }
    else if (opts.words) { body.words = opts.words; }
    const r = await fetch("/api/v1/identity/derive", {
      method:"POST", credentials:"same-origin", headers:{"Content-Type":"application/json"}, body: JSON.stringify(body)
    });
    const d = await r.json();
    if (!r.ok || d.error) throw new Error(d.error || "Login fehlgeschlagen");
    // R953: nach der Anmeldung einmal nach Adressbuch/Newsletter fragen.
    try { sessionStorage.setItem("fnd_nl_pruefen", "1"); sessionStorage.setItem("fnd_nl_mail", opts.email || ""); } catch(e){}
    await window.walletRefresh(true);
    if (window.navNeuLaden) window.navNeuLaden(); // R928: Navigation des Kontos
    // R930: Nutzungsbedingungen nach der (ersten) Anmeldung bestätigen lassen.
    try {
      const v = window.FUNDUS_TOS || "v1";
      const tr = await fetch("/api/v1/konto/tos?version=" + encodeURIComponent(v), { credentials: "same-origin" });
      const td = tr.ok ? await tr.json() : null;
      if (td && td.angemeldet && !td.akzeptiert && location.pathname !== "/tos") {
        location.href = "/tos?back=" + encodeURIComponent(location.pathname + location.search);
      }
    } catch (e) {}
    return d;
  };

  window.walletLogout = async function(){
    await walletPresence(false); // vor dem Abmelden offline melden
    try { await fetch("/api/v1/identity/logout", {method:"POST", credentials:"same-origin"}); } catch(e){}
    // Nachrichten-Zähler und Badge zurücksetzen (nicht mehr eingeloggt).
    try { localStorage.removeItem("fnd_msg_unread"); } catch(e){}
    try { localStorage.removeItem("fundus_nav_konto"); } catch(e){} // R928
    if (window.msgNotifyReset) window.msgNotifyReset();
    await window.walletRefresh(true);
    // Seite neu laden, damit alle Bereiche (Messenger, Kontakte) sauber
    // zurückgesetzt werden.
    location.reload();
  };

  // Badge in der Titelleiste: eingeloggt (gekürzte Adresse) oder Login-Button.
  window.walletRenderBadge = function(){
    const el = document.getElementById("wallet-badge");
    if (!el) return;
    if (window.WALLET.fundusID){
      // Nie die Fundus-ID als Wallet ausgeben: gleiches Format, FND dorthin
      // wären verloren. Ohne bekannte Wallet: 👤 + Fundus-ID.
      const w = window.WALLET.address;
      const a = w || window.WALLET.fundusID;
      const short = a.slice(0,6) + "…" + a.slice(-4);
      // Mit Anzeigenamen: Name im Knopf, Adresse im Tooltip.
      const nm = window.WALLET.displayName;
      const av = window.WALLET.avatarHash
        ? '<img class="wallet-av" alt="" src="/api/v1/identity/avatar/' + window.WALLET.fundusID.toLowerCase() + '?v=' + window.WALLET.avatarHash + '"> '
        : '';
      const label = av + '<span class="wallet-label">' + (nm ? walletEsc(nm) : short) + '</span>';
      el.innerHTML = w
        ? '<button class="wallet-btn wallet-in" title="'+(nm ? walletEsc(nm)+' · ' : '')+'Wallet: '+w+'" onclick="walletOpenMenu()">'+(av ? '' : '<span class="wallet-ico">👛</span> ')+label+'</button>'
        : '<button class="wallet-btn wallet-in" title="'+(nm ? walletEsc(nm)+' · ' : '')+'Fundus-ID: '+a+' – Wallet noch nicht geöffnet" onclick="walletOpenMenu()">'+(av ? '' : '<span class="wallet-ico">👤</span> ')+label+'</button>';
    } else {
      el.innerHTML = '<button class="wallet-btn wallet-out" onclick="walletOpenDialog()">Anmelden</button>';
    }
  };

  // Login-Dialog (E-Mail+Passwort oder Seed).
  window.walletOpenDialog = function(){
    let ov = document.getElementById("wallet-dialog");
    if (ov) ov.remove();
    ov = document.createElement("div");
    ov.id = "wallet-dialog";
    ov.className = "wallet-overlay";
    ov.onclick = function(e){ if(e.target===ov) ov.remove(); };
    const card = document.createElement("div");
    card.className = "wallet-card";
    card.innerHTML =
      '<div class="wallet-card-head"><strong>Anmelden</strong>'+
      '<button class="wallet-x" onclick="document.getElementById(\'wallet-dialog\').remove()" aria-label="Schließen">✕</button></div>'+
      '<p class="wallet-hint">Deine Wallet-Identität gilt überall: Marktplatz, Partner, Messenger — auch auf anderen Knoten. Der Schlüssel bleibt nur temporär im Speicher.</p>'+
      '<div class="wallet-tabs">'+
        '<button class="wallet-tab active" id="wt-email" onclick="walletTab(\'email\')">E-Mail + Passwort</button>'+
        '<button class="wallet-tab" id="wt-seed" onclick="walletTab(\'seed\')">Wallet-Seed</button>'+
      '</div>'+
      '<form id="wallet-loginform" onsubmit="walletDoLogin();return false;">'+
      '<div id="wallet-pane-email">'+
        '<input type="email" id="wa-email" name="username" autocomplete="username" placeholder="E-Mail" class="wallet-input">'+
        '<input type="password" id="wa-pass" name="password" autocomplete="current-password" placeholder="Passwort" class="wallet-input">'+
      '</div>'+
      '<div id="wallet-pane-seed" style="display:none">'+
        '<input type="text" id="wa-seed" placeholder="Seed-Wörter (durch Leerzeichen getrennt)" class="wallet-input" autocomplete="off">'+
      '</div>'+
      '<button type="submit" class="wallet-submit" id="wa-submit">Anmelden</button>'+
      '</form>'+
      '<div id="wa-status" class="wallet-status"></div>';
    ov.appendChild(card);
    document.body.appendChild(ov);
  };

  window.walletTab = function(which){
    document.getElementById("wt-email").classList.toggle("active", which==="email");
    document.getElementById("wt-seed").classList.toggle("active", which==="seed");
    document.getElementById("wallet-pane-email").style.display = which==="email" ? "" : "none";
    document.getElementById("wallet-pane-seed").style.display  = which==="seed"  ? "" : "none";
  };

  window.walletDoLogin = async function(){
    const st = document.getElementById("wa-status");
    const btn = document.getElementById("wa-submit");
    btn.disabled = true; st.textContent = "⏳ Melde an…";
    try {
      const seedVisible = document.getElementById("wallet-pane-seed").style.display !== "none";
      if (seedVisible){
        const words = (document.getElementById("wa-seed").value || "").trim().split(/\s+/);
        await window.walletLogin({ words: words });
      } else {
        const email = (document.getElementById("wa-email").value||"").trim();
        const pass  = document.getElementById("wa-pass").value||"";
        if (!email || !pass) throw new Error("E-Mail und Passwort nötig");
        await window.walletLogin({ email: email, password: pass });
        // Chrome die Zugangsdaten zum Speichern anbieten (Credential Management
        // API — der zuverlässige Weg bei JS-Logins ohne Seitennavigation).
        try {
          if (window.PasswordCredential && navigator.credentials) {
            const cred = new window.PasswordCredential({
              id: email, password: pass, name: email
            });
            await navigator.credentials.store(cred);
          }
        } catch(ce) { /* Speichern-Angebot ist best effort */ }
      }
      const ov = document.getElementById("wallet-dialog");
      if (ov) ov.remove();
    } catch(e){
      btn.disabled = false;
      st.innerHTML = '<span style="color:var(--red,#f66)">✗ '+e.message+'</span>';
    }
  };

  // Kleines Menü bei Klick auf die eingeloggte Adresse (Adresse kopieren, Abmelden).
  window.walletOpenMenu = function(){
    let ov = document.getElementById("wallet-menu");
    if (ov){ ov.remove(); document.removeEventListener("click", walletMenuCloser); return; }
    ov = document.createElement("div");
    ov.id = "wallet-menu";
    ov.className = "wallet-menu";
    const W = window.WALLET;
    ov.innerHTML =
      '<div class="wallet-menu-addr">' +
        '<div class="wm-row"><span class="wm-k">Name</span><span class="wm-v">' +
          (W.displayName ? '<b>' + walletEsc(W.displayName) + '</b>' : '<span class="meta">– noch keiner</span>') + '</span></div>' +
        (W.address
          ? '<div class="wm-row"><span class="wm-k">Wallet' + (W.linked ? ' · hinterlegt' : '') + '</span>' +
            '<span class="wm-v wm-addr" title="' + walletEsc(W.address) + '" onclick="this.classList.toggle(\'full\')">' + walletEsc(W.address) + '</span></div>'
          : '<div class="wm-row"><span class="wm-k">Wallet</span><span class="wm-v meta">noch nicht geöffnet</span></div>') +
        '<div class="wm-row"><span class="wm-k">Fundus-ID</span>' +
          '<span class="wm-v wm-addr" title="' + walletEsc(W.fundusID || '') + '" onclick="this.classList.toggle(\'full\')">' + walletEsc(W.fundusID || '–') + '</span></div>' +
      '</div>'+
      (W.address ? '<button onclick="navigator.clipboard&&navigator.clipboard.writeText(window.WALLET.address);this.textContent=\'✓ Kopiert\'">Wallet-Adresse kopieren</button>' : '')+
      '<button onclick="walletEditName()">Profil bearbeiten… (Name, Bild)</button>'+
      (W.address ? '<button onclick="walletFND()">FND-Wallet</button>' : '<button onclick="walletOpenWallet()">Wallet öffnen</button>')+
      '<button onclick="walletPush()">🔔 Benachrichtigungen</button>'+
      '<button onclick="walletMail()">✉️ E-Mail-Benachrichtigungen</button>'+
      '<button onclick="fundusMyIdQR()">▦ Meine Fundus-ID als QR</button>'+
      '<button onclick="walletSolana()">Solana-Wallet</button>'+
      '<button onclick="walletLinkOther()">Andere Wallet hinterlegen…</button>'+
      (W.linked ? '<button onclick="walletUnlink()">Hinterlegung aufheben</button>' : '')+
      '<button onclick="walletShowSeed()">Seed-Wörter anzeigen</button>'+
      '<button onclick="walletPublishEmail()">Per E-Mail auffindbar machen</button>'+
      '<button onclick="walletLogout();document.getElementById(\'wallet-menu\').remove()">Abmelden</button>';
    document.body.appendChild(ov);
    // EIN benannter Wächter (addEventListener mit derselben Funktion ist
    // idempotent). Früher blieb pro Öffnen ein anonymer Wächter hängen, wenn das
    // Menü per Knopf oder Menüpunkt schloss – beim nächsten Öffnen schloss ein
    // solcher Rest das Menü sofort wieder ("geht nur manchmal auf").
    document.addEventListener("click", walletMenuCloser);
  };

  function walletMenuCloser(e){
    const m = document.getElementById("wallet-menu");
    if (!m){ document.removeEventListener("click", walletMenuCloser); return; }
    // Klicks im Menü oder auf den Knopf selbst ignorieren (der Knopf toggelt).
    if (m.contains(e.target) || (e.target.closest && e.target.closest("#wallet-badge"))) return;
    m.remove();
    document.removeEventListener("click", walletMenuCloser);
  }

  // Beim Laden Status holen.
  if (document.readyState === "loading"){
    document.addEventListener("DOMContentLoaded", window.walletRefresh);
  } else {
    window.walletRefresh();
  }
  // Per E-Mail auffindbar machen: trägt email→FundusID ins opt-in-Verzeichnis ein.
  window.walletPublishEmail = async function(){
    const m = document.getElementById("wallet-menu"); if (m) m.remove();
    const email = prompt("E-Mail-Adresse, unter der dich andere finden können sollen:\n(freiwillig, wird öffentlich mit deiner Adresse verknüpft)");
    if (!email) return;
    try {
      const r = await fetch("/api/v1/identity/email-dir/publish", {
        method:"POST", headers:{"Content-Type":"application/json"},
        body: JSON.stringify({ email: email.trim() })
      });
      const d = await r.json();
      if (r.ok && d.ok) alert("✓ Du bist jetzt per E-Mail auffindbar.");
      else alert("✗ "+(d.error||"Fehler"));
    } catch(e){ alert("✗ "+e.message); }
  };

  // Seed-Wörter anzeigen (für Wallet-Sicherung / FND-Versand).
  window.walletShowSeed = async function(){
    const m = document.getElementById("wallet-menu"); if (m) m.remove();
    walletBusy("Seed-Wörter und Wallet-Adresse werden ermittelt (~10 s) …");
    try {
      const r = await fetch("/api/v1/identity/seed");
      walletBusy(null);
      const d = await r.json();
      if (!r.ok || d.error || !d.words) { alert("✗ "+(d.error||"Keine Seed-Wörter verfügbar")); return; }
      const ov = document.createElement("div");
      ov.className = "wallet-overlay";
      ov.onclick = function(e){ if(e.target===ov) ov.remove(); };
      const card = document.createElement("div");
      card.className = "wallet-card";
      card.innerHTML =
        '<div class="wallet-card-head"><strong>Deine Seed-Wörter</strong>'+
        '<button class="wallet-x" onclick="this.closest(\'.wallet-overlay\').remove()" aria-label="Schließen">✕</button></div>'+
        '<p class="wallet-hint" style="color:#f66">Diese Wörter sind dein Wallet-Zugang. Sicher aufbewahren, niemals teilen. Wer sie hat, kann dein FND senden.</p>'+
        (d.chain_address ? '<p class="wallet-hint">Diese Wörter öffnen die Wallet <b style="font-family:monospace">'+d.chain_address+'</b> – überall gleich (auch in fnd-wallet).</p>' : '')+
        (d.linked_differs ? '<p class="wallet-hint" style="color:#7ee2a8">⚠ Für deinen Login ist eine ANDERE Wallet hinterlegt ('+d.linked_address+'). Diese Wörter öffnen sie NICHT – sichere auch deren Seed-Wörter.</p>' : '')+
        '<div style="font-family:monospace;font-size:13px;line-height:1.8;background:var(--bg,#0e0e1a);padding:12px;border-radius:8px;word-spacing:6px">'+
        d.words.join(" ")+'</div>'+
        '<button class="wallet-submit" style="margin-top:12px" onclick="navigator.clipboard&&navigator.clipboard.writeText(\''+d.words.join(" ")+'\');this.textContent=\'✓ Kopiert\'">Kopieren</button>';
      ov.appendChild(card);
      document.body.appendChild(ov);
    } catch(e){ alert("✗ "+e.message); }
  };

  // ── Wallet öffnen / hinterlegen / umziehen (R456) ─────────────────────────
  // Die Wallet wird wie fnd-wallet abgeleitet (256 MiB, ~10 s auf dem Pi) –
  // deshalb nur auf Wunsch, nicht beim Login. Hinterlegt, steht sie danach bei
  // jedem Login sofort bereit.
  function walletEsc(v){ return String(v==null?"":v).replace(/[&<>"']/g, function(c){ return {"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c]; }); }
  window.walletBusy = function(msg){
    let b = document.getElementById("wallet-busy");
    if (!msg){ if (b) b.remove(); return; }
    if (!b){ b = document.createElement("div"); b.id = "wallet-busy"; b.className = "wallet-overlay";
      b.innerHTML = '<div class="wallet-card"><p class="wallet-hint" id="wallet-busy-txt"></p></div>'; document.body.appendChild(b); }
    document.getElementById("wallet-busy-txt").textContent = "⏳ " + msg;
  };
  function walletCard(title, html){
    const ov = document.createElement("div");
    ov.className = "wallet-overlay";
    ov.onclick = function(e){ if (e.target === ov) ov.remove(); };
    ov.innerHTML = '<div class="wallet-card"><div class="wallet-card-head"><strong>'+walletEsc(title)+'</strong>'+
      '<button class="wallet-x" onclick="this.closest(\'.wallet-overlay\').remove()" aria-label="Schließen">✕</button></div>'+html+'</div>';
    document.body.appendChild(ov);
    return ov;
  }
  async function walletPost(url, body, method){
    const r = await fetch(url, {method: method||"POST", credentials:"same-origin",
      headers:{"Content-Type":"application/json"}, body: JSON.stringify(body||{})});
    const d = await r.json().catch(function(){ return {}; });
    if (!r.ok || d.error) throw new Error(d.error || ("HTTP " + r.status));
    return d;
  }

  window.walletOpenWallet = async function(words){
    const m = document.getElementById("wallet-menu"); if (m) m.remove();
    walletBusy("Wallet wird abgeleitet (Argon2id 256 MiB, ~10 s) …");
    try {
      const d = await walletPost("/api/v1/wallet/open", words ? {words: words} : {});
      walletBusy(null);
      let html = '<p class="wallet-hint">Wallet-Adresse:</p>'+
        '<div style="font-family:monospace;font-size:13px;word-break:break-all">'+walletEsc(d.address)+'</div>'+
        '<p class="wallet-hint" style="margin-top:6px">Guthaben: <b>'+walletEsc(d.fnd)+' FND</b></p>';
      if (d.old_address) {
        html += '<p class="wallet-hint" style="color:#7ee2a8">Auf deiner alten Adresse (vor R456) liegen noch <b>'+walletEsc(d.old_fnd)+' FND</b> ('+walletEsc(d.old_address)+').</p>'+
          '<button class="wallet-submit" id="w-migrate">Guthaben auf die neue Adresse umziehen</button>';
      }
      if (!d.is_linked) {
        html += '<button class="wallet-submit" id="w-link" style="margin-top:8px">Als Login-Wallet hinterlegen</button>'+
          '<p class="wallet-hint">Hinterlegt steht die Wallet bei jedem Login sofort bereit (verschlüsselt, nur auf diesem Node).'+
          (d.linked_address ? ' Ersetzt die bisher hinterlegte '+walletEsc(d.linked_address)+'.' : '')+'</p>';
      } else {
        html += '<p class="wallet-hint">✓ Diese Wallet ist für deinen Login hinterlegt.</p>';
      }
      html += '<div class="wallet-hint" id="w-out"></div>';
      const ov = walletCard("Deine Wallet", html);
      const out = ov.querySelector("#w-out");
      const mig = ov.querySelector("#w-migrate");
      if (mig) mig.onclick = async function(){
        mig.disabled = true; out.textContent = "⏳ Umzug läuft …";
        try { const r = await walletPost("/api/v1/wallet/migrate", words ? {words: words} : {});
          out.textContent = "✓ " + r.amount + " FND an " + r.to + " übertragen (Tx " + String(r.tx_hash).slice(0,16) + "…)";
        } catch(e){ out.textContent = "✗ " + e.message; mig.disabled = false; }
      };
      const lnk = ov.querySelector("#w-link");
      if (lnk) lnk.onclick = async function(){
        lnk.disabled = true; out.textContent = "⏳ Wird hinterlegt …";
        try { const r = await walletPost("/api/v1/wallet/link", words ? {words: words} : {});
          out.textContent = "✓ Hinterlegt: " + r.address;
          if (window.walletRefresh) await walletRefresh(true);
        } catch(e){ out.textContent = "✗ " + e.message; lnk.disabled = false; }
      };
      if (window.walletRefresh) walletRefresh(true);
    } catch(e){ walletBusy(null); alert("✗ " + e.message); }
  };

  // Andere Wallet (z.B. Fee-Collector) per Seed-Wörtern öffnen und hinterlegen.
  window.walletLinkOther = function(){
    const m = document.getElementById("wallet-menu"); if (m) m.remove();
    const ov = walletCard("Andere Wallet hinterlegen",
      '<p class="wallet-hint">Seed-Wörter der Wallet eingeben, die für deinen Login gelten soll (z.B. eine mit fnd-wallet erzeugte). Die Wörter werden nicht gespeichert – nur der daraus abgeleitete Schlüssel, verschlüsselt und nur auf diesem Node.</p>'+
      '<textarea id="w-other-words" rows="4" style="width:100%;font-family:monospace" autocomplete="off" spellcheck="false"></textarea>'+
      '<button class="wallet-submit" id="w-other-go" style="margin-top:8px">Wallet öffnen</button>');
    ov.querySelector("#w-other-go").onclick = function(){
      const words = ov.querySelector("#w-other-words").value.trim().split(/\s+/).filter(Boolean);
      if (words.length < 10) { alert("Bitte die Seed-Wörter vollständig eingeben."); return; }
      ov.remove();
      walletOpenWallet(words);
    };
  };

  // Anzeigename (signiert, netzweit): so sehen dich andere im Messenger.
  // Profil: Name + Bild (signiert, netzweit). Bild wird im Browser quadratisch
  // zugeschnitten, auf 128×128 verkleinert und als JPEG unter 16 KB gespeichert.
  function walletResizeImage(file){
    return new Promise(function(res, rej){
      const img = new Image();
      img.onload = function(){
        const S = 128, c = document.createElement("canvas");
        c.width = S; c.height = S;
        const m = Math.min(img.width, img.height);
        c.getContext("2d").drawImage(img, (img.width - m) / 2, (img.height - m) / 2, m, m, 0, 0, S, S);
        let q = 0.85, d = c.toDataURL("image/jpeg", q);
        while (d.length > 20000 && q > 0.35) { q -= 0.1; d = c.toDataURL("image/jpeg", q); }
        URL.revokeObjectURL(img.src);
        res(d);
      };
      img.onerror = function(){ rej(new Error("Bild nicht lesbar")); };
      img.src = URL.createObjectURL(file);
    });
  }
  window.walletEditName = function(){
    const m = document.getElementById("wallet-menu"); if (m) m.remove();
    const W = window.WALLET || {};
    const cur = W.displayName || "";
    const curAv = W.avatarHash ? "/api/v1/identity/avatar/" + String(W.fundusID).toLowerCase() + "?v=" + W.avatarHash : "";
    const ov = walletCard("Dein Profil",
      '<p class="wallet-hint">So sehen dich andere im Messenger – in Kontakten, „Im Netz online“ und bei deinen Nachrichten.</p>'+
      '<div class="wallet-profile-row">'+
        '<div class="wallet-profile-av" id="w-av-prev">' + (curAv ? '<img alt="" src="' + curAv + '">' : '<span>🙂</span>') + '</div>'+
        '<div class="wallet-profile-btns">'+
          '<label class="wallet-filebtn">Bild wählen…<input type="file" id="w-av-file" accept="image/*" hidden></label>'+
          '<button type="button" class="wallet-linkbtn" id="w-av-del"' + (curAv ? '' : ' style="display:none"') + '>Bild entfernen</button>'+
        '</div>'+
      '</div>'+
      '<input type="text" class="wallet-input" id="w-name" maxlength="32" autocomplete="nickname" placeholder="Name (1–32 Zeichen)" value="'+walletEsc(cur)+'">'+
      '<button class="wallet-submit" id="w-name-save">Speichern</button>'+
      '<p class="wallet-hint" id="w-name-out"></p>');
    const inp = ov.querySelector("#w-name"), out = ov.querySelector("#w-name-out"), btn = ov.querySelector("#w-name-save");
    const prev = ov.querySelector("#w-av-prev"), del = ov.querySelector("#w-av-del");
    let avatar; // undefined = unverändert, "" = entfernen, Data-URL = neu
    ov.querySelector("#w-av-file").onchange = async function(){
      const f = this.files && this.files[0]; if (!f) return;
      try {
        avatar = await walletResizeImage(f);
        prev.innerHTML = '<img alt="" src="' + avatar + '">';
        del.style.display = "";
        out.textContent = "Bild übernommen – mit „Speichern“ bestätigen.";
      } catch(e){ out.textContent = "✗ " + e.message; }
    };
    del.onclick = function(){ avatar = ""; prev.innerHTML = "<span>🙂</span>"; del.style.display = "none"; };
    async function save(){
      btn.disabled = true; out.textContent = "⏳ Wird gespeichert …";
      try {
        const body = { name: inp.value };
        if (avatar !== undefined) body.avatar = avatar;
        const d = await walletPost("/api/v1/identity/name", body);
        out.textContent = "✓ Profil gespeichert" + (d.name ? " – andere sehen dich als „" + d.name + "“." : ".");
        if (window.walletRefresh) await walletRefresh(true);
        setTimeout(function(){ ov.remove(); }, 1200);
      } catch(e){ out.textContent = "✗ " + e.message; btn.disabled = false; }
    }
    btn.onclick = save;
    inp.addEventListener("keydown", function(e){ if (e.key === "Enter") save(); });
  };

  // ── Guthaben geändert: gemeinsames Signal für alle Anzeigen ───────────────
  // Nach Senden, Staken oder einem Swap-Schritt: sofort und noch zweimal nach
  // 6 s / 12 s aktualisieren (FND-Buchungen wirken erst mit dem nächsten Block).
  // BroadcastChannel: auch eine offene Wallet-Seite in einem anderen Tab.
  (function(){
    let chan = null;
    try { chan = new BroadcastChannel("fundus-balances"); } catch(e){}
    let burst = 0;
    function emit(){ try { window.dispatchEvent(new CustomEvent("fundus:balances")); } catch(e){} }
    function schedule(){
      const my = ++burst;
      emit();
      [6000, 12000].forEach(function(t){ setTimeout(function(){ if (my === burst) emit(); }, t); });
    }
    window.fundusBalanceChanged = function(){
      schedule();
      if (chan) { try { chan.postMessage("changed"); } catch(e){} }
    };
    if (chan) chan.onmessage = function(){ schedule(); };
  })();


  // ── Öffentliche Adresse des Nodes (R565) ──────────────────────────────────
  // QR-Codes müssen von außen funktionieren. Ist in den Einstellungen eine
  // öffentliche Adresse hinterlegt (z.B. https://fnd.resolve.bar), wird sie
  // verwendet – sonst die Adresse, über die die Seite gerade läuft.
  let _baseUrl = null;
  async function fundusBaseUrl(){
    if (_baseUrl !== null) return _baseUrl;
    try {
      const r = await fetch('/api/v1/public-url', {credentials:'same-origin'});
      const d = await r.json();
      _baseUrl = (d && d.base_url || '').replace(/\/+$/, '');
    } catch(e){ _baseUrl = ''; }
    return _baseUrl;
  }
  function isLocalHost(h){
    return /^\d+\.\d+\.\d+\.\d+$/.test(h) || h === 'localhost' || /\.local$/.test(h) || h.indexOf(':') >= 0;
  }
  // Macht aus der aktuellen Seite eine von außen erreichbare Adresse.
  window.fundusPublicHref = async function(href){
    const u = new URL(href || location.href);
    const base = await fundusBaseUrl();
    if (base) { try { const b = new URL(base); u.protocol = b.protocol; u.host = b.host; } catch(e){} }
    return { url: u.toString(), external: !!base || !isLocalHost(u.hostname) };
  };

  // ── QR-Dialog (R564): Text/Adresse als QR zeigen, kopieren, teilen ────────
  window.fundusShowQR = function(text, title, hint){
    text = String(text || "");
    if (!text) return;
    const ov = walletCard(title || "QR-Code",
      '<div class="qr-box" id="qr-box"></div>'+
      (hint ? '<p class="wallet-hint" style="text-align:center">'+walletEsc(hint)+'</p>' : '')+
      '<p class="wallet-hint qr-text" id="qr-text"></p>'+
      '<div class="qr-actions">'+
        '<button type="button" class="wallet-linkbtn" id="qr-copy">Kopieren</button>'+
        '<button type="button" class="wallet-linkbtn" id="qr-share" style="display:none">Teilen</button>'+
        '<button type="button" class="wallet-linkbtn" id="qr-save">Bild speichern</button>'+
      '</div><p class="wallet-hint" id="qr-out"></p>');
    const box = ov.querySelector('#qr-box'), out = ov.querySelector('#qr-out');
    ov.querySelector('#qr-text').textContent = text;
    try { box.innerHTML = window.fundusQR ? fundusQR.svg(text, 260) : ''; }
    catch(e){ box.textContent = 'QR nicht möglich: ' + e.message; }
    ov.querySelector('#qr-copy').onclick = async function(){
      try { await navigator.clipboard.writeText(text); out.textContent = '✓ Kopiert'; } catch(e){ out.textContent = '✗ ' + e.message; }
    };
    const sh = ov.querySelector('#qr-share');
    if (navigator.share) { sh.style.display = ''; sh.onclick = function(){ navigator.share({ title: title || 'Fundus', text: text }).catch(function(){}); }; }
    ov.querySelector('#qr-save').onclick = function(){
      const svg = box.querySelector('svg'); if (!svg) return;
      // SVG über ein Canvas in ein PNG wandeln (zum Drucken/Teilen).
      const data = new XMLSerializer().serializeToString(svg);
      const img = new Image();
      img.onload = function(){
        const c = document.createElement('canvas'); c.width = c.height = 720;
        const ctx = c.getContext('2d'); ctx.fillStyle = '#fff'; ctx.fillRect(0, 0, 720, 720);
        ctx.drawImage(img, 0, 0, 720, 720);
        c.toBlob(function(b){
          const a = document.createElement('a'); a.href = URL.createObjectURL(b);
          a.download = 'fundus-qr.png'; a.click(); setTimeout(function(){ URL.revokeObjectURL(a.href); }, 5000);
          out.textContent = '✓ Gespeichert';
        }, 'image/png');
      };
      img.onerror = function(){ out.textContent = '✗ Bild konnte nicht erzeugt werden'; };
      img.src = 'data:image/svg+xml;base64,' + btoa(unescape(encodeURIComponent(data)));
    };
  };

  // Eigene Fundus-ID als QR (Messenger-Kontakt)
  window.fundusMyIdQR = async function(){
    const m = document.getElementById("wallet-menu"); if (m) m.remove();
    try {
      const r = await fetch('/api/v1/identity/me', {credentials:'same-origin'});
      const d = await r.json();
      if (!r.ok || !d.fundus_id) throw new Error('Bitte zuerst anmelden.');
      fundusShowQR(d.fundus_id, 'Meine Fundus-ID', 'Zum Scannen – damit dich jemand als Kontakt hinzufügen kann.');
    } catch(e){ alert('✗ ' + e.message); }
  };

  // ── Adressbuch & Newsletter (R953) ────────────────────────────────────────
  // Zustimmung wird nach der Anmeldung einmal erfragt – frei wählbar, die
  // Anmeldung hängt nicht davon ab. Die Adresse geht versiegelt an alle Nodes
  // und wird vom Herausgeber per Bestätigungsmail geprüft.
  window.nlFragen = function(text, mail){
    if (document.getElementById("nl-frage")) return;
    const ov = walletCard("Adressbuch & Newsletter",
      '<div id="nl-frage"><p class="wallet-hint" id="nl-text"></p>'+
      '<input class="wallet-input" id="nl-mail" type="email" placeholder="deine@mail.de" autocomplete="email">'+
      '<button class="wallet-submit" id="nl-ja">Zustimmen</button>'+
      '<button type="button" class="wallet-linkbtn" id="nl-nein" style="margin-top:8px">Nein, danke</button>'+
      '<p class="wallet-hint" id="nl-out"></p></div>');
    ov.querySelector("#nl-text").textContent = text || "";
    ov.querySelector("#nl-mail").value = mail || "";
    const out = ov.querySelector("#nl-out");
    ov.querySelector("#nl-ja").onclick = async function(){
      this.disabled = true;
      try {
        await walletPost("/api/v1/newsletter/zustimmen", { email: ov.querySelector("#nl-mail").value.trim() });
        ov.querySelector("#nl-frage").innerHTML = '<p class="wallet-hint">✓ Danke! Du bekommst eine E-Mail mit einem Bestätigungslink – erst nach dem Klick darauf bist du dabei.</p>';
        setTimeout(function(){ ov.remove(); }, 6000);
      } catch(e){ out.textContent = "✗ " + e.message; this.disabled = false; }
    };
    ov.querySelector("#nl-nein").onclick = async function(){
      try { await walletPost("/api/v1/newsletter/ablehnen", {}); } catch(e){}
      ov.remove();
    };
  };
  window.nlPruefen = async function(){
    let mail = "";
    try {
      if (sessionStorage.getItem("fnd_nl_pruefen") !== "1") return;
      mail = sessionStorage.getItem("fnd_nl_mail") || "";
    } catch(e){ return; }
    if (!window.WALLET || !window.WALLET.fundusID || location.pathname.indexOf("/tos") === 0) return;
    try {
      const r = await fetch("/api/v1/newsletter/status", { credentials: "same-origin" });
      const d = r.ok ? await r.json() : null;
      if (!d || !d.angemeldet) return;
      try { sessionStorage.removeItem("fnd_nl_pruefen"); sessionStorage.removeItem("fnd_nl_mail"); } catch(e){}
      if (!d.entschieden) window.nlFragen(d.text, mail);
    } catch(e){}
  };

  // ── E-Mail-Benachrichtigungen (R557) ──────────────────────────────────────
  window.walletMail = async function(){
    const m = document.getElementById("wallet-menu"); if (m) m.remove();
    const esc = function(t){ return String(t).replace(/[&<>"]/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]; }); };
    const ov = walletCard("E-Mail-Benachrichtigungen",
      '<p class="wallet-hint">Zusätzlich zu Push: Hinweise bei neuen Nachrichten und abgeschlossenen Geschäften per E-Mail – auch ohne geöffnete App.</p>'+
      '<div id="ml-body">Lade …</div><div id="ml-netz" style="margin-top:12px;padding-top:10px;border-top:1px solid rgba(128,128,128,.3)"></div>');
    const body = ov.querySelector('#ml-body');
    // R953: Fundus-Newsletter (verteiltes Adressbuch) – unabhängig vom Postfach dieses Nodes
    (async function netz(){
      const box = ov.querySelector('#ml-netz');
      try {
        const r = await fetch('/api/v1/newsletter/status', {credentials:'same-origin'}); const d = await r.json();
        if (!d.angemeldet) { box.remove(); return; }
        if (d.aktiv) {
          box.innerHTML = '<p class="wallet-hint">✓ Fundus-Newsletter bestellt (Adresse im verteilten Adressbuch, versiegelt).</p>'+
            '<button type="button" class="wallet-linkbtn" id="ml-nl-aus">Widerrufen</button>';
          box.querySelector('#ml-nl-aus').onclick = async function(){
            if (!confirm('Newsletter widerrufen und Adresse aus dem Adressbuch nehmen?')) return;
            try { await walletPost('/api/v1/newsletter/ablehnen', {}); } catch(e){}
            netz();
          };
        } else {
          box.innerHTML = '<button type="button" class="wallet-linkbtn" id="ml-nl-an">Fundus-Newsletter zu neuen Funktionen bestellen</button>';
          box.querySelector('#ml-nl-an').onclick = function(){ ov.remove(); window.nlFragen(d.text, ''); };
        }
      } catch(e){ box.remove(); }
    })();
    async function api(method, url, b){
      const r = await fetch(url, {method: method, credentials:'same-origin', headers: b ? {'Content-Type':'application/json'} : {}, body: b ? JSON.stringify(b) : undefined});
      let d = {}; try { d = await r.json(); } catch(e){}
      if (!r.ok) throw new Error(d.error || ('HTTP ' + r.status)); return d;
    }
    async function render(){
      let d;
      try { d = await api('GET', '/api/v1/mail/status'); } catch(e){ body.textContent = '✗ ' + e.message; return; }
      if (!d.logged_in) { body.innerHTML = '<p class="wallet-hint">Bitte zuerst anmelden.</p>'; return; }
      if (!d.available) { body.innerHTML = '<p class="wallet-hint">Der Betreiber dieses Nodes hat den E-Mail-Versand nicht eingerichtet.</p>'; return; }
      if (!d.address) {
        body.innerHTML = '<input class="wallet-input" id="ml-addr" type="email" placeholder="deine@mail.de" autocomplete="email">'+
          '<label class="wallet-check" style="align-items:flex-start"><input type="checkbox" id="ml-nl-neu"> <span>Newsletter erhalten <span class="wallet-hint" style="display:block;margin:2px 0 0">' + esc(d.newsletter_text || '') + '</span></span></label>'+
          '<button class="wallet-submit" id="ml-sub">Adresse bestätigen lassen</button><p class="wallet-hint" id="ml-out"></p>';
        ov.querySelector('#ml-sub').onclick = async function(){
          const out = ov.querySelector('#ml-out'); this.disabled = true; out.textContent = '⏳ Code wird versendet …';
          try { await api('POST', '/api/v1/mail/subscribe', {address: ov.querySelector('#ml-addr').value.trim(), newsletter: ov.querySelector('#ml-nl-neu').checked}); render(); }
          catch(e){ out.textContent = '✗ ' + e.message; this.disabled = false; }
        };
        return;
      }
      if (!d.confirmed) {
        body.innerHTML = '<p class="wallet-hint">Wir haben einen 6-stelligen Code an <b>' + d.address + '</b> geschickt.</p>'+
          '<input class="wallet-input" id="ml-code" inputmode="numeric" maxlength="6" placeholder="Code">'+
          '<button class="wallet-submit" id="ml-conf">Bestätigen</button>'+
          '<button type="button" class="wallet-linkbtn" id="ml-del" style="margin-top:8px">Andere Adresse</button><p class="wallet-hint" id="ml-out"></p>';
        ov.querySelector('#ml-conf').onclick = async function(){
          const out = ov.querySelector('#ml-out'); this.disabled = true;
          try { await api('POST', '/api/v1/mail/confirm', {code: ov.querySelector('#ml-code').value.trim()}); render(); }
          catch(e){ out.textContent = '✗ ' + e.message; this.disabled = false; }
        };
        ov.querySelector('#ml-del').onclick = async function(){ await api('POST', '/api/v1/mail/remove'); render(); };
        return;
      }
      body.innerHTML = '<p class="wallet-hint">✓ Aktiv für <b>' + d.address + '</b></p>'+
        '<label class="wallet-check"><input type="checkbox" id="ml-msg"' + (d.messages ? ' checked' : '') + '> Nachrichten und Anrufe</label>'+
        '<label class="wallet-check"><input type="checkbox" id="ml-trd"' + (d.trades ? ' checked' : '') + '> Käufe, Verkäufe und Swaps</label>'+
        '<label class="wallet-check" style="align-items:flex-start;margin-top:6px"><input type="checkbox" id="ml-nl"' + (d.newsletter ? ' checked' : '') + '> <span>Newsletter <span class="wallet-hint" style="display:block;margin:2px 0 0">' + esc(d.newsletter_text || '') + '</span></span></label>'+
        '<button type="button" class="wallet-linkbtn" id="ml-del" style="margin-top:10px">Adresse entfernen</button><p class="wallet-hint" id="ml-out"></p>';
      const save = async function(){
        const out = ov.querySelector('#ml-out');
        try { await api('POST', '/api/v1/mail/prefs', {messages: ov.querySelector('#ml-msg').checked, trades: ov.querySelector('#ml-trd').checked}); out.textContent = '✓ Gespeichert'; }
        catch(e){ out.textContent = '✗ ' + e.message; }
      };
      ov.querySelector('#ml-msg').onchange = save; ov.querySelector('#ml-trd').onchange = save;
      ov.querySelector('#ml-nl').onchange = async function(){
        const out = ov.querySelector('#ml-out');
        try { await api('POST', '/api/v1/mail/newsletter', {an: this.checked}); out.textContent = this.checked ? '✓ Newsletter bestellt' : '✓ Newsletter abbestellt'; }
        catch(e){ out.textContent = '✗ ' + e.message; this.checked = !this.checked; }
      };
      ov.querySelector('#ml-del').onclick = async function(){ if (!confirm('Adresse entfernen?')) return; await api('POST', '/api/v1/mail/remove'); render(); };
    }
    render();
  };

  // ── Adress-Werkzeuge (R553): QR der eigenen Adresse, Adressbuch, Scanner ──
  function addrToolsHtml(kind){
    return '<div class="addr-tools">'+
      '<button type="button" class="wallet-linkbtn" id="at-qr-'+kind+'">QR-Code</button>'+
      '<select class="wallet-input" id="at-book-'+kind+'" style="flex:1;min-width:0"><option value="">Aus Adressbuch …</option></select>'+
      '<button type="button" class="wallet-linkbtn" id="at-scan-'+kind+'" title="QR-Code des Empfängers mit der Kamera lesen">📷 Scannen</button>'+
    '</div><div id="at-qrbox-'+kind+'" class="addr-qr" style="display:none"></div>';
  }
  async function wireAddrTools(ov, kind, ownAddr, toInput){
    const qrBtn = ov.querySelector('#at-qr-'+kind), box = ov.querySelector('#at-qrbox-'+kind);
    if (qrBtn) qrBtn.onclick = function(){
      if (box.style.display !== 'none') { box.style.display = 'none'; return; }
      try { box.innerHTML = (window.fundusQR ? fundusQR.svg(ownAddr, 220) : '') + '<div class="wallet-hint" style="text-align:center">Deine Adresse – zum Abscannen</div>'; box.style.display = ''; }
      catch(e){ box.textContent = 'QR nicht verfügbar'; box.style.display = ''; }
    };
    const sel = ov.querySelector('#at-book-'+kind);
    if (sel) {
      try {
        const r = await fetch('/api/v1/addressbook', {credentials:'same-origin'}); const d = await r.json();
        (d.entries || []).filter(function(e){ return (e.kind || 'fnd') === kind; }).forEach(function(e){
          const o = document.createElement('option'); o.value = e.address;
          o.textContent = (e.description ? e.description + ' — ' : '') + e.address.slice(0, 8) + '…' + e.address.slice(-4); sel.appendChild(o);
        });
      } catch(e){}
      sel.onchange = function(){ if (sel.value) { toInput.value = sel.value; toInput.dispatchEvent(new Event('input')); } };
    }
    const scan = ov.querySelector('#at-scan-'+kind);
    if (scan) scan.onclick = function(){ scanQR(function(text){ toInput.value = String(text).replace(/^(fundus|solana|ethereum):/i, '').split('?')[0]; toInput.dispatchEvent(new Event('input')); }); };
  }
  // ── Kamera-Scanner (R806) ─────────────────────────────────────────────────
  //
  // Bisher NUR BarcodeDetector. Den gibt es nicht in Safari, nicht in Brave
  // (dort aus Datenschutzgründen abgeschaltet) und nicht im gewöhnlichen
  // Chrome unter Windows und Linux. Jetzt springt dort ein eigener Leser ein
  // (qrscan.js, ohne fremde Server – funktioniert auch im Heimnetz ohne
  // Internet). BarcodeDetector wird weiter benutzt, wo er da ist: schneller.
  var qrLeserLaden = null;
  function qrLeser() {
    if (window.fundusQRDecode) return Promise.resolve(window.fundusQRDecode);
    if (qrLeserLaden) return qrLeserLaden;
    qrLeserLaden = new Promise(function (ok, fehler) {
      var sc = document.createElement('script');
      // Gleiche Revision wie diese Datei, damit nach einem Update nichts Altes
      // aus dem Zwischenspeicher kommt.
      var eigen = document.querySelector('script[src*="walletauth.js"]');
      var v = eigen && (eigen.src.split('?v=')[1] || '');
      sc.src = '/static/qrscan.js' + (v ? '?v=' + v : '');
      sc.onload = function () { window.fundusQRDecode ? ok(window.fundusQRDecode) : fehler(new Error('Leser nicht geladen')); };
      sc.onerror = function () { qrLeserLaden = null; fehler(new Error('Leser nicht geladen')); };
      document.head.appendChild(sc);
    });
    return qrLeserLaden;
  }
  async function nativerDetektor() {
    // Brave stellt BarcodeDetector teils bereit, liefert aber keine Formate –
    // deshalb nicht nur auf das Vorhandensein prüfen, sondern auf qr_code.
    if (!('BarcodeDetector' in window)) return null;
    try {
      var f = await BarcodeDetector.getSupportedFormats();
      if (!f || f.indexOf('qr_code') < 0) return null;
      return new BarcodeDetector({ formats: ['qr_code'] });
    } catch (e) { return null; }
  }
  function scanQR(onResult){
    if (!window.isSecureContext || !navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) {
      alert('Die Kamera braucht eine sichere Verbindung (https). Bitte die Adresse einfügen.');
      return;
    }
    // R807: Offene Wallet- und Marktplatz-Fenster vorübergehend ausblenden.
    // Sie lagen über dem Kamerabild; auf dem iPhone sah man fast nichts.
    // Nach dem Scannen erscheinen sie wieder – mit der Adresse im Feld.
    const verdeckt = Array.from(document.querySelectorAll('.wallet-overlay, .mp-overlay'))
      .filter(function (e) { return getComputedStyle(e).display !== 'none'; });
    verdeckt.forEach(function (e) { e.dataset.scanVorher = e.style.visibility || ''; e.style.visibility = 'hidden'; });
    // Eine offene Tastatur verkleinert auf dem iPhone den sichtbaren Bereich.
    if (document.activeElement && document.activeElement.blur) document.activeElement.blur();
    function wiederZeigen() {
      verdeckt.forEach(function (e) { e.style.visibility = e.dataset.scanVorher || ''; delete e.dataset.scanVorher; });
    }
    const wrap = document.createElement('div'); wrap.className = 'scan-overlay';
    // playsinline und muted: ohne beides spielt Safari auf dem iPhone das Bild
    // nicht im Fenster ab, sondern versucht den Vollbildmodus – oder gar nicht.
    wrap.innerHTML = '<video autoplay playsinline muted></video><div class="scan-frame"></div>' +
      '<div class="scan-hinweis" style="position:absolute;left:0;right:0;bottom:84px;text-align:center;' +
      'color:#fff;font-size:13px;text-shadow:0 1px 3px rgba(0,0,0,.8)">QR-Code in den Rahmen halten</div>' +
      '<button type="button" class="btn-sm scan-close">Abbrechen</button>';
    document.body.appendChild(wrap);
    const video = wrap.querySelector('video');
    video.setAttribute('playsinline', ''); video.muted = true;
    let stream = null, stop = false;
    const canvas = document.createElement('canvas');
    const ctx = canvas.getContext('2d', { willReadFrequently: true });
    function close(){ stop = true; if (stream) stream.getTracks().forEach(function(t){ t.stop(); }); wrap.remove(); wiederZeigen(); }
    function treffer(text){ if (stop) return; close(); onResult(text); }
    wrap.querySelector('.scan-close').onclick = close;
    navigator.mediaDevices.getUserMedia({ video: { facingMode: { ideal: 'environment' },
                                                   width: { ideal: 1280 }, height: { ideal: 720 } },
                                          audio: false })
      .then(async function(st){
        stream = st; video.srcObject = st;
        try { await video.play(); } catch (e) { /* Safari: autoplay genügt meist */ }
        let nativ = await nativerDetektor();   // let: wird bei Versagen auf null gesetzt
        let leser = null;
        if (!nativ) {
          try { leser = await qrLeser(); }
          catch (e) { close(); alert('Der QR-Leser konnte nicht geladen werden. Bitte die Adresse einfügen.'); return; }
        }
        (function tick(){
          if (stop) return;
          if (video.readyState < 2 || !video.videoWidth) { setTimeout(tick, 120); return; }
          if (nativ) {
            nativ.detect(video).then(function(codes){
              if (codes && codes.length) { treffer(codes[0].rawValue); return; }
              setTimeout(tick, 200);
            }).catch(async function(){
              // Schnittstelle da, aber unbrauchbar: auf den eigenen Leser wechseln.
              try { leser = await qrLeser(); } catch (e) {}
              nativ = null; setTimeout(tick, 200);
            });
            return;
          }
          // Eigener Leser: Bild auf höchstens 960 px verkleinern – schneller,
          // und ein Code im Rahmen hat dann immer noch mehrere Pixel je Modul.
          const sk = Math.min(1, 960 / Math.max(video.videoWidth, video.videoHeight));
          const w = Math.round(video.videoWidth * sk), h = Math.round(video.videoHeight * sk);
          if (canvas.width !== w) { canvas.width = w; canvas.height = h; }
          ctx.drawImage(video, 0, 0, w, h);
          let text = null;
          try { text = leser && leser(ctx.getImageData(0, 0, w, h)); } catch (e) {}
          if (text) { treffer(text); return; }
          setTimeout(tick, 150);
        })();
      })
      .catch(function(e){
        close();
        const grund = (e && e.name === 'NotAllowedError')
          ? 'Der Kamerazugriff wurde abgelehnt. In den Browser-Einstellungen für diese Seite erlauben.'
          : (e && e.name === 'NotFoundError') ? 'Keine Kamera gefunden.'
          : 'Kamera nicht verfügbar: ' + (e && e.message);
        alert(grund);
      });
  }
  // Nach dem Senden: Empfänger ins Adressbuch
  async function offerRemember(outEl, addr){
    if (!addr || !outEl) return;
    const a = document.createElement('a'); a.href = '#'; a.textContent = ' Empfänger ins Adressbuch'; a.style.marginLeft = '6px';
    a.onclick = async function(ev){ ev.preventDefault(); const d = prompt('Beschreibung für ' + addr.slice(0, 10) + '…'); if (d === null) return;
      try { await walletPost('/api/v1/addressbook', {address: addr, description: d}); a.textContent = ' ✓ gemerkt'; a.onclick = null; } catch(e){ alert('✗ ' + e.message); } };
    outEl.appendChild(a);
  }

  // ── Push-Benachrichtigungen (pro Gerät) ───────────────────────────────────
  function pushKeyBytes(b64){
    const pad = '='.repeat((4 - b64.length % 4) % 4);
    const raw = atob((b64 + pad).replace(/-/g, '+').replace(/_/g, '/'));
    return Uint8Array.from(raw, function(c){ return c.charCodeAt(0); });
  }
  window.walletPush = async function(){
    const m = document.getElementById("wallet-menu"); if (m) m.remove();
    const supported = ('serviceWorker' in navigator) && ('PushManager' in window) && ('Notification' in window);
    const isIOS = /iPad|iPhone|iPod/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);
    const standalone = (window.matchMedia && window.matchMedia('(display-mode: standalone)').matches) || navigator.standalone === true;
    let hint = '';
    if (!window.isSecureContext) hint = 'Benachrichtigungen brauchen eine sichere Verbindung (https mit gültigem Zertifikat).';
    else if (isIOS && !standalone) hint = 'Auf dem iPhone/iPad: Seite zuerst über „Teilen → Zum Home-Bildschirm" hinzufügen und von dort öffnen – dann hier einschalten.';
    else if (!supported) hint = 'Dieser Browser unterstützt keine Push-Benachrichtigungen.';
    const ov = walletCard("Benachrichtigungen",
      '<p class="wallet-hint">Hinweise bei neuen Nachrichten und Anrufen, Kaufanfragen auf deine Orders und abgeschlossenen Swaps – auch wenn Fundus geschlossen ist. Gilt für dieses Gerät.</p>'+
      '<p class="wallet-hint" id="push-state">…</p>'+
      '<button class="wallet-submit" id="push-toggle" disabled aria-label="Weitere Optionen">…</button>'+
      '<button type="button" class="wallet-linkbtn" id="push-test" style="margin-top:8px;display:none">Test senden</button>'+
      '<p class="wallet-hint" id="push-out"></p>');
    const st = ov.querySelector('#push-state'), tg = ov.querySelector('#push-toggle'), ts = ov.querySelector('#push-test'), out = ov.querySelector('#push-out');
    if (hint) { st.textContent = hint; tg.style.display = 'none'; return; }
    let reg = null, sub = null;
    // R808: Nicht endlos warten. serviceWorker.ready kommt NIE, wenn die
    // Registrierung scheiterte – die Seite stand dann mit "…" da.
    try {
      reg = await Promise.race([navigator.serviceWorker.ready,
        new Promise(function (_, f) { setTimeout(function () { f(new Error('zeit')); }, 4000); })]);
      sub = await reg.pushManager.getSubscription();
    } catch(e){}
    if (!reg) {
      const zert = /certificate|SSL|zertifikat/i.test(window.SW_FEHLER || '') || location.hostname.match(/^\d+\.\d+\.\d+\.\d+$/);
      st.innerHTML = zert
        ? 'Benachrichtigungen brauchen ein <strong>gültiges Zertifikat</strong>. Über die IP-Adresse eines Pis gibt es nur ein selbstsigniertes, und dann lässt der Browser sie nicht zu.<br><br>Bitte Fundus über die öffentliche Adresse öffnen, etwa <strong>https://fnd.resolve.bar</strong>, und hier erneut einschalten.'
        : 'Benachrichtigungen konnten nicht vorbereitet werden' + (window.SW_FEHLER ? ': ' + window.SW_FEHLER : '.') ;
      tg.style.display = 'none';
      return;
    }
    async function refresh(){
      let on = false;
      if (sub) {
        try { const r = await fetch('/api/v1/push/status?endpoint=' + encodeURIComponent(sub.endpoint), {credentials:'same-origin'}); on = !!(await r.json()).subscribed; } catch(e){}
      }
      st.textContent = Notification.permission === 'denied' ? 'Im Browser blockiert – bitte in den Website-Einstellungen erlauben.' :
                       (on ? '✓ Auf diesem Gerät eingeschaltet.' : 'Auf diesem Gerät ausgeschaltet.');
      tg.textContent = on ? 'Ausschalten' : 'Einschalten';
      tg.disabled = Notification.permission === 'denied';
      ts.style.display = on ? '' : 'none';
      tg.onclick = on ? off : onFn;
    }
    async function onFn(){
      tg.disabled = true; out.textContent = '';
      try {
        if (await Notification.requestPermission() !== 'granted') throw new Error('Benachrichtigungen nicht erlaubt.');
        const kr = await fetch('/api/v1/push/key'); const kd = await kr.json();
        if (!kr.ok) throw new Error(kd.error || 'Kein Schlüssel');
        if (!sub) sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: pushKeyBytes(kd.public_key) });
        await walletPost('/api/v1/push/subscribe', sub.toJSON());
        out.textContent = '✓ Eingeschaltet. Test wird gesendet …';
        out.innerHTML = await pushTestBericht();
      } catch(e){ out.textContent = '✗ ' + e.message; }
      await refresh();
    }
    async function off(){
      tg.disabled = true;
      try {
        if (sub) { await walletPost('/api/v1/push/unsubscribe', {endpoint: sub.endpoint}); await sub.unsubscribe(); sub = null; }
        out.textContent = 'Ausgeschaltet.';
      } catch(e){ out.textContent = '✗ ' + e.message; }
      await refresh();
    }
    ts.onclick = async function(){ out.textContent = '⏳ Wird gesendet …'; out.innerHTML = await pushTestBericht(); };
    await refresh();
  };

  // R809: Testergebnis VOM NODE anzeigen statt pauschal "gesendet".
  // Unterscheidet ehrlich: Hat der Push-Dienst angenommen, und erscheint
  // trotzdem nichts, liegt es am Gerät – nicht am Node.
  function pushDienstName(h){
    h = String(h || '');
    if (/apple\.com$/.test(h)) return 'Apple (Safari/iPhone)';
    if (/googleapis\.com$/.test(h)) return 'Google (Chrome/Brave/Android)';
    if (/mozilla\.com$/.test(h)) return 'Mozilla (Firefox)';
    if (/windows\.com$/.test(h)) return 'Microsoft (Edge)';
    return h;
  }
  async function pushTestBericht(){
    const esc = function(t){ return String(t).replace(/[&<>"]/g, function(c){ return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]; }); };
    try {
      const r = await fetch('/api/v1/push/test', {method:'POST', credentials:'same-origin'});
      const d = await r.json();
      if (!r.ok) return '✗ ' + esc(d.error || ('HTTP ' + r.status));
      if (!d.geraete) return '✗ Auf diesem Node ist für dein Konto <strong>kein Gerät</strong> angemeldet. Bitte aus- und wieder einschalten.';
      return (d.ergebnisse || []).map(function(e){
        return e.ok
          ? '✓ Vom Push-Dienst <strong>' + esc(pushDienstName(e.dienst)) + '</strong> angenommen. Erscheint gleich nichts, liegt es am Gerät: Berechtigung, Fokus-/Nicht-stören-Modus, oder auf dem iPhone nicht über den Home-Bildschirm geöffnet.'
          : '✗ <strong>' + esc(pushDienstName(e.dienst)) + '</strong> hat abgelehnt: ' + esc(e.fehler);
      }).join('<br><br>');
    } catch(e){ return '✗ ' + esc(e.message); }
  }

  // ── FND-Wallet: gleicher Aufbau wie die Solana-Wallet ────────────────────
  // Adresse, Guthaben, Kopieren, Senden (aus der angemeldeten Wallet – die
  // Überweisung nutzt ohne Seed-Angabe den Sitzungsschlüssel).
  window.walletFND = async function(){
    const m = document.getElementById("wallet-menu"); if (m) m.remove();
    const W = window.WALLET || {};
    if (!W.address) { return window.walletOpenWallet(); }
    let bal = null, balTxt = "…";
    async function fetchBal(){
      try {
        const r = await fetch("/api/v1/chain/account?address=" + encodeURIComponent(W.address), {credentials:"same-origin"});
        const d = await r.json();
        if (r.ok && d.fnd != null) { bal = Number(d.fnd); return String(d.fnd).replace(".", ",") + " FND"; }
        return "– (" + walletEsc(d.error || "nicht abrufbar") + ")";
      } catch(e){ return "– (nicht abrufbar)"; }
    }
    balTxt = await fetchBal();
    const ov = walletCard("FND-Wallet",
      '<p class="wallet-hint">Deine Wallet auf der Fundus-Chain. Überweisungen werden mit dem nächsten Block wirksam (alle 5 s).</p>'+
      '<div style="font-family:monospace;font-size:13px;word-break:break-all">'+walletEsc(W.address)+'</div>'+
      '<p class="wallet-hint" style="margin-top:6px">Guthaben: <b id="fnd-bal">'+balTxt+'</b></p>'+
      '<button class="wallet-submit" id="fnd-copy">Adresse kopieren</button>'+
      '<p class="wallet-hint" style="margin-top:12px"><b>FND senden</b></p>'+
      '<input class="wallet-input" id="fnd-to" placeholder="Empfänger (0x… oder Fundus-ID)" autocomplete="off" spellcheck="false">'+
      addrToolsHtml('fnd')+
      '<div style="display:flex;gap:6px;align-items:center">'+
        '<input class="wallet-input" id="fnd-amt" type="number" min="0" step="0.000000001" placeholder="Betrag in FND" style="flex:1">'+
        '<button type="button" class="wallet-linkbtn" id="fnd-all" title="Gesamtes Guthaben – die Gebühr (1,8 %) geht davon ab">Alles</button>'+
      '</div>'+
      '<p class="wallet-hint" id="fnd-fee"></p>'+
      '<button class="wallet-submit" id="fnd-send">Senden</button>'+
      '<p class="wallet-hint" id="fnd-out"></p>'+
      (W.linked ? '' : '<p class="wallet-hint" style="margin-top:12px"><a href="#" id="fnd-more">Wallet als Login-Wallet hinterlegen …</a></p>'));
    const out = ov.querySelector("#fnd-out"), amtEl = ov.querySelector("#fnd-amt"), feeEl = ov.querySelector("#fnd-fee");
    wireAddrTools(ov, 'fnd', W.address, ov.querySelector("#fnd-to"));
    let sendAll = false;
    function showFee(){
      const a = parseFloat(String(amtEl.value).replace(",", "."));
      if (!(a > 0)) { feeEl.textContent = ""; return; }
      feeEl.textContent = sendAll
        ? "Alles: Empfänger erhält ca. " + (a / 1.018).toFixed(6).replace(".", ",") + " FND (Gebühr 1,8 % geht ab)."
        : "Gebühr 1,8 %: ca. " + (a * 0.018).toFixed(6).replace(".", ",") + " FND zusätzlich.";
    }
    ov.querySelector("#fnd-copy").onclick = function(){ if (navigator.clipboard) navigator.clipboard.writeText(W.address); this.textContent = "✓ Kopiert"; };
    ov.querySelector("#fnd-all").onclick = function(){
      if (bal == null) { out.textContent = "Guthaben unbekannt – bitte Betrag eingeben."; return; }
      amtEl.value = String(bal); sendAll = true; showFee();
    };
    amtEl.addEventListener("input", function(){ sendAll = false; showFee(); });
    ov.querySelector("#fnd-send").onclick = async function(){
      const to = ov.querySelector("#fnd-to").value.trim();
      const amt = String(amtEl.value).replace(",", ".").trim();
      if (!to || !(parseFloat(amt) > 0)) { out.textContent = "Bitte Empfänger und Betrag eingeben."; return; }
      if (!confirm((sendAll ? "Gesamtes Guthaben (" + amt + " FND, Gebühr geht ab)" : amt + " FND (+1,8 % Gebühr)") + " an\n" + to + "\nsenden?")) return;
      const b = this; b.disabled = true; out.textContent = "⏳ Wird gesendet …";
      try {
        const r = await walletPost("/api/v1/wallet/transfer", {to: to, amount_fnd: amt, fee_mode: sendAll ? "inclusive" : "added"});
        out.textContent = "✓ Gesendet – wird mit dem nächsten Block wirksam" + (r.tx_hash ? " (Tx " + String(r.tx_hash).slice(0, 12) + "…)" : "") + ".";
        offerRemember(out, (ov.querySelector("#fnd-to").value || "").trim());
        amtEl.value = ""; sendAll = false; showFee();
        window.fundusBalanceChanged && window.fundusBalanceChanged();
      } catch(e){ out.textContent = "✗ " + e.message; }
      b.disabled = false;
    };
    const more = ov.querySelector("#fnd-more");
    if (more) more.onclick = function(e){ e.preventDefault(); ov.remove(); window.walletOpenWallet(); };
    // Guthaben aktuell halten (Signal + alle 20 s, solange offen)
    async function refresh(){
      if (!document.body.contains(ov)) { window.removeEventListener("fundus:balances", refresh); clearInterval(iv); return; }
      const t = await fetchBal(); const el = ov.querySelector("#fnd-bal"); if (el && el.textContent !== t) el.textContent = t;
    }
    window.addEventListener("fundus:balances", refresh);
    const iv = setInterval(refresh, 20000);
  };

  // ── Solana-Wallet (aus derselben Wallet abgeleitet) ───────────────────────
  // (R484 wiederhergestellt – war beim Profil-Umbau in R480 versehentlich entfernt)
  window.walletSolana = async function(){
    const m = document.getElementById("wallet-menu"); if (m) m.remove();
    walletBusy("Solana-Wallet wird geladen …" + (window.WALLET && window.WALLET.linked ? "" : " (Wallet nicht hinterlegt: ~10 s)"));
    let d;
    try {
      const r = await fetch("/api/v1/wallet/sol", {credentials:"same-origin"});
      d = await r.json();
      walletBusy(null);
      if (!r.ok || d.error) throw new Error(d.error || ("HTTP " + r.status));
    } catch(e){ walletBusy(null); alert("✗ " + e.message); return; }
    const bal = (d.sol != null) ? (Number(d.sol).toFixed(6).replace(".", ",") + " SOL") : ("– (" + walletEsc(d.balance_error || "nicht abrufbar") + ")");
    const ov = walletCard("Solana-Wallet",
      '<p class="wallet-hint">Aus deiner Fundus-Wallet abgeleitet – dieselben Seed-Wörter ergeben auf jedem Node dieselbe Adresse. Im Shop wird sie automatisch verwendet.</p>'+
      '<div style="font-family:monospace;font-size:13px;word-break:break-all">'+walletEsc(d.address)+'</div>'+
      '<p class="wallet-hint" style="margin-top:6px">Guthaben: <b id="sol-bal">'+bal+'</b>'+(d.cluster ? ' <span style="color:#7ee2a8">(' + walletEsc(d.cluster) + ' – Testnetz)</span>' : '')+'</p>'+
      '<p class="wallet-hint">In laufenden Swaps gesperrte SOL liegen im Swap-Konto des Programms, nicht hier – sie erscheinen nach Abschluss bzw. Rückholung wieder.</p>'+
      '<button class="wallet-submit" id="sol-copy">Adresse kopieren</button>'+
      '<p class="wallet-hint" style="margin-top:12px"><b>SOL senden</b></p>'+
      '<input class="wallet-input" id="sol-to" placeholder="Empfänger (Solana-Adresse)" autocomplete="off" spellcheck="false">'+
      addrToolsHtml('sol')+
      '<div style="display:flex;gap:6px;align-items:center">'+
        '<input class="wallet-input" id="sol-amt" type="number" min="0" step="0.000001" placeholder="Betrag in SOL" style="flex:1">'+
        '<button type="button" class="wallet-linkbtn" id="sol-all" title="Gesamtes Guthaben abzüglich Gebühr – Konto danach leer">Alles</button>'+
      '</div>'+
      '<button class="wallet-submit" id="sol-send">Senden</button>'+
      '<p class="wallet-hint" id="sol-out"></p>'+
      '<p class="wallet-hint" style="margin-top:12px"><a href="#" id="sol-export">Für Phantom/Solflare exportieren …</a></p>');
    ov.querySelector("#sol-copy").onclick = function(){
      if (navigator.clipboard) navigator.clipboard.writeText(d.address);
      this.textContent = "✓ Kopiert";
    };
    const out = ov.querySelector("#sol-out");
    wireAddrTools(ov, 'sol', d.address, ov.querySelector("#sol-to"));
    const amtEl = ov.querySelector("#sol-amt");
    // Guthaben aktuell halten: bei "Guthaben geändert" und alle 20 s, solange offen.
    async function refreshSolBal(){
      if (!document.body.contains(ov)) { window.removeEventListener("fundus:balances", refreshSolBal); clearInterval(solIv); return; }
      try {
        const r = await fetch("/api/v1/wallet/sol", {credentials:"same-origin"});
        const nd = await r.json();
        if (r.ok && nd.sol != null) {
          d.sol = nd.sol;
          const el = ov.querySelector("#sol-bal");
          const txt = Number(nd.sol).toFixed(6).replace(".", ",") + " SOL";
          if (el && el.textContent !== txt) el.textContent = txt;
        }
      } catch(e){}
    }
    window.addEventListener("fundus:balances", refreshSolBal);
    const solIv = setInterval(refreshSolBal, 20000);
    let sendAll = false; // "Alles": Server rechnet exakt Guthaben − Gebühr (Konto danach leer)
    ov.querySelector("#sol-all").onclick = function(){
      if (d.sol == null) { out.textContent = "Guthaben unbekannt – bitte Betrag eingeben."; return; }
      const max = Math.max(0, Number(d.sol) - 0.000005);
      amtEl.value = max.toFixed(9).replace(/0+$/, "").replace(/\.$/, "");
      sendAll = true;
      out.textContent = "Gesamtes Guthaben abzüglich Gebühr – die Wallet ist danach leer.";
    };
    amtEl.addEventListener("input", function(){ sendAll = false; });
    ov.querySelector("#sol-send").onclick = async function(){
      const to = ov.querySelector("#sol-to").value.trim();
      const amt = parseFloat(String(amtEl.value).replace(",", "."));
      if (!to || !(amt > 0)) { out.textContent = "Bitte Empfänger und Betrag eingeben."; return; }
      if (!confirm((sendAll ? "Gesamtes Guthaben (" + amt + " SOL)" : amt + " SOL") + " an\n" + to + "\nsenden? Solana-Überweisungen sind endgültig.")) return;
      const b = this; b.disabled = true; out.textContent = "⏳ Wird gesendet …";
      try {
        const r = await walletPost("/api/v1/wallet/sol/send", sendAll ? {to: to, all: true} : {to: to, amount_sol: amt});
        const cl = r.cluster ? "?cluster=" + encodeURIComponent(r.cluster) : "";
        out.innerHTML = "✓ Gesendet – <a href=\"https://explorer.solana.com/tx/" + encodeURIComponent(r.signature) + cl + "\" target=\"_blank\" rel=\"noopener\">im Explorer ansehen</a>";
        offerRemember(out, (ov.querySelector("#sol-to").value || "").trim());
        sendAll = false; amtEl.value = "";
        window.fundusBalanceChanged && window.fundusBalanceChanged();
      } catch(e){ out.textContent = "✗ " + e.message; }
      b.disabled = false;
    };
    ov.querySelector("#sol-export").onclick = async function(e){
      e.preventDefault();
      if (!confirm("Privaten Schlüssel anzeigen?\n\nWer diesen Schlüssel hat, kann über dein SOL verfügen. Nur in einer eigenen Wallet-App (Phantom, Solflare) importieren, niemals weitergeben.")) return;
      try {
        const r = await walletPost("/api/v1/wallet/sol/export", {});
        out.innerHTML = '<span style="color:#f66">Privater Schlüssel (Base58) – in Phantom unter „Privaten Schlüssel importieren“:</span><br>'+
          '<code style="word-break:break-all;font-size:12px">'+walletEsc(r.secret_base58)+'</code>';
      } catch(err){ out.textContent = "✗ " + err.message; }
    };
  };

  window.walletUnlink = async function(){
    const m = document.getElementById("wallet-menu"); if (m) m.remove();
    if (!confirm("Hinterlegte Wallet für diesen Login entfernen? Die Wallet selbst und ihr Guthaben bleiben unberührt.")) return;
    try { await walletPost("/api/v1/wallet/link", {}, "DELETE"); if (window.walletRefresh) await walletRefresh(true); alert("✓ Hinterlegung entfernt."); }
    catch(e){ alert("✗ " + e.message); }
  };

})();
