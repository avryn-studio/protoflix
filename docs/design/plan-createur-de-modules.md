# Plan — Créer un module sans coder

Plan demandé par l'utilisateur le 2026-11-08. Le but final : n'importe qui crée un module ProtoFlix sans écrire de code, dans un éditeur visuel comme les blueprints d'Unreal Engine. Il dessine les écrans de son module et sa logique en reliant des cartes. Il l'essaie sur son propre serveur, puis il peut l'envoyer pour vérification. Accepté, le module est publié dans le catalogue.

Ce document fixe la cible, les choix à faire et l'ordre des travaux. Les décisions structurantes passent ensuite dans un ADR, au premier lot.

## 1. Ce qui existe déjà

| Brique | Où | Rôle dans ce plan |
| --- | --- | --- |
| Modules externes confinés (Landlock, seccomp), protocole JSON, courtier réseau | ADR 0024, `internal/modules/external`, `docs/api/module-protocol.md` | Le moteur d'un module visuel tourne comme n'importe quel module, avec les mêmes garde-fous |
| Capacités déclarées (`network_hosts`, `network_configured`…) | ADR 0024 | Ce qu'un module visuel peut faire se déduit de ses cartes et s'affiche avant l'installation |
| Réglages typés d'un module (`bool`, `int`, `text`, `choice`, `secret`) | ADR 0022 | Le formulaire de réglages d'un module visuel |
| Surfaces : blocs affichés par la TV et le site sans mise à jour | ADR 0030, `api/surfaces/schema.json` | Les écrans d'un module visuel, sans exception : aucun code n'atteint un client |
| Points d'extension (débrideur, client de téléchargement, recherche, sous-titres) | `internal/debrid/remote`, `internal/transfer`, `internal/indexsearch`, `internal/subtitles` | Ce qu'un module visuel peut fournir au serveur, en plus de ses écrans |
| Dépôt signé, modules non officiels préfixés `x.`, dossier de développement non signé | ADR 0024, `pfrepo`, `modules.klarvi.fr` | Les trois façons de distribuer un module visuel |
| Pseudonyme `subject` par module et par compte | `internal/modules/subject` | Les données par personne d'un module visuel, sans identité |

**Conclusion :** il manque l'éditeur, un format pour décrire la logique, un moteur qui l'exécute, et le parcours de soumission. Le confinement, l'affichage, les réglages et la distribution existent déjà.

## 2. Le principe : un module visuel est une donnée, pas un programme

Un module visuel ne contient **aucun code compilé par son auteur**. Il contient :

- `manifest.json`, généré par l'éditeur : identité, réglages, surfaces, capacités ;
- `graph.json` : la logique, c'est-à-dire des cartes et leurs liens, dans un format versionné ;
- `assets/` : les images.

Un **moteur officiel**, écrit et signé par ProtoFlix, exécute ce graphe. C'est le programme du module, le même pour tous les modules visuels, et il tourne confiné comme les autres.

**Pourquoi ce choix plutôt que générer du Go et le compiler :**

| | Graphe exécuté par un moteur officiel (retenu) | Code généré puis compilé |
| --- | --- | --- |
| **Vérification** | On relit un graphe borné : chaque carte a un effet connu et limité | On relirait du code, comme pour n'importe quel module |
| **Sécurité** | L'auteur ne peut rien faire hors des cartes. Les capacités se déduisent des cartes, elles ne se déclarent pas à la main | Tout ce que Go permet, sous confinement seulement |
| **Construction** | Rien à compiler chez l'auteur ni au dépôt | Une chaîne de compilation par architecture |
| **Mises à jour** | Le moteur se met à jour seul, et tous les modules visuels en profitent | Chaque module serait recompilé |
| **Limites** | Ce que les cartes permettent, et rien d'autre | Aucune |

La limite est voulue : un besoin hors des cartes se traite par une **nouvelle carte**, ajoutée au moteur pour tous, ou par un module codé classique.

Ce choix ouvre une **quatrième famille** dans l'ADR 0024, à côté des modules intégrés, des modules externes et des ressources : le **module décrit**. C'est une donnée signée, exécutée par un programme officiel.

