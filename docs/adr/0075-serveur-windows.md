# ADR 0075 — ProtoFlix installé comme serveur sous Windows

- **Statut** : Proposé (2026-12-22). Développement demandé par le propriétaire : « Tu peux préparer tout ce qu'il faut pour windows. En évitant de trop faire forcer ce PC, fais toute la partie développement pour Windows. » Rien n'est publié. Les essais qui demandent une vraie installation restent à faire (dernière section).
- **Date** : 2026-12-22
- **Complète** : ADR 0024 (modules), 0027 (mises à jour), 0028 (isolation de FFmpeg), 0041 (FFmpeg de ProtoFlix). Aucune décision prise pour Linux ou Docker ne change.

## Contexte

Le serveur tourne sous Windows, lancé à la main, et notre FFmpeg s'y construit (`engine/ffmpeg/build-windows.sh`). Il manquait tout ce qui fait un serveur installé : un service, un installateur, des mises à jour, l'isolation de FFmpeg et des modules, la surveillance des dossiers.

La cible est Windows 10 et 11, x86-64. ARM64 et Windows Server ne sont pas visés.

Contraintes : la bibliothèque standard d'abord, `golang.org/x/sys` étant déjà là ; les mêmes garanties que sous Linux, ou dire qu'elles n'y sont pas.

## Décision

### 1. Deux services, comme sous Linux

| | `ProtoFlix` | `ProtoFlixUpdate` |
|---|---|---|
| Rôle | le serveur, `protoflix serve` | ce que fait `protoflix-update.service` : installer une version signée, finir une mise à jour coupée |
| Compte | compte virtuel `NT SERVICE\ProtoFlix` | `LocalSystem` |
| Démarrage | automatique, relancé après une panne (5 s, 30 s, puis 60 s) | automatique : il regarde s'il a quelque chose à faire, puis s'arrête |

**Le compte virtuel** n'a pas de mot de passe, n'ouvre pas de session et n'appartient qu'à ce service. `LocalService` est partagé par d'autres services de Windows : l'un d'eux compromis lirait notre base. Le service ne garde qu'un privilège, `SeChangeNotifyPrivilege` ; il perd surtout `SeImpersonatePrivilege`, que Windows donne d'office aux services et par lequel passent les élévations connues vers `SYSTEM`.

**L'arrêt** suit un seul chemin, l'annulation du contexte de `serve` : demande du gestionnaire de services, extinction de Windows (`PRESHUTDOWN`), Ctrl+C, Ctrl+Pause, ou fenêtre fermée quand le serveur est lancé à la main.

**Le journal.** Un service n'a pas de sortie d'erreur. Les lignes vont dans les fichiers de `data\logs` (ADR 0053). Le journal d'événements de Windows reçoit le démarrage, l'arrêt et ce qui empêche de démarrer.

### 2. Où sont les fichiers

```
%ProgramFiles%\ProtoFlix\
  app-1.5.0\            une version entière : serveur, lanceur, web, clients, ffmpeg
  uninstall.exe, protoflix.ico
  protoflix.cmd         lance la version en service, pour les commandes à la main
%ProgramData%\ProtoFlix\
  protoflix.env         les réglages ; le service les lit sans pouvoir les changer
  shares.json           les partages réseau ; lus, pas changés, par le service
  folders.json          les dossiers ouverts au service par la fenêtre ; idem
  data\                 PROTOFLIX_DATA_DIR : base, clés, journaux ; le service y écrit
  update\               à SYSTEM et aux administrateurs seuls : journal et copie de la base
```

`%ProgramData%\ProtoFlix` a des droits à lui, sans héritage : `SYSTEM` et les administrateurs, plus le compte du service (lecture en haut, écriture dans `data`). Les autres comptes n'y lisent rien.

Tout compte peut créer un dossier dans `%ProgramData%`, donc préparer un piège avant l'installation. L'installateur refuse un `ProtoFlix` déjà là qui est un lien ou qui n'appartient pas à `SYSTEM` ou aux administrateurs.

