# ADR 0024 — Modules téléchargeables

- **Statut** : Proposé. Le principe est accepté par l'utilisateur le 2026-11-07. Le prototype de confinement existe (voir « Résultats du prototype ») et n'est pas branché au serveur. Il reste des décisions humaines (voir la fin).
- **Date** : 2026-11-07
- **Complète** : ADR 0022, dont il lève la règle « un module est compilé dans le binaire » pour une seconde famille de modules. Le catalogue, les états et les réglages de l'ADR 0022 restent valables.

## Contexte

L'utilisateur veut de vrais modules, téléchargés et mis à jour un par un depuis un serveur, au lieu d'une nouvelle version de ProtoFlix à chaque changement. Il espère aussi réduire le poids du binaire.

Cette demande touche une règle écrite. Le brief (§15.4, ligne 979) demande de ne pas exécuter du code téléchargé « arbitrairement » et de pouvoir vérifier la provenance des binaires. `docs/operations/backup-restore-upgrade.md` va plus loin : « le serveur n'exécute jamais de code téléchargé ». **Cet ADR revient sur cette seconde phrase, volontairement.** Il garde l'exigence du brief : le code est signé, sa provenance se vérifie, et l'administrateur choisit de l'installer.

### Le poids n'est pas un bon argument

Mesures du 2026-11-07, build Linux amd64, Go 1.27.3. Les tailles par paquet viennent de la table des symboles (13,3 Mo au total) ; le reste du fichier est fait de tables du runtime.

| Élément | Taille |
|---|---|
| Binaire complet, sans symboles | 25,6 Mo |
| Bibliothèque standard et runtime | 6,84 Mo de symboles |
| OpenTelemetry, gRPC, protobuf, Prometheus | 2,40 Mo de symboles (18 %) |
| SQLite pur Go | 2,07 Mo de symboles |
| `downloads`, `debrid`, `livetv`, `metadata` réunis | 0,27 Mo de symboles (2 %) |
| Programme séparé minimal (HTTP, JSON) | 6,8 Mo, 2,9 Mo compressé |

Sortir les modules actuels ne fera donc pas maigrir le binaire de façon visible, et chaque module installé coûtera plusieurs Mo de plus. Pour alléger le binaire, il faut regarder l'observabilité, sujet distinct de cet ADR (gain à mesurer).

### Les vraies raisons

- corriger un module sans publier tout ProtoFlix, par exemple quand l'API d'un fournisseur change ;
- ne pas imposer des composants lourds (modèle Whisper, moteur BitTorrent) à ceux qui ne s'en servent pas ;
- sortir du processus serveur le code réseau risqué, loin de la base et des secrets ;
- garder un noyau neutre et complet : un serveur sans aucun module lit tous ses films.

## Décision

### Trois familles

| Famille | Exécute du code ? | Mise à jour | Exemples |
|---|---|---|---|
| **Intégré** (ADR 0022) | Oui, dans le processus | Avec ProtoFlix | Lecture, catalogue, identité, sauvegarde, `metadata.tmdb` |
| **Module externe** | Oui, dans un processus confiné | Seul | Débrideurs, sous-titres, accès distant |
| **Ressource** | Non, simples données | Seule | Modèle Whisper, base de référence |

Une fonction reste intégrée si le noyau en a besoin pour lire un film ou protéger les données, ou si elle n'appelle aucun service externe et ne pèse rien. Elle devient externe si elle change au rythme d'un tiers, consomme beaucoup ou expose du code réseau risqué.

Pour l'administrateur, le catalogue reste unique. Un module externe installé apparaît comme les autres, avec les mêmes états, plus `not_installed`. Côté code, un adaptateur `external.Module` implémente l'interface `modules.Module` existante.

### Exécution : un programme séparé

- Un module externe est un exécutable autonome, pour Linux amd64 et arm64. Aucune dépendance d'exécution n'est exigée en dehors de l'archive. Il peut être écrit dans n'importe quel langage.
- Il n'est installé et lancé que s'il est activé. Désactivé, il n'a aucun processus, comme le demande l'ADR 0022.
- Il parle au serveur par une paire de sockets héritée sur le descripteur 3, et ne peut créer aucun autre socket : Landlock ne contrôle pas la connexion à un fichier socket, donc un socket Unix à son nom lui ouvrirait aussi D-Bus et le reste de la machine. Le protocole est du JSON à trames dans les deux sens, faisable dans tout langage avec sa bibliothèque standard ; HTTP/2 sur cette seule connexion aurait demandé une dépendance de plus pour le même résultat. Il ne reçoit aucune connexion directe des clients : le noyau reste leur seul interlocuteur.
- Un plantage ne touche que lui : redémarrage avec backoff, puis état `error` avec un message lisible.
- Windows et macOS n'ont pas de confinement équivalent : les modules externes y restent indisponibles (`unavailable`), hors mode développement.

### Confinement : le module ne doit jamais pouvoir lire la base

Le service tourne sous un seul compte, avec `NoNewPrivileges` et aucune capacité, et le compose fait de même (`cap_drop: [ALL]`). Il ne peut donc pas lancer un module sous un autre compte, contrairement à ce qu'envisageait l'ADR 0022. **Sans mesure supplémentaire, un module pourrait ouvrir `protoflix.db` et les secrets, car ils appartiennent au même compte.**

Le serveur lance donc chaque module par une sous-commande `protoflix module-exec`, qui se confine avant `execve` :

- **Landlock** : lecture de son dossier d'installation et de ses ressources, écriture dans son dossier de données, rien d'autre. Ni `DATA_DIR`, ni les bibliothèques ;
- **seccomp** : aucun socket, sauf Internet avec la capacité `network.raw`. Le filtre couvre aussi ce que Landlock laisse passer : changement de mode, de propriétaire, de date et d'attributs des fichiers, surveillance par inotify, io_uring, action sur un autre processus du compte (`prlimit`, priorité, signal par `F_SETOWN`), IPC System V, nouvelle session, appels plus récents que le filtre ;
- **limites** : tâches du compte plafonnées à 2048 (la moitié de `TasksMax`), premier tué en cas de manque de mémoire, priorité basse, environnement vidé, descripteurs fermés.

Un module ne peut donc ni changer les droits de ses fichiers, ni surveiller un dossier avec inotify, ni utiliser de mémoire partagée System V. Il voit encore l'existence et la taille de fichiers dont il devine le chemin : `stat` n'est contrôlé par aucun des deux mécanismes.

**Landlock est utilisé s'il est disponible, sinon le module démarre avec un avertissement (décision de l'utilisateur du 2026-11-07).** Rien à régler : le serveur le détecte. Le filtre seccomp et les limites restent appliqués dans tous les cas ; si eux échouent, le module passe en `unavailable`.

Sans Landlock, un module peut lire et modifier la base, les secrets et tous les fichiers du compte. L'administrateur voit ce message avant l'installation, et en permanence sur la fiche du module :

> Ce serveur ne peut pas confiner les modules (raison : …). Un module pourra lire et modifier la base, les secrets et les fichiers du compte. Installez uniquement des modules de confiance : vous êtes responsable de ce que vous téléchargez en dehors du dépôt officiel.

