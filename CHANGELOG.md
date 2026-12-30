# Journal des changements

Format inspiré de [Keep a Changelog](https://keepachangelog.com/fr/1.1.0/). Versions SemVer à partir de la première version distribuée.

## [Non publié]

## [1.6.1] — 2026-12-31

Créer un dossier, ou en supprimer un vide, sans quitter la fenêtre où l'on choisit le dossier d'une bibliothèque.

Applications inchangées : TV 1.3.0, téléphone 1.3.0.

### Ajouté — 2026-12-30

- **Créer et supprimer un dossier** depuis le choix d'un dossier, quand on ajoute une bibliothèque ou un dossier à une bibliothèque. Le nouveau dossier s'ouvre aussitôt, prêt à être choisi. Seul un dossier vide se supprime : ProtoFlix n'efface jamais un fichier par là, ni un dossier utilisé par une bibliothèque. S'il n'a pas le droit d'écrire à cet endroit, il dit comment le lui donner.

### Corrigé — 2026-12-30

- Dans le choix d'un dossier, un chemin long montre maintenant sa fin : le dossier où vous êtes reste visible.

## [1.6.0] — 2026-12-28

Vos livres partout : sur le site, au téléphone et à la TV, à la même page. Les PDF s'ouvrent. L'ordinateur envoie un film à la TV et la pilote, et les serveurs liés disent quand ils ne répondent pas.

Applications : TV 1.3.0, téléphone 1.3.0.

### Corrigé — 2026-12-28

- **Applications** : changer de langue ou de qualité pendant une pause ne relance plus le film.
- **TV** : dans l'affichage d'un livre, gauche et droite s'arrêtent au bout de la ligne au lieu de sauter sur un autre réglage.
- Un serveur réglé pour ne répondre qu'à sa propre machine (derrière un proxy, par exemple) ne s'annonce plus sur le réseau. Les applications le proposaient, puis disaient qu'il ne répondait pas.

### Ajouté — 2026-12-25

- **Vos livres au téléphone et à la TV** : un espace Livres, la fiche de chaque livre, et un lecteur pour les EPUB et les PDF. Vous commencez un livre sur un écran et vous le reprenez à la même page sur un autre. Vos marque-pages, vos surlignages et vos notes suivent.
- **Personne ne perd sa page** : si un autre appareil est allé plus loin, ProtoFlix vous le dit et propose d'y aller. Il ne vous déplace jamais sans demander.
- **Téléphone** : on tourne les pages du doigt, on choisit la taille du texte, la police et la couleur du papier, on surligne, on annote et on cherche dans un EPUB. Un livre se garde sur l'appareil pour lire sans réseau ; votre page est envoyée au retour.
- **TV** : gauche et droite tournent les pages, OK ouvre le sommaire, les marque-pages et l'affichage, avec de grandes lettres lisibles du canapé. Un PDF s'affiche en grand et se descend page par page.
- Le sommaire d'un PDF et la recherche dans son texte n'existent pas dans les applications. Sur le site, si.
- **Le site ouvre les PDF** : deux pages côte à côte sur un grand écran, une seule au téléphone, où la page suit le doigt et s'agrandit à deux doigts. Le sommaire, les liens et la recherche marchent, le texte se sélectionne, les pages prennent la couleur du papier ou passent en blanc sur noir. Un PDF protégé par un mot de passe le demande. Un gros livre scanné s'ouvre sans être téléchargé en entier. On ne peut pas encore surligner dans un PDF.
- **Site** : sur un écran agrandi ou un téléphone, le texte d'un livre ne glisse plus hors de sa marge au fil des pages.

### Ajouté — 2026-12-24 (serveurs liés)

- **Un titre partagé dont le serveur ne répond pas est grisé**, sur le site, au téléphone et à la TV, et sa page dit pourquoi. Il reprend ses couleurs dès que l'autre serveur revient : ProtoFlix redemande toutes les deux minutes, au lieu d'attendre un quart d'heure.

### Corrigé — 2026-12-24 (serveurs liés)

- **Les affiches des titres partagés ne manquent plus quand l'autre serveur est éteint.** Elles n'étaient demandées qu'au premier affichage ; elles sont maintenant gardées ici dès que l'autre serveur répond.
- Les images d'un serveur lié sont demandées à leur taille utile, et plus en taille d'origine : elles arrivent plus vite et prennent moins de place.

### Ajouté — 2026-12-23

- **Lire sur la TV depuis l'ordinateur** : le site a maintenant le bouton **Lire sur…**, sur la fiche d'un film ou d'une série et dans le lecteur. La TV reprend où vous en étiez, et une barre en bas du site la pilote : pause, sauts, pistes, volume, arrêt.
- Site : chaque TV dit si elle est prête, en veille ou éteinte, et ce qu'elle lit. Une TV associée s'allume toute seule. Chez quelqu'un d'autre, on choisit entre le profil de la TV et le sien.

### Corrigé — 2026-12-23 (lecteur du site)

- **Lecture** sur une série ouvre bien l'épisode que le bouton annonce. Une fois le premier épisode vu, le site relançait le premier au lieu du suivant.

### Ajouté — 2026-12-22 (Windows, en préparation)

- **ProtoFlix se prépare à s'installer comme serveur sous Windows 10 et 11** : un installateur avec sa fenêtre, un service qui démarre avec le PC, les mises à jour en un clic avec retour en arrière, et la conversion isolée comme sous Linux. **Rien n'est encore publié** : les essais sur de vraies installations restent à faire.
- **Les nouveaux fichiers sont vus sous Windows aussi** : le serveur surveille les dossiers des disques locaux, sans vous empêcher de renommer ou de déplacer ce qu'ils contiennent. Il attendait jusqu'ici le passage quotidien ou un scan lancé à la main.
- **Vos dossiers et votre NAS, sans commande** : une page, dans la fenêtre d'installation puis dans le menu Démarrer de Windows, ouvre un dossier ou un partage à ProtoFlix. Ils sont proposés en premier quand vous créez une bibliothèque.
- **Une icône près de l'horloge de Windows** dit si le serveur est en marche, ouvre ProtoFlix d'un clic, et permet de le redémarrer ou de l'arrêter sans question de Windows. **Quitter ProtoFlix** arrête tout ; le raccourci du bureau relance le serveur et ouvre la page.
- Un guide d'installation pour Windows, en français et en anglais : vérifier le fichier, les avertissements de Windows, le pare-feu, les dossiers et les NAS.

## [1.5.0] — 2026-12-23

Des livres dans ProtoFlix, avec une vraie liseuse ; les affiches et les résumés sans clé à créer ; les demandes, le contrôle qualité et la sauvegarde hors site ; le téléphone en télécommande de toute la TV ; la musique refaite sur la TV, et un feu de cheminée. Et beaucoup de corrections de lecture et de sécurité.

Applications : TV 1.2.0, téléphone 1.2.0.

### Ajouté — 2026-12-23

- **La musique sur la TV, refaite pour la télécommande** : le lecteur montre enfin ses touches, avec lecture et pause sous le doigt dès l'ouverture. On avance dans un titre avec gauche et droite sur sa ligne, et les titres à venir sont en images sous les touches : OK en écoute un. Les paroles s'affichent à côté de la pochette, sans rien cacher.
- **OK maintenu sur un album ou un titre** ouvre un petit menu : lecture aléatoire, lire ensuite, ajouter à la file, radio, voir l'artiste. La touche lecture de la télécommande lance directement un album.
- **La page Musique se range en quatre rubriques** : pour vous, albums, artistes et listes, avec une recherche dans la musique seule. Vos titres aimés s'y écoutent d'un appui.
- **La musique en cours reste à portée** : sa pochette est en bas du menu de gauche, sur toutes les pages, et l'album ouvert montre le titre qui joue.
- **Traduire un livre par IA** : un module, éteint au départ, traduit un EPUB ou le texte d'un PDF avec Claude, OpenAI ou une IA de chez vous. Un administrateur le lance depuis la fiche du livre, après avoir vu le volume, le coût estimé et l'endroit où part le texte. Un EPUB garde ses chapitres, sa mise en forme, ses images, ses liens et ses notes ; un PDF devient un livre EPUB, sans sa mise en page. Un travail arrêté reprend sans repayer ce qui est fait. L'original ne change jamais, et le lecteur passe de l'un à l'autre. Un PDF scanné se traduit aussi, au choix : l'IA regarde l'image de chaque page, laisse de côté les tampons et les notes à la main, et peut aussi seulement transcrire le texte, sans le traduire. Le livre traduit ou transcrit s'enregistre en PDF depuis sa fiche.
- Téléphone : la télécommande s'ouvre à tout moment, depuis toutes les pages principales, même si rien ne joue. Elle tient
  sur un écran, avec un grand anneau de flèches qui se répètent tant qu'on appuie. Sans TV, elle dit quoi faire.
- Téléphone : un album ou une playlist s'envoie sur la TV avec **Lire sur…**.
- Télécommande : le volume marche aussi quand ProtoFlix est fermé sur une TV associée.

### Corrigé — 2026-12-23 (télécommande et diffusion)

- Envoyer un titre à la TV ne fait plus quitter la page. La barre du bas montre l'envoi, et un échec propose de réessayer
  ou de choisir une autre TV.
- Téléphone : choisir une TV pendant un film le met en pause au lieu de le fermer. Annuler le relance.
- Télécommande : une TV en veille est annoncée comme telle, avec un bouton pour l’allumer.
- Télécommande : les touches partent dans l'ordre, et rien ne bouge plus après le doigt levé.
- TV : la musique en cours envoie sa pochette au téléphone, et **Suivant** n'y manque plus.

### Ajouté — 2026-12-22

- **Affiches et résumés sans rien régler** : TMDB est intégré et en marche dès l'installation, sans clé à créer. Les fiches sont dans la langue du serveur. Le réglage de la clé et l'étape TMDB des premiers pas disparaissent : une clé, une langue ou un choix de bandes-annonces gardés d'avant ne servent plus. Un TMDB que vous aviez éteint le reste, et se rallume dans Bibliothèques.
- **Les fiches et les affiches de TMDB se mettent à jour d'elles-mêmes** tous les cinq mois. Ce que vous avez corrigé à la main ne change pas. Le logo et la mention de TMDB sont sur le site, au téléphone et à la TV.
- **Un titre voulu qui arrive se fait savoir** : quand un film gardé dans vos envies entre dans une bibliothèque que vous pouvez voir, le téléphone et la cloche du site vous le disent, et mènent à sa page.
- **La cloche du site montre les vraies notifications du serveur**, avec ce qui est nouveau.
- **Les bibliothèques se présentent avec leurs propres titres** : les affiches des films et des séries, les pochettes des albums, les images des vidéos.
- **Des livres dans ProtoFlix** : une bibliothèque de livres à part, avec ses couvertures, ses auteurs et ses séries, et un lecteur pour les EPUB dans le navigateur (taille du texte, thèmes, sommaire, recherche, marque-pages). La lecture reprend où vous l'aviez laissée, d'un appareil à l'autre. Les livres protégés par leur vendeur sont reconnus, mais ne s'ouvrent pas. Les PDF sont rangés avec les autres ; leur lecteur n'est pas encore là.
- **Une liseuse à son goût** : la page suit le doigt et passe d'un chapitre à l'autre sans coupure. Six couleurs de page, dont une nuit noire et une qui suit l'appareil, la luminosité et une lumière chaude ; sur un téléphone, un doigt glissé le long du bord gauche règle la luminosité. Le temps qu'il reste dans le chapitre et dans le livre s'affiche, calculé sur votre vitesse de lecture, qui ne quitte pas l'appareil.
- **Surligner et annoter ses livres** : quatre couleurs, une note si on veut, tout réuni dans le sommaire et copiable d'un coup. Les notes du livre et ses images s'ouvrent par-dessus la page. Vos surlignages vous suivent d'un appareil à l'autre, et vous seul les voyez.
- **Écouter un livre** avec une voix de l'appareil : la phrase dite s'éclaire, la page suit, et un arrêt automatique est prévu pour s'endormir. Le texte n'est envoyé à aucun service.
- **Lire autrement** : une règle éclaire trois lignes et efface le reste, le texte peut défiler tout seul à votre vitesse, les deux bords peuvent avancer d'une page pour lire à une main, et les lettres peuvent s'espacer.
- **Voir avant d'y aller** : en glissant le curseur, on lit les premiers mots de l'endroit survolé. Le livre ne bouge qu'au lâcher, et un bouton ramène où l'on était.
- **Le temps de lecture de la semaine** dans la page Livres, avec, si on le souhaite, un objectif par jour. Il n'est visible que par vous.
- **Un feu de cheminée en écran de veille, sur la TV** : à choisir dans Réglages › Affichage, à côté des images et de l'horloge, qui restent le choix de départ. Les flammes éclairent l'âtre, et l'heure se lit à leur lueur. Si une musique joue, son titre s'affiche en petit sous l'âtre. Le feu lui-même est muet.
- **Un feu de Noël, troisième écran de veille de la TV** : la même cheminée avec une guirlande de sapin, des petites lampes qui scintillent, des boules et deux cadeaux. Il se choisit au même endroit, quand vous voulez.

### Changé — 2026-12-22

- **La page Serveur est repensée** : l'état de la machine d'un coup d'œil, ce qui demande votre attention en premier, et chaque réglage à sa place, retrouvable par la recherche.
- **Les liens entre serveurs se règlent maintenant dans la page Serveur**, par les administrateurs, et ne sont plus dans le menu du compte. Les liens déjà faits continuent de marcher.
- **La page Compte est refaite** : un en-tête à la couleur du profil, un sommaire qui dit l'état de chaque réglage, une rubrique à la fois, et une vraie navigation au téléphone.
- **La traduction des sous-titres par IA est un module** : elle s'active et se règle dans Modules, plus au bas de la page Bibliothèques. Vos réglages sont gardés.

### Corrigé — 2026-12-22

- **Une annonce un peu longue ne déborde plus de son cadre** sur un écran de téléphone.
- **Avancer plusieurs fois de suite dans un film converti** n'affiche plus à tort « Un administrateur a arrêté cette lecture » ou « La conversion a échoué sur le serveur » sur le site : une seule relance à la fois, et le film reprend au dernier endroit demandé, même en pause. Au téléphone et à la TV, un saut sur un serveur lent ne ramène plus à l'endroit d'avant.
- **Une lecture à distance ne recharge plus toutes les minutes** : en qualité automatique, la TV et le téléphone pouvaient remonter en qualité puis retomber au plus bas, en boucle, alors que la connexion suffisait. Les applications déjà installées sont corrigées aussi, dès que le serveur est à jour.
- Sur le téléphone, la fiche d'un film écrit « 4K UHD », « Dolby Vision » et « Dolby Atmos » au lieu de leurs codes.
- **La page Musique de la TV s'ouvre sur ce qui joue** : le morceau en cours reste affiché en haut, avec les boutons précédent, pause et suivant, et la page s'ouvre avec le bouton pause sélectionné. Il fallait remonter la page, puis ouvrir le lecteur.
- **La touche pause de la télécommande arrête la musique partout sur la TV** : dans l'application, sur l'accueil de la TV et devant l'écran de veille, qui reste affiché. Elle n'agissait que sur l'écran du lecteur de musique. Les touches suivant et précédent aussi.
- **La musique a sa place sur l'accueil du site**, à côté des films, des séries et de la TV, avec les pochettes de vos albums. Elle manquait, même avec une bibliothèque de musique.
- **La qualité remonte d'un coup** quand la connexion est largement suffisante, au lieu d'un palier par minute.
- Au changement de qualité, la position retenue n'est plus fausse un court instant.
- La fenêtre « ProtoFlix a rencontré une erreur » ne s'ouvre plus pour une simple requête abandonnée, par exemple en quittant une page avant la fin de son chargement.
- **Affiches manquantes sur un serveur Windows** : quand deux pages demandaient la même affiche au même instant, l'une des deux pouvait recevoir une erreur. Chacune la reçoit maintenant.
- **La première lecture après un démarrage n'attend plus l'examen des cartes graphiques** quand le film est lu tel quel ou que son image n'est pas convertie.
- **Cartes Nvidia** : l'examen au démarrage est bien plus court, et n'oublie plus la conversion HDR ni les sous-titres dessinés par la carte faute de temps.
- « Ma bibliothèque » n'affiche plus 0 o quand le dossier des données a changé de place.
- Une page ouverte au moment même où quelque chose change sur le serveur se met bien à jour.
- En français, un « : », un « ? » ou un guillemet ne se retrouve plus seul au début d'une ligne.
- **Une envie n'est annoncée qu'une fois le film prêt à être lu**, plus pendant que son fichier arrive.
- **Les pages des envies et des demandes s'ouvrent vite** sur une grosse bibliothèque : avec 50 000 films et 400 lignes, elles dépassaient 30 secondes.
- **Une tâche régulière annulée revient à l'heure suivante** : elle ne revenait qu'au redémarrage du serveur.
- **Le serveur s'arrête tout de suite**, même si une page du site reste ouverte.
- **Le contrôle qualité ne note plus un fichier comme vérifié** quand le programme qui le lit n'a pas pu démarrer.
- Les tomes d'une même série qui portent le même titre restent des livres séparés, et les grandes bibliothèques de livres se rangent bien plus vite.
- **La liste des bibliothèques et les filtres s'ouvrent tout de suite** sur une très grosse bibliothèque, sauf la première fois après un changement.
- **Trop d'essais de connexion d'une personne ne bloquent plus toute la maison** : les appareils déjà connus des autres comptes continuent, et une TV peut toujours demander un code.
- **Un serveur Windows arrêté brutalement ne laisse plus de conversions derrière lui** : elles gardaient leurs fichiers ouverts jusqu'à la fin du film.
- **Le volume des chansons sans étiquette ReplayGain est enfin mesuré** : le FFmpeg livré n'avait pas ce qu'il faut depuis la 1.2.0, et chaque chanson était notée illisible. Elles sont mesurées à nouveau, d'elles-mêmes, après la mise à jour.
- **Lecteur de livres** : « coeur » trouve « cœur », les livres anciens s'affichent avec leurs vraies lettres, et un livre qui ne s'ouvre pas le dit et propose de réessayer.

### Sécurité — 2026-12-22

- **Un livre ou une archive piégés n'arrêtent plus le serveur** : la mémoire que peut prendre un PDF ou un EPUB est limitée, et une archive ZIP fausse arrête son extraction, rien d'autre.
- **Changer son mot de passe annule aussi les accès en attente** : codes de jumelage approuvés, liens de connexion et codes de réinitialisation déjà donnés. Un administrateur qui perd ce rôle perd aussi les invitations et les codes qu'il avait créés.
- **Retirer sa propre double authentification demande toujours le mot de passe**, même à un administrateur.
- **Les liens entre serveurs ne se créent et ne se règlent que par un administrateur** : le serveur le vérifie lui-même, quelle que soit l'application.
- Dans une lecture à plusieurs, le nom d'un titre n'est plus donné à un compte qui n'a pas le droit de le voir.
- **Téléphone : le gestionnaire de téléchargements d'Android ne reçoit plus l'accès au compte**, seulement une adresse qui ouvre ce fichier et rien d'autre, et qui cesse de marcher à la déconnexion.
- **Votre session ne quitte plus une adresse HTTPS sans votre accord** : si votre serveur ne répond plus à son adresse sécurisée et qu'il est annoncé sans chiffrement sur le réseau, le téléphone et la TV vous demandent avant d'y aller. Acceptez chez vous, pas sur un Wi-Fi public. L'adresse sécurisée est reprise d'elle-même dès qu'elle répond.
- Téléphone : les films gardés hors ligne restent affichés quand le serveur change d'adresse.
- Téléphone : la musique s'arrête à la déconnexion.
- Téléphone : « Envoyer l'app TV » donne une adresse qui s'ouvre sur la TV sans être connecté, pendant un jour.
- **Inviter ou nommer un administrateur, ou lui créer un code de réinitialisation, redemande votre mot de passe.**
- **La page de jumelage dit quel appareil demande** à se connecter à votre compte, et s'il est hors de la maison.
- Un compte limité en âge ne voit plus les films qui manquent à une saga.
- **Compte protoflix.club** : le mot de passe se choisit en ouvrant le lien reçu par courriel. Changer d'adresse demande aussi le code de double authentification, et changer de mot de passe propose de révoquer les jetons d'API.

### Ajouté — 2026-12-22 (demandes)

- **Demander un film ou une série qui manque** : le nouveau module Demandes, éteint d'office, s'active dans Gestion, Modules. On cherche le titre, on choisit une saison si on veut, et on ajoute un mot. La demande passe d'« En attente » à « Acceptée » ou « Refusée », puis à « Arrivée ». Sur le site, la TV et le téléphone. Il faut une source de films et de séries, comme TMDB.
- **L'administrateur est prévenu et répond** dans Gestion, Demandes. Deux personnes qui veulent le même titre partagent une seule demande, sans le savoir. Accepter ne télécharge rien : un bouton ouvre la recherche de téléchargement sur le titre, si ce module est actif.
- **Celui qui a demandé est prévenu quand le titre arrive**, d'où que vienne le fichier, et seulement s'il a le droit de le voir. Un compte limité en âge ne trouve pas les titres au-dessus de sa limite, et rien d'un espace privé n'est révélé.
- La cloche du site montre les notifications de demandes et d'arrivée.

### Ajouté — 2026-12-22 (contrôle qualité)

- **Un module « Contrôle qualité » signale les fichiers qui ne sont pas ce qu'ils annoncent ou qui se liront mal** : fichiers illisibles, coupés avant la fin ou abîmés, pistes audio décalées l'une par rapport à l'autre, 4K sans détail de 4K, langue manquante ou contredite par le titre de la piste, piste par défaut incohérente, sous-titre forcé non marqué, vrais doublons (deux éditions, ou un 4K et un 1080p, n'en sont pas). Dans Gestion, Serveur, Contrôle qualité. Éteint d'office, à activer dans les modules.
- **Il lit seulement** : aucun fichier n'est modifié, déplacé ni supprimé. Chaque constat dit ce qui a été vu, la mesure qui le montre et ce que vous pouvez faire, et sépare ce qui est certain de ce qui n'est qu'un soupçon. Un constat ignoré ne revient pas tant que le fichier ne change pas.
- Le contrôle regarde de courts extraits et s'efface devant les lectures ; lire un fichier en entier se demande fichier par fichier. Les espaces privés ne sont pas examinés.

### Ajouté — 2026-12-21 (conseillé par un proche)

- **Conseiller un titre à un proche** : depuis la page d'un film ou d'une série, on l'envoie à un autre compte du serveur, avec un mot si on veut. Il apparaît en tête de son accueil, avec le nom de la personne et son mot, et peut être écarté. Un titre que le compte n'a pas le droit de voir ne lui est jamais montré, et l'envoyeur n'en sait rien. Sur le site pour l'instant.

### Ajouté — 2026-12-21 (sauvegarde hors site)

- **Le serveur se sauvegarde seul, chiffré, hors de la machine** (Gestion, Serveur, Sauvegarde hors site) : vers un disque branché, un partage monté ou un stockage compatible S3, chaque jour ou chaque semaine. La base, les clés, les modules et leurs données sont compris ; les films, séries, musiques, photos et fichiers privés ne le sont pas. La page montre la dernière réussite et le nombre de copies gardées, et un échec qui dure avertit l'administrateur.
- **Une clé de récupération que vous seul gardez** : elle est créée dans le navigateur et le serveur ne la conserve pas. Sans elle, les sauvegardes sont illisibles, et personne ne peut la retrouver.
- **Restauration sur une machine neuve** : `protoflix backup fetch` récupère la copie depuis le stockage S3, `protoflix backup restore` la vérifie en entier avant de mettre les fichiers en place et garde les anciens.

### Ajouté — 2026-12-21 (notifications ailleurs)

- **Le serveur peut prévenir sur Discord, Telegram, ntfy ou par un webhook signé**, que Home Assistant sait lire. Dans Gestion, Serveur, Notifications ailleurs, on choisit ce que chaque destination reçoit et on envoie un essai. Rien d'un espace privé n'est envoyé.

### Ajouté — 2026-12-21 (téléphone Android)

- **Sauvegarde des photos** : les nouvelles photos des albums choisis se copient toutes seules dans votre espace privé. Éteinte d'office, en Wi-Fi seulement par défaut, elle reprend après une coupure, n'envoie jamais deux fois la même photo, et ne supprime rien du téléphone.

### Corrigé — 2026-12-21

- Téléphone : quand une réponse à « Film ou série ? » est refusée, l'application dit pourquoi.
- Téléphone : dans les téléchargements, une archive en cours d'extraction ne s'affiche plus « Échec », et le débit n'est plus huit fois trop faible.
- Serveur : un envoi coupé par la perte du réseau n'est plus noté comme une erreur du serveur.

### Ajouté — 2026-12-17 (droits des dossiers)

- **ProtoFlix dit dès le choix du dossier s'il ne peut pas y écrire**, à la création d'une bibliothèque ou à l'ajout d'un dossier, et donne la commande à copier pour l'ouvrir (ou le réglage à changer avec Docker). Le dossier reste utilisable pour regarder. Ouvrir aux téléchargements une bibliothèque où rien ne pourrait être rangé est refusé, avec la même explication.

### Corrigé — 2026-12-17 (films non reconnus)

- **Un nom de fichier qui porte un code de page web est bien lu** : « L&#039;inspecteur Harry » devient « L'inspecteur Harry » et trouve sa fiche. Un téléchargement est aussi rangé sous le bon nom.
- **« , le film » ne gêne plus** : « La Quatrieme Dimension (1983) » trouve « La Quatrième Dimension, le film ».
- Les films déjà en bibliothèque restés sans fiche sont cherchés de nouveau une fois, après la mise à jour.

### Corrigé — 2026-12-17 (téléchargements)

- **Un téléchargement ne va plus jusqu'au bout pour échouer au rangement** : les droits du dossier sont vérifiés avant de commencer. Un dossier qui appartient à un autre compte donne maintenant tout de suite le bon message, sans huit essais. Une fois le dossier ouvert, « Reprendre » range un fichier déjà reçu sans le télécharger de nouveau.

## [1.4.2] — 2026-12-15

Le bandeau noir des traductions par IA arrive sur la TV et le téléphone, et l'application TV ne se ferme plus quand un film se lance pendant qu'une musique démarre. La touche Accueil arrête bien la lecture, même entre deux épisodes.

Applications : TV 1.1.1, téléphone 1.1.2.

### Ajouté — 2026-12-15 (TV 1.1.1, téléphone 1.1.2)

- **Le bandeau noir arrive sur la TV et le téléphone** : la traduction par IA d'un texte incrusté dans l'image s'affiche à la place de l'anglais, comme sur le site.

### Ajouté — 2026-12-15 (liens entre serveurs)

- **« Liens entre serveurs » est aussi dans la gestion du serveur** : son menu et sa recherche. La page, pour partager avec le serveur d'un ami, ne s'ouvrait que depuis le menu du compte.

### Corrigé — 2026-12-15 (bandeau des traductions)

- **Le texte anglais ne se voit plus** juste avant ou juste après sa traduction : le bandeau arrive à l'instant près, et couvre aussi le contour des lettres (pour les traductions faites à partir de cette version).

### Corrigé — 2026-12-15 (touche Accueil)

- **L'épisode suivant ne démarre plus en fond** quand on appuie sur Accueil pendant le compte à rebours de fin d'épisode. Le son continuait derrière l'accueil de la TV, et le serveur croyait à tort que la TV n'affichait pas l'image. Au retour dans l'application, le compte à rebours repart du début. Pareil sur le téléphone, et pour une chaîne de TV en train de s'ouvrir.

### Corrigé — 2026-12-15 (TV 1.1.1)

- **L'application TV ne se ferme plus** quand un film est lancé alors qu'une musique démarre, par exemple depuis l'accueil d'Android TV.

### Corrigé — 2026-12-15 (choix du dossier d'une bibliothèque)

- **Un dossier qui en contient beaucoup d'autres se choisit de nouveau** : la liste défile, et le bouton « Choisir ce dossier » reste à l'écran. Il était poussé hors de portée.

### Corrigé — 2026-12-15 (téléphone 1.1.2)

- **Le bouton lecture d'une série mise en avant sur l'accueil** ouvre la page de la série, comme sur la TV. Il affichait une erreur.

### Modifié — 2026-12-15 (TV 1.1.1, téléphone 1.1.2)

- Les décodeurs de son FFmpeg des applications sont recompilés avec les outils Android actuels. Les formats lus ne changent pas.

### Corrigé — 2026-12-15 (traduction des sous-titres)

- **Les réglages de la traduction par IA s’affichent en anglais** quand l’interface est en anglais, messages d’erreur compris. Une partie restait en français.

## [1.4.1] — 2026-12-15

Les sous-titres se traduisent par IA, texte incrusté dans l'image compris. Les films et séries en double se réunissent, les vieux AVI au son MP3 se lisent dans le navigateur, et le Pixel 6 convertit quatre films à la fois.

Les applications ne changent pas : TV 1.1.0, téléphone 1.1.1.

### Ajouté — 2026-12-13 (traduction des sous-titres par IA)

