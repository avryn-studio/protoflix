# Installer ProtoFlix sous Windows

> **En préparation.** Aucune version publiée de ProtoFlix ne contient encore l'installateur Windows. Ce guide décrit ce qui sera fourni avec la première ; l'installation n'a été essayée que sur un seul PC.

ProtoFlix s'installe comme un service : il démarre avec Windows, avant même que quelqu'un ouvre sa session, et continue quand la fenêtre du navigateur est fermée.

## Ce qu'il faut

- Windows 10 (version 1809 ou plus récente) ou Windows 11, en 64 bits (x86-64). Les PC ARM et Windows Server ne sont pas pris en charge.
- Un compte administrateur sur le PC, pour l'installation seulement.
- Environ 1 Go libre sur le disque de Windows, plus la place des affiches et des conversions.
- Pour convertir avec la carte graphique : son pilote habituel, à jour.

Rien d'autre n'est à installer : ProtoFlix apporte sa base de données et son FFmpeg.

## Télécharger et vérifier

Le fichier s'appelle `protoflix-<version>-windows-amd64-setup.exe`. Il se trouve dans `https://updates.protoflix.club/stable/<version>/`, avec `SHA256SUMS`, la liste des empreintes.

**Vérifiez-le avant de le lancer.** L'installateur n'est pas signé par un certificat reconnu de Windows : c'est donc cette vérification qui prouve que le fichier est le bon. Dans PowerShell, depuis le dossier des téléchargements, avec le numéro de votre version :

```powershell
Get-FileHash .\protoflix-<version>-windows-amd64-setup.exe -Algorithm SHA256
```

L'empreinte affichée doit être celle de la même ligne dans `SHA256SUMS` (majuscules ou minuscules, peu importe). Si elle diffère, n'ouvrez pas le fichier et téléchargez-le de nouveau.

