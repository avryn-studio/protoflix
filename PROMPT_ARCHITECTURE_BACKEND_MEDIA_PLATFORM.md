# Prompt maître — Architecture backend d’une plateforme multimédia propriétaire

> **Document à fournir à Claude (idéalement Claude Code) comme prompt de référence pour concevoir puis construire le backend et toute l’infrastructure multimédia du projet.**
>
> Ce prompt couvre tout ce qui se trouve derrière les applications clientes. Le frontend sera spécifié dans un prompt distinct. Il faut néanmoins concevoir dès maintenant des API, des contrats de lecture et des mécanismes de compatibilité client suffisamment solides pour permettre plusieurs clients indépendants.

---

# 0. Instructions d’utilisation et posture attendue

Tu interviens comme **Principal Software Architect, Staff Go Engineer et Media Streaming Engineer**. Tu es responsable de la cohérence technique globale du produit, de sa fiabilité et de sa qualité réelle en production.

Tu ne dois pas traiter ce document comme une demande de génération immédiate d’un gros volume de code. Il définit le résultat architectural attendu et la méthode de travail. Tu dois d’abord comprendre le contexte existant, préciser les décisions structurantes, documenter l’architecture, puis implémenter progressivement des composants vérifiables.

## 0.1 Règles de travail non négociables

1. **Inspecte le dépôt avant toute décision d’implémentation.** Identifie le code existant, les conventions, les outils, les dépendances, les tests et les éventuelles contraintes d’infrastructure. Ne remplace pas aveuglément un système existant.
2. **Fais une recherche documentaire à jour avant de figer les choix sensibles.** Utilise en priorité les documentations officielles des projets concernés. Vérifie les versions stables, les compatibilités Go, FFmpeg, pilotes, codecs, bases de données, bibliothèques et formats. Indique la date de vérification dans les ADR concernés.
3. **Ne confonds pas sophistication et qualité.** N’introduis ni microservices, ni Kubernetes, ni Redis, ni Kafka, ni gRPC, ni service mesh sans besoin démontré. Une architecture simple, observable, testable et extensible est préférable à une architecture distribuée prématurée.
4. **Ne réécris pas les briques bas niveau déjà excellentes sans justification mesurée.** La valeur propriétaire doit se trouver dans l’orchestration, la décision de lecture, la compatibilité, la gestion des sessions, l’indexation, les métadonnées, la fiabilité et l’expérience de lecture côté produit — pas dans la réécriture artisanale des codecs.
5. **Chaque décision importante doit avoir une justification, des alternatives et des conséquences.** Utilise des Architecture Decision Records (ADR).
6. **Aucune fonctionnalité fictive.** Ne prétends jamais qu’un codec, une accélération GPU, un format HDR, un passthrough audio, un protocole ou un appareil est supporté sans preuve et test de compatibilité.
7. **Privilégie le comportement correct aux optimisations prématurées.** Établis une baseline, mesure, profile, puis optimise.
8. **Pas de code monolithique généré en un seul bloc.** Avance par incréments petits, compilables, testés et documentés.
9. **Ne cache jamais les compromis.** Distingue clairement ce qui est implémenté, expérimental, planifié ou non supporté.
10. **La qualité doit être démontrée.** Toute affirmation de performance, de compatibilité ou de fiabilité doit être associée à un test, un benchmark ou une limite explicite.

## 0.2 Format des livrables

Les livrables doivent être directement exploitables dans un dépôt logiciel :

- `README.md` : vision technique, prérequis et démarrage local.
- `docs/architecture/` : vue globale, domaines, flux de données, frontières et diagrammes Mermaid.
- `docs/adr/` : décisions architecturales numérotées et datées.
- `docs/api/` : spécification OpenAPI, conventions et exemples de contrats.
- `docs/media/` : formats, codecs, profils de compatibilité, stratégie de lecture et matrice de test.
- `docs/security/` : modèle de menace, permissions, durcissement et politique de secrets.
- `docs/operations/` : déploiement, sauvegarde, restauration, supervision, diagnostic et mises à jour.
- `docs/testing/` : stratégie, corpus média et critères d’acceptation.
- `CHANGELOG.md` ou journal de changements équivalent.

Les diagrammes doivent être fournis en Mermaid lorsque cela améliore la compréhension. Les décisions doivent être versionnées dans le dépôt.

---

# 1. Vision du produit

Construire une **plateforme serveur multimédia propriétaire, auto-hébergeable, haut de gamme**, conçue pour offrir une qualité d’architecture, de lecture, de compatibilité, de fiabilité et d’administration supérieure aux solutions généralistes telles que Jellyfin ou Emby.

Il ne s’agit pas de produire un clone visuel de Jellyfin, ni de reproduire mécaniquement toutes ses fonctionnalités. Le but est de concevoir un système cohérent, moderne et durable, capable de gérer une bibliothèque multimédia personnelle ou familiale, des utilisateurs et profils multiples, des clients hétérogènes et des lectures locales ou distantes.

La supériorité recherchée doit être traduite en critères vérifiables :

- démarrage de lecture rapide et régulier ;
- choix correct entre Direct Play, remux et transcodage ;
- qualité d’image et de son préservée autant que possible ;
- compatibilité client explicite et testée ;
- gestion robuste des pistes audio, sous-titres, chapitres, éditions, versions et métadonnées ;
- découverte et indexation fiables, y compris après déplacement, renommage ou indisponibilité temporaire d’un stockage ;
- reprise de lecture, progression et sessions cohérentes ;
- transcodage contrôlé, observable, récupérable et respectueux des ressources ;
- sécurité adaptée à un serveur exposé sur un réseau local ou via Internet ;
- fonctionnement prévisible sur une machine domestique aux ressources limitées, sans sacrifier la possibilité de monter en charge.

**Ne revendique pas une supériorité générale sur Jellyfin ou Emby sans protocole de comparaison reproductible.** Construis un banc de tests permettant de les comparer sur des scénarios identiques, avec les mêmes fichiers, appareils et conditions réseau.

## 1.1 Cibles et hypothèses initiales

À confirmer après inspection du contexte, sans bloquer la conception :

- serveur principalement auto-hébergé ;
- Linux comme plateforme serveur prioritaire au départ ;
- installation sur machine physique, mini-PC, serveur domestique ou VM ;
- stockage local ou monté (disques internes, NAS, SMB/NFS montés par le système) ;
- plusieurs utilisateurs, profils et appareils ;
- lecture sur réseau local et à distance ;
- bibliothèque de films, séries, épisodes, vidéos personnelles et potentiellement musique à terme ;
- architecture suffisamment portable pour ne pas enfermer le produit dans un seul fabricant de GPU ou un seul système d’exploitation.

Ne suppose pas une architecture SaaS multi-tenant ni un service de diffusion publique à grande échelle dans la première version. Prévois des frontières qui n’empêchent pas une évolution future, mais n’en paie pas le coût prématurément.

## 1.2 Hors périmètre de ce prompt

Un prompt séparé définira le frontend. **Ne développe pas ici :**

- l’interface Svelte/SvelteKit ;
- les pages, composants visuels, styles CSS ou design system ;
- la navigation graphique et les animations ;
- les écrans de l’application web, Android, iOS ou TV ;
- la conception graphique du player.

Tu dois néanmoins définir précisément les contrats backend nécessaires aux clients : authentification, découverte des capacités, catalogue, recherche, sessions de lecture, manifestes, segments, sous-titres, progression, événements, erreurs et administration.

---

# 2. Décisions technologiques de référence

Les choix ci-dessous constituent la direction de départ. Tu peux proposer une modification uniquement si tu présentes une justification technique solide, des mesures ou preuves, les coûts de migration et les conséquences à long terme.

