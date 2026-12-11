# ADR 0020 — Coordinateur et workers distants

- **Statut** : **Accepté** (2026-12-10 et 2026-12-11, V2 étapes 3a à 3d) : API interne, enrôlement, conversions hors-ligne, analyse des fichiers, aperçus, génériques, volume sonore, et conversion pendant la lecture sur un worker distant, implémentés et essayés entre deux machines. Voir « Ce que l'étape 3a a fixé » et les sections suivantes en fin de page.
- **Date** : 2026-11-05

## Contexte

Avec SQLite (ADR 0019), un seul processus peut détenir la base. L'utilisateur veut pouvoir, si besoin, faire tourner des workers séparés, par exemple :

- une machine avec GPU pour le transcodage ;
- une machine proche du NAS pour l'analyse ;
- un worker isolé pour les téléchargements.

## Décision

### Rôles

- Le **coordinateur** est le processus qui porte le rôle `api`. Il est **le seul à ouvrir la base** et détient la file de jobs, les sessions de lecture et le catalogue.
- Un **worker** (`protoflix serve --roles=worker` ou `scanner`) peut être :
  - **local** : dans le processus du coordinateur, ce qui est le défaut ;
  - **distant** : un autre processus, sur la même machine ou ailleurs, qui parle au coordinateur **uniquement par une API interne** et n'ouvre jamais la base.

### Règle qui rend cela possible dès la V1

Les handlers de jobs et le moteur de transcodage n'accèdent **jamais** à la base. Ils dépendent seulement d'interfaces étroites, identiques pour un worker local ou distant :

```go
// internal/jobs
type Lease struct{ JobID, Type string; Payload []byte; Attempt int; Deadline time.Time }

type Source interface {
    Claim(ctx context.Context, worker WorkerInfo, types []string, max int) ([]Lease, error)
    Heartbeat(ctx context.Context, jobID string, progress *float64) error // renouvelle le lease
    Complete(ctx context.Context, jobID string, result json.RawMessage) error
    Fail(ctx context.Context, jobID string, err JobError) error
}
```

- **En local**, `Source` est implémentée sur SQLite. Le réveil des workers passe par un canal en mémoire, et on interroge la base périodiquement en filet de sécurité.
- **À distance**, `Source` est un client HTTP de l'API interne. Le worker interroge le coordinateur en long polling, sans connexion entrante vers le worker.
- Un handler **ne lit ni n'écrit de données de domaine directement**. Il reçoit un payload autonome et versionné, puis renvoie un **résultat** typé (par exemple un `ProbeResult`). Le **coordinateur** applique ce résultat au catalogue, dans sa propre transaction et de façon idempotente. Le catalogue garde ainsi un seul écrivain, et le même code tourne en local comme à distance.
- **Accès aux fichiers** : les payloads désignent un fichier par `(source_id, rel_path)`, jamais par un chemin absolu. Chaque worker a une **table de correspondance** `source_id → racine locale`, ce qui couvre le même NAS monté à des chemins différents. Il valide les chemins avec la couche `storage` (racines autorisées, `os.Root`). Un worker qui ne voit pas une source **ne réclame pas** les jobs qui la concernent : il annonce ses capacités au moment du `Claim`.

### Transcodage distant

`transcoding.Engine` a deux adaptateurs : `ffmpeg` (local) et `remote`. Le second délègue à un worker de transcodage :

- le worker lit la source par son propre montage, ou par flux HTTP depuis le coordinateur en dernier recours (débit mesuré) ;
- il produit les segments HLS dans son répertoire de travail et les **sert lui-même**. Le coordinateur relaie les requêtes de segments, avec le jeton de lecture vérifié par le coordinateur. Le client ne parle donc qu'au coordinateur, et le worker n'est jamais exposé à Internet ;
- le Resource Manager tient compte des capacités annoncées par chaque worker (encodeurs `validated`, sessions maximales).

### API interne

- Préfixe `/internal/v1/…`, servi sur une **adresse d'écoute distincte**, désactivée par défaut (`PROTOFLIX_INTERNAL_ADDR`). Elle n'est jamais exposée via le reverse proxy public.
- **Authentification** : un jeton par worker, créé par l'administrateur (`protoflix worker enroll` ou depuis l'interface), stocké haché et révocable. TLS obligatoire hors `localhost`. Le mTLS reste optionnel, à évaluer en phase 6.
- **Compatibilité** : le worker annonce sa version, et le coordinateur refuse une version d'API interne incompatible avec un message clair.
- **Endpoints** :
  - `POST /internal/v1/workers/register` et `heartbeat` ;
  - `POST /internal/v1/jobs/claim`, `…/{id}/heartbeat`, `…/{id}/complete`, `…/{id}/fail` ;
  - pour le transcodage : `POST /internal/v1/transcodes` (démarrer), `DELETE …/{id}`, `GET …/{id}/segments/{name}`.

