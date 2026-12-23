# ADR 0043 — L'économiseur d'écran de la TV : un module, dessiné par l'application

- **Statut** : Accepté, le 2026-11-10 (« Oui, lance-le »). Contrat de la scène : [`api/screensaver/scene.schema.json`](../../api/screensaver/scene.schema.json), exemple dans `api/screensaver/examples/` ; route `GET /api/v1/screensaver/scene` dans `api/openapi.yaml`.
- **Prolonge** : ADR 0022 (modules intégrés, réglages typés), ADR 0023 (application TV), ADR 0030 (surfaces des modules).

## Contexte

Jellyfin montre un économiseur d'écran quand on reste longtemps sans toucher la télécommande. L'utilisateur en veut un pour ProtoFlix, « vraiment super joli », puisqu'il restera affiché jour et nuit à la TV :
- en fond, des images de films et de séries qui défilent, très assombries, avec un vignettage ;
- l'heure, la date et une horloge à aiguilles ;
- de petites bulles d'information : la météo, des infos de Home Assistant (consommation, présences, notes et tâches), d'autres connecteurs ;
- la musique en cours, quand elle joue en fond : l'écran doit pouvoir se mettre en veille pendant l'écoute.

## Ce que l'utilisateur a tranché (2026-11-10)

- **Où** : dans l'application après quelques minutes sans action, **et** comme économiseur du système Android TV. Pour le second, l'utilisateur le choisit lui-même dans les réglages de la TV.
- **Un seul module** porte l'économiseur : ses réglages et tous ses connecteurs. L'application dessine ce que le module lui envoie.
- **Les premiers connecteurs** : la météo, Home Assistant, « Ce soir sur ProtoFlix », et les photos de l'espace privé.
- **Le fond** : des images de films et de séries par défaut. Les photos privées sont une option, **désactivée de base**.

## Décision proposée

### Un module intégré, `screensaver`

Un module intégré (ADR 0022), dans le processus du serveur, comme `downloads` : « Économiseur d'écran ».
- **Ses réglages typés** :
  - le délai avant l'économiseur dans l'application (5 min par défaut) ;
  - les connecteurs actifs et leurs réglages ;
  - les photos privées (non par défaut) ;
  - une veille de nuit plus sombre, avec ses heures.
- **Une scène par compte** : `GET /api/v1/screensaver/scene?client=tv` rend tout ce que l'économiseur affiche pour la personne connectée, car les photos privées et « Ce soir » dépendent d'elle. Le schéma fait foi ; l'exemple ci-dessous en est un aperçu.

La scène est **typée**, pas faite des blocs génériques de l'ADR 0030. Un économiseur affiché jour et nuit doit être dessiné avec soin, élément par élément : un bloc générique ne le permet pas. Une sorte de carte que l'application ne connaît pas est ignorée, comme un bloc inconnu dans une surface.

```json
{
  "refresh_s": 300,
  "backdrops": [ { "url": "/api/v1/artwork/…?w=1920", "title": "Interstellar", "item_id": "…" } ],
  "clock": { "seconds": true, "night": { "from": "23:00", "to": "07:00" } },
  "cards": [
    { "kind": "weather", "place": "Lyon", "now": { "temp_c": 12.4, "code": 3 },
      "today": { "min_c": 8, "max_c": 15, "rain_mm": 0.4 }, "hours": [ { "at": "15:00", "temp_c": 14, "code": 2 } ] },
    { "kind": "entities", "title": "Maison", "items": [
      { "label": "Consommation", "value": "1,2 kW", "icon": "zap" },
      { "label": "Léa", "value": "À la maison", "icon": "user" } ] },
    { "kind": "tasks", "title": "Courses", "items": [ { "text": "Pain", "done": false } ] },
    { "kind": "tonight", "next": { "item_id": "…", "title": "Tulsa King", "subtitle": "S04E05" },
      "new": [ { "item_id": "…", "title": "L'Odyssée" } ] }
  ]
}
```

### Les connecteurs

- **Météo** : Open-Meteo, gratuit et sans compte.
  - Le réglage est une ville. Le serveur la situe une fois, par le géocodage d'Open-Meteo.
  - Il n'envoie ensuite que des coordonnées arrondies au dixième de degré, et garde la réponse 15 minutes.
- **Home Assistant** :
  - les réglages sont l'adresse et un jeton d'accès longue durée, de type `secret` : il ne sort jamais du serveur ;
  - l'administrateur choisit des entités, avec une étiquette s'il le souhaite. Les listes de tâches (`todo`) deviennent une carte « tasks » ;
  - le serveur interroge Home Assistant toutes les 30 s pendant qu'un économiseur est affiché, et pas le reste du temps.
  - **Exception déclarée** : Home Assistant est sur le réseau local. Ce module peut joindre **la seule adresse configurée**, même privée ; la règle « adresses privées refusées » du module de téléchargements reste inchangée.
- **Ce soir sur ProtoFlix** : le prochain épisode à regarder et les derniers ajouts, tirés de ce que le serveur sait déjà.
- **Photos privées** (option, désactivée) : celles de l'espace privé de la personne, en fond, seules ou en alternance avec les films.

### L'application TV

- **Deux façons de démarrer** :
  - un `DreamService` « ProtoFlix », que l'utilisateur choisit comme économiseur du système ;
  - dans l'application, après le délai réglé sans touche, jamais pendant une vidéo.
  - Les deux affichent la même scène.
