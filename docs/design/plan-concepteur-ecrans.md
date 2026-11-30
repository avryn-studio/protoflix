# Proposition : un concepteur d'écrans, à la manière des widgets d'Unreal

> Écrit le 2026-11-08, à la demande de l'utilisateur : « Pour l'éditeur visuel (ce qui servira à faire l'affichage TV, Web, App mobile), j'aurais vu quelque chose comme les widgets blueprints d'Unreal Engine. On peut imaginer les onglets un peu comme ça. »
>
> Rien n'est construit. Une décision est à prendre (voir la fin).

## Aujourd'hui

Un écran de module se construit **dans le graphe** :
- un point de départ « À l'affichage d'une surface » ;
- des cartes de blocs : « Paragraphe », « Carte », « Rangée de cartes », « Formulaire », « Bouton », « Ligne », « Section », « Chiffres »… ;
- assemblées par « Assembler des blocs » ;
- puis « Rendre une page ».

On voit le résultat dans l'aperçu (site et TV), mais on ne **dessine** pas l'écran. Pour un débutant, la mise en page est l'endroit le plus pénible : il faut relier des listes de blocs dans le bon ordre, sans voir ce qu'on fait.

## Ce que fait Unreal (UMG)

Un widget a **deux onglets** :

- **Concepteur**
  - à gauche, une palette de widgets, puis la hiérarchie (l'arbre de l'écran) ;
  - au centre, l'écran lui-même, où l'on glisse, sélectionne et réordonne ;
  - à droite, les détails du widget choisi : textes, styles, et des **liaisons** (« ce texte vient de… »).
- **Graphe** : la logique. Les événements du concepteur (« quand on clique ce bouton ») y apparaissent comme des points de départ.

## Ce que ce serait ici

Un éditeur à **deux onglets**, en haut : **Écrans** et **Logique**. Le graphe actuel devient l'onglet Logique.

**L'onglet Écrans :**
- **À gauche**
  - la liste des écrans du module : page du menu, rangée d'accueil, section de fiche, bouton, lecteur ;
  - la palette des blocs : Titre, Paragraphe, Image, Carte, Rangée de cartes, Liste, Ligne, Chiffres, Formulaire, Champ, Bouton, Avertissement, État vide ;
  - la hiérarchie de l'écran choisi.
- **Au centre**, l'écran en vrai, dans le client choisi : **Site**, **TV** (10 pieds, focus à la télécommande) et plus tard **Mobile**, en français ou en anglais, pour un administrateur ou un membre.
  - On glisse un bloc depuis la palette, on le déplace, on le sélectionne.
  - Le rendu est celui de l'aperçu actuel, car c'est le même protocole de blocs (ADR 0030).
- **À droite**, les détails du bloc choisi.
  - Chaque propriété est soit **écrite** (« Mes articles »), soit **liée** à une valeur de la logique (« le titre de chaque article »).
  - Un bouton « Lier » ouvre la liste des valeurs disponibles.
- **Répéter** : un bloc peut se répéter sur une liste. Par exemple, « une Carte pour chaque article de la liste « articles » ».
- **Événements** : sur un bouton ou un formulaire, « Quand on clique » crée le point de départ « À une action de surface » dans l'onglet Logique, et y emmène.

## Le choix à faire : où vit la mise en page

### A. Une vue sur le graphe (pas de nouveau format)

L'onglet Écrans lit les cartes de blocs du graphe et les montre comme un arbre. Chaque geste du concepteur ajoute, déplace ou relie des cartes.

- **Pour**
  - Aucun changement de format.
  - Les modules existants s'ouvrent tels quels dans le concepteur.
  - Rien à changer dans le moteur.
- **Contre**
  - Le graphe permet des montages que l'arbre ne sait pas montrer : des blocs calculés selon une condition, ou fabriqués dans une fonction. Ceux-là apparaîtraient comme un bloc « calculé », à modifier dans la Logique.
  - Le concepteur serait fragile, parce qu'il traduirait sans cesse un arbre en graphe et inversement.

### B. Une mise en page à part, liée à la logique (comme Unreal)

Chaque écran a sa **mise en page**, un arbre de blocs rangé à côté du graphe. Dans la logique, « Rendre une page » est remplacé par « Donner les valeurs de l'écran » : la logique calcule les valeurs (la liste des articles, un compteur), et la mise en page s'en sert.

- **Pour**
  - C'est le modèle d'Unreal : l'écran et la logique sont séparés et lisibles chacun de son côté.
  - Le concepteur manipule directement ce qu'il montre.
  - Le graphe devient plus court : plus de cartes de blocs.
  - Les vérifications restent faisables : chaque liaison a un type, que l'on contrôle comme une broche.
- **Contre**
  - Il faut étendre le format, avec un ADR et des tests :
    - une mise en page par écran ;
    - le moteur doit savoir remplir une mise en page avec les valeurs ;
    - le serveur doit la vérifier.
  - Les écrans construits dans le graphe continuent de marcher. Ils s'ouvrent comme aujourd'hui dans la Logique, et un bouton peut les convertir quand c'est possible.

### Recommandation : B

A paraît moins cher, mais un concepteur qui traduit sans cesse un graphe libre en arbre sera toujours approximatif, et c'est l'endroit où le débutant a le plus besoin de précision. B est l'outil que tu décris, et son coût est surtout côté serveur, où le format et ses vérifications existent déjà.

## Découpage proposé (si B)

1. **ADR et format**
   - La mise en page par écran : arbre de blocs, propriétés écrites ou liées, répétition sur une liste, événements.
   - « Donner les valeurs de l'écran ».
   - Les vérifications : types des liaisons, valeurs manquantes, budgets.
2. **Moteur** : remplir une mise en page avec les valeurs et produire les blocs de l'ADR 0030. Les tests reprennent les deux exemples, convertis.
3. **Concepteur, première version**
   - Palette, hiérarchie, canevas Site et TV, détails.
   - Propriétés écrites, glisser et réordonner.
   - Aperçu en direct par le même rendu que l'aperçu actuel.
4. **Liaisons et répétition** :
   - le bouton « Lier » ;
   - les valeurs proposées selon leur type ;
   - la répétition sur une liste.
5. **Événements** : du bouton à son point de départ dans la Logique, et retour.
6. **Mobile**, quand le client mobile existera ; et la conversion d'un écran construit dans le graphe.
