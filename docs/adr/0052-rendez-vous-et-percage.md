# ADR 0052 — Rendez-vous par protoflix.club et perçage de NAT

- **Statut** : **Accepté** le 2026-11-28, choix de l'utilisateur : « Annuaire + perçage de NAT », pour relier deux serveurs qu'aucun ne peut joindre.
- **Date** : 2026-11-28
- **Précise** : ADR 0050 (liens entre serveurs, §7 de l'étude : « rendez-vous par protoflix.club, plus tard »), ADR 0022 (fonctions du serveur, éteintes par défaut), ADR 0034 (relais push : ce que le projet accepte d'héberger).

## Contexte

Un lien marche dès qu'un des deux serveurs est joignable : l'autre lui ouvre des connexions (connexion inversée, ADR 0050). Il reste le cas où **aucun** ne l'est : deux box sans port ouvert, ou deux serveurs sous Docker. La réponse jusqu'ici était un VPN commun (Tailscale). L'utilisateur veut que ProtoFlix le fasse lui-même, sans que le projet relaie les vidéos.

## Décision

### 1. Un point de rendez-vous en UDP, qui ne sait presque rien

`meet.protoflix.club`, port 7845 en UDP : un petit service (`cmd/pfmeet`, bibliothèque standard) sur le serveur OVH du projet. Il ne voit **ni clé, ni nom, ni empreinte** : seulement des **jetons de rendez-vous** de 16 octets et les adresses d'où ils viennent.

- **Jeton d'un lien** : `SHA-256("protoflix-meet-link-v2" ‖ clé ‖ identifiant du lien chez ce serveur ‖ autre clé ‖ son identifiant)`, dans l'ordre des clés, tronqué à 16 octets (chaque valeur précédée de sa longueur). Les deux identifiants n'ont voyagé que dans des réponses signées entre les deux serveurs : connaître les deux clés publiques ne suffit pas pour calculer le jeton. Le jeton ne dit pas quels serveurs il relie. (La v1, faite des seules clés, est remplacée depuis la relecture du 29 novembre.)
- **Jeton d'une invitation** : `SHA-256("protoflix-meet-invite-v1" ‖ SHA-256(secret))`, tronqué. L'invitant le connaît par l'empreinte du secret qu'il garde, l'invité par le code.
- Un serveur dont la fonction est allumée annonce toutes les 25 s les jetons de ses liens actifs et de ses invitations en cours (`register`). Ce paquet garde aussi ouverte, dans sa box, la correspondance de son port UDP. Le service répond par l'adresse qu'il voit (`seen`).
- Quand deux adresses différentes annoncent le même jeton, le service présente chacune à l'autre (`intro` : jeton et adresse), et le refait à chaque annonce tant que les deux restent là.
- Rien n'est écrit sur disque, rien n'est journalisé par jeton ; une entrée s'oublie 90 s après sa dernière annonce. Bornes : 64 jetons par adresse, une annonce par seconde et par adresse, 200 000 entrées en tout. Une annonce n'est retenue et présentée que si elle renvoie le **témoin** que `seen` a donné à son adresse : `HMAC(secret du service, période de 2 minutes, adresse)`, 16 octets, valable pour la période en cours et la précédente. Sans ce témoin, l'annonce ne reçoit que `seen` (avec le témoin) et n'est gardée nulle part. Une adresse usurpée ne reçoit jamais son témoin : le service n'envoie à personne plus que ce qui a été envoyé sous son nom, et les présentations ne vont qu'à des adresses qui ont prouvé la leur. Le serveur renvoie son annonce dès qu'il reçoit un nouveau témoin. Chaque annonce porte aussi un **nonce** de 16 octets tiré par le serveur, que `seen` renvoie : un `seen` forgé sous l'adresse du service, par quelqu'un qui n'a pas lu l'annonce, est ignoré (audit V1, 6.2, 2026-12-10). Un service d'avant n'en renvoie pas : `pfmeet` doit être mis à jour avant les serveurs.

Ce qu'il apprend malgré tout : que deux adresses IP se parlent, sans savoir qui elles sont. C'est ce que voit déjà tout opérateur sur le chemin.

### 2. Le perçage, puis QUIC sur le même port

Chaque serveur a **un** socket UDP (port choisi par le système). Sur une présentation :

