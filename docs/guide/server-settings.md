# Régler le serveur

La page **Serveur** de la gestion réunit ce que le serveur sait de sa machine et les réglages qui valent pour tout le monde : son nom, ses mises à jour, ce que font les conversions vidéo, sa langue par défaut. Elle mène aussi au gardien de la bibliothèque et aux erreurs récentes. Rien n'y est affiché qui n'ait été mesuré par le serveur. Ce guide passe chaque réglage en revue : ce qu'il fait, et quand le changer.

## Ouvrir la page

Menu du compte, **Gestion du serveur**, puis **Serveur**. Il faut un compte administrateur. Si vous êtes entré avec le code rapide, ProtoFlix vous demande d'abord votre mot de passe (**Ouvrir la gestion**).

Chaque réglage est enregistré dès que vous le changez, sauf le nom, qui a son bouton **Enregistrer**.

![La page Serveur, avec le nom, l'état de la machine et les mises à jour](../captures/reglages-page-serveur.webp "Le haut de la page Serveur")

## Nom du serveur

C'est le nom que voient vos appareils, l'écran de connexion, les invitations et les serveurs liés. Changez-le quand vous avez plusieurs serveurs, ou pour que vos proches reconnaissent le vôtre (« Films de la maison »). 60 caractères au plus.

## Ce que la machine sait faire

Sous le nom, la page montre la version de ProtoFlix, depuis quand le serveur tourne, le système et le processeur. Puis, dans **Lecture et conversion** :

- **Moteur média** (FFmpeg). **Absent** : seuls les fichiers lisibles tels quels peuvent être lus. Indiquez son chemin avec `PROTOFLIX_FFMPEG_PATH`.
- **Conversion vidéo** : matérielle quand une puce graphique a réussi son essai au démarrage, logicielle sinon. Une puce n'est utilisée qu'une fois sa chaîne complète testée sur cette machine.
- **Base de données** : intégrée au serveur.

Ces cartes ne se règlent pas : elles disent ce qui marche. **Stockage du serveur** montre ensuite ses propres dossiers et la place libre sur chaque disque. Seul le premier, le dossier de données, est à sauvegarder : voir [Sauvegarder, restaurer, mettre à jour](../operations/backup-restore-upgrade.md).

## Décoder sur le processeur quand la carte est pleine

Ce réglage n'apparaît que si la carte graphique le permet. Une fois la carte occupée par toutes les conversions qu'elle tient, les suivantes sont décodées par le processeur et toujours encodées par la carte. Vous gagnez des lectures en même temps, au prix du processeur. Il est désactivé par défaut : activez-le si des lectures attendent alors que le processeur du serveur est peu chargé.

## Mises à jour

Le serveur et son interface web se mettent à jour ensemble. Chaque version est signée par le projet et vérifiée avant d'être installée.

- Quand une version est disponible : lisez **Ce qui change**, puis **Installer**. Le serveur redémarre, et les lectures s'interrompent un moment. Si la nouvelle version ne démarre pas, l'ancienne revient seule, avec sa base.
- Si des lectures sont en cours, l'installation attend leur fin. **Installer sans attendre** les coupe, après confirmation.
- **Vérifier maintenant** demande tout de suite s'il existe une nouvelle version.

**Régler** ouvre les choix :

1. **Installation** : **Me prévenir, j'installe en un clic** (par défaut), ou **Automatique**. En automatique, la mise à jour se fait la nuit, quand personne ne regarde. Une version majeure, ou une version qui a déjà échoué, attend toujours votre clic.
2. **Début des heures d'installation** et **Fin des heures d'installation** : heure locale, de 3 h à 6 h par défaut. Choisissez des heures où personne ne regarde.
3. **Source** : l'adresse d'où viennent les versions. Ne la changez pas sans raison : une source qui n'a pas la clé du projet ne peut rien faire installer.

**Désactiver les mises à jour** empêche le serveur de contacter qui que ce soit pour savoir s'il existe une nouvelle version. Ce réglage vaut aussi pour les modules : voir [Installer et gérer des modules](modules.md).

Si la page affiche **Mises à jour gérées hors de ProtoFlix**, le serveur ne peut pas remplacer ses propres fichiers (image Docker sans son agent de mise à jour, ou lancement à la main) : mettez-le à jour comme vous l'avez installé. Les détails, et la sauvegarde à faire avant, sont dans [Sauvegarder, restaurer, mettre à jour](../operations/backup-restore-upgrade.md).

![Le bloc Mises à jour, avec une version disponible et les réglages ouverts](../captures/reglages-mises-a-jour.webp "Une mise à jour disponible et ses réglages")

## Priorité à la lecture

Allumé d'office. Quand quelqu'un regarde, les téléchargements, les envois aux autres et les tâches lourdes (aperçus, génériques, analyse) lui laissent la place :

- **À distance** : ils ralentissent dès le début de la lecture, puis reprennent peu à peu tout ce que le film n'utilise pas.
- **À la maison** : ils ne ralentissent que si la lecture en souffre.

Rien ne s'arrête ni n'échoue. Après la lecture, ou après une minute de pause, tout repart à pleine vitesse. Pendant ce temps, la page **Téléchargements** affiche « Ralenti : quelqu'un regarde ». Un film regardé pendant qu'il se télécharge n'est jamais ralenti.

Éteignez ce réglage seulement si vos téléchargements comptent plus que la lecture.

## Quand la conversion ne suit pas

Si la machine convertit moins vite que la lecture, la vidéo s'arrête régulièrement pour charger. Deux choix :

- **Toujours la meilleure qualité** (par défaut) : la définition prévue est gardée, quitte à ce que la lecture attende.
- **Jamais de pause** : si la machine ne suit pas, la définition baisse (720p, puis 540p) pour la suite de la lecture. Une lecture qui suit n'est jamais touchée.

Choisissez **Jamais de pause** si les lectures converties s'arrêtent souvent pour charger, par exemple sur une petite machine.

## Conversions sur plusieurs cartes

Cette section dit quelle carte fait chaque conversion, quand le serveur en a plusieurs (carte Nvidia, carte VA-API, puce du Pixel, processeur).

- **Une seule carte** ou **Toutes les cartes**. Avec une seule carte, seule la première sert ; les autres sont montrées pour information.
- **Les chaînes trouvées** : chaque carte essayée au démarrage, avec sa charge, ses conversions en cours, sa mémoire et **Ce qu'elle fait**. **S'en servir** l'écarte ou la reprend. **Conversions au plus** limite le nombre de conversions à la fois (de 1 à 64) ; vide, c'est la place mesurée par le serveur.
- **L'ordre de préférence, à image égale** : les flèches changent l'ordre. **Revenir à l'ordre par défaut** l'annule.
- **Quand une carte est pleine** : **Garder de la place pour ce que seule une carte fait**, et **Le processeur seul quand les cartes sont pleines, s'il suit**.

Un changement vaut à partir de la prochaine conversion. Celles en cours finissent sur leur chaîne. Tant que rien n'est enregistré, la section le dit et applique les réglages par défaut.

![La section Conversions sur plusieurs cartes, avec deux chaînes](../captures/reglages-conversions-cartes.webp "Les cartes trouvées et leur ordre")

## Langue par défaut

Celle de l'écran de connexion et des nouveaux comptes. Chaque compte garde ensuite la sienne : la changer ici ne touche pas les comptes existants.

## Gardien de la bibliothèque

Le lien en bas de **Stockage du serveur** ouvre le **Gardien de la bibliothèque**. Il relit chaque fichier pour voir s'il a changé sans raison, surveille les disques, et dit ce qu'une panne coûterait.

- **Alertes** : de la plus grave à la moins grave, chacune avec ce qu'il faut faire. **Vu** la retire de la liste ; sa cause reste suivie. Pour un fichier modifié volontairement, **Accepter ce contenu** en fait la nouvelle référence.
- **Sommes de contrôle** : où en est la lecture des fichiers. Elle ne tourne jamais pendant une lecture ou une conversion. **Lancer une passe** lit tout de suite les fichiers dus.
- **Disques** : chaque disque, sa place, son état SMART quand il est lu, et **Si ce disque mourait** : les œuvres qui seraient perdues.

## Erreurs récentes

Le second lien ouvre **Erreurs récentes** : les avertissements et les erreurs du journal depuis le démarrage, regroupés par sorte, sans terminal.

- **Retrouver une référence** : collez la référence qu'une erreur a montrée à quelqu'un, pour voir les lignes de cette demande-là.
- **Détail du journal** : **Détaillé pendant 1 h** quand vous cherchez la cause d'un problème. Le journal revient seul à **Normal** au bout d'une heure.
- **Vider la liste** repart de zéro.

Plus de diagnostics, côté machine, dans le [guide d'observabilité](../operations/observability.md).

![La page Erreurs récentes, avec un avertissement](../captures/reglages-erreurs-recentes.webp "Les erreurs récentes, regroupées par sorte")

## Rapports d'erreur

Quand une erreur importante survient, une fenêtre s'ouvre pour les administrateurs : **ProtoFlix a rencontré une erreur**. Elle propose de copier son rapport pour l'équipe ProtoFlix, ou de l'envoyer si l'envoi est activé. Le rapport ne contient ni nom de fichier, ni titre, ni adresse e-mail ou IP, ni identifiant, et vous pouvez le lire avant (**Voir ce qui sera copié**). Vous pouvez aussi répondre **Plus tard**, **Ne pas envoyer** ou **Ne plus me demander**.

Le réglage est en bas de **Erreurs récentes**, section **Rapports d'erreur pour l'équipe ProtoFlix** :

1. **Envoi désactivé** ou **Envoi activé**. Désactivé, rien ne part : les rapports se copient seulement. Activé, le bouton **Envoyer le rapport** les fait partir, toujours après que vous les avez vus.
2. **Quand une erreur importante survient** : **Demander**, **Ne jamais demander**, ou, une fois l'envoi activé, **Envoyer automatiquement** (au plus une fois par heure).

Si le serveur est réglé pour ne rien envoyer (`PROTOFLIX_ERROR_REPORTS_URL=off`), seule la copie reste possible.

## Vue d'ensemble

La première page de la gestion, **Vue d'ensemble**, résume l'état du serveur : ce qui est **En lecture maintenant**, ce qui est **À traiter** (une source hors ligne, une tâche en échec, un module à configurer ou en erreur, des titres à identifier), le stockage et les bibliothèques. **Scanner toutes les bibliothèques** relance leur lecture. Les réglages, eux, sont sur les autres pages de la gestion.
