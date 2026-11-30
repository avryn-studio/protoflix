# ADR 0021 — TV en direct : la Freebox comme première source

- **Statut** : Accepté (implémenté : `server/internal/livetv`)
- **Date** : 2026-11-05

## Contexte

Le propriétaire héberge ProtoFlix derrière une Freebox. Il veut retrouver les chaînes Free dans ProtoFlix, chez lui comme à distance, sans service payant.

Ce que la Freebox expose réellement (documentation Freebox OS, dev.freebox.fr) :

- **Découverte** : `GET /api_version` sans authentification. Elle renvoie le modèle (`device_type`), l'identifiant de la box et le préfixe d'API.
- **Appairage d'application** : `POST /login/authorize/` renvoie un `app_token`. Le propriétaire valide la demande **sur l'écran de la Freebox Server**. L'état se suit par `GET /login/authorize/{track_id}` (`pending`, `granted`, `denied`, `timeout`, `unknown`).
- **Session** : `GET /login/` fournit un défi ; `POST /login/session/` reçoit `password = hex(HMAC-SHA1(app_token, challenge))` et renvoie un jeton de session, à envoyer dans l'en-tête `X-Fbx-App-Auth`.
- **PVR** : `GET /pvr/finished/` liste les enregistrements. La doc marque cette API comme instable.
- **API TV** : non documentée. On ne s'appuie pas dessus.
- **Multiposte** : `http://mafreebox.freebox.fr/freeboxtv/playlist.m3u`, accessible **uniquement depuis le réseau local de la box** et sans authentification. Elle contient des flux RTSP par chaîne et par qualité (`flavour=hd|sd|ld`), avec un `service` stable.
- **Limite** : la plupart des lignes n'autorisent qu'environ deux flux multiposte simultanés. Certaines chaînes en sont absentes (droits de diffusion).

## Décision

### Source et appairage

- Une seule source `freebox` par serveur (table `tv_sources`).
- L'admin lance l'appairage depuis Administration › Serveur › TV en direct. Le serveur interroge la box toutes les 2 s pendant 3 min au plus. Une fois la demande acceptée, il ouvre une session, enregistre la source puis importe les chaînes.
- L'`app_token` est scellé avec `platform/secretbox` : AES-256-GCM, clé dans `DATA_DIR/protoflix.key`, données associées `tv_sources/app_token/<id>`. Si la clé est perdue, le jeton devient illisible. La source passe alors à `denied` avec un message clair, et il faut ré-associer le serveur.
- Les états `absent`, `detected` et `pending` ne sont jamais stockés. Ils sont calculés à la volée : sonde réseau mise en cache 30 s, appairage en cours en mémoire.
- Dissocier supprime la source, ses chaînes et son guide. L'application reste listée dans Freebox OS tant que le propriétaire ne l'y retire pas, et l'interface le lui rappelle.

### Chaînes

- Elles sont importées depuis la playlist multiposte, regroupées par numéro, avec leurs variantes de qualité triées (uhd, hd, sd, auto, ld).
- Les flux sont acceptés **seulement** s'ils sont en RTSP et pointent vers la box (`mafreebox.freebox.fr` ou l'hôte configuré). Une playlist ne peut donc pas envoyer le serveur ailleurs.
- Les identifiants `chn_…` restent stables entre deux imports : la correspondance se fait sur le `service` de la box.
- La portée réglable vaut « Toutes » ou « TNT » (numéros 1 à 27). Les favoris de la box ne sont pas exposés par la playlist ; l'option a été retirée.
- Réimport : quotidien, ou à la demande.

### Guide des programmes

- Il vient d'une adresse **XMLTV** choisie par l'admin (gratuite, compressée gzip ou non), et non d'une API non documentée de la box.
- L'analyse se fait en flux ; la taille est plafonnée à 256 Mio.
- Les chaînes XMLTV sont reliées aux chaînes de la box par numéro logique (`lcn`), sinon par nom normalisé : minuscules, sans accents, sans suffixe HD.
- On conserve la fenêtre de 6 h passées à 8 jours à venir. Rafraîchissement toutes les 12 h, par lots de 2 000 lignes par transaction.

### Lecture

- Le serveur convertit le flux en **HLS** avec FFmpeg, audio en AAC stéréo. Le navigateur le lit avec hls.js (chargé à la demande), ou nativement sans Media Source Extensions (Safari sur iPhone). Chrome récent annonce aussi le HLS natif, mais n'affiche rien avec des segments MPEG-TS : hls.js passe donc d'abord.
- **Vidéo de la box : désentrelacée et réencodée.** Le multiposte est du H.264 entrelacé (1080i), avec des images abîmées après les pertes UDP : les décodeurs des navigateurs échouent par moments (`PIPELINE_ERROR_DECODE`) et montrent des lignes sinon. FFmpeg applique `yadif` puis encode en H.264 progressif, avec une image clé toutes les 2 s. L'encodeur matériel qui fonctionne réellement est détecté au démarrage (`h264_nvenc`, `h264_qsv`, `h264_amf`, chacun essayé sur quelques images), sinon `libx264`.
- **Vidéo des listes M3U : copiée**, sans coût processeur, car ces flux sont faits pour le web.
- Segments de 2 s, fenêtre de 3 minutes pour le différé.
- Arguments FFmpeg typés, sans valeur libre venant d'un client :
  - `-protocol_whitelist rtsp,rtp,udp,tcp,file` ;
  - un répertoire de travail par flux ;
  - noms de fichiers servis validés par `^(index\.m3u8|seg\d{1,6}\.ts)$`.
