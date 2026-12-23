# Module YouTube Music : prototype en Go

27 novembre 2026. L'étude qui a mené au module `server/modules/ytmusic` (ADR 0049) : ce que le prototype a montré, ses mesures et son code (`prototype/`, module Go à part, hors du build et de la CI du serveur). Le module en reprend le code ; les mesures du module lui-même sont à la fin, dans « Le module ».

> Le prototype reste tel qu'aux essais : pour un essai nouveau, partir du module.

Pour le construire, poser à côté de `yt.go` les scripts du solveur de `yt-dlp-ejs` 0.8.0 (`lib.min.js`, `core.min.js`, paquet PyPI `yt-dlp-ejs`, dossier `yt_dlp_ejs/yt/solver/`) : ils sont embarqués avec `go:embed`.

```
ytm search songs|albums <recherche>
ytm album <MPREb_…> <dossier> [nombre de titres]
ytm playlist <PL…|OLAK5uy_…> [nombre de titres]
ytm account                   (avec YTM_COOKIES : la session est-elle celle d'un compte ?)
ytm formats <videoId>         (formats audio proposés, choisi, attente de publicité, lecture)
ytm tvlogin                   (connexion par code : google.com/device ; jeton dans YTM_CACHE/oauth.json)
ytm tvrefresh                 (renouvelle le jeton)
ytm solve                     (chronomètre le solveur, cache vidé)
```

Variables : `YTM_CACHE` (dossier du lecteur préparé), `YTM_VARIANT` (variante du lecteur), `YTM_DUMP` (garde les réponses de l'API), `YTM_COOKIES` (fichier `cookies.txt` d'une session YouTube connectée), `YTM_OAUTH` (utilise le jeton de `ytm tvlogin`).

## Décisions prises

- **Ajout à la bibliothèque**, pas d'écoute à la demande : le module récupère les titres choisis, et le service de téléchargements les range dans la bibliothèque musicale (`Artiste/Album/`, ADR 0036 §3 bis). Ils se lisent ensuite sur chaque client, hors ligne et sans coupure.
- **Dépôt officiel**, en connaissant le risque de retrait : récupérer les flux hors des applications de YouTube est contraire à ses conditions.
- **En Go, sans yt-dlp ni Python** : un programme statique, comme les autres modules, avec les scripts du solveur de yt-dlp (`yt-dlp-ejs` 0.8.0 : `lib.min.js` 151 561 octets, `core.min.js` 6 945 octets ; Unlicense, MIT et ISC).
- **Moteur JavaScript : QuickJS de `modernc.org/quickjs`** (QuickJS traduit en Go, sans cgo), plutôt que goja : quatre à six fois moins de mémoire, et il tient dans la limite des modules (voir « Moteur JavaScript »). Le prototype de `prototype/` s'en sert depuis le 27 novembre, 22 h.

## Pourquoi pas yt-dlp tel quel

Le confinement des modules ne laisse lire que `bin/` et le dossier de données. Le yt-dlp autonome (PyInstaller, 39,3 Mo pour linux x86_64 en 2026.11.23) et Deno sont liés dynamiquement à la glibc : ils ne démarrent pas sans `/lib`. Il aurait fallu un Python statique, yt-dlp en zipapp et QuickJS-NG, soit trois composants tiers à suivre.

## Ce que fait le prototype

### Un titre

1. `GET https://www.youtube.com/watch?v=<id>`, avec les cookies `PREF=hl=en&tz=UTC` et `SOCS=CAI` : identifiant du lecteur (`"jsUrl":"/s/player/<id>/`) et `VISITOR_DATA`. Une fois par session.
2. Le lecteur, d'où `signatureTimestamp` (5 chiffres). Variante téléphone, `player-plasma-ias-phone-en_US.vflset/base.js` (1,84 Mo), plutôt que la variante TV de yt-dlp (2,56 Mo) : mêmes réponses, 20 % de mémoire en moins (voir « Mémoire »).
3. `POST /youtubei/v1/player?prettyPrint=false` en client **`tv_samsung`** : `TVHTML5` 5.20260707, Samsung UKS9800, Tizen 2.4.0, son `User-Agent` ; en-têtes `X-YouTube-Client-Name: 7`, `X-YouTube-Client-Version`, `Origin`, `X-Goog-Visitor-Id`.
4. Le meilleur Opus (`audio/webm`), sinon l'AAC. Les adresses arrivent chiffrées (`signatureCipher`) : `s` et le paramètre `n` passent par le solveur sous QuickJS (goja dans les premiers essais), comme yt-dlp le fait sous Node (`jsc({type:"player"|"preprocessed", …})`). Le lecteur préparé est gardé dans `YTM_CACHE`, une fois par version.
5. **Attendre la fin des publicités d'avant le titre**, sinon l'audio répond `403` : `adPlacements` de genre `AD_PLACEMENT_KIND_START`, jusqu'à `skipOffsetMilliseconds` si elle est passable, sinon toute sa durée (`length_seconds` dans `playerVars`), comme le calcule yt-dlp. Puis un seul nouvel essai après 5 s si l'audio répond quand même `403`. Sans doute inutile avec un compte Premium : à vérifier.
6. L'audio par tranches de 4 Mio (`&range=a-b`), sous la limite de 8 Mio de `net.fetch`. Chaque requête a 20 s ; une connexion HTTP/2 muette est sondée puis abandonnée (`HTTP2Config`, `SendPingTimeout` et `PingTimeout` de 10 s), et une requête à l'API qui échoue est refaite une fois sur une connexion neuve.
7. **WebM vers Ogg Opus**, sans décoder : les paquets Opus sont recopiés, avec `OpusHead` (le `CodecPrivate`), un `OpusTags` qui porte les étiquettes, les positions calculées depuis l'en-tête de chaque paquet (RFC 6716 §3.1) et la fin coupée selon `DiscardPadding`. `ogg.go`, 341 lignes, sans dépendance.

### Albums, playlists, recherche

Client `WEB_REMIX` 1.20260707.12.00 sur `music.youtube.com`, sans compte :

