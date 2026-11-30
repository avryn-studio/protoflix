<!-- translated from docs/operations/ssh.md sha256:19576f97c903ab93cfe8f70b7dc1da33825d8958618eef6630b269d4a8d03a13 -->
# Running the server over SSH

Everything is done from a terminal on the server's machine, over SSH for instance. ProtoFlix has no command to start or stop itself: that is systemd's job (`.deb` package or archive) or Docker's. The `protoflix` program is for upkeep: backups, migrations, modules, a forgotten password.

## Start, stop, follow

With the package or the archive, the service is called `protoflix`:

```bash
systemctl status protoflix          # is it running? since when?
sudo systemctl restart protoflix    # restart it
sudo systemctl stop protoflix       # stop it
sudo systemctl start protoflix      # start it
journalctl -u protoflix -f          # follow its log live
```

With Docker, from the folder of the `compose.yaml` file; the server's service is called `server`:

```bash
docker compose ps                   # the containers and their state
docker compose restart server       # restart it
docker compose stop server          # stop it
docker compose start server         # start it
docker compose logs -f server       # follow its log live
```

## The protoflix commands

`protoflix help` lists them all:

| Command | What it does |
| --- | --- |
| `protoflix migrate status` | The database migrations: applied or pending. |
| `protoflix migrate up` | Applies the pending ones, after a backup. The service does it by itself when it starts. |
| `protoflix backup create [-o file]` | A consistent copy of the database, with the server running. By default in `backups/` of the data folder. |
| `protoflix backup verify <file>` | Checks a backup's integrity. |
| `protoflix backup restore <file>` | Replaces the database with the backup, **server stopped**; the old one is kept beside it. |
| `protoflix module install <file>` | Installs a module from a file, **server stopped**. |
| `protoflix account reset-password <email>` | A one-time code to choose a new password, administrator included. The server keeps running. |
| `protoflix config check` | Checks the configuration and prints it, secrets masked. |
| `protoflix version` | The version and its build. |

### With the package or the archive

The commands work on the service's data folder (`/var/lib/protoflix`), which is set in `/etc/protoflix/protoflix.env`. Run them under the service's account, with its settings loaded:

```bash
sudo -u protoflix sh -c 'set -a; . /etc/protoflix/protoflix.env; protoflix backup create'
sudo -u protoflix sh -c 'set -a; . /etc/protoflix/protoflix.env; protoflix migrate status'
sudo -u protoflix sh -c 'set -a; . /etc/protoflix/protoflix.env; protoflix config check'
```

Without these settings, version 0.1.0 would look for the database in a `data` folder next to you. From the next version on, the commands read the file by themselves and `sudo -u protoflix protoflix backup create` is enough; the form above works in both cases. `account reset-password` already reads it:

```bash
sudo protoflix account reset-password your@address
```

For a restore, stop the service first:

```bash
sudo systemctl stop protoflix
sudo -u protoflix sh -c 'set -a; . /etc/protoflix/protoflix.env; protoflix backup restore /var/lib/protoflix/backups/protoflix-YYYYMMDDTHHMMSSZ.db'
sudo systemctl start protoflix
```

### With Docker

The container already has its settings. With the server running, the command goes through `exec`:

```bash
docker compose exec server protoflix backup create
docker compose exec server protoflix account reset-password your@address
docker compose exec server protoflix version
```

With the server stopped, it goes through a throwaway container, which takes the same volumes:

```bash
docker compose stop server
docker compose run --rm server backup restore /var/lib/protoflix/backups/protoflix-YYYYMMDDTHHMMSSZ.db
docker compose start server
```

## Going further

- Backup, restore and updates in detail: [Back up and update](backup-restore-upgrade.md).
- Settings, folders and the service: [Install and configure](deployment.md).
