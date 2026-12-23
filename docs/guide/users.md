# Les comptes de la maison

Chaque personne de la maison a son propre compte : sa liste, sa reprise, son historique et ses réglages. Ce guide est pour l'administrateur : inviter quelqu'un, choisir ce que chaque compte peut voir et faire, régler les limites des enfants, dépanner un mot de passe oublié, et savoir ce que chacun voit des autres. Les règles exactes et leurs raisons sont dans la [spécification des comptes et des droits](../security/authn-authz.md).

Tout se passe dans **Gestion du serveur**, page **Utilisateurs** (menu du compte, en haut à droite).

![Page Utilisateurs : liste des comptes à gauche, droits du compte choisi à droite, une invitation en attente](../captures/comptes-utilisateurs.webp "La page Utilisateurs")

## Trois sortes de comptes

| Rôle | Ce qu'il peut faire |
|---|---|
| **Admin** | Tout ce que fait un adulte, plus la gestion du serveur : bibliothèques, comptes et droits, invitations, tâches, modules. |
| **Adulte** | Regarder les bibliothèques qui lui sont ouvertes, selon ses droits ; gérer son compte, ses appareils et sa bibliothèque privée. |
| **Enfant** | Comme un adulte, avec toujours une limite d'âge, et sans la TV en direct sauf si vous l'ouvrez. |

Il n'y a pas de profils sous un compte : une personne, un compte, avec sa propre adresse e-mail et son mot de passe.

Le rôle se change en haut des droits du compte, sous **Rôle**. Le seul administrateur du serveur ne peut pas perdre son rôle : il en faut toujours un.

### Le compte maître

Le compte qui a créé le serveur porte la mention **Compte maître**. Lui seul peut modifier le compte d'un autre administrateur (rôle, droits, mot de passe, double authentification, désactivation). Un autre administrateur voit ces comptes, mais ne peut pas les changer. Chaque administrateur garde la main sur son propre compte, et sur tous les comptes adultes et enfants.

## Inviter quelqu'un

Il n'y a pas d'inscription libre : un compte naît d'une invitation.

1. **Inviter quelqu'un**, en haut de la page (ou **Nouvelle**, dans la section **Invitations**).
2. Écrivez un **Nom ou adresse e-mail** : c'est un repère pour vous, la personne choisira son adresse elle-même.
3. Choisissez **Adulte** ou **Enfant**, puis **Créer le lien**.
4. **Copier le lien** et envoyez-le comme vous voulez.

