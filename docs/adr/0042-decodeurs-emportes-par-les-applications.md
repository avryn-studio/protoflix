# ADR 0042 — Des décodeurs emportés par les applications Android

- Statut : accepté (2026-11-10). Proposé le même jour à la demande de l'utilisateur (« réfléchir à voir si on peut pas créer des codecs ou quoi emportés par l'app afin de lire nativement certains formats pour éviter des conversions ») ; il a choisi d'emporter tous les décodeurs de son proposés (« Oui, tous »), depuis le FFmpeg de ProtoFlix (« reprendre la version FFmpeg de ProtoFlix »), puis un décodeur vidéo écrit pour l'occasion (« Oui, écris-le »).
- Précise : ADR 0033 (application mobile), ADR 0023 (TV), ADR 0041 (le FFmpeg de ProtoFlix).

## Contexte

Le serveur lit un fichier tel quel quand l'appareil déclare savoir le décoder ; sinon il le convertit, ce qui coûte du processeur au serveur et de la qualité. Les applications Android déclarent ce qu'offre Android (`MediaCodec`) et ce que la barre de son peut recevoir. Sur un téléphone, ce qui force le plus souvent une conversion est **le son** :
- AC-3 et E-AC-3 (Dolby Digital, Digital Plus) : décodés par beaucoup de téléphones, pas tous ;
- DTS, DTS-HD MA, TrueHD : presque jamais décodés par un téléphone ;
- l'image moins souvent : MPEG-2, VC-1, AV1 sur les téléphones sans décodeur matériel, HEVC 10 bits sur les anciens.

Une conversion du son seul est légère pour le serveur, mais elle passe toute la lecture en session convertie : la vidéo, même copiée, part en HLS, les sauts attendent le serveur, et la copie hors ligne d'un tel fichier doit être convertie.

## Ce qui existe (vérifié en novembre 2026)

- **Media3** (le lecteur des applications) a des extensions de décodage : `decoder_ffmpeg` (son : AC-3, E-AC-3, DTS et DTS-HD, TrueHD/MLP, FLAC, ALAC, Opus, Vorbis, MP3, AAC… ; une vidéo expérimentale), `decoder_av1` (dav1d depuis Media3 1.9), `decoder_vp9`. **Aucune n'est publiée toute faite par Google** : chacune se construit avec le NDK, sous Linux ou macOS.
- **Jellyfin** publie une construction toute faite de l'extension FFmpeg (`org.jellyfin.media3:media3-ffmpeg-decoder:1.9.0+1`), sous **GPL-3.0**, construite pour Media3 1.9.0.
- **Le choix du décodeur** : avec `EXTENSION_RENDERER_MODE_ON`, Media3 essaie d'abord les décodeurs d'Android et n'utilise l'extension que s'ils ne savent pas faire. Le matériel garde la main.
- **Sous-titres** : Media3 lit déjà les PGS dans un Matroska ; le style ASS n'a pas d'extension mûre (libass pour Media3 est en bêta).

## Décision proposée

1. **Emporter un décodeur de son, pas de vidéo.** L'extension FFmpeg de Media3, limitée à **AC-3, E-AC-3, DTS (et DTS-HD), TrueHD, FLAC et ALAC**. C'est le gain le plus fréquent pour le moindre coût : environ 1 Mo par architecture, et un décodage de son qui prend quelques pour cent d'un cœur.
2. **Construite par nous, en LGPL**, depuis **le même FFmpeg figé que le serveur** (ADR 0041 : 8.1.x, puis 9.0.x depuis le 2026-11-14, vérifié par empreinte et signature, correctifs de sécurité livrés en moins de 7 jours) : `apps/ffmpeg-audio/build.sh`, dans un conteneur Linux plafonné. Pas la construction de Jellyfin : GPL-3, pour une autre version de Media3, et hors de notre politique de sécurité.
3. **Mode « ON »** dans les trois lecteurs (films du téléphone, musique, TV) : le matériel d'abord. Fait (2026-11-10), sans effet tant que l'extension n'est pas emportée.
4. **Déclaration au serveur** : l'application ajoute à ses capacités les formats que l'extension dit savoir lire (`CarriedDecoders`). Fait. Le profil `android-mobile@1` n'a pas à changer : la déclaration porte déjà les codecs et le nombre de canaux, et Android mixe vers le son du téléphone.
5. **Plus tard, à mesurer d'abord** : AV1 par dav1d, limité au 1080p. **Écarté** : VP9 (le matériel suffit), libass (bêta). La vidéo logicielle, d'abord écartée (batterie, chaleur), a été mesurée puis ajoutée : voir « La vidéo » plus bas.

