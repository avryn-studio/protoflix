# ADR 0069 — Traduction des sous-titres par IA

- **Statut** : **Accepté** le 2026-12-13, avec les réponses du propriétaire (§8). Codé : serveur, site, TV et téléphone.
- **Précise** : ADR 0022 (fonctions éteintes par défaut, secrets scellés), ADR 0024 lot 8 (sous-titres gardés hors de la bibliothèque), ADR 0068 (priorité à la lecture).

## 1. Le cas réel

Une série dont certaines scènes, dans une autre langue, portent une traduction anglaise **gravée** dans l'image, sans piste de sous-titres dans le fichier. Vérifié le 2026-12-13 sur de vrais fichiers, avec le repérage du §3 : un épisode en AVI 608×336 en contient 124 passages.

Le besoin est donc le texte gravé : aucune piste anglaise à traduire n'existe dans ces fichiers.

## 2. Décision : dans le cœur du serveur, éteint d'office

> **Changé le 2026-12-22**, à la demande du propriétaire : la traduction est maintenant un **module du catalogue** (Modules, « Traduction des sous-titres par IA »), activé et réglé là. Il est intégré au serveur, comme Mega-Debrid ou les listes IPTV, pour les raisons ci-dessous. Les réglages déjà faits sont gardés, et l'API ne change pas.

Une fonction du serveur (`subtitles.ai`, `Manifest.Core`), pas un module téléchargeable : elle a besoin des fichiers, de notre FFmpeg, de la file de tâches et du magasin de sous-titres, qu'un module confiné n'a pas. Elle suit le chemin de TMDB : réglages dans `modules.Service`, clé scellée par `secretbox`, jamais renvoyée (`has_value` seulement), erreurs du fournisseur réduites à un code avant tout journal.

Trois sources, la même fin (un WebVTT gardé par `subtitles.Store`) :

1. **piste texte** : répliques lues par FFmpeg, traduites par lots, temps gardés ;
2. **piste image** (PGS, VobSub, DVB) : chaque image de réplique est lue et traduite d'un coup par un modèle qui voit ;
3. **texte gravé** : passages repérés sur place (§3), une bande d'image par passage, lue et traduite d'un coup. Le modèle peut répondre « ce n'est pas une réplique » (générique, enseigne).

Pas d'OCR local : Tesseract serait une dépendance lourde, avec ses données par langue, pour un résultat à traduire de toute façon.

## 3. Repérer le texte gravé sans rien envoyer

Paquet `subtitles/burned`, bibliothèque standard. FFmpeg donne le bas de l'image (22,5 % de sa hauteur) en gris, 1280×288, 4 fois par seconde ; on cherche à la moitié de cette taille. La hauteur permise d'une ligne suit la forme de l'image : un film très large y est plus étiré. On cherche des traits clairs et fins bordés de sombre, en lignes centrées, qui restent en place pendant que le film bouge. Rien ne quitte la machine à cette étape.

L'image gardée d'un passage prend, en chaque point, le plus sombre de toutes ses images : les lettres restent, le film derrière s'éteint. Elle est plus facile à lire et montre moins du film.

Première mesure du repérage, en 640×144, le 2026-12-13 sur la tour (5700G, 4 fils de décodage, FFmpeg 9.0.2 du système, un passage de chaque, pas de charge lourde voulue en parallèle) :

| Épisode | Temps | Passages | Contrôle |
|---|---|---|---|
| Épisode A, XviD 608×336 | 5 s | 124 | une réplique manquée connue (2:02), un faux passage connu (générique, 6:35) |
| Épisode B, H.264 1080p | 85 s | 172 | 168 sur une réplique « forced » ; 164 des 173 répliques couvertes, soit 95 % |
| Épisode C, HEVC 1080p | 190 s | 3 | aucun sur une réplique « forced » : pas de texte gravé |

Avec la version codée, en 1280×288 et images gardées comprises, l'épisode A prend 11 s sur la même tour (une mesure, `go test`, compilations possibles à côté) et donne 125 passages, 946 Ko d'images.

Pas mesuré sur le Pixel. Limites : texte centré et clair en bas de l'image ; ni texte coloré, ni texte en haut.

## 4. Afficher le français

