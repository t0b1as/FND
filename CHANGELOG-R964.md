# R964

- Der öffentliche ML-DSA-65-Schlüssel der Releases steht jetzt fest im Quelltext (`go/internal/update/release_pq.pub`). Auch ein selbst gebautes Programm prüft Updates damit doppelt (secp256k1 + ML-DSA).
- `push-release.ps1` (Skript-Version 5) bricht ab, wenn die Schlüsseldatei nicht zu diesem Schlüssel passt.
