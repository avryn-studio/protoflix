# ADR 0059 — Chaque compte lie son propre compte YouTube

- Statut : accepté (2026-11-30). Demandé par le propriétaire : « le compte premium en principal pour profiter du premium, mais la possibilité de lier un compte perso YouTube à chaque compte ProtoFlix, afin d'avoir les recommandations personnalisées par compte. »
- Complète : ADR 0049 (module YouTube Music), ADR 0051 (YouTube Music dans la musique), ADR 0030 (pseudonymes des modules)

## Contexte

Le module YouTube Music a un seul compte YouTube, connecté par un administrateur avec un code, comme sur une TV. Ce compte fait deux choses :

- **il récupère le son**, en Opus à 256 kb/s et sans attente s'il a Premium ;
- **il fournit les goûts** : son historique, ses titres aimés et ses playlists dessinent l'accueil YouTube de la musique, et ouvrent ses playlists privées.

Jusqu'à la version 1.0.8, tous les administrateurs voyaient les goûts de ce compte, son historique compris. Les autres comptes qui téléchargent n'avaient que des suggestions tirées de ce qu'ils écoutent sur le serveur. Or chacun écoute autre chose, et la musique est ce qui a le plus besoin d'être personnel.

Le lecteur de musique du serveur est déjà propre à chaque compte (ADR 0057). Cela couvre :

- la file, une par appareil ;
- « J'aime » et « Pas ce titre » ;
- l'historique, qui donne les goûts et la radio ;
- les albums écoutés récemment et les playlists.

Seule la bibliothèque est partagée. Le présent ADR ne la change pas.

## Décision

**Le compte du module reste le compte principal : il récupère le son pour tout le monde. Chaque compte du serveur peut lier en plus son propre compte YouTube, qui ne sert qu'à ses goûts.**

- **Où lier son compte.** Un compte autorisé à utiliser YouTube Music (un administrateur, ou un adulte qui peut télécharger, jamais un enfant) le lie depuis la partie YouTube de la musique : « Lier mon compte YouTube ». C'est possible sur les trois clients :
  - **le site** : une fenêtre affiche le code à saisir ;
  - **le téléphone** (0.3.9) : la même fenêtre, avec un bouton « Ouvrir la page de Google » qui ouvre google.com/device dans le navigateur du téléphone, pendant que le code reste affiché dans l'appli ;
  - **la TV** (0.2.15) : un écran affiche le code en grand et un QR code vers google.com/device, à scanner avec un téléphone. C'est le geste habituel d'une connexion par code.

  Chaque client relit l'état toutes les 3 s pendant que le code attend. Une fois le compte lié, il redessine les suggestions, et le même bouton propose alors de délier le compte.
  - La liaison passe par un code, comme celle du compte du module : `POST /api/v1/music/youtube/link`, puis `GET` pour suivre, et `DELETE` pour délier.
  - C'est le serveur qui vérifie qui y a droit. Ce n'est pas une surface de module, que le serveur montre à un public sans connaître le rôle du compte.
- **À quoi sert le compte lié.** Il ne sert qu'aux appels de lecture qui concernent son propriétaire : l'accueil, ses playlists (y compris dans un téléchargement qu'il lance) et le marquage de « ses » playlists. Jamais au son : le module demande toujours le flux audio avec son propre compte (`Client.api`, point d'appel `player`). Rien n'est écrit sur le compte YouTube.
- **Comment le module distingue les comptes.**
  - Le serveur nomme chaque compte au module par le pseudonyme propre à ce module (`subject.Of`, ADR 0030), jamais par l'identifiant du compte. Ce pseudonyme est `viewer` dans les appels `ytmusic.home`, `ytmusic.page`, `ytmusic.add` et `ytmusic.link`.
  - Le module range chaque liaison dans `viewers/<pseudonyme>.sealed`, scellée par le serveur comme la sienne (`secret.seal`, depuis la 1.0.8).
  - Le compte à utiliser voyage avec chaque appel YouTube, dans son contexte (`as`, `whoOf`). Il n'y a aucun état global : la liste des playlists d'un compte est gardée sous la clé de ce compte.
- **Quel compte sert pour qui** (`engine.whose`) :
  1. le compte lié de la personne, s'il existe ;
  2. sinon, le compte du module, pour l'administrateur à qui il appartient ;
  3. sinon, aucun compte.

  Le module retient ce propriétaire (`owner`, avec la connexion scellée) :
  - c'est l'administrateur qui a saisi le code ;
  - pour un compte connecté avant la 1.0.9, c'est le premier administrateur qui ouvre la musique ;
  - un autre administrateur peut le reprendre depuis la page du module : « Ce compte est le mien ».
- **Un téléchargement de playlist** est fait avec le compte de celui qui le lance. Deux comptes qui téléchargent leurs « Titres aimés » obtiennent donc deux téléchargements distincts : la référence du téléchargement dépend du compte. Un invité ne rejoint jamais le téléchargement d'une playlist privée d'un autre.
- **Quand le compte ou la liaison disparaît.**
  - « Délier » efface la liaison sur le serveur.
  - La suppression d'un compte du serveur l'efface aussi (`subject.forget`), avec ses accueils gardés en mémoire.
  - Si le propriétaire du compte du module disparaît, ses suggestions ne vont plus à personne jusqu'à ce qu'un administrateur le reprenne.
  - Pour retirer aussi l'accès du côté de Google : myaccount.google.com/permissions, comme pour le compte du module.
- **Avec un serveur antérieur**, qui ne nomme personne, le module garde l'ancienne règle : le compte du module sert à tous les administrateurs. Un module antérieur répond `ytmusic_too_old` (501) à la liaison, et le site n'affiche alors que l'ancien lien vers la page du module.

## Conséquences

- Les suggestions YouTube de chaque compte suivent son propre YouTube. Un administrateur ne voit plus l'historique du compte d'un autre.
- Un seul abonnement Premium suffit pour le son de tous. Un compte gratuit lié suffit pour les goûts.
- Chaque compte lié s'expose aux conditions de YouTube, qui interdisent ce que fait le module (ADR 0049). Le site le dit avant la liaison.
- Le module garde au plus `homeKept` (64) accueils en mémoire, une liaison par compte du serveur sur disque, et un renouvellement de jeton par compte et par heure, au plus, quand il sert.
- Les clients antérieurs au téléphone 0.3.9 et à la TV 0.2.15 ne proposent pas la liaison. Un compte lié ailleurs y retrouve quand même ses suggestions, puisque c'est le serveur qui les fait.
