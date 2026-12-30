# ProtoFlix pour Android TV : mesures

Ce qui suit est mesuré, jamais estimé. Chaque tableau dit sur quoi, et ce qu'il ne prouve pas.

## Appareil

HYUNDAI 4K Android TV (Konka) : Realtek RTD2851A, 4 cœurs, userland 32 bits (armeabi-v7a), GPU Mali-G31, 2 Go de RAM, Android 14, interface en 1920×1080 sur dalle 4K, HDR10 et HLG. Réseau : Wi-Fi. Serveur : `protoflix-test` sur Pixel 6.

Le 2026-11-07, sur la version optimisée (`assembleRelease`, compilée avec `cmd package compile -m speed-profile`). Jellyfin pour Android TV 0.19.10, le client déjà installé sur la TV.

## Taille, démarrage, mémoire

| Mesure | ProtoFlix 0.1.0 | Jellyfin 0.19.10 |
| --- | --- | --- |
| APK | 2,4 Mo | 44 Mo |
| Démarrage à froid, `am start -W`, 5 essais | 337 à 513 ms, médiane 358 | 596 à 1 006 ms, médiane 812 |
| Mémoire (PSS) après ouverture de l'accueil | 37 à 59 Mo | 90 Mo |

**Limites** : `am start -W` mesure jusqu'à la première image de l'activité, pas jusqu'à l'accueil rempli. Les deux applications n'affichent pas le même contenu : leur écart de mémoire et de démarrage reste indicatif. L'application a été compilée avec son profil juste avant la mesure ; une installation neuve démarre plus lentement au tout premier lancement (1,1 s mesurée, écran de connexion).

## Fluidité de l'accueil

Parcours : 3 tours de 11 pressions (haut, bas, gauche, droite), une toutes les 0,5 s. `dumpsys gfxinfo`, durée de chaque image.

| Version, réglage | Images | Saccadées | Médiane | 90 % | 95 % | 99 % | GPU médiane |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Avant composition des scènes, Équilibré | 345 | 100 % | 117 ms | 150 ms | 150 ms | 150 ms | sature la mesure |
| **Après, Auto (Équilibré)** | 569 | **9,8 %** | **21 ms** | 36 ms | 48 ms | 89 ms | 5 ms |
| Après, pressions rapprochées | 145 | 6,9 % | 21 ms | 38 ms | 44 ms | 48 ms | 7 ms |
| **Version livrée, Auto (Équilibré)** | 580 | **11,6 %** | **18 ms** | 38 ms | 48 ms | 77 ms | 5 ms |
| Après, Léger | 113 | 30 % | 15 ms | 44 ms | 48 ms | 57 ms | 5 ms |

**Lecture** :
- Léger dessine moins d'images, car il ne fait aucune animation : chaque image y est un changement d'écran complet. Son pourcentage de « saccadées » n'a donc pas le même sens.
- **Référence** : l'accueil de Jellyfin, ce matin-là, sur un parcours comparable : 248 images, 6 % saccadées, médiane 14 ms, 90 % à 24 ms. **Ce n'est pas la même charge** : sa page est plate, sans image plein écran, alors que chaque étage de ProtoFlix en montre une. Ce chiffre situe l'appareil, il ne départage pas les deux clients.

### Reprise le même jour, avec un témoin

Dans la journée, la TV a ralenti pour toutes les applications : **Jellyfin est passé de 14 à 31-32 ms de médiane**, sans changement de son côté. La cause n'est pas trouvée. Les chiffres du tableau précédent ne se comparent donc pas à ceux-ci, et chaque série doit désormais passer Jellyfin juste à côté.

| Même parcours (3 essais) | Janky | Médiane | 90 % | 99 % | Mémoire (PSS) |
| --- | --- | --- | --- | --- | --- |
| ProtoFlix avant | 20 à 24 % | 30-31 ms | 48-53 ms | 73 ms | 38 à 44 Mo |
| ProtoFlix après | 19 à 23 % | 27-30 ms | 46-48 ms | 53-61 ms | 45 à 61 Mo |
| Jellyfin, témoin (2 essais) | 19 et 22 % | 31-32 ms | 48 ms | non relevé | 96 Mo (autre parcours, plus court) |

**La cible de moins de 5 % n'est pas atteinte, et `gfxinfo` ne bouge presque pas : ce gain tient dans la marge des essais.** Ce compteur mesure surtout une attente que les deux applications subissent autant :
- L'écran compose chaque image par le GPU (`composition=CLIENT`, une couche matérielle au plus), une charge qui ne dépend pas de l'application.
- Le fil de rendu attend alors un tampon libre (`dequeueBuffer`, environ 10 ms par image), et le fil principal attend le fil de rendu (`postAndWait`, 3,7 s sur 16 s). Il ne calcule réellement que 1,3 s sur ces 16 s.
- Un cadre « lent » n'est pas toujours un cadre perdu : sur un premier relevé, 92 % des images de ProtoFlix et 95 % de celles de Jellyfin arrivent à l'écran à l'intervalle normal. Les deux pourcentages comptent aussi le temps mort entre deux pressions : ils situent l'ordre de grandeur, ils ne classent pas les deux clients.

Ce que l'application maîtrise se mesure ailleurs, et là le gain est net. Sonde temporaire à chaque vsync du fil principal, retirée ensuite ; aucun trou au repos sur 20 s.

| Fil principal, 33 pressions envoyées en 20 s (les 2 dernières vont au menu) | Avant (1 essai) | Après (3 essais) |
| --- | --- | --- |
| Trous d'au moins 25 ms | 88 | 43 à 58 |
| Temps perdu | 3,3 s | 1,4 à 2,0 s |
| Pire trou | 99 ms | 33 à 49 ms |
| Pire trou après haut ou bas | 99 ms | 49 ms |

| Trace système, 16 s de parcours | Avant | Après |
| --- | --- | --- |
| Fils de fond (décodage, préparation) | 9,6 s de processeur | 1,4 s |
| Ramasse-miettes de l'application | 1,0 s | 0,12 s |
| Envoi d'une image 3840×2160 au GPU | jusqu'à 129 ms de blocage | aucun |

**Limites** : le « après » de ces deux tableaux précède le dernier changement (préchargement sans décodage, mémoire), qui ne peut qu'alléger les fils de fond. Aucun essai ne juge la sensation à l'œil. Le fondu entre images n'a pas été testé avec les vraies images. Que le préchargement sans décodage récupère bien les fichiers n'est pas vérifié : tous étaient déjà sur le disque. S'il échoue, l'image se charge à l'appui.

Ce qui a produit le gain :
- Les images de fond sont demandées à la bonne taille : 1440 renvoyait l'original, jusqu'en 3840×2160, pour une scène de 1280.
- La bande de titres reste la même d'un étage à l'autre, et son défilement passe par un calque au lieu de remesurer la liste à chaque image.
- L'index des étages ne refait plus la mise en page de ses textes.
- Le préchargement ne décode plus, et les images sources ne restent plus en mémoire une fois la scène préparée.

## Lecture

Le 2026-11-07, `androidtv@1` déployé sur le serveur d'essai. Bibliothèque réelle, Wi-Fi.

