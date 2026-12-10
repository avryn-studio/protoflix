# ADR 0063 — Mettre à jour les applications entre deux versions du serveur

- **Statut** : Accepté le 2026-12-10 par le propriétaire (« Accepter, construire »), avec la prise immédiate en automatique.
- **Date** : 2026-12-10

## Contexte

Une application TV ou téléphone ne se met à jour que depuis son propre serveur : `GET /api/v1/clients/android-tv` (et `android-mobile`) décrit l'APK que le paquet du serveur emporte dans `clients/`, et l'application le propose si son `versionCode` est plus haut (ADR 0023, 0033). Ce choix garde l'application au pas de l'API qu'elle appelle : elle n'est jamais en avance sur son serveur.

Le revers est apparu le 2026-12-07. La correction de la rangée « Continuer à regarder » (TV 0.2.17) n'atteindra les autres foyers qu'à la prochaine version du serveur. Le propriétaire : « il faut que ça puisse se mettre à jour normalement ». Il compte aussi publier plus tard sur le Play Store.

Ce qui existe déjà et sert ici :

- `updates.protoflix.club/stable/` : manifeste signé par la clé de versions, elle-même certifiée par la racine dans `keys.json` ; date d'expiration du manifeste, renouvelée chaque mois (ADR 0027, audit V1 8.1) ;
- le module `system.updates` : allumé par défaut en « me prévenir » depuis le 2026-12-10 (il était éteint), « automatique » sur choix de l'administrateur ;
- le dépôt officiel des modules, qui suit le même réglage.

## Décision

### Un canal des applications, à côté de celui du serveur

Pour chaque application, un manifeste signé : `stable/apps/<application>.json` et sa signature `.json.sig`, l'APK dans `stable/apps/<application>/<versionCode>/`. Les applications sont `android-tv` et `android-mobile`, les noms de l'API.

```json
{
  "platform": "android-tv",
  "package": "dev.protoflix.tv",
  "version_code": 19,
  "version_name": "0.2.17",
  "min_server": "1.1.0",
  "released_at": "2026-12-10T10:00:00Z",
  "expires": "2027-01-09T10:00:00Z",
  "notes": "…",
  "apk": { "url": "https://updates.protoflix.club/stable/apps/android-tv/19/protoflix-android-tv-0.2.17.apk", "sha256": "…", "size": 6812952 },
  "signer_sha256": "0b755fa8…"
}
```

