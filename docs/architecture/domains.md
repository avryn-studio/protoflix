# Domaines et frontières

Chaque domaine est un package Go sous `server/internal/`. Il expose un **service** (cas d'usage), des **types métier** et les **interfaces** dont il a besoin. Les adaptateurs techniques sont placés dans des sous-packages (`sqlite`, `ffmpeg`…) ou dans `internal/sqlitedb`.

| Domaine | Responsabilité | Ne fait **pas** | Dépend de |
|---|---|---|---|
| `identity` | Comptes, invitations, appareils, sessions, code rapide, politiques de compte, contrôle d'accès objet (`Authorizer`) | Afficher les données privées d'un compte à un autre | `workerapi` | API interne coordinateur ↔ workers distants : enrôlement, `Claim`/`Heartbeat`/`Complete`, relais du transcodage (planifié) | Être exposée publiquement | `jobs`, `transcoding`, `identity` (jetons de worker) |
| `platform` |
| `library` | Bibliothèques (partagées ou privées), sources, état des sources, fenêtres de confirmation | Lire des fichiers directement | `storage`, `identity` (droits) |
| `storage` | Racines autorisées, normalisation des chemins, liens symboliques, ouverture sûre (`os.Root`), statistiques d'espace, quotas | Connaître le catalogue | `workerapi` | API interne coordinateur ↔ workers distants : enrôlement, `Claim`/`Heartbeat`/`Complete`, relais du transcodage (planifié) | Être exposée publiquement | `jobs`, `transcoding`, `identity` (jetons de worker) |
| `platform` |
| `scanner` | Parcours, stabilisation des fichiers, rapprochement d'identité, détection des absences, création de jobs d'analyse | Analyser le contenu, appeler des providers | `storage`, `library`, `catalog`, `jobs` |
| `mediaanalysis` | Port `Prober`, normalisation du résultat de ffprobe vers des types métier, version du parseur | Décider de la lecture | — (adaptateur `ffprobe`) |
| `catalog` | Œuvres, éditions, versions, fichiers, pistes, chapitres, artwork, collections | Choisir un fichier pour la lecture | `workerapi` | API interne coordinateur ↔ workers distants : enrôlement, `Claim`/`Heartbeat`/`Complete`, relais du transcodage (planifié) | Être exposée publiquement | `jobs`, `transcoding`, `identity` (jetons de worker) |
| `platform` |
| `metadata` | Port `Provider`, parsing des noms, scoring, file d'ambiguïtés, arbitrage par champ, verrous manuels | Faire des appels HTTP sans le client sortant protégé | `catalog`, `jobs` |
| `device` | Profils de capacités nommés et versionnés, validation et normalisation des déclarations client | Faire confiance au client | — |
| `playback` | Moteur de décision (fonction pure), Playback Plan, sessions de lecture et machine à états, progression, jetons de lecture | Construire des arguments FFmpeg | `catalog`, `device`, `identity`, `transcoding` (port) |
| `transcoding` | Types `Plan` et `Job`, Resource Manager, port `Engine`, capacités matérielles, nettoyage, watchdog | Exposer des chemins au client | `storage` (adaptateur `ffmpeg`) |
| `subtitles` | Découverte des fichiers externes, extraction, conversion texte → WebVTT | Décider l'incrustation (c'est `playback`) | `storage`, `transcoding` |
| `jobs` | File durable détenue par le coordinateur, interface `Source` (locale ou distante), leases, backoff, planification périodique | Contenir de la logique métier (ce sont les handlers enregistrés par les domaines) | `workerapi` | API interne coordinateur ↔ workers distants : enrôlement, `Claim`/`Heartbeat`/`Complete`, relais du transcodage (planifié) | Être exposée publiquement | `jobs`, `transcoding`, `identity` (jetons de worker) |
| `platform` |
| `downloads` | Fetchers HTTP et BitTorrent, file, import vers une bibliothèque | Exécuter ou extraire des fichiers | `jobs`, `storage`, `library` |
| `requests` | Le module « Demandes » (ADR 0071) : demander un titre absent, répondre, suivre | Télécharger ; dire à un compte ce que demande un autre | `catalog` et les comptes (par des interfaces), `metadata`, `events` |
| `arrivalwatch` | Prévenir ses abonnés que le catalogue a pu gagner un titre | Savoir qui attend quoi | `events` |
| `advice` | « Conseillé par un proche » : un titre envoyé d'un compte à un autre, avec un mot, montré en tête de l'accueil du destinataire | Dire à l'expéditeur ce que le destinataire peut voir ou a écarté | `catalog` et les comptes (par des interfaces), `events` |
| `musicplayer` | Lecteur de musique (ADR 0057) : une file par appareil, reprise et passage d'un appareil à l'autre, radio « mêmes goûts » (bibliothèque, radio YouTube, goûts du compte), réglages du lecteur, « J'aime » et « Pas ce titre » | Lire ou servir le son (sessions de `playback`, passages de `downloads`) | `catalog`, `downloads` (module YouTube Music, par une interface), `events`, `remote` (par une interface) |
| `books` | Livres EPUB et PDF (ADR 0073) : lecture sûre des fichiers, fiches et corrections, chapitres nettoyés, recherche dans le livre, place et marque-pages par compte | Analyser les dossiers (`scanner`), montrer un livre dans l'accueil ou à un serveur lié | `library` (droits), `storage`, `identity` |
| `books/translate` | Traduction d'un livre par une IA (ADR 0076) : estimation, accord, lots, reprise, termes, fichier EPUB rendu | Écrire dans une bibliothèque, décider des droits (`books`) | `books`, `llm`, `jobs` |
| `llm` | Demandes à Claude, à OpenAI ou à une IA compatible : réponses structurées, erreurs, prix (ADR 0069, 0076) | Garder une clé, décider d'envoyer | — |
| `search` | Construction du `search_document`, requêtes de recherche, facettes | Contourner les droits (filtrage obligatoire par bibliothèques visibles et limite d'âge) | `catalog`, `identity` |
| `guardian` | Gardien de la bibliothèque (ADR 0032) : sommes SHA-256 des fichiers, santé des disques (sysfs, SMART déposé), ce qu'on perdrait par disque, alertes | Écrire dans une bibliothèque, lancer `smartctl` ou demander des droits | `library` (sources), `jobs`, `events` |
| `quality` | Contrôle qualité (ADR 0072), module éteint d'office : fichiers coupés, abîmés, mal étiquetés, en double, 4K sans détail ; constats et preuves | Écrire dans une bibliothèque, examiner un espace privé, lire un fichier en entier sans qu'on le demande | `library` et `mediaanalysis` (par la base), `guardian` (sommes), `transcoding` (FFmpeg), `jobs`, `modules`, `events` |
| `admin` | Diagnostics, état du serveur, actions d'exploitation, audit | Exposer quoi que ce soit sans rôle admin | tous les services, en lecture |
| `workerapi` | API interne coordinateur ↔ workers distants : enrôlement, `Claim`/`Heartbeat`/`Complete`, relais du transcodage (planifié) | Être exposée publiquement | `jobs`, `transcoding`, `identity` (jetons de worker) |
| `platform` | Config, logging, buildinfo, erreurs API, télémétrie, horloge injectable, client HTTP sortant protégé | Contenir de la logique métier | stdlib |

## Contrôle d'accès

- Chaque service de domaine reçoit un `identity.Principal` : compte, rôle, politique, appareil, réseau local ou distant.
- **L'autorisation est vérifiée dans le service**, pas seulement dans le handler.
- Les requêtes de liste filtrent en SQL : bibliothèques visibles, limite d'âge, propriétaire pour le privé. On évite un filtrage après coup, qui ferait fuiter les comptes et la pagination.
- Les objets privés (bibliothèque privée, liste, historique, préférences) n'ont **aucune exception pour le rôle admin**.

## Règles d'import vérifiées en CI

- `internal/<domaine>` n'importe ni `internal/transport/...`, ni `internal/sqlitedb`, ni `os/exec`.
- Les handlers de jobs n'importent aucun package de persistance : ils transforment un payload en résultat, et le coordinateur applique ce résultat (ADR 0020).
- Seuls `transcoding/ffmpeg` et `mediaanalysis/ffprobe` importent `os/exec`.
- Seul `storage` appelle `os.Open*` sur des chemins de bibliothèque. On le vérifie par analyse statique ciblée, et on accepte que cette vérification reste partielle.
