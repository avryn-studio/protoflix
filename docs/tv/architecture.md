# ProtoFlix pour Android TV : architecture

Le client est dans `apps/tv/`, module `:tv` du projet Gradle `apps/` qu'il partagera avec l'application mobile ([ADR 0033](../adr/0033-application-mobile.md)). Il suit le contrat `api/openapi.yaml`, comme le web, sans règle métier propre : le serveur décide, le client suit et explique. La décision est dans l'[ADR 0023](../adr/0023-client-android-tv.md).

## Pile

| Besoin | Choix | Pourquoi |
| --- | --- | --- |
| Langage et interface | Kotlin, Jetpack Compose (`foundation`, `ui`, `animation`) | contrôle total du focus et du dessin ; un système de design à nous |
| Composants | les nôtres | ni Material ni `tv-material` : l'identité vient du web, et l'APK reste petit |
| Lecture | Media3 ExoPlayer (cœur, HLS, OkHttp) | HLS fMP4, Matroska, passage audio, HDR ; sans `media3-ui` |
| Réseau | OkHttp, un seul client | connexions partagées entre API, images et média |
| JSON | kotlinx.serialization | pas de réflexion, tolère les champs nouveaux |
| Images | Coil 3 | décodage à la taille, cache disque et mémoire |
| Injection, navigation | aucune bibliothèque | une pile d'entrées de 100 lignes ; rien à apprendre, rien à charger |

**Cibles** : minSdk 26, targetSdk 36, 32 et 64 bits. R8 en mode complet et profil de référence dans l'APK.

## Arborescence

```text
apps/
  tools/gen_assets.py          # polices, icônes et bannière, depuis les sources du web
  core/src/                    # partagé avec l'application mobile (ADR 0033), Kotlin Multiplatform, sans Android ni Compose
    commonMain/.../core/api/   # Models, Music (formes de l'API), Api (une fonction par route), Http (transport), ApiError, Unreachable
    commonMain/.../surfaces/   # blocs des surfaces de modules (ADR 0030)
    commonMain/.../playback/   # langues, choix des pistes, noms des codecs, WebVTT
    androidMain/.../api/       # OkHttpTransport
  tv/src/main/java/dev/protoflix/tv/
    ProtoFlixApp.kt            # Session, Store, ImageLoader (Bearer, budgets mémoire)
    MainActivity.kt
    data/
      Http.kt                  # SharedHttp, tvApi() : l'API de core sur OkHttp, en client « tv »
      Store.kt                 # préférences de l'appareil, Session (état vivant)
      ModuleSurfaces.kt        # surfaces visibles, en état Compose
    ui/
      AppRoot.kt               # échelle 1080p, langue du compte, garde de connexion, Look (effets)
      Nav.kt                   # pile d'entrées, rememberLoad, Replies
      Rail.kt
      design/                  # Tokens, Tone, Effects, Focus, Components, Artwork, Icons
      screens/                 # Home, Scene, Browse, Title, Search, Live, Settings, SignIn, Common
      player/                  # PlaybackController, PlayerScreen, TrackNames, DeviceCaps
```

## Flux de données

- **`rememberLoad(clé) { appel }`** : un état `Loading`, `Ready` ou `Failed` par clé. Une réponse déjà vue s'affiche aussitôt, puis se relit (`Replies`, 80 entrées). Un 401 renvoie à la connexion.
- **`Entry`** : chaque place de la pile garde sa mémoire de focus (`FocusMemory`) et son état de défilement, le temps d'être couverte.
- **Pas de ViewModel** : la configuration d'une TV ne change pas en cours de route (rotation et clavier sont déclarés dans le manifeste).
- **Effets** : `LocalEffects` est lu par les composants, `Look` applique et enregistre les choix.

## Connexion

1. `GET /server/info` valide l'adresse.
2. `POST /auth/login` avec `session_mode: "token"`, ou `POST /devices/current/accounts/{id}/unlock`.
3. Le jeton et le secret d'appareil vont dans `Store`. Le secret est renvoyé à chaque connexion : sans lui, le serveur crée un nouvel appareil.

