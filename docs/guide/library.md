# Ajouter ses films et ses séries

Une bibliothèque, c'est un ou plusieurs dossiers que ProtoFlix lit pour remplir son catalogue : des films, des séries, de la musique ou des vidéos de famille. ProtoFlix lit vos fichiers sans jamais les modifier, les déplacer ni les renommer. Ce guide dit comment créer une bibliothèque, comment les nouveaux fichiers y arrivent, et comment corriger un titre mal reconnu. Pour bien nommer vos fichiers, voir [nommer ses fichiers](../media/naming.md).

## Ce qu'il faut

- Un compte administrateur.
- Des fichiers sur un disque que le serveur peut lire : disque interne, disque USB ou partage réseau monté sur la machine.
- Le compte sous lequel tourne le serveur doit avoir le droit de lire ces dossiers.

Toutes les pages de ce guide sont dans la gestion du serveur : menu du compte, **Gestion du serveur**, puis **Bibliothèques**, **À identifier** ou **Tâches** dans le menu de gauche.

## Créer une bibliothèque

1. Ouvrez **Bibliothèques**, puis **Ajouter une bibliothèque**. Sur un serveur neuf, la page propose directement les quatre genres : choisissez-en un, puis **Choisir le dossier**.
2. Choisissez ce que la bibliothèque va contenir : **Films**, **Séries**, **Musique** ou **Vidéos perso**.
3. Trouvez le dossier. L'onglet **Explorer** montre les disques du serveur, puis leurs dossiers : ouvrez le disque, puis le dossier qui contient vos fichiers. L'onglet **Saisir** sert à taper un chemin, par exemple pour un partage réseau ou un point de montage.
4. Quand le dossier est bon, ProtoFlix dit qu'il « est lisible », avec le genre de disque et le nombre d'éléments qu'il contient. Cliquez **Choisir ce dossier**.
5. Donnez un nom dans **Nom affiché dans ProtoFlix** (par défaut, le nom du genre), puis **Créer la bibliothèque**.

![Le choix du dossier dans l'assistant, avec l'explorateur des disques du serveur](../captures/bibliotheques-dossier.webp "Choisir le dossier d'une bibliothèque")

Un scan complet démarre aussitôt. La carte de la bibliothèque montre sa progression, puis le nombre d'éléments, de fichiers et la taille.

Le chemin est celui que voit le serveur. **Sous Docker**, c'est le chemin dans le conteneur (par exemple `/media/films`), après avoir déclaré vos dossiers dans `compose.yaml` : voir le [guide d'installation](../operations/deployment.md).

## Les genres de bibliothèque

- **Films** : un film par fichier ou par dossier, avec fiches, affiches et bandes-annonces.
- **Séries** : rangées par série et par saison. Les épisodes vus sont suivis, et la lecture reprend où vous en étiez.
- **Musique** : albums et artistes, d'après les tags de vos fichiers.
- **Vidéos perso** : souvenirs, captures, vidéos de famille. Aucune fiche n'est cherchée sur Internet.

Le genre décide de la façon dont les fichiers sont lus et rangés : mettez les films et les séries dans des bibliothèques séparées. Les règles de noms de chaque genre sont dans [nommer ses fichiers](../media/naming.md).

## Comment les nouveaux fichiers arrivent

Vous n'avez en général rien à faire.

- **Sur un disque local, sous Linux ou Windows**, le serveur surveille les dossiers. Un fichier ajouté, déplacé ou supprimé déclenche un scan peu après.
- **Sur un partage réseau, ou sous macOS**, il n'y a pas de surveillance. Le serveur repasse sur toutes les bibliothèques une fois par jour (la « Réconciliation complète »), et vous pouvez lancer un scan quand vous voulez.
- **Un fichier encore en cours de copie** n'entre pas tout de suite : un fichier modifié il y a moins de 2 minutes attend. La carte affiche alors « prochain passage à » une heure, et un nouveau scan passe tout seul.

Après le scan viennent l'**Analyse des fichiers** (pistes, HDR, chapitres), puis la recherche des fiches si une source de métadonnées est activée.

## Scanner à la main

Sur la carte de la bibliothèque :

- **Scanner** ne regarde que ce qui a changé. C'est le bon choix après avoir copié des fichiers sur un partage réseau.
- **Scan complet** relit tous les fichiers et marque comme disparus ceux qu'il ne trouve plus. Il demande confirmation : **Lancer le scan complet**.

Un fichier introuvable passe « absent » : il quitte le catalogue, mais n'est supprimé qu'après deux scans complets et 72 heures. S'il revient d'ici là, il retrouve son historique.

