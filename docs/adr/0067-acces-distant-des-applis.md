# ADR 0067 — Accès distant des applis par le rendez-vous

- **Statut** : **Proposé** le 2026-12-11 (étude). Décidé par le propriétaire dans le plan V2 : « Accès distant des applis sans réglage de box », priorité haute. Relais : **pas de relais pour l'instant**, choix du propriétaire le 2026-12-11 (§4).
- **Date** : 2026-12-11
- **Précise** : ADR 0052 (rendez-vous et perçage), ADR 0050 (liens entre serveurs, pas de relais des médias), ADR 0066 (rotation de la clé), ADR 0022 (fonctions éteintes par défaut), audit V1 6.6 (clé épinglée par les applis).

## Contexte

Hors de la maison, la TV ou le téléphone n'atteint son serveur que si la box redirige un port, ou par une adresse publique (domaine, mandataire). Entre serveurs, l'ADR 0052 passe déjà les box sans réglage :

- un point de rendez-vous UDP (`pfmeet`, meet.protoflix.club:7845) ;
- un perçage en IPv6 puis en IPv4 ;
- QUIC sur le même socket, TLS mutuel aux clés épinglées, et HTTP/1.1 dans chaque flux.

Il s'agit de faire la même chose pour les applis.

## Décision proposée

### 1. Comment l'appli trouve son serveur : un jeton tiré du secret de l'appareil

L'appli a déjà un **secret d'appareil**, reçu à sa première connexion, scellé par le Keystore, et envoyé dans `X-Device-Secret`. Le serveur n'en garde que le SHA-256, `H`. Les deux côtés connaissent donc `H`, et lui seul sert :

- **graine** = `HMAC(H, "protoflix-app-meet-seed-v1")` ;
- **jeton de l'heure** = `HMAC(graine, "protoflix-meet-app-v1" ‖ heure)`, tronqué à 16 octets. Comme pour les liens, on annonce le jeton de l'heure et celui de l'heure d'avant ;
- **clé QUIC de l'appareil** = la clé Ed25519 dont la graine est `HMAC(H, "protoflix-app-quic-key-v1")`.

Le serveur annonce les jetons des appareils des applis (TV, téléphone) qui ont une session vivante et ont servi dans les 30 derniers jours. Il les annonce dans les mêmes paquets que ceux des liens, par paquets de 64 jetons, une annonce par seconde, comme aujourd'hui.

Pourquoi pas l'**empreinte déjà épinglée** : elle est publique (mDNS, `/server/info`). N'importe qui pourrait calculer le jeton et apprendre l'adresse du serveur, et le jeton suivrait le serveur d'une heure à l'autre.

Pourquoi pas un **code d'appareil lié au compte** : il faudrait le taper ou le scanner, et le garder à jour. Le secret d'appareil existe déjà, et il est déjà révocable appareil par appareil.

Un appareil retiré cesse d'être annoncé, et sa clé QUIC est refusée.

**pfmeet ne change pas.** Il apparie des jetons sans savoir s'ils viennent d'un serveur ou d'une appli. Les serveurs 1.2.0 et le pfmeet en ligne ne voient aucune différence, et rien n'est à redéployer sur OVH.

### 2. Par où elle passe : QUIC percé, puis HTTP/1.1 dans chaque flux

C'est le chemin de l'ADR 0052, avec un autre ALPN.

- **Le perçage.** L'appli s'annonce à pfmeet par son propre socket UDP, en IPv4 et en IPv6, avec témoin et nonce comme un serveur. Elle reçoit la présentation, envoie ses sondes, puis **ouvre toujours** la connexion QUIC elle-même, en IPv6 d'abord.
- **TLS 1.3 mutuel, ALPN `protoflix-app/1`, sur le même socket UDP que les liens.**
  - Le serveur présente le certificat de sa clé d'installation. L'appli exige la clé qu'elle a épinglée (`ServerPin`), et rien d'autre.
  - L'appli présente le certificat de sa clé d'appareil (§1). Le serveur n'accepte que les clés des appareils qu'il annonce.
  - Pas de nouvelle donnée à garder, ni d'un côté ni de l'autre.