- **Album** (`browse`, `MPREb_…`) : titre, artiste (`straplineTextOne`), genre de sortie et année (`subtitle`), pochette (demandée en 1200 px), pistes avec numéro, titre, durée et `videoId`.
- **Playlist** (`browse`, `VL` + identifiant) : titre de la playlist, puis titre, artiste, album et durée de chaque piste, page après page (`continuationItemRenderer` en fin de liste, puis `browse` avec `continuation`, réponse dans `continuationItems`). Seul le rayon de la playlist (`musicPlaylistShelfRenderer`) est lu : la page propose aussi d'autres titres. Une piste en double n'est gardée qu'une fois.
- **Recherche** (`search`, avec le filtre de YouTube Music) : titres ou albums.

Le dossier rendu : `Artiste/Album/NN - Titre.opus` et `cover.jpg`. Étiquettes : `TITLE`, `ARTIST`, `ALBUM`, `ALBUMARTIST`, `TRACKNUMBER`, `DATE`.

### Ce qui ne marche plus

Le client `tv` seul (`TVHTML5` 7.x, contexte de la page `/tv`) répond « The page needs to be reloaded », chez yt-dlp comme dans le prototype : yt-dlp 2026.11.23 réussit grâce à `tv_samsung`. Sans moteur JavaScript, aucun client ne donne plus l'audio (`android_vr` exige un jeton PO, `tv` échoue).

## Mesures

### PC de développement

Windows 11, Ryzen 7 5700G, Go 1.27.0, fibre, 27 novembre 2026. Titres `dQw4w9WgXcQ` et `4NRXx6U8ABQ` ; album `MPREb_dcYZhAh5urI` (Rick Astley, « Whenever You Need Somebody », 1987, 10 titres).

| Étape | Mesure |
| --- | --- |
| Solveur sous Node 22.23.2, lecteur TV complet | 0,67 s |
| Solveur sous goja, lecteur TV complet (une fois par version) | 11,7 à 12,1 s |
| Solveur sous goja, lecteur téléphone complet | 8,4 s |
| Solveur sous goja, lecteur TV en ES6 complet | 10,4 s |
| Solveur sous goja, lecteur préparé en cache | 0,34 à 0,41 s (TV) ; 0,53 s (téléphone) |
| Page, lecteur et réponse de l'API | 1,1 à 1,8 s pour le premier titre ; 0,5 à 1,4 s ensuite |
| Audio, 3,4 à 4,3 Mo | 0,17 à 0,23 s |
| Recherche d'albums ou de titres (20 résultats) | 0,47 à 0,53 s |
| Album lu (10 pistes) | 0,33 à 0,63 s |
| Playlist lue (50 pistes) | 0,33 s |
| Pochette 1200 px | 166 492 octets |
| Album entier, 10 titres, 35,9 Mo | 1 min 10 s, 10 sur 10, presque tout en attente des publicités (5 ou 6 s par titre) |
| Même album, attente calculée sur `skipOffsetMilliseconds` seul | 6 sur 10 : les 4 autres avaient une publicité non passable de 6 s (`403`) |
| Fichier WebM obtenu | identique octet pour octet à celui de yt-dlp |
| Ogg Opus produit, son décodé (`ffmpeg -f s16le`, MD5) | identique au WebM de yt-dlp. Avant l'arrondi de `DiscardPadding`, un échantillon de trop à la fin |
| Décodage des 10 fichiers Ogg (`ffmpeg -v error … -f null`) | aucune erreur |
| Programme du prototype, linux/arm64, `-s -w` | 14,4 Mo |

Le vrai code du serveur (`ffprobe.Prober.Probe`, puis `planMusic`, dans un test jetable retiré ensuite) lit les 10 fichiers avec `album`, `album_artist`, `artist`, `date`, `title` et `track`, et les relie à l'album `a:rick astley|whenever you need somebody`, source `provider:tags`, état `linked`.

### Pixel 6 et confinement

Pixel 6 (`pixel6`, noyau 7.0.6-1-gs101, 8 cœurs, 7,6 Go), 27 novembre 2026 vers 21 h 20, `nice -n 19`, sous `nobody`, pendant qu'une lecture était en cours sur protoflix-test. Programme et données dans `/opt/ytm-essai`, hors des unités de protoflix-test.

| Étape | Mesure |
| --- | --- |
| Solveur, lecteur TV complet | 23,8 s (deux fois) |
| Solveur, lecteur téléphone complet | 17,1 s (GOGC=100), 20,0 s (GOGC=50), 17,1 à 23,5 s selon les essais |
| Solveur, lecteur préparé en cache | 0,67 à 0,72 s (`solve`) ; 0,58 à 1,2 s pendant un album |
| Mémoire, lecteur TV complet | 1 344 840 Ko occupés au plus (VmHWM) |
| Mémoire, lecteur téléphone complet | VmData 1 018 Mio et 959 Mio occupés (GOGC=100) ; 885 Mio et 828 Mio (GOGC=50) |
| Mémoire, 4 titres avec le lecteur en cache | VmData 227 Mio, 169 Mio occupés |
| 4 titres d'affilée avec cache, 13,7 Mo | 26,3 s |

Sous `protoflix module-exec` (filtre seccomp des modules, `--net` comme `network_raw`, fichiers réseau en lecture seule) :

| Essai | Résultat |
| --- | --- |
| `--mem 1024` (la limite des modules), lecteur TV ou téléphone, GOGC 100 ou 50, GOMEMLIMIT 600 ou 700 Mio, GOMAXPROCS 2 | `fatal error: runtime: out of memory` pendant la préparation, chaque fois |
| `--mem 0`, `--mem 1536`, `--mem 2048`, lecteur téléphone | préparation réussie, 23,1 à 23,5 s |
| `--mem 1536`, album de 2 titres | premier titre écrit (3 391 366 octets) et pochette ; le second échoue (`cannot allocate memory`) : la mémoire virtuelle prise par la préparation n'est pas rendue |
| Écrire dans `bin/` | refusé, mais par les droits Unix seulement |

**Le noyau du Pixel n'a pas Landlock** (« this kernel was built without Landlock ») : ces essais ne prouvent rien du confinement des fichiers. zetta (Debian 13, noyau 6.12, Landlock actif) ne répondait pas ce soir-là.

