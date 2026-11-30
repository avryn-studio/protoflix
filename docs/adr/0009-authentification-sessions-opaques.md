# ADR 0009 — Comptes individuels, appareils et sessions opaques

- **Statut** : Accepté (implémenté au lot 1d, 2026-11-05)
- **Date** : 2026-11-05
- **Révision** : le modèle « profils sous un compte » est abandonné au profit de comptes individuels (décision produit du 2026-11-05, relayée par la session de design).

## Contexte

- **Une personne, un compte.** L'adhésion se fait uniquement sur invitation, pour un usage personnel et non commercial.
- **Appareils partagés.** Un téléviseur ou un PC familial mémorise plusieurs comptes. On déverrouille un compte avec son mot de passe ou avec un code rapide à 4 chiffres.
- **Révocation.** L'administrateur doit pouvoir révoquer immédiatement un appareil ou une session.

## Décision

### Comptes

- `accounts` : e-mail unique (normalisé), hachage du mot de passe, rôle (`admin` | `adult` | `child`), couleur, langue, état (`active` | `disabled`).
- **Invitations** : `invitations` stocke le hachage du code, le créateur, le rôle et les droits pré-remplis, l'expiration et la date d'usage. Le code est **à usage unique** et à durée limitée : 7 jours proposés.
- Il n'existe **aucun endpoint d'inscription libre**. Le tout premier compte administrateur est créé par l'assistant de première installation, accessible uniquement tant qu'aucun compte n'existe, ou par `protoflix admin create`.

### Appareils et sessions

- `devices` : un appareil client, avec son nom, son type de client, sa dernière activité et sa date de révocation. L'appareil reçoit un **identifiant d'appareil secret** (256 bits, seul son hachage est stocké) à la première connexion.
- `account_sessions` : une session par couple (compte, appareil). Le jeton est opaque, fait 256 bits, et seul son SHA-256 est stocké. Il n'y a pas de JWT : un serveur unique vérifie déjà en base, et la révocation est immédiate.
  - Le **web** utilise un cookie `__Host-protoflix_session` (`HttpOnly`, `Secure`, `SameSite=Lax`), avec une protection CSRF par vérification de `Origin` et un jeton à double soumission.
  - Les **clients natifs et TV** utilisent `Authorization: Bearer`.
  - Un appareil partagé peut tenir plusieurs sessions mémorisées ; une seule est active par requête.
- **Durées de vie** proposées, à valider : session active glissante de 30 jours, absolue de 180 jours. Un compte « mémorisé » mais verrouillé conserve sa session à l'état `locked` : elle ne donne accès qu'au déverrouillage.
- **Code rapide** : la table `device_unlocks` contient le hachage Argon2id du code, lié au couple (compte, appareil), ainsi qu'un compteur d'échecs.
  - Il n'est utilisable **que sur un appareil où ce compte s'est déjà authentifié par mot de passe**, et seulement si l'administrateur l'autorise pour ce compte.
  - Après 5 échecs, le mot de passe est exigé et le code est réinitialisé.
  - Un code à 4 chiffres n'offre que 10 000 combinaisons : c'est une **commodité locale, pas un facteur d'authentification fort**. Il est refusé pour une connexion distante (hors réseau local) si l'administrateur l'a configuré ainsi, ce qui est le réglage par défaut proposé.
- **Mots de passe** : Argon2id (`golang.org/x/crypto/argon2`), avec des paramètres configurables. Valeurs de départ selon l'OWASP Password Storage Cheat Sheet, à revérifier. Le hachage est refait à la connexion si les paramètres changent.
- **URL de médias** (fichiers, playlists, segments, sous-titres) : un jeton de lecture HMAC, de courte durée et lié à la session de lecture, car les lecteurs ne peuvent pas toujours envoyer d'en-tête.

### Droits et confidentialité

- `account_policies`, réglées par l'administrateur :
  - bibliothèques visibles ;
  - limite d'âge (`all` | `10` | `12` | `16` | `none`) ;
  - accès distant (oui ou non) et qualité maximale à distance ;
  - code rapide autorisé ;
  - quota de la bibliothèque privée ;
  - droit d'utiliser les téléchargements.
- **Données privées par compte** : ma liste, historique, progression, préférences de lecture, bibliothèque privée. **Aucun endpoint ne les expose à un autre compte, administrateur compris.** L'administrateur voit des agrégats d'exploitation : sessions de lecture en cours (nécessaires au diagnostic) et occupation du quota. C'est imposé dans la couche domaine.
- Limite honnête : un administrateur système qui accède directement au fichier de base ou au disque peut lire ces données. On ne chiffre pas par compte en V1, et on le documente comme tel.

