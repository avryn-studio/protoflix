corrigé : « Connecter un appareil », la TV et le téléphone côte à côte, code inconnu expliqué

Le but : finir la V1. Chaque écran est passé au peigne fin, sur le vrai
serveur et sur un serveur neuf, avec quatre questions :

1. **Confort** : l'ergonomie est-elle parfaite (clavier, téléphone, erreurs, attente) ?
2. **Esthétique** : est-ce au niveau de ProtoFlix ?
3. **Mieux** : peut-on faire mieux ?
4. **Manques** : manque-t-il quelque chose, ou y a-t-il une incohérence ?

Ce qui relève d'une autre session (serveur, TV, mobile, site) lui est
transmis, et noté ici avec sa réponse.

## Méthode

- Chaque écran est vu sur ordinateur (1440 × 900), tablette (768) et téléphone (375).
- Il est vu dans tous ses états : vide, chargement, plein, erreur, refusé, en anglais.
- Il est vu pour chaque rôle concerné : administrateur, adulte, enfant.
- Sur le Pixel, la série Lost n'est jamais utilisée : c'est celle que regarde le propriétaire.
- Un serveur neuf jetable sert aux parcours de première fois. C'est un conteneur limité à 2 cœurs et 1 Go.
- Chaque défaut trouvé est corrigé, puis vérifié dans le navigateur, ou bien noté ici avec sa raison.

## Étapes

