# Application mobile : architecture

Décision : [ADR 0033](../adr/0033-application-mobile.md). Étapes : [plan.md](plan.md). Comme la TV, l'application suit le contrat `api/openapi.yaml` sans règle métier propre.

## Modules

| Module | Contenu | Plateformes |
| --- | --- | --- |
| `apps/core` | formes de l'API, client, transport HTTP, recherche des serveurs (mDNS sur Android), surfaces, pistes, WebVTT, lecture (`Playback`, `MediaPlayer`) ; sur Android, `Media3Player` et `DeviceCaps` | Android, iOS, Windows natif (tests) |
| `apps/mobile` | écrans partagés en Compose Multiplatform, session, jetons du web, textes | Android, iOS |
| `apps/mobile-android` | `Application`, `Activity`, OkHttp, Coil, préférences | Android |
| `apps/iosApp` | à venir (étape 8) | iOS |

`mobile/` ne connaît la plateforme que par l'interface `Platform` (`Platform.kt`) : transport HTTP, réglages, nom de l'appareil, nom du client, recherche des serveurs, lecteur et capacités de lecture. Sur Android, c'est `AndroidPlatform` dans `MobileApp.kt`.

## Lecture

```text
fiche → Route.Player → Playback (core) → POST /playback/sessions (capacités, profil android-mobile@1)
      → MediaPlayer (Media3 sur Android) → PUT progress (10 s, et à chaque changement) → DELETE à la sortie
```

- **`Playback`** (`core/commonMain/playback`) tient la session : temps du film = `timeline_offset_ms` + temps du lecteur ; saut dans la partie convertie par le lecteur, au-delà par `PATCH` une fois le doigt posé (350 ms) ; nouvelle session pour un changement de son, de qualité ou de sous-titres en image ; sous-titres texte lus par l'application et redemandés tant qu'ils sont incomplets ; renouvellement du jeton ; décodeur qui échoue retiré pour la visite ; serveur qui redémarre attendu. Ce sont les règles du contrôleur de la TV, réécrites sur l'interface `MediaPlayer`. **La TV n'est pas encore passée dessus** : son `PlaybackController` reste à remplacer par `Playback` (même comportement, à vérifier sur la TV).
- **`MediaPlayer`** est ce que la plateforme fournit : `Media3Player` sur Android (`core/androidMain`), AVPlayer sur iOS à l'étape 8.
- **Profil `android-mobile@1`** (`server/internal/playback/profiles.go`) : les règles de `androidtv@1`, puisque c'est le même lecteur. `DeviceCaps` déclare ce que ce téléphone décode, ce qui les restreint (un téléphone ne déclare pas l'audio compressé qu'il ne décode pas). Elles s'élargissent à ce que décode le FFmpeg emporté par l'application (ADR 0042) : H.264 10 bits, MPEG-2, MPEG-4 Part 2 et VC-1 jusqu'au 1080p, le son MP2, et les conteneurs MPEG-TS, AVI et MPEG-PS. Seul un téléphone qui a ce FFmpeg, un système 64 bits et au moins 6 cœurs les déclare.
- **Écran** (`screens/Player.kt`) : paysage, sans barres système, écran allumé ; commandes au toucher, cachées après 3 s de lecture ; double toucher à gauche ou à droite pour ±10 s ; barre de lecture qu'on touche ou glisse ; son et sous-titres ; « À propos de cette lecture » : lecture directe, remux ou transcodage, et les raisons du serveur, dans les mots de l'application ; épisode suivant à la fin.
- **Image dans l'image** : en quittant l'application pendant la lecture (Android 12 et plus : d'elle-même ; avant : `onUserLeaveHint`). Une vraie sortie (application cachée sans image dans l'image) ferme la session et la rouvre au retour, au même endroit.

## Arborescence de `mobile/`

```text
src/commonMain/
  kotlin/dev/protoflix/mobile/
    App.kt              # connexion ou onglets ; barre d'onglets ; panneau du compte
    Platform.kt         # ce que la plateforme fournit
    Session.kt          # serveur, jeton, secret d'appareil, compte
    ui/                 # Theme (jetons, Geist), Icons (lucide), Components, Nav, Load, Format
    screens/            # SignIn, Home, Library, Title, Search, Common
  composeResources/     # polices Geist ; textes (values-fr fait foi, values en anglais)
src/androidMain/        # SystemBack (retour système)
src/iosMain/            # SystemBack vide, non compilé sous Windows
```

