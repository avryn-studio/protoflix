# ADR 0060 — Double authentification : un code de l'application du téléphone, au choix de chacun

- Statut : accepté (2026-11-29), décidé par le propriétaire pendant l'audit V1 (`docs/security/audit-v1.md`, § 1.15) : « si c'est pas obligatoire on le fait pour la V1 ».
- Complète : ADR 0009 (comptes et sessions), ADR 0056 (mot de passe oublié)

## Contexte

Le serveur n'a qu'un facteur : le mot de passe. Un mot de passe volé sur un autre site et réutilisé ouvre le compte, administrateur compris. Le site du projet (`pfclub`, ADR 0045) demande déjà à son équipe un code TOTP à 6 chiffres et lui donne des codes de secours ; le serveur ne le fait pas.

Une obligation n'est pas possible chez des particuliers. L'administrateur est souvent seul, sans service informatique : s'il perd son téléphone, il ne peut plus entrer, et sa seule issue est une commande sur la machine.

## Décision

**Chaque compte peut activer une double authentification TOTP. Elle n'est jamais obligatoire.**

- **Le code** : TOTP de la RFC 6238, comme sur le site (SHA-1, 6 chiffres, 30 s, un pas de tolérance de chaque côté). Un code déjà accepté ne l'est pas une seconde fois. Toute application d'authentification convient : Aegis, Google Authenticator, le gestionnaire de mots de passe. Le calcul est mis en commun avec le site dans `internal/platform/totp`.
- **L'activer** : depuis son compte, avec son mot de passe. `POST /api/v1/me/second-factor` donne le secret et son adresse `otpauth://`, qui s'affiche en QR. Elle n'est active qu'après un premier code juste (`…/confirm`). Ce code donne aussi **10 codes de secours**, montrés une seule fois. Une session ouverte par code rapide ne peut ni l'activer ni la retirer.
- **Quand le code est demandé** : à la connexion par mot de passe (`POST /auth/login`). Le serveur répond 401 `second_factor_required`, avec un défi valable 5 min et 5 essais ; `POST /auth/second-factor` reçoit le défi et le code (ou un code de secours), puis ouvre la session. Un client qui ne connaît pas le défi montre une erreur, sans session ouverte.
- **Quand il ne l'est pas** :
  - Déverrouiller un compte mémorisé sur un appareil (mot de passe ou code rapide) : l'appareil a déjà passé les deux étapes. Son secret d'appareil tient lieu de second facteur.
  - Confirmer son mot de passe après un code rapide.
  - Un lien QR ou un jumelage : la session qui se porte garante a déjà passé les deux étapes.
- **Le secret** est scellé par la clé du serveur (`secretbox`), lié au compte. Les codes de secours restants sont scellés de même : une copie de la base seule ne les donne pas.
- **Code donné par l'administrateur (ADR 0056)** : le nouveau mot de passe est posé, puis la double authentification est demandée comme à une connexion. Un code de l'administrateur ne la contourne donc pas.
- **Code tiré de la commande sur la machine** : c'est la porte de secours. Il pose le nouveau mot de passe, **retire la double authentification** et ses codes de secours, puis ouvre la session. L'accès à la machine prouve qui l'on est, comme pour le code d'installation.
- **Retirer** : soi-même, avec son mot de passe (`POST /me/second-factor/disable`). L'administrateur peut la retirer à un membre qui a perdu son téléphone (`DELETE /accounts/{id}/second-factor`). Sur un autre administrateur, seul le compte maître le peut (audit V1, § 1.1). Tout est inscrit au journal d'audit.
- **Ce que voient les clients** : `second_factor` dans `/me` et dans `GET /accounts`. L'administration peut conseiller de l'activer quand le serveur est joignable depuis Internet, sans jamais l'imposer.

## Conséquences

- Un mot de passe volé ne suffit plus pour qui a activé la double authentification, sauf depuis un appareil où le compte est déjà mémorisé.
- Le web, le téléphone et la TV doivent savoir répondre au défi. Une TV sans clavier commode peut aussi passer par le jumelage, qui ne le demande pas.
- Perdre à la fois son téléphone et ses codes de secours demande l'administrateur (pour un membre) ou la machine (pour l'administrateur).
- Les défis sont gardés en mémoire : un redémarrage du serveur oblige à retaper le mot de passe.
