# Audit à chaque version majeure

Décidé le 2026-12-10, dans le plan V2 (chapitre Sécurité). L'audit V1 (`audit-v1.md`) a relu tout le projet avant la 1.0.0. Cette page dit comment le refaire, plus court, avant chaque version majeure (`X.0.0`). Elle s'applique aussi avant d'annoncer une fonction exposée à Internet : les liens entre serveurs, l'inscription sur le site, les soumissions de modules.

## Quand

- Avant de publier `X.0.0`, sur la branche qui sera publiée.
- Avant d'ouvrir au public une fonction que l'audit précédent a marquée « à faire avant d'annoncer ».

## Ce qui est relu

1. **Ce qui a changé.** `git diff vX-1.0.0..HEAD --stat` donne les paquets touchés. Chaque zone de `audit-v1.md` touchée est relue sur sa liste de contrôle. Les zones intactes ne le sont pas.
2. **Les points ouverts.** Chaque ligne « à faire » des tableaux « Ouverts » est fermée, ou gardée avec sa raison. Ces raisons sont relues, pas reconduites d'office.
3. **L'inventaire des routes.** `TestRouteInventory` (`testdata/routes.txt`) : toute route nouvelle et tout niveau d'accès changé depuis la dernière version sont relus un à un.
4. **Les colonnes scellées.** `TestEverySealedColumnRotates` doit passer. Une nouvelle colonne `*_sealed` dit comment se reconstruit sa donnée associée, sinon `protoflix secrets rotate` la refuse.
5. **Les dépendances.** `govulncheck ./...`, `npm audit --omit=dev` du web, la veille de FFmpeg (zone 12) et celle des modules.
6. **La chaîne de publication.** La clé publique de `deploy/package/release-key.pem` est toujours celle que la liste de clés signée nomme. `SHA256SUMS` se vérifie sur la dernière version publiée. Les actions CI restent épinglées par commit.

## Les nouveaux lecteurs de formats

Tout ce qui lit des octets venus d'ailleurs (un fichier de la bibliothèque, un envoi, un serveur lié, une source IPTV, un module) est un lecteur. Un lecteur ajouté depuis la dernière version majeure reçoit :

- **en Go**, une fonction `Fuzz…` dans ses tests, avec quelques entrées réelles en graines. `sh server/scripts/fuzz.sh [secondes]` les lance toutes : 10 minutes par cible au moins avant une version majeure, sur le portable, jamais sur la tour. Une entrée qui casse est gardée dans `testdata/fuzz/`, avec sa correction ;
- **en C** (un décodeur ou un démultiplexeur ajouté à notre FFmpeg), une place dans `engine/ffmpeg/fuzz/decoders.sh`, puis une passe `run` d'au moins 10 minutes par cible.

Les cibles Go existantes au 2026-12-10 : sous-titres (`FuzzConvertSubtitle`, `FuzzShiftCues`), EXIF et HEIF des photos (`FuzzExif`, `FuzzHEIFExif`), pages des modules (`FuzzCheckPage`), guide XMLTV (`FuzzParseXMLTV`, `internal/livetv`), listes M3U (`FuzzParse`, `internal/livetv/m3u`). Première passe le 2026-12-10, sur le portable (golang:1.27, 6 cœurs) : 2 min par cible, aucune entrée qui casse. XMLTV et M3U le même jour, sur le portable (golang:1.27, 4 cœurs) : 10 min par cible, aucune entrée qui casse. Archives des téléchargements, le même jour : ZIP entier (`FuzzOpenZip`), ZIP lu au fil de son arrivée (`FuzzEarlyZip`), noms des entrées (`FuzzLocalName`), dans `internal/downloads` ; RAR lu par le module Archives RAR (`FuzzRar`, dans `modules/archives`, que `fuzz.sh` lance depuis son propre `go.mod`). Pas de 7z : le serveur ne l'ouvre pas. Sur le portable (golang:1.27, 3 cœurs, une autre passe à côté) : 2 min par cible, de 150 000 à 1,4 million d'essais, aucune entrée qui casse ; les 10 min restent à faire avant la 2.0.0. Mises à jour, le même jour, dans `internal/updates` : manifeste signé du serveur et des apps (`FuzzManifest`, signé par une clé de test pour que la lecture tourne vraiment) et signature v2/v3 des APK (`FuzzAPKSigners`, graines : les APK de test). Sur le portable (golang:1.27, 4 cœurs, une autre passe à côté) : 10 min par cible, 1,5 million et 3,8 millions d'essais, aucune entrée qui casse. Liens entre serveurs, le même jour (session Liens) : ce qu'un serveur lié envoie, page de catalogue lue jusqu'en base (`FuzzImportPage`, `internal/federation/sqlstore`), code d'invitation collé (`FuzzParseCode`), en-têtes de signature (`FuzzVerify`), paquets du point de rendez-vous, sans amplification (`FuzzHandle`, `internal/federation/meet`), actes de succession de la clé (`FuzzSuccession`, `internal/installkey`). Sur le portable (golang:1.27, 4 cœurs) : 2 min par cible, de 31 000 essais (catalogue, en base) à 9,9 millions (rendez-vous), aucune entrée qui casse.

**Lecteurs qui n'en ont pas encore** (à couvrir avant la 2.0.0) : manifeste et signature APK, manifeste des mises à jour, réponses des serveurs liés.

## Ce qui en sort

Un compte rendu daté dans `docs/security/`, sur le modèle de `audit-v1.md` : défauts corrigés avec leur test, points sains, points ouverts avec qui décide. Les mesures vont dans `engine/ffmpeg/README.md`, avec leurs conditions. La ligne « Audit à chaque version majeure » de `docs/architecture/roadmap.md` renvoie au dernier compte rendu.
