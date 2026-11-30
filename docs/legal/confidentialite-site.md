# Confidentialité du site de ProtoFlix

Cette page dit ce que le site de ProtoFlix (ses pages, sa documentation, son journal des changements, Mon compte et l'espace de gestion) apprend de vous. Un serveur ProtoFlix installé chez vous a ses propres règles, décrites dans la documentation : [Secrets et vie privée](/docs/?p=vie-privee).

## Ce que le site ne fait pas

- Il ne dépose **aucun cookie** et ne garde rien dans votre navigateur, sauf si vous vous connectez à Mon compte (voir plus bas).
- Il ne mesure pas l'audience et n'embarque **aucun outil de statistiques ni de publicité**.
- Il ne charge **rien chez un tiers** : polices, images et scripts viennent du site lui-même. Votre navigateur ne contacte donc aucun autre service en le lisant.
- Les démonstrations (le plan de lecture, la bibliothèque, le guide des programmes) tournent **dans votre navigateur**, sur des données inventées. Rien n'est envoyé.

## Ce que voit l'hébergement

Comme pour tout site, le serveur qui vous répond reçoit l'adresse IP de votre connexion et la page demandée.

| | |
|---|---|
| Hébergeur du site | OVH SAS, 2 rue Kellermann, 59100 Roubaix, France |
| Journal des requêtes | aucun : le serveur web du site ne garde pas de journal des requêtes |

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

Pour toute question sur vos données : contact@protoflix.club.
