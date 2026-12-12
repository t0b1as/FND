-- pages/seo.lua – /sitemap.xml und /robots.txt (R959)
--
-- Damit Suchmaschinen die Angebote finden: Die Marktplatzseite lädt ihre
-- Treffer per JavaScript aus der Netzsuche, eine Sitemap gab es nicht. Die
-- Sitemap listet alle Angebote, die dieser Node kennt (eigene und aus dem
-- Netz), außer verkauften und solchen, deren Original in einem Webshop liegt
-- (Shop-Spiegel mit rel=canonical) – dort gehört die Shop-Seite in den Index.
local render = require "render"
local _M = {}

local function x(s)
    return (tostring(s or ""):gsub("&", "&amp;"):gsub("<", "&lt;"):gsub(">", "&gt;"):gsub('"', "&quot;"))
end

-- R966: letzte vollständige Sitemap dieses Workers. Antwortet der Node gerade
-- nicht (Neustart, hohe Last), bekam der Abrufer bisher eine gültige Sitemap
-- OHNE Angebote – Suchmaschinen hätten daraus geschlossen, dass es keine gibt.
local letzte_gute

function _M.sitemap()
    -- R972: Die Sitemap ist ein Wegweiser, kein Suchergebnis – Google zeigte
    -- sie als einzigen Treffer der Domain. Gelesen wird sie trotzdem.
    ngx.header["X-Robots-Tag"] = "noindex"
    local d = render.api_get("/v1/listings/sitemap")
    if not (d and type(d.angebote) == "table") then
        if letzte_gute then
            ngx.header["Content-Type"] = "application/xml; charset=utf-8"
            ngx.header["Cache-Control"] = "no-cache"
            ngx.print(letzte_gute)
            return
        end
        ngx.status = 503
        ngx.header["Retry-After"] = "300"
        ngx.header["Content-Type"] = "text/plain; charset=utf-8"
        ngx.header["Cache-Control"] = "no-store"
        ngx.print("Sitemap gerade nicht verfügbar – bitte später erneut abrufen.\n")
        return
    end
    ngx.header["Content-Type"] = "application/xml; charset=utf-8"
    ngx.header["Cache-Control"] = "public, max-age=600"
    local out = {
        '<?xml version="1.0" encoding="UTF-8"?>',
        '<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">',
        '<url><loc>' .. x(render.absolut("/")) .. '</loc></url>',
        '<url><loc>' .. x(render.absolut("/listings")) .. '</loc><changefreq>hourly</changefreq></url>',
    }
    do
        for _, a in ipairs(d.angebote) do
            if a.id and a.shop ~= true then
                local lm = (type(a.updated) == "string" and a.updated:match("^%d%d%d%d%-%d%d%-%d%d$")) and
                    ('<lastmod>' .. a.updated .. '</lastmod>') or ""
                out[#out + 1] = '<url><loc>' .. x(render.absolut("/listings/" .. ngx.escape_uri(tostring(a.id)))) ..
                    '</loc>' .. lm .. '</url>'
            end
        end
    end
    out[#out + 1] = '</urlset>'
    letzte_gute = table.concat(out, "\n")
    ngx.print(letzte_gute)
end

-- R967: /BingSiteAuth.xml und /<IndexNow-Schlüssel>.txt
function _M.datei(name)
    local d = render.api_get("/v1/seo/datei/" .. ngx.escape_uri(tostring(name or "")))
    if not (d and type(d.inhalt) == "string") then
        ngx.status = 404
        ngx.header["Content-Type"] = "text/plain; charset=utf-8"
        ngx.print("nicht gefunden\n")
        return
    end
    ngx.header["Content-Type"] = d.typ or "text/plain; charset=utf-8"
    ngx.header["X-Robots-Tag"] = "noindex"
    ngx.header["Cache-Control"] = "no-cache"
    ngx.print(d.inhalt)
end

function _M.robots()
    ngx.header["Content-Type"] = "text/plain; charset=utf-8"
    ngx.header["Cache-Control"] = "public, max-age=86400"
    ngx.print(table.concat({
        "User-agent: *",
        "Allow: /api/v1/listings/",
        "Allow: /api/v1/files/thumb/",
        "Disallow: /api/",
        "Disallow: /settings",
        "Disallow: /files",
        "Disallow: /wallet",
        "Disallow: /messenger",
        "Disallow: /warenkorb",
        "Disallow: /tos",
        "Disallow: /listings/new",
        "Disallow: /*/edit$",
        "",
        "Sitemap: " .. render.absolut("/sitemap.xml"),
        "",
    }, "\n"))
end

return _M