## Ce que l'utilisateur a tranché (2026-11-10)

- **Tous les décodeurs de son proposés** : AC-3, E-AC-3, DTS (et DTS-HD), TrueHD, FLAC, ALAC, dans l'application du téléphone et dans celle de la TV.
- **AAC aussi, depuis le 2026-11-24**, en recours seulement : tous les appareils ont un décodeur AAC, mais une TV Xiaomi échouait sur l'AAC 5.1 (2026-11-20). Quand le son échoue, l'application TV le réessaie chez elle, d'abord ramené en stéréo, puis décodé par FFmpeg, et ne demande au serveur de le convertir qu'en dernier recours.
- **Le FFmpeg de ProtoFlix** : `apps/ffmpeg-audio/build.sh` lit la version, l'empreinte et la clé dans `engine/ffmpeg/build.sh` ; une version corrective du serveur atteint les applications à leur construction suivante. Les filtres et correctifs du serveur (tons HDR, VAAPI) servent ses conversions vidéo et n'entrent pas dans un décodeur de son.
- **Licence** : un écran « Licences » de l'application montre la mention et le texte de la LGPL, et dit comment reconstruire la bibliothèque. `deploy/package/build.sh` refuse un APK qui ne les emporte pas.

## Ce qu'il fallait trancher

- **Brevets.** AC-3 n'est plus couvert (brevets expirés vers 2017) ; le cœur de DTS et TrueHD sont des années 1990. Des brevets sur des extensions plus récentes (E-AC-3, DTS-HD) pourraient courir encore : non vérifié. VLC, Kodi et Jellyfin livrent ces mêmes décodeurs. L'APK étant distribué par le serveur de l'utilisateur et non par une boutique, le risque est faible, mais pas nul. Option prudente : AC-3, TrueHD, FLAC et ALAC d'abord, DTS et E-AC-3 ensuite.
- **Licence.** Une construction LGPL demande, dans l'application : la mention de FFmpeg et de sa licence, et la possibilité de reconstruire la bibliothèque (le script de construction et les sources suffisent). Licence de ProtoFlix à confirmer avant toute distribution.
- **Taille.** +1,2 à 1,3 Mo par architecture ; arm64-v8a, armeabi-v7a (TV) et x86_64 sont construites.

## Où en est l'essai (2026-11-10)

- **La construction marche.** `apps/ffmpeg-audio/build.sh`, dans un conteneur Debian plafonné (2 cœurs, 2 Go) : FFmpeg 8.1.3 vérifié par empreinte et signature, Media3 1.11.1, NDK r27c. Les sources C de Media3 se compilent contre FFmpeg 8 sans changement ; seul leur script de construction passait une option que FFmpeg 8 n'a plus (`--disable-postproc`), retirée par le nôtre. Les sorties vont dans `apps/ffmpeg-audio/out/`, jamais versionné.
- **Taille mesurée.** `libffmpegJNI.so` : 1,29 Mo pour arm64-v8a, 1,18 Mo pour armeabi-v7a (les box Android TV, dont la TV de référence, ont un système 32 bits), 1,35 Mo pour x86_64. L'APK optimisé du téléphone passe de 3,2 à environ 7 Mo avec les trois.
- **Emporté par défaut** depuis la décision : le module `:ffmpeg-audio` entre dans le téléphone et la TV dès que `out/` est construit (`-Pprotoflix.ffmpegAudio=false` construit sans). R8 garde les classes que le lecteur et la déclaration trouvent par leur nom.
- **Essayé sur le Pixel 9 Pro (2026-11-10)** : un film H.264 au son DTS 5.1 part en lecture directe (vidéo et son copiés, plus de conversion) ; le son est décodé par notre FFmpeg en PCM 5.1, sans coupure. AC-3 et E-AC-3 passent par les décodeurs du Pixel, qui en a : le matériel garde la main, comme prévu. Android a signalé que la bibliothèque n'était pas alignée sur des pages de 16 Ko (exigé par les téléphones Android 15+ en mode 16 Ko) : corrigé, ainsi que `graphics-path` de Compose, monté en 1.1.0. Reste à essayer : TrueHD, et la TV.
- **FFmpeg 9.0.2 (2026-11-14)** : reconstruit dans le chroot Debian 12 d'OVH, 4 cœurs plafonnés, en 4 minutes. Les sources C de Media3 1.11.1 et notre décodeur vidéo se compilent contre FFmpeg 9 sans changement ni avertissement. Mêmes tailles à 1 % près (arm64 4,39 Mo), toujours alignées sur 16 Ko. Pas encore essayé sur le téléphone.
- **Fait** : l'écran « Licences », essayé sur le Pixel. **Reste** : construire l'extension dans la CI à chaque version corrective de FFmpeg ; en attendant, `build.sh` se relance à la main.