![Formulaire d'invitation ouvert, et une invitation créée avec son bouton Copier le lien](../captures/comptes-invitation.webp "Créer une invitation")

Ce qu'il faut savoir :

- Le lien sert **une fois**, pendant **7 jours**. La liste dit combien de jours il reste.
- Le lien n'est montré **qu'à sa création**. Ensuite, l'invitation affiche **Lien déjà affiché** : révoquez-la (la croix) et créez-en une autre.
- Une invitation ne crée que des comptes adultes ou enfants. Pour un autre administrateur, invitez un adulte, puis changez son **Rôle**.
- Le lien reprend l'adresse par laquelle vous ouvrez ProtoFlix. Si c'est une adresse de la maison (`192.168.…`, `localhost`…), il ne marchera que chez vous, et certains téléphones le refusent. La page vous le signale. Pour un lien qui marche partout, activez le module **Accueil des proches** et indiquez l'**Adresse publique du serveur**.

### Partager l'invitation avec un QR code

Avec le module **Accueil des proches** (page **Modules**), chaque nouvelle invitation a un bouton **Partager** : un message prêt à envoyer, avec le lien et votre **Mot d'accueil**, et un QR code que la personne scanne avec son téléphone. **Copier le message** le met dans le presse-papiers.

## Ce que la personne voit en arrivant

En ouvrant le lien, la personne voit le nom du serveur et le type de compte proposé. Elle remplit son nom, son adresse e-mail et son mot de passe, puis **Rejoindre**. Son compte est créé et elle est connectée.

![Page d'invitation : Créez votre compte, avec les champs et le bouton Rejoindre](../captures/comptes-rejoindre.webp "La page d'une invitation, côté invité")

- Si le navigateur est déjà connecté à un autre compte, la page le dit et propose **Se déconnecter et créer le compte**. L'autre compte reste intact.
- Un lien expiré, révoqué ou déjà utilisé affiche **Invitation introuvable**.
- Avec le module **Accueil des proches**, la personne arrive sur une page **Bienvenue !** : elle mesure sa connexion, puis suit les étapes pour son appareil (TV, téléphone, ordinateur). Le débit mesuré s'affiche ensuite sous son nom dans votre liste, pour régler sa qualité au mieux.

## Régler les droits d'un compte

Choisissez un compte dans la liste : ses droits s'affichent à droite. Chaque changement s'applique tout de suite, sans bouton à valider.

Un compte invité commence avec toutes les bibliothèques, l'accès à distance en qualité d'origine et le code rapide permis. Les téléchargements, les copies sur le téléphone et l'espace privé sont fermés. Un enfant commence en plus avec la limite **−10 ans** et sans TV en direct.

### Bibliothèques

Touchez une bibliothèque pour l'ouvrir ou la fermer à ce compte. Une bibliothèque fermée n'existe pas pour lui : ni dans les listes, ni dans la recherche.

### Contrôle parental

**Limite d'âge** : **Tous publics**, **−10 ans**, **−12 ans**, **−16 ans** ou **Sans limite**. Les titres au-delà n'apparaissent pas, même en recherche. Un titre dont la classification n'est pas connue est caché dès qu'une limite est posée. Un enfant a toujours une limite : **Sans limite** ne lui est pas proposé.

Passer un compte en **Enfant** lui pose la limite **−10 ans**, coupe son accès à distance et sa TV en direct. Vous pouvez ensuite ajuster.

**TV en direct** : les chaînes n'ont pas de classification, la limite d'âge ne s'y applique pas. C'est pourquoi elle est fermée par défaut pour un enfant.

### Hors du domicile

**Autoriser l'accès à distance** permet de regarder depuis l'extérieur de votre réseau. **Qualité maximale** plafonne alors la qualité à distance (**Original**, 1080p, 720p ou 480p). C'est le serveur qui l'applique, pas l'appareil.

### Ma bibliothèque

Chaque compte peut avoir un espace privé pour ses photos, vidéos et musique. Vous fixez l'**Espace alloué** (**Aucun** par défaut), pas le contenu : vous ne le voyez pas.

Avec l'application Android, les nouvelles photos du téléphone peuvent s'y copier toutes seules : **Ma bibliothèque** → **Sauvegarde des photos**, puis choisissez les albums. Rien n'est supprimé du téléphone.

### Connexion et téléchargements

- **Autoriser le code rapide** : 4 chiffres au lieu du mot de passe, choisis par la personne sur chacun de ses appareils. Il ne sert qu'à la maison, et après 5 erreurs le mot de passe est demandé.
- **Autoriser les téléchargements** : lancer des téléchargements vers le serveur, si le module **Téléchargements** est activé.
- **Garder des titres sur son téléphone** : pour regarder sans réseau dans l'application mobile. Une copie quitte le serveur : c'est fermé par défaut.

## Mot de passe oublié

Il n'y a pas d'e-mail de récupération : un code à usage unique en tient lieu.

### Pour un membre

1. Dans les droits de son compte, section **Mot de passe oublié**, **Créer un code**.
2. La page affiche un **Code** et un **Lien**, valables 24 heures. **Copier le message** et envoyez-le à la personne.
3. Elle ouvre le lien, ou va sur la page de connexion, **Mot de passe oublié ?**, et saisit le **Code reçu**.
4. Elle choisit un nouveau mot de passe, puis **Enregistrer et se connecter**.

Le code n'est montré qu'une fois ; en créer un autre remplace le premier. Ses autres appareils devront se reconnecter, et ses codes rapides sont effacés.

![Section Mot de passe oublié d'un compte, avec le code, le lien et le bouton Copier le message](../captures/comptes-mot-de-passe-oublie.webp "Un code pour un mot de passe oublié")

### Pour l'administrateur

Votre propre compte n'a pas cette section. Sur la machine du serveur, lancez la commande avec votre adresse e-mail :

- `sudo protoflix account reset-password votre@adresse`
- ou, avec Docker : `docker compose exec server protoflix account reset-password votre@adresse`

Elle affiche un code et le lien de la page où l'utiliser. Ce code vaut 30 minutes.

## Double authentification

Chacun peut l'activer pour son compte, dans **Mon compte**, section **Connexion**, **Double authentification**. Elle n'est jamais obligatoire. Une connexion par mot de passe demande alors aussi le code à 6 chiffres d'une application d'authentification. Quand le serveur répond depuis Internet, la **Vue d'ensemble** vous conseille de l'activer sur votre compte.

Si une personne a perdu son téléphone et ses codes de secours, ouvrez son compte et **Retirer la double authentification** : son mot de passe suffira de nouveau, et elle pourra la réactiver.

Un administrateur entré avec son code rapide doit redonner son mot de passe pour ouvrir la gestion : le menu affiche **Mot de passe demandé**, puis la page **Confirmez votre mot de passe**, **Ouvrir la gestion**.

## Désactiver un compte

En bas des droits d'un compte, **Désactiver ce compte**, puis **Désactiver**. Ses sessions sont fermées tout de suite ; sa liste, son historique et ses fichiers sont conservés. **Réactiver** le rouvre. Vous ne pouvez désactiver ni votre propre compte, ni le dernier administrateur.

La page ne supprime pas de compte : elle le désactive.

## Ce que chacun voit des autres

- **Privé à chaque compte** : « Ma liste », la reprise, les préférences de lecture, la bibliothèque privée et les appareils. Les autres comptes n'en voient rien, l'administrateur non plus. La page **Utilisateurs** règle des droits : elle ne montre pas ce que la personne regarde.
- **Ce que l'administrateur voit** : le nom, l'adresse e-mail, quand le compte a servi pour la dernière fois et sur quel appareil, le nombre de bibliothèques ouvertes.
- **L'historique des lectures** est l'exception : dans **Lectures en cours**, la section **Dernières lectures** dit qui a regardé quoi, sur quel appareil et quand. Vous y réglez combien de temps il est gardé (**Conserver**), et pouvez l'effacer avec **Vider l'historique**. Les lectures en cours y montrent aussi qui regarde quoi ; un fichier de la bibliothèque privée y reste masqué.
- **Sur un appareil partagé**, l'écran **Qui se connecte ?** montre le nom et la couleur des comptes déjà utilisés sur cet appareil, jamais leur adresse.

Chacun déconnecte ses propres appareils dans **Mon compte**, section **Appareils connectés**. L'administrateur ne peut pas déconnecter un appareil d'un autre compte : il peut désactiver le compte, ce qui ferme toutes ses sessions.

Une limite honnête : qui a la machine du serveur (son disque, ses sauvegardes) peut lire ces données. La confidentialité protège des autres comptes et de l'administrateur passant par ProtoFlix, pas de la personne qui tient la machine.
