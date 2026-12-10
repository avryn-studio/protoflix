# ADR 0064 — Lecture synchronisée : regarder ensemble, chacun sur son appareil

- **Statut** : Accepté, lots 1 et 2 faits le 2026-12-10 : serveur, site, TV et app mobile. Les invités d'un serveur lié viendront dans un lot suivant.
- **Date** : 2026-12-10
- **Complète** : ADR 0022 (catalogue de modules), dont c'est un module intégré ; ADR 0044 (télécommande depuis le téléphone), dont il reprend le relais par le flux d'événements ; ADR 0050 (liens entre serveurs), pour le lot des invités.

## Contexte

La V2 de ProtoFlix doit compter onze modules, décidés par le propriétaire le 2026-12-01. La lecture synchronisée en fait partie. Elle reprend l'idée « Regarder ensemble » du catalogue « ProtoFlix : modules et extensions » : plusieurs personnes regardent le même titre au même moment, et une pause, un saut ou une reprise valent pour tous.

Jellyfin a SyncPlay et Plex avait Watch Together. Chez nous, trois choses existent déjà :

- le flux d'événements (`GET /api/v1/events`), qui sait viser un seul appareil ;
- le relais de la télécommande (ADR 0044), qui transmet des commandes d'un appareil à un autre par ce flux ;
- un plan de lecture par appareil : chacun reçoit ce qu'il sait lire, en direct ou converti.

## Décision

### Un module intégré, éteint par défaut

| Module | Identifiant | Catégorie |
|---|---|---|
| Lecture synchronisée | `playback.together` | `system` |

Éteint, il ne coûte rien : toutes ses routes répondent `module_disabled`, et l'éteindre ferme les salons ouverts. Rien n'est écrit en base : un salon vit en mémoire, comme la présence des TV de l'ADR 0044. Un redémarrage du serveur ferme donc tous les salons. Il n'y a pas de migration.

### Le salon

- **Créer.** Depuis le lecteur, une personne ouvre un salon sur ce qu'elle regarde, à sa position, en lecture ou en pause comme son lecteur : ouvrir un salon n'arrête pas le film. Le serveur vérifie qu'elle voit ce titre, puis rend un **code de 6 caractères** (sans `0`, `O`, `1`, `I` ni `L`) et un lien `/ensemble/<code>`.
- **Rejoindre.** Un autre compte du même serveur entre le code ou ouvre le lien. Le serveur vérifie qu'il voit aussi le titre : un salon ne donne jamais accès à ce qu'un compte ne voit pas. S'il ne le voit pas, la réponse est `not_found`, comme pour un code faux.
- **Membres.** Un membre est un appareil. Le même compte sur deux appareils compte pour deux membres. 16 membres au plus par salon, 64 salons au plus par serveur.
- **Départ.** Un membre qui n'a pas donné signe de vie depuis 20 s est retiré. Un salon sans membre est fermé. « Quitter » retire le membre tout de suite.
- **Qui commande.** Tous les membres, à égalité : pause, lecture, saut, épisode suivant. Le créateur est seulement nommé. Un réglage « seul le créateur commande » pourra venir si un usage le demande.

### L'état partagé et l'horloge

Le serveur tient un état unique par salon :

- le titre en cours : l'élément lu, le titre parent, la saison et l'épisode ;
- `playing` ;
- la position `position_ms` à l'instant `at_ms`, sur l'horloge du serveur ;
- une `version`, augmentée à chaque changement.

La position attendue à un instant `t` est `position_ms + (t − at_ms)` pendant la lecture, et `position_ms` en pause.

Chaque réponse porte `server_time_ms`. Le client en déduit l'écart entre son horloge et celle du serveur, en gardant la mesure dont l'aller-retour a été le plus court : l'écart vaut `server_time_ms − (envoi + réception) / 2`.

Le client se cale lui-même sur la position attendue :

- **écart de plus de 1,5 s** : il saute à la position attendue ;
- **de 0,3 à 1,5 s** : il lit à 0,95× ou 1,05× jusqu'à rattraper, sans coupure visible ;
- **moins de 0,3 s** : rien.

Sur la TV, le lecteur est en mode tunnel (son et image calés par le téléviseur) et ignore les changements de vitesse : vu le 2026-12-10, un écart de 1,2 s y restait de 1,2 s. Là, au-delà de 0,5 s, le client saute à l'image exacte, pas à l'image clé.

Au départ, le lecteur fait des choses de lui-même : il démarre en pause, puis lit, sur l'image clé d'avant la position demandée. Tant qu'il n'a pas eu ses données 1,5 s d'affilée, rien de ce qu'il fait n'est envoyé au salon comme un geste de la personne ; il est seulement remis comme le salon.

