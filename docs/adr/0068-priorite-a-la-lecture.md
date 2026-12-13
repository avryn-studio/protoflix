# ADR 0068 : priorité à la lecture

Date : 2026-12-12. État : décidé par le propriétaire (adaptatif, interrupteur allumé d'office), codé, mesuré sur banc.

## Contexte

Le point V2 « Priorité à la lecture » demande qu'un film regardé hors de la maison ne saccade pas parce que le serveur télécharge ou travaille. Existait déjà : la priorité basse (`nice 10`) des FFmpeg de fond, l'attente « personne ne regarde » du gardien, du volume sonore et des mises à jour, un plafond fixe de débit pour les téléchargements. Rien ne réagissait à une lecture en cours.

Le propriétaire a écarté un plafond fixe et l'arrêt complet : « Ralentir, mais en temps réel, par rapport au débit dispo & utilisé, laisser une marge pour ce qui est regardé, et prendre le reste dispo en gros. » De même pour les tâches lourdes, et à la maison « en fonction des cas ».

## Décision

**Le serveur ne cherche pas à connaître la ligne : il suit l'état des lecteurs**, comme TCP partage une ligne. Ils disent déjà toutes les 10 s leur avance (`buffer_ms`) et leur débit (`throughput_bps`) ; l'avance d'une conversion est connue du serveur. Un paquet, `platform/yield`, en tire deux **voies** (octets par seconde, entrante et sortante) et une **barrière** (tâches lourdes).

| Ce qui se passe | Téléchargements et envois | Tâches lourdes |
|---|---|---|
| Lecture à distance qui démarre | un quart de ce qui passait (1 Mio/s au moins) ; envois au plancher, 256 Kio/s | en attente 15 s au moins |
| Lecture à la maison qui démarre | rien ne change | en attente 15 s si le serveur convertit |
| Le lecteur a de l'avance | ×1,3 par battement ; ×2 s'il a 20 s et deux fois le débit du film | reprennent ; si aucun lecteur ne dit son avance, seulement sous 80 % de processeur |
| L'avance baisse, entre 12 et 30 s | −25 % de ce qui passe vraiment | inchangées |
| L'avance devient faible, ou le lecteur attend | moitié de ce qui passe vraiment, une fois par battement | en attente 30 s, puis le double à chaque rechute, 10 min au plus |
| Encore en difficulté après 60 s au plancher | le fond n'y est pour rien : jusqu'à un quart du plein débit | selon la conversion |
| Pause de plus d'une minute, 45 s sans nouvelle, fin de la dernière lecture | tout est rendu | tout est rendu |

Le débit auquel une lecture a souffert est retenu dix minutes : le serveur s'en approche ensuite par petits pas (5 %).

- **Rien n'échoue.** Un transfert ralenti garde ses connexions, et le temps passé à attendre ne compte pas dans le délai d'une tâche (`yield.Timeout`, `jobs.HandlerSpec.Held`).
- **Un film regardé pendant qu'il se télécharge** (ADR 0048) n'est jamais ralenti.
- **Où ça freine** : à la lecture de la connexion, pour les téléchargements directs et débridés et les copies d'un serveur lié ; à l'écriture, pour les copies envoyées ; dans le module BitTorrent, par l'appel `torrent.pace` (version 1.1.0 du module, publiée le 2026-12-12 sur le dépôt officiel ; un module plus ancien répond « appel inconnu » et garde sa vitesse).
- **Tâches lourdes** : aperçus et génériques attendent, leur FFmpeg suspendu sur place (SIGTSTP, comme une conversion en avance) ; l'analyse passe un fichier toutes les 10 s au plus lent, pour qu'un titre qui vient d'arriver apparaisse. Scan et identification ne sont pas touchés.
- **C'est dit** : `slowed` sur un téléchargement, `held` sur une tâche, avec une phrase dans la page Téléchargements (site, téléphone, surface du module) et le détail de la tâche.
- **Un réglage**, `playback_first`, « Priorité à la lecture », allumé d'office.
- **Ligne au repos** (relecture du 2026-12-13) : le plus grand débit vu ne s'efface que pendant qu'un transfert tourne. Avant, après une nuit calme, un lecteur qui ne dit pas ce qu'il garde d'avance (récepteur, ancienne application) tenait les téléchargements à 1 Mio/s pour toute la lecture. La musique, dont les lecteurs des applications ne le disent pas, compte comme une lecture qui va bien tant qu'elle n'attend pas.

### Pas couvert

- Clients de téléchargement externes (qBittorrent, Transmission) et récupération YouTube Music : leurs octets ne passent pas par une voie. Seule la copie finale sur le disque ralentit pour les premiers.
- Télévision en direct, envoi des copies hors ligne aux téléphones, exécutants distants.
- Windows et macOS : les FFmpeg de fond ne savent pas être suspendus, ils attendent entre deux fichiers.
- Deux foyers sur la même ligne, ou un autre appareil qui télécharge : le serveur ne peut ralentir que lui-même.

## Mesures

Le 2026-12-12, sur le portable d'essai (Ryzen 12 fils, Ubuntu, Docker). Serveur jetable limité à 4 fils ; ligne imitée par `tc` sur son interface, dans un réseau fermé ; 20 ms d'aller-retour vers le site de téléchargement. Deux téléchargements d'un faux fichier de 20 Gio, 4 connexions chacun. Le spectateur est un **lecteur simulé** : film de 12 Mbit/s en lecture directe, 60 s d'avance au plus, départ et reprise à 3 s d'avance, un message toutes les 10 s comme nos lecteurs. Il a une adresse publique, donc le serveur le voit à distance. Essais de ligne refaits de 19 h 37 à 20 h 30, sans autre mesure sur la machine, avec et sans la règle en alternance ; charge de 2 à 3 sur 12 fils, dont l'indexeur du bureau (un cœur).

**Ligne où les deux sens se partagent 40 Mbit/s** (Wi-Fi, CPL), 240 s de lecture, trois essais de chaque :

| | Sans la règle | Avec la règle |
|---|---|---|
| Attentes de la lecture | 15 à chaque essai, pour 132 à 156 s | 0 |
| Film reçu | 83 à 101 s | 270 à 289 s |
| Départ | 2,7 à 10,9 s | 1,8 à 3,7 s |
| Téléchargements avant | 37,9 à 38,4 Mbit/s | 37,7 à 38,2 |
| Téléchargements pendant | 32,6 à 33,5 Mbit/s | 23,5 à 24,5 |
| Téléchargements après | 37,3 à 37,7 Mbit/s | 37,3 à 38,0 |

Avec la règle, le film et les téléchargements prennent ensemble presque toute la ligne.

**Ligne 100 Mbit/s en entrée, 20 en sortie** (chaque sens à part), 150 s de lecture, deux essais de chaque : aucune attente, avec ou sans la règle. Les téléchargements entrants ne gênent pas un film qui sort. La règle y coûte sa prudence du début : 75 Mbit/s en moyenne au lieu de 96, pleine ligne retrouvée au bout d'environ 60 s.

**Tâches lourdes** : film 4K (30 Mbit/s) converti en 480p par le processeur pendant la fabrication d'aperçus, 180 s, serveur limité à deux fils puis à un seul, un essai de chaque, de 17 h 35 à 17 h 50. **Aucune attente, avec ou sans la règle** : la priorité basse des FFmpeg de fond suffisait sur cette machine. Avec la règle, les aperçus attendent une vingtaine de secondes au départ, puis finissent dans le même temps à 15 s près. Le gain sur une machine plus faible, ou sur un disque lent, n'est pas mesuré.

**Deux défauts trouvés par ces essais**, corrigés avant ces chiffres : le recul effaçait le souvenir du débit supportable (15,5 Mbit/s au lieu de 23 pendant le film) ; les aperçus attendaient tout le film dès que le processeur de la machine était occupé, même par autre chose.

**Vrai serveur, vraie ligne**, 2026-12-13, sur la tour (Docker, 4 fils, ligne fibre partagée, code corrigé de la 1.4.0), un essai de chaque, 35 s, un fichier de 1,18 Go de download.blender.org ajouté au début d'une lecture vue comme distante ; les battements sont envoyés par un script :

| Lecture | Débit du téléchargement, toutes les 5 s (Mo/s) | 6 s après la fin |
|---|---|---|
| Musique, tampon non dit | 1,0 · 1,4 · 1,8 · 2,3 · 3,0 · 3,9 · 5,1 | 36,9 |
| Film, 30 s d'avance | 6,8 · 14,1 · 28,3 · 39,4 · 37,5 · 41,4 · 38,1 | terminé |
| Film qui attend sans cesse | 1,1 · 1,0 · 1,0 · 0,5 · 0,5 · 0,3 · 0,3 | 48,0 |

La ligne « film, 30 s d'avance » vient du passage précédent, avant la seule correction d'affichage des octets reçus.

**Pas essayé en vrai** : un vrai navigateur, une TV ou un téléphone comme spectateur ; une vraie ligne Internet ; un torrent ralenti par une lecture, avec le module 1.1.0 (installé depuis le dépôt, il a reçu un vrai torrent de 276 Mo ; son ralentissement est vérifié par un test avec un vrai échange entre deux clients BitTorrent locaux) ; une copie entre serveurs liés (tests seulement) ; Windows ; un disque dur saturé. La reprise après la disparition du spectateur est vérifiée par les tests ; sur le banc, les téléchargements occupaient déjà toute la ligne 5 s après.