- **La musique** :
  - pendant l'écoute en fond, l'application ne garde plus l'écran allumé ; l'économiseur se lance et montre une carte « En cours » (pochette, titre, artiste, progression) ;
  - la musique est connue de l'application, pas du serveur.
- **Le rendu** :
  - les images de fond en fondu enchaîné lent (environ 40 s chacune), avec un zoom à peine perceptible pendant qu'elles restent ;
  - assombries d'environ 70 %, avec un vignettage radial et un grain très léger ;
  - une grande heure en chiffres fins, la date, et une horloge à aiguilles fines dont la trotteuse glisse ;
  - les bulles en verre dépoli discret, dans un coin.
- **Protection de l'écran** : tout se décale de quelques pixels chaque minute, et la composition change de coin chaque heure. La nuit, plus sombre encore.
- **Sobriété** :
  - les images sont décodées à la taille de l'écran, avec une seule animation à la fois sur le fond ;
  - sur une TV peu puissante, le zoom s'arrête et seul le fondu reste ;
  - toute touche quitte l'économiseur, sauf celles de la musique (pause, lecture, suivant, précédent) quand un morceau est en cours : elles agissent sur la musique et l'économiseur reste (2026-12-22, `MusicKeys`).

## Un second écran : le feu de cheminée (2026-12-22)

La personne choisit entre « Images et horloge », qui reste le choix de départ, et « Feu de cheminée ». Le choix est propre à la TV (`Store.saver`). Le délai et l'activation du module valent pour les deux ; sans le module, seul un feu choisi démarre, après cinq minutes.

- **Technique** : les flammes sont une simulation de gaz en 3D calculée une fois sur un PC et gardée en vidéo H.264 muette, dont la fin se fond dans le début. La TV la décode avec son circuit vidéo, et un rendu OpenGL ES 3 éclaire l'âtre image par image d'après cette vidéo.
- **Lumière** : l'éclairage de l'âtre est calculé une fois pour sept sources (le pied et le haut des flammes, à gauche, au milieu et à droite, et les braises). La TV les dose à chaque image d'après la vidéo : une flamme qui monte éclaire le haut des briques et déplace les ombres. Les chenets et le bois charbonné ont leurs reflets.
- **Feu de Noël** (2026-12-23) : un troisième choix. Le même feu et la même vidéo, avec un âtre calculé à part : guirlande de sapin, petites lampes qui scintillent, boules et cadeaux. Il se choisit à la main, aucune date ne l'impose.
- **Écarté** : une simulation 2D calculée sur la TV (pas assez réaliste, et lourde pour une puce modeste), une simulation 3D en direct (hors de portée d'une TV), AGSL (Android 13 au moins), une vidéo du commerce (droits, boucle visible, aucun lien entre la lumière et le texte).
- **Droits** : l'âtre et les flammes sont calculés par `apps/tools/hearth`. Rien ne vient d'ailleurs.
- **Sans son** : un crépitement a été essayé, le propriétaire n'en veut pas.
- **Repli** : une image fixe quand OpenGL ES 3, le décodeur ou la vidéo manquent, et quand les animations sont coupées dans le système.
- **Charge** : le rendu descend de 1920×1080 à 1600×900, puis à 1280×720, tant qu'il ne tient pas 28 images par seconde. La TV retient cette taille jusqu'à la version suivante de l'application.
- **Régularité** : chaque image du film est affichée à son heure (`eglPresentationTimeANDROID`), et le film est joué au rythme exact de l'écran (59,94 Hz sur la TV de référence). Avant cela, 39 % des images duraient trop ou trop peu, pour une moyenne juste de 30 par seconde.
- **Protection de l'écran** : le cadrage dérive lentement, l'heure se déplace et change de côté chaque heure, et la nuit est plus sombre.

## Autres connecteurs possibles, à choisir

- **Agenda du jour** : un calendrier ICS ou CalDAV (Google, Nextcloud).
- **Sorties à venir** : « le prochain épisode de Tulsa King sort dans 3 jours », d'après les dates de diffusion de TMDB pour les séries suivies.
- **Qui regarde quoi** et les téléchargements en cours sur le serveur.
- **Transports** : les prochains passages à un arrêt.
- **Soleil et lune** : lever, coucher, phase. Calculés sur place, sans aucune requête.
- **Qualité de l'air et pollens** : Open-Meteo aussi.
- **Sonnette ou caméra** (via Home Assistant) : l'image de l'entrée s'affiche quelques secondes quand quelqu'un sonne.
- **Ce jour-là** : un film de la bibliothèque sorti un jour comme aujourd'hui.

## Lots

1. Le contrat de la scène (`api/screensaver/scene.schema.json`, exemples) et le module avec ses réglages, sans connecteur.
2. La scène côté serveur : les images de fond, « Ce soir », la météo, les photos privées.
3. L'application TV : le `DreamService`, l'économiseur dans l'application, le rendu, la musique. Vérifié à l'écran sur la TV de référence, de jour et de nuit.
4. Home Assistant : les entités, puis les tâches.
5. Les connecteurs choisis dans la liste ci-dessus.

Les lots 2 et 3 peuvent avancer en même temps une fois le lot 1 fait.