### Configuration d'un worker distant (proposée)

- `PROTOFLIX_ROLES=worker` ;
- `PROTOFLIX_COORDINATOR_URL` : URL de l'adresse interne du coordinateur ;
- `PROTOFLIX_WORKER_TOKEN_FILE` : chemin du fichier qui contient le jeton d'enrôlement ;
- `PROTOFLIX_SOURCE_MAP` : correspondance `source_id=racine locale`.

Détails dans `docs/operations/deployment.md`.

### Pannes

- **Worker perdu** : son lease expire, et le coordinateur remet le job en file ou le confie à un autre worker. Une session de transcodage passe en `stalled`, puis le client renégocie (même flux que le redémarrage serveur, voir `flows.md` §12).
- **Coordinateur perdu** : les workers arrêtent leurs jobs une fois leur lease expiré, sans écrire nulle part, puis se reconnectent avec backoff.

## Alternatives

- **Base partagée entre processus** : impossible proprement avec SQLite, surtout sur un partage réseau.
- **Broker de messages (NATS…)** : une dépendance de plus, alors que le coordinateur fait déjà office de file durable.
- **gRPC pour l'API interne** : rien de nécessaire ici. JSON sur HTTP garde un seul outillage et reste testable avec `httptest`.

## Conséquences

- (+) Le passage à des workers séparés ne demande aucune réécriture des handlers : c'est un adaptateur `Source` HTTP de plus, et un adaptateur `Engine` distant.
- (+) Un seul écrivain du catalogue, donc pas de conflit d'écriture.
- (−) Les handlers doivent être écrits « payload → résultat » dès le départ. C'est une contrainte de conception, vérifiée par le test d'architecture : les packages de handlers n'importent pas la persistance.
- (−) Le coordinateur reste un point unique : pas de haute disponibilité, voir les critères de l'ADR 0019.

## Ordre de livraison

1. **Lot 1e** : interface `Source` et implémentation locale. Les handlers suivent la règle « payload → résultat ».
2. **Phase 5**, si un cas réel le demande : API interne, enrôlement, workers distants d'analyse.
3. **Phase 5 ou plus tard** : transcodage distant, avec mesures de latence du relais de segments.

## Ce que l'étape 3a a fixé (2026-12-10)

Écarts avec la proposition ci-dessus, et pourquoi :

- **TLS par la clé d'installation, pas par un certificat d'administrateur.** L'API interne présente un certificat fait de la clé d'installation, comme le HTTPS propre des liens entre serveurs. Le jeton du worker (`pfw1_<empreinte de la clé>_<secret>`) porte l'empreinte de cette clé, et le worker refuse tout autre certificat. Il n'y a donc ni autorité ni fichier de certificat à gérer, et un seul texte à copier. Toujours en TLS, même en `localhost`.
- **Enrôlement par l'administration, pas par une commande.** Un `protoflix worker enroll` aurait dû écrire dans la base pendant que le serveur tourne, alors que le coordinateur en est le seul écrivain. L'enrôlement passe donc par `POST /api/v1/admin/workers` (le jeton n'est montré qu'une fois, seul son SHA-256 est gardé, et l'action est inscrite au journal d'audit), la liste par `GET` et la révocation par `DELETE`. Les pages de l'interface web restent à faire.
- **Correspondance par dossier, pas par `source_id`.** `PROTOFLIX_SOURCE_MAP` associe le chemin d'un dossier de bibliothèque du coordinateur à son chemin sur le worker. L'administrateur connaît ses chemins, pas les identifiants. Le worker annonce ces dossiers à sa première requête (`hello`), et le coordinateur ne lui confie que les tâches dont les fichiers y sont. Une tâche refusée revient aussitôt dans la file sans compter d'essai.
- **Pas de long polling.** Le worker redemande toutes les 3 s. Une demande vide coûte une transaction courte au coordinateur, ce qui est négligeable pour quelques workers. Le canal de réveil de la file reste au runner local.
- **Le fichier produit remonte par l'API.** `PUT /internal/v1/jobs/{id}/output`, avec la taille annoncée, plafonnée par type de tâche et vérifiée contre la place libre. Le coordinateur le range au `complete`, dans sa propre transaction : le worker n'écrit jamais dans les dossiers du serveur.
- **Le propriétaire d'un bail inclut l'identifiant du worker** (`remote-<worker>-<instance>`) : un worker ne peut ni terminer, ni faire échouer, ni envoyer de fichier pour une tâche qu'un autre tient.
- **Un worker révoqué s'arrête** à la première réponse 401, au lieu de redemander sans fin.
- **Lecture des fichiers : par le montage du worker seulement.** Lire la source par HTTP depuis le coordinateur ne marche pas pour la conversion : FFmpeg doit pouvoir sauter dans le fichier (l'index d'un MP4 est souvent à la fin). C'est reporté à 3d s'il le faut.

