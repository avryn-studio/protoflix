# Risques, dépendances externes et décisions humaines

## 1. Risques majeurs

| Risque | Impact | Probabilité | Mitigation |
|---|---|---|---|
| Seek en HLS pendant un transcodage (playlist complète ou EVENT, redémarrage du job) | Expérience de lecture dégradée, complexité | Élevée | Prototype mesuré dès le début de la phase 4 ; décision documentée par un ADR |
| Matrice d'accélération matérielle (pilotes, versions FFmpeg, conteneurs) | Promesses intenables, support coûteux | Élevée | Trois niveaux de support ; rien n'est `validated` sans banc ; liste officielle courte |
| Faux positifs de matching des métadonnées | Bibliothèque polluée, perte de confiance | Moyenne | Seuil strict, marge avec le second candidat, file humaine, décisions réversibles |
| Fichiers hostiles dans les décodeurs FFmpeg | Exécution de code, déni de service | Moyenne | Processus isolé, compte dédié, liste blanche de protocoles, rlimits, mises à jour FFmpeg suivies |
| Fuite de données entre comptes (bibliothèque privée, historique) | Atteinte grave à la confiance | Moyenne | Autorisation dans le domaine, filtrage SQL, tests d'autorisation objet obligatoires en CI |
| Montage NAS absent interprété comme une suppression | Perte d'historique | Moyenne | États de source, racine vide jugée suspecte, fenêtre de confirmation |
| File de jobs maison incorrecte sous concurrence | Jobs perdus ou en double | Moyenne | Benchmark et tests `kill -9` (ADR 0006) |
| Contention sur l'écrivain unique SQLite (scan massif + progressions + jobs) | Latences d'écriture, erreurs `SQLITE_BUSY` | Moyenne | Discipline de l'ADR 0019 (transactions courtes, lots), test de charge d'écriture au lot 1b, critères de retour à une base serveur |
| Base SQLite placée sur un montage réseau | Corruption | Faible si détectée | Refus au démarrage + documentation |
| Dérive entre le contrat OpenAPI et les handlers | Clients cassés | Moyenne | Tests de contrat en CI |
| Périmètre : téléchargements, musique, TV en direct, apps natives | Dispersion avant que la lecture ne soit solide | Élevée | Feuille de route : la lecture d'abord, les modules ensuite |

## 2. Dépendances externes et licences

| Composant | Licence | Point d'attention |
|---|---|---|
| Go et bibliothèque standard | BSD-3 | — |
| SQLite | Domaine public | Version embarquée par le pilote, suivie pour les correctifs |
| `modernc.org/sqlite` | BSD-3 | Pilote pur Go ; performances à mesurer face à un pilote cgo (lot 1b) |
| goose v3 | MIT | — |
| sqlc (outil de génération, non embarqué) | MIT | — |
| OpenTelemetry Go | Apache-2.0 | Nombreuses dépendances transitives à auditer |
| golang.org/x/crypto | BSD-3 | — |
| FFmpeg | LGPL-2.1+ ou GPL selon la compilation | **Audit avant toute redistribution d'un binaire** ; `nonfree` interdit ; SBOM. Brevets des codecs (HEVC, AAC…) **non couverts** par la licence FFmpeg |
| Fournisseurs de métadonnées (TMDB…) | Conditions propres, distinction commercial / non commercial | ADR 0016 |
| Démon ou bibliothèque BitTorrent | Selon le choix (MPL-2.0, GPL…) | ADR 0017 |
| Visuels TMDB de `web/public/media/` | Ayants droit | Développement local uniquement, à exclure de tout paquet |

Il faut établir un inventaire des composants (SBOM, par exemple avec `syft` ou `cyclonedx-gomod`) avant la première distribution.

## 3. Décisions qui nécessitent une validation humaine

Toutes les autres décisions ont une valeur par défaut raisonnable, documentée dans les ADR.

1. **Distribution et licence de ProtoFlix** : gratuit, payant ou autre. Ce choix conditionne le fournisseur de métadonnées (ADR 0016) et la forme de distribution de FFmpeg.
2. **Fournisseur de métadonnées par défaut** : aucun (l'administrateur apporte sa clé) ou un fournisseur sous contrat.
3. ~~BitTorrent et débridage~~ : **tranché le 2026-11-05**, inclus et pilotés par des réglages d'administration (`torrents_enabled`, `seeding_enabled`, port entrant, routes de débridage). Reste ouvert : démon externe ou intégré (ADR 0017).
4. **FFmpeg** : utiliser celui de l'hôte, livrer une version LGPL ou livrer une version GPL comme programme séparé (voir `docs/media/transcoding-engine.md`).
5. **Machine de référence** pour les objectifs chiffrés : par exemple un mini-PC Intel avec iGPU QSV et 16 Go de RAM. Il faut aussi la liste des GPU à viser en premier.
6. ~~Confidentialité~~ : **tranché le 2026-11-07**, l'administrateur voit les lectures en cours et l'historique, que chaque compte peut effacer pour lui-même (`docs/security/review-2026-11-07.md`).
7. **Sauvegardes** : inclure ou non les bibliothèques privées des comptes (proposé : exclues par défaut, avec une option).
