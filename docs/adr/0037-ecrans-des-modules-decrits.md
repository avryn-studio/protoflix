# ADR 0037 — Les écrans des modules décrits : une mise en page à part, liée à la logique

- **Statut** : Accepté, le 2026-11-08 (option B de `docs/design/plan-concepteur-ecrans.md`, choisie par l'utilisateur). Construction en cours ; voir « État ».
- **Prolonge** : l'ADR 0038 (modules décrits) et l'ADR 0030 (surfaces des modules, blocs).

## Contexte

Un écran de module décrit se construit aujourd'hui **dans le graphe** :
- un point de départ « À l'affichage d'une surface » ;
- des cartes de blocs (« Paragraphe », « Carte », « Rangée de cartes »…) ;
- « Assembler des blocs », puis « Rendre une page ».

L'aperçu montre le résultat, mais on ne dessine pas l'écran. Pour un débutant, c'est l'endroit le plus pénible.

L'utilisateur veut l'outil d'Unreal Engine : un widget blueprint a un **onglet visuel**, le Designer (palette, hiérarchie, écran, détails), et un **onglet Graph** pour la logique. Il a choisi que la mise en page vive **à part** du graphe, liée à la logique, plutôt qu'une vue reconstruite depuis les cartes du graphe.

## Décision

### Le format 2 du graphe

`graph.json` gagne, au format **2**, une table `screens` : une mise en page par surface du manifeste.

```json
{
  "format": 2,
  "screens": {
    "page": {
      "values": [{ "name": "articles", "type": "list<record>" }, { "name": "titre", "type": "text" }],
      "title": { "bind": "titre" },
      "blocks": [
        { "id": "w1", "kind": "section", "props": { "title": { "fr": "Derniers articles", "en": "Latest articles" } },
          "children": [
            { "id": "w2", "kind": "cards", "props": { "shape": "wide" },
              "children": [
                { "id": "w3", "kind": "card", "repeat": { "over": "articles", "as": "article" },
                  "props": { "title": { "bind": "article.title" }, "subtitle": { "bind": "article.summary" } } }
              ] }
          ] }
      ]
    }
  },
  "nodes": [], "links": []
}
```

- **Les valeurs** (`values`) sont ce que la logique donne à l'écran : un nom et un type, ceux des broches.
- **Les widgets** sont les blocs de l'ADR 0030, un par sorte, chacun avec ses propriétés :
  - section, paragraphe, avertissement, état vide ;
  - liste et ligne ;
  - rangée de cartes et carte ;
  - chiffres et chiffre ;
  - boutons et bouton ;
  - formulaire, champ et choix.
  Un conteneur n'accepte que ses enfants : une rangée de cartes, des cartes ; un formulaire, des champs ; etc.
- **Une propriété** est soit écrite, soit liée à une valeur :
  - écrite : un texte, un texte par langue `{fr, en}`, un nombre, oui ou non, un choix d'une liste ;
  - liée : `{"bind": "articles"}`, ou `{"bind": "article.title"}` pour un champ d'une fiche.
  Les images et les actions ont leur forme : `{"asset": "logo.png"}` ou `{"item": {"bind": …}}` ; `{"invoke": "ajouter", "confirm": …}`, `{"open_surface": "page"}`, `{"open_item": …}`, `{"play": …}`.
- **Répéter** : un widget porte `repeat: {over, as}` et se répète pour chaque élément de la liste `over`. Ses propriétés lisent l'élément sous le nom `as`.
- **Montrer sous condition** (ajouté le 2026-11-08, avant toute publication du format 2) : un widget peut porter `visible: {bind, not}`. Il ne s'affiche que si la valeur liée est remplie : oui, un texte ou une liste non vides, un nombre différent de zéro. Avec `not: true`, il s'affiche seulement si elle ne l'est pas. C'est ce qui remplace, dans un écran dessiné, le choix entre deux blocs (« Aucune note » ou la liste des notes). La propriété « Visibility » des widgets d'Unreal joue le même rôle.
- **Un ton calculé** : le ton (`tone`) d'une ligne, d'une carte, d'un chiffre ou d'un avertissement peut être lié à un texte, comme les cartes de blocs le reçoivent en entrée. Le moteur le vérifie à l'exécution, avec les mêmes tons permis.
- **Les points d'un fil** (ajouté le 2026-11-08) : un lien peut porter `via`, les points par où il passe sur le canevas, 16 au plus. Ils servent au lecteur, et le moteur les ignore. Ils n'existent qu'au format 2, parce que le moteur du format 1 refuserait ce champ.
- **Les événements** restent ceux de la logique. Un bouton qui « invoque » l'action `ajouter` est servi par « À une action de surface » (action `ajouter`), comme aujourd'hui.

### La logique donne les valeurs

Une carte nouvelle, **« Donner les valeurs de l'écran »** (`return.screen`, réglage `surface`), termine « À l'affichage d'une surface ». Ses broches d'entrée sont les valeurs déclarées de cet écran. C'est la même idée que les broches de « Retour de la fonction » : la mise en page déclare, la carte suit.

« Rendre une page » reste. Les écrans faits dans le graphe continuent de marcher, au format 1 comme au format 2.

### Les vérifications

Le serveur et le moteur vérifient la mise en page comme le graphe, avec les mêmes codes d'erreur :
- la surface existe dans le manifeste ;
- chaque sorte de widget et chaque propriété sont connues ;
- un enfant convient à son conteneur ;
- une liaison mène à une valeur déclarée, ou au champ d'un élément répété ;
- son type convient à la propriété ;
- une liste est répétée, pas affichée ;
- une image du module existe ;
- une action invoquée a son point de départ ;
- les limites :
  - 400 widgets par écran ;
  - 8 niveaux d'imbrication ;
  - 200 éléments répétés par liste, comme les blocs.

Un champ de fiche (`article.title`) n'a pas de type connu d'avance : il est lu comme du texte, comme le fait « Lire un champ ».

### Le moteur

Quand « Donner les valeurs de l'écran » s'exécute, le moteur parcourt la mise en page, remplace les liaisons par les valeurs, répète les widgets sur leurs listes et produit les **blocs de l'ADR 0030**. Chaque sorte de widget passe par le même code que la carte de bloc correspondante : mêmes limites, mêmes tons, mêmes coupes. Le serveur vérifie la page reçue comme toute page de module.

### Les versions

- **Graphe** : `format` vaut 1 ou 2, et `screens` n'existe qu'au format 2.
- **Manifeste d'un module décrit** : `engine.format` est celui de son graphe. Le serveur en accepte jusqu'à `blueprint.Format`.
- **Moteur** : il déclare les formats qu'il lit, désormais `[1, 2]`. Un serveur choisit un moteur qui lit le format du module.
- L'éditeur écrit le format 2 dès qu'un écran a une mise en page, et 1 sinon.

### L'éditeur

L'éditeur gagne deux onglets en haut, **Écrans** et **Logique**, comme l'éditeur de widgets d'Unreal.

- **Écrans** :
  - à gauche, les écrans du module, la palette des widgets et la hiérarchie ;
  - au centre, l'écran rendu par les clients, pour le site ou la TV, en français ou en anglais : on y glisse, sélectionne et réordonne ;
  - à droite, les détails du widget choisi : chaque propriété écrite ou liée (bouton « Lier »), sa répétition, ses actions.
- **Logique** : le graphe, tel qu'il est.

Le catalogue des widgets, avec leurs noms dans les deux langues, leurs propriétés et les enfants permis, vient du serveur (`GET /admin/blueprints/cards`), comme celui des cartes.

## Alternatives

| Option | Pour | Contre | Décision |
|---|---|---|---|
| A. Le concepteur comme vue sur les cartes de blocs du graphe | Pas de format nouveau | Un graphe libre se traduit mal en arbre : concepteur approximatif là où le débutant a besoin de précision | Écarté par l'utilisateur |
| Une mise en page dans le manifeste | Un fichier de moins | Le manifeste est ce que l'administrateur accepte ; la mise en page est du contenu, relu avec le graphe | Écarté |
| Un langage de gabarits (texte) | Puissant | Ce n'est plus « sans code » ; le concepteur devrait le réécrire | Écarté |

## Conséquences

- Les écrans se dessinent, et le graphe raccourcit : plus de cartes de blocs à relier.
- La relecture (`internal/blueprint/review`) lit aussi les mises en page. La fiche du relecteur les décrit écran par écran.
- Le moteur doit être mis à jour (formats `[1, 2]`) avant qu'un module au format 2 puisse tourner. Le dépôt publie la nouvelle version du moteur avec ce changement.

## État (2026-11-08)

**Fait :**
- **Format 2** : `screens` dans `graph.json`, son schéma (`api/blueprints/graph.schema.json`) et la carte « Donner les valeurs de l'écran » (`return.screen`).
- **Vérifications** (`internal/blueprint/screens.go`) : sortes, propriétés, enfants permis, liaisons et leurs types, images, actions servies par un événement, limites ; les erreurs disent l'écran et le widget.
- **Moteur** (`engine/screen.go`) : une mise en page remplie par les valeurs, par le même code que les cartes de blocs.
- **Versions** : moteur officiel `[1, 2]` ; un graphe sans écran reste au format 1.
- **Relecture** : la fiche décrit chaque écran, widget par widget.
- **Éditeur**, onglets **Écrans** et **Logique** :
  - le concepteur : les écrans du module, la palette (glisser ou cliquer), la hiérarchie, l'écran rendu pour le site ou la TV en français ou en anglais, et les détails ;
  - les propriétés écrites ou liées, la répétition sur une liste, les images et les actions ;
  - « Ouvrir la logique de cet écran » crée ou rejoint son point de départ et sa carte de valeurs ; « Créer son point de départ » fait celui d'une action ;
  - les erreurs d'un écran entourent le widget en cause.

**Reste :**
- La conversion d'un écran fait dans la logique en mise en page.
- Le client mobile, quand il existera.
- L'aperçu réel d'un écran dessiné passe par « Aperçu » (un essai) : le concepteur montre, lui, un rendu de conception, où les valeurs liées apparaissent comme des pastilles.
- Le moteur publié dans le dépôt doit être mis à jour (formats `[1, 2]`) avant qu'un module au format 2 s'installe ailleurs que sur un serveur de développement.
