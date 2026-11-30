# ADR 0046 — Connexion : un nom d'utilisateur, des comptes à choisir, des codes QR qui se confirment

- **Statut** : Proposé, le 2026-11-10. Choix de l'utilisateur pris le même jour (voir « Décisions de l'utilisateur »). La modale du QR (étape 1) est faite ; le reste attend son accord pour être construit.
- **Date** : 2026-11-10
- **Modifie** : ADR 0009 (l'e-mail n'est plus l'identifiant de connexion), ADR 0033 (connexion du téléphone).

## Contexte

L'utilisateur, le 2026-11-10 : « Au moment où on scanne un code QR pour la connexion, il y a un message de confirmation. Il faudrait le faire sous forme de popup / modale […]. Il faudrait peut-être retirer la connexion par email, et faire comme Jellyfin avec un utilisateur. »

### Ce qui existe aujourd'hui

**Serveur** (`internal/identity`, routes dans `transport/httpapi`).

- Un compte a un e-mail unique, qui est **son seul identifiant de connexion** (`accounts.email_normalized`, migration `00002_identity.sql`). Le serveur **n'envoie aucun courriel** : l'e-mail n'est ni vérifié, ni utilisé pour une réinitialisation. Il ne sert qu'à taper quelque chose de unique.
- `POST /auth/login` (e-mail + mot de passe), `GET /devices/current/accounts` (comptes mémorisés sur l'appareil), `POST /devices/current/accounts/{id}/unlock` (mot de passe ou code rapide), appairage par code (`/auth/pairings`, approuvé par `POST /me/pairings`), lien de connexion par QR (`/me/sign-in-links`, échangé par `/auth/sign-in-links/redeem`), invitations (`/invitations/by-code/{code}/accept`, qui demande nom, e-mail, mot de passe).
- **Aucune réinitialisation de mot de passe**, ni par l'administrateur ni par une commande (« pas encore implémenté » dans l'ADR 0009). Un mot de passe oublié bloque le compte ; un administrateur qui oublie le sien bloque le serveur.
- Bonnes bases à garder : limitation par IP et par identifiant, hachage brûlé pour un compte inconnu (pas d'oracle de temps), accès distant par compte, réseau local ou distant connu à chaque requête (`Network`).

**Web** (`features/auth/LoginPage.tsx`).

- « Qui se connecte ? » montre **seulement les comptes déjà utilisés dans ce navigateur**, puis code rapide ou mot de passe. C'est déjà le geste de Jellyfin, mais un navigateur neuf saute directement au formulaire « Autre compte » : adresse e-mail + mot de passe.
- `/appareil` : saisir le code d'une TV (prérempli si on arrive par son QR), puis « Connecter ».
- Compte → « Connecter un téléphone » : montre un QR `protoflix://signin?server=…&token=…` valable 2 minutes.
- Invitation : nom, e-mail, mot de passe, couleur.

**Téléphone** (`apps/mobile/.../screens/SignIn.kt`).

1. Serveur : serveurs trouvés sur le réseau, ou adresse tapée (suggestion `:8096`, aucun port ajouté).
2. Comptes mémorisés sur ce téléphone, sinon e-mail + mot de passe. L'écran du mot de passe empile cinq commandes : « Se connecter », « Scanner un code QR » et son explication, « Se connecter avec un code », « Changer de serveur ».
3. **La confirmation après le scan** (`SignIn.kt:589-602`) : le bouton « Scanner un code QR » se change, **au milieu de la page**, en un encadré « Se connecter au serveur http://… ? », avec en rouge « Ce n'est pas le serveur choisi… » s'il diffère, puis « Se connecter » et « Annuler ». Il ressemble au reste de la page ; on ne voit pas qu'une question attend une réponse, et l'adresse brute ne dit rien à la plupart des gens.
4. Pas de lien profond : le QR scanné avec l'appareil photo du système ne mène nulle part.

**TV** (`apps/tv/.../ui/screens/SignIn.kt`, `Pairing.kt`).

1. Serveur : trouvés ou adresse (`:8097` ajouté si absent).
2. « Qui regarde ? » avec les comptes mémorisés, sinon l'appairage par défaut : un QR vers `{serveur}/appareil?code=…` et « Scannez ce code avec un téléphone déjà connecté à ProtoFlix ». Ou e-mail + mot de passe tapés à la télécommande.

### Ce qui gêne

1. **L'e-mail est un mot de passe de plus à retenir**, sans rien apporter : pas de courriel, pas de réinitialisation. Un enfant doit avoir une adresse. Taper une adresse à la télécommande est pénible.
2. **On ne voit pas qui a un compte** sur un appareil neuf : il faut connaître l'adresse exacte saisie à l'invitation.
3. **Personne ne peut récupérer un mot de passe oublié.**
4. **La confirmation du QR se perd dans la page** (ci-dessus).
5. **Le QR de la TV ne marche pas avec l'application du téléphone.** La TV dit « scannez avec un téléphone connecté », mais l'application n'a ni scanner une fois connectée ni approbation d'appairage ; son scanner de connexion répond « ce code QR ne connecte pas à ProtoFlix ». Seul l'appareil photo du système marche, en ouvrant `/appareil` dans le navigateur. L'ADR 0033 annonçait pourtant cette approbation.
6. **Deux QR en sens opposés** sous le même bouton « Scanner un code QR » : le téléphone lit celui du web pour **se** connecter, la TV en montre un pour **qu'on la** connecte.
7. **Incohérences** : port suggéré `:8096` sur le téléphone, ajouté `:8097` sur la TV ; méthode par défaut code sur la TV, mot de passe sur le téléphone ; « Se connecter avec un code » / « Utiliser un code » ; code rapide bloqué sans bascule vers le mot de passe sur la TV.
8. **Session expirée en silence** : un 401 renvoie à la connexion sans un mot, sur les deux applications.

### Le modèle de Jellyfin

- Chaque utilisateur a un **nom** (unique) et un mot de passe **facultatif**.
- L'écran de connexion montre les **utilisateurs publics** en tuiles (`GET /Users/Public`) ; une case par compte, « Masquer cet utilisateur des écrans de connexion », le retire. « Connexion manuelle » demande le nom.
- **Quick Connect** : l'appareil montre un code, un utilisateur connecté l'approuve. ProtoFlix a déjà l'équivalent (appairage).
- **Mot de passe oublié** : depuis le réseau local seulement, Jellyfin écrit un fichier contenant un code PIN dans son dossier de configuration ; qui peut lire ce fichier réinitialise le compte.
- Les limites connues : la liste publique donne les noms à qui ouvre la page depuis Internet (énumération des comptes), et un compte sans mot de passe exposé à distance est ouvert à tous. *(Comportements de Jellyfin 10.10 à revérifier sur la version actuelle avant de s'y référer dans l'interface.)*

## Décision proposée

### 1. Un nom d'utilisateur à la place de l'e-mail

- `accounts.username` : unique sans tenir compte de la casse, 2 à 32 caractères (lettres, chiffres, `.`, `-`, `_`, espaces internes refusés), choisi à l'invitation ou à la création, modifiable par l'administrateur. Le **nom affiché** (`display_name`) reste libre et sert aux tuiles.
- `POST /auth/login` prend `{ username, password }`. La limitation par identifiant et le hachage brûlé pour un nom inconnu restent identiques.
- **L'e-mail disparaît de la connexion.** Il reste un champ **facultatif** du profil, un moyen de contact, jamais un identifiant : `email` devient nullable, l'unicité ne porte plus que sur les adresses renseignées. L'invitation et le premier compte ne le demandent plus ; chacun peut l'ajouter dans son compte.
- Les comptes du site protoflix.club (ADR 0045) ne sont pas concernés : ils gardent leur adresse, qui y sert vraiment.

### 2. « Qui regarde ? » partout, avec tous les comptes du foyer

- `GET /api/v1/auth/accounts` (sans session) : les comptes **actifs et non masqués**, avec nom affiché, couleur, avatar et la façon de s'ouvrir (mot de passe, aucun). Ni rôle, ni nom d'utilisateur, ni e-mail.
- **Depuis le réseau local** : la liste complète. **Depuis Internet** : une liste vide, sauf les comptes mémorisés sur l'appareil (point ouvert B). Un serveur exposé ne donne donc pas ses noms à n'importe qui.
- Un réglage par compte, « Masquer de l'écran de connexion » (non coché par défaut), dans `account_policies`.
- Les trois écrans (web, téléphone, TV) deviennent identiques : tuiles → toucher une tuile → code rapide s'il est réglé sur cet appareil, sinon mot de passe, sinon entrée directe. Une tuile « Autre compte » demande le **nom d'utilisateur** et le mot de passe.
- Une connexion par tuile se fait par `account_id` + secret ; la limitation par compte s'applique.

### 3. Comptes sans mot de passe (point ouvert C)

Proposition : permis, mais **seulement pour un compte sans accès distant**. Le serveur refuse alors toute ouverture qui ne vient pas du réseau local, et refuse d'accorder l'accès distant à un compte sans mot de passe. Pratique pour un enfant devant la TV du salon.

### 4. Retrouver un compte

- **Par l'administrateur** : « Réinitialiser le mot de passe » dans la page des comptes. Le serveur crée un **lien de réinitialisation** à usage unique, valable 24 h, montré en lien et en QR, comme une invitation. La personne choisit un nouveau mot de passe ; ses sessions sont fermées.
- **Pour l'administrateur lui-même** : `protoflix admin reset-password <nom>` sur la machine du serveur, qui écrit un lien du même genre. C'est l'équivalent du fichier PIN de Jellyfin : celui qui a la main sur la machine a déjà tout.

### 5. Créer un compte sans invitation

En plus de l'invitation, l'administrateur peut **créer un compte directement** : nom, rôle, mot de passe (ou aucun si l'accès distant est coupé). Utile pour la famille dans la même pièce. L'invitation reste le chemin pour quelqu'un au loin ; elle propose le nom d'utilisateur à partir du nom donné par l'administrateur, modifiable.

### 6. Codes QR : une seule logique, une vraie confirmation

- **Confirmation en modale.** Après un scan, une feuille modale (« bottom sheet » au téléphone, dialogue au web) prend l'écran : avatar et nom du compte, nom du serveur (pas son adresse brute, montrée en petit), ce que l'action fait en une phrase, « Se connecter » en bouton principal, « Annuler ». L'avertissement « autre serveur » y figure en bandeau. Le serveur ajoute au lien échangé de quoi l'afficher : `GET /auth/sign-in-links/preview?token=…` donne nom du compte et du serveur sans consommer le lien.
- **Le téléphone approuve la TV.** Une fois connecté, l'application a un bouton « Connecter une TV » (scanner) : lire le QR de la TV ouvre la même modale, « Connecter la TV du salon à votre compte ? », puis appelle `POST /me/pairings`. Le serveur renvoie le nom de l'appareil en attente (`GET /me/pairings/{code}` sans l'approuver) pour l'afficher avant.
- **Un seul scanner qui reconnaît le code.** Sur l'écran de connexion comme dans l'application connectée, le scanner reconnaît un lien de connexion (`protoflix://signin`) comme un code de TV (`…/appareil?code=`) et ouvre la bonne modale. Le libellé dit ce qu'on vise : « Scanner le code affiché sur l'ordinateur ou la TV ».
- **Lien profond** `protoflix://` déclaré sur Android : un QR lu avec l'appareil photo ouvre l'application. Sur le web, `/appareil` montre la même confirmation que la modale.

### 7. Petites remises en ordre

- Un seul port par défaut suggéré et ajouté (celui du serveur, 8096).
- Mêmes libellés partout (« Utiliser un code », « Autre compte », « Utiliser le mot de passe »).
- Code rapide bloqué : bascule vers le mot de passe sur la TV comme sur le téléphone.
- Session expirée : un message « Votre session a pris fin, reconnectez-vous » sur l'écran de connexion.

### 8. Migration des comptes existants

- Migration SQL : `username` ajouté et rempli à partir de la **partie locale de l'e-mail** (`marie@exemple.fr` → `marie`), nettoyée, avec un suffixe `-2`, `-3` en cas de doublon ; contrainte d'unicité ensuite.
- Pendant **une version**, `POST /auth/login` accepte encore une adresse e-mail dans le champ (reconnue par `@`), pour ne bloquer personne. Ensuite, le nom seul.
- Les sessions et les comptes mémorisés ne changent pas : la plupart des gens passent par leur tuile et ne verront jamais leur nom d'utilisateur. L'administrateur le voit et peut le changer.
- La migration depuis Jellyfin (ADR 0031) y gagne : le nom de l'utilisateur Jellyfin devient directement le nom d'utilisateur proposé.

### Sécurité

| Risque | Mesure |
|---|---|
| Énumération des comptes depuis Internet | liste vide à distance (point B), réponses et temps identiques pour un nom inconnu |
| Deviner un mot de passe | limitation existante, par IP, par (nom, IP) et par compte |
| Compte sans mot de passe | réseau local seulement, accès distant impossible |
| Lien de réinitialisation intercepté | usage unique, 24 h, seul son hachage est gardé, sessions fermées après usage |
| QR de connexion lu par un tiers | inchangé : 2 min, usage unique, au plus 4 en attente par compte ; la modale montre à quel compte on se connecte |
| Faux QR vers un autre serveur | bandeau d'avertissement dans la modale |

## Alternatives écartées

- **Garder l'e-mail comme identifiant** et ne faire que les tuiles : l'e-mail resterait un identifiant sans usage, sans réinitialisation.
- **Liste publique partout, comme Jellyfin** : donne les noms des comptes d'un serveur exposé à Internet. Possible par un réglage serveur si l'utilisateur le veut (point B).
- **Réinitialisation par courriel** : demanderait un serveur de courriel sur chaque installation domestique ; trop de configuration pour un foyer.

## Ordre de réalisation proposé

1. **La modale de confirmation du QR** sur le téléphone (petit changement, indépendant du reste).
2. Le téléphone approuve la TV (scanner connecté, modale, `GET /me/pairings/{code}`), lien profond.
3. Serveur : `username`, migration, `/auth/accounts`, masquage, connexion par nom, réinitialisation (lien et commande), création directe, comptes sans mot de passe.
4. Web, téléphone, TV : tuiles partout, formulaires sans e-mail, invitations, page des comptes.
5. Remises en ordre (port, libellés, session expirée), puis retrait de l'e-mail dans `POST /auth/login` à la version suivante.

## Points ouverts (à trancher par l'utilisateur)

- **A. L'e-mail** : retiré complètement, ou gardé comme champ facultatif de contact (non utilisé pour se connecter) ?
- **B. La liste des comptes** : réseau local seulement (proposé), partout comme Jellyfin, ou seulement les comptes déjà utilisés sur l'appareil (comme aujourd'hui) ?
- **C. Comptes sans mot de passe** : permis pour les comptes sans accès distant (proposé), ou jamais ?
- **D. La modale du QR** : la faire tout de suite, à part, avant le reste ?

## Décisions de l'utilisateur (2026-11-10)

- **A.** L'e-mail est **gardé, facultatif**, comme contact ; il ne sert plus à se connecter.
- **B.** Tous les comptes non masqués **sur le réseau local seulement** ; à distance, les comptes déjà utilisés sur l'appareil et la saisie du nom.
- **C.** Comptes sans mot de passe **permis, sans accès distant**.
- **D.** La modale **tout de suite**, à part.

## État

- **Étape 1 faite (2026-11-10)** : sur le téléphone, la question après le scan d'un QR de connexion est une fenêtre modale (`ScanConfirm`, `apps/mobile/.../screens/SignIn.kt`) : icône, « Se connecter à ce serveur ? », l'hôte du serveur dans une pastille (sans `http://`), ce que fait le code en une phrase, l'avertissement « autre serveur » en bandeau rouge, « Se connecter » et « Annuler ». Elle reste ouverte, le bouton tournant, jusqu'à la réponse du serveur ; un refus la ferme et la raison s'affiche sous le bouton de scan. Le retour système et une touche hors de la fenêtre l'annulent. Le nom du compte n'y figure pas encore : il demande `GET /auth/sign-in-links/preview` (étape 2). Essayée le 2026-11-10 sur le Pixel 9 Pro (build de débogage, serveur de test local) : modale affichée par-dessus l'écran, bandeau « autre serveur » présent, « Se connecter » aboutit à l'accueil du serveur du code. Le chemin d'un refus (code expiré ou déjà utilisé) n'a pas été rejoué.
- Étapes 2 à 5 : non commencées.
