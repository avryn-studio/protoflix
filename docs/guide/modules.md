# Installer et gérer des modules

Un module ajoute une fonction à ProtoFlix : des téléchargements, des chaînes de TV, des fiches de films, une rangée sur l'accueil. Certains sont intégrés à ProtoFlix, d'autres s'installent depuis un dépôt ou un fichier. Désactivé, un module n'appelle rien et n'ouvre aucun port. Ce guide dit comment les choisir, les installer, les régler et les retirer. Pour écrire un module, voyez le [protocole des modules](../api/module-protocol.md).

## Où les trouver

Menu du compte, **Gestion du serveur**, puis **Modules**. La page a trois onglets :

- **Installés** : ce que ce serveur a, rangé par usage (**Récupérer des fichiers**, **TV en direct**, **Métadonnées**, **Musique**, **Système**). Les filtres **Tous**, **Actifs**, **À régler** et **Désactivés** aident quand la liste est longue, et la touche `/` place le curseur dans la recherche.
- **Catalogue** : ce que vos dépôts proposent. Le nombre à côté de l'onglet compte les mises à jour disponibles.
- **Dépôts** : d'où viennent les modules.

Le bouton **Créer un module** ouvre l'éditeur, pour faire un module sans écrire de code.

![La page Modules, onglet Installés, avec la fiche d'un module ouverte](../captures/modules-installes.webp "La liste des modules et la fiche du module choisi")

## Officiels, tiers et fichiers

Un module vient de l'un de ces trois endroits :

- **Le dépôt officiel de ProtoFlix.** Ses modules portent la pastille **Officiel**. Le serveur vérifie la signature du projet avant d'installer quoi que ce soit.
- **Un dépôt tiers**, que vous ajoutez dans **Dépôts**, **Ajouter un dépôt** (nom, adresse, clé publique). ProtoFlix n'en recommande aucun : un dépôt tiers prouve qu'un module vient de lui, pas qu'il est sûr. Ses modules portent la pastille **Non officiel**.
- **Un fichier**, avec **Depuis un fichier** dans le catalogue. Un fichier signé par une clé que le serveur ne connaît pas est refusé. Un fichier sans signature est accepté, mais il est présenté comme un module de développement, ni signé ni relu.

Un module qui ne vient pas du dépôt officiel demande toujours que vous cochiez **J'ai compris, et j'en prends la responsabilité.** avant de l'installer. Son identifiant commence par `x.` : il ne peut jamais prendre la place, les réglages ou les données d'un module officiel.

Le catalogue ne se lit que si vous le demandez (**Consulter les dépôts**, puis **Vérifier à nouveau**), ou une fois par jour quand les mises à jour du serveur sont activées. Les dépôts voient l'adresse IP de ce serveur, et rien d'autre.

## Lire ce qu'un module demande

Avant d'installer, la fiche du module dans le catalogue montre sa version, sa taille, sa catégorie, sa provenance, et surtout **Ce que ce module pourra faire** :

- **Contacte** une adresse précise, avec la raison donnée. Si le module ne vient pas du dépôt officiel, la raison est citée comme les mots de son auteur (« Selon son auteur : … »).
- **Y envoie** : ce qui part vers cette adresse, par exemple ce que chacun regarde, ou un de vos réglages secrets.
- **Accès direct au réseau, sans contrôle, réseau local et ce serveur compris** : le plus large des accès. Ne l'acceptez que pour un module en qui vous avez confiance.
- Un rôle auprès du serveur, par exemple **Ajouter une recherche à la page des téléchargements**.
- Les endroits où il se montrera, et pour qui (**Une rangée de l'accueil**, **Pour : tout le monde**).
- **Garder des données, pour chacun ou pour lui-même**, et **Se lancer seul** à un rythme donné.

Quand rien ne sort du serveur, la fiche dit **Il n'appelle rien à l'extérieur.** Le modèle de menace explique ce que ces accès permettent et ce qui les limite : voir le [modèle de menace](../security/threat-model.md).

![La fiche d'un module dans le catalogue, avec la liste « Ce que ce module pourra faire »](../captures/modules-fiche-catalogue.webp "Ce que le module pourra faire, avant de l'installer")

## Installer un module

1. Onglet **Catalogue** : **Consulter les dépôts** (ou **Vérifier à nouveau**).
2. Choisissez un module dans **À installer**, et lisez **Ce que ce module pourra faire**.
3. S'il n'est pas officiel, cochez la case de responsabilité.
4. **Installer**.

Le module installé arrive **désactivé** : rien ne tourne avant que vous l'activiez. Le message de confirmation propose **Ouvrir**, qui mène à sa fiche dans **Installés**.

## Activer et régler

1. Dans **Installés**, activez le module avec son interrupteur.
2. ProtoFlix vous guide : ce que le module fera, puis ce qu'il lui faut. Si le module a besoin d'un autre module, celui-ci est activé aussi. Certains ont leur propre écran : relier un compte Mega-Debrid, associer une Freebox, ajouter une liste IPTV.
3. Les valeurs proposées conviennent à la plupart des serveurs. Vous pouvez aussi choisir **Plus tard**.

Un module auquel il manque un réglage (une clé d'API, par exemple) passe **À configurer** et propose **Terminer la configuration** sur sa fiche. Ses réglages restent ensuite dans la section **Réglages** de sa fiche. Un module **En erreur** dit pourquoi au même endroit, et la **Vue d'ensemble** de la gestion le signale aussi.

## Où un module apparaît

Un module peut se montrer dans les applications : une page du menu (son adresse est `/m/<module>/<page>`), une rangée de l'accueil, une section ou un bouton sur la fiche d'un titre, une ligne dans le lecteur, ou un réglage sur sa propre fiche dans la gestion.

La section **Dans les applications** de sa fiche liste ces endroits pour le **Site**, la **TV** et les **Téléphones**. Pour chacun, vous pouvez le masquer, ou choisir son public : **Tout le monde**, **Administrateurs**, **Comptes qui téléchargent**, **Comptes qui regardent la TV**. **Revenir à sa proposition** annule vos choix. Sur les téléphones, tant que vous n'avez rien choisi, le module suit le site. Désactivé, un module ne se montre nulle part.

![La section « Dans les applications » d'un module, avec ses endroits par application](../captures/modules-dans-les-applications.webp "Choisir où un module se montre, et pour qui")

## Mettre à jour

Les mises à jour apparaissent dans le **Catalogue**, groupe **Mises à jour**. Ouvrez le module, lisez ce qui change, puis **Mettre à jour**.

- Si la nouvelle version demande davantage que la précédente, la fiche le dit (« Cette version demande davantage que la précédente : … ») et attend que vous cochiez **J'accepte ces nouveaux accès.**, même pour un module officiel.
- **Tout mettre à jour** applique d'un coup les mises à jour officielles qui ne demandent rien de nouveau.
- Quand les mises à jour du serveur sont réglées sur **Automatique** (voir [Régler le serveur](server-settings.md)), ces mêmes mises à jour s'installent seules, aux heures d'installation. Les autres attendent votre accord.
- Depuis le terminal du serveur, sous Linux : `sudo protoflix module update` installe ces mêmes mises à jour, serveur en marche. Avec Docker, cette commande ne marche pas : passez par l'administration.

## Quand une mise à jour échoue

Avant une mise à jour, le serveur garde les données du module. Si la nouvelle version ne passe pas sa vérification, l'ancienne version revient seule, avec ses données. Une mise à jour automatique qui a échoué ne se réinstalle pas seule.

Vous pouvez aussi revenir en arrière vous-même : la fiche du module propose **Revenir à la version …**, qui reprend aussi les données de cette version.

Les fichiers d'un module sont vérifiés avant chaque démarrage. S'ils ont changé depuis l'installation, ou si la clé qui l'a signé a été révoquée, le module ne démarre pas et sa fiche dit pourquoi.

## Désactiver, désinstaller

- **Désactiver** : l'interrupteur. Si d'autres modules en dépendent, ProtoFlix les nomme et les désactive aussi. Réglages, comptes et données sont conservés : réactiver remet tout en place.
- **Désinstaller** (modules installés) : désactivez d'abord le module, puis **Désinstaller…** en bas de sa fiche. Le programme, ses réglages, ses jetons et ses données partent. Les films, séries et fichiers déjà importés restent.
- **Effacer les données…** (modules intégrés, qui ne se désinstallent pas) : efface leurs réglages, jetons et données propres.

Ces deux actions ne peuvent pas être annulées : elles demandent de cocher **J'ai compris : cette action ne peut pas être annulée.**

![Le bas de la fiche d'un module désactivé, avec la désinstallation](../captures/modules-desinstaller.webp "Désinstaller un module désactivé")

## Le confinement

Les modules installés demandent un serveur Linux, sur processeur amd64 ou arm64. Chacun y tourne à part, confiné par le noyau (Landlock et un filtre d'appels système) : il ne voit que ses propres dossiers. Si le noyau de la machine ne permet pas ce confinement, le catalogue affiche **Les modules ne sont pas confinés sur ce serveur** : un module pourrait alors lire la base, les secrets et les fichiers du compte. N'installez dans ce cas que des modules de confiance.

## Pour aller plus loin

- [Protocole des modules](../api/module-protocol.md) : écrire un module.
- [Modèle de menace](../security/threat-model.md) : ce dont les modules sont protégés, et ce dont ils ne le sont pas.
- [Régler le serveur](server-settings.md) : les mises à jour automatiques.
