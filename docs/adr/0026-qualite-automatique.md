# ADR 0026 — La qualité automatique pendant la lecture

- **Statut** : Accepté le 2026-11-07 (demandé par l'utilisateur ; choix technique de l'architecture). Précise l'ADR 0011.
- **Date** : 2026-11-07

## Contexte

La qualité « auto » mesure le débit une fois, au démarrage. Si le réseau baisse ensuite, la lecture s'arrête pour remplir sa mémoire tampon, et rien ne change. L'ADR 0011 renvoyait l'ABR à une évaluation « avec une mesure du coût » ; le brief demande de ne pas simuler un ABR et une qualité automatique explicable, désactivable, sans oscillation excessive.

## Décision

- **Une seule rendition à la fois, annoncée comme telle.** Pas de playlist maître à plusieurs variantes. Le coût l'interdit sur la machine visée : le banc du GTX 1080 tient 3 flux HDR réels à 1,28× en occupant 7 cœurs, ce que trois variantes d'un seul spectateur consommeraient entièrement ; le Pixel 6 en a encore moins.
- **Le serveur décide, le client mesure et applique.** Le client ajoute à ses signaux de lecture ce qu'il mesure (`throughput_bps`, `buffer_ms`). Le signal répond `200` avec `adapt` quand il faut changer, sinon `204` comme avant. Le client ouvre alors une nouvelle session à la position courante avec `max_bitrate_bps`, comme il le fait déjà pour changer de qualité. La logique est au même endroit pour le web et la TV, et testée sans client.
- **Règles** (`internal/playback/adapt.go`) :
  - Descente immédiate si le débit mesuré est sous 110 % du débit envoyé avec moins de 10 s en mémoire, ou après 2 attentes en 45 s. Cible : le palier le plus haut qui laisse 30 % du lien libre.
  - Remontée d'un palier seulement si le palier suivant tient 1,8 fois, de façon stable 30 s, avec plus de 20 s en mémoire, et au moins 60 s après le dernier changement. Depuis le 2026-12-22, un lien qui porte 4 fois un palier le saute : un seul changement au lieu d'un par minute.
  - `max_bitrate_bps: 0` veut dire « aucune limite », jamais « rien d'appris ». Les applications jusqu'à la 1.4.2 confondaient les deux et redéclaraient leur mesure de départ : une TV a rechargé neuf fois en dix minutes le 2026-12-21 (1,6, 2, 4 Mb/s, puis 1,6 de nouveau), avec un lien mesuré à plus de 170 Mb/s. Corrigé dans les applications ; le serveur écarte aussi toute limite déclarée dans la minute qui suit sa levée, pour celles déjà installées.
  - Une remontée suivie d'une descente en moins de 2 min compte comme un échec : le délai double à chaque échec, jusqu'à 16 min.
  - Rien pendant les 20 s qui suivent un démarrage. Au-dessus du débit du fichier, la limite disparaît et la lecture directe peut revenir.
- **Paliers** : 20, 12, 8, 4, 2 et 1,2 Mb/s. Une limite baisse aussi la définition : 1080p à partir de 6,4 Mb/s, 720p à partir de 3,2, 480p à partir de 1,6, sinon 360p.
- **Désactivable et explicable** : seules les sessions en `quality: auto` sont concernées ; une qualité choisie à la main n'est jamais changée. Le plan de la nouvelle session porte `adapted` (sens, raison, débits).

## Limites assumées

- Un changement est un rechargement court, pas une bascule invisible d'un segment à l'autre.
- Le serveur ne voit pas le réseau : sans mesure du client, seules les attentes comptent.
- Une conversion trop lente pour la machine ressemble à un réseau lent quand elle provoque des attentes. Baisser la définition l'aide aussi, mais la cause n'est pas distinguée.
- L'état (échecs, délais) est en mémoire : un redémarrage du serveur l'oublie.
- La musique n'est pas concernée : pas de vidéo, débits faibles.

## Alternatives

- **Plusieurs variantes encodées en parallèle** : coût ci-dessus. À réévaluer pour les serveurs à carte graphique, ou avec des variantes pré-encodées si un usage réel le justifie.
- **Variantes à la demande derrière une playlist maître** : les lecteurs choisiraient seuls, sans code client, mais il faudrait des playlists complètes dès le départ et des images clés alignées entre encodages. Gros chantier sur le moteur, repoussé.
- **Changer d'encodage dans la même playlist** : pas de rechargement, mais une playlist d'événements ne se réécrit pas, et ce qui est déjà produit d'avance serait lu avant que le changement n'arrive : jusqu'à une minute de retard, justement quand le réseau manque.
