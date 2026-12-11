# Idées des applis TV et téléphone : étude (2026-12-11)

Les six « Idées » du plan V2 (feuille de route, chapitre des applications). Pour chacune : ce qu'elle apporte, ce qu'elle
coûte, ce dont elle dépend, ce qu'elle demande au serveur. Taille : P (un à deux jours), M (trois à cinq), G (plus).
Règle des dépendances : la bibliothèque standard et ce qu'Android fournit d'abord ; une bibliothèque doit justifier son poids.

## Ce qui existe déjà

- **Android Auto** marche à moitié : `MusicService` est un `MediaLibraryService` (Media3), avec trois dossiers
  (« Récents », « Listes », « Albums ») et la lecture d'un album ou d'une liste. Le propriétaire s'en sert en voiture.
  Il manque la déclaration officielle (`automotive_app_desc`), la recherche, la voix, les mix, les pochettes en grille et
  la musique gardée sur le téléphone.
- **Hors ligne** : à chaque copie, le téléphone demande la qualité (« Original », 1080p, 720p, 480p, avec le poids estimé).
  Le serveur connaît ces quatre qualités (`offline.Qualities`).
- **Son isolé** : ce qu'Android ne décode pas (DTS, TrueHD…) passe par FFmpeg dans un processus isolé (`:ffmpeg`, uid
  isolé, audit V1 zone 12). L'image, elle, est décodée par FFmpeg **dans l'app** quand le téléphone ne sait pas (MPEG-2,
  MPEG-4 partie 2, VC-1, HEVC qu'il refuse).
- **Écran d'accueil de la TV** : la rangée « Continuer à regarder » d'Android TV existe déjà ; les widgets ne concernent
  donc que le téléphone.

## 1. Profils hors ligne au choix

**Lecture retenue.** Le choix existe copie par copie ; ce qui manque est un choix *une fois pour toutes* : une qualité par
défaut dans les réglages (« Toujours demander », Original, 1080p, 720p, 480p), « seulement en Wi-Fi », et pour une saison
copiée d'un coup, la même qualité pour tous les épisodes. Si le propriétaire voulait dire autre chose (des profils de
comptes gardés hors ligne, par exemple), il faut le lui demander avant d'écrire.

- Apporte : copier une saison sans répondre dix fois ; pas de copie lourde sur les données mobiles.
- Coûte : P. Un réglage (`Settings` du téléphone), le sélecteur qui ne s'ouvre plus quand un défaut est choisi, le
  téléchargement qui attend le Wi-Fi (`ConnectivityManager`, déjà utilisé).
- Dépendances : aucune.
- Serveur : rien (les qualités existent).
- Essai : émulateur (réseau mesuré simulable), Pixel 9 Pro s'il est libre.

## 2. Android Auto assumé

- Apporte : la musique en voiture, complète et sûre ; la voix (« Mets Album X sur ProtoFlix »).
- Coûte : P à M.
  - `automotive_app_desc.xml` et la méta-donnée `com.google.android.gms.car.application` (déclaration seule, aucune
    bibliothèque) ;
  - la recherche dans la voiture (`onSearch` / `onGetSearchResult` de `MediaLibrarySession`), branchée sur la recherche
    du serveur ;
  - la lecture par la voix (`onSetMediaItems` avec une requête de recherche, ou `onAddMediaItems`) ;
  - de nouveaux dossiers : Mix, Artistes, « Sur ce téléphone » (la musique gardée, qui marche sans réseau) ;
  - albums en grille (`EXTRAS_KEY_CONTENT_STYLE_*`), pochettes servies par un `ContentProvider` local pour que la voiture
    n'ait pas besoin du jeton ;
  - pages de 200 respectées partout (le dossier « Albums » en demandait 500 et échouait).
- Dépendances : Media3, déjà là. Rien de nouveau.
- Serveur : rien ; la recherche et les mix existent.
- Limite à dire : Android Auto ne montre une app installée hors Play qu'avec « Sources inconnues » dans ses réglages de
  développeur. Le propriétaire l'a déjà fait. Pour tout le monde, il faudra le Play Store (`play-store-liste.md`).
- Essai : l'émulateur « Desktop Head Unit » de Google (outil du SDK, `extras;google;auto`) avec l'émulateur Android.

## 3. Widgets (téléphone)

- Apporte : « Reprendre » sur l'écran d'accueil, en un toucher ; la musique en cours avec ses touches.
- Coûte : M. Deux widgets :
  - **Reprendre** : les deux ou trois titres en cours, image et titre, un toucher ouvre le lecteur au bon endroit ;
  - **Musique** : titre, pochette, lecture/pause, suivant ; il suit la session média déjà là.
- Dépendances : `AppWidgetProvider` et `RemoteViews`, fournis par Android. Pas de Glance (Jetpack), qui ajoute
  Compose pour RemoteViews et une bibliothèque de plus.
