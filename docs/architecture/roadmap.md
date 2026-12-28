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
| 4b — Téléchargements HTTP et bibliothèque privée | ADR 0017 et 0018 | Tests SSRF ; quota respecté ; isolation entre comptes | Téléchargements HTTP et Mega-Debrid faits ; bibliothèque privée faite côté serveur (ADR 0018) ; client BitTorrent publié au dépôt officiel le 2026-12-12 (ADR 0017) |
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
| Version 1.4.0 | Publiée le 2026-12-13 (construite depuis cacbc769, tag v1.4.0), avec l'application du téléphone 1.1.1 ; TV inchangée (1.1.0), FFmpeg de la 1.3.2. Priorité à la lecture, recherche de torrents refaite, Mega-Debrid ou BitTorrent au choix, collections rangées, place libre, corrections de lecture, de bibliothèque et de mise à jour. Modules : recherche 1.2.1, BitTorrent 1.2.0, Mega-Debrid 1.4.0. Essayée avant l'envoi : Debian 13 depuis la 1.3.2, Docker depuis la 1.0.0, coupures brutales, droits, application du téléphone dans un émulateur. Officielle sur le Pixel 6. Restent : une vraie collection, un torrent par BitTorrent sur le Pixel, la mise à jour signée en un clic. | Fait | H | CHANGELOG |
| Clé racine des modules hors ligne | Copier sur deux supports hors ligne et la retirer du PC. | Décision | H | Audit 5.4, dépôt officiel |
| Avocat : modules d'acquisition et textes juridiques | Avis sur le dépôt officiel (L335-2-1), YouTube Music, conditions des auteurs, confidentialité du site et des rapports d'erreur. Bloque l'ouverture aux auteurs et la mise en avant de YouTube Music. | Décision | H | ADR 0024, 0039, 0049, 0053 |
| API d'administration de Caddy ouverte sur OVH | 127.0.0.1:2019 : à fermer. La clé d'index est déjà hors de l'arbre servi (vérifié 2026-12-10). | Décision | H | Audit 9.2 |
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
| Kit de banc à téléverser | Tranché le 2026-12-10 : oui, quand nos méthodes de banc seront sûres. protoflix-banc.tar.gz (321 Mo) attend ce moment. | À faire | B | Site |
| Hébergement OVH | Compte de déploiement propre à ProtoFlix, redémarrage en attente, vieux paquet 0.0.0-essai à purger, bande passante de l'image. | Décision | M | Audit 9.2, 9.3 |
| Réglages de sécurité par défaut | Refuser les mots de passe en HTTP simple venus de l'extérieur ; vérification des mises à jour par défaut ; mises à jour des modules en pause sans Landlock ; copies hors ligne retirées quand on perd les droits. | Décision | M | Audit 10.3 et suivants |
| Rapports d'erreur | Tranché le 2026-12-10 : l'envoi reste coupé par défaut, la conservation reste de 90 jours. | Fait | — | ADR 0053 |
| Récupération de compte | Un admin peut-il créer un code pour un autre admin ? La commande doit-elle accepter tout compte ? | Décision | B | ADR 0056 |
| Nom du serveur | Sans nom donné, /server/info dit « ProtoFlix » mais les liens disent « ProtoFlix (machine) » : unifier ? | Décision | B | Session Admin V1 |
| Anciennes APK sur le serveur de fichiers | Tranché et fait le 2026-12-10 : TV 0.2.9 et 0.2.12, téléphone 0.3.0, 0.3.1 et 0.3.4 retirés du serveur de fichiers, gardés hors ligne. | Fait | — | Site |
| Délais choisis sans confirmation | Tranché le 2026-12-10 : 10 min avant d'oublier un téléchargement échoué, et la question de l'album dans une bibliothèque de musique choisie à la main, restent tels quels. | Fait | — | Session téléchargements |

### Sécurité

