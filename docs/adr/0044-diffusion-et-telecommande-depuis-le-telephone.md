# ADR 0044 — Diffuser sur la TV et la piloter depuis le téléphone

- **Statut** : Accepté, le 2026-11-10 (choix de l'utilisateur ci-dessous).
- **Prolonge** : ADR 0007 (flux d'événements), ADR 0023 (application TV), ADR 0033 (application mobile), ADR 0034 (notifications).

## Contexte

L'utilisateur, le 2026-11-10 : « Il faut ajouter le cast, et la télécommande via le mobile. » Deux besoins :

1. **Diffuser** : depuis le téléphone, envoyer un film, un épisode, une chaîne ou de la musique à une TV où ProtoFlix tourne. La lecture démarre là-bas, reprise où le compte s'était arrêté.
2. **Télécommande** : depuis le téléphone, piloter cette TV.
   - lecture et pause, avance et retour, épisode suivant ;
   - pistes audio et sous-titres, volume si possible ;
   - en secours, la navigation : flèches, OK, retour, accueil.

Ce qui existe déjà et sert :
- **Le flux d'événements** `GET /api/v1/events` (ADR 0007). Chaque événement a une audience ; le serveur ne l'envoie qu'à qui a le droit de le voir. La TV et le téléphone le lisent déjà (`apps/core/.../api/Events.kt`).
- **Les appareils** : chaque client a un `device` côté serveur (nom, client `android-tv` / `android-mobile`, réseau local ou distant). Une session de compte est liée à un appareil.
- **Les sessions de lecture** : position, état, reprise par compte.
- **La découverte du serveur** sur le réseau local (`core.discovery.ServerSearch`).

## Décision proposée

### Le transport : par le serveur ProtoFlix

Le téléphone ne parle pas à la TV directement. Les deux parlent au serveur, qui relaie :

```
Téléphone ──POST commande──▶ Serveur ──événement remote.command──▶ TV
Téléphone ◀──événement remote.state── Serveur ◀──PUT état── TV
```

- **La TV écoute** le flux d'événements, sujet `remote`, tant que l'application est ouverte. Le serveur sait ainsi quelles TV sont joignables, sans rien écrire en base.
- **Le téléphone envoie** `POST /api/v1/remote/devices/{deviceId}/commands`.
- **La TV publie son état** `PUT /api/v1/remote/devices/current/state` à chaque changement et toutes les 5 s pendant la lecture. Le téléphone extrapole la position entre deux états.
- **Une nouvelle audience** `Device` dans le bus : une commande n'est livrée qu'à la session de cet appareil.
- **Rien n'est gardé** : l'état vit en mémoire. Une commande porte son heure ; la TV ignore celles de plus de 30 s, rejouées après une reconnexion (30 s plutôt que 10 : l'horloge d'une TV dérive).

Pourquoi pas le réseau local en direct (mDNS et une socket sur la TV) :
- il faudrait un appairage et un chiffrement à nous, un second serveur sur la TV, et la découverte sur les deux appareils ;
- il ne marche pas hors de la maison ni à travers deux réseaux Wi-Fi ;
- le gain est une latence plus faible, de l'ordre de 50 ms, sans effet sur ces commandes.

Le direct reste possible plus tard pour les flèches, si le relais se montre lent.

### Pas de Google Cast

Google Cast demande le SDK de Google et un identifiant d'application de réception enregistré chez Google. Un serveur auto-hébergé n'en a pas besoin : ses TV ont ProtoFlix. Hors sujet.

### Ce qu'on envoie

Une commande est un petit objet JSON, `{ "id", "type", … }` :

| type | contenu | effet sur la TV |
|---|---|---|
| `play` | `item_id`, `parent_id` (la série d'un épisode), `position_ms` facultatif | ouvre le lecteur ; sans position, reprise du compte |
| `play_channel` | `channel_id` | ouvre la chaîne en direct |
| `play_music` | `item_ids` (le premier : album ou liste de lecture), `index` | lance l'album ou la liste à ce morceau |
| `pause`, `resume`, `stop` | — | |
| `seek` | `position_ms` ou `delta_ms` | |
| `next`, `previous` | — | épisode ou morceau |
| `audio`, `subtitles` | `track` (ou `off`) | |
| `volume` | `level` 0–100, ou `up`, `down`, `mute` | volume média d'Android |
| `key` | `up`, `down`, `left`, `right`, `ok`, `back`, `home`, `menu` | navigation **dans ProtoFlix** |

L'état publié par la TV : ce qui est à l'écran (accueil, fiche, lecteur), le titre et son image, la position, la durée, en pause ou non, les pistes et celle choisie, le volume, et qui pilote.

### Le lancement : la TV lit sous son propre compte

La TV ouvre sa propre session de lecture, comme si on avait appuyé sur « Lire ». La reprise et l'historique sont ceux du compte connecté sur la TV. Le téléphone ne transmet que « quoi » et « où » ; aucun jeton de lecture ne circule.

### Ce que l'application ne peut pas faire

- **« Accueil »** ramène à l'accueil de ProtoFlix, pas à celui d'Android : sortir de l'application demanderait un service d'accessibilité.
- **Le volume** est celui d'Android. Si le son passe par une barre de son en HDMI-CEC, il peut ne rien changer. Le téléphone le dit alors.
- **Allumer la TV** : impossible. Une TV éteinte ou en veille profonde n'est pas joignable.

### Ce que voit la TV

Un bandeau discret « Contrôlé par Pixel 9 Pro » quand une commande arrive. Il disparaît après quelques secondes, ou reste en coin pendant la lecture lancée depuis le téléphone.

### Le téléphone

- **« Lire sur… »** sur la fiche et dans le lecteur : la liste des TV joignables, avec ce qu'elles montrent.
- **Lancé depuis le lecteur**, la position du téléphone part avec la commande, et le lecteur du téléphone s'arrête.
- **Un écran télécommande** : image et titre, barre de progression, lecture et pause, ±10 s, suivant, pistes, volume ; un onglet flèches et OK pour la navigation.
- **Une mini-barre** en bas de l'application tant qu'une TV pilotée lit quelque chose, comme pour la musique.
- **Une notification** avec lecture et pause, pour piloter sans ouvrir l'application. Lot 3.

## Ce que l'utilisateur a tranché (2026-11-10)

1. **Le transport** : par le serveur.
2. **Qui peut piloter une TV** : tout compte du serveur, après un « Accepter » sur la TV la première fois.
3. **Hors de la maison** : partout.
4. **Quand ProtoFlix n'est pas ouvert sur la TV** : un service écoute en fond et ouvre ProtoFlix à la demande.

### Les autorisations

- **Le même compte** que celui connecté sur la TV pilote sans rien demander.
- **Un autre compte** : sa première commande n'est pas exécutée. La TV affiche « Léa veut piloter cette TV depuis Pixel 9 Pro » avec « Accepter » et « Refuser ».
  - Accepter enregistre l'autorisation **pour ce compte et cette TV**, en base (`remote_grants`). La commande en attente est alors exécutée.
  - Refuser, ou rien pendant 60 s : le téléphone l'affiche ; il pourra redemander.
  - La liste des comptes autorisés est dans les réglages de la TV, où on peut en retirer un. Un administrateur la voit aussi.
- **Ce qu'on lit** reste sous le compte connecté sur la TV : sa bibliothèque, ses droits, son historique. Un titre qu'il ne voit pas est refusé par la TV, et le téléphone le dit.
- **La reprise** : du même compte, celle de la TV ; d'un autre compte, la position du téléphone part avec la commande.

### Le service de fond sur la TV

- Un service au premier plan, démarré avec la TV (`BOOT_COMPLETED`) et à l'ouverture de l'application, garde le flux d'événements ouvert et publie la présence de la TV.
- À une commande de lecture, il ouvre ProtoFlix. Android l'interdit depuis le fond sans l'autorisation « afficher par-dessus les autres applications ».
  - L'application la demande une fois, depuis ses réglages.
  - Certaines TV n'ont pas l'écran de réglage correspondant : elle se donne alors par ADB. Sans elle, la TV reste pilotable quand ProtoFlix est ouvert, et le téléphone le dit.
- Un interrupteur dans les réglages de la TV coupe le service.
- **Un titre envoyé pendant l'économiseur d'Android** réveille la TV par un verrou qui allume l'écran, comme une touche. Android 14 ne l'accepte qu'avec l'accès spécial « Allumer l'écran » (`TURN_SCREEN_ON`), refusé de base sur la TV de référence et sans écran de réglage : il se donne par ADB (accordé par l'utilisateur le 2026-11-10). L'application ne termine jamais elle-même l'économiseur : passé le délai de veille de la TV, Android l'éteint quand l'économiseur finit sans réveil (constaté deux fois le 2026-11-10). Sans l'accès, la TV refuse l'envoi pendant l'économiseur et le téléphone dit d'appuyer sur une touche de la télécommande.
- Le service redémarre aussi après une mise à jour de l'application (`MY_PACKAGE_REPLACED`), qui l'arrête.
- **Autorisations d'Android demandées**, approuvées par l'utilisateur le 2026-11-10 : « afficher par-dessus les autres applications » (`SYSTEM_ALERT_WINDOW`, choix du service de fond) et le démarrage avec la TV (`RECEIVE_BOOT_COMPLETED`, « Oui, au démarrage »), plus le service au premier plan de type `specialUse`.

## Construit et essayé (2026-11-10)

- Serveur, client partagé, TV et téléphone faits ; déployé sur protoflix-test (migration 00044).
- Essayé sur la TV de référence (Android 14) et le Pixel 9 Pro, même compte : depuis la fiche, Interstellar démarre sur la TV au point de reprise du compte ; pause, +30 s, piste audio, volume ± sont suivis en quelques centaines de millisecondes ; ProtoFlix en fond sans l'autorisation d'affichage, le téléphone dit d'ouvrir ProtoFlix ; depuis l'économiseur de ProtoFlix (système), l'envoi ouvre l'application.
- Pas encore essayé sur les appareils : un autre compte (« Accepter / Refuser »), l'ouverture depuis le fond avec l'autorisation, la musique et les chaînes, les flèches. La demande d'accord et les autorisations sont couvertes par les tests du serveur.

## Amendé le 2026-12-13 : deux personnes sur une TV, et des appuis confirmés

Décidé par le propriétaire : « si la personne utilise son profil, c'est son historique, si non c'est celui de la TV ». Étude : [docs/design/diffusion-tv.md](../design/diffusion-tv.md).

- **Sans rien préciser, la TV lit avec son compte.** Un épisode envoyé par quelqu'un d'autre et vu en entier compte pour le compte de la TV, et « Reprendre » y propose le suivant. La position du téléphone ne part plus avec la commande depuis une fiche, seulement depuis le lecteur : ceci remplace « d'un autre compte, la position du téléphone part ».
- **Une série envoyée sans choisir d'épisode** (`up_next`) continue où en est le compte de la TV, pas celui de l'envoyeur : le serveur choisit l'épisode.
- **« Avec mon profil »** (`as: me`) : la TV garde son compte et joue ce titre avec celui de l'envoyeur. Le serveur signe un **laissez-passer** lié à la TV, au compte qui y est connecté, à l'envoyeur et à l'œuvre, valable 12 h. Il n'ouvre que la fiche, la lecture et les préférences de lecture ; ailleurs, la TV reste son compte. Aucun jeton de session ne circule. Rien n'est à remettre en place à la fin.
- **Un titre que seul l'envoyeur voit** se lit avec son laissez-passer, sauf au-dessus de la limite d'âge du compte de la TV. Ceci remplace « un titre qu'il ne voit pas est refusé ».
- **L'accord reste nécessaire** : une première fois sur la TV. Le retirer ferme les laissez-passer.
- **Ajouter une personne** (réglages de la TV) explique les étapes et lève les refus récents. Pas de code QR : la demande nomme déjà la personne, et la TV y répond.
- **Reçu** : la TV redonne l'identifiant de la dernière commande (`last_command`). Sans réponse en 3 s, le téléphone relit l'état, puis propose de réessayer.

## Lots

1. **Serveur** : l'audience `Device`, les routes `remote`, les autorisations, la liste des TV joignables, l'OpenAPI, les tests.
2. **Partagé** (`apps/core`) : le client des commandes et de l'état.
3. **TV** : le service de fond, l'exécution des commandes, la publication de l'état, le bandeau, la demande d'autorisation. Le lecteur expose ses actions par une petite interface. Les fichiers du lecteur sont touchés le moins possible, d'accord avec la session TV.
4. **Téléphone** : « Lire sur… », l'écran télécommande, la mini-barre.
5. **Vérifié sur les vrais appareils** : la TV de référence et le Pixel 9 Pro.
6. Ensuite : la notification de pilotage sur le téléphone.

## Amendé le 2026-12-13 : toute la TV, et le clavier du téléphone

Demandé par le propriétaire : la télécommande sans diffuser, un bouton « Clavier », et « pas que pour ProtoFlix ».

- **Une app ne peut pas appuyer sur les touches d'une autre.** Les Android TV et Google TV portent un service qui le fait sur le réseau local, celui de l'app Google TV (ports 6466 et 6467). Le serveur s'y associe une fois par TV, avec un code affiché, puis relaie touches et texte. Écartés : un service d'accessibilité dans l'app TV (droits très larges) et ADB (mode développeur).
- **Dans le serveur, pas dans le téléphone** : une association sert à toute la maison, au web et à iOS. Client écrit à la main (`remote/androidtv`), sans dépendance.
- **Qui** : les comptes qui peuvent déjà piloter la TV. Seul celui de la TV défait l'association. Tant qu'une demande d'accord est à l'écran, les touches envoyées sont ignorées : on y répond avec la télécommande de la TV.
- **Sécurité** : la clé est scellée en base (`tv_system_remotes`). Le certificat de la TV est retenu à l'association et exigé ensuite. Un seul essai par code. Le serveur n'appelle que l'adresse privée annoncée par la TV. Le texte n'est ni gardé ni journalisé, et le contenu des champs de la TV n'est jamais donné au téléphone.
- **Clavier** : en direct dans un champ de texte Android ; dans ProtoFlix, par l'app elle-même (`typing`), jamais dans un champ secret. Le service ne prend pas les lettres une à une (essayé le 2026-12-13 sur une TV Hyundai : flèches, chiffres et effacement passent, lettres et espace non). Dans une app qui dessine son clavier, seule une recherche par lien est possible, faite pour YouTube ; ailleurs le téléphone le dit.
- **ProtoFlix fermé** (« il faut pouvoir cast même si protoflix est éteint ») : Android n'ouvre pas une app depuis l'arrière-plan. Avant une lecture, « Accueil » ou une recherche, le serveur fait ouvrir `protoflix://open` par ce service, allume la TV si elle se dit éteinte, puis attend au plus 12 s que l'app soit devant (`front`) et à l'écoute (`hears`). Pas encore essayé sur une vraie TV.
- **Limites** : il faut que le serveur joigne la TV sur le réseau local. Sans ce service (Fire TV, Apple TV, TV d'autres systèmes), la télécommande reste dans ProtoFlix.

## Amendé le 2026-12-23 : une télécommande toujours là, sur un seul écran

Demande du propriétaire : ouvrir la télécommande sans que rien ne joue, et une diffusion plus sûre.

- **Toujours une entrée.** L'icône de l'accueil ne disparaît plus. Les autres pages principales ont un bouton rond
  au-dessus des onglets, remplacé par la barre quand une TV est pilotée. `Route.Remote` sans TV ouvre la TV pilotée, sinon
  la dernière (gardée sur le téléphone), sinon une qui joue, sinon la première qui répond.
- **Sans TV**, la page dit quoi faire, cherche toutes les 4 s et propose « Réessayer ». Une liste qui n'a pas pu être
  relue garde les TV connues.
- **Un seul écran.** Les touches sont en bas et ne bougent pas. Le milieu change : ce qui joue, l'association, un message,
  ou le clavier. Lui seul défile si le texte est très grand. Couchée, la page se coupe en deux.
- **Les touches partent dans l'ordre**, une à la fois. Une touche gardée n'en demande une autre que lorsque la précédente
  est partie : rien ne court après le doigt levé. Un échec abandonne celles qui attendent.
- **Le volume, ProtoFlix fermé** : `volume_up`, `volume_down` et `mute` rejoignent les touches `system`, donc le service de
  la TV. Le serveur doit être à jour pour ces trois touches.
- **Envoyer ne change plus de page.** La barre du bas montre l'envoi dès l'appui. Une erreur propose « Réessayer », et
  « Autre TV » s'il y en a une.
- **La musique** : un album ou une playlist s'envoie en entier avec `play_music`. Partir d'un titre précis n'est pas
  possible aujourd'hui : l'index porte sur `item_ids`, et non sur les titres de l'album.