`sandbox.Current()` donne l'état au serveur : il le lit lui-même au noyau, car un module pourrait noyer sa propre sortie. Ce message s'affiche sur la fiche du module (avis `no_confinement`) et avant l'installation.

Le module hérite aussi du bac à sable du service, notamment `MemoryDenyWriteExecute`. Un module qui compile à la volée (JIT, certains runtimes) ne fonctionnera donc pas, et c'est accepté.

Tant que les critères ci-dessous ne passent pas, aucun module externe n'est publié.

### Résultats du prototype (2026-11-07)

Code : `server/internal/modules/sandbox/`, sans nouvelle dépendance. Un module hostile (`testdata/probe`) tente plus de 50 attaques. Une relecture indépendante du code en a ajouté une vingtaine, dont un vrai moyen de tuer le serveur (`prlimit` sur son processus), corrigé depuis.

| Cible | Noyau | Résultat |
|---|---|---|
| Docker, droits du compose, amd64 | 6.18 (WSL2) | Toutes les attaques refusées |
| systemd 257, Debian 13, protections du service, amd64 | 6.18 (WSL2) | Toutes les attaques refusées |
| systemd 255, Ubuntu 24.04, amd64 | 6.18 (WSL2) | Le filtre actuel du service bloque Landlock. Toutes les attaques refusées une fois les trois appels `landlock_*` ajoutés |
| **Pixel 6, Debian 13, arm64** | 7.0.6, **compilé sans Landlock** | Le module démarre sous le filtre seccomp, avec l'avertissement. Le filtre tient, mais les fichiers du compte restent accessibles |

Les conteneurs systemd utilisent le noyau WSL2 de la machine de développement, pas ceux de ces distributions : la version du noyau n'y est donc pas éprouvée.

**Non prouvé :**

- Landlock en arm64 : le Pixel n'en a pas, et c'est la première cible du projet.
- Un noyau réel entre 6.2 et 6.11 : seule la règle de signaux de ces versions est simulée.
- Une attaque réelle par fork bomb ou manque de mémoire : seules les limites sont vérifiées. Le disque et le processeur sont bornés depuis le 2026-12-10 (« Bornes du disque et du processeur »).
- L'accès au GPU depuis un module, et le lancement par le vrai serveur.

**Confinement complet :** Linux 6.2 ou plus récent (Landlock ABI 3, qui contrôle la troncature), avec Landlock activé. En dessous, Landlock n'est pas utilisé et l'avertissement s'affiche.

**À faire au branchement :**

- `deploy/systemd/protoflix.service` : lister `landlock_create_ruleset landlock_add_rule landlock_restrict_self` dans `SystemCallFilter`, sinon un Ubuntu 24.04 tournerait sans Landlock alors que son noyau l'offre ; ajouter `PrivateIPC=yes` et `MemoryMax` ;
- `deploy/docker/compose.yaml` : ajouter `init: true`, car un serveur en PID 1 ne récolte pas les orphelins ;
- surveiller l'espace disque du dossier de données de chaque module.

**Rejouer les tests sur une cible**, sans compilateur :

```sh
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -c -o sandbox.test ./internal/modules/sandbox
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o probe ./internal/modules/sandbox/testdata/probe
SANDBOX_PROBE=$PWD/probe ./sandbox.test -test.v    # sous un compte non privilégié
```

### Capacités

Le manifeste de l'ADR 0022 sert de contrat. L'administrateur voit les capacités avant l'installation et à chaque élargissement lors d'une mise à jour, qui attend alors son accord. Le **courtier** du noyau vérifie chaque appel avec le jeton du module.

| Capacité | Effet | Garde-fou |
|---|---|---|
| `network.hosts` | Sorties vers des hôtes déclarés, par leur nom ou par un suffixe (`*.googlevideo.com`, voir « Suffixes d'hôtes ») | Passent par un proxy du noyau, fondé sur `platform/outbound` (anti-SSRF, liste des hôtes) |
| `network.configured` | Sorties vers les seules adresses d'un réglage, réseau local compris | Ajoutée au lot 7. L'administrateur les saisit : pas de valeur par défaut, donc pas d'adresse choisie par le module |
| `network.raw` | Réseau direct | Pour BitTorrent ou WireGuard. Rien n'est plus contrôlé, réseau local et serveur compris, et l'interface le dit |
| `listens` | Port entrant | Déclaré, désactivé par défaut |
| `media.read` | Lire un fichier désigné par un job | Descripteur transmis sur le socket, comme pour ffprobe : jamais de chemin |
| `catalog.read` | Lire les œuvres | Filtré par le courtier, jamais de compte ni d'historique sans capacité dédiée |
| `results.write` | Proposer sous-titres, marqueurs, métadonnées | Le noyau valide et applique, sans écraser une correction verrouillée |
| `jobs.run` | Exécuter des jobs de ses types | Contrat `jobs.Source` « payload → résultat » de l'ADR 0020 |
| `events.read` | Recevoir des événements | Sous-ensemble du bus |
| `gpu` | Accès au matériel | Accès aux périphériques déjà ouverts au service |

Un module n'accède jamais directement à la base. Ses données propres vont dans `DATA_DIR/modules/<id>/data/`. Le catalogue garde ainsi un seul écrivain (ADR 0020).

Un module ne reçoit ni session, ni jeton de compte, ni `identity.Principal`. Quand une action vient d'une personne, le noyau applique ses contrôles **avant** d'appeler le module, et ne lui transmet que le résultat. Ainsi `Principal.IsAdmin()` reste faux pour une session ouverte par code rapide, et `Policy.LiveTVAllowed` s'applique à ce qui touche à la TV. Un module ne peut pas réimplémenter ces droits, ni les contourner.

### Clients

Un module n'envoie aucun code aux clients, car l'application Android TV ne pourrait pas l'exécuter et ce serait une porte vers le XSS. Il déclare des données que tous les clients savent afficher : réglages typés (ADR 0022), et plus tard des points d'extension précis comme une rangée d'accueil. Chaque nouveau point d'extension passe par le contrat OpenAPI.

### Dépôt et signature

- Le dépôt est **statique** : un index et des archives, sans API, sans compte et sans service à faire tourner. Un miroir ou un simple dossier fonctionnent de la même façon.
- Le dépôt reprend les protections de **TUF** : une clé racine hors ligne qui signe des clés de publication remplaçables, un index à durée de vie courte pour refuser un dépôt figé, des numéros de version pour refuser un retour vers une version vulnérable.
- **Peu de dépendances** : à essayer d'abord avec `crypto/ed25519` de la bibliothèque standard et un format d'index court, écrit et relu pour ces seuls cas. `go-tuf` n'entre que si cette version montre ses limites, poids mesuré. Aucun algorithme de cryptographie maison.
- Le serveur fait confiance par défaut à la seule racine officielle, livrée dans le binaire. La signature est vérifiée au téléchargement et de nouveau à chaque lancement, pour repérer un fichier abîmé.
- L'archive est dépaquetée dans un dossier temporaire via `os.Root`, avec taille limitée, sans lien symbolique ni chemin sortant.
- Installation hors ligne : `protoflix module install fichier` applique les mêmes vérifications.
- Mode développement : un dossier non signé, activable seulement par variable d'environnement, jamais depuis l'interface, signalé en permanence dans l'administration.

### Modules non officiels

**Autorisés, aux risques de l'administrateur (décision de l'utilisateur du 2026-11-07).** Le mécanisme ci-dessous est en place depuis le lot 4, et reste à relire par l'utilisateur.