## Alternatives

- **Profils sous un compte foyer** : abandonné à la demande du produit, car la confidentialité par personne y est impossible.
- **JWT d'accès + jeton de rafraîchissement** : révocation différée et rotation de clés pour un seul serveur, sans gain.
- **OIDC externe** : option future d'administration.

## Conséquences

- (+) Confidentialité réelle par personne, révocation par appareil et invitations traçables.
- (−) Plus de tables (`accounts`, `invitations`, `devices`, `account_sessions`, `device_unlocks`, `account_policies`) et une logique de verrouillage et déverrouillage à tester finement (limitation de débit, attaques sur le code rapide).

## Sources

OWASP Session Management, Authentication et Password Storage Cheat Sheets (à revérifier à l'implémentation) ; RFC 6265bis (préfixe `__Host-`).

## Implémentation (lot 1d, 2026-11-05)

Paquets : `internal/identity` (domaine, sans dépendance de persistance), `internal/identity/sqlstore` (SQLite, requêtes sqlc), `internal/transport/httpapi` (cookies, CSRF, handlers). Migration `00002_identity.sql`.

Écarts et précisions par rapport à la décision :

- **Mode de session explicite** : `session_mode: "cookie"` (par défaut, navigateurs) ou `"token"` (natifs). En mode cookie, aucun secret n'apparaît dans le corps de la réponse ; en mode jeton, aucun cookie n'est posé.
- **Cookies en HTTP clair** : le préfixe `__Host-` impose `Secure`, que les navigateurs refusent hors HTTPS. Or beaucoup d'installations domestiques sont servies en HTTP sur le réseau local. Le serveur utilise donc `__Host-protoflix_*` en HTTPS (direct, ou via un proxy de confiance avec `X-Forwarded-Proto: https`), et `protoflix_*` sans `Secure` en HTTP clair. **Risque accepté et documenté** : en HTTP clair, la session circule en clair sur le réseau local ; l'accès distant doit passer par HTTPS (reverse proxy).
- **CSRF** : pour toute méthode non sûre sans en-tête `Authorization`, l'`Origin` (ou à défaut le `Referer`) doit être celle du serveur ou figurer dans `PROTOFLIX_ALLOWED_ORIGINS`. Si un cookie de session est présent, l'en-tête `X-CSRF-Token` doit égaler le cookie `protoflix_csrf` (double soumission). Les clients en `Bearer` ne sont pas concernés.
- **Création du premier administrateur** : seulement depuis le réseau local, pour qu'un serveur fraîchement exposé à Internet ne puisse pas être « réclamé » par un inconnu. Une commande `protoflix admin create` est prévue pour les installations sans accès local.
- **Rotation** : chaque connexion ou déverrouillage émet un nouveau jeton ; l'ancien cesse de fonctionner (testé). Une connexion par mot de passe sur un appareil verrouille les autres comptes actifs sur cet appareil.
- **Code rapide** : le compteur d'échecs est **durable** (en base). Au 5ᵉ échec le code est supprimé, et seul le mot de passe déverrouille. La limitation en mémoire s'y ajoute. Le code est refusé à distance sauf si `quick_code_remote` est accordé.
- **Limitation des tentatives** : en mémoire (ADR 0013), par IP et par e-mail (ou par compte et appareil). 5 échecs gratuits sur 15 min, puis blocage de 30 s doublé à chaque échec, plafonné à 15 min ; `429` avec `Retry-After`. Un redémarrage remet les compteurs en mémoire à zéro, pas celui du code rapide.
- **Argon2id** : paramètres OWASP (19 Mio, t=2, p=1), au plus 4 hachages simultanés, pour qu'une rafale de tentatives ne sature pas la mémoire d'un petit serveur. Une connexion pour un e-mail inconnu coûte un hachage, comme une vraie vérification, pour éviter l'oracle de timing. Le hachage est refait à la connexion si les paramètres changent.
- **Écritures limitées** : la dernière utilisation d'une session n'est écrite qu'au plus une fois par minute, pour ne pas occuper l'écrivain unique SQLite à chaque requête.
- **Pas encore implémenté** : réinitialisation du mot de passe par lien d'administrateur, `protoflix admin create`, MFA TOTP pour les administrateurs, purge des sessions expirées.
