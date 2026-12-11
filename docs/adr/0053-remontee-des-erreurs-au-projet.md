# ADR 0053 — Faire remonter les erreurs au projet, avec l'accord de l'administrateur

- **Statut** : Proposé, le 2026-11-28. **Lot 0 fait le même jour** (voir « Lot 0 : ce qui est construit ») : rapport par liste blanche, fenêtre à chaque erreur importante, « Copier le rapport », page des erreurs récentes. **Lot 1 construit le même jour ; réception déployée sur l'OVH le 2026-11-28 (accord de l'utilisateur), aucun serveur ne l'utilise encore** (voir « Lot 1 : ce qui est construit ») : réception dans `pfclub`, « Envoyer » et envoi automatique côté serveur. Le 2026-11-29, à la demande de l'utilisateur, l'envoi se règle dans les paramètres du serveur (un interrupteur, désactivé par défaut), plus seulement par une variable d'environnement. Le 2026-11-28, l'utilisateur fixe le mode d'envoi : une fenêtre demande à chaque erreur importante, l'envoi automatique est un choix de l'administrateur (§ 2). Les autres choix de la fin l'attendent. Le 2026-12-11 (V2) : journaux sur disque, paquet de diagnostic, alerte d'une erreur qui se répète et source maps gardées par le projet (voir « V2 » en fin de page).
- **Date** : 2026-11-28

## Contexte

L'utilisateur demande, le 2026-11-28, de meilleurs journaux, surtout pour les erreurs : plus de détails, pouvoir remonter vite à chaque problème, et « éventuellement la possibilité de faire remonter des erreurs directement à ProtoFlix, afin de nous aider au dev ».

