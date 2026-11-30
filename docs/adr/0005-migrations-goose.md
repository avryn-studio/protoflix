# ADR 0005 — Migrations de schéma

- **Statut** : Accepté (implémenté au lot 1b, 2026-11-05)
- **Date** : 2026-11-05

## Contexte

Les migrations doivent être versionnées, testées et exécutables par un administrateur qui n'a jamais lu le code.

## Décision

- On utilise **`github.com/pressly/goose/v3`** v3.29.0 en mode bibliothèque (`goose.Provider`, sans registre global, journaux via `WithSlog`). Les fichiers SQL sont embarqués dans le binaire (`embed.FS`), dans `server/migrations/NNNNN_nom.sql`.
- Les migrations sont exécutées par `protoflix migrate up` ; `protoflix migrate status` les liste.
- Au démarrage, `serve` :
  - initialise directement une base **neuve** (schéma 0), qui n'a rien à perdre ;
  - refuse de démarrer sur une base **existante** en retard, avec la commande à lancer, sauf si `PROTOFLIX_AUTO_MIGRATE=true` (valeur de l'image Docker) ;
  - refuse toujours une base **plus récente** que le binaire.
- La numérotation est séquentielle (pas d'horodatage), pour garder un ordre déterministe.
- En production, les migrations vont uniquement vers l'avant. Une section `Down` est écrite quand c'est possible et testée en CI. Une migration irréversible est marquée comme telle et documentée dans le CHANGELOG.
- Dialecte `sqlite3`. Seul le coordinateur migre.
- Le **verrou d'instance** `DATA_DIR/protoflix.lock` empêche deux migrations concurrentes, ou une migration pendant que le serveur tourne. C'est une petite base SQLite tenue en verrouillage exclusif : le mécanisme est portable, et le système le libère même après un arrêt brutal, donc il ne reste jamais de verrou orphelin. Cela a été vérifié sous Windows avec `taskkill /F`.
- Avant de migrer une base existante, une sauvegarde `VACUUM INTO` vérifiée est écrite dans `DATA_DIR/backups/pre-migrate-v<N>-<horodatage>.db`. Si elle échoue, rien n'est migré.
- Chaque migration s'exécute dans sa propre transaction : une migration qui échoue est annulée sans état partiel (testé).
- Les limites d'`ALTER TABLE` dans SQLite (certaines modifications imposent de recréer la table) sont traitées par le motif documenté « créer la nouvelle table, copier, renommer », dans une transaction, avec `PRAGMA foreign_keys` géré explicitement.

## Alternatives

- **`golang-migrate`** : solide, mais moins pratique en bibliothèque avec `embed`, et son état « dirty » doit être réparé à la main.
- **Atlas** : approche déclarative puissante, mais une partie des fonctions est sous licence commerciale et elle ajoute un outil à maîtriser.
- **Migrations maison** : quelques dizaines de lignes, mais goose gère déjà versions, statut et embarquement.

## Conséquences

- (+) Un seul binaire, sans outil de migration à installer.
- (−) Les migrations écrites en Go sont à éviter : SQL uniquement, sauf exception justifiée.

## Sources (2026-11-05)

<https://github.com/pressly/goose/releases> ; v3.29.0 constatée avec `go list -m -versions` le 2026-11-05.