- Serveur : rien ; « Reprendre » vient de `/me/continue` déjà servi. Mise à jour par `WorkManager`, déjà utilisé pour les
  notifications, ou au retour de l'app.
- Sécurité : un widget se voit écran verrouillé sur certains lanceurs. Il ne montre que ce que montre la notification de
  musique, et rien pour un compte avec code rapide ou restriction d'âge ; c'est réglable.
- Essai : émulateur et Pixel 9 Pro.

## 4. Chromecast

- Apporte : lancer un film du téléphone sur la TV du salon qui n'a pas l'app (Chromecast, Google TV, TV avec Cast
  intégré). Très demandé par les gens qui viennent de Plex ou Jellyfin.
- Coûte : G.
  - **Sans le SDK de Google.** Le SDK Cast (`play-services-cast-framework`) tire les services Google Play, propriétaires,
    et ne marche pas sans eux. Le protocole Cast v2 est documenté par ses implémentations libres : découverte mDNS
    `_googlecast._tcp` (`NsdManager`, fourni par Android, déjà utilisé pour trouver les serveurs), connexion TLS au port
    8009 (`javax.net.ssl`), messages protobuf simples, écrits à la main (quelques champs). On lance le récepteur par
    défaut de Google (`CC1AD845`), qui lit une adresse HTTP. Environ 800 lignes avec les tests.
  - Télécommande dans l'app : lecture/pause, avance, piste audio, sous-titres, volume ; reprise et progression renvoyées
    au serveur par le téléphone.
- Dépendances : aucune nouvelle.
- **Serveur : oui.**
  - Un profil d'appareil `chromecast@1` (H.264 et HEVC selon le modèle, AAC, AC-3 en passage), pour que le serveur
    convertisse ce que le Cast ne lit pas. Les profils vivent dans `server/internal/playback` (`android-mobile@1`, `android-tv@1`) : un de plus, avec ses tests.
  - Une adresse de lecture que le Cast peut ouvrir sans en-tête : le jeton de lecture dans le chemin existe
    (`/api/v1/media/s/{playbackToken}/file`). À vérifier : la durée de vie du jeton pour un film de trois heures, et
    l'origine autorisée (le Cast est sur le réseau de la maison).
  - Sous-titres : le récepteur par défaut lit du WebVTT ; le serveur sait déjà en servir.
- Limite : hors de la maison, le Cast doit joindre le serveur. Ce sera possible avec l'accès distant de l'ADR 0052, que
  fait une autre session ; ce travail n'y touche pas.
- Essai : la TV de référence si elle a Cast intégré (à vérifier, elle ne répondait pas à ADB ce matin), sinon un
  Chromecast ou une Google TV de la maison.

## 5. Décodage vidéo isolé

- Apporte : la sécurité. Un fichier piégé qui vise FFmpeg ne tourne plus dans l'app, à côté du jeton et des copies
  gardées. C'est la suite de la zone 12 de l'audit V1, faite pour le son.
- Coûte : G, et c'est la plus risquée.
  - Les paquets compressés partent au processus isolé par Binder (petits) ; le processus décode et **dessine lui-même
    dans la `Surface`**, qui se passe d'un processus à l'autre. Les images décodées ne traversent donc pas Binder (une
    image 1080p pèse 3 Mo, 75 à 180 Mo/s).
  - Le moment d'afficher chaque image reste décidé par le renderer de Media3 dans l'app : un appel Binder par image
    (« affiche la n », « jette la n »). C'est à mesurer : 60 appels par seconde vont bien en principe, mais pas sur
    n'importe quel téléphone.
  - Le service isolé du son sert de modèle : `IsolatedAudioService`, `IsolatedFfmpegAudioRenderer`.
- Dépendances : aucune nouvelle.
- Serveur : rien.
- Concerne surtout le téléphone ; la TV ne décode pas d'image avec FFmpeg (le serveur convertit pour elle).
- Essai : émulateur et Pixel 9 Pro, sur le corpus (`docs/testing/media-corpus.md`) : MPEG-2 720×575, VC-1, MPEG-4 ;
  mémoire et images perdues mesurées avant et après.
- Fait le 2026-12-11, autrement que prévu :
  - Le processus isolé ne peut pas dessiner dans la `Surface`. Android le lui refuse (SELinux : « avc: denied { use }
    … isolated_app … hal_graphics_allocator »), puis chaque `dequeueBuffer` échoue. Vu sur le Pixel 9 Pro, Android 16.
  - À la place, le processus isolé (`IsolatedVideoService`, `:ffmpegvideo`) écrit chaque image dans une mémoire
    partagée (`SharedMemory`, API 27). L'appli la donne une fois par tampon de sortie, en tranches de 4 Mo, dont
    seules les pages touchées comptent.
  - L'appli copie l'image à l'écran avec le même code natif qu'avant (`nativeRender`). FFmpeg n'y lit plus rien du
    film : son décodeur y est ouvert sans les données d'initialisation du film, et ne reçoit jamais de paquet.
  - Un échantillon de plus de 256 Ko passe en morceaux.
  - Plus d'appel par image pour l'afficher : `DecoderVideoRenderer` décide toujours du moment, et l'image est déjà
    dans l'appli.
  - Android 8.0 n'a pas `SharedMemory` : là, le moteur refuse ces formats et le serveur convertit.
  - Mesures dans `engine/ffmpeg/README.md` (« Décodage vidéo isolé, Pixel 9 Pro »).