## 3. Le graphe

### 3.1 Forme

Le graphe s'inspire des blueprints :

- Les **cartes** (nœuds) ont des **broches** typées : entrées et sorties de données, et broches d'exécution pour l'ordre des étapes.
- Les **liens** relient une sortie à une entrée de même type, ou d'un type convertible, avec une conversion explicite et visible.
- Chaque **événement** est le point d'entrée d'un fil d'exécution. Une **fonction**, ou sous-graphe, se réutilise. Les **variables** sont typées et ont une portée : le temps d'une exécution, par personne (`subject`), ou pour tout le module.

Les types : `bool`, `number`, `text`, `date`, `list<T>`, `record` (objet à champs déclarés), `json` (opaque), `item` (une œuvre ProtoFlix), `blocks` (du contenu de surface), `secret` (jamais affichable ni journalisable).

`graph.json` porte une `version` de format. Le moteur refuse un graphe d'une version qu'il ne connaît pas, comme le serveur refuse un protocole inconnu.

### 3.2 Les familles de cartes (version 1)

| Famille | Cartes | Notes |
| --- | --- | --- |
| **Événements** | à l'affichage d'une surface, à une action de surface, au changement des réglages, à intervalle régulier (15 min au moins), à la vérification du module | Un événement par point d'entrée du protocole. Les points d'extension s'ajoutent au lot 6 |
| **Flux** | séquence, si/sinon, selon (switch), pour chaque élément (borné), essayer/en cas d'erreur, retourner | Pas de boucle « tant que » : seulement des parcours de listes bornées |
| **Données** | texte (joindre, découper, remplacer, format), nombre, date, liste (filtrer, trier, prendre, compter), enregistrement (lire et écrire un champ), JSON (lire un chemin), expression régulière (avec un temps limité) | Toutes pures et sans effet |
| **Réseau** | requête HTTP (méthode, adresse, en-têtes, corps), lire du JSON, lire du XML ou du RSS | L'hôte doit être littéral ou venir d'un réglage `network_configured` : la capacité se déduit du graphe |
| **Stockage** | lire, écrire et effacer une valeur, par personne ou pour le module | Dans le dossier de données du module, avec un quota |
| **Réglages** | lire un réglage | Un secret ne sort que vers une broche `secret`, qui ne peut aller que dans un en-tête ou un corps de requête |
| **ProtoFlix** | lire une œuvre du catalogue (si la capacité `catalog.read` est accordée), proposer un résultat à un point d'extension | Au lot 6, quand les capacités existent côté serveur |
| **Interface** | construire chaque bloc de surface (`section`, `list`, `cards`, `stats`, `text`, `actions`, `form`, `empty`, `notice`), et chaque résultat d'action (`toast`, `refresh`, `open_surface`, `open_item`, `form`) | Ce qui sort est validé contre le schéma des surfaces |
| **Journal** | écrire une ligne pour l'administrateur | Sans secret, puisque le type l'interdit |

### 3.3 Limites d'exécution

Un graphe est exécuté par un interpréteur à budget :

- au plus N cartes exécutées par événement (par exemple 10 000) ;
- au plus T secondes par exécution (2 s pour une surface, 30 s pour une tâche planifiée) ;
- une mémoire bornée pour les variables ;
- au plus 20 appels réseau par exécution ;
- au plus 8 niveaux d'appels de fonctions imbriqués.

Un dépassement arrête l'exécution, rend une erreur lisible à l'éditeur et à l'administrateur, et ne touche jamais le serveur, qui est protégé par le confinement en plus.

## 4. L'éditeur

### 4.1 Où il vit

Je recommande l'option A au départ, puis l'ajout de l'option B pour les auteurs sans serveur.

| Option | Pour | Contre |
| --- | --- | --- |
| **A. Dans le site d'administration de chaque serveur** | L'auteur essaie son module sur son serveur, avec ses propres données, sans rien installer | L'éditeur est livré avec le serveur |
| B. Un site « Studio » à part, en ligne | Pas besoin d'avoir un serveur pour commencer | Un service de plus à héberger, et l'essai réel demande un serveur quand même |