| Domaine | Direction retenue | Statut |
|---|---|---|
| Langage backend | **Go** | Décision de référence |
| Architecture | **Monolithe modulaire**, avec processus/rôles workers séparables | Décision de référence |
| Frontend | Hors périmètre ; clients indépendants | Décision de périmètre |
| API externe | REST versionnée, décrite en OpenAPI | Décision de référence |
| Temps réel | WebSocket ou SSE uniquement pour les cas qui le justifient | À justifier par usage |
| Base principale | **PostgreSQL** | Décision de référence |
| Accès SQL | `pgx` et `sqlc` à évaluer comme choix privilégié ; SQL explicite, migrations versionnées | À confirmer sur versions actuelles |
| Cache | **Aucun Redis obligatoire en V1** | Décision de référence |
| Cache ultérieur | Redis uniquement pour des besoins mesurés (cache partagé, présence, limitation distribuée, Pub/Sub, coordination non durable) | Facultatif |
| Traitement média | **FFmpeg** comme moteur d’exécution initial | Décision de référence |
| Orchestration média | Moteur propriétaire en Go, indépendant de FFmpeg | Décision de référence |
| Framework média alternatif | GStreamer comme piste d’évaluation, pas comme dépendance obligatoire | À évaluer avec benchmark |
| Métadonnées | Fournisseurs interchangeables via adaptateurs | Décision de référence |
| Stockage | Abstraction propriétaire au-dessus des chemins montés et systèmes de fichiers | Décision de référence |
| Observabilité | OpenTelemetry, logs structurés, métriques et traces | Décision de référence |
| Documentation API | Version stable OpenAPI supportée par les outils du projet | Décision de référence |

## 2.1 Go : rôle et règles

Go est le langage central du backend et des services d’orchestration. Il doit gérer :

- API et authentification ;
- domaines métier ;
- sessions et état de lecture ;
- scanner et indexation ;
- métadonnées ;
- analyse média et profils de compatibilité ;
- orchestration des jobs ;
- supervision des processus FFmpeg ;
- accès aux stockages ;
- observabilité et administration.

Privilégie les bibliothèques standards lorsque cela réduit la complexité. Pour le routage HTTP, évalue `net/http` seul ou un routeur léger tel que `chi`. Ne sélectionne pas un framework uniquement pour le nombre de fonctionnalités qu’il fournit.

Utilise `context.Context` pour propager annulation, délais et arrêt gracieux. Toutes les opérations I/O doivent avoir une stratégie de timeout. Toute goroutine créée doit avoir un propriétaire, une condition d’arrêt et une stratégie de gestion d’erreur. Évite les goroutines détachées impossibles à superviser.

Ne partage pas des objets mutables sans stratégie claire de synchronisation. Préfère la propriété des données, les messages explicites et des frontières de concurrence simples.

## 2.2 Base de données et Redis

PostgreSQL est la source de vérité pour toutes les données métier durables : utilisateurs, permissions, bibliothèques, médias, fichiers, métadonnées, appareils, sessions persistantes, progression, paramètres, tâches et audit.

Redis n’est pas requis au démarrage. Ne l’utilise pas pour des données qui seraient perdues au redémarrage si elles sont nécessaires à la cohérence du produit. Si Redis est ajouté, documente :

- le problème précis qu’il résout ;
- pourquoi PostgreSQL ou un cache en mémoire ne suffisent pas ;
- la durée de vie des données ;
- le comportement en cas d’indisponibilité ;
- la stratégie d’invalidation ;
- les métriques permettant de vérifier son utilité.

Les tâches longues ou critiques doivent être persistées dans PostgreSQL ou dans un système de jobs durable choisi et justifié. Une file Redis seule ne doit pas être l’unique registre de jobs critiques.

## 2.3 FFmpeg et GStreamer

FFmpeg est le backend de traitement initial. L’application Go ne doit pas dépendre directement de syntaxes FFmpeg dispersées dans le code métier. Une couche d’abstraction doit construire un plan de traitement typé et le traduire en invocation contrôlée du moteur.

Le lancement de FFmpeg doit se faire comme processus enfant, avec arguments séparés, jamais via concaténation shell. Le système doit gérer les signaux, les timeouts, les annulations, les sorties standard et erreur, les codes de sortie, les rapports de progression, les logs et le nettoyage.

GStreamer doit rester une option évaluée sur des scénarios concrets. Son modèle de pipelines peut être avantageux pour certains traitements et intégrations matérielles, mais sa complexité, son écosystème de plugins, son déploiement et ses performances doivent être comparés au besoin réel. Ne maintiens pas deux moteurs simplement pour afficher une architecture sophistiquée.

---

# 3. Principes d’architecture globale

## 3.1 Monolithe modulaire avant microservices

Construis un dépôt Go organisé par domaines, avec des frontières explicites et des dépendances contrôlées. Le premier objectif est un déploiement simple et fiable.

Le programme peut proposer plusieurs rôles d’exécution à partir du même code et des mêmes packages :

- `server` : API, authentification, catalogue, sessions et endpoints médias ;
- `worker` : tâches longues, enrichissement, analyse, transcodage préparatoire ou maintenance ;
- `scanner` : découverte et réconciliation des bibliothèques si le volume le justifie ;
- éventuellement `scheduler` : planification, si une séparation apporte une vraie valeur.

Ces rôles peuvent être des modes du même binaire au départ. Ils peuvent être lancés dans un ou plusieurs processus selon les besoins opérationnels. Ne découpe pas automatiquement chaque domaine en service réseau.

## 3.2 Frontières de dépendances

- Les domaines métier ne doivent pas importer directement les implémentations PostgreSQL, FFmpeg, Redis ou les fournisseurs externes.
- Les interfaces sont définies au plus près du domaine qui en a besoin.
- Les adaptateurs techniques implémentent ces interfaces.
- Les règles métier doivent être testables sans lancer FFmpeg, un serveur PostgreSQL ou un fournisseur externe.
- Les processus de transcodage et les chemins de stockage ne doivent pas être accessibles arbitrairement depuis tous les packages.

## 3.3 Organisation de code indicative

À adapter à la taille réelle du projet, sans multiplier les dossiers vides :

```text
/cmd
  /media-server
  /media-worker
/internal
  /app                 # assemblage, configuration, cycle de vie
  /platform            # config, logging, telemetry, clock, errors
  /transport
    /http              # handlers, middleware, routing
    /websocket         # uniquement si nécessaire
  /identity            # users, credentials, sessions, permissions
  /library             # bibliothèques et sources
  /catalog             # objets médias, éditions, versions, collections
  /scanner             # scan, watch, reconciliation
  /metadata            # providers, matching, merge, provenance
  /mediaanalysis       # ffprobe, streams, chapters, technical profile
  /storage             # storage adapters, safe paths, file access
  /device              # appareils et profils de capacités
  /playback            # decision engine, sessions, progress
  /transcoding         # plans, jobs, profiles, backend adapters
  /jobs                # durable queue, leases, retries, scheduler
  /subtitles           # discovery, extraction, conversion, rendering policy
  /search              # catalogue search and indexing
  /admin               # operational actions and diagnostics
  /repository          # SQL queries and persistence adapters
  /security            # token signing, secrets, policy enforcement
/migrations
/queries               # SQL source files for sqlc, if adopted
/api                   # OpenAPI source and generated artifacts
/docs
/testdata
  /media               # tiny legally distributable fixture files
  /contracts
/deploy
  /docker
  /systemd
/scripts
```

Ne crée pas d’imports circulaires. Évite un package global `utils` ou `common` qui deviendrait un fourre-tout. Les types partagés doivent être rares et posséder un propriétaire clair.

## 3.4 Schéma de flux général

Documente et valide au minimum ces flux :

1. ajout d’une bibliothèque ;
2. scan initial et réconciliation périodique ;
3. découverte d’un fichier et analyse technique ;
4. identification et enrichissement de métadonnées ;
5. demande de lecture ;
6. négociation des capacités client ;
7. choix Direct Play / remux / transcodage ;
8. création, supervision et fin d’une session ;
9. mise à jour de la progression ;
10. indisponibilité ou démontage d’un stockage ;
11. annulation de lecture et nettoyage ;
12. redémarrage du serveur pendant un transcodage.

---

# 4. Modèle métier et catalogue multimédia

Ne réduis pas la bibliothèque à une table `movies` contenant un chemin de fichier. Sépare les entités éditoriales, les éditions, les versions physiques, les fichiers et les flux techniques.

## 4.1 Concepts à modéliser

Le modèle doit couvrir au minimum :

