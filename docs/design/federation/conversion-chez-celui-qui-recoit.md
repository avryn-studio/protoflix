# Conversion chez celui qui reçoit

Étude du 2026-12-11 (session Liens), puis réalisation. Suite de l'ADR 0050 (« Conversion chez celui qui reçoit : plus tard ») et de l'étude fédération, §3.

## Aujourd'hui

Bruno lit chez lui (serveur B) un film d'Alice (serveur A). B transmet à A les capacités du lecteur, A décide et convertit si le lecteur ne sait pas lire le fichier, puis B relaie le flux. Le serveur d'Alice porte donc tout le calcul, et deux cas ne marchent pas :

- **A ne convertit pas pour ce lien** (« lecture directe seulement ») : B reçoit `409 federation_no_transcode` et le lecteur ne lit rien.
- **A ne peut pas convertir** : pas de FFmpeg, ou pas de place à ce moment-là (une autre lecture, un Pixel déjà chargé). B reçoit l'erreur et le lecteur ne lit rien.

Il y a aussi un cas où ça marche, mais mal : **A convertit sur son processeur alors que B a une carte**. Le résultat est lent et pèse sur la machine d'Alice, alors que celle de Bruno ferait mieux.

## Quand c'est utile

Pour que B convertisse, il faut deux choses : que B ait la conversion qu'il faut, et que le fichier original passe par la connexion d'A. Concrètement :

| Cas | Qui convertit |
|---|---|
| Le lecteur lit le fichier tel quel, ou après un simple remuxage | A, comme aujourd'hui : rien n'est converti, et le remuxage ne coûte presque rien |
| A refuse la conversion pour ce lien, B sait convertir | **B** (aujourd'hui : refus) |
| A n'a pas de moteur ou pas de place, B en a | **B** (aujourd'hui : refus) |
| A convertirait sur son processeur, B a une carte | **B** |
| A a une carte | A, comme aujourd'hui : le flux converti est plus léger sur sa connexion |
| L'original dépasse ce que la connexion d'A peut envoyer | A, comme aujourd'hui (ou refus) |

## Le débit montant de la maison

En conversion chez B, la connexion d'A envoie l'original, à son débit propre, au lieu d'un flux converti (en général 4 à 20 Mb/s). Ordres de grandeur du débit des fichiers :

| Fichier | Débit moyen |
|---|---|
| Série 1080p en x264 ou HEVC | 3 à 10 Mb/s |
| Film 1080p de Blu-ray réencodé | 8 à 15 Mb/s |
| Remux Blu-ray 1080p | 20 à 40 Mb/s |
| Remux UHD 4K HDR | 50 à 100 Mb/s, avec des pointes au-delà |

Débit montant en France :
- **Fibre** : 300 Mb/s à 1 Gb/s ou plus. Tout passe, même un remux 4K.
- **VDSL** : 5 à 10 Mb/s. Seuls les petits fichiers passent.
- **ADSL** : environ 1 Mb/s. Rien ne passe : il faut que ce soit A qui convertisse.

Deux bornes, une de chaque côté :
- **Côté A**, le plafond du lien (`max_mbps`), partagé entre les lectures en cours, comme pour la lecture directe. Un original au-dessus du plafond n'est pas envoyé : A le convertit lui-même, ou refuse.
- **Côté B**, le débit qu'il a mesuré depuis A. B mesure chaque lecture du fichier d'A : directe, conversion chez lui ou copie. Il ne propose de convertir que si l'original passe avec 30 % de marge. Tant qu'il n'a rien mesuré, il se limite aux originaux de 20 Mb/s au plus, qui passent sur la plupart des fibres.

Si le débit baisse en cours de lecture, la conversion chez B prend du retard et le lecteur attend, comme pour une lecture directe trop lourde. La mesure baisse, et la lecture suivante revient à A.

## Ce que ça change au protocole des liens v2

Le changement est petit, et il reste compatible avec un serveur d'avant, dans les deux sens.