### 4.2 Ce qu'on y fait

1. **Identité :** nom, description, catégorie, icône et images.
2. **Réglages :** un formulaire construit visuellement (type, libellé, aide, valeur par défaut, obligatoire).
3. **Écrans (surfaces) :** choix de l'emplacement (page du menu, rangée d'accueil, section de fiche, bouton de fiche, lecteur), des clients et du public. Un aperçu montre le rendu web et TV avec des données d'exemple.
4. **Logique :** le canevas de cartes. On y trouve une palette par famille, une recherche de carte, des liens typés qui refusent ce qui ne se branche pas, des commentaires et des groupes, le zoom, une mini-carte, l'annulation et le rétablissement, le copier-coller entre graphes, et des fonctions réutilisables.
5. **Essai :**
   - lancer un événement avec des entrées d'exemple ;
   - suivre l'exécution carte par carte, avec la valeur sur chaque lien ;
   - voir le journal, le temps et le budget consommé ;
   - poser des points d'arrêt.
6. **Capacités :** l'éditeur montre en permanence ce que le module demandera : les hôtes contactés, les secrets, le stockage. C'est ce que verra l'administrateur qui l'installe.
7. **Vérification :** la même analyse que celle de la soumission, lancée localement (§6.2), avec des messages qui disent quoi corriger.
8. **Installation :** sur ce serveur, en module de développement non signé, avec un identifiant en `x.`.
9. **Export :** un fichier `.pfmod` non signé, à partager ou à soumettre.

### 4.3 Accessibilité et appareils

Le canevas se manipule aussi au clavier : sélectionner une carte, la relier par une liste des broches compatibles, la déplacer avec les flèches. Pour un lecteur d'écran, chaque carte et ses liens sont aussi présentés comme une liste. L'éditeur cible un ordinateur. Sur une tablette, on peut au moins consulter et essayer.

### 4.4 Dépendances

La règle du projet est d'utiliser peu de dépendances. Un éditeur de graphe se construit en SVG et React, sans bibliothèque. Si le premier lot de l'éditeur montre que c'est trop coûteux, il faudra justifier une dépendance (React Flow, sous licence MIT, est la référence) et demander l'accord de l'utilisateur.

## 5. Le moteur