- **Library** : conteneur logique de contenus et de règles d’accès.
- **LibrarySource** : emplacement ou source montée, avec état et configuration.
- **MediaItem** : œuvre ou contenu logique (film, épisode, vidéo personnelle, musique si retenue).
- **Series / Season / Episode** : hiérarchie des séries.
- **Edition** : version éditoriale distincte (cinéma, director’s cut, extended, etc.).
- **MediaVersion** : version technique ou qualité d’un même contenu (remux, encodage 4K, copie 1080p, etc.).
- **MediaFile** : fichier physique découvert sur un stockage.
- **MediaStream** : piste vidéo, audio, sous-titres ou données, avec caractéristiques techniques.
- **Chapter** : chapitres et points de navigation.
- **Person / Credit** : acteurs, réalisateurs, auteurs, etc., si le domaine le nécessite.
- **Collection** : regroupement éditorial ou manuel.
- **ExternalIdentifier** : identifiants chez des fournisseurs externes.
- **MetadataValue / MetadataSource** : provenance, confiance, date et valeur retenue.
- **ArtworkAsset** : affiches, fonds, logos et autres visuels, avec source et cache local.

Un même fichier peut correspondre à un contenu logique, à une édition et à une version technique. Plusieurs fichiers peuvent représenter la même version en différents stockages. Le modèle doit pouvoir gérer les doublons sans confondre deux œuvres distinctes.

## 4.2 Identité et déduplication

Ne base pas l’identité permanente d’un fichier uniquement sur son chemin, son inode ou son nom. Ceux-ci peuvent changer ou être réutilisés selon le système de fichiers.

Définis une stratégie progressive :

- identifiant interne stable ;
- chemin normalisé et source de stockage ;
- taille, dates et attributs techniques ;
- empreinte rapide configurable pour la détection de changements ;
- empreinte complète en arrière-plan lorsque son coût est justifié ;
- empreinte de contenu ou signature perceptuelle uniquement si un cas d’usage et les limites sont documentés.

Les changements de nom ou déplacement dans une bibliothèque doivent autant que possible préserver l’identité métier et l’historique de lecture. Les règles de rapprochement doivent être prudentes et réversibles.

## 4.3 Métadonnées : provenance et arbitrage

Le système doit être indépendant d’un unique fournisseur de métadonnées.

Prévois des adaptateurs pour :

- métadonnées locales (NFO ou formats documentés) ;
- noms et conventions de dossiers/fichiers ;
- fournisseurs externes interchangeables ;
- saisie et corrections manuelles ;
- données récupérées d’une autre source autorisée.

Chaque valeur importante doit pouvoir conserver sa provenance, sa date de collecte, son fournisseur, son niveau de confiance et son caractère manuel ou automatique.

Définis une politique d’arbitrage configurable : choix du titre, synopsis, dates, crédits, identifiants, images et traductions. Les corrections manuelles doivent être protégées contre l’écrasement automatique, sauf action explicite.

Ne suppose pas qu’une API de métadonnées est gratuite ou utilisable commercialement. Vérifie les conditions, limitations, attributions, quotas et droits associés aux textes et images. TMDB, par exemple, distingue l’usage non commercial de l’usage commercial : ne construis pas une dépendance produit sur l’hypothèse d’une licence gratuite universelle.

## 4.4 Matching des contenus

Construis un pipeline d’identification :

1. parsing du chemin, du nom et des conventions ;
2. détection du type de média ;
3. extraction des informations locales ;
4. recherche de candidats auprès des providers ;
5. scoring de correspondance ;
6. résolution automatique uniquement au-dessus d’un seuil de confiance strict ;
7. mise en attente des cas ambigus pour correction ;
8. mémorisation de la décision et des identifiants résolus.

Ne lance pas un enrichissement externe pour chaque fichier à chaque scan. Utilise cache, état d’enrichissement, limites de débit, retries contrôlés et backoff.

---

# 5. Scanner, indexation et gestion des bibliothèques

Le scanner doit être fiable face aux bibliothèques volumineuses, aux fichiers en cours de copie et aux stockages intermittents.

## 5.1 Modes de découverte

Prévoir :

- scan initial complet ;
- scan incrémental ;
- surveillance filesystem comme optimisation lorsque disponible ;
- réconciliation complète périodique comme mécanisme de vérité ;
- scan manuel ciblé ;
- reprise après interruption.

Un watcher ne doit jamais être l’unique source de vérité : des événements filesystem peuvent être perdus, regroupés ou indisponibles sur certains montages.

## 5.2 Détection des fichiers incomplets

Ne traite pas immédiatement un fichier dont la taille ou les attributs évoluent. Prévois une politique de stabilisation configurable avant analyse. Gère les fichiers temporaires, extensions partielles, renommages atomiques et copies interrompues.

## 5.3 Stockages indisponibles

Une source NAS ou un disque démonté ne doit pas provoquer la suppression logique de toute sa bibliothèque. Distingue clairement :

- fichier supprimé après confirmation ;
- fichier temporairement inaccessible ;
- source totalement indisponible ;
- permission refusée ;
- erreur I/O ;
- chemin reconfiguré.

La réconciliation doit utiliser un état de source, une fenêtre de confirmation et un mécanisme de restauration quand le stockage revient.

## 5.4 Gestion des chemins

- Normalise les chemins selon la plateforme.
- Empêche les traversées de répertoires (`..`) et les chemins hors racine autorisée.
- Définis explicitement le comportement des liens symboliques.
- Ne suis pas aveuglément un lien qui sort de la racine de bibliothèque.
- N’expose jamais un chemin système brut dans une API publique.
- Utilise des identifiants opaques côté client.

## 5.5 Analyse technique

Utilise `ffprobe` ou un composant équivalent derrière une interface d’analyse afin de collecter :

- conteneur et durée ;
- taille et débit ;
- résolution, fréquence, pixel format, profondeur de couleur ;
- codec, profil, niveau et paramètres utiles ;
- HDR, transfert, primaires, matrice et métadonnées de couleur ;
- pistes audio, langues, canaux, dispositions et codecs ;
- pistes de sous-titres, langues, formats et dispositions ;
- chapitres ;
- rotation et métadonnées pertinentes ;
- éventuelles anomalies du conteneur ou du flux.

Le résultat d’analyse doit être versionné ou invalidé lorsque le fichier change ou que la version du parseur évolue de façon significative.

---

# 6. Moteur de lecture et décision de compatibilité

C’est l’un des composants les plus stratégiques du produit. Il ne doit pas s’agir d’une suite de conditions ad hoc dans un handler HTTP.

## 6.1 Séparer les capacités du client et les capacités du serveur

Le moteur reçoit au minimum :

- capacités déclarées par le client ;
- profil matériel/logiciel connu ;
- codecs vidéo et audio décodables ;
- conteneurs et protocoles supportés ;
- profils, niveaux, profondeur et chroma supportés ;
- capacité HDR, formats et limites documentées ;
- sous-titres et formats supportés ;
- résolution et fréquence maximales ;
- débit réseau estimé et limites configurées ;
- restrictions de sortie audio si connues ;
- politiques du profil utilisateur ;
- capacités et disponibilité du serveur (CPU/GPU/encodeurs).

Ne confonds pas un codec indiqué comme supporté par une plateforme avec le support de toutes ses variantes, profils, niveaux, profondeurs ou conteneurs.

Les déclarations des clients sont des données non fiables. Valide-les, normalise-les et applique des profils connus lorsque possible. Le système doit pouvoir fonctionner avec un profil prudent si le client ne fournit pas ses capacités.

## 6.2 Décision de lecture

Construis un moteur explicite qui produit un **Playback Plan** structuré, inspectable et testable. Il doit décider parmi :

1. **Direct Play** : servir le fichier original lorsque le conteneur, les pistes, le codec et les capacités client sont compatibles.
2. **Direct Stream / Remux** : copier les flux compatibles dans un conteneur ou protocole adapté, sans réencoder les flux qui n’en ont pas besoin.
3. **Transcodage partiel** : convertir uniquement la piste audio, les sous-titres ou le composant incompatible lorsque techniquement possible.
4. **Transcodage vidéo** : réencoder la vidéo uniquement lorsque nécessaire.
5. **Traitement spécifique** : tone mapping, désentrelacement, redimensionnement ou incrustation de sous-titres lorsque requis.