## Règles

- **Navigation** : une pile par onglet (`Nav.kt`), sans bibliothèque. Toucher l'onglet courant revient à sa page de départ. Chaque page garde son défilement le temps d'être couverte (`rememberSaveableStateHolder`).
- **Données** : `rememberLoad(clé) { appel }`. Une réponse déjà vue s'affiche aussitôt et se relit derrière ; si la relecture échoue, la page la garde. Un 401 renvoie à la connexion.
- **Textes** : aucun texte du serveur à l'écran ; les erreurs viennent de leur code (`errorText`). Le français fait foi.
- **Images** : seulement aux largeurs que le serveur sert (360, 720, ou sans largeur : `ArtWidth`), avec un fond dessiné à la couleur du type de contenu quand il n'y en a pas.
- **Portabilité** : `checkCommonPortable` refuse `java.*`, `android.*` et `String.format` dans `commonMain`, puisque iOS ne se compile pas sous Windows.
- **Connexion** : l'application se présente au serveur comme `android-mobile`, et le secret d'appareil évite de créer un appareil à chaque connexion. Par code, le téléphone affiche un code saisi sur la page `/appareil` du site. Par code QR, voir ci-dessous.

## Connexion par code QR

L'inverse de l'appairage : c'est le compte déjà connecté qui montre le secret, et le téléphone qui le lit. Le QR dit aussi le serveur : rien à taper.

- **Web** : compte, « Appareils connectés », « Connecter un téléphone » (`PhoneSignIn`). `POST /me/sign-in-links` donne un jeton ; le web dessine `protoflix://signin?server=<adresse>&token=<jeton>` avec son propre encodeur (`web/src/lib/qr.ts`, mode octet, niveau M, versions 1 à 10, sans dépendance). L'adresse est celle de la page, sauf si elle est en `localhost` : le serveur donne alors ses adresses privées (`lan_urls`). Le web demande l'état toutes les 2 s (`GET /me/sign-in-links/{id}`), annonce le téléphone connecté et relit la liste des appareils ; il renouvelle le code à l'expiration, 5 fois au plus et jamais dans un onglet caché.
- **Serveur** (`identity/signinlink.go`) : jeton de 32 octets, valable 2 minutes, à usage unique, gardé en mémoire comme les appairages ; 4 codes en attente au plus par compte, le plus ancien retiré. Un code utilisé ou expiré reste connu une heure pour que le téléphone entende `410 sign_in_link_used` ou `410 sign_in_link_expired` ; un jeton inconnu répond `sign_in_link_expired` et compte contre l'adresse. `POST /auth/sign-in-links/redeem` ouvre la session du téléphone (jeton, jamais de cookie), avec les mêmes vérifications que l'appairage (compte actif, accès à distance).
- **Téléphone** : « Scanner un code QR » au choix du serveur et à la connexion (`ScanSignIn`). Android passe par le scanner de Google Play services (`play-services-code-scanner`) : pas de permission caméra ni de viseur à maintenir, module téléchargé au premier usage. Un téléphone sans Play services garde le mot de passe et le code ; iOS n'offre pas encore le bouton (`Platform.scanQrCode` nul).
- **Limite** : un serveur en conteneur Docker (réseau en pont) ne connaît que son adresse interne ; il faut alors ouvrir le web par l'adresse de la machine (pas `localhost`) pour que le QR soit joignable. L'adresse est écrite sous le QR.

## Administration

Un onglet « Serveur », pour les administrateurs seulement (le serveur vérifie chaque route de toute façon). Une page, relue toutes les 5 s tant qu'elle est à l'écran ; une section que le serveur refuse est omise, jamais la page entière.