**Identité du serveur** (audit V1, 6.6) : la TV épingle la clé Ed25519 de l'installation (`key` de `/server/info`) à la première connexion réussie, par code ou par mot de passe. Ensuite, elle demande une preuve neuve avant d'envoyer à cette adresse son jeton, son secret d'appareil ou un mot de passe : au démarrage, à chaque retour au premier plan et à chaque changement de réseau. Cette preuve est la signature de `protoflix-server-proof-v1\n` suivie d'un nonce de 32 octets tiré par la TV.
- **Pendant la vérification** : les requêtes qui portent un secret attendent la preuve, 15 s au plus (le `ready` de `Api`, et `Session.bearer` pour les images et la musique).
- **Autre clé à l'adresse** : l'app n'envoie rien. Elle cherche d'abord en mDNS l'annonce dont `fp=` est l'empreinte épinglée et suit le serveur à sa nouvelle adresse, après une preuve. Si elle ne le trouve pas, l'écran « Ce n'est plus le même serveur » propose Réessayer, Me reconnecter (la clé du serveur réinstallé sera épinglée) ou Changer de serveur.
- **Jamais de HTTPS à HTTP sans accord** (audit de décembre 2026, D1) : si le serveur est connu en HTTPS, la TV ne suit pas une annonce, toujours en `http://`, même avec une preuve juste, qu'un appareil du réseau peut relayer. L'écran « Continuer sans chiffrement ? » (`PlainHttpScreen`) demande d'abord. Un refus vaut jusqu'au prochain changement de réseau, à « Réessayer » ou au redémarrage. Après un oui, l'adresse HTTPS reste retenue (`secure_server`) : la TV y revient seule dès qu'elle répond avec la bonne clé, et toute autre adresse HTTP est de nouveau demandée. Essais : `ServerGuardTest`.
- **Serveur antérieur à la clé** : il n'est pas épinglé, et le sera dès qu'une clé apparaît.
- **Clé tournée par le serveur** (ADR 0066) : quand la clé présentée n'est pas celle épinglée, la TV suit `key_history` de `/server/info` depuis la clé épinglée. Chaque acte dont `from` est la clé courante et dont la signature tient fait de `to` la clé courante ; les autres sont ignorés. Si la chaîne mène à la clé présentée, dont la preuve sur le nonce tient, la TV épingle la nouvelle et continue, connectée, sans rien afficher. Sinon, c'est le cas « Autre clé ». Le suivi par mDNS interroge aussi quatre serveurs au plus qui annoncent une autre empreinte : un serveur qui a tourné sa clé annonce la nouvelle, et seule sa chaîne le reconnaît.
- **Vérification de la signature** : celle d'Android depuis l'API 33, sinon un vérificateur RFC 8032 en Kotlin pur (`ServerIdentity`, dans `apps/core`, partagé avec le téléphone).
- **Limite** : un appareil qui a pris l'adresse est arrêté. Un intermédiaire actif qui relaie vers le vrai serveur en HTTP simple ne l'est pas : seul HTTPS l'arrête.

**Contrôle d'origine** : sans jeton, le serveur exige `Origin`. Le client l'envoie, égal à l'adresse du serveur. Une exemption côté serveur pour `session_mode: "token"` serait plus propre (voir « Demandes au serveur »).

## Lecture

`PlaybackController` tient une lecture de bout en bout :

```text
détail → préférences → pickTracks → POST /playback/sessions (capacités) → Media3
       → PUT progress (10 s, et à chaque changement) → DELETE à la sortie
```