Chaque décision doit expliquer les raisons : codec non supporté, profil incompatible, conteneur, débit, résolution, format audio, piste de sous-titres, contrainte réseau ou politique utilisateur.

Expose un mode diagnostic lisible par l’administration : plan choisi, raison, paramètres utiles et limites rencontrées. Ne révèle pas les chemins physiques ou secrets dans une API non autorisée.

## 6.3 Préservation de la qualité

La règle par défaut est de conserver le flux original lorsque c’est possible. Le système ne doit pas transcoder uniquement parce qu’un transcodeur est disponible.

Pour les transcodages nécessaires :

- profils de qualité explicites et documentés ;
- contrôle du bitrate et de la résolution ;
- respect du ratio d’image ;
- gestion correcte des fréquences d’images ;
- conservation des métadonnées utiles ;
- paramètres de qualité software et hardware documentés ;
- aucune promesse d’équivalence visuelle entre encodeurs différents sans test ;
- possibilité de régler les limites par utilisateur, appareil et serveur.

## 6.4 Sous-titres

Gérer au minimum les sous-titres internes et externes, leurs langues, dispositions, formats et modes de rendu.

Ordre de préférence :

1. laisser le client afficher la piste quand il la supporte ;
2. extraire ou convertir une piste sans réencoder la vidéo si cela suffit ;
3. incruster (burn-in) seulement lorsque nécessaire.

L’incrustation doit être identifiée comme une cause de transcodage et son coût doit être visible. Prends en compte les formats bitmap (ex. PGS) et texte (ex. SRT, ASS) sans supposer leur compatibilité universelle.

## 6.5 HDR, Dolby Vision et gestion des couleurs

Traite la couleur comme une partie essentielle de la qualité, pas comme un simple drapeau `HDR`.

Distingue correctement HDR10, HLG et les variantes Dolby Vision. Le support réel dépend des codecs, profils, conteneurs, métadonnées, chaîne de décodage, GPU, pilote et client.

- Ne déclare pas une conversion Dolby Vision générique si les métadonnées ou le profil ne le permettent pas.
- Le tone mapping HDR vers SDR doit être testé par source, backend et matériel.
- Préserve le HDR en Direct Play lorsque toute la chaîne le permet.
- Documente les pertes lorsque les métadonnées dynamiques ne peuvent pas être conservées.
- Évite les changements erronés de primaires, transfert, matrice ou plage vidéo.
- Prévois des mires et fichiers tests de référence.

## 6.6 Audio

Prends en compte le codec, le nombre de canaux, le débit, le passthrough, les capacités client, les contraintes de sortie et les choix utilisateur.

Ne décode ou ne réencode pas l’audio sans besoin. Les formats audio avancés, le passthrough et leur disponibilité varient fortement selon navigateur, appareil, système et chaîne HDMI/AVR. Expose un diagnostic explicite et ne promets pas un passthrough depuis un navigateur lorsque le système ne le garantit pas.

---

# 7. Transcoding Engine propriétaire

Le moteur de transcodage est une couche métier et d’orchestration conçue par le projet. FFmpeg est un moteur d’exécution initial derrière un adaptateur.

## 7.1 Responsabilités du Transcoding Engine

- recevoir un Playback Plan ;
- valider les ressources et capacités disponibles ;
- sélectionner un backend et un profil d’encodage ;
- construire un pipeline sûr et reproductible ;
- choisir les codecs, filtres, flux, conteneurs et paramètres ;
- préparer les répertoires temporaires ;
- démarrer et superviser le processus ;
- suivre la progression et les statistiques ;
- publier les segments/manifests nécessaires ;
- gérer seek, pause logique si pertinente, changement de profil et annulation ;
- arrêter proprement les processus orphelins ;
- nettoyer les données temporaires selon une politique de TTL ;
- fournir un diagnostic d’échec intelligible.

## 7.2 Interface de moteur

Définis une interface Go indépendante du moteur concret, par exemple en termes conceptuels :

- `Probe(input)` ;
- `Validate(plan, capabilities)` ;
- `Start(job, plan)` ;
- `Progress(jobID)` ;
- `Stop(jobID, reason)` ;
- `Health()` ;
- `Capabilities()`.

Ce n’est pas une obligation de reprendre ces signatures exactement. Définis des types métier robustes, documentés et difficiles à utiliser incorrectement.

L’adaptateur FFmpeg doit :

- utiliser `exec.CommandContext` ou mécanisme équivalent correctement maîtrisé ;
- passer chaque argument séparément ;
- ne jamais utiliser `sh -c` pour construire une commande à partir de données utilisateur ;
- limiter les chemins d’entrée à des fichiers autorisés ;
- écrire dans un répertoire unique par session/job ;
- gérer stdout/stderr sans blocage ;
- parser les informations de progression dans un format stable lorsque possible ;
- enregistrer la version, la configuration de compilation et les capacités détectées ;
- identifier les erreurs de pilote, codec, filtre, fichier et ressources ;
- permettre un fallback explicite et journalisé, sans boucle de retries infinie.

## 7.3 Détection des accélérations matérielles

Ne te contente pas de détecter la présence d’un GPU. Il faut vérifier la chaîne fonctionnelle complète : accès au périphérique, pilote, décodeur, filtres, transfert de frames, encodeur et compatibilité du format cible.

Prévois un système de capacités par hôte et par device :

- CPU et nombre de cœurs utilisables ;
- mémoire disponible et limites de processus ;
- GPU et périphériques exposés ;
- API disponibles : VA-API, Intel QSV, NVIDIA NVDEC/NVENC, AMD AMF selon plateforme, VideoToolbox sur Apple si un port existe ;
- codecs/profils/dimensions supportés ;
- limites de sessions concurrentes déterminées par configuration ou benchmark ;
- capacités de scaling et tone mapping ;
- état de santé et erreurs récentes.

Le support de Linux est prioritaire dans la première cible serveur. Les autres plateformes peuvent être prévues dans les abstractions, mais ne doivent pas être déclarées supportées avant validation.

**Le chemin zéro-copie n’est pas garanti.** Mesure les transferts GPU/CPU et les étapes réellement accélérées. Une chaîne partiellement accélérée peut être moins performante qu’un chemin software selon le matériel et les filtres.

## 7.4 Planification et concurrence

Construis un Resource Manager qui arbitre les demandes selon :

- priorité de session ;
- nombre de transcodages actifs ;
- charge CPU/GPU ;
- mémoire et espace disque ;
- capacités par encodeur ;
- débit I/O ;
- qualité demandée ;
- politique de service.

Ne fixe pas une limite universelle de transcodages par GPU. Utilise une limite configurable et des profils mesurés. Prévois un rejet ou une dégradation contrôlée plutôt qu’une saturation de toute la machine.

## 7.5 Segmentation et protocoles

Choisis le protocole selon la matrice réelle des clients. Le baseline serveur peut être HLS avec segments fMP4/CMAF lorsque les clients le supportent, mais ne suppose pas que tous les navigateurs et appareils ont le même comportement.

Évalue :

- HLS VOD ;
- HLS avec fMP4 ;
- MPEG-DASH si la couverture client le justifie ;
- lecture directe HTTP avec Range lorsque le fichier original est compatible ;
- autres modes uniquement avec cas d’usage précis.

Les segments doivent être correctement alignés aux points d’accès aléatoires/keyframes et les playlists doivent respecter les spécifications. Le choix des durées de segments, GOP et buffers doit être documenté et testé : une segmentation trop courte peut détériorer l’efficacité de compression ou augmenter la charge de requêtes.

La livraison de segments doit être sécurisée par des autorisations liées à la session, avec une durée de validité adaptée. Aucun endpoint ne doit permettre de lire arbitrairement un chemin du système.

## 7.6 Adaptation du débit

Distingue :

- profil fixe choisi par l’utilisateur ;
- profil de qualité automatique ;
- estimation de débit réseau ;
- ABR à plusieurs renditions lorsque le coût et la valeur sont justifiés.

Ne simule pas une vraie adaptation ABR si le serveur ne produit qu’une rendition. Définis la stratégie de mesure et d’adaptation sans oscillation excessive. La qualité automatique doit être explicable et désactivable.

