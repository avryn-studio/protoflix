# ADR 0072 — Contrôle qualité de la bibliothèque

- Statut : proposé (2026-12-22). Premier lot fait : serveur et site, en français et en anglais. Ni téléphone ni TV.
- Complète : ADR 0022 (modules), 0032 (gardien), 0040 (docteur de lecture), 0068 (la lecture passe d'abord).

## Contexte

Un fichier peut être intact et mauvais : coupé avant d'arriver, abîmé, une version française étiquetée anglaise, un son décalé, une « 4K » agrandie depuis du 1080p, le même film deux fois. On l'apprend le soir où l'on regarde.

La bibliothèque est sacrée : le serveur ne corrige rien. Il peut regarder et le dire. Reste à savoir **ce qui se voit de façon fiable**, à quel coût, et ce qu'il faut taire : un outil qui crie à tort n'est plus lu.

## Décision

### 1. Un module intégré, désactivé par défaut

`library.quality`, « Contrôle qualité », dans le catalogue (ADR 0022). Désactivé, ses routes répondent `module_disabled`, rien n'est lu, et sa page disparaît du menu.

Il est **compilé dans le serveur, et non un programme séparé** (ADR 0024). Un programme séparé sert à confiner du code qui parle à des services tiers. Celui-ci ne parle à personne : il lui faut les chemins des fichiers, l'analyse en base, les éditions et les versions du catalogue, les sommes du gardien, le FFmpeg du serveur et la priorité à la lecture. Lui ouvrir tout cela par l'API des modules agrandirait la surface qu'on veut petite. Aucune dépendance nouvelle : la bibliothèque standard et le FFmpeg du projet.

### 2. Qui dit quoi

| | Question | Quand |
|---|---|---|
| Gardien (0032) | Ce fichier est-il resté ce qu'il était ? Le disque va-t-il mourir ? | sommes et disques, en fond |
| Docteur (0040) | Pourquoi cette lecture-là a-t-elle saccadé ? | pendant et après une lecture |
| **Contrôle qualité** | Ce fichier était-il bon en arrivant ? | en fond, une fois par fichier |

Un fichier abîmé avant son arrivée a une somme juste : le gardien n'en dit rien, c'est ici qu'on le voit. Le contrôle qualité lit les sommes du gardien pour affirmer que deux fichiers sont identiques, et n'en calcule aucune.

### 3. Certain, ou soupçonné

Un constat est **certain** quand il est une mesure (le fichier s'arrête à 1 h 12), **soupçonné** quand il est une déduction. L'interface écrit le mot, la preuve, et ce que l'on peut faire.

| Contrôle | Ce qui est regardé | Annoncé comme |
|---|---|---|
| Illisible | l'analyse déjà faite n'a pas pu ouvrir le fichier | certain |
| Coupé | les paquets des 20 dernières secondes : aucune piste n'arrive à moins de 5 s de la fin annoncée | certain ; soupçonné si FFmpeg n'a rien rendu, sans se plaindre |
| Abîmé | trois extraits de 3 s décodés (15, 50 et 80 %) | soupçonné |
| Abîmé, lecture complète | tout le fichier, décodé du début à la fin, à la demande | certain |
| Son décalé d'une piste à l'autre | la même musique dans les deux pistes, sur trois extraits de 40 s | soupçonné |
| 4K sans détail de 4K | six images clés, SDR seulement, vidéos de 10 minutes au moins | soupçonné |
| Langue absente | plusieurs pistes son, l'une sans langue | certain |
| Langue contredite | le titre de la piste nomme une autre langue que son étiquette | soupçonné |
| Piste par défaut | plusieurs pistes par défaut (certain) ; une audiodescription ou un commentaire par défaut, un sous-titre nommé « forcé » sans la marque (soupçonnés) | selon le cas |
| Doublon | même titre, même édition, même définition, même HDR, mêmes langues, durées à 3 % près | soupçonné ; certain si les sommes du gardien sont égales |

### 4. Ce qui est laissé de côté, et pourquoi

- **Le son décalé par rapport à l'image.** Rien, dans un fichier, ne dit où les lèvres devraient être. Le `start_time` des pistes n'est pas un défaut : les lecteurs le respectent. Reconnaître des lèvres demanderait un modèle, donc une dépendance lourde. On sait seulement dire qu'une piste est décalée **par rapport à une autre**, pas laquelle a tort. Un film à une seule piste n'est donc pas contrôlé.
- **La langue réellement parlée.** Il faudrait un modèle de reconnaissance de la parole. Seules les étiquettes sont comparées entre elles. Une piste anglaise étiquetée « fre » et titrée « VF » n'est pas vue.
- **Les fausses 4K en HDR.** 7 des 18 films 4K de la bibliothèque d'essai n'ont pas plus de détail que du 1080p, et tous les 7 sont en HDR. Ce sont sans doute des masters 2K vendus en 4K (déduit, non vérifié). Les signaler, c'est accuser l'édition officielle.
- **Les vidéos 4K de moins de 10 minutes.** Leurs six images peuvent venir d'un seul plan. Mesuré : un extrait de 8 s du même vrai film 4K donne 1,1 à 1,4 dB, donc une fausse alerte, quand le film entier atteint 6 dB.
- **Une fausse 4K avec du grain ajouté** passe : le bruit couvre tout, l'image est déclarée illisible et ne compte pas.
- **Les AVI et TS coupés** ne se voient pas : ils n'annoncent pas leur durée, FFmpeg la recalcule sur ce qui reste.
- **Un trou entre deux extraits** ne se voit pas. C'est à cela que sert la lecture complète.
- **Une piste plus courte que les autres** n'est pas signalée : trois vrais fichiers ont une piste son de 70 à 242 s plus longue ou plus courte que l'image, sans qu'on sache si c'est un défaut.

### 5. Le travail

- Une passe par heure, de 20 minutes au plus, seulement pour les fichiers nouveaux ou changés (taille ou date), les derniers arrivés d'abord. D'abord ce que l'analyse sait déjà (étiquettes, doublons), puis les extraits, un fichier à la fois.
- **Elle s'efface devant la lecture** (ADR 0068), y compris au milieu d'un fichier ; ce temps d'attente ne compte pas dans ses délais. FFmpeg tourne en priorité basse, sur deux fils.
- Chaque fichier est enregistré quand il est fini : arrêté, le serveur reprend au suivant.
- Avant et après les extraits, le serveur vérifie que le disque répond et que le fichier est celui qui a été analysé. **Un disque débranché n'est jamais un défaut du fichier.**
- **Lire un fichier en entier est une demande explicite**, fichier par fichier : une tâche à part, avec sa progression, annulable dans les tâches.
- Rien n'est écrit dans une bibliothèque : les sorties de FFmpeg vont dans un tuyau.

### 6. Les constats

Un par fichier, sorte et piste. **Ignorer** l'écarte tant que le fichier est le même : la signature du constat est la taille et la date du fichier (pour un doublon, celles de tous les fichiers du groupe). Un fichier remplacé est recontrôlé et ses anciens constats partent.

Aucun bouton n'efface ni ne corrige un fichier. La page dit quoi faire, ailleurs.

### 7. Les espaces privés

Les fichiers d'un espace privé ne sont **pas examinés du tout** : ni constat, ni nom, ni compte. Le filtre est dans chaque requête du magasin (`owner_account_id IS NULL`), en lecture aussi. La musique, les bonus et les bibliothèques des serveurs liés sont laissés de côté. Dans une bibliothèque de vidéos personnelles, les étiquettes, les définitions et les doublons ne sont pas contrôlés.

## Mesures

Nuit du 21 au 22 décembre 2026, sur le Pixel 6, FFmpeg de Debian 7.1, `nice 10`, personne ne regardait. Bibliothèque réelle : 164 vidéos, dont 18 en 4K. Détail et conditions : [engine/ffmpeg/README.md](../../engine/ffmpeg/README.md).

| Contrôle | Fichiers sains | Fichiers fautifs | Coût |
|---|---|---|---|
| Coupé | 164 vrais : aucune alerte ; fin au plus à 1,1 s de l'annonce | 6 formats fabriqués : MKV et MP4 coupés à 60 et 97 % tous vus, AVI et TS non | 0,2 s |
| Abîmé, extraits | 67 vrais, 201 extraits : aucune alerte | 20 octets changés : vu dans la plupart des extraits ; trou de 1 Mio à 50 % : non vu | 1,6 s par extrait, 9,8 s en 4K |
| Son entre pistes | 139 paires réelles, 86 jugées : 85 sous 100 ms | une vraie paire à 215 ms ; décalages fabriqués retrouvés à l'échantillon près | 3 s par paire |
| 4K sans détail | 1 seul film 4K SDR : détail trouvé (6,0 dB) | 123 agrandissements de 31 images : au plus 3,3 dB pour un seuil de 3,5 | 5 s par film |
| Langue contredite | aucune alerte sur les 303 pistes son et les sous-titres | cas fabriqués seulement | en base |
| « Forcé » non marqué | | 47 vraies pistes | en base |

**Ce que ces chiffres ne disent pas** : le taux de fausses alertes sur la 4K SDR n'est pas mesuré, un seul film ne suffit pas. 53 paires de pistes sur 139 n'ont pas pu être jugées, surtout des séries : le module se tait. Le défaut de 215 ms n'a pas été confirmé à l'oreille. Les doublons n'ont été essayés que sur des fichiers fabriqués.

## Conséquences

- L'administrateur apprend un défaut avant la soirée, pas pendant.
- Une grande bibliothèque demande plusieurs nuits : environ 10 s par film en 1080p et 35 s en 4K sur le Pixel 6 (calculé d'après les coûts ci-dessus), soit une centaine de films en 1080p par passe.
- La première passe lit des extraits de tous les disques. Un disque endormi se réveille une fois par heure tant qu'il reste des fichiers à voir.
- Les seuils sont dans `internal/quality/pass.go`, avec leur version : les changer fait tout recontrôler.
- Migration 00083 : `quality_files`, `quality_findings`. « Supprimer les données » du module les vide.
