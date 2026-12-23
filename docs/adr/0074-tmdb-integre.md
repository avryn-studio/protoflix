# ADR 0074 — TMDB intégré, sans clé à fournir

- **Statut** : accepté dans son principe par le propriétaire (2026-12-21) ; codé. **La clé du projet reste à créer par le propriétaire.**
- **Date** : 2026-12-22
- **Remplace**, pour TMDB seulement : ADR 0016 (« désactivé par défaut, avec la clé de l'administrateur »).

## Contexte

Un serveur neuf n'avait ni affiches ni résumés tant que l'administrateur n'avait pas créé un compte chez TMDB, demandé une clé et trouvé où la coller. Demande du propriétaire : « intégrer TMDB de base dans protoflix, sans module & sans clé API, il faut que tout soit intégré comme Jellyfin ».

## Décision

1. **Une version officielle porte la clé TMDB du projet.** `buildinfo.TMDBKey` est posé à la fabrication (`-ldflags -X`), comme les clés de mise à jour. Avec elle, TMDB est en marche dès le premier démarrage et ne demande rien.
2. **La clé n'est jamais dans les sources.** Elle est lue dans `~/.protoflix/tmdb.key` par `deploy/package/tmdb-key.sh`. L'image Docker la reçoit comme secret de fabrication, pas comme `ARG`, pour ne pas la laisser dans son historique. `publish.sh` refuse de publier sans elle.
3. **Une version compilée depuis les sources** n'a pas de clé : TMDB y reste éteint et demande celle de l'administrateur, comme avant.
4. **Rien à régler** (demande du propriétaire, 2026-12-22). Avec la clé du projet, TMDB n'a plus aucun réglage : ni clé, ni langue, ni bandes-annonces. Ce qu'une version précédente avait gardé n'est plus lu. Son panneau ne paraît, dans les bibliothèques, que s'il est éteint ou en erreur ; un serveur où il l'avait éteint le reste, et le panneau permet de le rallumer. Il n'y a plus d'étape TMDB dans les premiers pas. L'API garde `PATCH … { enabled }`. Un module installé pour tenir ce rôle passe avant la clé du projet.
5. **Les fiches suivent la langue du serveur.** Elle se règle après le premier démarrage : le client la relit avant chaque recherche.

## Ce que cela change pour la vie privée

Le serveur contacte `api.themoviedb.org` et `image.tmdb.org` sans qu'on l'ait demandé. Partent le titre, l'année et les identifiants des œuvres, et l'adresse du serveur. Jamais les comptes, ni ce qu'ils regardent, ni le contenu des espaces privés. Les appareils ne contactent toujours pas TMDB : les images passent par le serveur.

## Limites

- **La clé se lit dans le programme** par qui le veut, comme dans tout logiciel qui en embarque une. Elle ne donne accès qu'à des fiches publiques. TMDB peut la couper : la page des bibliothèques dit alors que la clé est refusée, et il faut une nouvelle version avec une autre clé.
- **Conditions de TMDB** : l'usage gratuit est réservé aux projets non commerciaux et demande la mention « This product uses TMDB and the TMDB APIs but is not endorsed, certified, or otherwise approved by TMDB », avec leur logo, sans le modifier et plus discret que le nôtre. Les deux sont en bas de la page Compte et des sources de métadonnées sur le site, dans le panneau du compte au téléphone, et dans Paramètres, À propos à la TV. Si ProtoFlix devient commercial, il faudra un accord. À relire par le propriétaire au moment de créer la clé.
- **Rien n'est gardé plus de six mois**, comme le demandent ces conditions. Une œuvre rapprochée et ses images sont redemandées au bout de cinq mois (`catalog.RefreshAfter`), par la tâche de chaque jour ; les valeurs corrigées à la main ne bougent pas. L'ancienne image reste servie pendant qu'on la redemande. Ce qui concerne une personne ou une saga que personne n'a rouverte est oublié à six mois, comme les images que personne n'a demandées. **Exceptions assumées :** un serveur coupé de TMDB, ou dont l'administrateur a éteint TMDB, garde ses fiches et ses images affichées plutôt que de vider la bibliothèque ; une œuvre que TMDB a retirée garde aussi sa dernière fiche.
- Environ quatre demandes par seconde et par serveur, comme avant.
- L'étude ne couvre pas TheTVDB ni les images de fanart.tv.