Les points ouverts de l'audit V1 (docs/security/audit-v1.md), par gravité.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Épingler l'identité du serveur sur le téléphone et la TV | Qui tient une adresse HTTP reçoit le jeton de session. Empreinte de clé dans mDNS et /server/info, épinglée au premier contact. | Fait (2026-12-01) : serveur, TV et téléphone, essayés en vrai. Reste à publier les apps, et à essayer un changement de réseau et le vérificateur Kotlin pur sur un appareil. | H | Audit 6.6 |
| Identifiants IPTV en clair | En base et dans les arguments de FFmpeg, lisibles par tout compte local : les sceller et les passer autrement. | Fait (2026-12-01) : scellés (migration 00061), FFmpeg lit par un tube. | H | Audit 7.1 |
| Manifeste des mises à jour sans expiration signée | Un hôte compromis peut rejouer ou figer une version. | Fait (2026-12-01) : `expires` signé pour 30 jours, renouvelé chaque semaine par une tâche planifiée du PC, et pfclub écrit aux propriétaires 7 jours avant l'expiration (2026-12-10). | H | Audit 8.1 |
| Sauvegardes d'avant migration jamais purgées | Les données d'un compte supprimé y survivent ; garder les 3 dernières. | Fait (2026-12-10) : 3 dernières copies d'avant migration et d'avant restauration gardées ; la suppression d'un compte dit que les sauvegardes gardent ses données. | H | Audit 7.1 |
| Déni de service à la connexion | Ni plafond de connexions, ni file Argon2 bornée ; avec un test d'inventaire de toutes les routes et de leur niveau d'accès. | Fait (2026-12-01) : 4 096 connexions, 256 par adresse ; file Argon2 bornée ; `TestRouteInventory`. | H | Audit 2.9, 1.16 |
| Protocole des liens v2 | Preuve d'invitation au lieu du secret, jetons tournants, réponses signées ; à faire avec l'épinglage. | Fait par la session « Liens entre serveurs » (bd53cae1, 2026-12-10) : preuve d'invitation, jetons tournants, HTTPS propre épinglé. Relecture du 2026-12-10 : graine des jetons, épinglage HTTPS et connexions réutilisées corrigés (be25ad39) ; restent 3 points bas (anciens liens sans graine, empreinte en clair, invitation consommée par un intermédiaire) ; flux 2xx non signés, même erreur maison/injoignable, nonce « seen » et validation QUIC toujours ouverts (audit 6.1, 6.2). | M | Audit 6.1, 6.2 |
| Chaîne de publication | .deb et SHA256SUMS signés, compose épinglé, vérification Gradle, images @sha256, signataire des APK vérifié. Le plancher de version après révocation est fait (2026-12-01). | Fait en partie (2026-12-10) : SHA256SUMS signé à chaque publication (`release-key.pem` dans le dépôt), signataire des APK vérifié par `build.sh`, actions CI par commit, somme du wrapper Gradle, images de base par empreinte relevée à chaque publication. Compose reste sur `:latest` (sinon la mise à jour automatique est défaite). Retour arrière par dpkg après une coupure (journal, ancien .deb gardé, essayé sur un banc) et relève des empreintes vérifiée contre Docker Hub (2026-12-10). Restent : `verification-metadata.xml` (avec les apps), sommes de yt-dlp et étiquette du torrent (sessions modules). | M | Audit 8.1, 8.3, 8.4, 5.4 |
| Confinement | Un cgroup par module (taille des fichiers déjà bornée) ; unité de mise à jour root confinée ; UID et read_only de l'image Docker ; passerelle Docker comptée « maison ». | Fait en partie (2026-12-10) : unité de mise à jour confinée (essayée sur un banc), image en `read_only` avec /tmp en tmpfs (parcours complet essayé), vrai contrôle de santé, passerelle du conteneur comptée extérieure. Mise à jour des modules en un clic sans Landlock (2026-12-10). L'agent sait donner le dossier au compte de l'image (essayé) : l'UID système passe dans la version d'après la prochaine. Reste : cgroup ou surveillance du disque par module (avec la session modules). | M | Audit 5.2, 10.1-10.3 |
| Clé des secrets | Rotation et perte de la clé. | Fait (2026-12-10) : une clé perdue arrête le serveur ; `protoflix secrets rotate` rescelle tout, reprend une rotation coupée. | M | Audit 7.2 |
| Export des données d'un compte | Pour le droit d'accès. | Fait côté serveur (2026-12-10) : archive ZIP de la base et des fichiers privés, en tâche de fond, gardée 7 jours, avec le mot de passe. Dans le web depuis 5219299b (Mon compte, « Vos données ») ; pas dans les apps. | M | Audit 7.6 |
| Corrections mineures | CSP img-src https, droits des copies hors ligne, courses et tubes mineurs (3.3 à 3.5), TOTP sans mot de passe, sauvegarde de pfclub et du relais. Le renouvellement hors plafond (11.1) et les tubes 3.2/11.2 sont faits (2026-12-01). | Fait (2026-12-10) : CSP img-src resserrée, conversions hors ligne à tour de rôle, 3.3 à 3.5, mot de passe pour activer la TOTP et rapports qui ne rouvrent une ligne qu'après un jour, en ligne sur pfclub. Sauvegarde quotidienne de pfclub et du relais, copie hors de l'hôte sur zetta (2026-12-10). | B | Audit 8.5, 11.x, 3.x, 9.1, 9.2 |
| Audit à chaque version majeure | Avec fuzzing des nouveaux lecteurs de formats (le banc decoders.sh existe). | Fait (2026-12-10) : règle dans `docs/security/audit-majeur.md`, `server/scripts/fuzz.sh` lance toutes les cibles Go. Lecteurs à couvrir avant la 2.0.0 listés. | M | Session audit |
| Faits depuis, encore notés « à faire » ailleurs | DevicePolicy du service média sur le Pixel, unité d'index durcie sur OVH, veille de FFmpeg active, décodeurs anciens gardés et fuzzés, relais et pfmeet redéployés. | Fait | — | Session audit |

### Serveur et architecture

