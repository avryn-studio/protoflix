# Regarder sur la TV, le téléphone et le navigateur

ProtoFlix se regarde dans un navigateur, sur une TV Android et sur un téléphone Android. Les trois parlent à votre serveur, et à rien d'autre. Ce guide dit où trouver chaque application, comment connecter une TV ou un téléphone sans taper de mot de passe dessus, comment piloter la TV depuis le téléphone, et comment garder un film sur le téléphone pour le regarder sans réseau.

## Les trois écrans

| Écran | Ce qu'il faut | Particularités |
|---|---|---|
| Navigateur | Rien à installer : l'adresse de votre serveur | La gestion du serveur s'y trouve en entier. |
| Android TV | L'application ProtoFlix pour la TV | Connexion par code, écran de veille au choix (images et horloge, feu de cheminée ou feu de Noël), pilotage depuis le téléphone. |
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
2. La TV affiche **Connectez cette TV**, un code QR, l'adresse à ouvrir et un code de 8 caractères (par exemple `ABCD-2345`).
3. Au choix :
   - Scannez le code QR avec l'appareil photo du téléphone, sans application. Connectez-vous si la page le demande : elle revient ensuite à **Connecter la TV ?** avec le code déjà rempli. Touchez **Connecter la TV**.
   - Sans code QR, ouvrez dans le navigateur d'un téléphone ou d'un ordinateur l'adresse que la TV affiche (par exemple `192.168.1.20:8096/appareil`), saisissez le code (majuscules et tiret au choix), puis **Connecter**. Une fois connecté au site, le menu du compte mène aussi à **Connecter une TV**.
   - Dans l'application du téléphone : **Mon compte**, **Connecter une TV**, saisissez le code, puis **Connecter**.
4. La page affiche « … est connectée » et la TV s'ouvre sur votre compte.

L'adresse de la maison ne répond que sur le Wi-Fi de la maison : la TV le rappelle. Si l'administrateur a donné une **Adresse publique du serveur** (module **Accueil des proches**), la TV montre celle-ci, qui marche aussi hors du Wi-Fi. Le code change toutes les 10 minutes : si la page répond **Code inconnu ou expiré**, reprenez celui que la TV montre maintenant. Sans téléphone, la TV propose **Se connecter avec e-mail et mot de passe**, à taper avec la télécommande.

![La page Connecter un appareil, dans le navigateur](../captures/ecrans-connecter-appareil.webp "Connecter une TV ou un téléphone")