- **Deux sources possibles**, toujours ajoutées par l'administrateur : un dépôt tiers, avec son adresse et sa clé publique, ou un fichier. ProtoFlix ne liste ni ne recommande aucun dépôt tiers et n'héberge pas ces modules.
- **Dépôt tiers** : mêmes vérifications que le dépôt officiel, avec sa clé à lui. Elles prouvent que le module vient bien de ce dépôt, pas qu'il est sûr. Sa clé ne vaut que pour ses propres modules et ne peut pas remplacer un module officiel.
- **Identifiant réservé** : un module non officiel a un identifiant qui commence par `x.`, et un module officiel n'en a jamais. Un module non officiel ne peut donc prendre ni la place, ni les réglages, ni les données d'un module officiel, même un module que ce serveur n'a jamais vu.
- **Fichier sans signature** : possible, après confirmation de l'administrateur. L'empreinte du fichier est alors retenue : un fichier modifié ensuite ne démarre plus, et il faut l'installer de nouveau. Un fichier signé par une clé inconnue est refusé : il ne passe pas pour un fichier sans signature.
- **Mêmes limites que les autres** : confinement, capacités accordées une à une, passage par le courtier. Une capacité refusée reste refusée, officiel ou non.
- **Toujours visibles** : mention « Non officiel » sur la fiche du module et dans le journal d'audit, et ce message avant l'installation, en plus de celui sur Landlock s'il s'applique :

> Ce module ne vient pas du dépôt officiel de ProtoFlix et n'a pas été relu. Il peut contenir des erreurs ou du code malveillant. Vous êtes responsable de ce que vous installez et de l'usage qui en est fait.

- **Pas de mise à jour automatique** : chaque nouvelle version attend l'accord de l'administrateur.

### Compatibilité

- Chaque manifeste déclare la version du protocole qu'il parle, un seul numéro tant qu'une seule version existe. Une plage viendra avec la deuxième. Une autre version n'est pas proposée ; déjà installée, elle passe en `unavailable`. **Le noyau démarre toujours**, même si tous les modules sont cassés ou si leur dossier a disparu.
- La CI teste chaque module officiel contre les deux dernières versions du noyau.

### Mises à jour

```mermaid
flowchart LR
  A[Index signé] --> B[Téléchargement]
  B --> C{Signature et compatibilité}
  C -- non --> X[Refus, version actuelle gardée]
  C -- oui --> D{Nouvelles capacités ?}
  D -- oui --> E[Accord de l'admin]
  D -- non --> F[Attente : module inactif]
  E --> F
  F --> G[Migration et démarrage]
  G --> H{Contrôle de santé}
  H -- échec --> R[Retour à l'ancienne version]
  H -- réussite --> I[Bascule, ancienne version gardée]
```

- ~~Aucun appel sortant par défaut~~ (changé le 2026-12-10, voir la politique ci-dessous), conformément à `secrets-and-privacy.md` §7. L'écran des mises à jour dit que la recherche tourne et ce qu'elle implique, et la coupe d'un clic : le dépôt voit l'adresse IP du serveur. La requête ne porte aucun identifiant ni statistique.
- Politique : elle suit le module « Mises à jour » du serveur, un seul choix pour tout. Éteint, seul l'administrateur lance la recherche. Allumé, le serveur cherche chaque jour. *Complété le 2026-12-10, à la demande du propriétaire :* ouvrir l'écran des modules est un geste de l'administrateur, qui relance la recherche quand la dernière date de plus d'une heure. Le tableau de bord avance de même la recherche quotidienne, mais seulement si les mises à jour sont allumées. Une version plus récente s'affiche sur la fiche du module installé, et au tableau de bord. Elle s'y installe en un clic quand elle vient du dépôt officiel et ne demande rien de plus ; sinon, le catalogue montre d'abord ce qui change. En automatique, aux heures réglées, il installe les versions du dépôt officiel qui ne demandent aucun nouveau droit, et ne retente pas une version qui a échoué. Le reste attend l'accord de l'administrateur. *Changé le même jour, décision du propriétaire :* la recherche est allumée par défaut, pour le serveur, les modules et les applications, et l'installation automatique reste éteinte jusqu'à ce que l'administrateur l'allume. Un serveur qui n'avait jamais choisi se met à chercher ; un « éteint » enregistré reste éteint.
- Une mise à jour attend que le module soit inactif (aucun job ni lecture qui en dépend). Pour l'instant rien n'en dépend : aucune capacité `jobs.run` ou `media.read` n'existe. Cette attente viendra avec elles.
- La version précédente et une copie de ses données sont conservées jusqu'à la mise à jour suivante. Un échec de santé y revient seul, ce que le noyau n'a pas pour ses propres migrations.
- Toute installation, mise à jour, panne et tout retour arrière vont dans le journal d'audit.
- Les modules quittent ProtoFlix par la purge de l'ADR 0022, qui ne touche jamais aux médias. Les données de module entrent dans les sauvegardes ; les ressources en sont exclues, car elles se retéléchargent.

### Premier module

`debrid.megadebrid` sert de pilote : il change au rythme d'un tiers, touche peu au noyau, a déjà l'interface `DebridProvider`, et n'a besoin que de `network.hosts`. Il va dans le dépôt officiel (décision humaine n°3). Sa version intégrée est retirée depuis le lot 5.

### Hors de cet ADR

- WebAssembly, à rouvrir pour de petits modules si le besoin apparaît.

## Critères d'acceptation