## 7.7 Réutilisation et prétranscodage

Évalue le cache de renditions et le prétranscodage uniquement si des usages réels le justifient. Toute donnée dérivée doit être identifiée par une clé incluant notamment le fichier source/version, le profil, le moteur, la version et les options. Invalide le cache lorsque l’original ou le pipeline change.

Ne multiplie pas les copies volumineuses par défaut. Le stockage temporaire doit avoir quota, nettoyage, limites et indicateurs.

## 7.8 FFmpeg : conformité et licences

Vérifie précisément les options de compilation, bibliothèques externes, codecs et licences du binaire FFmpeg distribué avec le produit. Les options GPL et `nonfree` peuvent changer les obligations de distribution ou rendre une compilation non redistribuable. Maintiens un inventaire de composants et un SBOM.

Ne pars pas du principe que les brevets, licences de codecs ou licences commerciales sont automatiquement couverts par la licence FFmpeg. Fais un audit spécifique avant distribution commerciale ou embarquement de binaires.

---

# 8. Playback Session Manager

Une session de lecture doit être une entité de premier ordre, et non simplement une instance FFmpeg.

## 8.1 Cycle de vie

Modélise explicitement les états, par exemple :

- `created` ;
- `negotiating` ;
- `ready` ;
- `playing` ;
- `paused` si l’état serveur le nécessite ;
- `seeking` ;
- `stalled` ;
- `completed` ;
- `stopped` ;
- `failed` ;
- `expired`.

Définis les transitions autorisées et les événements qui les déclenchent. Ne laisse pas un client imposer librement l’état de session.

## 8.2 Données de session

Une session doit référencer :

- utilisateur et profil ;
- appareil/client ;
- item, édition, version et fichier ;
- Playback Plan ;
- mode de lecture ;
- moteur et job de transcodage éventuel ;
- protocole et manifeste éventuel ;
- position de lecture ;
- durée et état ;
- timestamps de création, activité et expiration ;
- raisons de limitation ou d’échec.

## 8.3 Reprise et progression

La progression doit être robuste face aux pertes réseau, fermetures d’application et redémarrages serveur.

- Accepte les mises à jour de progression de manière idempotente.
- Ne laisse pas un ancien événement écraser une position plus récente sans règle explicite.
- Distingue progression temporaire de session et progression durable.
- Prévois les règles de fin de lecture et de seuil de complétion configurables.
- Gère plusieurs appareils qui lisent le même contenu avec une politique claire.
- Conserve un historique de lecture limité et contrôlable par l’utilisateur.

## 8.4 Démarrage et arrêt

Mesure séparément le temps de négociation, préparation, lancement du moteur, création du manifeste, disponibilité du premier segment et première lecture effective côté client lorsque cette information est disponible.

L’arrêt doit libérer les processus, fichiers temporaires, verrous et ressources. Prévois un watchdog pour détecter les processus orphelins après crash ou redémarrage.

---

# 9. Gestion des tâches durables

Les scans, analyses, enrichissements, calculs d’empreintes, nettoyage et éventuels prétranscodages sont des jobs, pas des goroutines lancées sans suivi.

## 9.1 Modèle de job

Un job doit posséder au minimum :

- identifiant ;
- type ;
- payload validé et versionné ;
- priorité ;
- état ;
- date de disponibilité ;
- nombre de tentatives ;
- limite de tentatives ;
- propriétaire/lease ;
- échéance et heartbeat ;
- timestamps ;
- erreur structurée et cause ;
- clé d’idempotence si nécessaire.

États possibles : `queued`, `running`, `succeeded`, `retry_wait`, `failed`, `cancelled`, `dead_letter`.

## 9.2 Fiabilité

- Acquisition atomique des jobs.
- Lease avec expiration et heartbeat.
- Reprise après crash.
- Backoff exponentiel avec jitter.
- Limites de tentatives.
- Idempotence des handlers.
- Dead-letter ou état terminal diagnostiquable.
- Annulation et arrêt gracieux.
- Limites de concurrence par type.
- Métriques de profondeur, âge, durée, échecs et retries.

Utilise PostgreSQL comme première option pour la file durable. Évalue `FOR UPDATE SKIP LOCKED` et les limites de contention. Le choix doit être testé sous charge réaliste.

Si un cache ou broker est introduit ultérieurement, garde PostgreSQL comme registre durable ou documente précisément la garantie alternative.

---

# 10. API backend et contrats clients

L’API doit être conçue pour plusieurs clients indépendants, versionnée et documentée. Ne lie pas le contrat à un composant frontend.

## 10.1 Principes

- REST pour les ressources et commandes explicites.
- OpenAPI comme contrat de référence.
- WebSocket pour les échanges bidirectionnels réellement nécessaires ; SSE pour les événements unidirectionnels adaptés.
- Pagination stable et filtres explicitement documentés.
- Identifiants opaques.
- Dates en UTC au format ISO 8601/RFC 3339.
- Erreurs structurées avec code stable, message exploitable et identifiant de corrélation.
- Idempotency keys pour les commandes sensibles ou réessayables.
- Compatibilité ascendante maîtrisée et versionnement documenté.

## 10.2 Familles d’API à définir

1. **Health & diagnostics** : readiness, liveness, état des dépendances, capacités du serveur.
2. **Identity** : connexion, déconnexion, renouvellement, gestion des sessions, utilisateurs et profils.
3. **Devices** : enregistrement, capacités, profil déclaré, dernière activité, révocation.
4. **Libraries** : création, configuration, test d’accès, scan, statut, réconciliation.
5. **Catalog** : navigation, détails, saisons, épisodes, éditions, versions, collections.
6. **Search** : recherche globale, filtres, facettes et suggestions lorsque justifiés.
7. **Metadata** : statut, correction manuelle, identification, rafraîchissement, provenance.
8. **Playback** : négociation, création de session, arrêt, seek, choix de pistes, qualité et progression.
9. **Media delivery** : fichiers directs, Range, manifestes, segments, sous-titres et ressources associées.
10. **Tasks** : état des jobs, historique et annulation autorisée.
11. **Administration** : paramètres, capacité serveur, diagnostics transcodage, journaux pertinents.

## 10.3 Contrat de négociation de lecture

Définis une requête de démarrage qui transporte les capacités du client et les préférences utilisateur sans accepter de commande FFmpeg brute.

La réponse doit contenir au minimum :

- identifiant de session ;
- mode : Direct Play, remux ou transcode ;
- protocole de livraison ;
- URL ou référence de manifeste protégée ;
- pistes sélectionnées ;
- paramètres de rendu autorisés ;
- durée, codecs et dimensions utiles ;
- limites ou adaptations appliquées ;
- expiration et mécanisme de renouvellement du droit de lecture ;
- code et explication simplifiée du choix, sans exposer d’information sensible.

Le contrat doit permettre au client de demander un changement de piste, une autre qualité ou une nouvelle négociation sans recréer toute l’identité du contenu.

## 10.4 Contrat des erreurs

Définis des codes stables, par exemple :

- authentification ou session expirée ;
- permission insuffisante ;
- média indisponible ;
- stockage hors ligne ;
- fichier corrompu ou illisible ;
- aucun profil compatible ;
- transcodeur indisponible ;
- ressources insuffisantes ;
- format/piste non supporté ;
- session expirée ou annulée ;
- limite de sessions atteinte.

Ne retourne jamais les arguments internes complets, secrets, chemins sensibles ou traces brutes à un client non administrateur.

---

# 11. Authentification, autorisations et sécurité

La sécurité doit être conçue dès le départ, surtout parce que le serveur peut être accessible à distance.

## 11.1 Identités et sessions

- Mots de passe hachés avec un algorithme moderne adapté, par exemple Argon2id, avec paramètres vérifiés et configurables.
- Cookies de session sécurisés pour les clients web lorsque retenus ; tokens pour clients natifs avec rotation et révocation.
- Durées de vie et renouvellement explicites.
- Protection contre brute force et credential stuffing.
- Sessions et appareils révocables.
- MFA/TOTP à évaluer pour les comptes administrateurs.
- Secrets jamais stockés en clair dans la base ou les logs.

