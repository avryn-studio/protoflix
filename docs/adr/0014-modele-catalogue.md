# ADR 0014 — Modèle du catalogue en couches

- **Statut** : Accepté (lot 2d, 2026-11-05)
- **Date** : 2026-11-05

## Contexte

Le brief interdit une table `movies` contenant un chemin. Un fichier renommé, déplacé ou situé sur un disque hors ligne ne doit faire perdre ni l'historique ni les corrections manuelles.

## Décision

```text
MediaItem (œuvre : film, série, saison, épisode, vidéo perso)
  └─ Edition (cinéma, director's cut… ; une édition « par défaut » implicite)
       └─ MediaVersion (une qualité technique : 4K HDR remux, 1080p…)
            └─ MediaFile (un fichier sur une LibrarySource ; plusieurs = copies)
                 ├─ MediaStream (pistes vidéo, audio, sous-titres)
                 └─ Chapter
```

- La **progression de lecture** est rattachée au `MediaItem`, et la dernière version lue est mémorisée. Elle survit donc au remplacement d'un fichier par une meilleure version.
- Les **séries** sont des `MediaItem` hiérarchiques (`parent_id`, `kind` ∈ series, season, episode) plutôt que trois tables distinctes. Des contraintes CHECK garantissent la cohérence entre le type et le parent.
- L'**identité d'un fichier** repose sur un identifiant interne stable. Le rapprochement après un déplacement s'appuie sur la taille, une empreinte rapide (premiers et derniers Mio + taille) et l'empreinte du conteneur. Un rapprochement ambigu crée une proposition à valider au lieu d'une fusion.
- **États d'un fichier** (`MediaFile.presence`) : `present`, `missing_unconfirmed`, `source_offline`, `permission_denied`, `io_error`, `deleted`. Le passage à `deleted` n'a lieu qu'après la fenêtre de confirmation, avec la source en ligne.
- Les **métadonnées** sont stockées par champ avec leur provenance (`metadata_values`). Une valeur manuelle est verrouillée contre l'écrasement automatique.

Le détail des tables est dans `docs/architecture/data-model.md`.

## Mise en œuvre (lot 2d)

Écarts assumés par rapport à la proposition :

- **États de présence** : ceux du scanner (`present`, `settling`, `missing`, `deleted`). L'état d'une source est porté par la source elle-même (`online`, `unavailable`…). La disponibilité d'une version se calcule à partir des deux.
- **Fichier `missing`** (2026-11-06) : l'œuvre quitte aussitôt les listes, la recherche et les compteurs, car un film supprimé du disque ne doit plus être proposé. Rien n'est effacé : sa fiche répond encore, l'historique reste, et elle revient avec son identité si le fichier revient. Le passage à `deleted` garde sa fenêtre de confirmation. Une source hors ligne n'est pas concernée : ses fichiers restent `present` et l'œuvre s'affiche comme indisponible.
- **Version** : ni libellé ni rang stockés. Ils sont **dérivés de l'analyse** à chaque lecture (« 4K HDR10 », « 1080p »), donc jamais périmés après une réanalyse.
- **Éditions** : `label = ''` pour l'édition par défaut, au lieu de `NULL` et `is_default`. C'est plus simple pour l'unicité.
- **`root_id`** sur chaque œuvre (l'œuvre de premier niveau) : droits, âge et disponibilité se calculent par racine, sans requête récursive.
- **Copies** : un fichier identique (même taille et même empreinte rapide) à un fichier vivant de l'édition rejoint sa version.
- Le **rapprochement ambigu** (`pending_review`) n'est pas encore produit. L'identification locale ne fusionne jamais deux œuvres : au pire, elle en crée deux, que l'admin pourra fusionner.

## Alternatives

- **Tables `movies`, `series`, `episodes` séparées** : jointures plus simples, mais la logique (progression, artwork, métadonnées) est dupliquée pour chaque type.
- **Document JSONB par œuvre** : rejeté par le brief (§16.3).

## Conséquences

- (+) Les éditions, les versions multiples et les copies redondantes sont gérées sans cas particulier.
- (−) Les requêtes de navigation font plus de jointures, d'où des vues ou requêtes dédiées et des index mesurés.

## Risques

La sur-normalisation. Mitigation : les tables `people`, `credits` et `collections` n'arrivent qu'en phase 2, quand un écran les utilise.