Testés sur Debian 13, Ubuntu 24.04, le Pixel et Docker (la machine de référence n'est pas encore choisie). Le prototype couvre les critères 1, 2 et 7, et la partie processus du critère 9, avec les limites dites plus haut.

1. Depuis un module, ouvrir `protoflix.db` ou un fichier de bibliothèque échoue, et ouvrir un socket `AF_INET` échoue sans `network.raw`.
2. Sans filtre seccomp, le module ne démarre pas et l'interface donne la raison. Sans Landlock, il démarre sous le filtre, et l'avertissement s'affiche.
3. Une archive modifiée, un index expiré, une clé inconnue et un retour vers une ancienne version sont refusés.
4. Une archive avec lien symbolique ou chemin sortant est refusée.
5. Serveur frais, recherche non activée : une capture réseau ne montre aucun appel au dépôt.
6. Une version qui échoue à son contrôle de santé revient seule à la précédente, données comprises.
7. `kill -9` sur un module : le noyau continue, et le module redémarre avec backoff.
8. Dossier `modules/` supprimé : le serveur démarre et lit les films.
9. Un module désactivé n'a aucun processus, ni port, ni appel sortant.
10. Un module sans la capacité demandée reçoit un refus du courtier (test par capacité).
11. Un module non officiel n'est jamais installé ni mis à jour sans accord de l'administrateur, porte sa mention partout, et ne peut pas prendre l'identifiant d'un module officiel.

Le test d'architecture ajoute le paquet qui lance les modules à `allowedExec`, avec sa raison.

## Livraison

1. **Socle de l'ADR 0022** : purge, refus `module_disabled` et migration de la TV. Fait le 2026-11-07, voir l'ADR 0022.
2. **Prototype de confinement**, sans dépôt : `module-exec` et les critères 1, 2 et 7. Si le résultat échoue sur une cible, cet ADR est revu.
3. **Protocole et courtier** : fait le 2026-11-07, décrit dans [module-protocol.md](../api/module-protocol.md). Seules `network.hosts` et `network.raw` existent : les autres capacités viendront avec le premier module qui en a besoin. Les modules se chargent pour l'instant depuis le dossier de développement.
4. **Dépôt et installation** : fait le 2026-11-07 (voir « État du lot 4 »), sans rien publier et avec des clés d'essai.
5. **Pilote** : fait le 2026-11-07 (voir « État du lot 5 »). Mega-Debrid en module externe, version intégrée retirée.
6. **Ressources** : téléchargement de modèles, avec le module de sous-titres par IA.
7. **Connecteurs et recherche** : fait le 2026-11-07 (voir « État du lot 7 »), signé mais pas publié.
8. **Sous-titres OpenSubtitles** : fait le 2026-11-07 (voir « État du lot 8 »). Clé d'application reçue et module réglé sur l'offre gratuite le 2026-11-08.

## État du lot 4 (2026-11-07)

Code : `internal/modules/repo` (format et signatures, bibliothèque standard seule), `internal/modules/store` (installation, mises à jour, retour arrière), `cmd/pfrepo` (publication, jamais sur le serveur), `protoflix module install`, routes `/api/v1/admin/module-store` et écran « Installer des modules ». Le guide de l'éditeur est [module-repository.md](../operations/module-repository.md).

Choix pris à l'implémentation :

- **Trois rôles de clés** : racine (liste les clés), publication (chaque version), index (la liste, pour peu de temps). L'index contient les versions signées : un seul fichier à lire, et une clé d'index volée ne peut que choisir parmi ce qu'une clé de publication a signé.
- **On signe des octets exacts**, jamais une valeur réencodée : rien à canoniser, donc rien à rater. Le rôle fait partie de ce qui est signé.
- **La signature couvre aussi les fichiers dépaquetés** : leur empreinte est signée et revérifiée avant chaque démarrage du programme.
- **Une racine n'a pas de date**, pour qu'un serveur sans accès au dépôt continue à fonctionner. Seul l'index expire. Une clé remplacée laisse valable ce qu'elle a signé ; une clé révoquée l'invalide, même déjà installé.
- **L'état vit dans `DATA_DIR/modules/.store`**, pas dans la base : un serveur dont le dossier a disparu oublie seulement ses modules. En contrepartie, supprimer ce dossier efface aussi la mémoire des versions déjà vues.
- **La purge d'un module installé retire aussi son programme** : c'est ainsi qu'un module quitte ProtoFlix. Les plus hautes versions vues restent en mémoire. Une nouvelle installation n'hérite ni des données, ni de l'interrupteur, ni des secrets d'un module précédent de même identifiant.
- **Une révocation est définitive et immédiate** : le serveur garde les clés révoquées même si une racine suivante les oublie, et arrête aussitôt ce qu'elles ont signé.
- **Une clé volée ne bloque pas pour toujours** : chaque plancher de version retient la clé qui l'a posé, et tombe quand cette clé est remplacée (index) ou révoquée (publication). Un index ne peut pas durer plus de 90 jours.
- **L'accord porte sur une version précise** : une version publiée entre la lecture et le clic est refusée.
- **`protoflix module install` ne fait qu'une première installation** : serveur arrêté, rien ne pourrait contrôler une mise à jour ni revenir en arrière. Ce qui s'y passe entre au journal d'audit au démarrage suivant, comme les reprises après un arrêt.
- **`protoflix module update [id…]`** (2026-12-13, à la demande du propriétaire) met à jour les modules officiels **serveur en marche**, sans compte : la commande parle au serveur par `modules.sock`, dans son dossier de données. Seul root est écouté, et c'est le noyau qui dit qui appelle (`SO_PEERCRED`) : sans Landlock, un module tourne avec le compte du serveur et ne doit pas pouvoir demander une mise à jour. Être root sur la machine vaut l'accord d'un administrateur, donc la commande marche aussi sans Landlock, où le serveur ne met toujours rien à jour de lui-même. Tout le reste demeure : dépôt officiel seul, signatures, aucun nouvel accès sans accord dans l'administration, copie des données, vérification et retour à l'ancienne version, journal d'audit. Une version quittée à la main ou qui a échoué n'est reprise que si son module est nommé.
- **Une archive ne contient que `manifest.json` et `bin/`**, le seul dossier qu'un module confiné peut lire.

Critères d'acceptation : les tests couvrent 3, 4, 5, 6, 8 et 11 ; le critère 10 l'est depuis le lot 3. Le parcours complet, du dépôt signé au processus confiné avec retour arrière réel, est testé sur amd64 dans un conteneur. Une relecture indépendante du code en a retiré douze défauts, sans en trouver sur la confusion de signatures, l'usurpation d'un module officiel ou la sortie de dossier.

**Non fait :**

- Les clés et le premier module sont venus avec le lot 5, comme la recherche quotidienne et l'installation automatique.
- Quota de disque des données d'un module, ni leur entrée dans les sauvegardes.
- `MemoryMax` dans le service systemd : sa valeur dépend de la machine et reste à mesurer.
- Parcours complet sur un noyau arm64 avec Landlock.

**Limites connues :**

- **Un serveur de dépôt volé peut retenir les mises à jour tant que sa clé d'index n'est pas remplacée**, et il peut aussi retenir la racine qui la remplacerait : un serveur ne le verrait pas. Il ne peut rien faire exécuter d'autre. La parade complète serait une date sur la racine, écartée pour qu'un serveur sans accès au dépôt continue à fonctionner : à rouvrir si le dépôt prend de l'ampleur.
- La copie des données avant une mise à jour dure et pèse selon leur taille. Au-delà de 8 Gio, ou si le disque manque de place, la mise à jour est refusée. Un module hostile peut donc refuser ses propres mises à jour en gonflant ses données : il reste à l'effacer.
- Une mise à jour arrête le module sans attendre qu'il soit inactif.
- Un module désactivé au moment de sa mise à jour n'est pas contrôlé : rien ne tourne, donc le retour automatique ne joue pas. Son retour arrière manuel reste possible.
- Une archive sans signature ne dit pas pour quelle machine elle est faite : un mauvais choix se voit au démarrage.

## État du lot 5 (2026-11-07)

Code : `server/modules/megadebrid` (le programme), `internal/debrid/remote` (le port de débridage sur le protocole), `DebridModule` (la partie serveur autour du programme), `deploy/package/official-modules.sh` (compiler et signer).

- **Le compte reste au serveur** : le jeton est chiffré et accompagne chaque appel, le programme ne garde rien. Le mot de passe traverse le programme à la connexion, sans y rester : le module doit le présenter au service.
- **Un point d'extension, pas une capacité** : seul un module nommé `debrid.megadebrid` reçoit ces appels, et cet identifiant ne peut pas être pris par un module non officiel (`x.`).
- **3 Mo par architecture**, sans `net/http` : il ne peut sortir que par `net.fetch`, vers `www.mega-debrid.eu`.
- **Un compte déjà relié reste relié** en passant à cette version, mais le module est à installer puis à activer. Sans lui, les liens d'hébergeurs et les torrents sont refusés avec une raison, et les liens directs fonctionnent.

Clés : créées le 2026-11-07, à la demande de l'utilisateur. La clé publique racine est dans `store/official.go`, les trois clés privées hors du dépôt git. Sans dépôt joignable, un module officiel s'installe aussi par fichier signé.

Testé : la recherche et l'installation depuis le dépôt en ligne, avec le vrai code du serveur ; le parcours complet avec le vrai programme confiné et un faux service, sur amd64 avec Landlock (conteneur) et sur le Pixel en arm64 sans Landlock. Installation par le vrai binaire d'un fichier signé par les vraies clés. **Jamais essayé contre le vrai service Mega-Debrid**, faute de compte de test, et Landlock jamais essayé en arm64.

**Non fait :**

- Les mentions légales du dépôt et l'avis d'un avocat : le dépôt est en ligne sans eux.

**En ligne depuis le 2026-11-07 sur `https://modules.klarvi.fr`**, nom choisi par l'utilisateur, servi par Caddy sans journal d'accès, depuis `/srv/protoflix-repo` sur le serveur OVH. Seuls `root.json`, `index.json` et `archives/` sont publics. La clé d'index y est gardée, et un minuteur signe l'index chaque jour.

**Ce serveur et ce domaine portent aussi Klarvi en production** (courriel et clients). Une mise en demeure visant le dépôt, ou le piratage de ce dernier, toucherait la même machine et la même adresse IP, et le nom lie publiquement Klarvi à un module de débridage. Comme l'adresse est écrite dans le binaire, en changer demande une nouvelle version de ProtoFlix.

**Déménagé le 2026-11-10 sur `https://modules.protoflix.club`**, à la demande de l'utilisateur, seul à s'en servir (« modules.protoflix.club vu que je suis le seul utilisateur. On va passer par ça uniquement. ») : le domaine du projet, tenu par Pyxis. Le même dossier signé est servi (`/etc/caddy/sites/protoflix-modules.caddy`) ; les fichiers signés ne nomment pas l'hôte, rien n'est re-signé. Le binaire nomme la nouvelle adresse. `modules.klarvi.fr` sert encore le même dossier le temps que les serveurs déjà installés prennent cette version, puis sera retiré. La machine et son adresse IP restent celles de Klarvi.
- Notification hors de l'écran des modules : une version disponible ne se voit qu'en l'ouvrant.
- Sur Docker et les lancements manuels, le module « Mises à jour » n'est pas disponible : la recherche des modules y reste manuelle.

## État du lot 7 (2026-11-07)

Code : `server/modules/qbittorrent`, `transmission`, `torznab`, `internal/transfer`, `internal/indexsearch`, route `client` et `POST /api/v1/downloads/search`.

- **Le module n'approche jamais le disque du serveur** : il donne des noms de fichiers, relatifs à un dossier réglé par l'administrateur, que le serveur ouvre avec `os.Root`. Un chemin ou un lien ne peut pas en sortir.
- **Le serveur copie, le client garde** : il peut continuer à partager ce qu'il a téléchargé. Chaque fichier passe par les contrôles habituels : taille, place libre, nature réelle. Il prend donc deux fois sa place tant que l'administrateur ne le retire pas du client.
- **Plusieurs fichiers** : tous les fichiers audio et vidéo d'un torrent entrent, et une reprise ne ramène pas ceux déjà rangés. Une exception : choisir d'autres fichiers dans le client entre deux reprises peut en décaler le compte.
- **Un fichier incomplet n'entre pas** : tant que le client déplace ou vérifie un fichier, il n'est pas pris, et sa taille est comparée à l'annonce et à ce qui a été copié.
- **Un client éteint ne défait pas une mise à jour** : le module signale alors un réglage à revoir, pas une panne.
- **Le téléchargement reste à son client** : en activer un autre ne détourne pas ce qui est en cours. Un torrent qui disparaît du client est redonné une fois, puis le téléchargement échoue.
- **Ordre des routes pour un magnet** : le débrideur si sa route est active, sinon le client de l'administrateur (qBittorrent avant Transmission), sinon le module BitTorrent intégré (`downloads.bittorrent`, route `direct`).
- **La recherche ne fait que remplir le formulaire** : la personne choisit ensuite la destination et lance. Seuls les résultats avec un lien magnet sont montrés : rien n'est récupéré d'un indexeur. Les droits sont ceux de l'ajout d'un téléchargement.
- **Aucun indexeur n'est fourni, cité dans l'interface ni préréglé** (décision n°3). Le texte du module nomme Jackett et Prowlarr, des outils que l'administrateur installe, sans source.

Testé : le module confiné avec un faux qBittorrent, sur amd64 avec Landlock, et les clients de qBittorrent et Transmission contre leurs vraies versions, dans des conteneurs : connexion, ajout, doublon, torrent en attente et torrent complet. Cet essai a corrigé deux défauts qu'un faux service n'aurait pas montrés : les versions récentes de qBittorrent répondent 204 et nomment leur cookie autrement.

**Non fait, limites :**

- Pas de vrai téléchargement entre pairs dans ces essais, ni d'essai contre un vrai indexeur.
- Annuler un téléchargement ne le retire pas du client.
- Les fichiers `.torrent` et les résultats sans magnet restaient refusés : acceptés depuis le 2026-12-13 (ADR 0017).
- Le service systemd lit le dossier réglé, mais une installation Docker doit le monter dans le conteneur, au même usage que les bibliothèques.
- Un torrent lent occupe l'une des places de téléchargements simultanés tant qu'il n'est pas fini, comme avec le débrideur.

## État du lot 8 (2026-11-07)

Code : `server/modules/opensubtitles`, `internal/subtitles` (point d'extension, stockage, service), `POST /api/v1/items/{id}/subtitles/search`, `POST` et `DELETE /api/v1/items/{id}/subtitles`, section « Sous-titres » de la fiche d'un titre.

- **Les sous-titres ne vont jamais dans une bibliothèque**, que le serveur ne fait que lire. Ils sont gardés dans `DATA_DIR/subtitles/<fichier>/`, sous un nom qui dit tout (`1.fre.sdh.srt`), et proposés à la lecture comme un fichier posé à côté du film. Seul un texte SubRip ou WebVTT est accepté.
- **Une clé d'application pour ProtoFlix, jamais saisie par l'administrateur** : les conditions d'OpenSubtitles l'exigent, et bannissent une application qui fait créer une clé à ses utilisateurs. Elle est placée à la compilation depuis un fichier rangé à côté des clés de signature, hors de git. Chaque administrateur se connecte avec son propre compte, ce qui suffit avec une clé gratuite.
- **Mention obligatoire** : « Subtitles provided by OpenSubtitles.com », affichée avec les résultats, comme les conditions le demandent pour une clé gratuite.
- **Droits** : chercher, ajouter et retirer sont réservés aux administrateurs et aux comptes qui peuvent télécharger, car une piste ajoutée est vue de tous ceux qui voient le film.
- **La recherche s'appuie d'abord sur l'empreinte du fichier**, puis sur les identifiants IMDb et TMDB, et enfin sur le titre.

Testé : le module confiné et le vrai serveur contre un faux OpenSubtitles en HTTPS, avec un vrai film analysé. Connexion, recherche avec l'empreinte, téléchargement, enregistrement, piste dans la fiche, sous-titre servi en WebVTT à la lecture, refus d'un doublon dans l'interface.

**Non fait, limites :**

- **Clé d'application gratuite** (2026-11-08) : 5 requêtes par seconde et par adresse IP, 5 téléchargements par jour sans compte, 20 avec un compte gratuit, renouvelés à minuit UTC. Le module espace ses requêtes de 250 ms, réessaie une fois après un 429, lit le quota dans les réponses de `/download` et `/infos/user`, et ne se reconnecte qu'au changement de compte. Le serveur refuse un résultat déjà gardé avant de le télécharger. Essayé contre le vrai service avec la clé : recherche, lien de téléchargement sur `www.opensubtitles.com`, fichier SubRip, quota lu. Le chemin complet par le serveur et le module confiné n'a été essayé que contre le faux service.
- Le lien de téléchargement doit rester sur `www.opensubtitles.com`, le seul hôte de fichiers déclaré. Un autre hôte serait refusé.
- Les sous-titres gardés d'un fichier partent avec lui (2026-11-08) : un passage par jour les retire quand le fichier n'est plus dans la base, ou qu'il est marqué supprimé depuis 30 jours. Un fichier seulement absent, comme sur un disque débranché, garde les siens.
- Le web cherche aussi pour un épisode (2026-11-08), choisi dans la fiche de la série. Sans le module, les sous-titres gardés d'un épisode ne s'y retirent pas : il faudrait lire chaque épisode. L'application Android TV cherche depuis son lecteur.
- Les refus courants portent une cause (`quota`, `busy`, `login`) que le serveur change en code d'API, et que le web écrit dans sa langue (2026-11-08). Les autres messages du module, comme ceux de l'état du module dans ses réglages, restent en français.
- Un numéro de sous-titre retiré n'est jamais redonné, pour qu'une lecture en cours ne montre pas un autre fichier sous son nom.

## Suffixes d'hôtes (2026-12-10)

Un service dont les machines se nomment dans ses réponses ne tient pas dans une liste de noms : le son de YouTube vient de `rr1---sn-….googlevideo.com`, un autre à chaque titre. Le module YouTube Music demandait donc `network_raw` et se gardait lui-même (`netguard.go`). Il le rend.

**Décision.** Un hôte de `network_hosts` peut s'écrire `*.` suivi d'un domaine. Pas de nouvelle capacité : c'est un hôte déclaré, avec son `why`, ses traductions sous le même nom, et `net.fetch` le contrôle comme les autres.

```json
"network_hosts": [{ "host": "*.googlevideo.com", "why": "le son des titres : ses serveurs changent à chaque titre" }]
```

- **Ce qu'il couvre** : tout nom sous le domaine, à toute profondeur, et pas le domaine lui-même, qui se déclare à part.
- **Le manifeste est refusé** si le domaine n'est pas en minuscules ASCII (un IDN s'écrit sous sa forme `xn--`), a moins de deux étiquettes, porte un autre `*`, ou est un suffixe public : `*.com`, `*.co.uk`, `*.github.io`, `*.googleapis.com` sont refusés, puisque n'importe qui peut y tenir un nom. La liste est celle de `golang.org/x/net/publicsuffix`, déjà dans les dépendances. Un module décrit (ADR 0038) n'en déclare jamais : son graphe nomme chaque hôte.
- **À chaque requête**, le serveur n'accepte sous un suffixe qu'un nom écrit en lettres minuscules ASCII, chiffres et tirets, sans point final ni échappement, et qui n'est pas une adresse (`platform/outbound.PlainName`). Le nom jugé est ainsi celui qui est résolu et envoyé, octet pour octet : un `。` idéographique, des lettres pleine chasse ou un `о` cyrillique, qu'IDNA ramènerait à un autre nom, sont refusés. Le reste ne change pas : https sur le port 443 seulement, adresse jugée après la résolution DNS (réseau local, cette machine et adresses réservées refusés), chaque redirection jugée à nouveau.
- **Consentement** : l'administrateur lit « Contacte tout nom en .googlevideo.com », avec la raison. Une mise à jour ne redemande pas ce qu'un suffixe déjà accordé couvre, ni des hôtes qui remplacent `network_raw` : c'est moins. Un nouveau suffixe, ou un suffixe plus large, est redemandé.
- **User-Agent** : le serveur garde celui que donne le module, et met `ProtoFlix-module/<id>` sinon. Un module qui parle comme un client d'un service (l'application TV de YouTube) en a besoin ; il pouvait déjà envoyer n'importe quel autre en-tête, et ce champ ne porte rien du foyer.
- **SDK** : `protocol.FetchTransport` est un `http.RoundTripper` sur `net.fetch`, pour un module en Go qui garde son `http.Client` (cookies, en-têtes, nouvelles tentatives). Il attend la conversation, se limite aux 4 appels que le serveur accepte à la fois et réessaie sur `busy`. Les réponses de `net.fetch` passent en octets bruts quand le module les lit (`Hello.Binary`), comme celles des archives.
- **Compatibilité** : un serveur plus ancien refuse un manifeste qui contient `*.` (« bad host »), donc ne lance jamais un module qui compterait dessus. Les modules existants ne changent pas.

