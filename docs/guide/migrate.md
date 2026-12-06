# Venir de Jellyfin ou d’Emby

ProtoFlix peut reprendre d'un serveur Jellyfin ou Emby ce que chacun a vu, où il en est et ses favoris. L'ancien serveur est seulement lu : rien n'y est écrit, et les deux peuvent tourner côte à côte le temps qu'il faut. Vous regardez d'abord un aperçu à blanc, qui n'écrit rien, puis vous importez. Plex n'est pas encore pris en charge (la page l'affiche « bientôt »).

## Ce qui vient, et ce qui ne vient pas

Ce qui vient, pour chaque utilisateur rattaché à un compte ProtoFlix :

- **Les films et épisodes vus**, et une entrée dans l'historique quand l'ancien serveur connaît la date de la dernière lecture.
- **Les positions de reprise** des films et épisodes commencés.
- **Les favoris**, qui deviennent **Ma liste**. Un épisode favori n'y a pas de place (Ma liste garde des films et des séries) : l'aperçu le compte à part.

Ce qui ne vient pas : les mots de passe (illisibles chez Jellyfin et Emby), les appareils et les sessions, les extensions et leurs réglages, la TV en direct. Les comptes eux-mêmes, les listes de lecture, les collections et les métadonnées verrouillées ne viennent pas non plus pour l'instant.

## Avant de commencer

1. **Créez vos bibliothèques dans ProtoFlix et laissez le scan finir** (voir [ajouter ses films et ses séries](library.md)). Un fichier que ProtoFlix n'a pas encore vu ne trouvera pas sa correspondance. L'aperçu peut aussi créer pour vous les bibliothèques qui manquent (voir plus bas).
2. **Créez un compte ProtoFlix pour chaque personne** dont vous voulez reprendre l'historique : invitez-les depuis **Utilisateurs** (voir [les comptes](users.md)). Un utilisateur sans compte ProtoFlix est laissé de côté.
3. **Créez une clé d'API sur l'ancien serveur**, avec un compte administrateur :
   - dans Jellyfin : Tableau de bord, Clés API, puis + ;
   - dans Emby : Tableau de bord, puis Clés API.

La clé est envoyée avec chaque lecture de l'ancien serveur. Elle n'est jamais enregistrée par ProtoFlix, ni écrite dans son journal.

## Lire l'ancien serveur

1. Menu du compte, **Gestion du serveur**, **Bibliothèques**, puis **Venir de Jellyfin ou d’Emby** en haut de la page. Sur un serveur encore vide, l'accueil propose le même lien.
2. Sous **Logiciel du serveur**, choisissez **Jellyfin** ou **Emby**.
3. **Adresse** : celle que vous ouvrez dans le navigateur, par exemple `http://192.168.1.20:8096`. C'est le serveur ProtoFlix qui la contacte : elle doit être joignable depuis sa machine.
4. **Clé d’API** : collez la clé créée plus haut.
5. Cliquez **Aperçu à blanc**.

![Le formulaire de la migration, avec le choix entre Jellyfin et Emby, l'adresse et la clé d'API](../captures/migrer-source.webp "Lire l'ancien serveur")

Si vous vous êtes trompé de logiciel, ProtoFlix le dit (« Ce serveur est un Jellyfin, pas un Emby ») et propose **Choisir Jellyfin et relancer**.

## Lire l'aperçu

L'aperçu dit « rien n'a été écrit, ni ici ni sur » l'ancien serveur. Il montre combien de films, séries et épisodes ont trouvé leur correspondance, et comment :

- **Par leur chemin** : le même fichier, au même endroit (une fois les dossiers réécrits, voir plus bas). C'est le plus sûr.
- **Par TMDB, IMDb ou TVDB** : les identifiants de l'œuvre, quand le fichier a été renommé ou déplacé.
- **Par le nom du fichier** : un nom qui n'existe qu'une fois dans le catalogue (avec la même taille, quand les deux serveurs la connaissent).
- **Sans correspondance** : la liste en bas de page donne chaque titre et le chemin où il a été cherché.

