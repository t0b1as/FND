// Package sim ist die Simulation des Rennspiels GRAVIS (Stand v0.3.0) –
// im Node nur zum Nachfahren von Replays für die Bestenliste.
//
// Gegenüber dem Original zwei mechanische Änderungen, die im Browser (wasm)
// nichts ändern, auf dem Pi aber für bitgleiche Ergebnisse sorgen (R956):
//   - jedes float64-Produkt ist ausdrücklich gerundet (float64(a*b)), damit
//     der Compiler auf ARM kein x*y+z verschmilzt (FMA);
//   - Sin, Cos, Tan, Exp, Hypot und Mod kommen aus detmath.go statt aus math
//     (dort teils Assembler je Architektur).
//
// TestBitgleich hält das fest. Ändert sich die Physik im Spiel, muss diese
// Kopie mitziehen und die Bestenliste eine neue Fassung bekommen
// (spielPruefer.Physik in internal/api/spiele.go).
package sim