Le lecteur de YouTube a changé pendant les essais (`b485e332`, puis `9244921b`) : la réponse à `n` change avec lui, c'est attendu.

### Mémoire : ce qu'il en ressort

Le tas vivant de Go pendant la préparation est de 596 Mo pour le lecteur TV, 620 Mo pour sa variante ES6 et 490 Mo pour le lecteur téléphone (`GODEBUG=gctrace=1`, PC). C'est l'arbre syntaxique du lecteur, construit par meriyah en objets goja. Une fois préparé, le reste tient dans moins de 230 Mio.

Les pistes envisagées étaient : préparer dans un processus à part avec une limite relevée à 1 536 Mio, un moteur plus léger, ou ne donner au solveur que la partie utile du lecteur. Le moteur plus léger a réglé la question (section suivante).

## Moteur JavaScript

27 novembre 2026, vers 22 h. Banc `qjstest` : le même solveur, le même lecteur (`b485e332`), les mêmes défis (`n` et une `s` de 100 caractères), sous trois moteurs. Les réponses sont identiques partout, et le lecteur préparé par QuickJS est identique octet pour octet à celui de goja (2 586 124 octets pour la variante téléphone).

- **goja** : `github.com/dop251/goja`, interpréteur JavaScript écrit en Go.
- **QuickJS-NG sous wazero** : `github.com/fastschema/qjs` v0.0.6, un `qjs.wasm` de 1 038 767 octets exécuté par `tetratelabs/wazero` v1.9.0.
- **QuickJS de modernc** : `modernc.org/quickjs` v0.27.0, QuickJS traduit en Go par ccgo, sans cgo.

### PC de développement, lecteur téléphone

| Moteur | Préparation | Note |
| --- | --- | --- |
| goja | 8,8 s | 912 Mio demandés par Go au système |
| QuickJS-NG sous wazero | 1 min 14 s | écarté : huit fois plus lent |
| QuickJS de modernc | 8,6 s | sa mémoire est hors du tas de Go : mesurée sur le Pixel |

### Pixel 6

`nice -n 19`, sous `nobody`. Mémoire relevée dans `/proc/<pid>/status` toutes les 0,2 s.

| Moteur, lecteur | Préparation | Mémoire au plus haut |
| --- | --- | --- |
| goja, téléphone, hors confinement | 17,0 s | VmData 971 Mio, 903 Mio occupés |
| QuickJS de modernc, téléphone, hors confinement | 15,1 s | VmData 232 Mio, 151 Mio occupés |
| QuickJS de modernc, téléphone, `module-exec --mem 1024`, `512` puis `256` | 15,0 à 15,2 s | passe aux trois limites |
| QuickJS de modernc, téléphone en cache, mêmes limites | 0,85 à 0,91 s | passe aux trois limites |
| QuickJS de modernc, TV, `--mem 256` | échec (`cannot allocate memory`) | |
| QuickJS de modernc, TV, `--mem 384` puis `512` | 20,8 s, 21,4 s | passe |

### Poids et dépendances

- Un programme qui ne contient que QuickJS de modernc fait 5 046 432 octets (linux/arm64, `-s -w`). Il se construit aussi pour linux/amd64.
- Modules liés : `modernc.org/quickjs` v0.27.0 et `modernc.org/libquickjs` v0.14.0, puis `modernc.org/libc` v1.79.0, `memory` v1.12.1, `mathutil` v1.7.1, `golang.org/x/sys` v0.49.0, `dustin/go-humanize` v1.1.0, `google/uuid` v1.6.0 et `remyoudompheng/bigfft`. **Tous ceux après les deux premiers sont déjà dans le `go.mod` du serveur, aux mêmes versions**, par `modernc.org/sqlite`. Seuls `quickjs` et `libquickjs` sont nouveaux, du même auteur que le SQLite du serveur.
- goja, lui, tirait `dlclark/regexp2`, `go-sourcemap/sourcemap`, `google/pprof` et `golang.org/x/text`, aucun dans le serveur.

### Le prototype sous QuickJS

27 novembre 2026, 22 h 05 à 22 h 20. Programme linux/arm64 : 9 371 808 octets, contre 14,4 Mo sous goja.

| Essai | Résultat |
| --- | --- |
| PC, `solve` | 9,3 s, puis 0,44 s en cache |
| PC, 3 titres | 3 sur 3 en 24,0 s ; décodage sans erreur ; son du titre 1 identique à l'original (MD5 `fd49d11d…`) |
| Pixel, `module-exec --net --mem 1024`, album de 10 titres, lecteur à préparer | 10 sur 10, 35 885 706 octets en 1 min 14 s ; préparation 15,4 s, puis 0,92 à 1,18 s par titre ; VmData 252 Mio, 154 Mio occupés |
| Même essai, lecteur en cache | 8 sur 10 en 2 min 57 s : les titres 9 et 10 n'ont pas eu de réponse de l'API en 60 s (`Client.Timeout exceeded while awaiting headers`) ; VmData 168 Mio, 92 Mio occupés |
| Juste après, réseau du Pixel | `youtube.com` en 0,36 s, `google.com` en 0,23 s, ping 1.1.1.1 à 21,8 ms ; un titre depuis le PC passe en 7,1 s |
| Avec les sondes HTTP/2, 20 s par requête et un nouvel essai | 10 sur 10 en 1 min 04 s, aucun nouvel essai déclenché ; VmData 168 Mio, 91 Mio occupés |

La panne des titres 9 et 10 ne s'est pas reproduite : rien ne prouve encore qu'elle venait d'une connexion HTTP/2 restée bloquée, ni que la correction la règle. Ce soupçon vient de ce que les deux derniers titres ont échoué d'affilée, sur la même connexion, alors que le réseau et YouTube répondaient.

Le lecteur servi par YouTube change d'une session à l'autre (`b485e332`, `9244921b`) : la préparation revient alors, même quand un autre lecteur est déjà en cache.

### Conclusion

QuickJS de modernc, avec le lecteur téléphone : il tient sous confinement dans le quart de la limite des modules (256 Mio, contre 1 024), sans processus à part ni limite relevée, à peine plus vite que goja. Le lecteur TV de yt-dlp passe aussi à partir de 384 Mio, si la variante téléphone cessait de marcher.