**Une version par dossier.** Windows interdit de remplacer un programme qui tourne. Une nouvelle version est donc posée à côté, et le changement tient en une écriture : le chemin du service. L'ancienne reste intacte jusqu'à ce que la nouvelle réponde ; revenir en arrière, c'est remettre l'ancien chemin.

### 3. L'installateur

Un seul fichier, `protoflix-<version>-windows-amd64-setup.exe` : un petit programme Go (`cmd/protoflix-setup`), suivi de l'archive de la version.

| Outil | Licence | Pour | Contre |
|---|---|---|---|
| MSI par WiX 4 | MS-RL ; les versions 6 et suivantes demandent une participation à qui en tire un revenu | Le format des administrateurs de parc | Windows Installer se tient pour propriétaire des fichiers : il contredit une version par dossier et le retour en arrière après un essai de santé. Droits, comptes et base demandent de toute façon des actions maison |
| Inno Setup | Libre, mais propre à lui ; achat demandé à l'usage commercial | Éprouvé, joli assistant | Un outil de plus à installer, un langage de script de plus, et la même logique à écrire deux fois |
| **Programme Go maison** | celle du projet | Le même code pose une version à l'installation et à la mise à jour ; testé avec le reste ; aucun outil de plus | La fenêtre est à dessiner nous-mêmes (ci-dessous) ; pas de MSI pour un parc |

**Retenu : le programme maison.** Un MSI qui l'enveloppe pourra s'ajouter si un parc le demande.

Il demande les droits d'administrateur, pose les fichiers, crée les services et les droits, ajoute une règle de pare-feu, un raccourci du menu Démarrer vers la page web et l'entrée « Applications installées », puis attend que le serveur réponde. `/quiet` le fait sans fenêtre. `uninstall` défait tout **sauf** `%ProgramData%\ProtoFlix`, gardé par défaut ; il faut le demander (`/purge`, ou « Tout effacer ») pour l'effacer.

**La fenêtre.** Le propriétaire la veut « au niveau de ProtoFlix ». Elle suit `DESIGN.md` : la pièce sombre, Geist, un seul bouton blanc, le rouge pour la marque seule. L'image est dessinée par notre code (`platform/brandart`) : une côte de nuit, où le jour se lève à mesure que l'installation avance.

- **Win32 par `x/sys`, sans dépendance de plus.** Un moteur web (WebView2, Wails) ou une bibliothèque graphique pèserait plus que le programme, et WebView2 peut manquer sous Windows 10. Les textes et le fond sont peints en mémoire ; les boutons, choix et champs sont ceux de Windows, redessinés, pour que le clavier et les lecteurs d'écran les connaissent.
- **Ce qu'elle respecte** : densité de l'écran et taille de texte choisies dans Windows, animations coupées, contraste de 4,5 pour 1 gardé par un test, français ou anglais selon Windows. Fermer pendant l'installation est refusé, avec une phrase.
- **Dossiers et NAS à la souris.** Le service ne voit pas les dossiers d'un profil. La page « Où sont vos films ? » lui donne ce droit (lecture, ou lecture et écriture) sur un dossier choisi, et le reprend. Elle refuse Windows, les programmes, un profil entier et la racine du disque système. Elle reste dans le menu Démarrer et derrière « Modifier » dans les applications installées. Le serveur propose ces dossiers en premier quand on crée une bibliothèque.
- **Limite** : lancée avec les droits d'administrateur d'un *autre* compte, elle montre les dossiers de cet autre compte.

**Pare-feu.** Deux règles entrantes, liées au *service* et non au chemin du programme, sur le **profil privé seulement** : le port TCP du serveur et l'annonce sur le réseau (UDP 5353). Windows range souvent un nouveau réseau en « public » : l'installateur le dit, et ne le change pas.

