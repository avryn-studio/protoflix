# Regarder sur la TV, le téléphone et le navigateur

ProtoFlix se regarde dans un navigateur, sur une TV Android et sur un téléphone Android. Les trois parlent à votre serveur, et à rien d'autre. Ce guide dit où trouver chaque application, comment connecter une TV ou un téléphone sans taper de mot de passe dessus, comment piloter la TV depuis le téléphone, et comment garder un film sur le téléphone pour le regarder sans réseau.

## Les trois écrans

| Écran | Ce qu'il faut | Particularités |
|---|---|---|
| Navigateur | Rien à installer : l'adresse de votre serveur | La gestion du serveur s'y trouve en entier. |
| Android TV | L'application ProtoFlix pour la TV | Connexion par code, économiseur d'écran, pilotage depuis le téléphone. |
| Téléphone Android | L'application ProtoFlix pour téléphone | Copies hors ligne, envoi vers la TV, onglet **Serveur** pour l'administrateur. |

Sur un iPhone, un iPad ou une TV sans Android, ouvrez ProtoFlix dans le navigateur.

## Obtenir les applications

Les applications Android sont signées par le projet. Elles s'installent à la main, une fois :

- **Depuis le site** : la page [Télécharger](https://protoflix.club/telecharger/) donne les deux fichiers, avec leurs empreintes et les étapes d'installation.
- **Depuis votre serveur** : si l'administrateur a activé le module **Accueil des proches**, la page **Bienvenue** propose **Télécharger l'application TV** et **Télécharger l'application**. Le serveur ne donne ces fichiers qu'à un compte connecté.

Android demande, la première fois, d'autoriser l'installation d'une application venue d'ailleurs que du Play Store. Acceptez, puis installez.

Ensuite, chaque application demande à votre serveur s'il porte une version plus récente. Si oui, elle affiche « ProtoFlix … est disponible » : touchez **Mettre à jour**, puis confirmez sur l'écran d'Android. Une mise à jour qui n'est pas signée comme l'application installée est refusée.

## Connecter une TV

1. Ouvrez ProtoFlix sur la TV. Elle cherche votre serveur sur le réseau et l'affiche sous **Serveurs trouvés sur ce réseau**. S'il n'y est pas, saisissez son **Adresse du serveur**, celle que vous utilisez dans le navigateur.
2. La TV affiche **Connectez cette TV**, un code de 8 caractères (par exemple `ABCD-2345`) et un code QR.
3. Au choix :
   - Scannez le code QR avec un téléphone déjà connecté à ProtoFlix : la page de connexion s'ouvre avec le code déjà rempli.
   - Sur un ordinateur ou un téléphone connecté, ouvrez `adresse-du-serveur/appareil` (la TV l'affiche), saisissez le **Code de la TV**, puis **Connecter**.
   - Dans l'application du téléphone : **Mon compte**, **Connecter une TV**, saisissez le code, puis **Connecter**.
4. La page affiche « … est connectée à votre compte ».

Le code change toutes les 10 minutes. Si la page répond **Code inconnu**, reprenez celui que la TV montre maintenant. Pour vous connecter autrement, la TV propose aussi **Utiliser un mot de passe**.

![La page Connecter un appareil, dans le navigateur](../captures/ecrans-connecter-appareil.webp "Connecter une TV ou un téléphone")

![L'écran de la TV avec son code et son code QR](../captures/ecrans-tv-code.webp "Le code affiché par la TV")

## Connecter un téléphone

Le plus simple passe par un navigateur déjà connecté :

1. Dans le navigateur : menu du compte, **Compte et préférences**, section **Connecter un téléphone**, **Afficher le code QR**.
2. Dans l'application du téléphone, choisissez votre serveur (**Votre serveur**), puis touchez **Scanner un code QR** et visez le code.
3. Le téléphone demande **Se connecter à ce serveur ?** : touchez **Se connecter**.

Sous le code QR, la page dit combien de temps il vaut encore ; il est ensuite remplacé. S'il n'est plus renouvelé, touchez **Afficher un nouveau code**. Si le navigateur ouvre le serveur par `localhost`, le téléphone ne peut pas le joindre : ouvrez la page avec l'adresse du serveur sur le réseau (par exemple `http://192.168.1.20:8096`).

Autres façons :

- **Se connecter avec un code** : le téléphone affiche un code, à saisir sur la page `/appareil` d'un appareil déjà connecté.
- L'adresse e-mail et le mot de passe, comme dans le navigateur.

![Le code QR de connexion du téléphone, dans Compte et préférences](../captures/ecrans-telephone-qr.webp "Connecter un téléphone sans mot de passe")

## Les appareils connectés

Dans **Compte et préférences**, la liste **Appareils connectés** montre chaque navigateur, TV et téléphone connecté à votre compte. **Déconnecter** en retire un ; **Déconnecter les autres appareils** les retire tous sauf celui-ci. Changer de mot de passe déconnecte aussi les autres appareils.

## Piloter la TV depuis le téléphone

Le téléphone peut lancer un titre sur la TV, puis servir de télécommande. Tout passe par votre serveur : pas de Google Cast.

1. Sur la TV, dans les réglages de ProtoFlix, **Télécommande depuis le téléphone** : vérifiez que **Piloter depuis le téléphone** est allumé.
2. Sur le téléphone, ouvrez un film ou un épisode et touchez **Lire sur la TV**. Le bouton n'apparaît que si une TV est joignable.
3. Choisissez la TV. Elle lance la lecture, et le téléphone affiche la **Télécommande** : lecture et pause, **Reculer de 10 s**, **Avancer de 30 s**, **Suivant**, **Précédent**, **Arrêter**, son et sous-titres, volume, et des flèches pour naviguer dans la TV.

Le compte connecté sur la TV la pilote sans rien demander. Un autre compte doit être accepté sur la TV la première fois : elle affiche « … veut piloter cette TV », avec **Accepter** et **Refuser**. Les comptes acceptés se retirent dans ses réglages, sous **Autres comptes autorisés sur cette TV**.

Si le téléphone dit « ProtoFlix n'est pas ouvert sur cette TV », ouvrez-le d'abord sur la TV. Pour que la TV l'ouvre d'elle-même, allumez **Ouvrir ProtoFlix à la demande** dans ses réglages : Android demande alors l'autorisation « Afficher par-dessus les autres applications ».

![La télécommande sur le téléphone, pendant une lecture sur la TV](../captures/ecrans-telephone-telecommande.webp "Le téléphone pilote la TV")

## Garder un film sur le téléphone

L'application du téléphone peut garder une copie d'un film ou d'un épisode pour le regarder sans réseau.

1. Sur la page du titre, touchez **Télécharger**.
2. Choisissez la **Qualité de la copie** : **Qualité d'origine** (le fichier tel quel si le téléphone le lit, sinon converti en 1080p), **Haute · 1080p**, **Moyenne · 720p** ou **Basse · 480p**. Chaque choix donne la taille approximative.
3. Le serveur prépare la copie (**Préparation sur le serveur**), puis le téléphone la télécharge. Un gros fichier attend le Wi-Fi plutôt que les données mobiles.

Les copies apparaissent sur l'accueil, dans la rangée **Sur l'appareil**. Sans réseau, l'accueil ne montre plus qu'elles. Ce que vous regardez hors ligne rejoint le serveur au retour du réseau. **Retirer de l'appareil** efface le fichier du téléphone ; il pourra être téléchargé de nouveau.

Ce qui peut bloquer :

- « Ce compte ne peut pas garder de titres sur l'appareil » : le droit se demande à l'administrateur.
- « Trop de copies » : retirez-en d'abord quelques-unes.
- Un titre reçu d'un serveur lié ne se garde que si sa copie est permise, et tel quel (voir [Lier deux serveurs](../operations/federation.md)).

Dans le navigateur, la page **Téléchargements** est autre chose : un module qui fait venir des fichiers sur le serveur. Le navigateur ne garde pas de copie hors ligne.

![Le choix de la qualité de la copie sur le téléphone](../captures/ecrans-telephone-copie.webp "Garder un film sur le téléphone")

## Pour aller plus loin

- [Pendant la lecture](watching.md) : pistes, qualité, reprise, Ma liste et historique.
- [La décision de lecture](../media/playback-decision.md) : comment le serveur choisit ce qu'il envoie à chaque appareil.
