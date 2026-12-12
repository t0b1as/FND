-- =============================================================================
--  Fundus Marketplace – Lua Frontend Router
--  /opt/fundus/lua/app.lua
-- =============================================================================

-- package.path absichern, damit require auch Unterverzeichnisse (locales/, pages/)
-- findet - unabhaengig von der nginx lua_package_path-Konfiguration.
local FUNDUS_LUA = "/opt/fundus/lua"
if not package.path:find(FUNDUS_LUA, 1, true) then
    package.path = FUNDUS_LUA .. "/?.lua;" .. FUNDUS_LUA .. "/?/init.lua;" .. package.path
end

local router = require "router"

-- Remote-Modus: Ist das Cookie fundus_remote=<PeerID> gesetzt, werden alle
-- Seiten vom entfernten Node über den P2P-Tunnel geholt. So funktionieren alle
-- Links der fremden Seiten. Beenden über /api/v1/remote/exit.
do
    local rp = (ngx.var.fundus_lan == "1") and ngx.var.cookie_fundus_remote or nil  -- nur aus dem Heimnetz
    if rp and #rp >= 40 and #rp <= 64 and rp:match("^[1-9A-HJ-NP-Za-km-z]+$") then
        return ngx.exec("/api/v1/proxy/" .. rp .. ngx.var.uri, ngx.var.args)
    end
end

