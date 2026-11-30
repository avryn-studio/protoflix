# Transcoding Engine

> **Statut : lots 4a, 4b et 4c implémentés (2026-11-06) : remux, conversion audio, encodage vidéo logiciel, sous-titres (extraction et incrustation).** `internal/transcoding` (superviseur) et `internal/transcoding/ffmpeg` (seul à connaître la syntaxe). Le reste du document (matériel, mappage de tons, Resource Manager complet, inventaire) reste à faire ; ses signatures sont indicatives.
>
> **Choix du lot 4a, à revoir avec les mesures :**
> - **Saut (§7)** : playlist `EVENT` qui grandit, à partir de la position demandée. Hors de ce qui est produit, `PATCH` relance la conversion et remplace la playlist ; le client ajoute `timeline_offset_ms`. La playlist pré-calculée reste une piste pour le lot 4b.
> - **Lecture limitée à 4 fois le temps réel** après 30 s d'avance (`-readrate`) : disque et E/S bornés, sans gêner le lecteur.
> - **Segments de 2 s** (mesuré sur le Pixel, voir `docs/testing/benchmarks/pixel-jellyfin`) ; en copie, la coupe tombe sur les images clés, leur durée varie.
> - **Orphelins (§8.3)** : pas de table `transcode_jobs`. Sous Linux, ffmpeg meurt avec le serveur (`Pdeathsig`), même après `kill -9` (vérifié) ; les répertoires sont vidés au démarrage ; les sessions de conversion encore ouvertes passent `failed` (`server_restarted`) et le client en recrée une. Hors Linux, un ffmpeg peut survivre au crash, jusqu'à la fin du fichier.
> - **Ressources (§5)** : 4 conversions au plus (`resources_exhausted` au-delà, jamais de file), 2 Gio libres exigés (Linux, macOS), 40 Gio par conversion, puis arrêt avec `seek_to_continue` ; arrêt après 2 minutes sans progression. Non réglables pour l'instant.
> - **Encodage (lot 4b)** : libx264 `veryfast`, High 8 bits, débit plafonné selon la hauteur (20 Mb/s en 2160p, 8 en 1080p, 4 en 720p, 2 en 480p, jamais plus que la source, valeurs de départ à mesurer), image clé forcée toutes les 6 s, désentrelacement `yadif` si la source est entrelacée. Signalisation SDR conservée (testé).
> - **Test de démarrage** : quelques images réellement encodées avec les mêmes options, car lister un encodeur ne prouve rien. En cas d'échec, les fichiers concernés sont refusés (`transcoder_unavailable`), le reste continue.
> - **Places** : au plus un encodage par tranche de 4 cœurs (au moins 1), en plus de la limite de 4 conversions ; un saut garde sa place ; 8 fils au plus par encodage. Un remux reste possible quand les encodages sont pleins.
> - **Saut en copie vidéo** : la sortie repart de l'image clé avant la cible, jusqu'à un GOP plus tôt (mesuré : 10 s de GOP, saut à 31 s, début à 30 s). `timeline_offset_ms` vaut ce début réel, lu avant le lancement par une lecture d'un seul paquet ; si elle échoue, la cible.
> - **Sous-titres texte** : extraction en WebVTT par ffmpeg, à part de la conversion. Lecture de tout le fichier, sans limite de débit : 2 extractions à la fois, mises en commun entre les demandes, 2 h au plus, 32 Mio par piste. Répliques entières servies pendant l'extraction. Cache dans `<cache>/subtitles`, conservé au redémarrage, 1 Gio, les moins récemment lues partent d'abord ; une piste en échec n'est pas retentée avant 10 minutes. Non réglables pour l'instant.
> - **Incrustation** : la piste est dessinée après la mise à l'échelle, une seule fois. Le canevas des sous-titres est ajusté à la largeur de l'image, puis remonté des trois quarts de ce qui dépasse : sur un film recadré (1920×800 pour un canevas 1080), centré, un texte placé dans la bande noire du disque sortirait de l'image ; ancré en bas, un texte ordinaire monte beaucoup trop haut (vu sur de vrais films). Il reste un peu plus haut que sur le disque. Un canevas SD (rapport sous 1,6) remplit l'image, car il est stocké anamorphique. Compte comme un encodage dans les places.
> - **Chaîne matérielle du Pixel 6 (gs101)** : avec le ffmpeg de Pixel Server (`PROTOFLIX_FFMPEG_PATH=/usr/lib/pixel-server/video/ffmpeg`) : décodage MFC, mise à l'échelle et mappage de tons `bt2390` sur le G2D, encodage H.264 MFC. Essayée au démarrage sur quelques images, jamais déduite d'une liste ; une partie qui échoue laisse le logiciel. Sortie limitée à 1080p (le MFC passe sous le temps réel en 4K), réduction d'un quart par axe au plus, une conversion à la fois. HDR10 et Dolby Vision sur base HDR10 ; pas le profil 5 ni le HLG, que le G2D ne sait pas faire. Le compte du serveur doit être dans les groupes `video` et `render`.
> - **Détection HDR** : si un flux de plus de 8 bits ne dit rien de ses couleurs, ffprobe lit sa première image (ffprobe 9.0.2 les laisse inconnues au niveau du flux sur certains fichiers).
> - **Entrée** : descripteur, comme ffprobe (`-protocol_whitelist fd`) : ffmpeg ne voit aucun chemin (vérifié).