Sur un **bandeau noir qui cache l'anglais** (choix du propriétaire). Le WebVTT gardé dit où : `line` donne le bas, `position` le milieu, `size` la largeur, et une classe la hauteur en millièmes de l'image (`bandNNN`), que WebVTT ne sait pas dire. Le site, la TV et le téléphone le dessinent sur l'image du film, sans compter les bandes noires de l'écran. Un autre lecteur, ou un Chromecast, montre la réplique à cette place, sur fond noir, sans la garantie de tout cacher.

La piste s'appelle « Traduit par IA », est marquée « forcée » pour le texte gravé, se retire comme les autres et se refait. Un fichier qui ne dit pas la langue parlée, comme un vieil AVI, la montre d'office à qui a cette langue dans ses préférences.

## 5. Fournisseurs

Deux protocoles, en `net/http` :

- **Claude** : `POST /v1/messages`, `anthropic-version: 2026-10-21`, sortie structurée (`output_config.format`). Pas de SDK : deux appels ne justifient pas une dépendance, et l'autre protocole est de toute façon nécessaire.
- **Compatible OpenAI** : `POST {adresse}/chat/completions`, pour OpenAI, Ollama, LM Studio, llama.cpp. Clé facultative. Une IA locale doit savoir lire les images pour les cas 2 et 3 ; l'essai le vérifie.

Trois choix à l'écran, chacun avec ses propres réglages et sa propre clé : Claude, OpenAI, une autre IA. Changer de choix n'envoie jamais la clé de l'un à l'autre. Hors de la maison, l'adresse doit être en `https` ; une IA annoncée « chez vous » ne peut joindre que des adresses du réseau local.

Avec Claude, l'effort est `low` (lire et traduire une phrase ne demande pas plus), et `fallbacks: "default"` est activé : si les garde-fous du modèle refusent une réplique de film, l'API la confie à un autre modèle de Claude. Un refus qui reste coupe le lot en deux, pour ne perdre que la réplique en cause.

Adresse, modèle et clé réglables, bouton d'essai (avec une petite image fabriquée par nous, jamais une image de film). Seul un administrateur lance une traduction : elle coûte de l'argent.

## 6. Ce qui part, et le coût

L'écran le dit avant de lancer : le texte des répliques, ou des bandes du bas de l'image, plus le titre ; jamais le fichier, le son, ni les comptes. Avec une IA locale, rien ne sort de la maison.

Le repérage tourne d'abord : l'estimation affichée repose sur le vrai nombre de passages, et rien n'est envoyé avant l'accord.

**Mesuré** le 2026-12-13, une fois, sur l'épisode A (XviD 608×336) : 125 passages repérés en 12 s, traduits en 40 s par Claude Opus 5.5 (effort `low`, serveur de développement sur la tour, API publique), 124 répliques gardées, un passage écarté. 16 037 jetons en entrée, 4 283 en sortie, **0,15 $**. L'estimation montrée avant était de 0,26 $ ; elle comptait 75 jetons de sortie par réplique pour 34 mesurés, et en compte maintenant 50. Relecture du français : naturel, tutoiement et vouvoiement compris ; l'exactitude n'a pas été vérifiée contre chaque image.

Même nombre de jetons, aux prix publics relevés le même jour sur platform.claude.com (Sonnet et Haiku **pas essayés**) :

| Modèle | Entrée / sortie, par million | Cet épisode |
|---|---|---|
| Claude Opus 5.5 | 4 $ / 20 $ | 0,15 $ (mesuré) |
| Claude Sonnet 5.5 | 2 $ / 10 $ | environ 0,08 $ |
| Claude Haiku 5.5 | 0,10 $ / 0,50 $ | moins de 0,01 $ |

Les prix changent : l'écran donne toujours les jetons, et le prix seulement pour les modèles connus, avec la date du relevé.

## 7. Deux tâches et un accord

`subtitles.lines` repère, `subtitles.translate` traduit : une de chaque par fichier, une saison en met une par épisode. Entre les deux, l'accord de l'administrateur, donné pour une destination précise (fournisseur, adresse, modèle) : si elle change, il est redemandé. Le départ est inscrit au journal d'audit.

Elles passent par `givingWay` (ADR 0068) : FFmpeg en priorité basse, suspendu pendant une lecture qui en a besoin. Les lots déjà traduits sont gardés dans le dossier de données : une reprise ne repaie pas. Pas de table ni de migration.

## 8. Réponses du propriétaire, le 2026-12-13

1. Essai réel avec Claude, sur un épisode.
2. Modèle d'office : Claude Opus 5.5.
3. Bandeau noir par-dessus l'anglais.