Ne choisis pas une stratégie JWT par réflexe. Compare sessions opaques et tokens signés selon le nombre de clients, les contraintes de révocation et l’architecture réelle.

## 11.2 Autorisations

Prévois des rôles et permissions cohérents : administrateur, utilisateur, profil enfant ou rôle personnalisé si nécessaire.

Les contrôles doivent exister au niveau objet : utilisateur, bibliothèque, média, session, job et action administrative. Ne te contente pas de cacher des éléments dans l’interface.

Applique le principe de moindre privilège. Les clients ne doivent jamais accéder directement à un chemin de stockage arbitraire.

## 11.3 Sécurisation du transcodage

- FFmpeg exécuté avec un compte système non privilégié.
- Accès en lecture strictement limité aux bibliothèques autorisées.
- Répertoire de travail temporaire isolé.
- Limites CPU, mémoire, processus, fichiers et durée.
- Pas d’exécution de shell depuis des données utilisateur.
- Validation des chemins, arguments et protocoles d’entrée.
- Désactivation ou restriction des protocoles FFmpeg non nécessaires pour les entrées locales.
- Protection contre fichiers malformés, bombes de ressources et entrées excessivement complexes.
- Sandbox, seccomp, AppArmor ou équivalent à évaluer selon la plateforme.

## 11.4 Sécurité réseau et API

- HTTPS en production, généralement derrière un reverse proxy documenté.
- Gestion stricte des en-têtes proxy de confiance.
- CORS configuré explicitement.
- CSRF si l’authentification repose sur cookies.
- Rate limits par compte, IP, route et type d’action.
- Validation systématique des entrées.
- Limites de taille, durée, pagination et concurrence.
- Protection SSRF pour tous les providers externes et URLs fournies.
- Contrôle des redirections et des destinations réseau.
- Politique de sécurité des secrets, rotation et permissions de fichiers.
- Audit des opérations administratives et actions sensibles.

Utilise OWASP API Security Top 10 comme grille de revue, notamment les problèmes d’autorisation au niveau objet, authentification, consommation excessive de ressources et SSRF.

## 11.5 Confidentialité

- Collecte minimale.
- Historique de lecture maîtrisé et supprimable selon la politique produit.
- Pas de télémétrie externe non consentie.
- Journaux sans données personnelles inutiles.
- Export/suppression des données utilisateur à définir.
- Politique de rétention documentée.

---

# 12. Stockage et livraison des médias

## 12.1 Abstraction de stockage

Définis une interface de stockage pour que le catalogue ne dépende pas de la façon dont le système de fichiers est monté.

Première cible :

- volumes locaux ;
- disques internes ;
- montages SMB/CIFS et NFS gérés par l’OS ;
- chemins configurés par l’administrateur.

Les intégrations directes à des APIs cloud ou protocoles distants ne sont pas obligatoires en V1. Elles pourront être ajoutées par adaptateurs lorsque le cas d’usage le justifie.

## 12.2 Livraison directe

- Support des requêtes HTTP Range lorsque le média s’y prête.
- Gestion correcte des réponses `206 Partial Content`, `Content-Range`, `Accept-Ranges`, `ETag` et `Last-Modified` selon le cas.
- Contrôle des accès à chaque ressource.
- Pas de buffering inutile de fichiers volumineux en mémoire.
- Streaming avec gestion de backpressure et annulation client.
- Respect des limites de connexions et de bande passante configurables.

## 12.3 Cache et fichiers dérivés

Sépare :

- base de données et données de configuration ;
- images et artwork ;
- thumbnails et previews ;
- segments temporaires ;
- renditions pré-calculées éventuelles ;
- logs et diagnostics.

Définis quotas, taille maximale, TTL, stratégie d’éviction, nettoyage après arrêt brutal et protections contre la saturation disque.

---

# 13. Recherche, indexation et découverte

Commence avec les capacités PostgreSQL si elles couvrent les besoins mesurés : recherche plein texte, trigrammes, index adaptés, filtres et facettes.

N’introduis pas Elasticsearch, OpenSearch ou Meilisearch sans benchmark prouvant que PostgreSQL ne suffit plus.

La recherche doit permettre de combiner :

- titre original et titres localisés ;
- acteurs, réalisateurs et autres crédits ;
- année, genres, collections ;
- série, saison et épisode ;
- résolution, HDR, codecs et durée si utile ;
- bibliothèque et disponibilité ;
- favoris ou historique selon autorisation.

Prévois normalisation Unicode, accents, casse, ponctuation et variantes de langue. Les résultats doivent être stables et paginables.

---

# 14. Observabilité, diagnostic et qualité de service

L’observabilité fait partie du produit. Un administrateur doit pouvoir comprendre pourquoi un film démarre lentement, pourquoi un transcodage échoue et ce qui limite une session.

## 14.1 Logs

- Logs structurés.
- Niveaux cohérents.
- Correlation ID / trace ID.
- Contexte de session et job sans révéler secrets ou chemins non autorisés.
- Rotation, rétention et limites disque.
- Redaction des données sensibles.

## 14.2 Métriques

Prévoir notamment :

- requêtes API, latence, taux d’erreur et saturation ;
- nombre de sessions actives ;
- temps de négociation de lecture ;
- temps de démarrage du moteur ;
- temps jusqu’au premier segment disponible ;
- mode Direct Play / remux / transcode ;
- raison du transcodage ;
- jobs actifs, en attente, échoués et durée ;
- CPU, mémoire, I/O et espace disque ;
- utilisation des encodeurs et décodeurs matériels ;
- erreurs FFmpeg par catégorie ;
- cache hit/miss lorsque cache présent ;
- santé et disponibilité des sources de stockage ;
- scans, fichiers découverts, fichiers modifiés et erreurs.

Les métriques doivent être utilisables pour diagnostiquer un problème, sans cardinalité non contrôlée (par exemple un label contenant chaque nom de fichier).

## 14.3 Traces

Utilise OpenTelemetry pour corréler les principales étapes : requête API, décision playback, accès DB, création de job, lancement moteur, génération manifeste et erreur. Ne garde pas de traces contenant les tokens ou payloads sensibles.

## 14.4 Diagnostic administrateur

Prévois des informations structurées et protégées permettant de connaître :

- version du serveur et build ;
- versions des dépendances critiques ;
- capacité du système ;
- état des périphériques de transcodage ;
- configuration FFmpeg et composants compilés ;
- sources de bibliothèques et statut ;
- sessions et jobs actifs ;
- erreurs récentes regroupées ;
- espace disque et caches.

Les endpoints de diagnostic détaillés ne doivent pas être publics.

---

# 15. Déploiement, mises à jour et exploitation

## 15.1 Environnement cible

Priorité à Linux x86_64. Prévois un chemin raisonnable pour ARM64 si les dépendances média et les accélérations sont disponibles, mais valide séparément les performances et la compatibilité.

Le produit doit pouvoir être déployé :

- nativement sur Linux via service systemd ;
- en conteneurs avec Docker Compose pour les environnements adaptés.

Ne rends pas Docker obligatoire si cela complique l’accès aux GPU ou aux montages sans apporter de valeur. Documente les permissions de périphériques, groupes, volumes et capacités nécessaires.

## 15.2 Configuration

- Configuration validée au démarrage.
- Valeurs par défaut sûres.
- Variables d’environnement et fichier de configuration documentés.
- Secrets séparés de la configuration non sensible.
- Erreur explicite lorsqu’une combinaison de configuration est invalide.
- Endpoint ou commande de diagnostic de configuration sans révéler les secrets.

## 15.3 Migrations et sauvegardes

- Migrations versionnées et testées.
- Compatibilité de migration entre versions selon une politique définie.
- Sauvegarde PostgreSQL documentée.
- Sauvegarde des métadonnées, artwork et configuration.
- Les médias originaux peuvent être sauvegardés séparément par l’administrateur ; ne prétends pas que la sauvegarde applicative inclut les fichiers média.
- Procédure de restauration testée, pas seulement décrite.
- Politique de rollback et gestion des migrations irréversibles.

## 15.4 Mises à jour

Prévois version, build metadata, checks de compatibilité, migrations et procédure de mise à jour avec arrêt gracieux. N’exécute pas du code téléchargé arbitrairement. La provenance des binaires et images doit être vérifiable.