![L'écran de la TV avec son code et son code QR](../captures/ecrans-tv-code.webp "Le code affiché par la TV")

## Connecter un téléphone

Le plus simple passe par un navigateur déjà connecté :

1. Dans le navigateur : menu du compte, **Mon compte**, section **Connecter un téléphone**, **Afficher le code QR**.
2. Dans l'application du téléphone, choisissez votre serveur (**Votre serveur**), puis touchez **Scanner un code QR** et visez le code.
3. Le téléphone demande **Se connecter à ce serveur ?** : touchez **Se connecter**.

Sous le code QR, la page dit combien de temps il vaut encore ; il est ensuite remplacé. S'il n'est plus renouvelé, touchez **Afficher un nouveau code**. Si le navigateur ouvre le serveur par `localhost`, le téléphone ne peut pas le joindre : ouvrez la page avec l'adresse du serveur sur le réseau (par exemple `http://192.168.1.20:8096`).

Autres façons :

- **Se connecter avec un code** : le téléphone affiche un code, à saisir sur la page `/appareil` d'un appareil déjà connecté.
- L'adresse e-mail et le mot de passe, comme dans le navigateur.

![Le code QR de connexion du téléphone, dans Mon compte](../captures/ecrans-telephone-qr.webp "Connecter un téléphone sans mot de passe")

## Les appareils connectés

Dans **Mon compte**, la liste **Appareils connectés** montre chaque navigateur, TV et téléphone connecté à votre compte. **Déconnecter** en retire un ; **Déconnecter les autres appareils** les retire tous sauf celui-ci. Changer de mot de passe déconnecte aussi les autres appareils.

## Piloter la TV depuis le téléphone

Le téléphone peut lancer un titre sur la TV, puis servir de télécommande. Tout passe par votre serveur : pas de Google Cast. Le site fait de même depuis un ordinateur : **Lire sur…** sur la fiche ou dans le lecteur, puis une barre en bas de la page.

1. Sur la TV, dans les réglages de ProtoFlix, **Télécommande depuis le téléphone** : vérifiez que **Piloter depuis le téléphone** est allumé.
2. Sur le téléphone, ouvrez un film ou un épisode et touchez **Lire sur…**.
3. Choisissez la TV : chaque ligne dit si elle est prête, ce qu'elle lit, ou s'il faut l'allumer. Elle lance la lecture. Vous restez sur la page où vous étiez : une barre, en bas, suit l'envoi puis le titre. Touchez-la pour ouvrir la télécommande.

Un album ou une playlist s'envoie de la même façon, depuis sa page, et commence au premier titre. Une playlist ne va que sur une TV connectée à votre compte.

La **Télécommande** tient sur un écran : les flèches autour de **OK**, puis **Retour**, **Accueil**, **Clavier** et le volume, toujours à la même place. Gardez le doigt sur une flèche ou sur le volume pour répéter. Au-dessus s'affiche ce que lit la TV : lecture et pause, **Reculer de 10 s**, **Avancer de 30 s**, **Suivant**, **Précédent**, **Arrêter**, et **Audio et sous-titres**. Touchez le nom de la TV, en haut, pour en changer.

Le compte connecté sur la TV la pilote sans rien demander. Un autre compte doit être accepté sur la TV la première fois : elle affiche « … veut piloter cette TV », avec **Accepter** et **Refuser**. Pour préparer l'ajout, **Ajouter une personne** dans les réglages de la TV donne les étapes. Les comptes acceptés se retirent dans ses réglages, sous **Autres comptes autorisés sur cette TV**.

Quand une personne acceptée envoie un titre, la TV le lit avec le profil qui y est connecté : la reprise et l'historique sont les siens. Pour que ce soit les vôtres, allumez **Avec mon profil** en haut de la liste des TV : elle garde son profil et n'utilise le vôtre que pour ce titre. La limite d'âge du profil de la TV s'applique dans les deux cas.

La télécommande s'ouvre aussi sans rien diffuser, avec son icône en haut de l'accueil du téléphone ou son bouton rond en bas des autres pages. Elle s'ouvre sur la dernière TV pilotée. Si aucune TV ne répond, elle dit quoi faire et continue de chercher. Au départ, elle ne pilote que ProtoFlix. Sur une Android TV ou une Google TV, touchez **Associer la TV** et tapez le code affiché : elle pilote ensuite toute la TV (accueil, autres applications, marche et arrêt), pour toutes les personnes autorisées. Un titre envoyé y ouvre aussi ProtoFlix, s'il était fermé. Le serveur doit être sur le même réseau que la TV.

**Clavier** écrit sur la TV avec le clavier du téléphone, quand un champ de texte y est ouvert. Dans ProtoFlix et YouTube, il lance une recherche. D'autres applications ont leur propre clavier à l'écran : utilisez les flèches.

Si la TV ne répond pas, le téléphone le dit et propose **Réessayer**. Hors de l'application, une notification garde la pause, la lecture et l'arrêt à portée.

Si le téléphone dit « ProtoFlix n'est pas ouvert sur cette TV », ouvrez-le d'abord sur la TV. Pour que la TV l'ouvre d'elle-même, allumez **Ouvrir ProtoFlix à la demande** dans ses réglages : Android demande alors l'autorisation « Afficher par-dessus les autres applications ».

![La télécommande sur le téléphone, pendant une lecture sur la TV](../captures/ecrans-telephone-telecommande.webp "Le téléphone pilote la TV")

## Écouter de la musique sur la TV

La page **Musique** se range en quatre rubriques : **Pour vous**, **Albums**, **Artistes** et **Mes listes**. La recherche, à droite, ne cherche que dans la musique.

- **OK** sur un album l'ouvre. **OK maintenu** propose le reste : lecture aléatoire, lire ensuite, ajouter à la file, voir l'artiste. La touche lecture de la télécommande le lance directement. Depuis la télécommande du téléphone, gardez le doigt sur OK.
- Dans le lecteur, une phrase sous les touches dit ce que fait celle que vous visez. Montez sur la ligne du titre pour avancer ou reculer dans le morceau ; descendez pour choisir un des titres à venir.
- **Retour** quitte le lecteur sans arrêter la musique. Sa pochette reste en bas du menu de gauche, sur toutes les pages : OK y ramène. Pour l'arrêter, la dernière touche du lecteur.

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