local routes = {
    -- Nutzungsbedingungen
    { method = "GET",  pattern = "^/tos$",
      handler = function()
          local tos = require "pages.tos"
          tos.render()
      end },

    -- TOS akzeptieren: setzt den Cookie und leitet zurück. OHNE diese Route
    -- läuft der POST ins Leere, der Cookie wird nie gesetzt, und der TOS-Guard
    -- im Header leitet jede Seite endlos auf /tos zurück.
    -- TOS akzeptieren. nginx schickt /tos/accept direkt an
    -- pages/tos_accept.lua (location = /tos/accept); dieser Eintrag ist nur
    -- die Rückfallebene, falls eine nginx-Konfiguration das nicht tut.
    { method = "POST", pattern = "^/tos/accept$",
      handler = function()
          dofile("/opt/fundus/lua/pages/tos_accept.lua")
      end },

    -- Suchmaschinen (R959)
    { method = "GET",  pattern = "^/sitemap%.xml$",
      handler = function() require("pages.seo").sitemap() end },
    { method = "GET",  pattern = "^/robots%.txt$",
      handler = function() require("pages.seo").robots() end },
    -- R967: Bestätigung für Bing und IndexNow-Schlüssel
    { method = "GET",  pattern = "^/(BingSiteAuth%.xml)$",
      handler = function(c) require("pages.seo").datei(c[1]) end },
    { method = "GET",  pattern = "^/(%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%x%.txt)$",
      handler = function(c) require("pages.seo").datei(c[1]) end },

    -- Startseite
    { method = "GET",  pattern = "^/$",
      handler = require "pages.home" },

    -- Markt
    { method = "GET",  pattern = "^/listings$",
      handler = require "pages.listings" },
    { method = "GET",  pattern = "^/listings/new$",
      handler = require "pages.listing_new" },
    { method = "GET",  pattern = "^/listings/([^/]+)/edit$",
      handler = require "pages.listing_edit" },
    { method = "GET",  pattern = "^/listings/([^/]+)$",
      handler = require "pages.listing_show" },
    -- R922: Warenkorb (liegt im Browser, bezahlt je Verkäufer per PayPal)
    { method = "GET",  pattern = "^/warenkorb$",
      handler = require "pages.warenkorb" },

    -- Energie-Token
    { method = "GET",  pattern = "^/energy$",
      handler = require "pages.energy" },
    -- Aeronautik (R845): Flugverkehr aus Transpondertelegrammen
    { method = "GET",  pattern = "^/aeronautik$",
      handler = require "pages.aeronautik" },
    { method = "GET",  pattern = "^/ki$",
      handler = require "pages.ki" },
    -- Funkchat (R945): Nachrichten über LoRa/Reticulum
    { method = "GET",  pattern = "^/funkchat$",
      handler = require "pages.funkchat" },
    -- Spiele (R956): vom Betreiber eingespielt, öffentlich
    { method = "GET",  pattern = "^/spiele$",
      handler = require "pages.spiele" },
    { method = "GET",  pattern = "^/spiele/([a-z0-9][a-z0-9%-]+)$",
      handler = require "pages.spiele" },
    -- Websuche (R895): eigene Metasuche des Nodes
    { method = "GET",  pattern = "^/suche$",
      handler = require "pages.suche" },

    -- Zertifikate
    { method = "GET",  pattern = "^/certificates$",
      handler = require "pages.certificates" },
    -- R826: Freie Zertifikate abgeschaltet – Formular und Einzelansicht
    -- führen zur Übersicht, die jetzt die Zählerablesungen zeigt.
    { method = "GET",  pattern = "^/certificates/.+$",
      handler = function() return ngx.redirect("/certificates", 302) end },

    -- Jobs
    { method = "GET",  pattern = "^/jobs$",
      handler = require "pages.jobs" },
    { method = "GET",  pattern = "^/jobs/new$",
      handler = require "pages.job_new" },
    { method = "GET",  pattern = "^/jobs/([^/]+)$",
      handler = require "pages.job_show" },

    -- FND Shop
    { method = "GET", pattern = "^/shop$",
      handler = require "pages.shop" },
    { method = "GET", pattern = "^/drive$",
      handler = require "pages.drive" },
    { method = "GET", pattern = "^/feed$",
      handler = require "pages.feed" },
    { method = "GET", pattern = "^/sammelbestellung$",
      handler = require "pages.groupbuy" },
    -- R824: /swaptest NICHT mehr ausliefern. Die Seite bat in einfachen
    -- Textfeldern um Seed-Wörter und private Schlüssel und schickte sie an den
    -- Node – im Testbetrieb praktisch, auf dem Mainnet ein Einfallstor (jeder
    -- Node-Betreiber könnte mitschreiben, und Nutzer gewöhnen sich an genau das
    -- Muster, das Phishing ausnutzt). Für lokale Tests diese zwei Zeilen wieder
    -- einkommentieren UND FUNDUS_SWAP_TESTSEITE=1 setzen (sonst lehnt der Node
    -- die zugehörigen Schnittstellen ab).
    -- { method = "GET", pattern = "^/swaptest$",
    --   handler = require "pages.swaptest" },

    -- Messenger
    { method = "GET", pattern = "^/messenger$",
      handler = require "pages.messenger" },

    -- Partner (privacy-first)
    { method = "GET",  pattern = "^/partner$",
      handler = require "pages.partner" },

    -- Netzwerk
    -- Bewertungen von Handelspartnern (?escrow=… oder ?addr=…)
    -- Erste-Schritte-Assistent für den Betreiber
    { method = "GET",  pattern = "^/start$",
      handler = require "pages.start" },

    { method = "GET",  pattern = "^/ratings$",
      handler = require "pages.ratings" },

    { method = "GET",  pattern = "^/peers$",
      handler = require "pages.peers" },

    -- Öffentliche, nur lesende Freigaben (auch von außen erreichbar)
    { method = "GET",  pattern = "^/shared$",
      handler = require "pages.files" },   -- Nur-Lese-Modus (erkennt /shared)

    -- Netz-Topologie: Node-Profil, Verbindungen, Routing
    { method = "GET",  pattern = "^/topology$",
      handler = require "pages.topology" },

    -- Dezentraler Filemanager
    { method = "GET",  pattern = "^/files$",
      handler = require "pages.files" },

    -- Wallet & Identität
    { method = "GET",  pattern = "^/wallet$",
      handler = require "pages.wallet" },

    -- Node-Einstellungen (Meter, NodeType, GPS, Storage)
    { method = "GET",  pattern = "^/settings$",
      handler = require "pages.settings" },

    -- Admin-Panel
    { method = "GET",  pattern = "^/admin$",
      handler = require "pages.admin" },

    -- Interner Health-Check (kein i18n nötig)
    { method = "GET",  pattern = "^/health$",
      handler = function() ngx.header["Content-Type"] = "application/json"; ngx.say('{"status":"ok"}') end },
}

router.dispatch(routes)