## La vidéo (mesuré le 2026-11-10)

L'utilisateur a demandé si la vidéo était aussi couverte. Mesure sur le Pixel 9 Pro du décodage logiciel par notre FFmpeg 8.1.3 (un outil de mesure construit pour arm64, jamais livré), 2 fils, des vidéos de 30 s avec du grain :

| Format | Vitesse | Processeur pour le temps réel |
|---|---|---|
| MPEG-2 576p | 13,7× | 0,14 cœur |
| MPEG-4 Part 2 576p | 21× | 0,09 cœur |
| H.264 8 bits 1080p (repère) | 7,1× | 0,25 cœur |
| H.264 10 bits 720p | 8,6× | 0,22 cœur |
| H.264 10 bits 1080p | 4,4× | 0,40 cœur |
| HEVC 10 bits 1080p | 3,0× | 0,63 cœur |

Le décodage logiciel jusqu'au 1080p tient largement sur un téléphone récent ; sur un téléphone environ trois fois plus lent, MPEG-2 et MPEG-4 restent faciles et le H.264 10 bits 1080p devient juste ; sur la TV de référence (4 petits cœurs, système 32 bits), il n'est pas raisonnable.

**Mais Media3 1.11 n'a pas de décodeur vidéo FFmpeg** : `ExperimentalFfmpegVideoRenderer` est une coquille (« TODO: Implement », il refuse tout format), et sa table de formats ne connaît que H.264 et HEVC. L'utilisateur a demandé de l'écrire (« Oui, écris-le », 2026-11-10).

### Le décodeur vidéo de ProtoFlix (2026-11-10)

- **Où** : `apps/ffmpeg-audio/video/`. `ffmpeg_video_jni.cc` (FFmpeg décode, chaque image est ramenée à 8 bits par échantillon et en 4:2:0, puis copiée dans la surface en YV12, avec son espace de couleurs) entre dans `libffmpegJNI.so`, contre le même FFmpeg statique que le son. `FfmpegVideoDecoder` (un `SimpleDecoder` de Media3) et `ExperimentalFfmpegVideoRenderer` remplacent la coquille du même nom, que Media3 charge par ce nom en mode « ON » : **après** les décodeurs d'Android, le matériel garde ce qu'il sait faire.
- **Décodeurs** : H.264, HEVC, MPEG-2, MPEG-4 Part 2, VC-1, et le son MP2 (enregistrements TNT, beaucoup de DVD) ajouté aux décodeurs de son.
- **Déclaration** : seule l'application du téléphone déclare (`DeviceCaps.detect(softwareVideo = true)`), la TV jamais. Jamais de HDR : les 10 bits deviennent 8 bits pour l'écran, le serveur continue de convertir les tons.
- **Ce que le téléphone sait faire** (demandé par l'utilisateur : « une détection de ce que le tel est capable de faire », sans mesure de vitesse au lancement) : un premier classement d'après ce que le téléphone dit de lui-même (`DeviceCaps.softwareTier`), corrigé par ce que la lecture montre.
  - Aucun : système 32 bits, téléphone « peu de mémoire » d'Android, moins de 4 cœurs.
  - 1080p : classe de performance média d'Android 12 ou plus (déclarée par les téléphones de milieu et haut de gamme récents ; le Pixel 9 Pro dit 35), ou un cœur à 2,4 GHz et au moins 6 cœurs. MPEG-2, MPEG-4 Part 2, VC-1 et HEVC (là où le matériel n'en a pas) jusqu'au 1080p, et le H.264 10 bits.
  - 720p : un cœur à 2 GHz et au moins 6 cœurs. Ces formats jusqu'au 720p ; pas de H.264 10 bits (sa déclaration garde la taille du matériel 8 bits, elle ne peut pas dire « 10 bits jusqu'au 720p »).
  - 576p sinon : MPEG-2, MPEG-4 Part 2 et VC-1 en définition standard (DVD, TNT), les plus légers (0,14 cœur sur le Pixel).
