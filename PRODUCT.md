# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

Le client web vise les navigateurs desktop (souris et clavier). Mobile, tablette et TV seront couverts par des applications natives dédiées, pas par ce client : pas de fonctions propres au tactile ni de navigation à la télécommande (10 pieds) à prévoir ici (les applications natives sont dans `apps/` : `tv/` pour Android TV, `mobile/` et `mobile-android/` pour le téléphone, `core/` pour le code partagé ; plans dans `docs/tv/` et `docs/mobile/`). Il reste cependant présentable sur un téléphone ou une tablette : la mise en page s'adapte (barre d'onglets en bas sur téléphone, rien qui déborde, rien qui dépende du survol).

Le **site public** (vitrine, espace auteur, espace de gestion) est aussi du web, lu autant sur téléphone que sur ordinateur.

## Stack

- Client web : React 19, Vite, TypeScript, CSS Modules (`web/`).
- Site public : React + Vite comme `web/` (choix de l'utilisateur, 2026-11-08), dans `site/`. Le prototype de la page d'accueil (`site/web/`, HTML et JavaScript sans framework) est à porter sur cette base.

## Users

- **Administrateurs de serveur** : des personnes qui installent ProtoFlix sur leur propre matériel (mini-PC, serveur domestique, machine reliée à un NAS ou VM ; Linux en priorité) pour un foyer ou un cercle d'amis. Elles ajoutent des bibliothèques, surveillent l'état des stockages, comprennent pourquoi une lecture est transcodée et corrigent les métadonnées ambiguës.
- **Spectateurs** : les membres du foyer, amis et proches invités par l'administrateur, chacun avec son profil. Ils parcourent une bibliothèque personnelle (films, séries, musique), reprennent une lecture en cours et lancent un titre, chez eux ou à distance.

Le site public ajoute trois publics :

- **Futurs administrateurs** : des auto-hébergeurs qui comparent avec Jellyfin, Plex ou Emby et viennent installer ProtoFlix.
- **Auteurs de modules** : ils créent un compte, envoient un module et suivent sa relecture.
- **Le relecteur** (aujourd'hui, le propriétaire du projet) : il gère la file des soumissions, publie et retire des modules depuis un espace de gestion.

ProtoFlix est un **produit distribué**, auto-hébergé comme Jellyfin ou Emby : il est installé et exploité par d'autres personnes que ses auteurs, **pour leur usage personnel**. Chaque parcours doit fonctionner pour un administrateur qui n'a jamais échangé avec l'équipe.

**Usage personnel uniquement.** Un administrateur partage sa bibliothèque avec son foyer et ses proches. Il n'a pas le droit d'en faire un service commercial : pas de vente d'abonnements, pas d'accès payant, pas de revente du service à des tiers.

## Product Purpose

ProtoFlix est un serveur multimédia propriétaire et auto-hébergeable, avec ses clients. Il catalogue une bibliothèque personnelle (films, séries, épisodes, vidéos personnelles, musique à terme) et la diffuse vers des clients variés, en local comme à distance.

La TV en direct est servie par le serveur : les chaînes d'une Freebox en multiposte ou de listes IPTV, avec leur guide des programmes. Les limites de la source sont dites telles quelles (par exemple, les chaînes que Free ne partage pas en multiposte).

La musique est conçue dans le client web, sur des données de démonstration : artistes et albums fictifs. Sa partie serveur n'existe pas encore. Tant qu'elle n'est pas livrée, aucune capacité audio n'est présentée comme validée, et un serveur ne l'affiche pas.

Il existe pour offrir un niveau de qualité de lecture, de compatibilité, de fiabilité et d'administration supérieur aux serveurs généralistes comme Jellyfin ou Emby. Cette réussite se mesure, elle ne se proclame pas :
- démarrage de lecture rapide et régulier ;
- bon choix entre lecture directe, remux et transcodage ;
- image et son préservés ;
- bibliothèque qui résiste aux renommages, aux déplacements et aux pannes de stockage.

## Positioning

- **Une lecture expliquée.** Chaque lecture produit un plan inspectable : ce qui est lu tel quel, ce qui est copié dans un autre conteneur, ce qui est réencodé, et pourquoi (codec, conteneur, débit, sous-titres, HDR, limites réseau). L'administrateur voit la raison, pas seulement le résultat.
- **Des capacités honnêtes.** Un codec, une accélération matérielle, un format HDR ou un passthrough audio n'est affiché comme supporté qu'après avoir été testé. Détecté, expérimental et validé sont des états distincts, et l'interface ne les confond pas.
- **Une bibliothèque qui ne disparaît pas.** Un disque ou un NAS hors ligne ne fait jamais disparaître ses titres. Absent, injoignable, accès refusé et supprimé sont des états distincts, et une suppression doit être confirmée.
- **Des comparaisons reproductibles.** Toute affirmation de supériorité sur Jellyfin ou Emby doit venir d'un protocole de test publié : mêmes fichiers, mêmes appareils, mêmes conditions réseau.

## Operating Context

- **Déploiement** : service Linux natif (systemd) ou Docker Compose, généralement derrière un reverse proxy pour l'accès distant.
- **Stockage** : disques locaux et montages SMB/NFS gérés par le système.
- **Backend** : monolithe modulaire en Go (rôles serveur, worker et scanner), avec SQLite embarqué comme source de vérité (ADR 0019, qui remplace PostgreSQL), FFmpeg comme moteur média initial et OpenTelemetry pour l'observabilité. Voir `PROMPT_ARCHITECTURE_BACKEND_MEDIA_PLATFORM.md`.
- **Contrat client** : les clients passent par une API REST versionnée décrite en OpenAPI, plus des flux SSE ou WebSocket seulement là où le temps réel se justifie. Plusieurs clients indépendants (web, mobile, TV) partagent ce contrat.
- **Tâches courantes de l'administrateur** :
  - ajouter une bibliothèque et suivre son scan ;
  - trancher les correspondances de métadonnées ambiguës ;
  - suivre les lectures en cours et les raisons de transcodage ;
  - relancer les tâches en échec ;
  - vérifier l'accélération matérielle et les quotas de stockage.
- **Tâches courantes du spectateur** :
  - parcourir par catégorie ;
  - reprendre une lecture ;
  - choisir un titre et le lancer ;
  - changer de piste audio ou de sous-titres.

## Capabilities and Constraints

- **Client web** : React 19, Vite, TypeScript et CSS Modules, dans `web/`. Avec un serveur et une session ouverte, il n'affiche que ce que le serveur renvoie ; sans serveur, il tourne sur des données de démonstration (`web/src/data/`). Ses modèles de vue reprennent le domaine du backend (session de lecture, tâche, source de bibliothèque, modes de lecture).
- **Langues** : multilingue dès la V1, avec au minimum le français et l'anglais. Tous les textes d'interface sont externalisés ; aucune chaîne n'est écrite en dur dans les composants. La liste des langues au-delà de FR/EN reste ouverte.
- **Utilisateurs et profils** : plusieurs utilisateurs et profils, avec des rôles (administrateur, utilisateur, profil enfant). Les permissions sont vérifiées côté serveur pour chaque objet, jamais en se contentant de masquer des éléments dans l'interface.
- **Identifiants et chemins** : les identifiants sont opaques. Les chemins système bruts n'apparaissent que dans les vues d'administration.
- **Métadonnées** : les fournisseurs sont des adaptateurs interchangeables. Les corrections manuelles sont protégées de l'écrasement automatique. Les correspondances ambiguës attendent une validation humaine au lieu d'être appliquées d'office.
- **Vocabulaire média** : lecture directe (Direct Play), remux, transcodage, plan de lecture, édition, version, fichier, piste, source de bibliothèque.
- **Usage personnel, non commercial** : les conditions d'utilisation interdisent d'exploiter un serveur ProtoFlix commercialement (abonnements, accès payant, revente). Le produit ne contient donc aucune fonction de facturation, d'abonnement ou de paiement entre l'administrateur et ses utilisateurs, et l'interface ne doit pas en suggérer.
- **Applications natives** : Android TV et Android (téléphone) en Kotlin dans `apps/`, sur le même contrat d'API ; iOS prévu (ADR 0033).
- **Modules** : fonctions facultatives activées par l'administrateur (ADR 0022). Les modules téléchargeables sont des programmes séparés, signés et confinés (Landlock, seccomp), distribués par le dépôt signé `modules.klarvi.fr` et mis à jour un par un (ADR 0024). Un module montre ce qu'il contacte avant son activation. Un catalogue communautaire, alimenté par des auteurs extérieurs après vérification et relecture, est prévu (`docs/design/plan-createur-de-modules.md`).
- **Encore indécis** :
  - le texte exact de la licence de ProtoFlix, qui sera gratuit (décision du 2026-11-07) ;
  - le fournisseur de métadonnées livré avec le produit, compte tenu de ses conditions d'usage commercial ;
  - les combinaisons GPU, pilotes et encodeurs officiellement supportées ;
  - la liste des langues au-delà de FR/EN.

## Brand Commitments

- **Nom** : ProtoFlix, en un seul mot, « Proto » en blanc et « Flix » en rouge.
- **Logo** : un triangle « lecture » rouge, accompagné du mot ProtoFlix.
- **Maquette de référence** : `maquette.png` est le point de départ validé de l'accueil spectateur. On y trouve un rail d'icônes à gauche, un bandeau « À la une », une rangée « Reprendre la lecture » et des tuiles Films, Séries, TV et Musique.

## Evidence on Hand

- **Maquette de référence** : `maquette.png`.
- **Brief d'architecture** : `PROMPT_ARCHITECTURE_BACKEND_MEDIA_PLATFORM.md`.
- **Visuels de démonstration** : fonds, logos-titres et affiches issus de TMDB, dans `web/public/media/` et générés par `web/scripts/fetch-demo-media.mjs`. Ils servent **uniquement au développement local**, appartiennent à leurs ayants droit et ne doivent ni être livrés avec le produit ni figurer dans des supports publics.
- **Pas encore disponible** : aucun utilisateur réel, témoignage, client, benchmark, résultat de matrice de compatibilité ou chiffre de performance. Les travaux futurs ne doivent rien inventer de tout cela.

## Product Principles

1. **Prouver avant d'afficher.** Une fonctionnalité, un format ou un chiffre de performance n'apparaît dans l'interface que dans la mesure où il a été testé, et son statut (validé, expérimental, non supporté) est visible.
2. **La qualité d'origine par défaut, chaque compromis expliqué.** Ne jamais réencoder sans raison, et toujours montrer cette raison à qui en a besoin.
3. **La bibliothèque est sacrée.** Aucune action ni panne ne fait perdre en silence des titres, un historique de lecture ou des corrections manuelles.
4. **Conçu pour le serveur de quelqu'un d'autre.** L'installation, les diagnostics et les messages d'erreur doivent être compréhensibles par un administrateur qui n'a jamais lu le code.
5. **Un serveur personnel, pas une plateforme commerciale.** ProtoFlix sert à partager sa propre bibliothèque avec ses proches. Aucune fonctionnalité ne facilite la monétisation de l'accès par l'administrateur.
6. **Un contrat, plusieurs clients.** Le client web suit la même API et les mêmes règles de lecture que les futures applications natives, sans comportement propre au web.

## Accessibility & Inclusion

- **Clavier** : le client web est entièrement utilisable au clavier, avec un focus visible.
- **Animations réduites** : quand le système demande moins d'animations, l'interface les réduit au lieu de casser.
- **Sous-titres et audio** : le choix des sous-titres et des pistes audio est une fonctionnalité de premier plan, car il compte pour les personnes sourdes ou malentendantes et pour celles qui ne parlent pas la langue d'origine.
- **Textes** : les traductions doivent avoir de la place pour s'allonger (l'allemand, par exemple).
