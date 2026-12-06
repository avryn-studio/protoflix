# Mettre en place la TV en direct

Ce guide est celui de l'administrateur : brancher une source de chaînes (une Freebox en multiposte, des listes IPTV au format M3U), régler le guide des programmes, ouvrir la TV aux comptes. ProtoFlix rediffuse ces chaînes à vos comptes, chez vous comme à distance. Ce que voit ensuite la personne devant l'écran est décrit dans [Pendant la lecture](watching.md#la-tv-en-direct).

## Ce qu'il faut

- Un compte administrateur.
- Le moteur média (FFmpeg) installé sur le serveur. Sans lui, les chaînes et le guide s'affichent, mais aucune ne peut être regardée. Voir [Régler le serveur](server-settings.md).
- Pour la Freebox : le serveur branché sur le réseau de la box. Les chaînes du multiposte ne sont accessibles que depuis ce réseau.
- Pour l'IPTV : l'adresse d'une liste M3U que vous avez le droit d'utiliser.

## Activer les modules

La TV en direct repose sur deux modules intégrés, rangés sous **TV en direct** dans la page des modules. Tous deux sont marqués **Expérimental**.

- **TV Freebox** : les chaînes de la Freebox en multiposte et leur guide.
- **Listes IPTV** : des listes M3U et leurs guides XMLTV.

Menu du compte, **Gestion du serveur**, **Modules**, onglet **Installés**. Choisissez le module : sa fiche propose **Activer et associer la Freebox** ou **Activer et ajouter une liste**. Activez l'un, l'autre, ou les deux. Voir aussi [Installer et gérer des modules](modules.md).

## Associer une Freebox

1. Activez **TV Freebox**. Le bloc **Freebox** dit quelle box il a trouvée sur le réseau.
2. Touchez **Associer à la Freebox**. Le bloc passe à « En attente de validation sur la Freebox ».
3. Sur l'écran du **Freebox Server**, validez la demande de ProtoFlix avec la flèche droite (✓). Elle expire au bout de quelques minutes.
4. Le bloc affiche **Associée**, le modèle et le nombre de chaînes importées.

Si la demande a été refusée sur la box, le bloc dit « Accès refusé sur la Freebox » et propose **Redemander l'accès**. Si la Freebox refuse toute nouvelle application, autorisez-les dans Freebox OS, **Paramètres**, **Gestion des accès**, puis recommencez. « Aucune Freebox sur le réseau du serveur » veut dire que le serveur ne voit pas la box : vérifiez qu'il est bien branché derrière elle.

![Le module TV Freebox associé, avec ses réglages](../captures/tv-freebox-associee.webp "Une Freebox associée au serveur")

## Régler la Freebox

Une fois la box associée, son bloc propose :

- **Chaînes importées** : **Toutes**, ou seulement la **TNT**. Certaines chaînes manquent au multiposte pour des raisons de droits de diffusion : TF1, M6 et leurs chaînes ne sont pas partagées par Free, et la page de la TV le signale.
- **Guide des programmes** : importer le guide de ces chaînes (voir plus bas).
- **Enregistrements de la box** : montrer dans ProtoFlix les programmes enregistrés sur la Freebox. Sur le téléphone, ils apparaissent sous **Enregistrements** dans la TV en direct.
- **Actualiser les chaînes** : relire tout de suite la liste des chaînes et le guide. Sinon, les chaînes sont relues une fois par jour.
- **Dissocier** : oublier la box. Retirez ensuite ProtoFlix dans Freebox OS, **Paramètres**, **Gestion des accès**.

Si une chaîne ne donne aucune image, le message peut parler du pare-feu : la machine du serveur doit laisser entrer le flux UDP que la box envoie à FFmpeg.

## Ajouter une liste IPTV

1. Activez **Listes IPTV**.
2. Sous **Listes IPTV (M3U)**, donnez un **Nom** à la liste et son adresse (`https://…/liste.m3u`).
3. Si la liste ou ses flux sont chez vous, cochez **La liste ou ses flux sont sur mon réseau local**. Sinon, le réseau local reste fermé à cette liste.
4. Touchez **Ajouter la liste**.

Le serveur lit la liste avant de l'enregistrer : une mauvaise adresse, ou une liste sans aucune chaîne lisible, est refusée tout de suite. Chaque liste affiche ensuite son nombre de chaînes, « guide » ou « sans guide », et des boutons pour l'actualiser, la supprimer ou la couper sans la perdre.

N'ajoutez que des listes que vous avez le droit d'utiliser.

![Le module Listes IPTV avec une liste ajoutée](../captures/tv-listes-iptv.webp "Ajouter une liste M3U")

## Le guide des programmes

Le guide vient d'un fichier XMLTV, compressé ou non.

- **Freebox** : à la première association, le serveur choisit le guide gratuit de xmltvfr.fr, qui couvre les chaînes françaises. L'interrupteur **Guide des programmes** l'active ou le coupe.
- **Listes IPTV** : si l'en-tête de la liste M3U indique un guide (`url-tvg` ou `x-tvg-url`), le serveur le reprend. Sinon la liste reste « sans guide ».

Le guide est relu deux fois par jour.

## Chaînes regardées en même temps

Une ligne Freebox ne donne qu'un petit nombre de chaînes en multiposte à la fois. ProtoFlix en compte 2 par défaut, et le bloc de la Freebox le rappelle. Quand elles sont toutes prises, la personne suivante est priée de réessayer quand une se libère.

Les listes IPTV n'ont pas de limite par défaut dans ProtoFlix : seule compte celle de votre fournisseur.

## Ouvrir la TV aux comptes

Dans **Gestion du serveur**, page **Utilisateurs**, choisissez un compte : l'interrupteur **TV en direct** lui ouvre ou lui ferme les chaînes.

- Il est allumé pour un adulte, éteint pour un enfant. Les chaînes n'ont pas de classification : la limite d'âge ne s'y applique pas.
- Un compte sans **Autoriser l'accès à distance** ne regarde la TV que depuis le réseau de la maison.

Les droits sont détaillés dans [Les comptes de la maison](users.md).

![Les droits d'un compte avec l'interrupteur TV en direct](../captures/tv-droits-compte.webp "Ouvrir la TV en direct à un compte")

## Les thèmes

Vous n'avez rien à classer : les chaînes se rangent seules en **Thèmes**. Celles de la Freebox suivent la numérotation de Free (**TNT**, **Généralistes**, **Info**, **Sport**, **Jeunesse**, **Régions**…). Celles des listes IPTV arrivent sous **Listes IPTV**.

## Sans source de chaînes

- Module désactivé : la page de la TV affiche « Module désactivé par l'administrateur ».
- Module actif mais aucune chaîne importée : « Aucune chaîne pour l'instant : elles apparaîtront ici dès que le serveur en aura importé. »
- Dans la démonstration de ProtoFlix, sans serveur connecté, la page montre des chaînes de démonstration. **Regarder** répond alors « Chaînes de démonstration » et invite à associer une Freebox.

## Pour aller plus loin

- [Pendant la lecture](watching.md#la-tv-en-direct) : la TV en direct côté spectateur.
- [Installer et gérer des modules](modules.md).