---

# 16. Modèle de données et exigences PostgreSQL

Le schéma doit être conçu à partir des cas d’usage, pas généré uniquement depuis des structs Go.

## 16.1 Exigences générales

- Contraintes `NOT NULL`, `UNIQUE`, clés étrangères et checks pertinents.
- Transactions aux frontières métier cohérentes.
- Index déterminés à partir des requêtes réelles.
- Pagination évitant les offsets coûteux sur de gros ensembles lorsque nécessaire.
- Dates UTC.
- Migrations réversibles lorsque possible, sinon stratégie de restauration documentée.
- Suppression logique uniquement lorsqu’elle a une vraie utilité métier ; sinon préférer des suppressions explicites avec audit si nécessaire.
- Pas de duplication de donnée sans règle de synchronisation.

## 16.2 Tables/logiques à étudier

Le schéma exact reste à concevoir, mais étudie au minimum :

- `users`, `profiles`, `credentials`, `user_sessions`, `devices`, `roles`, `permissions` ;
- `libraries`, `library_sources`, `library_access` ;
- `media_items`, `series`, `seasons`, `episodes`, `editions`, `media_versions`, `media_files` ;
- `media_streams`, `chapters`, `artwork_assets` ;
- `people`, `credits`, `genres`, `collections` ;
- `metadata_sources`, `external_identifiers`, `metadata_values`, `metadata_refresh_state` ;
- `playback_sessions`, `playback_progress`, `playback_events` ;
- `transcode_jobs`, `jobs`, `job_attempts` ;
- `settings`, `audit_events`, `schema/build metadata`.

Ne crée pas toutes ces tables sans besoin : valide le domaine et évite la sur-normalisation inutile. Distingue les tables de catalogue des données éphémères ou volumineuses.

## 16.3 SQL

Écris des requêtes SQL explicites et maîtrisées. Évalue `sqlc` pour générer des interfaces Go typées depuis les requêtes. Évite un ORM lourd si celui-ci masque les transactions, les plans d’exécution ou les subtilités PostgreSQL.

Si JSONB est utilisé, réserve-le aux attributs réellement variables ou aux snapshots ; ne transforme pas le cœur du modèle en document JSON opaque.

---

# 17. Tests, validation et banc de compatibilité

Un produit multimédia ne peut pas être validé uniquement avec des tests unitaires de l’API. Il faut un corpus de médias, une matrice d’appareils/profils et des tests de bout en bout.

## 17.1 Niveaux de tests

1. **Unitaires** : règles métier, matching, scoring, décision de lecture, transitions d’état, politiques d’accès.
2. **Intégration** : PostgreSQL, migrations, stockage, jobs et processus FFmpeg.
3. **Contrats API** : validation de la spécification OpenAPI, schémas et erreurs.
4. **Tests médias** : analyse, codecs, conteneurs, pistes, sous-titres, chapitres, HDR et audio.
5. **End-to-end** : scan → catalogue → négociation → lecture → progression → arrêt.
6. **Résilience** : arrêt brutal, disque retiré, erreur FFmpeg, base indisponible, réseau interrompu, manque d’espace.
7. **Performance** : latence API, démarrage de lecture, concurrence, scan et débit I/O.
8. **Sécurité** : permissions objet, traversal, SSRF, injections, abus de ressources et isolation du transcodeur.

## 17.2 Corpus média de référence

Créer un corpus de petits fichiers de test redistribuables ou synthétiques, légalement utilisables, couvrant progressivement :

- MP4, MKV, WebM et autres conteneurs retenus ;
- H.264, HEVC, AV1 et autres codecs décidés ;
- 8-bit et 10-bit ;
- différentes résolutions et fréquences ;
- SDR, HDR10, HLG et cas Dolby Vision si les droits et fichiers de test le permettent ;
- audio stéréo et multicanal ;
- sous-titres SRT, ASS et formats bitmap selon prise en charge ;
- chapitres, rotations, pistes multiples et métadonnées atypiques ;
- fichiers partiellement corrompus et cas limites.

Pour chaque fixture, garde un manifeste décrivant le résultat attendu, les limites connues et la source/licence du fichier.

## 17.3 Tests matériels

Maintiens une matrice d’essai pour les backends réellement visés : Intel QSV/VA-API, NVIDIA NVDEC/NVENC, AMD selon plateforme, software fallback. Vérifie décodage, filtres, encodage, tone mapping, sessions concurrentes et consommation CPU/mémoire.

Une détection de périphérique seule ne compte pas comme test de support.

## 17.4 Comparaison concurrentielle

Prépare des scénarios reproductibles comparant le produit à Jellyfin et Emby :

- temps entre requête de lecture et premier segment/image ;
- qualité perçue et mesures objectives lorsque adaptées ;
- latence de seek ;
- synchronisation audio/vidéo ;
- stabilité sur une lecture longue ;
- consommation CPU/GPU ;
- reprise après interruption ;
- comportement des pistes audio et sous-titres ;
- taux de réussite par scénario.

Publie les conditions de test et les résultats. Ne sélectionne pas uniquement les scénarios favorables au produit.

---

# 18. Objectifs non fonctionnels et critères d’acceptation

Ne fixe pas des chiffres arbitraires avant d’avoir choisi un matériel de référence. Définis une machine de référence et une configuration réseau de test, puis mesure.

Les objectifs doivent au minimum couvrir :

- **fiabilité** : aucune session ou tâche ne reste orpheline sans détection ;
- **lecture** : Direct Play ne réencode jamais inutilement ;
- **qualité** : pas de perte évitable de résolution, framerate, profondeur ou qualité audio ;
- **démarrage** : mesure P50/P95 de la négociation et du premier segment ;
- **seek** : mesure du délai de repositionnement ;
- **concurrence** : nombre de sessions supportées selon la classe de machine ;
- **ressources** : CPU/GPU/RAM/IO mesurés et plafonds configurables ;
- **scan** : débit de découverte et reprise après arrêt ;
- **API** : latence et taux d’erreur P50/P95/P99 ;
- **sécurité** : aucune lecture hors bibliothèque autorisée dans les tests d’intrusion automatisés ;
- **reprise** : restauration complète à partir des sauvegardes testées.

Pour chaque objectif, définis un seuil mesurable, un scénario et un outil de mesure. Si une cible n’est pas atteinte, indique le goulot d’étranglement et une proposition d’amélioration mesurable.

---

# 19. Stratégie de développement par étapes

Ne développe pas toutes les fonctions simultanément. Respecte des étapes qui produisent un système utilisable et testable.

## Phase 0 — Audit et cadrage

- inspecter le dépôt et l’infrastructure existants ;
- confirmer les plateformes prioritaires ;
- recenser les cas d’usage et contraintes ;
- faire une revue des choix techniques ;
- identifier les risques/licences ;
- produire diagrammes, ADR et backlog priorisé.

**Livrable :** architecture validée, décisions, risques, plan de livraison.

## Phase 1 — Fondation backend

- squelette Go ;
- configuration et cycle de vie ;
- logs, erreurs et OpenTelemetry ;
- PostgreSQL et migrations ;
- authentification initiale ;
- API versionnée et documentation ;
- health/readiness ;
- tests CI.

**Livrable :** serveur minimal fiable, observable et testable.

## Phase 2 — Bibliothèques et catalogue

- gestion des sources ;
- scanner initial ;
- réconciliation ;
- analyse ffprobe ;
- modèle catalogue ;
- métadonnées locales ;
- fournisseur externe derrière adaptateur ;
- recherche initiale.

**Livrable :** bibliothèque correctement indexée et interrogeable.

## Phase 3 — Lecture directe

- profils de capacités client ;
- décision Direct Play ;
- endpoint média Range ;
- sessions ;
- progression ;
- contrôle d’accès aux médias.

**Livrable :** lecture directe fiable sans transcodage.

## Phase 4 — Remux et premier transcodage logiciel

- Playback Plan ;
- adaptateur FFmpeg ;
- remux ;
- transcodage vidéo/audio ;
- HLS/fMP4 selon matrice client ;
- annulation, reprise, nettoyage ;
- diagnostic.

