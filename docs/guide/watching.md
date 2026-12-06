# Pendant la lecture

Ce guide suit une soirée devant ProtoFlix dans le navigateur : trouver un titre, le lancer ou le reprendre, choisir la langue et les sous-titres, régler la qualité, et comprendre pourquoi un fichier est lu tel quel ou converti. Il finit par Ma liste, l'historique et la TV en direct. Les applications TV et téléphone suivent les mêmes règles ; leurs écrans sont présentés dans [Regarder sur la TV, le téléphone et le navigateur](screens.md).

## Trouver un titre

- Dans la barre de gauche, **Rechercher (raccourci /)** ouvre une recherche rapide : tapez, les titres s'affichent au fil de la frappe. **Tous les résultats pour** ouvre la page **Recherche**.
- La page **Recherche** cherche par titre, titre original, genre ou nom d'une personne. Les accents et les majuscules ne comptent pas. Le filtre **Type** sépare **Films**, **Séries** et **Vidéos perso** ; les personnes trouvées sont rangées sous **Personnes**.
- Sans rien taper, la page propose **Parcourir par genre** et **Ajoutés récemment**.

![La page Recherche avec des résultats et le filtre Type](../captures/lecture-recherche.webp "Chercher un film, une série ou une personne · films © Blender Foundation")

## Lancer et reprendre

ProtoFlix retient où vous vous êtes arrêté, sur chaque appareil connecté à votre compte.

- Sur l'accueil, la rangée **Reprendre la lecture** montre ce qui est commencé, avec le temps qui reste. Pour une série, elle peut proposer l'**Épisode suivant**.
- Sur la page d'un titre, **Reprendre** repart de votre position, **Reprendre depuis le début** du début. Un titre jamais commencé affiche **Lecture**.
- Sous ces boutons, la ligne **Sur ce navigateur** annonce déjà comment le titre sera lu : **Original, lu tel quel**, **Original, sans réencodage**, **Image d'origine, son converti** ou **Converti pour ce navigateur**.

Pour les séries :

- **Passer le générique** apparaît quand le serveur a repéré le générique d'ouverture. Avec **Passer les intros** allumé dans **Compte et préférences**, il est sauté tout seul.
- À la fin, l'**Épisode suivant** démarre après un compte à rebours, si **Épisode suivant automatique** est allumé. **Regarder le générique** l'arrête.
- Le bouton **Épisodes** du lecteur ouvre la liste des saisons sans quitter la lecture.

