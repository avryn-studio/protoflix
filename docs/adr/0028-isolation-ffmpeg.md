# ADR 0028 — FFmpeg isolé du serveur

- **Statut** : Accepté le 2026-11-07
- **Date** : 2026-11-07

## Contexte

FFmpeg et ffprobe décodent toute la journée des fichiers dont on ne sait rien, et leurs failles sont régulières. Ils tournaient sous le compte qui possède la base et la clé de secrets : une faille de décodeur valait la base, la clé et tous les comptes. La revue de sécurité du 2026-11-07 en fait un préalable à toute distribution publique.

`transcoder-hardening.md` envisageait un second compte système. Le service tourne avec `NoNewPrivileges` et sans capacités, il ne peut pas en changer. Il faudrait donc un service intermédiaire qui passe les descripteurs, avec ses droits et sa surface propres.

## Décision

**Chaque moteur passe par le lanceur du serveur**, `protoflix module-exec`, déjà écrit et testé pour les modules externes (ADR 0024). Il applique Landlock et un filtre seccomp à lui-même, puis devient FFmpeg, sous le même numéro de processus : signaux, arrêt et priorité ne changent pas.

Ce qu'un moteur garde :

- **Lecture** : ce qu'il faut pour fonctionner (`/usr`, `/lib`, certificats, polices, `/sys` pour le matériel), plus le descripteur du fichier ouvert par le serveur.
- **Écriture** : le dossier de sa tâche, seul. Sans dossier, un dossier vide.
- **Matériel** : les périphériques vidéo de la machine.
- **Réseau** : aucun pour un fichier ; les chaînes TV seules le gardent, c'est leur entrée.

Ce qu'il perd : `DATA_DIR`, donc la base et la clé ; les bibliothèques, hors le fichier reçu ; `/proc`, par où passe la mémoire du serveur ; les sockets pour un fichier, et les appels qui touchent d'autres processus.

Les essais de matériel du démarrage passent par le même lanceur. Ce qu'ils voient est donc ce que verra une vraie conversion.

`PROTOFLIX_ISOLATE_MEDIA=false` le coupe, en dernier recours.

## Limites à dire

- **Sans Landlock**, le filtre reste, donc pas de réseau ni d'accès aux autres processus, mais les fichiers du compte restent lisibles. C'est le cas du Pixel 6 (noyau 7.0 sans Landlock), et d'une image Docker sans `seccomp` adapté : le serveur l'écrit dans son journal au démarrage. Un second compte reste la réponse pour ces machines, s'il le faut un jour.
- **Une chaîne TV** garde le réseau : FFmpeg peut y joindre le réseau local, ce que la revue de sécurité notait déjà. Elle ne lit plus pour autant la base.
- **Le noyau reste exposé** : une faille du pilote vidéo ou du noyau sort de tout cela.
- Sur Windows, seul poste de développement, rien de cela ne s'applique.

## Sans Landlock : le service média (ajout du 2026-11-07)

Pour les noyaux sans Landlock, comme celui du Pixel 6, un **second compte** est possible malgré tout, sans donner de droit au serveur. `protoflix media-service` tourne sous son propre compte, dans sa propre unité. Le serveur lance `protoflix media-run` à la place de FFmpeg. Ce client passe au service, par `SCM_RIGHTS`, ses sorties, le fichier ouvert et le dossier de la tâche, puis relaie les signaux (arrêt, pause, reprise) et rend le code de sortie. Pour le reste du serveur, rien ne change : c'est toujours un processus qu'il arrête, met en pause et dont il lit les sorties. La priorité suit celle du client.

- Le service n'atteint le dossier de la tâche que par le descripteur reçu. Les dossiers au-dessus restent fermés à son compte, et seul celui de la tâche est ouvert en écriture à tous, sous un parent qui ne l'est pas.
- Il ne lance que les moteurs qu'on lui a donnés, et n'accepte que les comptes listés (`--allow`).
- Les moteurs y sont confinés comme ailleurs : filtre seccomp, Landlock là où il existe.
- La TV en direct reste lancée par le serveur, puisque le service n'a pas de réseau.
- **Limite** : les deux comptes doivent être des comptes système ordinaires. Avec `DynamicUser=`, systemd monte le dossier d'état du serveur pour son seul compte, et les moteurs ne peuvent rien y créer (`EOVERFLOW`). C'était le cas de l'unité d'essai du Pixel : depuis le 2026-11-08, elle tourne sous deux comptes fixes, et ses conversions matérielles passent par le service.

## Alternatives

| Option | Pour | Contre | Décision |
|---|---|---|---|
| Second compte et service intermédiaire | Marche sans Landlock | Un service et un compte de plus à installer, passage de descripteurs à écrire | Retenu en option, pour les noyaux sans Landlock (section ci-dessus) |
| `systemd-run --scope` par tâche | Limites par tâche | Droits sur le bus système, rien hors systemd | Écarté |
| Espaces de noms du lanceur | Vue réduite du disque | Souvent interdits sans privilèges, et `RestrictNamespaces` le refuse ici | Écarté |

## Conséquences

- (+) Une faille de décodeur ne donne plus ni la base ni la clé là où Landlock existe, sans rien à installer.
- (+) Un même lanceur à relire, pour les modules et les moteurs.
- (−) Un démarrage de processus de plus par moteur, de l'ordre de la milliseconde.
- (−) Une nouvelle puce vidéo demande d'ajouter son périphérique à `devicePatterns`, sinon son essai au démarrage échoue et la conversion passe au processeur.