Le cœur, la base, l'exploitation.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Suite de tests rouge sur main | internal/archtest échoue : internal/welcome importe database/sql hors d'un sqlstore (depuis c7b114bf). Dérive sqlc et 9 avertissements staticcheck. | Fait, vérifié le 2026-12-21 | H | Sessions Admin et historique |
| Performances (zone 13) | Grille à ~640 ms pour 50 000 titres (cache), musique (count, LIKE, N+1), index des personnes, import d'un serveur lié relu à chaque démarrage, plus de 32 766 variables SQLite sur 200 longues séries. | À faire | H | Audit 13.1 |
| Recherche texte sur /items | Le web lit tout un type par pages de 200 pour chercher un titre ; un paramètre q côté serveur. | À faire | H | Session web |
| Une purge commune des tables | Sessions, audit, événements, fichiers supprimés ne sont jamais élagués. | À faire | M | Audit 1.3, 13.1 |
| Workers distants | Coordinateur et machines de calcul séparées, puis conversion à distance. | À faire | M | ADR 0020, 0006 |
| Journaux | Fait le 2026-12-11. Fichiers dans `DATA_DIR/logs` (10 Mio ou 24 h par fichier, 14 jours et 200 Mio au plus). Paquet de diagnostic à copier ou télécharger depuis Erreurs récentes, réduit comme un rapport d'erreur. Notification aux administrateurs quand une erreur revient 10 fois en une heure, sans compter les requêtes abandonnées par le client. Source maps du web hors de ce qui est servi, gardées dans une archive non publiée, et lues par `web/scripts/unmap.mjs`. | Fait | B | ADR 0053 |
| Stockage S3, dépôt APT, If-Match/ETag | Pour la bibliothèque privée, les mises à jour Debian, l'administration. | À faire | B | ADR 0018, 0027, conventions API |
| Mise à jour réinstallée après un retour en arrière | Corrigé (e095ed7e), livré avec la 1.0.1. | Fait | — | Essai réel 2026-12-01 |
| Vérifier les unités systemd du paquet sur un banc | Fait le 2026-12-11 (Zetta, portable). Une bibliothèque en lecture seule le dit (`library_read_only`), et le guide dit comment l'ouvrir. MemoryDenyWriteExecute ne gêne ni VAAPI ni CUDA. L'unité ouvre enfin les cartes Nvidia des pilotes récents (`char-nvidia`). | Fait | M | Audit 10.1 |
| Réconciliation et inotify sur disque mécanique | Mesuré le 2026-12-11 (Zetta, 6 502 fichiers). Réconciliation : 1,4 s à froid, un réveil par jour. Un fichier ajouté : 1,1 s à froid. Il n'y a pas besoin d'analyser seulement les dossiers changés. L'aide SMART ne réveille plus le disque et ne donne plus de fausses alertes d'E/S. | Fait | B | Audit 3.8 |

### Transcodeur : capacité

