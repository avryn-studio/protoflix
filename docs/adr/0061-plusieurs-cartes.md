# ADR 0061 — Plusieurs cartes à la fois : chaque conversion sur la chaîne qui lui convient

- Statut : accepté (2026-11-29), avec cette demande du propriétaire : « ces choix doivent revenir à l'utilisateur final, c'est son serveur dont il s'agit. Il faudra pouvoir régler tout ça dans l'administration » (§ 6).
- Demandé par le propriétaire : une option, éteinte par défaut, pour que le serveur se serve de toutes les chaînes matérielles de la machine à la fois (la RTX et l'iGPU d'un portable), « exceptionnellement bien pensé et bien fait ».
- Complète : le choix de la chaîne au démarrage (`ffmpeg/hardware.go`), le mode hybride (commit 9d6135d2), le réveil de la carte (`transcoding.Waker`).

## Contexte

Au démarrage, le serveur essaie les chaînes dans un ordre fixe et **n'en garde qu'une** : la puce du Pixel, sinon Nvidia, sinon le premier nœud VA-API qui encode. Le `Manager` tient ce seul `Hardware` et son nombre de conversions (`MaxEncodes`) ; la décision de lecture (`playback.Decide`) fait son plan d'après les capacités de cette chaîne.

Sur le portable de mesure (Ryzen 5 5600H, iGPU Vega, RTX 3050 4 Go ; `engine/ffmpeg/README.md`, 2026-11-23 à 11-29) :