Décisions liées : [ADR 0010](../adr/0010-moteur-media-ffmpeg.md), [ADR 0011](../adr/0011-protocoles-de-livraison.md), [ADR 0006](../adr/0006-file-de-jobs-durable.md), [ADR 0020](../adr/0020-workers-distants.md) (workers distants).

## 1. Responsabilités et frontières

Le Transcoding Engine est une couche d'orchestration propre au projet. FFmpeg est un **moteur d'exécution** derrière un adaptateur. Le reste du code ne connaît aucune syntaxe FFmpeg.

```mermaid
flowchart LR
    PB[playback<br/>Session Manager] -- Playback Plan --> TE[transcoding<br/>Engine]
    TE -- demande de réservation --> RM[Resource Manager]
    TE -- résolution sûre d'un fichier --> ST[storage]
    TE -- ExecSpec typé --> FA[adaptateur ffmpeg]
    FA -- exec.CommandContext --> FF[(processus ffmpeg)]
    FF -- segments + playlist --> WD[(répertoire de travail<br/>par session)]
    FA -- progression, erreurs classées --> TE
    TE -- état, métriques --> PB
    WD -- servi par --> HTTP[transport/http<br/>livraison des segments]
```

| Package | Rôle | Ne fait pas |
|---|---|---|
| `playback` | Décide (Playback Plan), gère la session | Ne construit aucun argument FFmpeg |
| `transcoding` | Traduit un plan en `ExecSpec` typé ; supervise ; nettoie | Ne choisit pas Direct Play ou transcode |
| `transcoding/ffmpeg` | Traduit `ExecSpec` en arguments ; lance et parse | Ne lit pas la base, ne connaît pas les utilisateurs |
| `storage` | Résout un identifiant de fichier en chemin autorisé | N'expose aucun chemin hors racine |

## 2. Interface du moteur (pseudo-Go)

```go
// Engine exécute des plans de traitement. FFmpeg est une implémentation parmi d'autres.
type Engine interface {
    // Probe analyse un fichier déjà autorisé par storage.
    Probe(ctx context.Context, in storage.Handle) (mediaanalysis.Report, error)

    // Prepare valide un plan contre les capacités et produit une spécification
    // d'exécution typée, sans rien lancer. Erreur typée si le plan est irréalisable.
    Prepare(ctx context.Context, plan playback.Plan, in storage.Handle) (ExecSpec, error)

    // Start lance l'exécution dans un répertoire de travail dédié.
    // Le contexte borne la durée de vie du processus.
    Start(ctx context.Context, job JobID, spec ExecSpec, workdir Workdir) (Run, error)

    // Health et Capabilities alimentent le diagnostic administrateur.
    Health(ctx context.Context) HealthReport
    Capabilities() CapabilitySet // niveaux detected / experimental / validated
}

// Run représente une exécution en cours. Une seule goroutine propriétaire.
type Run interface {
    Progress() <-chan Progress          // fermé à la fin de l'exécution
    Wait() Result                       // bloque jusqu'à la fin, erreur classée
    Stop(reason StopReason) error       // SIGTERM puis SIGKILL après délai
}

type Progress struct {
    OutTime      time.Duration // position produite
    Speed        float64       // multiple du temps réel
    Frames       int64
    SegmentsDone int
}

type FailureClass string // file_unreadable, codec_unsupported, filter_failed,
                         // hw_device_error, driver_error, resource_exhausted,
                         // output_io_error, killed, timeout, unknown
```

Choix de conception :