Combien de spectateurs, et que faire du suivant.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Servir le spectateur de trop | Décidé par le propriétaire : pas de définition plus basse. La carte pleine, le processeur prend le spectateur seulement là où le banc l'a vu tenir à côté d'elle ; sinon, 503 `resources_exhausted`, que le web, la TV et le téléphone montrent comme « Le serveur est plein » / « The server is full », sans référence d'erreur. Sur le N100 en équilibré, avec 12 spectateurs : 6 servis, les 6 suivants refusés proprement. | Décidé | — | 9321231e, c8173205, README « N100 : le spectateur de trop » |
| Admettre les débordements selon la vitesse du processeur | En mode une seule carte, l'hybride est borné par le banc (hybridCap : RTX 0, Vega 1). Le processeur seul ne prend une conversion que si le banc l'a mesuré : pas plus qu'il n'en tient, et sa vitesse, partagée avec les conversions de la carte (0,25 chacune) et les hybrides (1 chacun), doit garder 1,1×. Sans banc : refus. Sur le portable, une seule carte avec 12 spectateurs : 8 servis sur la RTX sans attente, les 4 suivants refusés proprement. Avant, 3 de plus passaient et calaient à 0,87-1,07×. | Fait | — | 9321231e, README « Le portable : une seule carte pleine » |
| Mode plusieurs cartes : rendre la place | Branche `claude/affectionate-almeida-8c1e71`, pas fusionnée : réserve commune aux cartes, reprise sur une autre carte à image égale, mesurée à 12, 16 et 20 lectures sur le portable (16 sans attente notable, 20 avec jusqu’à 55 s). Reste : réessayer une reprise qui échoue, un passage de carte vérifié sur la TV et dans Chrome. | Fait | — | Session plusieurs cartes, ADR 0061 |
| Mode plusieurs cartes (RTX + iGPU) : fusion | Fusionné dans main (6c312e8f, ADR 0061), tests passés ; pas encore publié. | Fait | — | Session plusieurs cartes |
| Plusieurs cartes : réserve de l'iGPU | Vérifié sur la vraie TV le 2026-12-10 : iGPU plein, Odyssée HDR10 en 1080p part sur la RTX, HDR gardé. En qualité Originale, la TV lit le fichier directement, sans conversion. Reste : la raison notée, `best_chain_full`, à deux images égales (`engine/ffmpeg/README.md`). | Fait | — | Session plusieurs cartes |
| Plusieurs cartes : la suite | Fait ici : les apps TV et téléphone demandent la prévision à l'ouverture d'une fiche (`plan-preview`), et le serveur réveille la carte qu'il a choisie, elle seule (`WakeChain`). La capacité de chaque chaîne est mesurée au démarrage par le banc rapide (coût par film, hybrides bornés, verdict par chaîne, c29365b1). La page des lectures dit quelle carte fait chaque conversion, en direct (2cc3b8bd). **Sans le matériel pour l'essayer** : plusieurs cartes Nvidia (aujourd'hui seule CUDA 0), une carte AMD dédiée, iGPU Intel + Nvidia. Il faudrait une machine de chaque. | Fait (matériel manquant pour le reste) | — | Session plusieurs cartes |
| Idée : un pool d'encodage par morceaux | Mesuré le 2026-12-10 (`engine/ffmpeg/README.md`). Démarrer un morceau ne coûte aucun débit mesurable ; une reprise met 0,5 s sur la RTX éveillée (2,2 s endormie). Les raccords sont exacts (b610fe39). Dans les 2 s après un raccord, l'image perd 0,2 dB de SSIM en moyenne (jusqu'à 1,2 dB sur la pire image), puis rien. **Décision : non pour l'instant.** Aucun débit en plus : le N100 plafonne à 6 sur 12 même en rendant la place. Le partage utile est déjà fait chaque chaîne selon le banc (RTX +4, Vega aucun). Un raccord par minute dégrade un peu l'image et ajoute un risque chez les lecteurs. On y reviendra si une machine à plusieurs cartes laisse attendre des spectateurs alors que ses cartes auraient le débit. | Écarté | — | Session plusieurs cartes |
| Banc complet : portable et TV, puis Jellyfin | Demandé par le propriétaire (2026-12-06), quand le mode plusieurs cartes sera fini. Le serveur tourne sur le portable, et on regarde en même temps sur la TV. Mesures : délai jusqu'à la première image du vrai film, raccords, images figées, décalage son-image. Puis le même banc avec Jellyfin, pour comparer. Il faut d'abord régler les sauts de son et les images figées aux raccords sur la TV. Fait le 2026-12-10, chiffres dans engine/ffmpeg/README.md (« Banc complet ») : démarrages, 10 minutes de raccords sans saut ni image figée, et le même banc avec Jellyfin 12.4. Restent le décalage son-image, à filmer (flash et bip), et la cause trouvée en route : la TV ne montre pas le HEVC de la carte AMD. Pour celle-ci, l'appareil apprend ce qu'il refuse (ADR 0065). | Fait (sauf son-image) | M | Session plusieurs cartes |
| Limite qui suit la température | Sans capteur : une conversion qui travaille mesurée sous le temps réel pendant 20 s ferme sa chaîne aux nouveaux spectateurs, jusqu'à ce qu'elle reprenne sa vitesse. Sur le N100, Heart à 8 avec et sans cette règle donne le même résultat (8 servis, 68-73 °C) : elle ne s'est jamais déclenchée. À revoir par temps chaud. | Fait, pas vu agir | B | f0670e89, README « N100 : … la limite qui suit la vitesse » |
| Coût par film sur les autres cartes | Mesuré par le banc rapide sur le N100 et sur le portable (RTX, Vega, processeur). La tour (GTX 1080) n'est pas mesurée. | Fait | — | 2e252850, README « Le coût de chaque film » et « Le portable : le banc par film » |
| Démarrages parallèles d'un même compte | Le verrou du compte couvrait tout le démarrage, FFmpeg compris. Il ne couvre plus que la lecture du plafond et la session gardée. Sur le N100, le second appareil démarrait en 1,00-1,05 s, contre 0,40 s pour le premier ; maintenant, les deux démarrent en 0,59-0,66 s. | Fait | — | aea6817b, README « N100 : … deux appareils d'un compte » |
| Hybride sur RTX 4 Go et plafond par film du N100 | Vérifiés avec de vrais spectateurs : 7 sur la RTX au lieu de 5 ; 7/5/8 sur le N100. | Fait | — | Bancs du 2026-12-01 |

### Transcodeur : vitesse et qualité

À qualité égale ou meilleure, jamais en la baissant.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Chrominance bien placée dans nos tons (chroma=1) | Par défaut en CUDA et en Vulkan (754960f4) : +11 dB en luma sur les bords colorés, +2 % de coût. Reste la construction officielle. | Fait | — | Étude FFmpeg |
| Bandes dans les dégradés | x264 efface le tramage ; l'AQ les réduit (Interstellar 3,4 → 2,0 CAMBI). Mesure à débit égal en cours. | À mesurer | H | Étude FFmpeg |
| NVENC récent avec repli | En-têtes 12.2 ou 13 pour av1_nvenc, UHQ et filtre temporel sur RTX 40 et après, repli pour les vieux pilotes. | À faire | H | Étude FFmpeg |
| FFmpeg qui dure d'un saut à l'autre | Fait autrement le 2026-12-11 (09bee0e9) : sur Nvidia, un FFmpeg de réserve (patch 0102) garde la carte ouverte dès la page d'un titre ; chaque saut démarre 110 à 175 ms plus tôt, premier segment identique au bit près. L'étendre à Vulkan (AMD, Intel) est la suite. | Fait | M | Étude FFmpeg |
| Sortie HEVC Main 10 SDR | Prête sur Nvidia côté FFmpeg (f68ee7d7) : quatre fois moins de bandes (CAMBI 1,24 contre 5,20), +3,3 dB de luma, 5 % de débit en moins, VMAF −0,37. Le serveur la choisit pour les clients qui lisent le HEVC Main 10 (Android TV, téléphone, Safari, Chrome avec décodage matériel) et l'essaie au démarrage, sur Nvidia (65946a18) puis par Vulkan sur AMD et Intel (551ef71e). Restent QSV, et AV1 : il manque une machine. | Fait (sauf QSV, AV1) | H | Étude FFmpeg |
| Mémoire NVDEC et Vulkan au plus juste | Dimensionnée au film : plus de spectateurs par carte. NVDEC fait dans la 1.1.0 (0093 à 0097). Vulkan fait le 2026-12-11 (patch 0105, fusion 12696368) : DPB à la taille du flux, −25 à −38 % de mémoire sur la Vega, images identiques au bit près sur des films entiers. | Fait | M | Étude FFmpeg |
| Aperçus et copies hors ligne comme la lecture | Fait le 2026-12-11 (fusion d9fa85c8) : aperçus par nos tons, HLG et DV5 compris, 2 fois plus vite et 4 fois moins de processeur sur Zetta ; copie hors ligne par nos tons et le x264 de la lecture, 2,2 à 3,7 fois plus rapide en HDR. Tranché : les aperçus déjà faits restent (previewVersion v1) ; le plafond de la copie reste égal au débit, et une copie telle quelle n'est plus acceptée qu'au plus à ce débit (9639f1bb) : le poids annoncé est un plafond. | Fait | M | Étude FFmpeg |
| Courbe de tons | En table, puis BT.2390 ou spline face à Hable (tons moyens trop sombres) ; et la gamme : désaturer fait pire qu'écrêter sur la seule scène mesurée. | À mesurer | M | Étude FFmpeg |
| Lot 1 de l'étude FFmpeg | Paquets de paramètres gardés (0015), IDCT HEVC −2 % sans AVX (0045), AAC à 48 kHz au plus, un ffprobe de moins, sous-titres texte en une lecture, mesure CUDA corrigée (D13). Construction officielle et vérifications au bit près sur le Pixel encore à faire. | À vérifier | M | Commits 0e00b780, 2966a71d |
| Incruster les PGS sur la carte | Nos 30 s arrivent 2,2 à 3,8 fois après Jellyfin (Heart sur RTX : 5,31 contre 1,38 s). | À faire | H | Banc portable |
| « Jamais de pause » : bascule moins chère | Branché dans le serveur (97b77b62) pour la chaîne processeur sans tons : à égalité avec la relance sur le portable (Heart : bascule 11,6 contre 13,5 s). En HDR vers SDR, pire (zscale et les tons gardent la taille prévue) : la relance reste. Fait le 2026-12-11 (fusion 4626c4d2) : le patch 0103 refait toute la chaîne de filtres à la nouvelle taille, HDR vers SDR compris. Sur le N100, bascule 3,5-6,3 s au lieu de 6,4-8,5 et attentes 2,9-3,1 s au lieu de 4,3-5,4 (Forrest HDR10) ; Heart attend encore près de 18 s sur 2 min. Restent le portable, hls.js, ExoPlayer, Safari et un film entier. | À vérifier | M | README « Jamais de pause » dans la conversion » |
| RTX : Interstellar, Forrest, Dolby Vision 5 | Expliqué le 2026-12-11 : l'écart venait de NVENC en p4, pas de notre chaîne ; en p1 nous allons aussi vite que Jellyfin, à image égale ou meilleure au même débit. NVENC passe en p1 pour le HEVC SDR 8 bits (714d38b8). Ce HEVC part déjà vers les clients qui le déclarent (TV, téléphone, Safari, Chrome avec décodage matériel), avec repli en H.264 ; au débit plein (choix du propriétaire, 2026-12-12 : un quart de moins perdait jusqu'à 0,5 point VMAF). Reste une lecture de bout en bout sur la RTX (Chrome et TV). | Fait | M | Bancs portable |
| TV en direct en MPEG-TS | Inversé sur le N100 le 2026-12-10 : premier segment à 2,56 s chez nous contre 3,3 s chez Jellyfin (HLS : 0,16 s chez nous). | Fait | M | Banc portable |
| Heart sur le processeur | x264 plus léger, à image égale ou meilleure en moyenne : publié dans la 1.3.2 (6fc5e437). Retard sur Jellyfin : 25 → 8 % sur le portable, 32 → 12 % sur le N100, en rejouant les commandes FFmpeg ; les 15 à 19 % d'avant venaient des serveurs entiers. Reste : comparer les serveurs entiers, essayer un dessin animé. Piste : x264 en PGO et LTO, environ 4 % de l'encodage. | À vérifier | M | README FFmpeg, « Heart sur le processeur » |
| AAC face à libfdk | Deux gains publiés dans la 1.3.1, au bit près (a4f2e429, 019b6aca). Troisième gain publié dans la 1.3.2 (d1ecd6a5) : 37 à 42 % de processeur en moins sur le N100, soit 0,57 à 0,63× le processeur de fdk, en 5.1 comme en stéréo. Noté par ViSQOL : égal à la 1.3.1 à 0,005 près, devant fdk de 0,030 à 0,035 en moyenne. Reste la vitesse sur ARM. | À vérifier | B | README AAC |
| Petits gains | Fait et mesuré le 2026-12-12, dans main, pour la version qui suivra la 1.4.0. Retenus : forces de bord du HEVC (0112), 2,0 à 3,6 % de processeur en moins au décodage sur le N100 pour trois films, 0,4 % pour l'Odyssée, image identique ; réduction 4K vers 720p et 540p sans zimg (0113), 18 % plus rapide sur le N100, soit 1,3 à 1,7 % calculés, pas mesurés, sur la conversion entière. Écartés, trop petits : filtre de bord 10 bits AVX2, NV12 pour x264, fusions, NEON, x264 avec un profil d'usage (1,5 à 2 %). Restent : la chaîne complète mesurée avec les deux, et la vitesse sur ARM au repos. | À vérifier | B | README, 2026-12-12 |
| Vectoriseur de GCC 12 sur PC | Mesuré sur amd64 : aucun gain, non retenu (ceae5f28). | Fait | — | Étude FFmpeg |
| Vieilles machines | 4K HEVC sur un processeur sans décodage matériel. Carte Nvidia qui ne décode pas la source : tons sur la carte (fait, +5 à 7 % et 30 % de processeur en moins sur la RTX 3050). x264 OpenCL, `lowres`, filtres ou images sautés : écartés. Restent l'essai sur une vraie Kepler ou Maxwell, et le choix de 720p dès le départ quand la carte n'encode que (au propriétaire). | En partie (2026-12-12) | B | README « Vieilles machines » |

### Transcodeur : ce qui reste à mesurer

Ce qu'aucun banc n'a encore couvert.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Consommation à la prise | Les compteurs de la puce donnent l'égalité avec Jellyfin sur le N100. La machine entière demande un wattmètre branché sur sa prise : ça ne se mesure pas à distance (le collègue ou le propriétaire, sur place). | À mesurer, sur place | M | Banc N100 |
| Un film entier, carte pleine | Trois films 4K entiers à la fois sur la RTX 3050, avec la 1.3.1 (2026-12-12) : aucune attente après le départ, aucune image perdue, 51 °C au plus, 23 Go de segments. Restent : la carte vraiment pleine, un vrai lecteur avec des sauts, un disque qui se remplit. | À mesurer | M | README, trois films entiers |
| ProtoFlix 1.3.2 face à Jellyfin 12.4 sur le N100 | Mesuré le 2026-12-12, QSV chez Jellyfin. Devant : premier segment 3,3 à 6,4 fois plus tôt, sauts 4 à 11 fois plus courts à 50 et 70 %, deux à quatre fois moins de mémoire. À égalité : le nombre de conversions à la fois. | Fait | — | README, 2026-12-12 |
| Combien de spectateurs tient Jellyfin | Sur le N100, mêmes arrivées et même client (10 s chargées avant la lecture, 8 min chacun) : Jellyfin en sert 4 sans arrêt et laisse hoqueter les 4 suivants (11 à 25 s d'arrêt) ; ProtoFlix en sert 6 sans un arrêt et refuse net les suivants (503), avec un tiers de la mémoire. Au plafond des commandes rejouées : égalité (8 Heart, 5 Interstellar, 7 Forrest), le moteur vidéo limitant les deux. | Fait (2026-12-10 et 11) | — | README « N100 : combien de spectateurs, Jellyfin face à ProtoFlix » et « ProtoFlix avec le même client » |
| « Jamais de pause » sur un film entier | Mesuré sur 2 min seulement. | À mesurer | M | Banc portable |
| Autres usages sur le N100 | Face à Jellyfin, par les vrais serveurs, puis revérifié avec la 1.2.0 publiée. AV1 : premier segment 3,5 fois plus tôt. Dolby Vision 5 4K60 : 1,95× contre 2,67× (Jellyfin saute le RPU), mais premier segment 3,4 fois plus tôt et image bien plus proche de la référence. PGS : 10 spectateurs contre 9 (Les Parfaits), 7 contre 6 (Heart). ASS stylé : 8 contre 7, et un défaut des polices `font/ttf` trouvé et corrigé. TV en direct : premier segment devant, trois fois moins de processeur. HEVC 10 bits : 6 spectateurs contre 7 en H.264, désormais comptés au plus juste. | Fait (2026-12-10 et 11) | — | README « Autres usages sur le N100 », « N100, soir », « N100, matin » ; ee2b6147, d354b3e9 |
| Consommation du portable, tenue sur 20 min | Prévues, interrompues pour libérer la machine. | À mesurer | B | Banc portable |
| Le .deb sur Debian 12 et sur ARM vierges | Installé sur Debian 13 vierge ; ARM seulement à la main sur le Pixel. | À vérifier | M | Guide d'installation |
| L'interrupteur hybride avec une vraie carte | Vu par l'API ; jamais affiché sur une machine avec carte. | À vérifier | B | Vérification du 2026-11-30 |

### Formats, sous-titres, TV en direct

Ce qui se lit et s'affiche.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| ASS stylés incrustés | Servis en texte, styles perdus ; Jellyfin les incruste. | À faire | M | Banc portable |
| TV en direct HLS avancée | SAMPLE-AES, EXT-X-MEDIA, EXT-X-PART. | À faire | B | Design TV par tube |
| Sous-titres dans les archives, vieux décodeurs à fuzzer, formats écartés | Sous-titres texte des archives ZIP et RAR, des torrents et des dossiers déposés importés à côté de leur vidéo (2026-12-10). Tracker, Audible, menus DVD, AVS2/3, EVC, LC3 : non ; AC-4 : quand FFmpeg aura un décodeur. | Fait (archives) | B | ADR 0035, README codecs |

### Catalogue et recherche

Identification, personnes, sagas.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Personnes, rôles et sagas dans les apps TV et téléphone | L'API le donne depuis la 1.0 ; « on verra après ». | À faire | H | Revue V1 §2, §5 |
| Recherche plus riche | Sagas et genres dans les résultats, fragments de noms de personnes. | À faire | M | Session catalogue |
| Sagas : films absents | Proposer de les télécharger ou de les mettre en liste d'envies. | À faire | B | Session catalogue |
| Choix du dossier | Disques montés avec nom et taille au lieu de /srv, /mnt. | À faire | B | Session catalogue |
| Corrections de la gestion à revoir à l'écran | Cartes en attente au chargement des bibliothèques, raison dans le choix du dossier ; serveur neuf sans clé TMDB (réglé par l'ADR 0074 dès que le propriétaire aura créé la clé du projet). | À vérifier | H | Session catalogue |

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
| « Conseillé par un proche » (décidé) | Envoyer un titre à un autre compte avec un mot ; il apparaît en tête de son accueil. Petit effort. | Fait le 2026-12-21 sur le serveur et le site ; reste la TV et le téléphone | M | Session modules |
| Sauvegarde des photos du téléphone (décidé) | L'app copie seule ses nouvelles photos dans l'espace privé (HEIC déjà lu). Effort moyen. | Fait le 2026-12-21 (Android) ; reste un essai sur un vrai téléphone | M | Session modules, ADR 0018, 0047 |
| Accessibilité (décidé) | Audiodescription, sous-titres pour sourds et malentendants, taille des sous-titres, en préférences du compte suivies par tous les appareils. Petit à moyen effort. | À faire | M | Session modules, identity/preferences.go |
| Recherche vocale sur la TV (décidé) | Écrite le 2026-12-12 (branche claude/tv-voix, rien de commité) : le bouton micro, par la reconnaissance vocale d'Android TV. Reste l'essai sur la TV de référence, dont la télécommande n'a peut-être pas de micro. | À vérifier | M | Session apps |
| Sauvegarde chiffrée hors site (décidé) | Vers un disque, S3 ou le serveur d'un proche ; données des modules comprises. | Fait le 2026-12-21 vers un dossier ou un S3 (ADR 0070) ; reste le serveur d'un proche et un essai sur un vrai S3 | H | Session modules, ADR 0024 |
| Accès distant des applis sans réglage de box (décidé) | Reprendre le rendez-vous et le perçage de l'ADR 0052 pour le téléphone et la TV. Fait : jeton tiré du secret d'appareil, QUIC percé vers la clé épinglée, HTTP dans chaque flux, transport dans `core` (ADR 0067). Pas de relais pour l'instant (décision du propriétaire, 2026-12-11). Essai en 4G fait le 2026-12-11 : voie ouverte en 1,5 à 1,8 s par IPv6, 38 à 47 Mbit/s, film et musique lus. TV essayée le même soir : voie en 1,4 s, film lu en continu. IPv4 seule : voie en 1,7 à 1,9 s à travers le CGNAT et la box. | Fait | H | ADR 0067 |
| Migration depuis Plex (décidé) | Fait le 2026-12-11 : Plex par l'API locale (vus et positions du propriétaire et, sur accord, des amis par plex.tv ; vus datés des utilisateurs gérés), métadonnées verrouillées pour Jellyfin, Emby et Plex. Restent : essai sur un vrai Plex (N100), positions des utilisateurs gérés Plex (base SQLite), playlists vidéo et collections (changement de modèle), création des comptes. | En cours | M | ADR 0031 |
| Webhooks et ntfy (décidé) | Discord, Telegram, Home Assistant. | Fait le 2026-12-21 | B | ADR 0034 |
| Priorité à la lecture (décidé) | Fusionnée le 2026-12-12 (a9ec49cd, ADR 0068) : téléchargements, envois et tâches lourdes laissent la place à qui regarde. Ligne imitée de 40 Mbit/s, au calme : 15 coupures par essai sans la règle, aucune avec. Reste l'essai avec un vrai lecteur, une vraie ligne et un torrent. | À vérifier | M | ADR 0068 |
| Système de modules | Quotas, version disponible montrée, éditeur essayé par un agent neuf et corrigé, BitTorrent et le moteur des modules décrits publiés le 2026-12-12, puis BitTorrent 1.1.0 le même jour (séquence 2, code de 2a6a3eb4 : débit réglable en cours de téléchargement). Le service de soumission attend la 2.0 ; la suite de l'éditeur est dans `docs/design/plan-editeur-ergonomie.md`. | Fait | M | ADR 0024, 0038, 0039 |
| Téléchargements | Image dès l'ajout, formulaire d'album pré-rempli ; le téléphone ne répond ni à « Film ou série ? » ni à « Quel album ? ». | À faire | M | Session téléchargements |
| À vérifier | Un RAR d'album via Mega-Debrid rangé dans Musique sur le Pixel  ; les formulaires de réponse sur un vrai téléphone. | À vérifier | H | Session téléchargements |
| Mega-Debrid : vrai état et quotas des hébergeurs | Mega-Debrid annonce tous ses hébergeurs disponibles ; un lien Turbobit a été refusé le 2026-12-12 sans serveur libre. Un état fondé sur les vrais refus et réussites, et le quota de chaque hébergeur (Turbobit 80 Go par jour). | À faire | H | Session Mega-Debrid |

### Liens entre serveurs

Partage et copie entre foyers (ADR 0050, 0052).

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Un vrai lien chez quelqu'un d'autre | Maison (Free) et N100 du collègue (Orange), serveurs d'essai (docs/design/federation/README.md, §12). | Fait (2026-12-10) : lien en HTTPS direct, lecture et copie dans les deux sens, rendez-vous en IPv6 puis en IPv4, invitation par le seul rendez-vous ; deux défauts du perçage trouvés et corrigés. | H | ADR 0050, 0052 |
| Chemin direct en HTTPS par adresse publique | HTTPS propre au serveur, épinglé, sans domaine (ADR 0050, liens v2). | Fait (2026-12-10) : essayé en vrai, depuis OVH en IPv6, et entre le portable et Zetta (lien en 1,99 s, lecture). | H | Session liens |
| Rendez-vous v2 de bout en bout | Jetons tournants, IPv6 (ADR 0052, liens v2). | Fait (2026-12-10) : pfmeet mis à jour, AAAA ajouté ; chemin percé entre deux box (Free et Orange), en IPv6 et en IPv4 ; chemin mort vu en 20 s. | M | Session liens |
| Idées | TLS propre à chaque serveur, IPv6 par le rendez-vous, lien mort signalé, copie d'une seule saison : faits (2026-12-10). Décidé le 2026-12-10 : rotation de la clé maintenant, conversion chez celui qui reçoit plus tard. Rotation (ADR 0066) : serveur, liens et relais faits ; TV et téléphone à faire, relais à redéployer. | En cours : rotation de la clé | M | Étude fédération §7 |

### Comptes et administration

Récupération, historique, espace privé, gestion.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Double facteur pour les administrateurs | TOTP, avec récupération par la commande sur la machine ; à essayer sur le téléphone. | À faire | M | Session récupération, ADR 0060 |
| Mot de passe oublié dans les apps | La TV et le téléphone renvoient au web ; lien aussi sur la vue du code rapide ; codes d'admin perdus au redémarrage. | À faire | M | ADR 0056 |
| Retirer de l'historique retire aussi de « Reprendre » | Décidé le 2026-12-01 : la reprise de l'œuvre est effacée avec son entrée d'historique. Vérifié le 2026-12-22 : déjà fait dans le serveur (`RemoveFromHistory`), avec ses essais. | Fait | M | Revue V1 3.2 |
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
| « Ma bibliothèque » affiche 0 o | Le compte ne regardait que le dossier actuel des espaces privés, alors que la bibliothèque pointait encore vers l'ancien quand les données avaient changé de place. Corrigé le 2026-12-22, d'après la lecture du code : le cas n'a pas pu être reproduit sur le Pixel, dont l'espace privé est vide. | Fait | M | revue-v1.md 3.4 |
| Un titre voulu qui arrive se fait savoir | Codé le 2026-12-22 : serveur, cloche du site, téléphone. | Fait | M | Demande du 2026-12-21 |
| TMDB intégré, sans clé à créer | Codé le 2026-12-22 (ADR 0074). Il manque la clé TMDB du projet, à créer par le propriétaire ; sans elle, `publish.sh` refuse de publier. | En attente de la clé | M | Demande du 2026-12-21 |
| Bibliothèques présentées avec leurs propres affiches | Codé le 2026-12-22. | Fait | S | Demande du 2026-12-21 |
| Traduction des sous-titres par IA en module | Codé le 2026-12-22 (note dans l'ADR 0069). | Fait | S | Demande du 2026-12-21 |
| Page Compte refaite | Codée le 2026-12-22. L'activation de la double authentification n'a pas été rejouée jusqu'au bout dans le navigateur. | Fait | M | Demande du 2026-12-21 |
| Page Serveur repensée, liens entre serveurs dans l'administration | Codée le 2026-12-22. L'API accepte encore ces actions d'un adulte autorisé qui n'est pas administrateur. | Fait | M | Demande du 2026-12-21 |
| Livres : bibliothèque et lecteur | Codé le 2026-12-22 (ADR 0073) pour les EPUB. Lecture au téléphone et à la TV, EPUB et PDF, place commune : codée le 2026-12-25, essayée au téléphone et sur la TV le 2026-12-26. Le site lit aussi les PDF, avec PDF.js, depuis le 2026-12-26. | En cours | M | Demande du 2026-12-21 |
| Gains de la zone 13 à confirmer sur le Pixel | Accueil 81 → 22 Ko, musique 1 813 → 74 composants. | À vérifier | B | Session web |

### Site protoflix.club

La vitrine et les espaces.

| Point | Ce que c'est | État | Priorité | Source |
|---|---|---|---|---|
| Publication sans recopie à la main | Fait le 2026-12-10 : `site/scripts/release.mjs` relève à chaque construction la version du canal signé (fichiers, empreintes, index de l'image, sources GPL), signatures vérifiées comme le serveur, et contrôle que les APK de la page sont servis ; il reprendra chaque APK de son manifeste signé dès que `stable/apps/` en aura. | Fait | — | Session site |
| Un banc portable unique | Le vieux banc Xeon est retiré de Comparer (2026-12-10). Reste à refaire sur le portable, en une seule série, départ, 30 s, sauts, processeur et mémoire face à Jellyfin et Emby : Ubuntu y est réinstallé, Jellyfin et Emby sont à remonter. | À mesurer | H | Session site |
| Page « Mesures » lue depuis le README | Fait le 2026-12-10 : `site/scripts/mesures.mjs` retrouve à la construction chacun des 1 044 nombres de `bench.ts` dans la section du README qu'il cite, sinon l'arrête ; les « Source » de Comparer, Matériel et des pages machine mènent au titre de la section sur GitHub. | Fait | — | Session site |
| Remesurer | Fait le 2026-12-10 : TV 0.2.18 face à Jellyfin 0.20.2 (10,9 contre 15,7 Mo, démarrage 354 contre 405 ms, docs/tv/mesures.md) ; fidélité HDR du N100 remesurée par la session FFmpeg (38,5 et 37,7 dB au lieu de 37,4 et 34,3, Jellyfin inchangé). Les deux sont sur le site. Restent le Ryzen 7840HS, pas encore disponible, et un Intel de 12e génération, sans machine. | À mesurer | B | Session site |
| Dettes | Faites le 2026-12-10 : le champ v010/next/now retiré, chaque version titrée dans /changements/, /comparer/ hydratée section par section (tâches de 55-92 ms → 59-70 ms sur la tour ; 150-400 ms au processeur ralenti quatre fois, pas encore mieux). | Fait | — | Session site |