- **Les sous-titres se traduisent par IA**, depuis la fiche d'un film ou d'une série : une piste de texte, une piste en images, ou le texte anglais incrusté dans l'image. Dans ce dernier cas, le français s'affiche sur un bandeau noir, à la place de l'anglais.
- **L'IA de votre choix** : Claude, OpenAI, ou une IA chez vous (Ollama, LM Studio, llama.cpp). La clé est chiffrée et ne ressort jamais. Un bouton essaie le réglage sur une phrase d'exemple.
- **Rien ne part sans votre accord** : le serveur repère d'abord les répliques sans rien envoyer, puis dit combien il y en a, ce qui partirait, où, et le coût estimé. Avec une IA chez vous, rien ne quitte la maison.
- **Un film, un épisode ou toute une saison**, en tâche de fond qui laisse la place à la lecture. Une traduction interrompue reprend sans repayer ce qui est fait.
- La piste s'appelle « Traduit par IA ». Elle est proposée à tous, sur le site, la TV et le téléphone, et se retire comme les autres. Le bandeau noir demande la prochaine version des applications ; avant, la phrase s'affiche sans cacher l'anglais.
- Éteint d'office. Se règle dans Gestion, page Bibliothèques, par un administrateur.

### Corrigé — 2026-12-13 (lecture des anciens AVI)

- **Un film au son MP3 se lit dans le navigateur quand il doit être converti**, comme beaucoup d'anciens AVI. Avant, le lecteur répondait « Le navigateur n'a pas pu lire ce flux ».

### Amélioré — 2026-12-13 (Pixel : spectateurs à la fois)

- **Quatre films convertis en même temps sur le Pixel 6, au lieu de trois.** Un cinquième est refusé, sans gêner les autres.
- **Qui démarre un film ou avance dedans passe avant** ceux qui ont déjà de l'avance, dont la conversion attend quelques secondes sans que leur film s'arrête. Mesuré sur un Pixel 6 Pro, à quatre films 4K : avancer dans un film prend environ 3 secondes, contre 36 au pire sans cette priorité.

### Corrigé — 2026-12-13 (fiches en double)

- **Une saison nommée autrement rejoint sa série** : une saison dont les fichiers portent un autre nom de la série (« Lost Les Disparus » à côté de « Lost ») faisait une deuxième fiche. Elle rejoint maintenant celle qu'on a, avec les reprises de lecture, l'historique et la liste.
- **Un film en double dans une bibliothèque ne fait plus qu'une fiche** : deux fichiers du même film sous deux noms (« L'Odyssée » et « The Odyssey ») deviennent deux versions de la même fiche, au choix à la lecture. Deux films de durées trop différentes restent à part.
- Les fiches déjà en double se réunissent seules après la mise à jour. Celles corrigées à la main restent à part.

### Ajouté — 2026-12-13 (diffusion sur la TV)

- **« Lire sur… » est toujours là**, aussi pour les séries. Chaque TV a une seule ligne, avec son état : prête, ce qu'elle lit, à ouvrir ou à allumer.
- **Diffuser à deux** : un titre envoyé par une autre personne compte pour le profil de la TV, qui reprend là où elle s'est arrêtée. « Avec mon profil » le compte pour elle, sans changer le profil de la TV.
- **« Ajouter une personne »** dans les réglages de la TV.
- **Chaque appui a une réponse** : vibration, « Envoi… », puis « La TV ne répond pas » avec « Réessayer ».
- **La télécommande reste à portée** : une barre tant que la TV est pilotée, et une notification sur Android.
- **La télécommande s'ouvre à tout moment**, sans rien diffuser, depuis l'accueil du téléphone.
- **Elle pilote toute la TV** : accueil, Netflix, YouTube, marche et arrêt. La TV s'associe une fois, avec un code affiché (Android TV et Google TV).
- **Une TV associée lit même si ProtoFlix y est fermé** : le serveur ouvre l'application, puis lance le titre.
- **Le clavier du téléphone écrit sur la TV**, dans les champs de texte et les recherches de ProtoFlix et de YouTube. Les apps qui dessinent leur propre clavier se pilotent aux flèches.

### Corrigé — 2026-12-13 (diffusion sur la TV)

- **Une série envoyée par une autre personne** continue où en est le profil de la TV, pas celui du téléphone.
- **Un appui n'est plus perdu ni exécuté deux fois** quand la connexion de la TV au serveur se coupe un instant.
- **Une TV à la mauvaise heure obéit** : elle jugeait les commandes trop vieilles d'après sa propre horloge.
- **La TV revient plus vite dans la liste** après une coupure ou un redémarrage du serveur, aussi quand le serveur a changé d'adresse.
- **Le téléphone dit quand la TV n'a pas pu lire un titre**, et n'ouvre plus une télécommande vide après un envoi raté. « Pause » appuyé deux fois reste en pause.

## [1.4.0] — 2026-12-13

La lecture passe avant les téléchargements, la recherche de torrents est refaite, chaque torrent passe par Mega-Debrid ou BitTorrent au choix, les collections se rangent seules, et de nombreux défauts de lecture et de bibliothèque sont corrigés.

Application du téléphone 1.1.1 : la page Téléchargements dit quand un téléchargement est ralenti parce que quelqu'un regarde, quand la source limite les connexions, jusqu'à quand un hébergeur fait attendre, et quand Mega-Debrid ne trouve aucune source. L'application TV reste en 1.1.0.

### Ajouté — 2026-12-12 (priorité à la lecture)

- **Un film regardé à distance passe avant le reste** : les téléchargements, les envois aux autres et les tâches lourdes ralentissent dès le début de la lecture, puis reprennent peu à peu ce que le film n'utilise pas. À la maison, ils ne ralentissent que si la lecture en souffre. Rien n'échoue : tout repart à pleine vitesse après la lecture, ou après une minute de pause.
- **La page Téléchargements dit pourquoi** : « Ralenti : quelqu'un regarde ». Le détail d'une tâche le dit aussi.
- **Un seul réglage**, « Priorité à la lecture », dans la page Serveur, allumé d'office.
- Pour les torrents, il faut la version 1.1.0 du module BitTorrent, disponible sur le dépôt officiel ; avant, ils gardent leur vitesse.

### Amélioré — 2026-12-12 (Mega-Debrid)

- **L'état d'un hébergeur dit ce qui arrive vraiment** : « En ligne » ou « Hors ligne » selon Mega-Debrid, « vérifié » avec l'heure quand ce serveur en a reçu un fichier, « Refusé » avec l'heure quand Mega-Debrid n'avait aucun serveur pour lui. Avant, la page ne montrait que la liste de Mega-Debrid, qui se trompe parfois.
- **Un hébergeur refusé n'arrête plus le téléchargement** : il attend et réessaie tout seul pendant une journée. La carte dit l'heure du prochain essai, avec « Essayer maintenant ». Le formulaire l'annonce avant l'ajout.
- **Les quotas s'affichent** avec ce que ce serveur a reçu dans la journée (Turbobit : « 0 / 80 Go aujourd'hui », par exemple). Le reste de l'usage du compte n'est pas connu.
- Les quotas demandent la version 1.3.0 du module Mega-Debrid ; le reste marche avec les versions précédentes.

### Amélioré — 2026-12-12 (débit des téléchargements)

- **Un refus de connexion ne ralentit plus tout le fichier** : quand un serveur limite les connexions, ProtoFlix garde le nombre qui passait, puis en réessaie une de plus de temps en temps. Avant, un seul refus ramenait à une connexion jusqu'à la fin.
- **Un seul fichier va aussi vite que plusieurs** : ses quatre connexions passaient en fait par une seule, qui plafonnait. Chacune est maintenant une vraie connexion.
- **Deux téléchargements du même serveur se partagent sa limite** au lieu de se faire refuser l'un l'autre.
- **La carte dit quand c'est la source qui limite**, et avance aussi pendant un téléchargement lent : elle pouvait rester à 0 pendant plusieurs minutes.
- **Après une coupure brutale du serveur**, un téléchargement repart en quelques secondes au lieu d'attendre une minute ou plus, et la carte n'affiche plus l'ancienne vitesse.
- **Boutique de modules** : juste après le démarrage du serveur, elle attend la vérification en cours au lieu de répondre « occupée ».
- **Un second téléchargement du même serveur attend son tour** quand le premier occupe toutes les connexions permises. Avant, son lien pouvait être déclaré mort.

### Ajouté — 2026-12-13 (torrents et recherche)

- **Les fichiers `.torrent` sont acceptés** : choisis depuis la page Téléchargements, déposés dessus, ou trouvés par la recherche. Ils passent par Mega-Debrid d'abord. Si Mega-Debrid refuse un torrent, le module BitTorrent prend le relais, à condition d'être installé : votre adresse IP est alors visible des autres participants, et la page le dit. Un compte Mega-Debrid expiré ne déclenche pas ce relais : le téléchargement s'arrête et le dit.
- **La recherche montre aussi les résultats sans lien magnet**, vérifie vraiment la clé API, et dit pourquoi un indexeur n'a pas répondu.
- **Adresses de secours** pour les indexeurs et pour les trackers, dans les réglages du module de recherche.
- **Un DNS propre à ProtoFlix** (`PROTOFLIX_DNS`), quand celui de la box bloque ou détourne un site. Le reste de la machine ne change pas.
- **La recherche dit la fiabilité de chaque torrent**, d'après son nombre de sources : aucune source, risqué, correct ou fiable. Elle montre aussi sa date, combien de personnes le téléchargent et combien de fois il l'a été, quand l'indexeur le dit.
- **Beaucoup plus de résultats** : 100 par indexeur et par page au lieu des 25 premiers, avec des pages, un tri (fiabilité, date, taille) et des filtres par type, qualité et langue.
- **Un torrent sans source chez Mega-Debrid n'attend plus en silence.** Après 10 minutes sans source, le module BitTorrent prend le relais s'il est installé ; sinon la carte le dit, et le téléchargement s'arrête au bout de 24 heures. C'est fréquent avec un site privé. La taille affichée pendant cette attente est la bonne.
- **Une collection entière se range toute seule** : archive ZIP ou RAR, ou torrent de plusieurs films, chaque film va dans son propre dossier. Un film sans année dans son nom ne bloque plus toute la collection, les numéros d'ordre (« 01 - ») ne passent plus dans le titre, et les bonus et bandes-annonces ne sont plus rangés comme des films.
- **Résultats plus lisibles** : le titre et l'année en clair, les collections signalées, et des colonnes pour ceux qui partagent, ceux qui téléchargent, la taille et la date. Un clic sur une colonne trie.
- **Mega-Debrid ou BitTorrent, au choix** : au moment d'ajouter un torrent, vous dites par où il passe. « Automatique » essaie Mega-Debrid, puis BitTorrent s'il n'y arrive pas. « Mega-Debrid » choisi exprès ne passe jamais en BitTorrent.
- **La place libre de chaque bibliothèque** s'affiche à côté de son nom, là où l'on choisit la destination d'un téléchargement. Elle passe en orange sous 20 Go.
- Il faut les nouvelles versions des modules : Recherche 1.2.1, Mega-Debrid 1.4.0, BitTorrent 1.2.0.

### Corrigé — 2026-12-13 (lectures en cours)

- **La fiche d'une lecture en cours retrouve sa mise en page** : une case vide apparaissait en haut à gauche, et l'image du film passait à droite.

### Corrigé — 2026-12-13 (mises à jour du serveur)

- **Un retour en arrière n'écrase plus une base utilisée depuis** : quand une mise à jour ratée laissait sa trace, un redémarrage ultérieur pouvait remettre la vieille copie de la base par-dessus l'actuelle. Si l'ancienne version tourne, sa base reste en place ; sinon, la base remplacée est gardée à côté.
- **Un `apt` occupé ou cassé ne laisse plus le serveur arrêté** : la mise à jour attend son tour, vérifie l'installation avant d'arrêter le serveur, et le redémarre dans tous les cas où l'ancienne version est encore là.
- **Une mise à jour refusée avant l'arrêt du serveur dit pourquoi**, au lieu de rester « en cours » jusqu'au redémarrage.
- **Docker : une mise à jour coupée net se termine au démarrage suivant**. Avant, le serveur pouvait rester arrêté, et l'ancien conteneur bloquait les mises à jour suivantes.
- **Une migration de la base qui échoue ne remplit plus le disque** : une seule copie reste, et les essais s'espacent (systemd 254 et plus).

### Corrigé — 2026-12-13 (lecture)

- **La reprise ne revient plus en arrière** quand un autre appareil était resté en pause sur le même film, puis fermé, ni quand l'horloge d'un appareil est fausse : c'est l'heure du serveur qui compte.
- **Une conversion interrompue en plein film ne passe plus pour la fin du film.** Pendant un téléchargement, elle attend aussi la suite plus longtemps (10 minutes au lieu de 2).
- **Le démarrage d'une conversion n'est plus coupé** par le nettoyage des lectures abandonnées, avec le message « Un administrateur a arrêté cette lecture ».
- **TV en direct de la box** : une chaîne dont l'image ne vient plus est relancée au lieu de rester figée, et rouvrir une chaîne tout juste fermée marche.
- **Copies hors ligne** : une copie dont la tâche a disparu ne reste plus « en préparation » sans fin.

### Corrigé — 2026-12-13 (site web)

- **La musique s'arrête quand un film s'ouvre** ou quand on se déconnecte. Elle continuait, sans bouton pour l'arrêter.
- **La pause marche sur tous les morceaux**, y compris ceux de YouTube Music joués sans téléchargement.
- **Après une coupure du réseau, le film ou le morceau reprend** au même endroit. Un film converti restait sur « Chargement ». Un morceau repart aussi après une longue pause.
- **L'écran de fin et l'épisode suivant s'affichent** même quand le fichier finit un peu avant sa durée annoncée.
- **Une lecture arrêtée par un administrateur le dit.**
- **Les pages restent à jour après un redémarrage du serveur**, sans les recharger.
- **La file de musique revient** quand on se connecte après avoir ouvert le site déconnecté.

### Corrigé — 2026-12-13 (bibliothèques)

- **Un dossier illisible un moment ne fait plus disparaître ses films.**
- **Une erreur passagère du disque ne marque plus un fichier « illisible » pour de bon** : il est relu plus tard, jusqu'à quatre fois.
- **Un fichier non reconnu puis renommé est réessayé** avec son nouveau nom.
- **Un fichier daté dans le futur entre dans la bibliothèque.**
- **Une recherche de fiche interrompue se termine plus tard** : des épisodes restaient sans titre ni image.
- **Les épisodes à partir du numéro 1000 sont reconnus** (S21E1015, par exemple).
- **Un envoi terminé dans l'espace privé n'est plus jeté** quand sa vérification n'aboutit pas.
- Au premier passage après la mise à jour, les fichiers illisibles ou non reconnus et les séries incomplètes sont repris une fois. Des titres peuvent apparaître.

### Corrigé — 2026-12-13 (comptes)

- **Un compte qui devient un compte enfant** voit ses limites appliquées tout de suite, y compris à ce qu'il regarde.

### Ajouté — 2026-12-13 (modules)

- **Mettre les modules à jour depuis le terminal du serveur** : `sudo protoflix module update` installe les nouvelles versions officielles, serveur en marche, sans passer par l'administration (pas avec Docker, où l'administration reste le chemin). Une version qui demande un nouvel accès attend toujours votre accord, et l'ancienne revient seule si la nouvelle ne passe pas sa vérification.

## [1.3.2] — 2026-12-12

Conversion plus légère sur le processeur, pour l'image comme pour le son, AV1 des Pixel par la puce, téléchargements qui ne s'arrêtent plus sur les serveurs qui limitent les connexions.

### Amélioré — 2026-12-12 (transcodeur)

- **Conversion plus rapide sur le processeur** : un film 4K demande 14 à 16 % de temps en moins sur le film mesuré (Intel N100 et Ryzen 5 5600H), et le premier segment arrive plus tôt. L'image est égale ou meilleure en moyenne au même débit ; à 2 Mb/s en 720p, certaines scènes perdent un dixième de point de VMAF.
- **Son AAC encodé avec bien moins de processeur** : 37 à 42 % de moins que la 1.3.1 sur l'Intel N100, en 5.1 comme en stéréo. Le son change très peu : la note ViSQOL moyenne est égale à 0,005 point près sur cinq films. Pas encore mesuré en vitesse sur ARM.

### Corrigé — 2026-12-12 (service média)

- **Le service média séparé démarre avec l'unité systemd du projet** : elle lui interdisait `chown`, dont il a besoin pour donner son socket à son groupe (`--group`), et le serveur l'attendait sans démarrer. L'installation normale ne l'utilise pas.
- **Les conversions vidéo ne sont plus refusées quand un réseau nommé existe sur la machine** (`ip netns`, par exemple), sur un serveur réglé avec `PROTOFLIX_MEDIA_SERVICE`. Le programme prenait sa propre connexion au service pour un fichier d'entrée et la fermait : « recvmsg: bad file descriptor ».

### Corrigé — 2026-12-12 (Pixel)

- **L'AV1 passe enfin par la puce du Pixel** : annoncé en 1.3.0, il restait au processeur en 1.3.0 et en 1.3.1. Les conversions tournent isolées, sans droit d'ouvrir un socket, et le bloc AV1 se joint justement par un socket. Seule la conversion d'un film AV1 reçoit ce droit, et pour ce type de socket seulement. Avec le service média, les échantillons de l'essai du démarrage étaient en plus illisibles pour son compte : les décodeurs essayés ainsi (AV1, et sur les cartes MPEG-2 et VP9) passaient pour absents.

### Corrigé — 2026-12-12 (serveur)

- **Accès à distance des applis et liens entre serveurs** : fermer une voie n'attend plus la réponse de l'autre côté, et un délai repoussé pendant un envoi ne coupe plus cet envoi.
- **Téléchargement depuis un serveur qui limite les connexions** (réponses 403, 429 ou 503) : une seule connexion continue, les autres lui laissent leur part. Elles redemandaient toutes ensemble, et le téléchargement s'arrêtait après quelques secondes avant de recommencer.

## [1.3.1] — 2026-12-12

HEVC des cartes Nvidia corrigé, son encodé avec moins de processeur, début de certains films corrigé sur les Pixel, éditeur de modules plus clair, lecture qui ne casse plus tout à la fin d'un film.

### Corrigé — 2026-12-12 (éditeur de modules)

- **La liste des problèmes d'un module s'ouvre enfin** : la pastille « 1 problème » ouvrait une liste que l'en-tête cachait. Elle s'affiche par-dessus la page, dit ce qui manque et mène au champ à remplir.
- **« Pourquoi contacter … ? » est marqué obligatoire** tant qu'il est vide, et « Essayer » et « Installer » disent au survol pourquoi ils sont éteints.
- **L'accueil suit un module réinstallé** sans recharger la page.

### Amélioré — 2026-12-12 (éditeur de modules)

- **Les cartes se trouvent par ce qu'elles font** : « limiter » ou « premiers » mène à « Prendre une partie », dans la liste de gauche comme dans la recherche rapide.
- **Un lien refusé dit pourquoi** : le type attendu, le type reçu et quoi faire.
- **Après l'installation**, le message dit si le module tourne déjà, et mène à l'accueil ou à son activation. Avant, la fenêtre dit quelle version est remplacée.
- **Une rangée de cartes sur l'accueil défile de côté**, comme les autres, au lieu de s'étaler sur plusieurs lignes ; son titre n'est plus écrit deux fois.
- **Le moteur des modules sans code** n'est plus affiché « Désactivé » : il sert dès qu'il est installé.

### Corrigé — 2026-12-12 (lecteur web)

- **Le lecteur dit ce qui convertit vraiment l'image** : il annonçait « Logiciel (libx264) » pour toute conversion, même faite par la carte graphique. Il distingue maintenant la carte graphique ou la puce vidéo du processeur, aussi quand le processeur prend le relais d'une carte qui a échoué. Le modèle du matériel reste réservé aux administrateurs.

### Corrigé — 2026-12-12 (serveur)

- **La prévision de lecture ne dit plus l'encodeur du serveur** : elle donnait à tous les comptes son nom exact (`hevc_nvenc`, par exemple) et d'autres détails de la machine. Elle dit seulement si c'est le matériel ou le processeur qui convertit.
- **Le banc de conversion est pris en compte dès le démarrage** : avec une seule carte, le nombre de conversions hybrides mesuré par le banc était ignoré après un redémarrage, quand les réglages arrivaient avant la détection de la carte. Le serveur pouvait alors en accepter plus que la machine n'en tient.

### Amélioré — 2026-12-12 (vieilles cartes Nvidia)

- **Films HDR que la carte Nvidia ne sait pas décoder** : la carte convertit maintenant les couleurs du HDR, au lieu de laisser ce travail au processeur. Environ 30 % de processeur en moins sur une RTX 3050. Pas encore essayé sur une carte ancienne.

### Amélioré — 2026-12-12 (transcodeur)

- **Son AAC encodé plus vite sur les processeurs Intel et AMD** : environ 20 % de processeur en moins pour l'encodeur, mesuré sur l'Intel N100. Le son est identique au bit près.
- **Son AAC encodé plus vite sur ARM** : 5 à 9 % de processeur en moins pour l'encodeur, mesuré sur un Pixel 6 Pro. Le son est identique au bit près.
- **Conversion plus légère sur les Pixel** : la partie vidéo d'un film 4K demande deux fois moins de processeur à FFmpeg, aux mêmes octets près, mesuré sur un Pixel 6 Pro. Il faut pour cela le nouveau module `tas-sans-cache` de Pixel Server, pas encore publié ; sans lui, rien ne change.

### Corrigé — 2026-12-12 (Pixel)

- **Images abîmées au tout début de certains films HEVC sur les Pixel** : quand un fichier commence par une image clé dont les suivantes dépendent d'images absentes, la puce en rendait quelques-unes fausses. Elles sont maintenant écartées, comme le demande la norme. Les sauts dans un film converti n'étaient pas touchés.

### Corrigé — 2026-12-12 (HEVC de la carte Nvidia)

- **HEVC des cartes Nvidia récentes plus beau** : en 8 bits, la 1.3.0 l'envoyait sans images B, parfois moins beau que le H.264 au même débit. Avec elles, il est au moins aussi bon sur les trois films mesurés (RTX 3050), jusqu'à 4,9 points de VMAF de plus sur les images les plus difficiles. La conversion est 6 à 9 % plus courte qu'en H.264, contre 16 à 17 % sans ces images B.
- **Films HDR convertis plus vite pour les appareils qui lisent le HEVC 10 bits** : 8 à 13 % de temps en moins sur une RTX 3050. L'image est équivalente, un peu en dessous sur le film le plus difficile (0,4 point de VMAF au plus en moyenne).
- Une carte qui refuse ces images B (GTX 1080, par exemple) garde le réglage soigné.

### Corrigé — 2026-12-12 (lecture)

- **Sauter tout à la fin d'un film converti par une carte Nvidia** n'arrête plus la lecture sur une erreur.

## [1.3.0] — 2026-12-12

Accès à distance des applications sans port ouvert, migration depuis Plex, Chromecast et Android Auto depuis le téléphone, conversion pendant la lecture sur une autre machine, sauts plus rapides sur Nvidia, applications 1.1.0.

### Modifié — 2026-12-12 (HEVC de la carte Nvidia)

- **Le HEVC 8 bits de NVENC est plus rapide à produire** : en SDR 8 bits, le serveur prend le réglage rapide de la carte (p1). Mesuré sur une RTX 3050 : une conversion 16 à 17 % plus courte que notre H.264. *Corrigé le 2026-12-12 : ce gain ne vaut que pour une sortie en 8 bits. Un film HDR envoyé à un appareil qui lit le HEVC 10 bits garde l'ancien réglage (p4) et ne va pas plus vite. La qualité annoncée au départ venait d'un réglage que le serveur n'envoie pas. Remesurée, au même débit que notre H.264, elle dépend du film : sur les 5 % pires images, 0,1 à 1,2 point de VMAF de moins sur deux films, 0,7 à 3,7 de plus sur le troisième.* Il part vers les clients qui lisent le HEVC (TV, téléphone, Safari, Chrome avec décodage matériel).

### Amélioré — 2026-12-12 (transcodeur)

- **Son AAC encodé plus vite** : 2 à 3 % de processeur en moins sur ARM pour l'encodeur, et 6 à 10 % plus rapide sur les Intel faits seulement de petits cœurs, comme le N100. Le son est identique au bit près.

### Ajouté — 2026-12-11 (accès distant des applis, ADR 0067)

- **La TV et le téléphone joignent leur serveur hors de la maison, sans port ouvert sur la box** : quand le serveur a allumé « Rendez-vous protoflix.club », l'appli qui ne le trouve pas directement passe par le point de rendez-vous. Elle y annonce un jeton tiré du secret de son appareil, qui change chaque heure, puis ouvre à travers les box un chemin QUIC chiffré, vers la seule clé du serveur qu'elle a épinglée. Films, musique, images et API passent par ce chemin sans rien changer d'autre. Les médias ne passent jamais par protoflix.club, et pfmeet n'a pas changé. Une ligne du panneau Compte (téléphone) et des Réglages (TV) dit par où passe la connexion, ou pourquoi elle ne passe pas.
- **Rendez-vous** : deux annonces trop rapprochées du serveur faisaient ignorer la seconde par le point de rendez-vous ; un lien ou un appareil nouveau n'était alors présenté qu'au tour suivant, 25 s plus tard. Les annonces sont maintenant espacées d'une seconde.

### Corrigé — 2026-12-11 (sécurité, audit V1 6.6)

- **Le téléphone, la TV et la montre prouvent de nouveau l'identité du serveur plus souvent** : après toute connexion coupée avec lui, et au moins toutes les cinq minutes, plus seulement au changement de réseau. Un appareil qui prenait l'adresse du serveur pendant que l'appli tournait pouvait recevoir une requête avec le jeton de la session : vu sur l'émulateur de la montre. Juste avant qu'une requête parte, l'appli redemande la preuve si la requête passe par une connexion nouvelle, si la connexion vient de se rompre ou si la dernière preuve a expiré ; sans preuve, rien ne part. Les trois applis partagent cette règle, dans le cœur. Un essai le vérifie : un autre serveur mis à la même adresse ne reçoit que la demande de preuve.

### Ajouté — 2026-12-11 (téléchargements, V2)

- **Ce qu'est un téléchargement, dès l'ajout** : le serveur lit son nom et cherche l'œuvre avant qu'un seul fichier n'arrive, comme le catalogue cherche ses fichiers : TMDB pour un film ou une série, la bibliothèque de musique puis MusicBrainz pour un album. Les cartes du site, la page Téléchargements de la TV et l'appli téléphone montrent ce titre et son image (fond sans texte d'abord), puis l'image de l'œuvre que le fichier est devenu une fois rangé. Un nom qui change (le vrai nom donné par le débrideur) est cherché de nouveau. L'image passe par le serveur (`GET /downloads/{id}/image`), pour qui voit le téléchargement. Rien n'est rangé d'après ce nom : l'import lit toujours les fichiers.
- **« Quel album ? » pré-rempli** : le formulaire part de l'artiste et de l'album que le serveur propose, lus dans les étiquettes et les dossiers des morceaux, sinon dans le nom débarrassé du site, de l'année et des notes d'extraction (`album_hint`).
- **L'appli téléphone répond aux questions** : « Film ou série ? » (avec l'ID ou le lien TMDB, facultatif) et « Quel album ? » se règlent depuis la ligne du téléchargement, comme sur le site et la TV.

### Corrigé — 2026-12-12 (téléchargements, V2)

- **Pairs d'un torrent** : le nombre de pairs que donne le module BitTorrent n'arrivait jamais au téléchargement (`peers` restait vide) ; il paraît maintenant sur la carte tant que le torrent se télécharge.
- **Pochette d'un album rangé** : la carte d'un album rangé sans pochette (ni dans ses fichiers, ni encore donnée par MusicBrainz) pointait vers une image absente. Le lien n'est donné qu'une fois la pochette là ; en attendant, la carte garde l'image trouvée d'après le nom. MusicBrainz occupé (503) est redemandé au passage suivant, comme TMDB pour le nom.

### Ajouté — 2026-12-11 (migration depuis Plex, ADR 0031)

- **Venir de Plex** : la page de migration lit un Plex Media Server par son API locale, avec le jeton du propriétaire (`X-Plex-Token`), comme elle lit Jellyfin et Emby. Le propriétaire retrouve ses vus, ses positions de reprise et leurs dates. Les autres comptes du serveur (gérés, amis) retrouvent leurs vus datés, tirés de l'historique du serveur, mais pas leurs positions : il faudrait leur propre jeton, que seul plex.tv délivre. Pour les **amis**, une case de la page accepte qu'on le demande à plex.tv : une seule lecture de la liste des partages du serveur, gratuite, sans rien y écrire ni garder les jetons. Leurs positions viennent alors aussi. Les utilisateurs gérés (Plex Home) restent à leurs vus. Sans la case, plex.tv n'est jamais contacté. Les fichiers se retrouvent par leur chemin, puis par TMDB, IMDb ou TVDB (agents actuels et anciens), puis par leur nom. Un serveur qui n'est pas un Plex le dit (`source_not_plex`) avant que le jeton parte. Essayé contre Plex Media Server 1.43.6 sur le N100 : films, série et épisodes retrouvés par leur chemin (19, les 3 autres étant hors de ProtoFlix), 3 vus, 4 avancées et 4 champs verrouillés importés en 0,06 s, un second import n'écrit rien.
- **Le seul administrateur des deux côtés est rattaché tout seul**, pour toutes les sources : le propriétaire d'un Plex s'appelle souvent « Administrator », et son état n'était repris que si on le rattachait à la main.
- **Les métadonnées verrouillées viennent aussi**, de Plex, de Jellyfin et d'Emby : titre, titre original, titre de tri, année, résumé et genres verrouillés là-bas deviennent des corrections manuelles verrouillées ici. Un champ déjà corrigé à la main dans ProtoFlix est gardé. Le rapport les compte (`locked`).