**Signature Authenticode.** Il faut un certificat payant, délivré à une personne ou une société vérifiée. La construction signe si `PROTOFLIX_SIGNTOOL` donne la commande à lancer, et ne fait rien sinon. Sans signature, SmartScreen montre au téléchargement « Windows a protégé votre ordinateur », éditeur inconnu ; il faut « Informations complémentaires », puis « Exécuter quand même ». La demande d'élévation dit aussi « Éditeur inconnu ». Smart App Control, quand il est actif (certaines installations neuves de Windows 11), **bloque** le programme sans recours. Même signé, un fichier nouveau garde l'avertissement de SmartScreen le temps de se faire une réputation. `SHA256SUMS`, signé par la clé de versions, reste la vérification à proposer.

### 4. Partages réseau

Un service ne voit pas les lecteurs montés (`Z:`) par une personne : ils appartiennent à sa session. Et le compte virtuel se présente à un NAS comme la machine, ce qu'un NAS domestique refuse.

ProtoFlix ouvre donc ses partages lui-même. La fenêtre, ou `protoflix share add \\nas\films`, demande le nom et le mot de passe du NAS et les essaie. Le mot de passe est scellé par Windows pour cette machine (DPAPI), dans `%ProgramData%\ProtoFlix\shares.json`, que le serveur lit sans pouvoir l'écrire. Il n'entre donc ni dans les sauvegardes ni dans la rotation des clés : sur une autre machine, on ajoute le partage de nouveau. Le serveur ouvre le partage pour sa propre session (`WNetAddConnection2`), au démarrage puis chaque fois qu'il se perd. Le compte du service ne change pas, et aucun mot de passe de Windows n'est donné. Une bibliothèque se nomme par `\\nas\films`, jamais par une lettre.

Écarté : faire tourner le service sous le compte de la personne. Une faille du serveur vaudrait alors tous ses fichiers.

### 5. Mises à jour en un clic

L'ADR 0027 tient tel quel : le serveur cherche, vérifie, télécharge, attend la fin des lectures, écrit `data\updates\request.json`. Au lieu d'une unité qui surveille ce fichier, il démarre `ProtoFlixUpdate`, seul droit qu'il ait sur ce service. C'est le gestionnaire de services qui lance le programme : il n'est donc pas dans le Job du serveur, et ne meurt pas avec lui.

`ProtoFlixUpdate` tient tout pour hostile, comme sous Linux, puis :