| # | Étape | Écrans | État |
|---|---|---|---|
| 1 | **Entrée** | installation, connexion (comptes de l'appareil, code rapide, mot de passe, autre compte), invitation, bienvenue, connecter une TV (`/appareil`), serveur injoignable, page introuvable, page en erreur, session expirée | faite (2026-11-29), sauf le mot de passe oublié |
| 2 | **Regarder** | accueil, films, séries, recherche, fiche titre (film, série, saison, épisode), personne, saga, lecteur (contrôles, pistes, qualité, chapitres, enchaînement, erreurs de lecture) | faite (2026-11-29) |
| 3 | **À soi** | ma liste, historique, téléchargements, ma bibliothèque, compte (profil, lecture, sous-titres, connexion, appareils, téléphone), liens entre serveurs | faite (2026-11-29) |
| 4 | **Musique et TV** | musique, album, liste de lecture, YouTube Music, TV en direct, écrans des modules (`/m/…`) | faite (2026-11-29) |
| 5 | **Gestion** | vue d'ensemble et premiers pas, lectures en cours, bibliothèques (assistant, sources de métadonnées), identifier, tâches, utilisateurs, serveur (identité, mises à jour, gardien des disques), modules (catalogue, fiche, réglages, studio) | faite (2026-11-29) |
| 6 | **Migration** | venir de Jellyfin ou d'Emby, de bout en bout, sur un serveur neuf | faite (2026-11-29), pour Jellyfin et pour Emby |
| 7 | **Partout** | navigation (rail, barre du téléphone, bulle de recherche, menu du compte), notifications, anglais, clavier et lecteur d'écran, mouvement réduit, chargements et erreurs, vocabulaire | faite (2026-11-29) |

## Constats

Chaque constat porte l'écran, la question (1 à 4), ce qui est vu, et ce qui est fait.

### Étape 1 — Entrée

Déjà fait le 2026-11-28 (commits `44475f55` et `491a95e1`) :

- installation : le code, les erreurs sous chaque champ, la version téléphone, l'onglet « Installation » ;
- les noms de disques traduits, et les pluriels ;
- la page « serveur injoignable » qui réessaie toute seule ;
- les premiers pas de l'administrateur ;
- côté serveur, `87970637` (Architecture) : le serveur répond dès son démarrage, et le code est écrit dans un fichier.

Revue du 2026-11-29, sur un serveur neuf (main `d47f1b27`) :

| # | Écran | Q | Constat | Suite |
|---|---|---|---|---|
| 1.1 | Connexion | 4 | **Aucun moyen de retrouver l'accès après un mot de passe oublié.** L'administrateur ne peut ni remettre le mot de passe d'un proche, ni lui créer un lien de connexion. Un administrateur qui oublie le sien perd la gestion du serveur : aucune commande `protoflix` ne le remet. | corrigé (ADR 0056, 9ecb0261) : « Mot de passe oublié ? » sur la page de connexion ; l’administrateur crée un code à usage unique (24 h) dans Utilisateurs › compte, à donner avec son lien ; l’administrateur qui a oublié le sien lance `protoflix account reset-password <email>` sur la machine (code de 30 min). Le nouveau mot de passe ferme les autres sessions. Essayé sur un serveur Linux jetable ; pas encore sur une installation paquet ou Docker compose. |
| 1.2 | Toutes | 1 | **Une session qui prend fin pendant l'usage ne ramène pas à la connexion.** Les pages affichent alors des états faux : « Tout fonctionne », « Le serveur ne publie pas encore les lectures en cours », « Lecture des bibliothèques… » sans fin. | corrigé : un refus 401 ramène à la connexion, avec un mot, puis à la page quittée |
| 1.3 | Connexion | 1 | Après un mauvais mot de passe, le curseur part sur l'adresse e-mail au lieu du mot de passe. « Identifiants incorrects » est un mot technique. | corrigé : mot de passe sélectionné ; « Mot de passe incorrect » ou « Adresse e-mail ou mot de passe incorrect » |
| 1.4 | Connexion | 4 | À la première visite, le titre est « Autre compte » alors qu'il n'y a aucun autre compte. Le nom du serveur n'apparaît nulle part. | corrigé : « Bienvenue · Connectez-vous à » et le nom du serveur |
| 1.5 | Connexion, installation, invitation | 1 | Aucun moyen d'afficher le mot de passe tapé. | corrigé : bouton œil sur chaque mot de passe |
| 1.6 | Connexion | 1 | « Gérer cet appareil » ne dit pas ce qu'il fait : il retire des comptes de la liste. | corrigé : « Retirer un compte » |
| 1.7 | Invitation | 2, 4 | La mise en page diffère de l'installation (carte au lieu de deux colonnes). Le mot de passe n'a pas de confirmation. Les libellés changent (« Prénom » contre « Prénom ou nom affiché », « 8 caractères minimum » contre « au moins »). Les erreurs ne s'affichent pas sous leur champ. L'avatar montre « ? » au départ. | corrigé : même écran que l’installation (composant commun), confirmation, erreurs sous les champs, rôle affiché |
| 1.8 | Invitation | 4 | Une invitation ouverte par quelqu'un déjà connecté n'est pas traitée. | corrigé : écran « Vous êtes déjà connecté », avec déconnexion ou retour |
| 1.9 | Titre introuvable | 2 | Page nue, sans le style de la page introuvable, et l'onglet dit seulement « ProtoFlix ». | corrigé : même page que la 404, onglet « Titre introuvable » |
| 1.10 | Connecter une TV | 2, 4 | Page nue, formulaire dans un coin. Elle ne dit ni où trouver l'application TV, ni où la TV affiche le code. Le téléphone se connecte ailleurs (dans le compte). | corrigé : « Connecter un appareil », la TV et le téléphone côte à côte, code inconnu expliqué |
| 1.11 | Installation | 3 | Le serveur prend le nom « ProtoFlix » sans qu'on le demande. Utile pour reconnaître son serveur, notamment avec les liens entre serveurs. | corrigé (serveur : session Admin V1, c0bd600f ; web ensuite). L’installation demande le « Nom du serveur », prérempli « ProtoFlix » ; laissé vide, le serveur garde « ProtoFlix ». Gestion du serveur › Serveur l’ouvre en premier, modifiable, avec les refus du serveur dits sous le champ. |

### Étape 2 — Regarder

Revue du 2026-11-29 sur le Pixel (catalogue réel, compte administrateur), sur ordinateur, puis sur téléphone (375 px) et tablette (768 px).

| # | Écran | Q | Constat | Suite |
|---|---|---|---|---|
| 2.1 | Accueil | 2 | Le bandeau du haut et « Sélection 4K » prenaient les titres les plus récents, même sans image : ils montraient alors des cases vides. | corrigé : ils ne prennent que des titres avec image, sauf si aucun n'en a |
| 2.2 | Lecteur, liste des épisodes | 2, 4 | Chaque épisode montrait la même image de la série au lieu de sa propre image. Un épisode commencé n'était pas signalé : sa barre de 1 % ne se voit pas. La page du titre, elle, dit « Reprendre ». | corrigé : image de l'épisode, et « Reprendre » comme sur la page du titre |
| 2.3 | Fiche titre | 4 | La barre qui suit le défilement disait « Lecture » quand le bouton du haut disait « Lecture : S1 Ép. 2 ». | corrigé : le même mot aux deux endroits |
| 2.4 | Accueil, Reprendre | 4 | « 1 min restantes ». | corrigé : « 1 min restante » |
| 2.5 | Films | 4 | Le même film présent dans deux bibliothèques du serveur (L'Odyssée, en HDR10 et en Dolby Vision) apparaît deux fois dans la liste. Venu d'un autre serveur, il n'apparaît qu'une fois. | corrigé côté serveur (session Catalogue, 4904d5a9) : une seule carte, l’autre version dans « Aussi » |
| 2.6 | Recherche | 4 | Chercher un acteur trouve ses titres, mais pas sa page : le serveur ne renvoie pas de personnes. | corrigé : le serveur renvoie les personnes (4904d5a9), le site les montre au-dessus des titres |
| 2.7 | Personne | 4 | Ni le rôle tenu dans chaque titre (personnage, créateur), ni biographie. | corrigé : rôle ou personnage au pied de chaque affiche, rôles, naissance, décès et biographie en tête |
| 2.8 | Saga | 3 | Seuls les titres présents sont listés, sans dire combien la saga en compte. | corrigé (choix du propriétaire) : toute la saga dans l’ordre de sortie, les films absents grisés, « 2 sur 6 dans vos bibliothèques » |
| 2.9 | Titres sans fiche | 2 | Un fichier non identifié garde son nom de fichier comme titre (« interstellar-4k-hdr10 »). | corrigé côté serveur (4904d5a9) : le nom du fichier est nettoyé |
| 2.10 | Recherche | 3 | Avant toute saisie, la page est vide. Elle pourrait proposer les genres ou les derniers ajouts. | corrigé (session Catalogue, b34c3162) : une phrase d’aide, « Parcourir par genre » (films puis séries, avec leur nombre) et « Ajoutés récemment » (titres avec affiche d’abord) |
| 2.11 | Téléphone, toutes les pages | 1, 2 | La barre du haut restait transparente au défilement : le texte et les boutons passaient sous le logo et les icônes, illisibles. | corrigé : la barre se voile dès que la page défile |
| 2.12 | Téléphone, lecteur | 2 | « Épisode suivant » chevauchait l'icône des épisodes, et « Son converti » passait sur deux lignes. | corrigé : icône seule (le mot reste pour les lecteurs d'écran), pastille sur une ligne |
| 2.13 | Téléphone, accueil | 2 | La ligne des premiers pas tassait sa phrase sur quatre lignes étroites. | corrigé : la phrase sur sa ligne, le lien dessous |
| 2.14 | Téléphone, Films et Séries | 2 | « Ajoutés récemment » était coupé, et le champ de filtre aussi. | corrigé : l'ordre se lit en entier, « Titre, genre » tient dans le champ |
| 2.15 | Lecteur | 1 | Une pause venue d'ailleurs (touche d'un casque, commandes du système, image dans l'image) laissait le bouton sur « Pause » : il fallait cliquer deux fois. | corrigé : le souhait du lecteur suit ce qui vient du dehors ; ses propres pauses (tampon de départ, fin, saut) n'en sont pas |
| 2.16 | Tablette, fiche titre | 2 | À 768 px, le dernier bouton rond (« Changer les images », administrateur) sortait de l'écran. | corrigé : la rangée passe à la ligne |

### Étape 3 — À soi

Revue du 2026-11-29 sur le Pixel (compte administrateur), sur ordinateur puis téléphone.

| # | Écran | Q | Constat | Suite |
|---|---|---|---|---|
| 3.1 | Ma liste | 2 | Liste vide : les filtres et le tri restaient affichés, tous à 0. | corrigé : affichés seulement quand la liste contient quelque chose |
| 3.2 | Historique | 4 | On ne peut retirer qu'en bloc (« Effacer l'historique »), pas une seule entrée : le serveur n'offre pas de retrait par entrée. | corrigé : le serveur retire une entrée (session Historique, f1c4a15c), et chaque ligne a sa croix « Retirer de l’historique ». Seul ce visionnage part : la position et la marque « vu » restent. |
| 3.3 | Téléchargements | 2 | « Tout mettre en pause » et « Tout reprendre » sans rien en cours ; « 0 o » restants ; la destination répète son nom (« Films · Films »). | corrigé : boutons seulement s'il y a quelque chose, « — » à zéro, le type seulement s'il diffère du nom |
| 3.4 | Ma bibliothèque | 4 | Quatre vidéos, et pourtant « 0 o sur 0 o » avec une jauge pleine et « plus d'espace ». | corrigé : pas de jauge sans espace, et le message dit que les fichiers restent mais que rien ne s'ajoute. L'usage compté à 0 o malgré les fichiers : serveur (Architecture) |
| 3.5 | Compte | 2 | « Voix renforcée » : l'interrupteur sous le texte, d'une autre couleur que les autres. | corrigé : à droite, aux couleurs du compte |
| 3.6 | Compte, appareils | 2, 3 | Les appareils montraient l'identifiant technique (« androidtv », « protoflix-web »), et une quinzaine d'entrées dont une douzaine de vieux Chrome, sans moyen de faire le ménage. | corrigé : le type en mots (« Application TV »…), les 6 plus récents puis « Afficher les autres », « Déconnecter les autres appareils » demandé deux fois |
| 3.7 | Liens entre serveurs | 3 | Page dense, l'avertissement de l'invitation est long. | corrigé (2026-11-29) : l'avertissement tient en une ligne et la solution la plus simple (« faites-vous inviter, et acceptez ici ») ; le reste est replié sous « Autres solutions ». Chapeaux de la page et des deux blocs raccourcis ; l'empreinte du serveur n'est plus coupée à un tiret. Vérifié sur ordinateur et téléphone |
| 3.8 | Téléphone, Téléchargements | 1, 2 | La page défilait de côté : la rangée du service, des comptes et des réglages ne passait pas à la ligne (534 px pour 375). | corrigé : la rangée passe à la ligne |
| 3.9 | Téléphone, Compte | 1, 2 | La page défilait de côté (441 px) : la colonne s'élargissait, et le choix des sous-titres (« Sourds et malentendants ») ne tenait pas. | corrigé : la colonne ne s'élargit plus, et un choix trop large défile en lui-même (toutes les pages qui l'utilisent) |
| 3.10 | Téléphone, Films et Séries | 1, 2 | La page défilait de côté (451 px) sur un serveur lié : « Tous les serveurs », le champ et l'ordre ne tenaient pas sur une ligne, depuis la correction 2.14. | corrigé : la rangée passe à la ligne |
| 3.11 | Compte | 2 | Le bloc des langues (« Langues du son », « Sous-titres ») est serré et sans séparateurs, contrairement aux réglages qui suivent. | corrigé : chaque bloc (son, sous-titres et leurs langues, voix renforcée) est une rangée de la page, avec son trait, son espace et la taille de titre des autres réglages |
| 3.12 | Fenêtre des rapports d'erreur | 1 | « Plus tard » la fait revenir à chaque page, et le rapport ne dit que « TypeError », sans message ni emplacement. | corrigé le 2026-11-29 (session Journaux, fdf11733) : « Plus tard » tient un jour sur l'appareil ; le rapport porte l'écran (route déclarée, /titre/{x}) et l'endroit du code (assets/…js:l:c, Fichier.kt:ligne) ; le message reste lisible dans Erreurs récentes, sur le serveur de l'admin, hors du rapport. Vérifié sur le Pixel par la session web |

### Étape 4 — Musique et TV

Revue du 2026-11-29 sur le Pixel (compte administrateur), sur ordinateur puis téléphone.

| # | Écran | Q | Constat | Suite |
|---|---|---|---|---|
| 4.1 | Musique | 2 | Un album sans année s'affiche « Ren · 0 », et une piste sans numéro « 0 ». | corrigé : l'année inconnue n'est pas écrite, la piste prend sa place dans la liste |
| 4.2 | Album, liste de lecture, page YouTube | 4 | L'onglet du navigateur gardait le titre de la page précédente (« Musique »). | corrigé : le nom de l'album, de la liste ou de la page |
| 4.3 | Écrans des modules | 2 | Chaque message portait un triangle d'alerte, même « Un compte YouTube est connecté » en vert. | corrigé : coche pour ce qui va bien, triangle pour ce qui alerte, « i » sinon |
| 4.4 | Barre de gauche | 4 | Une seconde entrée « YouTube Music », avec la même note de musique que « Musique », mène au réglage du compte YouTube (connexion Google), pas à la musique. Elle vient du manifeste du module (placement « nav », administrateurs). | corrigé (module 1.0.7, 6f37855d) : le compte YouTube n'est plus dans la barre ; son réglage est sur la page du module dans l'administration (nouvel emplacement de surface `settings`). Vérifié sur le Pixel. |
| 4.5 | Musique › YouTube Music | 1 | La page d'accueil YouTube Music met plus de 6 s à arriver (le serveur interroge YouTube). | corrigé (module 1.0.7, 6f37855d) : le dernier accueil est servi tout de suite et le suivant se dessine derrière (30 min, ou artistes changés) ; le module en dessine un dès son démarrage. Sur le Pixel : 0,19 s juste après l'installation, puis 0,03 s (14,4 s avant). |
| 4.6 | Téléphone, TV en direct | 1, 2 | L'heure coupée sur deux lignes, l'aide « ↑↓ pour zapper » sans clavier, les thèmes écrasés par la recherche (« TNT », « Gé… »), la note sur TF1 et M6 sous le bandeau, les heures du programme coupées. | corrigé : heure sur une ligne, aide cachée sans clavier, thèmes sur toute la largeur et recherche dessous, bandeau sous l'en-tête |
| 4.7 | TV en direct | 3 | Le bandeau « en direct » est un dégradé : il pourrait montrer l'image du programme, comme l'accueil. | corrigé : le guide donne des images en portrait (600 × 800) qui, étirées, devenaient un voile flou. L’image est maintenant montrée entière, en affiche, à gauche du titre, devant ce voile. Une image en paysage remplit toujours le bandeau. |

### Étape 5 — Gestion

Revue du 2026-11-29 sur le Pixel (compte administrateur), sur ordinateur puis téléphone.

| # | Écran | Q | Constat | Suite |
|---|---|---|---|---|
| 5.1 | Vue d'ensemble, Lectures | 4 | « Dernières lectures » dit « Transcodage » pour une lecture dont seule la piste son a été convertie ; le lecteur, lui, dit « Son converti ». L'historique ne dit pas si l'image a été gardée. | corrigé (serveur : c0bd600f, `video_kept`) : une lecture terminée dont l’image a été gardée dit « Son converti », comme le lecteur, dans la vue d’ensemble et dans Lectures |
| 5.2 | Vue d'ensemble, bibliothèques | 4 | « Musique · 23 titres » : pour la musique, un titre est un morceau (la page Musique compte 22 albums et 134 titres). | corrigé : « albums » pour la musique, « vidéos » pour les vidéos perso |
| 5.3 | Tâches, vue d'ensemble | 4 | « À traiter 50 » en rouge côté Tâches, « Aucun échec » côté vue d'ensemble : l'une comptait tous les échecs gardés, l'autre seulement les récents. La plupart étaient des scans d'hier refaits avec succès depuis. | corrigé : un échec qu'une réussite plus récente du même travail a rattrapé n'est plus à traiter, aux deux endroits (52 → 30 sur le Pixel) |
| 5.4 | Tâches | 4 | Les 29 échecs restants sont d'anciens téléchargements refusés (débrideur) : aucun moyen de les écarter. | corrigé (serveur : c0bd600f) : chaque échec a son bouton « Écarter », et « À traiter » propose « Écarter tous les échecs » après une question |
| 5.5 | Tâches | 2 | Un scan nommé par un dossier technique (« 01a1b13e… », l'espace privé d'un compte). | corrigé : « Scan incrémental de l’espace privé d’un compte ». Le nom du propriétaire demanderait que le serveur le donne avec la tâche. |
| 5.6 | Modules | 4 | « (raison : this kernel was built without Landlock) » en anglais dans une phrase française. | corrigé : « le noyau Linux de cette machine n’a pas Landlock », dans la liste et dans la fiche d’un module |
| 5.7 | Téléphone, Bibliothèques et Utilisateurs | 1, 2 | La page défilait de côté : les actions de l'en-tête ne passaient pas à la ligne (487 px), la grille des utilisateurs dépassait (378 px). | corrigé |
| 5.8 | Serveur | 4 | Nulle part où nommer le serveur (il reste « ProtoFlix »), lié à 1.11. | corrigé : voir 1.11 |
| 5.9 | Tâches | 4 | Un téléchargement et une copie pour un téléphone étaient rangés dans la famille « Analyse » (icône et nom sous le titre). | corrigé : « Téléchargement » et « Copie hors ligne », chacun avec son icône |

### Étape 6 — Migration

Revue du 2026-11-29 sur un ProtoFlix neuf et un Jellyfin 12.4 jetable, chacun dans un conteneur limité à 2 cœurs et 1 Go. Les deux voient les mêmes fichiers sous `/media` : un film, et une série de deux épisodes.

Dans Jellyfin, il y a deux utilisateurs :
- jfadmin, l'administrateur, a vu le film ;
- Hugo a vu l'épisode 2 et a l'épisode 1 en cours à 8 s.

Le parcours testé est celui d'un administrateur qui vient d'installer ProtoFlix, n'a encore aucune bibliothèque, et veut reprendre ce que chacun regardait. Il a été vu sur ordinateur, puis sur téléphone.

| # | Écran | Q | Constat | Suite |
|---|---|---|---|---|
| 6.1 | Accueil vide (administrateur) | 4 | Rien ne mène à la migration : la page n'est trouvable que dans la Gestion. | corrigé : « Vous venez de Jellyfin ou d'Emby ? Reprenez ce que chacun regardait », sous « Ajouter une bibliothèque » |
| 6.2 | Migration, Dossiers | 1 | Sur un serveur neuf, chaque dossier dit « Aucune bibliothèque ProtoFlix ici », sans rien proposer : il fallait aller créer les bibliothèques ailleurs, avec le même nom et le même chemin, puis revenir tout ressaisir. | corrigé : « Créer cette bibliothèque », avec le nom, le genre et les dossiers de Jellyfin. Ensuite, « scan en cours » et une invitation à relancer l'aperçu une fois le scan fini. Pour un genre que ProtoFlix ne connaît pas, un lien vers Bibliothèques. |
| 6.3 | Migration, Comptes | 1 | L'administrateur de Jellyfin restait sur « Ne pas reprendre » : sous un autre nom, il ne trouvait pas le compte de celui qui migre. On lisait alors « rien ne serait importé ». | corrigé : quand Jellyfin n'a qu'un administrateur et qu'aucun utilisateur ne pointe déjà vers le compte courant, ce compte lui est proposé (« proposé : votre compte »), et un autre choix l'emporte |
| 6.4 | Migration | 1 | **La page plantait** (« Cette page s'est arrêtée en cours de route ») dès que tout trouvait sa correspondance : le serveur envoie `unmatched: null` au lieu d'une liste vide. | corrigé côté web : le rapport est complété à la réception, avec un test. À dire aussi au serveur (Architecture), car le contrat promet une liste. |
| 6.5 | Migration, Importer | 1 | Après « Importer », rien ne changeait près du bouton : le résultat s'écrivait en haut de la page, hors de vue. | corrigé : « Import terminé », avec ce qui a été écrit et gardé, aussi à côté du bouton (`role="status"`) |
| 6.6 | Migration, Comptes | 4 | « Ceux qui n'en ont pas encore sont laissés de côté », sans dire comment leur en donner un. | corrigé : « Invitez-les depuis Utilisateurs, puis relancez l'aperçu une fois leur compte créé », tant qu'un utilisateur reste sans compte |
| 6.7 | Migration, Dossiers | 3 | Les deux boutons « Créer cette bibliothèque » portaient le même nom pour un lecteur d'écran. | corrigé : « Créer la bibliothèque « Films » » |
| 6.8 | Migration, erreurs | 4 | Avec « Emby » choisi devant un serveur Jellyfin, le message dit « Emby refuse cette clé d'API ». Cela fait chercher une autre clé au lieu de changer de source. | corrigé : avant d'envoyer la clé, le serveur lit `/System/Info/Public` (public sur les deux ; Jellyfin dit `ProductName` « Jellyfin Server », Emby n'en a pas et a une version 4.x) et répond `source_is_jellyfin` ou `source_is_emby`. La page dit « Ce serveur est un Jellyfin, pas un Emby : choisissez Jellyfin comme source », avec « Choisir Jellyfin et relancer » (et l'inverse) |
| 6.9 | Migration, Comptes | 2 | « Favoris 0 sur 0 » sur chaque ligne : des zéros sans information. | corrigé : seuls les comptes non nuls sont montrés ; sans rien, « Rien de vu, rien en cours, aucun favori » |
| 6.10 | Migration, Comptes | 1 | La liste des comptes n'était lue qu'à l'ouverture de la page. Un compte créé ensuite (invitation acceptée) restait hors des choix : le serveur rattachait bien Hugo par son nom, mais la page affichait « Ne pas reprendre ». | corrigé : la liste est relue à chaque aperçu |
| 6.11 | Migration, textes | 4 | « Chaque utilisateur de Emby », « Lecture de Emby… ». | corrigé : « d'Emby » (l'élision devant une voyelle) |

**Vérifié de bout en bout :**
- Créer les deux bibliothèques depuis la page : elles sont scannées en quelques secondes.
- Relancer l'aperçu : 4 titres sur 4 sont trouvés par leur chemin.
- Premier import, pour jfadmin vers Camille : 1 état de lecture et 1 lecture dans l'historique. « Le Test » est vu, à la date de Jellyfin.
- Un compte Hugo est créé par invitation. Il est trouvé par son nom.
- Second import : 2 états écrits pour Hugo, et les 2 de Camille gardés, rien en double. Hugo a l'épisode 2 vu et l'épisode 1 « à reprendre » à 8 s, comme dans Jellyfin.
- Erreurs : chaque refus a sa phrase.
  - Mauvaise clé : `source_unauthorized`.
  - Port fermé : `source_unreachable`.
  - Autre serveur : `source_unexpected`.
  - Adresse sans `http://` : `bad_request`.
- Téléphone (375) : rien ne déborde.

**Emby 4.10.2**, le même jour, sur un ProtoFlix neuf, avec les mêmes fichiers. Un administrateur a vu le film ; Hugo a vu l'épisode 1 et a l'épisode 2 en cours à 8 s. Résultats :
- Bibliothèques créées depuis la page, puis 4 titres sur 4 trouvés par leur chemin.
- L'administrateur d'Emby est proposé au compte courant, et Hugo est trouvé par son nom.
- Import : 3 états de lecture. « Le Test » est vu pour Camille. Hugo a l'épisode 1 vu et l'épisode 2 « à reprendre » à 8 s, comme dans Emby.
- Pas d'entrée d'historique : Emby ne donne pas de date de lecture à ce qu'on marque « vu » à la main (`PlayCount` 0). Une vraie lecture en a une.

**Pas essayé :**
- Un Jellyfin qui voit les fichiers sous un autre chemin : les réécritures proposées.
- Une grosse bibliothèque.

### Étape 7 — Partout

Revue du 2026-11-29 :
- sur le Pixel, avec le compte administrateur ;
- sur le ProtoFlix jetable, avec le compte Hugo (adulte), passé en anglais.

Elle a été faite sur ordinateur et sur téléphone, au clavier, et avec des réponses du serveur ralenties de 4 s.

| # | Écran | Q | Constat | Suite |
|---|---|---|---|---|
| 7.1 | Rail | 1 | « Musique » et « YouTube Music » ont la même icône (une note) : on ne les distingue qu'au survol. L'icône d'un module vient de la liste fixe du contrat (`x-icons`). | corrigé autrement (session YouTube Music, ADR 0058, 31331cc5) : un module dessine ses propres icônes ; YouTube Music 1.0.6 a un disque, distinct de la note de Musique. Vérifié dans le rail du Pixel. |
| 7.2 | Menu du compte, notifications | 1 | Après Échap, le focus tombait sur la page entière : au clavier, on repartait du début. | corrigé : le focus revient au bouton qui a ouvert la bulle |
| 7.3 | Bulle de recherche | 1 | Le même défaut après Échap. | corrigé, de la même façon |
| 7.4 | Barre du téléphone | 1 | Avec 9 entrées, la dernière (YouTube Music) est entièrement hors de l'écran, et rien ne dit que la barre défile. | corrigé : le bord s'estompe là où il reste des entrées, à droite puis à gauche, et rien quand tout tient |
| 7.5 | Notifications | 4 | Sans aucune notification, « Tout marquer comme lu » et le choix « Toutes / Non lues » restaient affichés (comme Ma liste en 3.x). | corrigé : ils n'apparaissent qu'avec des notifications |
| 7.6 | Anglais | 4 | L'historique disait « S1 · Ep. 2 », le reste du site « S1 · E1 ». | corrigé : « E » partout |
| 7.7 | Vocabulaire | 4 | Deux messages renvoyaient à « Administration › Utilisateurs » et « Administration › Serveur ». Ce menu s'appelle « Gestion du serveur » partout ailleurs (rail, menu du compte, onglets). | corrigé : « Gestion du serveur › … », en anglais « Server admin › … » |
| 7.8 | Chargements | 1, 2 | Huit pages restaient entièrement noires le temps de la réponse : fiche, accueil, musique, album, liste de lecture, YouTube, Ma bibliothèque, lecteur. L'onglet gardait le nom de la page d'avant (« Connecter un appareil » sur une fiche). | corrigé : une seule pièce partagée (`PageLoading`). Elle n'affiche rien pendant 350 ms, puis la forme de la page : bandeau, pochette et lignes, grille, ou anneau pour le lecteur. L'onglet dit « Chargement… » quand le titre vient des données. |
| 7.9 | Introuvables | 4 | Un album, une liste de lecture ou une lecture introuvables affichaient un titre nu ; l'onglet restait sur l'ancienne page. La fiche, elle, avait la page « introuvable » du site. | corrigé : la même page partout, avec son titre dans l'onglet et, pour la musique, « Retour à la musique » |
| 7.10 | Mouvement réduit | 1 | Les cartes du gardien des disques glissaient encore avec le mouvement réduit demandé. C'est le seul fichier animé qui ne le respectait pas. | corrigé |
| 7.11 | Barre du téléphone | 1 | Des icônes sans mots, sur un écran sans survol. Films (clap), Séries (télé), TV en direct (ondes) et Ma bibliothèque (dossier) ne se reconnaissent qu'à l'icône. Un mot sous chaque icône est l'usage des barres de téléphone, mais il ferait défiler la barre davantage. | décidé par le propriétaire (2026-11-29) : icônes seules, sans mots |
| 7.12 | Menu du compte | 3 | « Préférences de lecture » mène au même endroit que « Compte et préférences », en haut de la page. | corrigé : il ouvre la page du compte au bloc Lecture (`/compte#lecture`) |

**Vérifié sans défaut :**
- Les bulles d'aide du rail.
- Le raccourci `/` de la recherche.
- L'ordre du clavier sur l'accueil, avec un anneau visible sur chaque élément.
- Une seule `h1` et un seul `main` par page, aucune image sans `alt`, aucun bouton sans nom (huit pages).
- Le carrousel de l'accueil, qui s'arrête de lui-même avec le mouvement réduit.
- L'anglais des pages de tous les jours : ce qui reste en français, ce sont les données (titres de films et d'épisodes).