La vitesse de lecture choisie dans le lecteur ne s'applique pas dans un salon.

Chaque changement d'état part à chaque appareil membre par l'événement `together.state`, qui porte le salon entier. Un client qui manque un événement le rattrape au battement suivant.

### Attendre celui qui charge

Chaque membre envoie un battement toutes les 3 s : sa position, et s'il attend des données depuis plus d'une seconde. Il en envoie aussi un dès que cette attente commence ou finit.

Quand un membre attend pendant la lecture, le serveur met le salon en pause à la position attendue et nomme qui fait attendre (`waiting_for`). Quand plus personne n'attend, la lecture reprend pour tous, 800 ms plus tard, pour que chacun parte ensemble. Une pause demandée par quelqu'un pendant ce temps l'emporte : la lecture ne reprend pas toute seule.

Le Docteur de lecture (ADR 0040) dit ensuite pourquoi ce membre attendait.

### Un plan par appareil

Chaque membre lance sa propre session de lecture, avec les règles habituelles : lecture directe, conversion, limite de qualité du compte. La TV du salon lit le fichier tel quel pendant que le téléphone d'un proche, à distance, reçoit une conversion plus légère. Le salon ne règle que l'instant.

### Les limites de débit

Les commandes : 10 par seconde et par appareil. Une rafale de sauts (une touche tenue) n'envoie que sa dernière position, 300 ms après le dernier saut ; sur la TV et le téléphone, le suivi regarde le lecteur toutes les 250 ms et n'envoie donc pas plus de 4 sauts par seconde. Les essais de code : 10 par minute et par compte, puis `rate_limited`. Avec 31⁶ codes possibles (près de 900 millions) et 64 salons au plus, deviner un code ne marche pas.

### API

- `POST /api/v1/together/rooms` : crée un salon. Corps : `item_id`, `title_id`, `season`, `episode`, `position_ms`.
- `POST /api/v1/together/join` : rejoint un salon. Corps : `code`.
- `GET /api/v1/together/rooms/{roomId}` : l'état du salon, réservé aux membres.
- `POST /api/v1/together/rooms/{roomId}/actions` : une commande, de type `play`, `pause`, `seek` ou `item`.
- `POST /api/v1/together/rooms/{roomId}/heartbeat` : le battement d'un membre (`position_ms`, `buffering`).
- `DELETE /api/v1/together/rooms/{roomId}/members/me` : quitter le salon.

Chacune répond `{ room, server_time_ms }`, sauf « quitter » (204). Un salon dont l'appareil n'est pas membre répond `not_found`.

### Lots

1. **Serveur et site** (ce lot) : salons, horloge, attente, API, événement ; dans le lecteur web, le panneau « Regarder ensemble », le lien `/ensemble/<code>`, le calage et l'épisode suivant partagé.
2. **TV et app mobile** (fait) : la même chose avec ExoPlayer, qui change de vitesse sans changer la hauteur du son. Le suivi est commun aux deux applis (`core`, `TogetherFollower`) : il voit sur le lecteur la pause, la reprise et les sauts de la personne, d'où qu'ils viennent (télécommande, touches, téléphone), et les envoie au salon. Le panneau « Ensemble » est dans le lecteur ; le code se tape sur la TV dans Réglages › Lecture, sur le téléphone dans Compte. Le serveur place lui-même l'épisode d'un salon (série, saison, numéro) d'après le catalogue : ce que dit l'appli n'est qu'une indication.
3. **Invités d'un serveur lié** (ADR 0050) : un ami regarde chez lui, depuis son propre serveur, un titre que le lien lui partage. Son serveur relaie l'état, et la lecture passe par le lien comme aujourd'hui.
4. **Musique dans toute la maison** : le même moteur pour la file de musique (ADR 0057), un salon par pièce.

## Conséquences

- Pas de stockage, pas de migration, pas de purge : éteindre le module efface tout.
- Le calage dépend de l'horloge du serveur, mesurée à chaque appel. Avec un aller-retour de 50 ms, l'incertitude reste sous 25 ms, bien en dessous du seuil de 300 ms.
- Les segments HLS d'une conversion ne commencent pas tous au même endroit qu'en lecture directe. Un saut tombe donc sur une image clé un peu différente d'un appareil à l'autre, et le calage par vitesse rattrape la différence en quelques secondes.
- Un membre qui laisse l'onglet en arrière-plan reste membre tant que son navigateur envoie des battements. S'il les ralentit au-delà de 20 s, il est retiré, puis réintégré à son retour en rejoignant le salon.
- Un salon ne montre que des noms d'affichage : ni adresse, ni nom d'appareil, ni compte d'un autre serveur.