| Section | Gestes | Routes |
| --- | --- | --- |
| En-tête | version, durée de fonctionnement, FFmpeg absent | `GET /admin/server` |
| Alertes, disques | marquer une alerte vue ; place libre par disque | `GET /admin/guardian`, `POST /admin/guardian/alerts/{id}/acknowledge` |
| Lectures en cours | plan et raisons, vitesse de conversion ; **arrêter une lecture** | `GET /admin/sessions`, `DELETE /admin/sessions/{id}` |
| Mises à jour | vérifier, installer (confirmé) ; dit pourquoi un serveur Docker ne se met pas à jour seul | `/admin/updates`, `/check`, `/apply` |
| Bibliothèques | analyser | `POST /libraries/{id}/scan` |
| Tâches | ce qui tourne et ce qui a échoué : relancer, annuler (confirmé) | `/jobs`, `/retry`, `/cancel` |
| Comptes, appareils | inviter (adulte, enfant, admin) et envoyer le lien par la feuille de partage ; déconnecter un appareil (confirmé) | `/accounts`, `POST /invitations`, `/me/devices` |
| Téléchargements | file, ajout d'un lien ou d'un magnet, pause, reprise, retrait (confirmé) ; aussi par « Partager » depuis une autre application | `/downloads` |

- **Arrêter une lecture** (ajout au serveur) : `DELETE /admin/sessions/{id}` termine la session de n'importe quel compte. Son lecteur reçoit ensuite `409 session_stopped` et s'arrête : `Playback` (mobile) et le contrôleur de la TV ne rouvrent pas de session, comme ils le font après `session_ended`. Le serveur s'en souvient 24 h, en mémoire.
- **Code rapide** : un administrateur entré par code rapide confirme son mot de passe avant l'onglet (`POST /auth/confirm-password`), comme sur le web.
- **Partager** : un lien `http(s)` ou un magnet partagé vers l'application ouvre ses téléchargements, rempli. Un compte autorisé à télécharger qui n'est pas administrateur y accède depuis le panneau du compte.
- Pas de flux d'événements (`/events`) pour l'instant : la relecture toutes les 5 s suffit à une page qu'on regarde.

## Notifications

ADR 0034. Le serveur garde ce qu'un compte doit savoir (`internal/notify`, `GET /me/notifications`). Le téléphone le demande toutes les 15 minutes au mieux, par `JobScheduler` (`NotificationCheck`), et en fait des notifications système dans sa langue :

| Sorte | Pour | Canal | Ouvre |
| --- | --- | --- | --- |
| `guardian.alert` (avertissement, critique) | administrateurs | Serveur | onglet Serveur |
| `job.failed` (hors téléchargements) | administrateurs | Serveur | onglet Serveur |
| `update.available` | administrateurs | Serveur | onglet Serveur |
| `download.done`, `download.failed` | le propriétaire | Téléchargements | Téléchargements |

La permission est demandée une fois après la connexion (Android 13 et plus). La première vérification d'un compte sur l'appareil note seulement où en sont les choses. Quand le serveur passe par le relais (`PROTOFLIX_PUSH_RELAY`), les notifications arrivent tout de suite par FCM (`Push`, voir [push-relay.md](../operations/push-relay.md)) ; la vérification reste en dessous, sans montrer deux fois la même.

## Écrans des modules

ADR 0030, client `mobile`. Un module qui ne nomme pas le téléphone y montre ce qu'il montre au site ; l'administrateur peut l'en retirer dans la fiche du module (« Dans les applications »). `surfaces/` dessine les blocs des versions 1 et 2 à la façon de l'application : lignes de la largeur de l'écran, cartes en rangée qui défile, plusieurs actions d'une ligne dans un panneau du bas, formulaires aux champs du téléphone, confirmations de l'application.

| Emplacement | Sur le téléphone |
| --- | --- |
| `nav` | un onglet de la barre du bas, qui défile quand les onglets ne tiennent plus |
| `home` | une rangée de l'accueil, après « Sur l'appareil » |
| `title` | une section de la fiche, avant la distribution |
| `title.action` | un bouton de la fiche, qui ouvre la page du module sur cette œuvre |
| `player` | un bouton du lecteur, à côté de « Pistes », qui ouvre le panneau du module sur le moment joué (lu à l’ouverture) |

La liste est relue à la connexion et à chaque retour à l'accueil ; une page se relit au rythme que son module demande, ses parties vivantes par la route `/live`.