**Livrable :** lecture compatible et transcodage reproductible.

## Phase 5 — Matériel et qualité avancée

- détection CPU/GPU ;
- accélération matérielle ;
- Resource Manager ;
- tone mapping ;
- sous-titres avancés ;
- audio multicanal ;
- profils de qualité ;
- tests de charge et compatibilité.

**Livrable :** moteur performant sur le matériel ciblé, avec fallback fiable.

## Phase 6 — Durcissement et exploitation

- modèle de menace et revue sécurité ;
- sauvegarde/restauration ;
- packaging Linux ;
- installation systemd et/ou Docker Compose ;
- mises à jour ;
- observabilité complète ;
- benchmark Jellyfin/Emby ;
- documentation utilisateur/administrateur.

**Livrable :** version exploitable en environnement réel.

---

# 20. Méthode de travail exigée de Claude

Pour chaque phase :

1. Résume le résultat attendu et les dépendances.
2. Liste les questions réellement bloquantes. Ne pose pas de questions dont la réponse peut être déduite du dépôt ou de la documentation.
3. Présente les décisions et alternatives, puis documente les ADR.
4. Définis les critères d’acceptation avant le code.
5. Implémente un incrément limité.
6. Exécute formatage, lint, tests, build et validations nécessaires.
7. Analyse les erreurs et corrige-les avant de passer à la suite.
8. Mets à jour les documents et le changelog.
9. Résume les fichiers modifiés, les tests exécutés, les résultats et les limites restantes.

Si une exigence est ambiguë, propose une hypothèse explicite et réversible. N’invente pas une décision silencieuse.

Ne déclare jamais un test réussi s’il n’a pas été exécuté. Ne masque pas les échecs par des mocks lorsqu’un vrai test d’intégration est requis.

## 20.1 Exigences de qualité du code Go

- idiomes Go actuels ;
- erreurs contextualisées et classifiables ;
- interfaces petites et nécessaires ;
- pas d’abstraction prématurée ;
- contextes et timeouts corrects ;
- arrêt gracieux ;
- concurrence sans fuite de goroutines ;
- tests de course (`-race`) lorsque pertinent ;
- benchmarks ciblés ;
- documentation des packages publics ;
- dépendances minimales et suivies ;
- mise à jour et audit des dépendances ;
- aucun secret ni donnée utilisateur dans les fixtures.

## 20.2 Qualité des livrables d’architecture

Chaque ADR doit contenir :

- titre et statut ;
- contexte ;
- décision ;
- alternatives considérées ;
- raisons ;
- conséquences positives et négatives ;
- risques ;
- date et sources consultées.

Chaque diagramme doit avoir un texte explicatif et correspondre à l’architecture réellement implémentée. Les documents ne doivent pas décrire des composants inexistants comme s’ils étaient déjà opérationnels.

---

# 21. Questions d’architecture à résoudre explicitement

Avant de figer la conception finale, traite ces sujets et documente les réponses :

1. Le binaire sera-t-il unique avec plusieurs modes (`server`, `worker`, `scanner`) ou plusieurs exécutables ?
2. Quel routeur HTTP Go apporte le meilleur compromis entre simplicité et maintenance ?
3. `pgx` + `sqlc` est-il le meilleur choix au regard du schéma et des transactions ?
4. Quel système de migrations est le plus fiable pour le projet ?
5. Comment assurer une file de jobs PostgreSQL durable sans contention excessive ?
6. Quels endpoints de lecture doivent être REST, streaming HTTP direct, HLS ou autre ?
7. Quel est le protocole baseline pour les clients cibles et quelles exceptions sont nécessaires ?
8. Comment représenter les profils de capacités client sans créer une matrice ingérable ?
9. Quel modèle exact de média distingue œuvre, édition, version, fichier et pistes ?
10. Quelle stratégie de matching de métadonnées minimise les fausses correspondances ?
11. Quel est le coût de support réel de GStreamer par rapport à FFmpeg dans les cas d’usage visés ?
12. Quelles combinaisons de GPU, pilotes, encodeurs et filtres seront officiellement supportées ?
13. Comment sécuriser FFmpeg face à des fichiers média malformés ou hostiles ?
14. Comment gérer l’accès distant sans exposer les stockages ni les endpoints d’administration ?
15. À partir de quels indicateurs Redis devient-il utile ?
16. À partir de quels indicateurs une séparation de processus ou de services devient-elle nécessaire ?
17. Quels droits et licences s’appliquent aux codecs, bibliothèques, binaires FFmpeg et fournisseurs de métadonnées ?
18. Comment comparer objectivement le résultat à Jellyfin et Emby ?

Ne réponds pas à ces questions par des généralités : produis des décisions concrètes et argumentées.

---

# 22. Références techniques à vérifier

Utilise les sources officielles et leurs versions à jour. La liste suivante est un point de départ, pas une liste exhaustive ni une autorisation à ignorer les changements de versions.

## Go et backend

- Go documentation : <https://go.dev/doc/>
- Go `net/http` : <https://pkg.go.dev/net/http>
- Go `os/exec` : <https://pkg.go.dev/os/exec>
- Go `context` : <https://pkg.go.dev/context>
- Go pprof : <https://pkg.go.dev/net/http/pprof>
- pgx : <https://github.com/jackc/pgx>
- sqlc : <https://docs.sqlc.dev/>

## PostgreSQL et API

- PostgreSQL documentation : <https://www.postgresql.org/docs/>
- OpenAPI Specification : <https://spec.openapis.org/oas/>
- OWASP API Security : <https://owasp.org/www-project-api-security/>

## Multimédia

- FFmpeg documentation : <https://www.ffmpeg.org/documentation.html>
- FFmpeg command line : <https://www.ffmpeg.org/ffmpeg.html>
- FFprobe : <https://www.ffmpeg.org/ffprobe.html>
- FFmpeg hardware acceleration notes : <https://trac.ffmpeg.org/wiki/HWAccelIntro>
- FFmpeg licensing : <https://www.ffmpeg.org/legal.html>
- GStreamer documentation : <https://gstreamer.freedesktop.org/documentation/>
- GStreamer features and hardware APIs : <https://gstreamer.freedesktop.org/features/>
- HLS RFC 8216 : <https://www.rfc-editor.org/rfc/rfc8216.html>
- Apple HLS authoring specification : <https://developer.apple.com/documentation/http-live-streaming/hls-authoring-specification-for-apple-devices/>
- Apple HLS overview : <https://developer.apple.com/documentation/http-live-streaming>

## Métadonnées et observabilité

- TMDB API FAQ and licensing notes : <https://developer.themoviedb.org/docs/faq>
- OpenTelemetry Go : <https://opentelemetry.io/docs/languages/go/>

Vérifie également les conditions de licence de chaque dépendance et fournisseur effectivement retenu. Les URLs ci-dessus ne remplacent pas une revue de conformité.

---

# 23. Première réponse attendue de Claude

À réception de ce prompt, **ne commence pas immédiatement à générer toute l’application**.

Produis d’abord un dossier d’architecture de niveau senior comprenant :

1. résumé de la vision et des hypothèses ;
2. architecture cible et diagramme global ;
3. frontières des domaines et responsabilités ;
4. arborescence de dépôt recommandée ;
5. modèle conceptuel des données et relations ;
6. diagrammes des flux scanner, métadonnées, playback et transcodage ;
7. contrat API préliminaire avec endpoints et schémas de requête/réponse principaux ;
8. stratégie de stockage et de jobs ;
9. stratégie de sécurité et modèle de menace ;
10. stratégie de tests et matrice de compatibilité média ;
11. choix techniques confirmés, choix à benchmarker et ADR correspondants ;
12. roadmap découpée en lots livrables avec critères d’acceptation ;
13. risques majeurs, dépendances externes et sujets de licence.

Termine par une liste courte des décisions qui nécessitent réellement une validation humaine. Pour toutes les autres, adopte des valeurs par défaut raisonnables, explique-les et continue.

**La priorité absolue est la qualité du système final : cohérence, précision, fiabilité, compatibilité réelle, sécurité, performances mesurées et facilité de maintenance. Ne cherche pas à produire le plus de code possible ; cherche à produire le meilleur système possible.**
