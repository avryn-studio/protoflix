# Solveur de yt-dlp

`lib.min.js` et `core.min.js` viennent tels quels de [yt-dlp-ejs](https://github.com/yt-dlp/ejs) 0.9.0 (paquet PyPI `yt-dlp-ejs`, dossier `yt_dlp_ejs/yt/solver/`). Ils résolvent les défis du lecteur de YouTube (`n` et la signature), exécutés par QuickJS (`modernc.org/quickjs`).

Licences : Unlicense pour yt-dlp-ejs ; `lib.min.js` embarque meriyah 7.4.2 (ISC) et astring 1.9.0 (MIT), dont les avis sont en tête du fichier.

Leurs SHA-256 sont notées dans `solverpin.go` : le module refuse de démarrer si l'un des deux scripts a changé (`checkSolver`, test `TestSolverPinned`). Le test vérifie aussi qu'ils ont les SHA3-512 que yt-dlp publie pour les siens (`yt_dlp/extractor/youtube/jsc/_builtin/vendor/_info.py`, 2026.12.06).

Pour les mettre à jour, recopier les deux fichiers de la version de yt-dlp-ejs que demande la dernière version de yt-dlp (`yt_dlp/extractor/youtube/jsc/_builtin/vendor`), vérifier leurs SHA3-512 contre le `_info.py` de cette version, noter les nouvelles sommes dans `solverpin.go` et le test, puis relancer les essais de `docs/design/youtube-music/README.md`.
