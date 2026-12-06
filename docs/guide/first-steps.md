# Premiers pas

Ce guide va d'un serveur tout juste installé au premier film regardé : créer le compte administrateur, suivre la liste des premiers pas, ajouter une bibliothèque, lancer une lecture, inviter quelqu'un de la maison et connecter une TV. L'installation elle-même est dans le [guide d'installation](../operations/deployment.md).

## Avant de commencer

- ProtoFlix est installé et démarré sur la machine qui servira de serveur.
- Vous êtes **sur le réseau de la maison** : le premier compte ne peut se créer que de là.
- Vous avez accès à la machine du serveur (un terminal), pour lire le code d'installation.

Ouvrez l'adresse du serveur dans un navigateur, par exemple `http://192.168.1.20:8097` (le paquet et l'image Docker écoutent sur le port 8097).

## Créer le compte administrateur

Au premier démarrage, ProtoFlix n'a aucun compte. Il affiche **Bienvenue sur ProtoFlix** et demande de créer le **Premier compte**. Ce compte administre le serveur, et c'est aussi votre compte pour regarder.

![Écran de premier démarrage : langue du serveur, code d'installation, nom du serveur et champs du compte](../captures/premiers-pas-premier-compte.webp "Le premier compte, au premier démarrage")

1. Choisissez la **Langue du serveur**. C'est aussi celle des nouveaux comptes et de l'écran de connexion.
2. Recopiez le **Code d'installation**. Il s'affiche à la fin de l'installation et change à chaque démarrage du serveur. Pour le relire, sur la machine du serveur :
   - `sudo cat /var/lib/protoflix/setup-code`
   - ou, avec Docker : `docker compose exec server cat /var/lib/protoflix/setup-code`
3. Donnez un **Nom du serveur**, ou gardez « ProtoFlix ». C'est celui que verront vos appareils et les serveurs liés ; il se change ensuite dans **Gestion du serveur**.
4. Remplissez **Prénom ou nom affiché**, **Adresse e-mail**, puis le mot de passe (8 caractères au moins) et sa **Confirmation**. Choisissez une couleur de compte si vous voulez.
5. **Créer le compte**.

L'adresse e-mail sert à se connecter : aucun message n'y est envoyé. Un mot de passe trop courant, trop facile à deviner ou identique à l'adresse est refusé.

## La liste des premiers pas

Une fois connecté, l'accueil affiche une ligne « Encore … étapes pour profiter de tout ProtoFlix ». **Voir les premiers pas** ouvre la liste dans **Gestion du serveur**, sur la **Vue d'ensemble**.

![Liste « Premiers pas » sur la vue d'ensemble de la gestion, compte créé et bibliothèque à ajouter](../captures/premiers-pas-liste.webp "La liste des premiers pas")

Elle compte cinq étapes :

1. **Compte administrateur créé** : déjà fait.
2. **Ajouter vos films et séries**.
3. **Afficher les affiches et les résumés** (facultatif) : brancher TMDB.
4. **Regarder sur la TV ou le téléphone** (facultatif).
5. **Inviter vos proches** (facultatif).

Chaque étape se coche d'elle-même quand le serveur la constate : il n'y a rien à cocher à la main. Une étape facultative se met de côté avec **Pas maintenant**, et revient avec **Reprendre**. La croix masque la liste. Ces choix sont gardés par ce navigateur. La liste disparaît quand tout est fait ou mis de côté.

## Ajouter vos films et séries

Dans la liste, **Ajouter une bibliothèque** ouvre la page **Bibliothèques**. Indiquez les dossiers qui contiennent vos films et vos séries : ProtoFlix les reconnaît et les range, sans jamais modifier vos fichiers.

Le détail (types de bibliothèques, dossiers, scans, TMDB) est dans le [guide des bibliothèques](library.md).

Sans TMDB, ProtoFlix utilise les images de vos dossiers, ou en dessine. TMDB est un service en ligne gratuit qui fournit affiches, résumés et genres ; il demande votre propre clé. L'étape **Configurer TMDB** mène au bon endroit.

## Regarder un premier film

Quand le premier scan a trouvé des titres, ils apparaissent sur l'accueil et dans **Films** et **Séries**.

1. Ouvrez un titre pour voir sa page.
2. **Lecture** lance le film. Pour une série, le bouton dit quel épisode il lance.
3. Si vous vous arrêtez en cours de route, le bouton devient **Reprendre**, sur tous vos appareils.

![Page d'un film avec le bouton Lecture](../captures/premiers-pas-titre.webp "La page d'un titre · Big Buck Bunny © Blender Foundation")

ProtoFlix choisit seul comment servir le fichier à l'appareil : tel quel quand l'appareil le lit, converti sinon. Langues, sous-titres et qualité sont dans le guide [Pendant la lecture](watching.md).

## Inviter la famille

Il n'y a pas d'inscription libre : chaque personne arrive par une invitation, et a son propre compte, sa reprise et ses réglages.

1. Dans la liste des premiers pas, **Inviter** (ou **Gestion du serveur**, **Utilisateurs**, **Inviter quelqu'un**).
2. Donnez un nom, choisissez **Adulte** ou **Enfant**, puis **Créer le lien**.
3. **Copier le lien** et envoyez-le à la personne. Il sert une fois, pendant 7 jours.

La personne ouvre le lien, choisit son mot de passe et **Rejoindre**. Les comptes, leurs droits et les limites des enfants sont expliqués dans [Les comptes de la maison](users.md).

## Regarder sur la TV ou le téléphone

Sur une TV ou un téléphone, on ne tape pas de mot de passe : l'appareil se connecte à votre compte depuis un navigateur où vous êtes déjà connecté. L'installation des applications et les détails sont dans le [guide des écrans](screens.md).

### La TV

1. Installez et ouvrez l'application ProtoFlix sur la TV. Elle affiche un code de 8 caractères, par exemple `ABCD-2345`.
2. Sur votre ordinateur ou votre téléphone, ouvrez **Connecter un appareil** (l'étape **Connecter une TV** de la liste y mène).
3. Saisissez le **Code de la TV**, puis **Connecter**.

Le code change toutes les 10 minutes : s'il est refusé, recopiez celui que la TV affiche maintenant.

![Page « Connecter un appareil » avec le champ du code de la TV](../captures/premiers-pas-connecter-tv.webp "Connecter une TV par son code")

### Le téléphone

1. Installez l'application ProtoFlix sur le téléphone Android.
2. Dans le navigateur, ouvrez **Compte et préférences**, section **Connecter un téléphone**, puis **Afficher le code QR** (l'étape **Connecter un téléphone** de la liste y mène).
3. Dans l'application, touchez « Scanner un code QR » et visez le code.

Le code QR sert une fois, et il est remplacé au bout de 2 minutes. La page **Connecter un appareil** l'affiche aussi. Si la page dit que le navigateur ouvre le serveur par « localhost », rouvrez-la avec l'adresse du serveur sur le réseau (par exemple `http://192.168.1.20:8097`) : le téléphone ne peut pas joindre « localhost ».

## Et ensuite

- Réglez les droits de chaque compte : [Les comptes de la maison](users.md).
- Ajoutez d'autres dossiers ou d'autres types de médias : [le guide des bibliothèques](library.md).
- Partagez avec un autre serveur ProtoFlix, chez un ami ou dans la famille : [Lier deux serveurs](../operations/federation.md).
