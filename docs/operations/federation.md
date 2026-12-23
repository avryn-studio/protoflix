# Lier deux serveurs

Deux ProtoFlix peuvent se lier pour partager des films et des séries : chez un ami, dans la famille, entre deux maisons. Rien n'est partagé tant que vous ne le choisissez pas, et chaque serveur garde la main sur ce qu'il donne. Les choix et leurs raisons sont dans l'ADR 0050 ; ce guide dit comment faire.

## Ce qu'il faut

- Deux serveurs ProtoFlix récents (tous deux avec les liens entre serveurs).
- Un compte administrateur : les liens se créent et se règlent dans la gestion du serveur, page **Serveur**, **Liens entre serveurs** (`/admin/serveur/liens`). Un compte adulte autorisé (section « Les liens d'autres comptes ») garde les siens en service et choisit, depuis la page d'un titre, ce qu'il y partage.
- **L'un des deux serveurs joignable par l'autre.** Un seul suffit : voir « Qui invite, qui accepte ».
- Des horloges à l'heure (à 5 minutes près). Sur Linux, la synchronisation NTP du système suffit.

## Se lier

1. Sur le serveur qui invite : **Gestion du serveur**, **Serveur**, **Liens entre serveurs**, **Inviter un serveur**. Donnez un nom (« Chez Bruno »), puis **Créer le code**.
2. Copiez **le message** proposé et envoyez-le comme vous voulez (messagerie, courriel). Le code sert une fois, pendant 7 jours. Il ne donne accès à rien : il permet seulement de créer le lien.
3. Sur l'autre serveur : **Liens entre serveurs**, **Accepter une invitation**, collez le message entier, **Se lier**.
4. Les deux serveurs affichent maintenant le lien, avec l'empreinte de l'autre. Vous pouvez la comparer de vive voix si vous voulez être sûrs.

Le lien naît vide : personne ne voit rien de l'autre.

## Qui invite, qui accepte

C'est le point qui compte le plus.

- **Si l'un des deux serveurs n'est pas joignable de l'extérieur** (box sans port ouvert, pas d'adresse publique) : **c'est lui qui accepte l'invitation**. Il contacte l'autre, puis garde lui-même une connexion ouverte vers lui. L'autre passe par cette connexion, et le lien marche dans les deux sens, sans rien ouvrir sur la box.
- **Si les deux sont joignables** : peu importe.
- **Si aucun des deux n'est joignable** (deux box sans port ouvert, ou deux serveurs sous Docker) : allumez **Rendez-vous protoflix.club** sur les deux serveurs, en bas de la page **Liens entre serveurs** (administrateurs). Les deux serveurs s'y retrouvent par des jetons anonymes, qui ne disent ni qui ils sont ni à qui ils sont liés, puis se connectent directement à travers leurs box, en QUIC chiffré. Les vidéos ne passent jamais par protoflix.club. Une invitation s'accepte aussi ainsi. Cela échoue seulement quand les deux box changent de port pour chaque destination (certains opérateurs mobiles) : il faut alors un VPN commun (Tailscale, WireGuard, ZeroTier), ou une adresse publique pour l'un des deux.

La page **Inviter un serveur** dit ce que votre serveur sait de son accès : joignable depuis Internet, seulement par votre VPN, ou seulement chez vous. Quand il ne l'est que chez vous, elle conseille d'inverser les rôles.

## Adresses, VPN et Docker