## Hors ligne

Étape 7. Un titre gardé sur l’appareil, pour le regarder sans réseau. C’est un droit du compte (`offline_allowed`), désactivé par défaut et activé pour les administrateurs : une copie sort du contrôle du serveur.

- **Le serveur fait la copie** (`internal/offline`, `/api/v1/me/offline`). « Qualité d’origine » garde le fichier tel quel quand le téléphone le lit, d’après ses capacités et la même décision qu’une lecture ; sinon une tâche `offline.convert` le convertit en MP4 H.264 et AAC (1080p, 720p ou 480p au plus, jamais agrandi), rangé dans `cache/offline`. Les droits sur l’œuvre sont vérifiés à nouveau à chaque téléchargement. 50 copies au plus par compte.
- **Le téléphone la télécharge** par le gestionnaire de téléchargements d’Android : reprise après une coupure, téléchargement application fermée, progression dans les notifications. Les fichiers vont dans le dossier propre à l’application et partent avec elle.
- **L’étagère** (`core/offline/Shelf`) garde la liste des copies dans les réglages de l’appareil, par serveur et par compte : où en est chacune, et ce qui en a été vu. Elle avance toutes les 3 secondes tant qu’une copie se prépare ou se télécharge, sinon toutes les minutes.
- **Lecture** : `KeptPlayerScreen` lit le fichier avec Media3, sans session ni serveur. La position est gardée toutes les 10 secondes ; un titre vu à 90 % compte comme vu, comme sur le serveur. Au retour du réseau, `POST /me/offline/progress` l’envoie : l’événement le plus récent gagne, une première fin entre dans l’historique.
- **Dans les pages, pas dans un onglet** : « Télécharger » sous « Lecture » d’un film, une icône sur chaque épisode ; une copie gardée ou en route s’y retire. Une rangée « Sur l’appareil » dans l’accueil. Sans réseau, l’accueil ne montre que ce qui est sur l’appareil.

La barre d’onglets défile de côté quand un onglet descendrait sous 72 dp : la place des modules à venir.

## Musique

Un onglet « Musique » quand le serveur a au moins un album pour le compte : écoutés récemment, les listes du compte, tous les albums ; la page d'un album (ou d'une liste, montrée comme un album) et celle d'un artiste. La recherche ajoute les artistes, albums et titres trouvés ; un titre ouvre son album. Chaque titre est une session de lecture du serveur, comme un film, signalée toutes les dix secondes et fermée au changement de titre, comme sur la TV ; le profil `android-mobile@1` reçoit FLAC, AAC, MP3 et Opus tels quels.

La musique continue écran éteint et application en arrière-plan : `AndroidMusic` (ExoPlayer) prête sa session média à `MusicService` (Media3 `MediaSessionService`), qui garde l'application en vie et met les commandes dans la notification, l'écran verrouillé et les boutons du casque. « Suivant » et « Précédent » passent par `AndroidMusic`, qui ouvre la session du titre voulu. Une barre au-dessus des onglets dit ce qui joue et ouvre le lecteur entier. Arrêt après un quart d'heure en pause, comme sur la TV.

## Mise à jour

Étape 9, comme la TV (ADR 0023). Le paquet du serveur porte l'APK du téléphone à côté de celui de la TV (`clients/android-mobile.apk` et son `output-metadata.json`, mis par `deploy/package/build.sh` avec `PROTOFLIX_MOBILE_APK_DIR`). L'application demande `GET /api/v1/clients/android-mobile` à la connexion ; si `version_code` dépasse le sien, un point s'allume sur le bouton du compte et le panneau du compte propose « Mettre à jour ». Le fichier vient de son propre serveur, jamais d'ailleurs ; son empreinte est vérifiée, puis l'installeur d'Android demande confirmation et refuse un fichier qui n'est pas signé comme l'application installée. La première fois, Android fait autoriser l'application à installer des applications (« Sources inconnues »), puis revient à la confirmation. iOS passera par TestFlight puis l'App Store (`Platform.installer` nul).

## Secrets sur le téléphone