## Derniers essais

27 novembre 2026, 22 h 30 à 23 h.

### Landlock

Noyau 6.18.33.2-microsoft-standard-WSL2 de Docker Desktop, conteneur `protoflix-try-debian-13`, `--cpus 2 --memory 2g` ; serveur construit depuis l'arbre de travail (linux/amd64, `module-exec`), sonde et prototype dans `/opt/mod/bin`, données dans `/opt/mod/data`. Le Pixel (modules de sécurité `capability,yama,bpf`) et zetta (injoignable) n'ont pas servi.

| Ce que tente la sonde | Hors confinement (`nobody`) | Sous `module-exec` (`nobody`, puis root) |
| --- | --- | --- |
| Lire `/etc/passwd` | permis | refusé |
| Lire, écrire `/opt/outside` | permis | refusé |
| Écrire dans `bin/` | refusé (droits Unix) | refusé, même en root |
| Écrire dans `/tmp` | permis | refusé |
| Écrire et relire dans le dossier de données | permis | permis |
| Lancer `/bin/sh` | permis | refusé |
| Exécuter un fichier du dossier de données | permis | refusé |
| Lire les certificats (`--ro`) | permis | permis |
| Écrire `/etc/resolv.conf` | refusé | refusé |

Aucun avertissement `no_confinement` : Landlock était actif. Dans le même confinement (`--net --mem 1024`, `nobody`), 3 titres de l'album sur 3 en 39,3 s, préparation du lecteur 21,3 s, puis 0,76 à 1,3 s par titre ; fichiers écrits dans `data/biblio/Rick Astley/Whenever You Need Somebody/`.

### Playlists

| Playlist | Résultat |
| --- | --- |
| `PLRBp0Fe2GpgmgoscNFLxNyBVSFVdYmFkq` (« NCS : All Releases », 1 056 pistes annoncées) | 1 053 pistes en 4,2 s, 11 pages ; 150 premières pistes en 0,84 s |
| `OLAK5uy_l1m0thk3g31NmIIz_vMIbWtyv7eZixlH0` (playlist d'un album, 50 pistes) | 50 pistes en 0,36 s ; titre vide : pour un album, lire sa page `MPREb_…` |

Les vidéos mises en ligne par des chaînes, qui ne sont pas des titres de YouTube Music, n'ont pas d'album, et leur titre est celui de la vidéo (« SELECTA - let it go | Trance | NCS - Copyright Free Music », artiste « NoCopyrightSounds »). Le serveur demanderait sans doute leur album (`needs_album`) : non essayé.

### Compte

`account.go` lit un `cookies.txt` (format Netscape, cookies de `youtube.com` seulement) et signe chaque appel à l'API comme les pages de YouTube : `Authorization: SAPISIDHASH <t>_<sha1(t SAPISID origine)>`, avec `SAPISID1PHASH` et `SAPISID3PHASH` quand ces cookies existent, `X-Origin` et `X-Goog-AuthUser: 0`. Le client `tv_samsung` est l'un de ceux que yt-dlp 2026.11.23 emploie pour un compte Premium (`_DEFAULT_PREMIUM_CLIENTS`).

Sans compte : `ytm account` répond « connecté à un compte : false » ; `ytm formats dQw4w9WgXcQ` propose les formats 140 (AAC 130 kb/s), 249, 250 et 251 (Opus 136 kb/s), choisit le 251, attend 6 s de publicité et lit 3 433 755 octets sur 3 433 755. Un fichier sans `SAPISID` est refusé avant tout appel.

Avec le compte Premium par cookies : pas essayé, remplacé par la connexion par code (ci-dessous), bien plus simple pour l'utilisateur.

### Connexion par code, comme une TV

27 novembre 2026, vers 23 h 30, PC de développement, compte Premium du propriétaire. Le parcours « appareil » d'OAuth de Google (RFC 8628), avec l'identifiant de l'application YouTube pour TV que yt-dlp 2024.10.22 employait (`861556708454-d6dlm3lh…`), portée `http://gdata.youtube.com https://www.googleapis.com/auth/youtube-paid-content`. `tvlogin.go`, 135 lignes, sans dépendance.

1. `POST https://oauth2.googleapis.com/device/code` : Google rend un code (`XXX-XXX-XXXX`), à saisir sur `https://www.google.com/device`, valable 1 800 s. Aucun compte n'est nécessaire pour l'obtenir.
2. `POST https://oauth2.googleapis.com/token` toutes les 5 s (`grant_type` `urn:ietf:params:oauth:grant-type:device_code`, paramètre `device_code`) jusqu'à la saisie. Un premier essai envoyait `code` : `400 invalid_request`.
3. Jeton obtenu, portée `https://www.googleapis.com/auth/youtube-paid-content https://www.googleapis.com/auth/youtube`, avec un jeton de renouvellement. Il est écrit dans `oauth.json` (0600) et n'est jamais affiché.
4. Chaque appel du client `tv_samsung` porte `Authorization: Bearer …`. Le client `WEB_REMIX` le refuse (`400` sur `browse` et `account/account_menu`) : albums, playlists et recherches restent lus sans compte.

yt-dlp 2026.11.23 dit « Login with OAuth is no longer supported » (`_base.py`), et plusieurs sources disent que YouTube a bloqué ce parcours fin 2024. Ce soir-là, avec ce client, il marchait.

| Essai | Sans compte | Avec la connexion par code |
| --- | --- | --- |
| `formats dQw4w9WgXcQ` | 140, 249, 250, 251 ; choisi 251 (Opus 136 kb/s) ; publicité 6 s | 140, **141 (AAC 258 kb/s)**, 249, 250, 251, **774 (Opus 270 kb/s)** ; choisi 774 ; aucune publicité |
| Audio lu | 3 433 755 octets | 6 852 699 octets |
| 4 titres de l'album | environ 24 s (attentes de 5 à 6 s) | **6,2 s**, 27 423 725 octets, format 774 pour les 4 (270 à 415 kb/s annoncés) |
| Fichiers Ogg | — | décodage sans erreur, étiquettes lues, Opus 48 kHz stéréo, 256 611 b/s en moyenne pour le titre 1 |
| `tvrefresh` | — | nouveau jeton, valable 77 705 s ; le titre suivant (`4NRXx6U8ABQ`) toujours en 774, 8 150 493 octets, sans publicité |

Le jeton et les titres téléchargés ont été effacés après l'essai. L'autorisation reste sur le compte Google jusqu'à sa révocation (myaccount.google.com/permissions).

Ce qu'il en ressort pour le module :

- **Réglage « Se connecter » sans fichier à fournir** : la page du module affiche un code et l'adresse google.com/device, l'administrateur le saisit depuis son téléphone, le module garde le jeton de renouvellement dans son dossier de données. Les cookies ne seraient plus qu'un recours.
- **Le compte reste facultatif** : sans lui, 128 kb/s et 5 à 6 s d'attente par titre.
- **Risques** : le module se présente avec l'identifiant de l'application YouTube pour TV, qui n'est pas le sien ; Google peut le refuser du jour au lendemain, comme il l'aurait déjà fait fin 2024 pour yt-dlp. Le jeton donne accès au compte YouTube (gestion de la chaîne, abonnements) : à garder comme un secret, et à effacer avec la purge du module.
- **Pas encore lu avec ce jeton** : titres aimés et playlists privées, qui passent par `WEB_REMIX`. Il faudrait les demander au client TV (`browse` en `TVHTML5`), ou garder les cookies pour eux.

## Pas encore testé

- Les titres aimés et les playlists privées d'un compte, avec la connexion par code.
- La tenue de la connexion par code dans le temps : jeton de renouvellement après des jours, refus éventuel de Google.
- Les étiquettes d'un titre hors album (une playlist ou une recherche) : l'album et le numéro viennent alors de la piste.
- Plusieurs titres en parallèle pour recouvrir l'attente des publicités, et ce que YouTube en pense (limitation, blocage de l'adresse).
- La chaîne complète du serveur : un téléchargement confié au module jusqu'au rangement dans la bibliothèque.