- `POST /peer/playback/sessions` reçoit un champ optionnel `receiver` : `{"hardware": bool, "max_bitrate": bits/s}`. B dit ainsi qu'il sait convertir ce titre maintenant, et jusqu'à quel débit d'original. Un serveur d'avant ignore ce champ.
- La réponse reçoit `"source": true` quand A envoie l'original. La session chez A est alors une lecture directe ordinaire : mêmes routes (`/file` avec `Range`, `/subtitles`, `/heartbeat`, fin de session), même vérification du partage à chaque requête, même compte dans les lectures simultanées du lien et sous son plafond de débit. Un B d'avant n'envoie jamais `receiver` et ne reçoit donc jamais `source`.
- **Le niveau de partage ne change pas.** Le niveau « Lire » permet déjà la lecture directe, qui envoie l'original avec `Range`. Envoyer l'original à B pour qu'il le convertisse n'en dit pas plus : ce n'est pas une copie.
- Le rendez-vous et le perçage (ADR 0052) ne changent pas.

## Comment chaque côté décide

**B, avant de demander :**
- il fait sa propre décision de lecture sur l'analyse du fichier qu'il a reçue avec le catalogue ;
- il propose `receiver` seulement si toutes ces conditions sont réunies :
  - le fichier est un Matroska (`.mkv`, voir plus bas) ;
  - la décision demande de convertir la vidéo ;
  - B a un moteur et de la place (sa propre admission : conversions par compte, chaînes et cartes, ADR 0061) ;
  - il ne faut pas incruster un sous-titre stylé, dont le script et les polices devraient être extraits de l'original ;
  - le débit de l'original tient dans la borne mesurée.
- il dit si sa conversion se ferait entièrement sur sa carte (décodage et encodage) ;
- `PROTOFLIX_FEDERATION_CONVERT_HERE=false` l'empêche de jamais proposer.

**A, à la réception :**
- il prend sa décision comme aujourd'hui ;
- il envoie l'original (`source`) si B l'a proposé, que l'original tient sous le plafond du lien, et dans l'un de ces cas :
  - la conversion est refusée pour ce lien ;
  - A n'a pas de moteur ;
  - A n'a pas de place ;
  - A décoderait ou encoderait l'image sur son processeur, alors que B fait tout sur sa carte.
- Sinon, il convertit comme aujourd'hui. Sa machine, ses règles : c'est A qui choisit.

**B, quand A envoie l'original :**
- il convertit avec son propre moteur, sur sa décision à lui ;
- FFmpeg reçoit l'original par un tuyau que B remplit en lisant chez A par plages, comme pour un film encore en téléchargement (ADR 0048). FFmpeg garde ainsi tout son confinement, sans aucun réseau : sous Linux, Landlock et seccomp lui interdisent toute connexion, même vers `127.0.0.1`. Le premier essai réel l'a montré, avec une première version qui servait le fichier sur une adresse locale : `Connection to tcp://127.0.0.1 failed: Operation not permitted`. Ouvrir le réseau à FFmpeg pour un fichier venu d'un autre serveur aurait affaibli la protection là où elle compte le plus ;
- un tuyau ne se parcourt pas en arrière. Pour un saut dans un Matroska, B trouve le bloc (cluster) juste avant la position en lisant chez A par blocs de 256 Kio. Il donne ensuite à FFmpeg l'en-tête du fichier, puis la suite à partir de ce bloc (`splice.go`, déjà là pour les téléchargements). D'où la règle « Matroska seulement » : un MP4 ou un AVI serait relu depuis son début à chaque saut ;
- les sous-titres texte restent pris chez A, comme aujourd'hui ;
- si la conversion ne démarre pas chez B, il ferme la session d'A et redemande sans `receiver` : A convertit, ou refuse comme avant ;
- cette conversion ne part jamais sur un worker distant (ADR 0020) : c'est ce serveur qui lit chez A.

## Ce qu'on ne fait pas