Le jeton de session et le secret d'appareil sont scellés (AES-GCM) avec une clé du Keystore d'Android, qui ne quitte pas le matériel sécurisé du téléphone quand il en a un (`SealedSettings`). Une valeur écrite par une version plus ancienne est lue puis scellée. Une valeur que la clé n'ouvre plus se lit comme absente : le compte se reconnecte. La sauvegarde Android reste désactivée.

**Identité du serveur (audit V1, 6.6).** Au premier contact, le téléphone retient la clé d'installation du serveur, après lui avoir fait signer un nonce neuf (`ServerIdentity`, partagé avec la TV, et `ServerPin`). Ensuite, le serveur refait cette preuve à chaque démarrage et à chaque changement de réseau. Le réseau est relu à chaque requête, de façon synchrone, et pas appris d'un rappel du système : une requête qui part sur un nouveau réseau avant que le système l'ait signalé attend aussi la preuve. C'est le cas d'un téléphone qui revient au premier plan sur un autre Wi-Fi. Tant qu'il ne l'a pas faite, rien ne part vers l'adresse enregistrée : ni le jeton, ni le secret d'appareil, ni un mot de passe. Le contrôle est un intercepteur sur le seul client HTTP de l'app (`ServerGate`), qui couvre aussi les images, Media3, la TV en direct et les tâches de fond. Un identifiant (`Authorization`, `X-Device-Secret`) adressé à une autre origine que celle du serveur enregistré n'est jamais envoyé. C'est le cas d'un objet `Api` gardé d'avant un déménagement.
- **Clé tournée par le serveur (ADR 0066) :** quand la clé présentée n'est pas celle retenue, le téléphone suit `key_history` de `/server/info` depuis la clé retenue (`ServerIdentity.follows`). Chaque acte dont `from` est la clé courante et dont la signature tient fait de `to` la clé courante ; les autres sont ignorés. Si la chaîne mène à la clé présentée, dont la preuve sur le nonce tient, `ServerPin` retient la nouvelle et les requêtes partent, sans déconnexion ni écran. Sinon, c'est le cas suivant. La recherche mDNS interroge aussi quatre serveurs au plus qui annoncent une autre empreinte : un serveur qui a tourné sa clé annonce la nouvelle, et seule sa chaîne le reconnaît.
- **Autre clé, preuve fausse, ou plus de clé là où une était retenue :** l'écran « Ce n'est plus le même serveur » propose de réessayer, de se reconnecter, ou de choisir un autre serveur. Se reconnecter ne prévient pas ce serveur avec l'ancienne session.
- **Serveur muet ou autre clé :** le téléphone cherche aussi son serveur en mDNS par l'empreinte annoncée (`fp=`), une fois par minute au plus, pendant 15 s. S'il le trouve et que la preuve tient à la nouvelle adresse, il le suit, avec le secret d'appareil.
- **Jamais de HTTPS à HTTP sans accord (audit de décembre 2026, D1) :** l'annonce mène toujours à une adresse `http://`. Un appareil du réseau qui relaie la question au vrai serveur donne lui aussi une preuve juste. Si le serveur est connu en HTTPS, le téléphone ne le suit donc pas : la fenêtre « Continuer sans chiffrement ? » (`MoveQuestion`) demande d'abord. Un refus vaut jusqu'au prochain changement de réseau, à « Réessayer » ou au redémarrage de l'app. Après un oui, l'adresse HTTPS reste retenue (`secure_server`) : le téléphone y revient seul dès qu'elle répond avec la bonne clé, et toute autre adresse HTTP est de nouveau demandée. Essais : `ServerGateTest`.
- **Serveur plus ancien, sans clé :** il passe comme avant et sa clé est retenue dès qu'elle apparaît.
- **Limite :** ça arrête un appareil qui a pris l'adresse, pas un intermédiaire actif qui relaie vers le vrai serveur en HTTP. Le HTTPS reste la vraie parade.
- **Essayé le 2026-12-01** sur le Pixel 9 Pro, app de debug, avec le serveur d'essai local :
  - clé retenue au premier contact, une seule preuve demandée avant le reste ;
  - un autre serveur, avec une clé neuve sur la même adresse, n'a reçu que `GET /server/info` : l'écran s'affiche, et « Réessayer » ne passe toujours pas ;
  - le vrai serveur revenu, « Réessayer » rouvre l'accueil.
