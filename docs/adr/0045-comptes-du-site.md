# ADR 0045 — Les comptes du site protoflix.club et les rôles de l'équipe

- **Statut** : Proposé, le 2026-11-10. Décisions de l'utilisateur prises le même jour (voir la fin). Déployé le même jour, réservé à l'équipe (voir « État »).
- **Date** : 2026-11-10
- **Remplace en partie** : ADR 0039, pour les comptes d'auteurs, le jeton unique du relecteur et les pages du service. Le parcours d'une soumission, la vérification automatique et la signature sur le poste de l'éditeur ne changent pas.

## Contexte

L'ADR 0039 donne un compte aux seuls auteurs de modules : une adresse, un lien par courriel, pas de mot de passe. Le relecteur, lui, n'a qu'un jeton. L'utilisateur demande, le 2026-11-10 :

- **« Mon compte »** à la place de « l'espace auteur ». Un compte s'ouvre qu'on soit auteur ou non, et doit être un vrai système de compte.
- **L'espace de gestion** sur de vrais comptes, avec des rôles et des permissions (RBAC).
- **Un site qui n'est plus d'une seule page** : les modules ont leur page, et le compte la sienne.

## Décision

### Un service, le même domaine

Le service de soumission devient **le service du site**, `pfclub` (`server/cmd/pfclub`) :

- **Paquets.** `server/internal/club` tient les comptes, les rôles, les suivis, les avis et les signalements. `server/internal/submissions` garde les soumissions et s'appuie sur les comptes de `club`.
- **Même adresse que le site.** Caddy envoie `https://protoflix.club/api/*` au service (`127.0.0.1:8130`) et sert les pages statiques pour le reste. Les pages et l'API sont donc sur la même origine : un cookie suffit, sans CORS, et la CSP du site reste `connect-src 'self'`.
- **Pages.** Les pages du service, en HTML sans script, disparaissent : « Mon compte » (`/compte/`) et la gestion (`/gestion/`) sont des pages du site qui parlent à l'API.
- **Adresse abandonnée.** `soumettre.modules.protoflix.club` n'est plus prévue. Elle n'a jamais été ouverte.
- **Stockage.** Le service passe à **SQLite** (`modernc.org/sqlite`, déjà dans le dépôt, ADR 0019). La base est un seul fichier en WAL, avec ses migrations embarquées. Les fichiers `.pfmod` restent dans un dossier à part. `state.json` disparaît. Le service n'a jamais été déployé : il n'y a rien à importer.

### Le compte

- **Ouverture.** Un compte s'ouvre avec une adresse, un nom affiché et un mot de passe, par n'importe qui. Rien n'est public tant que l'adresse n'est pas vérifiée par un lien. Une adresse jamais vérifiée est oubliée au bout d'un jour.
- **Mot de passe.**
  - Il fait 10 caractères au moins et est haché en Argon2id, avec le `Hasher` du serveur (`identity`).
  - Il est refusé s'il vaut l'adresse ou le nom.
  - Il se choisit après avoir ouvert le lien de vérification, jamais dans le formulaire d'inscription *(depuis le 2026-12-22, audit D2)* : `POST /api/account/verify` prend `{token, password}`, et répond `password_required`, sans user le lien, quand le mot de passe manque.
  - Le changer ferme les autres sessions et propose de révoquer les jetons d'API (`revoke_tokens`) ; le courriel dit s'il en reste *(jetons : depuis le 2026-12-22, audit D3)*. Une réinitialisation, elle, les révoque toujours.
- **Lien par courriel**, en secours : une connexion par un lien valable 15 minutes et utilisable une fois. Le même mécanisme sert à l'oubli du mot de passe.
- **Double authentification TOTP** (RFC 6238, SHA-1, 6 chiffres, 30 s, une période de tolérance, un code jamais accepté deux fois) :
  - **facultative** pour un membre ;
  - **obligatoire** pour tout compte qui tient une permission de l'équipe : sans elle, la gestion refuse et dit pourquoi ;
  - une fois active, elle s'applique aussi à la connexion par lien, et au changement d'adresse, qui demande un code en plus du mot de passe *(depuis le 2026-12-22, audit D3)* ;
  - **10 codes de secours** à usage unique, hachés, montrés une seule fois.
- **Sessions.**
  - Cookie `__Host-pf_session`, `HttpOnly`, `Secure`, `SameSite=Strict`, opaque. La base n'en garde que l'empreinte SHA-256.
  - Durée : 30 jours, et 7 jours sans activité. Pour un compte de l'équipe : 12 heures.
  - La liste des sessions se voit et chacune se ferme une par une.
  - **Confirmation récente** : une action sensible de l'équipe (rôles, suppression d'un compte, jetons) demande un code TOTP de moins de 10 minutes.
