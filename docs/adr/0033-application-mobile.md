# ADR 0033 — Application mobile Android et iOS en Compose Multiplatform

- **Statut** : Proposé
- **Date** : 2026-11-08

## Contexte

`PRODUCT.md` prévoit des applications natives pour le téléphone et la tablette ; le web n'y est que présentable. L'application mobile a deux publics :

- les **spectateurs** : parcourir, lire, reprendre, emporter un film hors ligne ;
- les **administrateurs** : surveiller le serveur et faire les gestes courants sans ordinateur, être prévenus quand quelque chose casse.

Elle doit tourner sur **Android et iOS**. Le propriétaire n'a pas de Mac : iOS se construit en CI macOS et se teste par TestFlight.

L'application TV (ADR 0023) contient déjà en Kotlin le client d'API, les modèles, le choix des pistes, les sous-titres WebVTT, le renouvellement des jetons de lecture et la lecture des surfaces de modules (ADR 0030) : environ 2 000 lignes de logique testée, que l'ADR 0023 annonçait réutilisables par un client mobile.

## Décision

### Pile

- **Kotlin Multiplatform et Compose Multiplatform**, pour Android et iOS, avec un seul code d'écrans.
- **Lecteur natif de chaque côté**, derrière une interface commune : **Media3 ExoPlayer** sur Android, **AVPlayer** sur iOS. Le choix des pistes, la position, le renouvellement des jetons et le compte rendu de progression restent dans le code commun.
- **Composants à nous**, sur les jetons du web, comme la TV : ni Material ni Cupertino. Sur iOS comme sur Android, Compose dessine lui-même ; les gestes système (retour latéral, barre d'accueil, clavier) sont respectés.
- **Peu de dépendances** : `kotlinx.serialization`, `kotlinx.coroutines`, Coil 3 (multiplateforme). Pas de Ktor : le HTTP est une interface de quelques fonctions, avec OkHttp sur Android et `NSURLSession` sur iOS. Le flux SSE (`/events`) se lit dans le code commun. Pas de bibliothèque de navigation ni d'injection, comme la TV.

### Dépôt

`android-tv/` devient **`apps/`**, un seul projet Gradle :

```text
apps/
  core/            KMP (Android, iOS) : modèles, API, SSE, session, surfaces, pistes, WebVTT, progression
  tv/              application Android TV, inchangée sauf ses imports
  mobile/          KMP + Compose Multiplatform : écrans du téléphone et de la tablette
  mobile-android/  application Android autour de mobile/ (AGP 9 sépare bibliothèque KMP et application)
  iosApp/          coquille Xcode : point d'entrée, AVPlayer, extension de notification
```

Le nom `android/` a été écarté : le projet contient aussi iOS. La TV garde ses propres écrans : le focus à la télécommande et le tactile ne se partagent pas. Les jetons de design (couleurs, typographie, espacements) passent dans `core/` pour que les deux suivent le web.

### Fonctions

**Spectateur** : connexion (adresse trouvée par mDNS sur le réseau local, mot de passe, ou appairage par code), accueil, bibliothèques, fiche, recherche, lecture avec reprise, musique en arrière-plan, Ma bibliothèque, surfaces des modules (blocs version 2). Le téléphone peut aussi **valider l'appairage d'une TV** en lisant son QR code.

**Administrateur** — tout ce qui suit passe par les routes `/admin/*` existantes, sans règle propre au client :

| Écran | Contenu | Routes |
| --- | --- | --- |
| État et alertes | version, disques, alertes du gardien, modules en défaut | `/admin/server`, `/admin/guardian` |
| Lectures en cours | qui lit quoi, plan de lecture expliqué, arrêt d'une session | `/admin/sessions`, `sessions.*` sur `/events` |
| Tâches et bibliothèques | scan, relance ou annulation d'une tâche | `/libraries/{id}/scan`, `/jobs` |
| Mises à jour | vérifier, appliquer en un geste | `/admin/updates` |
| Comptes | inviter, voir et révoquer les appareils | `/invitations`, `/me/devices` |
| Téléchargements | file du module, ajout d'un lien ou d'un magnet, y compris par le menu « Partager » du système | module `downloads` |

Un administrateur entré par code rapide confirme son mot de passe avant les gestes d'administration (`/auth/confirm-password`), comme sur le web.

**Notifications** : en temps réel par un relais tenu par le projet, voir l'ADR 0034.

**Hors ligne** : un film ou des épisodes copiés sur le téléphone. Il manque une route au serveur ; voir « Demandes au serveur ».

### Profils de lecture

Deux profils serveur, déclarés puis restreints par l'appareil comme `androidtv@1` :

- **`android-mobile@1`** : Media3, Matroska compris, HEVC et AV1 selon le décodeur ;
- **`ios@1`** : MP4 et HLS fMP4 seulement, H.264 et HEVC, sous-titres texte en WebVTT. Le Matroska est remis en HLS (copie sans réencodage) : AVPlayer ne le lit pas.

### Distribution et mises à jour

- **Android** : APK signé, publié avec le serveur, qui se met à jour lui-même comme la TV (`AppUpdate`). Le Play Store pourra venir plus tard.
- **iOS** : TestFlight, puis l'App Store. Apple seule met l'application à jour. Il faut un compte Apple Developer et un dépôt GitHub pour la CI macOS ; le dépôt n'a pas de remote aujourd'hui.

## Conséquences

- Un seul code pour les deux téléphones, et la logique de lecture partagée avec la TV : un correctif de choix de pistes vaut partout.
- La TV doit être déplacée et vérifiée sans régression : même APK à quelques kilo-octets près, mêmes tests, même démarrage à froid.
- iOS ne se construit que sur la CI : chaque essai coûte un aller-retour TestFlight. Les écrans se mettent au point sur Android d'abord.
- Le serveur gagne deux profils, l'enregistrement des appareils de notification et le hors-ligne.
- **Risque App Store** : Apple refuse les applications qui facilitent le téléchargement de contenus sans droits. Sur iOS, la page Téléchargements n'affichera pas BitTorrent, et le texte de la fiche App Store devra être relu avant soumission.

## Alternatives

- **Flutter** : un code pour Android et iOS, mais rien de partagé avec la TV ni le web, un moteur embarqué de 8 à 10 Mo, et une vidéo faible sans `media_kit` (libmpv) ou ponts natifs. Déjà écarté pour la TV (ADR 0023).
- **React Native** : pourrait reprendre le client d'API et les textes du web, rien de la TV ; mêmes limites vidéo, et une pile JavaScript de plus à tenir.
- **Deux applications natives (Compose et SwiftUI)** : rendu propre à chaque système, mais deux fois les écrans à écrire, et une logique de lecture à réécrire en Swift.
- **Le web en application installable (PWA)** : rien à construire, mais pas de lecture en arrière-plan fiable sur iOS, pas de hors-ligne pour de gros fichiers, et des notifications limitées.

## Demandes au serveur

| Demande | Effet |
| --- | --- |
| Profils `android-mobile@1` et `ios@1` | lecture directe adaptée à chaque téléphone |
| Exemption CSRF en `session_mode: "token"` | déjà demandée par la TV ; le mobile en a aussi besoin |
| Appareils de notification | voir l'ADR 0034 |
| Copies hors ligne | `POST /me/offline` : le serveur choisit entre l'original (si le profil le lit et que la taille passe) et une conversion en MP4 à la qualité demandée, produite par une tâche ; le fichier se télécharge avec reprise (`Range`). Droit `offline_allowed` par compte, fermé par défaut. La progression vue hors ligne est renvoyée au retour du réseau |