- `Prepare` est séparé de `Start` : on peut tester la traduction plan → spécification sans lancer de processus, et afficher la commande prévue dans le diagnostic administrateur.
- `ExecSpec` est une structure typée (entrées, mappage des pistes, filtres, encodeurs, paramètres de segmentation), jamais une chaîne.
- `Stop` reçoit une raison (`client_stopped`, `seek`, `session_expired`, `shutdown`, `watchdog`) journalisée et mesurée.

## 3. Adaptateur FFmpeg

### 3.1 Lancement

- `exec.CommandContext(ctx, ffmpegPath, args...)` : chemin absolu du binaire fixé par la configuration et vérifié au démarrage, **arguments séparés**, jamais de `sh -c`, jamais de concaténation de chaînes issues des données.
- `cmd.Cancel` envoie d'abord `SIGTERM` (FFmpeg finalise la sortie), puis `cmd.WaitDelay` borne l'attente avant `SIGKILL`.
- Groupe de processus dédié (`Setpgid` sous Linux) pour tuer aussi les éventuels descendants.
- Environnement minimal et explicite (pas d'héritage complet), répertoire de travail = répertoire de la session.
- Options d'entrée systématiques :
  - `-nostdin`, `-hide_banner`, `-loglevel` fixé ;
  - `-protocol_whitelist file` (et `pipe` seulement si nécessaire) : aucun protocole réseau pour une entrée locale ;
  - entrée passée en chemin absolu résolu par `storage`, préfixé `file:` pour éviter l'interprétation d'un nom commençant par un protocole ou un tiret.
- Limites appliquées au processus, selon la plateforme : priorité, CPU et mémoire via cgroup (systemd `Slice` ou équivalent), nombre de fichiers. Le mécanisme exact est à choisir en phase 5 (voir `docs/security/`).

### 3.2 Entrées et sorties standard

- `-progress pipe:1` sur stdout, avec `-stats_period` réglé : format clé=valeur stable, parsé ligne à ligne par une goroutine propriétaire de `Run`.
- stderr lu en continu dans un tampon circulaire borné (dernières N lignes), pour éviter qu'un tuyau plein bloque FFmpeg et pour diagnostiquer l'échec.
- Les deux lecteurs se terminent à la fermeture des tuyaux ; `Wait` attend les deux avant de rendre le résultat. Aucune goroutine détachée.

### 3.3 Classification des erreurs

Code de sortie, signal et motifs connus dans la fin de stderr → `FailureClass`. Les motifs sont regroupés dans une table testée avec des extraits réels capturés sur le banc, pas devinés. Le message brut n'est visible que par l'administrateur, et les chemins y sont masqués.

### 3.4 Inventaire au démarrage

Au démarrage puis périodiquement :

- `ffmpeg -version` et `-buildconf` : version, options de compilation, bibliothèques externes ;
- `-encoders`, `-decoders`, `-filters`, `-hwaccels`.

Le résultat est enregistré, affiché dans le diagnostic et utilisé pour la conformité de licence (§9). Ce n'est **que** le niveau `detected`.

## 4. Capacités matérielles : trois niveaux

Cohérent avec `SupportLevel` du client web (`validated | experimental | detected | unsupported`).

| Niveau | Condition | Utilisé par le moteur de décision |
|---|---|---|
| `detected` | Le périphérique ou l'API est présent, et FFmpeg annonce l'encodeur ou le filtre | Jamais |
| `experimental` | Un test fonctionnel court a réussi sur cet hôte : décodage → filtre → encodage d'une fixture, sortie vérifiée par ffprobe | Seulement si l'administrateur l'autorise |
| `validated` | La combinaison (API, pilote, encodeur, format) figure dans la matrice du banc avec résultats publiés, **et** le test fonctionnel local réussit | Oui |
| `unsupported` | Test échoué ou combinaison exclue | Jamais ; raison affichée |

API visées en phase 5 : VA-API, Intel QSV, NVIDIA NVENC/NVDEC, AMD selon la plateforme. Aucune n'est validée aujourd'hui. Le chemin logiciel (`libx264`, décodeurs logiciels) est le repli de référence. Le zéro-copie GPU n'est **pas** présumé : le test fonctionnel mesure la vitesse et le CPU du chemin complet et le compare au chemin logiciel.

## 5. Resource Manager

- Réservation **avant** le lancement : `Reserve(ctx, Demand) (Lease, error)`. La demande indique l'encodeur, la résolution, la fréquence et la priorité. Le `Lease` est libéré par `defer` dans le propriétaire du `Run`.
- Budget configurable par encodeur (ou par périphérique) et budget CPU logiciel. **Aucune limite universelle par GPU codée en dur** : les valeurs par défaut sont prudentes, puis ajustées par mesure.
- Garde-fous :
  - espace disque libre minimal du répertoire de travail ;
  - quota du répertoire de segments ;
  - mémoire disponible.
- En cas de saturation :
  - si la politique autorise la dégradation : profil inférieur (raison `server_capability_degraded`) ;
  - sinon : refus `resources_exhausted`.
  - Jamais de mise en file silencieuse d'une lecture interactive.
- Priorités : lecture interactive > prétranscodage ou maintenance.
- **Plusieurs workers (planifié, ADR 0020)** : le Resource Manager tourne sur le coordinateur. Il tient un budget par worker, construit à partir des capacités que chaque worker annonce (encodeurs au niveau `validated`, sessions maximales, espace de travail libre) et de ses heartbeats. Il choisit le worker selon : capacité requise disponible, accès à la source (correspondance `source_id`), puis charge. Un worker sans heartbeat récent sort du budget, et ses réservations sont libérées à l'expiration de leur lease.

## 5 bis. Adaptateur `remote` (planifié, ADR 0020)

`transcoding.Engine` a deux adaptateurs derrière la même interface : `ffmpeg` (processus enfant local) et `remote` (délégation à un worker de transcodage distant par l'API interne). Le Session Manager ne fait pas la différence.

- `Start` envoie au worker le plan typé (jamais d'arguments FFmpeg) et la référence de source `(source_id, rel_path)`. Le worker résout la source par sa propre correspondance de chemins et lance son adaptateur `ffmpeg` local, avec les mêmes règles de sécurité (§3).
- **Relais de segments** : les clients ne parlent qu'au coordinateur. Celui-ci vérifie le jeton de lecture, puis relaie `GET …/segments/{name}` vers le worker (flux en continu, sans mise en mémoire complète, avec délai borné). La latence ajoutée par le relais est mesurée (`protoflix_segment_relay_duration_seconds`) et entre dans le temps jusqu'au premier segment.
- `Progress`, `Stop` et `Health` passent par l'API interne. Le worker renvoie la progression avec ses heartbeats.
- **Panne du worker** : le lease du transcodage expire, la session passe en `stalled`, puis le client renégocie (même flux qu'un redémarrage serveur, §8.4). Le nouveau plan peut viser un autre worker ou le coordinateur.
- Le watchdog des orphelins (§8.3) s'exécute **sur chaque worker** pour ses propres processus. L'enregistrement des `Run` se fait côté coordinateur, via l'API interne.
- Repli vers la lecture de la source par flux HTTP depuis le coordinateur, quand le worker ne voit pas le stockage : dernier recours, débit mesuré, désactivé par défaut.

## 6. Segmentation HLS fMP4

- Muxer HLS de FFmpeg avec `-hls_segment_type fmp4`, segment d'initialisation séparé, playlist VOD ou EVENT selon que la durée totale est connue.
- **Durée de segment cible proposée : 4 à 6 s, à valider par mesure** (temps jusqu'au premier segment, coût de seek, efficacité de compression, nombre de requêtes). La valeur retenue va dans un ADR avec les mesures.
- **Transcodage vidéo :** GOP fermé et keyframes forcées à la durée cible (`-force_key_frames` sur expression temporelle), scene-cut désactivé si nécessaire, pour aligner chaque segment sur un point d'accès aléatoire.
- **Remux (copie vidéo) :** on ne peut couper qu'aux keyframes existantes. Les segments ont une durée variable, et `EXT-X-TARGETDURATION` est calculé en conséquence. Les sources à GOP très long (> 10 s) sont un cas de test du corpus.
- Conformité des playlists vérifiée par test (RFC 8216) ; outil de validation à choisir (à vérifier : disponibilité d'un validateur hors macOS).
- Une seule rendition à la fois. Aucun ABR simulé (brief §7.6) : en qualité automatique, le serveur conseille un autre débit et le client ouvre une nouvelle session (ADR 0026).

## 7. Seek

1. Le client demande une position hors de la plage déjà produite.
2. La session arrête le `Run` courant (`Stop(seek)`) et relance à la position voulue (`-ss` avant l'entrée), avec une numérotation de segments cohérente avec la playlist.
3. Les segments déjà produits restent servis tant que la playlist les référence.

La stratégie exacte (playlist pré-calculée sur toute la durée et segments produits à la demande, ou playlist EVENT) est **à décider par prototype** en phase 4, en mesurant la latence de seek. C'est la question technique la plus délicate de la phase.

## 8. Cycle de vie, nettoyage et reprise

### 8.1 Répertoire de travail

- Un répertoire par session sous une racine dédiée (`<cache>/transcode/<session-id>/`), créé avec des permissions restreintes. Le nom vient d'un identifiant interne, jamais du titre ou du chemin source.
- Les segments sont servis seulement via un endpoint qui vérifie le droit de lecture de la session. Aucun chemin n'est accepté en paramètre.

### 8.2 Nettoyage

- Arrêt normal : suppression du répertoire à la fin de la session, après une courte rétention configurable (pour un seek arrière ou une reprise immédiate).
- TTL : un balayage périodique supprime les répertoires des sessions terminées, expirées ou inconnues.
- Quota global du cache de segments ; au-delà, éviction des sessions terminées, puis refus de nouveaux transcodages.

### 8.3 Watchdog des orphelins

- Chaque `Run` est enregistré dans la base du coordinateur (`transcode_jobs`) : PID, groupe de processus, hôte ou worker, heure de démarrage et identité de l'instance (`instance_id` généré au démarrage). Un worker distant transmet ces informations par l'API interne.
- Toutes les N secondes, le watchdog vérifie, pour les sessions actives de l'instance :
  - processus vivant ;
  - progression qui avance ;
  - heartbeat client récent.
- En cas d'échec : arrêt et passage de la session en `stalled` ou `failed`.
- Au démarrage, le serveur recherche les processus FFmpeg qu'il a lancés sous une **instance précédente** (PID enregistré + vérification de la ligne de commande et du répertoire de travail, pour ne pas tuer un PID réutilisé), les termine et nettoie leurs répertoires.

### 8.4 Redémarrage du serveur pendant un transcodage

| Étape | Comportement |
|---|---|
| Arrêt gracieux | `Stop(shutdown)` pour tous les `Run`, délai borné, sessions marquées `stopped` avec raison `server_shutdown`, progression durable enregistrée |
| Arrêt brutal | Au redémarrage : sessions de l'instance précédente → `failed` (`server_restarted`) ; orphelins tués ; répertoires nettoyés |
| Côté client | La prochaine requête de segment reçoit une erreur de session expirée stable ; le client renégocie à la dernière position durable |

Pas de reprise transparente du même processus en V1 : la renégociation est plus simple et plus sûre.

## 9. FFmpeg : licences et conformité

> Ce n'est pas un avis juridique. Un audit est requis avant toute distribution de binaires.

- FFmpeg est sous **LGPL v2.1+** par défaut. L'activation de composants GPL (`--enable-gpl`, par exemple `libx264`, `libx265`) place le binaire sous **GPL**. `--enable-nonfree` (par exemple `libfdk_aac`) rend le binaire **non redistribuable**.
- Conséquences pour ProtoFlix (produit propriétaire distribué) :
  - **Option A :** ne pas distribuer FFmpeg et utiliser celui de l'hôte, configuré par l'administrateur. Moins d'obligations, mais des capacités variables selon l'hôte, d'où l'importance de l'inventaire et des niveaux de support.
  - **Option B :** distribuer un build LGPL contrôlé. Pas de `libx264` : l'encodage H.264 logiciel est alors absent ou fourni par d'autres encodeurs, à évaluer.
  - **Option C :** distribuer un build GPL comme programme séparé, invoqué en processus. Les obligations GPL (sources, licence) s'appliquent à ce binaire ; la frontière « programme séparé » doit être validée juridiquement.
  - Jamais de build `nonfree` distribué.
- Les brevets de codecs (H.264, HEVC, AAC…) sont un sujet distinct de la licence logicielle. **À auditer.**
- SBOM : génération à chaque build (format SPDX ou CycloneDX, outil à choisir), incluant la configuration de compilation de FFmpeg lorsqu'il est distribué. L'inventaire du §3.4 permet d'afficher à l'administrateur ce qu'il exécute réellement.

**Décision requise (humaine) :** choisir l'option A, B ou C pour l'image Docker et le paquet Linux. Recommandation provisoire : A pour le paquet natif, et l'image Docker en attente de l'audit.

## 10. Métriques prévues

Faible cardinalité : pas de libellé par fichier ou par utilisateur.

- `transcode_runs_active{backend,encoder}`
- `transcode_start_seconds` (lancement → premier segment)
- `transcode_speed_ratio`
- `transcode_failures_total{class}`
- `transcode_stops_total{reason}`
- `transcode_workdir_bytes`
- `resource_reservations_rejected_total{resource}`
- `orphan_processes_killed_total`