- **Requêtes qui changent quelque chose** : en JSON seulement, avec un en-tête `Origin` égal à l'adresse du site. Un formulaire d'un autre site ne passe pas.
- **Limites.**
  - 20 inscriptions par jour et par adresse IP.
  - 5 liens par heure et par adresse électronique.
  - 10 échecs de connexion par compte en 15 minutes, puis 30 par adresse IP.
  - 10 signalements et 30 avis par jour et par compte.
  - Un refus de connexion ne dit jamais si l'adresse existe.
- **Suppression du compte**, par le compte lui-même (mot de passe ou lien) :
  - tout part : sessions, suivis, avis, échanges, fichiers ;
  - les signalements restent pour l'équipe, sans le nom ;
  - les versions publiées restent dans le dépôt avec le nom d'auteur, comme le disent les conditions (ADR 0039).

### Ce qu'un compte apporte, auteur ou non

- **Suivre.**
  - Suivre ProtoFlix et des modules : un courriel quand une version sort.
  - Le service lit l'index signé du dépôt (ADR 0024) toutes les heures et compare les versions.
  - Chaque courriel porte un lien pour arrêter, sans connexion.
- **Noter.**
  - Une note de 1 à 5 et un avis de 1 000 caractères au plus, une seule fois par compte et par module communautaire, modifiable.
  - Les avis sont publics, avec le nom affiché.
  - L'équipe peut masquer un avis, avec un motif que voit son auteur.
- **Signaler** un module ou un avis : un motif (sécurité, ne fonctionne pas, trompeur, droits, autre) et un texte. Celui qui signale suit l'état (ouvert, en cours, traité, écarté) et les réponses de l'équipe.
- **Devenir auteur.**
  - Il faut accepter les conditions des auteurs, dont la version acceptée est gardée, et choisir un nom d'auteur.
  - Le compte peut alors envoyer des modules et suivre ses soumissions, comme dans l'ADR 0039.
  - Être auteur est un état du compte, pas un rôle de l'équipe.

### Les rôles de l'équipe (RBAC)

**Les permissions sont fixées dans le code**, et le service n'en connaît pas d'autres :

| Permission | Ce qu'elle ouvre |
|---|---|
| `submissions.review` | La file de relecture : fiche, fichier, décisions, échanges avec l'auteur |
| `submissions.publish` | Marquer une soumission publiée (`pfrepo community published`) |
| `reports.handle` | Les signalements : état, réponses |
| `ratings.moderate` | Masquer et rétablir un avis |
| `accounts.read` | Voir les comptes, leur état et leurs rôles |
| `accounts.manage` | Suspendre, rétablir, supprimer un compte, retirer sa double authentification |
| `roles.assign` | Donner ou retirer un rôle |
| `roles.manage` | Créer, modifier et supprimer les rôles |
| `audit.read` | Lire le journal de l'équipe |

**Les rôles sont modifiables dans la gestion.** Un rôle est un nom, une description et un ensemble de permissions. Quatre rôles sont posés à la création de la base :

- **Propriétaire** : toutes les permissions. Intouchable : on ne peut ni le modifier ni le supprimer.
- **Administrateur** : toutes les permissions, sauf `roles.manage`.
- **Relecteur** : `submissions.review` et `submissions.publish`.
- **Modérateur** : `reports.handle`, `ratings.moderate` et `accounts.read`.

Les trois derniers se modifient comme les autres.

**Règles contre l'élévation de privilèges :**

- On ne donne, ne retire, ne crée ou ne modifie qu'un rôle dont les permissions sont toutes les siennes.
- On ne change pas ses propres rôles.
- Seul un propriétaire donne ou retire le rôle Propriétaire, et il en reste toujours un.
- Un compte suspendu perd aussitôt ses sessions et ses jetons.

**Premier propriétaire.** Il est désigné sur le serveur, par `pfclub owner -email <adresse>`, jamais depuis le web. La commande ne fonctionne que sur un compte à l'adresse vérifiée.

**Jetons d'API**, pour `pfrepo community` :

- Un compte de l'équipe crée des jetons personnels (`pfc_…`), montrés une seule fois. La base n'en garde que l'empreinte.
- Chaque jeton porte une partie de ses permissions et une date de fin d'au plus un an.
- Il s'envoie en `Authorization: Bearer`.
- Il perd ce que son compte perd.
- Le jeton unique du relecteur disparaît.