![La carte d'une bibliothèque, avec ses sources et les boutons Scanner, Scan complet et Gérer](../captures/bibliotheques-carte.webp "La carte d'une bibliothèque")

## Suivre un scan dans Tâches

La page **Tâches** montre tout ce que le serveur fait en fond : scans, analyses, recherches de fiches.

- Les étapes d'un même passage sur une bibliothèque sont regroupées sur une ligne (« Passage sur « Films » »). Ouvrez-la pour voir chaque étape.
- Les filtres **Récentes**, **Actives**, **À traiter** et **Terminées** trient la liste. **À traiter** rassemble les échecs.
- **Voir le détail** donne les tentatives et la dernière erreur. Une erreur passagère est réessayée toute seule ; une erreur définitive ne changera pas tant que sa cause n'est pas corrigée. **Relancer** remet la tâche dans la file, **Écarter** la retire de la liste.
- Les tâches que le serveur lance seul, comme la réconciliation quotidienne, sont cachées par défaut : cochez **Tâches automatiques** pour les voir.

![La page Tâches pendant le scan d'une bibliothèque](../captures/bibliotheques-taches.webp "Un scan suivi dans Tâches")

## Les sources de métadonnées

Sans source de métadonnées, ProtoFlix identifie déjà vos titres sans réseau, à partir des noms de fichiers, des dossiers et des fichiers NFO. Les sources ajoutent ce que vos fichiers ne disent pas : résumés, genres, affiches, pochettes. TMDB est intégré ; MusicBrainz s'allume en bas de la page **Bibliothèques**, section **Sources de métadonnées**.

- **TMDB (films et séries)** est intégré à ProtoFlix : il n'y a rien à régler et aucune clé à fournir. Les fiches sont dans la langue du serveur. Les NFO restent prioritaires. Une bande-annonce n'est chargée depuis YouTube que si le spectateur l'a accepté. Son panneau n'apparaît dans la section que s'il est éteint, ou s'il a un problème. Seule une version compilée depuis les sources, qui n'a pas de clé, demande la vôtre.
- **MusicBrainz (musique)** est gratuit et sans clé. Il complète les albums dont les fichiers ne disent pas tout (une pochette, une année), au plus un album par seconde.

Ce qui sort du serveur : seulement des informations sur les œuvres (titre, année, identifiants), jamais sur les comptes ni sur ce qu'ils regardent. La musique de « Ma bibliothèque » n'est jamais envoyée à MusicBrainz. Le serveur contacte `api.themoviedb.org` et `image.tmdb.org` pour TMDB, `musicbrainz.org` et `coverartarchive.org` pour MusicBrainz. Les images sont gardées en cache sur le serveur. Les fiches et les images de TMDB sont redemandées tous les cinq mois ; ce que vous avez corrigé ne change pas.

**Oublier les réglages…** efface les réglages d'une source (désactivez-la d'abord). Les fiches et les images déjà obtenues restent.

![La section Sources de métadonnées avec MusicBrainz](../captures/bibliotheques-sources-metadonnees.webp "Les sources de métadonnées")

## Corriger un titre mal reconnu

Quand TMDB hésite (sous le seuil de confiance) ou ne trouve rien, le serveur n'applique rien sans vous : le titre attend dans **À identifier**. Le menu de gauche et la carte de la bibliothèque disent combien il en reste.

1. Ouvrez **À identifier**. Chaque titre montre ce que ProtoFlix a lu du fichier, et les **Fiches possibles** avec leur taux de confiance.
2. Si la bonne fiche est là, cliquez **Choisir**.
3. Sinon, tapez un autre titre dans le champ de recherche, puis **Chercher**. Essayez le titre original, ou sans l'année.
4. Vous connaissez la fiche exacte : collez son lien `themoviedb.org` dans le même champ, le bouton devient **Rapprocher TMDB** suivi du numéro.
5. **Laisser tel quel** garde le nom actuel et sort le titre de la file.

![La page À identifier avec un titre et ses fiches possibles](../captures/bibliotheques-identifier.webp "Choisir la bonne fiche")

Pour un titre déjà identifié dont une valeur est fausse (titre, année, genres, résumé, âge minimum), ouvrez sa page, puis le bouton **Corriger la fiche**. Chaque valeur modifiée est verrouillée : elle l'emporte sur les NFO et sur TMDB, et aucun scan ne la réécrit. **Revenir à l’automatique** la rend aux fichiers ou au fournisseur.

## Gérer une bibliothèque

**Gérer**, sur la carte, ouvre les réglages :

- **Renommer** la bibliothèque.
- **Ajouter un dossier…** : une bibliothèque peut réunir plusieurs dossiers, sur plusieurs disques. Retirer un dossier sort ses titres du catalogue sans rien effacer du disque.
- **Ouverte aux téléchargements** : les comptes autorisés à télécharger peuvent y ajouter des fichiers.
- **Images de la barre de lecture** : l'image de la scène visée au survol de la barre. Pour les fabriquer, le serveur relit chaque fichier en entier, en fond : sur une grande bibliothèque ou un petit serveur, cela peut prendre des heures.
- **Retirer la bibliothèque…** la retire de ProtoFlix. Aucun fichier n'est touché sur le disque.

## Quand un scan s'arrête

| Message | Que faire |
|---|---|
| Source hors ligne | Le disque ou le partage ne répond pas. Ses titres restent au catalogue, marqués indisponibles, et rien n'est supprimé. Rebranchez ou remontez le disque. |
| Scan arrêté pour protéger la bibliothèque (le dossier ne liste plus aucun fichier) | Le disque n'est probablement pas monté : rien n'a été modifié. Si vous l'avez vraiment vidé, **Forcer le scan…**. |
| Scan arrêté pour protéger la bibliothèque (plus de la moitié des fichiers ont disparu) | Vérifiez le disque ou le partage. Si les fichiers ont vraiment été retirés, **Forcer le scan…**. |
| Le compte du serveur n'a pas les droits de lecture | Donnez le droit de lecture sur le dossier au compte du serveur, puis **Scanner**. |
| Un titre manque après le scan | Vérifiez le nom du fichier et de son dossier avec [nommer ses fichiers](../media/naming.md), puis **Scanner**. |