### Modifié — 2026-12-11 (connexion d'une TV, Mon compte)

- **Connecter une TV avec son seul téléphone** : l'appareil photo suffit, sans l'appli ProtoFlix ni ordinateur. La TV dit quoi faire en deux étapes, montre l'adresse à ouvrir en court (`192.168.1.20:8096/appareil`, sans `http://`) et rappelle que le téléphone doit être sur le même Wi-Fi ; si l'administrateur a donné une adresse publique (module « Accueil des proches »), la TV montre celle-ci et la met dans son code QR. Le code QR mène à « Connecter la TV ? », le code déjà rempli, et y revient après la connexion au site : avant, le code se perdait en route et l'on arrivait sur l'accueil. Le code se tape aussi à la main dans un grand champ (casse, espaces et tiret au choix), et le menu du compte mène à « Connecter une TV ». Sur la TV, « Pas de téléphone ? Se connecter avec e-mail et mot de passe » est en vue.
- **Mon compte refait** (anciennement « Compte et préférences ») : un sommaire (colonne sur ordinateur, rangée qui défile sur téléphone), une liste par rubrique, et sur téléphone les choix sous leur intitulé au lieu d'être serrés à côté. « Enregistré » s'affiche en bas de l'écran, où que l'on soit dans la page. Les appareils connectés proposent « Connecter une TV » à côté de « Connecter un téléphone ».

### Ajouté — 2026-12-11 (liens entre serveurs, ADR 0050)

- **Conversion chez celui qui reçoit** : quand le serveur d'un proche ne convertit pas pour le lien, n'a pas de moteur ou pas de place, ou décoderait l'image sur son processeur alors que le vôtre fait tout sur sa carte, votre serveur lit le film original chez lui et le convertit lui-même (fichiers Matroska). Sur un banc, un film 4K HEVC passe ainsi de 1,1 à 11 fois le temps réel. Avant, la lecture était refusée dans les deux premiers cas. L'original ne part que s'il passe sous le plafond du lien et dans le débit mesuré depuis ce serveur (20 Mb/s tant que rien n'est mesuré). Compatible avec un serveur d'avant, dans les deux sens. `PROTOFLIX_FEDERATION_CONVERT_HERE=false` l'empêche ([étude](docs/design/federation/conversion-chez-celui-qui-recoit.md)).

### Ajouté — 2026-12-11 (appli téléphone)

- **Téléchargements réglés une fois** : dans le panneau du compte, une qualité pour toutes les copies (ou « Demander à chaque fois ») et « Seulement en Wi-Fi », qui fait attendre les téléchargements hors données mobiles. « Toujours cette qualité » se coche aussi au moment du choix. « Télécharger la saison » demande la qualité une fois pour tous les épisodes pas encore sur l'appareil.
- **La musique dans Android Auto** : l'appli se déclare à Android Auto, qui la liste. Les albums et les listes s'affichent en grille avec leurs pochettes, lues par l'appli avec sa connexion et prêtées seulement à l'appli qui parcourt. La recherche trouve artistes, albums et titres. La voix (« joue … sur ProtoFlix ») lance ce que les mots nomment le mieux, ou sans mots l'album écouté en dernier. Installée hors du Play Store, l'appli n'apparaît dans Android Auto qu'avec « Sources inconnues » coché dans ses paramètres pour développeurs.
- **Lire sur un Chromecast** depuis l'appli téléphone : un Chromecast, une Google TV ou une TV avec Google Cast du même réseau apparaît dans « Lire sur… », à côté des TV qui ont ProtoFlix. La TV lit le film elle-même, depuis le serveur ; le téléphone devient sa télécommande (pause, avance, volume, sous-titres) et peut reprendre le film où il en est. Sans les services de Google : le protocole est écrit dans l'appli. Le serveur connaît ce que lit un Chromecast (profil `chromecast@1`) et convertit le reste ; ses adresses de lecture se lisent depuis le récepteur de Google (CORS), le jeton restant la seule clé.
- **Le poids d'une copie avant de la choisir** : chaque qualité dit « Au plus X », un plafond que la copie tient (le serveur la limite à ce débit, son compris). « Qualité d'origine » donne la taille du fichier, ou leur somme pour plusieurs titres quand elle est connue.
- **L'image décodée par FFmpeg à part** dans l'appli téléphone : les films que le téléphone ne sait pas lire seul (MPEG-2, VC-1, H.264 10 bits) sont décodés par FFmpeg dans un processus isolé par Android, comme le son depuis l'audit V1. Ce processus n'a ni le réseau, ni les fichiers de l'appli, ni son jeton : un fichier piégé qui viserait FFmpeg n'atteint plus l'appli. L'image revient par une mémoire partagée, et l'appli ne fait plus que la copier à l'écran. Sur un Pixel 9 Pro, aucune image perdue de plus. Android 8.0 n'a pas cette mémoire partagée : là, le serveur convertit.
- **Deux widgets pour l'écran d'accueil** : « Reprendre » montre jusqu'à trois titres en cours, avec leur image et leur avancée ; un toucher relance le lecteur où il s'était arrêté. « Musique » montre le morceau en cours et sa pochette, avec lecture, pause et suivant. Un widget se voit parfois téléphone verrouillé : « Reprendre » ne montre rien de l'espace privé, ni rien pour un compte enfant ou ado, ou derrière un code rapide. Il se met à jour quand on quitte l'appli et au contrôle régulier des notifications.
- **Une appli pour les montres Wear OS** (Wear OS 3 et plus) : une télécommande des TV au poignet. La montre trouve le serveur sur son Wi-Fi, ou prend une adresse saisie. Elle se connecte par un code, comme la TV, approuvé sur le téléphone (Compte › « Connecter une TV ou une montre ») ou sur la page `/appareil` du web, qui nomme aussi les montres. Elle liste les TV du compte et ce qu'elles lisent, puis donne lecture et pause, 10 secondes en arrière ou en avant, et le volume, aux touches ou à la couronne, un cran par pas. Révoquée depuis le compte, elle revient à son code. Sans les services de Google : la montre parle au serveur elle-même. Comme le téléphone et la TV, elle retient la clé du serveur au premier contact et n'envoie rien à une adresse qui ne la prouve plus : elle propose alors de choisir un serveur. Essayée sur un émulateur Wear OS 6, aucune montre n'étant à la maison. Pas encore à télécharger : elle n'est ni sur le site ni dans les paquets.

### Ajouté — 2026-12-11 (journaux, ADR 0053)

- **Journal sur disque** : les lignes du journal sont aussi écrites dans `DATA_DIR/logs`, avec rotation (10 Mio ou 24 h par fichier, fichiers compressés), gardées 14 jours et 200 Mio au plus (`PROTOFLIX_LOG_DIR`, `PROTOFLIX_LOG_MAX_MIB`, `PROTOFLIX_LOG_KEEP_DAYS`). Le journal systemd ou Docker continue comme avant.
- **Paquet de diagnostic** : dans Gestion › Serveur › Erreurs récentes, « Copier » ou « Télécharger » donne la version, le système, les chaînes de conversion, les modules, les disques, les erreurs récentes et les dernières lignes du journal. Les noms, chemins, titres, adresses, identifiants et secrets en sont retirés, comme dans un rapport d'erreur.
- **Une erreur qui se répète prévient l'administrateur** : 10 fois la même erreur en une heure envoie une notification, une par erreur et par jour. Une requête abandonnée par le client ne compte pas.
- **Source maps du web** : faites à la construction, jamais servies, gardées par le projet pour relire la pile d'une erreur du site (`web/scripts/unmap.mjs`).

### Ajouté — 2026-12-11 (workers distants, ADR 0020, étape 3d)

- **Une autre machine peut convertir pendant la lecture** : un worker qui a FFmpeg propose sa carte aux lectures du serveur. Une lecture y va quand l'image y est meilleure, ou quand le serveur n'a plus de place. Le worker envoie chaque segment au serveur, qui le sert au lecteur : le lecteur ne parle qu'au serveur. Si le worker tombe, le serveur continue la lecture ailleurs, dans la même liste de lecture, sans que le lecteur ait à recommencer. `PROTOFLIX_WORKER_PLAYBACK=0` garde un worker hors des lectures.

### Corrigé — 2026-12-11 (téléphone)

- **Archive du compte sur Android 8 et 9** : l'analyse de l'app signalait l'enregistrement dans Téléchargements comme réservé à Android 10. Rien ne plantait : Android 8 et 9 passent déjà par le dossier Téléchargements de l'app, listé dans l'app Téléchargements une fois le fichier fini. Le chemin d'Android 10 est maintenant marqué comme tel, et l'analyse ne relève plus d'erreur.

### Corrigé — 2026-12-11 (Docker)

- **Premier compte depuis la machine qui fait tourner Docker** : ouvrir `http://localhost:8097` sur cette machine, ou passer par Docker Desktop, refusait la création du premier administrateur, même avec le bon code d'installation. La connexion arrive par la passerelle du conteneur, comptée comme l'extérieur. Le bon code suffit désormais à travers elle ; pour tout le reste, la passerelle reste l'extérieur.

### Corrigé — 2026-12-11 (téléchargements)

- **Dossier d'un film dans une bibliothèque partagée** : avec le paquet 1.2.0, ranger un téléchargement dans un nouveau dossier échouait (« Erreur du serveur pendant le téléchargement ») quand la bibliothèque appartient à un groupe (dossier setgid). L'unité systemd interdit de poser ce bit, et le serveur tentait de le reposer : il garde maintenant le dossier tel que le système l'a créé.
- **Hébergeur sous une autre adresse** : un lien dont l'hébergeur a changé de fin d'adresse (dailyuploads.vip, que Mega-Debrid ne connaît que sous .net et .io) passe par Mega-Debrid sous l'adresse qu'il connaît, au lieu d'être téléchargé en direct et de finir sur « le lien mène à une page web ».
- **Mega-Debrid occupé** : « Aucun serveur disponible pour cet hébergeur » est réessayé plus tard au lieu d'arrêter le téléchargement.
- **Photos et images interrompues** : une image dont la page a été quittée en cours de route n'est plus comptée comme une erreur du serveur.

### Amélioré — 2026-12-11 (transcodeur)

- **Pixel : AV1 décodé par la puce** : sur le Google Tensor, l'AV1 passe par le bloc BigOcean quand il répond au démarrage, avec les mêmes images que le décodeur du processeur. 30 s de 4K HDR10 en 1080p : 6,2 s au lieu de 18,7, et 4,7 s de processeur au lieu de 72. *Rectificatif (2026-12-12) : mesuré avec FFmpeg lancé seul ; dans la 1.3.0 et la 1.3.1 installées, l'AV1 reste au processeur.*
- **DTS plus rapide sur ARM** : le décodage DTS-HD MA va 19 à 22 % plus vite sur arm64, au bit près.
- **Sauts plus rapides sur Nvidia** : un saut démarre 110 à 175 ms plus tôt. Un FFmpeg de réserve garde la carte ouverte, prêt dès l'ouverture de la page d'un titre, et rendu après 60 s sans lecture.
- **Le HDR aussi baisse de taille sans relance** : quand la machine ne suit plus la conversion, la lecture passe à une définition plus basse sans relancer FFmpeg, y compris pour un film HDR ramené en SDR, dont toute la chaîne de filtres est refaite à la nouvelle taille. Sur un N100 (2 cœurs, un autre encodage lancé à côté) : bascule en 3,5 à 6,3 s au lieu de 6,4 à 8,5, et 2,9 à 3,1 s d'attente sur 2 minutes de lecture au lieu de 4,3 à 5,4.
- **Moins de mémoire par conversion sur AMD et Intel** : en Vulkan, le décodeur ne réserve plus que les images dont le film a besoin. Une conversion 4K prend 25 à 38 % de mémoire en moins sur une Radeon (Forrest 617 → 416 Mo, Odyssée HDR10 690 → 427 Mo), avec des images identiques au bit près, vérifiées sur des films entiers.
- **Aperçus et copies hors ligne comme la lecture** : les aperçus passent par nos tons, HLG et Dolby Vision 5 compris, deux fois plus vite et avec quatre fois moins de processeur. Les copies hors ligne sont réduites d'abord, puis passent par nos tons et le x264 réglé comme la lecture : en HDR, 2,2 à 3,7 fois plus rapides, et meilleures à taille égale.
- **Le poids annoncé d'une copie hors ligne est un plafond** : une copie ne dépasse plus le débit de la qualité choisie (6, 3 ou 1,2 Mb/s pour l'image). Une image déjà assez légère est copiée telle quelle seulement si son débit tient sous ce plafond ; avant, elle pouvait le dépasser de 25 %.
- **Dolby Vision 5 sur Nvidia** : les tons CUDA lisent la même table que Vulkan, 2,5 fois moins chers, pour une différence invisible.

### Corrigé — 2026-12-11 (sous-titres)

- **ASS stylés** : un sous-titre ASS dont la police jointe est déclarée `font/ttf` perdait ses styles (envoyé en WebVTT). Les bibliothèques sont réanalysées une fois avec la prochaine version.

### Corrigé — 2026-12-11 (unités systemd et disques mécaniques, audit V1 10.1 et 3.8)

- **Cartes Nvidia sous le paquet** : avec les pilotes récents (620), l'unité refusait la carte, et aucune conversion Nvidia n'était trouvée. Les unités du serveur et du worker ouvrent maintenant la carte sous ses deux noms.
- **Bibliothèque en lecture seule pour le serveur** : supprimer un film, déposer des fichiers ou ranger un téléchargement disent maintenant que le dossier est en lecture seule (`library_read_only`). Avant : « erreur interne », « aucun dossier en ligne », ou huit essais pour rien. Le guide d'installation dit comment ouvrir le dossier (`ReadWritePaths=`).
- **Disques mécaniques** : l'aide SMART facultative ne réveille plus un disque en veille, et ses lectures ne passent plus pour des erreurs d'E/S dans le gardien.

### Amélioré — 2026-12-11 (musique)

- **Recherche musique plus rapide** : les morceaux, albums et artistes sont trouvés par un index de trigrammes au lieu d'un `LIKE` sur toute la collection. Sur 48 000 morceaux, de 2 à 40 fois plus rapide selon le texte (migration 00074).

### Corrigé — 2026-12-10 (workers distants)

- **Worker** : une mise à jour qui a échoué n'est plus redemandée à chaque redémarrage du worker, ce qui finissait par bloquer le service de mise à jour. Elle est redemandée au bout de 6 h.

## [1.2.0] — 2026-12-10

Liens entre serveurs v2, machines de calcul séparées, regarder ensemble, HDR en HEVC 10 bits, sous-titres stylés, recherche plus riche, applications 1.0.

### Ajouté — 2026-12-10 (workers distants, ADR 0020 : unité et mises à jour)

- **Le worker s'installe avec le paquet et se met à jour seul** : `protoflix-worker.service` et `/etc/protoflix/worker.env` arrivent avec le paquet (et `install.sh`), sans être activés. Le worker suit la version de son coordinateur et l'installe entre deux tâches, comme le serveur. Une mise à jour laisse le serveur éteint sur une machine qui n'est que worker.

### Ajouté — 2026-12-10 (workers distants, ADR 0020, étape 3c)

- **Une autre machine peut faire les aperçus, les génériques et le volume sonore** : `protoflix worker` avec FFmpeg prend aussi ces tâches. Le serveur vérifie chaque résultat avant de le garder (planches JPEG à la mise en page attendue, marqueurs dans le fichier, mesures plausibles). `PROTOFLIX_REMOTE_JOBS` accepte `media.previews`, `media.markers` et `music.loudness`.

### Ajouté — 2026-12-10 (workers distants, ADR 0020, étape 3b)

- **Une autre machine peut analyser les fichiers** : `protoflix worker` avec ffprobe prend l'analyse des bibliothèques dont il voit les dossiers, et renvoie chaque résultat au serveur, qui l'enregistre. Le serveur n'accepte que les fichiers qu'il a confiés, et refuse une analyse faite par une autre version. `PROTOFLIX_REMOTE_JOBS` (`offline.convert`, `media.analyze`) laisse ces tâches aux workers : le serveur ne les fait plus lui-même.

### Ajouté — 2026-12-10 (workers distants, ADR 0020, étape 3a)

- **Une autre machine peut convertir les copies hors-ligne** : `protoflix worker` sur une machine qui voit les mêmes fichiers, enrôlée dans l'administration (`/api/v1/admin/workers`, jeton montré une fois, révocable). Le serveur ouvre son API interne avec `PROTOFLIX_INTERNAL_ADDR`, toujours en TLS avec un certificat fait de sa clé d'installation, que le worker épingle. Le worker n'ouvre jamais la base : il renvoie le fichier, et le serveur l'enregistre. Migration 00073.

### Sécurité et ajouté — 2026-12-10 (liens entre serveurs v2, ADR 0050 et 0052)

- **Le secret d'une invitation ne voyage plus** : celui qui accepte envoie une preuve liée à sa clé et à son lien (audit V1, 6.1). **Rupture** : un serveur 1.1.x ne peut plus accepter une invitation d'un serveur 1.2, ni l'inverse (`peer_outdated`, « l'autre serveur doit être mis à jour »). Les liens déjà faits continuent de marcher.
- **Jetons du rendez-vous tournant chaque heure**, tirés pour les nouveaux liens d'une graine que seuls les deux serveurs ont (audit V1, 6.2). Les deux serveurs doivent être à jour pour se retrouver par protoflix.club.
- **Rendez-vous en IPv6** : un seul socket pour les deux familles, une annonce par famille, et la page montre l'adresse vue en IPv6.
- **HTTPS propre au serveur pour les liens** (`PROTOFLIX_FEDERATION_TLS_ADDR`, `PROTOFLIX_FEDERATION_TLS_PUBLIC`) : un certificat fait de la clé d'installation, que l'autre serveur épingle. Le lien direct en HTTPS se fait sans domaine ni mandataire, par un port ouvert ou par l'IPv6.
- **Lien mort signalé** : un lien silencieux depuis trois jours, dans les deux sens, le dit sur sa page, et son compte reçoit une seule notification (`federation.link_dead`).
- **Relecture de sécurité des liens v2** : la graine des jetons mêle une clé X25519 de la poignée de main (le code seul ne la donne plus) ; le HTTPS propre d'un serveur (`https+pin://`) et les adresses IP n'acceptent que la clé épinglée, jamais un certificat d'autorité ; chaque réponse est vérifiée, même sur une connexion réutilisée. Un serveur de juste avant (sans `meet_key`) doit être mis à jour.
- **Chemin percé mort vu en 20 s** au lieu de 2 min.
- **Rendez-vous : nonce renvoyé dans « seen »** : un « seen » forgé sous l'adresse du point de rendez-vous est ignoré. `pfmeet` doit être mis à jour avant les serveurs.
- **Deux voies percées ouvertes en même temps entre deux serveurs** : les deux côtés gardent la même (classées par le TLS de la connexion), une voie ouverte pour un lien sert l'invitation en attente vers la même clé, et la poignée de main se refait une fois si sa voie vient d'être remplacée. Corrige `TestMeetingPointInvitation`, qui échouait une fois sur six.
- **Secrets des liens scellés en base** : l'empreinte du secret d'une invitation et la graine des liens passent sous la clé des secrets ; une copie de la base ne suffit plus à accepter une invitation.
- **Fuzzing des liens entre serveurs** : catalogue d'un serveur lié lu jusqu'en base, code d'invitation, signatures, paquets du rendez-vous, succession de clé ; aucune entrée qui casse.
- **Un code collé ne dit plus si une adresse de la maison répond** : une réponse qui ne vient pas du serveur invitant vaut une adresse injoignable, et l'acceptation tente le point de rendez-vous.
- **Réponses en flux signées entre serveurs liés** (fichiers, HLS, copies, images) : une adresse qui a changé de main ne peut plus répondre à la place du serveur lié.
- **Liens d'avant la v2 : graine convenue** à la première synchronisation (X25519 sur une requête signée) ; leurs jetons de rendez-vous ne se calculent plus depuis les en-têtes en clair.
- **Rotation de la clé d'installation** (`protoflix key rotate`, ADR 0066) : l'ancienne clé signe la nouvelle ; les serveurs liés et le relais des notifications la suivent, et `/server/info` donne la chaîne (`key_history`) pour la TV et le téléphone (leur part est à venir).
- **Rendez-vous plus stable** : un chemin percé en IPv6 n'est plus remplacé toutes les 25 s par un chemin IPv4, et une seconde invitation entre deux serveurs déjà reliés passe par le chemin déjà ouvert (essai chez un autre foyer, 2026-12-10).

### Amélioré — 2026-12-10 (lecture)

- **Ce que les appareils ne montrent pas** : un appareil qui reçoit une image et n'en montre rien (le son seul sous le rideau) le dit au serveur, qui ne la lui envoie plus. Il passe par une autre carte, un autre format ou une conversion. Cas d'origine : la TV de référence et le HEVC de la carte AMD. L'attente avant de le dire passe de 12 s à 4 s une fois le film en main. Visible et effaçable dans la page du serveur (ADR 0065, migration 00068).
### Amélioré — 2026-12-10 (Mega-Debrid)

- **Seuls les liens que Mega-Debrid sert passent par lui** : un lien est débridé seulement si son hébergeur figure dans la liste de Mega-Debrid et y est disponible ; sinon, c'est un téléchargement normal. Avant, la liste fixe du serveur envoyait aussi au débrideur des hébergeurs qu'il ne prend pas (Uptobox, Nitroflare) ou qui étaient en panne chez lui. La liste et les états sont relus toutes les heures.
- **La page Téléchargements montre les hébergeurs indisponibles** chez Mega-Debrid en ce moment, en haut de la page, et le formulaire prévient quand le lien collé en vise un (`GET /downloads/hosters`).
- **Le module Mega-Debrid n'est plus expérimental** (1.2.0). Il marche avec les serveurs 1.1.1, qui ne lisent simplement pas l'état des hébergeurs.

### Ajouté — 2026-12-10 (lecture synchronisée, ADR 0064)

- **Regarder ensemble, chacun sur son appareil** (module `playback.together`, éteint par défaut) : depuis Infos dans le lecteur web, « Ouvrir un salon » donne un code et un lien `/ensemble/CODE` ; les proches le rejoignent depuis leur compte. Pause, saut, reprise et épisode suivant valent pour tous ; le salon attend celui qui charge et repart 0,8 s après. Chaque lecteur se cale sur l'horloge du serveur : écart mesuré autour de 30 ms en local. Rien n'est gardé : les salons vivent en mémoire, 16 appareils au plus. Aussi sur la TV et le téléphone : panneau « Ensemble » dans le lecteur, code à entrer dans Réglages › Lecture (TV) ou Compte (téléphone).

### Amélioré — 2026-12-10 (catalogue)

- **Recherche dans Films et Séries** : le serveur cherche lui-même (`GET /items?q=`, aussi sur `/items/facets`), avec les mêmes règles que la recherche générale et en gardant les filtres, le tri et les pages. Le site ne lit plus tout le catalogue par pages de 200 pour trouver un titre.
- **Recherche plus riche** : un fragment du nom trouve une personne (« ohans » trouve Johansson) ; la recherche montre aussi les sagas et les genres trouvés par leur nom, avec le nombre de films et de séries de chaque genre (migration 00062).
- **Sagas : les films absents** : sur la page d'une saga, un film qu'on n'a pas se garde dans « Mes envies » (sous Ma liste, privées au compte, `GET/PUT/DELETE /me/wishes`) ; un film arrivé depuis y mène à sa page. Pour qui peut télécharger, un bouton lance la recherche de téléchargement sur son titre et son année (migration 00063).
- **Choix du dossier : les disques** : à l'ajout d'une bibliothèque, l'explorateur part des disques et partages montés, avec leur nom et leur taille (« Films HD · 1,2 To libres sur 4 To ») ; sous Linux, lus dans `/proc/self/mountinfo`, et /mnt ou /media ne sont plus proposés quand un disque y est monté ; sous Windows, les lecteurs avec leur nom.
- **Films en double : la copie de la carte** : un film qu'on a dans deux bibliothèques se montre par sa meilleure image, et à définition égale Dolby Vision passe désormais avant HDR10 (aussi dans l'ordre des versions d'un titre). Un administrateur peut choisir à la main la copie que montrent les listes, depuis la page du film (« Afficher celle-ci »), puis revenir au choix automatique (`PUT/DELETE /admin/items/{id}/card`, migration 00064).

## [1.1.1] — 2026-12-10

Une version corrective : paquets `.deb` et `.tar.gz` (amd64, arm64) et image Docker sur `updates.protoflix.club`, signés, construits depuis le commit 100ff8c7 avec Go 1.27, avec les applications Android TV 0.2.18 et téléphone 0.3.15.

### Amélioré — 2026-12-10 (conversions)

- **Banc rapide des modes d'énergie** : le serveur mesure lui-même ce que tient chaque carte et le processeur, une fois puis à chaque changement de matériel, de pilote ou de FFmpeg ; les places d'une carte sont bornées à ce qu'elle a tenu. Bouton « Remesurer » dans l'administration ; une lecture qui commence l'interrompt. Sur un Pixel 6 (Tensor) : 1 min 42 s, 3 spectateurs 4K et 3 en 1080p sur la puce.
- **Places rendues** : aucune n'est comptée en trop sur un moteur vidéo partagé, conversions hybrides comprises.

### Corrigé — 2026-12-10

