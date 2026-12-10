# Confidentialité du site de ProtoFlix

Cette page dit ce que le site de ProtoFlix (ses pages, sa documentation, son journal des changements, Mon compte et l'espace de gestion) apprend de vous. Un serveur ProtoFlix installé chez vous a ses propres règles, décrites dans la documentation : [Secrets et vie privée](/docs/?p=vie-privee).

## Ce que le site ne fait pas

- Il ne dépose **aucun cookie**, sauf si vous vous connectez à Mon compte (voir plus bas).
- Il n'embarque **aucun outil de publicité**. Ce qu'il mesure (voir ci-dessous) n'est ni vendu, ni transmis, ni croisé avec autre chose.
- Les démonstrations (le plan de lecture, la bibliothèque, le guide des programmes, Essayer) tournent **dans votre navigateur**, sur des données inventées : ce que vous y saisissez n'est pas envoyé.

## La mesure d'audience

Le site mesure sa fréquentation avec **Puppis** ([puppis.app](https://puppis.app)), un outil de mesure d'audience fait par le développeur de ProtoFlix et hébergé en France, sur le même serveur OVH que le site. Elle sert à savoir quelles pages sont lues, comment on y arrive (un moteur de recherche, un lien sur un autre site) et ce qui ne marche pas, pour améliorer le site. À rien d'autre.

- **Un script**, chargé depuis puppis.app sur toutes les pages, sauf Mon compte et l'espace de gestion. C'est la seule chose que le site charge depuis un autre domaine.
- **Ce qu'il mesure** : les pages vues et leur provenance, le temps de lecture et le défilement, les clics sur les liens et les boutons, la vitesse de chargement et les erreurs de la page, le type d'appareil, le système, le navigateur, la taille de l'écran et la langue.
- **Ce qu'il ne mesure pas** : le contenu de ce que vous tapez, les mouvements de la souris, ni aucune empreinte de votre appareil.
- **Un identifiant anonyme**, gardé dans le stockage local de votre navigateur (`localStorage`) avec sa date de création et le nombre de vos visites, pour compter une seule fois le visiteur qui revient, et un second pour la visite en cours (`sessionStorage`). Ce ne sont pas des cookies : ils ne partent avec aucune requête et ne valent que pour ce site. Le premier expire au bout de 13 mois, sans jamais être prolongé.
- **Votre adresse IP** n'est jamais enregistrée par Puppis.
- **Si votre navigateur envoie « Do Not Track » ou « Global Privacy Control »**, rien n'est mesuré. Un bloqueur qui bloque puppis.app empêche aussi toute mesure, et le site marche pareil.
- **Durée de conservation** : 13 mois, puis effacement.

Cette mesure s'en tient à ce que la CNIL dispense de consentement : elle ne sert qu'aux statistiques de ce site, ses résultats restent agrégés et son identifiant ne dure pas plus de 13 mois. C'est pourquoi le site n'affiche pas de bandeau.

## Ce que voit l'hébergement

Comme pour tout site, le serveur qui vous répond reçoit l'adresse IP de votre connexion et la page demandée.

| | |
|---|---|
| Hébergeur du site | OVH SAS, 2 rue Kellermann, 59100 Roubaix, France |
| Journal des requêtes | gardé 7 jours sur le serveur, puis effacé : la page demandée, sa provenance, le navigateur, la réponse et l'adresse IP. Mon compte, l'espace de gestion et le service des comptes (`/api/`) n'y figurent pas. |
| Ce qu'en reçoit Puppis | chaque ligne de ce journal, pour voir ce que le script ne voit pas : les robots des moteurs de recherche et des IA (qui n'exécutent pas de script) et les pages introuvables. Puppis n'en garde pas l'adresse IP. |

## Les téléchargements et les vérifications de mise à jour

L'équipe compte combien de fois ProtoFlix est téléchargé, et combien de serveurs cherchent une mise à jour. Ce compte porte sur les paquets `.deb`, les archives et l'image Docker, servis par `updates.protoflix.club`, et sur les applications Android de la page Télécharger.

- **Ce qui est gardé** : un compte par jour, par fichier, par version et par architecture ; aucune adresse IP ni identifiant n'est conservé. S'y ajoute un compte par grande famille de logiciel qui télécharge (« navigateur sous Windows », « Docker sous macOS », « wget »…), jamais l'agent complet. Pour l'image Docker, une première installation est comptée à part : une machine qui avait déjà une version ne redemande pas les parties de l'image que les versions partagent, et c'est seulement à cela qu'une mise à jour se reconnaît, sans reconnaître la machine. Pour un serveur ProtoFlix qui cherche une mise à jour (une fois par jour, si son administrateur les a activées), seule sa version est comptée.
- **Comment** : le serveur web retire l'adresse IP, le port et les en-têtes de chaque demande, à part le nom du logiciel qui télécharge (son agent), avant de l'écrire dans un journal à part. Ce journal tient en deux petits fichiers qui se remplacent en quelques jours. Le service du site le lit chaque minute, ajoute un au compte du jour et ne garde rien d'autre de la demande.
- **Ce qu'on ne peut pas en tirer** : qui a téléchargé, d'où, à quelle heure, ni combien de fois une même personne ou un même serveur. Les comptes ne sont reliés à personne : il n'y a rien à exporter ni à effacer pour une personne en particulier.
- **Qui les voit** : les membres de l'équipe de ProtoFlix qui en ont la permission. Les comptes ne sont ni vendus ni transmis.

## Mon compte et l'espace de gestion

Les comptes du site sont, pour l'instant, réservés à l'équipe de ProtoFlix : les inscriptions ouvriront après la relecture de leurs conditions.

- **Un seul cookie**, et seulement une fois connecté : celui de votre session (`__Host-pf_session`). Il est nécessaire au fonctionnement du compte, ne sert à rien d'autre, et disparaît à la déconnexion ou au bout de 30 jours (12 heures pour un compte de l'équipe).
- **Ce que garde le service des comptes** : votre adresse électronique, votre nom affiché, l'empreinte de votre mot de passe, le secret de votre double authentification (chiffré), vos suivis, vos avis, vos signalements et, si vous êtes auteur, vos modules envoyés et vos échanges avec le relecteur.
- **Votre adresse IP** n'est gardée qu'en mémoire, un jour au plus, pour limiter les abus (trop de tentatives de connexion, par exemple).
- La démonstration de l'espace de gestion se souvient d'elle-même dans l'onglet seulement (`sessionStorage`), jusqu'à sa fermeture.

Les conditions d'utilisation des comptes et leur politique de confidentialité complète seront publiées avant l'ouverture des inscriptions.

## Les rapports d'erreur des serveurs ProtoFlix

> **Projet à relire avant publication** (ADR 0053) : ce paragraphe n'est pas encore sur le site. La réception tourne depuis le 2026-11-28, mais aucun serveur n'envoie tant que ce texte n'est pas validé et publié.

Un serveur ProtoFlix peut envoyer à l'équipe un rapport sur une erreur qu'il a rencontrée, **seulement si son administrateur l'a accepté** : à chaque erreur, ou une fois pour toutes en choisissant l'envoi automatique. L'administrateur voit le rapport avant qu'il parte.

- **Ce que contient un rapport** : la version de ProtoFlix, le système (Linux, Windows…) et le processeur, le moteur vidéo et son accélération matérielle, l'endroit du code où l'erreur s'est produite, la sorte d'erreur, les options de FFmpeg et ses messages débarrassés de tout nom, le nombre de fois et les jours où elle est arrivée.
- **Ce qu'il ne contient jamais** : aucun titre, aucun nom de fichier ni de dossier, aucune adresse électronique, aucune adresse IP, aucun nom de machine, aucun identifiant de compte, de session ou d'installation. Le service des comptes refuse tout rapport qui en contiendrait.
- **L'adresse IP du serveur qui envoie** est reçue, comme pour toute connexion. Elle sert, en mémoire seulement et un jour au plus, à limiter les envois abusifs. Elle n'est **ni écrite ni journalisée**.
- **Durée de conservation** : 90 jours après le dernier rapport sur la même erreur. Un rapport ne peut pas être relié à un serveur ni à une personne : il n'y a donc rien à exporter ni à effacer pour une personne en particulier.
- **Qui les lit** : les membres de l'équipe de ProtoFlix qui en ont la permission, pour corriger les erreurs. Les rapports ne sont ni vendus ni transmis.

## Vos questions

Pour toute question sur vos données : hello@avryn.studio.
