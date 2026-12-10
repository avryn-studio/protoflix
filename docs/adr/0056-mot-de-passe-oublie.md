# ADR 0056 — Mot de passe oublié : un code à usage unique, de l'administrateur ou du serveur lui-même

- Statut : accepté (2026-11-29). Demandé par la relecture V1 (« ProtoFlix frontend design »), qui en faisait un blocage de la V1.
- Complète : ADR 0009 (comptes et sessions)

## Contexte

Un serveur neuf n'avait aucun moyen de rentrer après un mot de passe oublié : `PATCH /accounts/{id}` ne change que le rôle et l'état, les liens de connexion (`/me/sign-in-links`) ne servent qu'à son propre compte, et la commande `protoflix` n'avait rien pour les comptes. Un administrateur qui oubliait le sien perdait l'administration, sauf à modifier la base à la main.

ProtoFlix n'envoie pas d'e-mail : un serveur à la maison n'a pas de serveur de courrier, et l'adresse d'un compte n'est jamais vérifiée.

## Décision

**Un code à usage unique tient lieu d'e-mail de récupération. Deux façons de l'obtenir, une seule de s'en servir.**

- **Un membre** le demande à son administrateur. Dans Administration › Utilisateurs, sur le compte, « Créer un code » appelle `POST /api/v1/accounts/{id}/password-resets` : le code, la page qui l'ouvre (`/mot-de-passe#CODE`) et son expiration, **24 h**. L'administrateur le transmet comme il veut ; la page prépare un message à copier. Gardé en base (son empreinte SHA-256, table `password_resets`, migration 00067) : un redémarrage du serveur ne l'annule plus (V2, 2026-12-10 ; il était d'abord gardé en mémoire, et une mise à jour perdait un code déjà transmis). Un nouveau code remplace le précédent du compte. Un compte désactivé n'en reçoit pas. Chaque code donné est inscrit au journal d'audit. **Un administrateur** en donne aussi à un autre administrateur qui a oublié le sien ; seul le compte du propriétaire, celui qui a créé le serveur, n'en reçoit que du propriétaire (sinon, la commande sur la machine). Décidé par le propriétaire le 2026-12-10 : jusque-là, seul le propriétaire en donnait à un administrateur (audit V1, 1.1). Les autres changements du compte d'un autre administrateur restent au propriétaire.
- **L'administrateur** qui a oublié le sien lance, sur la machine du serveur, `protoflix account reset-password <email>` (`sudo`, ou `docker compose exec server …`). Pouvoir écrire dans le dossier de données prouve l'accès à la machine, comme le code d'installation. La commande écrit dans `DATA_DIR/password-reset` l'adresse, l'empreinte SHA-256 du code et son expiration, **30 min**, puis affiche le code et les liens (adresse publique, adresses du réseau de la maison). Dans un conteneur, ses propres adresses ne sont pas celles de la machine : elle ne donne que l'adresse publique, si elle est réglée, et renvoie sinon à la page de connexion de la machine (V2, vu sous Docker le 2026-12-10). Le serveur peut rester allumé : il lit le fichier quand le code arrive. La commande n'ouvre pas la base : root ouvrant une base SQLite en WAL pourrait y laisser des fichiers à lui. L'adresse est donc vérifiée par le serveur, au moment du code, et une adresse inconnue est dite sur la page. Sans `PROTOFLIX_DATA_DIR` dans son environnement, la commande lit `/etc/protoflix/protoflix.env`, les réglages du service.
- **Le code** : 12 caractères de l'alphabet du code d'installation (`K7QM-2XPA-9RTV`, environ 59 bits), à lire au téléphone ou à recopier d'un terminal ; tirets, espaces et casse ignorés. Seule son empreinte est gardée. Dans un lien, il suit `#` : le navigateur ne l'envoie jamais, aucun journal ne le garde, et la page l'ôte de l'adresse.
- **S'en servir** : `POST /api/v1/auth/password-resets/lookup` nomme le compte (la page affiche « Nouveau mot de passe pour … »), puis `…/redeem` reçoit le nouveau mot de passe. Il suit les règles d'un changement de mot de passe ; un mot de passe refusé laisse le code valable. Le code sert alors, une fois : **toutes les sessions du compte se ferment, ses codes rapides s'effacent**, et une session s'ouvre sur l'appareil qui l'a utilisé. Un compte sans accès à distance ne s'en sert que depuis la maison.
- **Contre les essais** : un code inconnu, utilisé ou expiré donne la même réponse (410 `password_reset_invalid`) et compte contre l'adresse, comme un mauvais mot de passe.
- **La page de connexion** propose « Mot de passe oublié ? » : elle envoie les membres vers leur administrateur et l'administrateur vers la commande, puis demande le code.

## Conséquences

- Un administrateur peut prendre n'importe quel compte sauf celui du propriétaire, en donnant un code puis en s'en servant lui-même. Il le pouvait déjà en pratique (il règle les droits, et a la machine) ; le journal d'audit le garde.
- Qui a la machine a les comptes : la commande accepte toute adresse, celle du propriétaire comprise. C'est déjà vrai de la base et du code d'installation.
- Aucun e-mail, aucune dépendance. Un serveur qui en enverrait un jour pourrait envoyer le même code.
- Un seul code de la commande à la fois : une nouvelle commande remplace le précédent.
