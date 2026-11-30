# Chaîne VAAPI sur un Intel UHD 750, 2026-11-09

Xeon E-2386G (Rocket Lake), iGPU UHD 750, serveur Debian 12 avec noyau 6.1. Les mesures tournent dans un chroot Debian 13 (FFmpeg 7.1.5, pilote iHD 25.2.3, libva 2.22), en basse priorité et sur 4 cœurs. Ce serveur fait tourner d'autres services en production.

La source est une **mire de synthèse** de 40 s en HEVC 10 bits 4K, marquée HDR10 et encodée par la carte elle-même. La sortie est en 1080p H.264, à 8 Mb/s. Comme pour Nvidia, ces chiffres sont un pire cas pour le HDR et ne disent rien de la qualité sur un film.

## Plusieurs à la fois, tout sur la carte

Le décodage, la réduction (`scale_vaapi`) et l'encodage (`h264_vaapi`, VBR) se font tous sur la carte.

| Nombre | Vitesse de chacun |
|---|---|
| 1 | 7,2× |
| 2 | 3,5× |
| 4 | 1,7× |
| 6 | 1,13× |

La carte tient environ 7 fois le temps réel au total, réparti entre les flux. **La limite retenue est de 4 encodages**, qui laisse de la marge, comme pour Nvidia.

## HDR : les tons sur le processeur

La carte décode et réduit en 10 bits, l'image redescend en mémoire, les tons passent par la chaîne de filtres zscale (pas la table), puis l'image remonte sur la carte pour être encodée.

| Nombre | Vitesse de chacun |
|---|---|
| 1 | 2,0× |
| 2 | 1,32× |
| 3 | 0,91× |

Ce sont les 4 cœurs qui limitent, pas la carte. La table de tons, environ deux fois plus rapide, et un serveur qui n'est pas bridé à 4 cœurs devraient en tenir davantage, mais ce n'est pas mesuré.

## Sous Debian 12

Le minimum de ProtoFlix est descendu de FFmpeg 6.1 à 5.1 le même jour. Sous Debian 12, avec son propre FFmpeg 5.1 et sa libva 2.17, toute la suite de tests du moteur passe, la chaîne VAAPI comprise. Il faut seulement le paquet `intel-media-va-driver-non-free`, de la section non-free. Les vitesses ci-dessus n'y ont pas été remesurées.

À éviter : le FFmpeg 8.1 statique de BtbN plante avec la libva 2.17 de Debian 12, faute de `vaMapBuffer2`.

Sur cette carte serveur (ASUS P12R-M), il faut aussi activer l'iGPU dans le BIOS (*Internal Graphics : Enabled*), et retirer l'option de démarrage `nomodeset` qu'OVH met par défaut. Avec la partie affichage du pilote `i915` active, un démarrage sur deux s'est bloqué. L'option `i915.disable_display=1` la coupe : l'encodage n'en a pas besoin. Elle n'a pas encore été essayée sur un redémarrage.

## Pas mesuré

- la qualité contre x264 et NVENC (pas de film sur ce serveur), et le réglage `-quality` du pilote, laissé à sa valeur par défaut ;
- le mode `low_power` : il demande le microcode HuC, que ce noyau ne charge pas. Le mode normal a servi partout ;
- une Radeon : elle reste à essayer sur un vrai Linux, la chaîne étant la même.
