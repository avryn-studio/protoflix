# ProtoFlix face au Jellyfin modifié du Pixel 6

Objectif : faire mieux que le Jellyfin de Pixel Server sur le serveur domestique où il tourne déjà. Sa référence et sa méthode sont dans `C:/Dev/pixel-server/docs/portage/jellyfin.md`.

## Méthode

- **Machine** : Pixel 6, Pixel Server, ProtoFlix à côté de Jellyfin, en priorité basse (`Nice=15`).
- **Fichiers** : même recette que le banc Jellyfin, à partir de ses morceaux de 30 s bouclés en copie. L'audio diffère : une sinusoïde au lieu de sinusoïdes modulées et de bruit.
- **Mesure** : cache de pages vidé, attente sous 55 °C, puis du début de la demande à la fin de la lecture du premier segment complet. Saut au milieu du film. 60 s de lecture simulée pour le CPU et la température.
- **Script** : `bench.py`, tenu hors du dépôt pour l'instant, avec arrêt si quelqu'un se connecte à Jellyfin ou à 80 °C.

## Résultats du 2026-11-06

ProtoFlix à `15f8d50`, avant à `663e7f1`. Jellyfin : valeurs relevées en octobre dans son étude, **pas remesurées le même jour**, et venant de versions de paquet différentes. La comparaison reste donc indicative.

| Essai | Premier segment (s) : Jellyfin · ProtoFlix avant → après | Saut au milieu (s) : Jellyfin · ProtoFlix avant → après | Cœurs : Jellyfin · ProtoFlix après | T max (°C) : Jellyfin · ProtoFlix après |
|---|---|---|---|---|
| a, lecture directe | 0,06–0,07 · 0,04 → **0,03** | 0,03–0,04 · 0,03 → **0,01** | 0,05 · non mesuré | 51–54 · non mesuré |
| b, HEVC 10 bits vers H.264 1080p | 0,74–0,89 · 1,17 → **0,55–0,60** | **0,70** · 2,32 → 1,17–1,25 | 1,0–1,1 · **0,85** | 64 · **51–54** |
| c, 4K HDR10 vers H.264 1080p | 1,28–1,90 · 2,22 → **1,00–1,26** | 2,89 · 4,30 → **2,26–2,30** | 1,02 · 1,04 | 62 · 60–62 |
| d, remux avec DTS converti | 0,56–0,73 · 0,73 → 0,56 | 0,40–0,49 · 1,97 → 0,40 | **0,3** · 0,64 | 59–62 · 55 |

- La colonne saut de Jellyfin pour c vient de `+pixelserver1`, avant son passage au G2D : elle est sans doute meilleure aujourd'hui.
- Le paquet installé est `jellyfin-server +pixelserver4` avec `pixel-server-ffmpeg-gs101 +pixelserver12`.

## Résultats du 2026-11-07

ProtoFlix à `a46b8bb` : une conversion attend à 60 s d'avance sur le lecteur et reprend à 30 s. Sauts sur cinq positions du film, médiane et plage. Le tableau précédent ne testait qu'une position.

| Essai | Premier segment (s) | Saut (s) : médiane, plage | Saut Jellyfin (s), une position | Cœurs : ProtoFlix · Jellyfin | Cœurs en pause | T max (°C) |
|---|---|---|---|---|---|---|
| a, lecture directe | 0,04 | 0,02 | 0,03–0,04 | non mesuré · 0,05 | sans objet | non mesuré |
| b, HEVC 10 bits vers 1080p | 0,55–0,60 | 1,14–1,17, de 0,77 à 1,38 | 0,70 | **0,48** · 1,0–1,1 | 0,01 | 52–55 |
| c, 4K HDR10 vers 1080p | 0,98–1,02 | 2,25–2,26, de 1,68 à 3,02 | 2,89 | **0,90** · 1,02 | 0,01 | 57–61 |
| d, remux avec DTS converti | 0,54 | 0,50, de 0,33 à 0,76 | 0,40–0,49 | 0,29 · 0,3 | 0,01 | 51 |