## Reste à faire

- **Connexions bloquées.** Revoir l'échec des titres 9 et 10 s'il revient : les sondes HTTP/2 et le nouvel essai n'ont pas encore servi.
- **Capacité réseau.** Les adresses audio changent (`rrN---sn-….googlevideo.com`) : soit `network_raw`, soit une capacité nouvelle pour un suffixe d'hôte, par exemple `*.googlevideo.com`, qui garderait les contrôles de `net.fetch`.
- **Point d'extension.** Un lien music.youtube.com donné aux téléchargements part vers le module, comme un magnet vers BitTorrent (`fetch.add`, `fetch.status`, `fetch.stop`, fichiers rendus dans le dossier de données).
- **Entretien.** Chaque correction YouTube de yt-dlp se reporte à la main ; les scripts du solveur se recopient tels quels. Les versions de clients (`5.20260707`, `1.20260707.12.00`) et la liste des clients qui marchent changent : elles sont rassemblées en tête de `yt.go`. Voir « Suivre yt-dlp » plus bas.
- **Page « YouTube Music ».** Recherche, titres aimés et playlists, avec un bouton « Ajouter », qui demande que le module puisse créer un téléchargement.

## Suivre yt-dlp

Ajouté le 2026-12-10. `server/modules/ytmusic/upstream.json` dit quelle version de yt-dlp et de yt-dlp-ejs le module suit. Depuis `server/modules/ytmusic`, `go run ./upstream` lit GitHub et PyPI (pages publiques, sans rien télécharger) et dit :

- si yt-dlp ou yt-dlp-ejs ont publié une version plus récente ;
- les commits de yt-dlp sous `yt_dlp/extractor/youtube` depuis la version suivie, avec une étoile sur ceux qui touchent ce que le module recopie (clients, lecteur, solveur, jetons) ;
- les versions des clients `tv_samsung` et `web_music` de la dernière version de yt-dlp, comparées à celles en tête de `yt.go`.

Code de sortie : 0 à jour, 1 à revoir, 2 si la vérification a échoué. `-json` donne le même rapport pour un script, et `GITHUB_TOKEN` lève la limite de 60 appels par heure. Après avoir reporté les corrections, mettre `upstream.json` à jour ; `reviewed_to` (date RFC 3339) note jusqu'où les commits postérieurs à la version suivie ont été lus, pour qu'ils ne reviennent plus.

À lancer chaque semaine, avec l'essai `YTM_SOLVE_LIVE` (`solver_glue_test.go`, sans compte, quelques Ko) ou l'essai complet `YTM_LIVE` (`live_test.go`), qui seuls disent si YouTube sert encore le son. Planifiée sur OVH depuis le 2026-12-10 (choix du propriétaire), à côté de la veille FFmpeg et sous son compte `protoflix-watch` : `deploy/systemd/protoflix-ytmusic-watch.{service,timer}` chaque lundi vers 6 h UTC, et `protoflix-ytmusic-watch-mail.service` envoie le rapport par courriel quand l'unité échoue (code 1 ou 2), à l'adresse de `/etc/protoflix-watch/mail.env`. Le programme est construit ici (`GOOS=linux GOARCH=amd64 go build ./upstream`) et copié en `/srv/protoflix-watch/bin/ytmusic-upstream` ; `upstream.json` et `yt.go` sont copiés dans `/srv/protoflix-watch/protoflix/server/modules/ytmusic`, avec `upstream/watch-run.sh` et `watch-mail.sh`. **Après chaque publication du module, recopier `upstream.json` et `yt.go`**, sinon la veille redit ce qui est déjà reporté. Premier passage le 2026-12-10 : « Rien à revoir ».

### Premier relevé, 2026-12-10

yt-dlp 2026.12.06 et yt-dlp-ejs 0.9.0 sont sortis depuis 2026.11.23. Les versions des clients n'ont pas bougé. Ce qui compte pour le module, d'après les diffs :