![La rangée Reprendre la lecture sur l'accueil](../captures/lecture-reprendre.webp "Reprendre là où vous vous êtes arrêté · films © Blender Foundation")

## Les commandes du lecteur

Les boutons du bas : lecture et pause, **Reculer de 10 secondes**, **Avancer de 10 secondes**, volume, **Épisode suivant**, **Épisodes**, **Audio et sous-titres**, **Qualité et vitesse**, **Informations de lecture** et **Plein écran**. La barre de temps montre une image de la vidéo au survol, et l'heure de fin s'affiche (« Fin à … »).

Au clavier :

| Touche | Effet |
|---|---|
| Espace ou K | Lecture / pause |
| ← ou J, → ou L | Reculer ou avancer de 10 s |
| ↑ ↓ | Volume |
| M | Couper le son |
| F | Plein écran |
| C | Sous-titres français / désactivés |
| N | Épisode suivant |
| I | Informations de lecture |
| ? | La liste de ces raccourcis |
| Échap | Fermer le panneau |

## Audio et sous-titres

1. Pendant la lecture, ouvrez **Audio et sous-titres**.
2. Choisissez la piste sous **Audio**, et les sous-titres sous **Sous-titres** (ou **Désactivés**).
3. Pour garder ce choix sur les titres suivants, touchez **Toujours utiliser cette langue** sous la liste. Le lecteur répond « Gardée pour les prochaines lectures ».

Dans le même panneau, **Apparence des sous-titres** règle la **Taille** et le **Fond derrière le texte**. C'est « Mémorisé pour tous vos titres ».

Bon à savoir :

- Si le navigateur ne décode pas la piste audio choisie, le serveur la convertit, et le panneau le dit (« Cette piste audio est convertie pour ce navigateur »).
- Certains sous-titres ne peuvent pas être affichés par le navigateur. Le serveur les incruste alors dans l'image, ce qui l'oblige à réencoder la vidéo : le lecteur prévient avant (« la vidéo sera réencodée pour les afficher »).

Les langues choisies au lancement se règlent une fois pour toutes dans **Compte et préférences**, section **Lecture** :

- **Langues du son** : dans l'ordre, la première présente dans le fichier est choisie. Liste vide : version originale.
- **Sous-titres** : **Aucun**, **Forcés** (seulement les passages dans une autre langue), **Toujours**, ou **Sourds et malentendants**, puis l'ordre des **Langues des sous-titres**.
- **Voix renforcée** : quand le serveur ramène un son 5.1 ou 7.1 en stéréo, les dialogues passent plus fort que le reste.

![Le panneau Audio et sous-titres ouvert pendant la lecture](../captures/lecture-audio-sous-titres.webp "Choisir la langue et les sous-titres · Sintel © Blender Foundation")

## Qualité et vitesse

Ouvrez **Qualité et vitesse** :

- **Automatique** (par défaut) : le fichier tel quel quand l'appareil le lit, sinon la meilleure conversion. Si la connexion faiblit, la qualité baisse pendant la lecture, puis remonte quand elle revient ; le lecteur l'annonce (« Connexion plus lente : qualité réduite à … »).
- **Original** : jamais réduit, converti seulement si le navigateur ne le lit pas.
- **1080p**, **720p**, **480p** : le serveur réencode à cette taille. Utile sur une connexion lente.
- **Vitesse** : ×0,75, **Normale**, ×1,25 ou ×1,5.

Quand le serveur convertit, le panneau indique aussi l'encodeur utilisé.

## Lu tel quel, remuxé ou converti

En haut du lecteur, une pastille dit ce que le serveur fait du fichier : **Original**, **Son converti** ou **Converti**. Touchez-la (ou appuyez sur I) pour ouvrir l'onglet **Lecture**, avec le **Plan de lecture** :

- **Lecture directe** : le fichier convient tel quel à ce navigateur, il est lu sans aucune transformation.
- **Remux** : le navigateur ne lit pas le conteneur (souvent MKV). Les pistes sont placées dans un flux compatible, sans réencoder l'image ni le son.
- **Transcodage audio** : l'image est gardée, seul le son est converti.
- **Transcodage** : la vidéo est réencodée.

Pour la vidéo et l'audio, le plan montre la source, puis **Conservé** ou **Converti** avec le format envoyé. Dessous, les raisons en clair, par exemple : « Le HDR est converti en SDR (tone mapping) pendant le réencodage » ou « Qualité réduite à votre demande ». Enfin, le **Débit** et l'**Encodeur**.

Si le serveur ne convertit pas assez vite, le lecteur le dit : « Le serveur ne convertit pas assez vite : la lecture attend qu'il rattrape ». Choisir une qualité plus basse aide.

Les règles complètes sont dans [la décision de lecture](../media/playback-decision.md), et ce que chaque appareil lit tel quel dans [la matrice de compatibilité](../media/compatibility-matrix.md).

![L'onglet Lecture avec le plan de lecture d'un film HDR converti](../captures/lecture-plan.webp "Pourquoi ce fichier est lu ainsi · Tears of Steel © Blender Foundation")

## Ma liste

- Ajoutez un film ou une série avec le bouton **+** (**Ajouter à ma liste**), à l'accueil ou sur la page du titre. Le même bouton sert ensuite à **Retirer de ma liste**.
- La page **Ma liste** s'ouvre depuis le menu du compte. Elle se filtre par **Type** (**Films**, **Séries**) et se trie par **Ajout récent** ou **Titre**.
- La liste vous suit sur tous vos appareils.

## Historique

La page **Historique**, dans le menu du compte, liste les films et épisodes regardés jusqu'au bout, datés et rangés par jour (**Aujourd'hui**, **Hier**, **Cette semaine**, **Plus tôt**). Chaque ligne propose **Reprendre** ou **Revoir**.

- **Retirer de l'historique** enlève une ligne.
- **Effacer l'historique** enlève tout, après confirmation. Ces titres perdent leur position et leur marque « vu », et disparaissent aussi du suivi de l'administrateur. Un titre commencé mais pas fini garde sa place dans la rangée de reprise.

## La TV en direct

Si l'administrateur a branché une source de chaînes (une Freebox en multiposte, ou des listes IPTV) et vous en a ouvert l'accès, l'entrée **TV en direct** apparaît dans la barre de gauche. Sinon, la page dit « La TV en direct n'est pas ouverte à ce compte : demandez-le à l'administrateur ».

1. La page montre la chaîne choisie, **En direct**, avec son programme et ce qui suit. **Regarder** la lance.
2. Pour trouver une chaîne : les **Thèmes** (**TNT**, **Info**, **Sport**, **Jeunesse**…), ou **Chercher une chaîne** par nom ou numéro. Les touches ↑ ↓ changent de chaîne.
3. Dessous, **En ce moment** et le **Guide des programmes**.

Dans le lecteur du direct, **Choisir une chaîne** ouvre la liste sans quitter l'image. Quand l'image a du retard sur le direct (après une pause, par exemple), le lecteur affiche **En différé** ; **Revenir au direct** le rattrape. Le nombre de chaînes regardées en même temps est limité : deux par défaut avec une Freebox (voir [Mettre en place la TV en direct](live-tv.md)).

![La page TV en direct avec la chaîne choisie et le guide des programmes](../captures/lecture-tv-direct.webp "La TV en direct")

## Pour aller plus loin

- [Regarder sur la TV, le téléphone et le navigateur](screens.md) : connecter une TV ou un téléphone, piloter la TV, garder un film hors ligne.
- [La décision de lecture](../media/playback-decision.md) et [la matrice de compatibilité](../media/compatibility-matrix.md).