- Une invitation porte l'adresse publique réglée dans le module **Accueil des proches**, les adresses VPN du serveur (Tailscale, WireGuard…) et l'adresse par laquelle vous ouvrez ProtoFlix.
- Hors de votre réseau et de votre VPN, l'autre serveur doit être joint en **HTTPS**. Sur le réseau de la maison ou par un VPN, le HTTP simple est accepté.
- **HTTPS sans nom de domaine** (liens v2, depuis la 1.2) : avec `PROTOFLIX_FEDERATION_TLS_ADDR=:8443`, le serveur ouvre un second port, réservé aux serveurs liés, dont le certificat est fait de sa clé d'installation. L'autre serveur vérifie lui-même cette clé (celle dont le code porte l'empreinte, puis celle du lien) : ni autorité, ni domaine, ni mandataire. L'invitation porte alors `https://` et les adresses IPv6 publiques de la machine (pas les temporaires, qui changent chaque jour). Il suffit que la box laisse entrer ce port, en IPv6 ou par une redirection en IPv4. Dans ce dernier cas, donnez l'adresse vue d'Internet par `PROTOFLIX_FEDERATION_TLS_PUBLIC=nom-ou-ip:8443`. Un navigateur ne sait pas ouvrir ce port : il ne sert qu'aux serveurs.
- **Sous Docker**, le conteneur ne connaît pas les adresses de la machine qui le fait tourner. Dans **Inviter un serveur**, choisissez **Ajouter une adresse (VPN, Docker…)** et donnez l'adresse de la machine, sur le réseau local ou le VPN, avec le port publié (par exemple `192.168.1.20:8097` ou `100.101.102.103:8097`). Sans elle, le code ne marche pour personne. Plus simple encore : faites-vous inviter, et acceptez depuis le serveur sous Docker. La page la retient pour les fois suivantes. Avec `network_mode: host`, ou Tailscale dans un conteneur voisin, ProtoFlix trouve l'adresse tout seul.
- Derrière **nginx**, la connexion inversée demande le passage des mises à niveau HTTP, comme pour un WebSocket : voir le bloc `location /api/v1/federation/peer/tunnel` dans le [guide d'installation](deployment.md). Caddy et Traefik n'ont besoin de rien.
- Une adresse de lien ne peut pas être cette machine elle-même (`localhost`) ni une adresse réservée. Pour essayer deux serveurs sur un même ordinateur, démarrez-les avec `PROTOFLIX_FEDERATION_LOOPBACK=true`.

## Partager

Sur la carte du lien, **Ce que je partage** :

- Pour chaque bibliothèque, ou pour un titre précis : **Rien**, **Voir** (les fiches), **Lire** (les regarder), **Copier** (en faire une copie chez l'autre). Un titre réglé à part l'emporte sur sa bibliothèque.
- Vous ne partagez que ce que votre compte voit, et seulement tant qu'il le voit. Ce qu'on vous partage ne se repartage jamais.
- Une copie reste chez l'autre, même si vous arrêtez de partager ensuite.

**Limites** du lien :

- **Lectures simultanées** (2 par défaut), copies comprises.
- **Débit** : ce que l'autre serveur peut tirer de votre connexion. Un film plus lourd que sa part est converti chez vous pour tenir dessous, si la conversion est permise.
- **Autoriser la conversion** : sinon, seuls les appareils qui lisent le fichier tel quel peuvent regarder.

**Suspendre** coupe tout tout de suite, lectures et copies en cours comprises, sans rien oublier. **Défaire le lien** l'oublie des deux côtés. Retirer un partage coupe aussi ce qui était en cours.

## Recevoir

- Les titres partagés arrivent dans votre catalogue : une rangée « Partagé par … » par lien sur l'accueil, la recherche, les filtres (« Origine des titres »). Une pastille sur l'affiche dit qui partage.
- Un film que vous avez déjà, ou que deux serveurs vous partagent, ne s'affiche qu'une fois : le vôtre d'abord. Sa page dit où d'autre il se trouve.
- Au départ, seul le compte qui a accepté l'invitation voit ce que le lien apporte. Sur la carte du lien, il peut l'ouvrir à d'autres comptes du serveur, chacun dans ses droits (limite d'âge, accès à distance).
- **Copier** (si permis) : depuis la page du titre, vers une de vos bibliothèques. Pour une série : toute la série, une saison, ou un seul épisode. Les copies se suivent dans **Téléchargements** et sur la page des liens.
- **Garder sur le téléphone** un titre reçu : seulement si sa copie est permise. Il est alors gardé tel quel.

## Quand ça ne marche pas

La carte du lien dit par où votre serveur a joint l'autre la dernière fois, et depuis quand il ne répond plus.

| Message | Que faire |
|---|---|
| L'autre serveur ne répond pas | Il est éteint, ou son adresse a changé. S'il n'est pas joignable de l'extérieur, inversez : invitez-le, et faites-lui accepter. |
| Joignable seulement chez lui | Même chose : inversez les rôles. Si votre serveur n'est pas joignable non plus, allumez **Rendez-vous protoflix.club** des deux côtés, ou passez par un VPN commun. |
| Aucune adresse ne répond, rendez-vous éteint | Allumez **Rendez-vous protoflix.club** sur ce serveur et sur l'autre, puis réessayez. |
| Trouvés par protoflix.club, mais pas de connexion | Les deux box changent de port pour chaque destination : passez par un VPN commun. |
| Les horloges diffèrent de plus de 5 minutes | Remettez à l'heure le serveur en retard (NTP). |
| Hors de votre réseau, HTTPS est exigé | Donnez une adresse en `https://` (un proxy avec un certificat), ou passez par un VPN. |
| Ce code a expiré, a été retiré ou a déjà servi | Demandez un nouveau code. |
| Lectures et copies en même temps atteintes | Attendez la fin d'une lecture ou d'une copie, ou demandez une limite plus haute. |
| Pas assez de place pour la copie | Libérez de la place sur le disque de la bibliothèque (2 Go doivent rester libres). |
| L'autre serveur ne connaît plus ce lien | Il l'a défait : il faut une nouvelle invitation. |

## Grandes bibliothèques

Le catalogue partagé passe par pages, et une relecture n'écrit que ce qui a changé. Pour 10 000 films et 3 000 épisodes, la première lecture prend environ 12 secondes sur un PC de bureau, et les suivantes moins d'une seconde. Les chiffres et leurs conditions sont dans `docs/design/federation/README.md`.

## Changer la clé du serveur

La clé d'installation (`push-install.key`, dans le dossier de données) est l'identité du serveur : les serveurs liés, la TV et le téléphone l'épinglent. Pour la changer par précaution, par exemple après qu'une copie du dossier de données a circulé :

1. arrêter le serveur ;
2. lancer `protoflix key rotate` (sous Docker : `docker compose stop server`, puis `docker compose run --rm server key rotate`) ;
3. redémarrer.

L'ancienne clé signe la nouvelle. Les serveurs liés à jour la suivent dans la minute qui suit le redémarrage, et la TV et le téléphone à jour la suivent à leur prochaine connexion, sans déconnexion. Le relais des notifications suit aussi. Les invitations pas encore utilisées sont retirées : il faut en refaire. L'ancienne clé est gardée dans `push-install.key.retired-<date>` (sauf `-forget-old`) : on l'efface une fois que tout marche.

Si la clé a été volée, la rotation ne suffit pas, car le voleur peut signer une fausse succession. Il faut alors une nouvelle installation, et refaire les liens et les appareils à la main (ADR 0066).