![Le résumé de l'aperçu à blanc, avec le nombre de titres retrouvés par chemin, par identifiants et par nom](../captures/migrer-apercu.webp "Ce que l'import ferait")

## Les dossiers

Jellyfin ou Emby voit souvent vos fichiers sous un autre chemin que ProtoFlix : un autre point de montage, un conteneur Docker, une autre machine. La section **Dossiers** liste chaque dossier de l'ancien serveur :

- **Trouvé dans une bibliothèque** : rien à faire.
- **Aucune bibliothèque ProtoFlix ici** : soit le chemin diffère, soit la bibliothèque n'existe pas encore.

Pour un chemin qui diffère, écrivez une réécriture : à gauche le **Chemin vu par Jellyfin** (ou **Chemin vu par Emby**), à droite le **Chemin vu par ProtoFlix**. Le serveur en propose lui-même quand c'est évident (même nom de dernier dossier) : elles portent la mention **proposé**. **Ajouter une réécriture** en ajoute une ligne. Relancez ensuite l'aperçu avec **Relancer l’aperçu**.

Pour une bibliothèque qui manque, **Créer cette bibliothèque** la crée avec le nom, le genre et les dossiers de l'ancien serveur. Attendez la fin de son scan (page **Tâches**), puis relancez l'aperçu. Une bibliothèque d'un genre que ProtoFlix ne connaît pas s'ajoute à la main, avec **Ajouter dans Bibliothèques**.

![La section Dossiers, avec un dossier réécrit et une bibliothèque à créer](../captures/migrer-dossiers.webp "Réécrire les dossiers")

## Les comptes

La section **Comptes** liste les utilisateurs de l'ancien serveur, avec pour chacun ce qui a été retrouvé : **Vus**, **En cours**, **Favoris** (par exemple « 120 sur 134 »).

- Un utilisateur qui porte le même nom qu'un compte ProtoFlix y est rattaché tout seul (« trouvé par le nom »).
- S'il n'y a qu'un administrateur sur l'ancien serveur, l'aperçu lui propose votre compte (« proposé : votre compte »).
- Pour les autres, choisissez le compte ProtoFlix dans la liste, ou **Ne pas reprendre**.

Un compte créé pendant ce temps (une invitation acceptée) apparaît dans la liste après **Relancer l’aperçu**.

![La section Comptes, avec un utilisateur rattaché par son nom et un autre laissé de côté](../captures/migrer-comptes.webp "Rattacher chaque utilisateur à un compte")

## Importer

1. Quand l'aperçu vous convient, cliquez **Importer** en bas de la page. ProtoFlix relit l'ancien serveur et écrit ce qui a trouvé sa correspondance.
2. **Import terminé** donne le nombre d'états de lecture, de lectures dans l'historique et d'œuvres ajoutées à Ma liste.

Vous pouvez relancer l'import sans risque : il n'écrit jamais deux fois la même chose, et garde ce que ProtoFlix a de plus récent. C'est utile si vous continuez à regarder sur l'ancien serveur pendant quelques jours, ou après avoir ajouté une bibliothèque ou un compte. Chaque import est inscrit au journal du serveur.

## Quand ça ne marche pas

| Message | Que faire |
|---|---|
| Jellyfin refuse cette clé d’API | Vérifiez la clé, ou créez-en une nouvelle. |
| Cette clé n’a pas les droits d’administration | Créez la clé avec un compte administrateur de l'ancien serveur. |
| Jellyfin ne répond pas à cette adresse | Vérifiez l'adresse et le port depuis la machine de ProtoFlix. Sous Docker, `localhost` désigne le conteneur, pas la machine : donnez l'adresse de la machine sur le réseau. |
| Cette adresse ne répond pas comme un serveur Jellyfin | L'adresse mène à autre chose (un autre service, une page de connexion). |
| L’adresse doit commencer par http:// ou https:// | Ajoutez `http://` ou `https://` devant l'adresse. |
| Aucun utilisateur n’a de compte ProtoFlix | Invitez les personnes depuis **Utilisateurs**, ou rattachez au moins un utilisateur à un compte. |
| Une migration est déjà en cours | Attendez la fin de la précédente. |
| Beaucoup de titres sans correspondance | Vérifiez que le scan est fini et que chaque dossier est **Trouvé dans une bibliothèque**, puis relancez l'aperçu. |
