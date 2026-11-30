# ADR 0011 — Protocoles de livraison

- **Statut** : Proposé
- **Date** : 2026-11-05

## Contexte

Les clients cibles sont les navigateurs desktop (Chrome, Edge, Firefox, Safari), puis les applications natives mobiles et TV. Il faut un baseline pour le remux et le transcodage, et un chemin pour lire le fichier original sans conversion.

## Décision

| Mode | Livraison |
|---|---|
| Direct Play | `GET /api/v1/media/s/{jeton}/file` (jeton de lecture dans le chemin), HTTP Range (`206`, `ETag`, `Last-Modified`), via `http.ServeContent`, sans buffering en mémoire |
| Remux / transcodage | HLS (RFC 8216) VOD ou EVENT, segments **fMP4/CMAF**, une seule rendition en V1 |
| Sous-titres externes ou extraits | WebVTT pour les formats texte. Les sous-titres bitmap (PGS) sont rendus côté client natif si possible, sinon incrustés |

Côté web, le lecteur utilise le HLS natif sur Safari et `hls.js` (MSE) ailleurs : c'est une décision du client, mais le serveur ne doit rien supposer d'autre.

- **Pas de MPEG-DASH en V1** : aucun client cible ne l'exige quand HLS fMP4 est disponible.
- **Pas d'ABR multi-rendition en V1.** La qualité automatique choisit une rendition unique à partir du débit estimé, et le contrat l'indique explicitement (`renditions: 1`). Évalué le 2026-11-07 : une rendition à la fois reste la règle, qui change pendant la lecture (ADR 0026).
- La durée des segments, l'alignement du GOP et la longueur des playlists sont à fixer par mesure : point de départ 4 à 6 s, détaillé dans `docs/media/transcoding-engine.md`.

## Alternatives

- **TS au lieu de fMP4** : compatibilité ancienne plus large, mais HEVC, AV1 et le HDR sont mieux portés en fMP4.
- **DASH** : à reconsidérer si un client cible ne prend en charge que DASH.

## Conséquences

- (+) Un seul format segmenté à produire, valider et mettre en cache.
- (−) Les très vieux clients sans fMP4 ne sont pas couverts, et la matrice de compatibilité le dira.

## Sources

RFC 8216 ; Apple HLS Authoring Specification. La prise en charge réelle par navigateur sera mesurée par le banc et consignée dans la matrice de compatibilité.