**Essai** (2026-12-10). Module YouTube Music 1.0.12, sans `network_raw`, sept hôtes dont quatre suffixes. Serveur de cet arbre et module de développement, Docker `debian:13-slim` sur le portable (noyau 7.0, Landlock), `--cpus 2 --memory 3g`, compte d'essai : module actif ; recherche en 0,4 à 0,5 s, paroles en 0,2 s (70 lignes, Musixmatch), son d'un titre de passage (5,9 Mo d'Ogg Opus) en 8 s. Le processus du module tourne sous seccomp (`Seccomp: 2`, `NoNewPrivs: 1`) avec un seul socket, le canal vers le serveur. Sur le PC, les essais réels du module passent par les mêmes contrôles (`serverNet`, tests `YTM_*`) : un titre complet en 20 s, aucun hôte hors du manifeste.

## Bornes du disque et du processeur (2026-12-10)

Audit V1, 5.2 : un module pouvait remplir le disque de la base, ou occuper tous les cœurs (en priorité basse seulement). Approche validée par le propriétaire le 2026-12-10.

**Disque, partout** (avec ou sans Landlock, Docker compris) :
- **Un fichier** : `RLIMIT_FSIZE` à 1 Gio. Un module d'acquisition (catégorie `acquisition` : torrent, YouTube Music, archives…) écrit légitimement un film : sa limite est 90 % de la place libre à son démarrage, au moins 256 Mio, comme les moteurs.
- **Surveillance** toutes les 30 s (`external.DiskGuard`) : un module qui n'est pas d'acquisition est arrêté au-delà de 2 Gio de dossier de données. Si la place libre du volume passe sous 2 Gio ou 2 % du disque (le plus grand), le module en marche au plus gros dossier est arrêté, un par tour. Il reste arrêté, avec la raison dans le catalogue, jusqu'à ce que l'administrateur le rallume.

**Processeur, mémoire, tâches**, quand le service les délègue : l'unité porte `Delegate=cpu memory pids` et `ProtectControlGroups=private`. Au démarrage, le serveur se place dans `<unité>/server` et chaque module tourne dans `<unité>/modules/<id>` :
- `cpu.max` d'un cœur, `cpu.weight` 20 contre 100 pour le serveur ;
- `memory.max` à sa limite d'écriture plus 512 Mio (le cache disque de ses fichiers compte), `memory.oom.group` : le module part en entier ;
- `pids.max` 512 ; à l'arrêt, `cgroup.kill` emporte ce qui reste.

Le lanceur rejoint le cgroup lui-même, avant toute autre étape, et refuse de lancer le module s'il n'y arrive pas. Pas de `clone3` avec le descripteur du cgroup : `RestrictNamespaces=` de systemd le fait échouer (`ENOSYS`), constaté sur le portable. Sans délégation (Docker, lancement à la main, systemd sans la ligne), les modules gardent les limites du lanceur, et l'administration le dit (avis `no_limits`). Avec un systemd antérieur à 257, `ProtectControlGroups=private` est ignoré : la hiérarchie reste visible, la délégation tient.

**Essai** (2026-12-10), portable Ubuntu, systemd 259 : test `TestCgroupsUnderSystemd` dans une unité qui reprend tout le durcissement de `protoflix.service` ; le serveur passe dans `/server`, l'enfant rejoint `/modules/probe` avec ses limites, `cgroup.kill` l'emporte. Refusé, comme prévu, sans `Delegate=` et avec `ProtectControlGroups=yes` (lecture seule). Tests `TestModuleCgroupsBoundEachModule`, `TestNoCgroupsWithoutDelegation`, `TestDiskGuardStopsWhatFillsTheDisk`. Pas encore essayé : le vrai serveur sous le nouveau .deb, sur le Pixel (systemd 257).

## Alternatives

| Option | Pour | Contre | Décision |
|---|---|---|---|
| Rester sur des modules intégrés (ADR 0022) | Le plus simple et le plus sûr | Une version complète à chaque correction, composants lourds impossibles | Gardée pour le noyau |
| Paquet Go `plugin` | Appels directs | Aucune isolation ; même compilateur, mêmes options et mêmes dépendances exigés ; pas de Windows ; pas de déchargement | Écarté |
| WebAssembly (wazero) | Isolation très forte, un seul fichier | GPU, FFmpeg et gros modèles difficiles ; `MemoryDenyWriteExecute` devrait bloquer la compilation à la volée (à vérifier) | Non retenu, à rouvrir |
| Scripts embarqués (Yaegi, Lua) | Léger, simple à écrire | Code dans le processus qui détient les secrets | Écarté (ADR 0022) |
| Conteneurs par module | Isolation éprouvée | Demande le socket Docker, équivalent à root ; rien pour le service systemd | Écarté |
| Unités systemd par module | Vrais comptes séparés | Installation privilégiée pour chaque module ; rien sous Docker | Non retenu, à rouvrir si Landlock déçoit |
| Binaires recompilés à la carte | Poids minimal | Ni isolation ni mise à jour indépendante | Écarté |
| `go-tuf` | Implémentation complète de TUF | Une dépendance et sa suite, pour peu de rôles | Non retenu d'abord, à reprendre si l'index court montre ses limites |

## Conséquences

- (+) Un module se corrige sans publier ProtoFlix, et un serveur ne porte que ce qu'il utilise.
- (+) Du code réseau risqué sort du processus qui détient la base et les secrets.
- (+) Le noyau reste neutre, et la question juridique des modules d'acquisition se traite à part.
- (−) Un binaire de 6,8 Mo au minimum par module en Go, soit davantage de disque dès le premier module.
- (−) Une API de plus à garder stable, une matrice de versions à tester, une clé racine à protéger, un dépôt à maintenir, même si le projet ralentit.
- (−) Le confinement complet demande un Linux récent avec Landlock. Sans lui, un module n'est pas mieux isolé qu'un module intégré, et un module non officiel y a accès à tout.
- (−) Sous le service systemd, pas de JIT dans un module.
- (−) Le contrôle des hôtes s'arrête pour les modules `network.raw`.

## Risques

| Risque | Parade |
|---|---|
| Compromission du dépôt ou d'une clé en ligne | Protections reprises de TUF, clé racine hors ligne, politique manuelle par défaut. Une compromission de la racine reste grave et demande une version du noyau |
| Format d'index écrit à la main | Peu de champs, tests d'attaque du critère 3, relecture indépendante. C'est le prix du choix de peu de dépendances |
| Faille du vérificateur : Grafana en a [connu une sur ses plugins](https://grafana.com/security/security-advisories/cve-2022-31123/) | Bibliothèque éprouvée, critères 3 et 4, code court |
| Module non officiel malveillant | Message avant l'installation, capacités, confinement si Landlock est là. Sans Landlock, il a accès à tout ce que le compte peut lire et modifier. L'administrateur en est responsable |
| Module non officiel illicite, et image du produit | ProtoFlix ne liste ni n'héberge aucun dépôt tiers. Reste à relire avec l'avocat de la décision n°3 |
| Module officiel malveillant ou piégé par une dépendance | Capacités, confinement, version gardée, builds reproductibles à viser |
| Fuite par une capacité large : Home Assistant a [connu des lectures de fichiers via HACS](https://www.home-assistant.io/blog/2021/01/23/security-disclosure2/) | Pas d'accès direct aux fichiers, descripteurs un par un |
| Noyau trop ancien ou sans Landlock, comme celui du Pixel | Filtre et limites restent actifs. Le message d'avertissement dit le risque, et l'administrateur reste responsable de ce qu'il installe |
| Faille de Landlock ou du noyau | L'isolation réduit le risque sans l'annuler : la documentation le dit clairement |
| Projet arrêté, dépôt disparu | Les modules installés continuent de marcher sans le dépôt ; miroir et installation par fichier |
| Responsabilité de l'éditeur pour un module d'acquisition du dépôt officiel | Décision n°3, avis d'un avocat avant publication |
| Dépôt sur un seul serveur OVH : panne, piratage ou mise en demeure | Clé racine hors du serveur, modules installés indépendants du dépôt, miroir et installation par fichier |

## Analyse juridique (2026-11-07)

Ce n'est pas un avis d'avocat : c'est une lecture des textes ci-dessous, à faire valider avant toute publication. Aucune décision sur un connecteur de débridage n'a été trouvée : leur risque reste une appréciation, pas une règle établie.

| Élément | Risque estimé | Pourquoi | Recommandation |
|---|---|---|---|
| Téléchargement HTTP générique | Faible | Outil neutre : l'administrateur fournit l'adresse | Dépôt officiel |
| Connecteur vers un client installé par l'administrateur (qBittorrent, Transmission) | Faible à moyen | Usages licites réels ; le risque vient de la présentation | **Décidé : dépôt officiel**, sans exemple de contenu |
| Recherche par des indexeurs que l'administrateur ajoute lui-même, aucun n'étant fourni ni suggéré | Moyen à élevé, incertain | Le logiciel n'indexe rien et ne désigne aucune source, ce qui l'éloigne de Ziggo ; mais il sert à trouver des fichiers | **Décidé : dépôt officiel**, sans liste d'indexeurs. Point à montrer en priorité à l'avocat |
| Connecteur Radarr, Sonarr | Faible à moyen | Même logique, à relire avec l'avocat | Après son avis |
| Connecteur de débridage | Moyen à élevé, incertain | Service surtout associé aux hébergeurs ; la FNEF a mis Real-Debrid en demeure en 2024. Aucune décision trouvée contre un tel connecteur ni contre Mega-Debrid, dont la licéité n'a pas été vérifiée ici | **Décidé par l'utilisateur, en connaissance de ce risque : dépôt officiel** (recommandation initiale : à part) |
| Sources pirates fournies, suggérées ou préconfigurées, lecture « en un clic » | Élevé | Proche de Filmspeler et Ziggo | Jamais, officiel ou non |
| Contournement de DRM | Élevé | L335-3-1 | Jamais |

Points qui fondent ce tableau :

- **L335-2-1** punit de 3 ans et 300 000 € l'édition ou la mise à disposition, faite sciemment, d'un logiciel « manifestement destiné » à la mise à disposition non autorisée d'œuvres, et l'incitation à son usage.
- **Filmspeler** : le vendeur avait pré-installé des extensions menant à des œuvres illicites, en connaissance de cause et dans un but lucratif. **Ziggo** : l'exploitant indexait et triait, savait et encourageait. Un dépôt à ton nom qui réunit serveur et accès aux sources se rapproche de ces faits ; un outil neutre, moins.
- **Un avertissement ne protège pas son auteur** : « l'utilisateur est responsable » ne supprime pas ce que l'éditeur sait et propose.
- **Un dépôt séparé tenu par la même personne ne change rien** : seule une distribution réellement indépendante déplace la responsabilité.
- **Monétisation** : ProtoFlix sera gratuit (décision du 2026-11-07), ce qui écarte le but lucratif qui a pesé dans Filmspeler et Ziggo, sans supprimer le risque de L335-2-1, qui ne l'exige pas. Pour le Cyber Resilience Act (signalement obligatoire depuis le 2026-09-11, le reste au 2027-12-11), le considérant 18 écarte un logiciel libre non monétisé ; le cas d'un logiciel propriétaire gratuit est à relire, car l'article 3(13) vise aussi le gratuit. Dons ou services payants autour du produit seraient à réexaminer.
- **OVH** : L336-2 permet d'agir contre toute personne pouvant remédier à une atteinte, et l'affaire Uberspace (youtube-dl, contournement) montre qu'un hébergeur prévenu peut être condamné. Une mise en demeure peut donc couper tout le dépôt.
- **Mentions légales** : l'article 1-1 de la LCEN s'applique à l'éditeur du dépôt, avec un régime allégé à titre non professionnel.
- **Journaux** : les adresses IP vues par le dépôt sont à traiter comme des données personnelles (connaissance générale, page de la CNIL non lue) : conservation courte, aucun identifiant de serveur.

Sources lues : [L335-2-1](https://www.legifrance.gouv.fr/codes/article_lc/LEGIARTI000006279235/), [L335-3-1](https://www.legifrance.gouv.fr/codes/article_lc/LEGIARTI000006279236/), [L336-2](https://www.legifrance.gouv.fr/codes/article_lc/LEGIARTI000038791094/), [Conseil constitutionnel 2006-540 DC](https://www.conseil-constitutionnel.fr/decision/2006/2006540DC.htm) (considérants 56-57 à revérifier sur le texte officiel), [Filmspeler C-527/15](https://eur-lex.europa.eu/legal-content/EN/TXT/HTML/?uri=CELEX:62015CJ0527), [Ziggo C-610/15](https://eur-lex.europa.eu/legal-content/EN/TXT/HTML/?uri=CELEX:62015CJ0610), [Cyber Resilience Act](https://eur-lex.europa.eu/legal-content/EN/TXT/HTML/?uri=OJ:L_202402847), [LCEN](https://www.legifrance.gouv.fr/loda/id/JORFTEXT000000801164/), [Uberspace](https://torrentfreak.com/court-rejects-appeal-of-youtube-dl-hosting-provider-uberspace-241127/) et [Real-Debrid](https://torrentfreak.com/real-debrid-implements-extreme-anti-piracy-filters-to-appease-film-companies-241122/) (presse spécialisée, pas les décisions).

## À valider par un humain

1. **Modules non officiels** : autorisés le 2026-11-07, aux risques de l'administrateur. Reste à relire le mécanisme proposé.
2. **Hébergement et clés** : l'utilisateur tient lui-même le dépôt, sur son serveur dédié OVH en France, et m'a confié la création des clés. **Elles sont pour l'instant sur son poste, connecté à Internet : la clé racine reste à copier sur deux supports hors ligne, puis à retirer du poste.** Elle doit rester **hors ligne** (décision du 2026-11-07) : un serveur compromis ne doit pas pouvoir signer du code pour tous les serveurs ProtoFlix, et la [clé racine se garde hors ligne](https://docs.foundries.io/92/reference-manual/security/offline-keys.html). Deux copies dans deux lieux, car une clé racine perdue ne se remplace pas. Les modules sont signés sur le poste de l'utilisateur ; le serveur ne porte qu'une clé limitée à l'index, à durée courte.
3. **Modules d'acquisition** : décidé le 2026-11-07 par l'utilisateur : connecteurs qBittorrent et Transmission, recherche par indexeurs et Mega-Debrid dans le dépôt officiel, comme le précise le tableau ci-dessus. L'utilisateur tient le débrideur et son service pour légaux. L'avis d'un avocat avant publication reste recommandé, y compris sur `torrents_enabled` activé par défaut (ADR 0017) et la licence d'un produit gratuit.

Le noyau du Pixel n'a pas besoin d'être recompilé pour utiliser des modules. Le faire avec `CONFIG_SECURITY_LANDLOCK` reste le seul moyen d'essayer le confinement complet en arm64 ici.

À l'acceptation, mettre à jour `docs/operations/backup-restore-upgrade.md` §5, `docs/security/threat-model.md`, `docs/security/secrets-and-privacy.md` §7 et la partie « Plus tard » de l'ADR 0022.

## Sources

Consultées le 2026-11-07 :

- [Paquet `plugin` de Go](https://pkg.go.dev/plugin)
- [The Update Framework](https://theupdateframework.io/)
- [Grafana, CVE-2022-31123](https://grafana.com/security/security-advisories/cve-2022-31123/)
- [Home Assistant, avis de sécurité de janvier 2021](https://www.home-assistant.io/blog/2021/01/23/security-disclosure2/)
- [Jellyfin, plugins](https://jellyfin.org/docs/general/server/plugins/) : la page ne parle ni de signature ni de confinement

Le comportement de Landlock et de seccomp a été essayé sur les cibles du tableau des résultats. L'effet de `MemoryDenyWriteExecute` sur un module qui compile à la volée reste de la connaissance générale, sans essai.