- **Côté serveur**, chaque flux porte une connexion HTTP/1.1, servie par le **gestionnaire de l'API**, le même que celui du port principal, et non par celui des serveurs liés.
  - L'adresse du client est l'adresse publique vue par QUIC : la requête compte comme venant de dehors (`NetworkRemote`), avec les règles de l'accès distant.
  - Le transport compte comme chiffré (`isHTTPS`) : QUIC, et une clé épinglée par l'appli.
  - Une connexion par appareil au plus (la nouvelle remplace l'ancienne) ; 64 flux, comme entre serveurs.
- **Côté appli**, une petite bibliothèque en Go : notre code (`server/internal/federation/away`), avec `x/net/quic`, déjà une dépendance du serveur.
  - Elle est compilée en `-buildmode=c-shared` pour arm64-v8a et armeabi-v7a, et appelée par JNI, sans gomobile.
  - Elle écoute sur `127.0.0.1`, sur un port tiré au sort. Chaque connexion TCP commence par 32 octets de secret, tirés au lancement : une autre appli du téléphone ne peut pas s'en servir. Elle est ensuite recopiée dans un nouveau flux QUIC.
  - Poids : quelques Mo par ABI, mesuré à la construction et noté ici.
  - Ni VPN Android (`VpnService`, une permission et une icône), ni tunnel IP.
- **Alternatives écartées** :
  - **Kwik**, QUIC en Java : LGPL, plus sa pile TLS, deux dépendances.
  - **Cronet** : il ne donne pas la main sur le socket, et on ne peut pas percer.
  - **QUIC écrit en Kotlin** : trop gros, et ce serait une deuxième implémentation à faire relire.
  - **Perçage TCP simultané** : il marche rarement à travers les box (ADR 0052).

### 3. Quand le chemin est choisi

Dans l'ordre, à chaque réseau :

1. **direct**, par l'adresse enregistrée : le réseau local, ou l'adresse publique d'une box ouverte. 1,5 s au plus pour une connexion TCP ;
2. sinon **le rendez-vous**, si le serveur l'a allumé et que l'appli a une clé épinglée.

`ServerGate` (téléphone) et `ServerGuard` (TV) vérifient déjà la clé à chaque nouveau réseau. Ils le refont alors par le chemin choisi.

### 4. Quand le perçage échoue : pas de relais (décidé le 2026-12-11)

**Ce qui passe.** Les opérateurs mobiles français donnent l'IPv6 en 4G et en 5G, et les box Free, Orange, SFR et Bouygues aussi. En IPv6, il n'y a pas de port à deviner : il suffit que le pare-feu de la box laisse revenir les sondes. C'est le cas courant. En IPv4, l'essai du 28 novembre est passé entre une box Free et un téléphone en 4G dont l'opérateur change de port à chaque destination.

**Ce qui ne passe pas.** Un serveur derrière un CGNAT en IPv4 seule (box 4G, certaines offres « IP partagée », Starlink) face à un téléphone en NAT symétrique. Ou une box dont le pare-feu IPv6 refuse même ce qui répond à une sonde. L'appli le dit alors (§6).

**Ce que coûterait un relais par OVH.** Toute la lecture passerait par OVH, en entrée et en sortie :

| Contenu | Débit | Par heure | Un film de 2 h |
|---|---|---|---|
| Musique (AAC 256 kbit/s) | 0,26 Mbit/s | 115 Mo | — |
| Film converti pour la 4G | 4 Mbit/s | 1,8 Go | 3,6 Go |
| Film 1080p sans conversion | 10 à 20 Mbit/s | 4,5 à 9 Go | 9 à 18 Go |

Le trafic d'un VPS OVH est sans quota, mais sa bande passante est bornée par l'offre : 100 Mbit/s à 1 Gbit/s, partagés avec le site, pfclub et les mises à jour. À 4 Mbit/s par film, 25 lectures en même temps remplissent 100 Mbit/s. Cent utilisateurs qui regardent un film relayé par semaine font environ 1,5 To par mois. C'est aussi un changement de nature : l'ADR 0050 refuse que le projet voie passer les médias, même chiffrés.

**Décision du propriétaire (2026-12-11)** : « Pas de relais pour l'instant », c'est le choix (a). (b) et (c) restent des suites possibles, à revoir après les mesures en 4G.

Les trois choix qui lui ont été proposés :

- **(a) Recommandé : pas de relais.** On compte, pendant les essais, combien de cas réels échouent. La ligne à l'écran conseille alors un port ouvert ou un VPN.
- **(b) Relais pour la musique seule** : 320 kbit/s au plus par serveur, 5 Go par mois et par serveur, éteint par défaut.
- **(c) Relais complet** : 4 Mbit/s par lecture, 2 lectures et 30 Go par mois et par serveur, éteint par défaut.

(b) et (c) demandent un nouveau rôle dans pfmeet. Ce seraient de nouveaux types de paquets, que les serveurs 1.2.0 ignorent : c'est compatible.

### 5. Comment ExoPlayer et Media3 lisent le HLS par ce chemin

Rien ne change pour eux.

- Les deux applis lisent par `OkHttpDataSource` sur leur client OkHttp unique (`Media3Player`).
- Ce client reçoit une `SocketFactory` : quand le chemin est le rendez-vous, une connexion vers l'origine du serveur enregistré part vers la bibliothèque locale, qui la recopie dans un flux QUIC. Les autres origines vont où elles vont.
- Le `Dns` du client ne bloque pas sur un nom du réseau local quand on est dehors.
- Les adresses restent celles du serveur enregistré (par exemple `http://192.168.1.20:8096/...`). Listes de lecture, jetons des segments, images, SSE, musique et sous-titres marchent donc tels quels, et `ServerGate` reconnaît l'origine.
- OkHttp garde ses connexions HTTP/1.1 ouvertes : chacune est un flux QUIC, bien en dessous des 64 permis.

### 6. Veille, changement de réseau, sécurité

- **Veille.**
  - Le chemin vit tant qu'il sert : QUIC envoie un signal toutes les 5 s, et le chemin est abandonné après 20 s de silence (ADR 0052).
  - Il est fermé après 2 minutes sans aucun flux.
  - En Doze, une appli en arrière-plan n'a plus de réseau, et il n'y a rien à garder. Le service de lecture au premier plan (musique) garde, lui, son réseau et son chemin.
  - La requête suivante le rouvre ; le temps que cela prend est mesuré.
  - L'appli ne s'annonce à pfmeet que pendant qu'elle cherche un chemin, toutes les 5 s. Une fois relié, les signaux de QUIC gardent ouvert le passage des box.
- **Wi-Fi vers 4G, et retour.**
  - `x/net/quic` ne sait pas faire migrer une connexion côté client. À chaque changement de réseau, le chemin est fermé, et le choix du §3 est refait sur le nouveau réseau. Revenu sur le Wi-Fi de la maison, on repasse en direct.
  - Une requête en cours échoue, et ExoPlayer redemande le segment (plusieurs essais pour le HLS) : au pire, une courte attente.
  - Le socket UDP est ouvert sur le réseau par défaut du moment.
- **Sécurité.**
  - Le jeton de session ne passe jamais en clair. Il va de l'appli à la bibliothèque, dans le téléphone, sur une connexion qui commence par le secret du lancement. Il voyage ensuite dans QUIC (TLS 1.3), vers la seule clé épinglée.
  - Un serveur qui présente une autre clé est refusé avant tout envoi.
  - Rien dans les URL. pfmeet ne voit que des jetons d'une heure et des adresses.
  - Le serveur n'annonce des appareils que si la fonction « Rendez-vous protoflix.club » est allumée (éteinte par défaut, ADR 0022). Sa page dit maintenant qu'elle sert aussi aux applis.
  - **Clé tournée** (ADR 0066) : par le rendez-vous, l'appli ne connaît que la clé épinglée, et refuse la nouvelle. Elle suivra la succession au prochain contact direct, chez soi. La ligne le dit.
- **La ligne à l'écran**, dans les réglages du téléphone et de la TV :
  - « Connexion : réseau local » ;
  - « Connexion : directe, par l'adresse publique » ;
  - « Connexion : à distance, par le rendez-vous (IPv6) » ou « (IPv4) » ;
  - « Hors de la maison : le rendez-vous n'est pas allumé sur le serveur » ;
  - « Hors de la maison : pas de chemin à travers les box (ouvrir un port, ou un VPN) » ;
  - « Hors de la maison : le serveur doit être mis à jour ».

### 7. Ce qui change, et pour qui

- **Serveur** :
  - les jetons et les clés des appareils dans le tour du rendez-vous ;
  - l'ALPN `protoflix-app/1` dans `acceptLoop`, servi par le gestionnaire de l'API ;
  - `GET /api/v1/away` (compte connecté) : `{on, meet}`.
  - Pas de migration.
- **pfmeet** : rien.
- **core** : la bibliothèque Go par JNI (`AwayTunnel`), le choix du chemin (`AwayRoute`), la `SocketFactory` et le `Dns` du client OkHttp.
- **TV et téléphone** : le branchement sur leur client unique, et la ligne.
- **Compatibilité** :
  - une appli d'avant marche comme avant, en direct seulement ;
  - une appli nouvelle face à un serveur d'avant reçoit 404 sur `/away`, et la ligne dit de mettre à jour le serveur.

### 8. Mesures à faire

Sur le téléphone en 4G, avec un serveur d'essai derrière une box de la maison, sans port ouvert :

- le temps de connexion, à froid puis après une veille ;
- le débit ;
- le premier segment d'un film ;
- le début d'un titre de musique.

Elles sont notées dans « Essai en 4G » plus bas, et dans `engine/ffmpeg/README.md`.

## Réalisation (2026-12-11)

- **Serveur** :
  - `internal/federation/meet/app.go` : le jeton et la clé d'un appareil ;
  - `internal/federation/away.go` : l'ALPN `protoflix-app/1` est accepté dans `acceptLoop`, et servi par le gestionnaire de l'API (`SetAppHandler`). `r.TLS` reçoit l'état TLS de QUIC ; une connexion par appareil ;
  - les appareils annoncés sont ceux des clients `android-mobile` et `androidtv`, non révoqués, vus depuis 30 jours, avec une session non révoquée (requête `ListAwayDeviceHashes`, 500 au plus) ;
  - `GET /api/v1/away` ;
  - pas de migration.
- **Corrigé en passant**, pour les liens aussi : pfmeet ignore une annonce arrivée moins d'une seconde après la précédente de la même adresse. Une annonce demandée aussitôt après une autre (un témoin neuf, l'interrupteur, une invitation) était donc perdue jusqu'au tour suivant, 25 s plus tard. Les annonces du serveur sont maintenant espacées de 1,1 s.
- **Appli** :
  - `internal/federation/away` (le client) et `cmd/libpfaway` (JNI par cgo) ;
  - `apps/away/build.sh` construit `libpfaway.so` avec le clang du NDK, sous Linux, macOS ou Git Bash. Taille, sans symboles : 6,7 Mo en arm64-v8a, 6,9 Mo en armeabi-v7a, 7,4 Mo en x86_64 (pour l'émulateur seulement) ;
  - dans `core`, `AwayRoute` (choix du chemin, `SocketFactory`, `Dns`, ligne d'état `ConnectionPath`) et `AwayNative` ;
  - le téléphone (`MobileApp`) et la TV (`SharedHttp`) passent leur client unique par la route.
  - Une appli construite sans la bibliothèque marche comme avant, en direct seulement.
- **Tests** :
  - `TestAppComesHomeThroughTheBoxes` : un serveur complet et un pfmeet local. Chemin ouvert en 1,6 s, l'API répond à travers lui, une autre clé est refusée (`bad_key`), et une connexion locale sans le secret n'obtient rien ;
  - `TestAppToken`.
- **Essai contre le pfmeet d'OVH, non modifié** (le PC et le serveur d'essai derrière la même box Free) : l'appli est présentée au serveur. Le perçage échoue, faute d'IPv6 globale sur le PC et d'épingle UDP sur la box, comme le prévoit l'ADR 0052. L'essai réel demande un autre réseau.

## Essai en 4G (2026-12-11, soir)

**Montage.**
- Serveur d'essai sur Zetta (i5-2450M, derrière la box Free de la maison, IPv6 globale), sans aucun port ouvert. Construction de cette branche, rendez-vous allumé, pfmeet d'OVH non modifié.
- Le Pixel 9 Pro du propriétaire en 4G/5G Free (IPv6 et IPv4 derrière un CGNAT), relié au PC par USB seulement pour adb.
- Les mesures fines viennent de `server/cmd/awayprobe`, lancé sur le téléphone. Il passe par le même client `away` que l'appli, et chaque essai rouvre la voie à froid, nouveau processus.
- L'appli elle-même (une copie de débogage à part, `dev.protoflix.mobile.away`, l'appli du propriétaire n'est pas touchée) a été connectée une fois par un tunnel adb, puis le tunnel a été coupé. Son adresse enregistrée, `http://localhost:8397`, ne mène alors plus nulle part directement.

**Mesures** (sonde, 7 ouvertures) :

| Mesure | Résultat |
|---|---|
| Voie ouverte, à froid (annonce → QUIC établi) | 1,50 à 1,78 s, toujours par IPv6 |
| Aller-retour d'une requête à travers la voie | 50 à 80 ms |
| Film : création de la session de lecture | 78 à 105 ms (lecture directe) |
| Film : premier octet / 2 premiers Mo | 81 ms / 0,82 à 0,92 s |
| Film : du clic aux 2 premiers Mo | 0,87 à 1,02 s |
| Débit soutenu (20 Mo, puis 5 Mo) | 38 à 47,5 Mbit/s (20 Mo), 28 à 42 Mbit/s (5 Mo) |
| Musique (FLAC) : du clic aux 256 premiers Ko | 0,19 à 0,25 s |

**Dans l'appli** : voie ouverte en 1,5 à 1,6 s au lancement. Le film part en HLS : le serveur sert le premier segment 1,27 à 1,31 s après avoir reçu la demande de session, et l'image avance 1,5 s environ après le toucher. Le premier morceau de l'album part aussitôt (250 ms côté serveur entre « Écouter » et l'envoi du fichier). La ligne du panneau Compte dit « Connexion : à distance, par le rendez-vous à travers les box (IPv6, 1,6 s) ». Volume consommé en tout : environ 160 Mo.

