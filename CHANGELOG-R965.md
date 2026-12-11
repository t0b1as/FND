# R965 – Shop-Angebote für Google freigeben

- Ursache: Mit der Einstellung „Für Google die Shop-Seite als Original angeben“ stehen importierte Angebote nicht in der Sitemap und verweisen per rel=canonical auf den Webshop. Gibt es den Shop nicht mehr, nimmt Google sie gar nicht auf. Abschalten half bisher nicht, weil die Änderung erst beim nächsten Import ankam – und der braucht den Shop.
- Jetzt: Beim Speichern der Shop-Import-Einstellungen und einmal nach dem Start wird die Einstellung an allen vorhandenen Angeboten nachgezogen. Ohne Feed-Adresse verschwindet zusätzlich der Verweis „zur Produktseite“.
- Hinweistext an der Einstellung.