- Un flux par couple (chaîne, qualité) est partagé entre tous les spectateurs.
- Le nombre de flux simultanés est plafonné par `max_streams` (2 par défaut, de 1 à 4). Au-delà, l'API renvoie `503 tv_tuner_busy` avec `Retry-After`.
- Un flux sans requête pendant 45 s est arrêté. Si la limite est atteinte, un flux que personne n'a lu depuis 5 s (chaîne quittée par un zap) laisse sa place à la nouvelle.
- Au démarrage, le répertoire des flux est vidé. Sous Linux, `Pdeathsig` tue FFmpeg si le serveur meurt : le compteur repart à zéro sans processus orphelin.

### Droits

- **Administration** de la source : comptes admin uniquement.
- **Regarder** :
  - Tout compte connecté qui a `Policy.LiveTVAllowed` peut regarder depuis le réseau local.
  - À distance, il faut `Policy.RemoteAccess`.
  - `RemoteMaxQuality` limite la variante servie : en 720p ou 480p, seules les variantes `sd` et `ld` sont proposées. Une clé de flux `hd` est refusée à un compte limité, même s'il la devine.
- La limite d'âge (`Policy.AgeLimit`) ne s'applique pas aux chaînes : le guide XMLTV n'a pas de classification fiable. À la place, depuis le 2026-11-07, le droit `Policy.LiveTVAllowed` ouvre la TV et les enregistrements compte par compte, désactivé par défaut pour un enfant.

### Réseau

- Le client Freebox ne parle qu'à `mafreebox.freebox.fr` ou à une adresse privée.
- Il ne suit aucune redirection et plafonne la taille des réponses (1 Mio en JSON, 4 Mio pour la playlist).
- Aucun appel réseau ni FFmpeg n'a lieu dans une transaction SQLite.
- Aucun jeton n'apparaît dans les journaux ni dans les erreurs.

### API (`/api/v1/tv`)

| Méthode | Chemin | Rôle |
|---|---|---|
| GET | `/tv/freebox` | État (admin) |
| PATCH | `/tv/freebox` | `scope`, `epg`, `pvr`, `xmltv_url`, `max_streams` |
| POST / DELETE | `/tv/freebox/pairing` | Lancer / annuler l'appairage (202 au lancement) |
| DELETE | `/tv/freebox` | Dissocier |
| POST | `/tv/freebox/refresh` | `{channels, guide}` |
| GET | `/tv/channels` | Chaînes visibles, avec programme en cours et suivant |
| GET | `/tv/guide?from=&to=` | Programmes (48 h max) |
| POST | `/tv/channels/{id}/watch` | Démarre ou rejoint le flux, renvoie l'URL HLS |
| GET | `/tv/streams/{key}/{file}` | Playlist et segments |
| GET | `/tv/recordings` | Enregistrements de la box (si activés) |
| GET | `/tv/recordings/{id}/file` | Fichier MPEG-TS relayé depuis la box (Range accepté) |

Codes d'erreur propres à la TV :

- `tv_tuner_busy` (503) ;
- `tv_stream_failed` (502) ;
- `tv_unavailable` (503) ;
- `tv_guide_unavailable` (502) ;
- `freebox_unreachable` (502) ;
- `freebox_not_paired` (409) ;
- `freebox_pairing_pending` (409) ;
- `freebox_pairing_denied` (403) ;
- `freebox_apps_denied` (403) ;
- `freebox_insufficient_rights` (403) ;
- `freebox_token_unreadable` (409).

## Conséquences

- Avec une Freebox, les chaînes Free arrivent en un appairage, sans abonnement tiers. Le guide reste à fournir (source XMLTV gratuite au choix de l'admin).
- Le serveur doit être sur le réseau local de la box : le multiposte n'est pas accessible depuis Internet. Les spectateurs, eux, peuvent être à distance, car ProtoFlix relaie le flux.
- La qualité dépend de la ligne et du multiposte. Chaque chaîne de la box regardée occupe un encodage vidéo : sans encodeur matériel, c'est un vrai coût processeur.

**Points ouverts :**

- lecture web des enregistrements de la box (aujourd'hui relayés bruts en MPEG-TS, lisibles par VLC ou une app native) ;
- objet job Windows pour tuer FFmpeg si le serveur plante ;
- classification d'âge des chaînes ;
- migration des rafraîchissements vers la file de jobs durable (lot 1e) ;
- événements SSE pour l'appairage, à la place du sondage côté interface.
