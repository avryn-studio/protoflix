# ADR 0022 — Catalogue de modules (« apps » de l'administration)

- **Statut** : Accepté (cadre implémenté au lot 2e, 2026-11-05)
- **Date** : 2026-11-05
- **Voir aussi** : [ADR 0024](0024-modules-telechargeables.md) (proposé), pour des modules téléchargeables en plus des modules intégrés

## Contexte

L'utilisateur veut un catalogue d'« apps » dans l'administration, pour « composer son ProtoFlix » : le système de téléchargement, le connecteur Mega-Debrid, la TV en direct (Freebox, tuners, IPTV) et plus tard la musique sont activés ou désactivés à la demande.

Deux exigences s'opposent :

- une composition libre ;
- le principe du brief (§15.4) : **le serveur n'exécute jamais de code téléchargé**, et la sécurité d'un serveur exposé à Internet.

## Décision

### V1 : des modules intégrés, activables

- Un **module** est une fonctionnalité optionnelle **compilée dans le binaire**, déjà relue et testée comme le reste du serveur. Le catalogue liste ces modules ; l'administrateur les **active**, les **configure**, les **désactive** et peut **effacer leurs données**.
- **Rien n'est téléchargé ni exécuté depuis l'extérieur.** Une version de ProtoFlix apporte un ensemble de modules ; mettre ProtoFlix à jour met les modules à jour.
- Premiers modules :

| Identifiant | Nom | Dépend de | Défaut |
|---|---|---|---|
| `downloads` | Téléchargements (HTTP, BitTorrent) | — | désactivé |
| `debrid.megadebrid` | Connecteur Mega-Debrid | `downloads` | désactivé |
| `livetv.freebox` | TV Freebox | — | désactivé (ADR 0021) |
| `livetv.iptv` | Listes IPTV / XMLTV | — | désactivé |
| `music` | Musique | — | planifié, absent du catalogue tant qu'il n'existe pas côté serveur |

### Manifeste (déclaré dans le code)

Chaque module déclare un manifeste. Le catalogue l'affiche, et il fixe ce que le module a le droit de faire :

```go
type Manifest struct {
    ID          string        // stable, ex. "debrid.megadebrid"
    Name        Text          // fr/en
    Description Text
    Category    string        // "acquisition", "live_tv", "metadata", "music"
    Support     SupportLevel  // validated | experimental (même vocabulaire que les capacités)
    Requires    []string      // autres modules
    // Capacités déclarées, montrées à l'admin avant l'activation et
    // vérifiées dans le code (les tests d'architecture l'imposent) :
    Network     []NetworkUse  // ex. {Host: "mega-debrid.eu", Why: "API du service"}
    Listens     []PortUse     // ex. port BitTorrent entrant (si réglé)
    Processes   []string      // ex. "ffmpeg"
    Storage     []string      // ex. "DATA_DIR/live (segments temporaires)"
    Settings    []Setting     // schéma des réglages (type, défaut, bornes, secret ou non)
}
```

- Les **réglages** sont décrits par un petit schéma typé : booléen, entier borné, texte, liste de choix, secret. L'interface d'administration peut ainsi afficher un formulaire générique. Les réglages non secrets sont stockés dans la table `settings` (clé `module.<id>.<réglage>`) ; les secrets sont chiffrés avec `secretbox` et ne sont jamais renvoyés au client.
- **États** : `disabled`, `enabled`, `needs_setup` (activé mais non configuré, par exemple sans jeton Mega-Debrid ou sans appairage Freebox), `error` (dernier contrôle de santé en échec, avec message), `unavailable` (prérequis absent, par exemple FFmpeg introuvable).

### Comportement

- **Désactivé** : ses routes répondent `403 module_disabled`, ses jobs ne sont plus planifiés (les jobs en cours sont annulés), ses tâches de fond s'arrêtent, il ne fait aucun appel réseau. **Ses données sont conservées.**
- **Activation** : les dépendances doivent être actives (sinon `409 module_dependency`). Désactiver un module dont d'autres dépendent les désactive aussi, après confirmation.
- **Effacer les données** : action distincte, confirmée et auditée. Elle supprime les tables ou fichiers propres au module, mais jamais les médias déjà importés dans les bibliothèques (principe « la bibliothèque est sacrée »).
- Les droits par compte restent dans les politiques : par exemple, `downloads_allowed` n'a d'effet que si le module `downloads` est actif.

### API

- `GET /api/v1/modules` (tout compte connecté) : identifiants des modules actifs, pour que les clients affichent ou masquent les entrées de navigation.
- `GET /api/v1/admin/modules` : le catalogue complet (manifestes, état, santé, dépendances).
- `GET /api/v1/admin/modules/{id}` et `PATCH /api/v1/admin/modules/{id}` `{ enabled?, settings? }` : un secret s'écrit sans jamais se relire.
- `POST /api/v1/admin/modules/{id}/purge` : efface les données, avec un en-tête de confirmation.
- Événement SSE `modules.updated` (audience : admins ; les clients rechargent `GET /api/v1/modules`).