Aujourd'hui, une erreur vue chez quelqu'un d'autre n'arrive à l'équipe que si cette personne la décrit. Elle doit savoir lire `journalctl`, choisir les bonnes lignes, et les nettoyer elle-même de ses chemins et de ses titres. En pratique, l'équipe ne voit que ses propres serveurs (le Pixel, l'OVH, les bancs).

Les contraintes de la demande :

- **désactivé par défaut**, activé par l'administrateur qui y consent ;
- **rien de personnel** : ni nom de fichier, ni titre, ni adresse e-mail, ni adresse IP ; ce qui part est **montré avant** ;
- **peu de dépendances** : la bibliothèque standard d'abord, pas de SDK tiers comme Sentry sans demander ;
- **rien n'est déployé** sur les machines partagées sans l'accord de l'utilisateur.

## Ce qui existe déjà (fait le même jour)

La remontée s'appuie sur ce que le serveur sait déjà de ses erreurs :

- **Un `correlation_id` par requête.** Il est dans la réponse d'erreur (`problem+json`) et, par le contexte, dans **chaque** ligne de journal de la requête, quel que soit le paquet qui l'écrit. La ligne porte aussi `account_id` et `session_id` (identifiants opaques, jamais un nom), et les jobs portent `job_id` et `job_type`.
- **Des lignes d'erreur complètes.** Une requête qui échoue côté serveur (500, et maintenant aussi les 5xx codés comme `transcoder_unavailable`, qui n'étaient pas journalisés) écrit sa route, les identifiants de la route (`route.itemId`…, jamais un jeton), le statut, le code et l'erreur avec ses causes. S'y ajoutent `error_types`, les types Go de la chaîne, et `source`, le handler qui a abandonné (fonction, fichier, ligne).
- **Les échecs de FFmpeg** portent dans `error_detail` la commande (chemin de l'entrée masqué), le code de sortie et les 20 dernières lignes de stderr.
- **Les erreurs récentes en mémoire** (`logging.Recent`) : les lignes WARN et ERROR regroupées par sorte (niveau, composant, message, endroit du code), avec leur nombre et leurs cinq dernières lignes. Les clés qui nomment un secret sont masquées. L'administrateur les lit par `GET /api/v1/admin/errors`, sans `journalctl`.

Le groupe d'erreurs récentes est **l'unité naturelle d'un rapport** : une sorte d'erreur, son nombre, l'endroit du code, un exemple.

## Décision proposée

### 1. Le rapport : une liste blanche, pas un filtre

On ne nettoie pas une ligne de journal pour l'envoyer : on **construit** un rapport à partir de champs **choisis un à un**. Tout champ qui n'est pas dans cette liste ne part pas, même si un développeur l'ajoute plus tard au journal.

| Champ | Exemple | Pourquoi il est sûr |
|---|---|---|
| version, construction, OS, architecture | `0.9.3`, `linux/arm64` | décrit le logiciel |
| moteur et chaîne matérielle | `ffmpeg 7.1-protoflix`, `vaapi` | décrit la machine, pas son contenu |
| empreinte du groupe | `9f1c…` (FNV de niveau + composant + message + endroit) | un hash de constantes du code |
| niveau, composant, message | `WARN`, `playback`, `conversion failed` | les messages sont des **littéraux du code** (règle déjà suivie) |
| endroit du code | `playback.(*Service).runError (playback/session.go:559)` | le code est public |
| `error_types` | `*ffmpeg.Failure` | des noms de types |
| classe d'erreur système | `ENOSPC`, `EACCES`, `context deadline exceeded` | une valeur d'une liste fermée |
| FFmpeg : options et sortie | `-c:v h264_vaapi -vf scale_vaapi=…`, code 187 | voir plus bas |
| compte et période | 14 fois, du 2026-11-20 au 2026-11-28 | arrondis au jour |

**Ce qui ne part jamais** : le texte libre des erreurs, qui peut contenir un chemin (`open /media/Films/…: permission denied`) ; les `correlation_id`, `account_id`, `session_id` et `job_id` ; les identifiants de la route ; les adresses IP ; les noms d'hôte ; les heures exactes ; les noms des bibliothèques ; tout attribut hors de la liste.

**FFmpeg** est le cas le plus utile et le plus délicat :

- **La commande.** Les options partent ; l'entrée et les sorties deviennent `<input>` et `<output>`. Les valeurs d'un filtre qui pourraient nommer un fichier (`subtitles=`, `fontsdir=`, `filename=`) sont retirées.
- **La sortie d'erreur.** Chaque ligne passe par un réducteur :
  - les chemins, les guillemets, les adresses mémoire `0x…` et les nombres de plus de 4 chiffres sont remplacés ;
  - une ligne qui garde un `/` ou un `\` est **retirée entière**.

  Ce qui reste ressemble à `[h264_vaapi @ <ptr>] No usable encoding entrypoint found for profile VAProfileH264High (7).`

### 2. Par défaut, on demande à chaque erreur importante

Précision de l'utilisateur, le 2026-11-28 : « L'envoi des erreurs peut être automatique si l'utilisateur l'a choisi, mais de base, il faut que quand une erreur importante a été détectée, une modale ou popup apparaisse pour demander si on veut envoyer le rapport d'erreur. »

Trois réglages possibles, dans Administration › Serveur › « Rapports d'erreur » :

| Réglage | Ce qui se passe | Par défaut |
|---|---|---|
| **Demander** | une fenêtre s'ouvre à chaque erreur importante ; rien ne part sans « Envoyer » | **oui** |
| **Envoyer automatiquement** | les rapports des erreurs importantes partent sans fenêtre | non : un choix que l'administrateur fait lui-même |
| **Ne jamais demander** | rien ne part, aucune fenêtre ; la page des erreurs garde « Copier le rapport » | non |

La règle « désactivé par défaut » de la demande est tenue : **rien ne part sans un geste de l'administrateur**. Demander n'envoie rien. Seul « Envoyer », dans la fenêtre ou en activant l'envoi automatique, fait partir quelque chose.

**Une erreur importante**, c'est un groupe d'erreurs récentes au niveau `ERROR`, **nouveau** pour cette version du serveur : une empreinte jamais vue depuis la mise à jour. Exemples : un 500, une panique d'un handler ou d'un job, un job qui échoue à sa dernière tentative, une conversion FFmpeg qui échoue alors que le repli logiciel a échoué aussi. Ne comptent pas :

- les `WARN` (repli matériel réussi, disque lent…) ;
- les erreurs dont le client est la cause (4xx) ;
- une sorte d'erreur déjà vue dans la version : on ne redemande pas pour la même. Le compte continue de monter dans la page des erreurs.

Pour ne pas harceler, **une fenêtre à la fois**. Si d'autres erreurs importantes arrivent pendant qu'elle est ouverte ou ignorée, elles s'ajoutent à la même fenêtre (« 3 erreurs »), et on demande au plus une fois toutes les 10 minutes.

**La fenêtre** :

- **Où.** Elle s'ouvre dans l'interface web, pour les **administrateurs** seulement : un simple membre du foyer ne consent pas pour le serveur. Le serveur publie un événement `error_report.pending` (administrateurs seuls, sans contenu, comme `guardian.updated`). Le site relit alors `GET /api/v1/admin/error-reports/pending`. Un administrateur qui se connecte plus tard voit la fenêtre à ce moment-là.
- **Ce qu'elle dit.** Une phrase simple (« ProtoFlix a rencontré une erreur : *conversion failed* dans *playback*. Envoyer un rapport aidera l'équipe à la corriger. »). En dessous, **dépliable et ouvert d'un clic, le texte exact qui partira**, construit par la même fonction que l'envoi.
- **Ses boutons.**
  - **« Envoyer »** envoie ce rapport, une fois.
  - **« Ne pas envoyer »** ferme la fenêtre ; on ne redemande pas pour ce groupe.
  - **« Toujours envoyer automatiquement »** passe le réglage à « Envoyer automatiquement » après une confirmation qui rappelle ce qui part, et envoie celui-ci.
  - **« Ne plus me demander »** passe le réglage à « Ne jamais demander ».
- **Plus tard, la TV et le mobile** pourront montrer la même fenêtre à un administrateur connecté, par la même route (voir § 5).

**L'envoi automatique**, une fois choisi :

- il envoie le rapport de chaque erreur importante, dans les mêmes champs, au plus une fois par heure, par lots ;
- la page des erreurs montre ce qui est parti et quand, et le réglage se coupe d'un clic ;
- il repasse à « Demander » si la liste des champs envoyés change dans une mise à jour. Le consentement a porté sur une liste précise.

**Aussi à la main.** Dans la page des erreurs récentes, chaque groupe a « Voir le rapport » et « Envoyer à ProtoFlix », quel que soit le réglage, pour une erreur `WARN` ou déjà refusée.

**Aucun identifiant d'installation.** Le serveur ne s'identifie pas, et sa clé Ed25519 de fédération (ADR 0050) n'est jamais utilisée. Deux rapports du même serveur ne peuvent pas être reliés, sinon par leur contenu. Le compte par groupe suffit à trier.

**Ce que le serveur garde** : le réglage ; les empreintes déjà demandées, envoyées ou refusées pour la version en cours (une petite table, vidée à chaque mise à jour) ; la date du dernier envoi. Jamais le contenu des rapports.

### 3. Sans réseau ni service : « Copier le rapport » (lot 0)

Avant tout service, le même aperçu a un bouton **« Copier le rapport »**. Il met le texte dans le presse-papiers, et l'administrateur le colle où il veut : un ticket, un message, le forum. Ce lot :

- construit et met à l'épreuve la liste blanche et le réducteur, la partie difficile ;
- ne demande **rien** sur protoflix.club : pas de service, pas de base, pas de question juridique sur ce qu'on stocke ;
- est utile tout de suite aux bancs de l'équipe et aux premiers utilisateurs.

Tant que la réception n'existe pas, la fenêtre du § 2 propose **« Copier le rapport »** à la place d'« Envoyer ». La fenêtre, l'aperçu et le réglage sont donc construits dès ce lot ; seul le bouton change au lot 1.

### 4. La réception (lot 1), si l'utilisateur la veut

- **Lieu.** C'est `pfclub`, derrière `https://protoflix.club/api/v1/error-reports` (ADR 0045). Il a déjà Caddy, SQLite, les comptes de l'équipe et leurs permissions, et le relais `push.protoflix.club` reste à sa seule tâche.
- **Entrée.** `POST` en JSON de 32 Kio au plus, avec un schéma strict : un champ inconnu fait refuser le rapport.
  - Pas de cookie, pas de compte.
  - Limite de débit par adresse **en mémoire seulement**.
  - L'adresse IP n'est **ni stockée ni journalisée** : la journalisation de Caddy est coupée pour cette route.
- **Stockage.** Les rapports sont regroupés par empreinte et par version, avec un compte, et gardés **90 jours**. Ce sont des données non fiables : la page les affiche en texte, sans rien interpréter.
- **Lecture.** La page de gestion « Erreurs remontées » est réservée à une permission `error_reports.read`.
- **Côté serveur ProtoFlix**, l'envoi passe par `platform/outbound` (hôte déclaré, délais et tailles bornés), sans dépendance nouvelle. L'en-tête `User-Agent` est `ProtoFlix/<version>`.

### 5. Les applications

Les applications TV et mobile ne parlent **jamais** à protoflix.club pour ça :

- elles envoient leurs erreurs à **leur** serveur, qui les met dans le même groupe d'erreurs récentes (composant `app.tv`, `app.mobile`) ;
- elles suivent ensuite le même chemin : aperçu, accord, envoi par le serveur.

Un seul consentement suffit, celui de l'administrateur, et une seule liste blanche. C'est un lot à part : aujourd'hui les applications ne gardent pas le `correlation_id` des réponses d'erreur (voir « Suites »).

## Conséquences

- **Le risque principal est une fuite par un champ.** La liste blanche, des tests qui envoient des chemins, des titres, des e-mails et des IP piégés dans chaque champ, et l'aperçu obligatoire le réduisent. La règle « un message de journal est un littéral » devient une règle à vérifier en relecture.
- **Les rapports disent moins que le journal.** Pour le détail, l'équipe demande à l'administrateur la ligne complète, retrouvée par l'empreinte dans la page des erreurs récentes.
- **Aucune dépendance nouvelle**, ni sur le serveur ni sur `pfclub`.
- **Une page de confidentialité** sur protoflix.club doit dire ce qui est reçu et combien de temps c'est gardé, **avant** d'ouvrir la réception. C'est la même relecture juridique que celle qui tient l'inscription fermée.

## Alternatives écartées

- **Le SDK de Sentry** dans le serveur : c'est une dépendance lourde. Il envoie par défaut le nom d'hôte, les IP, les variables et le fil des événements, donc il faudrait retirer plutôt que choisir. Il pousse aussi vers un service tiers. La demande l'exclut sans accord.
- **Un Sentry ou un GlitchTip auto-hébergé sur l'OVH**, avec notre propre client minimal : c'est possible plus tard, comme simple récepteur si la page de `pfclub` ne suffit plus. Mais il a sa propre base, ses mises à jour et sa surface d'attaque, pour un volume qu'on ne connaît pas encore.
- **Exporter OpenTelemetry vers un collecteur du projet** : l'outil n'est pas fait pour ça. Les traces et les métriques portent des routes, des durées et des volumes qui décrivent l'usage du foyer, pas les erreurs.
- **Envoyer les lignes de journal nettoyées par un filtre** : un filtre oublie toujours une forme, comme un chemin Windows, un titre entre crochets ou une adresse IPv6. Une liste blanche ne peut pas oublier.

## À décider par l'utilisateur

1. ~~Faire le lot 0~~ : **fait le 2026-11-28**, à la demande de l'utilisateur.
2. **Ouvrir la réception.** ~~Déployer `pfclub`~~ : fait le 2026-11-28 (migration `00003`, voir `docs/operations/club.md`). Restent : la page de confidentialité du site, avant que des serveurs envoient (relecture juridique) ; publier le site avec la section Gestion › Erreurs ; ~~régler l'adresse dans chaque serveur~~ : depuis le 2026-11-29, l'adresse du projet est intégrée et l'administrateur active l'envoi dans les paramètres.
3. ~~L'envoi automatique~~ : **décidé le 2026-11-28**. Une fenêtre demande par défaut à chaque erreur importante, l'envoi automatique est un choix de l'administrateur (§ 2). Restent à valider : la définition d'« erreur importante » et le rythme (une fenêtre toutes les 10 minutes au plus).
4. **La durée de conservation** des rapports reçus (90 jours proposés).
5. ~~La page des erreurs récentes~~ : faite avec le lot 0 (Gestion › Serveur › Erreurs récentes).

## Lot 0 : ce qui est construit (2026-11-28)

- **Serveur, `internal/errorreport`.**
  - `Build` construit le rapport d'un groupe d'erreurs récentes, champ par champ (§ 1). Le schéma est numéroté (`schema: 1`).
  - Le réducteur traite les lignes de texte : guillemets, URL, e-mails, IP v4 et v6, adresses mémoire et longs nombres sont remplacés ; une ligne qui garde un `/` ou un `\` est retirée.
  - La commande FFmpeg est réduite : l'entrée et la sortie deviennent `<input>` et `<output>`. Les options à texte libre ou à fichier (`-metadata`, `-hls_segment_filename`…) deviennent `<value>`, et les valeurs de filtre qui nomment un fichier deviennent `<path>`. Dans un graphe de filtres, une division (`iw/ih`, `24000/1001`) reste.
  - Un test piège chaque champ avec un titre, des chemins Unix et Windows, un e-mail, des IP, un identifiant de compte et de requête et un nom d'hôte.
- **Le journal ajoute** `error_types` et `error_class` à toute ligne WARN ou ERROR qui porte une erreur. `error_class` vient d'une liste fermée : `ENOSPC`, `EACCES`, `deadline_exceeded`, `not_exist`…
- **Le service** garde le choix (`ask` par défaut, ou `never` ; `auto` est refusé, avec le code `not_available_yet`, jusqu'au lot 1). Il garde aussi les empreintes déjà demandées, dans `DATA_DIR/error-reports.json` : jamais un rapport, et elles sont oubliées à chaque nouvelle version. À chaque nouvelle erreur importante, il publie `error_report.pending`, au plus une fois toutes les 10 minutes.
- **Routes** :
  - `GET /api/v1/admin/errors/{groupId}/report` (aperçu) ;
  - `GET /api/v1/admin/error-reports` (choix et erreurs en attente, avec leur rapport) ;
  - `PUT …/settings` ;
  - `POST …/answers`.
- **Web.**
  - La fenêtre s'ouvre partout dans l'interface, pour un administrateur. Elle propose « Voir ce qui sera copié », « Copier le rapport », « Ne pas envoyer », « Plus tard » et « Ne plus me demander ».
  - La copie passe par le presse-papiers, ou par une sélection quand le navigateur le refuse, par exemple en HTTP simple sur le réseau du foyer.
  - La page Gestion › Serveur › Erreurs récentes contient le réglage, les groupes avec leurs dernières lignes, « Voir le rapport » et « Vider la liste ».
- **Essayé** sur un serveur local avec une vraie erreur : un FFmpeg trop ancien au démarrage. La fenêtre s'ouvre, et l'aperçu ne contient pas le chemin du binaire, que la ligne de journal contient. La copie enregistre la réponse et la fenêtre ne revient pas.

## Lot 1 : ce qui est construit (2026-11-28 ; réception déployée, envoi pas encore activé)

- **Réception, `pfclub`** (`server/internal/club/errorreports.go`, migration `00003`).
  - `POST /api/error-reports` : un rapport JSON strict de 32 Kio au plus, sans cookie, sans compte et sans origine (un serveur n'est pas un navigateur).
  - Le rapport est revérifié par `errorreport.Validate` : chaque champ doit être ce que `Build` produit. Le moindre texte libre, ou un champ inconnu, fait refuser le rapport entier.
  - Limites en mémoire : 60 par heure et par adresse, 5 000 par jour en tout. L'adresse n'est jamais écrite.
  - Le stockage tient une ligne par empreinte et par version : le dernier rapport, le nombre de rapports et d'occurrences, et l'état pour l'équipe (nouveau, pris en compte, corrigé, ignoré). Une erreur corrigée qui revient redevient nouvelle. Les lignes sont oubliées 90 jours après le dernier rapport.
  - La permission `error_reports.read` est donnée par la migration au propriétaire et à l'administrateur. Elle ouvre `GET /api/admin/error-reports` et `POST /api/admin/error-reports/{empreinte}/{version}`, et chaque changement d'état est écrit au journal de l'équipe.
  - Sur le site, la section **Gestion › Erreurs** est réservée à cette permission.
- **Serveur.**
  - **Un interrupteur dans les paramètres du serveur** (2026-11-29, demande de l'utilisateur) : « Envoyer les rapports à l'équipe ProtoFlix », dans Gestion › Serveur › Erreurs récentes, **désactivé par défaut**.
    - Tant qu'il est éteint, rien ne part : les rapports se copient seulement.
    - On l'allume après un rappel de ce qui part et vers où. L'éteindre ramène l'envoi automatique à « Demander ».
    - Il est gardé dans `DATA_DIR/error-reports.json`, avec le choix du mode. Il s'éteint de lui-même si la liste des champs change.
  - **L'adresse du projet est intégrée** (`https://protoflix.club/api/error-reports`). `PROTOFLIX_ERROR_REPORTS_URL` ne sert plus qu'à la remplacer : une adresse https, ou http vers la machine elle-même pour un `pfclub` de développement. `off` retire l'interrupteur, et les rapports se copient seulement.
  - Avec elle, la fenêtre propose « Envoyer le rapport », avec « Copier à la place », « Toujours envoyer automatiquement » et « Ne plus me demander ».
  - L'envoi passe par `platform/outbound` (hôte déclaré, pas de redirection, 15 s), et le rapport est revalidé avant de partir.
  - L'envoi automatique se choisit après un rappel de ce qui part. Il envoie au plus une fois par heure. Il repasse à « Demander » si la liste des champs change (`schema`) ou si l'adresse disparaît.
  - Route nouvelle : `POST /api/v1/admin/error-reports/send`. La réponse « sent » ne peut pas être déclarée par l'API : seul un envoi réussi l'écrit.
- **La référence des erreurs**, partout.
  - Une erreur 5xx montre « Référence : 4f2a1c9e0b7d » : les 12 premiers caractères du `correlation_id`, sur le web, la TV et le mobile (`ApiError.correlationId` et `reference`).
  - La page des erreurs récentes la retrouve : champ « Retrouver une référence », et `?correlation_id=` accepte un préfixe de 8 caractères ou plus.
- **Essayé de bout en bout** sur ce PC : un `pfclub -dev` local, un serveur ProtoFlix réglé vers lui, et une vraie erreur.
  - La fenêtre propose « Envoyer », et le rapport arrive dans la base de `pfclub` sans chemin, sans adresse et sans identifiant.
  - Le choix de l'envoi automatique demande confirmation.
  - Un test Go relie aussi l'expéditeur du serveur à la vraie réception (`TestServerSenderReachesTheReception`).

## Les erreurs des applications (2026-11-29)

Le § 5 est fait. Les applications envoient leurs erreurs à leur serveur (`POST /api/v1/me/client-errors`), qui les range avec les siennes : composants `app.web`, `app.tv` et `app.mobile`, regroupées par type d'erreur et par écran.

Un rapport au projet construit à partir d'elles n'en garde que :
- le type (`app error: TypeError`) ;
- le niveau ;
- les champs communs.

Le message et la pile restent sur le serveur. L'écran ne sert pas d'endroit du code dans le rapport, parce qu'il vient du client.

Au même moment, les plantages du serveur sont devenus des erreurs : ceux d'une goroutine que rien ne rattrape, écrits par Go dans `crash.log` puis relus au démarrage suivant. Ils ouvrent la fenêtre comme les autres erreurs importantes.

## Retours de la revue V1 (2026-11-29)

La session web a essayé la fenêtre sur le Pixel et a fait deux remarques.

- **Un rapport d'application ne disait rien d'utile** : seulement `app error: TypeError`, sans écran ni endroit du code.
  - Le rapport porte maintenant l'écran et l'endroit du code de l'application, comme source : `/titre/{x} (assets/index-Bx9_k.js:1:23456)` sur le web, `PlayerScreen.play (PlayerScreen.kt:812)` sur Android.
  - L'écran est la **route déclarée dans le code** (`titre/:id`), jamais les valeurs de l'adresse.
  - Le fichier est celui du script construit, retrouvé par sa source map, sans l'hôte.
  - Le **message d'erreur n'entre toujours pas dans le rapport** : c'est du texte libre, qui peut citer un titre. L'administrateur le lit, avec la pile, dans Erreurs récentes sur son serveur.
  - `pfclub` a été redéployé le 2026-11-29 (accord de l'utilisateur) pour accepter ce format.
- **« Plus tard » revenait à chaque page.** Il tient maintenant un jour sur l'appareil (`localStorage`). Une réponse que le serveur n'a pas prise revient, elle, à la page suivante.

## V2 : journaux sur disque, diagnostic, alertes, source maps (2026-12-11)

Demandé pour la V2 (feuille de route, « Journaux »). Le détail est dans `docs/operations/observability.md`, § 2.

- **Fichiers sur disque**, en plus de journald ou de Docker : `DATA_DIR/logs/protoflix.log`, mis de côté à 10 Mio ou 24 h et compressé, gardé 14 jours et 200 Mio au plus (`PROTOFLIX_LOG_DIR`, `PROTOFLIX_LOG_MAX_MIB`, `PROTOFLIX_LOG_KEEP_DAYS`). Bibliothèque standard seule (`compress/gzip`). Un fichier qui ne s'écrit pas n'arrête jamais le journal.
- **Paquet de diagnostic**, à copier ou télécharger depuis Erreurs récentes (`GET /api/v1/admin/diagnostic`). Il est fait comme un rapport : chaque partie est choisie champ par champ, et chaque texte passe par le même réducteur. Les lignes du journal sont reconstruites par liste blanche (`errorreport.ReduceLogLine`), pas filtrées. Un test y piège des titres, des chemins Unix et Windows, des IP, des jetons, des identifiants et des noms de bibliothèque.
  - Écart avec le § 1 : le paquet garde l'heure des lignes, à la seconde. Il sert à lire un journal, ce qu'on ne fait pas sans l'ordre et l'écart des lignes. Il ne part jamais seul : l'administrateur le copie ou le télécharge, et choisit à qui le donner.
- **Une erreur qui se répète** (10 lignes du même groupe, niveau `ERROR`, en une heure) prévient les administrateurs par une notification `errors.repeated` (ADR 0034) : une par erreur et par jour, une au plus toutes les 30 minutes. Une ligne d'une requête que son client a abandonnée ne compte pas : contexte annulé, erreur `canceled`, ou `EPIPE` et `ECONNRESET` pendant une requête. Le groupe la garde pour la page, avec son compte habituel.
- **Source maps du web** : faites à la construction de production, sorties de ce qui est servi, gardées par le projet dans une archive non publiée, et lues par `web/scripts/unmap.mjs` (décodeur écrit ici, vérifié contre `source-map-js` sur 452 081 positions : 87 écarts, tous à des colonnes que deux correspondances partagent dans une bibliothèque). Le serveur refuse tout `.map`.

## Suites

- ~~La fenêtre sur la TV et le mobile~~ : faite le 2026-11-28.
  - **Téléphone** : la fenêtre s'ouvre pour un administrateur, à l'ouverture de l'application et à chaque `error_report.pending`. Elle propose « Envoyer » (si le serveur peut envoyer), « Copier », « Ne pas envoyer », « Plus tard » et « Ne plus me demander ». L'envoi automatique se choisit sur le site.
  - **TV** : sans presse-papiers, elle ne demande que si le serveur peut envoyer (« Envoyer », « Ne pas envoyer », « Plus tard »). Elle ne s'ouvre jamais pendant une lecture ni sur l'économiseur d'écran.
  - Les deux passent par `core` (`ErrorReports.kt`) et montrent le rapport tel que le serveur l'a construit. La TV a été essayée le 2026-11-28 sur la TV de référence (HYUNDAI 4K), en version de débogage installée à côté de l'application habituelle puis retirée.
    - La fenêtre s'ouvre ; « Envoyer » à la télécommande fait arriver le rapport, et le focus revient à la page.
    - L'essai a corrigé un défaut : la page avait déjà pris le focus, si bien que la télécommande restait sur le menu derrière la fenêtre. La fenêtre prend maintenant le focus, et les flèches restent entre ses trois boutons.
    - Depuis le 2026-11-29, « Rapport envoyé » s'affiche en haut à droite pendant quatre secondes.
  - **Un vrai plantage de l'application TV** a été essayé le 2026-11-29 (`adb shell am crash`, application de débogage sur la TV de référence, retirée ensuite). La note est écrite sur la TV au moment du plantage. Au redémarrage, le serveur la reçoit en erreur sous `app.tv`, avec la version, puis la TV l'efface.
  - **Essayé le 2026-11-28 sur le Pixel 9 Pro** (application de débogage), avec un serveur local, un `pfclub` de développement et une vraie erreur.
    - La fenêtre s'ouvre à la connexion et montre le rapport en entier.
    - « Envoyer » fait arriver le rapport dans `pfclub` ; « Copier » le met dans le presse-papiers d'Android ; « Ne pas envoyer » ferme la fenêtre. Chaque réponse est enregistrée par le serveur.
    - Après un redémarrage du serveur, la fenêtre revient seule, en quelques secondes.
    - L'essai a corrigé un défaut : le message de confirmation s'affichait sur la barre d'état au lieu d'en bas de l'écran.
- **Texte de confidentialité** : un projet est dans `docs/legal/confidentialite-site.md`, à relire avant de le publier sur le site.
