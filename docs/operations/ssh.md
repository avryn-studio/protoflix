# Piloter le serveur en SSH

Tout se fait depuis un terminal sur la machine du serveur, en SSH par exemple. ProtoFlix n'a pas de commande pour se démarrer ou s'arrêter : c'est le travail de systemd (paquet `.deb` ou archive) ou de Docker. Le programme `protoflix`, lui, sert aux gestes d'entretien : sauvegarde, migrations, modules, mot de passe oublié.

## Démarrer, arrêter, suivre

Avec le paquet ou l'archive, le service s'appelle `protoflix` :

```bash
systemctl status protoflix          # il tourne ? depuis quand ?
sudo systemctl restart protoflix    # le relancer
sudo systemctl stop protoflix       # l'arrêter
sudo systemctl start protoflix      # le démarrer
journalctl -u protoflix -f          # suivre son journal en direct
```

Avec Docker, depuis le dossier du fichier `compose.yaml` ; le service du serveur s'appelle `server` :

```bash
docker compose ps                   # les conteneurs et leur état
docker compose restart server       # le relancer
docker compose stop server          # l'arrêter
docker compose start server         # le démarrer
docker compose logs -f server       # suivre son journal en direct
```

## Les commandes de protoflix

`protoflix help` les liste toutes :

| Commande | Ce qu'elle fait |
| --- | --- |
| `protoflix migrate status` | Les migrations de la base : appliquées ou en attente. |
| `protoflix migrate up` | Applique celles en attente, après une sauvegarde. Le service le fait seul à son démarrage. |
| `protoflix backup create [-o fichier]` | Une copie cohérente de la base, serveur allumé. Par défaut dans `backups/` du dossier de données. |
| `protoflix backup verify <fichier>` | Vérifie l'intégrité d'une sauvegarde. |
| `protoflix backup restore <fichier>` | Remplace la base par la sauvegarde, **serveur arrêté** ; l'ancienne est gardée à côté. |
| `protoflix module install <fichier>` | Installe un module depuis un fichier, **serveur arrêté**. |
| `protoflix account reset-password <email>` | Un code à usage unique pour choisir un nouveau mot de passe, administrateur compris. Le serveur reste allumé. |
| `protoflix config check` | Vérifie la configuration et l'affiche, secrets masqués. |
| `protoflix version` | La version et sa construction. |

### Avec le paquet ou l'archive

Les commandes travaillent sur le dossier de données du service (`/var/lib/protoflix`), qui est indiqué dans `/etc/protoflix/protoflix.env`. Lancez-les sous le compte du service, réglages chargés :

```bash
sudo -u protoflix sh -c 'set -a; . /etc/protoflix/protoflix.env; protoflix backup create'
sudo -u protoflix sh -c 'set -a; . /etc/protoflix/protoflix.env; protoflix migrate status'
sudo -u protoflix sh -c 'set -a; . /etc/protoflix/protoflix.env; protoflix config check'
```

Sans ces réglages, la version 0.1.0 chercherait la base dans un dossier `data` à côté de vous. À partir de la version suivante, les commandes lisent le fichier d'elles-mêmes et `sudo -u protoflix protoflix backup create` suffit ; la forme ci-dessus marche dans les deux cas. `account reset-password` le lit déjà :

```bash
sudo protoflix account reset-password votre@adresse
```

Pour une restauration, arrêtez d'abord le service :

```bash
sudo systemctl stop protoflix
sudo -u protoflix sh -c 'set -a; . /etc/protoflix/protoflix.env; protoflix backup restore /var/lib/protoflix/backups/protoflix-AAAAMMJJTHHMMSSZ.db'
sudo systemctl start protoflix
```

### Avec Docker

Le conteneur a déjà ses réglages. Serveur allumé, la commande passe par `exec` :

```bash
docker compose exec server protoflix backup create
docker compose exec server protoflix account reset-password votre@adresse
docker compose exec server protoflix version
```

Serveur arrêté, elle passe par un conteneur éphémère, qui reprend les mêmes volumes :

```bash
docker compose stop server
docker compose run --rm server backup restore /var/lib/protoflix/backups/protoflix-AAAAMMJJTHHMMSSZ.db
docker compose start server
```

## Pour aller plus loin

- La sauvegarde, la restauration et les mises à jour en détail : [Sauvegarder et mettre à jour](backup-restore-upgrade.md).
- Les réglages, les dossiers et le service : [Installer et configurer](deployment.md).
