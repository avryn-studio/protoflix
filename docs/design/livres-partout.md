# Lire partout : les livres au téléphone, à la TV et sur le site

Note de conception, 2026-12-25. Demande du propriétaire : « pour les livres ebooks / pdf, il faudrait créer un lecteur pour la TV et l'appli mobile, qui sont tous synchronisés entre eux (mobile, web et TV) ». Complète l'ADR 0073.

## Ce qui existe

- Le site lisait les EPUB, pas les PDF.
- La place est sur le serveur, une par compte et par livre (`book_progress`) : fichier, chapitre ou page, caractère dans le chapitre, part du livre, livre fini, date.
- Marque-pages, surlignages, notes et temps de lecture sont aussi sur le serveur.
- La dernière écriture gagnait, sans condition : un appareil resté en arrière pouvait donc ramener le livre avec lui.
- Les applications ne montrent aucun livre.

## La place

Le format ne change pas, il a déjà le même sens sur tous les écrans.

| Livre | `place` | `offset` | `percent` |
|---|---|---|---|
| EPUB | chapitre, depuis 0 | caractère dans le texte du chapitre, en unités UTF-16 | caractères lus sur caractères du livre |
| PDF | page, depuis 0 | 0 | page sur dernière page |

Un autre fichier du même livre (le PDF d'un EPUB) reprend à la même part du livre.

## Deux appareils qui avancent chacun de leur côté

Un appareil dit, avec sa place, la dernière qu'il a connue du serveur : `PUT …/progress?known=<updated_at>`, ou `known=none`.

| Situation | Ce que fait le serveur |
|---|---|
| Personne n'a écrit depuis | il retient, en avant comme en arrière : revenir en arrière est un choix du lecteur |
| Un autre a écrit, et il est moins loin ou au même endroit | il retient |
| Un autre a écrit, et il est **plus loin** | il ne change rien et répond 409 `book_further`, avec la place la plus avancée |

Le lecteur voit alors la place de l'autre appareil et choisit : y aller, ou rester. Rester écrit sa place, en connaissance de cause cette fois. Personne ne recule, et personne n'est déplacé sans l'avoir demandé.

La comparaison et l'écriture se font dans la même transaction. Sans `known`, l'ancien comportement reste, pour les clients d'avant. Un serveur 1.5.0 ignore ce paramètre.

## Hors connexion

- Chaque place est d'abord écrite sur l'appareil, puis envoyée. Sans réseau, elle attend, avec la date connue au départ. Au retour, la règle ci-dessus s'applique.
- Si le serveur la refuse, elle est gardée et la question est posée à la prochaine ouverture du livre.
- Les marque-pages et surlignages posés ou retirés sans réseau attendent de la même façon.
- La question « vous en êtes à… » reste ouverte tant qu'on n'y a pas répondu, même si l'on continue de lire : rien n'est envoyé entre-temps, donc aucune des deux places ne se perd. Sur le site, continuer de lire vaut réponse.
- Un livre à garder se télécharge pendant que l'application est ouverte ; coupé, il reprend à la prochaine ouverture.
- Téléphone : un livre se garde sur l'appareil. Pour un EPUB, ce sont les chapitres nettoyés par le serveur, jamais l'archive brute ; pour un PDF, le fichier.

## Le moteur d'affichage

| Écran | EPUB | PDF |
|---|---|---|
| Site | page-cadre fermée (existant) | PDF.js dans le même genre de page-cadre (ADR 0073 § 5), accepté le 2026-12-26 |
| Téléphone et TV | la même page-cadre, dans une `WebView` d'Android | `PdfRenderer` d'Android |

Aucune dépendance ajoutée aux applications.

**La page-cadre est livrée dans l'application**, copiée à la construction depuis `server/internal/books/frame`. Une seule source, pas de script venu du serveur, et elle marche sans réseau. La `WebView` n'a ni réseau, ni fichiers, ni pont JavaScript : toute adresse autre que la page reçoit un refus, la politique de sécurité est la même que sur le site, et le dialogue passe par un port de messages.

**Le PDF est dessiné dans un processus isolé** (`isolatedProcess`), sans stockage, sans réseau et sans droits : un fichier piégé n'y trouve rien. L'application lui passe le fichier ouvert et reçoit des images. Le fichier est lu en entier d'abord : `PdfRenderer` a besoin de s'y déplacer.

Ce que `PdfRenderer` ne donne pas : le sommaire du PDF, et la recherche avant Android 15. Le lecteur propose à la place un curseur sur les pages, et l'inversion des couleurs pour la nuit.

La recherche dans un EPUB est faite par le serveur : sans réseau, un livre gardé se lit mais ne se fouille pas.

Les notes de bas de page s'ouvrent sur place : la page-cadre en extrait les mots elle-même (ordre `footnote`), car l'application n'a rien pour lire du HTML.

Sur la TV, un PDF s'affiche en grand : « droite » descend dans la page avant de la tourner. Page entière et deux pages côte à côte restent au choix.

## Le partage du code

`apps/core` porte tout ce qui n'est pas de l'affichage, testé sans appareil : l'API, les réglages, le dialogue avec la page-cadre, la règle des places, les livres gardés. Le téléphone et la TV n'ont que leurs écrans.

Les réglages d'affichage (taille, papier, police) restent sur chaque appareil : une TV et un téléphone ne veulent pas les mêmes lettres.

## Étapes

1. Serveur : la règle des places. Site : il s'en sert et pose la question.
2. `apps/core` : tout le commun.
3. Téléphone : espace Livres, fiche, lecteurs, livres gardés. Essayé sur un Pixel 9 Pro le 2026-12-26.
4. TV : espace Livres, fiche, lecteurs à la télécommande. Essayé sur la TV le 2026-12-26.
5. Site : lecteur PDF avec PDF.js. Essayé dans Chrome et WebKit le 2026-12-26.