### Implémentation

- Un paquet `internal/modules` : registre, persistance de l'état, contrôle des dépendances. Chaque service renvoie lui-même `module_disabled`, après ses contrôles de droits (voir « Socle terminé »).
- Chaque module fournit son manifeste, ses routes (enregistrées sous condition), ses handlers de jobs et ses jobs récurrents, et un `Health(ctx)`.
- Le code existant de la TV (`internal/livetv`) devient le module `livetv.freebox` sans changer d'architecture.

## État de l'implémentation (lot 2e)

Fait :

- `internal/modules` : registre, état (`disabled`, `needs_setup`, `error`, `unavailable`, `enabled`) et dépendances ;
- réglages typés et validés, secrets chiffrés avec `secretbox` et jamais relus ;
- vérification immédiate après un changement, événement `modules.updated` ;
- API `GET /api/v1/modules`, `GET /api/v1/admin/modules`, `GET` et `PATCH /api/v1/admin/modules/{id}`.

Premier module : `metadata.tmdb`.

## Socle terminé (2026-11-07)

- **Purge** : `POST …/purge`, avec l'en-tête `X-Confirm-Purge` qui répète l'identifiant du module, sur un module désactivé (`409 module_enabled` sinon). Elle est inscrite au journal d'audit avant d'effacer quoi que ce soit, puis efface les données du module et ses réglages, secrets compris. Elle ne touche jamais aux bibliothèques.
- **`module_disabled` sans middleware (changement de décision)** : chaque service répond lui-même, après ses contrôles de droits. Un middleware placé avant eux aurait remplacé un `403 forbidden` ou `remote_access_denied` par `module_disabled`, et donc dit à un compte refusé l'état d'un module qui ne le regarde pas.
- **TV** : `livetv.freebox` et `livetv.iptv` sont dans le catalogue. Une source désactivée n'a plus de flux, plus de chaînes, plus aucun appel réseau, et ses tâches récurrentes ne font rien. Ses données restent.
- **Mise à jour** : la migration 31 active ces modules là où une source existe déjà, pour que personne ne perde sa TV. Sur un serveur neuf, ils sont désactivés.
- **Tâches récurrentes** : elles restent planifiées mais ne font rien pour une source désactivée, plutôt que d'être retirées de la file comme le prévoyait cet ADR.

## Fonctions du serveur (2026-11-08)

Un module est **facultatif** : téléchargements, débrideurs, sources TV, modules tiers. Ce dont tout serveur a besoin n'est pas dans le catalogue, et se règle là où on s'en sert : les mises à jour sur leur écran (`/admin/updates`, ADR 0027), TMDB et MusicBrainz parmi les **sources de métadonnées** (`/admin/metadata-sources`).

Elles gardent les garanties d'un module, parce qu'elles en gardent la mécanique (`Manifest.Core`) : désactivées tant que l'administrateur n'a pas dit oui, hôtes contactés affichés avant l'activation, secrets chiffrés et jamais renvoyés, vérification aussitôt après un changement, effacement des réglages sur confirmation. Leurs réglages restent rangés sous `module.<id>.*` : le changement n'a demandé aucune migration, et une installation existante garde sa clé TMDB et ses heures de mise à jour. Sous `/admin/modules`, leurs identifiants répondent 404, et un module installé ne peut pas prendre leur identifiant.

## Extensions tierces : voir l'ADR 0024

Les modules écrits par d'autres sont traités par l'[ADR 0024](0024-modules-telechargeables.md) : **hors processus**, signés et confinés, par une API restreinte, avec des capacités montrées à l'administrateur. Jamais de chargement de code dans le processus serveur (`plugin` Go, scripts). Le confinement remplace le compte dédié envisagé ici, que le service ne peut pas créer sans privilège.

## Alternatives

- **Plugins Go (`plugin`) ou scripts embarqués** : ils exécuteraient du code non relu dans le processus qui détient la base et les secrets. Écarté.
- **Tout toujours actif** : contraire au souhait de composer son serveur, et à la réduction de la surface d'attaque (un module inutilisé ne doit ni écouter, ni appeler l'extérieur).

## Conséquences

- (+) Composer son serveur sans risque d'exécuter du code étranger. Un module désactivé n'expose ni route, ni port, ni appel sortant.
- (+) Le catalogue rend visibles les capacités de chaque module (réseau, ports, processus) avant l'activation : c'est le principe « des capacités honnêtes ».
- (−) Ajouter un module demande une nouvelle version de ProtoFlix.