1. les deux envoient à l'adresse de l'autre de courtes sondes (trois, à 0, 100 et 300 ms). Chaque box voit alors une sortie vers l'autre, et laisse passer ce qui en revient ;
2. le serveur à la plus petite clé (pour une invitation : celui qui accepte) ouvre une connexion **QUIC** vers l'autre, sur ce même socket. Le paquet `golang.org/x/net/quic` est déjà une dépendance du serveur ; il prend un socket fourni (`NewEndpoint`). Les paquets du rendez-vous commencent par un octet nul, que QUIC n'emploie jamais : un seul socket porte les deux ;
3. TLS 1.3 mutuel, sans autorité : chaque serveur présente un certificat fait de sa clé d'installation Ed25519. Celui qui ouvre vérifie que c'est la clé du lien (ou, pour une invitation, celle dont le code porte l'empreinte). Celui qui accepte vérifie que c'est la clé du lien du jeton présenté, ou accepte toute clé pour un jeton d'invitation : la poignée de main signée fait le reste, comme en direct ;
4. chaque flux QUIC porte une connexion HTTP/1.1 ordinaire, aux requêtes signées une à une, servie par le même gestionnaire que les adresses directes et la connexion inversée. Le perçage devient un **troisième chemin** (`route.via = "punched"`), essayé après la connexion inversée et les adresses directes.

La connexion reste ouverte (battement toutes les 15 s) tant que le lien sert ; elle se refait à la présentation suivante si elle tombe. Les médias passent **de serveur à serveur**, chiffrés par QUIC : jamais par le projet.

### 3. Une fonction du serveur, éteinte par défaut

« Rendez-vous protoflix.club » (`system.meet`) : comme tout appel sortant, elle ne s'allume que sur le choix d'un administrateur (ADR 0022), qui voit ce qui part et où. La page des liens la propose quand un lien ne répond par aucun chemin, et le message `peer_local_only` aussi. Les deux serveurs doivent l'allumer. Réglage : l'adresse du service (`meet.protoflix.club:7845` par défaut), pour qui veut héberger le sien.

### 4. Ce qui ne marchera pas

Le perçage échoue quand une box change de port pour chaque destination (NAT « symétrique ») des deux côtés, ce que font certains opérateurs mobiles et les CGNAT les plus stricts. La page le dit alors (`punch_failed`), et propose un VPN. Pas de relais des médias par le projet : refusé par l'ADR 0050 (coût, vie privée).

## Alternatives écartées

- **Annuaire seul** (adresses du moment, en HTTPS) : règle les IP qui changent, pas deux serveurs fermés.
- **Perçage en TCP** (ouverture simultanée) : marche rarement à travers les box.
- **Transport UDP fait maison** : fiabilité, contrôle de congestion et chiffrement à refaire ; QUIC est déjà dans les dépendances.
- **quic-go** : plus mûr, mais une dépendance de plus et lourde, quand `x/net/quic` vient de l'équipe Go et est déjà là.
- **UPnP / NAT-PMP** : écarté par l'ADR 0050.
- **Relayer par protoflix.club quand le perçage échoue** : interdit (ADR 0050).

## Conséquences

- Un service de plus sur OVH (UDP 7845, ouvert dans le pare-feu), à côté de pfclub : il ne garde rien et ne coûte presque rien (quelques dizaines d'octets par serveur toutes les 25 s).
- Le serveur garde un port UDP ouvert vers l'extérieur quand la fonction est allumée.
- `x/net/quic` est jeune : sa tenue en débit vidéo est mesurée à l'essai, et notée ici.

## Déploiement (2026-11-28)

Sur le serveur OVH du projet, avec l'accord de l'utilisateur : `meet.protoflix.club` (A, 57.128.95.107), compte système `protoflix-meet` sans shell, `/usr/local/bin/pfmeet`, unité `protoflix-meet.service` (durcie, 256 Mo et 50 % d'un cœur au plus, rien en écriture), règle ufw `allow 7845/udp`. Vérifié depuis le PC de développement : une annonce reçoit sa réponse en 20 ms. Pour retirer : `systemctl disable --now protoflix-meet`, `ufw delete allow 7845/udp`, puis l'unité, le binaire et le compte.

## Essai réel (2026-11-28)

Le Pixel 6 derrière la box de la maison (Freebox), le portable sous Docker sorti par le partage 4G d'un téléphone (réseau mobile). Le chemin local entre les deux était bloqué sur le portable (iptables), et aucune adresse de l'un ne menait à l'autre : seul le perçage pouvait les relier.

- **Rendez-vous** : allumé sur les deux, depuis la page des liens du Pixel et par l'API du portable. Le point de rendez-vous voit le portable à son adresse 4G publique, port `27752`. Le passage s'ouvre à la première présentation (le portable ouvre, sa clé étant la plus petite).
- **Portable vers Pixel** (envoi en 4G) : le Pixel lit dans son interface web un film du portable, `route.via = punched`. La session est créée en 3,7 s la première fois, le temps d'essayer les chemins morts. Les segments arrivent à 10 à 13 Mbit/s, sans image perdue, et le tampon reste loin devant (34,8 s chargées à 19,5 s de lecture). La limite est l'envoi de la 4G, pas QUIC.
- **Pixel vers portable** (envoi de la box, réception en 4G), 50 Mo au plus pour ménager le forfait : lecture directe à 40 Mbit/s, premier Mo en 1,3 s ; lecture convertie par le Pixel, premier segment en 1,56 s.
- **Changement de réseau** : le portable est repassé par la box sans prévenir (route rendue par NetworkManager). Le passage s'est fermé, puis rouvert de lui-même 36 s après le retour en 4G, sur un nouveau port.
- **Invitation acceptée par rendez-vous** : le portable invite (son code ne porte que 127.0.0.1), et le Pixel accepte dans son interface. La première fois, échec au bout de 20 s : l'opérateur mobile donne un port différent pour chaque destination, et le Pixel visait le port vu par le point de rendez-vous. Corrigé : les sondes portent le jeton, un port appris d'une sonde est celui qui marche, et l'ouvrant s'y connecte. Ensuite, lien fait en 0,59 s. Les deux tentatives ayant réussi ensemble, une seule connexion est gardée.

Aussi corrigé pendant l'essai : une connexion vers une autre adresse que celle présentée est remplacée tout de suite, au lieu d'attendre qu'elle expire. « Lien inconnu » ne défait plus un lien de moins d'une minute : le serveur qui a accepté ne l'enregistre qu'au retour de la réponse, et l'autre lui demandait sa connexion inversée avant. Enfin, le journal dit quand un passage se ferme, et pourquoi.

## Relecture de sécurité (2026-11-29)

Une session à part a relu le rendez-vous et le perçage. Le chemin percé est authentifié comme les autres : TLS mutuel aux clés épinglées, requêtes signées. Deux points sont corrigés :

- **Sondes** : une sonde ne compte que si elle vient de l'IP que le point de rendez-vous a présentée pour ce jeton (un autre port reste permis, pour une box qui change de port par destination). Un jeton ne prend que 4 adresses nouvelles par minute. Avant, une sonde dont l'adresse source était usurpée faisait envoyer à cette adresse 8 sondes et une tentative QUIC de plusieurs kilo-octets.
- **Adresses présentées** : jamais cette machine (sauf `PROTOFLIX_FEDERATION_LOOPBACK`), ni le link-local, une adresse non spécifiée ou le multicast. Une adresse privée, CGNAT ou Tailscale n'est acceptée que par un point de rendez-vous lui-même sur un réseau privé. Un point de rendez-vous qui ment ne fait donc plus sonder le réseau local du serveur.

Corrigés ensuite, le même jour :

- **Réflexion par le service** : une présentation envoyée à l'autre bout n'était comptée dans aucun budget. Avec des adresses usurpées, le service renvoyait ×1,4 à ×2,7 de ce qu'il recevait. Le témoin du §1 la ferme (essayé : moins d'un dixième des octets envoyés arrive à la victime, au lieu de ×1,4).
- **Jetons** : faits aussi des identifiants du lien (§1), et non plus des seules clés publiques, qu'un serveur joignable donne à qui le lui demande.
- **Invitation** : une seule connexion par jeton d'invitation, d'une seule clé, tant qu'elle est ouverte. Avant, n'importe quelle clé venue de l'IP présentée était adoptée, chaque fois avec 16 Mio de tampon.

**Mise à jour** : ces changements touchent le protocole. Un serveur d'avant ne retrouve plus les jetons d'un serveur d'après (v2). Un service d'après ne présente plus un serveur d'avant, qui ne renvoie pas le témoin. Il faut donc mettre à jour les serveurs, puis `pfmeet` sur OVH (celui d'avant n'envoie pas de témoin, et un serveur d'après continue de marcher avec lui). Reste à noter : les identifiants de lien ne sont pas des secrets de conception. Ils passent dans l'en-tête `Protoflix-Link` (en clair sur un chemin HTTP simple) et dans les journaux des deux serveurs.

## Liens v2 (2026-12-10)

- **Jetons tournants** (audit V1, 6.2) :
  - jeton d'un lien : `HMAC(graine du lien, "protoflix-meet-link-v3" ‖ heure)`. La graine vient du secret de l'invitation, qui ne voyage jamais, et des clés X25519 échangées à la poignée de main (ADR 0050, liens v2) : le code seul ne la donne pas. Un lien fait avant n'a pas de graine : son jeton reste fait des clés et des identifiants, avec l'heure en plus ;
  - jeton d'une invitation : `HMAC(SHA-256(secret), "protoflix-meet-invite-v2" ‖ heure)`. L'empreinte de clé et l'identifiant d'invitation ne suffisent plus ;
  - un serveur annonce le jeton de l'heure et celui de l'heure d'avant : deux horloges décalées de quelques minutes se retrouvent. Ces deux jetons partent dans la même annonce, donc le point de rendez-vous peut enchaîner les heures d'un lien, tant qu'il le suit sans interruption. Un observateur qui n'a vu qu'un moment ne peut pas relier ce lien à celui d'un autre jour (relecture de sécurité, B2) ;
  - un serveur d'avant ne trouve plus un serveur d'après par le rendez-vous. Le propriétaire a accepté cette rupture.
- **IPv6** :
  - le serveur n'a plus qu'un socket UDP, pour l'IPv4 et l'IPv6. Il s'annonce au point de rendez-vous par ses deux familles, chacune avec son témoin ;
  - le service garde deux bouts par jeton **et par famille**, et ne présente un bout qu'à l'autre bout de la même famille. Un serveur n'est jamais présenté à lui-même ;
  - en IPv6, il n'y a pas de port de box à deviner : seul le pare-feu doit laisser passer, et les sondes le lui demandent ;
  - `GET /federation/meet` donne `seen_ipv6`. Pour `pfmeet`, qui écoute déjà sur `udp` (les deux familles), il suffit d'un enregistrement AAAA pour `meet.protoflix.club` ;
  - test : `TestFamiliesApart`.
- `RequireAddressValidation` (validation d'adresse de QUIC) n'est pas activé : il est à essayer d'abord sur de vraies box.
- **Chemin mort vu plus tôt** (2026-12-10) : un signal toutes les 5 s, et un chemin silencieux est abandonné après 20 s au lieu de 2 min. Essai entre le portable et Zetta, tout l'UDP coupé entre eux : chemin déclaré fermé en 23,9 s. Le tour suivant du rendez-vous en ouvre un autre.
- **Essai réel (2026-12-10)**, entre deux serveurs d'essai de la maison derrière la même box Free : le portable Ubuntu (dans Docker, réseau de l'hôte) et Zetta (Debian 13, i5-2450M). Les deux utilisaient `pfmeet` sur OVH, mis à jour le même jour, avec un enregistrement AAAA pour `meet.protoflix.club`.
  - Lien fait par HTTPS direct épinglé (ADR 0050), en 1,99 s. Synchro en 0,6 s, et lecture d'un remux de 60 s : 6 segments de 5 Mo, chacun en 0,2 à 2 s.
  - Rendez-vous allumé des deux côtés : chacun est vu en IPv4 et en IPv6 (`seen`, `seen_ipv6`). 6 s plus tard, le portable, qui avait invité, ouvre un chemin QUIC en IPv6 vers Zetta.
  - TCP coupé entre les deux machines, dans les deux sens (nft sur Zetta), seul l'UDP restant ouvert : le lien passe à `via: punched` des deux côtés. Une lecture par ce chemin donne le premier segment en 783 ms, puis 6 segments de 5 Mo en 0,34 à 0,49 s chacun (environ 115 Mb/s, réseau local).
  - Passage de 16 h (heure locale) : à 16:02, la synchro passe encore par le chemin percé. Le jeton de l'heure d'avant fait la jonction.
  - Vu en passant :
    - Zetta retente toutes les 25 s un chemin en IPv4 par l'adresse publique de la box commune. Il échoue (pas de retour en épingle en UDP, ou bien l'autre côté le refuse parce qu'il est déjà relié), et chaque tentative écrit « no way through the boxes » dans le journal, alors que le chemin en IPv6 est ouvert. À corriger : ne plus percer en IPv4 quand un chemin est déjà ouvert pour ce lien.
    - Deux synchros lancées juste au moment de la coupure sont restées bloquées plusieurs minutes (requête sans délai, côté client de l'essai). À regarder : un délai pour la synchro quand la route tombe en cours.
  - Le même jour, entre deux box différentes (Free et Orange, l'autre foyer) : chemin percé en IPv6, puis en IPv4 une fois l'IPv6 coupé, et une invitation acceptée par le seul rendez-vous. Deux défauts y ont été trouvés et corrigés : le chemin qui sautait d'une famille à l'autre toutes les 25 s, et la seconde invitation entre deux serveurs déjà reliés. Mesures : docs/design/federation/README.md, §12.
