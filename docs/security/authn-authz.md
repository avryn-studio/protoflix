# Authentification et autorisations

> État au 2026-11-29, relu sur le code pendant l'audit V1 (`audit-v1.md`, zone 1). Ce document dit **ce que fait le code**. Ce qui n'est pas fait est marqué **non fait**. Décisions associées : ADR 0008 (identifiants opaques), 0009 (comptes, sessions par appareil, code rapide), 0017 (téléchargements), 0018 (bibliothèque privée), 0040 (accueil des proches), 0046 (connexion par nom d'utilisateur, proposée), 0056 (mot de passe oublié), 0060 (double authentification).

## 1. Comptes

### 1.1 Un compte par personne

Il n'y a **pas** de profils sous un compte. Chaque personne du foyer ou du cercle a **son propre compte** :

- e-mail (identifiant de connexion) et mot de passe (Argon2id) ;
- rôle : `admin`, `adult` ou `child` ;
- nom affiché, couleur et langue (identification visuelle sur les appareils partagés) ;
- droits réglés par l'administrateur (§ 6.2).

La progression, l'historique, « Ma liste », les préférences de lecture et la bibliothèque privée appartiennent au **compte**. L'e-mail ne se change pas depuis le compte.

### 1.2 Rôles

| Rôle | Portée |
|---|---|
| `admin` | Administration : bibliothèques, comptes et droits, invitations, tâches, diagnostics, journaux, modules. **Ne voit pas** les données privées des autres comptes (§ 7), sauf l'historique des lectures (décision du 2026-11-07). |
| `adult` | Navigation et lecture dans les bibliothèques accordées, selon ses droits ; gestion de son compte, de ses appareils et de sa bibliothèque privée. |
| `child` | Comme `adult`, avec une limite d'âge toujours présente et sans TV en direct par défaut. |

Pas de rôle personnalisé en V1 : la combinaison « rôle + droits par compte » couvre l'usage d'un foyer.

Garde-fous codés (`identity/admin.go`) :

- le dernier administrateur actif ne peut être ni rétrogradé ni désactivé ;
- personne ne supprime son propre compte ;
- passer un compte en `child` lui impose une limite d'âge et lui retire la TV en direct ;
- toute vérification d'administration passe par `Principal.IsAdmin()`, qui refuse une session ouverte par code rapide (§ 3.3).

### 1.3 Le compte maître

Le **compte maître** est celui qui a créé le serveur : il est lu dans l'événement d'audit `server.setup`. S'il n'est plus administrateur actif, c'est le plus ancien administrateur actif qui l'est (`OwnerAccount`). `GET /api/v1/accounts` le marque d'un `owner: true`.

**Lui seul agit sur le compte d'un autre administrateur** : réinitialisation du mot de passe, rôle, état, droits, double authentification, suppression. Chaque administrateur garde la main sur son propre compte, et tout administrateur sur les comptes adultes et enfants. Décision du propriétaire du 2026-11-29 (audit V1, § 1.1) : sans elle, un administrateur pouvait prendre le compte d'un autre en réinitialisant son mot de passe.

**Rien de ce qu'un accès a donné ne lui survit** (audit de décembre 2026) : un jumelage approuvé, un lien de connexion ou un code de réinitialisation ne vaut plus une fois le mot de passe changé, l'appareil retiré ou la session fermée par révocation. Un administrateur qui perd ce rôle perd aussi les invitations encore ouvertes et les codes qu'il avait créés. Retirer sa propre double authentification demande le mot de passe, même par la route des administrateurs.

### 1.4 Adhésion sur invitation uniquement

- **Premier démarrage** : le premier administrateur se crée depuis le réseau local seulement, avec un code de 8 caractères. Ce code est renouvelé à chaque démarrage, écrit dans les journaux et dans `DATA_DIR/setup-code` (mode 0600), puis effacé dès que l'administrateur existe. `PROTOFLIX_SETUP_TOKEN` peut le fixer.
- **Ensuite** : pas d'inscription libre. L'administrateur crée une invitation ; la personne ouvre `/invitation/:code` et crée son compte.
- Invitation : code aléatoire de 144 bits, gardé **haché**, **usage unique**, 7 jours, révocable, avec rôle et droits fixés par l'administrateur. Un code utilisé ou expiré donne la même erreur qu'un code inconnu.

## 2. Mots de passe

- **Argon2id**, `m = 19 Mio`, `t = 2`, `p = 1`, sel de 16 octets, clé de 32 octets, au format PHC (`identity/password.go`). C'est le minimum de l'OWASP, retenu pour les petites machines (Pixel 6, N100). Les paramètres sont gardés avec le hachage : un hachage plus faible est refait à la connexion suivante.
- **4 calculs Argon2 au plus à la fois** sur le serveur. Au-delà, les demandes attendent leur tour, sans plafond de file : c'est un risque connu (revue du 2026-11-07).
- **8 à 256 caractères**, comptés en caractères ; pas de règle de composition (choix du 2026-11-05). Sont refusés, par une vérification locale sans appel externe (`identity/validate.go`) :
  - l'e-mail lui-même, ou sa partie locale à peine modifiée ;
  - les mots de passe les plus courants (liste embarquée) ;
  - un caractère répété, une suite (`12345678`, `abcdefgh`), une rangée de clavier (`azertyuiop`, `qwertyui`).
- Même réponse et même coût pour « compte inconnu » et « mot de passe faux » : un hachage factice est calculé pour un courriel inconnu.
- **Changer son mot de passe** demande l'ancien. Les autres sessions du compte se ferment et tous ses codes rapides s'effacent, dans une transaction.
- **Mot de passe oublié** (ADR 0056) : un code à usage unique, donné par l'administrateur (24 h, en mémoire) ou tiré de `protoflix account reset-password <email>` sur la machine (30 min, fichier `DATA_DIR/password-reset`). Les deux ferment les sessions et effacent les codes rapides. Pas d'e-mail.

## 3. Appareils partagés et sessions

### 3.1 Modèle serveur

| Table | Rôle |
|---|---|
| `devices` | Un appareil client (navigateur, TV, téléphone). Il reçoit un **secret d'appareil** de 256 bits à sa première connexion : cookie `protoflix_device` HttpOnly (400 jours) sur le web, scellé par le Keystore sur le téléphone et la TV. Seul son SHA-256 est gardé. Nom, client, dernière activité, dernier réseau (local ou distant). |
| `account_sessions` | Une session par couple **(compte, appareil)**. Jeton opaque de 256 bits ; seul son **SHA-256** est gardé. État `active`, `locked` ou `revoked` ; marque « ouverte par code rapide ». |
| `device_unlocks` | Hachage Argon2id du **code rapide** pour un couple (compte, appareil), compteur d'échecs. |
| `password_proofs` | Date du dernier mot de passe tapé pour un couple (compte, appareil) : le code rapide expire 90 jours après (§ 3.3). |
| `second_factors` | Secret TOTP et codes de secours restants d'un compte, scellés par la clé du serveur (§ 10). |

Sessions **opaques** en base (pas de JWT) : révocation immédiate, pas de clé de signature. `Authenticate` relit à chaque requête la session, l'état du compte, ses droits et l'accès distant. La date de dernière utilisation est écrite au plus une fois par minute.

### 3.2 Comptes mémorisés sur un appareil

- L'écran de connexion d'un appareil liste les comptes **mémorisés sur cet appareil** (nom affiché, couleur, façons de déverrouiller) : ceux qui ont une session non révoquée sur cet appareil.
- Cette liste n'est servie qu'à qui présente le secret d'appareil (`GET /devices/current/accounts`). Elle ne montre pas l'e-mail.
- « Se déconnecter » **verrouille** la session : le compte reste mémorisé et se déverrouille par mot de passe ou par code rapide. « Oublier ce compte » (`?forget=true`) la révoque.
- Le propriétaire d'un compte révoque n'importe lequel de ses appareils (`DELETE /me/devices/{id}`) : la session et le code rapide de cet appareil disparaissent, et ses notifications cessent (§ 3.7). **Non fait** : l'administrateur ne peut pas révoquer les appareils d'un autre compte. Il peut désactiver le compte, ce qui ferme toutes ses sessions.

### 3.3 Code rapide (4 chiffres)

- Facultatif, **par compte**, et seulement si l'administrateur l'a autorisé pour ce compte (`quick_code_allowed`).
- Valable **uniquement** sur l'appareil où il a été posé : il est lié au couple (compte, appareil).
- **5 essais faux** : le code est effacé et le mot de passe est exigé. Le compteur est durable, compté avant la vérification : une rafale n'obtient pas plus d'essais.
- **Refusé depuis l'extérieur de la maison**, sauf si l'administrateur l'autorise (`quick_code_remote`).
- **Expire 90 jours** après le dernier mot de passe tapé sur cet appareil (décision du 2026-11-29). Il n'est alors plus proposé ; s'il est tenté, il est effacé (`quick_code_locked`). Comptent comme preuve : connexion, déverrouillage ou confirmation par mot de passe, création du serveur, invitation, nouveau mot de passe, pose d'un code. Ne comptent pas : un lien QR, un jumelage.
- **Une session ouverte par code rapide n'administre pas** tant que le mot de passe n'a pas été redonné (`POST /auth/confirm-password`). Elle ne peut pas non plus poser un nouveau code, ni activer ou retirer la double authentification. Si elle donne un compte à un autre appareil, par un lien QR ou un jumelage, la session de cet appareil garde la même marque (correctif de l'audit V1, § 1.5).

**Limite assumée** : 4 chiffres, 10 000 combinaisons ; avec 5 essais, une personne qui tente au hasard a 0,05 % de chances. Le code rapide est une **commodité locale** pour passer d'un compte à l'autre sur un écran partagé, **pas** un facteur d'authentification. Il ne protège pas contre quelqu'un qui le connaît ou l'a vu taper.

### 3.4 Entrer sans mot de passe

| Moyen | Secret | Durée | Limites |
|---|---|---|---|
| **Jumelage** (`/appareil`) : la TV ou le téléphone affiche un code, un compte connecté ailleurs le saisit | 8 caractères sur 31 (environ 40 bits) ; jeton de suivi de 256 bits gardé par l'appareil | 10 min, en mémoire | 8 en attente par adresse ; 1 024 au total, dont la moitié au plus pour des demandes venues de l'extérieur. Saisir le code demande un compte et compte les erreurs. |
| **Lien QR** : le web montre `protoflix://signin?server=…&token=…`, le téléphone le lit | 256 bits | 2 min, usage unique, en mémoire | 4 en attente par compte, 1 024 au total |

Dans les deux cas, le compte doit être actif et autorisé depuis là où l'appareil se trouve. La double authentification n'est pas redemandée : la session qui se porte garante l'a déjà passée.

### 3.5 Transport et CSRF

| Client | Transport | Protection |
|---|---|---|
| Web | Cookie de session HttpOnly, `SameSite=Lax`. En HTTPS (direct, ou derrière un proxy déclaré qui le dit) : `__Host-protoflix_session`, `Secure`, et **seuls** les noms `__Host-` sont lus. En HTTP : `protoflix_session`. | Toute écriture sur `/api/` doit venir d'une origine admise (`Origin`, sinon `Referer`). Avec un cookie de session, elle doit aussi renvoyer le cookie CSRF dans `X-CSRF-Token` (double envoi). |
| Téléphone, TV | `Authorization: Bearer <jeton>` (`session_mode: "token"`), envoyé seulement à l'origine de la session | Une requête qui porte `Authorization` saute le contrôle CSRF : un site tiers ne peut pas poser cet en-tête sans prévol, et le serveur n'envoie aucun en-tête CORS. **Cela reste vrai tant qu'aucun CORS n'est ajouté.** |

Le téléphone et la TV essaient d'abord `https://` quand l'adresse est tapée sans protocole, puis `http://` (décision du 2026-11-29). Ils acceptent HTTP en clair et les autorités de certificat ajoutées par l'utilisateur, pour les serveurs à la maison.

### 3.6 Durées de vie

| Élément | Durée |
|---|---|
| Session (inactivité) | 30 jours glissants |
| Session (absolue) | 180 jours ; une connexion par mot de passe après cette date ouvre une session neuve |
| Code rapide | 90 jours après le dernier mot de passe tapé sur l'appareil |
| Défi de double authentification | 5 min, 5 essais |
| Jeton de lecture | 4 h, renouvelé pendant la lecture (§ 5) |
| Invitation | 7 jours, usage unique |
| Code de jumelage | 10 min |
| Lien QR | 2 min |
| Code de mot de passe oublié | 24 h (administrateur), 30 min (commande) |
| Code de premier démarrage | jusqu'au prochain démarrage |

**Non fait, et retiré de la doc** : les jetons d'accès et de renouvellement à rotation des applications (elles utilisent la même session que le web, et un 401 les renvoie à la connexion) ; la ressaisie du mot de passe sous 15 min pour les actions sensibles. Seule une session ouverte par code rapide doit redonner son mot de passe.

### 3.7 Révocation

- Nouveau jeton à chaque connexion, déverrouillage, jumelage, lien QR et nouveau mot de passe. Pas de rotation pendant la vie d'une session.
- Changement ou réinitialisation du mot de passe : toutes les autres sessions et tous les codes rapides du compte disparaissent.
- Désactivation du compte : toutes ses sessions sont révoquées. Les droits et l'accès distant sont relus à chaque requête, donc pris en compte à la suivante.
- Les **notifications** ne partent que vers un appareil où le compte a encore une session non révoquée et non expirée (correctif de l'audit V1, § 1.13).
- **Non fait** : le ménage des sessions révoquées ou expirées, des appareils sans session et de `audit_events` (audit V1, ouvert).

## 4. Limitation des tentatives

`identity.Throttle`, en mémoire (ADR 0013), perdu au redémarrage, ce qui est accepté. Le compteur du code rapide est, lui, **durable**.

- Chaque clé a **5 échecs** dans une fenêtre de 15 min ; les clés `account:` en ont **50**, pour qu'un inconnu ne bloque pas un compte à bon compte. Au-delà, l'attente est de 30 s, doublée à chaque échec jusqu'à 15 min. Une réussite efface la clé du compte, jamais celle de l'adresse.
- Les tentatives **en cours** comptent : une rafale envoyée d'un coup n'a pas plus d'essais que quelqu'un de patient.
- Une adresse IPv6 compte par son /64.
- Mémoire bornée à 10 000 clés, mais une clé `account:` qui compte encore des échecs n'est jamais effacée avant la fin de sa fenêtre (correctif de l'audit V1, § 1.7).

| Flux | Clés |
|---|---|
| Connexion par mot de passe | adresse ; e-mail + adresse ; `account:` + e-mail |
| Déverrouillage (mot de passe ou code rapide) | adresse ; compte + appareil |
| Changement ou confirmation du mot de passe, double authentification (mot de passe) | `pw:` + compte |
| Code de double authentification | adresse (vérifiée avant même de chercher le défi) ; `2fa:` + compte |
| Premier démarrage, lien QR, mot de passe oublié | adresse |
| Saisie d'un code de jumelage | `pairing:` + compte ; adresse |
| Recherche d'une invitation | adresse |

L'adresse du client ne vient de `X-Forwarded-For` (toutes ses lignes) que si la connexion arrive d'un proxy listé dans `PROTOFLIX_TRUSTED_PROXIES`. Une requête qui porte des en-têtes de transfert sans venir d'un proxy déclaré compte comme **distante**. Le caractère local ou distant se décide côté serveur, à partir de cette adresse et des plages locales, jamais sur la parole du client.

**Non fait** : une limite générale par compte et par famille de routes de l'API.

## 5. Jetons de lecture

Les lecteurs (`<video>`, hls.js, lecteurs natifs) demandent fichiers, listes, segments et sous-titres sans pouvoir toujours joindre `Authorization`.

- À la création d'une **session de lecture**, le serveur vérifie l'accès (bibliothèque, limite d'âge, accès distant, qualité maximale à distance) et émet un **jeton de lecture** : un HMAC-SHA256 tronqué à 16 octets sur la session de lecture et son expiration, avec une clé tirée du secret du serveur. Rien n'est gardé en base.
- Le jeton n'ouvre **que** les ressources de cette session. Il est porté dans le **chemin** (`/api/v1/media/s/{jeton}/…`) pour que les adresses relatives des listes HLS fonctionnent sans réécriture.
- 4 h au plus, renouvelé par l'API pendant la lecture. À chaque requête, la livraison vérifie que la session de lecture vit, que le compte est actif et que l'appareil est encore autorisé.
- Les journaux nomment la route, jamais le chemin brut. Une erreur d'application qui cite une adresse de média a son jeton masqué avant d'être écrite (correctif de l'audit V1, § 1.12).

Risques acceptés : le jeton peut apparaître dans les journaux du proxy ; un jeton pris à la maison reste valable dehors jusqu'à son expiration.

## 6. Modèle de permissions

### 6.1 Règles

1. **Bibliothèques partagées** : visibles seulement si accordées au compte. Sinon `404`, pas `403`, pour ne pas confirmer leur existence.
2. **Limite d'âge** par compte, toujours présente pour un `child`. Un titre **sans classement connu** est caché sous toute limite d'âge (`catalog.visibleRoot`).
3. **Accès distant** : autorisé ou non par compte, avec une **qualité maximale à distance**, appliquée par le serveur, jamais par le client.
4. **Code rapide** autorisé ou non par compte, et depuis l'extérieur ou non (§ 3.3).
5. **Bibliothèque privée** : au seul compte propriétaire (§ 7, ADR 0018). Elle n'est dans aucune liste de bibliothèques ; l'administrateur n'y a accès ni par les routes d'œuvres, ni par ses corrections, et voit « Contenu privé » à la place du titre dans les lectures. Tests : `privatespace/security_test.go`.
6. **Administration** : rôle `admin`, hors session ouverte par code rapide.

La limite d'âge et les bibliothèques sont appliquées **dans les requêtes** du catalogue, de la recherche, de « Reprendre », de la musique, des images, des aperçus, des bandes-annonces, des personnes, des sagas, des liens entre serveurs et de la lecture : toutes passent par `visibleRoot`, `visibleCollection`, `visiblePerson` ou `scoped`. La télécommande fait jouer la TV avec sa propre session, donc avec les droits du compte de la TV.

### 6.2 Droits réglés par l'administrateur (`identity.Policy`)

| Droit | Valeurs |
|---|---|
| Bibliothèques visibles | toutes, ou une liste |
| Limite d'âge | Tous publics, -10, -12, -16, aucune |
| Accès distant | oui ou non ; qualité maximale à distance |
| Code rapide | autorisé ou non ; depuis l'extérieur ou non |
| Quota de bibliothèque privée | taille (0 : désactivée) |
| Téléchargements | autorisé ou non (module désactivé par défaut) |
| TV en direct | autorisé ou non ; non pour un enfant, à moins que l'administrateur l'ouvre en connaissance de cause |
| Copies hors ligne | autorisé ou non |

### 6.3 Où vérifier : la couche domaine, pas seulement le gestionnaire

**Chaque service de domaine reçoit l'appelant (`identity.Principal` : compte, session, appareil, rôle, droits, réseau, marque « code rapide ») et vérifie lui-même l'accès à l'objet demandé.**

- Le gestionnaire HTTP authentifie (`authAPI.authed`) et peut refuser tôt (`adminOnly`). Ce refus est une **défense de plus**, pas le contrôle.
- Les listes du catalogue mettent le filtre d'accès dans le SQL ; elles ne chargent pas tout pour trier ensuite en mémoire.
- Les tâches lancées par un compte portent son identité ; les tâches du système le disent.

## 7. Confidentialité entre comptes

Sont **privés** au compte : « Ma liste », progression, préférences de lecture, bibliothèque privée (fichiers et métadonnées), appareils (l'administrateur en voit le nombre et le dernier nom).

- **L'administrateur règle les droits mais ne voit pas ces données.** Aucune route d'administration ne renvoie la liste ni le contenu de la bibliothèque privée d'un autre compte ; les services de domaine refusent l'administrateur sur ces objets, comme tout autre compte.
- Exceptions, documentées et minimales :
  - **l'historique des lectures** : l'administrateur voit qui a regardé quoi, sur quel appareil et quand (décision du 2026-11-07). Effacer son historique efface aussi ces lignes ;
  - les **lectures en cours** montrent qui lit quoi pour les bibliothèques partagées, et « Contenu privé » pour un fichier privé ;
  - les **quotas** : l'espace occupé par compte, pas les fichiers ;
  - l'**audit** : les actions sensibles, sans contenu regardé.
- **Limite honnête** : qui contrôle la machine (root, le fichier de base, ses sauvegardes, le stockage) peut lire ces données, qui ne sont pas chiffrées de bout en bout. La confidentialité entre comptes protège des autres utilisateurs **et de l'administrateur passant par l'application**, pas de la personne qui a la machine.

## 8. Modules à droits spécifiques

- **Téléchargements** (ADR 0017) : module désactivé par défaut, activé par l'administrateur. Un compte ne lance un téléchargement que si l'administrateur l'y autorise, et seulement vers une destination permise : une bibliothèque partagée sur laquelle il a un droit d'écriture explicite, ou sa bibliothèque privée. La destination est désignée par identifiant, jamais par chemin. Les fichiers **déposés sur le site** (ADR 0047) sont des téléchargements de source `upload` : mêmes droits, vérifiés à chaque morceau, mêmes bornes (taille, quota, réserve du disque). Les chemins d'un dossier déposé ne servent jamais de chemins ; un chemin qui sort de son dossier fait refuser tout le dépôt.
- **Bibliothèque privée** (ADR 0018) : envoi de fichiers par le seul propriétaire, dans son quota ; objets invisibles de tout autre compte, administrateur compris (§ 7).

## 9. Tests

En place :

- les attaques de l'audit V1, chacune écrite en test : `transport/httpapi/audit_identity_test.go` (code rapide qui transmet l'administration, cookies en HTTPS, compte maître, double authentification), `identity/throttle_audit_test.go`, `identity/pairing_audit_test.go` ;
- la revue du 2026-11-07 : `transport/httpapi/security_test.go` ;
- le code rapide (appareil, essais, extérieur, expiration) : `identity/sqlstore/service_test.go` ;
- le contrat : toute route servie doit être dans `api/openapi.yaml` (`contract_test.go`).

**Non fait** : un test d'inventaire qui échoue quand une route n'a pas de niveau d'accès déclaré (zone 2 de l'audit V1), et un test systématique de chaque route pour le propriétaire, un autre adulte, un enfant, l'administrateur et un anonyme.

## 10. Double authentification

Faite le 2026-11-29 (ADR 0060). **Au choix de chaque compte, jamais obligatoire.**

- Code TOTP (RFC 6238 : SHA-1, 6 chiffres, 30 s, un pas de tolérance), jamais accepté deux fois. Le calcul est partagé avec le site du projet (`platform/totp`).
- Activée depuis son compte, avec le mot de passe puis un premier code juste. **10 codes de secours** (`xxxx-xxxx`, 40 bits chacun) sont alors montrés une fois. Secret et codes restants sont scellés par la clé du serveur (`secretbox`), liés au compte.
- **Demandée** à la connexion par mot de passe (401 `second_factor_required` avec un défi, puis `POST /auth/second-factor`) et après un code de réinitialisation donné par l'administrateur.
- **Pas demandée** au déverrouillage d'un compte mémorisé sur l'appareil, à la confirmation du mot de passe après un code rapide, aux liens QR et aux jumelages : l'appareil, ou la session qui se porte garante, a déjà passé les deux étapes.
- **Retirée** par soi-même (mot de passe), par l'administrateur pour un membre (le compte maître seul pour un autre administrateur), ou par la commande sur la machine, qui reste la porte de secours.
- **Non fait** : WebAuthn et les clés d'accès, à évaluer plus tard.

## 11. Audit

`audit_events` reçoit, sans aucune valeur secrète :

- création du serveur (`server.setup`), nom et langue du serveur ;
- invitations créées, acceptées, révoquées ;
- comptes modifiés (rôle, état), droits modifiés, comptes supprimés ;
- mot de passe changé, confirmé, réinitialisé ; code de réinitialisation donné ;
- double authentification activée ou retirée, codes de secours renouvelés ou utilisés ;
- actions d'administration hors comptes : modules, sources de métadonnées, mises à jour, imports depuis Jellyfin ou Emby, liens entre serveurs.

**Non fait** : les connexions réussies et échouées (seule une métrique les compte), la rétention d'un an (rien n'est purgé) et la lecture de l'audit par l'administrateur.