1. recopie le fichier dans `update\` et vérifie l'empreinte de cette copie ;
2. pose la version dans `app-<version>` et lui demande son numéro, **serveur encore en marche** ;
3. arrête le serveur, copie la base, écrit le journal ;
4. change le chemin des deux services, démarre, attend la réponse dans la nouvelle version ;
5. sinon remet l'ancien chemin et la base d'avant.

Coupé entre 3 et 5, il finit au démarrage suivant de Windows. Le temps de la mise à jour, Windows ne relance pas le serveur s'il tombe : il reviendrait au milieu d'un retour en arrière.

Le dossier `data` appartient au serveur, qui pourrait le vider et en faire un lien : `ProtoFlixUpdate` refuse un lien. L'installateur passe par le même chemin quand une version est déjà là.

L'artefact est **l'installateur lui-même**, lu comme une archive et jamais exécuté : un seul fichier à publier et à signer. Il entre dans le manifeste sous `win-amd64`. Les serveurs déjà installés ne cherchent que `deb-*`, `tar-*` et les images, et ignorent les autres noms ; un test le garde.

### 6. FFmpeg isolé

Chaque moteur tourne dans un **AppContainer**, par le lanceur `protoflix-engine` : la même place que sous Linux, donc le même code du serveur.

- **Fichiers** : ceux de Windows et de FFmpeg, en lecture. Le film n'est jamais nommé : le serveur l'ouvre et passe un descripteur (`fd:`, comme sous Linux), ce qui règle aussi les chemins longs et Unicode. Le dossier du travail est ouvert par une clé tirée de son nom, que seul reçoit le moteur lancé pour lui : un moteur ne lit pas le travail d'un autre. Cette clé n'a pas à être secrète, un programme ne peut pas s'en donner une.
- **Réseau** : aucun, pas même vers cette machine. Seules les chaînes de la box l'ont.
- **Job** : un seul processus, tué avec le lanceur, sans fenêtre ni presse-papiers.
- **Ce qui reste ouvert** : le pilote de la carte et le noyau, comme sous Linux, et la part du registre que Windows montre aux applications du Store.

La forme stricte (« less privileged ») n'est pas prise pour FFmpeg : D3D11 et CUDA y échouent (essai plus bas).

### 7. Modules externes

Un module tourne dans un AppContainer **strict** à lui : son programme en lecture, son dossier de données, un tube vers le serveur, un seul processus, mémoire et processeur bornés, réseau seulement avec `network.raw`.

Sous Linux sans Landlock, un module démarre quand même, avec un avertissement (ADR 0024). **Sous Windows, non** : au premier besoin, le serveur lance un programme d'essai dans le même confinement, qui tente de lire la base, les clés et les bibliothèques et d'ouvrir le réseau. S'il réussit quoi que ce soit, ou si l'essai n'aboutit pas, les modules restent fermés et la raison est donnée. L'essai couvre ce qu'une lecture de la documentation ne prouve pas, par exemple un disque FAT ou exFAT, qui n'a pas de droits.

Restent des différences avec Linux : un module voit une part du registre du compte (`HKCU\Environment` compris) ; aucun secret n'y est donc mis, ni dans l'environnement du service. La taille d'un fichier écrit par un moteur FFmpeg n'est pas bornée.

**Modules officiels.** Les neuf n'ont que des programmes Linux. Il faut les construire pour Windows (`PROTOFLIX_MODULES_WINDOWS=1`, `official-modules.sh`) puis les signer. Les serveurs jusqu'à la 1.5.0 refusent en bloc une version de module qui nomme une plateforme inconnue : ils garderaient le module qu'ils ont, sans mise à jour. À publier donc une fois ces serveurs à jour, ou dans un index à part.

### 8. Surveillance des dossiers

Windows sait suivre un dossier et tout ce qu'il contient depuis la racine seule (`ReadDirectoryChangesW`). `fsnotify`, qui sert sous Linux, en a le code mais le réserve à ses propres tests (`enableRecurse`, version 1.9.0) : un petit surveillant maison le remplace sous Windows (`scanner/watcher_windows.go`), avec `golang.org/x/sys`, déjà là.

- **Deux poignées par bibliothèque**, toutes deux sur la racine : l'une pour les fichiers, l'autre pour les dossiers, car Windows ne dit pas si un nom disparu était l'un ou l'autre. Rien n'est ouvert en dessous : les sous-dossiers se renomment et s'effacent librement. La racine aussi ; la surveillance s'en aperçoit et cherche son retour.
- **Trop de changements d'un coup** : Windows dit que la liste est perdue, le serveur demande un scan de la bibliothèque.
- **Ce qui reste retenu** : un dossier *au-dessus* de la racine ne se renomme pas, et Windows peut refuser d'éjecter un disque USB, tant que le service tourne.
- Un partage reste sous le régime du parcours quotidien, comme sous Linux.

### 9. L'icône près de l'horloge

Demandée par le propriétaire. Un service n'a pas de bureau : l'icône est un programme à part, `protoflix-tray.exe` (`cmd/protoflix-tray`), que chaque session lance (`HKLM\…\Run`, que chacun peut éteindre dans « Applications de démarrage »).

- **Un seul droit : démarrer et arrêter le serveur**, donné à la personne qui installe (`LetPersonControl`), sur le service `ProtoFlix` seulement. Elle ne peut ni en changer le programme, ni ses droits : ce serait prendre le compte du serveur. Si l'installation passe par le mot de passe d'un autre administrateur, c'est bien la personne du bureau qui reçoit le droit. Les autres comptes, et l'ouverture d'un dossier, passent par le programme d'installation, pour lequel Windows demande un administrateur. Il s'appelle alors `ProtoFlix-Admin.exe` et non plus `uninstall.exe` : à l'essai, ce nom inquiétait quand on voulait seulement arrêter le serveur (remarque du propriétaire, 27 décembre). Contrepartie : un programme lancé par cette personne peut aussi arrêter le serveur.
- **Quitter ProtoFlix** arrête le serveur, puis l'icône part une fois l'arrêt constaté. « Masquer » laisse le serveur en marche.
- **Les raccourcis** du bureau et du menu Démarrer lancent `protoflix-tray.exe open` : il démarre le serveur s'il est arrêté, attend sa réponse (une minute au plus), ouvre la page et remet l'icône. L'adresse est gardée dans `ProtoFlix.url`, à côté des programmes. Pendant une mise à jour, il ne démarre rien : c'est elle qui relance le serveur.
- Elle lit l'état du service toutes les 3 secondes.
- **Elle dit l'état** : le triangle en couleur, ou en gris quand le serveur est arrêté. Un clic ouvre la page, un clic droit le menu, qui suit le mode sombre de Windows.
- **Elle suit les versions.** Une mise à jour pose le nouveau programme sous le même nom ; l'icône s'en aperçoit et lui laisse la place, dans toutes les sessions. Le service retiré, elle s'en va.

Une fenêtre d'installation laissée ouverte sans travail en cours cède aussi la place à la suivante : à l'essai réel, elle avait bloqué la désinstallation.

## Alternatives écartées

| Option | Pourquoi |
|---|---|
| Une tâche planifiée au lieu d'un second service | Droits plus flous, et pas de démarrage accordé à un seul compte |
| Le serveur sous `LocalSystem` | Une faille du serveur vaudrait la machine |
| Jeton restreint pour FFmpeg | Aucune coupure du réseau ; films et base du même compte restent lisibles sans un montage de droits sur chaque disque |
| Hyper-V, WSL ou Docker obligatoires | Absents de l'édition Famille ou à installer, et sans la carte graphique dans les cas simples |

## Essais du 2026-12-22

Portable de développement : i5-12450H, RTX 4060 Laptop (pilote 621.47), Windows 11 Famille 26300, compte sans droits d'administrateur. Notre FFmpeg 9.1 de `build-windows.sh`, H.264 720p de 4 s, 2 s converties, une passe, machine occupée par ailleurs : ce sont des essais de fonctionnement, pas des mesures de vitesse.

| Dans le conteneur | Ordinaire | Strict |
|---|---|---|
| x264 vers HLS, film reçu par descripteur | oui | oui |
| NVDEC, `scale_cuda`, NVENC | oui | non (violation d'accès) |
| Décodage D3D11VA | oui | non (`887a0004`) |
| Lire un fichier par son chemin, hors des droits donnés | refusé | refusé |
| Réseau sans le droit : un service de cette machine, une adresse extérieure, un nom à résoudre | refusé | refusé |
| Dossier d'un autre moteur, ou son processus | refusé | refusé |
| Réserve (carte déjà ouverte), film donné en cours de route | oui | — |
| Lire le registre du compte (`HKCU\Environment`, une part de `HKCU\Software`) | possible | possible |

Deux pièges trouvés : un conteneur inconnu de Windows fait échouer le démarrage avec « fichier introuvable » ; il faut l'enregistrer une fois. Et `CREATE_NO_WINDOW` veut lancer un second processus, que la limite interdit : `DETACHED_PROCESS` le remplace.

**Coût du conteneur à chaque démarrage** (`TestLauncherCost`, 30 démarrages de `ffmpeg -version` par cas, alternés, premier écarté) : 16 à 18 ms sans, 37 à 38 ms par `protoflix-engine.exe`, 62 à 71 ms quand le serveur se relance lui-même. L'essai des modules prend 2,4 s la première fois et 0,4 s ensuite ; il est refait au plus toutes les 10 minutes.

**Trois autres pièges.** Dans le conteneur strict, Winsock ne démarre pas sans le droit `registryRead`, et un programme en Go n'ouvre alors plus aucun fichier : ce droit est donné. Donner un dossier de travail avec le droit de traverser, hérité par les fichiers, permet d'y *exécuter* un fichier : il n'est donné qu'aux dossiers. Un lanceur tué part avant son moteur, dont les fichiers restent ouverts un instant et le dossier ne s'efface pas : c'est donc le moteur qu'on arrête, et le lanceur le suit.

**Répétition d'une installation et d'une mise à jour**, même machine, sans droits d'administrateur (`TestRealSetupPrograms`, à la demande) : deux vrais fichiers d'installation, lus comme des archives et jamais exécutés, dans un dossier temporaire au nom accentué, le serveur de l'archive à la place du service. Il s'installe, crée sa base et répond ; une mise à jour déclarée en échec revient à l'ancienne version, qui répond de nouveau ; une mise à jour réussie répond dans la nouvelle. Le gestionnaire de services et les droits ne sont pas dans cet essai.

**La fenêtre**, même machine, avec un faux PC derrière elle (rien n'est installé) : parcours à la souris et au clavier de l'installation, des dossiers, du NAS (mauvaise adresse, mot de passe refusé), de l'échec et de la désinstallation (`flow_windows_test.go`) ; les seize pages regardées en français et en anglais, à 100, 150 et 200 %. Un pas de lumière du dessin coûte 15 à 48 ms à 100 % et 45 ms à 150 %, machine occupée ; il y en a une centaine par installation. Le choix d'un dossier par la boîte de Windows et un vrai lecteur d'écran n'ont pas été essayés.

**Première vraie installation** (22 décembre, au soir ; PC portable Acer, i5-12450H, RTX 4060, Windows 11 Famille 26300 ; versions `1.5.0-essai.4` puis `essai.5`, non signées, lancées depuis le disque et non téléchargées). L'installation crée les deux services, les deux règles de pare-feu (réseau privé, liées au service), les raccourcis et l'entrée « Applications installées ». `essai.5` posé par-dessus par sa fenêtre garde le compte et la bibliothèque. Dans le service : la carte est reconnue ; un film HEVC 10 bits 1080p est converti par NVDEC et NVENC, FFmpeg dans son conteneur, premier segment en 0,68 s (une mesure, film de synthèse de 40 s). Deux défauts que seul le service pouvait montrer :

- **FFmpeg n'y démarrait pas dans son conteneur** (`0xc0000142`), et tournait donc sans isolation, avec un avertissement. Ses bibliothèques chargent `user32.dll`, qui rejoint le bureau du parent ; celui que Windows crée pour un service n'est ouvert qu'à son compte. Le conteneur reçoit maintenant le droit de le rejoindre (`appbox/desktop_windows.go`), sans le presse-papiers ni l'écran. `TestDesktopOfAService` refait ce bureau sans droits d'administrateur.
- **Un dossier ouvert dans un dossier fermé** (`C:\Users\<nom>\Vidéos`) était accepté, mais ses films jamais analysés : `filepath.EvalSymlinks` lit chaque dossier du chemin. Quand il est refusé, Windows donne lui-même le chemin réel (`storage.RealPath`). Sans cela, la vérification des liens à l'ajout d'un dossier était sautée.

**Désinstallation avec les données**, même machine, le même soir : services, règles de pare-feu, raccourcis, entrée des applications, source de journal et `%ProgramData%\ProtoFlix` sont partis ; le désinstallateur attend le prochain démarrage de Windows, comme prévu. Est resté `C:\Windows\ServiceProfiles\ProtoFlix`, le profil vide du compte du service, que Windows tenait encore. L'effacement est maintenant réessayé pendant 3 secondes ; s'il reste, il est sans effet et resservira à une réinstallation.

**Réinstallation avec l'icône** (`1.5.0-essai.6`), même machine, sans redémarrage entre les deux : le service répond, l'icône se lance dans la session, sans droits d'administrateur. Sa mémoire, relevée une fois au repos, machine occupée par ailleurs : 20 à 26 Mo occupés, 50 à 54 Mo réservés, dont 32 Mo que la bibliothèque standard de Go réserve pour sa cryptographie et que l'icône n'utilise pas. Pas encore essayés en vrai : arrêter, démarrer et redémarrer le serveur depuis son menu.

**Relecture et assemblage avec la 1.5.0** (23 décembre, même machine, processeur à 65-100 % et 1 à 3 Go de mémoire libre). Depuis la 1.5.0, le serveur entre dans un job à lui, qui arrête les moteurs s'il est tué (`mediaexec.EndWithServer`). La documentation de Windows réserve l'emboîtement aux jobs sans limites d'interface, et celui d'un moteur en a : l'essai montre que cela marche quand le moteur *naît* dans son job. `TestKilledServerLeavesNoEngine` lance le vrai serveur, vérifie que ses moteurs sont confinés, le tue, vérifie qu'ils sont partis et qu'il redémarre : 6 réussites de suite, 7,6 à 22,8 s selon la charge. Trois défauts corrigés à la relecture, sans essai sur une vraie installation :

- après une mise à jour coupée puis finie par la reprise, la suivante serait revenue, en cas d'échec, à la version d'avant et non à celle en service (Linux aussi) ;
- une réparation dont les fichiers ne se posent pas laissait le serveur arrêté ;
- un retour en arrière fait par l'installateur laissait Windows ne plus relancer le serveur après une panne, jusqu'au passage suivant de `ProtoFlixUpdate`.

**Tests de l'assemblage.** Windows, même machine : mises à jour, plateforme, modules, scanner, stockage, TV en direct, bibliothèque, analyse, installateur, icône, programme serveur et application. Trois tests de l'application (`TestBackupThenRestoreOnANewMachine`, `TestSecondCoordinatorIsRefused`, `TestReverseConnection`) ont dépassé leurs délais ou échoué processeur plein, puis réussi trois fois de suite seuls. FFmpeg confiné (`TestConfinedEngines`) passe. Linux, sur Zetta (i5-2450M, Debian 13, compte ordinaire, programmes construits sur le PC) : les quinze paquets touchés passent, modules sous Landlock compris. Le reste de la suite n'a pas été relancé.

**FFmpeg à reconstruire** : celui des versions d'essai date du 11 décembre et ne connaît pas `-pf_reserve` (correctif 0102). `TestConfinedReserveOnARealCard` ne peut donc pas tourner avec lui.

## Conséquences

- (+) Un même code pose une version, à l'installation comme à la mise à jour.
- (+) FFmpeg perd le réseau, la base et les films sous Windows aussi.
- (−) Le changement de version garde deux versions sur le disque pendant la mise à jour, environ 200 Mo de plus.
- (−) L'installateur maison est à maintenir, et n'est pas un MSI.
- (−) Sans certificat, chaque nouvel utilisateur voit l'avertissement de SmartScreen.

## État

Tout est écrit, installé une fois et mis à jour une fois par la fenêtre. **Pas encore essayé** :

1. Un module externe dans le service (aucun n'est publié pour Windows), et D3D11VA dans la session 0.
2. Donner la lecture d'un dossier par la fenêtre et la boîte de Windows : l'essai l'a donnée par `icacls`.
3. La page vue d'un autre appareil sur un réseau privé, et invisible sur un réseau public.
4. Arrêt par `Stop-Service`, extinction de Windows, relance après une panne.
5. Mise à jour en un clic depuis l'interface, retour en arrière, coupure pendant la mise à jour.
6. Partage d'un vrai NAS : ouverture, perte, retour, mot de passe changé.
7. Désinstallation en gardant les données, puis réinstallation avant redémarrage. L'icône dans plusieurs sessions à la fois.
8. SmartScreen et antivirus sur un fichier téléchargé, non signé.
9. Arrêter, redémarrer et quitter sans question de Windows, et le raccourci du bureau (27 décembre : tests automatiques seulement).
9. Windows 10, une carte AMD, une carte Intel.

Avant de publier : le certificat Authenticode ou l'acceptation de l'avertissement ; les sources des bibliothèques MSYS2 liées à FFmpeg (GPL), sans lesquelles `publish.sh` refuse ; une nouvelle construction de FFmpeg depuis ses épingles du jour.