**Pas fait :**
- ~~Les pages de gestion en anglais : il faudrait un administrateur de test en anglais.~~ Fait le 2026-12-10 (V2, interface web), voir 7.13 à 7.16.
- Un vrai lecteur d'écran (NVDA) : seule la structure a été lue. Le 2026-12-10, l'arbre d'accessibilité (ce que lit NVDA) a été audité page par page ; NVDA lui-même n'est pas installé sur la tour.

#### Suite du 2026-12-10 : la gestion en anglais, l'arbre d'accessibilité

Sur un serveur jetable local, avec un administrateur créé en anglais : les onze pages de gestion, plus l’installation et la connexion, passées au crible d'un script. Il cherche le français restant à l'écran et dans les attributs, et dans l'arbre d'accessibilité : les champs sans étiquette, les commandes sans nom, les images sans `alt`, les sauts de titres, les dialogues et jauges sans nom, les identifiants en double, les `aria-*` qui pointent dans le vide.

| # | Écran | Q | Constat | Suite |
|---|---|---|---|---|
| 7.13 | Modules, Bibliothèques (sources) | 4 | En anglais, les textes que le serveur écrit pour ses modules intégrés restaient en français : l'économiseur d'écran, les archives et MusicBrainz entiers, ainsi que, pour tous, les adresses jointes et leur raison, les dossiers écrits et les choix d'un réglage. | corrigé : le dictionnaire des modules couvre ces modules, et `translateModule` traduit les adresses (par hôte), les dossiers et les choix (par valeur) |
| 7.14 | Serveur › Stockage | 4 | Les cinq dossiers du serveur (« Base de données et réglages »…) et leurs notes restaient en français. | corrigé : nommés par leur identifiant dans le dictionnaire |
| 7.15 | Connexion, premier compte, invitation, mot de passe oublié | 1 | Ni `main` ni `h1` sur l'écran de connexion : un lecteur d'écran ne pouvait pas sauter au contenu. Les pastilles de couleur s'annonçaient « Couleur #e0645a ». | corrigé : `main` sur les quatre pages d'entrée, le nom de la personne en `h1` et « Connexion » en `h2` ; les couleurs ont un nom (« Couleur corail ») |
| 7.16 | Gardien, erreurs récentes | 1 | Les jauges du gardien n'avaient pas de nom ; les erreurs repliées pointaient `aria-controls` vers un panneau absent. | corrigé |
| 7.17 | Bibliothèques (TMDB) | 4 | En anglais, les choix de langue des fiches TMDB restaient « Français (France) », « Français (Canada) ». | corrigé : traduits par valeur dans le dictionnaire des modules |
| 7.18 | Utilisateurs, Mon compte | 1 | Trois listes déroulantes sans nom : la qualité à distance (Utilisateurs et Mon compte) et l'espace privé (Utilisateurs). | corrigé : `aria-label` repris du libellé de la ligne |
| 7.19 | Serveur, Mon compte, Connexion | 1 | Le nom « Français », écrit dans sa langue, n'était pas marqué comme français : lu avec l'accent anglais. | corrigé : `lang` sur l'option (`Segmented`) |

**Vérifié sans défaut :** une seule `h1` et un seul `main` par page, aucune commande ni aucun champ sans nom, aucun saut de titre, sur les onze pages de gestion et sur l’accueil, les films, le compte et Ma bibliothèque. Les tâches, la vue d'ensemble, les utilisateurs, la migration, le gardien et les erreurs étaient déjà entièrement en anglais.

**Test à chaque changement (2026-12-10, accord du propriétaire) :** `web/e2e/anglais-accessibilite.e2e.ts` (`npm run e2e:audit`, job `audit` de `.github/workflows/web.yml`). Il passe en anglais un administrateur du serveur jetable des tests de bout en bout, puis parcourt les onze pages de gestion, Mon compte et la page de chaque module. Il échoue sur du français restant (hors données : titres, noms de bibliothèques) et sur ce qui gêne un lecteur d'écran : pas un seul `main`, pas de `h1`, une commande ou une jauge sans nom, une image sans `alt`, une référence ARIA vers un identifiant absent. Sa première passe a trouvé 7.17 à 7.19.

**Reste :** une écoute réelle avec NVDA (il faut l'installer sur la tour).