| | RTX 3050 (NVDEC, CUDA, NVENC) | iGPU Vega (VA-API, Vulkan) |
|---|---|---|
| Décode (chaîne de ProtoFlix) | H.264, HEVC 8 et 10 bits | H.264, HEVC 8 et 10 bits, VP9, MPEG-2 (pas d'AV1 : VCN 2.0) |
| Nos tons sur la carte (HDR10, HLG, DV5) | oui | oui (Vulkan) |
| HDR10 gardé, HEVC en sortie | oui | oui (HEVC seulement sous 6 Mb/s) |
| 4K HDR10 → 1080p, seule | 6,5–8,6× | 5,3× |
| 4 à la fois | 2,2× chacune | 1,32× chacune |
| Limite | **sa mémoire** : 803 Mo par conversion 4K HDR10, 4 tiennent dans 4 Go, 6 échouent | son bloc vidéo et la mémoire du système |
| Premier segment, saut | 0,46–0,49 s, sauts 0,63 s ; **+1,6 s si elle dort** (D3cold 5 s après usage) | 0,44–0,55 s, sauts 0,72–0,88 s ; ne dort pas |
| H.264 à 12 Mb/s, VMAF | 0,2 à 0,5 point devant l'iGPU | devant x264 au même débit |

Aujourd'hui, ce portable sert 4 lectures 4K sur la RTX (6 avec le mode hybride), et l'iGPU ne fait rien.

## Décision

**Une option, éteinte par défaut, réglée dans l'administration (§ 6).** Éteinte, rien ne change pour les conversions : une seule chaîne, comme aujourd'hui. Allumée :

### 1. Détecter toutes les chaînes qui marchent

- **Toutes les chaînes sont essayées au démarrage, option allumée ou non** : l'administration les montre, et l'option s'allume sans redémarrer. Sur une machine à une seule carte, cela ne coûte rien de plus.
- **Chaque chaîne est essayée comme aujourd'hui, sur quelques images, par la chaîne exacte de lecture** : Nvidia, puis **chaque** nœud de rendu VA-API (`renderD128`, `renderD129`…) qui encode, avec Vulkan ouvert par ce même nœud. Un nœud tenu par le pilote Nvidia est écarté : c'est la chaîne Nvidia. La puce du Pixel reste seule : c'est toute la machine.
- **Chaque chaîne garde ses propres capacités** (décodeurs, tons, HDR10 gardé, HEVC, basse consommation…), son nom (`nvidia`, `vaapi:/dev/dri/renderD129`) et sa capacité.
- **Les pilotes VA-API** (les nôtres ou ceux du système, ADR 0054) restent un choix pour toute la machine : les nôtres s'ils servent au moins un nœud.
- **Le processeur est timé aussi** (x264, décodeurs, réduction, tons), comme sur une machine sans carte, quand le processeur seul est permis (§ 6) : c'est la dernière chaîne, et sa prévision dit s'il suit. Tant qu'il n'est pas timé, il ne prend rien.
- **Une seule carte Nvidia** pour l'instant, la première de CUDA : plusieurs cartes Nvidia demanderaient de choisir l'appareil partout (`-hwaccel_device`, `cuda=…`), ce qui viendra après mesure sur une telle machine.

### 2. Compter la place de chaque chaîne

- **La charge d'une conversion** se compte en « 4K24 » : les pixels par seconde de la source, rapportés à ceux d'un film 4K à 24 images/s, au moins 0,25. Un 4K60 Dolby Vision compte 2,5, un 1080p 0,25. C'est le décodage et la réduction qui pèsent, et ils suivent la source.
- **Chaque chaîne a une capacité** dans cette unité, mesurée : là où elle garde au moins 1,2 fois le temps réel par conversion. Sans mesure pour une sorte de carte, sa capacité est son `MaxEncodes` d'aujourd'hui.
- **La mémoire de la carte Nvidia est comptée** : au démarrage, sa mémoire totale moins ce qui y est déjà pris, moins 5 % (`nvidia-smi`, livré avec le pilote ; absent, on compte les conversions comme aujourd'hui). Chaque conversion y retient, d'après les mesures :
  - 220 Mo (contexte, NVENC, filtres), plus 23 images de la source décodée : 803 Mo pour du 4K 10 bits, 290 Mo pour du 1080p 8 bits ;
  - 157 Mo en hybride, la carte n'encodant que du 1080p.
  Une conversion que la carte ne tiendrait plus va ailleurs, au lieu d'échouer en route.
- **L'iGPU prend sa mémoire dans celle du système** : une conversion n'y est placée que si `MemAvailable` (`/proc/meminfo`) garde, après elle, ce qu'elle retient selon la même formule plus 1 Gio.

### 3. Placer chaque conversion

La décision ne change pas de nature : **le plan reste fait pour une chaîne précise**. Ce qui change, c'est qu'elle est faite pour chaque chaîne, puis comparée.

1. **Un plan par chaîne.** Pour une lecture, `Decide` est appelée avec les capacités de chaque chaîne, et celle du processeur.
2. **La qualité de l'image d'abord.** Les plans sont classés, dans cet ordre :
   - un plan qui lit, avant un plan refusé ;
   - l'image : le HDR10 gardé pour un écran HDR, puis le pic de chaque scène, puis la plus grande taille de sortie, puis le HEVC là où il gagne (chaque chaîne en décide déjà selon ses mesures) ;
   - la vitesse : tout sur la carte, puis décodé sur le processeur et encodé sur la carte, puis tout sur le processeur ; un plan dont la prévision dit qu'il ne suivra pas (`server_too_slow`) passe après tous les autres.
   Les encodeurs matériels H.264 sont tenus pour égaux : leurs écarts mesurés (0,2 à 0,5 point de VMAF) sont plus petits que ce qu'apporte une chaîne libre et éveillée.
3. **Garder la place là où elle servira.** Au démarrage, le serveur note ce que **seule** une chaîne fait : il passe par chacune une liste de sources types (H.264 8 et 10 bits, HEVC 8 et 10 bits, AV1, VP9, MPEG-2, en 1080p et en 4K) et ses capacités (tons du Dolby Vision, HDR10 gardé, HEVC). Sur le portable : le HEVC à tout débit pour la RTX (celui de l'iGPU ne gagne que sous 6 Mb/s) ; VP9, MPEG-2 et le désentrelacement sur la carte pour l'iGPU. Alors :
   - une chaîne qui a de telles exclusivités garde **une réserve** (une charge 4K24, et la mémoire d'une conversion 4K 10 bits) que seules les conversions qui ont besoin d'elle prennent d'abord. Une conversion a besoin d'une chaîne quand elle seule donne la meilleure image pour elle. Les autres ne la prennent qu'après toutes les autres cartes, mais avant l'hybride et le processeur, qui ne suivaient pas à côté des cartes occupées (mesure ci-dessous) ;
   - à image égale, on prend d'abord **une carte qui partage la mémoire du système** (un iGPU : il ne dort pas et consomme moins), puis celle qui a **le moins d'exclusivités** : l'iGPU avant la RTX ici. Il fait aussi bien, et la RTX reste libre et endormie pour ce qu'elle seule fait, ou pour quand l'iGPU est plein. Un AMD qui a sa propre mémoire (2 Gio ou plus, `mem_info_vram_total`) est une carte, et sa mémoire est comptée comme celle de Nvidia ;
   - à égalité encore, une chaîne **éveillée** avant une qui dort, puis la moins chargée après placement.
4. **Le mode hybride et le processeur en dernier.** Quand aucune carte n'a de place pour son meilleur plan, le serveur prend le meilleur plan qui en a encore, sans jamais descendre sous un plan qui lit :
   - le mode hybride, sur une carte dédiée qui le permet (jamais sur un iGPU), si le décodage sur le processeur suit (Conséquences) ;
   - puis le processeur seul, si sa prévision dit qu'il suit, ce qu'il fait déjà compté : une entière par conversion sur lui ou hybride, un quart par conversion sur une carte (démultiplexage, son, segments), et une marge de 1,5. L'hybride passe par la même règle, une fois le processeur timé.
   Chacun des deux se règle (§ 6).
   L'ordre d'essai est donc : les cartes, du meilleur plan au moins bon ; puis la réserve d'une carte ; puis l'hybride ; puis le processeur seul.
   Ces deux-là se partagent la place du processeur : un quart de ses processeurs logiques en conversions, au moins une. Plus rien : 503, serveur occupé, comme aujourd'hui.
5. **Un plan ne tourne que sur sa chaîne.** Le plan nomme sa chaîne (`Plan`, puis `Spec.Chain`). Le `Manager` vérifie, sous son verrou, qu'elle a encore la place au moment de démarrer. Sinon (deux lectures arrivées en même temps), il refuse avec `ErrChainFull`, et la lecture refait son choix parmi les chaînes restantes. Rien n'adapte un plan à une autre chaîne que la sienne. Le repli sur le processeur, quand la carte échoue en route, reste celui d'aujourd'hui : il refait la partie qui change (tons, HDR) pour le processeur.

### 4. Les sauts et le réveil

- **Un saut reste sur sa chaîne** : il reprend le plan de la session, qui la nomme, et sa place est déjà comptée. Un changement de piste ouvre une nouvelle séance : elle est placée à nouveau.
- **Le réveil vise la chaîne choisie** : la prévision du plan, que la page d'un film demande avant le bouton Lecture, fait le même choix et réveille cette carte-là, et elle seule (`Waker.Wake` reçoit déjà le nom de la chaîne). Le `Manager` note la dernière utilisation de chaque chaîne : une carte servie ou réveillée depuis moins de 5 s est éveillée.

### 5. Dire qui a pris quoi

- **Au démarrage**, une ligne par chaîne : son nom, ses capacités, sa capacité, sa mémoire comptée et ses exclusivités.
- **À chaque conversion**, une ligne `transcoding: placed` : la chaîne, la raison (`only_chain`, `best_picture`, `fewest_exclusives`, `awake`, `least_loaded`, `cards_full_hybrid`, `cards_full_processor`), la charge et la mémoire de chaque chaîne avant et après.
- **Dans l'administration**, chaque session en cours montre sa chaîne, et la page du moteur montre toutes les chaînes et leur charge.
- **Le docteur de lecture** (ADR 0040) dit quand une lecture a été mise ailleurs que sur sa meilleure chaîne faute de place.

### 6. Tout se règle dans l'administration

C'est le serveur de l'utilisateur : les choix ci-dessus sont des réglages par défaut, qu'il change dans l'administration (page du serveur, « Conversions »), sans redémarrer. Ils sont gardés dans la base (`transcoding.placement`).

- **Le mode** : une seule carte (défaut) ou toutes les cartes.
- **Chaque chaîne** trouvée, avec ce qu'elle fait, ce qu'elle seule fait, sa charge et sa mémoire en ce moment :
  - **s'en servir ou non** (une carte qu'on veut garder pour autre chose) ;
  - **sa place** : combien de conversions au plus, à la place de la capacité mesurée.
- **L'ordre de préférence, à image égale** : par défaut, celle qui partage la mémoire du système, puis celle qui a le moins d'exclusivités (§ 3) ; l'utilisateur peut le changer, par exemple la RTX d'abord pour la vitesse, au prix de son réveil et de sa consommation.
- **La réserve** pour ce que seule une carte fait : oui (défaut) ou non.
- **Le mode hybride** : oui ou non. C'est le réglage « Décoder sur le processeur quand la carte est pleine » des conversions, arrivé dans `main` en même temps (`/admin/server/transcoding`, `hybrid_decode`) : un seul réglage, qui vaut avec une carte comme avec toutes. Il ne fait pas partie des choix de placement.
- **Le processeur seul, quand les cartes sont pleines** : oui (défaut, option allumée) ou non.

Ce qui tourne déjà n'est pas touché par un changement : une conversion finit, et ses sauts restent, sur la chaîne où elle a commencé.

## Conséquences

- **Mesuré après la fusion avec `main` (2026-12-01, `engine/ffmpeg/README.md`).** Sur le portable, une seule carte sert 5 lectures 4K ; toutes les cartes en servent 9, qui suivent toutes : 4 sur l'iGPU à 1,14 fois le temps réel ou plus, 5 sur la RTX. Avec la RTX seule, l'hybride en ajoute 2.
- **Le mode hybride a sa propre prévision.** Elle ne compte que le décodage sur le processeur. Une conversion sur une carte dédiée y pèse 0,1, une sur un iGPU 1, car le processeur et l'iGPU partagent la même mémoire vive. L'hybride n'est jamais placé sur un iGPU.

- **Mesuré sur le portable** (`engine/ffmpeg/README.md`, 2026-11-29) : 8 lectures 4K HDR10 vers 1080p au lieu de 4.
  - 4 sur l'iGPU, à 1,23 à 1,42 fois le temps réel ; 4 sur la RTX, à 3,4 à 5,7 fois.
  - La capacité de l'iGPU AMD est calée à 3,5 charges : à cinq films, il tombait sous 1,2 fois.
  - La mémoire du système est comptée pour chaque conversion, avec 1 Gio gardé : une clé live à 2,9 Go disponibles a vu le noyau tuer des conversions.
  - Les unités systemd ont `OOMPolicy=continue` : une conversion tuée ne coupe plus le serveur.
- Une machine à une seule chaîne ne voit aucune différence, option allumée ou non, sinon la ligne `placed` dans le journal.
- Le démarrage prend quelques secondes de plus option allumée : chaque chaîne est essayée, et le processeur timé. C'est déjà en arrière-plan.
- **Rendre la place marche aussi avec plusieurs cartes (2026-12-06, `engine/ffmpeg/README.md`).** Toutes les lectures partagent les places de toutes les cartes. Une conversion arrêtée en avance reprend sur sa carte ou sur une autre qui donne la même image, avec la suite des numéros de segment. Le plafond est 1,5 fois les places réunies. Sur le portable, 12 puis 16 lectures 4K sont servies sans attente notable, contre 12 avec la RTX seule ; à 20, des reprises attendent jusqu'à 55 s. Les films HDR10 vont sur l'iGPU AMD seulement avec un FFmpeg construit avec Vulkan.
- **Ce qui reste hors de cette décision :**
  - plusieurs cartes Nvidia ;
  - un découpage d'une même conversion entre deux cartes (décoder sur l'une, encoder sur l'autre) : les images passeraient par la mémoire, ce que les mesures du mode hybride montrent coûteux ;
  - déplacer une conversion en cours vers une autre chaîne qui se libère, sinon à la reprise d'une conversion arrêtée en avance.
- Si les mesures montrent que l'option sert sans défaut, elle pourra s'allumer d'office dans une version suivante : ce sera une autre décision.
