# YouTube Music sur la TV

Essais de la page YouTube Music de l'app Android TV (ADR 0051), dans la page Musique.

## 28 novembre 2026, vers 4 h 55

TV de référence (KONKA/HYUNDAI 4K, Android TV), en muet tout le long, en Wi-Fi. Serveur protoflix-test sur le Pixel 6, module `downloads.ytmusic` avec un compte YouTube Premium connecté. Compte administrateur.

| Essai | Résultat |
| --- | --- |
| Entrée « YouTube Music » à côté du titre « Musique » | présente pour l'administrateur |
| Première ouverture, suggestions préparées par le module | « YouTube Music prépare vos suggestions… » et cases vides, puis rayons affichés en moins de 14 s (vue à 2 s et à 14 s) |
| Pochettes (adresses de Google, chargées sans le jeton ProtoFlix) | affichées |
| Single « Cyberkinetic » (1 titre, 2 min 50), absent de la bibliothèque, « Écouter » | « Arrive… » et barre sur la pochette ; téléchargement 4,1 s (`created_at` → `finished_at` de la base) ; lecture lancée d'elle-même, Opus, piste 1 sur 1 |

Pas encore essayé sur la TV : la recherche au clavier, « Tout ajouter » sur un album de plusieurs titres, une page d'artiste, un échec (module coupé, YouTube muet).

## Enchaînement, vers 5 h 05

Mêmes conditions, TV en muet. Titres joués depuis la rangée « Pour vous » : la rangée devient la file, seul le titre suivant est récupéré d'avance (ADR 0051, « L'enchaînement »).

| Essai | Résultat |
| --- | --- |
| « Ça me fait plus rien », absent de la bibliothèque | téléchargé en 4,3 s, lu ; le suivant (« Danger ») demandé 0,6 s après la fin du premier, et lui seul |
| « Roulette Russe » puis flèche droite | le suivant (« Ren X Chinchilla – Chalk Outlines ») part aussitôt, déjà là |
| Flèche droite encore | « Un son à la con », rangé piste 2 sur 2 d'un album déjà présent, part aussitôt à sa piste |
| Premier essai de la flèche droite (avant les journaux) | une fois, la musique est restée en pause sur le premier titre au lieu de passer au suivant ; pas reproduit en trois essais ensuite, cause non trouvée |

La rangée « Venus de YouTube » de « Ma musique » reste vide : `GET /downloads` du Pixel rendait 71 téléchargements, 70 avec `work`, aucun avec `origin` « youtube » (05 h 10). Signalé à la session du module.

## Titres de passage, vers 5 h 19

Nouvelle règle (ADR 0051) : seul le titre choisi entre dans la bibliothèque ; les suivants de la file passent (`POST /music/youtube/passing/{videoId}` jusqu'à `ready`, puis `GET …/audio` avec le jeton), sauf s'ils y sont déjà. TV en muet.

| Essai | Résultat |
| --- | --- |
| « Roulette Russe » (déjà dans la bibliothèque) depuis « Pour vous », puis flèche droite | « Lonely Boy », absent de la bibliothèque, joue en passage : 5 `POST …/passing` (200), audio en 1 réponse 200 puis 5 plages 206 ; aucun téléchargement créé |

## Accueil quand le serveur ne répond pas

Le même soir, un redémarrage du serveur pendant l'ouverture de l'app affichait « Aucun titre pour l'instant » : chaque rangée de l'accueil avalait son erreur. L'accueil montre maintenant la page d'erreur quand ni les films ni les séries ne répondent, et la page d'erreur a un bouton « Réessayer » qui recharge toutes les pages en échec. Pas essayé sur la TV : le serveur partagé n'a pas été coupé pour ça.

## Version 0.2.7, le 28 novembre vers 7 h 39

App 0.2.7 (FFmpeg 9.1 dans l'app), TV en muet. La rangée « Venus de YouTube » de la page Musique est remplie depuis que le serveur dit `origin` (49b2982) : « These boots are made… », « En me levant », « Roulette Russe », etc. « Roulette Russe » joue depuis la bibliothèque, Opus par le décodeur d'Android. Certaines pochettes restent vides dans les rangées.