**Trois défauts trouvés par l'essai, corrigés :**
- **Deux voies pour un appareil.** Quand IPv6 et IPv4 s'ouvraient toutes les deux, la seconde n'était pas refermée. Le serveur, qui ne garde qu'une voie par appareil, coupait alors la première en plein transfert. Les grandes réponses arrivaient tronquées (`unexpected EOF`). Le client ne garde maintenant que la première voie et ferme les autres aussitôt.
- **La réouverture attendait jusqu'à 25 s.** pfmeet garde deux extrémités par famille, et l'appli rouverte venait d'un autre port. Son ancienne extrémité poussait celle du serveur dehors jusqu'à l'annonce suivante du serveur (mesuré : 9,3 et 10,4 s au lieu de 1,7 s). Le client prend maintenant un port UDP tiré du secret de l'appareil et de l'heure (`meet.AppPort`). En IPv6, l'appli rouverte vient de la même adresse, et pfmeet remplace son extrémité. Mesuré ensuite : 1,50 à 1,72 s à chaque réouverture, 8 s après la précédente. Le port change avec l'heure, comme le jeton.
- **L'appli se connectait à `::1`.** `InetAddress.getLoopbackAddress()` donne `::1` sur ce téléphone, alors que la bibliothèque écoute sur `127.0.0.1`. Toutes les requêtes échouaient (« server not proven »). L'adresse est maintenant écrite en dur.
- En passant : une connexion faite à distance (mot de passe, sans jeton) était refusée par la protection contre les requêtes d'autres sites. L'appli donne l'adresse du serveur en `http://` comme origine, alors que la requête compte comme HTTPS. Une requête venue par la voie d'une appli est prouvée par la clé de son appareil, et ne peut venir d'un navigateur : l'origine n'y est plus vérifiée (`federation.ViaAway`).