## Lecture

- **Devant** : démarrage dans tous les cas mesurés, lecture directe, CPU des transcodages, sous réserve que la fenêtre de 60 s soit comparable.
- **À égalité** : CPU et saut du remux.
- **Derrière ou non tranché** : saut en transcodage 1080p. ffmpeg seul met 1,03 s à 300 s du film contre 0,47 s au début : il décode jusqu'à 8 s de vidéo depuis l'image clé précédente, et le serveur n'ajoute qu'environ 0,15 s. `-noaccurate_seek` ne gagne que 0,2 s. La position mesurée par Jellyfin peut être plus proche d'une image clé.
- **Reste à faire** : remesurer Jellyfin le même jour, aux mêmes positions, avec son propre `banc.py`.

## Qualité d'image selon le débit, 2026-11-07

Encodeur MFC du Pixel en 1080p, 20 s prises à 40 min de deux films, comparées à la même image non encodée. Scènes plutôt calmes : les écarts seraient plus grands sur une scène agitée. Le SSIM et le PSNR ne remplacent pas un essai à l'œil.

| Encodeur | SDR : SSIM · PSNR (dB) | HDR10 converti : SSIM · PSNR (dB) | Vitesse |
|---|---|---|---|
| MFC 6 Mb/s | 0,99644 · 53,4 | 0,99379 · 50,8 | 7,6–7,8× |
| MFC 8 Mb/s | 0,99697 · 54,2 | 0,99438 · 51,4 | 7,5× |
| **MFC 12 Mb/s, retenu** | 0,99767 · 55,8 | 0,99525 · 52,4 | 7,2–7,4× |
| MFC 16 Mb/s | 0,99811 · 56,7 | 0,99573 · 53,0 | 7,2–7,3× |
| MFC 20 Mb/s, plafond de Jellyfin | 0,99844 · 57,6 | 0,99605 · 53,3 | 6,5–6,9× |
| x264 veryfast 8 Mb/s | 0,99724 · 54,6 | 0,99538 · 52,1 | 1,6× |
| MFC HEVC 8 Mb/s | 0,99714 · 54,8 | 0,99514 · 52,3 | 8,3–8,4× |

- 12 Mb/s rattrape x264 à 8 Mb/s sur ces extraits. Passer à 20 Mb/s gagne encore 1 à 2 dB pour 8 Mb/s de plus sur le réseau.
- Le HEVC du MFC à 8 Mb/s vaut le H.264 du MFC à environ 9 à 12 Mb/s selon le film, pour les clients qui le lisent.

## Lectures simultanées, 2026-11-07

Commandes de ProtoFlix sans limite de débit, 30 s, en 1080p à 12 Mb/s avec la chaîne matérielle.

| Conversions | Vitesse de chacune | T max |
|---|---|---|
| 1 HDR10 4K | 3,67× | 57 °C |
| 2 HDR10 4K | 1,78–1,90× | 60 °C |
| 3 HDR10 4K | 1,21–1,23× | 62 °C |
| 4 HDR10 4K | 0,88–0,89×, et la quatrième est refusée par le bloc | 84 °C |
| 3 SDR | 2,69–2,82× | 67 °C |
| 2 HDR10 + 1 SDR | 1,30–1,57× | 69 °C |

La limite est fixée à trois. La lecture réelle chauffe moins que cet essai, puisqu'une conversion s'arrête à 60 s d'avance.

## Génériques face à Intro Skipper, 2026-11-07

Comparaison des épisodes d'une saison par empreinte audio, sur *Tulsa King* (13 épisodes) et 1 épisode de *Lost*, avec les repères d'Intro Skipper lus dans sa base. 96 s pour les 14 fichiers.