- **Signé par la clé de versions**, avec un préfixe propre (`protoflix-app-update-v1`) : une signature de manifeste d'application ne vaut jamais pour un manifeste du serveur, ni l'inverse. Les clés sont celles du serveur : clés du binaire, plus la liste `keys.json` signée par la racine, avec ses révocations.
- **Expire comme celui du serveur** (30 jours). `renew-manifest.sh` renouvelle aussi les manifestes des applications.
- **`min_server`** : la plus ancienne version du serveur dont cette build a besoin. Le publieur la donne à chaque publication ; c'est elle qui remplace la garantie d'avant (« jamais en avance sur l'API »).

### Le serveur prend l'application, l'appareil la prend au serveur

L'application continue de ne parler qu'à son serveur, et ne change pas. C'est le serveur qui regarde le canal, en même temps que ses propres versions, avec le même module et le même réglage :

- **éteint** (sur choix de l'administrateur) : rien ne change, l'application suit le paquet du serveur ;
- **me prévenir** (par défaut depuis le 2026-12-10) : l'administration montre la nouvelle build ; un clic la prend ;
- **automatique** : elle est prise dès qu'elle est vue. Pas d'heures d'installation : rien ne s'arrête, et chaque appareil demande encore sa confirmation à l'écran.

Un serveur qui ne peut pas remplacer ses propres fichiers (image Docker sans son agent, lancement à la main) prend quand même les applications : il n'a besoin pour cela que de ses clés et de son dossier de données.

Avant de la prendre, le serveur vérifie, dans l'ordre :

1. la signature du manifeste, puis sa date ;
2. que la build est **plus récente** que celle du paquet et que celle déjà prise : jamais de retour en arrière ;
3. que **ce serveur est assez récent** (`min_server`), sinon la build est montrée comme « demande la version X du serveur » et n'est pas prise ;
4. la taille et l'empreinte SHA-256 du fichier téléchargé ;
5. **la signature de l'APK lui-même** (schémas v2 et v3 d'Android), et que son certificat est **celui fixé dans le code du serveur** pour cette application (TV `0b755fa8…`, téléphone `605c16ca…`, les empreintes publiées sur la page Télécharger), et celui que nomme le manifeste.

Le point 5 compte. Android refuse déjà une mise à jour signée par un autre certificat, mais pas une **première installation** : sans lui, un voleur de la clé de versions pourrait faire servir son APK aux nouveaux appareils de tous les serveurs. Avec lui, il lui faudrait aussi la clé de signature de l'application, qui ne quitte pas le PC du propriétaire. La vérification est écrite avec la bibliothèque standard (zip, x509, RSA, ECDSA), sans `apksig`.

La build prise est écrite dans `DATA_DIR/updates/clients/` (le dossier du paquet appartient à root), par fichier temporaire puis renommage. `GET /api/v1/clients/<application>` sert alors **la plus récente des deux**, celle du paquet ou celle prise. Une version du serveur qui emporte mieux reprend donc la main seule, et la build prise devenue plus ancienne est effacée.

### Publier une application seule

`deploy/package/publish-app.sh <tv|mobile> <dossier de l'APK> <version minimale du serveur>` :

1. lit `output-metadata.json` et vérifie les décodeurs FFmpeg (comme `build.sh`) ;
2. signe le manifeste avec `protoflix-release app-manifest`, qui vérifie d'abord la signature de l'APK avec le même code que les serveurs, contre le certificat de l'application, et refuse une build pas plus récente que celle du canal ;
3. envoie l'APK, puis le manifeste et sa signature, dans cet ordre ;
4. relit le manifeste depuis Internet.

`PUBLISH_DRY=1` s'arrête avant l'envoi, comme `publish.sh`. La page Télécharger du site suit : le script met à jour `site/src/data/apps.json` et copie l'APK pour `/fichiers/applications/`, puis le site se publie comme d'habitude (`docs/operations/site.md`).

### Le Play Store

Une application installée par le Play Store ne doit pas se voir proposer l'APK du serveur : Android le refuserait d'ailleurs, le Play Store signant avec sa propre clé dans la plupart des cas. Chaque application demande donc à Android qui l'a installée (`getInstallSourceInfo`, ou `getInstallerPackageName` avant Android 11) : si c'est `com.android.vending`, elle ne regarde pas son serveur et laisse le Play Store faire. L'APK du site et celui du serveur gardent leur chemin. Une variante de build sans le code de mise à jour reste possible plus tard, si le Play Store le demande.

## Conséquences

- Un correctif d'application atteint les serveurs dont les mises à jour sont actives en un jour au plus, puis leurs appareils à leur prochaine vérification, sans nouvelle version du serveur.
- Le serveur garde sa promesse : une application qui demande une API plus récente n'est pas servie.
- Un serveur dont les mises à jour sont éteintes ne change pas.
- Une publication d'application demande la clé de versions, comme une version du serveur, et la clé de signature de l'application.
- Une rotation du certificat d'une application (v3, lignée de certificats) demandera de changer l'empreinte fixée dans le code, donc une version du serveur. On l'accepte : elle est rare et se prépare.
- Le renouvellement mensuel porte désormais sur trois manifestes.

## Alternatives

- **L'application va chercher elle-même sur `updates.protoflix.club`** : elle sortirait de son serveur, verrait des builds qu'il ne sait pas servir, et chaque appareil appellerait le projet. Écartée.
- **Un seul manifeste pour toutes les applications** : publier une application obligerait à relire et resigner les autres. Écartée.
- **Faire confiance au seul manifeste (sans vérifier l'APK)** : suffit pour les mises à jour, pas pour les premières installations. Écartée.
- **Variante de build « Play Store » seulement** : demande deux builds à chaque version ; la question de l'installeur suffit aujourd'hui.