- **Vieux fichiers AVI XviD** : le son n'est plus décalé de l'image sur la TV et le téléphone (remux avec les images remises à l'heure).
- **Qualité automatique** : la lecture ne se relance plus en boucle pour monter une qualité qu'elle ne peut pas tenir.
- **Une conversion ne s'arrête plus au démarrage** à cause de sa limite de taille.
- **TV 0.2.18 et téléphone 0.3.15** : l'épisode suivant vient à chaque fin, même convertie, et un fichier illisible n'en fait plus sauter un ; « Continuer à regarder » de l'accueil Android suit les épisodes enchaînés.

### Ajouté — 2026-12-10

- **Mise à jour des applications entre deux versions du serveur** (ADR 0063) : une nouvelle application TV ou téléphone signée peut arriver par le canal des mises à jour sans attendre le serveur suivant. Installées par le Play Store, les applications laissent le store les mettre à jour.

## [1.1.0] — 2026-12-06

La deuxième version distribuée : paquets `.deb` et `.tar.gz` (amd64, arm64) et image Docker sur `updates.protoflix.club`, signés, construits depuis le commit 5ecbd73d avec Go 1.27.4, avec les applications Android TV 0.2.16 et téléphone 0.3.14. Elle reprend tout ce qui suit, jusqu'à la 1.0.0.

### Sécurité — 2026-12-06 (dépendances, connexions et comptes)

- **Go 1.27.4 et gorilla/websocket corrigé** : plus aucune faille connue dans les dépendances (govulncheck).
- **Connexions plafonnées**, file de vérification des mots de passe bornée, manifeste des mises à jour signé avec une date d'expiration.
- **Clé des secrets perdue refusée**, en-têtes d'adresse refusés aux modules, logos des chaînes TV filtrés, historique purgé chaque jour.
- **Identité du serveur à épingler par les applications** ; la preuve de la TV vaut pour le réseau où elle a été faite.
- **Mots de passe de huit caractères au moins** ; double authentification dans la gestion des comptes.

### Amélioré — 2026-12-06 (conversions : places de la carte, plusieurs cartes, modes d'énergie)

Les chiffres et leurs conditions sont dans `engine/ffmpeg/README.md`.

- **Une conversion faite par la carte rend sa place quand elle a de l'avance**, et la plus légère la prête à qui attend : 12 spectateurs sur les 8 places d'une RTX 3050 de 4 Go, sans attente (portable sous Ubuntu, films 4K de 36 à 39 min, 20 min de lecture chacun). **Pas sur les puces Intel dont la place est un temps du moteur vidéo, comme le N100** : une conversion y garde sa place jusqu'au bout, comme avec la 1.0.0. Sur un N100, prêter la place faisait attendre les spectateurs (670 à 1 150 s en tout pour 12 arrivées) ; sans prêt, 6 sont servis sur 12, sans aucune attente, les suivants refusés à l'arrivée, comme avec la 1.0.0.
- **Plusieurs cartes à la fois** (une carte dédiée et la carte intégrée), chacune selon sa vitesse ; une conversion en avance peut reprendre sur l'autre carte si elle y donne la même image.
- **Décodage sur le processeur pour une partie des films quand la carte est pleine** (hybride), en option.
- **Modes d'énergie dans l'administration** : économie, modéré (les réglages d'avant, par défaut), maximal, ou personnalisé.
- **Raccords entre les parties d'une conversion sans saut d'image ni de son** ; une partie qui ne démarre pas est réessayée au lieu d'arrêter la lecture.
- **Cartes Nvidia** : décodage AV1, VP9 et MPEG-2 ; moins de mémoire de carte par conversion 4K, un spectateur de plus sur une carte de 4 Go.

### Amélioré — 2026-12-06 (notre FFmpeg)

- **Filtre de tons plus rapide sur les processeurs sans AVX2 et sur ARM**, même image au bit près. Sur Zetta (Samsung 300E, i5-2450M), la commande entière du serveur fait 30 s d'Interstellar 4K HDR10 en 32,61 s au lieu de 34,84 s (−6,4 %). Sur un Pixel 6, le filtre seul va 13 % plus vite, et la réduction 4K vers 1080p 23 %.
- **Sortie SDR 10 bits pour le HEVC Main 10**, courbe BT.2390 en option.
- **Les tons sur les cartes placent bien la chrominance** (`chroma=1`) : un changement d'image voulu. Sur un N100, les 30 premières secondes de deux films 4K HDR10 arrivent 4 à 5 % plus tard : 4,16 à 4,18 s au lieu de 3,99 à 4,01 s, et 5,35 à 5,40 s au lieu de 5,08 à 5,12 s. Le Dolby Vision et le SDR ne bougent pas, ni le nombre de spectateurs.

### Amélioré — 2026-12-06 (applications TV 0.2.16 et téléphone 0.3.14)

- **TV 0.2.16** : son DTS-HD lu par FFmpeg, reprise immédiate après un renouvellement refusé.
- **Téléphone 0.3.14** : confirmation de mise à jour depuis l'écran de l'application, reprise au même endroit.

### Corrigé — 2026-12-06

- **Noms de remplacement dans la langue de chacun** : une saison ou un épisode que ni le fichier ni le fournisseur ne nomment, un contenu de la bibliothèque à soi d'un compte dans les vues d'administration et l'artiste des compilations ne s'affichent plus en français dans une application réglée en anglais. Le serveur garde ses noms (« Saison 2 », « Épisode 3 », « Contenu privé », « Artistes variés ») et dit ce qu'ils sont (`untitled`, `private`, `various`) ; le web, la TV et le téléphone les disent dans leur langue. Les anciennes applications affichent ce qu'elles affichaient.
- **Historique des lectures (administration)** : l'épisode lu s'affiche de nouveau sous la série ; la page lisait des champs que le serveur n'envoie pas.

### Ajouté — 2026-12-03

- **Images posées à côté des fichiers** : affiches, fonds, logos, affiches de saison et vignettes d'épisode sont repris des dossiers, aux noms de Kodi, Jellyfin et Plex (`poster.jpg`, `fanart.jpg`, `<film>-poster.jpg`, `season01-poster.jpg`, `<épisode>-thumb.jpg`…), sans TMDB. Ils passent avant les images du fournisseur, sauf choix d'un administrateur, et suivent les fichiers à chaque scan. Détail dans `docs/media/naming.md` §5 bis.

## [1.0.0] — 2026-11-30

La première version distribuée : paquets `.deb` et `.tar.gz` (amd64, arm64) et image Docker sur `updates.protoflix.club`, signés, avec les applications Android TV 0.2.15 et téléphone 0.3.10. Elle reprend tout ce qui suit.

### Amélioré — 2026-11-30 (transcodeur : vitesse, processeur, mémoire, formats lus)

Tous les chiffres et leurs conditions sont dans `engine/ffmpeg/README.md`. L'image et le son ne changent pas, sauf mention : sorties identiques au bit près.

- **Le son AAC coûte beaucoup moins pendant la lecture** : au rythme de la lecture, 35 % de processeur en moins sur un Pixel 6, 44 à 48 % sur PC. Les fils d'aide de l'encodeur ne servent plus que quand des trames attendent. Le calcul du coût des bandes et un filtre du modèle psychoacoustique passent en instructions vectorielles. Même son à l'octet.
- **Décodage HEVC 10 bits plus rapide** : 40 à 47 % de moins sur ARM (Pixel 6, compensation de mouvement en NEON), 13 à 19 % sur un N100 ou un vieil i5, 4 à 10 % sur un Ryzen.
- **Sur les machines à 4 fils de décodage ou plus, un film HEVC se décode par rangées** quand il le permet (WPP, lu à l'analyse) : conversion 6 à 7 % plus rapide, 11 à 12 % de processeur en moins, premier segment 13 à 17 % plus tôt. Les petites machines gardent l'ancien mode, plus rapide pour elles. La mise à jour réanalyse une fois les bibliothèques, en tâche de fond (migration 00059).
- **Les pires images de x264 sont meilleures** : il regarde 20 images en avance (`rc-lookahead`), ce qui supprime les creux de qualité des scènes chargées.
- **Cartes Intel (N100 et voisines)** : une conversion n'ouvre plus qu'un appareil Vulkan, plus de session QSV inutile, et ne charge que les pilotes Vulkan d'Intel. 62 à 64 Mo de moins par conversion, premier segment 13 à 57 ms plus tôt, même flux encodé.
- **Processeurs sans AVX2** : nos tons HDR → SDR ont un chemin SSE4.1, 21 % plus rapide et plus précis. La réduction 4K → 1080p se fait sans zimg, 15 à 34 % moins coûteuse, avec une image très légèrement meilleure.
- **Sur un Pixel, le son seul passe sur les gros cœurs** quand rien d'autre ne tourne, et un petit lanceur (`protoflix-engine`) démarre chaque conversion 250 à 300 ms plus vite.
- **Plus de formats lus** : TAK, Shorten, JPEG-LS et Targa reviennent ; s'ajoutent DSD en `.dff`/`.wsd`, Sony ATRAC et MiniDisc, DTS et AC-3 dans du WAV, enregistrements TV (WTV, DVR-MS, TiVo, MythTV), RealMedia et RealVideo 6, Bink, Smacker, vieux codecs QuickTime et AVI, captures (Fraps, Lagarith, MagicYUV, TechSmith), CineForm, Dirac et quelques sous-titres. Les bibliothèques indexent ces extensions, et `.rm`, `.rmvb`, `.vob`, `.asf`, `.divx`, `.ac3` ou `.dts` aussi. Les vieux décodeurs sont fuzzés (93 cibles, 4 défauts corrigés) et tournent confinés.
- **Télévision en direct** : le serveur lit lui-même les flux HTTP et HLS (AES-128 compris) et les passe à FFmpeg par un tube ; FFmpeg tourne sans réseau.
- **FFmpeg construit durci** (protection de pile, FORTIFY, CET/BTI, RELRO complet), pour un coût mesuré dans le bruit, et surveillé chaque jour pour ses correctifs de sécurité.

### Ajouté — 2026-11-29 (mot de passe oublié, ADR 0056)

- **Un mot de passe oublié n'est plus une impasse.** « Mot de passe oublié ? » sur la page de connexion envoie les membres vers leur administrateur et l'administrateur vers la commande du serveur, puis demande le code reçu.
- Administration › Utilisateurs : sur un compte, « Créer un code » donne un code à usage unique, valable 24 h, et un message à copier avec son lien.
- `protoflix account reset-password <email>`, sur la machine du serveur (sudo, ou `docker compose exec server`), sans l'arrêter : un code valable 30 min pour l'administrateur qui a oublié le sien.
- Le nouveau mot de passe ferme toutes les sessions du compte et efface ses codes rapides. Les codes inconnus comptent contre l'adresse, comme un mauvais mot de passe.
- L'erreur d'un mauvais code d'installation dit où le trouver : le fichier `setup-code` du dossier de données, plus seulement les journaux.

### Ajouté — 2026-11-28 (rendez-vous par protoflix.club et perçage de NAT, ADR 0052)

- **Deux serveurs liés qu'aucun ne peut joindre se relient quand même** : pas de port ouvert sur les box, ou deux serveurs sous Docker. Chacun annonce à `meet.protoflix.club` (UDP 7845) des jetons de rendez-vous qui ne disent ni qui il est ni à qui il est lié. Les deux apprennent l'adresse l'un de l'autre, ouvrent leurs box par quelques sondes, puis se connectent directement en QUIC, chiffré et épinglé par leurs clés. Les films ne passent jamais par protoflix.club. Une invitation peut aussi s'accepter ainsi.
- Fonction « Rendez-vous protoflix.club », éteinte par défaut, sur la page des liens (administrateurs). La page dit quand un lien passe par là, et ce qu'il faut faire quand les box ne laissent pas passer (`punch_failed`) ou quand la fonction est éteinte (`meet_off`).
- `cmd/pfmeet` : le petit service du point de rendez-vous, en mémoire, sans rien écrire. QUIC vient de `golang.org/x/net`, déjà une dépendance : aucune nouvelle.

### Corrigé — 2026-11-28 (liens entre serveurs, essai réel Pixel 6 et Docker, ADR 0050)

- **Un titre copié reprend où on en était** : commencé en le lisant depuis le serveur lié, puis copié, il reprend au même endroit sur ce serveur, épisode par épisode pour une série.
- Une copie d'épisode ou de saison se nomme (« Tulsa King · S03E01 »), et une bibliothèque reçue montre le meilleur niveau de ses titres.
- Un film sans identifiants (serveur sans TMDB) se reconnaît comme le même film qu'un autre qui en a, de même titre et année.
- Le bouton d'une série dit son vrai premier épisode, pas toujours « S1 Ép. 1 ».
- Essai réel entre le Pixel 6 et un serveur sous Docker sur Ubuntu : lien, partage dans les deux sens, lecture directe et convertie, copie, lien défait, tout marche. Résultats dans l'ADR 0050.
- Sous Docker, un serveur ne s'appelle plus du nom de son conteneur (« ProtoFlix (8d553ef5db71) ») auprès des autres serveurs, sur le réseau et en télévision en direct. Un `hostname:` de compose reste pris.
- Un serveur ne garde plus l'adresse 127.0.0.1 qu'un serveur sous Docker lui donne pour lui-même.
- Un serveur que l'autre ne joint que par sa connexion inverse apprend que le lien a été défait. Il ne redemande plus cette connexion sans fin.
- Les refus entre serveurs liés sont dans les journaux des deux côtés.
- Une invitation qui ne donne que l'adresse de sa machine fait conseiller d'inverser. Sous Docker, l'écran d'invitation dit d'ajouter l'adresse de la machine (réseau local ou VPN).
- Le Dockerfile construit de nouveau FFmpeg : il lui manquait meson, et il prend maintenant les mêmes paquets que les paquets `.deb`. Le guide dit qu'il faut `docker-buildx` sous Debian et Ubuntu.

### Ajouté — 2026-11-28 (publication des mises à jour, ADR 0027)

- **Une vraie source de mises à jour** : `https://updates.protoflix.club`, des fichiers statiques sur le serveur OVH du projet. Le manifeste signé de la dernière version, ses paquets `.deb` et `.tar.gz` (amd64, arm64) et les sources de FFmpeg y seront publiés par `deploy/package/publish.sh <version>` (`docs/operations/publishing.md`). Aucune version n'y est encore publiée.
- **L'image Docker servie au même endroit**, sans démon de registre : `protoflix-release image` écrit l'image en fichiers, et Caddy les sert comme un registre en lecture (`updates.protoflix.club/protoflix:latest`). Essayé : tirage par étiquette et par empreinte, amd64 et arm64, à travers la configuration Caddy du guide.
- **Une clé de versions certifiée par la clé racine** du projet, la même que celle des modules : la racine signe la liste des clés de versions (`keys.json`). La clé de versions se remplace sans nouvelle compilation, et une clé volée se révoque, même si un binaire la porte. Le service root et l'agent revérifient la liste, et refusent une liste plus ancienne que la dernière vue.
- **Sous Docker, l'image entière se met à jour** : donné le socket Docker (la ligne est dans `compose.yaml`), l'agent fait tirer l'image de la version par l'empreinte que la version signe, refait le conteneur du serveur dessus avec tout ce qu'il avait, puis le sien. Le système de l'image, ses pilotes VA et l'agent changent donc aussi. Si le serveur ne répond pas dans la nouvelle version, l'ancien conteneur revient avec la base d'avant. Sans le socket, l'agent installe toujours dans le volume, comme avant. Essayé dans Docker, plafonné, avec une source et un registre d'essai : de 1.0.0 à 1.1.0 en 10 s après le clic, serveur et agent sur la nouvelle image ; la version tient après un redémarrage et un `docker compose up -d` ; une 1.2.0 qui ne démarre pas revient à 1.1.0 en quelques secondes, base gardée. Essayé aussi sur un vrai Linux (Ubuntu 26.04, Docker 29.1) : même résultat, après une correction. Ce Docker ne prend l'API qu'à partir de la 1.44, et l'agent choisit maintenant la version avec lui.
- Sous Docker sans le socket, une version qui n'existe qu'en image le dit (`update_needs_socket`), et l'écran d'administration explique quoi faire, au lieu de « rien pour cette machine ». L'agent écrit dans son journal pourquoi il ne peut pas se servir d'un socket qu'on lui a donné.
- `compose.yaml` tire maintenant l'image publiée ; `compose.build.yaml` la construit depuis le dépôt. Le Dockerfile construit l'interface et le serveur sur la plateforme de la machine (le serveur en croisé), et une version prend le FFmpeg des paquets : une image arm64 se construit sans compiler FFmpeg sous émulation.

### Ajouté — 2026-11-28 (YouTube Music dans la page Musique, ADR 0051)

- **Un onglet « YouTube Music » dans la Musique**, pour les administrateurs quand le module tourne : une recherche (titres, albums, artistes, playlists) et un accueil tiré de ce que le compte YouTube écoute — son historique d’abord, puis ses titres aimés — et des albums écoutés sur le serveur : « Pour vous » (les radios de vos artistes), « Écoutés récemment sur YouTube », « Nouveautés de vos artistes », « Artistes à découvrir », « Le meilleur de … », vos playlists et vos titres aimés.
- **Pages d’album, d’artiste et de playlist** de YouTube Music, playlists privées du compte comprises.
- **Lire un titre le télécharge, puis le lit dès qu’il est là** (6 s avec Premium sur le Pixel) ; afficher ne télécharge rien. « Ajouter à ma musique » et « Tout ajouter » téléchargent sans lire.
- **Les titres s’enchaînent** : lancé depuis une rangée ou une playlist, un titre est suivi des suivants, chacun préparé pendant que le précédent joue. Seul le titre qu’on lance entre dans la bibliothèque : les suivants sont de passage, gardés à part et effacés un mois après leur dernière écoute ; « Ajouter à ma musique » en garde un.
- **Jamais deux fois le même titre** : un titre déjà dans la bibliothèque (la même vidéo, ou le même artiste, album, numéro et titre) n’est pas rangé une seconde fois ; le téléchargement mène à celui qui y est.
- Une vidéo YouTube, qui n’a pas d’album, arrive avec son image en pochette, recadrée au carré.
- « Venus de YouTube » dans « Ma musique » : les albums arrivés par le module. Les téléchargements du module portent `origin: "youtube"`.
- **Des noms propres pour les vidéos** : « Ren X Chinchilla - Chalk Outlines (Official Lyrics Video) » arrive en « Chalk Outlines (feat. Chinchilla) » de Ren. Un live, un remix ou une reprise gardent leur mention.
- **Un live n’est plus pris pour un doublon** : le même artiste et le même titre ne comptent comme le même morceau qu’à moins de 5 s d’écart de durée. Les premiers titres venus de YouTube, qui ne portaient leur vidéo que dans leur commentaire, sont reconnus par elle.
- **YouTube Music pour les comptes qui peuvent télécharger**, pas seulement les administrateurs (jamais un compte enfant). Ils y sont invités : recherche, pages publiques, lecture et ajout, et des suggestions tirées de ce qu’ils écoutent ici, sans rien voir du compte YouTube du module.
- **Plus de vidéos qui ne sont pas de la musique** : l’historique, les titres aimés et les playlists du compte YouTube contiennent toutes ses vidéos (jeux, vlogs…). Le module (1.0.1) ne garde que ce que YouTube Music reconnaît comme de la musique : un titre ne s’enchaîne plus sur une vidéo de jeu.
- **Des suggestions plus variées et plus justes** (module 1.0.2) : un titre ne paraît plus qu’une fois sur l’accueil YouTube, même sous une autre vidéo (un single et le titre de son album) ; « Pour vous » part de six artistes plutôt que quatre, d’un de leurs titres tiré au hasard à chaque fois, ne propose plus vos propres titres ni ceux déjà dans la bibliothèque, et pas plus d’un titre par artiste que vous écoutez déjà (deux pour les autres) ; « Le meilleur de » change d’artiste d’une fois à l’autre ; les playlists du compte qui ne contiennent pas de musique (vidéos de jeu…) ne sont plus montrées.
- **Chacun son compte YouTube** (module 1.0.9, ADR 0059) : dans la musique, « Lier mon compte YouTube » relie votre propre compte, par un code, pour des suggestions tirées de votre historique, de vos titres aimés et de vos playlists, que vous seul voyez. Le son passe toujours par le compte du serveur (Premium), et rien n’est écrit sur le vôtre. Le compte du serveur ne donne plus ses goûts qu’à l’administrateur qui l’a connecté, et plus à tous ; un téléchargement de « Titres aimés » prend ceux de qui le lance.
- **Lier son compte YouTube depuis le téléphone** (appli 0.3.9) : dans Musique → YouTube Music, comme sur le site ; « Ouvrir la page de Google » ouvre google.com/device dans le navigateur du téléphone, le code reste affiché dans l’appli.
- **Et depuis la TV** (0.2.15) : « Lier mon compte YouTube » en tête de YouTube Music affiche le code en grand et un code QR vers google.com/device, à scanner avec son téléphone ; la TV se met à jour seule une fois le code saisi.
- **YouTube Music plus sûr** (module 1.0.8, audit V1 zone 4) : le module refuse lui-même cette machine et le réseau local, et ne suit que les adresses https de YouTube et de Google ; la connexion au compte YouTube est scellée par le serveur, illisible d’un autre module ; chaque compte a son propre accueil (un invité ne voit plus celui d’un autre) ; le déchiffrage du lecteur YouTube s’arrête après 60 s ou 384 Mio ; les adresses du son n’apparaissent plus dans les erreurs. Le serveur n’accepte du module que des images et des liens de YouTube, et ne prépare pas plus de 4 titres de passage à la fois.
- **L’accueil YouTube Music arrive tout de suite** (module 1.0.7) : il était redessiné dès qu’on avait écouté un album ici ou gardé un titre, soit 14 s d’attente sur le Pixel. Le dernier accueil est servi aussitôt, et le suivant se dessine derrière quand il a plus de 30 min ou que vos artistes ont changé ; le module en dessine un dès son démarrage. « Actualiser » le redessine sur le champ.
- **Le compte YouTube n’est plus dans la barre de gauche** : son réglage (connexion par code) est sur la page du module, dans l’administration. Un module peut y mettre ses réglages (emplacement `settings`), jamais dans le menu.
- **Un module peut dessiner ses icônes** (ADR 0058) : un tracé simple, vérifié par le serveur, que le site dessine comme ses propres icônes ; les applis qui ne le savent pas encore gardent l’icône de la liste. YouTube Music (module 1.0.6) prend un disque, et ne se confond plus avec Musique dans la barre.
- **Les playlists du compte gardent leur nom** en s’ouvrant (module 1.0.5) : la page YouTube ne le donnait pas toujours.
- **La radio YouTube d’un titre** pour le futur lecteur de musique (module 1.0.4, ADR 0057) : ce que YouTube Music joue après un titre, rien que de la musique, à partir de sa vidéo ou, pour un titre venu d’ailleurs, de son artiste et de son titre (cherchés sur YouTube Music, à 5 s près). Le module dit aussi quelles playlists le compte a créées : elles se liront seules, les autres seront suivies de la radio.
- **Des noms propres aussi dans « Écoutés récemment »**, les titres aimés et les playlists du compte (module 1.0.3) : « The Big Push - Wade in the water » y devient « Wade in the water », comme dans la bibliothèque.
- **Un titre écouté trois fois rejoint la bibliothèque tout seul** : un titre de passage écouté une troisième fois dans le mois est téléchargé dans la musique pour celui qui l’écoute, comme avec « Ajouter à ma musique ». Les autres restent de passage.
- **Un titre YouTube de passage apparaît dans les lectures en cours** de l’administration : qui l’écoute, sur quel appareil, avec son image et son artiste. Il disparaît à sa fin, au titre suivant ou quand l’appareil lance autre chose ; on peut l’y arrêter.
- **Un téléchargement dont le fichier a été supprimé depuis est grisé** dans Téléchargements (« Fichier supprimé ») et n’ouvre plus rien ; l’API le dit par `work.gone`.

### Ajouté — 2026-11-28 (liens entre serveurs, ADR 0050)

- **Deux ProtoFlix peuvent se lier** : depuis « Liens entre serveurs » (menu du compte), on crée un code d'invitation que l'on donne à quelqu'un d'un autre serveur ; il le colle chez lui, et les deux serveurs se reconnaissent par leur clé. Le code sert une fois, pendant 7 jours. Aucun lien n'existe sans cela, et un serveur peut en avoir autant qu'il veut.
- **On choisit ce qu'on partage**, par bibliothèque ou par film ou série, à trois niveaux : voir les fiches, les lire, les copier. Rien n'est partagé à la création du lien. Les administrateurs font des liens ; ils peuvent y autoriser d'autres comptes.
- **Ce qu'un autre serveur partage arrive dans le catalogue** de celui qui le reçoit : recherche, accueil, fiches et « Reprendre », pour le compte qui a accepté le lien. La lecture passe par son serveur ; c'est le serveur qui détient le film qui le convertit au besoin, dans les limites qu'il fixe (lectures simultanées, conversion permise ou non).
- **« Copier sur mon serveur »** sur la fiche d'un titre reçu, quand le serveur qui le détient l'a permis : les fichiers arrivent dans une bibliothèque choisie, vérifiés, rangés en `Titre (Année)/`. Sinon la copie est refusée par ce serveur-là.
- Défaire un lien, d'un côté ou de l'autre, retire tout de suite ce qu'il apportait ; le suspendre le met en pause. Aucune clé ni aucun secret ne passe dans une adresse ni dans un journal : chaque requête entre serveurs est signée.
- **Plus simple à utiliser** : l'invitation est un message court à envoyer tel quel, et l'autre colle le message entier. Avant de créer le code, la page dit si votre serveur est joignable depuis Internet, et comment faire sinon.
- **On voit d'où vient un titre** : une pastille au nom de la personne sur l'affiche, une rangée « Partagé par … » par lien sur l'accueil, et un choix « Ce serveur / Partagé par … » sur Films et Séries.
- **« Partager avec un serveur lié »** sur la fiche d'un film ou d'une série ; on choisit aussi quels comptes de la maison voient un lien, et quels comptes peuvent en créer.
- Les copies apparaissent dans **Téléchargements**, avec leur avancement, et une notification dit quand elles sont arrivées.
- Moins de trafic : un serveur relit ce qu'on lui partage sans rien recevoir quand rien n'a changé, et la vidéo convertie passe sans attendre d'être écrite sur le disque.
- **Sans port ouvert sur sa box** : un serveur qu'on ne peut pas joindre de l'extérieur partage quand même, dès que l'autre est joignable. Il garde lui-même des connexions ouvertes vers l'autre serveur, qui passe par elles. Il suffit que ce soit lui qui accepte l'invitation, ce que la page conseille.
- Liens entre serveurs : **copier depuis le téléphone** un titre partagé dont la copie est permise (« Copier sur mon serveur », puis la bibliothèque) ; sur la TV, la page d'un film en double propose d'aller à ses autres exemplaires (« Aussi partagé par … »).
- Liens entre serveurs : copier **une saison ou un seul épisode** d'une série partagée, plus seulement la série entière.
- Liens entre serveurs : une adresse ne peut plus inonder les routes entre serveurs (200 requêtes par seconde avant toute vérification) ; la connexion inversée ne dépasse plus 16 connexions par lien ; un lien défait par l'autre revient si l'autre serveur le reconnaît de nouveau (après une sauvegarde restaurée), tout seul en une heure au plus ou tout de suite par « Réessayer ».
- **Guide « Lier deux serveurs »** (`docs/operations/federation.md`, aussi sur le site) : inviter et accepter, qui doit accepter quand une box n'a pas de port ouvert, VPN et Docker, partager, recevoir, et que faire pour chaque message d'erreur.
- **Sécurité des liens** (suite de la relecture) : retirer un partage, suspendre ou défaire un lien coupe aussi un fichier en cours d'envoi ; les copies comptent dans les lectures simultanées ; un serveur lié ne peut plus envoyer un catalogue démesuré ni lancer une copie plus grosse que la place libre ; ce qu'un lien apporte n'est plus vu quand son propriétaire perd le droit de lier ; copier un titre reçu respecte la limite d'âge du compte ; la connexion inversée est signée.
- **Sécurité des liens** (relecture) : un serveur inconnu ne peut plus bloquer les liens d'un autre en remplissant son cache de nonces ; une erreur non signée par le serveur lié (une adresse reprise par un autre appareil, un tiers sur le chemin) ne défait plus le lien ; une horloge décalée le dit (`clock_skew`) ; aucune redirection n'est suivie, et une adresse de lien ne peut pas viser cette machine ni le link-local (`PROTOFLIX_FEDERATION_LOOPBACK=true` pour deux serveurs côte à côte).
- **Grandes bibliothèques** : le catalogue partagé part en pages d'environ 500 titres, chacune écrite à part, et une relecture n'écrit que ce qui a changé. Pour 10 000 films et 3 000 épisodes : relecture en 0,7 s au lieu de 77 s, et la base n'est plus tenue que 3 s d'affilée au plus, au lieu de 18. Les doublons se cherchent en arrière-plan, plus dans l'affichage des listes. Migration 00051.
- **Garder sur son téléphone un titre reçu**, quand le serveur qui le partage en permet la copie : il est gardé tel quel, relayé par votre serveur. Seulement lisible : refusé, avec la raison (`federation_copy_denied`).
- **Le plafond de débit d'un lien choisit la qualité** : un film plus lourd que la part du plafond est converti par le serveur qui le partage, au lieu de saccader. Avant, il partait tel quel et se bloquait sur le plafond.
- **Un film en double ne se montre qu'une fois** : si vous l'avez déjà, ou si deux serveurs liés le partagent, les listes, l'accueil et la recherche le montrent une seule fois. C'est le vôtre d'abord, sinon celui du lien qui permet le plus (copier, puis lire, puis voir). Sa page dit où d'autre il se trouve (« Aussi partagé par Bruno »), et la liste d'un lien précis montre tout ce qu'il apporte. Deux titres sont le même film s'ils ont un identifiant TMDb ou IMDb en commun, ou, faute d'identifiants, le même titre et la même année.
- Une copie garde la date du fichier d'origine : elle entre dans la bibliothèque tout de suite, au lieu d'attendre deux minutes.
- Un titre reçu a ses images dans la barre de lecture, faites par le serveur qui le partage : chaque planche vient une fois, à la première demande, puis reste dans le cache.
- Corrigé : un film analysé après qu'un serveur lié avait lu les partages ne lui arrivait jamais, faute de changer l'empreinte du catalogue.
- Un titre reçu garde ses chapitres et ce qu'on peut sauter (générique, résumé) : le lecteur les propose comme pour un titre à soi. Il n'a plus de recherche de sous-titres : ses pistes sont choisies par le serveur qui le partage (`shared_by_link`).
- **État de chaque lien** : la page dit par où votre serveur a joint l'autre (son adresse, ou la connexion qu'il garde ouverte), s'il garde lui-même une connexion chez l'autre, et depuis quand l'autre ne répond plus.
- Un administrateur ne peut pas supprimer chez lui un film qu'un serveur lié partage : il le retire de là-bas (`shared_by_link`). Le téléphone ne le propose plus. La TV dit, sur la page d'un titre reçu, qui le partage.
- **Par VPN et sous Docker** : une invitation porte l'adresse VPN du serveur (Tailscale, WireGuard…), et la page dit qu'il est joignable par là. Sous Docker, où le VPN de l'hôte ne se voit pas, la page le dit et propose d'ajouter l'adresse à l'invitation. Une adresse injoignable ne retient plus la suivante que 5 s. Le guide de déploiement donne le réglage nginx de la connexion inversée.
- **Plafond de débit par lien** : ce que l'autre serveur peut tirer de votre connexion, lectures et copies ensemble (sans limite par défaut). Migration 00050.
- Sur la TV et le téléphone, une affiche reçue d'un serveur lié porte le nom de qui la partage, comme sur le web.
- Les copies demandées aux serveurs liés se suivent aussi dans la page des liens, et dans celle des téléchargements même quand ce module est éteint.

### Corrigé — 2026-11-28 (boutons des pages de modules, téléchargements sur un autre disque)

- **Les boutons des pages de modules ne faisaient rien dans le site** : il n'indiquait pas au serveur de quel client venait l'action, et le serveur la refusait. Les applications TV et téléphone le faisaient déjà.
- Ouvert en http sur le réseau local, par une adresse comme `http://192.168.1.10:8097`, le site plantait avant même d'envoyer l'action : le navigateur ne donne `crypto.randomUUID` qu'aux pages en https et à localhost.
- **Un téléchargement par module (BitTorrent, YouTube Music) échouait quand le dossier du module et les téléchargements sont sur deux disques** : le fichier est maintenant recopié. Une erreur du serveur en le reprenant est réessayée, au lieu d'être donnée comme « aucun fichier lisible ».

### Ajouté — 2026-11-27 (module YouTube Music, ADR 0049)

- **Un lien YouTube Music collé dans les téléchargements** (un titre, un album, une playlist), ou celui d'une vidéo ou d'une playlist YouTube, devient de la musique de la bibliothèque : chaque titre arrive en Opus, étiqueté (artiste, album, numéro, année) avec la pochette de son album, rangé `Artiste/Album/NN - Titre.opus`. Il faut le nouveau module `downloads.ytmusic`, du dépôt officiel, expérimental.
- **Sans compte**, à environ 128 kb/s, avec quelques secondes d'attente par titre ; **avec un compte YouTube Premium**, à 256 kb/s et sans attente. Le compte se connecte depuis la page « YouTube Music » des administrateurs, par un code à saisir sur google.com/device, sans mot de passe ni fichier à donner.
- Le module se présente à YouTube comme ses applications pour TV et pour le web, ce que les conditions de YouTube interdisent : YouTube peut le bloquer à tout moment.
- Côté serveur, le code qui reprend les fichiers du module BitTorrent sert aussi à celui-ci : mêmes contrôles des tailles et des chemins, rien n'est cru du module.

### Corrigé — 2026-11-20 (app TV 0.2.3 : un film que la TV ne sait pas lire, la musique sous un film)

- **Un film qu'une TV annonce savoir lire, mais ne lit pas,** est demandé converti au serveur, à la même place : sur une erreur du décodeur de l'image ou du son, et quand la TV a reçu plusieurs secondes de film sans en montrer une image au bout de 12 secondes. Vu chez un proche : une TV Xiaomi restait sans image sur des films 4K HEVC 10 bits HDR10. Ce qui a échoué est signalé au serveur (`error` dans le compte rendu de lecture), qui le gardera dans l'historique des lectures.
- **La musique cède la place** : elle prend maintenant la priorité audio d'Android, et se met en pause quand un film, YouTube ou un envoi vers la TV prend le son.
- La version 0.2.3 de l'app TV est publiée par le serveur : les TV la proposent à leur prochain démarrage.

### Ajouté — 2026-11-11 (app TV : un film en téléchargement, ADR 0048)

- Un film ou un épisode encore en téléchargement porte sur sa carte un anneau qui se remplit, avec le pourcentage téléchargé au centre et « En téléchargement » dessous : grilles, accueil, épisodes.
- Sa fiche montre le même anneau, et quand on peut le regarder sans attendre : « À regarder dès maintenant », « dans N min », ou en pause. On peut le lancer comme un film disponible.
- Le panneau « Qualité et lecture » explique une lecture d'un fichier en téléchargement, et une position ramenée à ce qui est arrivé (« Pas encore téléchargé : lecture à N min »).
- Le pourcentage avance tout seul : la fiche se met à jour toutes les 5 secondes et les cartes affichées toutes les 10, jusqu'à l'arrivée du film. Avant, il fallait quitter la page et y revenir.

### Corrigé et amélioré — 2026-11-11 (app TV : lecteur, sortie, musique)

- **Quitter l'application** : appuyer deux fois sur Retour la quitte de nouveau. Compose prenait la touche pour déplacer le focus, et l'application perdait de vue son activité derrière le contexte à la langue du compte.
- **Reprendre sans accéléré** : une reprise démarre sous le rideau, sur l'image clé qui précède, en pause, puis se lance. La TV ne fait plus défiler à toute vitesse les images jusqu'au point de reprise. Le rideau attend que la lecture démarre vraiment.
- **Recommencer depuis le début** : quand un film reprend en cours, une bulle le propose pendant 15 secondes (OK l'accepte), et un bouton le permet dans les commandes.
- **Les commandes du lecteur** : le nom du bouton qui a le focus s'affiche. L'heure actuelle et l'heure de fin sont en haut à droite. Haut, bas ou OK ouvrent les commandes sur Lecture/Pause ; un saut vers la gauche ou la droite les ouvre sur la ligne du temps.
- **Musique** : l'application ne s'arrête plus quelques secondes après le début d'un morceau (la télécommande lisait le lecteur depuis le mauvais fil). La page Musique s'ouvre avec le focus sur ce qui joue ou sur un album, plus sur le menu, et la carte qui a le focus n'est plus coupée.

### Ajouté — 2026-11-11 (regarder un film pendant son téléchargement)

- **Un film entre au catalogue dès le début de son téléchargement** (ADR 0048) : direct ou par un débrideur, dès ses 8 premiers Mo, reconnu par son nom (ou par le numéro TMDB donné), avec « En cours de téléchargement · 34 % · à regarder dès maintenant » (ou « dans 6 min ») sur sa fiche. On peut le regarder pendant qu'il arrive : le serveur le lit au fur et à mesure, et un saut au-delà de ce qui est arrivé repart du dernier point sûr.
- **À la fin, c'est le même film** : il passe à sa place dans la bibliothèque avec sa reprise de lecture, sans doublon. Un téléchargement échoué ou supprimé le retire.
- Seulement les formats qui se lisent en flux (MKV, WebM, MPEG-TS, MP4 « faststart ») ; les autres, les archives et les dépôts arrivent à la fin, comme avant. La TV et le mobile montrent encore ces films sans leur état d'arrivée.

### Ajouté — 2026-11-11 (HDR gardé vers les écrans HDR)

- **Un film HDR converti reste HDR sur un écran HDR.** Quand il faut convertir l'image, par exemple pour tenir le débit d'une connexion, une télé, un téléphone ou Safari qui affichent l'HDR10 et lisent le HEVC 10 bits reçoivent maintenant du HEVC Main 10 en HDR10, et plus une image ramenée en SDR. Couleurs, mastering et niveaux lumineux sont gardés. Pour l'instant sur un serveur avec une carte Intel ou AMD (VAAPI), qui fait toute la chaîne ; ailleurs, les tons sont mappés comme avant.
- **HEVC au lieu de H.264** quand le serveur a une carte Intel ou AMD qui le fait et que l'appareil le lit (télé Android, mobile, Safari). À débit égal, l'image est meilleure sur chaque scène mesurée, jusqu'à 1,6 point de VMAF en moyenne et 3,5 sur les pires images. Sur une connexion lente, l'image reste plus grande.
- **Sur une connexion limitée, une image bien plus nette** : le serveur garde le 1080p jusqu'à une limite de 3 Mb/s, puis le 720p jusqu'à 1,5 Mb/s, au lieu de passer au 480p dès 4 Mb/s et au 360p sous 2 Mb/s. Mesuré au VMAF sur 7 scènes : 6 points de mieux en moyenne à 3 Mb/s, 10 à 1,5 Mb/s.
- **Option « Voix renforcée »** dans la page Compte : quand le serveur ramène un son 5.1 ou 7.1 en stéréo, les dialogues passent 3 dB plus fort que le reste. Elle suit le compte d'un appareil à l'autre.
- **Les films Dolby Vision profil 5 se convertissent** : avant, ils ne se lisaient que sur un appareil Dolby Vision, et ailleurs ils étaient refusés plutôt que montrés verts et violets. Le filtre de tons de ProtoFlix les remet en forme comme libplacebo (le moteur de mpv), pour la même image. Sur un serveur qui convertit les tons sur le processeur ; pas sur le Pixel.
- **HDR converti en SDR : des images moins sombres et plus justes.** Le blanc suit le pic de chaque scène, mesuré à la volée, au lieu du pic annoncé pour tout le film. Les scènes ne sortent plus ternes, et l'image se rapproche nettement de celle de libplacebo (le moteur de mpv) : 37 dB de PSNR au lieu de 27. Sur un serveur qui convertit les tons sur le processeur ; pas sur le Pixel.
- **Films HLG convertis 3,8 fois plus vite**, pour la même image : le filtre de tons de ProtoFlix lit maintenant le HLG, qui passait par une chaîne de filtres lente.
- **Le filtre de tons de ProtoFlix** va plus vite que celui de Jellyfin sur Intel (16 à 34 %) et sur AMD (30 à 36 %), pour la même image.

### Ajouté — 2026-11-11 (archives : extraction pendant le téléchargement, et bien plus vite)

- **Une archive ZIP ou RAR est extraite pendant qu'elle se télécharge** (ADR 0035, §7) : chaque fichier sort dès que ses octets sont arrivés, et il est analysé aussitôt. Rien n'est rangé avant la fin : l'archive entière a le dernier mot, puis tout entre dans la bibliothèque d'un coup. Un ZIP écrit « en flux » est pris aussi quand il est compressé ; le 7z n'est pas lu.
- **Plus de copie à la fin** : un fichier d'archive est extrait dans un dossier caché `.protoflix` de sa bibliothèque, puis y entre par un simple lien. Sur un serveur où le dossier d'arrivée et la bibliothèque sont deux montages d'un même disque, chaque fichier était recopié en entier.
- **Le canal des modules transporte les octets en binaire** quand les deux côtés le savent : dix fois plus rapide que le base64 dans du JSON. Module Archives RAR 1.2.0.
- Le journal du serveur dit le temps de chaque fichier d'archive : extraction, analyse, rangement.

### Ajouté — 2026-11-10 (archives RAR)

- **Module « Archives RAR »** (`downloads.archives.more`, ADR 0035, §6), à installer depuis le dépôt, expérimental. Avec le module Archives, un téléchargement qui arrive en RAR (versions 1.5 à 5) est ouvert, et seuls ses fichiers vidéo et audio vont dans la bibliothèque, vérifiés comme ceux d'un ZIP ; un album en RAR se range `Artiste/Album` comme un ZIP (ADR 0036, §3 bis).
- **Le module n'écrit rien** : sans réseau, sans base ni clé, il lit l'archive par le serveur et lui rend les fichiers, que le serveur écrit lui-même sous les bornes du ZIP (taille, nombre de fichiers, bombes, place disque). Une seule dépendance, `rardecode`, dans le module seulement.
- Refusés : RAR chiffrés, RAR en plusieurs parties (`.part2.rar`, `.r00`). 7z n'est pas pris en charge (trop de dépendances pour un format rare).

### Ajouté — 2026-11-10 (lire sur la TV et la piloter depuis le téléphone)

- **« Lire sur la TV »** (ADR 0044) : depuis la fiche d'un film ou d'un épisode, ou depuis le lecteur du téléphone, on choisit une TV où ProtoFlix tourne et la lecture y démarre. Depuis la fiche, la TV reprend où son compte s'était arrêté ; depuis le lecteur, là où en était le téléphone, dont le lecteur se ferme. Essayé sur la TV de référence et le Pixel 9 Pro : Interstellar démarre sur la TV en quelques secondes, au bon endroit.
- **Le téléphone comme télécommande** : ce que lit la TV, en direct (titre, position, lecture ou pause) ; lecture et pause, ±10/30 s, la barre de progression, épisode suivant et précédent, pistes audio et sous-titres, volume de la TV, et en secours les flèches, OK, Retour et Accueil (dans ProtoFlix). Une barre en bas de l'application suit la TV pilotée. Sur la TV, un bandeau discret dit qui la pilote.
- **Tout passe par le serveur**, aussi hors de la maison : la TV s'annonce, les commandes lui arrivent par le flux d'événements, à elle seule (`/api/v1/remote/…`, migration 00044). Le compte connecté sur la TV la pilote sans rien demander ; un autre compte du serveur doit être accepté une fois sur la TV (« Accepter / Refuser »), et peut être retiré dans ses réglages.
- **La TV reste joignable ProtoFlix fermé** : un service démarre avec elle. Pour qu'un envoi ouvre ProtoFlix depuis l'écran d'accueil d'Android, la TV doit l'autoriser à « afficher par-dessus les autres applications » (Réglages > Compte de ProtoFlix) ; sans cela, le téléphone dit d'ouvrir ProtoFlix d'abord. Depuis l'économiseur de ProtoFlix, l'envoi l'ouvre sans autorisation. Pas de Google Cast.

### Ajouté — 2026-11-10 (économiseur d'écran de la TV, partie serveur)

- **Module « Économiseur d'écran »** (`screensaver`, ADR 0043), éteint de base. Il rend pour chaque compte la scène que la TV dessine (`GET /api/v1/screensaver/scene?client=tv`) : jusqu'à 60 images de fond des films et séries que la personne peut voir, limite d'âge comprise, mélangées et gardées dans le même ordre une heure ; les réglages de l'horloge et de la veille de nuit ; et des bulles. Module éteint : 404 `module_disabled`, la TV garde l'économiseur du système.
- **Bulles** : « Ce soir sur ProtoFlix » (le prochain épisode à regarder et les derniers ajouts) ; la **météo** d'Open-Meteo, sans compte : la ville est située une fois, puis seules des coordonnées arrondies au dixième de degré partent, et la réponse est gardée 15 minutes ; **Home Assistant** : les entités choisies, avec une étiquette si on veut, mises en forme par le serveur (« 1,2 kW », « À la maison »), et une bulle de tâches par liste `todo.*`. Home Assistant n'est lu que pendant qu'une TV demande la scène, au plus toutes les 30 s ; son jeton est un secret qui ne quitte pas le serveur. Le module peut joindre l'adresse de Home Assistant même locale, et elle seule. Un connecteur en panne retire sa bulle, sans casser la scène.
- **Photos privées en fond**, en option : celles de la personne connectée à la TV, seules ou en alternance avec les films. Désactivées de base.

### Ajouté — 2026-11-10 (économiseur d'écran de la TV, partie TV)

- **Économiseur d'écran sur la TV** (ADR 0043). Les images de fond des films et des séries défilent, très assombries, désaturées et vignettées, avec un fondu lent. Au premier plan : une horloge à aiguilles, l'heure en grand et la date, et des bulles d'information. Pour ne pas marquer l'écran, l'ensemble se décale chaque minute et l'horloge change de côté chaque heure. La nuit, il est plus sombre encore.
- **Lancement** : dans l'application après quelques minutes sans touche, jamais pendant un film ou une chaîne ; et comme économiseur du système Android TV, à choisir dans les réglages de la TV. Un aperçu est dans Réglages > Affichage.
- **Musique** : elle laisse maintenant l'écran se mettre en veille. L'économiseur montre ce qui joue.
- La scène vient du module `screensaver` du serveur (`GET /api/v1/screensaver/scene`, contrat dans `api/screensaver/`). Sans ce module, l'aperçu et l'économiseur du système prennent les fonds de la bibliothèque, et l'application ne se met pas en veille d'elle-même.

### Amélioré — 2026-11-10 (TV : moins de conversions, son à l'heure)

- **Sous-titres image dessinés par la TV.** Un sous-titre PGS, DVB ou DVD choisi dans un film envoyé tel quel reste dans le fichier : la TV le décode et le dessine à sa place sur l'image, au lieu que le serveur convertisse tout le film pour l'incruster. Forrest Gump en 4K HDR se lit maintenant sans conversion avec ses sous-titres du Blu-ray. Seule une application qui le déclare (`capabilities.subtitles`) en profite ; une plus ancienne garde l'incrustation.
- **Décodeurs DTS et TrueHD de la TV réparés.** La version publiée de l'application ne chargeait pas les décodeurs de FFmpeg (une fonction appelée par le code natif était retirée à la construction) : chaque film en DTS était converti par le serveur. Interstellar se lit maintenant tel quel.
- **Son et image à l'heure.** Le lecteur de la TV passe en mode tunnel quand la TV le permet : c'est elle qui cale l'image sur le son qu'elle joue vraiment. Mesuré en filmant la TV (flash et bip), le son s'est rapproché de son image de 53 à 64 ms. Un réglage « Synchro du son » dans le panneau des pistes, par pas de 25 ms et gardé par la TV, compense en plus une barre de son lente.

### Modifié — 2026-11-10 (le domaine du projet : protoflix.club)

- Le dépôt officiel des modules est maintenant `https://modules.protoflix.club`. Les fichiers signés n'ont pas changé ; l'ancienne adresse `modules.klarvi.fr` sert encore le même dépôt le temps que les serveurs installés prennent cette version.
- Le relais de notifications est en ligne à `https://push.protoflix.club`. Un serveur l'utilise avec `PROTOFLIX_PUSH_RELAY=https://push.protoflix.club` : ses téléphones reçoivent alors les notifications tout de suite, par Firebase.
- Le service de soumission des modules prendra l'adresse `soumettre.modules.protoflix.club`.

### Corrigé — 2026-11-09 (icônes de l'app TV)

- Quatre icônes de l'app TV étaient mal tracées : Effacer, Cercle coché et Image perdaient une partie de leur dessin, hors du cadre, et Zap était écrite dans une notation que tous les lecteurs ne lisent pas. « trash-2 » montre maintenant une corbeille, comme sur le site, et non plus la touche Effacer.

### Amélioré — 2026-11-09 (conversion plus rapide, tons HDR sur l'iGPU Intel)

- **Tons HDR sur l'iGPU Intel.** Avec un iGPU Intel, les tons HDR10 se calculent maintenant sur la carte, quand le film décrit son écran de mastering. Sur un UHD 750, 30 s de 4K HDR se convertissent en environ 4,5 s au lieu de 14 à 17 s, avec presque pas de processeur. Le démarrage passe à 0,5 s et les sauts à moins d'une seconde, deux fois mieux que Jellyfin sur la même machine. La luminosité est corrigée pour égaler celle de la table du processeur.
- **Sur le processeur.** x264 a des réglages plus légers (17 % plus rapide, différence de qualité négligeable), l'image est réduite par `zscale` au lieu de `scale`, et la table de tons travaille en virgule flottante. Une conversion 4K vers 1080p est environ 25 % plus rapide qu'avant.
- Les mesures face à Jellyfin et Emby sont dans `docs/testing/benchmarks/ovh-protoflix-jellyfin-emby.md`. En HDR sans carte graphique, ProtoFlix reste plus lent que Jellyfin.

### Ajouté — 2026-11-09 (migration depuis Emby)

- La migration accepte maintenant Emby comme source, en plus de Jellyfin. Elle a été essayée contre un vrai Emby 4.10.2 : films retrouvés par leur chemin, et pour chaque compte, films vus, positions et favoris importés. Un second import ne change rien. L'interface web ne propose encore que Jellyfin ; l'API prend `"source": "emby"`.
- La même série d'essais a validé la migration depuis Jellyfin 12.4 : chaque compte qui a son équivalent dans ProtoFlix récupère ce qu'il a vu, ses positions et ses favoris. Un compte sans équivalent est laissé de côté.

### Modifié — 2026-11-09 (FFmpeg 5.1 suffit : Debian 12)

- ProtoFlix fonctionne maintenant avec FFmpeg 5.1, celui de Debian 12, au lieu de 6.1 minimum. Le paquet accepte ce FFmpeg, et la chaîne VAAPI y marche avec le FFmpeg et le pilote Intel de la distribution.
- Avant FFmpeg 6.0, le moteur ne sait pas lire le fichier que le serveur lui ouvre : il le rouvre par `/dev/fd/3`, et seuls les formats de fichiers multimédias lui sont permis. Une liste de lecture piégée ne peut donc pas lui faire lire d'autres fichiers. Sous Landlock, le lanceur ne lui permet de relire que ce fichier-là.
- Avant FFmpeg 6.1, une conversion ne prend pas d'avance au démarrage : elle travaille aussi vite qu'elle peut, et elle est mise en pause quand elle a trop d'avance sur le lecteur.
- Toute la suite de tests du moteur passe sous FFmpeg 5.1 et 7.1. Le paquet n'a pas encore été installé sur un Debian 12 vierge, et Ubuntu 22.04 (FFmpeg 4.4) reste refusé.

### Corrigé — 2026-11-09 (couleurs saturées en HDR sous FFmpeg 7.1)

- Sous FFmpeg 7.1, celui de Debian 13, la conversion HDR sans table de tons (HLG, pic du film inconnu, aperçus) rendait certaines couleurs très saturées n'importe comment : un bleu vif sortait presque noir. Ces couleurs sont maintenant ramenées au bord de la gamme avant la dernière étape, comme le faisaient déjà les versions plus récentes. La chaîne ralentit d'environ 15 %.

### Ajouté — 2026-11-09 (accélération VAAPI : graphismes Intel et AMD)

- Le serveur se sert maintenant de la partie graphique intégrée aux processeurs Intel et AMD, la plus courante sur un serveur domestique, par VAAPI. Elle décode le H.264 et le HEVC (10 bits compris), réduit l'image et l'encode en H.264, presque sans processeur. Les tons HDR restent sur le processeur, comme avec Nvidia, mais la réduction se fait sur la carte avant.
- Au démarrage, chaque carte trouvée dans `/dev/dri` est essayée sur quelques images. Si un essai échoue, la conversion reste sur le processeur. Il faut le pilote VAAPI de la carte : `intel-media-va-driver-non-free` pour Intel, `mesa-va-drivers` pour AMD. L'utilisateur du service doit être dans le groupe `render`, ce que fait déjà le paquet.
- Mesuré sur un Intel UHD 750 : six conversions 4K vers 1080p tiennent ensemble le temps réel. La limite est fixée à quatre (`docs/testing/benchmarks/vaapi-intel-uhd750.md`). Les Radeon n'ont pas encore été essayées sur du vrai matériel.

### Ajouté — 2026-11-09 (Docteur de lecture et Accueil des proches)

- Deux nouveaux modules intégrés, éteints par défaut, dans Modules > Système (ADR 0040).
- **Docteur de lecture** : pendant une lecture, Infos puis « Pourquoi ça saccade ? » dit si la lecture est fluide, combien de fois et combien de temps elle a attendu, et d’où vient le problème : réseau trop lent, serveur qui ne convertit pas assez vite, appareil qui peine, accélération matérielle qui a lâché. Chaque constat a son remède, et les raisons du plan de lecture s’y ajoutent. Les lectures en cours et l’historique de l’administration ont aussi leur diagnostic. Allumé, le module garde un résumé des mesures de chaque lecture (débit reçu, réserve, vitesse de conversion, attentes pendant que la conversion était en retard), au plus une écriture par minute.
- **Accueil des proches** : une invitation se partage avec un QR code et un message prêt à envoyer, sur l’adresse publique du serveur et avec un mot d’accueil, tous deux réglés dans le module. L’invité voit ce mot, puis arrive sur `/bienvenue` : il y mesure sa connexion (« la Full HD passe sans souci… ») et suit un guide pour sa TV Android, son téléphone, son ordinateur ou un autre appareil. Le débit mesuré apparaît sous son nom dans la page des comptes.
- Serveur : `GET /api/v1/playback/sessions/{id}/diagnosis`, `GET /api/v1/welcome`, `POST /api/v1/me/welcome/speed`, `GET /api/v1/admin/welcome/checks` ; la consultation d’une invitation ajoute `welcome`. Migration 00043 (`playback_health`, `welcome_checks`).
- La TV et le téléphone n’ont encore ni l’un ni l’autre.

### Ajouté — 2026-11-09 (application mobile : musique)

- Un onglet « Musique » dans l’application du téléphone, quand le serveur en a : écoutés récemment, listes du compte, albums, artistes. La musique continue écran éteint, avec ses commandes dans la notification, sur l’écran verrouillé et aux boutons du casque ; une barre au-dessus des onglets dit ce qui joue. La recherche trouve aussi les artistes, albums et titres. Construit et vérifié côté serveur, pas encore essayé sur un téléphone.

### Ajouté — 2026-11-08 (application mobile : mise à jour depuis le serveur)

- L’application du téléphone se met à jour depuis son serveur, comme celle de la TV : le paquet du serveur la porte, un point sur le bouton du compte signale une nouvelle version, « Mettre à jour » la télécharge et Android demande confirmation. Version 0.2.0 de l’application.
- Serveur : `GET /api/v1/clients/android-mobile` et `/apk` ; `deploy/package/build.sh` ajoute l’APK du téléphone avec `PROTOFLIX_MOBILE_APK_DIR`.
- La version optimisée de l’application se construisait de nouveau mal depuis l’ajout du scanner de codes QR (fragment 1.0 refusé par lint) : corrigé.

### Ajouté — 2026-11-08 (application mobile : écrans des modules)

- Les modules s’affichent dans l’application du téléphone comme sur la TV et le site : un onglet de la barre du bas, une rangée de l’accueil, une section et un bouton sur la fiche d’un titre. Un module qui ne parle pas des téléphones y montre ce qu’il montre au site ; dans la fiche du module, « Dans les applications » a maintenant une ligne « Téléphones ». Essayé sur le Pixel 9 Pro avec le module de démonstration : compteur, note écrite par formulaire, confirmation avant d’effacer, images du module.
- Serveur : le client `mobile` des surfaces (ADR 0030).
- Le lecteur du téléphone a un bouton par module qui parle du moment joué, comme le panneau de la TV. Vérifié par l’API, pas encore sur un téléphone.

### Corrigé — 2026-11-08 (pages d’un module après une action)

- Après une action, une autre page du même module pouvait s’afficher telle qu’avant pendant son délai de relecture : une note gardée depuis la page « Nouvelle note » n’apparaissait pas tout de suite sur la page principale qui s’ouvrait ensuite. Une action vide maintenant le cache de toutes les pages de son module, sur le site, la TV et le téléphone.

### Ajouté — 2026-11-08 (application mobile : connexion par code QR)

- Connecter un téléphone sans taper d’adresse ni de mot de passe : sur le web, compte, « Appareils connectés », « Connecter un téléphone » affiche un code QR ; dans l’application, « Scanner un code QR » le lit, et le téléphone se retrouve connecté à ce serveur avec ce compte. Le code vaut 2 minutes et une seule fois ; le web le renouvelle et dit quel téléphone s’est connecté. Un code expiré ou déjà utilisé est refusé avec un message qui dit d’en afficher un nouveau.
- Serveur : `POST /api/v1/me/sign-in-links`, `GET /api/v1/me/sign-in-links/{id}`, `POST /api/v1/auth/sign-in-links/redeem` ; codes d’erreur `sign_in_link_expired` et `sign_in_link_used`.
- Android : le scanner de Google Play services (`play-services-code-scanner`), sans permission caméra.

### Ajouté — 2026-11-08 (application mobile : hors ligne)

- Garder un film ou un épisode sur le téléphone pour le regarder sans réseau : « Télécharger » sur sa page, au choix de la qualité d’origine (le fichier tel quel si le téléphone le lit) ou d’une conversion 1080p, 720p ou 480p, avec la taille prévue. Le téléchargement passe par le gestionnaire d’Android et reprend après une coupure. Les copies sont dans une rangée « Sur l’appareil » de l’accueil ; sans réseau, l’accueil ne montre qu’elles.
- Ce qui est regardé sans réseau rejoint le serveur au retour du réseau : position, épisode vu, historique.
- Serveur : `/api/v1/me/offline` (demander, suivre, télécharger avec Range, retirer une copie ; envoyer la progression) et la tâche `offline.convert`. Nouveau droit « Garder des titres sur son téléphone » dans les comptes (web), désactivé par défaut sauf pour les administrateurs. Migration 42.
- La barre d’onglets de l’application défile quand les onglets ne tiennent plus.

### Ajouté — 2026-11-08 (modules décrits : les écrans, ADR 0037)

- Format 2 du graphe : une mise en page par écran, faite de widgets (les blocs de l’ADR 0030) dont les propriétés sont écrites ou liées aux valeurs que donne la logique, et qui se répètent sur une liste. Carte « Donner les valeurs de l’écran ». Les graphes au format 1 ne changent pas.
- Vérifications et moteur : la mise en page est vérifiée comme le graphe, et remplie par le même code que les cartes de blocs. La fiche du relecteur décrit chaque écran.
- Éditeur : onglets Écrans et Logique, comme l’éditeur de widgets d’Unreal. Concepteur avec palette, hiérarchie, écran rendu pour le site ou la TV, détails ; liaisons, répétition, actions ; un clic mène à la logique d’un écran ou crée le point de départ d’une action.

### Changé — 2026-11-08 (l’éditeur de modules, ergonomie)

- En-tête : une action principale (« Essayer », puis « Installer »), « Publier » pour la soumission et l’export, une pastille d’état qui mène à la carte fautive.
- Canevas : grille, zoom, plan du graphe, une forme de carte par rôle, une couleur par famille, des broches typées aux noms français, un rangement qui fait courir les liens de gauche à droite.
- Câbles tirés à la souris ; lâchés dans le vide, ils ouvrent la recherche des cartes qui les acceptent, et la carte choisie arrive reliée. Recherche au clic droit, au double-clic ou avec « / », avec la fiche de la carte à côté.
- Menus au clic droit sur une carte ou une broche ; Ctrl+D, Ctrl+C, Ctrl+V, F, Maj+F, et la liste des raccourcis (?).
- Info-bulles sur les broches ; la fiche complète d’une carte quand on reste dessus : ce qu’elle fait, quand, comment, ses broches, un exemple, le piège. Les 99 cartes, en français et en anglais.
- Panneau de droite réglable en largeur ; l’inspecteur aux couleurs de la carte ; le module en un coup d’œil quand aucune carte n’est choisie ; les commentaires sur les cartes.
- Page des brouillons : chaque brouillon avec le dessin de son graphe, et « Partir d’un exemple » (`GET /admin/blueprints/examples`, `POST /admin/blueprints/drafts/{id}/start`), rangé à l’ouverture.

### Ajouté — 2026-11-08 (modules décrits : soumission, ADR 0038 lot 7 et ADR 0039)

- Vérification automatique d'un module décrit pour le catalogue communautaire, la même partout : refus, points à regarder, informations ; rien n'est contacté sauf le DNS sur demande ; chaque écran est essayé hors ligne et sa page passe la vérification du serveur.
- Fiche du relecteur en Markdown : ce que le module contacte et pourquoi, ce qu'il montre et garde, sa logique carte par carte, l'essai de ses écrans.
- Éditeur : « Vérifier pour soumettre », avec l'export du module et de sa fiche. `pfrepo review` pour le relecteur.
- Service de soumission `pfsubmit` (ADR 0039), pas déployé. Les auteurs s'inscrivent par un lien envoyé par courriel, envoient leur module, suivent la relecture et échangent avec le relecteur ; un module refusé par la vérification automatique ne va pas plus loin.
- `pfrepo community` pour le relecteur : la file, la fiche, le téléchargement vérifié, les décisions et les messages.
- Brouillons des conditions des auteurs et de la politique de confidentialité, dans `docs/legal/`, à faire relire avant l'ouverture.

### Ajouté — 2026-11-08 (modules décrits : écrans et réglages, ADR 0038 lot 6)

- Concepteur de réglages : aide, valeur par défaut, bornes, choix, ordre ; avec « Ce que verra l'administrateur », dessiné par les composants de la fiche d'un module.
- Images d'un brouillon (PNG, JPEG ou WebP vérifiés sur leurs octets, 512 Kio, 32 au plus), proposées à la carte « Image du module » et mises dans le paquet. Routes `/admin/blueprints/drafts/{id}/assets`.
- Aperçu des écrans, web et TV, dans les deux langues : la réponse d'un essai passe par la vérification du serveur (`surfaces.Preview`) puis par les blocs du site ; les actions s'y essaient.
- La TV n'a pas de rendu dans le site : son aperçu en donne seulement les proportions et la taille du texte.

### Ajouté — 2026-11-08 (modules décrits : l'éditeur, ADR 0038 lot 5)

- **Modules → Créer un module** : un éditeur de modules sans code dans l'administration, en SVG et React, sans dépendance. Brouillons gardés par le serveur ; canevas de cartes reliées, palette avec recherche, liens typés, fonctions et variables, annulation, rangement, clavier et lecteurs d'écran.
- Vérification en direct : les broches de chaque carte, la raison d'un refus et la carte en cause, et ce que le module demandera ; les capacités du manifeste suivent le graphe.
- Essai pas à pas d'un événement : chaque carte avec ses valeurs sur le canevas, le journal, les requêtes, la réponse ; les secrets ne sont jamais montrés.
- Installation sur ce serveur comme un fichier non signé, avec l'avertissement d'un module non officiel ; export `.pfmod`.
- Routes `/api/v1/admin/blueprints` : catalogue des cartes, vérification, essai, brouillons, paquet, préparation de l'installation.

### Ajouté — 2026-11-08 (modules décrits : réseau, ADR 0038 lot 4)

- Cartes Requête HTTP, Lire du XML et Lire un flux RSS ou Atom. L'hôte d'une requête est écrit dans son adresse (`https`, un nom public, port 443) ou lu dans le réglage que l'administrateur saisit ; les valeurs des trous sont échappées. Un secret ne va que dans un en-tête ou le corps.
- Module d'exemple `x.rss_accueil` : un flux RSS dans une rangée de l'accueil et sur une page, fait sans code.

### Ajouté — 2026-11-08 (modules décrits : installation, ADR 0038 lot 3)

- Un manifeste peut porter `"engine": { "id": "engine.blueprint", "format": 1 }` au lieu d'un programme. Le serveur lit alors `graph.json`, recalcule les capacités du graphe et refuse un manifeste qui en déclare d'autres, au chargement, à l'installation et dans `pfrepo`.
- Le moteur `engine.blueprint` s'installe depuis le dépôt officiel comme un module (`"kind": "engine"`), sans processus propre ; un module décrit le trouve à chaque démarrage, et ses fichiers sont vérifiés avant le lancement.
- Les archives de modules peuvent porter `graph.json` et les images `assets/` ; seul `bin/` est exécutable.
- `deploy/package/dev-modules.sh` pose aussi un module décrit et le moteur dans le dossier de développement.

### Ajouté — 2026-11-08 (modules décrits : moteur, ADR 0038 lot 2)

- Moteur officiel des modules décrits, `engine.blueprint` (`server/modules/blueprint`) : il se présente comme moteur, reçoit du serveur le graphe du module, le vérifie de nouveau et sert `module.configure`, `module.check`, `surface.render` et `surface.action`, avec ses minuteries.
- Interpréteur à budget (`internal/blueprint/engine`) : 10 000 cartes par événement, 1,8 s pour une surface, 32 Mio de valeurs, 20 requêtes, 8 appels imbriqués. Un dépassement arrête le fil sans rien écrire et n'est pas rattrapé par « Essayer ». Les valeurs gardées, par personne ou pour le module, sont écrites à la fin d'une exécution réussie, avec un quota.
- Le protocole des modules gagne `engine` dans `module.hello` et `described` dans sa réponse.
- Le graphe `exemple-surfaces` refait `exemple.surfaces`, réponse pour réponse.

### Ajouté — 2026-11-08 (modules décrits : format, ADR 0038 lot 1)

- ADR 0038 : une quatrième famille de modules, faits sans code. Un graphe de cartes (`graph.json`, format 1) exécuté par un moteur officiel confiné ; capacités déduites du graphe ; budgets ; canaux de distribution et principe de la soumission.
- `api/blueprints/` : schéma du graphe, catalogue des 99 cartes de la version 1 (`cards.json`), exemples, et 25 graphes hostiles refusés avec leur raison (boucles, récursion, secret dans une adresse ou au journal, hôte caché, adresse IP…).
- `internal/blueprint` : lecture, vérification et analyse d'un graphe, partagées par le serveur et le moteur.
### Ajouté — 2026-11-08 (notifications, lot 2 : le relais)

- `relay/` : le relais de notifications du projet (ADR 0034), un programme Go sans dépendance. Un téléphone y échange son jeton FCM contre une poignée ; un serveur y envoie des notifications chiffrées pour le téléphone et signées par sa clé d'installation ; le relais les passe à FCM sans pouvoir les lire. La première installation qui écrit à une poignée est la seule qui pourra lui écrire. Unité `deploy/systemd/protoflix-relay.service`, exploitation dans `docs/operations/push-relay.md`.
- Serveur : `PUT` et `DELETE /api/v1/me/devices/current/push` (poignée et clé du téléphone, la clé scellée) ; avec `PROTOFLIX_PUSH_RELAY`, chaque notification part aussitôt aux téléphones concernés, une par sorte et par téléphone toutes les 10 minutes au plus.
- Essayé de bout en bout sur ce PC : serveur, relais et faux FCM ; le téléphone ouvre ce que le relais n'a pu lire.

### Ajouté — 2026-11-08 (notifications, lot 1)

- Serveur : il garde 30 jours ce qu'un compte doit savoir sans regarder (ADR 0034) : alerte du gardien, tâche abandonnée, nouvelle version pour les administrateurs ; fin ou échec de ses téléchargements pour chacun. `GET /api/v1/me/notifications`. Une sorte et ses paramètres, jamais une phrase ; le même événement n'est jamais dit deux fois. Migration 41 (39 et 40 sont à la branche des téléchargements).
- Application Android : elle demande au serveur ce qui est nouveau toutes les 15 minutes au mieux, sans Google, et l'affiche en notifications système ; un toucher ouvre la page concernée.

### Ajouté — 2026-11-08 (application mobile : administration)

- Onglet « Serveur » pour les administrateurs : alertes du gardien et disques, lectures en cours avec leur plan, mises à jour, bibliothèques à analyser, tâches à relancer ou annuler, comptes et invitations (envoyées par la feuille de partage), appareils à déconnecter. Les gestes qui ne se rattrapent pas demandent confirmation.
- Téléchargements depuis le téléphone : la file du serveur, l'ajout d'un lien ou d'un magnet, pause, reprise, retrait ; « Partager » un lien vers ProtoFlix depuis une autre application.
- Serveur : `DELETE /api/v1/admin/sessions/{id}` arrête la lecture de quelqu'un. Son lecteur reçoit `session_stopped` et s'arrête au lieu d'ouvrir une nouvelle session ; la TV et le mobile le respectent.

### Corrigé — 2026-11-08 (son en avance après un saut)

- Dans Chrome, après un saut ou une reprise en cours d'épisode, le son pouvait partir jusqu'à 10 s en avance sur l'image quand la vidéo était copiée et le son converti (AC-3 en AAC, par exemple). La vidéo copiée repart de l'image clé précédente, le son du point demandé, et FFmpeg mettait cet écart dans une liste d'édition que Chrome ignore. Les morceaux portent maintenant l'écart dans leurs propres horodatages (`use_editlist=0`). Trouvé par la session web sur une vraie lecture de Lost. Ce premier correctif ne suffisait pas : sans liste d'édition, FFmpeg étirait le premier échantillon de son sur tout l'écart, et Chrome, qui compte les échantillons, jouait encore le son en avance. Le son converti repart désormais de la même image clé que la vidéo (`-noaccurate_seek`), il n'y a donc plus d'écart du tout. Trouvé par la session TV sur Interstellar (6,5 s d'avance). Restait un petit écart, jusqu'à quelques centièmes de seconde selon l'entrelacement du fichier (60 ms d'avance mesurés sur Interstellar) : le son est maintenant coupé ou complété de silence à l'échantillon près pour partir exactement avec l'image (`-copyts`, `aresample`), et le décalage annoncé au client est l'instant de décodage de l'image clé.

### Ajouté — 2026-11-08 (disques lents : reconnaissance et lecture anticipée)

- Le serveur reconnaît le disque de chaque source : SSD, disque mécanique, USB ou partage réseau. L'API le donne dans `disk` (ADR 0029).
- Sur un disque lent, ouvrir la fiche d'un film ou d'une série réveille le disque en arrière-plan, pendant qu'on lit le résumé.
- Lecture anticipée sur les disques lents : un seul fil par disque lit par blocs de 16 Mio devant chaque lecture directe et chaque conversion, en priorité disque basse. Le disque fait de longues lectures au lieu de sauter d'un fichier à l'autre. 256 Mio de mémoire au plus en tout, réglable par `PROTOFLIX_READAHEAD_MIB` (`0` l'arrête).
- Pas encore mesuré sur un vrai disque mécanique ou USB : c'est l'étape suivante, avant le tampon sur le SSD.

### Ajouté — 2026-11-08 (application mobile : lecture)

- Lecture sur Android : reprise où l'on s'était arrêté ou depuis le début, épisodes, paysage plein écran, commandes au toucher (±10 s, double toucher, barre de lecture), son et sous-titres, « À propos de cette lecture » avec le mode et les raisons du serveur, épisode suivant, image dans l'image en quittant l'application.
- Serveur : profil `android-mobile@1`, les règles du lecteur Media3 de la TV sous un nom à lui.
- `apps/core` : la logique de lecture commune (`Playback`) sur une interface de lecteur (`MediaPlayer`), avec `Media3Player` et la détection des décodeurs (`DeviceCaps`, venue de la TV) pour Android. La TV garde pour l'instant son propre contrôleur.
- Essayé sur un Pixel 9 Pro : HEVC 10 bits en Matroska lu tel quel, MPEG-2 converti avec ses raisons ; APK optimisé de 2,3 Mo, démarrage à froid en 243 ms.

### Ajouté — 2026-11-08 (application mobile, Android)

- `apps/mobile` (écrans en Compose Multiplatform, pour Android puis iOS) et `apps/mobile-android` (l'application Android) : choix du serveur, avec les serveurs du réseau trouvés par mDNS ; connexion par mot de passe ou par un code saisi sur la page `/appareil` du site ; accueil (titre mis en avant, Reprendre, films et séries récents, Ma liste) ; Films et Séries en grilles qui se chargent au défilement ; fiche avec saisons, épisodes et distribution ; recherche au fil de la frappe. Les jetons, la police et les icônes sont ceux du web ; le français fait foi. La lecture n'est pas encore là (étape 4 de `docs/mobile/plan.md`).
- Essayée sur un Pixel 9 Pro contre un serveur local jetable : APK optimisé de 1,6 Mo, démarrage à froid en 363 ms.
- La recherche des serveurs sur le réseau passe de la TV à `core`, pour les deux applications.

### Modifié — 2026-11-08 (code partagé des applications)

- `apps/core` : module Kotlin Multiplatform (Android, iOS, et Windows natif pour les tests) qui porte les formes de l'API, son client, les surfaces de modules, le choix des pistes et WebVTT. La TV s'en sert ; l'application mobile s'en servira. Le client d'API ne dépend plus d'OkHttp : chaque plateforme lui donne son transport, et il dit au serveur quel client il est (`tv`, plus tard `mobile`).
- TV : rien ne change à l'écran. Mêmes 53 tests (22 passés dans `core`), plus 6 sur le client d'API ; le profil de référence couvre aussi `core`.

### Modifié — 2026-11-08 (applications natives)

- `android-tv/` devient `apps/`, un projet Gradle qui accueillera aussi le code commun et l'application mobile (ADR 0033, ADR 0034 pour les notifications). L'application TV y est le module `:tv` : même APK à l'octet près en taille, mêmes 53 tests. Le paquet prend désormais `tv-release.apk` (`PROTOFLIX_TV_APK_DIR=apps/tv/build/outputs/apk/release`).

### Corrigé — 2026-11-08 (surfaces)

- Le direct demande de relire la page quand une ligne part après une action (oublier un téléchargement) : la page gardée était effacée avec le cache, et rien ne permettait plus de voir le changement.
- Le contrat dit que la route des actions demande `client` (et accepte `blocks`), comme le serveur l'exige.

### Ajouté — 2026-11-08 (surfaces, blocs version 2 servis)

- Le serveur sert la version 2 des blocs : en-tête, grande carte, onglets, recherche, champ d'une ligne, courbe, et dans les lignes leurs actions, leurs détails et une affiche. Il retire ce qu'un client ne doit pas voir (un bloc réservé au site, ce qu'une app de version 1 ne sait pas dessiner) et vérifie les nouvelles règles : une action destructive pose sa question, l'id d'un élément en direct est unique.
- Le direct : `GET /surfaces/{module}/{surface}/live` rend l'état des éléments en direct, relu au plus toutes les 2 s pour tous les écrans, et demande de relire la page quand une ligne arrive ou part.
- Un fichier (un `.torrent`) peut accompagner une action : 2 Mio au plus, corps de 3 Mio ; 30 actions par minute et par compte.
- Une œuvre nommée par un module s'affiche avec son affiche ou son image de fond, si le compte peut la voir.
- Les surfaces parlent la langue du compte, sinon celle du serveur : la page Téléchargements n'est plus en anglais sur le site.
- La page Téléchargements des surfaces passe en version 2, avec pause, reprise, annulation, relance et « tout mettre en pause » ; elle est désactivée par défaut partout, le site gardant sa propre page.

### Modifié — 2026-11-08

- Les images des modules sont servies sous `/api/v1/surface-assets/{module}/{fichier}` : l'ancienne adresse se confondait avec le direct d'une surface nommée `assets`.

### Ajouté — 2026-11-08 (gardien de la bibliothèque, ADR 0032)

- Le gardien de la bibliothèque, intégré au serveur. Il calcule le SHA-256 de chaque fichier en tâche de fond (`guardian.checksum`, chaque heure), à 25 Mio/s au plus (`PROTOFLIX_GUARDIAN_RATE_MIB`, `0` l'arrête), en priorité d'entrées-sorties `idle` et nice 19 sous Linux, sans chasser du cache ce que l'on regarde. Il se met en pause pendant une lecture, une conversion ou une chaîne TV. Chaque fichier est relu tous les 90 jours (`PROTOFLIX_GUARDIAN_VERIFY_DAYS`).
- Un fichier dont la taille ou la date change est « remplacé » : nouvelle référence, sans alerte. Même taille, même date et un autre contenu, relu deux fois : « corrompu », alerte grave et ligne `WARN` au journal. Si Linux montre une écriture (`ctime`), le fichier est « réécrit », un simple avertissement. Un fichier illisible, ou deux lectures qui diffèrent, déclenchent aussi une alerte.
- La santé des disques, toutes les 10 minutes (`guardian.disks`), sans droits root. Il relie chaque source et les données du serveur à leur disque par `/proc/self/mountinfo`, `/sys/block` et `/dev/disk/by-id` (partitions, LVM, RAID logiciel). Il surveille la place libre, l'absence, la lecture seule, les erreurs d'entrée-sortie et SMART. Les rapports SMART sont déposés par un minuteur root optionnel (`deploy/smart/`, `PROTOFLIX_SMART_DIR`) : le serveur ne lance jamais `smartctl`.
- Ce qu'on perdrait si un disque mourait : œuvres perdues, œuvres qui perdraient une version, œuvres qui ont une copie ailleurs (même version ou même SHA-256), fichiers hors catalogue. Un volume RAID 1, 5, 6 ou 10 ne fait rien perdre. Le lien entre source et disque reste en base : un disque absent dit encore ce qu'il portait.
- Routes `GET /admin/guardian`, `GET /admin/guardian/disks/{id}/loss`, `GET /admin/guardian/files`, `POST /admin/guardian/verify`, `POST /admin/guardian/files/{id}/accept`, `POST /admin/guardian/alerts/{id}/acknowledge`, et `GET /admin/guardian/sources/{id}/sha256sums` au format de `sha256sum -c`. Événement `guardian.updated` (administrateurs). Migration `00038_guardian.sql`.
- Web : page Gestion › Serveur › Gardien de la bibliothèque (`/admin/serveur/gardien`), ouverte depuis la page Serveur et la recherche de la console. Elle donne l'état en une phrase, les alertes avec ce qu'il faut faire, les sommes de contrôle et les disques. Pas de route ni d'entrée à elle dans le rail : le premier chargement est à 24 octets de son budget.
### Ajouté — 2026-11-08 (migration depuis Jellyfin, ADR 0031)

- ADR 0031 : comment ProtoFlix reprend un foyer venu de Jellyfin, Emby ou Plex. Il dit ce qu'on reprend et ce qu'on ne reprend pas, comment on lit chaque source (API ou base hors ligne, formats vérifiés), comment on fait correspondre fichiers et œuvres, comment l'administrateur conduit l'opération, et pourquoi l'outil est intégré au serveur.
- Page `/admin/migration` « Venir de Jellyfin », ouverte depuis la page Bibliothèques : un aperçu à blanc, puis l'import.
  - **Ce qu'on reprend** : pour chaque utilisateur de Jellyfin rattaché à un compte ProtoFlix, ce qu'il a vu (avec la date, dans l'historique), où il en est et ses favoris, qui vont dans « Ma liste ».
  - **Ce qu'on ne touche pas** : Jellyfin ne reçoit que des requêtes de lecture. Un état plus récent dans ProtoFlix est gardé. Relancer l'import n'écrit rien deux fois.
  - **Correspondance** : par le chemin du fichier, après réécriture des dossiers (proposée d'elle-même quand le nom du dossier est le même), puis par les identifiants TMDB, IMDb ou TVDB, puis par un nom de fichier unique. La page liste ce qui n'a pas trouvé de correspondance.
- API `POST /api/v1/admin/migration/preview` et `POST /api/v1/admin/migration/import` (administrateurs seulement). La clé d'API de Jellyfin vient avec chaque requête : elle n'est jamais conservée. Nouveaux codes d'erreur : `source_unauthorized`, `source_forbidden`, `source_unreachable`, `source_unexpected`, `source_not_supported`, `migration_running`. L'import est inscrit au journal d'audit.
- Pas encore : Emby (lecteur écrit, à essayer sur un vrai serveur), Plex, la création des comptes et des bibliothèques, les listes de lecture, les collections et les métadonnées verrouillées. Essayé seulement contre un faux Jellyfin, pas encore contre celui du Pixel.

### Ajouté — 2026-11-08 (blocs des surfaces, version 2, ADR 0030)

- Le contrat de la version 2 des blocs, pour des surfaces aussi riches qu'une page faite main : en-tête, grande carte, onglets, recherche, champ d'une ligne (avec envoi de fichier sur le site), courbe ; dans les lignes et les cartes, leurs actions, leurs détails, une affiche ; des blocs réservés à un client ; le direct par `GET /surfaces/{module}/{surface}/live`. Exemples partagés : `downloads-v2.json`, `search.json`, `live.json`. Pas encore servi.
- App TV : la version 2 des blocs, annoncée par `blocks=2`.
  - En-tête, grande carte, onglets, courbe.
  - Recherche : le clavier de la télécommande, les résultats à côté.
  - Lignes et cartes : détails, affiche, texte de progression, panneau d'actions.
  - Direct : relecture par `/live`, changements en place.
  - Les blocs réservés au site sont écartés.
  - Les tests lisent les trois nouveaux exemples. Pas encore essayé sur la TV, faute d'un serveur qui serve la version 2.

### Ajouté — 2026-11-08 (surfaces : comptes supprimés)

- Un compte supprimé est oublié par les modules : son pseudonyme rejoint la liste d'attente de chaque module qui en a, et le module la reçoit par `subject.forget`, à son démarrage ou dès son prochain appel de surface. Le module de démonstration efface alors les notes de la personne.

### Ajouté — 2026-11-08 (surfaces des modules, ADR 0030)

- Le cœur des surfaces : `/surfaces`, une surface (avec `ETag` et `refresh_s`), ses actions, les images des modules, et `/admin/surfaces` pour choisir, surface par surface et client par client, ce qui s'affiche et pour qui. Ce qu'un module rend est vérifié contre le vocabulaire avant d'atteindre un client : texte coupé, listes bornées, aucune adresse extérieure ni champ inconnu ; une réponse lente, fausse ou absente devient sa dernière réponse valide, ou un avertissement. Un module ne reçoit qu'un pseudonyme du compte. Événement `surface.updated`.
- Première surface : la page Téléchargements (les siens, ou tous les comptes pour un administrateur, en cours et 30 jours d'historique). Affichée sur le site, désactivée sur la TV tant que l'administrateur ne l'active pas.

### Ajouté — 2026-11-08 (surfaces des modules externes, ADR 0030)

- Un module externe peut déclarer des `surfaces` dans son manifeste : leur emplacement, leurs clients par défaut, leur public, leur fraîcheur, leurs libellés `fr`/`en` et leur icône. Le serveur l'interroge par `surface.render` et `surface.action`, avec 2 s au plus, 256 Kio pour une page et 64 Kio pour une action.
- Le module ne reçoit jamais le compte : `subject` est un pseudonyme propre à lui (HMAC avec une clé par module, scellée, effacée par la purge).
- Ses images viennent du dossier `assets/` de son paquet, signé avec lui : PNG, JPEG ou WebP vérifiés sur leurs octets, 512 Kio au plus.
- Module de démonstration `exemple.surfaces`, qui utilise chaque bloc et chaque emplacement, et `deploy/package/dev-modules.sh` pour le poser dans un dossier de développement.

### Ajouté — 2026-11-08 (contrat des surfaces, ADR 0030)

- Le vocabulaire des blocs que les modules affichent dans la TV et le site : `api/surfaces/schema.json` (version 1), avec ses exemples partagés par le serveur, le site et la TV (`api/surfaces/examples/`). Les routes `/surfaces`, `/surfaces/{module}/{surface}`, ses actions, et `/admin/surfaces` sont au contrat, pas encore servies.

### Ajouté — 2026-11-08 (sous-titres : épisodes, nettoyage, langues)

- Sur la fiche d'une série, chercher et ajouter des sous-titres pour l'épisode choisi.
- Les sous-titres gardés d'un fichier qui a quitté les bibliothèques sont retirés une fois par jour : fichier disparu de la base, ou supprimé depuis 30 jours.
- Module OpenSubtitles 1.1.1 : ses refus portent leur cause.
- Les refus du service de sous-titres ont leur code : `subtitles_quota` et `subtitles_busy` (429, avec `Retry-After`), `subtitles_login` (422). Le web les écrit dans la langue du compte. Le protocole des modules gagne `reason` et `retry_after` sur une erreur ; un serveur plus ancien garde le texte du module.

### Ajouté — 2026-11-08 (photos HEIC)

- « Ma bibliothèque » lit aussi la date, l'appareil et le lieu des photos HEIC, comme ceux des JPEG.

### Retiré — 2026-11-08 (contrat)

- `GET/PUT /admin/downloads/settings`, jamais servies : ces réglages sont ceux du module Téléchargements et du module BitTorrent.

### Modifié — 2026-11-08 (modules : publication et offre gratuite d'OpenSubtitles)

- qBittorrent et Transmission sont publiés sur le dépôt officiel `modules.klarvi.fr`, signés depuis le code actuel.
- Module OpenSubtitles 1.1.0, réglé sur l'offre gratuite. Il envoie au plus 4 requêtes par seconde (le service en permet 5 par adresse IP) et réessaie une fois quand le service répond « trop de demandes ». Il ne se reconnecte pas tant que le compte réglé ne change pas.
- Les téléchargements restants du jour s'affichent après une recherche et après un ajout : 5 sans compte, 20 avec un compte gratuit. Le champ `quota` de l'API les donne avec l'heure du renouvellement. Une fois le quota épuisé, le message donne cette heure et conseille un compte.
- Un résultat déjà ajouté pour un fichier est marqué `saved` et refusé avant d'être téléchargé : chaque téléchargement compte dans le quota.
- Mentions légales du dépôt : texte prêt dans `docs/operations/mentions-legales-depot.md`, sans l'identité de l'éditeur, à remplir avant publication sur le site vitrine.

### Modifié — 2026-11-08 (fonctions du serveur, ADR 0022)

- Les mises à jour, TMDB et MusicBrainz ne sont plus des modules du catalogue, mais des fonctions du serveur, réglées là où on s'en sert : `PATCH /admin/updates` (et `feature` dans sa réponse), `GET /admin/metadata-sources` et `PATCH /admin/metadata-sources/{id}`. Leurs garanties ne changent pas : désactivées jusqu'au oui de l'administrateur, hôtes contactés affichés, clé chiffrée. Les réglages existants sont gardés tels quels, sans migration. `/admin/modules` et `/modules` ne les listent plus.

### Sécurité — 2026-11-07 (service média, ADR 0028)

- Sans Landlock, FFmpeg peut tourner sous un compte à part : `protoflix media-service`, avec `PROTOFLIX_MEDIA_SERVICE`. Le serveur ne lui passe que des descripteurs (le fichier, le dossier de la tâche, les sorties). Ce compte n'a ni la base, ni la clé, ni la bibliothèque, ni le réseau. Unité `deploy/systemd/protoflix-media.service`, à activer à la main.

### Corrigé — 2026-11-07

- Les essais matériels du démarrage écrivent dans leur propre dossier par noms relatifs.
- Le dossier temporaire des moteurs est propre à chaque processus.

### Ajouté — 2026-11-07 (module BitTorrent)

- Le module `downloads.bittorrent`, à installer et désactivé par défaut, récupère les liens magnet sans service de débridage, dans un processus confiné. Seuls les fichiers audio et vidéo sont pris, puis relus par le serveur. Par défaut, aucun envoi aux autres participants, aucun port entrant, aucune adresse du réseau local et aucun partage une fois le fichier arrivé.

### Sécurité — 2026-11-07 (FFmpeg isolé, ADR 0028)

- FFmpeg et ffprobe passent par le lanceur confiné du serveur : ni base, ni clé, ni réseau pour un fichier, et seul le dossier de la tâche en écriture. Sans Landlock, comme sur le Pixel 6, le filtre reste mais les fichiers du compte restent lisibles : le journal le dit au démarrage. `PROTOFLIX_ISOLATE_MEDIA=false` le coupe.

### Ajouté — 2026-11-07 (photos de « Ma bibliothèque »)

- L'envoi accepte JPEG, PNG, GIF, WebP et HEIC. `/api/v1/me/library/photos` les liste par date de prise de vue et sert le fichier et ses vignettes. Date, appareil et lieu sont lus dans le fichier et montrés à son propriétaire seul ; les vignettes ne gardent aucune métadonnée.

### Ajouté — 2026-11-07 (MusicBrainz)

- Le module « MusicBrainz », désactivé par défaut, retrouve une pochette et une année pour les albums dont les fichiers n'en disent rien. Ce que disent les fichiers reste prioritaire, un album au nom douteux est laissé tel quel, et la musique de « Ma bibliothèque » n'est jamais envoyée.

### Ajouté — 2026-11-07 (listes de lecture)

- `/api/v1/music/playlists` : chaque compte crée ses listes, y ajoute des pistes, y compris de son espace privé, les ordonne et les renomme. Nul autre compte n'y a accès, administrateur compris. Une piste dont le droit a été retiré disparaît de la vue sans laisser de trace.

### Ajouté — 2026-11-07 (modules, lot 8)

- Module OpenSubtitles : chercher des sous-titres pour un film ou un épisode depuis sa fiche, puis les ajouter. Ils sont gardés par le serveur, hors des bibliothèques, et proposés à tous à la lecture. Réservé aux administrateurs et aux comptes qui peuvent télécharger.

### Ajouté — 2026-11-07 (modules, lot 7)

- Modules qBittorrent et Transmission : un magnet est confié au client de l'administrateur, puis ses fichiers audio et vidéo terminés sont copiés dans la bibliothèque choisie. Le serveur ne rejoint toujours pas le réseau pair-à-pair.
- Module de recherche : `POST /api/v1/downloads/search` et une recherche sur la page des téléchargements, à travers les indexeurs Torznab que l'administrateur ajoute. Aucun n'est fourni.
- Capacité `network_configured` : un module ne joint que les adresses saisies par l'administrateur, réseau local compris.

### Modifié — 2026-11-07 (modules, lot 5)

- **Mega-Debrid devient un module à installer**, signé et confiné, et quitte le binaire du serveur. Un compte déjà relié le reste, mais il faut installer puis activer le module. Sans lui, les liens d'hébergeurs et les torrents sont refusés, et les liens directs fonctionnent.
- Le module « Mises à jour » couvre aussi les modules : recherche quotidienne et, en automatique, installation aux heures réglées des versions officielles qui ne demandent aucun nouveau droit.
- Le serveur connaît le dépôt officiel, `https://modules.klarvi.fr`, et sa clé racine. Il ne le contacte que sur demande de l'administrateur, ou si le module « Mises à jour » est activé.

### Ajouté — 2026-11-07 (suppression de compte)

- `DELETE /api/v1/accounts/{id}` supprime un compte et tout ce qu'il possède, espace privé compris, après confirmation. Désactiver un compte reste le moyen de tout garder.
- `PROTOFLIX_PRIVATE_MAX_GIB` plafonne l'ensemble des espaces privés.

### Corrigé — 2026-11-07

- Supprimer une bibliothèque efface aussi ses titres de l'index de recherche.

### Modifié — 2026-11-07 (app Android TV : mise en scène)

- Ouverture des films et des chaînes reprise du site : rideau, logo qui fait sa mise au point, ligne de chargement, et une image déjà à sa forme quand le rideau se lève. Le symbole de lecture a disparu. Un épisode montre le logo de sa série, son nom, sa saison et son numéro.
- Écran de pause : titre, résumé, temps restant et heure de fin.
- Page TV refaite : le programme en grand, bande « en ce moment », thèmes, numéro de chaîne tapé à la télécommande, ici et dans le lecteur.
- Nouvel effet « Mise en scène », actif en Cinéma. Le préréglage Léger garde une ouverture sobre, sans animation.
- Un titre ajouté au serveur apparaît seul sur l'accueil et dans les grilles, sans déplacer le curseur.
- Qualité automatique : l'app mesure son débit et applique le conseil du serveur. Une qualité choisie à la main n'est jamais touchée.
- Bande-annonce sur la fiche : un fichier gardé avec le film se lit dans l'app, une vidéo YouTube s'ouvre dans l'app YouTube.
- Fiche : l'épisode sous la télécommande montre son image, sa saison, son numéro et son résumé ; la distribution en photos, la saga et le même genre suivent. Une personne ouvre ce qu'elle a fait.
- Recherche : les ajouts récents avant la première lettre.
- Sous-titres en ligne depuis le lecteur, pour un administrateur ou un compte qui peut télécharger : ceux faits pour ce fichier d'abord, gardés par le serveur et affichés aussitôt.
- Surfaces des modules sur la TV (ADR 0030) : pages dans le rail, étages de l'accueil, sections et boutons de la fiche, lignes du lecteur, dessinées à partir des blocs du contrat ; un module qui s'en tient à eux apparaît sans nouvelle version de l'app.
- L'app TV suit les modules actifs du serveur : TV en direct, enregistrements et sous-titres en ligne n'apparaissent que si leur module tourne, et suivent un changement en moins d'une minute.
- Historique dans Ma liste, et listes de lecture de musique.
- Musique sur la TV : écoutés dernièrement, albums, pistes et lecture en cours, une session par piste comme pour un film. La musique continue pendant qu'on parcourt l'app, derrière l'économiseur d'écran ; pages d'artiste ; artistes, albums et pistes dans la recherche.
- Enregistrements de la box dans la TV en direct, quand l'administrateur les a activés : du plus récent au plus ancien, lus en plein écran avec avance et recul. Les bandes-annonces gardées avec le film passent par le même lecteur, qui gagne une barre de temps.
- Ma bibliothèque sur la TV : les vidéos et les photos de l'espace privé du compte, les photos par mois, en plein écran et en diaporama.
- Fin d'épisode : au générique, une carte propose le suivant avec un anneau de compte à rebours, ou de rester pour le générique. Fin d'un film : « Revoir » ou « Retour à la fiche », au lieu d'un retour sans prévenir.
- Mises à jour de l'app depuis son serveur : `GET /api/v1/clients/android-tv` et son fichier, portés par le paquet à côté de l'interface web. La TV propose la version plus récente dans Réglages › À propos, un appui puis la confirmation d'Android. L'app est signée avec sa clé définitive : passer de l'ancienne version demande une désinstallation, une seule fois.

### Ajouté — 2026-11-07 (téléchargements vers « Ma bibliothèque »)

- `POST /api/v1/downloads` accepte `destination: "private"` : le fichier arrive dans l'espace du compte, compte dans son quota et reste invisible des autres, administrateur compris.

### Ajouté — 2026-11-07 (mises à jour, ADR 0027)

- Le module « Mises à jour », désactivé par défaut, cherche chaque jour une version signée du serveur et de son interface web. Elle s'installe en un clic (`POST /api/v1/admin/updates/apply`) ou seule la nuit, attend la fin des lectures, et revient à la version précédente, base comprise, si la nouvelle ne répond pas.
- `protoflix-release` signe les versions publiées. Sans clé dans le binaire, ou dans une image Docker, le module explique pourquoi il ne peut rien faire.

### Ajouté — 2026-11-07 (bandes-annonces)

- La fiche d'un film ou d'une série remplit enfin `trailers` : les fichiers de la bibliothèque (`Dune-trailer.mp4`, dossier `trailers/`), servis avec les droits de l'œuvre, et les vidéos YouTube connues de TMDB, triées selon les langues du spectateur.
- Le module TMDB gagne le réglage « Bandes-annonces YouTube », actif par défaut. Le serveur ne contacte jamais YouTube : c'est le client qui le fait, après l'accord du spectateur.

### Ajouté — 2026-11-07 (Ma bibliothèque, ADR 0018)

- Chaque compte qui a un quota peut envoyer ses vidéos et sa musique : envoi reprenable après une coupure, quota et place vérifiés avant le premier octet, type réel vérifié à la fin. `GET /api/v1/me/library`, `/me/library/uploads`, `DELETE /me/library/items/{id}`. Pas de photos pour l'instant.
- Nul autre compte n'y a accès, administrateur compris : il voit « Contenu privé » dans les lectures. L'espace reste hors de l'accueil et de la recherche de son propriétaire tant qu'il ne le demande pas.

### Ajouté — 2026-11-07 (installer des modules, ADR 0024)

- L'administration installe, met à jour et retire des modules externes, depuis un dépôt signé ou depuis un fichier : `/api/v1/admin/module-store`, écran « Installer des modules », et `protoflix module install` serveur arrêté. Aucun dépôt n'est contacté sans demande de l'administrateur.
- Chaque installation montre d'abord ce que le module pourra faire, et ce qu'une mise à jour demande de plus. Une mise à jour qui échoue à son contrôle revient seule à la version précédente, données comprises ; `POST /api/v1/admin/modules/{id}/rollback` y revient à la demande.
- Les modules hors du dépôt officiel, dépôts tiers ou fichiers sans signature, sont possibles après acceptation du risque. Leur identifiant commence par `x.`, et ils portent la mention « Non officiel ».
- `cmd/pfrepo` signe et publie un dépôt (guide : `docs/operations/module-repository.md`). **Le dépôt officiel n'existe pas encore** : aucune clé officielle n'est livrée, donc aucun module n'est officiel.
- Unité systemd : les appels Landlock sont autorisés et `PrivateIPC` activé. Compose : `init: true`.

### Corrigé — 2026-11-07 (modules)

- Couper puis rallumer aussitôt un module externe l'affichait à tort en erreur : le serveur interrogeait encore l'ancien processus.

### Ajouté — 2026-11-07 (modules externes, ADR 0024)

- Un module peut tourner comme un programme séparé et confiné : il parle au serveur par un protocole décrit dans `docs/api/module-protocol.md`, et n'atteint le réseau que par des hôtes déclarés. Pour l'instant, ces modules se chargent seulement depuis `PROTOFLIX_MODULES_DEV_DIR`, sans signature, pour en développer. Le téléchargement et les mises à jour restent à faire.
- Le catalogue donne des avis par module (`notices`), affichés sur sa fiche : module de développement, et machine sans Landlock, où le module peut lire et modifier les fichiers du compte du serveur.

### Ajouté — 2026-11-07 (modules)

- La TV entre dans le catalogue de modules : `livetv.freebox` et `livetv.iptv`, désactivés sur un serveur neuf. Un serveur qui a déjà une Freebox ou une liste les garde activés à la mise à jour. Désactivée, une source n'a plus ni flux ni chaînes, et ne contacte plus rien ; ses données restent.
- `POST /api/v1/admin/modules/{id}/purge` efface les données et les réglages d'un module désactivé, avec confirmation et ligne d'audit. Les bibliothèques ne sont jamais touchées.
### Ajouté — 2026-11-07 (qualité automatique pendant la lecture, ADR 0026)

- En qualité `auto`, le signal de lecture accepte `throughput_bps` et `buffer_ms` et peut répondre `adapt` : le client rouvre une session sous la nouvelle limite. Descente immédiate, remontée lente, de plus en plus lente après chaque échec. Une qualité choisie à la main ne change jamais.
- Une limite de débit baisse aussi la définition : 720p sous 6,4 Mb/s, 480p sous 3,2, 360p sous 1,6.

### Ajouté — 2026-11-07 (musique, ADR 0025)

- Une bibliothèque de musique est lue : étiquettes des fichiers, sinon chemin `Artiste/Album (année)/01 - Titre.flac` ; albums, artistes, pistes, compilations, pochettes du dossier ou du fichier. API `/api/v1/music/*`.
- Lecture directe des formats que lit le client (MP3, FLAC, AAC, Opus, Vorbis, WAV), sinon conversion en AAC. Une piste se lance par la session de lecture habituelle.
- Tous les fichiers sont réanalysés une fois (`ParserVersion` 5). La migration reconstruit `media_items` : une sauvegarde est prise avant.

### Sécurité — 2026-11-07 (revue complète, `docs/security/review-2026-11-07.md`)

- Une requête transférée par un proxy non déclaré, ou par un proxy déclaré qui ne nomme pas son client, compte comme distante : un inconnu ne peut plus créer le premier administrateur par ce biais. Toutes les lignes de `X-Forwarded-For` comptent.
- Code rapide et connexion : les tentatives d'une rafale sont comptées avant la vérification. Un inconnu ne bloque plus le propriétaire d'un compte (limite par adresse et compte, plafond de 50 par compte seul). Changer de mot de passe supprime les codes rapides.
- Les jetons de lecture cessent avec le compte, l'appareil ou les droits. Un compte tient 2 conversions au plus : la plus ancienne du même appareil cède sa place.
- TV : 8 flux en tout, 30 démarrages par minute et par compte ; logos jugés sur leurs octets ; un guide nommé par une liste ne vise plus le réseau local.
- `PROTOFLIX_TRANSCODE_DIR` n'efface plus que les dossiers de session, et ne peut plus contenir les données.
- Créer le premier administrateur demande un code écrit dans les journaux du serveur (`setup_token`, `PROTOFLIX_SETUP_TOKEN` pour le fixer).
- Une session ouverte par code rapide n'administre pas avant d'avoir redonné le mot de passe (`POST /api/v1/auth/confirm-password`, `admin_password_required`).
- Droit `live_tv_allowed` par compte, désactivé pour les enfants, y compris les comptes existants.
- Effacer son historique efface aussi les lectures terminées que voit l'administrateur.
- CSP sur l'interface web et les images TV. Base en mode 0600. Aperçus, étiquettes de fichiers, cache de logos et guide bornés. Flux d'événements : droits relus toutes les 25 s. Un compte enfant a toujours une limite d'âge.

### Ajouté — 2026-11-07 (client Android TV)

- `android-tv/` : client natif pour la télécommande (Kotlin, Compose, Media3). Accueil « Les étages », fiche, grilles, recherche, TV en direct, lecteur, plan de lecture expliqué, réglages d'effets, français et anglais. Plans et mesures dans `docs/tv/`, décision dans l'ADR 0023.
- Lecteur de la TV en direct : programme, horaires, zapping, liste des chaînes, pause et retour au direct, comme sur le web.
- Récap d'un épisode (`recap`, migration 30) : un marqueur de plus, trouvé dans les sous-titres complets du fichier quand ils annoncent « Précédemment dans… ». Bouton sur la TV ; l'API le donne déjà au web, qui ne l'affiche pas encore.
- Client TV, V1.1 : connexion par code ou QR sans mot de passe, serveur trouvé tout seul sur le réseau, guide des programmes, langues modifiables, rangée « Reprendre » sur l'accueil Android.
- Serveur : connexion d'un appareil par un code affiché dessus (`/api/v1/auth/pairings`, `/api/v1/me/pairings`, page `/appareil`). Annonce mDNS sur les réseaux privés (`PROTOFLIX_DISCOVERY=off` pour la couper).
- Accueil TV plus régulier : plus d'image 4K décodée et envoyée d'un bloc au GPU à chaque titre, une seule bande réutilisée d'un étage à l'autre et défilée par calque, préchargement sans décodage. Pire blocage du fil principal de 99 à 33-49 ms, fils de fond de 9,6 à 1,4 s sur 16 s de parcours. Le compteur `gfxinfo` reste à environ 20 %, comme Jellyfin sur la même TV : la cible de 5 % n'est pas atteinte.
- Serveur : profil de lecture `androidtv@1`. Le lecteur natif ouvre le Matroska et l'audio d'origine : l'application le restreint à ce que la TV déclare. Un lecteur natif choisit lui-même sa piste audio dans le fichier : changer de langue ne demande aucune conversion (`SelectsAudio`).
- TV en direct : le flux est demandé à la Freebox à son adresse locale quand la passerelle de la machine est bien la box. Par son nom, la box envoie l'image depuis une adresse publique, qu'un pare-feu limité au réseau local refuse : aucune image n'arrivait (`tv_stream_no_data`).

### Corrigé — 2026-11-07 (recherche)

- Une recherche de deux lettres renvoyait une erreur 500 (`bm25` dans une requête aplatie par SQLite), web compris.

### Corrigé — 2026-11-07 (Nvidia)

- Les segments sortis de NVENC duraient 10,4 s au lieu de 2 (`-forced-idr`).
- La doc Nvidia présentait une mire comme un film : mesures refaites sur de vrais films, l'avantage annoncé de NVENC à 12 Mb/s sur x264 medium à 8 Mb/s n'existe pas (égalité).

### Ajouté — 2026-11-07 (pour le plan de design)

- Conversion HDR près de deux fois plus rapide : les tons viennent d'une table faite pour le pic du film, lu à l'analyse (`hdr_peak_nits` ; tous les fichiers sont réanalysés une fois). Sur une carte Nvidia, l'image est réduite sur la carte avant.
- Guide TV : les images de programme passent par le serveur (`image`, `GET /tv/programmes/{id}/image`), l'adresse du spectateur ne part plus chez l'hébergeur du guide.
- Historique des lectures : conservé sans limite par défaut, durée réglable par l'administrateur (`/admin/sessions/history/settings`), et bouton pour le vider (`DELETE /admin/sessions/history`). La reprise et les œuvres vues de chaque compte n'en dépendent pas.
- Les images donnent leur couleur dominante et un point d'intérêt (`dominant_color`, `focus_x`), calculés une fois à leur téléchargement.
- `GET /admin/sessions/history` : les lectures terminées, avec leur mode et leurs raisons. `GET /admin/sessions/{id}/events` : la frise d'une lecture.
- Les images disent si elles portent du texte (`has_text`, `language`).
- Genres et rôles que TMDB laisse en anglais, traduits en français (« Action & Aventure », « (voix) »). Les œuvres identifiées sont redemandées une fois.

### Ajouté — 2026-11-07 (Nvidia)

- Chaîne Nvidia : décodage NVDEC, mise à l'échelle sur la carte, encodage NVENC, repérés au démarrage en les utilisant, jusqu'à quatre conversions ensemble. Mesurée sur une GTX 1080 par le pilote Windows dans Docker, pas encore sur un vrai Linux. Le mappage de tons HDR reste sur le processeur.
- Le service systemd et le compose donnent accès aux cartes graphiques, et à rien d'autre de `/dev`.

### Ajouté — 2026-11-07 (installation Linux)

- Paquet `.deb` et archive avec `install.sh`, construits par `deploy/package/build.sh` et essayés sur des systèmes vierges par `deploy/package/test/run.sh` : installation, premier compte, bibliothèque, lecture, mise à jour, retrait.
- L'image Docker contient maintenant l'interface web et FFmpeg. Le port par défaut du paquet et de l'image est 8097, pour tourner à côté de Jellyfin.
- FFmpeg 6.1 est le minimum. Avec une version plus ancienne, le serveur le signale et n'analyse plus rien, au lieu de déclarer tous les fichiers illisibles.

### Corrigé — 2026-11-07 (plan de lecture)

- Une piste HDR convertie en SDR ne donne plus deux raisons pour la même chose : `hdr_tone_mapped` seule reste.

### Corrigé — 2026-11-07 (noms de fichiers)

- Noms français reconnus : FRENCH, VFF, HDLight et autres balises, filigranes de sites en tête ou en fin, noms encodés comme une adresse, dossiers « Partie N », « Épisodes spéciaux », « Hors saison », « Épisode 7 » sans saison, dossier de saison complète.
- Les mots de vrais titres ne coupent plus le nom : *The French Connection* ne devient plus « The », ni *Charlottes Web* « Charlottes ».
- TMDB : second essai en anglais si le nom n'est pas trouvé, fiches vides écartées, préfixes de marque ignorés (« Marvel's »).
- Devant deux œuvres de même nom, celle qui est au moins deux fois plus connue passe sans arbitrage. Si elles sont proches, l'administrateur tranche toujours.

### Ajouté — 2026-11-07 (génériques, lectures simultanées)

- Les génériques de début et de fin des séries sont repérés en comparant l'audio des épisodes d'une saison, et donnés sur la fiche de chaque version (`markers`).
- Sur le Pixel, trois conversions peuvent tourner ensemble au lieu d'une.

### Corrigé — 2026-11-07 (repli logiciel)

- Si la chaîne matérielle échoue au démarrage d'une conversion, le processeur prend le relais au lieu de refuser la lecture. Le film se lit, plus lentement, et la session l'indique (`software_fallback`).

### Ajouté — 2026-11-07 (taille et débit tenables)

- Sans matériel adapté, le serveur chronomètre son encodeur au démarrage et n'accepte pas une taille qu'il ne tiendrait pas en temps réel. Le plan de lecture le dit (`output_limited_by_server`).
- Un encodeur matériel reçoit une fois et demie plus de débit (1080p à 12 Mb/s), à qualité mesurée équivalente à x264 à 8 Mb/s.
- `GET /playback/bandwidth-test` : le client mesure sa liaison, et son résultat borne le plan de lecture en qualité automatique.

### Ajouté — 2026-11-07 (HDR)

- Un serveur sans matériel adapté lit désormais les films HDR10, HLG et Dolby Vision à couche de base, convertis en SDR par le processeur, au lieu de les refuser. Dolby Vision profil 5 reste refusé.
- Un client qui prouve que son décodeur lit le HEVC reçoit l'image d'origine, 4K et HDR compris, sans conversion.

### Modifié — 2026-11-06 (démarrage et sauts)

- Segments de 2 s au lieu de 6, AAC rapide, et un saut n'attend plus la fin de l'ancienne conversion. Le démarrage et les sauts d'un transcodage sont plus courts. L'audio stéréo converti passe de 128 à 192 kb/s.
- Une conversion s'arrête de travailler à 60 s d'avance sur le lecteur et reprend à 30 s, y compris quand la lecture est en pause : moins de calcul et de chaleur pour une partie du film qu'on n'atteindra peut-être pas.

### Ajouté — 2026-11-06 (aperçus)

- Images de la barre de lecture, une toutes les 10 s, sur la fiche de chaque version. À activer par bibliothèque (`previews_enabled`, désactivé par défaut) : chaque fichier est lu une fois, à basse priorité et un à la fois, dans la limite de 2 Gio.

### Ajouté — 2026-11-06 (acteurs, réalisateurs, sagas)

- La fiche d'une œuvre donne ses créateurs, réalisateurs, scénaristes et acteurs, et sa saga. Les œuvres déjà identifiées sont redemandées une fois à TMDB ; les valeurs corrigées restent verrouillées.
- `GET /items` filtre par personne (`person_id`) et par saga (`collection_id`). Nouvelles routes `/people/{id}` et `/collections`, dans les droits du compte.
- La recherche trouve une œuvre par le nom d'une personne ou de sa saga.

### Ajouté — 2026-11-06 (chapitres)

- La fiche d'une œuvre donne les chapitres de chaque version : début, fin et titre.

### Ajouté — 2026-11-06 (libellés des tâches)

- Les tâches portent `label_key` et `label_params` : l'interface peut les dire dans sa langue. `label` reste en français pour les autres clients et les tâches plus anciennes.

### Ajouté — 2026-11-06 (temps réel)

- `sessions.updated` et `sessions.ended` : les administrateurs suivent les lectures en cours sans sonder le serveur.
- `catalog.changed` : tout compte qui voit une bibliothèque apprend que ce qu'elle liste a changé, sans détail sur les œuvres. Au plus un événement toutes les 5 s par bibliothèque.
- `libraries.updated` part aussi quand un scan ou une identification change les compteurs.

### Ajouté — 2026-11-06 (filtres du catalogue)

- `GET /items` filtre aussi par années (`year_min`, `year_max`) et par qualité (`quality=2160p` ou `hdr`, sur n'importe quel fichier présent de l'œuvre). Sa première page donne le nombre total d'œuvres (`total`).
- `GET /items/facets` donne les genres, années et qualités qui mènent à au moins une œuvre, avec leur nombre, dans les droits du compte.

### Ajouté — 2026-11-06 (langues)

- `GET` et `PUT /me/preferences` : langues audio et sous-titres, mode de sous-titres et qualité maximale suivent le compte d'un appareil à l'autre.
- Langue par défaut du serveur : `default_locale` dans `/server/info`, lisible avant la connexion, réglable par `PUT /admin/server/default-locale`. Les nouveaux comptes la prennent ; les comptes existants gardent la leur.

### Ajouté — 2026-11-06 (détection automatique)

- Sous Linux, un film ajouté, déplacé ou supprimé sur un disque local est vu tout seul, une vingtaine de secondes après le changement, sans lancer de scan. Les partages réseau et les autres systèmes restent au scan quotidien ou manuel.

### Corrigé — 2026-11-06 (scan)

- Un film supprimé du disque restait dans les listes, la recherche et les compteurs tant que la suppression n'était pas confirmée, soit 72 h au moins. Il en sort dès le scan. Rien n'est effacé : s'il revient, il retrouve sa fiche et son historique.
- La date du dernier scan ne suivait que les scans complets : elle semblait figée après un scan rapide. Elle suit maintenant tout scan abouti.

### Ajouté — 2026-11-06 (images et recherche chez le fournisseur)

- `/api/v1/artwork/{id}?w=` : 360, 720, 1440 ou 2880 ; cache des images borné à 2 Gio.
- Administration : `GET /admin/metadata/search` pour chercher une œuvre sous un autre nom, affiche et résumé des candidats dans la file de validation, `DELETE /admin/catalog/review/{id}` pour laisser une œuvre telle quelle.
- Administration : `GET /admin/items/{id}/images` et `PUT`, `DELETE /admin/items/{id}/artwork/{kind}` pour choisir une image. Une image choisie reste, même après un nouveau rapprochement.
- La fiche porte `admin` (état du rapprochement, champs corrigés à la main, identifiants externes) pour les administrateurs.

### Corrigé — 2026-11-06 (images)

- Une image remplacée chez le fournisseur gardait son URL, déclarée immuable : le client et le cache pouvaient garder l'ancienne. Elle reçoit maintenant une nouvelle URL.

### Ajouté — 2026-11-06 (interface servie par le serveur)

- `PROTOFLIX_WEB_DIR` : le serveur sert lui-même l'interface web construite, sans second programme. `/api/`, `/livez` et `/readyz` gardent leurs réponses.

### Ajouté — 2026-11-06 (chaîne matérielle du Pixel 6)

- Avec le ffmpeg de Pixel Server : décodage et encodage sur le bloc vidéo, mise à l'échelle et mappage de tons sur le G2D. Les films HDR10 et Dolby Vision sur base HDR10 se lisent en SDR, y compris avec des sous-titres PGS incrustés. Essayée au démarrage ; sans elle, rien ne change.
- Détection HDR plus sûre : la première image est lue quand le flux ne dit rien de ses couleurs. Les fichiers sont réanalysés une fois.

### Corrigé — 2026-11-06 (disque pendant une conversion)

- L'espace libre n'était contrôlé qu'au démarrage d'une conversion, qui pouvait ensuite occuper 40 Gio. Elle s'arrête maintenant sous 2 Gio libres, avec `seek_to_continue` ; ce qui est produit reste lisible.

### Corrigé — 2026-11-06 (scan différé)

- Un fichier modifié depuis moins de 2 minutes est considéré en cours de copie : le scan le laisse de côté et un second scan suit 2 min 30 plus tard. Le libellé de ce second scan le dit désormais, au lieu de ressembler à un scan bloqué.

### Corrigé — 2026-11-06 (fin des lots en cours)

- Téléchargements : le type réel du fichier est lu par ffprobe avant l'import (`not_media`). Deux imports du même nom ne peuvent plus s'écraser là où le système de fichiers a des liens physiques.
- Fiche d'une série ou d'une saison : `next_episode_id` est rempli, selon la même règle que « Reprendre ».
- Contrat : les routes pas encore servies sont marquées « planifié » (`/me/preferences`, `/admin/downloads/settings`, `/me/library/uploads`).

### Ajouté — 2026-11-06 (sous-titres image)

- Les sous-titres PGS, VobSub et DVB s'incrustent dans l'image quand on les choisit (`subtitle_track_id`, `subtitle_delivery: burn_in`). La vidéo est réencodée : c'est plus coûteux, et en changer demande une nouvelle session. Sans encodeur, ou sur une vidéo HDR sans chaîne matérielle, la lecture continue sans eux (`subtitle_burn_in_unavailable`).

### Corrigé — 2026-11-06 (événement des bibliothèques)

- L'événement temps réel `libraries.updated` envoyait tous ses compteurs à 0 (`item_count`, `file_count`, `size_bytes`, `pending_matches`). Il porte maintenant les mêmes valeurs que `GET /api/v1/libraries`. Il part quand une bibliothèque change, pas à chaque fichier scanné.

### Ajouté — 2026-11-06 (Ma liste, Reprendre, Historique)

- `GET`, `PUT` et `DELETE /api/v1/me/list`, `GET /api/v1/me/continue`, `GET` et `DELETE /api/v1/me/history`.
  - Privés au compte, administrateurs compris. Les droits sont appliqués à la lecture : une œuvre devenue invisible est masquée, pas effacée.
  - « Reprendre » donne une entrée par œuvre. Pour une série : le dernier épisode lu s'il n'est pas terminé, sinon le suivant non terminé et présent sur le disque (`up_next`), y compris à la saison suivante. Une série entièrement vue sort de la liste.
  - Effacer l'historique garde la position dans chaque œuvre et la marque « vu ».

### Sécurité — 2026-11-06 (destinations des téléchargements)

- Un compte non admin ne peut télécharger que vers les bibliothèques que l'administrateur a ouvertes (`accepts_downloads`, `PATCH /api/v1/libraries/{id}`), sinon `403 destination_not_allowed`. **Fermé par défaut, y compris pour les bibliothèques existantes** : les téléchargements non admin en file vers une bibliothèque fermée s'arrêtent à leur prochain démarrage.

### Sécurité — 2026-11-06 (relecture des téléchargements)

- **Disque** : une taille maximale par fichier et un espace à garder libre, réglables dans le module (200 Gio et 10 Gio par défaut). Rien ne les limitait, et une réponse compressée de 411 Ko pouvait devenir 200 Mio : les réponses compressées sont maintenant refusées. 100 téléchargements non terminés au plus par compte non admin.
- **Droits** : un droit retiré empêche la reprise et arrête ce qui était en file. Une route de débridage coupée par l'admin ne peut plus être demandée par le client.
- **Chemins** : les erreurs lues par le propriétaire d'un téléchargement ou de son job ne contiennent plus de chemin du serveur.
- **Sorties réseau** (tous les modules) : plages spéciales refusées en plus (dont `192.0.0.0/24`, `198.18.0.0/15`, `240.0.0.0/4`, `fec0::/10`, `168.63.129.16`). NAT64 et 6to4 sont jugés sur l'adresse IPv4 qu'ils portent. Le lien n'est plus envoyé en `Referer` lors d'une redirection.

### Corrigé — 2026-11-06 (téléchargements)

- Après une redirection, le fichier prend le nom de la dernière adresse si celui de la première n'est pas un média.

### Corrigé — 2026-11-06 (compteurs des bibliothèques)

- `item_count` et `admin.pending_matches` valaient toujours 0 dans `GET /api/v1/libraries`. `item_count` donne maintenant le nombre d'œuvres que le compte peut ouvrir, avec les règles de la liste : limite d'âge du compte comprise, une série compte pour une.

### Ajouté — 2026-11-06 (lectures en cours)

- `GET /api/v1/admin/sessions` (admin) : qui lit quoi, sur quel appareil, avec le plan piste par piste, les raisons, l'encodeur et la vitesse de conversion.
  - Aucune URL de média, aucun jeton, aucun chemin : la liste sert à comprendre, pas à regarder.
  - Le titre des bibliothèques privées devra y être masqué quand elles existeront (`authn-authz.md`) : elles n'existent pas encore.

### Ajouté — 2026-11-06 (fichiers de sous-titres)

- Fichiers `.srt`, `.ass`, `.ssa` et `.vtt` posés à côté d'un film (`Film.fr.srt`, `Film.en.forced.srt`, dossier `Subs`) : listés dans la fiche (`external`) et dans `delivery.subtitles`.
  - Vus dès qu'ils sont posés, sans nouveau scan. Une session déjà ouverte ne voit que ceux présents à son démarrage.
  - Convertis en WebVTT par le serveur lui-même : aucun processus lancé sur ces fichiers, et ils marchent sans FFmpeg.
  - UTF-8, UTF-16 et Windows-1252 (anciens sous-titres français) sont reconnus. Le balisage autre que gras, italique et souligné est retiré.

### Ajouté — 2026-11-06 (sous-titres texte)

- Sous-titres intégrés au fichier (SRT, ASS, mov_text, WebVTT…) servis en WebVTT : `delivery.subtitles` et `GET /api/v1/media/s/{jeton}/subtitles/s3.vtt`.
  - L'image et le son ne changent pas : la lecture directe reste directe. Changer de sous-titres ne demande ni nouvelle session ni relance.
  - Première extraction : lecture de tout le fichier, 2 à la fois, avec les répliques déjà connues servies pendant ce temps (`X-Subtitles-Complete`). Résultat gardé entre deux démarrages, 1 Gio au plus.
  - Raisons du plan : `subtitle_converted`, `subtitle_style_lost` (ASS).
  - Les sous-titres bitmap (PGS, VobSub) restent non livrés : `subtitle_not_yet_supported`.

### Corrigé — 2026-11-06

- `timeline_offset_ms` après un saut en copie vidéo : il valait la cible du saut alors que la vidéo repart de l'image clé précédente, soit jusqu'à la longueur d'un GOP d'écart (position fausse, et sous-titres décalés d'autant). Il vaut maintenant le début réel.

### Ajouté — 2026-11-05 (sélecteur de dossiers)

- `GET /api/v1/libraries/browse` (admin) : parcourt les dossiers du serveur pour choisir une source au lieu de taper un chemin.
  - Sans chemin : les lecteurs sous Windows ; sous Linux, `/` et les emplacements habituels qui existent ici.
  - Dossiers seulement, jamais de fichier ; dossiers cachés et techniques des NAS masqués.
  - Zones système et données du serveur jamais listées, y compris par un lien symbolique.
  - Mêmes refus que `test-path`, avec la raison et son code stable (`reason_code`, `problem_code` pour `test-path`) ; `media_hint` donne le nombre de médias du premier niveau, avec des limites pour qu'un dossier énorme ou un partage lent ne bloque pas.

### Ajouté — 2026-11-05 (lot 4b, encodage vidéo logiciel)

- Les fichiers que le navigateur ne peut pas décoder sont lus : HEVC hors Safari, MPEG-2, vidéos trop grandes pour le client, qualité réduite à la demande ou par la politique à distance. Sortie H.264 High 8 bits en HLS fMP4, à la définition d'origine dans la limite du client, avec l'audio copié ou converti.
- **Enregistrements TV entrelacés** : désentrelacés (`yadif`), puis encodés.
- **Couleurs** : la signalisation SDR d'origine est conservée (testé). Un film **HDR** que le client ne peut pas afficher reste refusé (`hdr_tonemap_unavailable`) : pas de couleurs fausses tant que le mappage de tons n'est pas validé (phase 5).
- **Test de démarrage** de l'encodeur (quelques images réellement encodées) ; en cas d'échec, seuls les fichiers qui en ont besoin sont refusés.
- **Ressources** : au plus un encodage par tranche de 4 cœurs (au moins 1), refus immédiat au-delà (`resources_exhausted`), jamais de file d'attente. `conversion_speed` dans la session : sous 1, le lecteur attendra.
- **Vérifié en conditions réelles** dans le conteneur (16 cœurs), sur des fichiers synthétiques : HEVC 1080p prêt en 1,6 s, décodé depuis l'URL, produit à 4,9 fois le temps réel ; enregistrement entrelacé lu ; HDR10 refusé avec sa raison. **Pas encore dans un vrai navigateur.** Les vitesses sur de vrais films et sur une petite machine restent à mesurer.

### Ajouté — 2026-11-05 (lot 4a, remux et conversion audio)

- Les **MKV** et les fichiers au son non décodé par le navigateur (AC-3, DTS, TrueHD…) sont lus, **sans réencoder l'image** : HLS fMP4 (`GET /api/v1/media/s/{jeton}/hls/{nom}`), vidéo copiée, audio copié ou converti en AAC (canaux conservés dans la limite du client). `internal/transcoding` supervise, `internal/transcoding/ffmpeg` est seul à connaître la syntaxe.
- **Choix de la piste audio** : une autre piste que celle par défaut passe par le remux (raison `audio_track_selection`), car un lecteur à qui l'on donne le fichier joue la piste par défaut. Avant, le plan promettait à tort cette piste en lecture directe.
- **Saut** `PATCH /api/v1/playback/sessions/{id}` : relance la conversion à la position demandée ; `timeline_offset_ms` donne le temps du film au début de la playlist.
- **Sécurité** : ffmpeg reçoit le fichier par descripteur et ne voit aucun chemin ; les noms servis sont une liste fixe ; environnement minimal ; aucun détail du moteur dans les réponses.
- **Ressources** : 4 conversions au plus, jamais de file d'attente (`resources_exhausted`) ; espace libre vérifié ; budget disque par conversion ; arrêt si plus aucune progression.
- **Pannes** : à l'arrêt, à l'expiration ou à l'abandon d'une session, le processus et ses fichiers disparaissent. Après un `kill -9` du serveur, ffmpeg meurt avec lui (Linux) ; au redémarrage, les répertoires sont vidés et les sessions passent `failed` : le client en recrée une à la position enregistrée.
- **Vidéo entrelacée** : l'analyse relève maintenant `field_order` (migration 00014, normaliseur en version 2, réanalyse automatique au prochain scan). Le plan refuse de copier ces fichiers (raison `video_interlaced`), car Chromium produit alors des erreurs de décodage aléatoires. Ils seront lisibles avec l'encodage vidéo (lot 4b).
- `PROTOFLIX_TRANSCODE_DIR` (par défaut `CACHE_DIR/transcode`, vidé à chaque démarrage).
- **Vérifié en conditions réelles** dans le conteneur, sur un MKV de 10 minutes H.264 + AC-3 :
  - session prête en 378 ms, sortie H.264 + AAC 5.1 décodée par FFmpeg depuis l'URL ;
  - saut à 300 s en 475 ms ;
  - ffmpeg sans chemin sur sa ligne de commande ;
  - noms hors liste refusés (404) ;
  - plus aucun processus ni fichier après l'arrêt ou un `kill -9`.

  **Pas encore essayé dans un vrai navigateur** : le lecteur web n'est pas branché. Ces temps viennent d'un fichier synthétique sur disque local : à mesurer sur de vrais films et sur un NAS.

### Ajouté — 2026-11-05 (lot 3a, lecture directe)

- **Moteur de décision** `internal/playback.Decide` (`docs/media/playback-decision.md`) : une fonction pure qui produit un plan déterministe (lecture directe, remux ou transcodage) avec toutes les raisons.
  - Profils `web-chromium@1` (alias chrome, edge), `web-firefox@1`, `web-safari@1` et `conservative@1` ; un profil inconnu retombe sur le profil prudent. La déclaration du client ne peut que restreindre.
  - Les limites de qualité demandée et de politique à distance s'appliquent.
  - Testé par une table de cas et par des propriétés vérifiées sur 3 000 entrées aléatoires : déterminisme, une raison pour tout ce qui n'est pas direct, aucune déclaration ne peut élargir le profil.
- **Sessions de lecture** (migration 00013) : `POST /api/v1/playback/plan-preview`, `POST /api/v1/playback/sessions`, `GET` (qui renouvelle le jeton) et `DELETE`.
  - Seule la lecture directe est exécutée. Un plan qui demanderait un remux ou un transcodage répond `503 transcoder_unavailable` jusqu'à la phase 4.
- **Fichier** `GET /api/v1/media/s/{jeton}/file` :
  - jeton HMAC lié à la session, valable 4 h, qui ne sert plus dès l'arrêt ou l'expiration de la session ;
  - Range, `ETag`, `If-Range` ;
  - fichier ouvert par la racine confinée de la source ;
  - jamais de jeton dans les journaux.
- **Progression** `PUT …/progress` : idempotente (les événements anciens sont ignorés) ; reprise par compte (`ItemSummary.progress`, la dernière écriture gagne entre appareils) ; vue à 90 % (historique). Une session sans heartbeat passe `stalled` après 30 s, puis `expired` après 5 min.
- `PROTOFLIX_PLAYBACK_EXPERIMENTAL` (par défaut `true`) : les règles de compatibilité pas encore mesurées décident, faute de banc. Le plan l'indique (`support: experimental`).

### Corrigé — 2026-11-05

- Essai réel de TMDB avec une vraie clé (`docs/adr/0016-fournisseur-metadonnees.md`). Il a révélé trois défauts, corrigés :
  - un titre écrit sans apostrophe dans le nom de fichier (« d Amelie ») partait en validation au lieu d'être reconnu ;
  - des logos SVG, que le serveur refuse de servir, étaient retenus : seules les images servables le sont désormais ;
  - **file de jobs** : un job ponctuel d'un type récurrent (`metadata.match_all` lancé à l'activation du module) replanifiait le type en heurtant l'occurrence déjà prévue, son résultat n'était pas enregistré et il repartait après expiration de son lease. Seule l'occurrence récurrente se replanifie désormais.
- Tri par titre : « Alien », « Annie Hall » ou « Amélie » étaient rangés sans leur première lettre, comme si « A » était un article. Les clés de tri existantes sont recalculées une fois au démarrage.

### Vérifié en conditions réelles (lot 3a)

Dans le conteneur, avec un vrai fichier MP4 H.264/AAC :
- fichier servi identique octet pour octet ;
- `206 Partial Content` avec `Content-Range` ;
- ffprobe lit le film par l'URL de lecture (20 s) ;
- jeton falsifié refusé (403) ;
- reprise enregistrée à 7 s ;
- URL refusée après l'arrêt (409) ;
- jeton absent des journaux ;
- un MKV est refusé avec la raison `container_unsupported`.

### Ajouté — 2026-11-05 (lot 2f, recherche et corrections)

- **Recherche** `GET /api/v1/search` (ADR 0015, accepté), avec SQLite FTS5 (migration 00011) :
  - par titre, titre original et genre ; accents et casse ignorés ;
  - tous les mots requis, le dernier en préfixe (« dun par » trouve « Dune: Part Two ») ;
  - fragments d'au moins 3 caractères à l'intérieur des titres (« xpans » trouve « The Expanse ») ;
  - droits (bibliothèques, limite d'âge) appliqués dans la requête ; les opérateurs saisis sont du texte ordinaire ;
  - ordre stable et pagination par curseur.
- **Mesure** sur 50 000 œuvres, sur le poste de développement : P50 14 ms, P95 103 ms (`docs/testing/benchmarks/search/`).
- **Corrections manuelles** `PATCH /api/v1/admin/items/{id}` : titre, titre original, titre de tri, année, synopsis, classification et genres.
  - Chaque correction devient une valeur verrouillée, prioritaire sur les NFO, TMDB et le nom de fichier.
  - Un champ envoyé à `null` rend la main aux autres sources.
  - Elle s'applique aussi aux saisons et aux épisodes.
- Une œuvre en attente de validation le reste jusqu'à un choix ou une correction, même si de nouveaux fichiers arrivent.

### Modifié — 2026-11-05 (demande du porteur du projet)

- Mot de passe : la longueur minimale passe de 12 à **8 caractères**, sans règle de composition. Sont désormais refusés les mots de passe très courants (liste locale), les caractères répétés, les suites (`12345678`), les rangées de clavier (`azertyuiop`) et la partie locale de l'e-mail. Contrat mis à jour (`minLength: 8`).

### Ajouté — 2026-11-05 (lot 2e, modules et TMDB)

- **Modules activables** (ADR 0022, accepté) :
  - catalogue, états (désactivé, à configurer, erreur, indisponible, actif) et dépendances ;
  - réglages typés et validés, secrets chiffrés au repos et jamais relus ; `null` efface ;
  - vérification immédiate après un changement, événement `modules.updated` ;
  - API `/api/v1/modules` et `/api/v1/admin/modules`.
- **Client sortant** commun (`internal/platform/outbound`) : hôtes déclarés uniquement, adresses privées refusées après DNS (SSRF), pas de proxy d'environnement, redirections contrôlées, HTTPS seul, réponses limitées, requêtes espacées, clé jamais écrite dans les erreurs.
- **Module `metadata.tmdb`** (ADR 0016), avec la clé de l'administrateur :
  - recherche et score titre et année ; identifiants des NFO utilisés directement, IMDb et TVDB résolus ;
  - les cas ambigus vont dans une file de validation (`GET /api/v1/admin/catalog/review`, choix par `POST /api/v1/admin/items/{id}/match`) ;
  - titres, résumés, genres et classification (pays de la langue choisie), pour les saisons et les épisodes aussi ;
  - un nouvel épisode fait redemander la série ;
  - les NFO et les corrections manuelles restent prioritaires.
- **Images** : affiches, fonds, logos et vignettes d'épisodes, servis par `GET /api/v1/artwork/{id}` après contrôle des droits. Téléchargés au premier usage et mis en cache dans `PROTOFLIX_CACHE_DIR` (par défaut `DATA_DIR/cache`). Le SVG est refusé.
- Les classifications d'âge passent dans un paquet commun (`internal/catalog/rating`).
- **Vérifié en conditions réelles** depuis le conteneur : une fausse clé est refusée par le vrai TMDB (« Clé API refusée par TMDB »), et la clé n'apparaît pas en clair dans la base. Le reste du parcours TMDB est testé contre un faux serveur TMDB. **Pas encore validé avec une vraie clé.**

### Ajouté — 2026-11-05 (lot 2d, catalogue)

- Catalogue en couches (ADR 0014, accepté), migration 00009 :
  - une œuvre (film, série › saison › épisode, vidéo perso) a des éditions, chaque édition des versions, chaque version des fichiers ;
  - les métadonnées sont gardées par champ, avec leur source (`metadata_values`) ;
  - les identifiants TMDB, IMDb et TVDB sont conservés.
- Identification locale (`docs/media/naming.md`), par le job `catalog.identify` mis en file après chaque scan :
  - **films** : titre, année et édition tirés des noms de release et des dossiers « Titre (Année) » ;
  - **séries** : `S01E02` et `1x02`, dossiers de saison ;
  - **bonus** (bandes-annonces, échantillons) écartés du catalogue ;
  - **NFO** Kodi, Jellyfin, Radarr et Sonarr, traités comme des entrées hostiles ;
  - **copies identiques** regroupées dans une même version.
- Arbitrage des métadonnées : une valeur verrouillée l'emporte, puis manuel, puis NFO, puis fournisseur, puis nom de fichier.
- Classifications d'âge (FR, MPA, TV, FSK) ramenées aux paliers 0, 10, 12, 16 et 18. Une œuvre sans classification est masquée sous une limite d'âge.
- API `GET /api/v1/items`, `/items/{id}` et `/items/{id}/children` :
  - filtrées par les bibliothèques visibles et la limite d'âge du compte ; une œuvre invisible répond 404 ;
  - tris `added_desc`, `title_asc` (sans l'article) et `year_desc`, avec un curseur lié au tri ;
  - disponibilité `available`, `source_offline` ou `missing` ;
  - versions triées de la meilleure à la moins bonne ; libellés et badges (2160p, HDR10, Dolby Vision, Atmos, 5.1, 7.1) tirés de l'analyse uniquement ;
  - pistes détaillées, sans aucun chemin.
- Vérifié en conditions réelles dans le conteneur, avec 2 bibliothèques :
  - Dune : 2 versions et la classification « 12 » tirée du NFO ;
  - la bande-annonce est écartée ;
  - la série est rangée en saisons ;
  - un identifiant inconnu répond 404.

### Modifié — 2026-11-05 (demandes du front)

- Les jobs exposent `subject` : ce sur quoi ils portent, en identifiants publics uniquement. Pour un scan ou une analyse, c'est `{kind: "source", id, library_id}` ; pour un job global, `null`. Le front n'a plus à deviner la bibliothèque à partir du libellé. Migration 00008.
- `force` lève aussi la protection `empty_root`, pour le cas d'un dossier vraiment vidé. Même forcé, rien n'est supprimé tout de suite : les fichiers passent absents et retrouvent leur identité si le dossier revient (testé).

### Ajouté — 2026-11-05 (lot 2c, analyse des médias)

- `internal/mediaanalysis` : description technique d'un fichier indépendante de ffprobe. Elle comprend :
  - le conteneur, la durée et le débit ;
  - les pistes vidéo : codec, profil, définition, cadence exacte (`24000/1001`), profondeur, couleurs, HDR (`hdr10`, `hlg`, `dolby_vision` avec profil) ;
  - les pistes audio : canaux, disposition, fréquence ;
  - les sous-titres : texte ou image, forcés, pour malentendants ;
  - la langue et le titre des pistes, les chapitres.

  Ce qui n'est pas trouvé reste vide, jamais deviné. Une pochette intégrée n'est pas comptée comme piste vidéo.
- Adaptateur ffprobe confiné : le fichier est transmis comme descripteur, ffprobe ne voit aucun chemin et ne peut rien ouvrir d'autre. Délai et sorties bornés.
- Job `media.analyze` par source, mis en file après chaque scan terminé :
  - les résultats vont dans `media_analyses`, `media_streams` et `media_chapters` (migration 00007) ;
  - un fichier illisible est marqué `unreadable` et n'est plus retenté tant qu'il ne change pas ;
  - un résultat est ignoré si le fichier a changé pendant l'analyse ;
  - une nouvelle version du normaliseur relance l'analyse.
- `PROTOFLIX_FFPROBE_PATH` (par défaut le ffprobe à côté de ffmpeg, sinon celui du `PATH`). Sans ffprobe, les fichiers sont indexés sans analyse.
- Image de test `deploy/docker/test.Dockerfile` (Go 1.27 et FFmpeg 7.1.5 épinglé). Elle sert à `check.sh --full` pour des tests sur un corpus généré : h264/aac, HEVC 10 bits HDR10 et HLG, MKV multipiste avec sous-titres forcés et chapitres, fichiers corrompu et tronqué, lien hors source. Le profil Dolby Vision est vérifié sur une sortie ffprobe écrite à la main (pas d'encodeur libre).
- Vérifié en conditions réelles dans le conteneur : la création d'une bibliothèque lance le scan puis l'analyse. Deux fichiers sont analysés en 191 ms ; le fichier corrompu est marqué illisible.

### Ajouté — 2026-11-05 (lot 2b, scanner)

- Scanner des sources (`internal/scanner`) :
  - parcours confiné ; seuls les fichiers vidéo et audio sont indexés ;
  - ignorés : fichiers temporaires (`.part`, `.!qB`, `.crdownload`…), fichiers cachés, dossiers techniques des NAS (`@eaDir`, `#recycle`, `$RECYCLE.BIN`…).
- Fichiers en cours de copie mis en attente (« settling »), puis repris par un scan de suivi.
- Renommages et déplacements reconnus par taille et empreinte rapide : le fichier garde son identité. Les copies identiques ne sont jamais devinées.
- Un fichier absent passe en « missing » et n'est supprimé qu'après deux scans complets **et** 72 h d'absence. Une source hors ligne n'est jamais scannée. Une racine soudain vide ou une disparition massive interrompt le scan sans rien modifier, sauf scan forcé.
- Jobs `library.scan` (automatique à la création d'une bibliothèque et à l'ajout d'un dossier) et `library.scan_all` (réconciliation complète quotidienne) ; `POST /api/v1/libraries/{id}/scan` avec `kind` et `force`.
- Compteurs réels de fichiers et d'octets dans la vue admin des bibliothèques. Historique des exécutions dans `scan_runs`.

### Ajouté — 2026-11-05 (lot 2a, bibliothèques)

- `internal/storage` : accès en lecture seule confiné à la racine de chaque source par `os.Root`. Les chemins `..`, les chemins absolus et les liens symboliques sortants sont refusés. Les racines sont validées : chemin absolu, hors zones système, sans chevauchement avec `DATA_DIR` ni avec une autre source.
- Bibliothèques partagées (films, séries, musique, vidéos personnelles) et leurs sources. API `/api/v1/libraries` : liste, détail, création, renommage, suppression confirmée (`X-Confirm-Delete`), ajout et retrait de dossiers, test d'un dossier. Un compte ne voit que les bibliothèques de sa politique, sans aucun chemin.
- Sonde des sources toutes les 2 minutes (job `library.probe_sources`) : `online`, `unavailable`, `permission_denied` ou `io_error`, avec horodatage, détail et type de système de fichiers. Une source qui tombe ne fait rien supprimer (vérifié en conditions réelles).
- Droits par bibliothèque désormais enregistrés (`policy_libraries`) et validés.
- `internal/platform/fsinfo` : détection du système de fichiers, partagée par la base et les bibliothèques.

### Ajouté — 2026-11-05 (lot 1f, contrôles)

- `server/scripts/check.sh` : gofmt, go vet, staticcheck v0.8.2, tests, govulncheck v1.9.0 ; avec `--full`, en plus, tests `-race`, détection d'écart sqlc et validation du contrat OpenAPI.
- Test d'architecture (`internal/archtest`) : les règles de `domains.md` vérifiées sur le graphe d'imports réel.
- Test de couverture du contrat : toute route servie doit figurer dans `api/openapi.yaml`.
- Workflow GitHub Actions (`.github/workflows/server.yml`), écrit mais pas encore exécuté (pas de dépôt distant).

### Sécurité — 2026-11-05

- Chaîne d'outils Go épinglée en go1.27.3 : govulncheck signalait 13 vulnérabilités de la bibliothèque standard (net/http, HTTP/2, crypto/tls, crypto/x509, html/template, mime/multipart) dans go1.27.0, dont certaines atteignables par le serveur.
- `golang.org/x/net` v0.62.0. Reste une vulnérabilité signalée dans `golang.org/x/crypto` v0.58.0, non atteignable par notre code, corrigée seulement dans une version non publiée : à mettre à jour à la prochaine version.

### Ajouté — 2026-11-05 (lot 1e, jobs)

- File de jobs durable (ADR 0006, accepté) : mise en file idempotente, priorités, acquisition atomique, leases avec heartbeat, nouveaux essais avec backoff et jitter, `failed` / `dead_letter`, annulation (y compris en cours d'exécution), libération propre à l'arrêt, récupération des leases expirés, purge.
- Runner de workers via l'interface `jobs.Source` (ADR 0020) : concurrence par type, timeouts, progression, paniques rattrapées.
- Maintenance récurrente `maintenance.purge_jobs` (quotidienne).
- API `/api/v1/jobs` (liste paginée, détail, tentatives, relance, annulation) : l'admin voit tout, un compte seulement ses propres jobs.
- Flux SSE `/api/v1/events` filtré par compte, avec reprise par `Last-Event-ID`, `resync` et durée limitée à 15 min.
- Mesures : 1 625 jobs/s ; `kill -9` d'un worker sans perte de job (testé avec un vrai processus).
- `Retry-After` optionnel pour les erreurs de domaine des autres paquets.

### Ajouté — 2026-11-05 (lot 1d, identité)

- Comptes individuels (ADR 0009) : création du premier administrateur depuis le réseau local, invitations à usage unique (7 jours), rôles admin/adulte/enfant, droits par compte (limite d'âge, accès distant et qualité maximale à distance, code rapide, quota privé, téléchargements).
- Appareils et comptes mémorisés : une session par compte et appareil, verrouillage des autres comptes sur un appareil partagé, déverrouillage par mot de passe ou code rapide à 4 chiffres. Le code rapide est lié à l'appareil, supprimé après 5 échecs et refusé à distance par défaut.
- Jetons de session opaques avec rotation à chaque connexion ou déverrouillage ; seule leur empreinte SHA-256 est stockée. Mode `cookie` pour les navigateurs (préfixe `__Host-` en HTTPS) et mode `token` pour les clients natifs.
- Protection CSRF (origine autorisée et double soumission), limitation des tentatives en mémoire avec `Retry-After`, Argon2id aux paramètres OWASP avec au plus 4 hachages simultanés.
- Journal d'audit des actions d'administration.
- Endpoints : `/api/v1/setup`, `/auth/login`, `/auth/logout`, `/devices/current/accounts…`, `/me` (profil, mot de passe, code rapide, appareils), `/accounts` (admin), `/invitations` (admin) et `/invitations/by-code/{code}` (public).
- Configuration : `PROTOFLIX_LOCAL_NETWORKS`, `PROTOFLIX_ALLOWED_ORIGINS`.
- Erreurs de domaine génériques (`httpapi.CodedError`) pour les futurs paquets.

### Modifié — 2026-11-05 (contrat)

- Invitations publiques sous `/api/v1/invitations/by-code/{code}` ; révocation par identifiant `inv_…`. Ajout de `session_mode`, de `PUT /me/password` et de nouveaux codes d'erreur (`invalid_credentials`, `session_locked`, `setup_done`, `email_taken`, `device_unknown`, `csrf_rejected`).

### Décidé — 2026-11-05

- ADR 0017 accepté : BitTorrent et débridage inclus. Les torrents (`torrents_enabled`, activé par défaut une fois le module ouvert), le partage (`seeding_enabled`, désactivé par défaut, avec limites de ratio et de durée) et le port entrant (`incoming_port_enabled`, désactivé par défaut) sont des réglages d'administration. Nouveau code d'erreur `torrents_disabled`.

### Ajouté — 2026-11-05 (lot 1c, observabilité)

- OpenTelemetry v1.47.0 : métriques au format Prometheus et traces exportables en OTLP/HTTP (`PROTOFLIX_OTLP_ENDPOINT`, désactivé par défaut ; sans destination, aucun span n'est enregistré).
- Écoute d'administration `PROTOFLIX_ADMIN_ADDR` (désactivée par défaut) : `/metrics` et `/debug/pprof/`. Avertissement si elle n'est pas sur loopback.
- Métriques : durée des requêtes HTTP par motif de route (labels bornés, testé), requêtes en cours, attente et durée de l'écrivain SQLite, issues des transactions, connexions par pool, `protoflix_build_info`, métriques Go et processus.
- Span serveur par requête API, nommé par motif de route ; `traceparent` accepté seulement depuis un proxy de confiance.
- Journaux : `trace_id` et `span_id` ajoutés automatiquement ; le journal d'accès écrit la **route** et non plus le chemin brut (les futurs jetons de lecture n'y apparaîtront pas) ; durée en `duration_ms`.

### Ajouté — 2026-11-05 (lot 1b, persistance)

- Base SQLite embarquée (`modernc.org/sqlite` v1.61.1, SQLite 3.54.1) : WAL, un seul écrivain (`BEGIN IMMEDIATE`), un pool de lecture en `query_only`, tables `STRICT`.
- Verrou d'instance `DATA_DIR/protoflix.lock` : un seul coordinateur par répertoire de données, libéré par le système même après un arrêt brutal.
- Refus de démarrer si `DATA_DIR` est sur un système de fichiers réseau (Linux : NFS, SMB, CIFS, Ceph… ; Windows : lecteurs réseau et chemins UNC).
- Migrations `goose` v3.29.0 embarquées. Première migration : `server_instance`, `settings`. Une base neuve est initialisée automatiquement ; une base existante n'est migrée que par `protoflix migrate up` ou avec `PROTOFLIX_AUTO_MIGRATE=true`, après une sauvegarde vérifiée. Une base plus récente que le binaire est refusée.
- Commandes `migrate up|status` et `backup create|verify|restore` (la restauration conserve l'ancienne base).
- `/readyz` vérifie la base.
- Identifiants UUIDv7 et forme publique préfixée (ADR 0008).
- Requêtes typées générées par `sqlc` 1.31.1 (`server/scripts/sqlc.sh`).
- Banc pilote pur Go contre cgo (`docs/testing/benchmarks/sqlite-drivers/`).

### Modifié — 2026-11-05

- Image Docker : `PROTOFLIX_AUTO_MIGRATE=true` ; le répertoire de données est créé dans l'image avec le propriétaire `nonroot` (sans cela, un volume nommé n'était pas inscriptible).
- Le serveur vérifie au démarrage qu'il peut écrire dans `DATA_DIR`, avec un message explicite.
- Contrat : route de débridage pour les téléchargements (`route`, état `caching`, compte Mega-Debrid côté admin, réglages globaux, pause/reprise de toute une file) et bandes-annonces (`trailers` dans le détail d'une œuvre). ADR 0017 complété : le connecteur de débridage est soumis à validation humaine.

- **Base de données : SQLite embarqué au lieu de PostgreSQL** (ADR 0019, remplace 0004), pour une installation et des mises à jour sans base à administrer. ADR 0002, 0005, 0006, 0008, 0013 et 0015 révisés.
- Architecture coordinateur + workers distants optionnels via une API interne (ADR 0020).
- Contrat : `has_quick_code`, `last_device_name`, fiche technique par version, `next_episode_id`, `POST /api/v1/playback/plan-preview`.

### Ajouté — 2026-11-05

- Dossier d'architecture (phase 0) : vue d'ensemble, domaines, modèle de données, flux, feuille de route, risques (`docs/architecture/`).
- ADR 0001 à 0018 (`docs/adr/`), dont le modèle de comptes individuels (0009), le module Téléchargements (0017, validation humaine requise) et la bibliothèque privée (0018).
- Contrat OpenAPI 3.1 préliminaire (`api/openapi.yaml`) et conventions d'API (`docs/api/`).
- Documentation média, sécurité, exploitation et tests (`docs/media/`, `docs/security/`, `docs/operations/`, `docs/testing/`).
- Squelette du serveur Go (`server/`) : sous-commandes `serve`, `migrate` (non implémentée), `config check` et `version` ; configuration `PROTOFLIX_*` validée ; logs JSON ; erreurs `problem+json` ; `/livez`, `/readyz`, `/api/v1/server/info` ; arrêt gracieux.
- Déploiement : unité systemd durcie et Dockerfile distroless avec `compose.yaml` (`deploy/`), non testés en conditions réelles.