| Point | Comportement |
| --- | --- |
| Capacités | `DeviceCaps` interroge `MediaCodecList`, `AudioCapabilities` et l'écran. Elles sont déclarées sous le profil `androidtv@1`, qu'elles ne peuvent que restreindre |
| Position | temps du film = `timeline_offset_ms` + temps du lecteur |
| Saut | dans la partie produite : le lecteur. Au-delà : `PATCH` puis nouvelle liste |
| Liste HLS qui grandit | vitesse fixée à 1 : le lecteur ne la prend pas pour du direct à rattraper |
| Jeton de 4 h | renouvelé après `renew_after_ms` ; une `ResolvingDataSource` réécrit l'adresse des requêtes suivantes, sans coupure |
| Audio, qualité, sous-titres image | nouvelle session à la même position ; l'ancienne reste jusqu'à ce que la nouvelle soit acceptée |
| Sous-titres texte | WebVTT lu par le client et redemandé tant que `X-Subtitles-Complete` est faux ; recherche par dichotomie |
| Décodeur qui échoue | codec retiré des capacités pour la visite, nouvelle session à la même position |
| Serveur qui redémarre | jusqu'à 5 nouvelles tentatives, à 2 s d'intervalle |
| Sortie de l'app | session fermée (libère le créneau de conversion), rouverte au retour |

**Mémoire de lecture** : 96 Mo de tampon au plus, en octets autant qu'en secondes (2 Go de RAM sur la TV de référence).

## Budgets

| Mesure | Budget | Contrôle |
| --- | --- | --- |
| APK | 5 Mo | `tv-release.apk` |
| Cache d'images en mémoire | 56 Mo, valeur fixe | `ProtoFlixApp` |
| Scènes prêtes | 5 | `Scene.kt` |
| Cache d'images sur disque | 200 Mo | `ProtoFlixApp` |
| Démarrage à froid | moins que Jellyfin | [mesures.md](mesures.md) |

## Tests

| Niveau | Quoi | Commande |
| --- | --- | --- |
| Unitaires, code partagé | langues, choix des pistes, WebVTT, surfaces, client d'API | `gradlew :core:testAndroidHostTest :core:mingwX64Test` |
| Unitaires, TV | guide, direct, enregistrements, sous-titres, Watch Next | `gradlew :tv:testDebugUnitTest` |
| Serveur | profil `androidtv@1`, recherche à deux lettres | `go test ./internal/playback/ ./internal/catalog/sqlstore/` |
| Sur appareil | parcours, images lentes, mémoire | voir [mesures.md](mesures.md) |

`mingwX64Test` fait tourner le code commun en Kotlin/Native sous Windows : il tient lieu d'iOS tant que la CI macOS n'existe pas, et refuse tout appel à `java.*` dans `commonMain`. Les surfaces restent testées sur la JVM seule, parce qu'elles lisent les exemples du contrat (`api/surfaces/examples`) sur disque.

Pas encore automatisés : les parcours sur appareil (Macrobenchmark), et la génération du profil de référence par exécution réelle.

## Construire et installer

```bash
cd apps && ./gradlew :tv:assembleRelease
```

```bash
adb install -r apps/tv/build/outputs/apk/release/tv-release.apk
```

La version de débogage n'est pas représentative : Compose y est plusieurs fois plus lent. Toute mesure se fait sur la version optimisée.

## Demandes au serveur

| Demande | État | Effet |
| --- | --- | --- |
| Profil `androidtv@1` | fait dans `profiles.go`, déployé sur le serveur d'essai | lecture directe du Matroska et de l'audio d'origine ; le lecteur choisit lui-même la piste audio dans le fichier |
| Recherche à deux lettres | corrigé dans `search.go`, à déployer | erreur 500 sur les recherches de deux lettres, web compris |
| Exemption CSRF en `session_mode: "token"` | proposé | retirer le contournement par `Origin` |
| Appairage par code | fait : `identity/pairing.go`, en mémoire, 10 min, code à usage unique | plus de mot de passe à la télécommande |
| Annonce mDNS du serveur | fait : `internal/discovery`, réseaux privés seulement | plus d'adresse à taper |
| Arrêt d'une chaîne TV | proposé | aucune route ne l'arrête aujourd'hui |