| Essai | Résultat | Source |
| --- | --- | --- |
| Image et son sur la TV | confirmés à l'œil et à l'oreille par le propriétaire, lecture directe et TV en direct comprises ; synchro son et image bonne | constat |
| Spider-Man, HEVC 10 bits 3832×1600, Dolby Vision 8.6, AC-3 5.1 | lecture directe, aucun ffmpeg. Surface PQ BT.2020 (base HDR10), son AC-3 envoyé au décodeur matériel | panneau du plan, `dumpsys SurfaceFlinger`, `audio_flinger` |
| Démarrage d'une lecture directe | entre 0,9 et 1,8 s de la création de la session aux premiers rapports de lecture (2 essais, 2 films) : ordre de grandeur, pas une mesure de la première image | journal du serveur |
| The Dog Stars, passage en VO (E-AC-3 Atmos) | reste en lecture directe, aucun ffmpeg, sortie E-AC-3. La piste est choisie dans le fichier par le lecteur | panneau, `audio_flinger` |
| Interstellar, DTS (non déclaré par la TV) | image copiée, son converti en AAC 5.1 par le serveur | panneau, `ps` sur le serveur |
| Forrest Gump, sous-titres image incrustés | transcodage 1920×802 H.264, tone mapping. 2,4× au départ, puis le serveur se met en pause à 60 s d'avance ; 2 min 20 de lecture sans coupure, 115 % de processeur | index de la conversion, capture |
| Changement de qualité en plein film (720p, 480p, 1080p) | The Dog Stars, HDR converti : d'abord « Une erreur est survenue » dans 2 essais sur 3. Cause : la première liste de la conversion annonce une durée cible de 0, que le lecteur prend pour une liste bloquée. Après correction : 4 essais sur 4, à la bonne position, même quand l'erreur survient | capture, relevé de la liste sur le serveur |
| Sous-titres texte sur une sortie convertie, après un saut | conformes au fichier à 1:06:51, 1:06:57, 1:07:03 | capture contre `.srt` extrait |
| Passer le générique | Tulsa King S4E1 : bouton à 4:53, saut à la fin du générique, télécommande toujours active après son départ ; OK met en pause hors marqueur | capture |
| Chapitres | nom du chapitre affiché pendant l'avance (The Dog Stars) | capture |
| Récap (« Précédemment dans… ») | lu dans les sous-titres complets : S4E1 de 0:11 à 1:39, S4E2 de 0:10 à 1:08, S4E3 de 0:10 à 1:09. Saison 3 : rien, elle n'a que des sous-titres forcés, et le son ne le révèle pas (7 épisodes comparés) | lecteur du serveur sur les vrais fichiers |
| 40 appuis d'avance en 5 s sur une conversion | avant : rafale de requêtes, 3 sessions orphelines, film avancé de 4 min seulement. Après : une seule requête, 31:18 → 51:22, un seul ffmpeg | journal du serveur, capture |
| Sous-titres texte, lecture directe | conformes au fichier à 37:21, 37:34, 37:38. La position `{\an8}` et l'italique sont ignorés | capture contre `.srt` extrait |
| Fin d'un épisode | avant : image figée sans suite en lecture directe. Après : compte à rebours, épisode suivant lancé | capture, journal |
| Redémarrage du serveur en pleine lecture | une seule session rouverte, reprise seule au bon endroit (cas d'un transcodage) | journal, capture |
| Lecteur de la TV en direct | programme et horaires, zapping, liste des chaînes, pause avec « En différé −1:13 », retour au direct ; 40 requêtes sans erreur après une minute de pause. Image et son confirmés par le propriétaire | capture, journal du serveur |
| TV en direct, France 2 et Arte (Freebox v8) | ouverture de la chaîne en 3 à 3,5 s côté serveur, 15 segments de 2 s produits en 30 s (temps réel), aucun paquet refusé. Ré-encodage logiciel : 340 à 360 % de processeur sur le Pixel, 65 °C. Après un changement de chaîne, deux ffmpeg tournent jusqu'à 45 s ; sortie : tout s'arrête en 45 s | journal du serveur, `ps`, `dumpsys SurfaceFlinger` |
| Format d'image d'un film en 2,39:1 | d'abord étiré sur tout l'écran (vu par le propriétaire) ; corrigé et confirmé à l'œil sur Spider-Man. The Dog Stars paraît encore étiré au propriétaire, sans certitude : fichier en 3840×1600 à pixels carrés, sans bandes incrustées, affiché en 3840×1600 avec 280 pixels de bande en haut et en bas. L'application ne le déforme pas ; un défaut de cet encodage n'est pas exclu | `dumpsys SurfaceFlinger`, `ffprobe`, `cropdetect` |
| Reprise à la position enregistrée | reprend à la position du serveur | capture |
| Ouverture sans recadrage (The Dog Stars, 2,39:1) | surface à `0 280 3840 1880` environ 1 s après l'appui comme en pleine lecture. Le lever du rideau sur la vidéo reste à juger à l'œil | `dumpsys SurfaceFlinger` |
| Page TV, 12 chaînes parcourues, 2026-11-07 | Cinéma : 566 images, 4 % en retard, 23 ms en médiane, 32 ms à 90 %, 105 ms à 99 %, GPU 7 à 8 ms ; mémoire 52 Mo, 66 Mo chaîne ouverte. Léger : GPU 6 ms ; mémoire 48 Mo, 54 Mo chaîne ouverte. Ses percentiles ne se comparent pas à ceux de Cinéma : sans animation, seules 48 images sont dessinées. Pas d'équivalent dans Jellyfin à mettre en regard | `gfxinfo`, `meminfo` |
| Titre ajouté sur le serveur | L'Odyssée au catalogue à 20:12 ; l'app relit ses listes seule toutes les 2 min (20:23:02, 20:25:02) et s'arrête pendant l'économiseur d'écran | journal du serveur |
| Signaux de la qualité automatique | lecture directe de The Dog Stars : 156 à 174 Mb/s, avance de 13 à 43 s, envoyés toutes les 10 s. L'estimation d'ExoPlayer restait figée à 3,2 Mb/s sur un film envoyé d'un bloc, d'où une mesure propre à l'app. Aucune baisse de qualité déclenchée : le réseau n'a pas été limité | signaux lus sur le serveur |
| Fiche de série, 8 épisodes puis 8 personnes parcourus, 2026-11-07 vers 21 h 45, TV dans son état lent | Cinéma : 551 images, 38 ms en médiane, 53 ms à 90 %, GPU 11 à 13 ms ; 83 Mo. Léger : 84 images, 26 ms en médiane, 36 ms à 90 %, GPU 10 à 12 ms ; 77 à 88 Mo. Une heure plus tôt, Cinéma faisait 14 ms en médiane et 5 ms de GPU, sur 72 images : seule une série faite d'affilée se compare | `gfxinfo`, `meminfo` |
| Mise à jour depuis le serveur, 2026-11-08 | 0.2.0 signée avec la clé définitive, puis 0.2.1 posée sur le serveur d'essai : point sur Réglages, ligne dans À propos, téléchargement et empreinte vérifiés, autorisation des sources inconnues donnée par le propriétaire, 0.2.1 installée à 09:44:48, compte toujours connecté après. Le panneau d'autorisation de cette TV disait d'abord « Aucune application ne peut effectuer cette action » | capture, `dumpsys package` |
| Fenêtre de mise à jour, 2026-11-29 vers 17 h | 0.2.10 (vc12) vers 0.2.12 (vc14) : fenêtre ouverte au démarrage à froid seulement (vérification au lancement puis toutes les 12 h, une app restée ouverte ne la montre pas), focus sur « Mettre à jour » ; OK puis confirmation d'Android (focus d'abord sur « Annuler »), 0.2.12 installée, point de Réglages parti. Après l'installation, Android rend la main à l'app d'avant (YouTube), pas à ProtoFlix | capture, `dumpsys package` |
| Économiseur après une musique finie, 2026-11-29 à 17 h, 0.2.12 | Inoubliable (single d'une piste, YouTube Music) lancé à 16 h 59 : à la fin, lecteur en pause à 3:04, sans suite ; économiseur à 17 h 05 avec la carte « En pause » ; Retour le ferme et rend le lecteur, plus d'écran noir. Après 15 min de pause, lecteur libéré (service de musique arrêté, carte absente de l'économiseur à 18 h 03) ; Retour rend la page de l'album, Lecture au focus, plus d'écran noir | capture |
| File de musique du serveur (ADR 0057), 2026-11-29 vers 18 h 50, 0.2.13 | Chalk Outlines (Ren, single d'une piste) lancé depuis « Écoutés dernièrement » : `POST /music/queue` 200 en 2,3 s, « À suivre : Océan · Cozik » affiché ; Aléatoire activé puis coupé, gardé dans les réglages du compte (`PATCH` 200) ; position envoyée toutes les 10 s (204) ; à la fin du titre, Océan enchaîné seul, `advance` 200 en 33 ms ; l'économiseur montre « En cours : Océan ». Les six options tiennent à l'écran ; aucune n'a le focus à l'ouverture | capture, journal du serveur, base en lecture seule |
| Jeton scellé par le Keystore (audit V1, 246d0d45), 2026-11-29 à 22 h 21 | release de main ee354a44 posée sur la 0.2.13 connectée : accueil chargé, puis encore après un arrêt et un démarrage à froid ; tous les appels de la TV en 200 ou 204, aucun 401. Le secret d'appareil rangé par serveur n'est lu qu'à l'écran de connexion : pas revu. Revenir ensuite à une version d'avant le scellement déconnecterait la TV | capture, journal du serveur |
| Captures bloquées sur l'espace privé (audit V1, zone 7, a29a7ac5), 2026-11-30 | release posée sur la 0.2.14 sans déconnexion. Ma bibliothèque ouverte : fenêtre marquée SECURE, `screencap` vide. Retour à l'accueil : marque retirée, capture normale. La connexion et les codes : pas revus (il faudrait déconnecter la TV). « Continuer à regarder » sans l'espace privé : attend le serveur | capture, `dumpsys window` |
| Écran du serveur trouvé | « ProtoFlix (pixel6) » proposé après une réinstallation, code puis QR affichés ; un redémarrage du serveur fait afficher un nouveau code tout seul | capture |
| Sortie du lecteur | `DELETE` de la session, 204 ; ffmpeg arrêté | journal du serveur |

**Pas prouvé** :
- La sensation à l'œil de la fluidité vidéo. Une capture d'écran ne montre pas la vidéo : elle passe par un plan matériel, et `screencap` rend du noir à sa place.
- **Les aperçus d'image sur la ligne du film** : désactivés sur les deux bibliothèques du serveur d'essai, donc jamais affichés ici.
- **Les comptes mémorisés et le code rapide** : ils demandent une déconnexion puis une saisie de mot de passe ou de code par le propriétaire ; aucun code rapide n'existe sur le serveur d'essai.
- Le Dolby Vision profil 5 sur cette TV : jamais lu. Un clip d'essai de ce type est arrivé depuis ; sa décision, un refus de l'envoyer tel quel, est vérifiée hors ligne (voir « Lecture directe en 4K HDR »).

L'écran propose 60 et 30 Hz, pas de mode 24 Hz : un film à 23,976 images/s y est forcément montré avec une cadence irrégulière, et l'application n'y peut rien.

## V1.1

Le 2026-11-07, TV à son état lent du jour, serveur d'essai déployé.

| Essai | Résultat | Source |
| --- | --- | --- |
| Taille de l'APK avec le QR code (ZXing) | 2,33 Mo | fichier |
| Démarrage à froid, en alternance avec Jellyfin (8 essais chacun) | ProtoFlix 386 à 647 ms, médiane 552 ; Jellyfin 428 à 844 ms, médiane 691 | `am start -W` |
| Guide | 215 chaînes, réponse de 927 Ko en 228 ms sur 12 h. 20 descentes et 6 droites rapides : médiane 14 ms, 90 % à 48 ms, 99 % à 101 ms. Mémoire : 90 Mo sur 12 h gardées en cache ; ramenée à 6 h sans cache, **non remesurée** | `gfxinfo`, journal |
| Préférences de langues | enregistrées sur le serveur, valeur d'origine remise | base du serveur |
| Rangée Reprendre | titres en tête de « Ma sélection », image, progression et logo ; OK ouvre le lecteur | capture |
| Découverte | la TV trouve « ProtoFlix (pixel6) » à la bonne adresse en 0,4 s | journal temporaire |
| Connexion par code, côté serveur | code demandé par un faux appareil, saisi sur `/appareil`, session reçue, code à usage unique, session fermée ; 5 essais de codes erronés puis blocage ; 8 demandes par adresse | navigateur, script, tests |
| Écran du code sur la TV | code, QR et bouton de mot de passe affichés, avec une demande réelle au serveur | capture |
| Bouton « Passer le récap » | S4E2 : apparaît au récap, repart à 1:08 | capture |
| Règles de profil élargies à la main | aucun effet mesurable : 449 à 892 ms dans les deux sens de l'essai A/B/A, profil presque identique | `am start -W` |

**Pas prouvé** :
- Le circuit de bout en bout depuis la vraie TV déconnectée, et le QR scanné par un téléphone : ils demandent une déconnexion par le propriétaire.
- L'écran du serveur trouvé : la recherche est vérifiée, pas son affichage, qui demande d'oublier le serveur.
- La réponse mDNS vue depuis le PC de développement : aucune réponse reçue, sans doute à cause de son pare-feu. La TV, elle, la reçoit.

## Capacités déclarées par la TV

Détectées par `DeviceCaps`, lues dans Réglages › À propos le 2026-11-29 (0.2.10) :

- **Image** : AV1, HEVC et VP9 en 4096×2176 10 bits ; H.264 et MPEG-2 en 1920×1088 ; MPEG-4 en 1344×1088.
- **Son** : AAC 8 canaux, FLAC 8, MP3 2, Opus 8, Vorbis 8, MP2 2, AC-3 6, E-AC-3 8, TrueHD 8, DTS 8 et ALAC 8 (ces deux derniers par le FFmpeg embarqué).
- **Écran** : HDR10, HLG.

## 0.2.9 face à Jellyfin 0.20.1 (2026-11-29)

Même TV, même serveur (`protoflix-test`), son coupé. ProtoFlix 0.2.9 tel que publié (SHA-256 `bedf0a18…`, installé par sa fenêtre de mise à jour), Jellyfin pour Android TV 0.20.1, installé la veille. Les deux applications sont compilées par le système de la même façon (`speed-profile`, `bg-dexopt`). Chaque série alterne les deux applications, arrêtées (`am force-stop`) avant chaque essai.

### Taille, démarrage, mémoire

| Mesure | ProtoFlix 0.2.9 | Jellyfin 0.20.1 |
| --- | --- | --- |
| Paquet installé | 16,7 Mo (un APK) | 15,7 Mo (11,2 Mo + parties armeabi-v7a, fr et xhdpi) |
| Démarrage à froid, `am start -W`, 5 essais après un premier écarté | 339 à 451 ms, **médiane 373** | 414 à 689 ms, **médiane 433** |
| Mémoire (PSS) 15 s après l'ouverture, accueil chargé, 3 essais | 59,7 à 65,3 Mo, médiane 63,9 | 55,0 à 73,3 Mo, médiane 67,9 |

**Lecture** :
- Le démarrage reste devant, mais l'écart s'est resserré : Jellyfin est passé de 812 à 433 ms de médiane depuis la 0.19.10, et ProtoFlix de 358 à 373 ms.
- **La taille n'est plus un avantage.** De 2,4 Mo en 0.1.0, ProtoFlix est passé à 16,7 Mo, surtout par le décodage audio FFmpeg (DTS, TrueHD), embarqué pour toutes les architectures. Jellyfin, livré par le Play Store en parties, n'installe que ce que la TV utilise.
- La mémoire est du même ordre ; Jellyfin varie davantage d'un essai à l'autre.
- `am start -W` s'arrête à la première image de l'activité : l'écran de démarrage de Jellyfin et l'accueil de ProtoFlix ne sont pas le même écran.

### Fluidité de l'accueil

Parcours : 3 tours de 11 pressions de flèches (droite, droite, bas, droite, droite, gauche, bas, droite, haut, droite, gauche), une toutes les 0,5 s, lancées sur la TV elle-même, 15 s après l'ouverture. Jamais OK. `dumpsys gfxinfo`, remis à zéro avant chaque série.

| Série | Images | Saccadées | Médiane | 90 % | 95 % | 99 % | GPU médiane |
| --- | --- | --- | --- | --- | --- | --- | --- |
| ProtoFlix 0.2.9, Auto (Équilibré), 1 | 635 | **6,5 %** | 17 ms | 24 ms | 28 ms | 40 ms | 6 ms |
| Jellyfin 0.20.1, 1 | 530 | 12,5 % | 31 ms | 48 ms | 65 ms | 105 ms | 7 ms |
| ProtoFlix 0.2.9, Auto (Équilibré), 2 | 650 | **6,3 %** | 17 ms | 23 ms | 27 ms | 44 ms | 6 ms |
| Jellyfin 0.20.1, 2 | 550 | 10,9 % | 27 ms | 48 ms | 65 ms | 89 ms | 7 ms |

**Lecture** : ProtoFlix saccade deux fois moins que Jellyfin sur ce parcours, avec une image plein écran à chaque étage, et ses images sont plus courtes à chaque percentile. L'objectif de 5 % n'est toujours pas atteint. Les deux accueils n'ont pas la même charge : celui de Jellyfin a des rangées d'affiches sans image de fond.

### Fluidité dans l'état lent de la TV (2026-11-29, 12 h 35 à 13 h)

Même parcours, son coupé, 3 h après la série ci-dessus. La TV est retombée dans son état lent, déjà vu le 2026-11-07 : Jellyfin passe de 11 à 12 % à **23,5 %** d'images saccadées. ProtoFlix 0.2.10 (même code que la version publiée) : **19,6 à 27,2 %** sur 6 séries, médiane de 32 à 38 ms.

D'où vient le temps, par `gfxinfo framestats` (120 dernières images de chaque série) :

| Étape | ProtoFlix, médiane | ProtoFlix, 90 % | Jellyfin, médiane | Jellyfin, 90 % |
| --- | --- | --- | --- | --- |
| Entrée et animations | 1,3 ms | 4,4 ms | 0,7 ms | 1,1 ms |
| Mesure, placement, enregistrement du dessin | 0,9 ms | 2,7 ms | 0,7 ms | 1,6 ms |
| Envoi des commandes au GPU | 14,8 ms | 31,2 ms | 14,5 ms | 31,1 ms |
| dont attente d'un tampon libre (`DequeueBufferDuration`) | 10,1 ms | 25,4 ms | 8,6 ms | 25,1 ms |

L'app attend que le système lui rende un tampon. L'app dessine en 1920×1080 ; le système agrandit chaque image en 3840×2160 et la compose au GPU (`dumpsys SurfaceFlinger` : composition `CLIENT`), et c'est cette composition qui ralentit.

Retirer un élément de l'accueil à la fois ne change rien à cette attente : l'envoi au GPU reste entre 13,7 et 15,0 ms en médiane, que l'on retire l'image de fond, la bande d'affiches, le texte, l'index des étages ou le menu. Les séries saccadent de 18,9 à 22,4 %, dans la dispersion de deux séries complètes (23,7 et 27,2 %). Le fondu sous le menu, ajouté en 0.2.10, non plus : 29,9 % sans lui. Demander à la TV le traitement d'image minimal (`setPreferMinimalPostProcessing`, ALLM) : 23,3 et 22,9 %, contre 22,9 et 22,9 % sans, en alternance.

**Lecture** : dans cet état, la saccade vient de la TV, pas de l'app, et aucun réglage de l'accueil ne la réduit. Les améliorations de l'app ne se mesurent que dans l'état rapide, en alternance avec Jellyfin comme témoin. Les essais ont été faits avec des versions temporaires, non versionnées ; la 0.2.10 publiée a été remise ensuite.

## Taille de l'APK (2026-11-29)

La 0.2.10 publiée pesait 16,7 Mo, dont 13,5 Mo pour la bibliothèque FFmpeg, présente pour trois architectures (x86_64 4,97 Mo, arm64-v8a 4,59 Mo, armeabi-v7a 3,95 Mo) et rangée sans compression dans l'APK. Le code compilé pesait 2,35 Mo, déjà réduit par R8.

Deux changements dans l'app TV seule, sans rien retirer à une TV :
- **Plus de bibliothèques x86 et x86_64** : aucune Android TV n'est sur x86, seul l'émulateur l'était. Sur l'émulateur, le serveur convertit le son que le FFmpeg ne lit plus.
- **Bibliothèques compressées dans l'APK** (`useLegacyPackaging`) : la TV n'extrait que celle de son architecture.

| | 0.2.10 publiée | Après |
| --- | --- | --- |
| APK (téléchargement) | 16,7 Mo | **6,7 Mo** |
| Sur la TV (APK + bibliothèque extraite, hors compilation du système) | 16,7 Mo | **10,5 Mo** (6,7 + 3,9) |
| Jellyfin 0.20.1, pour comparaison | 15,7 Mo installés | |

Vérifié sur la TV : la bibliothèque `armeabi-v7a` est extraite (4 042 276 octets), et Réglages › À propos déclare toujours DTS et ALAC, que seul le FFmpeg embarqué apporte. Le démarrage n'a pas été remesuré : une bibliothèque extraite se charge comme avant, depuis un fichier.

## Lecture directe en 4K HDR (2026-11-29)

Mesuré sans toucher à la TV, de deux façons.

**1. Les lectures réelles.** Le serveur d'essai garde le plan de chaque lecture (`playback_sessions`). Lu en lecture seule le 2026-11-29 : toutes les lectures de l'appli TV sur un fichier de 3200 pixels de large ou plus, du 2026-11-07 au 2026-11-28.

Détail des 148 lectures :
- **135 gardent l'image d'origine** (copiée telle quelle) : 72 lectures directes, 45 remux, 18 transcodages du son seul.
- Le **remux** (45) touchait le Dolby Vision 8 en Matroska au tout début (11-07) et des fichiers encore en téléchargement (11-11, `file_arriving`, ADR 0048) : l'image reste intacte, seule l'enveloppe change.
- Le **son converti** (18) venait du DTS, de l'AC-3 et de l'E-AC-3 jusqu'au 11-10, avant le décodage audio FFmpeg embarqué (ADR 0042), puis de deux pistes AAC le 11-20 (`audio_codec_unsupported`, sans plus de détail dans le plan).
- **L'image convertie** (13) a toujours une raison qui n'est pas un défaut de déclaration : qualité choisie à la main (7, `user_requested_quality`), sous-titres image incrustés avant que l'appli les dessine elle-même (5, `subtitle_burn_in_required`), plafond de débit (1, `bitrate_exceeds_limit`).
- Depuis le 11-24 : **14 lectures sur 14 en lecture directe**, HDR10 avec AAC, DTS et E-AC-3.

**2. Tout le corpus, par la décision du serveur.** La fonction `Decide` du serveur, lancée hors ligne (test Go temporaire, non versionné) sur les 15 fichiers 4K présents. Elle a reçu les données d'analyse exportées de la base, et ce que l'appli TV déclare : HEVC 3840×2160 en 8 et 10 bits, HDR10 et HLG, H.264, les sous-titres image `pgs`, `dvb`, `vobsub`. Les fichiers comptent 10 films (6 HDR10, 3 Dolby Vision 8 sur base HDR10, 1 SDR) et 5 clips d'essai. Chaque piste audio a été essayée sans sous-titre, puis avec le premier sous-titre texte et le premier sous-titre image : 61 cas.

| Son déclaré | Lecture directe | Son converti, image gardée | Refusé |
| --- | --- | --- | --- |
| jusqu'à 8 canaux (le décodeur FFmpeg embarqué déclare 8) | **60** | 0 | 1 |
| plafonné à 6 canaux | 54 | 6 (AAC 7.1 de Forrest Gump, E-AC-3 7.1 d'Avatar et d'un clip) | 1 |

Le seul refus est le clip d'essai en **Dolby Vision profil 5** (sans base HDR10) : la TV ne déclare pas le Dolby Vision, et le Pixel n'a pas de quoi le convertir en SDR. Le plan est donc bloqué (`hdr_tonemap_unavailable`) et l'écran d'erreur l'explique. C'est le comportement voulu : envoyer ce fichier tel quel donnerait des couleurs fausses.

**Lecture** : la promesse est tenue. Tout fichier 4K HDR10 ou Dolby Vision sur base HDR10 de ce corpus part en lecture directe, quelle que soit la piste audio ou de sous-titres choisie, sauf une piste 7.1 si la TV plafonne à 6 canaux.

Réglages › À propos de la TV, lu le 2026-11-29 : AAC 8, E-AC-3 8, AC-3 6, DTS 8, TrueHD 8. **C'est la première ligne qui vaut.**

**Pas prouvé** :
- La part en usage réel avec la 0.2.10 : aucune lecture 4K depuis le 11-28. Les films Dolby Vision 8 n'ont pas été relus depuis le 11-11.

## Son FFmpeg dans un processus isolé (2026-11-30)

Audit V1, zone 12 : le son que la TV ne décode pas (DTS, TrueHD…) est décodé par FFmpeg dans `IsolatedAudioService`, un service `android:isolatedProcess` (`apps/ffmpeg-audio/isolated/`), et non plus dans l'application qui tient le jeton. Le lecteur de la TV ne charge plus le décodeur vidéo FFmpeg.

Essayé sur la TV avec Interstellar (DTS 5.1, Matroska), son coupé, environ 40 s :
- **Lecture directe** gardée : le serveur envoie le fichier (`/media/s/…/file`), sans conversion.
- **Processus** `dev.protoflix.tv:ffmpeg:…IsolatedAudioService`, uid `u0_i9000`, contexte SELinux `isolated_app` (son accès à `content_capture` est refusé, comme attendu).
- **Son** : piste PCM 16 bits 5.1 à 48 kHz, active, **0 sous-alimentation** (`dumpsys media.audio_flinger`).
- **Mémoire** : 11,3 Mo PSS pour le processus isolé, 112,6 Mo pour l'application.
- **Processeur** : 15 % d'un cœur pour le processus isolé, 18 % pour l'application (un seul relevé `top`).
- **Arrêt** : le processus isolé disparaît une minute après la fin du film.

**Pas essayé** :
- la mort du processus isolé pendant un film (le son devrait échouer, puis le serveur le convertir) ;
- les autres formats : TrueHD, FLAC, ALAC ;
- la synchro du son, qui n'a pas été mesurée avec le flash et le bip.

## Son DTS-HD : le processus isolé ne démarrait plus (2026-12-06)

Tout film DTS-HD échouait en lecture directe : Android lance aussi `ProtoFlixApp` dans le processus isolé d'`IsolatedAudioService`, qui n'a pas de stockage. `getSharedPreferences` (via `Store`) y levait une NPE, et le processus mourait avant de servir le décodeur. Le lecteur attendait alors ses 5 s de démarrage, puis tentait encore la stéréo et FFmpeg, inutiles une fois FFmpeg en échec. Corrigé en deux commits : 7743f20c (rien de global dans un processus isolé, TV et mobile) et 11c1619e (un échec du décodeur FFmpeg part directement au serveur).

**Montage.**
- **TV** de référence ; copie d'essai `dev.protoflix.tv.debug` (build debug), désinstallée après.
- **Serveur** protoflix-test du Pixel (9aecece2).
- **Film** : Interstellar (Matroska, HEVC Main 10, piste VFF DTS-HD MA 5.1), ouvert par le lien `protoflix://play/…`, repris à 2 h 20.
- **Volume** : « son coupé » demandé par `cmd media_session` ; ce n'est pas sûr qu'il l'ait été. Le volume est revenu de 12 à 19 par les touches.
- Heures prises au journal du serveur (session, requêtes) et de la TV (`logcat`, `dumpsys media.audio_flinger`).

| Version | Session ouverte → session convertie | Ce qui se passe | Son |
| --- | --- | --- | --- |
| Avant (81a7f4ef) | **32,2 s** (15:54:12,3 → 15:54:44,5) | 2 démarrages du processus isolé, chacun tué par la NPE ; 3 `audio_failed` à 10 s d'écart (FFmpeg, stéréo, FFmpeg), puis conversion | converti par le serveur |
| Seul 11c1619e | **13,2 s** (15:55:21,9 → 15:55:35,1) | même NPE ; un seul `audio_failed`, puis conversion | converti par le serveur |
| Les deux commits | aucune conversion | processus isolé démarré (`u0_i9008`) sans erreur ; le fichier reste lu tel quel | piste PCM 16 bits 5.1 à 48 kHz, active, **0 sous-alimentation** ; heartbeats « playing » toutes les 10 s |

Avec les deux commits, le son sort 13,4 s après l'ouverture de la session (15:56:34,8 → 15:56:48,2). Ce délai vient surtout de la lecture du fichier à la reprise à 2 h 20 : les requêtes de plage prennent jusqu'à 4,5 s sur ce gros fichier. Une mesure par version, sur une TV dont la vitesse varie selon l'heure.

**Pas essayé** :
- la piste V.O. (DTS-HD MA, index 2) ;
- une lecture depuis le début ;
- la mort du processus isolé en cours de film ;
- l'app mobile, corrigée de la même façon, mais non relancée sur un téléphone.

## Clé du serveur épinglée (2026-12-01)

Audit V1, point 6.6, commit 932208d2. Version signée 0.2.15 (versionCode 17), non publiée, installée sur la TV de référence, son coupé. Le serveur d'essai du Pixel est en 1.0.0 (4a15ece3), dont `/server/info` ne donne pas encore de clé : seul le cas d'un serveur antérieur à la clé est essayé ici.

| Essai | Résultat | Source |
| --- | --- | --- |
| Démarrage après installation | accueil complet, images comprises, aucun écran d'erreur ; 1 527 ms | `am start -W`, capture |
| Retour au premier plan | accueil intact ; 97 ms | `am start -W` (HOT), capture |
| Preuve demandée | 3 `GET /api/v1/server/info` de la TV : au démarrage du processus, à l'ouverture, au retour ; de 1,5 à 86 ms côté serveur | journal du serveur |
| Vérification Ed25519 | 6 tests sur 6 sur la JVM : vecteurs faits par `crypto/ed25519` de Go avec le préfixe du serveur, vecteur 1 de la RFC 8032, preuve altérée ou autre nonce refusés | `ServerIdentityTest` |

### Face au serveur avec sa clé (2026-12-01, 04 h 07 à 04 h 18)

**Montage.**
- **Serveur :** le Pixel en 9aecece2, avec la clé K (empreinte `bbb9a4f0…`) annoncée en mDNS.
- **App :** une copie d'essai (`dev.protoflix.tv.debug`) sur la TV, son coupé, l'app principale intacte.
- **Relais :** un relais jetable sur le Pixel, au port 18097, qui suivait trois modes :
  - `proxyF` : tout passe au vrai serveur, mais le relais se présente avec la clé F ;
  - `proxy` : tout passe, avec la vraie clé K ;
  - `fake` : un faux serveur qui tient la clé F.
- **Journal du relais :** pour chaque requête, s'il est venu un jeton ou un secret d'appareil, jamais leur valeur.
- **Connexions :** le propriétaire a validé les deux codes.

| Essai | Résultat | Source |
| --- | --- | --- |
| Connexion par code à travers le relais (`proxyF`) | accueil chargé ; la clé F est épinglée | journal du relais |
| Le relais passe en `proxy` (vraie clé K, différente de l'épinglée), retour à l'app | écran « Ce n'est plus le même serveur ». La recherche mDNS de l'empreinte de F ne trouve rien | arbre d'accessibilité, journal de la TV |
| Même retour, première version | **fuite** : `GET /me/continue` avec le jeton, 2 s **avant** la preuve. La vérification partait d'un `LaunchedEffect`, après les écrans. Corrigé : elle repart dans `MainActivity.onStart`, avant `super.onStart()` | journal du relais |
| Même retour, version corrigée | une seule requête, `GET /server/info` sans jeton ; aucune autre en 15 s | journal du relais |
| Réessayer, relais revenu en `proxyF` | preuve acceptée, accueil rechargé | journal du relais |
| Me reconnecter (relais en `proxy`) | épingle oubliée, nouveau code, aucun secret d'appareil envoyé ; connexion validée, clé K épinglée | journal du relais |
| Le relais devient un faux serveur (clé F), retour à l'app | le faux serveur ne reçoit que `GET /server/info`, ni jeton ni secret. La TV trouve « ProtoFlix (pixel6) » en mDNS avec `fp=bbb9a4f0…`, refait la preuve à `192.168.1.134:8097` et s'y installe : accueil complet 3 s après | journal du relais, du serveur et de la TV, capture |

Le relais a ensuite été arrêté et supprimé, et la copie d'essai désinstallée. Les deux appareils qu'elle a connectés restent dans la liste des appareils du compte, à retirer sur le web.

**Pas essayé** :
- **Le vérificateur en Kotlin pur sur la TV** : elle est en Android 14 (API 34) et vérifie avec celui d'Android. Le nôtre, pour les versions antérieures à l'API 33, n'est essayé que sur la JVM.
- **Le changement de réseau** : depuis 3bbd7913, la preuve vaut pour le réseau où elle a été faite, relu à chaque requête. Pas essayé : pas de câble Ethernet pour la TV (2026-12-01). La version 3bbd7913 démarre normalement sur la TV.

## 0.2.18 face à Jellyfin 0.20.2 (2026-12-10)

Même TV, même méthode que pour la 0.2.9 (plus haut) : chaque série alterne les deux applications, arrêtées (`am force-stop`) avant chaque essai, 3 s d'attente avant et 8 s après. ProtoFlix 0.2.18 publiée (vc 20, installée par le propriétaire à 14:41 par sa fenêtre de mise à jour), Jellyfin pour Android TV 0.20.2 (vc 200299, Play Store, mise à jour le matin même). Les deux compilées juste avant par `cmd package compile -m speed-profile -f`. Octets relevés par `ls -l` dans le dossier de chaque paquet ; Mo = 10⁶ octets.

| Mesure | ProtoFlix 0.2.18 | Jellyfin 0.20.2 |
| --- | --- | --- |
| Paquet installé, hors compilation du système | **10,9 Mo** : APK 6 814 084 + bibliothèques extraites 4 049 656 octets | **15,7 Mo** : 11 193 428 + parties armeabi-v7a 4 407 835, fr 73 938, xhdpi 65 257 octets |
| Démarrage à froid, `am start -W`, 5 essais après un premier écarté | 338 à 429 ms, **médiane 354** (338, 344, 354, 357, 429 ; écarté : 383) | 399 à 554 ms, **médiane 405** (399, 403, 405, 475, 554 ; écarté : 626) |
| Mémoire (PSS, `dumpsys meminfo`) 15 s après l'ouverture, 3 essais | 58 245 à 58 732 Ko, médiane 58 556 | 54 776 à 70 352 Ko, médiane 55 287 |

**Lecture** :
- Le démarrage reste devant : 354 contre 405 ms de médiane (373 contre 433 ms pour la 0.2.9 face à la 0.20.1). Mêmes réserves : `am start -W` s'arrête à la première image, et les deux applications n'ouvrent pas le même écran.
- La taille reste celle de la 0.2.12 allégée (APK 6,8 Mo à télécharger). L'ancienne ligne « 10,5 Mo » de Comparer comptait en Mio ; en Mo, c'est 10,9.
- La mémoire est du même ordre ; ProtoFlix varie moins d'un essai à l'autre.
- Une série arrêtée plus tôt, la même après-midi, sur la 0.2.17 (compilée en `speed`, Jellyfin en `speed-profile`) : ProtoFlix 419 à 543 ms, médiane 423 sur 5 essais ; Jellyfin 421 à 583 ms, médiane 473 sur 4 essais (la série a été arrêtée par la mise à jour). Les deux plus lents qu'une heure plus tard : la TV varie d'une heure à l'autre (voir la note sur sa vitesse), d'où des séries toujours en alternance.

## Le feu de cheminée (2026-12-22, 23 h 07)

TV de référence (HYUNDAI 4K, Mali-G31, Android 14), application finale 1.1.1 (code 23) plus le feu, effets « Auto (Équilibré) », économiseur ouvert depuis les réglages, une seule série.

| | Feu de cheminée |
|---|---|
| Images par seconde, sur 53 s (une boucle de 45 s comprise) | 29,98 (la vidéo est à 30) |
| Écart entre deux images : médian, 95 %, 99 %, le plus long | 33,4 / 50,0 / 66,8 / 67,3 ms |
| Processeur de l'application | 28 % d'un cœur sur quatre, soit 7 % en tout |
| Mémoire (PSS) | 91 Mo |

Relevé : `dumpsys SurfaceFlinger --latency` sur la surface de l'économiseur toutes les 2 s, et `/proc/<pid>/stat` au début et à la fin. La vidéo passe par le décodeur de la TV (`OMX.realtek.video.decoder`). La sortie par une touche rend le décodeur et la surface. La température n'est pas lisible par ADB sur cette TV.

Même soir, 23 h 27 à 23 h 31, sur 18 s chaque fois : lancé par l'économiseur d'Android (`DreamActivity`), 30,0 images par seconde ; ouvert depuis les réglages avec un morceau en lecture et son titre sous l'âtre (commit 296fbb51), 29,0 images par seconde. L'écart le plus long est de 67 ms dans les deux cas.

Vers minuit, textes éclaircis pour la nuit (même TV, même éclairage de nuit, couleurs lues sur une capture) : l'heure passe de (58, 36, 20) à (84, 53, 28), le titre du morceau de (42, 26, 14) à (63, 39, 21), sur un fond de (6, 3, 1). Au même essai, son coupé, les touches de la musique passent par une session de média : sur l'accueil d'Android, pause, lecture, suivant et lecture/pause agissent ; dans l'application, pause et lecture sur la page Musique, lecture/pause sur l'accueil sans ouvrir le film ; devant le feu, lecture, pause et suivant sans le quitter, et une autre touche le quitte. Devant le même feu lancé par Android lui-même (après 300 s sans touche, musique en pause), lecture, suivant et pause agissent aussi, et l'écran de veille reste.

### Lumières refaites et feu de Noël (2026-12-23, 9 h 22 à 9 h 38)

Même TV, effets « Auto (Équilibré) ». Release signée construite depuis `acac6879` plus la branche `claude/feu-de-noel` (non enregistrée ce jour-là), APK de 19 593 779 octets contre 15 666 431 pour celle d'avant. Une seule série.

| | Ancien feu | Feu normal | Feu de Noël, avec musique |
|---|---|---|---|
| Images par seconde, une fois établi | 30,00 sur 58 s | 30,01 sur 24 s | 30,00 sur 50 s (une boucle de 44 s comprise) |
| Écart entre deux images : médian, 95 %, 99 %, le plus long | 33,4 / 33,8 / 66,8 / 67,5 ms | 33,3 / 66,8 / 67,1 / 67,5 ms | 33,3 / 66,7 / 67,0 / 67,2 ms |
| Processeur de l'application, en part d'un cœur sur quatre | 25 % | 28 % | 42 % (musique comprise) |
| Mémoire (PSS) | 63 Mo | 99 Mo | 112 Mo (musique comprise) |
| Taille de dessin, une fois établi | 1280×720 | 1280×720 | 1280×720 |

**Aucun des trois ne tient la pleine taille.** À l'ouverture, le feu normal est dessiné en 1920×1080 à environ 23 images par seconde ; après 6 s, `Pace` le passe en 1280×720 et il revient à 30, avec un arrêt d'image de 0,45 s dans la série. L'ancien feu était déjà en 1280×720 au moment du relevé. Le feu de Noël descend lui aussi après environ 6 s, avec un arrêt de 0,27 s. La taille de dessin n'avait pas été relevée le 22 décembre.

Limites : l'ancien feu tournait depuis un moment dans l'application, les deux autres ont été ouverts depuis les réglages. Le feu de Noël sans musique n'a pas de relevé complet : la TV a été utilisée pendant la mesure. Relevé : comme ci-dessus, plus la taille des tampons dans `dumpsys SurfaceFlinger`.

**Cadence corrigée (même jour, 9 h 38 à 9 h 51).** Le propriétaire voyait le feu saccader malgré la moyenne de 30 : seules 61 % des images duraient deux rafraîchissements de l'écran, les autres un, trois ou quatre. Chaque image porte depuis son heure d'affichage (`eglPresentationTimeANDROID`), le film suit le rythme de l'écran (59,94 Hz), et le dessin lit l'image du décodeur sans la recopier.

| | Avant (Noël, avec musique) | Feu de Noël, dès l'ouverture | Feu normal, une fois établi |
|---|---|---|---|
| Images de durée irrégulière | 39,3 % sur 28 s | **0,4 %** sur 45 s | **0,3 %** sur 44 s |
| Images par seconde | 29,99 | 29,86 (attente de 0,28 s à l'allumage comprise) | 30,00 |
| Écart entre deux images : 95 %, 99 % | 66,7 / 67,0 ms | 33,7 / 33,8 ms | 33,7 / 33,8 ms |
| Processeur, en part d'un cœur sur quatre | 42 % (musique comprise) | 32 % | 28 % |
| Mémoire (PSS) | 112 Mo (musique comprise) | 112 Mo | 105 Mo |

La taille reste 1280×720 : au premier lancement, le feu de Noël fait environ 20 images par seconde en 1920×1080 et environ 25 en 1600×900 (relevé alourdi par la mesure elle-même). La TV retient la taille : à l'ouverture suivante, pas de changement de taille ni de saccade. La cadence avec musique n'a pas été remesurée après la correction.

**Avec musique, remesurée** (2026-12-23, 12 h 05, même TV, application 1.2.0 de la version 1.5.0, morceau Opus lancé depuis un album, son coupé, une série) : 1 310 intervalles sur 43,7 s, 30,01 images par seconde, **1,8 %** de durée irrégulière (39,3 % avant la correction), 95 % à 33,7 ms, 99 % à 33,8 ms, pire 50 ms. Processeur 38 % d'un cœur et mémoire 106 Mo (PSS), musique comprise.

## La musique refaite pour la télécommande (2026-12-23, 12 h 45 à 13 h 16)

Parcours à la télécommande (touches envoyées par ADB, captures d'écran), TV Hyundai 4K, application 1.2.0 d'essai signée, serveur du Pixel 6 en 1.4.3~essai6, son coupé.

- **Vu bon** : les quatre rubriques, la recherche dans la musique seule, la page d'un artiste et celle d'un album (le bouton Lecture n'est plus coupé à gauche), le menu d'OK maintenu et de la touche Menu, « Lire ensuite », la ligne du titre (3 appuis = 30 s), le choix d'un titre à venir, les paroles absentes, la file d'attente, la minuterie (menu ouvert seulement), le repos après 12 s et le réveil par une flèche, l'arrêt, le raccourci du menu de gauche.
- **Corrigé en route** : Retour dans le petit menu quittait le lecteur ; un titre YouTube pas encore arrivé laissait affiché le nom du précédent ; le focus revenait sur la ligne du titre après un menu ou la file ; remonter dans la page tombait sur « Recherche » ; le menu de gauche s'ouvrait sur « Recherche » au lieu de la page en cours.
- **Pas essayé** : des paroles synchronisées ou à faire défiler (aucun titre essayé n'en avait), l'arrêt réel de la minuterie, une liste de lecture (le compte n'en a pas), un serveur sans file d'attente.

Page Musique, 23 décembre vers 0 h 40, même TV, son coupé : ouverte depuis le menu avec un morceau en pause, elle montre la barre « En cours » et le bouton lecture sélectionné ; OK lance, droite puis OK passe au suivant ; la barre reste en place en descendant dans les albums ; un album regardé puis quitté rend la même place ; un album lancé puis deux Retour rendent la page sur le bouton pause.

## Livres, « Lire sur… » et titres grisés (2026-12-27, 22 h 33 à 22 h 45)

Touches envoyées par ADB, captures d'écran, TV Hyundai 4K, son coupé du début à la fin. Application d'essai (`dev.protoflix.tv.debug`, mêmes sources que la 1.3.0, construite le 26 décembre) à côté de celle du propriétaire ; serveur jetable de la branche 1.6.0 sur Zetta, lié à un second serveur jetable.

- **Vu bon, livres** : bibliothèque et fiche, un EPUB ouvert, pages tournées, commandes, place enregistrée sur le serveur et retrouvée à la réouverture. Une place plus avancée enregistrée pendant la lecture (par une requête au serveur, à la place d'un autre appareil) fait proposer « Vous en êtes à 72 % sur un autre appareil », Y aller ou Rester ici.
- **Gros scan** (400 pages, 685 Mo) : la TV télécharge le fichier entier avant la première page, pourcentage affiché : 60 % à 54 s, soit environ une minute et demie au total (estimation, la fin n'a pas été chronométrée ; un seul essai). Ensuite, page nette, pages tournées sans erreur, mémoire 137 Mo (PSS). Six appuis rapprochés laissent un écran vide moins de 3 s, le temps de dessiner la page d'arrivée. Le fichier reste sur la TV jusqu'à l'ouverture d'autres PDF (300 Mo gardés, plus celui en cours).
- **Vu bon, « Lire sur… »** (commandes envoyées par l'API du serveur, pas par les boutons du site) : lancer, pause, avancer, reprendre, remplacer le film, arrêter. Le départ demandé tombe sur l'image clé précédente, comme prévu par le lecteur : 45 s demandées, 41,9 s relevées, sur un échantillon qui a une image clé toutes les 10 s.
- **Vu bon, serveur lié éteint** : affiche assombrie avec « Paul · hors ligne », fiche « Le serveur de Paul ne répond pas. Ce titre se lira dès son retour. », affiche normale au retour du serveur.
- **Pas essayé** : le petit PDF, le livre protégé, les marque-pages et l'affichage, le choix d'une piste audio ou de sous-titres à distance (l'échantillon n'a qu'une piste audio et aucun sous-titre), le volume (TV muette), la version signée 1.3.0 elle-même.

**Suite, 2026-12-28 au matin**, même TV, même application d'essai, même genre de serveur jetable ; son coupé, sauf pendant l'essai du volume, fait film en pause.

- **Vu bon, livres** : le petit PDF rouvert à la page laissée au téléphone (2 sur 3), les places du téléphone sur la page Livres (72 %, 50 %, 1 %), l'explication du livre protégé, un marque-page posé sur la TV et celui posé au téléphone dans la même liste, le choix d'une couleur de page.
- **Vu bon, à distance** (par l'API du serveur) : passer du français à l'anglais, afficher les sous-titres, rétablir et couper le son, niveau à 12 puis 10, plus et moins (11 puis 10).
- **Défaut trouvé** : dans le panneau Affichage, droite sur « A + » saute à la couleur « Sauge », au-dessus. Corrigé (gauche et droite s'arrêtent au bout de la ligne) et revu le soir, voir plus bas.
- **Défaut du serveur, corrigé** : un serveur qui n'écoute que sa propre machine était proposé par la TV, qui ne pouvait pas l'atteindre.
- **Vu bon, depuis l'application du téléphone** (Pixel 9 Pro, 11 h 07) : « Lire sur… » lance le film là où il en était, la barre et la télécommande suivent, pause, avancer de 30 s, volume plus et moins film en pause, couper le son, langue, sous-titres, arrêter.
- **Défaut trouvé** : changer de langue pendant une pause relance le film. Corrigé et revu le soir, voir plus bas.
- **Pas essayé** : la version signée 1.3.0.

**Les deux corrections revues, 2026-12-28 vers 21 h**, même TV, son coupé, application d'essai construite à 11 h 12 depuis les sources corrigées ; serveur jetable sur Zetta ; film de 10 minutes à deux pistes audio et deux sous-titres.

- **La pause tient** : film arrêté à 1:42, passage à l'anglais, puis aux sous-titres français, puis à 1080p ; toujours en pause à 1:42 plusieurs secondes après chaque changement, bouton Lecture affiché. La lecture reprend ensuite de là. Un changement de langue pendant la lecture ne l'arrête pas (2:29 puis 2:35).
- **Le panneau Affichage reste sur sa ligne** : quatre appuis à droite restent sur « A + », quatre à gauche sur « A − » ; de même au bout à droite des lignes Couleurs, Police, Interligne et Passage d'une page à l'autre.
- **Taille du texte** : 100, 120 puis 110, la page suit à chaque fois.
- **Pas essayé** : ces deux corrections dans la version signée 1.3.0, ni la pause au changement de langue sur le téléphone (même code de lecture).

## Application signée 1.3.0 (2026-12-30, 18 h 08 à 18 h 13)

TV HYUNDAI de référence, son coupé, serveur 1.6.0 officiel sur le Pixel 6. `adb install -r` de l'APK publié (empreinte conforme) par-dessus la 1.2.0 : compte gardé, ouverture en 964 ms (relevé d'`am start`, un seul passage, tiède).

*Sonic, le film* (4K HDR10, 5.1) en lecture directe, reprise au bon endroit, aucune erreur au journal. Langue changée pendant une pause, dans les deux sens : le film reste en pause à la même place. L'image n'est pas vérifiable par capture sur cette TV. Livres non essayés : ce serveur n'en a pas.

Piège : en pause, les boutons se cachent aussi, et la sélection revient sur « Lecture ». Envoyer tout l'enchaînement en une commande, sinon « Depuis le début » se trouve sous OK.

## Refaire les mesures

```bash
adb shell cmd package compile -m speed-profile -f dev.protoflix.tv
```

```bash
adb shell am start -W -n dev.protoflix.tv/.MainActivity
```

```bash
adb shell dumpsys gfxinfo dev.protoflix.tv reset
```

Puis parcourir avec `adb shell input keyevent KEYCODE_DPAD_…`, et relever avec :

```bash
adb shell dumpsys gfxinfo dev.protoflix.tv
```

Réglages › Afficher les performances montre aussi, dans l'application, le nombre d'images et la plus lente.

Pour un temps par étape, `dumpsys gfxinfo dev.protoflix.tv framestats` donne les 120 dernières images (colonnes `DequeueBufferDuration`, `DisplayPresentTime`…), et `atrace -t 16 -b 16000 gfx view input sched dalvik` une trace système lisible en texte. Toujours passer Jellyfin dans la même série : l'état de la TV varie du simple au double.