- **Pas essayé :** le suivi par mDNS (le serveur d'essai est dans Docker), le changement de réseau, « Me reconnecter » (il faudrait retaper un mot de passe).

## Construire et installer

```bash
cd apps && ./gradlew :mobile-android:assembleRelease
```

```bash
adb install -r apps/mobile-android/build/outputs/apk/release/mobile-android-release.apk
```

La version de débogage s'installe à côté, sous `dev.protoflix.mobile.debug`. La clé de signature de la version publiée est hors du dépôt (`~/.protoflix/mobile/signing.properties`) ; sans elle, la version optimisée est signée avec la clé de débogage.

## Essayer sans serveur d'essai

Un serveur jetable sur le PC, joint par le câble :

1. un binaire Linux construit depuis `HEAD`, lancé dans un conteneur plafonné (`--cpus 2 --memory 1g`, port lié à `127.0.0.1:8096`), avec des fichiers de mires produits par FFmpeg (`testsrc2`, `sine`) ;
2. `adb reverse tcp:8096 tcp:8096`, puis l'adresse `localhost:8096` dans l'application.

Le serveur pour Windows ne convient pas : son analyse des bibliothèques ne trouve aucun fichier sous Windows. Deux pièges du conteneur : un dossier ajouté après coup n'est vu que par un scan complet (`{"kind":"full"}`), et un binaire monté comme fichier n'est relu qu'en recréant le conteneur.

## Mesures (2026-11-08, Pixel 9 Pro)

| Mesure | Valeur |
| --- | --- |
| APK optimisé | 1,6 Mo ; 2,3 Mo avec Media3 (étape 4) |
| Démarrage à froid (`am start -W`, version optimisée) | 363 ms ; 243 ms à l'étape 4 |
| HEVC 10 bits 1080p en Matroska, deux pistes audio, sous-titres SRT | lecture directe sous `android-mobile@1`, piste anglaise choisie dans le fichier |
| MPEG-2 et MP2 en Matroska | transcodage, raisons « image » et « son » affichées |

## Mesures de l'audit V1 (2026-11-30, Pixel 9 Pro, Android 17)

Serveur d'essai dans son conteneur plafonné, app de debug sauf mention contraire.

| Mesure | Valeur |
| --- | --- |
| Démarrage à froid, app de debug, serveur coupé (`am start -W` ×10) | médiane 652 ms avant `b9f0a985`, 635 ms après (moyenne 659 → 636) |
| APK publié | 17,6 Mo avec x86_64 ; 12,5 Mo sans (`b9f0a985`, arm64-v8a et armeabi-v7a) |
| MPEG-2 dont l'en-tête annonce 720×575 (hauteur impaire), lecture directe | décodé par FFmpeg dans l'app, couleurs à leur place, sans plantage (`40509699`) |
| AC-3 5.1 en lecture directe | décodé par le Pixel lui-même (`c2.dolby.eac3.decoder`) : FFmpeg n'est pas sollicité |
| DTS 5.1 768 kb/s en lecture directe | décodé dans le processus isolé `:ffmpeg` (uid isolé) ; 6 canaux, 0 sous-alimentation ; 77 Mo de PSS pour ce processus, qui s'arrête environ 1 min après la lecture (`66f530d1`) |
| Vérification des notifications | toutes les 15 min sans push ; toutes les 6 h (fenêtre d'1 h) avec le push (`b9f0a985`) |

## Pas encore fait

- Écrans des modules : le dessin d'un module dans l'éditeur du site ne propose pas encore l'aperçu « téléphone » ; le panneau du lecteur (`player`) n'est pas encore essayé sur un téléphone, seulement par l'API.
- Panneau des modules dans le lecteur : construit, pas encore essayé sur un téléphone (la musique et la mise à jour de l’application l’ont été le 2026-11-28).
- La TV sur le `Playback` commun (voir « Lecture »).
- Administration : réglages des modules (restent sur le site). Le retrait d'un compte et le flux d'événements sont faits, pas encore essayés sur un téléphone.