## 6. Montres (Wear OS)

- Ce qui marche déjà sans rien faire : la montre montre les touches de la musique du téléphone (session média) et ses
  notifications.
- Ce qu'une app ajouterait : une télécommande de la TV ou du téléphone au poignet, et peut-être de la musique gardée
  sur la montre.
- Coûte : G. Un module de plus (`apps/wear`), une connexion propre de la montre au serveur (par code, comme la TV), une
  interface ronde. La couche de données de Wear (`play-services-wearable`) est propriétaire : on s'en passerait, la
  montre parlerait au serveur en Wi-Fi.
- Dépendances : Compose pour Wear si on veut l'interface habituelle (une bibliothèque) ; sinon les vues d'Android.
- Serveur : rien de nouveau pour la télécommande (l'API `remote` existe).
- Essai : un émulateur Wear OS ; aucune montre de la maison n'est connue.
- Avis : peu pour beaucoup de travail. À garder pour la fin, ou à laisser.
- Fait le 2026-12-11 : la télécommande (`apps/wear`, Wear OS 3 et plus, Compose pour Wear 1.7).
  - Connexion : serveur trouvé par mDNS (`ServerSearch` du cœur) ou adresse saisie (HTTPS d'abord, comme la TV) ; code
    d'appairage approuvé par le téléphone ou `/appareil`, client `wearos` ; jeton et secret scellés par le Keystore.
  - TV : `remoteTargets` puis les événements `remote` ; seule la touche du serveur compte, rien de nouveau côté serveur.
  - Couronne : un pas de volume par cran (`ViewConfiguration.scaledVerticalScrollFactor`). Avec 48 px fixes,
    l'émulateur en envoyait cinq par cran.
  - Saisie : un `EditText` d'Android, que le clavier plein écran de Wear OS remplit ; essayé sur Wear OS 6.
  - Essai : émulateur Wear OS 6 (tour, 4 cœurs), serveur jetable et TV simulée qui applique les ordres : lecture,
    ±10 s, volume aux touches et à la couronne, session gardée après mise à jour, retour au code une fois révoquée,
    textes en français.
  - Identité du serveur (audit 6.6) : `WatchGate`, avec le `ServerIdentity.check` du cœur. La clé est épinglée au
    premier contact, avant même le code, et doit avoir l'empreinte annoncée par mDNS quand le serveur vient de la
    liste. Elle est prouvée de nouveau sur un autre réseau, après toute connexion coupée et au moins toutes les cinq
    minutes. Une autre clé : rien n'est envoyé, et l'écran « Autre serveur » s'affiche.
  - Essai : un serveur remplacé par un autre à la même adresse, la montre ouverte sur la télécommande. Le nouveau
    n'a reçu que `GET /server/info`. Avant la reprise après coupure, une requête avec le jeton lui parvenait : la
    preuve ne valait que pour le réseau. Le téléphone et la TV l'avaient aussi : fermé pour les trois par
    `ProofWindow` du cœur (04a34aee).
  - Reste : pas de musique sur la montre.
  - 2026-12-12 : la page `/appareil` du web nomme aussi les montres ; une connexion nouvelle vers le serveur est
    prouvée avant la première requête (`ProofWindow`).

## Ordre proposé

| Ordre | Idée | Taille | Serveur | Pourquoi là |
| --- | --- | --- | --- | --- |
| 1 | Profils hors ligne au choix | P | non | peu de travail, sert à chaque saison copiée ; sens à confirmer |
| 2 | Android Auto assumé | P–M | non | déjà à moitié là, servi tous les jours en voiture |
| 3 | Widgets | M | non | Android seul, aucune dépendance |
| 4 | Chromecast | G | oui (profil `chromecast@1`) | très demandé ; sans SDK de Google, plus long |
| 5 | Décodage vidéo isolé | G | non | sécurité ; risqué, à mesurer de près |
| 6 | Montres | G | non | peu d'usage connu ; seulement si le propriétaire le veut |

Chaque idée livrée : textes en français et en anglais, tests, essai sur l'émulateur (et la TV quand elle est concernée),
une ligne au CHANGELOG (français et anglais), commit et fusion avec le oui du propriétaire.

Hors de ce travail : la connexion au serveur dans `core` (l'accès distant sans réglage de box, ADR 0052, se fait ailleurs).
