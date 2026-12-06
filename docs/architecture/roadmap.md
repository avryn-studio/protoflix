# Feuille de route

**État au 2026-11-07.** Serveur : lots 1 à 4 faits, hors bibliothèque privée. Lot 5 : tone mapping logiciel, repli logiciel et encodage matériel du Pixel 6 mesurés sur le banc ; NVENC mesuré dans Docker sous WSL2, pas encore sur un vrai Linux ; Intel et AMD non validés. Lot 6 : paquets et image Docker essayés sur des systèmes vierges, comparaison avec Jellyfin publiée (`docs/testing/benchmarks/pixel-jellyfin/`) ; revue de sécurité faite le 2026-11-07 ([compte rendu](../security/review-2026-11-07.md)) ; FFmpeg est isolé du serveur là où Landlock existe, et par un second compte ailleurs (ADR 0028), y compris sur le Pixel 6. Le détail des lots livrés se lit dans `CHANGELOG.md`.

Chaque lot est livrable, testable et utile en soi. Les seuils chiffrés (P95…) seront fixés une fois la **machine de référence** choisie (voir [risks.md](risks.md)). Les critères détaillés par phase sont dans `docs/testing/strategy.md`.

| Lot | Contenu | Critères d'acceptation | État |
|---|---|---|---|
| **0 — Cadrage** | Ce dossier, les ADR, le contrat préliminaire | Dossier relu ; décisions humaines tranchées (voir risks.md §3) | Première version livrée le 2026-11-05 |
| **1a — Squelette** | Binaire, config validée, cycle de vie, `slog`, erreurs structurées, `/livez`, `/readyz`, `/api/v1/server/info`, systemd, Dockerfile | `go vet`, `go test -race` verts ; arrêt gracieux testé ; aucune dépendance externe | **Fait** (2026-11-05) |
| 1b — Persistance | SQLite (`modernc.org/sqlite`, PRAGMA, écrivain unique + lecteurs), goose, première migration (`server_instance`, `settings`), `/readyz` vérifie la base, `migrate up/status`, `backup create`, refus d'un `DATA_DIR` sur montage réseau | Tests d'intégration sur un vrai fichier SQLite ; migration descendante testée ; sauvegarde puis restauration vérifiées (`integrity_check`) ; mesure pilote pur Go vs cgo | **Fait** (2026-11-05) |
| 1c — Observabilité | OTel (traces et métriques), `/metrics` sur l'adresse d'administration, `trace_id` dans les logs | Métriques HTTP visibles ; aucun label non borné (test) | **Fait** (2026-11-05) |
| 1d — Identité | Comptes, setup initial, invitations, appareils, sessions, code rapide, politiques, CSRF, limitation de débit | Tests d'autorisation objet (A ≠ B, admin ≠ données privées) ; tests de force brute sur le code rapide | **Fait** (2026-11-05) |
| 1e — Jobs | File du coordinateur, interface `jobs.Source` (implémentation locale), handlers « payload → résultat », leases, backoff, SSE `jobs.*` | Benchmark ADR 0006 réalisé ; `kill -9` sans perte | **Fait** (2026-11-05) |
| 1f — CI | Pipeline : gofmt, vet, staticcheck, tests `-race`, intégration SQLite, validation du contrat, test d'architecture des imports, `govulncheck` | Pipeline vert sur chaque PR | **Fait localement** (2026-11-05) : `server/scripts/check.sh --full` passe ; workflow GitHub Actions écrit, à exécuter une fois le dépôt publié |
| **2 — Bibliothèques et catalogue** | **2a, 2b et 2c faits (2026-11-05)** : storage (`os.Root`), bibliothèques, sources et sonde de leur état, droits par bibliothèque ; scanner (parcours confiné, stabilisation, renommages, absences confirmées, garde-fous) ; analyse ffprobe (pistes, HDR, chapitres, fichiers illisibles) après chaque scan. **2d fait** : modèle catalogue (œuvre › édition › version › fichier), identification locale (noms, dossiers, NFO, classifications), API `/items`. **2e fait** : modules activables (ADR 0022), client sortant anti-SSRF, module TMDB (rapprochement, file de validation, saisons et épisodes, images en cache). **2f fait** : recherche FTS5 (mots, préfixes, fragments, droits dans la requête ; mesurée sur 50 000 œuvres), corrections manuelles verrouillées. TMDB validé contre le vrai service (2026-11-05). **À faire** : bibliothèque privée (ADR 0018), NFO, matching, file d’ambiguïtés, recherche FTS5 | Débrancher un disque ne supprime rien ; renommage → même identité et historique conservé ; corpus analysé conforme aux manifestes | — |
| **3 — Lecture directe** **(fait)** | Profils client, moteur de décision (Direct Play seul), sessions, endpoint Range, progression, jetons de lecture, branchement du client web | Aucun réencodage quand le profil est compatible ; Range conforme (tests 206/416) ; aucune lecture hors bibliothèque autorisée | — |
| **4 — Remux et transcodage logiciel** **(fait : remux HLS fMP4, conversion audio, encodage logiciel, désentrelacement, saut, nettoyage, sous-titres WebVTT, mesures sur de vrais films)** | Playback Plan complet, adaptateur FFmpeg, HLS fMP4, seek, annulation, nettoyage, watchdog, sous-titres WebVTT | Redémarrage pendant un transcodage → aucun orphelin ; P50/P95 du premier segment mesurés ; raisons exactes dans le plan | — |
| 4b — Téléchargements HTTP et bibliothèque privée | ADR 0017 et 0018 | Tests SSRF ; quota respecté ; isolation entre comptes | Téléchargements HTTP et Mega-Debrid faits ; bibliothèque privée faite côté serveur (ADR 0018) ; client BitTorrent livré en module, pas encore publié (ADR 0017) |
| **5 — Matériel et qualité** **(en cours, voir l'état en tête de page ; adaptation automatique du débit : serveur fait, ADR 0026, clients à brancher)** | Workers distants si un cas réel le demande (API interne, enrôlement, Engine distant, ADR 0020), détection en 3 niveaux, VA-API/QSV puis NVENC, Resource Manager, tone mapping, audio multicanal, incrustation PGS | Chaque backend marqué `validated` a sa ligne verte sur le banc ; repli logiciel testé | — |
| **6 — Durcissement** **(en cours, voir l'état en tête de page)** | Revue sécurité, sauvegarde et restauration testées, paquets, mises à jour, benchmark Jellyfin/Emby publié | Restauration complète réussie depuis une sauvegarde ; protocole comparatif publié avec tous ses résultats | — |

**Bandes-annonces** : serveur livré le 2026-11-07 : fichiers de la bibliothèque, vidéos YouTube connues de TMDB (une demande par œuvre, renouvelée tous les 30 jours). À faire : affichage des fichiers locaux dans les clients.

**Mises à jour** : serveur livré le 2026-11-07 (ADR 0027), interface web comprise, car elle est dans le même paquet. À faire : l'écran d'administration, et le choix de la source et de la clé avant la première publication. Les modules externes et l'application TV suivront le même principe, chacun dans son lot.

**Dolby Vision profil 5** : à faire quand un vrai fichier permettra de le vérifier ; aucun dans la bibliothèque de test le 2026-11-07. La piste est le filtre `tonemapx` du FFmpeg de Jellyfin (`apply_dovi`), `libplacebo` ailleurs.

**Musique** : serveur livré le 2026-11-07 (ADR 0025) : étiquettes, albums, artistes, pochettes, lecture directe ou convertie. Listes de lecture et MusicBrainz livrés côté serveur. À faire : branchement des listes dans les clients.

Le client web parle à l'API par `web/src/api/`, généré à partir du contrat ; sa suite est décrite dans `DESIGN_PLAN.md`.

## Après la 1.0.0 : la feuille de route V2 (2026-12-01)

La 1.0.0 est publiée le 2026-11-30. Ce plan rassemble les points ouverts de toutes les sessions de travail (serveur, transcodeur, sécurité, catalogue, musique, modules, liens, comptes, applications, web, site), recueillis le 2026-12-01. Les mesures du transcodeur et leurs conditions sont dans `engine/ffmpeg/README.md` ; la sécurité dans `docs/security/audit-v1.md`. État : **à faire**, **décision** (attend le propriétaire ou une personne extérieure), **à mesurer**, **à vérifier**, **fait** (fait depuis, mais encore noté à faire ailleurs). Priorité : H haute, M moyenne, B basse.

### Décisions du propriétaire

Ce qui attend un choix de ta part ou une personne extérieure. Rien ne bouge sans réponse.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Clé racine des modules hors ligne | Copier sur deux supports hors ligne et la retirer du PC. | Décision | H | Audit 5.4, dépôt officiel |
| Avocat : modules d'acquisition et textes juridiques | Avis sur le dépôt officiel (L335-2-1), YouTube Music, conditions des auteurs, confidentialité du site et des rapports d'erreur. Bloque l'ouverture aux auteurs et la mise en avant de YouTube Music. | Décision | H | ADR 0024, 0039, 0049, 0053 |
| API d'administration de Caddy ouverte sur OVH | 127.0.0.1:2019 : à fermer, et la clé d'index à sortir de l'arbre servi. | Décision | H | Audit 9.2 |
| Dépôt distant du code | « Pousser main » est impossible : le dépôt n'a pas de remote. L'adresse est à choisir. | Décision | H | Session Admin V1 |
| Ouverture des inscriptions de protoflix.club | Fermées ; le service tourne pour l'équipe. | Décision | M | ADR 0045 |
| iOS | Compte Apple Developer (99 $/an), clé APNs, iPhone de test, machine macOS. Et la mention « iPhone en préparation » sur le site : garder ou retirer. | Décision | M | docs/mobile/plan.md, site |
| Play Store | Compte Google Play pour la TV et le téléphone, ou rester sur les APK servis par le serveur. | Décision | M | ADR 0033, docs/tv/produit.md |
| Numéro de version des applications | Le téléphone est en 0.3.x, la TV en 0.2.x, ProtoFlix en 1.0.0 : passer les apps en 1.0 ? | Décision | B | Session mobile |
| Ouverture du dépôt aux tiers | Les onze modules de la V2 sont décidés ; restent l'ouverture du dépôt aux auteurs tiers et le déploiement du service de soumission sur OVH (compte SMTP, DNS, Caddy). | Décision | M | Session modules, ADR 0039 |
| Copie qui fait la carte d'un film en double | Préférer Dolby Vision à HDR10, ou le choisir à la main. | Décision | M | Session catalogue |
| Pilotes Mesa embarqués (tranché : pas pour l'instant) | Décidé le 2026-12-01 : pas de Mesa embarqué tant qu'une Radeon sous Debian 12 marche avec le Mesa du système (à essayer). Compilateur : le vectoriseur ne gagne rien sur PC non plus, on garde GCC 12. Nvidia : une construction avec repli, pas urgent. | À mesurer | M | Étude FFmpeg, décision du propriétaire |
| Courbe de tons, à l'œil | BT.2390 est prête en option (f5b496cf) ; les extraits à comparer à l'aveugle sont sur la tour, dans Vidéos\ProtoFlix courbes à l'aveugle. | Décision | M | Étude FFmpeg |
| Mode plusieurs cartes | Fusionné dans main ; reste à décider : dans quelle version le publier, et s'il reste éteint par défaut ou s'active seul quand la machine a deux chaînes. | Décision | M | Session plusieurs cartes, ADR 0061 |
| Kit de banc à téléverser | protoflix-banc.tar.gz (321 Mo) pour les contributeurs : attend un oui. | Décision | B | Site |
| Hébergement OVH | Compte de déploiement propre à ProtoFlix, redémarrage en attente, vieux paquet 0.0.0-essai à purger, bande passante de l'image. | Décision | M | Audit 9.2, 9.3 |
| Réglages de sécurité par défaut | Refuser les mots de passe en HTTP simple venus de l'extérieur ; vérification des mises à jour par défaut ; mises à jour des modules en pause sans Landlock ; copies hors ligne retirées quand on perd les droits. | Décision | M | Audit 10.3 et suivants |
| Rapports d'erreur | Garder l'envoi coupé par défaut, et la conservation de 90 jours. | Décision | B | ADR 0053 |
| Récupération de compte | Un admin peut-il créer un code pour un autre admin ? La commande doit-elle accepter tout compte ? | Décision | B | ADR 0056 |
| Nom du serveur | Sans nom donné, /server/info dit « ProtoFlix » mais les liens disent « ProtoFlix (machine) » : unifier ? | Décision | B | Session Admin V1 |
| Anciennes APK sur le serveur de fichiers | TV 0.2.9, 0.2.12, téléphone 0.3.0 à 0.3.4 : plus rien ne les lie. | Décision | B | Site |
| Délais choisis sans confirmation | 10 min avant d'oublier un téléchargement échoué ; question de l'album dans une bibliothèque de musique choisie à la main. | Décision | B | Session téléchargements |

### Sécurité

Les points ouverts de l'audit V1 (docs/security/audit-v1.md), par gravité.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Épingler l'identité du serveur sur le téléphone et la TV | Qui tient une adresse HTTP reçoit le jeton de session. Empreinte de clé dans mDNS et /server/info, épinglée au premier contact. | À faire | H | Audit 6.6 |
| Identifiants IPTV en clair | En base et dans les arguments de FFmpeg, lisibles par tout compte local : les sceller et les passer autrement. | À faire | H | Audit 7.1 |
| Manifeste des mises à jour sans expiration signée | Un hôte compromis peut rejouer ou figer une version. | À faire | H | Audit 8.1 |
| Sauvegardes d'avant migration jamais purgées | Les données d'un compte supprimé y survivent ; garder les 3 dernières. | À faire | H | Audit 7.1 |
| Déni de service à la connexion | Ni plafond de connexions, ni file Argon2 bornée ; avec un test d'inventaire de toutes les routes et de leur niveau d'accès. | À faire | H | Audit 2.9, 1.16 |
| Protocole des liens v2 | Preuve d'invitation au lieu du secret, jetons tournants, réponses signées ; à faire avec l'épinglage. | À faire | M | Audit 6.1, 6.2 |
| Chaîne de publication | .deb et SHA256SUMS signés, compose épinglé, vérification Gradle, images @sha256, plancher de version après révocation. | À faire | M | Audit 8.1, 8.4, 5.4 |
| Confinement | Un cgroup par module ; unité de mise à jour root confinée ; UID et read_only de l'image Docker ; passerelle Docker comptée « maison ». | À faire | M | Audit 5.2, 10.1-10.3 |
| Clé des secrets | Rotation et perte de la clé. | À faire | M | Audit 7.2 |
| Export des données d'un compte | Pour le droit d'accès. | À faire | M | Audit 7.6 |
| Corrections mineures | CSP img-src https, renouvellement hors plafond, droits des copies hors ligne, courses et tubes mineurs, TOTP sans mot de passe, sauvegarde de pfclub et du relais. | À faire | B | Audit 8.5, 11.x, 3.x, 9.1, 9.2 |
| Audit à chaque version majeure | Avec fuzzing des nouveaux lecteurs de formats (le banc decoders.sh existe). | À faire | M | Session audit |
| Faits depuis, encore notés « à faire » ailleurs | DevicePolicy du service média sur le Pixel, unité d'index durcie sur OVH, veille de FFmpeg active, décodeurs anciens gardés et fuzzés, relais et pfmeet redéployés. | Fait | — | Session audit |

### Serveur et architecture

Le cœur, la base, l'exploitation.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Suite de tests rouge sur main | internal/archtest échoue : internal/welcome importe database/sql hors d'un sqlstore (depuis c7b114bf). Dérive sqlc et 9 avertissements staticcheck. | À faire | H | Sessions Admin et historique |
| Performances (zone 13) | Grille à ~640 ms pour 50 000 titres (cache), musique (count, LIKE, N+1), index des personnes, import d'un serveur lié relu à chaque démarrage, plus de 32 766 variables SQLite sur 200 longues séries. | À faire | H | Audit 13.1 |
| Recherche texte sur /items | Le web lit tout un type par pages de 200 pour chercher un titre ; un paramètre q côté serveur. | À faire | H | Session web |
| Une purge commune des tables | Sessions, audit, événements, fichiers supprimés ne sont jamais élagués. | À faire | M | Audit 1.3, 13.1 |
| Workers distants | Coordinateur et machines de calcul séparées, puis conversion à distance. | À faire | M | ADR 0020, 0006 |
| Journaux | Fichiers sur disque avec rotation ; paquet de diagnostic à copier en un clic ; alertes à l'admin quand une erreur se répète ; source maps gardées chez nous. | À faire | B | ADR 0053 |
| Stockage S3, dépôt APT, If-Match/ETag | Pour la bibliothèque privée, les mises à jour Debian, l'administration. | À faire | B | ADR 0018, 0027, conventions API |
| Mise à jour réinstallée après un retour en arrière | Corrigé (e095ed7e), livré avec la 1.0.1. | Fait | — | Essai réel 2026-12-01 |
| Vérifier les unités systemd du paquet sur un banc | EROFS, MemoryDenyWriteExecute avec CUDA et llvmpipe. | À vérifier | M | Audit 10.1 |
| Réconciliation et inotify sur disque mécanique | Seule la mise au repos du disque a été mesurée. | À mesurer | B | Audit 3.8 |

### Transcodeur : capacité

Combien de spectateurs, et que faire du suivant.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Servir le spectateur de trop | Aujourd'hui 503 quand la carte est pleine (N100 : 7 Forrest, 5 Interstellar, 8 Heart) ; le passer sur le processeur ou en plus basse définition. | À faire | H | Banc N100 |
| Admettre les débordements selon la vitesse du processeur | Au-delà de la carte, le quart des cœurs laisse entrer des sessions qui calent : sur la Radeon, deux hybrides à 0,47-0,50× ; sur la RTX (hybride bien borné à 1 par la mémoire), deux sessions sur le processeur seul à 0,87-1,07× à côté de 5 conversions. Règle proposée, déjà dans le mode placé (hybridKeepsUp) : décodage seul / (1 + débordements + 0,1 × conversions sur la carte, 1 pour un iGPU) ≥ 1,5, sinon refuser. Il faut que la prévision de playback arrive au Manager en mode une seule carte. | À faire | H | Bancs portable, branche plusieurs cartes (c39ac5fa) |
| Mode plusieurs cartes : rendre la place | Branche `claude/affectionate-almeida-8c1e71`, pas fusionnée : réserve commune aux cartes, reprise sur une autre carte à image égale, mesurée à 12, 16 et 20 lectures sur le portable (16 sans attente notable, 20 avec jusqu’à 55 s). Reste : réessayer une reprise qui échoue, un passage de carte vérifié sur la TV et dans Chrome. | Fait | — | Session plusieurs cartes, ADR 0061 |
| Mode plusieurs cartes (RTX + iGPU) : fusion | Fusionné dans main (6c312e8f, ADR 0061), tests passés ; pas encore publié. | Fait | — | Session plusieurs cartes |
| Plusieurs cartes : réserve de l'iGPU | Une TV HDR qui arrive quand l'iGPU est plein doit trouver la RTX : marche en test, pas mesuré avec une vraie TV. | À vérifier | H | Session plusieurs cartes |
| Plusieurs cartes : la suite | Plusieurs cartes Nvidia (aujourd'hui seule CUDA 0) ; apps TV et téléphone qui demandent la prévision pour réveiller la bonne carte ; capacité de chaque chaîne mesurée au démarrage ; qui fait quoi en direct dans l'administration ; carte AMD dédiée, iGPU Intel + Nvidia, deux Nvidia à essayer. | À faire | M | Session plusieurs cartes |
| Idée : un pool d'encodage par morceaux | Idée du propriétaire (2026-12-06), pas décidée. Découper chaque film en morceaux de 1 à 2 min ; chaque place de chaque carte prend le morceau le plus urgent de tous les films (le spectateur qui a le moins d'avance). Remplacerait le prêt et la reprise (seuils 84 s / 48 s / 1,5×), reprendrait seul un morceau raté, partagerait les cartes sans règle à part. Ne donne pas plus de débit : le gain attendu est entre 12 et 18 spectateurs sur le portable. À mesurer d'abord : temps perdu à chaque démarrage de FFmpeg (0,3 à 1,5 s mesurés), raccords exacts à chaque morceau (la première partie NVENC est décalée de 0,125 s, 0,013 s entre deux cartes, sonde `fmp4_probe_test.go`), qualité aux raccords (le débit repart de zéro). Si c'est bon : une ADR. | Idée | M | Session plusieurs cartes |
| Banc complet : portable et TV, puis Jellyfin | Demandé par le propriétaire (2026-12-06), quand le mode plusieurs cartes sera fini. Le serveur tourne sur le portable, et on regarde en même temps sur la TV. Mesures : délai jusqu'à la première image du vrai film, raccords, images figées, décalage son-image. Puis le même banc avec Jellyfin, pour comparer. Il faut d'abord régler les sauts de son et les images figées aux raccords sur la TV. | À faire | M | Session plusieurs cartes |
| Limite qui suit la température | Heart à 8 sur le N100 tient à 1,01-1,04× avec le boîtier à 58 °C. | À faire | M | Banc N100 |
| Coût par film sur les autres cartes | Seule la famille Alder Lake-N a son budget mesuré. | À faire | M | Roadmap |
| Démarrages parallèles d'un même compte | Le second appareil démarre 1,2 s plus tard. | À faire | B | Banc N100 |
| Hybride sur RTX 4 Go et plafond par film du N100 | Vérifiés avec de vrais spectateurs : 7 sur la RTX au lieu de 5 ; 7/5/8 sur le N100. | Fait | — | Bancs du 2026-12-01 |

### Transcodeur : vitesse et qualité

À qualité égale ou meilleure, jamais en la baissant.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Chrominance bien placée dans nos tons (chroma=1) | Par défaut en CUDA et en Vulkan (754960f4) : +11 dB en luma sur les bords colorés, +2 % de coût. Reste la construction officielle. | Fait | — | Étude FFmpeg |
| Bandes dans les dégradés | x264 efface le tramage ; l'AQ les réduit (Interstellar 3,4 → 2,0 CAMBI). Mesure à débit égal en cours. | À mesurer | H | Étude FFmpeg |
| NVENC récent avec repli | En-têtes 12.2 ou 13 pour av1_nvenc, UHQ et filtre temporel sur RTX 40 et après, repli pour les vieux pilotes. | À faire | H | Étude FFmpeg |
| FFmpeg qui dure d'un saut à l'autre | Plus un processus par saut ; segments annoncés par -progress : sauts et « Jamais de pause » en centaines de ms. | À faire | M | Étude FFmpeg |
| Sortie HEVC Main 10 SDR | Prête sur Nvidia côté FFmpeg (f68ee7d7) : quatre fois moins de bandes (CAMBI 1,24 contre 5,20), +3,3 dB de luma, 5 % de débit en moins, VMAF −0,37. Reste au serveur à la choisir pour les clients qui lisent le HEVC Main 10 (Android TV, Safari, Chrome) et à l'essayer au démarrage ; à faire en Vulkan, VA-API et QSV. AV1 : il manque une machine. | À faire | H | Étude FFmpeg |
| Mémoire NVDEC et Vulkan au plus juste | Dimensionnée au film : plus de spectateurs par carte. | À faire | M | Étude FFmpeg |
| Aperçus et copies hors ligne comme la lecture | Aujourd'hui tons lents et faux en Dolby Vision et HLG, débit moyen. | À faire | M | Étude FFmpeg |
| Courbe de tons | En table, puis BT.2390 ou spline face à Hable (tons moyens trop sombres) ; et la gamme : désaturer fait pire qu'écrêter sur la seule scène mesurée. | À mesurer | M | Étude FFmpeg |
| Lot 1 de l'étude FFmpeg | Paquets de paramètres gardés (0015), IDCT HEVC −2 % sans AVX (0045), AAC à 48 kHz au plus, un ffprobe de moins, sous-titres texte en une lecture, mesure CUDA corrigée (D13). Construction officielle et vérifications au bit près sur le Pixel encore à faire. | À vérifier | M | Commits 0e00b780, 2966a71d |
| Incruster les PGS sur la carte | Nos 30 s arrivent 2,2 à 3,8 fois après Jellyfin (Heart sur RTX : 5,31 contre 1,38 s). | À faire | H | Banc portable |
| « Jamais de pause » : bascule moins chère | Branché dans le serveur (97b77b62) pour la chaîne processeur sans tons : à égalité avec la relance sur le portable (Heart : bascule 11,6 contre 13,5 s). En HDR vers SDR, pire (zscale et les tons gardent la taille prévue) : la relance reste. Suite : que la réinitialisation change aussi zscale, puis mesurer sur une petite machine ; essayer hls.js, ExoPlayer, Safari. | À faire | M | README « Jamais de pause » dans la conversion » |
| RTX : Interstellar, Forrest, Dolby Vision 5 | 7 à 13 % (et 20 % en DV5) après Jellyfin, qui envoie plus de débit en NVENC p1. | À faire | M | Bancs portable |
| TV en direct en MPEG-TS | Premier segment à 4,8 s contre 3,3 s (HLS : 0,16 s chez nous). | À faire | M | Banc portable |
| Heart sur le processeur | 15 à 19 % derrière, à trois fois le débit de Jellyfin. | À faire | M | Banc portable |
| AAC face à libfdk | 1,4 fois son processeur ; recherche plus courte au même son. | À faire | B | README AAC |
| Petits gains | Filtre de bord 10 bits AVX2 (~2 %), fusions, NV12 pour x264, NEON H.264 et HEVC 10 bits. | À faire | B | README |
| Vectoriseur de GCC 12 sur PC | Mesuré sur amd64 : aucun gain, non retenu (ceae5f28). | Fait | — | Étude FFmpeg |
| Vieilles machines | 4K HEVC sur un processeur sans décodage matériel : tons CUDA sur vieille carte, x264 OpenCL. | À faire | B | Banc Zetta |

### Transcodeur : ce qui reste à mesurer

Ce qu'aucun banc n'a encore couvert.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Consommation à la prise | Les compteurs de la puce donnent l'égalité avec Jellyfin sur le N100 ; la machine entière demande un wattmètre. | À mesurer | M | Banc N100 |
| Un film entier, carte pleine | Tenue sur 2 h, chauffe et ralentissement ; nos bancs durent quelques minutes. | À mesurer | M | Roadmap |
| Combien de spectateurs tient Jellyfin | Sur le N100, face à nos 5 à 8 (il en tient au moins 4). | À mesurer | M | Banc N100 |
| « Jamais de pause » sur un film entier | Mesuré sur 2 min seulement. | À mesurer | M | Banc portable |
| Autres usages sur le N100 | AV1, Dolby Vision 5, sous-titres incrustés, TV en direct, face à Jellyfin (fait sur le portable). | À mesurer | B | Roadmap |
| Consommation du portable, tenue sur 20 min | Prévues, interrompues pour libérer la machine. | À mesurer | B | Banc portable |
| Le .deb sur Debian 12 et sur ARM vierges | Installé sur Debian 13 vierge ; ARM seulement à la main sur le Pixel. | À vérifier | M | Guide d'installation |
| L'interrupteur hybride avec une vraie carte | Vu par l'API ; jamais affiché sur une machine avec carte. | À vérifier | B | Vérification du 2026-11-30 |

### Formats, sous-titres, TV en direct

Ce qui se lit et s'affiche.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| ASS stylés incrustés | Servis en texte, styles perdus ; Jellyfin les incruste. | À faire | M | Banc portable |
| TV en direct HLS avancée | SAMPLE-AES, EXT-X-MEDIA, EXT-X-PART. | À faire | B | Design TV par tube |
| Sous-titres dans les archives, vieux décodeurs à fuzzer, formats écartés | Tracker, Audible, menus DVD, AC-4, AVS2/3, EVC, LC3. | À faire | B | ADR 0035, README codecs |

### Catalogue et recherche

Identification, personnes, sagas.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Personnes, rôles et sagas dans les apps TV et téléphone | L'API le donne depuis la 1.0 ; « on verra après ». | À faire | H | Revue V1 §2, §5 |
| Recherche plus riche | Sagas et genres dans les résultats, fragments de noms de personnes. | À faire | M | Session catalogue |
| Sagas : films absents | Proposer de les télécharger ou de les mettre en liste d'envies. | À faire | B | Session catalogue |
| Choix du dossier | Disques montés avec nom et taille au lieu de /srv, /mnt. | À faire | B | Session catalogue |
| Corrections de la gestion à revoir à l'écran | Cartes en attente au chargement des bibliothèques, raison dans le choix du dossier ; serveur neuf sans clé TMDB. | À vérifier | H | Session catalogue |

### Musique et YouTube Music

Le lecteur (ADR 0057) et le module (ADR 0049, 0051, 0059).

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| File du serveur sur le site et le téléphone (lot 2) | Seule la TV l'utilise ; le web garde sa file locale (lecture auto, aléatoire, répétition, « Pas ce titre »). | À faire | H | ADR 0057, plan-lecteur-musique.md |
| Lots 3 à 6 du lecteur | File visible et modifiable, commandes système, son sans blanc et ReplayGain, minuterie, paroles, mixes du jour. | À faire | M | ADR 0057 |
| YouTube Music : entretien | Corrections de yt-dlp reportées à la main ; sans veille, le module casse sans prévenir. | À faire | H | README YouTube Music |
| YouTube Music : idées | Un Mix lu tel quel dans la radio, synchro d'une playlist suivie, recherche YouTube dans la musique, repli sans Premium ; capacité réseau *.googlevideo.com ; mémoire de 490-620 Mo. | À faire | M | Session YouTube Music |
| Historique d'écoute effacé avec l'historique du compte | music_plays n'est pas effacé. | À faire | M | Session lecteur |
| À vérifier | 2 h d'écoute sur la TV, la radio sur une vraie bibliothèque, « Écouter sur… » entre appareils, les connexions bloquées de YouTube, un second compte lié. | À vérifier | H | Sessions lecteur et YouTube Music |

### Téléchargements et modules

Acquisition, système de modules, modules proposés.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Lecture synchronisée (décidée) | Regarder ensemble, chacun sur son appareil, chez soi ou entre serveurs liés ; caler navigateur et ExoPlayer à moins d'une seconde. Demande un ADR. | À faire | H | Session modules |
| « Prévenez-moi quand il arrive » (décidé) | Un titre absent se met en attente, notification push à son arrivée ; s'appuie sur Ma liste et l'ADR 0034. Petit effort. | À faire | M | Session modules |
| « Conseillé par un proche » (décidé) | Envoyer un titre à un autre compte avec un mot ; il apparaît en tête de son accueil. Petit effort. | À faire | M | Session modules |
| Sauvegarde des photos du téléphone (décidé) | L'app copie seule ses nouvelles photos dans l'espace privé (HEIC déjà lu). Effort moyen. | À faire | M | Session modules, ADR 0018, 0047 |
| Accessibilité (décidé) | Audiodescription, sous-titres pour sourds et malentendants, taille des sous-titres, en préférences du compte suivies par tous les appareils. Petit à moyen effort. | À faire | M | Session modules, identity/preferences.go |
| Recherche vocale sur la TV (décidé) | Le bouton micro de la télécommande, par la reconnaissance vocale d'Android TV. Petit effort. | À faire | M | Session modules |
| Sauvegarde chiffrée hors site (décidé) | Vers un disque, S3 ou le serveur d'un proche ; données des modules comprises. | À faire | H | Session modules, ADR 0024 |
| Accès distant des applis sans réglage de box (décidé) | Reprendre le rendez-vous et le perçage de l'ADR 0052 pour le téléphone et la TV. | À faire | H | Session modules |
| Migration depuis Plex (décidé) | Aujourd'hui source_not_supported ; et reprendre aussi comptes, playlists, collections, métadonnées verrouillées. | À faire | M | ADR 0031 |
| Webhooks et ntfy (décidé) | Discord, Telegram, Home Assistant. | À faire | B | ADR 0034 |
| Priorité à la lecture (décidé) | Ralentir téléchargements et tâches lourdes pendant une lecture à distance. | À faire | B | Session modules |
| Système de modules | Quota disque des modules, notification d'une version disponible, essai d'utilisabilité de l'éditeur, service de soumission à déployer, BitTorrent à publier. | À faire | M | ADR 0024, 0038, 0039 |
| Téléchargements | Image dès l'ajout, formulaire d'album pré-rempli ; le téléphone ne répond ni à « Film ou série ? » ni à « Quel album ? ». | À faire | M | Session téléchargements |
| À vérifier | Un RAR d'album via Mega-Debrid rangé dans Musique sur le Pixel ; la vraie image d'une œuvre sur les cartes ; BitTorrent contre de vrais pairs. | À vérifier | H | Session téléchargements |

### Liens entre serveurs

Partage et copie entre foyers (ADR 0050, 0052).

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Un vrai lien chez quelqu'un d'autre | Seuls le Pixel et le portable de la maison ont été reliés ; l'autre foyer était simulé par la 4G. | À vérifier | H | ADR 0050, 0052 |
| Chemin direct en HTTPS par adresse publique | Couvert par les tests seulement. | À vérifier | H | Session liens |
| Rendez-vous v2 de bout en bout | En place sur OVH et dans main, pas réessayé en vrai. | À vérifier | M | Session liens |
| Idées | TLS propre à chaque serveur, rotation de la clé, conversion chez celui qui reçoit, IPv6 par le rendez-vous, lien mort signalé, copier une seule saison. | À faire | M | Étude fédération §7 |

### Comptes et administration

Récupération, historique, espace privé, gestion.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Double facteur pour les administrateurs | TOTP, avec récupération par la commande sur la machine ; à essayer sur le téléphone. | À faire | M | Session récupération, ADR 0060 |
| Mot de passe oublié dans les apps | La TV et le téléphone renvoient au web ; lien aussi sur la vue du code rapide ; codes d'admin perdus au redémarrage. | À faire | M | ADR 0056 |
| Retirer de l'historique retire aussi de « Reprendre » | Décidé le 2026-12-01 : la reprise de l'œuvre est effacée avec son entrée d'historique. Changement serveur confié à la session historique. | À faire | M | Revue V1 3.2 |
| Quota de l'espace privé | Les fichiers posés à la main le dépassent sans refus. | À faire | B | Session historique |
| Administration | Événement à la suppression d'un échec, noms de pairs nettoyés, nom transmis sans redémarrage, purge configurable, codes d'erreur stables. | À faire | B | Session Admin V1 |
| À vérifier | reset-password sur un vrai paquet Debian et sous Docker ; video_kept avec un jeton admin ; suppression de fichiers privés sous Linux. | À vérifier | M | Sessions récupération, admin, historique |

### Applications TV et téléphone

Android TV, téléphone, et iOS.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| iOS | Étape 8 entière : application, AVPlayer, CI macOS, TestFlight, APNs. | À faire | H | docs/mobile/plan.md |
| « Jamais de pause » dans les apps | Lire le champ lowered et afficher « Définition réduite » ; essayer la jointure HLS dans Media3. | À faire | H | Session TV |
| La TV sur la lecture commune | Son PlaybackController fait le travail en double. | À faire | H | docs/mobile/architecture.md |
| Docteur de lecture et Accueil des proches dans les apps | Faits sur le web seulement. | À faire | M | ADR 0040 |
| Son isolé sur le téléphone, mémoire | Brancher le renderer isolé ; le processus prend 77 Mo contre 11 sur la TV. | À faire | M | Sessions TV et mobile |
| Idées | Chromecast, widgets, montres, Android Auto assumé, profils hors ligne au choix, décodage vidéo isolé. | À faire | B | docs/mobile/plan.md |
| À vérifier | Second facteur sur le téléphone, panneau des modules dans le lecteur, administration depuis le téléphone, démarrage à froid de la TV, mort du processus audio en plein film, QR code depuis la TV déconnectée. | À vérifier | M | Sessions TV et mobile |

### Interface web

Le site du serveur.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Musique sur la file du serveur | Voir Musique, lot 2. | À faire | H | Session web |
| Pages de gestion en anglais, lecteur d'écran | Jamais vérifiées avec un admin en anglais ni NVDA. | À vérifier | H | revue-v1.md |
| Une mise en page « ta collection » | Adaptée à une petite bibliothèque ; prévision de lecture mise en avant ; cadrage par focus_x et dominant_color. | À faire | M | DESIGN_PLAN.md §1 |
| « Ma bibliothèque » affiche 0 o | La cause est côté serveur. | À faire | M | revue-v1.md 3.4 |
| Gains de la zone 13 à confirmer sur le Pixel | Accueil 81 → 22 Ko, musique 1 813 → 74 composants. | À vérifier | B | Session web |

### Site protoflix.club

La vitrine et les espaces.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Publication sans recopie à la main | Générer les fichiers, empreintes et APK depuis stable/latest.json au build. | À faire | H | Session site |
| Un banc portable unique | Les lignes de Comparer viennent de bancs différents ; retirer le vieux banc Xeon. | À faire | H | Session site |
| Page « Mesures » lue depuis le README | Plutôt que des chiffres recopiés ; liens vers les captures. | À faire | M | Session site |
| Remesurer | Fidélité HDR du N100 (avant la correction des tons), taille et démarrage de la TV 0.2.15, Ryzen 7840HS et Intel 12e génération. | À mesurer | M | Session site |
| Dettes | Versions v010/next/now dans les données, titres de version absents de /changements/, tâche longue sur /comparer/. | À faire | B | Session site |
