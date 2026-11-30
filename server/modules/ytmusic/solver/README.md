# Solveur de yt-dlp

`lib.min.js` et `core.min.js` viennent tels quels de [yt-dlp-ejs](https://github.com/yt-dlp/ejs) 0.8.0 (paquet PyPI `yt-dlp-ejs`, dossier `yt_dlp_ejs/yt/solver/`). Ils résolvent les défis du lecteur de YouTube (`n` et la signature), exécutés par QuickJS (`modernc.org/quickjs`).

Licences : Unlicense pour yt-dlp-ejs ; `lib.min.js` embarque meriyah 6.1.4 (ISC) et astring 1.9.0 (MIT), dont les avis sont en tête du fichier.

Pour les mettre à jour, recopier les deux fichiers de la version de yt-dlp-ejs que demande la dernière version de yt-dlp (`yt_dlp/extractor/youtube/jsc/_builtin/vendor`), puis relancer les essais de `docs/design/youtube-music/README.md`.
