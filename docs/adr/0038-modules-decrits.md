# ADR 0038 — Modules décrits : des modules faits sans code

- **Statut** : Proposé. Lots 1 à 4 du plan faits le 2026-11-08 (voir « État »). Décisions du §9 prises par l'utilisateur le 2026-11-08 (voir « Décisions de l'utilisateur »). Lots 5 et 6 (l'éditeur, sa logique, ses écrans et ses réglages) faits le 2026-11-08, sans l'essai d'utilisabilité. Lot 7 fait le 2026-11-08 : vérification, fiche du relecteur, service de soumission (ADR 0039) construit mais pas déployé, brouillons juridiques à faire relire.
- **Date** : 2026-11-08
- **Complète** : ADR 0024 (modules téléchargeables), dont il ajoute une quatrième famille ; ADR 0030 (surfaces), dont il reprend les blocs sans exception ; ADR 0022 (réglages typés).
- **Plan** : [plan-createur-de-modules.md](../design/plan-createur-de-modules.md).

## Contexte

L'utilisateur veut que n'importe qui crée un module ProtoFlix sans écrire de code, dans un éditeur visuel comme les blueprints d'Unreal Engine : des écrans, et une logique faite de cartes reliées. L'auteur l'essaie sur son serveur, puis le soumet pour vérification et publication dans un catalogue.

Ce qui existe le permet presque : le confinement et le courtier des modules externes (ADR 0024), les surfaces que la TV et le site dessinent sans mise à jour (ADR 0030), les réglages typés (ADR 0022), le dépôt signé. Il manquait un format pour décrire la logique, un moteur qui l'exécute, et un moyen de savoir ce qu'un tel module fait **sans relire de code**.

## Décision

### Une quatrième famille : le module décrit

| Famille | Exécute du code ? | Ce que l'auteur fournit |
|---|---|---|
| Intégré (ADR 0022) | Oui, dans le processus | — |
| Externe (ADR 0024) | Oui, confiné | Un programme |
| Ressource (ADR 0024) | Non | Des données |
| **Décrit** (cet ADR) | **Non : un programme officiel exécute ses données** | `manifest.json`, `graph.json`, `assets/` |

Un module décrit ne contient **aucun programme de son auteur**. Le **moteur officiel** `engine.blueprint` (`server/modules/blueprint`), écrit et signé par ProtoFlix, exécute son graphe. Le moteur tourne comme un module externe, **avec le confinement, le courtier et les limites de l'ADR 0024, sans exception** : un graphe ne peut rien faire qu'un module externe confiné ne pourrait faire, et beaucoup moins.

```
<id>/
  manifest.json      "engine": { "id": "engine.blueprint", "format": 1 }, pas de "program"
  graph.json         la logique
  assets/            les images des surfaces
```

Pourquoi un graphe exécuté plutôt que du code généré puis compilé : le plan (§2) le détaille. En bref, on relit un graphe borné dont chaque carte a un effet connu, ses capacités se **déduisent** au lieu de se déclarer, rien n'est compilé chez l'auteur, et une correction du moteur profite à tous les modules décrits. La limite est voulue : un besoin hors des cartes se traite par une carte nouvelle, pour tous, ou par un module codé.

### Le format `graph.json`, version 1

Schéma : [`api/blueprints/graph.schema.json`](../../api/blueprints/graph.schema.json). Catalogue des cartes, de leurs réglages et de leurs broches, que l'éditeur lira : [`api/blueprints/cards.json`](../../api/blueprints/cards.json), produit depuis le code. Exemples : `api/blueprints/examples/` ; graphes refusés : `api/blueprints/hostile/`.

```json
{
  "format": 1,
  "variables": [ { "name": "count", "type": "number", "scope": "subject", "default": 0 } ],
  "functions": [ { "name": "note_form", "outputs": [ { "name": "form", "type": "blocks" } ], "nodes": [], "links": [] } ],
  "nodes": [
    { "id": "ev", "card": "event.surface_render", "config": { "surface": "page" } },
    { "id": "txt", "card": "ui.text", "values": { "text": { "fr": "Bonjour", "en": "Hello" } } },
    { "id": "ret", "card": "return.page", "at": [320, 0] }
  ],
  "links": [ { "from": "ev.then", "to": "ret.exec" }, { "from": "txt.blocks", "to": "ret.blocks" } ]
}
```

- **Cartes** (`nodes`) : un `id`, une sorte (`card`), une configuration fixée à l'écriture (`config` : une surface, un hôte…), qui peut changer les broches de la carte, et des valeurs littérales pour les entrées sans lien (`values`). Un texte littéral peut s'écrire par langue ; le moteur prend celle de la personne, puis l'anglais, puis le français.
- **Liens** : d'une sortie vers une entrée, écrits `carte.broche`. Les liens d'**exécution** vont d'une sortie d'exécution (`then`, `true`, `body`…) vers l'entrée `exec` de la carte suivante, et donnent l'ordre des étapes. Les liens de **données** relient des types compatibles.
- **Cartes pures** (sans broche d'exécution : calculs, interface, lectures) : calculées quand une valeur est demandée, **de nouveau à chaque lecture**, comme dans les blueprints. Après « Garder une valeur », « Lire une valeur gardée » donne donc la nouvelle.
- **Événements** : chacun commence un fil d'exécution. Un fil se termine par une réponse (`return.*`) ou à la fin de ses liens.
- **Fonctions** : un sous-graphe avec une entrée (`function.entry`), des retours (`function.return`) et des paramètres typés, appelé par `function.call`.
- **Variables** typées, de portée `run` (une exécution), `subject` (gardée pour chaque personne, sous son pseudonyme) ou `module` (gardée pour tous).
- `comments` et `at` servent à l'éditeur et au relecteur ; le moteur les ignore.
- **Version** : `format` vaut 1. Un graphe d'un autre format est refusé, comme un module d'un autre protocole. Un champ inconnu fait refuser le graphe.

**Types** : `bool`, `number`, `text`, `date`, `list<T>`, `record` (champs nommés), `json` (opaque, lu d'un document), `item` (une œuvre du catalogue), `blocks` (du contenu de surface), `secret`. Les définitions de cartes utilisent aussi `any` (tout sauf un secret) et `T` (un type lié par ce qui est relié, le même pour toute la carte).

**Conversions** : seulement deux implicites, qui ne font rien perdre de sûr : n'importe quel type sauf un secret vers `any`, et un texte vers un secret. Tout le reste passe par la carte « Convertir », visible ; une conversion qui échoue est une erreur que « Essayer » peut rattraper. Un champ d'enregistrement se lit avec un type déclaré, et un champ d'un autre type est une erreur.

**Secrets** : un réglage `secret` donne une valeur de type `secret`. Aucune carte ne prend un secret, sauf : les en-têtes et le corps d'une requête HTTP, et « Texte secret à trous » (`Bearer {key}`), dont le résultat reste un secret. Il ne peut donc aller ni dans une adresse, ni dans une page, ni au journal, ni dans une valeur gardée, ni dans une comparaison : c'est vérifié sur le graphe, avant toute exécution. Dans le moteur, un secret ne s'imprime pas et refuse d'être encodé en JSON.

### Les cartes de la version 1

| Famille | Cartes |
|---|---|
| **Événements** | à l'affichage d'une surface, à une action de surface, au changement des réglages, à intervalle régulier (15 min au moins, 4 au plus), à la vérification du module ; réponses : page, message, relecture, ouvrir une page du module, ouvrir une œuvre, formulaire, état du module |
| **Flux** | séquence, si, selon, pour chaque élément, essayer, échouer |
| **Données** | texte (à trous, joindre, découper, remplacer, transformer, contient, égal, longueur, extraire, répéter, expression régulière, identifiant nouveau), nombre (calcul, arrondi, comparaison, lecture, écriture, durée), vrai/faux, choisir une valeur, est vide, convertir, date (maintenant, lire, écrire, décaler, écart), liste (faire, compter, prendre, ajouter, mettre bout à bout, partie, inverser, contient, filtrer, trier), enregistrement (faire, lire, écrire un champ), JSON (lire, chemin, éléments, écrire) |
| **Réseau** | requête HTTP ; lire du XML ; lire un flux RSS ou Atom |
| **Stockage** | lire, garder, effacer une valeur, lister les clés, par personne ou pour le module ; lire et changer une variable |
| **Réglages** | lire un réglage ; texte secret à trous |
| **Interface** | section, paragraphe, avertissement, état vide, liste, rangée de cartes, chiffres, boutons, formulaire, assembler ; ligne, carte, chiffre, bouton, champ, choix ; image du module, image d'une œuvre ; actions : action du module, ouvrir une page, ouvrir une œuvre, lire une œuvre |
| **Journal** | écrire au journal |
| **Fonctions** | entrée, retour, appel |

Il n'y a **pas de boucle « tant que »** ni de lien d'exécution qui revient en arrière : seul « pour chaque élément » répète, sur une liste bornée. Les expressions régulières sont celles de RE2 (`regexp` de Go) : leur temps reste proportionnel au texte, sans retour arrière exponentiel. Le XML ne connaît que les entités prédéfinies et celles du HTML : un document ne peut pas en définir qui grossiraient sans fin.

La carte **Requête HTTP** prend son hôte de deux façons seulement :

- **écrit dans l'adresse** : `https://api.example.org/v1/items/{id}?q={query}`. Le schéma est `https`, sans port ni utilisateur ; l'hôte est un nom public, jamais une adresse IP, `localhost`, `.local` ou `.internal`. Les `{trous}` ne peuvent être qu'après l'hôte, et leur valeur est échappée pour le chemin ou la requête : une donnée ne peut changer ni l'hôte ni la forme de l'adresse ;
- **lu dans un réglage** texte, l'adresse que l'administrateur a saisie, avec un chemin facultatif : c'est la capacité `network_configured` de l'ADR 0024, réseau local et HTTP compris. Un graphe n'utilise qu'un tel réglage.

Les cartes Événements et Interface couvrent chaque point d'entrée du protocole et chaque bloc des surfaces. Les points d'extension (sous-titres, recherche, débrideur) et les cartes ProtoFlix (lire le catalogue) viendront avec le lot 6, quand leurs capacités existeront.

### Ce que le serveur vérifie, sans relire de code

La même vérification (`server/internal/blueprint`, bibliothèque standard seule) sert au serveur, au moteur et, plus tard, à l'éditeur et au dépôt. Elle refuse, avec un code et la carte en cause :

| Code | Refus |
|---|---|
| `syntax`, `format`, `too_large` | forme, version, taille (1 Mio, 2 000 cartes, 6 000 liens, 64 fonctions, 128 variables, 16 Kio par littéral) |
| `unknown_card`, `config`, `pin`, `unlinked`, `type` | carte inconnue, réglage de carte invalide, broche inexistante, entrée obligatoire vide, types incompatibles |
| `cycle` | une boucle de liens d'exécution ou de données |
| `recursion` | une fonction qui s'appelle, directement ou non, ou des appels imbriqués sur plus de 8 niveaux |
| `secret_leak` | un secret ailleurs que dans une requête |
| `host` | un hôte que le serveur ne pourrait pas contrôler |
| `event`, `flow` | un événement en double ; une réponse d'un autre événement (une page rendue par une action) ; une valeur lue d'une carte qu'un autre événement exécute |
| `setting`, `surface` | un réglage ou une surface que le manifeste ne déclare pas ; une surface du manifeste que rien n'affiche |

Elle **déduit** ensuite ce que fait le graphe : ses hôtes, le réglage qui porte une adresse, les réglages et secrets lus, les surfaces et actions servies, s'il garde des données, ses minuteries. C'est ce que verra l'administrateur, et ce que le serveur compare au manifeste.

### Le manifeste porte une dépendance de moteur, et ne peut pas mentir

```json
"engine": { "id": "engine.blueprint", "format": 1 },
"capabilities": { "network_hosts": [ { "host": "api.example.org", "why": "son API" } ] }
```

- Un manifeste a un `program` ou un `engine`, jamais les deux. `engine.blueprint` est le seul moteur ; `format` est celui de `graph.json`.
- Au chargement, le serveur lit le graphe, le vérifie contre le manifeste et **recalcule les capacités**. Les hôtes de `network_hosts` doivent être exactement ceux du graphe, et `network_configured` nommer le réglage que lit le graphe. `network_raw` est interdit. Un manifeste qui en déclare plus ou moins est refusé (`le manifeste ne dit pas ce que fait le graphe`) : un auteur ne peut pas cacher un hôte, ni en annoncer un pour plus tard.
- Le serveur lance le moteur à la place d'un programme. Le moteur se présente comme moteur (`module.hello` avec `engine` et sans `module`) ; le serveur lui répond avec le module à exécuter : identifiant, version, graphe, réglages et surfaces du manifeste. Le moteur vérifie le graphe une seconde fois. Il ne lit donc aucun fichier du module : sous Landlock, il ne voit que son propre dossier et le dossier de données du module.
- La signature d'un module décrit publié couvre son manifeste, son graphe et ses images ; le moteur a la sienne. Les deux sont vérifiées avant chaque lancement.

### Budgets d'exécution

Chaque événement s'exécute dans un budget. Un dépassement arrête le fil, rend une erreur lisible (`module.check`, journal de l'administrateur, bloc `notice` de la surface), **n'est pas rattrapé par « Essayer »**, et rien de ce que le fil voulait garder n'est écrit.

| Limite | Valeur |
|---|---|
| Cartes exécutées ou calculées par événement | 10 000 |
| Temps | 1,8 s pour une surface ou une action (le serveur coupe à 2 s), 8 s pour la vérification et les réglages, 30 s pour une minuterie |
| Valeurs produites | 32 Mio environ par exécution ; un texte de 4 Mio, une liste de 10 000 éléments au plus |
| Requêtes HTTP | 20 par exécution (le courtier en limite 4 à la fois), réponse de 4 Mio au plus |
| Appels de fonctions imbriqués | 8 |
| Données gardées | 1 Mio par personne, 4 Mio pour le module, 1 000 clés par fichier, écrites à la fin d'une exécution réussie |

Le temps de 10 000 cartes est de l'ordre de la milliseconde : le budget arrête une boucle déguisée (des cartes pures qui se lisent deux fois chacune, 2³⁰ calculs) ou des boucles imbriquées longtemps avant qu'elles ne coûtent. Le confinement de l'ADR 0024 reste la seconde barrière.

### Les données d'un module décrit

Une valeur gardée ou une variable `subject` va dans un fichier par pseudonyme (`blueprint/subjects/<subject>.json`, le pseudonyme étant vérifié avant d'en faire un chemin), une variable `module` dans `blueprint/module.json`, le tout dans le dossier de données du module. Une exécution lit ces fichiers la première fois qu'elle en a besoin, prend les verrous de la personne puis du module (toujours dans cet ordre), et écrit en entier ce qui a changé, à la fin, si elle réussit. La purge du module efface tout, et le changement de pseudonymes qui l'accompagne (ADR 0030) rend le reste inutilisable. Quand un compte est supprimé, le moteur répond à `subject.forget` en effaçant le fichier de ce pseudonyme.

### Distribution et soumission

| Canal | Signature | Installation | Mention |
|---|---|---|---|
| **Développement** | aucune | dossier `PROTOFLIX_MODULES_DEV_DIR`, sur le serveur de l'auteur | « En développement » |
| **Fichier ou dépôt tiers** | aucune, ou la clé d'un dépôt tiers (ADR 0024) | par l'administrateur, après l'avertissement | « Non officiel » |
| **Catalogue communautaire** | clé de publication ProtoFlix, après vérification | depuis le catalogue, **jamais automatiquement**, avec l'accord de l'administrateur | « Communauté, vérifié par ProtoFlix » |

Le moteur, lui, vient toujours du dépôt officiel (ou, en développement, du même dossier que le module). Un module décrit d'une autre source s'exécute sur le moteur officiel : ce qui est non officiel, c'est son graphe, que les vérifications ci-dessus bornent quelle que soit sa source.

**Soumission (principe, lots 7 et 8)** : l'auteur exporte un `.pfmod` non signé. Une vérification automatique, la même que ci-dessus plus les essais d'exemple du module, s'exécute en quelques secondes ; un relecteur humain décide ensuite, aidé d'une fiche générée (hôtes et pourquoi, ce qui est affiché, ce qui est gardé, graphe annoté). Seule l'action d'un relecteur fait signer et publier par `pfrepo`. Un module communautaire ne prend jamais un identifiant officiel (`x.` comme les modules non officiels, ou un préfixe à décider). Les règles de contenu sont publiées. Les modules d'acquisition d'œuvres y sont admis s'ils sont validés par l'utilisateur (décision n°6 ci-dessous). D'ici le service de soumission, une soumission se fait à la main.

## État

### Lot 1 — format (2026-11-08)

`server/internal/blueprint` (format, cartes, vérification, analyse), `api/blueprints/graph.schema.json`, `cards.json`, exemples et 25 graphes hostiles. Les graphes d'exemple sont écrits en Go (`internal/blueprint/examples`) et comparés à leurs fichiers ; `go test ./internal/blueprint/examples -update` les réécrit. Chaque graphe hostile est refusé par la vérification avec son code, et les trois qui touchent la forme le sont aussi par le schéma.

### Lot 2 — moteur (2026-11-08)

`server/internal/blueprint/engine` (l'interpréteur à budget, sans accès propre : réseau, journal et horloge lui sont donnés) et `server/modules/blueprint` (le programme). Le graphe `exemple-surfaces` refait `exemple.surfaces` : le test compare leurs réponses, champ par champ, sur la même suite d'une cinquantaine d'appels (pages dans les deux langues, actions, deux personnes, marques, effacement). Les graphes hostiles à l'exécution (boucle déguisée, liste qui double, boucles imbriquées, 21 requêtes, attente sans fin, quota de données) sont arrêtés par le budget.

### Lot 3 — installation (2026-11-08)

- **Le moteur est un paquet du dépôt** (`"kind": "engine"`, identifiant `engine.blueprint`, `formats`) : il s'installe, se signe, se met à jour et revient en arrière comme un module, et seulement depuis le dépôt officiel, puisqu'un identifiant sans `x.` n'en vient jamais. Il paraît dans le catalogue, sans réglage, sans capacité et sans processus à lui : l'activer ne lance rien. `deploy/package/official-modules.sh … blueprint` le construit et le signe, comme les autres.
- **Un module décrit trouve son moteur à chaque démarrage** : un moteur installé après lui, ou mis à jour, sert au démarrage suivant sans redémarrer le serveur. Sans moteur, le module est indisponible et dit quoi installer. Avant chaque lancement, les fichiers du moteur sont comparés à leur signature, puis ceux du module.
- **Le manifeste qui ment est refusé partout** : au chargement du dossier de développement, à l'installation depuis un dépôt ou un fichier, et par `pfrepo` avant de signer.
- **Une archive peut porter `graph.json` et `assets/`**, en plus de `manifest.json` et `bin/`. Seul `bin/` est exécutable. Cela vaut aussi pour les images des modules externes, que les archives ne portaient pas encore.
- **Dossier de développement** : `deploy/package/dev-modules.sh` y pose un module décrit (son dossier) et le moteur (`blueprint`). Un moteur du dossier sert ses modules décrits ; sinon, celui du dépôt.

Testé : sous Windows, la lecture, les manifestes qui mentent (9 cas), l'accueil du moteur ; dans Docker (`--cpus 2 --memory 2g`, compte non privilégié), le vrai moteur lancé par `module-exec` depuis le dossier de développement, puis depuis un dépôt signé, avec un moteur modifié sur le disque qui ne démarre plus.

### Lot 4 — réseau (2026-11-08)

Les cartes Requête HTTP, Lire du XML et Lire un flux RSS ou Atom (RSS 2.0, RSS 1.0, Atom ; UTF-8 et Latin-1). Le module `x.rss_accueil` (`api/blueprints/examples/rss-accueil`), fait de 62 cartes, montre un flux dans une rangée de l'accueil et sur une page, et vérifie qu'il répond. Essayé contre un faux serveur : par l'interpréteur, puis confiné, où le courtier refuse une autre adresse que celle réglée. Les en-têtes et le corps reçoivent les secrets ; l'adresse jamais.

**Non fait, limites :**

- **Rien n'est publié** : ni le moteur, ni un module décrit, sur `modules.klarvi.fr`.
- Le moteur n'a pas été essayé sur le Pixel (arm64), seulement compilé pour lui.
- Les surfaces d'un module installé depuis le dépôt passent par le registre des surfaces (session « Architecture création ») : l'essai de bout en bout dans le site et la TV reste à faire avec lui.
- Une mise à jour du moteur ne relance pas les modules décrits qui tournent : ils prennent la nouvelle version à leur prochain démarrage.
- Les points d'extension (sous-titres, recherche, débrideur) et la lecture du catalogue ne sont pas encore des cartes (lot 6).

### Lot 5 — éditeur, logique (2026-11-08)

L'éditeur est dans l'administration de chaque serveur (décision n°1) : **Modules → Créer un module** (`/admin/modules?vue=studio`). Il est fait en SVG et React, **sans dépendance** (décision n°5) : la page pèse 12 Kio compressée et laisse le premier chargement du site inchangé.

- **Brouillons gardés par le serveur**, dans `DATA_DIR/blueprints/drafts` (200 au plus, 2 Mio chacun), enregistrés un instant après chaque changement. Un module fait ici a un identifiant en `x.` : il n'est pas officiel.
- **Canevas** : palette par famille avec une recherche, cartes déplacées à la souris ou aux flèches, liens faits en choisissant une sortie puis une entrée. Seules les entrées d'un type compatible s'allument, et le serveur reste le juge. Zoom, rangement des cartes, annulation et rétablissement (Ctrl+Z, Ctrl+Y).
- **Clavier et lecteurs d'écran** : chaque carte et chaque broche est un bouton nommé (« Entrée text (text) de Paragraphe »), une carte se déplace aux flèches et se retire avec Suppr.
- **Vérification en direct** : à chaque changement, `POST /admin/blueprints/check` rend les broches de chaque carte, même tant que le graphe ne passe pas, la première raison du refus (avec la carte en cause), et ce que le module demandera. Les capacités du manifeste suivent le graphe : l'auteur dit seulement pourquoi chaque hôte est contacté.
- **Fonctions et variables** : une fonction s'ouvre sur son propre canevas ; ses paramètres s'écrivent « nom: type ».
- **Essai pas à pas** (`POST /admin/blueprints/trial`) : un événement avec des entrées d'exemple et des réglages d'essai. Le résultat donne chaque carte exécutée ou calculée, dans l'ordre, avec ses sorties ; le canevas montre la carte de l'étape et ses valeurs sur les liens. « Prochain arrêt » saute à la carte marquée suivante. Le journal, les requêtes (hôte et chemin, jamais la requête) et la réponse du module s'affichent. **Un secret n'est jamais rendu** (`••••`).
- **L'essai s'exécute dans le processus du serveur**, pas sous confinement : le graphe est celui de l'administrateur, en cours d'écriture, et il garde les budgets du moteur. Il n'atteint que ce que son graphe déclare, par le même client restreint que le courtier, et ce qu'il garde va dans un dossier propre au brouillon. Installé, le module tourne confiné comme les autres.
- **Installation** : le brouillon devient un fichier `.pfmod` non signé, que le magasin de modules installe comme n'importe quel fichier, après l'avertissement d'un module non officiel (ADR 0024). Il peut aussi s'exporter.

**Essayé dans le navigateur** (serveur Windows, données jetables) : le module « flux RSS en rangée d'accueil » refait de bout en bout dans l'éditeur, soit 11 cartes, une variable, un réglage et un écran. Vérification passée, essai pas à pas contre un faux flux, installation confirmée. Le module apparaît dans le catalogue, « Non officiel », et indisponible sous Windows, faute de confinement ; son exécution confinée est couverte par les essais Linux des lots 3 et 4. Cet essai a corrigé un défaut : une carte sans entrée recevait `null` au lieu d'une liste et faisait tomber le canevas.

**Non fait, limites :**

- Pas de mini-carte, de commentaires sur le canevas ni de groupes ; pas de copier-coller entre graphes.
- Le concepteur des réglages et des écrans reste un formulaire simple, sans aperçu web ni TV : c'est le lot 6.
- Les points d'arrêt rejouent un essai déjà fait : l'exécution ne s'arrête pas réellement en cours de route.
- Pas encore d'essai d'utilisabilité avec quelqu'un qui découvre l'outil (lot 6), ni d'essai sur tablette.

### Lot 6 — éditeur, écrans et réglages (2026-11-08)

- **Concepteur de réglages** : pour chaque réglage, la clé, le libellé, l'aide, le type, s'il est obligatoire, et ce que le type permet : une valeur par défaut, des bornes, des choix « valeur | libellé ». L'ordre se change, et un secret n'a jamais de valeur par défaut. À côté, **« Ce que verra l'administrateur »** dessine les réglages et les capacités avec les composants mêmes de la fiche d'un module (`ModuleParts`) : l'auteur voit ce qu'on lui demandera d'accepter.
- **Images** : un brouillon garde ses images, des PNG, JPEG ou WebP reconnus à leurs octets (512 Kio et 32 images au plus). La carte « Image du module » les propose dans une liste. Elles comptent dans la vérification et partent dans le paquet du module.
- **Aperçu des écrans**, dans les deux clients et les deux langues, pour un administrateur ou un membre :
  - La surface est rendue par un essai. Sa réponse passe par la vérification même du serveur (`surfaces.Preview`), puis par les blocs mêmes du site (`features/surfaces`, `Blocks`) : l'aperçu montre ce que les clients recevraient, images comprises.
  - Les actions s'y essaient aussi : un message, une relecture, une autre page ou un formulaire suivent, et une confirmation est demandée avant une action qui en veut une.
  - **La TV n'a pas de rendu dans le site** : son aperçu montre les mêmes blocs dans un écran 16/9, avec un texte plus grand, et le dit. La TV dessine les blocs avec son propre design (ADR 0030).
- **Les cartes de points d'extension ne sont pas faites.** Le plan les prévoit « si leurs capacités sont prêtes », et elles ne le sont pas : chaque point d'extension répond à un seul module nommé (`debrid.megadebrid`, `search.torznab`, `subtitles.opensubtitles`, ADR 0024), et pas à une capacité qu'un module décrit pourrait demander. Il faudra d'abord en faire des capacités, avec leur contrôle par le courtier.
- La bibliothèque du canevas reste la nôtre : SVG et React, sans dépendance (décision n°5). La page de l'éditeur pèse 15 Kio compressée.

**Essayé dans le navigateur** (serveur Windows, données jetables) :
- le concepteur de réglages, et la vue de l'administrateur ;
- une image envoyée, puis une image fausse refusée ;
- l'image liée à la carte de la rangée, puis visible dans l'aperçu web et TV de la rangée d'accueil RSS.

**Non fait, limites :**

- **L'essai d'utilisabilité du plan** : un module fait de bout en bout par quelqu'un qui découvre l'outil. Il demande une personne ; il n'est pas fait.
- Les aperçus ne montrent pas l'image d'une œuvre du catalogue (`item_id`) : il faudrait un compte et des œuvres réelles dans l'essai.
- Les blocs de la version 2 (en-tête, onglets, recherche, graphiques…) n'ont pas encore de cartes : les modules décrits produisent les blocs de la version 1, que tout client dessine.

### Lot 7 — soumission (2026-11-08)

- **Vérification automatique partagée** (`server/internal/blueprint/review`) : la même dans l'éditeur, dans `pfrepo review` et, demain, dans le service de soumission. Sur le fichier `.pfmod`, elle ne contacte rien, sauf le DNS quand on le lui demande (`-hosts`).
  - **Refus** : forme, version, budgets, hôtes, secrets, manifeste qui ment, un programme dans le paquet, un identifiant sans `x.`, une image fausse ou trop lourde, un écran qui dépasse un budget ou dont la page serait refusée par le serveur.
  - **À regarder** : pas de description, une carte qu'aucun événement n'exécute, une image inutilisée, un hôte qui ne répond pas au DNS, un écran qui échoue hors ligne, un module d'acquisition (décision n°6).
  - **Pour information** : l'adresse réglée par l'administrateur, les secrets lus, les écrans qui ont besoin du réseau.
- **Fiche du relecteur**, en Markdown :
  - ce que le module contacte et pourquoi ;
  - ce qu'il demande, montre et garde ;
  - sa logique, événement par événement et fonction par fonction, chaque carte dite en clair (« Requête HTTP : GET l'adresse du réglage feed_url ») ;
  - l'essai de ses écrans hors ligne, et ce qu'il reste à essayer sur un serveur.
- **Dans l'éditeur** : « Vérifier pour soumettre » montre le verdict, les remarques et la fiche, avec l'export du module et de la fiche. `POST /admin/blueprints/drafts/{id}/review`.
- **`pfrepo review [-hosts] [-sheet fiche.md] [-json] module.pfmod`** pour le relecteur, qui échoue sur un refus.
- **Le service de soumission est construit, pas déployé** : [ADR 0039](0039-service-de-soumission.md).
  - `pfsubmit` reçoit les modules et les vérifie à l'arrivée ; l'auteur suit la relecture sur sa page et par courriel.
  - Le relecteur décide avec `pfrepo community`, qui refait la vérification sur son poste avant d'accepter.
  - Les conditions des auteurs et la politique de confidentialité sont en brouillon, à faire relire par l'avocat avant l'ouverture.
  - Le déploiement sur OVH attend l'accord de l'utilisateur.

**Non fait, limites :**

- Les messages des remarques sont en anglais, comme ceux de la vérification du graphe ; seule la fiche est en français. Il faudra les traduire par leur code.
- Les essais hors ligne n'exercent pas les actions : il leur faudrait des valeurs de formulaire. C'est au relecteur de les essayer.

## Alternatives

| Option | Pour | Contre | Décision |
|---|---|---|---|
| Générer du Go et le compiler | Aucune limite | Relire du code ; une chaîne de compilation par architecture ; capacités déclarées à la main | Écarté (plan §2) |
| Un langage de script (Lua, JavaScript, Starlark) | Familier aux développeurs | Ce n'est plus « sans code » ; les capacités ne se déduisent plus ; un interpréteur de plus | Écarté |
| WebAssembly | Isolation forte | Il faut toujours écrire et compiler du code | Écarté pour cet usage |
| Exécuter le graphe dans le processus du serveur | Pas de moteur à distribuer | Le graphe vient d'un tiers : il doit rester confiné comme le reste | Écarté |
| Le moteur dans le binaire du serveur, lancé confiné | Pas de dépendance à installer | Le moteur se met à jour avec le serveur seulement ; ADR 0024 veut des modules mis à jour seuls | Écarté |
| Transmettre le graphe par un fichier lisible du moteur | Simple | Élargit ce que Landlock laisse lire ; le moteur pourrait lire autre chose que ce que le serveur a vérifié | Écarté : le graphe vient dans la réponse à `module.hello` |

## Conséquences

- (+) Un module se fait sans code, et ce qu'il peut faire se lit dans son graphe, pas dans sa déclaration.
- (+) Les modules décrits n'ajoutent rien à ce que le confinement doit tenir : c'est le même programme officiel.
- (+) Une correction du moteur profite à tous les modules décrits, sans republier aucun d'eux.
- (−) Un vocabulaire de cartes à faire grandir version par version, et à garder rétrocompatible : un format nouveau demande un moteur qui lit aussi les anciens.
- (−) Un moteur à publier pour chaque architecture, dont tous les modules décrits dépendent.
- (−) Les valeurs pures recalculées à chaque lecture surprennent un auteur qui pense en variables ; l'éditeur devra le montrer (valeur sur chaque lien, pas à pas).

## Décisions de l'utilisateur (2026-11-08)

Les décisions du §9 du plan, transmises par la session « Idées de nouveaux modules » avec ses mots :

1. **Éditeur** : « Dans l'administration », celle de chaque serveur ProtoFlix. Pas de Studio en ligne.
2. **Catalogue communautaire** : « Peut être dans le même dépôt, mais validé par moi depuis mon interface que j'aurais par la suite lié au site vitrine ». Le même dépôt que les modules officiels, avec une mention « Module communautaire » visible partout, et peut-être plus tard une notation en étoiles.
3. **Relecture** : « Moi, et au plus vite possible, mais ça peut être aléatoire ». Elle se fera dans un **espace de gestion** destiné à l'utilisateur et au personnel de ProtoFlix, un service à part, qui n'existe pas encore (le site vitrine et une application mobile viendront aussi). **Aucun délai de relecture n'est annoncé.**
4. **Service de soumission** : hébergé sur le serveur OVH, à côté du dépôt (« Oui »), sans toucher aux services Klarvi de cette machine. Aucun déploiement sans son accord explicite, chaque fois.
5. **Bibliothèque du graphe** : « Non, tout faire nous même. » Aucune bibliothèque pour le canevas, ni React Flow ni une autre : tout est fait en SVG et React, et aucune dépendance n'est plus proposée pour cela.
6. **Modules d'acquisition** : « Non, s'il est validé par moi, il peut être dans le catalogue communautaire ». Ils sont admis s'il les valide. **L'avis d'avocat de l'ADR 0024 (décision n°3) n'est pas rendu ; le risque juridique lui a été rappelé. La décision et sa responsabilité sont les siennes.**