- Pas de choix manuel dans l'interface pour l'instant : la décision est automatique, et A garde son réglage « ne pas convertir pour ce lien ».
- Pas de conversion chez B d'un titre encore en téléchargement chez A : A ne le sert pas en entier.
- Pas de lecture hors connexion (« Garder » sur un téléphone) : elle passe déjà par la copie.

## Essais

- **Tests :**
  - une conversion chez B entre deux serveurs complets, avec un vrai FFmpeg, un saut et la fin de session chez A ;
  - le refus d'A sans `receiver` (comme avant) ;
  - l'original au-dessus du plafond, qui reste converti chez A.
- **Bancs :**
  - Zetta, le serveur faible (i5-2450M, sans NVENC), joue A ;
  - le portable (RTX 3050), joue B ;
  - on mesure le temps jusqu'à la première image et le débit sur le lien, avec et sans conversion chez B.

## Essai réel (2026-12-11)

**Montage :**
- **A = Zetta** : i5-2450M, puce Intel HD 3000 en VA-API, qui décode le H.264 (pas le HEVC) et encode le H.264.
- **B = le portable** : Ryzen 5 5600H, RTX 3050, NVENC.
- Deux serveurs d'essai de la branche, à part de toute installation, avec le FFmpeg 9.1 du projet des deux côtés. Réseau local de la maison : Ethernet pour Zetta, Wi-Fi pour le portable.
- Le lecteur, simulé, demande du H.264 en HLS, au plus 1280×720 ou 1920×1080.
- Les temps sont pris par un client sur le PC de développement, qui télécharge les segments l'un après l'autre. « Vitesse » : secondes de film reçues par seconde écoulée.
- **Le portable portait une autre charge** : une construction de pilote d'une autre session, charge 11 à 24 pour 12 fils. Ses chiffres sont donc plutôt pessimistes.
- Écartés : le tout premier essai après le démarrage du portable (29,7 s, la carte endormie se réveillait), et ceux qui tombaient pendant le banc de démarrage des serveurs.

| Film (débit de l'original) | Conversion | Qui convertit | Premier segment | Vitesse |
|---|---|---|---|---|
| Tulsa, H.264 1080p (4,2 Mb/s), depuis 2 min | → 720p | A (tout sur la puce Intel), comme avant | 0,37–0,39 s | 8,3–8,4× |
| idem, conversion refusée pour le lien | → 720p | **B** (avant : refus) | 1,1–2,5 s | 13–17× |
| Tulsa depuis le début, conversion refusée | → 720p | **B** | 2,3 s | 11× |
| Sintel, H.264 1080p (10,6 Mb/s), depuis 5 min | → 720p | A | 0,36 s | 9,9× |
| idem, conversion refusée | → 720p | **B** | 1,8 s | 12,3× |
| Heart, HEVC 3840×1600 (16,9 Mb/s), depuis 1 min, avant la règle « tout sur la carte » | → 1080p | A (processeur pour décoder) | 2,6 s | **1,11×** |
| idem, avec la règle | → 1080p | **B** | 1,2–1,3 s | **10,6–11,9×** |

**Ce qu'on en retient :**
- Quand B convertit, le premier segment arrive 1 à 2 s plus tard que quand A convertit avec sa carte : c'est le temps de lire l'en-tête et de trouver le bloc chez A. Pour un film que A fait entièrement sur sa carte, A reste donc le meilleur choix, et c'est ce que fait la règle.
- Pour un film que A ne décode pas sur sa carte, B est dix fois plus rapide. Sans la règle, la lecture tenait tout juste le temps réel (1,11×) et aurait calé à la moindre charge. C'est cet essai qui a fait passer la règle de « A convertit sur son processeur » à « A décode ou encode sur son processeur ».
- **Débit sur le lien** : quand B convertit, A envoie l'original (4,2 à 16,9 Mb/s pour ces films) au lieu du flux converti (environ 4 Mb/s en 720p, 10 Mb/s en 1080p). En réseau local, ce n'est pas une limite. À distance, ce sont la borne de 20 Mb/s non mesurés, puis la mesure, qui décident.
