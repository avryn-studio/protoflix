# ADR 0070 — Sauvegarde chiffrée hors site

- Statut : proposé (2026-12-21). Décidée par le propriétaire (feuille de route, priorité haute). Première tranche faite : dossier et stockage compatible S3. La destination « serveur d'un proche » est seulement conçue (§ 7).
- Complète : ADR 0019 (base SQLite), 0024 (données des modules), 0050 (liens entre serveurs), 0066 (clé d'installation).

## Contexte

`protoflix backup create` copie la base, à la main, dans `DATA_DIR/backups/`. La copie meurt donc avec le disque, elle n'est pas chiffrée, et elle ne contient ni `protoflix.key`, sans laquelle les secrets de la base sont perdus, ni les données des modules, que l'ADR 0024 veut dans les sauvegardes.

Une sauvegarde hors site contient tout : empreintes des mots de passe, historique, comptes, clé des secrets. Elle part chez un tiers ou sur un disque qu'on peut perdre. Elle doit donc être illisible pour qui la trouve, et le rester après le vol des identifiants du stockage.

## Décision

### 1. Ce qui entre, ce qui n'entre pas

Une archive par sauvegarde : une copie cohérente de la base (`VACUUM INTO`, puis `integrity_check`) et le reste de `DATA_DIR`. **On liste ce qu'on exclut, pas ce qu'on prend** : un nouveau fichier de `DATA_DIR` est sauvegardé d'office, et l'oublier dans la liste coûte de la place, pas des données.

| Dedans | Dehors |
|---|---|
| la base, `protoflix.key`, `push-install.key` et son histoire | **les médias**, espaces privés (`PRIVATE_DIR`) compris |
| les modules : programmes signés, état et données | les torrents en cours, la copie des données d'avant mise à jour |
| les sous-titres gardés, les plans du studio, le reste de `DATA_DIR` | caches, conversions, téléchargements, journaux, exports, mises à jour, copies locales |

Les programmes des modules sont gardés : sans eux, un module restauré serait en panne jusqu'à sa réinstallation. L'interface dit que les médias ne sont pas sauvegardés. `/etc/protoflix/protoflix.env` n'est pas dans `DATA_DIR` : le guide dit de le copier à part.

Un fichier illisible est sauté, compté, nommé dans le journal, et le nombre se voit dans la gestion. La base et `protoflix.key` ne se sautent pas : sans elles, la sauvegarde échoue.

### 2. La clé

**Une clé de récupération, que la personne garde, et une clé publique, que le serveur garde.** Le serveur sait fermer une sauvegarde, pas l'ouvrir.

- La clé de récupération est faite de 160 bits au hasard, écrits en base32 de Crockford avec 20 bits de contrôle (une faute de frappe est vue) : `PFR1-XXXX-XXXX-…`, neuf groupes de quatre.
- **Le navigateur la tire** (`crypto.getRandomValues`, permis aussi en HTTP à la maison), l'affiche, propose de la copier ou de l'enregistrer, et fait retaper son dernier groupe. Il l'envoie au serveur comme un mot de passe : le serveur en tire la clé publique X25519 (HKDF-SHA256, puis X25519) et l'oublie. **L'API ne rend jamais la clé**, même une fois, et aucun journal ne la voit.
- La clé publique est dans la base. Son identifiant (8 premiers octets de son SHA-256) est montré dans la gestion et écrit en tête de chaque sauvegarde : on sait quelle clé ouvre quel fichier.
- **Clé perdue, sauvegardes illisibles**, par nous aussi. L'interface le dit à la création et sur la page ensuite. « Vérifier ma clé » compare une clé saisie avec celle du serveur.
- Poser une clé, ajouter ou modifier une destination demande le mot de passe de l'administrateur : une session volée ne doit pas suffire à emporter la base.

**Écarté** : une clé symétrique dans `DATA_DIR` (qui vole le serveur lit aussi les anciennes copies, donc les comptes supprimés depuis) ; une phrase choisie par la personne (trop souvent faible, face à une attaque hors ligne) ; la clé affichée par le serveur (elle passerait par l'API).

### 3. Rotation

Une nouvelle clé remplace l'ancienne pour les sauvegardes à venir. Les copies déjà faites ne sont pas rechiffrées : le serveur ne peut pas les ouvrir. L'ancienne clé reste donc à garder jusqu'à ce que la rotation des copies les ait toutes effacées ; l'interface le dit. Clé volée : en poser une nouvelle, puis effacer les anciennes copies.

`protoflix secrets rotate` (la clé des secrets) ne touche pas à la clé de récupération. Il rescelle la clé secrète S3, comme les autres secrets de la base.

### 4. Le format

Fichier `protoflix-<serveur>-<date UTC>.pfbackup`. Tout vient de la bibliothèque standard de Go (`crypto/hpke`, `crypto/ecdh`, `crypto/aes`, `crypto/hkdf`, `archive/tar`, `compress/gzip`).

```
"PROTOFLIX-BACKUP" (16) | version = 1 (1) | identifiant de clé (8) | clé du fichier scellée (80)
puis des morceaux : AES-256-GCM(65 536 octets de clair au plus) + 16 octets d'étiquette
```

- **La clé du fichier** : 32 octets au hasard, scellés par HPKE (RFC 9180 : DHKEM X25519, HKDF-SHA256, AES-256-GCM), avec les 25 octets de tête dans `info`.
- **Les morceaux** : clé tirée de la clé du fichier et du SHA-256 de l'en-tête (HKDF). Le nonce est le numéro du morceau sur 11 octets, puis 1 pour le dernier morceau, 0 sinon (construction STREAM, celle d'age). Un morceau changé, déplacé, retiré, ou une fin coupée, se voit.
- **Dedans** : un tar compressé par gzip (pas de zstd dans la bibliothèque standard). D'abord `manifest.json` (format, date, version du serveur, version du schéma, système), puis `data/…`.

Tout se lit et s'écrit par flux : la mémoire ne dépend pas de la taille de la base.

**Ce que ce chiffrement ne dit pas : qui a fait le fichier.** Qui connaît la clé publique peut fabriquer une archive. Elle n'est que dans la base, et le fichier n'en montre que l'empreinte. L'extraction reste donc prudente : chemins bornés par `os.Root`, ni lien ni fichier spécial.

### 5. Les destinations et le déroulement

1. L'archive chiffrée est d'abord écrite entière dans `DATA_DIR/backups/`, puis envoyée à chaque destination. La copie en clair de la base est effacée avant l'envoi. **Rien ne quitte la machine en clair.** Il faut la place de deux bases ; sinon la sauvegarde s'arrête avant de commencer (`server_disk_full`).
2. **Dossier** (disque branché, partage monté) : écrit sous un nom `.partial`, relu et comparé par SHA-256, puis renommé. Un fichier témoin posé à l'ajout dit que le bon disque est là : s'il manque, la sauvegarde échoue (`folder_not_mounted`) au lieu de remplir le disque du système sous un point de montage vide.
3. **S3** : signature v4 écrite à la main. Un seul envoi jusqu'à 64 Mio, en morceaux au-delà, chacun signé avec son SHA-256 : le stockage refuse un morceau abîmé en route. Un objet n'apparaît que terminé. Un envoi interrompu est annulé. Sa taille est relue dans la liste. HTTPS exigé, sauf vers une adresse du réseau local. Les redirections sont refusées.
4. **Les anciennes copies ne sont effacées qu'après une réussite**, au-delà du nombre choisi (7 d'office), et seulement celles de ce serveur : deux serveurs peuvent partager un dossier. Une sauvegarde interrompue ou ratée ne remplace donc jamais une bonne.