**Journal de l'équipe.**

- Il garde chaque action de l'équipe et chaque changement de rôle : qui, quoi, sur quoi, quand.
- Il est conservé un an.
- On ne peut ni le modifier ni le supprimer depuis le service.

### L'API

Tout est en JSON sous `/api/`. Les erreurs ont la forme `{ "error": { "code", "message" } }`, avec le message en français. Les noms de routes sont en anglais, comme ceux du serveur.

| Groupe | Routes |
|---|---|
| Session | `POST /api/account/signup`, `/verify`, `/signin`, `/signin/totp`, `/link`, `/link/use`, `/forgot`, `/forgot/reset`, `/signout` |
| Compte | `GET /api/account` (profil, auteur, permissions, double authentification) ; `PATCH /api/account` ; `POST /api/account/password`, `/email`, `/delete` ; `POST /api/account/totp/start`, `/totp/enable`, `/totp/disable`, `/confirm` ; `GET /api/account/sessions`, `DELETE /api/account/sessions/{id}` ; `GET, POST /api/account/tokens`, `DELETE /api/account/tokens/{id}` |
| Membre | `GET /api/account/follows`, `PUT, DELETE /api/account/follows/{target}` ; `GET /api/modules/{id}/ratings`, `PUT, DELETE /api/modules/{id}/ratings/mine` ; `POST /api/reports`, `GET /api/account/reports`, `GET /api/account/reports/{id}`, `POST /api/account/reports/{id}/messages` |
| Auteur | `POST /api/account/author` ; `GET, POST /api/account/submissions` ; `GET /api/account/submissions/{id}` ; `POST /api/account/submissions/{id}/messages` |
| Équipe | `GET /api/review/submissions…` (les routes de l'ADR 0039, gardées pour `pfrepo`) ; `GET /api/admin/reports`, `POST /api/admin/reports/{id}` ; `GET /api/admin/ratings`, `POST /api/admin/ratings/{id}/hide`, `/show` ; `GET /api/admin/accounts`, `GET /api/admin/accounts/{id}`, `POST /api/admin/accounts/{id}/suspend`, `/restore`, `/reset-totp`, `/delete`, `PUT /api/admin/accounts/{id}/roles` ; `GET, POST /api/admin/roles`, `PUT, DELETE /api/admin/roles/{id}` ; `GET /api/admin/audit` ; `GET /api/admin/permissions` |

Chaque route de l'équipe vérifie sa permission. Une permission absente répond 403, avec le nom de la permission.

### Vie privée

- **Données gardées.** L'adresse électronique, le nom, l'empreinte du mot de passe et le secret TOTP, chiffré avec une clé lue dans un fichier. S'y ajoutent les suivis, avis, signalements, soumissions et sessions : appareil résumé et dernière activité, sans adresse IP.
- **Adresses IP.** Le service les garde en mémoire seulement, un jour au plus, pour les limites. Les journaux de Caddy les gardent 7 jours.
- **Textes juridiques.** La politique de confidentialité du site et celle de la soumission (`docs/legal/`) sont à refondre en une seule. Les conditions des auteurs restent, et s'ajoutent des conditions d'utilisation des comptes. **Tous ces textes sont à faire relire par l'avocat avant l'ouverture.**

## Alternatives

| Option | Pour | Contre | Décision |
|---|---|---|---|
| Garder les comptes d'auteurs par lien seul | Déjà construit | Pas un vrai compte ; rien pour qui n'est pas auteur ; un jeton unique pour l'équipe | Écarté par l'utilisateur |
| Clés d'accès (passkeys) | Les plus sûres | Lourdes à faire sans dépendance | Plus tard, en plus du mot de passe |
| Rôles fixes dans le code | Plus simple | Moins souple pour l'équipe | Écarté par l'utilisateur |
| Un fournisseur d'identité (Keycloak, Authentik) | Tout est prêt | Un service lourd de plus sur la machine de Klarvi, contraire à « peu de dépendances » | Écarté |
| Garder le fichier JSON | Sauvegarde par copie | Comptes, sessions, avis et journal : trop d'écritures et de recherches | Écarté pour SQLite |
| L'API sur un sous-domaine | Séparation | Cookies inter-sites, CORS, CSP élargie | Écarté pour le même domaine |

## Décisions de l'utilisateur (2026-11-10)

1. **Connexion** : par mot de passe, avec le lien par courriel en secours. La double authentification TOTP est obligatoire pour l'équipe et facultative pour les autres.
2. **Ce qu'apporte un compte** : suivre les versions, noter les modules, signaler un module, devenir auteur.
3. **Rôles** : modifiables dans la gestion, avec des permissions fixées dans le code. Le rôle Propriétaire est intouchable.

Le déploiement sur le serveur OVH attend toujours son accord.

## État (2026-11-10)

Construit et essayé. **Déployé le 2026-11-10 sur le serveur OVH, réservé à l'équipe**, avec l'accord de l'utilisateur :

- Caddy envoie `https://protoflix.club/api/*` au service.
- Les courriels partent de `noreply@protoflix.club`, une boîte de Klarvi Mail.
- Les inscriptions sont fermées (`PFCLUB_SIGNUP=closed`, choix de l'utilisateur) jusqu'à la relecture des textes juridiques.
- Les comptes de l'équipe se font sur le serveur (`pfclub account`).
- `GET /api/status` dit aux pages si l'inscription est ouverte.

Le site (`/compte/`, `/gestion/`) se construit à part, sur cette API.

- **`server/internal/club`** : les comptes, les sessions, la double authentification, les rôles, les jetons, les suivis, les avis, les signalements, le journal et l'API JSON. Les migrations sont embarquées ; la base est `club.db`, en WAL.
  - Les liens de vérification, de connexion et d'oubli, les cookies, les défis TOTP et les jetons ne sont gardés que par leur empreinte SHA-256. Les codes de secours le sont par un HMAC sous la clé du service, et le secret TOTP est chiffré en AES-GCM avec cette clé, lié au compte.
  - À l'inscription, le nom voyage avec le lien de vérification et ne s'applique qu'en le suivant. Jusqu'au 2026-12-22, le mot de passe voyageait aussi : deux inscriptions sur la même adresse envoyaient deux liens à son titulaire, et suivre le mauvais donnait le compte à l'autre personne.
  - Le journal refuse toute modification (déclencheur SQLite) ; le ménage n'en retire que ce qui a plus d'un an.
  - Les règles contre l'élévation de privilèges, l'expiration des sessions, l'en-tête `Origin`, les limites et les vecteurs de la RFC 6238 ont leurs tests.
- **`server/internal/submissions`** : les soumissions passent dans la même base. Un auteur est un compte qui a accepté les conditions ; les pages HTML du service et le jeton unique du relecteur sont retirés. Les routes `/api/review/submissions…` restent, avec les mêmes réponses, ouvertes par un jeton personnel ou une session de l'équipe.
- **`server/cmd/pfclub`** remplace `pfsubmit` : le service, `pfclub owner -email` pour le premier propriétaire, `pfclub backup -o` pour une copie de la base. Un mode de développement (`go run ./cmd/pfclub -dev -seed`) écrit les courriels sur la sortie d'erreur et pose des comptes de démonstration.
- **`pfrepo community`** envoie un jeton personnel `pfc_…` au lieu du jeton du relecteur.
- **Déploiement préparé, non fait** : `deploy/club/` (unité systemd, exemple d'environnement, bloc Caddy) et `docs/operations/club.md`.

**Précisions de la construction :**

- **Suivre ProtoFlix** lit le manifeste signé des versions du serveur (ADR 0027), `PFCLUB_RELEASE_URL`, en plus de l'index des modules. Sans lui, on peut suivre ProtoFlix mais aucun courriel ne part.
- **Noter** : un module communautaire est un module publié par une soumission, ou dont l'identifiant commence par `x.` dans l'index. Un auteur ne note pas son propre module. Un avis modifié reste masqué s'il l'était.
- **Confirmation récente** : demandée pour donner ou retirer un rôle, créer, modifier ou supprimer un rôle, supprimer un compte, retirer la double authentification d'un compte et créer un jeton. Un jeton ne fait jamais ces actions : elles se font depuis une session.
- **Session de l'équipe** : la durée de 12 heures s'applique dès qu'un compte tient une permission, même à une session ouverte avant.
- **Suspension** : un compte de l'équipe ne suspend, ne supprime ou ne retire la double authentification que d'un compte dont il tient toutes les permissions.
- **Mot de passe oublié** : le nouveau mot de passe ferme toutes les sessions ; on se reconnecte ensuite.

**Reste à faire avant l'ouverture :**

1. Les pages `/compte/` et `/gestion/` du site, sur cette API.
2. La politique de confidentialité unique et les conditions d'utilisation des comptes, relues par l'avocat.
3. L'accord de l'utilisateur pour le déploiement sur OVH : le compte système, la clé TOTP, le compte SMTP chez Klarvi et Caddy.