Pour vérifier aussi que `SHA256SUMS` vient bien du projet, il faut `openssl` (Git pour Windows l'apporte) : la commande est dans [Sauvegarde, restauration et mises à jour](backup-restore-upgrade.md), « Provenance des binaires ».

## Les avertissements de Windows

- **« Windows a protégé votre ordinateur »** (SmartScreen) : Windows ne connaît pas l'éditeur. Si l'empreinte est bonne, cliquez sur **Informations complémentaires**, puis **Exécuter quand même**.
- **« Éditeur inconnu »** : la demande d'autorisation qui suit le dit aussi. Répondez **Oui**.
- **Smart App Control** : s'il est actif, il **bloque** l'installateur, et aucun bouton ne permet de passer outre. On le trouve sur certaines installations neuves de Windows 11, dans **Sécurité Windows**, **Contrôle des applications et du navigateur**. Nous ne vous conseillons pas de l'éteindre pour ProtoFlix : c'est une protection de tout le PC, et selon la version de Windows elle ne se rallume pas sans réinstaller. Installez plutôt ProtoFlix sur une autre machine, ou avec Docker.

## Installer

1. Lancez le fichier et acceptez la demande d'autorisation. La fenêtre de ProtoFlix s'ouvre ; cliquez sur **Installer**.
2. L'installateur pose les fichiers, crée le service, ouvre le pare-feu pour le réseau privé, puis attend que le serveur réponde. La fenêtre montre où il en est.
3. À la fin, elle affiche le **code d'installation**. **Ouvrir ProtoFlix** ouvre la page où créer le premier compte, avec le code déjà copié, prêt à coller : voir les [premiers pas](../guide/first-steps.md). Elle prévient aussi si votre réseau est classé « public ».
4. **Choisir mes dossiers** montre à ProtoFlix où sont vos films, sur ce PC ou sur un NAS. Vous pourrez le faire plus tard.

ProtoFlix est ensuite sur le bureau, dans le menu Démarrer, à côté de l'horloge, ou à l'adresse `http://localhost:8097` sur ce PC.

## L'icône près de l'horloge

Le triangle rouge près de l'horloge dit que le serveur est en marche ; il devient gris quand le serveur est arrêté. Un clic ouvre ProtoFlix. Un clic droit propose d'ouvrir vos dossiers et votre NAS, de redémarrer ou d'arrêter le serveur. La personne qui a installé ProtoFlix le fait sans autre question ; pour un autre compte du PC, Windows demande un administrateur. Ouvrir un dossier ou un NAS en demande toujours un.

**Vous ne la voyez pas ?** Windows 11 range les nouvelles icônes derrière la petite flèche, à gauche de l'horloge. Faites-la glisser jusqu'à la barre des tâches pour l'y garder.

**Quitter ProtoFlix** arrête le serveur, puis retire l'icône : plus rien ne tourne, et la TV et le téléphone ne trouvent plus vos films. Le raccourci **ProtoFlix**, sur le bureau et dans le menu Démarrer, relance le serveur et ouvre la page. Le serveur repart aussi avec Windows.

**Masquer l'icône** laisse le serveur en marche. Elle revient à l'ouverture de la session suivante. Pour ne plus l'avoir du tout : **Paramètres**, **Applications**, **Démarrage**, puis éteignez **ProtoFlix**.

Le code change à chaque démarrage du serveur, et seuls les administrateurs du PC peuvent le lire. Pour le relire, dans PowerShell **ouvert en administrateur** (clic droit sur le menu Démarrer, **Terminal (administrateur)**) :

```powershell
Get-Content "$env:ProgramData\ProtoFlix\data\setup-code"
```

Pour installer sans fenêtre ni question, depuis un PowerShell administrateur :

```powershell
Start-Process .\protoflix-<version>-windows-amd64-setup.exe /quiet -Wait
```

## Joindre le serveur depuis la TV et le téléphone

L'installateur ouvre le pare-feu **sur les réseaux privés seulement**. Or Windows range souvent un nouveau réseau parmi les réseaux publics : la TV et le téléphone ne trouvent alors pas le serveur.

Pour le changer : **Paramètres**, **Réseau et Internet**, puis votre connexion (**Ethernet**, ou **Wi-Fi** puis les propriétés du réseau), et **Réseau privé**. Faites-le seulement pour le réseau de la maison, jamais pour celui d'un hôtel ou d'un café.

Un autre pare-feu, venu avec un antivirus, a ses propres règles : autorisez-y le port TCP 8097.

Le port 8097 ne doit pas être ouvert tel quel sur Internet : voir « Exposition à distance » dans [Déploiement](deployment.md).

## Donner accès à vos dossiers

Le service a son propre compte, `NT SERVICE\ProtoFlix`, qui n'a pas de mot de passe. Il lit d'habitude les dossiers des disques de données, mais pas ceux de votre profil (**Vidéos**, **Bureau**, **Téléchargements**), ni ceux que vous avez fermés.

Pour lui ouvrir un dossier, lancez **ProtoFlix - Dossiers et NAS** depuis le menu Démarrer, puis **Un dossier de ce PC** :

- **Lire seulement** suffit pour tout regarder ;
- **Lire et ranger** permet aussi d'y déposer des téléchargements, et d'y supprimer un film quand vous le demandez.

Ces dossiers sont proposés en premier quand vous créez une bibliothèque. **Retirer** referme l'accès ; vos fichiers ne bougent pas. La fenêtre refuse les dossiers trop larges, comme Windows ou tout votre profil. La même page arrête et relance le serveur.

En ligne de commande, dans un terminal administrateur (`RX` pour lire, `M` pour ranger aussi) :

```powershell
icacls "D:\Films" /grant "NT SERVICE\ProtoFlix:(OI)(CI)RX"
```

La commande ajoute ce droit et ne touche pas aux autres. Pour le retirer : `icacls "D:\Films" /remove "NT SERVICE\ProtoFlix"`. Un dossier ouvert ainsi ne figure pas dans la fenêtre.

**Un disque USB.** ProtoFlix surveille les dossiers de ses bibliothèques : Windows peut donc dire que le disque est utilisé quand vous voulez l'éjecter. Arrêtez d'abord le service (`Stop-Service ProtoFlix`), éjectez le disque, puis relancez-le (`Start-Service ProtoFlix`).

## Les films sur un NAS

**Une lettre comme `Z:` ne marche pas** : elle appartient à votre session, et le service ne la voit pas. Donnez plutôt le partage par son nom : **ProtoFlix - Dossiers et NAS** dans le menu Démarrer, puis **Un NAS**. La fenêtre demande l'adresse (`\\nas\films`), le nom et le mot de passe d'un compte **du NAS**, et les essaie.

Le serveur ouvre le partage dans la minute, sans redémarrer, puis de lui-même à chaque démarrage et après une coupure. Ajoutez ensuite la bibliothèque sous le même nom, `\\nas\films`.

En ligne de commande, dans un terminal administrateur :

```powershell
& "$env:ProgramFiles\ProtoFlix\protoflix.cmd" share add \\nas\films
```

- Voir les partages : `& "$env:ProgramFiles\ProtoFlix\protoflix.cmd" share list`
- En retirer un : `& "$env:ProgramFiles\ProtoFlix\protoflix.cmd" share remove \\nas\films`

**Le mot de passe du NAS n'est pas dans les sauvegardes de ProtoFlix.** Windows le chiffre pour ce PC seulement, dans `C:\ProgramData\ProtoFlix\shares.json`. Après une restauration, ou sur un autre PC, ajoutez le partage de nouveau.

Créez de préférence sur le NAS un compte réservé à ProtoFlix, qui n'a que le droit de lire. Un partage n'est pas surveillé : les nouveaux fichiers arrivent au passage quotidien, ou quand vous lancez un scan.

## Où sont les choses

| Emplacement | Contenu |
|---|---|
| `C:\Program Files\ProtoFlix` | Le programme, un dossier par version |
| `C:\ProgramData\ProtoFlix\protoflix.env` | Vos réglages, gardés lors des mises à jour |
| `C:\ProgramData\ProtoFlix\shares.json` | Les partages du NAS et leurs mots de passe, chiffrés pour ce PC |
| `C:\ProgramData\ProtoFlix\folders.json` | La liste des dossiers ouverts à ProtoFlix |
| `C:\ProgramData\ProtoFlix\data` | La base, les clés, les affiches et les journaux |

Le dossier `C:\ProgramData\ProtoFlix` est fermé aux autres comptes du PC : il faut un terminal ou un éditeur ouvert en administrateur. Ne donnez à personne le droit d'y lire : il contient les clés du serveur.

**Changer un réglage.** Ouvrez le fichier, écrivez une ligne `NOM=valeur` ([liste des réglages](deployment.md#2-configuration)), puis relancez le service :

```powershell
notepad "$env:ProgramData\ProtoFlix\protoflix.env"
```

```powershell
Restart-Service ProtoFlix
```

Si vous changez le port, la règle du pare-feu est à changer aussi.

## Quand ça ne va pas

- **Le service tourne-t-il ?** `Get-Service ProtoFlix`. Après une panne, Windows le relance seul.
- **Le journal du serveur** est dans `C:\ProgramData\ProtoFlix\data\logs`.
- **S'il ne démarre pas**, la raison est dans l'**Observateur d'événements** de Windows : **Journaux Windows**, **Application**, source **ProtoFlix**. Ou, dans PowerShell :

```powershell
Get-WinEvent -FilterHashtable @{ LogName = 'Application'; ProviderName = 'ProtoFlix' } -MaxEvents 20 | Format-List TimeCreated, Message
```

**Le PC en veille ne sert plus rien.** Un PC qui s'endort coupe la lecture et disparaît pour la TV. Dans **Paramètres**, **Système**, **Alimentation**, mettez la mise en veille sur **Jamais** quand il est branché ; l'écran, lui, peut s'éteindre. Sur un portable, réglez aussi ce que fait la fermeture du capot.

## Mettre à jour

Comme sous Linux : en un clic dans **Gestion du serveur**, ou seul la nuit si vous l'avez choisi. Le serveur vérifie la signature de la nouvelle version, attend la fin des lectures, puis change. Si la nouvelle version ne répond pas, l'ancienne revient, avec la base d'avant. Aucune question de Windows n'apparaît.

Vous pouvez aussi lancer l'installateur de la nouvelle version par-dessus l'ancienne : vos données et vos réglages restent, et le retour en arrière est le même. Lancé avec la version déjà en place, il la répare. Il refuse d'installer une version plus ancienne.

## Désinstaller

Dans **Paramètres**, **Applications**, **Applications installées**, choisissez **ProtoFlix**, puis **Désinstaller**. La fenêtre demande quoi faire de vos comptes et de vos réglages : les garder (c'est le choix proposé) ou tout effacer. Le programme, les services et les règles du pare-feu partent ; le fichier du désinstallateur lui-même s'en va au prochain redémarrage de Windows. Gardées, vos données restent dans `C:\ProgramData\ProtoFlix`, et une nouvelle installation les retrouve.

Dans un terminal administrateur, sans fenêtre :

```powershell
Start-Process "$env:ProgramFiles\ProtoFlix\uninstall.exe" "uninstall /quiet" -Wait
```

Avec `/purge`, les données sont effacées aussi, **sans retour possible** :

```powershell
Start-Process "$env:ProgramFiles\ProtoFlix\uninstall.exe" "uninstall /quiet /purge" -Wait
```

Vos films ne sont jamais touchés. L'accès donné à vos dossiers se referme si vous effacez tout ; celui donné avec `icacls` reste.

## Venir d'un serveur lancé à la main

Si vous lanciez déjà `protoflix` vous-même sous Windows, vos comptes et vos lectures se reprennent en copiant son dossier de données, celui que donnait `PROTOFLIX_DATA_DIR` :

1. Arrêtez l'ancien serveur, et gardez son dossier : il reste votre copie de secours.
2. Installez ProtoFlix, **sans créer de compte**.
3. Dans un terminal administrateur, arrêtez le service, videz le dossier neuf et copiez l'ancien à sa place. Remplacez `D:\ancien` par le vôtre :

```powershell
Stop-Service ProtoFlix
```

```powershell
robocopy "D:\ancien" "$env:ProgramData\ProtoFlix\data" /MIR
```

```powershell
Start-Service ProtoFlix
```

`/MIR` efface dans le dossier neuf ce qui n'est pas dans l'ancien : vérifiez l'ordre des deux chemins avant de valider. Copiez **tout** le dossier : sans la clé `protoflix.key`, les mots de passe et les clés gardés dans la base sont perdus. Reportez ensuite vos réglages dans `protoflix.env`. Une bibliothèque nommée par une lettre de réseau (`Z:\Films`) est à redonner sous son nom `\\nas\films`.

## Ce qui diffère de Linux

- **Les modules externes** sont fermés pour l'instant s'il n'y a pas de version Windows signée. Ils le restent aussi si le PC ne peut pas les isoler ; le serveur dit alors pourquoi. Les fonctions livrées avec ProtoFlix ne sont pas concernées.
- **La conversion** tourne dans un espace isolé, sans réseau et sans accès à vos dossiers, comme sous Linux.
- **La surveillance** ne tient que le dossier de chaque bibliothèque : vous pouvez renommer et déplacer tout ce qu'il contient. Pour renommer un dossier placé au-dessus, arrêtez d'abord le service.