Chaque jour ou chaque semaine, à l'heure choisie (4 h d'office), à l'heure de la machine. Un serveur éteint à cette heure rattrape au démarrage. La sauvegarde est une tâche durable (ADR 0006) : trois essais, à 15 minutes d'écart, qui ne reprennent que les destinations en échec. Après le troisième, l'administrateur reçoit la notification « tâche abandonnée » que ses applications montrent déjà (ADR 0034), l'accueil de la gestion le dit, et la page donne la raison, le nombre d'échecs de suite et la dernière réussite. Le lendemain, on recommence.

Un voleur qui tient le serveur tient aussi la clé d'accès au stockage, et peut effacer les copies. Le guide conseille le versionnage ou le verrou d'objets du stockage ; ProtoFlix ne peut pas s'en protéger seul.

### 6. Restaurer

Sur une machine neuve, serveur arrêté :

```
protoflix backup fetch -s3 https://hôte/bucket/préfixe      # liste, puis télécharge
protoflix backup restore protoflix-….pfbackup
```

La clé est demandée au clavier, ou lue dans un fichier (`-key-file`), jamais en argument : la liste des processus la montrerait. L'archive est **ouverte et vérifiée jusqu'au dernier octet dans un dossier à part**, la base passe `integrity_check`, et son schéma doit être connu de ce programme. Alors seulement les fichiers prennent leur place, et ceux d'avant vont dans `before-restore-<date>` (3 gardés). Une erreur en route remet tout comme avant. Une mauvaise clé, un fichier abîmé ou coupé ne touchent à rien.

Le serveur restauré a la **même identité** que l'ancien (clé d'installation) : les deux ne doivent pas tourner ensemble.

### 7. Le serveur d'un proche (conçu, pas fait)

Un lien (ADR 0050) porterait une permission de plus, « garder mes sauvegardes », donnée par celui qui prête la place, avec un quota (20 Gio d'office).

- Trois routes signées comme les autres requêtes du lien, donc aussi par le perçage (ADR 0052) : déposer par morceaux de 8 Mio avec reprise, lister, reprendre un fichier. Le proche range les fichiers dans `DATA_DIR/kept-backups/<lien>/`, hors de ses propres sauvegardes, sans quoi deux proches se grossiraient l'un l'autre sans fin.
- **Le proche ne lit rien** : il a le fichier chiffré, pas la clé.
- **L'effacement se fait chez le proche**, au-delà d'un nombre convenu et jamais avant 7 jours : un serveur volé ne peut pas vider ses copies à distance. C'est ce que S3 n'offre qu'avec un réglage.
- **Restaurer sans l'ancien serveur** : la clé d'installation est morte avec lui, donc le lien aussi. Le proche télécharge le fichier depuis sa gestion et le remet à la personne. Pas de code de reprise en ligne : ce serait une seconde clé à perdre.
- Le lien révoqué, le proche garde les copies 30 jours, puis les efface.

## Conséquences

- Aucune dépendance de plus.
- Sans la clé, rien n'est récupérable : c'est voulu, et c'est le risque principal. D'où le dernier groupe à retaper et « Vérifier ma clé ».
- Chaque sauvegarde est complète : pas de sauvegarde incrémentale. Une base se compte en centaines de Mio, et des copies indépendantes sont plus sûres. À revoir si des modules gardent des Gio.
- Le serveur ne peut pas relire ses propres copies. `protoflix backup verify <fichier>`, avec la clé, le fait ; un essai de restauration reste le seul vrai contrôle.