- **Lecteurs à STS de 8 chiffres** (« Rework player JS handling », #18135). YouTube sert des variantes `tcl` du lecteur (`player-plasma-ias-phone-tcl-en_US.vflset/base.js`, …) dont le `signatureTimestamp` a 8 chiffres. `reSTS` dans `yt.go` n'en lit que 5 : avec un tel lecteur, le module ne trouverait pas le STS. yt-dlp garde `tv` par défaut pour les STS de 5 chiffres et `tcl` pour ceux de 8.
- **Solveur 0.9.0** (#18193) : `yt.solver.core.js` change beaucoup (+576 −204). À recopier depuis le paquet `yt-dlp-ejs` 0.9.0, sans doute nécessaire pour les lecteurs `tcl`.
- **Clients par défaut** (#18187) : avec un compte et avec Premium, yt-dlp passe de `tv_samsung` à `tv_downgraded` et `web`. Sans compte, `tv_samsung` reste. Le module se connecte avec `tv_samsung` : à vérifier avec le compte Premium du propriétaire.

### Reporté le 2026-12-10 (module 1.0.10)

- **Solveur 0.9.0** recopié depuis le paquet PyPI `yt-dlp-ejs` 0.9.0 (empreinte SHA-256 du paquet vérifiée contre PyPI). Depuis 0.9.0, le cœur demande ses bibliothèques par `require` et son point d'entrée est `jsc.default` : `yt.go` ajoute le même petit `require` que yt-dlp. Le nom du lecteur préparé en cache porte la version du solveur, pour qu'une préparation de 0.8.0 ne soit pas relue.
- **STS de 5 à 8 chiffres** dans `reSTS`. Le module lit toujours la variante `phone`, qui reste à 5 chiffres (20794 ce jour-là) ; il ne casse donc plus si YouTube la passe à 8.
- **Clients avec compte** : pas changés. yt-dlp passe à `tv_downgraded` surtout pour éviter les jetons PO du client `web` ; le module, lui, se connecte par code TV et lit avec `tv_samsung`. À revoir seulement si les titres du compte se mettent à échouer.
- **Essais** : `TestSolverRuns` (hors ligne, le solveur se charge) et `TestSolverLive` (`YTM_SOLVE_LIVE=<id de vidéo>` : sans compte, résout les défis du lecteur du jour et lit les 4 premiers Ko du son). Le 2026-12-10 : lecteur `98ec7f09`, STS 20794, itag 251, résolu en 11,5 s, réponse 206. Non essayé avec le compte Premium (scellé sur le Pixel).

### Relevé du 2026-12-22 (yt-dlp 2026.12.12)

Rien à reporter, le module ne change pas. `yt-dlp-ejs` et les versions des clients sont les mêmes. Les trois commits :

- **#18223** : messages de débogage du lecteur, sans effet ici.
- **#18247** : choix de la variante du lecteur. Il corrige les variantes à STS de 8 chiffres (`tcl`), dont une exception pour le lecteur `75013312`. Le module lit la variante `phone`, à 5 chiffres.
- **#18251** : directs (HLS). Le module ne lit pas de direct.

`TestSolverLive`, sur le PC (i5-12450H, occupé à 100 % par d'autres travaux) : lecteur `e03ac44d`, STS 20802, itag 251, 136 kb/s, résolu en 29,5 s, son lu. Le temps n'est pas comparable aux 11,5 s du 2026-12-10. Non essayé avec le compte Premium.

## Idées de la V2 : étude du 2026-12-10

Ce que demande chaque idée de la feuille de route V2, d'après le code du module (`server/modules/ytmusic`) et du lecteur (`server/internal/musicplayer`). Rien n'est encore fait : toutes touchent le module, donc une publication sur le dépôt officiel, et plusieurs un essai réel contre YouTube. Les deux attendent l'accord du propriétaire.

| Idée | Ce qui existe | Ce qu'il faut | Effort |
| --- | --- | --- | --- |
| **Un Mix lu tel quel dans la radio** | La radio YouTube part de `next` avec `playlistId: RDAMVM<titre>` (`catalog.go`) et ne garde que les titres ; une playlist lancée est suivie de la radio. | Quand l'utilisateur lance lui-même un Mix (`RD…`), la file le prend pour contexte (`kind: playlist`), sans radio derrière puisque le Mix est déjà une radio, et le lit page après page par ses continuations. Côté serveur : reconnaître `RD…` dans `resolve.go` comme une liste infinie. | Petit |
| **Synchro d'une playlist suivie** | Les playlists du compte sont lues (`FEmusic_liked_playlists`, `ownedList`) ; un téléchargement de playlist existe. | Une tâche périodique qui relit une playlist suivie et télécharge les titres nouveaux dans la bibliothèque, avec une limite par jour. Demande une table des playlists suivies et une page pour les choisir. | Moyen |
| **Recherche YouTube dans la musique** | `search` du module (`catalog.go`) sert déjà l'onglet YouTube Music. | Montrer les résultats YouTube sous ceux de la bibliothèque dans la recherche de la musique, quand le module est actif et que le compte y a droit. Côté site seulement, sans publication du module. | Petit |
| **Repli sans Premium** | Sans compte, le module attend la fin des publicités (Opus 128 kb/s) ; avec Premium, rien à attendre. | Quand le compte du module perd Premium, le dire dans la gestion et repasser à l'attente des publicités au lieu d'échouer. À vérifier d'abord : ce que répond YouTube à un compte connecté sans Premium (sans doute comme sans compte). | Petit, avec un essai réel |
| **Capacité réseau `*.googlevideo.com`** | Fait le 2026-12-10 (module 1.0.12, voir plus bas). | — | — |
| **Mémoire de 490 à 620 Mo** | Fait le 2026-12-10, voir « Mémoire du module » : ce n'était pas le module au repos (17 Mio) mais plusieurs titres qui préparaient le même lecteur à la fois. | — | Fait |

yt-dlp 2026.12.06 et yt-dlp-ejs 0.9.0 sont reportés dans le module 1.0.10 (voir plus haut).

### Fait le 2026-12-10 (module 1.0.11, publié le 2026-12-10)

- **Recherche YouTube dans la musique** (site seul) : la page Musique a une recherche ; la bibliothèque d'abord (artistes, albums, titres, par `GET /music/search`), puis « Sur YouTube Music » quand le compte y a droit.
- **Un Mix lu tel quel** : `ytmusicwire.IsMix` reconnaît un Mix (`RD…`, sauf les listes éditoriales `RDCLAK…`). Le module ouvre un Mix comme une page (`next` avec `playlistId`, sa première fenêtre, nommée « Mix : <premier titre> » faute de titre chez YouTube) et donne sa suite après un titre (`RadioRequest.Mix`). La file le prend pour contexte (`context.mix`) et, en fin de file, le poursuit dans son ordre (« Suite de « … » ») au lieu de la radio ; la radio ne revient que si le Mix ne donne plus rien. Les tuiles de Mix de l'accueil (`watchPlaylistEndpoint`) deviennent des playlists `VLRD…`. Essai réel sans compte (`YTM_MIX_LIVE=dQw4w9WgXcQ`) : 49 titres, puis 49 après le dernier, dont 17 nouveaux.
- **Repli sans Premium** : le module attendait déjà les publicités pour tout compte (`adWait` lit la réponse du lecteur). Il compte maintenant les sons du compte connecté venus après des publicités ; à partir de deux de suite, la gestion dit que le compte n'a pas, ou plus, YouTube Premium. Non essayé avec un compte sans Premium.
- **Paroles de YouTube** : `ytmusic.lyrics` lit l'onglet « Lyrics » du lecteur (`MPLYt…`) ; route `GET /music/youtube/lyrics/{videoId}`, montrées par le panneau des paroles pour un titre de passage, avec leur fournisseur. Essai réel sans compte : 70 lignes, source Musixmatch, en 0,6 s. Non synchronisées : les paroles minutées de YouTube passent par un autre client, pas essayé.

### Sans `network_raw` (module 1.0.12, publié le 2026-12-10)

Le système de modules accepte des suffixes d'hôtes dans `network_hosts` (ADR 0024, « Suffixes d'hôtes »). Le module déclare `music.youtube.com`, `www.youtube.com`, `oauth2.googleapis.com`, `*.googlevideo.com`, `*.ytimg.com`, `*.googleusercontent.com` et `*.ggpht.com`, et n'a plus de socket : toutes ses requêtes passent par `net.fetch` (`protocol.FetchTransport`). `netguard.go` garde la vérification des noms comme seconde ligne et perd celle des adresses, que fait le serveur. Les essais réels (`YTM_*`) passent par les mêmes contrôles que sur un serveur (`servernet_test.go`).

| Essai | Résultat |
| --- | --- |
| PC, `YTM_LYRICS_LIVE` et `YTM_LIVE` (un titre), contrôles de `net.fetch` | 70 lignes en 0,4 s ; « Never Gonna Give You Up » en 20 s, 3 459 672 octets |
| Portable, Docker `debian:13-slim`, noyau 7.0 avec Landlock, `--cpus 2 --memory 3g`, serveur de l'arbre et module de développement | actif ; recherche 0,4 à 0,5 s ; paroles 0,2 s ; son de passage `fJ9rUzIMcZQ` (5 911 977 octets) en 8 s ; processus sous seccomp, un seul socket (le canal) |

Une mise à jour de 1.0.11 vers 1.0.12 ne redemande pas l'accord de l'administrateur : des hôtes nommés remplacent `network_raw`, c'est moins.

**Publié sur le dépôt officiel le 2026-12-10 vers 23 h 46, séquence 12** (index 1796942794), juste après le serveur 1.2.0 (v1.2.0 = 7a43b748, qui contient 042da941) ; la veille OVH a reçu `upstream.json` et `yt.go` de cette version. L'index en ligne donne `downloads.ytmusic` 1.0.12 (lu à 23 h 46). Sur le Pixel (paquet 1.2.0, sans Landlock), la mise à jour attend le clic de l'administrateur (Gestion > Modules > Vérifier, Mettre à jour) : à 23 h 47 il faisait encore tourner la 1.0.11 (`versions/11-…`). Reste à essayer après ce clic : un titre YouTube lu (itag 251 ou 774 dans le journal de `protoflix`).

**1.0.13, publiée le 2026-12-12, séquence 13** (index 1797068831) : même code que `main`, reconstruit avec Go 1.27.5 (failles de la bibliothèque standard corrigées depuis la 1.27.4). Essayée avant l'envoi sur un serveur 1.3.0 jetable, par mise à jour depuis la 1.0.12 du dépôt : un titre de 10 min 34 récupéré sans compte en 36 à 39 s sur Zetta (amd64) et en 27 s sur le Pixel 6 Pro (arm64). Le module RAR est passé en 1.2.1 (séquence 4) le même jour, pour la même raison.

Pourquoi après le serveur (choix du propriétaire, 2026-12-10) : un serveur 1.1.1 refuse le manifeste de la 1.0.12 (« bad host » sur `*.`), et l'index du dépôt ne garde que la dernière version d'un module : publiée seule, la 1.0.12 ferait disparaître YouTube Music du catalogue de ces serveurs (la 1.0.11 installée continuerait sans mise à jour). Elle s'est donc publiée une fois sortie une version du serveur qui contient 042da941.

### Mémoire du module (2026-12-10)

Le module ne garde pas QuickJS : chaque titre crée un moteur et le ferme (`solve`, `yt.go`). Ce qui coûte, c'est de préparer un nouveau lecteur YouTube, une fois par version du lecteur (soit quand YouTube en publie un, soit à la mise à jour du solveur, dont la version est dans le nom du cache). Mesures sur le Pixel 6, sous `nobody`, `nice -n 19`, `/proc/<pid>/status` relevé toutes les 0,2 s, lecteur `98ec7f09`, pendant que le propriétaire écoutait de la musique ; programme de test linux/arm64 (`TestSolverLive`, `TestSolverLiveParallel`, sans compte) :

| Essai | Temps | Mémoire au plus haut |
| --- | --- | --- |
| Module officiel 1.0.11 au repos, 8 min après son démarrage | — | VmRSS 17 Mio, VmHWM 32 Mio |
| Un titre, lecteur à préparer (deux fois) | 16,5 s, 16,6 s | VmHWM 159 Mio, VmData 242 et 246 Mio |
| Quatre titres demandés à la fois, lecteur à préparer, avant | 54 à 57,5 s chacun | VmHWM 561 Mio, VmData 667 Mio |
| Les mêmes quatre, après : un seul prépare, les autres attendent son cache (deux fois) | 16,6 et 17,1 s le premier, 17,9 à 18,4 s les autres | VmHWM 190 et 200 Mio, VmData 306 et 312 Mio |

Les 490 à 620 Mo vus pendant les essais venaient de là : la radio, une file ou un album demandent plusieurs titres en quelques secondes (quatre passages en 3 s sur le Pixel le 2026-12-10, 12 h 37), et chacun préparait le même lecteur de son côté. Depuis, `Client.preparing` ne laisse préparer qu'un titre à la fois ; les autres attendent (ou abandonnent avec leur contexte), relisent le cache, et rendent la place aussitôt s'il est là. La limite du module (`RLIMIT_DATA` de 1 024 Mio) n'était pas atteinte avec quatre titres, mais l'aurait été vers six ou sept. Dans le module 1.0.12 et après : publié avec lui.

Aussi dans la 1.0.12 (audit 8.4) : les SHA-256 des deux scripts du solveur sont notées (`solverpin.go`), et le module refuse de démarrer si l'un a changé. Ils sont identiques à ceux de yt-dlp 2026.12.06 (SHA3-512 de son `_info.py`, `TestSolverPinned`).

## Le module

27 novembre 2026, vers 23 h 50 à 0 h 30.

| Essai | Résultat |
| --- | --- |
| Tests du module (`go test`, PC) | Ogg (pages, sommes de contrôle, étiquettes, positions, pochette de 200 ko sur plusieurs pages), liens, noms de fichiers, attente des publicités, albums, playlists sur deux pages, titres, estimation : tout passe |
| Tests du serveur (`internal/downloads`, `app`, `modules`) | passent ; BitTorrent inchangé. `internal/archtest` échoue sur `internal/welcome`, déjà commité (c7b114b), sans lien avec ce module |
| Essai réel du moteur (`YTM_LIVE`, PC, sans compte), album `MPREb_dcYZhAh5urI` | 10 titres sur 10, 37 683 704 octets en 1 min 11 s ; ffprobe : étiquettes complètes, `COMMENT=YouTube <id>`, pochette 1200×1200 en `attached_pic` ; décodage sans erreur |
| Chaîne complète : serveur de l'arbre de travail et module de développement (`PROTOFLIX_MODULES_DEV_DIR`), Docker `protoflix-try-debian-13`, noyau WSL2 6.18 avec Landlock, `--cpus 2 --memory 3g`, sans ffprobe | lien d'album et lien `youtube.com/watch` collés par l'API : album en 70 s, rangé `Rick Astley/Whenever You Need Somebody/01 … 10 - ….opus` dans la bibliothèque ; vidéo en 6 s après lui. Sans ffprobe, le serveur a rangé la vidéo d'après son nom (`SELECTA/let it go _ Trance _ …`), pas d'après les étiquettes du module |
| Page du module par l'API du même serveur d'essai (`/api/v1/surfaces/downloads.ytmusic/account`, client `web`) | listée dans les surfaces ; acceptée par le schéma ; « Connecter un compte » fait apparaître le code et google.com/device, « Annuler » revient au départ. Premier jet : l'action attendait Google, 1,57 s sur les 2 s permises ; elle demande maintenant le code en arrière-plan et répond en 0,00 s, la page montrant « Demande d'un code à Google… » puis le code |

### Sur le Pixel, dans le vrai site, avec un compte Premium

28 novembre 2026, 3 h 55 à 4 h 15. Pixel 6 (`protoflix-test`), serveur HEAD 9545c8b avec ce travail, module de développement (`PROTOFLIX_MODULES_DEV_DIR`), site 731ba76 corrigé ; téléchargements sur le SSD, bibliothèque Musique sur le disque HIKSEMI.

| Essai | Résultat |
| --- | --- |
| Activation dans l'administration, page « YouTube Music » | listée dans le menu ; la page s'affiche. Le bouton « Connecter un compte » ne faisait rien : le site n'envoyait pas `?client=web` avec les actions (400), et plantait avant, en http sur l'adresse du réseau local, sur `crypto.randomUUID` (absent hors https et localhost). Corrigé dans `web/src/features/surfaces/surfaces.ts` ; le code s'affiche alors en 10 à 15 s (le temps de Google et du rafraîchissement de 5 s) |
| Connexion par code, faite par l'utilisateur | « Un compte YouTube est connecté » ; `account.json` (506 octets, 0600) dans le dossier de données du module |
| Clip `music.youtube.com/watch?v=dQw4w9WgXcQ` | module : 6,8 Mo en quelques secondes. Premier essai refusé par le serveur : `rename` entre le dossier du module et les téléchargements, sur deux disques (EXDEV), et l'échec affiché comme « aucun titre lisible ». Corrigé (`claim` recopie le fichier, et réessaie sur ses propres erreurs) ; relancé, rangé `Rick Astley/Never Gonna Give You Up/Never Gonna Give You Up.opus` : Opus 48 kHz stéréo, **256 kb/s** (format Premium), 3 min 33 s. YouTube Music ne rattache ce clip à aucun album : single sans pochette, ni numéro, ni année |
| Album `MPREb_dcYZhAh5urI` | 10 titres sur 10, 74 Mo, **environ 22 s** du lien collé au dossier rangé (contre 70 s sans compte, dans Docker) ; `Rick Astley/Whenever You Need Somebody/01 … 10` ; 265 à 271 kb/s, étiquettes complètes (titre, artiste, artiste de l'album, album, année 1987, numéro), pochette 1200×1200 en `attached_pic` ; les dix se décodent sans erreur (FFmpeg du Pixel) |

Publié sur le dépôt officiel le 2026-12-10 à 12 h 39 (séquence 11, signé par `official-modules.sh`), après un essai avec le compte Premium du propriétaire sur le Pixel : son de YouTube servi (206, 6,7 Mo à la première requête). `upstream.json` et `yt.go` recopiés pour la veille sur OVH le même jour.