**IPv4 seule** (même soir, 23:44) : la sonde ne connaît que l'adresse IPv4 du rendez-vous, et le téléphone est en 4G, Wi-Fi coupé par un script détaché. La voie passe à travers le CGNAT de l'opérateur et la box Free du serveur : ouverte en 1,74 à 1,93 s (3 essais), aller-retour de 54 à 63 ms, 2 premiers Mo du film en 0,87 à 0,99 s, début d'un morceau en 0,18 à 0,31 s. Sur 2 Mo seulement, le débit (16 à 27 Mbit/s) dit surtout la montée en régime.

**Pas mesuré** : une box sans IPv6 côté serveur, si son NAT change de port à chaque destination (NAT symétrique). C'est le cas que l'ADR 0052 laisse sans chemin.

## Essai sur la TV (2026-12-11, nuit)

**Montage.**
- La TV de référence (HYUNDAI, Android 14, Mali-G31, userland 32 bits), appli de débogage à part (`dev.protoflix.tv.debug`), retirée après l'essai ; le compte d'essai, pas celui du propriétaire.
- La TV et Zetta sont sur le même réseau. Pour la forcer à passer par le rendez-vous, Zetta refusait le TCP de la TV vers le port 8397 (une règle nftables ciblée, retirée après). La voie s'ouvre alors en IPv6, à l'intérieur de la maison. Ce n'est pas la TV hors de chez soi, mais c'est le même chemin dans l'appli.