- **Programme :** un programme Go officiel, `server/modules/blueprint`, signé et publié comme les autres. Il lit `graph.json`, sert le protocole des modules (réglages, vérification, `surface.render`, `surface.action`, puis les points d'extension) et exécute les événements.
- **Installation :** un module visuel installé contient son manifeste, son graphe et ses images, mais pas de programme. Le serveur lui associe le moteur officiel de la version demandée par le graphe, installé une fois pour tous (une **dépendance de moteur** dans le manifeste).
- **Signature :**
  - la signature d'un module visuel publié couvre son graphe ;
  - le moteur a sa propre signature ;
  - les deux sont vérifiées avant chaque lancement, comme aujourd'hui.
- **Capacités :** le serveur recalcule les capacités à partir du graphe, et refuse un manifeste qui en déclare d'autres. Un auteur ne peut donc pas cacher un hôte.
- **Tests :** chaque carte a des tests unitaires. Des graphes d'exemple sont exécutés de bout en bout, et des graphes hostiles sont refusés ou bornés : boucle déguisée, données énormes, secret envoyé dans une adresse.

## 6. Soumettre, vérifier, publier

### 6.1 Trois canaux de distribution

| Canal | Signature | Qui l'installe | Mention |
| --- | --- | --- | --- |
| **Développement** | aucune | l'auteur, sur son serveur | « En développement » |
| **Fichier partagé** | aucune, ou la clé de l'auteur via un dépôt tiers (ADR 0024) | qui le reçoit, après un avertissement | « Non officiel » |
| **Catalogue communautaire** | clé de publication ProtoFlix, après vérification | tout le monde, depuis le catalogue | « Communauté, vérifié par ProtoFlix » |

Je propose de séparer le **catalogue communautaire** des modules officiels :

- même dépôt, avec une catégorie et une mention à part, ou bien un second dépôt signé par une clé distincte ;
- un module communautaire ne s'installe jamais automatiquement : il faut l'accord de l'administrateur ;
- un module communautaire ne prend jamais un identifiant officiel.

### 6.2 La vérification

1. **Automatique**, en quelques secondes, et identique à celle de l'éditeur :
   - le format et le schéma sont valides, et le graphe tient dans les budgets ;
   - les capacités recalculées sont cohérentes ;
   - les hôtes contactés sont listés et existent ;
   - aucun secret ne sort vers un affichage, un journal ou une adresse ;
   - les textes et les images sont dans les limites ;
   - le module passe ses propres essais d'exemple.
2. **Humaine**, par un relecteur, avec une fiche d'aide générée automatiquement :
   - ce que le module contacte et pourquoi ;
   - ce qu'il affiche ;
   - ce qu'il stocke ;
   - un graphe annoté ;
   - un essai guidé.

   Le relecteur décide : accepter, refuser avec un motif, ou demander des changements.
3. **Règles de contenu**, publiées :
   - pas de module d'acquisition d'œuvres sans l'avis d'avocat de l'ADR 0024, décision n°3 ;
   - pas de collecte de données personnelles ;
   - pas d'usurpation d'un service ;
   - le respect des conditions des API contactées.

### 6.3 Le service de soumission

Le dépôt de modules est aujourd'hui statique, sur OVH. Soumettre un module demande un petit service en plus :

- compte d'auteur, par adresse électronique vérifiée ;
- envoi d'un `.pfmod` ;
- suivi de la soumission et échanges avec le relecteur ;
- file de relecture ;
- publication : l'outil `pfrepo` signe et publie, sur l'action d'un relecteur seulement.

C'est un service à part du serveur ProtoFlix. Sa conception arrive au lot 7, et son hébergement à côté du dépôt est soumis à l'accord de l'utilisateur, comme tout ce qui touche le serveur OVH. D'ici là, une soumission manuelle suffit : l'auteur envoie son `.pfmod`, et un relecteur le passe à la main dans la vérification automatique.

### 6.4 Après la publication

- **Mises à jour :** une nouvelle version repasse par la vérification. Si elle demande une capacité nouvelle, l'administrateur doit l'accepter, comme pour les modules officiels.
- **Signalement et retrait :** un module retiré disparaît du catalogue. Les serveurs qui l'ont le désactivent si la révocation de clé, ou une liste de retraits signée, l'exige.
- **Auteur :** son nom s'affiche sur la fiche du module, et il garde la main sur ses versions.

## 7. Juridique et confiance

- **Conditions pour les auteurs**, à rédiger avec l'avocat :
  - licence du module soumis ;
  - responsabilité ;
  - garantie de détenir les droits sur les images et les textes ;
  - acceptation de la relecture et du retrait.
- **Mentions légales du dépôt** (`docs/operations/mentions-legales-depot.md`) : à compléter avec le catalogue communautaire et la procédure de signalement.
- **Vie privée :** le service de soumission traite des données d'auteurs (adresse électronique). Il faut une politique de confidentialité et une durée de conservation.

## 8. Lots

Chaque lot se termine par ses tests, sa documentation et le CHANGELOG. Un lot qui touche un client se vérifie dans le navigateur, et sur la TV quand il y a de nouveaux blocs.

| Lot | Contenu | Résultat vérifiable |
| --- | --- | --- |
| **1. ADR et format** | ADR « Modules décrits » : 4e famille, `graph.json` versionné, types, familles de cartes v1, budgets, canaux et soumission. Schéma JSON du graphe et exemples dans `api/blueprints/` | Le schéma valide les exemples et refuse les graphes hostiles |
| **2. Moteur** | `server/modules/blueprint` : interpréteur à budget, cartes Événements, Flux, Données, Réglages, Stockage, Journal, Interface ; `surface.render` et `surface.action` | Un graphe d'exemple qui reproduit `exemple.surfaces` s'affiche à l'identique, et les graphes hostiles sont bornés |
| **3. Installation d'un module décrit** | Manifeste avec dépendance de moteur ; capacités recalculées et comparées ; module décrit dans le dossier de développement, puis dans le dépôt ; signature du graphe | Un module décrit s'installe, se lance sous confinement, et un manifeste qui ment est refusé |
| **4. Réseau** | Carte HTTP, JSON, XML et RSS ; hôtes déduits du graphe ; secrets confinés à leur type | Un module « flux RSS en rangée d'accueil » fait sans code fonctionne contre un faux serveur |
| **5. Éditeur, logique** | Canevas, palette, liens typés, fonctions, variables, annulation, clavier ; essai pas à pas avec valeurs et journal | Refaire le module RSS entièrement dans l'éditeur, puis l'installer sur le serveur |
| **6. Éditeur, écrans et réglages** | Concepteur de réglages et de surfaces, avec aperçus web et TV ; points d'extension en cartes (sous-titres, recherche, débrideur), si leurs capacités sont prêtes | Un module complet fait de bout en bout sans écrire de code, par quelqu'un qui découvre l'outil (essai d'utilisabilité) |
| **7. Soumission** | Export `.pfmod`, vérification automatique partagée, fiche du relecteur ; conception du service de soumission (ADR), puis son implémentation après l'accord de l'utilisateur pour l'hébergement | Un module soumis passe la vérification automatique, et un relecteur l'accepte et le publie en canal communautaire |
| **8. Catalogue communautaire** | Mention et filtre « Communauté » dans le catalogue des modules (web, puis TV par les surfaces), installation avec accord, signalement, retrait | Un module communautaire s'installe depuis le catalogue, puis se retire à distance |
| **9. Apprendre** | Modèles de départ (rangée d'accueil, page de statistiques, liste depuis une API), tutoriel intégré, documentation des cartes | Un nouvel auteur publie un module en suivant le tutoriel |

**Ordre :**

1. Les lots 1 à 4 sont la base : sans moteur sûr, l'éditeur n'a rien à produire.
2. Les lots 5 et 6 rendent l'outil utilisable.
3. Les lots 7 et 8 ouvrent la publication.
4. Le lot 9 peut commencer dès le lot 6.

## 9. Décisions à prendre par l'utilisateur

1. **Éditeur :** dans l'administration de chaque serveur (recommandé), ou aussi un Studio en ligne ?
2. **Catalogue communautaire :** même dépôt que les modules officiels avec une mention à part, ou un dépôt séparé avec sa propre clé ?
3. **Relecture :** qui relit, et sous quel délai annoncé ?
4. **Service de soumission :** hébergé sur le serveur OVH à côté du dépôt ?
5. **Dépendance de l'éditeur de graphe :** à décider après le premier essai sans bibliothèque (lot 5).
6. **Modules d'acquisition** (téléchargement, recherche d'œuvres) **dans le catalogue communautaire :** exclus tant que l'avis d'avocat n'est pas rendu (recommandé).

## 10. Risques

| Risque | Parade |
| --- | --- |
| Le vocabulaire de cartes est trop pauvre et les auteurs restent bloqués | Cartes ajoutées version par version, demandes des auteurs suivies, et un module codé reste possible |
| Un éditeur de graphe coûteux à bien faire (focus, clavier, performances) | Lots courts, essais d'utilisabilité dès le lot 5, dépendance justifiée si nécessaire |
| Un graphe malveillant (exfiltration, abus d'une API) | Capacités déduites et affichées, confinement, budgets, relecture humaine, retrait |
| La relecture ne suit pas | Vérification automatique stricte, modèles de départ, délai annoncé, file visible |
| La responsabilité de l'éditeur du catalogue | Conditions des auteurs, règles publiées, avocat, canal communautaire distinct |
| Le moteur évolue et casse d'anciens graphes | Format versionné, moteur rétrocompatible, tests sur tous les graphes publiés avant chaque version |