- **Générique de début** : trouvé sur les 13 épisodes de *Tulsa King*, comme Intro Skipper. Écart au début de 0,2 à 2,4 s, à la fin de 0 à 1,9 s.
- **Générique de fin** : 12 épisodes sur 13. Fin identique sur la saison 3, début environ 11 à 15 s plus tard qu'Intro Skipper. Saison 4 : seulement la dernière partie, environ 45 à 65 s de moins. Le dernier épisode de la saison 3 n'est pas trouvé, sa fin ne ressemble pas aux autres.
- **Pas de résultat** : un épisode seul dans sa saison (*Lost*), faute de point de comparaison.
- **Non fait** : Intro Skipper repère aussi les résumés d'avant-épisode, et ses génériques de fin s'appuient sur d'autres indices que l'audio.

## Reconnaissance des noms, 2026-11-07

Les 73 cas réels de l'étude de Pixel Server (`docs/portage/jellyfin-reco-essais/corpus.py`), avec l'identifiant TMDB attendu, sur de mini-clips et le vrai TMDB. Jellyfin : chiffres de cette étude, en octobre.

| | Reconnus |
|---|---|
| Jellyfin avec ses correctifs | 96 % |
| Jellyfin avec correctifs et assistant | 97 % |
| ProtoFlix, premier essai | 63/73, 86 % |
| ProtoFlix, après ajustement | **71/73, 97 %** |

- **Reste en attente d'arbitrage** : *Les Revenants*, deux séries du même nom (2012, 2015) et aussi connues l'une que l'autre. ProtoFlix demande à l'administrateur au lieu de choisir.
- **Sans fiche** : *Kimi no Na wa*, titre en romaji que TMDB ne donne ni en français ni en anglais. Le film reste listé sous ce nom.
- **Ce que cet essai ne dit pas** : il vérifie l'œuvre, pas chaque épisode. Les épisodes en numérotation absolue (*One Piece - 1071*) sont rangés en saison 1, sans leur fiche d'épisode. Deux parties d'un même film (CD1, CD2) sont vues comme deux versions, pas enchaînées.

## Le même jour que Jellyfin, 2026-11-07

Jellyfin installé (`jellyfin-server 12.2+deb13+pixelserver4`, `pixel-server-ffmpeg-gs101 8.1.3-1+pixelserver12`) mesuré par le `banc.py` de Pixel Server, profil navigateur, sur des fichiers refaits à la même recette dans une bibliothèque temporaire, retirée ensuite. Sauts aux mêmes cinq positions du film, 26 à 74 %. ProtoFlix a été mesuré quelques heures plus tôt sur le même Pixel.

| Essai | 1er segment (s) : Jellyfin · ProtoFlix | Saut, médiane (s) : Jellyfin · ProtoFlix | Plage du saut | Cœurs | T max (°C) |
|---|---|---|---|---|---|
| a, lecture directe | 0,06 · 0,03–0,04 | 0,04 · 0,02 | | non comparable, Jellyfin finissait de scanner | |
| b, HEVC 10 bits vers 1080p | 1,00 · 0,55–0,70 | 1,16 · 1,16 | 0,73–1,50 · 0,78–1,42 | 0,97 · 0,48–0,52 | 66 · 53–56 |
| c, 4K HDR10 vers 1080p | 1,53 · 1,00 | 2,10 · 2,27 | 1,53–2,97 · 1,72–3,00 | 1,26 · 0,92 | 73 · 57–60 |
| d, remux avec DTS | 1,09 · 0,47–0,54 | 0,92 · 0,50–0,57 | 0,79–1,23 · 0,33–0,79 | 0,45 · 0,31 | 71 · 52 |

- Jellyfin encode à 20 Mb/s, ProtoFlix à 12 : une partie de l'avance de ProtoFlix vient de là, et Jellyfin garde 1 à 2 dB sur l'image.
- Le scan de la bibliothèque temporaire a pu faire monter les températures de Jellyfin sur les premiers essais.

