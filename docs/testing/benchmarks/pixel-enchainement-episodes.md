# Enchaînement de deux épisodes dans le navigateur, Pixel 6, 2026-11-27

Le temps entre le passage à l'épisode suivant et son image, avant et après le préchargement (web `ce7643f`, `d590235`, `f3381c5` ; serveur `9308bb0`, `652d7ff`).

## Conditions

- **Serveur :** Pixel 6, `protoflix-test` sur main `652d7ff` (champ `follows`, premier segment écrit avant la réponse au POST). FFmpeg du serveur avec des segments HLS de 2 s : le premier segment d'1 s (correctif 0020) n'était pas encore en place.
- **Client :** le navigateur intégré de l'app Claude (Chromium), sur le PC de développement, via https://pf.klarvi.app (même réseau local que le Pixel). Onglet au premier plan, son coupé par le script de mesure.
- **Titre :** *Lupin*, saison 1, fichiers H.264 1080p avec son E-AC-3 5.1. Dans Chromium, l'image est recopiée et le son converti en AAC (remux + son converti). Aucun marqueur de générique : le compte à rebours part à la fin du fichier.
- **Méthode :** l'épisode N est lancé 23 s avant sa fin, la lecture automatique enchaîne. Un script dans la page relève toutes les 10 ms le changement d'adresse (= passage à l'épisode suivant), puis :
  - **image prête** : la vidéo a une image (`readyState ≥ 2`) ;
  - **lecture** : la vidéo avance (`currentTime > 0,05 s`, pas en pause).
- Une seule mesure par cas : les chiffres donnent un ordre de grandeur, pas une distribution.

## Résultats

| Cas | Web | Image prête | Lecture |
|---|---|---|---|
| Sans préchargement (E1 → E2) | ancien site (`index-DxfVaiWW.js`) | 660 ms | 2 740 ms |
| Préchargement, mémoire non utilisée (E2 → E3) | `d590235` | 151 ms | 2 670 ms |
| **Préchargement complet (E3 → E4)** | **`f3381c5`** | **40 ms** | **100 ms** |

- **Sans préchargement :** la lecture attendait aussi l'écran titre de 2,6 s, montré à chaque épisode.
- **Deuxième ligne :** la session préparée était bien reprise (aucune deuxième création dans le journal du serveur), mais le navigateur retéléchargeait la playlist, l'init et les segments 0 à 4. hls.js demande un segment entier avec `rangeStart: 0, rangeEnd: 0`, que le chargeur en mémoire prenait pour une plage d'octets. L'écran titre revenait aussi : la vue du nouvel épisode est construite avant la fermeture de la précédente, elle ne se savait pas enchaînée. Les deux sont corrigés dans `f3381c5`.
- **Préchargement complet :** les segments 0 à 4 (10 s) sont lus en mémoire. Le réseau ne commence qu'au segment 5, 21 ms après le passage.

## Image convertie par la puce

*Severance*, saison 1 : HEVC 10 bits, converti en H.264 802p par la puce du Pixel, son E-AC-3 converti. Mêmes conditions et même méthode. Web `f3381c5`.

| Cas | Image prête | Lecture |
|---|---|---|
| Sans préchargement : « Épisode suivant » cliqué avant la fin (E1 → E2) | 660 ms | 720 ms |
| **Préchargement, compte à rebours dès le marqueur de générique (E3 → E4)** | **37 ms** | **107 ms** |
| Préchargement, après une pause et une reprise dans le générique (E8 → E9, web `e349502`) | 69 ms | 39 ms¹ |

- Sans préchargement, l'écran titre est déjà sauté (`f3381c5`) : la lecture suit l'image de 60 ms.
- E3 → E4 : le compte à rebours part à 3 067 s, le marqueur, et dure 5,0 s. La conversion a produit 3 segments (6 s) pendant ce temps : le réseau reprend au 4ᵉ, 21 ms après le passage.
- ¹ Lecture relevée avant l'image : le script lit `currentTime` et `readyState` à 10 ms d'écart, la vidéo avance déjà quand l'état « image prête » est relevé.

## Premier segment d'1 s

Le FFmpeg du serveur avec le correctif 0020, depuis ~18:16 : premier segment HLS d'1 s, puis 2 s. Même méthode, mais par l'adresse locale du Pixel (http://192.168.1.134:8097), sans passer par la box. Web `e349502`.

| Titre | Cas | Image prête | Lecture |
|---|---|---|---|
| Lupin (copie, son converti) | sans préchargement (E1 → E2, « Épisode suivant » avant la fin) | 620 ms | 661 ms |
| Lupin | **avec (E2 → E3)** | **70 ms** | **130 ms** |
| Severance (puce, HEVC 10 bits → 802p) | sans préchargement (E5 → E6) | 580 ms | 661 ms |
| Severance | **avec (E6 → E7)** | **69 ms** | **130 ms** |

- **Sans préchargement**, l'attente est surtout la création de la lecture : la playlist n'est demandée qu'à +536 à +566 ms. Le premier segment d'1 s fait gagner ~80 ms sur Severance (660 → 580 ms).
- **Avec**, pour la copie, l'init et 6 segments (11 s) sont en mémoire moins d'1 s après le début du compte à rebours. Pour la conversion, il n'y en a que 4 (7 s) en 4,4 s, au rythme où le serveur produit le début d'une lecture. Le réseau prend le relais 49 ms après le passage.

## Débit bridé à 8 Mb/s

Le Pixel plafonne le PC de test (192.168.1.2) à 8 Mb/s sur son port 8097 : nft, rejet des paquets au-delà, après une rafale d'~1,2 Mo (le noyau du Pixel n'a ni htb ni tbf). Les autres appareils ne sont pas touchés. Premier segment d'1 s, web `e349502`, Lupin.

| Cas | Image prête | Lecture | Épisode en cours pendant le compte à rebours |
|---|---|---|---|
| Sans préchargement (E1 → E2) | 731 ms | 801 ms | — |
| **Avec (E2 → E3)** | **39 ms** | **20 ms**¹ | aucun arrêt |

- La qualité automatique choisit une conversion 1080p, avec des segments d'~1,7 Mo par 2 s, soit ~6,8 Mb/s.
- Avec préchargement, l'init et les segments 0 à 3 sont en mémoire. Le segment 3, encore en route au passage, est attendu par le lecteur et non redemandé. Le réseau reprend au segment 4.
- **À part :** l'épisode ouvert à froid (E2, à 23 s de sa fin) s'est arrêté 2 fois pour charger à son démarrage, avec 6,8 Mb/s choisis pour un lien à 8. Ce n'est pas lié au préchargement. Hypothèse : la sonde de débit du client surestime le lien à cause de la rafale du plafond. À revoir avec la qualité automatique (ADR 0026).
- ¹ Même effet de relevé que plus haut.

## Débit bridé à 3 Mb/s

Même plafond, à 3 Mb/s (366 Ko/s), avec une rafale réduite à 64 Ko. Lupin, premier segment d'1 s. Le débit annoncé au serveur est relevé dans le corps du POST.

**Avec la sonde de débit d'avant (web `e349502`) :**

| Cas | Image prête | `max_bitrate_bps` envoyé | Qualité choisie |
|---|---|---|---|
| Sans préchargement (E1 → E2) | **8 680 ms** | aucun | 1080p, conversion |

Mesurée seule, la sonde montre la cause : 1 Ko en 112 ms, 256 Ko en **20 ms** (les tampons laissent passer le début d'un coup), 1 Mo en 3 279 ms (2,56 Mb/s). Croyant le lien rapide après les 256 Ko, elle demandait 4 Mo, qu'un lien à 3 Mb/s ne livre pas dans ses 8 s. Elle ne renvoyait donc rien : chaque démarrage attendait 8 s, et la qualité automatique partait sans limite.

**Avec la sonde corrigée (web `848004c`)** : une seule lecture, suivie au fil de l'eau et arrêtée à 2,5 s ; le débit est pris après les 512 premiers Ko.

| Cas | Image prête | Lecture | `max_bitrate_bps` | Qualité | Arrêts |
|---|---|---|---|---|---|
| Sans préchargement (E1 → E2) | 639 ms | 719 ms | 2 856 812 | 720p, conversion | — |
| **Avec (E2 → E3)** | **31 ms** | **111 ms** | idem (mesure gardée 10 min) | 720p | aucun pendant le compte à rebours, aucun dans les 12 premières secondes de E3 |

- La sonde prend ~2,7 s, au lieu de 8 s sans résultat.
- Avec préchargement, l'init et les segments 0 à 3 (7 s) sont en mémoire.
- **Reste à part :** un épisode ouvert à froid à 23 s de sa fin (E2) s'est encore arrêté une fois après le départ. Le serveur prend 90 % du débit mesuré comme budget, ce qui est serré quand le tampon part de zéro. Laissé au serveur (ADR 0026), un seul cas mesuré.

### Avec le son compté dans le débit (serveur `5b8c898`)

Le serveur fixait le débit de la vidéo sans compter le son. Avec 2,86 Mb/s mesurés, il envoyait 2,57 Mb/s de vidéo plus 384 kb/s de 5.1 en AAC, soit 2,95 Mb/s pour un lien à 3. Depuis `5b8c898`, la vidéo prend ce que le son laisse des 90 %. Mêmes conditions.

| Cas | Mesuré | Flux | Image prête | Lecture | Arrêts une fois la lecture partie |
|---|---|---|---|---|---|
| Ouverture à froid (E4 à 600 s) | 2 749 523 b/s | ~600 Ko / 2 s ≈ 2,4 Mb/s, 720p | — | 3,7 s après l'ouverture | **1**, 2 s après le départ ; aucun ensuite sur 25 s |
| Ouverture à froid (E2 à 3 199 s) | idem | idem | — | — | **1**, à 4,1 s de l'ouverture |
| **Enchaînement préchargé (E2 → E3)** | idem | idem | **28 ms** | **87 ms** | aucun pendant le compte à rebours, aucun dans les 12 premières secondes de E3 |

L'arrêt qui reste à l'ouverture à froid vient du démarrage. hls.js lance la lecture dès le premier segment d'1 s, alors que le flux ne laisse qu'~0,3 Mb/s de marge sous le lien. La première irrégularité de TCP, sous un plafond qui jette des paquets, vide le tampon.

### Tampon de départ sur un lien juste (web `cd56153`, `731ba76` ; serveur `ab83206`)

Le serveur renvoie maintenant le débit du flux entier (`output.bitrate_bps`, `ab83206`). Quand il dépasse 75 % du lien, un flux qui part de zéro attend 4 s de tampon avant de jouer : 6 s d'attente au plus, jamais plus que ce qui reste à lire. Le lien retenu est la limite conseillée par le serveur, sinon la mesure de la sonde. Ne s'applique ni à un épisode préchargé, ni au renouvellement de jeton du même flux. Même plafond à 3 Mb/s, Lupin.

| Cas | Flux / lien | Demande de lecture | Lecture | Arrêts une fois partie |
|---|---|---|---|---|
| Ouverture à froid, `cd56153` (E4 à 900 s) | 2,36 / 2,62 Mb/s | à 2,76 s, avant la réponse du serveur (3,25 s) | 3,74 s, sur ~1 s de tampon | 1, à 5,8 s ; puis le serveur conseille 1,2 Mb/s, passage en 480p, plus rien |
| **Ouverture à froid, `731ba76` (E4 à 1 200 s)** | 2,56 / 2,84 Mb/s | à 3,04 s, retenue | **6,51 s, sur 4,02 s de tampon** | **aucun sur 33 s**, 720p |
| Enchaînement préchargé, `731ba76` (E2 → E3) | — | — | image à 34 ms, lecture à 98 ms | aucun |

- **Avec `cd56153`, la retenue ne retenait rien.** La fin de l'écran titre demande la lecture avant que le serveur ait répondu. Cette demande, faite avant la retenue, restait en attente et lançait le flux sur son premier segment. `731ba76` met la vidéo en pause au début de la retenue et garde le souhait de lecture. Vu en journalisant chaque `play()`.
- **Coût :** ~3 s de plus au démarrage d'une ouverture à froid, sur un lien juste seulement.

### Même retenue sur la TV (TV `3208cab`, 2026-11-27)

Même règle que le web : plus de 75 % du lien, 4 s de tampon, 6 s d'attente au plus. Le lien est la dernière mesure de la TV, gardée d'un lecteur au suivant tant que l'app reste ouverte : sans mesure (premier film après l'ouverture de l'app), rien n'est retenu. Pixel → TV KONKA/HYUNDAI 4K (192.168.1.96, filaire) plafonné à 3 Mb/s (366 ko/s, rafale 64 ko, paquets jetés au-delà, sur le port 8097 seulement), 22:03–22:17. Imitation Game, h264 1080p + AC-3 5.1, lu tel quel à 2,66 Mb/s. Chaque cas une fois ; temps lus dans `playback_session_events`, lien dans le journal de la TV.

| Cas | Flux / lien mesuré | Démarrage (demande → lecture) | Lecture avant le premier arrêt |
|---|---|---|---|
| Ouverture, aucune mesure encore | 2,66 Mb/s / — | 4,95 s | 8,0 s ; puis la TV se bride à 2 Mb/s : conversion HEVC à 1,8 Mb/s |
| **Relance dans la même app** | **2,66 / 2,49 Mb/s, retenue** | **8,24 s** | **28,5 s** ; même repli à 1,8 Mb/s |
| Conversion de repli | 1,8 / 3,07 Mb/s, pas de retenue | 1,27 s | aucun arrêt sur 26 s |

- **La retenue triple la lecture avant le premier arrêt**, pour ~3 s de plus au démarrage. Elle ne suffit pas à un flux plus lourd que le lien réel : le repli du serveur fait le reste.
- **La sonde de débit avant le premier film** (TV, après `ede83ac`) : comme le web, 4 Mo lus 2,5 s au plus, les 512 premiers Ko mis à part ; le résultat part en `max_bitrate_bps`. Sans plafond, Pixel → TV, Imitation Game ouvert à froid (app relancée à chaque fois) : **41, 94 et 84 Mb/s**, lecture directe gardée. Une première version lisait par `Api.download`, qui passe au fil d'affichage tous les 512 Ko : **22 Mb/s**, assez bas pour faire convertir les remux de 25–26 Mb/s (Avatar, Resident Evil) que cette TV lit tels quels. Lecture sur le fil réseau seulement depuis.
- **Une session fantôme** : une lecture ouverte pendant la coupure (22:08) n'a plus donné de nouvelles après 22:09:41 et est restée « en cours » jusqu'à son expiration (22:15:44). La TV ne demandait la fin qu'une fois ; `3208cab` la redemande trois fois (après 2, 5 et 15 s). Le cas d'une coupure n'a pas été rejoué.

## Vérifications du comportement, 2026-11-27

Dans le navigateur de l'app, sur le Pixel, avec le journal du serveur et la base en lecture seule (`playback_progress`).

| Cas | Attendu | Vu |
|---|---|---|
| « Annuler » pendant le compte à rebours (Lupin E4) | la session préparée est supprimée, l'épisode suivant n'a aucune progression | POST préparé, DELETE au clic ; aucune ligne pour E5 |
| Sortie du lecteur pendant le compte à rebours | les deux sessions sont supprimées | deux DELETE dans la seconde ; aucune ligne pour E5 |
| Qualité forcée à 720p, puis enchaînement (Lupin E4 → E5) | E5 en 720p, la session préparée reprise | E5 converti en 720p, image à 88 ms ; aucun POST au passage |
| Volume à 110 %, puis enchaînement (Severance E3 → E4) | 110 % sur E4 | 110 % |
| Saut en avant à 40 %, juste après l'enchaînement (Lupin E5) | aucun segment de la mémoire, la lecture repart à 40 % | nouvelle adresse, playlist, init et segments depuis le réseau ; lecture à 1 075 s |
| Saut en arrière au-delà du produit (de 1 075 s à 139 s) | idem | segments réécrits lus depuis le réseau ; lecture à 139 s |
| Dernier épisode de la série, dans son générique (Severance E9) | ni compte à rebours, ni préparation | aucun des deux |
| Pause dans le générique pendant le compte à rebours (Severance E8, web `f3381c5`) | l'épisode suivant ne vient pas | **il venait quand même** : corrigé dans `e349502` |
| Même cas, web `e349502` | le compte à rebours s'arrête, le bouton reste ; la préparation est relâchée après 30 s ; la reprise relance tout | E8 reste en pause ; DELETE 29,6 s après la préparation ; à la reprise, nouvelle préparation reprise par E9 |

## Ce qui n'est pas mesuré

- Une conversion par le processeur du Pixel (sous-titres en image incrustés).
- Un client à distance (débit limité), Firefox, Safari.
- Un fichier lu tel quel (direct play) : aucun épisode de série du Pixel ne l'est dans ce navigateur ; son début n'est pas préchargé dans le navigateur, la session préparée est reprise de la même façon.
- `follows` avec une deuxième conversion du même compte sur un autre appareil : couvert par un test du serveur (`TestThePreparedNextEpisodeLeavesTheCurrentOnePlaying`), pas essayé avec deux appareils.
- Le premier segment d'1 s (correctif 0020) : pas encore dans le FFmpeg du serveur.