## Ce que l'étape 3b a fixé (2026-12-10)

- **L'analyse se fait par appels, fichier par fichier.** Le worker fait tourner le même analyseur que le coordinateur, sur un stockage fait d'appels à l'API interne : `POST /internal/v1/jobs/{id}/call/next` donne les fichiers en attente, et `call/save` renvoie le résultat de chacun. Un résultat est enregistré dès qu'il arrive : une analyse interrompue ne perd que le fichier en cours. Le coordinateur reste le seul à écrire en base.
- **Le coordinateur ne croit que ce qu'il a donné.** Il retient les fichiers confiés à chaque tâche. Un résultat pour un autre fichier, ou pour le fichier d'une autre tâche, est refusé (la tâche est retentée : un coordinateur redémarré a oublié ce qu'il avait confié), et le fichier enregistré est celui que le coordinateur a vu (chemin, taille, date), pas celui que dit le worker. Une analyse faite avec une autre version de l'analyseur est refusée, avec un message qui demande de mettre le worker à jour : sinon le coordinateur la referait sans cesse.
- **`Kind.Prepare` remplace `Accept`.** En plus de dire si le worker voit le dossier, le coordinateur lui donne ce qu'il lui faut : le dossier et le nombre de fichiers en attente, pour la progression.
- **`PROTOFLIX_REMOTE_JOBS`** (`offline.convert`, `media.analyze`) : les tâches que le coordinateur laisse à ses workers. Son propre rôle `worker` ne les fait plus, mais il garde tout le reste (scans, identification…). Sans worker connecté, ces tâches attendent.

Essai du 2026-12-10 : coordinateur sur une machine Debian avec `PROTOFLIX_REMOTE_JOBS=media.analyze`, worker sur une autre machine du réseau local, dans un conteneur limité à 4 cœurs. Trois films (H.264 1080p avec AC-3 5.1 en français, HEVC Main 10 en 720p, et un fichier de données aléatoires) ont été analysés par le worker en 605 ms, et tout a été enregistré sur le coordinateur : flux, profils, profondeur, langue, et le fichier cassé marqué illisible. Le coordinateur, redémarré entre-temps, a été retrouvé de lui-même par le worker.

Les pages de l'administration web sont faites (Gestion › Serveur › Workers distants, commit e177ef05).

## Ce que l'étape 3c a fixé (2026-12-10)

- **Génériques et volume sonore, comme l'analyse.** Le worker fait tourner les mêmes passes (`MarkLibrary`, `LoudnessPass`) sur des stockages faits d'appels : `episodes`/`save` pour les génériques, `next`/`save`/`refresh` pour le volume, plus `busy` pour attendre, comme sur le coordinateur, que personne ne regarde. Le coordinateur n'accepte que les fichiers et albums qu'il a confiés, des marqueurs d'un type connu et compris dans le fichier, et des mesures qu'un sonomètre peut donner.
- **Qui voit quoi.** Une passe de volume couvre toute la musique : elle n'est confiée qu'à un worker qui voit tous les dossiers en ligne des bibliothèques de musique (et privées). Les génériques d'une bibliothèque demandent tous ses dossiers, et les aperçus le dossier de leur source.
- **Les aperçus remontent en paquet.** Pour chaque fichier, le worker fait les planches dans son propre dossier, les envoie en un tar (`PUT …/output`), puis appelle `sheets`. Le coordinateur ne garde le paquet qu'après contrôle : la mise en page qu'il aurait faite lui-même, des planches JPEG numérotées sans trou, rien d'autre, et la place qu'il réserve aux aperçus. Un fichier illisible est noté chez lui (`failed`) et n'est plus demandé tant qu'il ne change pas. Rien ne reste sur le worker.
- **Un appel peut porter un fichier.** Le fichier envoyé juste avant un appel lui est passé, puis effacé, d'où `workerapi.Call`. `jobs.Handed` retient, en mémoire, ce qu'une tâche a reçu ; un coordinateur redémarré l'oublie, et la tâche est retentée.
- **`PROTOFLIX_REMOTE_JOBS`** accepte désormais `media.previews`, `media.markers` et `music.loudness`.

Essai du 2026-12-10 : coordinateur sur une machine Debian avec `PROTOFLIX_REMOTE_JOBS=media.previews,media.markers,music.loudness`, worker sur une autre machine du réseau local, dans un conteneur limité à 4 cœurs. Les aperçus d'un film de 3 min en 1080p et de trois épisodes de 6 min ont été faits par le worker et gardés par le coordinateur (une planche JPEG chacun, 19 et 38 images). Les génériques des trois épisodes, qui partagent une ouverture de 50 s, ont été trouvés en moins d'une seconde. Le volume de trois pistes FLAC a été mesuré à -35,9, -29,7 et -23,3 LUFS, pour des volumes de fabrication écartés de 6 dB, et l'album à -27,0 LUFS. La même piste mesurée directement sur le coordinateur donne -29,7 LUFS et une crête à -29,1 dB, comme le worker.

## Unité et mises à jour du worker (2026-12-10)

- **Dans le même paquet.** `protoflix-worker.service` et `/etc/protoflix/worker.env` (fichier de configuration du paquet) arrivent avec le serveur, sans être activés. L'unité a le durcissement de celle du serveur, sans ce que seuls les modules demandent (délégation du cgroup, Landlock). Le paquet et `install.sh` ne relancent que ce qui est activé : sur une machine où seul le worker l'est, une mise à jour laisse le serveur éteint.
- **Le worker suit son coordinateur.** Le coordinateur dit sa version au `hello`. Un worker lancé par son unité (`PROTOFLIX_SELF_UPDATE=1`) fait tourner le service de mises à jour du serveur (ADR 0027) en mode « prévenir » : quand le coordinateur a une version plus récente et que c'est la dernière du canal, il la demande, entre deux tâches. Il ne la devance jamais : un worker plus récent que son coordinateur aurait ses analyses refusées.
- **L'installation relance les services activés.** `update-apply` arrête et démarre le serveur, le worker, ou les deux, selon ce qui est activé. Un worker n'a pas d'adresse : il est jugé en bonne santé quand le binaire installé a la bonne version et que l'unité reste active 15 s de suite.

Essai du 2026-12-10 : un paquet construit avec les vraies unités et les vrais scripts, installé dans un conteneur Debian 13 avec systemd. La première installation démarre le serveur, comme avant, et laisse le worker installé sans l'activer. Une fois le worker réglé et activé, et le serveur désactivé, le worker a fait sous systemd l'analyse et les aperçus d'un film pour un coordinateur sur une autre machine. Une réinstallation du paquet a relancé le worker et laissé le serveur éteint, réglages gardés. `systemd-analyze security` donne 1,9 pour les deux unités. Essai de la vraie mise à jour signée, le 2026-12-10 vers 23 h 55 :
- le coordinateur était le binaire officiel 1.2.0, de l'archive publiée, sur une machine Debian ;
- le worker était un binaire 1.2.0-dev du tag v1.2.0, avec l'adresse du canal stable et la seule clé racine, installé par un paquet d'essai dans un conteneur Debian 13 avec systemd.

Résultats :
- Dès le `hello`, le worker a vu la 1.2.0 et vérifié qu'elle était la dernière du canal. Il l'a demandée.
- `update-apply` a installé le vrai paquet 1.2.0, signé, téléchargé sur updates.protoflix.club, en 4 s de processeur. Il a relancé le worker seul : le serveur est resté éteint et désactivé, et `worker.env` a été gardé.
- Le résultat est `ok`. L'administration du coordinateur montre le worker en 1.2.0, et il a fait une analyse juste après.

Ce que l'essai a appris :
- Une installation ratée faisait redemander la même version à chaque redémarrage du worker, jusqu'à ce que systemd bloque `protoflix-update.service`. Ici, l'échec venait du paquet d'essai, sans dossier web, que la sauvegarde exige.
- Corrigé : une version dont l'installation a échoué n'est redemandée qu'au bout de 6 h. Après correction, un seul essai, puis le worker attend.

Ce qui restait : l'étape 3d, ci-dessous.

## Ce que l'étape 3d a fixé (2026-12-11)

Écarts avec « Transcodage distant », et pourquoi :

- **Le worker envoie ses segments ; il ne les sert pas.** L'étape 3a a choisi qu'un worker ne prenne aucune connexion : il pourrait être derrière un pare-feu ou un NAT, et le coordinateur n'a pas à le joindre. Le worker fait donc la conversion avec son propre `transcoding.Manager` et envoie chaque segment au coordinateur dès qu'il est écrit (`PUT /internal/v1/play/{session}/{étape}/files/{nom}`), puis la liste de lecture. Le coordinateur garde ces fichiers dans un dossier à lui (`worker-playback/` dans le cache) et les sert au lecteur avec le jeton de lecture qu'il vérifie. Le lecteur ne parle qu'au coordinateur. Le coordinateur n'écrit dans la liste qu'il donne au lecteur que des fichiers qu'il a déjà.
- **Ordres par interrogation retenue.** Le worker demande sans cesse ce qu'il doit faire (`POST /internal/v1/play/poll`). La réponse attend jusqu'à 2 s qu'il y ait un ordre : démarrer, arrêter, dire où en est le lecteur, ou dire si sa carte décode tel format. Un ordre part donc dès qu'il existe, sans connexion entrante. La même demande dit au coordinateur l'état de chaque conversion du worker. Un worker qui ne demande plus rien depuis 8 s est tenu pour perdu.
- **Le worker est une chaîne de plus.** Le worker propose sa première chaîne de conversion (sa carte, ou son processeur). Tant qu'un worker en propose une, la lecture prévoit chaque conversion sur toutes les chaînes, comme avec le réglage « toutes les cartes » (ADR 0061). Elle prévoit sur les chaînes de ce serveur (ses cartes si ce réglage est mis, sinon sa chaîne habituelle) et sur celle de chaque worker, avec les capacités de chacune. Le classement habituel décide : la meilleure image d'abord, puis la chaîne qui garde le plus de place. À image égale, ce serveur passe avant le worker. Si ce serveur n'a pas de place, la chaîne suivante est essayée. Ce que la carte du worker décode lui est demandé à la première rencontre d'un format, au plus tard au moment où la page d'un titre prépare sa lecture.
- **Ce qui reste sur ce serveur.** Un film encore en téléchargement (sa lecture suit le fichier sur ce serveur) et un sous-titre stylé à incruster (son script et ses polices sont dans le cache de ce serveur) ne vont pas sur un worker. Les autres chaînes les prennent.
- **Un worker du même numéro de version que son coordinateur.** Sinon il n'est proposé à personne, avec un avertissement dans le journal : le plan qu'il reçoit est une structure interne. Il se met de toute façon à la version de son coordinateur (« Unité et mises à jour du worker »).
- **Reprise sur une autre chaîne, dans la même liste de lecture.** Si le worker est perdu, redémarré, ou si sa conversion échoue, le coordinateur continue la liste de lecture ailleurs, à partir du dernier segment qu'il a. Il essaie dans l'ordre l'autre chaîne prévue au départ, un autre worker, puis lui-même, avec le même plan qu'il adapte à sa propre carte. La suite est une partie de plus, comme quand « ne jamais faire attendre » baisse la taille de l'image. Elle numérote ses segments après le dernier gardé. Ses temps suivent ceux d'avant, et son son commence là où finit celui du dernier segment. Le lecteur voit une discontinuité, pas une fin, et continue sans renégocier. Les clients n'ont donc rien à changer.
- **Un saut** recommence une liste de lecture sur la chaîne prévue. Si son worker n'est plus là, le saut va sur la chaîne suivante.
- **Sur le worker**, aucune conversion ne s'arrête d'avance pour rendre sa place (ADR 0062), et la taille de l'image ne baisse pas en route : chaque étape doit rester une seule partie, numérotée par le coordinateur. Une étape reprise sur ce serveur peut encore s'arrêter d'avance, mais ne baisse pas non plus la taille de l'image.
- **`PROTOFLIX_WORKER_PLAYBACK=0`** empêche un worker de proposer sa chaîne. Par défaut, un worker qui a FFmpeg la propose.