- **Le repli** : quand notre décodeur perd 50 images en moins de 30 secondes de lecture (Media3 les compte par cinquante ; une image sur quinze à 25 images par seconde, une saccade que tout le monde voit), le lecteur le signale (`MediaPlayer.Failure.TooSlow`) : le film repart en session convertie par le serveur, au même endroit, comme quand un décodeur échoue. Le téléphone le retient (`SlowFormats`, gardé sur l'appareil) : ce format n'est plus déclaré qu'à la hauteur en dessous (1080p, puis 720p, puis 576p, puis plus du tout), et le H.264 10 bits perd ses 10 bits. La correction ne va que vers le bas. Le code (`Playback`) redemande alors une session avec la déclaration abaissée, sans retirer le codec entier : le serveur convertit vers ce codec (le retirer tout entier ne lui laissait rien vers quoi convertir, 503). Essayé sur le Pixel 9 Pro (2026-11-10) : un H.264 10 bits 4K à 60 images par seconde, 120 Mb/s, part en lecture directe ; à 2,4 s notre décodeur a perdu ses 50 images, le film repart converti en H.264 1080p au même endroit et va jusqu'au bout ; le téléphone ne déclare plus le H.264 10 bits.
- **Profil** : `android-mobile@1` s'élargit (`profiles.go`) : profil H.264 « high 10 » et 10 bits, règles `mpeg2video` (MPEG-TS, MPEG-PS, Matroska), `mpeg4` (AVI, Matroska, MP4), `vc1` (Matroska seulement : Media3 ne lit pas le VC-1 d'un flux de transport Blu-ray), son `mp2`, et ces conteneurs pour le son courant. Une application sans ce FFmpeg ne déclare pas ces formats : la déclaration restreint le profil comme avant, et un ancien serveur ignore ce qu'il ne connaît pas.
- **Essayé sur le Pixel 9 Pro (2026-11-10)** : un enregistrement façon TNT (MPEG-2 576p 16:9 aux pixels non carrés, son MP2, en MPEG-TS) part en lecture directe, image et son décodés par notre FFmpeg, forme 16:9 juste, sauts sans défaut ; un H.264 10 bits 1080p en Matroska aussi (les décodeurs du Pixel le refusent, le nôtre le prend : 4 fils de décodage à 0,6 cœur en tout, la conversion en 8 bits 0,17 cœur) ; un AVI DivX (MPEG-4 Part 2, MP3) part en lecture directe et reste au décodeur matériel du Pixel, qui en a un. Le son MP2 passe par le décodeur « mp3 » de FFmpeg, que Media3 demande pour MPEG-1 Layer II et qui lit la couche de chaque trame. `libffmpegJNI.so` arm64 : 4,35 Mo (1,29 Mo pour le son seul) ; l'APK optimisé du téléphone fait 16 Mo avec les trois architectures. La construction optimisée (R8) garde tout ce que le code natif atteint par son nom (vérifié dans le dex). Pas encore essayés : VC-1 (FFmpeg n'a pas d'encodeur pour en fabriquer un), HEVC logiciel (le Pixel le décode en matériel).
- **Limites connues** : les dernières images d'un fichier restent dans FFmpeg (le `SimpleDecoder` de Media3 ne vide pas le décodeur à la fin) : une fraction de seconde de générique. Un H.264 10 bits au-delà du 1080p est déclaré (la déclaration n'a qu'une taille par codec, celle du matériel 8 bits) : très rare. Notre décodeur se dit alors dépassé (au-delà du 1080p, plus de 10 bits, 4:4:4), Media3 garde le matériel s'il en est capable, et sinon l'échec repart en conversion : le H.264 n'est jamais retiré de la déclaration (le serveur n'aurait plus rien vers quoi convertir), seulement ses 10 bits ou sa taille. Les limites apprises (`SlowFormats`) durent 30 jours. La vidéo entrelacée reste convertie par le serveur (désentrelacement), comme pour tous les clients. Les pixels non carrés passent par le format du flux (Media3 ne les reporte pas pour un décodeur logiciel) : `Media3Player` les reprend.

## Conséquences

- (+) Les films aux pistes AC-3, DTS ou TrueHD se lisent tels quels sur tous les téléphones : moins de travail pour le serveur, des sauts immédiats, des copies hors ligne sans conversion.
- (+) Un seul FFmpeg suivi pour tout ProtoFlix, avec sa politique de sécurité.
- (−) Une bibliothèque native de plus dans l'application, à reconstruire à chaque version corrective de FFmpeg.
- (−) Le NDK ne construit FFmpeg que sous Linux ou macOS : un conteneur sur le PC de développement, le chroot de construction d'OVH, ou la CI.