**Résultats.**
- Voie ouverte en 1,33 à 1,36 s au lancement de l'appli. La sonde, lancée sur la TV : 1,38 s, ou 5,4 s à la première ouverture après une pause. Aller-retour de 4 ms, débit de 9 à 44 Mbit/s (Wi-Fi de la TV et QUIC sur un processeur 32 bits, très variable).
- Le film se lit en continu, sans arrêt sur 30 s. Comparé à la même lecture en direct, temps côté serveur depuis la mesure de débit :

| | En direct | Par le rendez-vous |
|---|---|---|
| Session de lecture créée | 0,29 s | 1,54 s |
| Lecture lancée (première progression) | 5,0 s | 7,3 s |

  Le fichier d'essai a son index à la fin, ce qui coûte plusieurs plages au départ : ce départ lent vient de là et de cette TV, autant en direct.

**Trois défauts trouvés par l'essai, corrigés :**
- **Les TV n'étaient jamais annoncées.** La requête cherchait le client `tv`, alors que la TV se connecte sous le nom `androidtv`. Test : `TestAwayDevicesAreThePhonesAndTVs`.
- **La voie se figeait après quelques plages lâchées.** Le client finissait chaque flux par `Reset` seul, sans fermer la lecture. Ce que le serveur avait envoyé pour une plage que le lecteur ne voulait plus restait compté dans la fenêtre de la connexion (16 Mio, quatre flux de 4 Mio). Au bout de quatre plages, plus rien ne passait : ni le film, ni l'API. Le client ferme maintenant la lecture (`CloseRead`), et la fenêtre de la connexion passe à 64 Mio, pour qu'un lecteur qui met son chargement en pause n'arrête pas les autres flux. Test : 20 réponses de 32 Mo lâchées à travers la voie, puis une requête qui doit passer.
- **Un échec gardé pour une autre adresse.** Quand l'appli suit son serveur vers une nouvelle adresse du réseau local, `AwayRoute` refusait la nouvelle pendant 10 s avec l'échec de l'ancienne. Le choix est maintenant refait quand l'adresse change. `AwayRoute` écrit aussi dans le journal pourquoi la voie échoue.
