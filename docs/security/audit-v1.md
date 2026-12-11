# Audit de sécurité et d'optimisation avant la V1

Ouvert le 2026-11-29. Ce document fixe **ce qui sera contrôlé**, zone par zone, avant
que l'audit lui-même commence. Il succède à la revue du 2026-11-07
(`review-2026-11-07.md`), qui ne portait que sur le serveur : celle-ci couvre aussi le
web, le téléphone et la TV, les services du projet, et l'optimisation.

## Méthode

- **Une zone à la fois**, dans l'ordre du tableau. Une zone est close quand chacun de ses
  points porte un verdict.
- **Chaque point est vu sur les quatre côtés** : serveur, web, téléphone (`apps/mobile`,
  `apps/mobile-android`, `apps/core`), TV (`apps/tv`, `apps/core`). Un côté sans objet est
  écrit « sans objet », avec la raison.
- **Preuve exigée** : lecture du code avec `fichier:ligne`, puis, quand c'est possible, une
  attaque ou une mesure réelle. Un point non vérifié en vrai le dit.
- **Où tester** : un serveur neuf jetable dans un conteneur limité (2 cœurs, 1 Go) pour les
  attaques et les premiers démarrages ; le Pixel (`protoflix-test`) en lecture seulement,
  sans la série Lost ; les mesures lourdes sur Zetta ou les bancs, jamais pendant une autre
  mesure. Chaque mesure va dans `engine/ffmpeg/README.md` ou dans ce document, avec ses
  conditions.
- **Verdicts** : ✅ sain · ⚠️ défaut (gravité) · 📝 risque accepté, avec la raison et qui
  l'a accepté · ⏳ à reprendre.
- **Gravité** : *critique* (prise de compte ou du serveur à distance sans compte) ·
  *élevée* (un compte obtient ce qui ne lui revient pas, ou le serveur tombe) ·
  *moyenne* (exige une position particulière ou un réglage de l'administrateur) ·
  *faible* (défense en profondeur).
- **Chaque défaut** est corrigé avec un test qui échoue sur l'ancien code, ou noté ici avec
  sa raison. Les risques déjà acceptés en novembre sont revus, pas rouverts d'office.
- **Optimisation** : chaque zone a ses points de mesure. Les cibles sont le Pixel 6 (battre
  Jellyfin modifié), le N100, Zetta (sans AVX) et une TV d'entrée de gamme.

## Zones et ordre

| # | Zone | Pourquoi à ce rang | État |
|---|---|---|---|
| 1 | **Utilisateurs** : comptes, connexion, sessions, appareils, droits | La porte d'entrée ; libre de la session FFmpeg | auditée le 2026-11-29 : 10 défauts corrigés, 5 décisions prises |
| 2 | **Surface HTTP** : routes, entrées, erreurs, en-têtes, flux SSE, limites | Ce que voit un inconnu sur Internet | auditée le 2026-11-29 : 8 défauts corrigés, dont un élevé ; 6 points ouverts |
| 3 | **Fichiers et bibliothèque** : scanner, chemins, envois, archives, rangement, gardien | Écrit et lit sur les disques du foyer | auditée le 2026-11-29 : 7 défauts corrigés ; 6 points ouverts |
| 4 | **Requêtes sortantes** : métadonnées, TV en direct, téléchargements, sous-titres, YouTube Music | SSRF et données hostiles reçues | auditée le 2026-11-29 : 5 défauts corrigés, 5 confiés au module YouTube Music ; 4 points ouverts |
| 5 | **Modules** : protocole, isolation, surfaces, dépôt signé, soumissions | Code tiers dans le serveur | auditée le 2026-11-29 : 8 défauts corrigés, 1 confié au web et à la TV ; 1 décision attendue |
| 6 | **Entre serveurs et à distance** : liens entre serveurs, point de rendez-vous, workers distants, relais de notifications, téléphone télécommande | Nouveau en novembre, jamais revu | auditée le 2026-11-30 : 17 défauts corrigés (1 haute), 4 confiés à la TV et au téléphone ; 1 décision attendue ; relais et pfmeet redéployés le 2026-11-30 |
| 7 | **Données et vie privée** : base, secrets, journaux, remontée d'erreurs, stockage sur les appareils, export et suppression | Ce qui fuit si tout le reste tient | auditée le 2026-11-30 : 11 défauts corrigés, 4 confiés à la TV, au téléphone et au web ; 1 décision attendue ; pfclub à redéployer |
| 8 | **Mises à jour et chaîne d'approvisionnement** : signatures, dépôt, image Docker, APK, dépendances | Une clé perdue touche tous les serveurs | auditée le 2026-11-30 : 5 défauts corrigés, 3 confiés au téléphone et à la TV ; **clé racine à mettre hors ligne** ; govulncheck à passer |
| 9 | **Services du projet** : site et comptes du site, relais, rendez-vous, mises à jour sur l'OVH | Exposés en permanence, à notre nom | auditée le 2026-11-30 (code, configuration, hôte en lecture seule) : 8 défauts corrigés ; **API d'administration de Caddy ouverte en local** ; pfclub et unité d'index déployés le 2026-11-30 |
| 10 | **Déploiement** : systemd, Docker, réglages par défaut, TLS et proxy, premier démarrage | Ce que l'administrateur reçoit tel quel | auditée le 2026-11-30 : 7 défauts corrigés (1 haute) ; **HTTP depuis l'extérieur et mises à jour par défaut : décisions attendues** ; unités à essayer sur un banc |
| 11 | **Lecture et livraison** : jetons de lecture, Direct Play, HLS, sous-titres, images, hors-ligne | Touche le moteur : après la session FFmpeg | auditée le 2026-11-30 : 4 défauts corrigés, 2 confiés au web et au téléphone ; 1 décision attendue (copies gardées) |
| 12 | **Moteur FFmpeg** : isolation, fichiers hostiles, patchs maison, ressources | Session Architecture en cours sur FFmpeg | relue le 2026-11-30 : 1 haute et 6 moyennes **corrigées par la session Architecture** ; son des applications isolé ; vieux décodeurs gardés et durcis (93 cibles fuzzées, eba7b660) ; veille quotidienne active sur OVH |
| 13 | **Performance transversale** : base, mémoire, démarrage, bundle web, TV et téléphone modestes | Mesures sur machines calmes | relue le 2026-11-30 : 6 corrigés (2 critiques), 4 confiés aux clients ; **mesures à 50 000 titres à faire sur Zetta** |

Tous les points sont établis ci-dessous. Avant d'auditer une zone, ses points sont
relus sur le code du moment et complétés si le code a bougé.

Lecture des points : **S** serveur · **W** web · **M** téléphone · **T** TV.
« Opt. » marque un point d'optimisation.

---

## Zone 1 — Utilisateurs

Inventaire fait sur le code du 2026-11-29. Les « pistes » sont des endroits qui
semblent fragiles à la lecture rapide : **aucune n'est encore un constat**. L'audit les
confirme ou les écarte, avec la preuve.

### 1.1 Comptes et rôles

Rôles administrateur, adulte, enfant ; `Policy` par compte (`identity/types.go:83`).

- S : dernier administrateur protégé, suppression de soi refusée, enfant toujours limité
  en âge et sans TV en direct (`identity/admin.go:119-187`) ; changement de rôle d'un compte
  connecté appliqué à la requête suivante (rôle relu dans `Authenticate`,
  `identity/service.go:426`) ; suppression avec `X-Confirm-Delete` qui efface vraiment tout.
- S : un administrateur peut-il prendre le compte d'un autre administrateur ? Piste :
  `POST /accounts/{id}/password-resets` vise aussi un administrateur
  (`identity/passwordreset.go:147`) ; décider si c'est voulu.
- W/M/T : un écran d'administration n'est jamais la seule barrière (le serveur refuse) ; un
  enfant ne voit pas les entrées qu'il ne peut pas ouvrir.

### 1.2 Mots de passe

- S : Argon2id 19 Mio, t=2, p=1 (`identity/password.go:25`), quatre calculs à la fois
  (`service.go:93`), rehachage à la connexion, hachage factice pour un courriel inconnu.
  Contrôler : temps de réponse égal (compte connu ou non, mesuré), longueur 8 à 256 et
  liste locale de mots de passe courants, octets nuls et Unicode, file d'attente quand les
  quatre places sont prises (risque de novembre).
- S : changement de mot de passe : sessions des autres appareils, codes rapides, liens et
  jumelages en attente, notifications.
- W/M/T : aucun mot de passe gardé ni journalisé ; champ masqué ; gestionnaire de mots de
  passe accepté (`autocomplete` sur le web, `autofillHints` sur Android).
- **Opt.** Temps d'une connexion sur le Pixel 6, sur Zetta et sur le N100 ; effet de quatre
  connexions simultanées sur une lecture en cours.

### 1.3 Sessions et jetons

32 octets aléatoires, seul le SHA-256 est gardé ; une session par compte et appareil ;
30 jours d'inactivité, 180 jours au plus (`service.go:31`) ; pas de jeton de
renouvellement.

- S : jeton refusé après verrouillage, révocation, désactivation, suppression ; course entre
  révocation et requête en cours ; « se déconnecter » ne fait que verrouiller,
  `forget=true` révoque : vérifier ce qu'un jeton verrouillé permet encore.
- S : ménage. Piste : sessions, appareils et `audit_events` jamais purgés ;
  `devices.revoked_at` lu mais jamais écrit.
- S : un administrateur peut-il voir et fermer les sessions d'un autre compte ? Piste : pas
  de route pour les appareils d'un autre compte (`/admin/sessions*` à relire).
- W : 401 → `/me` relu puis « session terminée » (`web/src/lib/api.ts:43-46`) ; aucune
  donnée du compte précédent ne reste affichée.
- M : 401 → session effacée (`apps/mobile/.../ui/Load.kt:82`, `Session.kt:124-129`) ; jeton
  envoyé seulement à l'origine de la session (`Session.kt:86-89`).
- T : 401 → `signedOut()` partout où l'API est appelée (`AppRoot.kt:170`, `Nav.kt:198`,
  `RemoteHub.kt:121`), y compris le service de télécommande en arrière-plan.
- **Opt.** Coût de `Authenticate` par requête (lectures SQL, écriture de dernière
  utilisation une fois par minute) mesuré sur une page d'accueil et pendant une lecture HLS.

### 1.4 Cookies et CSRF (web)

- S : `__Host-` et `Secure` seulement si le serveur voit HTTPS (`auth.go:34-43`). Piste : le
  nom sans préfixe est aussi accepté en HTTPS (`auth.go:110`), ce qui rouvre l'injection de
  cookie depuis un sous-domaine. SameSite=Lax ; cookie d'appareil 400 jours.
- S : CSRF par double cookie et contrôle d'origine (`auth.go:186-246`). Piste : tout en-tête
  `Authorization: Bearer`, même faux, saute le contrôle ; vérifier qu'une requête au cookie
  ne peut pas porter un faux Bearer qui la fait passer.
- S : pas de CORS (aucun `Access-Control-*`) : confirmer que c'est voulu et que
  `AllowedOrigins` ne l'ouvre pas en pratique.
- W : chaque `fetch` écrit à la main porte bien `X-CSRF-Token` (`studio/api.ts:74`,
  `mylibrary/uploads.ts:186`, `player/nextUp.ts:60`, `serverPlayback.ts:411`,
  `drops.ts:238`, `moduleStore.ts:56`) ; aucune écriture en `GET`.
- M/T : les requêtes sans jeton envoient une origine acceptée (`core/api/Api.kt:158-173`) ;
  le contrôle d'origine ne casse pas une connexion depuis la TV.

### 1.5 Code rapide

4 chiffres, Argon2id, lié au compte et à l'appareil, effacé après 5 échecs
(`service.go:532-573`), refusé à distance sauf `quick_code_remote`.

- S : une session ouverte par code rapide n'administre pas (`types.go:180`). **Piste
  prioritaire** : cette session peut créer un lien de connexion (`POST /me/sign-in-links`)
  ou approuver un jumelage (`POST /me/pairings`), et la session ainsi ouverte ailleurs n'est
  pas marquée « code rapide » (`ActivateSession` dans `queries/identity.sql`) : un
  administrateur pris par son code rapide donnerait ses pleins droits sur un autre
  appareil. Même question pour `SetQuickCode` (`service.go:780`) et pour le changement de
  courriel.
- S : 5 échecs comptés de façon durable, l'appareil lui-même ne peut-il pas en changer
  (nouveau secret d'appareil = nouveau compteur ?) ; expiration à 90 jours prévue par la
  doc, absente.
- W/M/T : la saisie du code n'est proposée que pour un compte de cet appareil ; la TV
  n'accepte pas un code tapé depuis le téléphone télécommande pour un autre compte.

### 1.6 Entrer sans mot de passe

- **Premier démarrage** (`POST /api/v1/setup`) : réseau local + code de 8 caractères écrit
  dans `data/setup-code`, renouvelé à chaque démarrage (`internal/app/app.go:267-300`) ;
  essais limités par adresse ; droits du fichier ; ce que `GET /server/info` révèle.
  W seul concerné ; M/T : sans objet (à confirmer : M et T refusent-ils proprement un
  serveur neuf ?).
- **Invitation** : 18 octets, haché, 7 jours, usage unique (`admin.go:311`). Piste : la
  recherche par code ne compte pas les essais en cours (`admin.go:369`). W et M
  (`screens/Invite.kt:94-156`) ; T : sans objet.
- **Jumelage d'une TV ou d'un téléphone** (`/appareil`) : 8 caractères sur 31, 10 min, en
  mémoire, 8 en attente par adresse, 256 au total (`identity/pairing.go:21-30`). Contrôler :
  entropie face aux essais permis, réserve de 256 remplissable par un inconnu (déni de
  service), l'écran d'approbation dit quel appareil et d'où, le jeton d'attente ne fuit pas.
  W approuve (`PairPage.tsx:31`) ; T et M affichent le code (`tv/.../Pairing.kt:64-139`,
  `mobile/.../SignIn.kt:444-496`).
- **Lien de connexion par QR** : 32 octets, 2 min, usage unique, 4 par compte, 1 024 au
  total (`signinlink.go:20-26`). W fabrique le QR `protoflix://signin?server=…&token=…`
  (`lib/phoneSignIn.ts:10-12`) ; M le lit avec écran de confirmation
  (`SignIn.kt:505-656`). Pistes : un serveur en `http://` est accepté
  (`SignIn.kt:518`) ; le QR photographié par quelqu'un d'autre ; ADR 0046 (confirmation)
  proposé, non construit.
- **Mot de passe oublié (ADR 0056)** : code donné par l'administrateur, 12 caractères,
  24 h ; code de ligne de commande dont le SHA-256 est écrit dans `data/password-reset`.
  Pistes : fichier en 0644, SHA-256 sans sel (`passwordreset.go:33-45`, `119-143`) ; le code
  passe par le fragment d'adresse puis est effacé (`PasswordResetPage.tsx:30-47`) : vérifier
  qu'il ne part ni dans `Referer` ni dans les journaux. W seul ; M/T : dire où aller.

### 1.7 Limitation et verrouillage

`identity.Throttle` en mémoire (`identity/throttle.go`) : 5 échecs gratuits en 15 min
(50 pour une clé de compte), puis 30 s doublées jusqu'à 15 min, 10 000 clés au plus.

- S : chaque flux a ses clés (connexion, déverrouillage, mot de passe, premier démarrage,
  lien, réinitialisation, jumelage, invitation) : tableau complet avec un test d'attaque
  par flux, en rafale parallèle comme en novembre.
- S : pistes : au-delà de 10 000 clés, `prune` efface des entrées au hasard, donc des
  blocages ; tout est perdu au redémarrage ; les réserves de jumelage, de liens et de
  réinitialisations peuvent être remplies.
- S : un inconnu peut-il bloquer le propriétaire d'un compte (50 échecs sur la clé de
  compte) ? Mesurer ce qu'il lui en coûte.
- W/M/T : un blocage s'affiche avec son délai, sans dire si le compte existe.

### 1.8 Droits par compte

Bibliothèques et âge dans le SQL du catalogue (`catalog/browse.go:343`, recherche, musique,
personnel, liens entre serveurs), TV en direct (`livetv/service.go:195`), téléchargements,
hors-ligne (`offline/offline.go:189`), qualité à distance (`playback/session.go:322`),
lecteur de musique (`app/musicplayer.go:29`), quota privé.

- S : pour chaque droit, un compte qui ne l'a pas essaie chaque route qui le touche, y
  compris par les chemins de traverse : recherche, suggestions, images, sous-titres,
  bande-annonce, personne, saga, file musicale, écrans des modules, objets copiés d'un
  serveur ami.
- S : retrait d'un droit pendant l'usage : lecture en cours, téléchargement en cours, copie
  hors-ligne déjà sur le téléphone, flux SSE.
- W/M/T : un titre au-dessus de l'âge n'apparaît nulle part (rail, recherche, « à
  suivre », télécommande, économiseur d'écran de la TV, `protoflix://play/<id>` sur la TV).

### 1.9 Appareils, comptes mémorisés, déconnexion

Secret d'appareil (32 octets, haché) ; comptes mémorisés côté serveur, par appareil
(`GET /devices/current/accounts`, sans session).

- S : ce que voit quiconque détient le secret d'appareil (noms, avatars) ; « oublier » un
  compte ; révocation d'un appareil par son propriétaire et par l'administrateur.
- W : navigateur partagé : après « se déconnecter », rien du compte dans `localStorage`
  (`persist: true`, `store.ts:528`) ni dans le cache ; foyer de démonstration
  (`lib/household.ts:96`) sans effet sur un vrai serveur.
- M : déconnexion = jeton effacé + notifications désinscrites (`Session.kt:136-149`).
- T : déconnexion n'efface que le jeton ; `forgetServer` garde le secret d'appareil
  (`tv/data/Store.kt:74-101`). Piste : ce secret est envoyé au serveur suivant (le
  téléphone le range par origine, `Session.kt:47-59`).

### 1.10 Stockage sur les appareils

- W : seulement des cookies HttpOnly pour les secrets ; aucun jeton dans le stockage
  local (confirmé à l'inventaire, à vérifier dans le navigateur).
- M : `SealedSettings`, AES-256-GCM avec une clé du Keystore
  (`mobile-android/.../SealedSettings.kt:20-87`), ancien clair rescellé, mémoire seule si le
  Keystore échoue ; sauvegardes Android exclues (`allowBackup=false`,
  `data_extraction.xml`).
- T : piste : jeton et secret d'appareil en clair dans les SharedPreferences
  (`Store.kt:17-29`) ; `allowBackup=false` sans `dataExtractionRules` (transfert d'appareil
  à appareil sous Android 12+ à vérifier).
- M/T : `FLAG_SECURE` absent : décider pour les écrans de mot de passe, de code rapide et
  de code de jumelage.

### 1.11 Transport et adresse du serveur

- S : avertissement quand des connexions arrivent en clair depuis Internet ; HSTS derrière
  TLS (zone 2).
- M/T : piste : `cleartextTrafficPermitted="true"` partout et autorités ajoutées par
  l'utilisateur acceptées (`res/xml/network_security.xml` des deux applications) ; adresse
  tapée et serveur découvert en `http://` par défaut (`core/discovery/FoundServer.kt:7-8`,
  `SignIn.kt` de chaque application). Décider : HTTPS d'abord, avertissement quand le mot
  de passe part en clair hors du réseau local.
- M/T : un faux serveur annoncé en mDNS sur le Wi-Fi : que reçoit-il (secret d'appareil,
  mot de passe tapé) ? Le serveur est vérifié seulement par `api_version`.
- T : piste : l'intercepteur d'images compare hôte et port, pas le protocole
  (`tv/ProtoFlixApp.kt:56`).

### 1.12 Composants Android exportés

- M : `MainActivity` (partage de texte, extra `EXTRA_OPEN` lu de toute application,
  `MainActivity.kt:65-72`) ; `MusicService` accepte tout contrôleur et expose la
  bibliothèque du compte (`AndroidMusic.kt:433-436`).
- T : `protoflix://play/<id>` lance une lecture depuis toute application
  (`data/WatchNext.kt:45-55`) : droits du compte respectés ? `ArtProvider` exporté (nom de
  fichier filtré, `WatchNext.kt:148-160`) ; `RemoteBoot` ; `SYSTEM_ALERT_WINDOW`,
  `TURN_SCREEN_ON`, `REQUEST_INSTALL_PACKAGES`.
- M/T : rien de sensible dans `Log` (jetons, adresses de lecture, codes), y compris les
  rapports d'erreur du lecteur.

### 1.13 Notifications et télécommande

- S : piste : une cible de notification survit au verrouillage ou à la révocation de
  l'appareil (`notify/sqlstore`, `For`) ; contenu chiffré (AES-GCM, poignée en données
  associées) et ce qu'apprend le relais (zone 6).
- M : changement de compte sur le même téléphone : ancienne clé et ancienne poignée
  retirées (`Push.kt:76`) ; notifications de plus de 2 jours ignorées.
- S/T : piste : autorisations de télécommande (`remote_grants`) sans fin ni vue de
  l'administrateur ; un téléphone d'un autre compte ne pilote pas la TV.
- W : sans objet pour les notifications poussées ; flux SSE en zone 2.

### 1.14 Journal d'audit

- S : connexions réussies et échouées, changements de rôle et de droits, réinitialisations,
  jumelages, liens, suppression de compte : qu'est-ce qui est écrit, où, combien de temps.
  Piste : seule une métrique pour les connexions ; pas de purge.
- W : l'administrateur peut-il lire ce journal ?

### 1.15 La documentation dit vrai

`docs/security/authn-authz.md` ne décrit plus le code : Argon2 64 Mio/t=3 contre
19 Mio/t=2, 90 jours contre 180, jetons d'accès et de renouvellement inexistants, mot de
passe redemandé sous 15 min pour les actions sensibles (absent), limites du § 4, audit d'un
an, déconnexion = suppression, révocation d'appareil par l'administrateur, code rapide de
90 jours, MFA. Chaque écart est soit corrigé dans le code, soit corrigé dans la doc, avec
la décision du propriétaire pour les choix (MFA de l'administrateur, durée des sessions).

### 1.16 Tests exigés (§ 9 de `authn-authz.md`)

- Un test d'inventaire des routes qui échoue quand une route nouvelle n'a pas de niveau
  d'accès déclaré (absent aujourd'hui).
- Un test par piste confirmée, qui échoue sur l'ancien code.
- Un parcours réel sur le serveur jetable pour chaque flux du § 1.6, depuis le web, le
  téléphone (Pixel 9 Pro par ADB) et la TV.

### 1.17 Parité entre les clients

| Flux | Web | Téléphone | TV |
|---|---|---|---|
| Mot de passe | oui | oui | oui |
| Code rapide | oui | oui | oui |
| Premier démarrage | oui | non | non |
| Invitation | oui | oui | non |
| Jumelage | approuve | affiche le code | affiche le code |
| Lien QR | crée | utilise | non |
| Mot de passe oublié | oui | non | non |
| Mode de session | cookie | jeton | jeton |
| Secret rangé | cookie HttpOnly | Keystore, par origine | en clair, global |

Chaque « non » est vérifié : le client dit-il clairement où aller, plutôt que d'échouer ?

### Résultats de la zone 1 (2026-11-29)

Audit fait sur le code, avec une attaque écrite en test quand c'était possible. Les tests
`server/internal/transport/httpapi/audit_identity_test.go`, `identity/throttle_audit_test.go`
et `identity/pairing_audit_test.go` portent les attaques. Ceux du code rapide, des cookies et du
limiteur ont été lancés sur l'ancien code et ont échoué. Celui du jumelage non : le retour en
arrière enlevait aussi la correction 1.5 et ne compilait plus. Ceux des notifications et des
journaux sont neufs, sans passage sur l'ancien code. Les paquets `identity`, `notify` et
`httpapi` passent. Les applications TV et téléphone compilent (`compileDebugKotlin`), mais
**n'ont pas été essayées sur un appareil**.

#### Défauts corrigés

| # | Gravité | Défaut | Correctif |
|---|---|---|---|
| 1.5 | **Élevée** | Une session ouverte par code rapide n'administre pas, mais elle pouvait créer un lien de connexion ou approuver un jumelage. La session ainsi ouverte ailleurs n'était pas marquée : quatre chiffres vus par-dessus l'épaule donnaient l'administration complète sur un autre appareil. Vu en vrai : le test obtenait la liste des comptes. | La session transmise hérite de la marque « code rapide » de celle qui la donne (`identity/signinlink.go`, `deviceSession`) ; le mot de passe la lève comme ailleurs. |
| 1.7 | Moyenne | Au-delà de 10 000 clés, le limiteur effaçait des clés au hasard, blocages compris. Les clés `account:` existent aussi pour des courriels inventés. Avec quelques centaines de /64 IPv6, un attaquant remettait à zéro le plafond de 50 essais d'un compte. | Une clé `account:` qui compte des échecs n'est plus jamais effacée avant la fin de sa fenêtre. Les autres clés sont tenues à `MaxKeys`, les plus anciennes d'abord (`identity/throttle.go`). Leur nombre reste borné, car chaque échec coûte un calcul Argon2. |
| 1.13 | Moyenne | Un téléphone déconnecté depuis ailleurs (perdu, volé, mot de passe changé) gardait sa cible de notification et sa clé : il lisait toujours les notifications du compte. | Une cible ne compte que si le compte a encore une session non révoquée et non expirée sur cet appareil (`notify/sqlstore`, `For`). |
| 1.10 | Moyenne | TV : jeton de session et secret d'appareil en clair dans les préférences ; transfert d'appareil à appareil non exclu (Android 12+). | Scellés par une clé du Keystore, comme sur le téléphone. Le code est mis en commun dans `core/secure/KeystoreSeal.kt` ; le téléphone l'utilise sous le même alias, et ses valeurs s'ouvrent toujours. Les valeurs en clair sont scellées à la première lecture. La TV a désormais `dataExtractionRules` et `fullBackupContent=false`. |
| 1.9 | Moyenne | TV : un seul secret d'appareil pour tous les serveurs, gardé après « oublier le serveur » et envoyé au serveur suivant, qui pouvait le rejouer chez le premier pour lister les comptes mémorisés. | Rangé par origine (`device_secret@<origine>`), comme sur le téléphone. L'ancien secret va au serveur mémorisé. |
| 1.6 | Faible | Demander un code de jumelage ne demande pas de compte ; 32 adresses /64 remplissaient les 256 places pendant 10 min, et la TV du salon n'avait plus de code. | 1 024 places, dont la moitié au plus pour les demandes venues de l'extérieur. |
| 1.4 | Faible | En HTTPS, le cookie sans préfixe `__Host-` était aussi accepté. Un sous-domaine voisin ou une page en HTTP pouvait imposer une session au navigateur. Vu en vrai par le test. | En HTTPS, seuls les cookies `__Host-` comptent (`httpapi/auth.go`, `readCookie`). |
| 1.12 | Faible | Une erreur d'application qui cite une adresse de média (OkHttp le fait) écrivait le jeton de lecture dans les journaux, où il reste valable 4 h. Même chose pour `token=` et `Bearer`. | Masqués à l'entrée (`client_errors_handlers.go`, `hideSecrets`), pour le web comme pour les applications. |
| 1.12 | Faible | La version publiée de la TV était signée avec la clé de debug quand la clé de publication manquait. Le programme de mise à jour de la TV n'aurait plus pu la remplacer. | Sans clé, l'APK de publication reste non signé, comme sur le téléphone. |
| 1.11 | Faible | TV : le jeton était joint aux images quand l'hôte et le port correspondaient, sans comparer le protocole. | L'origine entière est comparée. |

#### Points sains

- **1.1** : dernier administrateur, suppression de soi, enfant toujours limité : codés et testés.
  Toutes les vérifications d'administration passent par `IsAdmin()` ; aucune ne lit le rôle brut.
- **1.2** : hachage factice pour un courriel inconnu ; le changement de mot de passe ferme les
  autres sessions et efface les codes rapides, dans une transaction.
- **1.3** : `Authenticate` relit à chaque requête l'état du compte, la session, l'expiration et
  l'accès distant. Un jeton verrouillé est refusé, et le déverrouillage donne un nouveau jeton.
- **1.4** : un `Bearer` faux saute le CSRF, mais ne sert à rien. Un site tiers ne peut pas poser
  cet en-tête sans prévol, et le serveur n'envoie **aucun** en-tête CORS. Cela reste vrai tant
  qu'aucun CORS n'est ajouté ; la zone 2 le surveille.
- **1.6** : invitation de 144 bits ; approbation d'un jumelage avec un compte et une limite
  (environ 40 bits face à 256 codes) ; fichiers `setup-code` (0600) et `password-reset` (0644,
  dans un dossier de données en 0700, code de 59 bits haché, 30 min).
- **1.8** : images, aperçus, bandes-annonces, sagas, personnes et lecture passent par la même
  porte (`visibleRoot`, `visibleCollection`, `visiblePerson`, `scoped`). Un titre sans
  classement est caché à un compte limité. La télécommande fait jouer la TV avec sa propre
  session, donc avec ses droits.
- **11.1, piste écartée** : `PlaybackFileOfSession` arrête la livraison quand le compte n'est
  plus actif ou l'appareil plus autorisé. Reste le risque de novembre : un jeton pris à la
  maison et utilisé dehors.
- **1.9, web** : le cache persistant ne garde que la liste des modules et un nombre d'albums.
- **1.12, téléphone** : `EXTRA_OPEN` n'accepte qu'une liste fermée ; aucun secret dans `Log`.

#### Ouverts

| # | Sujet | Proposition | Qui décide |
|---|---|---|---|
| 1.11 | Reste après HTTPS d'abord : un serveur trouvé sur le réseau est annoncé en `http://` ; rien ne prévient quand un mot de passe part en clair vers une adresse qui n'est pas locale ; un faux serveur sur le Wi-Fi reçoit le mot de passe tapé | Annoncer `https` dans mDNS quand le serveur a TLS ; un avertissement avant d'envoyer un mot de passe en clair hors de la maison | à faire |
| 1.3, 1.14 | Rien n'est jamais purgé : ni les sessions révoquées ou expirées, ni les appareils sans session, ni `audit_events`. Les connexions ne laissent qu'une métrique | Une tâche quotidienne : sessions mortes après 30 jours, appareils sans session après 400 jours, audit après 1 an ; connexions réussies et échouées dans l'audit | **fait (V2, 2026-12-01)**, chaque jour avec l'historique des tâches (`retention.go`) :<br>– sessions révoquées ou expirées : 30 jours ;<br>– appareils sans session, absents depuis 400 jours ;<br>– journal d'audit et sessions de lecture terminées : 1 an ;<br>– événements du gardien réglés : 1 an ; ceux d'information : 90 jours.<br>Suppressions par lots de 2 000. Test `TestHistoryIsForgottenInTime`. **Reste** : un compteur des connexions réussies et échouées. |
| 1.10 | `FLAG_SECURE` absent sur les écrans de mot de passe, de code rapide et de jumelage | Le poser sur les écrans de mot de passe et de code rapide, pas sur celui du code de jumelage, qui est fait pour être montré | à faire |
| 1.16 | Pas de test d'inventaire des routes | En zone 2 (2.1), où il sert à tout | zone 2 |
| — | Migration du Keystore sur la TV : essayée le 2026-11-29 par la session TV sur la KONKA (Android TV 14, 32 bits). Une release de `ee354a44` a été installée par-dessus la 0.2.13 sur une TV connectée : la session tient, y compris après un démarrage à froid, et le serveur n'a vu aucun 401. **Pas encore vu** : le secret d'appareil rangé par serveur, que seul l'écran de connexion lit. **Retour en arrière** : une version d'avant le scellement ne lit plus le jeton et déconnecte la TV, il faut donc se reconnecter | Vérifier l'écran de connexion après une déconnexion ; dire dans les notes de version qu'un retour à la 0.2.13 demande de se reconnecter | à faire |

#### Décisions du propriétaire (2026-11-29) et ce qui en est fait

| # | Décision | Fait |
|---|---|---|
| 1.1 | Un administrateur ne réinitialise pas le mot de passe d'un autre administrateur, sauf le compte maître, celui qui a créé le serveur | Fait. Le compte maître est celui de l'événement `server.setup` ; s'il n'est plus administrateur actif, c'est le plus ancien qui l'est (`OwnerAccount`, sans migration). Pour fermer les détours, la règle couvre tout ce qui touche le compte d'un autre administrateur : réinitialisation, rôle, état, droits, suppression. Chacun garde la main sur son propre compte. Testé par `TestOnlyTheOwnerActsOnAnotherAdministrator`, qui échoue sans la règle. Le web montre encore ces boutons à un administrateur qui n'est pas le maître : le serveur répond `forbidden` avec la raison. |
| 1.11 | HTTPS en priorité | Fait sur le téléphone et la TV : une adresse tapée sans protocole est essayée en `https://`, puis en `http://` (`core/api/Addresses.kt`, testé). Un serveur trouvé sur le réseau reste tel qu'il s'annonce. |
| 1.12 | La bibliothèque musicale reste ouverte aux autres applications du téléphone. Ce qui est téléchargé est libre d'être lu ailleurs, vidéos comprises : l'utilisateur en fait ce qu'il veut | Musique : rien à changer. Vidéos : fait par la session « Application mobile ProtoFlix » (`dac8db52`, version 0.3.5). « Ouvrir dans une autre app » passe la copie par un `FileProvider` non exporté, qui ne donne que le droit de lire ce fichier ; seuls les dossiers des copies sont exposés (`kept_files.xml`). Essayé sur le Pixel 9 Pro par cette session : VLC ouvre la copie. |
| 1.5 | Le code rapide expire bien après 90 jours sans mot de passe | Fait. La migration `00055_password_proofs` garde la date de la dernière preuve par mot de passe, par compte et par appareil : connexion, déverrouillage, confirmation, création, invitation, nouveau mot de passe. Un lien QR ou un jumelage ne comptent pas. Au-delà de 90 jours, le code n'est plus proposé, puis il est effacé avec `quick_code_locked`, un code que les clients connaissent déjà. Une session ouverte par le code ne peut pas en poser un nouveau sans le mot de passe. Les codes existants partent de leur dernière modification. Testé par `TestQuickCodeExpiresWithoutThePassword`. |
| 1.15 | `authn-authz.md` réécrite sur le code | Faite le 2026-11-29 : chaque valeur relue dans le code (Argon2 19 Mio, sessions de 180 jours, limiteur, jetons de lecture, compte maître, code rapide à 90 jours, double authentification). Les promesses non tenues sont retirées ou marquées **non fait** : jetons à rotation, ressaisie sous 15 min, révocation des appareils d'un autre compte, purge, audit des connexions, limite par route. |
| 1.15 | Double authentification pour la V1, jamais obligatoire | Serveur fait (ADR 0060). Code TOTP de l'application du téléphone, 10 codes de secours, défi de 5 min et 5 essais à la connexion par mot de passe. Le code est aussi demandé après une réinitialisation par l'administrateur ; la commande sur la machine la retire. Secret et codes scellés par la clé du serveur ; calcul mis en commun avec le site (`platform/totp`, vecteurs de la RFC 6238). Migration `00056_second_factors`. Tests : `TestDoubleAuthentication`, `TestASecondFactorChallengeEndsAfterFiveWrongCodes`, `TestSecondFactorWayBackAndLimits`. Les écrans (web : activer, se connecter, retirer pour un membre ; téléphone et TV : l'étape du code) sont confiés à leurs sessions le 2026-11-29. |

Constaté en passant, hors zone 1 : `archtest` échoue sur `main` depuis `c7b114bf`, car `internal/welcome` lit la base sans passer par un `sqlstore`. Noté pour la zone 2.

---

## Zone 2 — Surface HTTP

- **2.1 Inventaire des routes.** Chaque route de `router.go` a un propriétaire, un niveau
  d'accès (anonyme, compte, enfant, administrateur, interne) et un test de refus.
  S : tableau complet tiré du code, comparé à `api/openapi.yaml`. W/M/T : aucune route
  appelée qui ne soit pas dans le contrat.
- **2.2 Droits sur les objets (BOLA).** Tout identifiant reçu (titre, épisode, liste,
  fichier privé, téléchargement, appareil, session, module) est vérifié contre le compte,
  dans le domaine et pas seulement dans le gestionnaire. Test : un compte A demande chaque
  objet de B.
- **2.3 Droits sur les fonctions (BFLA).** Toute route d'administration refuse un adulte,
  un enfant, une session par code rapide non confirmée, un jeton de lecture.
- **2.4 Entrées.** Taille des corps, des en-têtes, des listes, des chaînes ; JSON strict
  (champs inconnus, doublons, nombres) ; pagination plafonnée ; tri et filtres en liste
  fermée ; aucune requête SQL assemblée.
- **2.5 Erreurs.** Format unique (`apierror`) ; aucun chemin, aucune pile, aucune requête
  SQL ni nom de fichier d'un autre compte dans une réponse ; même réponse pour « n'existe
  pas » et « pas à toi ».
- **2.6 En-têtes.** CSP (scripts, styles, images, médias, `connect-src`, `frame-ancestors`),
  `X-Content-Type-Options`, `Referrer-Policy`, HSTS derrière TLS, `Cache-Control` des
  réponses authentifiées, `Permissions-Policy`. W : la CSP tient avec hls.js et les
  polices ; aucun `unsafe-inline` pour les scripts.
- **2.7 CORS et CSRF.** Origines admises ; requêtes croisées avec cookie refusées pour toute
  écriture ; `SameSite` ; vérification d'origine ; réponse aux requêtes `OPTIONS`.
- **2.8 Flux temps réel (SSE).** Droits relus (25 s), fermeture à la révocation, plafond de
  flux par compte et global, aucune donnée d'un autre compte dans le flux.
- **2.9 Déni de service applicatif.** Délais de lecture, d'écriture et d'inactivité du
  serveur HTTP ; `Slowloris` ; requêtes coûteuses (recherche, Argon2, aperçus) bornées en
  nombre et en file ; plafond global de connexions.
- **2.10 Adresse du client.** Proxys déclarés, `X-Forwarded-*`, IPv6 par /64, `Host`
  falsifié (liens générés, rebond DNS) : revoir la correction de novembre sur le code
  actuel.
- **2.11 API interne et sondes.** `/internal/v1`, `/metrics`, santé, `pprof` : désactivés
  par défaut, jamais joignables par Internet sans jeton.
- **2.12 Opt. Coût par requête.** Requêtes SQL par page des écrans les plus vus (accueil,
  fiche, recherche) ; N+1 ; compression ; ETag et cache des images ; taille des réponses
  JSON. Mesure sur le Pixel avec la vraie base.

### Résultats de la zone 2 (2026-11-29)

Les 310 routes ont été relues sur le code : 290 demandent une session, et les 20 autres sont toutes connues (connexion, jumelage, invitations, mot de passe oublié, double authentification, jetons de lecture, santé, `server/info`). Les droits sur les objets ont été suivis du gestionnaire jusqu'au domaine pour chaque route, en deux moitiés relues en parallèle, puis chaque constat a été vérifié à la main. Chaque correctif a un test ; ceux des bibliothèques et du gardien ont été lancés sur l'ancien code, où ils échouaient. Rien n'a été essayé sur le Pixel, où tournait un banc de la session Architecture.

#### Défauts corrigés

| # | Gravité | Défaut | Correctif |
|---|---|---|---|
| 2.2 | **Élevée** | La bibliothèque privée d'un autre compte (ADR 0018 : « aucun autre, administrateurs compris ») s'ouvrait par son identifiant. Un administrateur pouvait la lire, la renommer, lui ajouter une source, la faire analyser, **la supprimer** (vu par le test) et y faire télécharger des fichiers. `library.Visible` répondait oui aussi pour un adulte qui voit « toutes les bibliothèques ». | `closedTo` dans chaque route des bibliothèques (`Get`, `RequestScan`, `Rename`, `SetPreviewsEnabled`, `SetAcceptsDownloads`, `Delete`, `AddSource`, `RemoveSource`) : un autre compte reçoit 404. Les téléchargements passent par `Get` et sont fermés du même coup. Test `TestAnotherAccountsPrivateLibraryIsClosed`. |
| 2.2 | Moyenne | La liste des tâches et le flux temps réel montraient aux administrateurs les tâches d'un espace privé : le nom de ce qu'un compte télécharge chez lui, le chemin et les identifiants de sa source privée (ce qui menait au trou du dessus). Un administrateur pouvait aussi les annuler. | La file sait reconnaître ces tâches (`jobs.SetPrivacy`, branché sur les bibliothèques et les téléchargements). Elles ne vont qu'à leur compte : liste, détail, annulation, événements. Test `TestPrivateJobsStayWithTheirAccount`. |
| 2.2 | Moyenne | Le gardien des disques donnait les noms de fichiers d'une source privée (`/admin/guardian/sources/{id}/sha256sums`), ceux de ses fichiers en défaut, et les titres privés dans « ce que coûterait la perte d'un disque ». | Plus d'empreintes d'une source privée, plus de fichier privé dans la liste par chemin (il reste compté), « Contenu privé » à la place du titre dans les pertes. Test `TestTheGuardianKeepsPrivateNamesPrivate`. |
| 2.2 | Faible | Un lien entre serveurs pouvait recevoir la bibliothèque privée de son propriétaire comme partage. Le catalogue envoyé l'excluait déjà, mais un titre demandé directement par son identifiant passait. Un administrateur, qui gère tous les liens, pouvait ainsi partager l'espace privé d'un membre. | `Shareable` : ce qu'un compte voit, sauf son espace privé. Couvert par la compilation et les tests existants des liens ; **pas de test dédié**. |
| 2.2 | Faible | La liste de révision de l'administration lisait toutes les fiches sans filtre de bibliothèque. Aujourd'hui aucune fiche privée n'y entre, mais rien ne l'empêchait. | Filtrée par les bibliothèques que voit l'administrateur. |
| 2.6 | Faible | Les réponses de l'API n'avaient ni `nosniff`, ni politique de référent, ni CSP fermée. Pas de HSTS. | `withBaseHeaders` : `nosniff`, `Referrer-Policy: same-origin`, CSP `default-src 'none'; frame-ancestors 'none'` sur l'API (les routes de fichiers posent la leur), HSTS de 6 mois en HTTPS seulement. Test `TestEveryAnswerHasTheBaseHeaders`. |
| 2.8 | Moyenne | Pas de plafond de flux temps réel : un compte pouvait en ouvrir des milliers, chacun un fil qui reçoit une copie de chaque événement. | 16 par compte, 1 024 en tout, puis 429. Test `TestEventStreamsAreBounded`. |
| — | Faible | `archtest` échouait sur `main` depuis `c7b114bf` : `internal/welcome` lisait la base lui-même. | Requêtes déplacées dans `welcome/sqlstore`. |

#### Points sains

- **2.1** : toute route non authentifiée est voulue. Toute route servie est dans `api/openapi.yaml` (`contract_test.go`).
- **2.2 et 2.3, côté média et compte** : catalogue, musique, listes de lecture, file musicale, lecture, sous-titres, photos, bibliothèque privée, copies hors ligne, économiseur d'écran. Chaque identifiant reçu passe par `visibleRoot`, `scoped`, `musicQuery`, `playlistRights` ou un filtre `account_id` en SQL. Un objet d'un autre compte donne 404, comme un objet absent.
- **2.3** : chaque route d'administration vérifie `IsAdmin()` avant toute lecture, donc pas d'oracle d'existence. Aucune ne compare le rôle brut.
- **2.4** : corps JSON de 64 Kio au plus, champs inconnus et données en trop refusés ; pages de 200 au plus (500 pour la file musicale) ; recherche de 200 caractères, décalage de 10 000 au plus. La recherche plein texte ne reçoit que des mots faits de lettres et de chiffres, entre guillemets.
- **2.5** : une erreur inconnue devient un 500 dont le détail ne va qu'au journal.
- **2.7** : aucun en-tête CORS ; contrôle d'origine et double cookie CSRF (zone 1).
- **2.10** : `X-Forwarded-For` lu de droite à gauche, depuis un proxy déclaré seulement.
- **2.11** : `/metrics` et `pprof` sur une écoute à part, désactivée par défaut, avec un avertissement si elle sort de la boucle locale. Il n'existe pas d'API interne de workers : l'ADR 0020 n'est que proposé.

#### Ouverts

| # | Sujet | Proposition | Qui décide |
|---|---|---|---|
| 2.2 | Envoyer sa file musicale vers la TV d'un autre compte (un enfant) y copie les titres tels quels, même ceux hors des droits de ce compte. Le son reste refusé et les pochettes sont revérifiées. | Filtrer la file selon les droits du compte de la TV au moment de l'envoi | à faire |
| 2.2 | Tout compte qui a le droit de télécharger peut retirer un sous-titre enregistré par un autre sur un fichier partagé | Voulu (un sous-titre enregistré est commun) ? Sinon, seuls son auteur et l'administrateur | propriétaire |
| 2.2 | Les liens entre serveurs : un compte qui voit un lien sans le gérer reçoit tout son détail (adresses, empreinte, limites) ; un flux de TV en direct ouvert par un compte se lit par un autre qui a la TV, sans vérifier que la chaîne lui est permise | À revoir en zone 6 (liens) et zone 4 (TV en direct) | zones 4 et 6 |
| 2.9 | Pas de délai d'écriture global (les médias durent longtemps), pas de plafond de connexions, file d'attente d'Argon2 sans fond (risque de novembre) | Un plafond de connexions et une file Argon2 bornée | **fait (V2, 2026-12-01)**. Connexions : au plus 4 096 en tout et 256 par adresse (un /64 en IPv6). Un proxy de confiance n'est pas compté comme une seule adresse. Au-delà, la connexion est refusée tout de suite, et sendfile est gardé. File Argon2 : 8 en attente par place, 15 s au plus, puis « trop de tentatives » avec `Retry-After`. Tests `TestConnectionsAreCapped`, `TestProxyIsNotOneAddress` et `TestHashQueueIsBounded`. |
| 2.12 | Coût par requête des écrans principaux (requêtes SQL, N+1) | Mesuré en zone 13, sur une machine calme : le Pixel était occupé | zone 13 |
| 1.16 | Test d'inventaire des routes avec leur niveau d'accès | À faire avec la correction de 2.9 | **fait (V2, 2026-12-01)**. `TestRouteInventory` lit toutes les routes de `httpapi`, avec leur niveau d'accès : public, compte, droit, administrateur, serveur lié. Il les compare à `testdata/routes.txt` : 315 routes, dont 19 publiques, relues une à une. Une nouvelle route, ou un changement de niveau, fait échouer le test jusqu'à sa relecture. |

#### Double authentification sur les clients (suite de la zone 1)

- **TV** : faite par sa session (`0597ada4`). L'étape du code s'affiche à la connexion par mot de passe, avec un code de secours possible et un rappel du jumelage. Pas encore essayée contre un vrai serveur.
- **Téléphone** : fait par sa session (`ead6d9f8`). Essayé sur le Pixel 9 Pro contre un serveur jetable : un code faux est refusé, le bon code connecte. Pas essayés : un code de secours, l'expiration du défi.
- **Web** : en cours dans sa session.

## Zone 3 — Fichiers et bibliothèque

- **3.1 Racines.** Toute lecture passe par la couche `storage` : `..`, liens symboliques,
  chemins absolus, noms Windows (`CON`, `\\?\`, flux NTFS), Unicode normalisé, chemin réel
  contrôlé à chaque ouverture et pas seulement à l'ajout de la racine.
- **3.2 Fichiers spéciaux.** Tubes, périphériques, sockets, fichiers énormes ou creux,
  boucles de liens, dossiers très profonds : refusés ou bornés.
- **3.3 Envois de fichiers (bibliothèque privée, ADR 0018 ; dépôt sur le site, ADR 0047).**
  Quota par compte, taille, type lu dans les octets, nom réécrit, reprise d'envoi, envoi
  abandonné nettoyé ; personne d'autre ne lit le fichier.
- **3.4 Archives (ADR 0035).** Zip slip, bombes de décompression (taux, nombre d'entrées,
  profondeur), RAR à volumes, liens dans l'archive, mots de passe, espace disque vérifié
  avant d'écrire.
- **3.5 Rangement automatique (ADR 0036) et gardien (ADR 0032).** Aucun déplacement ni
  suppression hors des racines ; un titre hostile ne fabrique pas un chemin ; le gardien ne
  supprime rien sans l'accord prévu ; course entre scan et déplacement.
- **3.6 Images et aperçus.** Décodage d'images reçues (dimensions, mémoire), planches
  d'aperçu bornées (revoir novembre), cache sur disque plafonné.
- **3.7 Cache SSD (ADR 0029).** Plafond, éviction, fichiers d'un compte privé jamais
  servis à un autre, comportement disque plein.
- **3.8 Opt. Scan.** Temps et mémoire d'un scan complet et d'un scan incrémental
  (`fsnotify`), lectures disque par fichier, réveils des disques en veille. Mesure sur le
  Pixel avec le SSD USB.
- W/M/T : les envois depuis le web et le téléphone respectent les mêmes limites ; la
  reprise d'un envoi coupé ne laisse pas de fichier orphelin.

### Résultats de la zone 3 (2026-11-29)

La couche `storage` a été relue directement. Les archives et le rangement, puis les envois, les images et les aperçus, ont été relus en deux moitiés, en parallèle ; chaque constat a ensuite été vérifié sur le code. Les tests de l'archive et du HEIC ont été lancés sur l'ancien code : le HEIC y prenait 10,3 s pour 1,4 Mo de fichier. Rien n'a été mesuré sur le Pixel, occupé par un banc.

#### Défauts corrigés

| # | Gravité | Défaut | Correctif |
|---|---|---|---|
| 3.4 | Moyenne | La somme des tailles qu'une archive déclare pouvait **déborder** (entier non signé de 64 bits). Deux entrées annonçant près de 2^63 octets ramenaient le total sous le rapport de 100 et sous la limite de taille. Les vraies entrées, prises d'abord, entraient alors dans la bibliothèque jusqu'à remplir le disque à sa réserve. | Addition qui sature (`addSizes`), dans l'extraction et dans l'extraction anticipée. Test `TestDeclaredSizesDoNotWrap`. |
| 3.4 | Faible | En fin de téléchargement, l'attente de l'extraction anticipée d'un RAR n'avait pas de fin : un RAR qui fait tourner le module bloquait la tâche, ni pause ni annulation n'y pouvaient rien. | 10 min au plus, puis l'extraction anticipée est arrêtée et l'extraction ordinaire reprend, avec ses propres bornes. |
| 3.6 | Moyenne | Lecteur HEIC : une boîte `iloc` dont les champs ont une taille nulle faisait 65 535 tours par élément sans lire un octet. Un fichier d'environ 1 Mo occupait un cœur pendant des dizaines de secondes, au dernier morceau de l'envoi, autant de fois qu'on voulait. | Chaque partie doit tenir dans les octets restants. Test `TestAForgedIlocCostsNothing` : 10,3 s avant, 0 s après. |
| 3.6 | Moyenne | Bombe d'image dans les photos : une image de 16 000 × 16 000 d'une seule couleur (quelques centaines de Ko) se décodait en gigaoctets pour sa miniature, sans plafond de mémoire, et recommençait à chaque affichage. | Photo refusée au-delà de 150 mégapixels ; miniature avec le même `-max_alloc` que les aperçus et 2 fils ; un échec est retenu (`.failed`) et n'est plus retenté. **Le refus à 150 Mpx n'a pas de test dédié.** |
| 3.3 | Moyenne | Envois vers la bibliothèque privée : la place libre ne retranchait que les envois du compte qui envoie. Deux membres dont les quotas dépassent ensemble le disque passaient tous deux, et le disque, qui porte aussi la base, tombait à zéro. Aucune vérification pendant l'écriture. | Les envois en cours de tous les comptes sont retranchés, et la place est revérifiée tous les 64 Mio pendant l'écriture (`guardedWriter`). Test `TestFreeDiskCountsEveryAccountsUploads`. |
| 3.3 | Moyenne | Dépôts du site : un dépôt que le navigateur abandonne attendait la suite **pour toujours**, ses morceaux gardés sur le disque. Un compte pouvait en remplir un disque jusqu'à sa réserve. Vers l'espace privé, plusieurs dépôts annoncés ensemble prenaient chacun toute la place restante. | Un dépôt abandonné depuis 7 jours est oublié avec ses morceaux (`DropKept`). À l'annonce, ce que les autres dépôts ouverts du compte ont encore à écrire est retranché. Test `TestAbandonedDropsAreForgotten` ; **le décompte à l'annonce n'a pas de test dédié**. |
| 3.6 | Faible | Image reçue d'un serveur lié : le type annoncé par le serveur était cru. | Lu dans les octets. |

#### Points sains

- **3.1** : une racine est refusée si elle est un disque entier, un dossier système ou le dossier de données du serveur, y compris par un lien. Toute lecture passe par `os.Root`, qui refuse un lien sortant de la racine. FFmpeg et ffprobe reçoivent un descripteur déjà ouvert dans la racine confinée, jamais un chemin.
- **3.2** : seuls les fichiers ordinaires s'ouvrent (pas de tube, de périphérique ni de socket). Les dossiers liés ne sont pas suivis par l'analyse.
- **3.3** : les morceaux d'un envoi se suivent sans trou ni recouvrement, sans aller au-delà de la taille annoncée (413 sinon) ; un seul écrivain par envoi ; 8 envois ouverts par compte. Le type d'un fichier est lu dans ses octets, jamais pris au client. Les noms passent par `SafeName`. Les fichiers privés sont en 0600, dans des dossiers en 0700. Un envoi abandonné est effacé après 7 jours.
- **3.4** : le nom d'une entrée d'archive ne sert jamais de chemin ; l'archive entière est refusée pour `..`, un chemin absolu, une lettre de lecteur ou un NUL. Seules les entrées ordinaires sont gardées, jamais un lien. L'écriture est exacte à l'octet près, et la réserve du disque est revérifiée chaque seconde. 10 000 entrées et 500 fichiers gardés au plus ; archives chiffrées ou en plusieurs volumes refusées. Le module des RAR, confiné, n'écrit rien et ne voit aucun chemin.
- **3.5** : tout nom construit par le rangement passe par `SafeName` (titre, artiste, album, nom de torrent), puis une seconde fois à l'import. Les dossiers sont créés dans la racine confinée, et rien n'est écrasé : « nom (2) » jusqu'à 99. Le gardien ne supprime, ne déplace et n'écrit aucun fichier.
- **3.6** : miniatures et images cherchées par le compte qui demande, jamais partagées entre comptes. Tailles bornées pour chaque source d'images (TMDB 4 Mio, modules 8 Mio, serveurs liés 16 Mio, guide TV 4 Mio). Cache des affiches de 2 Gio, les plus anciennes effacées d'abord. Les bornes de novembre sur les aperçus tiennent toutes.
- **3.7** : le cache SSD n'existe pas encore : seule la lecture anticipée dans la mémoire du système est faite (ADR 0029, étapes 1 et 2). Il n'y a donc rien qui puisse fuir ici. À revoir quand il sera construit.

#### Ouverts

| # | Sujet | Proposition | Qui décide |
|---|---|---|---|
| 3.2 | Entre la vérification « fichier ordinaire » et l'ouverture, un fichier peut être remplacé par un tube, qui bloque la lecture. Il faut un accès en écriture à la bibliothèque. | Ouvrir sans attendre, puis revérifier le fichier ouvert | **fait (V2, 2026-12-01)** :<br>– `storage.Root.Open` ouvre sans attendre (`O_NONBLOCK`), puis vérifie le fichier ouvert lui-même. Ce n'est plus une vérification par nom suivie d'une ouverture : un tube glissé entre les deux ne bloque plus.<br>– Test existant `TestALinkToAPipeDoesNotBlock`. |
| 3.3 | Une course étroite entre l'annulation d'un envoi privé et l'écriture d'un morceau peut laisser un `.part` orphelin, ou faire entrer un fichier dont la réservation était libérée | Marquer l'envoi occupé avant de le relire | **fait (V2, 2026-12-10)** : l'envoi est marqué occupé (`claim`) avant d'être relu ; l'annulation et la purge le prennent aussi, et attendent la fin d'un morceau en cours. Test `TestAnAbortDuringAWriteLeavesNothing`, qui échoue sur l'ancien code. |
| 3.4, 3.5 | Vérifié par chemin puis utilisé par chemin dans `.protoflix`, et un `.protoflix` remplacé par un lien ferait effacer des `*.part` ailleurs. Il faut un accès local en écriture à la racine (un partage SMB du foyer). | Passer par `os.OpenRoot` et refuser un `.protoflix` qui n'est pas un vrai dossier | **fait (V2, 2026-12-10)** : seul un vrai dossier `.protoflix` est pris (un lien est ignoré), et chaque effacement passe par `os.OpenRoot` de la racine de la bibliothèque (`removeStaged`). Test `TestALinkedStagingFolderIsLeftAlone`, sous Linux. |
| 3.6 | L'analyse des couleurs d'une affiche accepte 40 Mpx, soit jusqu'à environ 320 Mo pour un PNG de 16 bits, deux à la fois | Gardé : les originaux de TMDB montent à 33 Mpx | accepté |
| 3.6 | Un fichier hostile peut dépasser de quelques centaines de Mo le plafond total des aperçus (2 Gio), vérifié seulement avant chaque génération | Vérifier aussi pendant | **fait (V2, 2026-12-01)** :<br>– Le dossier de travail est mesuré toutes les 2 s pendant la génération. Au-delà de la place restante (512 Mio au plus par fichier), le travail s'arrête et rien n'en reste.<br>– Test `TestPreviewsStopWhenTheyOutgrowTheirRoom`. |
| 3.8 | Coût d'une analyse complète et d'une analyse incrémentale, réveils des disques | Mesuré en zone 13 : le Pixel était occupé | zone 13 |

Constaté en passant : `TestToneTableInAConversion` (`transcoding/ffmpeg`) échoue sur ce PC, avec ou sans les changements de l'audit : le filtre `lut3d` manque au FFmpeg installé. C'est le domaine de la session Architecture.

## Zone 4 — Requêtes sortantes et données reçues

- **4.1 Client sortant commun (`platform/outbound`).** Tout appel sortant passe par lui :
  réseau local et adresses réservées refusés (IPv4, IPv6, IPv4 dans IPv6, rebond DNS,
  redirections), délais, taille maximale des réponses, `User-Agent` sans donnée du foyer.
  Recherche de tout `http.Get` ou client créé à côté.
- **4.2 Métadonnées (ADR 0016).** Réponses hostiles ou énormes, images, clés d'API des
  fournisseurs, rien du foyer envoyé au-delà du titre cherché.
- **4.3 TV en direct.** Listes M3U et XMLTV hostiles, logos (revoir novembre), FFmpeg qui
  suit les redirections sans filtre (risque accepté en novembre : revoir s'il tient pour la
  V1), Freebox et box locale.
- **4.4 Téléchargements, debrid, torrent, Torznab, qBittorrent, Transmission.** Adresses
  de démons locales autorisées sans ouvrir le reste du réseau, secrets chiffrés, quotas,
  délai d'inactivité (risque ouvert de novembre), fichiers reçus traités comme hostiles.
- **4.5 Sous-titres (OpenSubtitles) et bandes-annonces.** Tailles, encodages, balises dans
  les sous-titres (W : rendu sans HTML ; M/T : rendu sans interprétation).
- **4.6 YouTube Music (ADR 0049, 0051).** QuickJS borné (mémoire, temps), connexion par
  code TV, jetons Google stockés chiffrés, aucun jeton dans les journaux.
- **4.7 Opt.** Mise en cache des réponses de métadonnées, appels groupés, reprise après
  échec sans tempête de requêtes.

### Résultats de la zone 4 (2026-11-29)

Relu sur le code en deux moitiés parallèles : d'un côté la TV en direct, les téléchargements et les sous-titres ; de l'autre les métadonnées, YouTube Music, les modules et le client sortant commun. Les appels réseau qui ne passent pas par le client commun ont été cherchés dans tout le serveur. Chaque constat a été vérifié. Les tests de la TV en direct et du module torrent échouent sur l'ancien code. Aucun appel réseau réel n'a été fait.

#### Défauts corrigés

| # | Gravité | Défaut | Correctif |
|---|---|---|---|
| 4.4 | Moyenne | Module torrent intégré : sa liste d'adresses interdites n'avait pas `::`, qui mène à la machine elle-même sous Linux, ni NAT64, 6to4 ou les plages de documentation. Un compte qui peut télécharger donnait un magnet `tr=http://[::]:8096/…` et faisait appeler les ports du serveur ou un qBittorrent local, chemin compris. | Les plages du client commun (`platform/outbound`) recopiées dans le module, qui ne peut pas l'importer. Elles servent aussi à la liste noire des pairs. Test `TestTheUnspecifiedAndCarriedAddressesAreRefused`. |
| 4.4 | Moyenne | Les magnets allaient tels quels à qBittorrent et Transmission. Un compte qui peut télécharger y mettait un traqueur, une source web (`ws`) ou une source exacte (`xs`) sur n'importe quelle adresse du réseau de la maison, et le démon la demandait. | Le serveur reconstruit le magnet : l'empreinte, le nom, et au plus 30 traqueurs en http, https ou udp sur une adresse publique (vérifiée au moment de l'ajout). `ws`, `xs`, `as` et `x.pe` sont retirés. Test `TestMagnetsAreCleanedBeforeTheDaemon`. |
| 4.3 | Faible | TV en direct : une liste désactivée ou supprimée, ou dont le réseau local est retiré, laissait ses flux tourner. Tant que quelqu'un continuait à demander les segments, la chaîne et son FFmpeg vivaient, même pour un flux lisant une adresse de la maison qui n'était plus permise. | Chaque fichier d'un flux revérifie que la chaîne est encore montrée, et arrête le flux sinon. Modifier ou supprimer une liste arrête ses flux. Test `TestAStreamStopsWhenItsChannelGoes`. |
| 4.6 | Faible | En mode « Internet public », le client commun ne refusait pas les ports du serveur sur une adresse publique de la machine elle-même (son IPv6 globale, l'adresse d'un VPS). | Refusés dans ce mode aussi. Couvert par les tests existants ; **pas de test dédié** : ce PC n'a pas d'adresse publique. |
| 4.2 | Faible | La clé de bande-annonce venue de TMDB n'était pas vérifiée à la source (elle l'était à l'enregistrement). | Vérifiée aussi à la source. |

#### Confiés à la session « Module YouTube Music » (2026-11-29)

Ces corrections touchent ses fichiers, qui peuvent être en cours de travail :

1. **Moyenne.** Le module n'a aucun contrôle d'adresse, alors que son manifeste promet « Le réseau local reste refusé ». Il peut joindre 127.0.0.1 sur tout port (`/metrics` et `pprof` compris quand l'écoute d'exploitation est active), la box et le NAS. Il suit aussi toute redirection.
2. **Moyenne.** L'accueil YouTube est mis en cache par type de visiteur, pas par compte : un invité voit les goûts d'un autre (« Parce que vous écoutez X »), et les administrateurs partagent une entrée.
3. **Moyenne.** Le jeton Google (renouvellement compris) est rangé en clair dans `account.json`. Le scellement par le broker existe mais n'est pas utilisé.
4. **Faible.** QuickJS n'a ni délai ni plafond de mémoire propres.
5. **Faible.** Adresses googlevideo signées, qui portent l'IP publique du serveur, dans les messages d'erreur ; liens et images du module non vérifiés par le serveur ; pas de plafond de taille ni de quota pour les titres de passage.

#### Points sains

- **4.1** : le client commun vérifie l'adresse **réellement composée**, dans `Dialer.Control`, ce qui couvre le rebond DNS et chaque tentative. Il ignore `HTTP_PROXY`, revérifie chaque redirection (5 au plus, sans `Referer`) et refuse les plages privées, réservées, NAT64 et 6to4 (jugées par l'IPv4 qu'elles portent) et les métadonnées des nuages. Tailles et délais sont bornés, et la partie après « ? » est retirée des erreurs. Les appels qui le contournent ont tous une cible fixe ou choisie par l'administrateur : migration depuis Jellyfin ou Emby, relais de notifications, Docker par son socket, la Freebox, la passerelle de la maison, et le serveur lui-même après une mise à jour.
- **4.2** : TMDB et MusicBrainz passent par le client commun avec une liste d'hôtes. Ne partent que le titre et l'année analysés, la langue et les identifiants publics ; aucune donnée de compte. La clé TMDB est scellée et jamais renvoyée. Le texte des fournisseurs est affiché comme du texte, jamais comme du HTML.
- **4.3** : M3U de 32 Mio (aussi après décompression), 5 000 entrées ; flux http(s) seulement ; FFmpeg avec une liste de protocoles par schéma. Logos de 512 Kio, type lu dans les octets, pas de SVG. La portée TNT appartient à la source, pas au spectateur : il n'y a pas de fuite d'un spectateur à l'autre (piste de la zone 2 écartée).
- **4.4** : les téléchargements et les liens débridés passent par le client commun. Torznab ne garde que des magnets. Le moteur intégré coupe les sources web, WebTorrent, les pairs et nœuds DHT privés. Les secrets sont scellés, et les erreurs montrées aux comptes ne portent ni adresse ni mot de passe.
- **4.5** : sous-titres de 2 Mio, en UTF-8 valide, sans caractère de contrôle, 32 par fichier. Leurs balises sont retirées, et ils sont affichés comme du texte sur le web, le téléphone et la TV. La clé YouTube d'une bande-annonce est vérifiée, et la lecture passe par youtube-nocookie.
- **4.6, côté serveur** : jetons jamais montrés ni journalisés ; routes réservées à l'administrateur ou aux adultes qui peuvent télécharger ; `videoId` vérifié avant tout chemin ; QuickJS sans `std` ni `os` ; environnement du module réduit.

#### Ouverts

| # | Sujet | Proposition | Qui décide |
|---|---|---|---|
| 4.3 | Logos de chaîne et images de programme servis pour une liste désactivée ou une chaîne hors TNT, à qui en connaît l'identifiant | Mêmes contrôles que `Watch` | **fait (V2, 2026-12-01)** :<br>– Logos et images de programme passent par le même filtre que la liste des chaînes et `Watch`. Une liste désactivée ou une chaîne Freebox hors TNT ne donnent plus rien, même à qui connaît l'identifiant.<br>– Test dans `TestPlaylists`. |
| 4.3 | Guide XMLTV d'un seul élément énorme (256 Mio) : plusieurs centaines de Mio en mémoire. Le `Referer` est gardé dans les redirections du client des listes. Rebond DNS entre la vérification et FFmpeg. | Décoder seulement le premier titre et la première description de chaque élément ; retirer le `Referer` ; étendre le texte du risque accepté de novembre | à faire |
| 4.4 | Un traqueur nommé par un hôte est vérifié à l'ajout, mais le démon le résout de nouveau : un rebond DNS reste possible | Accepté : le démon lui-même est à la charge de l'administrateur | accepté |
| 4.6 | Un module peut poser `X-Forwarded-For`, `Forwarded` et `Cookie` sur ses requêtes | Les refuser dans le broker | **fait (V2, 2026-12-01)** :<br>– Le broker refuse `Forwarded`, `X-Forwarded-*`, `X-Real-IP` et les en-têtes de même rôle.<br>– `Cookie` reste permis : le module qBittorrent ouvre sa session avec un cookie, et un module n'en connaît pas d'autre.<br>– Test dans `TestFetchThroughTheBroker`. |
| — | Les cinq points du module YouTube Music ci-dessus | **Faits en d11eac10** (module 1.0.8) : le module refuse la machine et le réseau locaux au moment de la connexion (après DNS), et ne suit que les adresses https de YouTube et Google. Jeton Google scellé (l'ancien fichier en clair est scellé puis effacé). Accueil mis en cache par compte. QuickJS borné (60 s, 384 Mio). Erreurs sans la partie après « ? ». Son plafonné à 512 Mio. Côté serveur : images et liens du module filtrés, 4 titres de passage préparés à la fois au plus. | fait |

## Zone 5 — Modules

- **5.1 Protocole (`docs/api/module-protocol.md`).** Ce qu'un module peut demander au
  serveur ; chaque appel vérifié contre les droits déclarés au manifeste.
- **5.2 Isolation (`modules/sandbox`).** Processus séparé, environnement vide, Landlock et
  seccomp quand présents, ressources plafonnées, comportement sans Landlock (Pixel 6).
- **5.3 Surfaces et écrans décrits (ADR 0030, 0037, 0038).** Un module ne peut injecter ni
  script ni lien dangereux dans le web, le téléphone ou la TV ; URL d'images et d'actions
  filtrées ; textes jamais interprétés comme HTML. W/M/T vérifiés séparément.
- **5.4 Dépôt et signatures (ADR 0022, 0024, `pfrepo`).** Signature vérifiée avant
  d'exécuter ; retour à une ancienne version refusé ; dépôt tiers clairement signalé.
- **5.5 Soumissions (ADR 0039).** Revue des modules communautaires, ce qui est vérifié
  automatiquement, ce qui ne l'est pas.
- **5.6 Icônes (ADR 0058).** SVG ou images de module nettoyés.
- **5.7 Opt.** Coût d'un module au repos (mémoire, réveils), démarrage à froid.

### Résultats de la zone 5 (2026-11-29)

Relu sur le code en deux moitiés parallèles : d'un côté le protocole, l'isolation et le coût d'un module au repos ; de l'autre les surfaces et les icônes sur les trois clients, le dépôt signé et les soumissions. Chaque constat a été vérifié. Rien n'a été lancé sur le Pixel, et la protection de la mémoire du serveur n'a été vue qu'à la compilation pour Linux arm64.

#### Défauts corrigés

| # | Gravité | Défaut | Correctif |
|---|---|---|---|
| 5.2 | Moyenne | Les **surfaces échappaient à l'accord** de l'administrateur. L'offre d'installation ne les montrait pas, l'empreinte d'accord ne les comptait pas, et une mise à jour officielle installée seule pouvait ajouter un formulaire montré à tout le monde sur l'accueil ou le lecteur. | Emplacement et audience comptent dans l'empreinte d'accord. Une surface nouvelle, déplacée ou montrée à plus de monde devient un droit ajouté (`surface:…`), qui demande un nouvel accord. L'offre liste ses surfaces (`surfaces`, contrat à jour). Test `TestNewSurfacesAndPublicReceivesNeedConsent`. |
| 5.1 | Moyenne | Une mise à jour pouvait élargir ce que reçoit `network_public` (un secret, ce qu'on regarde) sans nouvel accord, puis s'installer seule. | Comparé comme pour un hôte nommé (`network.public ← …`). Même test. |
| 5.2 | Moyenne | Sans Landlock (le Pixel 6), un module tourne sous le compte du serveur : il pouvait écrire dans la mémoire du serveur par `/proc/<pid>/mem`, ce qui revient à exécuter du code dans le serveur. | Le serveur se rend non « dumpable » au démarrage : ses fichiers `/proc` appartiennent alors à root. **Vérifié sur le Pixel le 2026-11-30** (`/proc/<pid>/mem` du serveur à root). Le service média est resté « dumpable » : sans cela, il ne lançait plus FFmpeg sous son compte sur le Pixel, ce qui a coupé la vidéo environ 1 min 40 le 2026-11-30 (retiré en 057789ef). Il n'en a pas besoin, car aucun module ne partage son compte. Il est redevenu non « dumpable » en 4ff70781, une fois le dossier passé par descripteur (vérifié sur le Pixel). Le reste de ce risque est dans les ouverts. |
| 5.1 | Faible | Une erreur imprévue (`panic`) dans le traitement d'un appel de module faisait tomber tout le serveur. | Elle ne fait plus échouer que cet appel. Test `TestAPanickingHandlerFailsOneCall`. |
| 5.3 | Faible | Les textes des surfaces gardaient les caractères invisibles et les inversions de sens (U+202E…), que les textes du manifeste retiraient déjà. | Même filtre que le manifeste. Test `TestModuleTextLosesInvisibleCharacters`. |
| 5.5 | Faible | `pfrepo community` affichait tels quels, dans le terminal du relecteur, les messages, le nom et la fiche venus d'un auteur. Des séquences d'échappement pouvaient y réécrire des lignes, cacher un constat ou écrire dans le presse-papiers. Le téléchargement de `community fetch` n'avait pas de borne. | Affichage nettoyé (`shown`) ; le service refuse ces caractères dans les messages ; téléchargement borné. Test `TestAuthorsTextIsShownInert`. |
| 5.4 | Faible | Un index signé pouvait se dire valable 90 jours : une clé d'index volée, ou la machine qui la garde, gardait les serveurs aussi longtemps sur un vieil index. | 14 jours au plus. L'index officiel vit 7 jours et il est signé de nouveau chaque jour. |
| 5.6 | Faible | Les tracés d'icônes n'étaient vérifiés que caractère par caractère : un nombre comme `1e39` devenait l'infini, et des milliers de nombres coûtaient à chaque client qui dessine. | ±1 000 et 512 nombres au plus. Test `TestIconNumbersAreBounded`. |

#### Confiés aux sessions web et TV (2026-11-29)

- **Moyenne.** Sur le web et la TV, **rien n'indique qu'un écran vient d'un module**. Un module tiers peut nommer une entrée « Compte » ou « Paramètres » et servir un formulaire « Mot de passe ProtoFlix », dont le contenu tapé part au module. Le téléphone affiche déjà « Module … ». À faire sur le web et la TV : la même mention sur les pages, les rangées, les formulaires et les confirmations.
- Le web montre les surfaces de l'offre dans la boîte d'installation.
- **Fait sur le web (9afec3e9).** Mention sur chaque écran de module, avec la source quand il n'est pas officiel. Une entrée de menu non officielle qui imite une entrée du site (accents, casse et lettres cyrilliques ou grecques semblables ignorés) ou qui contient « ProtoFlix » est montrée comme « Module « nom » », avec une icône neutre. Les icônes d'engrenage, de cloche et de recherche lui sont refusées. La boîte d'installation montre les surfaces et les droits ajoutés.
- **TV : faite** par sa session (`a19044bf`, compilée, pas encore vue sur la TV). « Module « nom » » apparaît sur les pages, les sections, les cartes de l'accueil, les confirmations, les menus et les formulaires, avec « · source X » pour un module non officiel.
- **Serveur** : chaque surface listée porte maintenant `module_name` et `module_source` (`official` ou le nom du dépôt), pour que les clients montrent le nom et la source plutôt que l'identifiant. Test `TestSummariesNameTheirModule`. Le téléphone les montre depuis 89a92cf3 (en-tête, formulaire, confirmation ; compilé, pas essayé sur l’appareil).

#### Points sains

- **5.1** : trames de 2 Mio au plus, et JSON mal formé qui clôt la conversation ; 32 appels en cours au plus ; 10 s pour écrire. `net.fetch` est borné (4 à la fois, 1 Mio envoyé, 8 Mio reçus, port 443 pour les hôtes déclarés) et vérifie l'adresse après DNS. Un module ne peut appeler que hello, log, fetch, seal et open, plus ce que le serveur lui ouvre. Un module non officiel ne peut pas prendre l'identifiant d'un rôle officiel.
- **5.2, avec Landlock** : le module lit et exécute son dossier de programme, et écrit son dossier de données, sans pouvoir y créer de lien, de tube ni de socket. seccomp refuse ptrace, `process_vm_*`, io_uring, bpf, `perf_event_open`, keyctl, mount, unshare et setns, et tout socket sans `network_raw`. Environnement réduit à HOME et TMPDIR ; descripteurs fermés ; `NO_NEW_PRIVS` ; mémoire de 1 Gio, 2 048 tâches ; tué avec son groupe. Hors de Linux, les modules externes ne tournent pas.
- **5.3** : une surface n'a **aucun lien** : seulement `open_item`, `play`, `open_surface` et `invoke`. Il n'y a donc ni `javascript:`, ni `intent:`, ni adresse externe. Une image est une ressource du module ou un titre, et son adresse est faite par le serveur, avec les droits du spectateur. Un module ne déclare que ses propres surfaces. Il ne reçoit qu'un pseudonyme par compte, et le cache est séparé par compte. Les trois clients dessinent ce texte comme du texte.
- **5.4** : signatures Ed25519, un préfixe par rôle, sur les octets exacts. La clé racine officielle est dans le binaire. La version signée est revérifiée avant chaque démarrage, et le manifeste déballé doit égaler le signé. Planchers de version, révocations gardées, index qui expirent. Archives déballées sans lien ni chemin qui sorte. Un dépôt tiers ne peut ni remplacer un module officiel, ni en prendre l'identifiant. Mises à jour seules : officielles, et sans droit ajouté.
- **5.5** : seul un auteur qui a accepté les conditions soumet ; 8 Mio par fichier, 5 par jour, 50 Mio par auteur. Les fichiers ne sont jamais exécutés. La relecture est refaite sur la machine du relecteur, et le service n'a aucune clé de signature : rien ne sort sans quelqu'un.
- **5.7** : au repos, environ 5 goroutines par module et aucun réveil côté serveur ; un processus résident par module. Le démarrage hache les fichiers du module.

#### Ouverts

| # | Sujet | Proposition | Qui décide |
|---|---|---|---|
| 5.2 | **Sans Landlock (le Pixel 6)**, un module reste sous le compte du serveur : il lit et réécrit la base, la clé, les autres modules et la bibliothèque. C'est accepté par l'ADR 0024, mais cela vaut aussi pour les mises à jour officielles installées seules : un dépôt officiel compromis donnerait ce serveur. | Faire tourner les modules sous un autre utilisateur, par l'assistant privilégié qui existe déjà. En attendant, **suspendre la mise à jour automatique des modules tant que l'isolation n'est pas complète** : elle se ferait alors en un clic. | **fait (V2, 2026-12-10)**, comme décidé : sans Landlock, la vérification quotidienne continue et l'offre reste, mais rien ne s'installe seul ; un clic l'installe. Test `TestNoLandlockNoUpdateOnItsOwn`. |
| 5.2 | Ni disque, ni processeur bornés : un module peut remplir le disque de la base ou occuper tous les cœurs (seulement en priorité basse) | Un cgroup par module (`Delegate=`), ou au moins `RLIMIT_FSIZE` et une surveillance de son dossier | **fait (V2, 2026-12-10)**, les deux, ADR 0024 « Bornes du disque et du processeur » :<br>– Fichier borné à 1 Gio, ou à 90 % de la place libre pour un module d'acquisition (le torrent écrit un film) ; surveillance du disque toutes les 30 s : 2 Gio de dossier au plus hors acquisition, et sous 2 Gio ou 2 % libres le plus gros module s'arrête jusqu'à un clic. Test `TestDiskGuardStopsWhatFillsTheDisk`.<br>– Un cgroup par module (`Delegate=cpu memory pids`, `ProtectControlGroups=private`) : un cœur, poids 20, mémoire cache comprise, 512 tâches. Tests `TestModuleCgroupsBoundEachModule`, `TestNoCgroupsWithoutDelegation`, et `TestCgroupsUnderSystemd` sous l'unité durcie (portable, systemd 259).<br>– **Reste** : sans délégation (Docker, systemd sans la ligne), les limites du lanceur seules, signalées (`no_limits`) ; le vrai .deb à essayer sur le Pixel. |
| 5.4 | Révoquer la clé qui avait posé le plancher de version remet ce plancher à zéro : toute vieille version signée par une autre clé valable redevient installable | Garder le plus haut numéro signé par une clé non révoquée | **fait (V2, 2026-12-01)** :<br>– Le magasin garde, pour chaque module, la plus haute version signée par chaque clé. Révoquer la clé du plancher le ramène à ce que les clés encore sûres ont signé, et non plus à zéro.<br>– Test `TestRevokedKeyLeavesTheOthersFloor`.<br>– **Limite** : un état antérieur à cette version ne connaît que la clé du plancher. |
| 5.4 | Pas de retrait d'une seule version (seule la révocation d'une clé existe). Pas de lien entre une soumission acceptée et ce qui est signé. Le canal communautaire de l'ADR 0039 n'est pas fait : il faudra y signer le canal dans la version, avant d'ouvrir les identifiants `x.`. | Avant d'ouvrir les soumissions | à faire |
| 5.4 | La clé racine est encore sur ce PC | La mettre hors ligne (déjà noté) | propriétaire |
| 5.7 | Tous les modules démarrent avec le serveur, et un moteur par module décrit | Démarrer au premier appel ; un moteur commun | à faire |

## Zone 6 — Entre serveurs et à distance

- **6.1 Liens entre serveurs (ADR 0050).** Invitation, signature des messages, rejeu,
  droits d'un serveur ami (ce qu'il voit, ce qu'il copie), révocation, limite de débit.
- **6.2 Point de rendez-vous et perçage (ADR 0052, `pfmeet`).** Usurpation d'un serveur,
  amplification UDP, ce que le point de rendez-vous apprend, déni de service.
- **6.3 Workers distants (ADR 0020).** Enrôlement, jetons révocables, résultats validés,
  ce qu'un worker compromis obtient.
- **6.4 Relais de notifications (ADR 0034, `relay/`).** Enregistrement d'un appareil,
  usurpation, contenu des notifications (aucun titre en clair si c'est le choix), abus du
  relais pour envoyer à n'importe qui.
- **6.5 Télécommande et diffusion depuis le téléphone (ADR 0044).** Qui peut piloter quel
  appareil ; un téléphone d'un autre compte ne pilote pas la TV ; jumelage.
- **6.6 Découverte locale.** Ce que le serveur annonce sur le réseau, ce que le client croit
  (M/T : un faux serveur sur le Wi-Fi peut-il récolter un mot de passe ?).
- **6.7 Opt.** Débit et latence d'un lien distant ; reprise après coupure.

### Résultats de la zone 6 (2026-11-30)

Le code a été relu en deux moitiés parallèles. D'un côté, les liens entre serveurs, le point de rendez-vous et le perçage, sur la base des deux relectures de novembre (R1 à R5). De l'autre, le relais de notifications, la télécommande, la découverte locale et les workers distants. Chaque constat a été vérifié dans le code. Rien n'a été lancé sur le Pixel ni sur OVH. **Le relais et pfmeet corrigés ne sont pas encore déployés** : ils tournent sur OVH, ce qui demande votre accord.

**6.3 Workers distants** : non implémentés. Un processus « worker » sans rôle API ne fait qu'écrire dans le journal. Rien n'écoute et rien n'accepte de travail venu d'ailleurs.

#### Défauts corrigés

| # | Gravité | Défaut | Correctif |
|---|---|---|---|
| 6.1 | **Haute** (point de rendez-vous activé des deux côtés) | Le serveur qui accepte une invitation acceptait une connexion percée de **n'importe quelle clé**. Il envoyait ensuite le secret de l'invitation sur cette connexion, avant de vérifier la clé. Quelqu'un sur le chemin UDP (Wi-Fi, fournisseur) lit le jeton d'invitation en clair et s'inscrit avec. Il reçoit le secret, et s'en sert pour créer chez l'invitant un lien vers **son** serveur, au nom du compte qui invitait. | Les deux côtés vérifient que la clé est celle dont le code porte l'empreinte : à l'accueil de la connexion, et avant d'envoyer le secret. Test `TestAnAcceptedInvitationTakesOnlyTheInvitersKey`. |
| 6.4 | Moyenne | Relais : derrière Caddy, toutes les requêtes viennent de 127.0.0.1. La limite de « 30 inscriptions par adresse » valait donc **pour le monde entier**. Un seul client bloquait toutes les inscriptions de téléphones, et pouvait remplir la table pour de bon, car les poignées jamais servies n'expiraient pas. La signature était vérifiée avant toute limite. Le cache anti-rejeu était parcouru en entier à chaque envoi, sous le verrou commun. Au-delà de 50 000 compteurs, tous étaient effacés, ce qui levait toutes les limites. | L'adresse comptée est celle que Caddy a vue (`X-Forwarded-For`, cru seulement depuis la boucle locale ; IPv6 comptée par /64). 600 requêtes par minute et par adresse, **avant** la signature. Cache anti-rejeu nettoyé toutes les 30 s et plafonné. Seuls les compteurs expirés sont retirés. Une poignée jamais servie part au bout de 7 jours, une poignée inutilisée au bout d'un an. Tests `TestTheLimitCountsTheCallerBehindTheProxy`, `TestUnusedHandlesExpire`. |
| 6.4 | Moyenne | Relais : une poignée appartenait au jeton FCM, et le premier serveur qui écrivait la gardait. Un téléphone connecté à un second serveur (celui d'un ami, ou une réinstallation) recevait la même poignée. Le second serveur était refusé (`403`) et effaçait sans bruit sa cible : **plus jamais de notification** de son propre serveur. | Une poignée neuve à chaque inscription, 8 au plus par jeton. ADR 0034 à jour. Test `TestEachServerGetsItsOwnHandle`. |
| 6.5 | Moyenne | Télécommande : un accord appartenait à la TV, pas au compte connecté dessus. Sur une TV familiale, l'invité accepté par A pilotait aussi la session de C, et voyait son état, sans que C ait rien accepté. | L'accord est celui du compte de la TV qui l'a donné. La liste et le retrait des accords ne portent que sur ce compte. Test `TestAGrantBelongsToTheTVAccount`. |
| 6.5 | Moyenne (côté serveur) | N'importe quel compte pouvait redemander toutes les 60 s, jusqu'à un « OK » donné par habitude. | Après un « Refuser », le même compte ne peut plus demander cette TV pendant une heure (`403 refused`, contrat à jour). Test dans `TestRefusedAndExpired`. La partie TV est confiée (voir plus bas). |
| 6.2 | Moyenne | pfmeet : une seule adresse IPv4 (35 ports) ou un /64 remplissait les 200 000 jetons et adresses. Les invitations et les liens par le point de rendez-vous échouaient alors pour tout le monde. | 64 ports et 1 024 nouveaux jetons par machine (IPv4 ou /64 IPv6) à la fois. Test `TestOneMachineCannotFillTheTables`. |
| 6.2 | Moyenne | Un « seen » forgé, à l'adresse source du point de rendez-vous, lançait à chaque paquet une goroutine, des lectures de base, une résolution DNS et des envois UDP. | Une réinscription toutes les 5 s au plus. Le témoin dans le protocole reste ouvert. |
| 6.7 | Moyenne | Copies : une copie coupée (mise à jour nocturne, coupure Internet de plus de 75 s) laissait ses fichiers `.part` sur le disque pour toujours. Une copie en cours lors d'un redémarrage restait « en cours » indéfiniment. | Le dossier de travail est retiré quand une copie échoue. Au démarrage, une copie interrompue est marquée `failed` (`interrupted`). La reprise reste ouverte. |
| 6.1 | Faible | **Une copie emportait les originaux** quel que soit le profil du propriétaire du lien : pas de copie hors ligne permise, ou qualité plafonnée hors de la maison. Un compte limité liait son propre second serveur et copiait. | « copier » vaut « lire » pour un propriétaire qui n'est ni administrateur ni autorisé hors ligne en qualité d'origine. Le catalogue le dit, et un changement de profil coupe ce qui est en cours. **Conséquence** : par défaut, un adulte n'a pas la copie hors ligne, donc ses partages « copier » deviennent « lire » tant que l'administrateur ne la lui ouvre pas. Test `TestCopyFollowsTheOwnersPolicy`. |
| 6.1 | Faible | Une connexion percée survivait au retrait ou à la suspension du lien (maintenue en vie des deux côtés), et n'avait aucune limite par adresse avant la vérification de signature. | Fermée à la suspension, au retrait et au retrait par l'autre serveur. Mêmes limites par adresse que la voie directe, plus des délais de lecture. |
| 6.1 | Faible | Pendant 5 minutes après un partage retiré, les pages suivant la première venaient encore de l'ancien catalogue : titres, résumés et analyses des œuvres retirées. | Le catalogue en mémoire porte ce qu'il partageait. Un changement le refait aussitôt, pages suivantes comprises. |
| 6.1 | Faible | Genres sans longueur bornée (16 Mio chacun, dans les mots de recherche) et repères de fichier sans nombre borné, venus d'un serveur lié. | 64 caractères par genre, 32 repères par fichier. |
| 6.7 | Faible | Copie : un `206` qui ne reprenait pas là où on s'était arrêté, ou un `416`, était écrit à la suite du fichier, sans que rien le remarque quand l'empreinte manque. | Seuls `200` et un `206` qui reprend au bon octet sont acceptés. |
| 6.1 | Faible | Un proxy des variables d'environnement cachait l'adresse composée au contrôle de connexion. Une adresse qui prend la connexion sans jamais répondre bloquait les suivantes pendant tout l'appel (30 min pour une synchronisation). | Aucun proxy. 1 min au plus pour les en-têtes de réponse. |
| 6.2 | Faible | Plus de 64 jetons (liens et invitations) : seul le premier paquet arrivait au point de rendez-vous, qui en prend un par seconde. | Les paquets suivants attendent 1,1 s. |
| 6.6 | Faible | mDNS : le serveur répondait aux questions de toute source, Internet compris, sur une machine avec un pont privé (Docker sur un VPS). La réponse amplifie environ 5 fois et donne le nom et l'adresse interne. Il n'y avait aucune limite de réponses. | Seules les questions venues du réseau de l'interface reçoivent une réponse, et au plus une réponse par seconde (RFC 6762). Test `TestOnlyTheLocalNetworkIsAnswered`. |
| 6.7 | Faible | Catalogues, compteurs et réanimations d'un lien supprimé restaient en mémoire (environ 13 Mio pour une grande bibliothèque). | Libérés à la suppression. |

#### Confiés aux sessions TV et téléphone (2026-11-30)

- **TV, Moyenne.** Une demande de pilotage passait l'application au premier plan, même pendant la lecture d'une autre application. « Accepter » avait le focus par défaut. Une nouvelle demande remplaçait celle déjà affichée, si bien que l'invite pouvait changer de compte juste avant l'appui sur OK. À faire : focus sur « Refuser », pas de passage au premier plan pour une demande, et une demande ignorée tant qu'une autre est affichée.
- **TV, Faible.** Le « ok » d'un invité déjà accepté pouvait appuyer sur « Accepter » à la demande d'un autre compte. À faire : ignorer les touches venues d'un téléphone tant qu'une demande est affichée.
- **TV, Moyenne.** Un faux serveur sur le Wi-Fi peut reprendre le nom du vrai : la TV ne montre que le nom, et met le focus sur la première réponse. À faire : montrer l'adresse, et signaler deux serveurs du même nom.
- **TV et téléphone, Faible.** La recherche de serveurs n'a pas de plafond. À faire : 16 serveurs affichés au plus. Le téléphone doit aussi afficher le refus d'une TV (`refused`).
- **Fait sur la TV (8f1386c4).** Une demande de pilotage ne fait plus passer ProtoFlix au premier plan : un message court invite à l'ouvrir. Le focus part sur « Refuser ». Une seconde demande est ignorée tant que la première est affichée, et les touches venues d'un téléphone aussi. L'écran de connexion montre l'adresse de chaque serveur trouvé, et signale en rouge deux serveurs du même nom. Compilé, mais pas essayé sur la TV.
- **Fait sur le téléphone (2df62642).** La recherche de serveurs est plafonnée : 32 en attente, 16 serveurs. Le code est commun, la TV en profite aussi. Le refus d'une TV s'affiche. Compilé, mais pas essayé sur un appareil.

#### Points sains

- **6.1** : la signature couvre la méthode, le chemin, le lien, la date, le nonce et l'empreinte du corps. Une réponse est liée à la signature de la requête, et une erreur non signée compte comme injoignable. Le secret d'invitation est à usage unique, et la clé du code est épinglée par empreinte. Les droits sont relus à chaque requête : bibliothèques visibles, âge, titre avant bibliothèque, titres reçus jamais retransmis. Les réponses en cours sont coupées en moins de 5 s quand les droits baissent. Tout ce qu'envoie un serveur lié est borné : tailles, nombres, textes, types d'images lus dans les octets. Les chemins venus d'un pair sont nettoyés, et les lectures passent par `os.Root`. Les adresses dangereuses sont refusées à la connexion même.
- **6.2** : une réponse n'est jamais plus grosse que le paquet reçu. Les présentations ne vont qu'aux adresses prouvées par un témoin, et pfmeet ne garde que des compteurs. Le perçage n'accepte les sondes que de l'IP présentée. TLS 1.3 est mutuel, avec clés épinglées.
- **6.4** : le contenu est chiffré sur le téléphone (AES-256-GCM, clé tirée sur l'appareil pour chaque inscription). Le relais et FCM ne voient que la poignée, le jeton, environ 3 Kio chiffrés et l'heure. Un envoi est signé Ed25519 et protégé du rejeu, et une poignée n'est écrite que par son serveur. Le serveur n'envoie qu'aux comptes actifs ayant une session sur l'appareil. À la déconnexion, la cible est retirée avant la sortie. Le téléphone refuse un message qui ne s'ouvre pas, ou vieux de plus de 2 jours.
- **6.5** : l'identité de la TV vient de sa session. Commandes et demandes ne vont qu'aux sessions de cet appareil, et l'état de la TV qu'à son compte et aux comptes acceptés. Seule la TV répond à une demande. Les commandes forment une liste fixe, sans adresse ni texte libre, avec des identifiants vérifiés, 20 par seconde au plus. La TV ignore une commande de plus de 30 s.
- **6.6** : l'annonce ne contient que le nom du serveur, le port et `api=v1` : ni version, ni compte. Elle ne se fait que sur les interfaces privées et peut être coupée. La découverte ne sert qu'à l'écran de connexion : un serveur enregistré n'est jamais redirigé par une fausse annonce.
- **6.7** : un pacer par lien, partagé par ses flux et ses copies. La fenêtre QUIC permet environ 80 Mio/s par flux à 50 ms. Tunnel de 16 connexions réutilisées. Les goroutines s'arrêtent avec leur connexion.

#### Ouverts

| # | Sujet | Proposition | Qui décide |
|---|---|---|---|
| 6.1 | Le secret d'invitation part tel quel. Sur une adresse en HTTP simple de la maison (une adresse DHCP qui a changé), l'appareil qui répond le reçoit. | N'envoyer qu'une preuve liée à la clé de celui qui accepte (`HMAC(SHA-256(secret), clé, lien, date)`). Le protocole change : les deux côtés doivent être à jour. | **fait (V2, bd53cae1, 2026-12-10, session Liens)** : seule la preuve HMAC voyage, liée à la clé qui signe et au lien ; erreur unique `invite_unusable`. Relecture indépendante du 2026-12-10 : correct. La date n'est pas dans la preuve mais la signature de la requête la couvre (5 min) et l'invitation ne sert qu'une fois. B5 **accepté par le propriétaire (2026-12-10)** : un intermédiaire qui laisse passer la poignée de main puis jette la réponse consomme l'invitation sans qu'aucun lien ne se fasse. Il ne lit rien et ne se lie pas à la place du serveur (tout est signé, la preuve est liée à la clé de celui qui accepte) : c'est un refus de service, que l'on règle en refaisant une invitation. Une confirmation en deux temps changerait le protocole pour ce seul cas. Corrigés en be25ad39 (session Liens) : le HTTPS propre s'écrit `https+pin://` et, comme une adresse IP, n'accepte plus de certificat d'autorité (`TestAuthorityOnlyAtAName`) ; chaque réponse est revérifiée contre la clé épinglée, connexions réutilisées comprises (`TestOwnHTTPSIsPinned`). B4 **corrigé** (session Liens, 2026-12-10) : l'empreinte du secret d'une invitation et la graine d'un lien sont scellées par la clé des secrets (migration 00072, colonnes `secret_sealed` et `meet_seed_sealed`, reprises par la rotation des secrets) ; celles gardées en clair avant sont scellées au démarrage. Une copie de la base ne suffit plus à accepter une invitation (`TestLinkSecretsSealed`, `TestOldLinkAgreesASeed`). |
| 6.6 | **Pas d'identité de serveur épinglée** sur le téléphone et la TV : qui tient l'adresse enregistrée en HTTP reçoit le jeton de session. | Mettre l'empreinte de la clé d'installation dans l'annonce mDNS et dans `/server/info`, et l'épingler après la première connexion. | **fait (V2, 2026-12-01) : serveur, TV et téléphone.** Les applications ne sont pas encore publiées. Restent à essayer sur un appareil : un changement de réseau, et le vérificateur Kotlin pur. Détail :<br>– `/server/info` donne la clé d'installation (`key`, `fingerprint`). Avec `?nonce=`, il signe ce nonce (`proof`, préfixe `protoflix-server-proof-v1`).<br>– L'annonce mDNS porte `fp=`.<br>– Tests `TestServerInfoProvesTheKey` et `TestAnnouncementCarriesTheFingerprint`.<br>– **TV faite (932208d2), avec la partie commune du téléphone dans `apps/core`.**<ul><li>La TV épingle la clé par origine à la première connexion. Elle redemande une preuve au démarrage, au retour au premier plan et à chaque changement de réseau. Tant que la preuve ne tient pas, rien ne part avec le jeton, le secret de l'appareil ou un mot de passe.</li><li>Une autre clé, une clé absente là où une clé était épinglée, ou une preuve fausse donnent l'écran « Ce n'est plus le même serveur ».</li><li>L'empreinte est suivie en mDNS vers la nouvelle adresse.</li><li>Ed25519 : celui de la plateforme à partir de l'API 33, sinon un vérificateur Kotlin pur (RFC 8032).</li><li>Essayé en tests unitaires, avec des vecteurs signés par le code Go. Sur la vraie TV (KONKA, API 34, c831ed56), face à un serveur 1.0.0 sans clé : démarrage à froid normal en 1,5 s, retour au premier plan en 97 ms, une demande de preuve à chaque fois. Rien n'est cassé face à un serveur ancien.</li><li>**Non essayé face à un serveur avec clé** : l'épinglage, l'écran « Ce n'est plus le même serveur », le suivi en mDNS et le changement de réseau. Le vérificateur Kotlin pur n'est essayé que sur la JVM. </li><li>**Essayé en vrai face au serveur qui porte sa clé** (Pixel, main 9aecece2, 2026-12-01). La session TV a utilisé un relais jetable qui changeait de clé. Résultats :<ul><li>épinglage à l'appairage ;</li><li>écran « Ce n'est plus le même serveur » quand la clé change ;</li><li>« Réessayer » et « Me reconnecter » marchent ;</li><li>un faux serveur à l'adresse enregistrée n'a reçu que `GET /server/info`, sans jeton ni secret ;</li><li>le serveur a été retrouvé en mDNS par `fp=`, puis prouvé à sa vraie adresse. La TV y est passée : accueil complet en 3 s.</li></ul></li><li>**Fuite trouvée par l'essai, corrigée (afef5737).** Au retour au premier plan, l'accueil envoyait `GET /me/continue` avec le jeton 2 s avant la preuve. La revérification partait d'un `LaunchedEffect`, après les écrans. Elle part maintenant de `onStart`, avant eux. Après correction, seule `GET /server/info` part, sans jeton. Signalé au téléphone, qui a peut-être la même course.</li><li>**Pas essayés sur un appareil** : le vérificateur Kotlin pur (la TV est en API 34, qui a celui du système) et un changement de réseau.</li></ul>– **Téléphone fait (d09852e0), pas encore publié** (prochaine version de l'application) :<ul><li>Un intercepteur retient toute requête vers l'origine du serveur enregistré tant que la preuve ne tient pas. Cela couvre l'API, les images, Media3, la TV en direct et les tâches de fond. La preuve est demandée au démarrage et à chaque changement de réseau.</li><li>Aucun jeton ni secret d'appareil ne part vers une autre origine.</li><li>Même écran « Ce n'est plus le même serveur ». Suivi de l'empreinte en mDNS.</li><li>Essayé sur le Pixel 9 Pro face à un serveur local. La clé est épinglée au premier contact. Un autre serveur à la même adresse n'a reçu que deux `GET /server/info`, et l'écran s'est affiché. Une fois le vrai serveur revenu, Réessayer rouvre l'accueil.</li><li>Pas essayés : le suivi en mDNS, le changement de réseau, « Me reconnecter ».</li><li>La course trouvée sur la TV ne touche pas le téléphone. Sa porte est vérifiée dans le fil de chaque requête, avant l'envoi, et elle est fermée dès le lancement du processus.</li><li>Fenêtre restante fermée (9f065c6a) : la preuve est liée au couple (origine, réseau actif) lu à chaque requête. Un téléphone qui revient sur un autre Wi-Fi avant la notification de changement de réseau voit donc sa première requête retenue jusqu'à la preuve.</li></ul> Épingler à la première connexion ; vérifier la preuve avant d'envoyer un jeton ou un mot de passe ; suivre l'empreinte en mDNS quand l'adresse change.<br>– **Limite** : cela arrête un appareil qui a pris l'adresse, pas un intermédiaire actif qui relaie en HTTP simple vers le vrai serveur. Seul HTTPS ferme ce cas. |
| 6.5 | Une commande s'exécute avec les droits du compte de la TV. Un compte enfant accepté sur la TV d'un parent sort de ses limites. Chaque compte voit les TV annoncées de tous les autres, avec leur nom. | L'écrire dans l'ADR 0044 et sur l'invite « Accepter ». Refuser l'accord à un compte plus limité que celui de la TV. | propriétaire |
| 6.1 | Les réponses en flux (fichiers, HLS, copies, images) ne sont pas signées sur la voie directe : une adresse qui a changé de main peut fournir d'autres octets. | Signer la ligne d'état et les en-têtes de taille. Changement de protocole. | **fait (V2, session Liens, 2026-12-10)** : chaque réponse en flux est signée pour sa requête, son statut et son `Content-Range` (pas `Content-Length` ni `Content-Type`, qu'un proxy peut changer) ; le client refuse une réponse non signée par la clé du lien et passe à l'adresse suivante (`TestStreamAnswersAreSigned`, et `TestLinkedServersShareSeePlayAndCopy` en bout en bout). Les octets eux-mêmes ne sont pas signés : ils passent par le HTTPS épinglé ou une connexion faite avec la clé ; sur une adresse en HTTP simple, quelqu'un sur le chemin peut encore les changer. Les deux serveurs doivent être à jour, comme pour les liens v2. |
| 6.2 | Les jetons de lien sont constants et passent en clair : le point de rendez-vous ou le chemin voit qui est lié à qui. Pas de validation d'adresse QUIC. | Jetons tournant chaque heure. `RequireAddressValidation`, à essayer sur de vraies box avant de l'activer. | **fait en partie (V2, bd53cae1, 2026-12-10)** : jetons par heure, heure courante et précédente. Relecture du 2026-12-10 : la graine se calculait à partir du seul code d'invitation ; **corrigé en be25ad39** : X25519 éphémère à la poignée de main, graine = HMAC(SHA-256(secret), X25519). B3 (liens d'avant la v2 sans graine, jetons calculables depuis les en-têtes en clair) **corrigé** : à la première synchronisation, le côté à la plus petite clé convient une graine X25519 avec l'autre par une requête signée (`/federation/peer/seed`) ; un serveur pas à jour répond 404 et le lien garde ses jetons d'avant (`TestOldLinkAgreesASeed`). Les deux jetons envoyés ensemble enchaînent les heures pour pfmeet (ADR 0052 corrigé en 7d81802a). M1, M2, B1, B3, B4 et les points 6.1 restants : proposés au propriétaire par la session Liens comme lot suivant. `RequireAddressValidation` non fait. |
| 6.2 | Un « seen » se croit sur son adresse source | Un nonce du client renvoyé dans « seen » (protocole) | **fait (V2, session Liens, 2026-12-10)** : chaque annonce porte un nonce de 16 octets, que `seen` renvoie ; le serveur n'accepte un `seen` que s'il porte l'un de ses 16 derniers nonces (`TestSeenNeedsTheNonce`). `pfmeet` doit être redéployé avant la version qui contient ce changement : un service d'avant ne renvoie pas de nonce, et le rendez-vous ne marcherait plus. |
| 6.7 | Une copie coupée repart de zéro. L'empreinte relit tout le fichier après le téléchargement. | Dossier de travail par (lien, œuvre) pour reprendre ; nouvelles tentatives jusqu'à environ 1 h ; empreinte calculée pendant l'écriture | à faire |
| 6.4 | Le relais réécrit tout son fichier à chaque inscription | Journal en ajout, compacté de temps en temps | à faire |
| 6.1 | Un code collé permet de savoir si une adresse de la maison répond en HTTP | Même erreur que pour une adresse injoignable | **fait (V2, session Liens, 2026-12-10)** : une réponse qui ne vient pas de la clé attendue compte comme une adresse qui ne répond pas, pour toutes les requêtes signées ; l'acceptation continue alors par le point de rendez-vous (`TestCodeDoesNotProbeAddresses`, qui échoue sans la correction : `peer_refused` contre `peer_local_only`). Reste visible : le temps de la réponse. |

## Zone 7 — Données et vie privée

- **7.1 Base.** Mode des fichiers (base, WAL, sauvegardes), secrets chiffrés
  (`secretbox`) : liste de tout ce qui est encore en clair (adresses IPTV notées en
  novembre).
- **7.2 Clé maîtresse.** Où elle vit, droits, rotation, ce qui se passe si elle est perdue.
- **7.3 Journaux.** Recherche de jetons, mots de passe, codes, adresses de page avec secret,
  titres privés ; niveau par défaut ; rotation.
- **7.4 Remontée d'erreurs (ADR 0053).** Liste blanche des champs, accord de
  l'administrateur, rien qui identifie le foyer, réception `pfclub` bornée.
- **7.5 Confidentialité entre comptes.** Historique, listes, bibliothèque privée,
  recherche, recommandations, compteurs : aucun titre d'un compte ne fuit chez un autre.
- **7.6 Export et suppression.** Supprimer un compte supprime tout ce qui lui appartient,
  fichiers compris ; export complet.
- **7.7 Appareils.** M/T : fichiers hors-ligne, cache d'images, journaux Android, sauvegarde
  Android, captures d'écran. W : cache du navigateur et stockage local après déconnexion.

### Résultats de la zone 7 (2026-11-30)

Le code a été relu en deux moitiés parallèles. La première couvre la base, les secrets, la clé maîtresse, les journaux, la remontée d'erreurs, ainsi que la suppression et l'export d'un compte. La seconde couvre la confidentialité entre comptes et ce que gardent le téléphone, la TV et le navigateur. Chaque constat a été vérifié dans le code. La relecture a reproduit deux défauts par des tests jetables : la bibliothèque laissée sans propriétaire et le contournement du marqueur. Rien n'a été lancé sur le Pixel ni sur OVH. **pfclub redéployé le 2026-11-30**, avec ces corrections et celles de la zone 9. Le relais et pfmeet sont redéployés le même jour, avec les corrections de la zone 6 (voir docs/operations/push-relay.md).

#### Défauts corrigés

| # | Gravité | Défaut | Correctif |
|---|---|---|---|
| 7.6 | Moyenne | Supprimer un compte laissait derrière lui les bibliothèques reçues par ses liens entre serveurs. Sans propriétaire ni lien, elles devenaient visibles par **tout compte qui voit toutes les bibliothèques**. Le serveur ami n'était pas prévenu, et son lien restait actif. | La suppression d'un compte défait ses liens comme un retrait à la main : les bibliothèques reçues partent, et l'autre serveur est prévenu. **Pas de test dédié** : le chemin est celui du retrait d'un lien, déjà couvert de bout en bout. |
| 7.5 | Moyenne | L'écran de veille (« Ce soir sur ProtoFlix ») prenait la première vidéo à reprendre, **espace privé compris**. Il l'affichait, avec son titre et son image, devant toute la pièce. Cette option est active par défaut. | `/me/continue` marque `private` ce qui vient de l'espace privé du compte, et l'écran de veille l'écarte (contrat à jour). La rangée d'accueil Android TV est confiée à la TV (voir plus bas). Test dans `TestScenePerAccount`. |
| 7.5 | Faible | Une tâche échouée sur l'espace privé d'un compte était annoncée à **tous les administrateurs**, notification push comprise. Son libellé contenait le chemin, avec l'identifiant du compte. | La notification va à qui recevait l'événement : le propriétaire seul pour son espace privé. Test `TestAPrivateFailureStaysWithItsOwner`. |
| 7.5 | Faible | Le gardien donnait aux administrateurs, dans ses alertes, ses événements récents, la passe en cours et le journal, le nom des fichiers d'un espace privé, ainsi que le texte d'erreur qui contient leur chemin. C'est ce qui restait du point 2.2. | Ni nom ni texte d'erreur pour un fichier privé, à ces quatre endroits. Test étendu : `TestTheGuardianKeepsPrivateNamesPrivate`. |
| 7.3 | Faible | Les erreurs de téléchargement ne retiraient que la partie après « ? » de l'adresse. Un lien débridé porte son jeton dans le chemin (`/d/<jeton>/<nom>`) : jeton et nom du fichier arrivaient dans le journal et sur la page des erreurs. | Le chemin est retiré aussi, l'hôte reste. Test `TestErrorsLoseThePathAndTheQuery`. |
| 7.3 | Faible | N'importe quel compte connecté pouvait remplir les 200 groupes d'erreurs récentes de l'administrateur avec des erreurs d'application inventées. En 7 minutes, les vraies erreurs du serveur disparaissaient de la page et des rapports à envoyer. | 20 sortes d'erreurs différentes par compte et par heure. Test `TestAnAccountReportsAFewKindsAnHour`. |
| 7.4 | Faible | Un rapport d'erreur forgé passait la vérification avec une ligne de FFmpeg commençant par « < », de longueur et de contenu libres. pfclub l'aurait gardé, à l'encontre de l'ADR 0053. | Seul le marqueur exact des lignes retirées est accepté. Test ajouté dans `TestValidateAcceptsBuiltReportsOnly`. |
| 7.4 | Faible | pfclub : la limite par expéditeur comptait chaque adresse à part. Une machine avec un /64 IPv6 épuisait les 5 000 rapports du jour pour tous les serveurs. | Comptée par /64 en IPv6 et par /24 en IPv4. Test `TestReportSendersAreCountedByNetwork`. |
| 7.2 | Faible | La clé d'installation, qui identifie aussi le serveur sur ses liens, était écrite en place : un arrêt brutal laissait un fichier court, et **le serveur ne démarrait plus**. Ses droits n'étaient pas vérifiés. | Elle est écrite comme la clé des secrets : à part, puis mise en place, et refusée si d'autres comptes peuvent la lire. |
| 7.2 | Faible | Une base restaurée sans sa clé : les comptes à double authentification recevaient une erreur 500 sans explication. | Le serveur répond `second_factor_unreadable` et indique la commande qui la retire. La documentation de sauvegarde liste enfin tout ce qui est perdu sans la clé, et rappelle de garder `push-install.key`. **Pas de test dédié.** |
| 7.3 | Faible | Docker : journaux sans borne, alors que chaque requête, segments vidéo compris, écrit une ligne. | 5 fichiers de 20 Mio au plus (`compose.yaml`). |

#### Confiés aux sessions TV, téléphone et web (2026-11-30)

- **TV, Moyenne.** La rangée « Continuer à regarder » de l'accueil Android TV, hors de l'application, recevait les vidéos de l'espace privé avec leur titre et leur affiche. À faire : laisser de côté les éléments `private`.
- **Téléphone, Moyenne.** Le service de musique, exporté pour Android Auto, n'a pas de `onConnect` : **n'importe quelle application installée**, sans aucune permission, lit l'historique d'écoute, les listes (titres de l'espace privé compris) et la bibliothèque, et peut piloter la lecture. À faire : n'accepter que l'application, le système et Android Auto, vérifiés par leur signature.
- **Téléphone et TV, Faible.** Aucun `FLAG_SECURE` : l'espace privé, les photos et les écrans de connexion et de code apparaissent dans les applications récentes et dans les captures d'autres applications.
- **Web, Faible.** Les noms des fichiers envoyés (espace privé compris) et les téléchargements YouTube restent dans le stockage local après la déconnexion, sans lien avec un compte.
- **Fait sur le web (028c1b5b).** Le navigateur retient à quel compte appartiennent les traces. À la déconnexion ou au changement de compte, il efface les données, les envois, YouTube Music, la lecture et les liens, même après un rechargement, avec aussi les copies en mémoire. Les anciennes traces sans propriétaire sont effacées une fois. Les réglages sans contenu restent.
- **Fait sur le téléphone (cec74fe2).** Le service de musique n'accepte plus que l'application elle-même, les contrôleurs du système (notification, Auto, voiture, permission `MEDIA_CONTENT_CONTROL`) et Android Auto installé avec le système. Les autres sont refusés, y compris Waze et les lecteurs tiers. `FLAG_SECURE` est posé sur la connexion, Ma bibliothèque, la visionneuse de photos et l'écran du compte. Compilé et installé, mais pas essayé sur l'appareil.
- **Fait sur la TV (a29a7ac5).** La rangée d'accueil Android TV écarte les éléments `private`, qui restent dans « Reprendre » à l'intérieur de l'application. `FLAG_SECURE` est posé sur la connexion, la double authentification, le code de jumelage, Ma bibliothèque, les photos et ce qu'on ouvre depuis ces écrans, y compris la lecture d'une vidéo privée. Compilé, pas essayé sur la TV.

#### Points sains

- **7.1** : base, `-wal` et `-shm` en 0600 à chaque ouverture ; sauvegardes en 0600 dans un dossier 0700, vérifiées. Dossier de données en 0700 ; systemd avec `UMask=0027` ; le service média n'a pas accès aux données. Scellés en AES-256-GCM (donnée associée table, colonne, ligne) : clé TMDB, jeton Home Assistant, secrets des modules, débrideur et sources de téléchargement, Freebox, clés des notifications, double authentification. Stockés seulement en empreinte : sessions, appareils, invitations, codes rapides, mots de passe.
- **7.2** : une clé des secrets lisible par d'autres comptes empêche le démarrage. Elle n'est jamais journalisée ni exportée. Les jetons de lecture ont leur propre clé, dérivée.
- **7.3** : le journal d'accès n'a que le motif de la route, jamais la partie après « ? ». La récupération d'une panique ne journalise pas la requête. Les erreurs récentes masquent les clés de type jeton, secret ou mot de passe, et sont réservées à l'administrateur. Les erreurs de la TV en direct et des appels sortants n'ont pas d'adresse.
- **7.4** : l'envoi des rapports est coupé par défaut, et « demander » est le mode par défaut. Un rapport est construit champ par champ sur une liste blanche : ni nom de serveur, ni hôte, ni compte, ni chemin, ni adresse ; dates au jour. pfclub accepte au plus 32 Kio, ne garde aucune IP, efface au bout de 90 jours, et réserve la lecture à l'équipe.
- **7.5** : listes, recherche, personnes, collections et filtres passent par le même filtre de droits. Chaque accès par identifiant vérifie la visibilité et répond 404. Un administrateur ne voit pas l'espace privé des autres. Historique, reprise et listes sont propres à chaque compte. Il n'y a aucun agrégat entre comptes (ni « populaire », ni nombre de lectures). Les événements privés ne vont qu'à leur propriétaire. La lecture en cours d'un titre privé apparaît chez l'administrateur comme « Contenu privé ».
- **7.6** : chaque table liée à un compte est effacée avec lui (sessions, double authentification, notifications, historique, listes, téléchargements, copies, accords, liens…). Sur le disque, l'espace privé, ses vignettes, les envois en attente, les fichiers partiels et les pseudonymes des modules partent aussi.
- **7.7** : pas de sauvegarde Android, ni dans le nuage ni d'un appareil à l'autre. Jetons scellés par le Keystore. Fichiers hors ligne dans le dossier propre à l'application, et partageables (votre choix). Journaux Android sans jeton ni adresse. Sur le web : pas de jeton dans le stockage, réponses d'API en `no-store`, pas de service worker, et `autocomplete` correct sur tous les champs de mot de passe et de code.

#### Ouverts

| # | Sujet | Proposition | Qui décide |
|---|---|---|---|
| 7.1 | **Identifiants IPTV en clair** : adresses des listes et du guide, et adresses Xtream des chaînes, qui portent `/utilisateur/mot de passe/`. FFmpeg les reçoit en argument, donc tout compte local de la machine peut les lire. | Les sceller ; donner l'entrée à FFmpeg autrement qu'en argument | **fait (V2, 2026-12-01)** :<br>– FFmpeg reçoit déjà le flux IPTV par un tube depuis la zone 12, sans l'adresse.<br>– Migration `00061` : les adresses de liste, de guide et de chaînes sont scellées (AES-GCM, donnée associée table, colonne, ligne). Les colonnes en clair ne gardent que le schéma et l'hôte. Ce qui était en clair est scellé au démarrage, avec `secure_delete` pour ne pas en laisser de copie dans le fichier.<br>– Si la clé change, une adresse revient vide et se ressaisit, sans erreur.<br>– Test `TestIPTVAddressesAreSealed` : le mot de passe n'apparaît ni dans la base ni dans son journal. |
| 7.1 | Sauvegardes d'avant migration, copies de restauration et copie de la base gardée par la mise à jour : **jamais supprimées**. Les données d'un compte supprimé y survivent, et chaque migration ajoute une copie entière. | Garder les 3 dernières ; effacer la copie de la mise à jour après un démarrage sain ; le dire au moment de supprimer un compte | **fait en partie (V2, 2026-12-01)** :<br>– Après une migration réussie, seules les 3 dernières copies `pre-migrate-v*` restent. Les sauvegardes `protoflix backup create` ne sont jamais touchées (test `TestOldMigrationBackupsGo`).<br>– La copie de la base faite par la mise à jour était déjà effacée après chaque essai (`apply.go`, `RemoveAll(a.Work)`).<br>– **Fait (2026-12-10)** : une restauration vérifiée ne garde que les 3 dernières copies `.before-restore-*` (test `TestOldRestoreCopiesGo`), et la confirmation de suppression d'un compte dit que les sauvegardes déjà faites gardent ses données jusqu'à leur effacement. |
| 7.5 | Photos privées et images de titres privés gardées dans le cache du navigateur (1 à 7 jours) après la déconnexion | `no-store` coûte en performance sur les grilles de photos : à mesurer avant de choisir | propriétaire |
| 7.5 | Envoyer sa file de musique sur la TV d'un autre compte y copie les titres de l'espace privé et une partie de ses « pas ça » | Retirer ce que le compte de la TV ne peut pas lire (le service musique ne sait pas encore lire les droits d'un autre compte) | à faire |
| 7.2 | Une clé des secrets perdue est recréée sans un mot alors que la base contient des secrets scellés. Pas de rotation de clé. | Refuser de créer une clé quand la base a des secrets scellés, et pointer vers la sauvegarde ; `protoflix secrets rotate` | **fait (V2)** :<br>– Le serveur refuse de démarrer quand la clé a disparu alors que la base garde des valeurs scellées avec elle. Il dit combien, où, et comment repartir avec une nouvelle clé (`PROTOFLIX_NEW_SECRETS_KEY=1`).<br>– Test `TestLostSecretsKeyStopsTheServer`.<br>– **2026-12-10** : `protoflix secrets rotate [-forget-old]`, serveur arrêté. Copie de la base avant, nouvelle clé écrite à part, toutes les colonnes scellées rescellées dans une transaction avec `secure_delete`, puis la clé mise en place ; l'ancienne est gardée à part sauf `-forget-old`. Une rotation coupée se finit au démarrage suivant, ou le serveur refuse de démarrer. Une colonne `*_sealed` inconnue de la liste fait refuser la rotation. Tests `TestEverySealedColumnRotates`, `TestSecretsKeyRotates`, `TestInterruptedRotationFinishes`. |
| 7.6 | Pas d'export des données d'un compte | Prévu (docs/en/security) | **fait côté serveur (V2, 2026-12-10)**, comme décidé : la base (lue en suivant les clés étrangères depuis `accounts`, sans ce qui prouve une identité) et les fichiers privés, en ZIP préparé en tâche de fond, gardé 7 jours, mot de passe demandé. Tests `TestTheExportHoldsOnlyTheAccountsRows` (rien d'un autre compte, pas d'empreinte), `TestAnArchiveIsMadeKeptAndForgotten` ; essayé de bout en bout sur un serveur. Web : section « Vos données » de Mon compte (5219299b, session web). Téléphone : section « Vos données » de Mon compte (**2026-12-10**, choix du propriétaire : le téléphone seul, pas la TV) ; l'archive est écrite par l'app elle-même dans Téléchargements (MediaStore depuis Android 10, sans permission ; le jeton ne passe à aucune autre app). Test `AccountExportTest` (mot de passe envoyé, refus lisible, archive lue en flux) ; pas encore essayé sur un téléphone. |

## Zone 8 — Mises à jour et chaîne d'approvisionnement

- **8.1 Mises à jour du serveur (ADR 0027).** Signature vérifiée avant d'appliquer, clé de
  publication certifiée par la racine, retour en arrière refusé, échec de mise à jour sans
  serveur cassé, image Docker mise à jour en entier.
- **8.2 Clés.** Racine encore à mettre hors ligne (noté en mémoire) ; qui détient quoi ;
  procédure en cas de vol.
- **8.3 APK (téléphone, TV).** Signature de publication, mise à jour sans perte de session,
  build reproductible depuis un arbre propre.
- **8.4 Dépendances.** `govulncheck`, `npm audit`, Gradle (dépendances et versions), FFmpeg
  et ses bibliothèques, QuickJS ; rien de récupéré au build sans somme de contrôle.
- **8.5 Web servi par le serveur.** Fichiers embarqués, intégrité, pas de script tiers ni
  de police chargée d'ailleurs.

### Résultats de la zone 8 (2026-11-30)

Relu sur le code en deux moitiés parallèles. D'un côté, les mises à jour du serveur et les clés. De l'autre, les APK, les dépendances et le web servi. Chaque constat a été vérifié. Aucune clé privée n'a été lue : seuls les noms de fichiers ont été listés. Rien n'a été publié. `go mod verify` passe pour le serveur et le relais. `npm audit` ne signale aucune faille (0, dépendances de développement comprises). **`govulncheck` n'est pas installé : le Go n'a pas été passé au crible des CVE.**

#### Défauts corrigés

| # | Gravité | Défaut | Correctif |
|---|---|---|---|
| 8.1 | Moyenne | Une **clé de versions révoquée restait acceptée par le service qui installe en root**. Ce service garde son propre « plus haut numéro de liste », qui n'avançait qu'à l'installation d'une mise à jour. Le compte du serveur, s'il est pris, lui donnait l'ancienne liste publique avec une version signée par la clé volée : installation en root. | Dès qu'il lit une liste plus récente, le serveur la passe seule au service root, qui la retient sans rien installer. La documentation de publication est corrigée. Test `TestTheRootServiceLearnsARevocationWithoutAnUpdate`. |
| 8.1 | Faible | Le service root regardait un fichier du compte du serveur, puis l'ouvrait. Entre les deux, ce compte pouvait le remplacer par un tube, et le service root restait bloqué jusqu'à 30 min (sans limite sous Docker) : les mises à jour s'arrêtaient sans bruit. | Ouverture sans attente, puis nouvelle vérification de ce qui a été ouvert. |
| 8.1 | Faible | Un téléchargement très lent (un octet de temps en temps, depuis un hôte compromis) gardait les mises à jour en « téléchargement » pour toujours. | Délai selon la taille : 10 min, plus 1 min par 25 Mio. |
| 8.1 | Faible | La vérification après mise à jour appelait toujours 127.0.0.1. Un serveur qui n'écoute que sur une adresse précise ne répondait jamais, et **chaque mise à jour était défaite**. | Elle appelle l'adresse configurée, sauf écoute sur toutes les adresses. |
| 8.4 | Faible | Le module YouTube Music compilé sur place (`ytmusic.exe`) pouvait être commité par erreur. | Ignoré par git. |

#### Confiés aux sessions téléphone et TV (2026-11-30)

- **Faible.** APK signés en v2 seulement. Sans v3, une clé qui doit changer oblige à tout désinstaller. À faire : `enableV3Signing`.
- **Faible.** Les applications acceptent les certificats ajoutés par l'utilisateur, ce qui est utile pour l'auto-hébergement. À faire : ne garder que ceux du système pour `protoflix.club` et ses sous-domaines.
- **Faible, optionnel.** Vérifier le signataire attendu d'un APK avant de l'installer, pour une erreur claire. Android refuse déjà un autre signataire.
- **Fait sur le téléphone (07a19fb1).** Signature v2 et v3, avec le même certificat. Pour protoflix.club : HTTPS obligatoire, et seuls les certificats du système sont acceptés. Avant l'installation, l'APK doit être du même paquet et porter le signataire de l'application installée (historique v3 compris). Sinon le téléphone affiche « Ce fichier n'est pas signé par ProtoFlix ». Pas encore publié.
- **Fait sur la TV (dbf4dd51).** Signature v2 et v3, avec le même certificat (vérifié par apksigner). Pour protoflix.club, seuls les certificats du système sont acceptés. Avant l'installation, le signataire est comparé à celui de l'application installée, avec un message clair s'il diffère. Pas encore publié.

#### Points sains

- **8.1** : la signature est vérifiée sur les octets bruts avant toute lecture, et revérifiée par le service root avec ses propres clés. Taille et SHA-256 de l'artefact sont dans le manifeste signé. Le service root copie le fichier dans son propre dossier et vérifie cette copie. Il choisit lui-même la forme d'installation. Le retour à une version plus ancienne est refusé. La liste de clés est signée par la racine, avec un numéro qui ne redescend pas, et ne peut plus être omise une fois vue. Les archives sont déballées sans lien ni périphérique, sans setuid, 4 Gio au plus. Un retour arrière complet (binaire, web, FFmpeg, base) a lieu si la nouvelle version ne répond pas dans les 5 minutes. Docker : l'image est tirée par l'empreinte signée et vérifiée ; le serveur ne voit jamais le socket ; le conteneur de mise à jour est sur un réseau interne avec des droits réduits. systemd : l'environnement du service root n'est pas modifiable par le serveur.
- **8.2** : aucune clé privée, aucun keystore, mot de passe ou fichier de compte de service n'est suivi par git, ni dans l'historique. La révocation d'une clé de versions est prévue dans le code.
- **8.3** : clés des APK hors du dépôt. Une release n'est jamais signée en debug (non signée plutôt). Release minifiée, non débogable, sans sauvegarde. La mise à jour garde la session (même identifiant et même clé). Le jeton ne part qu'au serveur lui-même. Android refuse un autre signataire et une version plus ancienne.
- **8.4** : `npm ci` avec un fichier de verrouillage commité. Sommes de contrôle Go vérifiées. Sources de FFmpeg et de ses bibliothèques épinglées par SHA-256, et FFmpeg vérifié en plus par sa signature GPG. Décodeurs audio des applications et NDK épinglés. QuickJS vient par un module Go vérifié. Gradle : dépôts google, mavenCentral et gradlePluginPortal seulement, versions exactes.
- **8.5** : le web est servi depuis un dossier appartenant à root, venu du paquet ou de l'image signés. CSP `script-src 'self'`, sans objet ni cadre étranger (sauf la bande-annonce après accord). Aucun script, police ou CDN tiers : les polices sont embarquées.

#### Ouverts

| # | Sujet | Proposition | Qui décide |
|---|---|---|---|
| 8.2 | **La clé racine est sur ce PC, avec toutes les autres clés de signature.** Une seule intrusion sur ce PC donne root sur tous les serveurs qui se mettent à jour seuls, sans remède. | La mettre hors ligne **avant la V1**. Ajouter dans la prochaine version une seconde racine gardée ailleurs, pour pouvoir se remettre de la perte de l'une. | **propriétaire** |
| 8.1 | Aucune protection contre un manifeste figé ou rejoué : un hôte de mises à jour compromis (OVH, partagé avec Klarvi) peut cacher une correction de sécurité, ou servir une version signée plus ancienne mais encore plus récente que l'installée. | Un champ `expires` signé, renouvelé chaque jour comme l'index des modules. Au minimum, un avertissement dans l'administration quand le manifeste a plus de N jours. | **fait (V2, 2026-12-01)**, avec la clé de versions gardée sur le PC du propriétaire (son choix) :<br>– `expires` est signé pour 30 jours. Le serveur et le service root refusent une version plus récente portée par un manifeste expiré ou sans date. L'administration affiche alors la raison.<br>– Renouvellement : `deploy/package/renew-manifest.sh` (`protoflix-release renew`).<br>– Tests `TestManifestExpiry` et `TestStaleManifestOffersNothing`.<br>– **Fait (2026-12-10)** : le PC le signe de nouveau chaque semaine (tâche planifiée, `deploy/package/renew-manifest-task.ps1`, rattrapée au démarrage s'il était éteint). pfclub lit le manifeste toutes les heures et écrit aux propriétaires, une fois par jour, s'il expire dans moins de 7 jours (`TestOwnersHearOfAManifestAboutToExpire`). En ligne le 2026-12-10. |
| 8.1 | Première installation et `docker compose pull` à la main : l'image est prise par son étiquette `:latest`, et les .deb/.tar n'ont pas de signature que quelqu'un vérifie. | Compose épinglé par empreinte, `SHA256SUMS` signé et documenté. | **fait (V2, 2026-12-10)** :<br>– Chaque publication porte un `SHA256SUMS` de ses fichiers, `compose.yaml` compris, signé en Ed25519 brut par la clé de versions (`protoflix-release sums`), vérifiable avec `openssl` et `deploy/package/release-key.pem` (test `TestSignedSums`). La procédure est dans `backup-restore-upgrade.md`, § 6.<br>– Compose **reste sur `:latest`** : épinglé par empreinte, il ramènerait l'ancienne image après une mise à jour automatique. Le serveur vérifie lui-même la signature de ce qu'il installe ensuite.<br>– `publish.sh` n'a pas encore tourné pour de vrai avec ces sommes. |
| 8.1 | Le retour arrière d'un .deb remet les fichiers, mais pas l'état de dpkg. Une coupure de courant en pleine installation laisse un arbre à moitié installé. | Garder l'ancien .deb ; un journal relu au démarrage du service root | **fait (2026-12-10)** : avant de remplacer quoi que ce soit, le service root écrit un journal (`/var/lib/protoflix-update/journal.json`, écrit et synchronisé). Il garde le .deb de chaque version installée. Au démarrage suivant (`protoflix-update-recover.service`, et au début de chaque mise à jour), `dpkg --configure -a`, puis la nouvelle version reste si elle est en place et répond ; sinon l'ancien .deb est réinstallé par apt (`--allow-downgrades`), la base remise, et le résultat le dit. Sans copie de la base, la base en place n'est jamais effacée. Tests `TestAnInterruptedUpdateThatLandedStays`, `TestAnInterruptedUpdateGoesBack`, `TestNoCopyNoBaseRemoved`, `TestARollbackGoesThroughTheKeptPackage`. **Essayé sur un banc systemd** (Debian 13, portable) : coupure après le déballage de 2.0.0, conteneur tué puis relancé ; 2.0.0 cassée → 1.0.0 réinstallée, `dpkg --audit` vide, serveur en 1.0.0 ; 2.0.0 saine → gardée, configurée par dpkg. Le .deb n'est gardé qu'à partir de la première mise à jour faite par cette version : avant, le retour arrière se fait par fichiers comme avant. |
| 8.3 | Le script de paquet prend les APK de n'importe quel dossier, sans vérifier leur signataire ni le commit dont ils viennent | `apksigner verify --print-certs` contre les empreintes connues ; commit dans BuildConfig | **fait (V2, 2026-12-10)** : `build.sh` refuse un APK dont le signataire (schémas v2/v3) n'est pas celui que le serveur attend pour cette plateforme (`protoflix-release apk-check`). Essayé : un APK TV donné pour le téléphone est refusé. **Commit dans BuildConfig : fait (2026-12-10)** : les deux apps portent `BuildConfig.COMMIT` (le commit complet, `-dirty` si des fichiers suivis diffèrent ; `-Pprotoflix.commit=` hors d'un dépôt git), et la TV le montre sous sa version dans Réglages › À propos. Test `BuildCommitTest.theApkNamesItsCommit`. |
| 8.4 | Pas de vérification des dépendances Gradle (`verification-metadata.xml`), ni de somme pour la distribution Gradle. Images Docker de base et paquets apt prises par étiquette. Actions CI épinglées par version majeure. | Vérification Gradle en sha256 ; `distributionSha256Sum` ; images `@sha256:` ; actions épinglées par commit | **fait en partie (V2, 2026-12-10)** : actions CI épinglées par commit ; `distributionSha256Sum` du wrapper Gradle. `apps/gradle/verification-metadata.xml` en sha256 : **fait (2026-12-10)**, écrit par une compilation complète sur le portable (tests, APK debug et release des deux apps), plus les pièces propres à Windows et macOS (aapt2, Kotlin/Native), comparées à Google Maven et Maven Central ; vérifié par les tests des apps sur la tour (Windows). Pas de test dédié : Gradle refuse toute dépendance absente du fichier ou de somme différente. Une dépendance changée se note avec `./gradlew --write-verification-metadata sha256 <tâches>` et les pièces Windows à la main. **Restent** : images de base `@sha256:` : **fait (2026-12-10)**, épinglées dans le Dockerfile ; `deploy/docker/base-images.sh bump` relève les dernières, et `publish.sh` refuse de publier sur des empreintes dépassées (`check`). Vérifié contre Docker Hub (2026-12-10) : `check` trouve les quatre images à jour, et signale une empreinte faussée ; `bump` la remplace par l'empreinte réelle, identique à l'originale. |
| 8.4 | Les scripts yt-dlp embarqués dans YouTube Music n'ont pas de somme notée. Le module torrent est pris à un commit sans étiquette. | Noter les SHA-256 ; passer à une version étiquetée dès qu'elle existe | **scripts yt-dlp : fait (2026-12-10)**, module YouTube Music 1.0.12 : SHA-256 notées dans `server/modules/ytmusic/solverpin.go`, vérifiées au démarrage du module (il refuse de démarrer sinon). Test `TestSolverPinned`, qui vérifie aussi les SHA3-512 publiées par yt-dlp 2026.12.06 (identiques). Publié avec la 1.0.12, à la prochaine version du serveur. **torrent : fait (2026-12-10)**, `github.com/anacrolix/torrent` v1.66.0 (étiquetée le jour même) au lieu du commit du 2026-09-11 ; tests du module sous Linux, dont `TestFetchesOnlyWhatIsMedia` contre un vrai pair local. À republier sur le dépôt officiel avec l'accord du propriétaire ; son manifeste ne change pas. |
| 8.4 | Le lanceur `protoflix-engine` (b5597720) est cherché à côté du binaire et choisi sur sa seule sortie `version`, que n'importe quel programme peut imiter. C'est sûr tant que ce dossier appartient à root, ce qui est le cas du paquet, du tar et de l'image. | **Fait en baaefd08** : le lanceur doit avoir le même propriétaire que le serveur et n'être modifiable ni par le groupe ni par les autres. | fait |
| 8.5 | CSP : `img-src https:` (utile aux images du guide des programmes) laisse charger n'importe quelle image https, et `style-src 'unsafe-inline'` | Faire passer ces images par le serveur, puis resserrer | **fait en partie (V2, 2026-12-10)** : les logos et images du guide passaient déjà par le serveur ; `img-src` ne garde que `'self' data: blob:` et les hôtes d'images de YouTube. Test `TestImagesComeFromKnownHosts`. `style-src 'unsafe-inline'` reste. |
| 8.2 | Mots de passe des keystores APK posés à côté d'eux. Pas de procédure en cas de vol d'une clé APK. pfclub ne suit pas la liste des clés de versions. La clé d'API OpenSubtitles est lisible dans le module. | Documenter ; mots de passe ailleurs ; pfclub sur `keys.json` ; accepter la clé OpenSubtitles avec ses limites | à faire / accepté |

## Zone 9 — Services du projet (OVH)

- **9.1 Site et comptes du site (`pfclub`, ADR 0045).** Inscription fermée, sessions
  (30 jours, 12 h pour l'équipe, `SameSite=Strict`), TOTP et codes de secours, rôles
  (`club/rbac.go`), jetons personnels `pfc_`, limites, données des membres. Pistes : envoi
  de courriel par `smtp.SendMail` (STARTTLS non exigé, `club/mail.go`) ; dernière entrée de
  `X-Forwarded-For` crue quand `TrustProxy` est mis ; 10 échecs bloquent un compte 15 min,
  qu'un inconnu peut déclencher. Mêmes contrôles que la zone 1, sur le site.
- **9.2 Réception des erreurs, relais, rendez-vous, mises à jour, dépôt.** Ports ouverts,
  utilisateurs systemd, durcissement des unités, journaux, sauvegardes, renouvellement TLS.
- **9.3 Hôte.** SSH, pare-feu, mises à jour du système, ce qu'un service compromis atteint
  des autres.

### Résultats de la zone 9 (2026-11-30)

Relu sur le code et la configuration du dépôt, en deux moitiés parallèles : pfclub, puis le déploiement des services sur OVH. Chaque constat a été vérifié. La relecture a reproduit les défauts de concurrence par des tests jetables, et ils sont maintenant couverts par des tests permanents. Depuis l'extérieur, j'ai seulement envoyé des requêtes HEAD aux sites du projet : la clé d'index, `/keys/`, `/releases/`, `.git` et `.env` répondent tous 404. L'hôte a ensuite été regardé en lecture seule, avec votre accord : liste ci-dessous. Rien n'y a été modifié, et rien n'est déployé : les unités et pfclub corrigés ne servent qu'une fois installés sur OVH.

#### Défauts corrigés

| # | Gravité | Défaut | Correctif |
|---|---|---|---|
| 9.1 | Moyenne | pfclub vérifiait les limites, puis comptait les échecs plus tard. Une rafale simultanée passait donc entière : 200 mots de passe faux ont été vérifiés pour une limite de 10. Il en allait de même pour les codes de double authentification, la confirmation de l'équipe et le changement de mot de passe. La rafale saturait aussi le hachage, ce qui bloquait les vraies connexions. | Chaque essai est compté avant le travail, d'un seul coup sur toutes les limites, puis rendu s'il réussit. Le plafond d'essais d'une connexion à deux étapes est appliqué en une seule requête SQL. Tests `TestABurstOfGuessesKeepsToTheLimit` et `TestABurstOfCodesKeepsToTheChallenge`. |
| 9.1 | Moyenne | **N'importe qui pouvait bloquer un compte connu**, toute l'équipe comprise. 10 mauvais mots de passe, depuis une seule adresse, bloquaient 15 minutes la connexion, la confirmation des actions sensibles et le changement de mot de passe. 5 demandes de lien par heure épuisaient aussi le lien de connexion par courriel. | Le compteur d'un compte est tenu par réseau d'origine (l'adresse IPv4, ou le /64 en IPv6). Un plafond de 100 échecs, tous réseaux confondus, reste en garde-fou. Les vérifications faites depuis une session ont leur propre compteur, qu'un inconnu ne peut pas toucher. Les liens par courriel sont comptés par réseau, puis pour l'adresse en tout. Test : le propriétaire se connecte depuis un autre réseau après la rafale. |
| 9.1 | Moyenne | Un mot de passe juste remettait à zéro le compteur du compte avant même l'étape du code. Chaque nouvelle connexion redonnait donc 5 codes à essayer, et seule la limite par adresse comptait, facile à contourner en IPv6. | Les codes sont comptés par compte, et un bon mot de passe ne remet plus ce compteur à zéro. Les adresses IPv6 sont comptées par /64. |
| 9.1 | Faible | Un rôle personnalisé doté de toutes les permissions pouvait supprimer, suspendre ou réinitialiser un propriétaire, et supprimer le dernier. | Seul un propriétaire agit sur un propriétaire, et la suppression refuse d'enlever le dernier. Test ajouté. |
| 9.1 | Faible | Les jetons personnels `pfc_` survivaient à la réinitialisation du mot de passe et de la double authentification : un compte repris gardait les jetons de celui qui l'avait volé. | Supprimés dans les deux cas. |
| 9.1 | Faible | Un serveur réinstallé à partir de l'exemple de configuration ouvrait l'inscription, car c'est le réglage par défaut. | `PFCLUB_SIGNUP=closed` dans l'exemple. |
| 9.2 | Moyenne | L'extrait Caddy du dépôt écrivait un journal d'accès gardé 7 jours, avec les adresses IP et toutes les URL de `/api/*` : connexions, recherches de l'équipe par adresse courriel. Cela contredit la politique du site. | Plus de journal. Les fichiers cachés ne sont plus servis (`hide .*`). |
| 9.2 | Faible | Unités systemd : le relais n'avait ni plafond de processeur ni filtre d'appels système. La signature d'index était à peine confinée, et son minuteur `Persistent` était sans effet. pfclub pouvait lire les dossiers des autres services de l'hôte. | Relais : 50 % d'un cœur, 64 tâches, filtre `@system-service`, `/srv` invisible. Index : confinement complet, sans réseau, `OnCalendar=daily`. pfclub : clés et données du relais et du dépôt invisibles. **Unité d'index installée sur OVH le 2026-11-30**, avec votre accord. Elle signe sans erreur : 7 modules, exposition 0.8 selon `systemd-analyze security`. L'ancienne unité est sauvegardée dans `/var/backups/protoflix-repo-index`. |

#### Points sains

- **9.1** :
  - **Inscription et comptes.** L'inscription est fermée (403), et le rôle de propriétaire ne se donne qu'en ligne de commande. Les mots de passe sont hachés en Argon2id, avec un faux calcul pour les adresses inconnues.
  - **Sessions.** Valeur aléatoire de 32 octets, conservée seulement en empreinte ; 30 jours, 7 jours d'inactivité, 12 h pour l'équipe. Cookie `__Host-`, Secure, HttpOnly, SameSite=Strict, avec en plus une vérification de l'origine sur chaque écriture.
  - **Double authentification et liens.** Le secret est scellé ; un code ne peut pas être rejoué ; les codes de secours sont à usage unique. Les liens par courriel portent 256 bits, durent 15 min ou 24 h et ne servent qu'une fois. La réponse est la même, que l'adresse existe ou non.
  - **Rôles et jetons.** Personne ne donne plus que ce qu'il a, chaque action de l'équipe est journalisée, et ce journal ne peut pas être modifié. Les jetons `pfc_` sont limités aux droits du compte.
  - **Courriel et pages.** Le courriel refuse l'injection d'en-têtes, et l'authentification SMTP refuse une connexion non chiffrée. Le site est en React, sans `innerHTML`, et les rapports d'erreur s'affichent comme du texte.
- **9.2** :
  - **Comptes et écoute.** Un compte système par service ; pfclub et le relais écoutent sur 127.0.0.1 seulement.
  - **pfmeet** n'amplifie rien et ne journalise que des compteurs.
  - **Clés et IP.** Les clés racine et de versions ne vont jamais sur OVH. Une IP n'est lue dans `X-Forwarded-For` que si Caddy l'a écrite.
  - **Rapports d'erreur et vhosts.** Les rapports d'erreur ne sont jamais journalisés. Le vhost des mises à jour n'a pas de journal et n'accepte que les GET. Le site a une CSP stricte et HSTS.
- **Vérifié de l'extérieur** : la clé d'index et les dossiers privés du dépôt de modules ne sont pas servis, ni sur modules.protoflix.club ni sur modules.klarvi.fr.
- **9.3, sur l'hôte** :
  - **Pare-feu et SSH.** Le pare-feu (ufw) refuse par défaut ; pour ProtoFlix, seul 7845/udp est ouvert en plus du web. SSH n'accepte que les clés : ni mot de passe, ni root (sa clé renvoie vers `debian`). fail2ban est actif.
  - **Mises à jour et certificat.** Les mises à jour automatiques sont actives (dernière le 2026-11-30), et le certificat est valable jusqu'au 2027-02-08.
  - **Écoute.** pfclub et le relais n'écoutent que sur 127.0.0.1.
  - **Clés et dossiers.** Les clés et dossiers sont en 0700, ou 0750 root:groupe pour le relais. Aucun fichier inscriptible par tous, ni fichier caché, dans les dossiers de ProtoFlix.
  - **Caddy.** Il sert `depot/` seulement, avec une liste blanche pour le dépôt de modules.
  - **Journaux.** Les journaux de nos services ne contiennent aucune IP de visiteur. Index re-signé chaque jour (valable jusqu'au 2026-12-07).
  - **Unités.** Scores `systemd-analyze security` : pfclub 1,8, relais 3,6, pfmeet 3,6. La signature d'index est à 7,9 (« EXPOSED ») : c'est ce que corrige l'unité du dépôt, une fois installée.

#### Ouverts

| # | Sujet | Proposition | Qui décide |
|---|---|---|---|
| 9.3 | **L'API d'administration de Caddy écoute sur 127.0.0.1:2019** (réglage par défaut). N'importe quel processus de l'hôte peut réécrire toute sa configuration : un service de ProtoFlix compromis prendrait les sites et les certificats de Klarvi. Postgres, Redis et les applications de Klarvi sont aussi joignables en local. | `admin unix//run/caddy/admin.sock` (droits de caddy seulement) ou `admin off` ; règles nftables par compte pour les services de ProtoFlix | **fait (2026-12-10)**, demande du propriétaire : `admin unix//var/lib/caddy/admin.sock|0600` dans les options globales du Caddyfile (pas `admin off`, qui casserait `systemctl reload caddy`, dont se sert Pyxis). Port 2019 fermé ; socket au compte caddy seul, refusé à tout autre ; `systemctl reload caddy` marche. Les 56 sites de l'hôte répondent comme avant, et les services de ProtoFlix aussi. Copie d'avant : `/root/caddy-backups/Caddyfile-avant-admin-socket-20261210`. |
| 9.3 | Un ancien paquet d'essai de ProtoFlix (`0.0.0-essai`, 9 novembre) est installé, avec son `protoflix-update.path` actif en root. Il est inoffensif tant que personne n'écrit dans `/var/lib/protoflix/updates`, que seul son compte peut créer. | Le retirer (`apt purge protoflix`) | propriétaire |
| 9.3 | Noyau en attente d'un redémarrage (`reboot-required`, 3 semaines sans redémarrer) ; 3,9 Gio de journaux ; transfert de port SSH permis | Redémarrage planifié ; `SystemMaxUse` ; `AllowTcpForwarding no` si rien ne s'en sert | propriétaire |
| 9.2 | La plupart de la configuration en place (unité pfmeet, Caddy du site, du relais et du dépôt) n'est pas dans le dépôt : impossible de la relire ou de la reconstruire | La recopier depuis l'hôte dans `deploy/` | **fait (2026-12-10)** : `deploy/ovh/` (Caddy du site, des mises à jour, du dépôt et du relais ; unité pfmeet), avec ce qui va où. |
| 9.2 | La clé d'index vit sous `/srv/protoflix-repo`, l'arbre que Caddy sert ; seule une liste de chemins la protège (vérifiée de l'extérieur : 404) | La déplacer dans `/etc/protoflix-repo` (0400) ; racine Caddy sur `depot/` | **déjà le cas, vérifié sur l'hôte (2026-12-10)** : la racine de Caddy est `depot/`, et seuls `/root.json`, `/index.json` et `/archives/*` sont servis. La clé est dans `/srv/protoflix-repo/keys` (dossier 0700, fichier 0400), hors de cet arbre. Rien à déplacer. |
| 9.2 | Aucun service n'est empêché de joindre ce que Klarvi écoute en local (127.0.0.1) | Règles nftables par compte, ou `IPAddressDeny` là où c'est possible (le relais reçoit Caddy en local) | à faire |
| 9.2 | Ni sauvegarde planifiée, ni copie hors de l'hôte pour la base de pfclub, sa clé TOTP et les poignées du relais | Minuteur quotidien, copie chiffrée hors de l'hôte | **fait (2026-12-10)** : chaque jour, dépôt restic chiffré sur le serveur (instantané SQLite vérifié ; pfclub, relais, dépôt des modules, versions), que zetta, à la maison, vient chercher en lecture seule (`rrsync -ro`, sans shell) et dont il n'efface jamais rien. Mot de passe sur le serveur et le PC du propriétaire, pas sur zetta. Premier passage relu entièrement sur zetta, sans erreur. `deploy/backup/`, `docs/operations/services-backup.md`. |
| 9.2 | Une seule clé SSH et un seul compte sudo administrent ProtoFlix et Klarvi | Un compte de déploiement propre à ProtoFlix, avec un sudo limité | **fait (2026-12-10)**, oui du propriétaire : compte `protoflix-deploy`, clé SSH à lui (`restrict` : ni shell interactif ni redirection), sans root, qui n'agit qu'en tant que `protoflix-updates`. Versions, APK et veille de FFmpeg publiés par lui ; `publish.env` y est passé, essayé par un vrai renouvellement du manifeste. Vérifié : pas de sudo root, ni écriture dans pfclub ou Caddy. Le site, pfclub et Caddy restent sur le compte d'administration partagé avec Klarvi. |
| 9.1 | Inscription (fermée aujourd'hui) : une seconde inscription sur une adresse en attente remplace la première, et la personne qui suit le dernier lien prend le mot de passe de l'autre. L'ordre inverse est voulu, contre qui réserverait l'adresse d'un autre. | Le lien prouve la boîte, puis on choisit son mot de passe. À faire **avant d'ouvrir l'inscription**. | à faire |
| 9.1 | Une session volée peut activer la double authentification sans le mot de passe. Les rapports d'erreur peuvent rouvrir une ligne « corrigée ». | Mot de passe pour `totp/start` (site et API) ; un seul rapport par jour pour rouvrir une ligne | **fait (V2, 2026-12-10)**, en ligne le soir même : `totp/start` demande le mot de passe (API et site), compté comme les autres vérifications du compte ; vérifié dans `club_test`. Un rapport ne rouvre une ligne « corrigée » qu'après un jour sans elle : un flot de rapports ne la rouvre pas (`TestErrorReportsReceivedAndRead`). |
| 9.2 | Bande passante de l'hôte partagé : des téléchargements répétés de l'image peuvent saturer le lien de Klarvi | Surveiller ; limite par IP ou CDN | **décidé par le propriétaire (2026-12-10)** : rien pour l'instant. |

## Zone 10 — Déploiement

- **10.1 systemd.** `ProtectSystem`, `PrivateTmp`, `NoNewPrivileges`, utilisateur dédié,
  capacités, pour chaque unité de `deploy/systemd`.
- **10.2 Docker.** Image (utilisateur non root, taille), compose (`cap_drop`,
  `no-new-privileges`, `pids_limit` vérifiés en vrai cette fois), socket Docker pour la mise
  à jour et ce qu'il donne.
- **10.3 Réglages par défaut.** Tout ce qui est ouvert sans action de l'administrateur ;
  avertissements quand le serveur est exposé sans TLS.
- **10.4 Premier démarrage.** Code de premier démarrage, création du premier
  administrateur, serveur exposé avant d'être réglé.
- **10.5 Paquets et appareils (`deploy/package`, `deploy/smart`).** Droits des fichiers
  installés, scripts d'installation.

### Résultats de la zone 10 (2026-11-30)

J'ai relu le code en deux moitiés parallèles : d'un côté les unités systemd, l'image et le compose Docker, les paquets et le minuteur SMART ; de l'autre les réglages par défaut du serveur et le premier démarrage. Chaque constat a été vérifié dans le code. **Rien n'a été lancé** : ni Docker, ni systemd, ni paquet. Les options de Docker et les unités modifiées ne sont donc vérifiées que sur le papier : à essayer sur un banc avant la publication.

#### Défauts corrigés

| # | Gravité | Défaut | Correctif |
|---|---|---|---|
| 10.5 | **Haute** (minuteur SMART installé) | La tâche SMART, lancée en root chaque heure, écrivait dans `/var/lib/protoflix/smart`, un sous-dossier du dossier du serveur. Le compte du serveur pouvait remplacer ce sous-dossier par le sien et y mettre un lien vers le disque. Root écrivait alors le rapport JSON au début du disque, ce qui détruit des données. Il passait ensuite le disque en lecture pour tous (`chmod 0644`), ce qui ouvre `/etc/shadow` et tout le reste. Un fichier vidéo piégé qui prend le serveur suffisait. | Rapports dans `/var/lib/protoflix-smart`, dossier de root. Le script refuse de travailler si le dossier, ou son parent, n'est pas à root. Il écrit par `mktemp`. L'unité est réduite à deux capacités, sans réseau. Le paquet indique ce dossier au serveur (`PROTOFLIX_SMART_DIR`). **Pas essayé sur une machine.** |
| 10.1 | Moyenne | Service média : peu confiné, alors qu'il est le dernier rempart de FFmpeg sur un noyau sans Landlock comme celui du Pixel 6. Tous les appels système et toutes les familles de sockets lui restaient ouverts. | Mêmes appels système que le serveur (`@system-service` sans `@privileged`, Landlock rendu), aucune capacité, socket Unix seulement, et `ProtectKernelLogs`, `ProtectClock`, `PrivateIPC`, `RestrictSUIDSGID`… Les périphériques restent ceux de ses groupes. **À essayer** avec une carte graphique et sur le Pixel avant de publier. |
| 10.1 | Moyenne | L'unité du serveur refusait les sockets netlink. Or Go lit la liste des interfaces par ce moyen. Résultat : la découverte locale, les adresses du serveur et la page des liens de connexion échouaient. Une installation par paquet n'était jamais trouvée par la TV ni par le téléphone. | `AF_NETLINK` permis. |
| 10.3 | Moyenne | Un serveur ouvert à Internet en HTTP simple ne disait rien. Les mots de passe des comptes passaient en clair depuis la 4G ou un Wi-Fi d'hôtel. | Le serveur l'écrit dans son journal, au plus une fois par heure, quand un mot de passe arrive de l'extérieur sans HTTPS, en indiquant que faire. Le refus de ces connexions reste une décision (ouverts). |
| 10.4 | Faible | Un code de premier démarrage fixé à la main (`PROTOFLIX_SETUP_TOKEN`) pouvait être `password` ; il reste valable jusqu'à la création du compte. | 16 caractères au moins, sinon le serveur ne démarre pas. |
| 10.5 | Faible | Le paquet affichait le code de premier démarrage pendant l'installation : il restait dans `/var/log/apt/term.log`, lisible par le groupe `adm`. | Il n'affiche plus que la commande pour le lire. |
| 10.3 | Faible | La documentation ne disait pas qu'un proxy sans `X-Forwarded-For` (un nginx par défaut, un tunnel `ssh -R`) fait passer chaque visiteur pour quelqu'un de la maison. | Écrit, avec le port 8097 du paquet. Commentaire de l'image Docker corrigé : la mise à jour atteint bien le socket. Capacités NVIDIA réduites à ce qui sert. |

#### Points sains

- **10.1** : le serveur tourne sous son propre compte, sans aucune capacité et avec `NoNewPrivileges`, des appels système filtrés et la liste blanche des cartes graphiques (NVIDIA, DRM). Le service média refuse tout appelant sauf le serveur, grâce à `SO_PEERCRED`. Le fichier d'environnement appartient à root et n'est lisible que par le groupe.
- **10.2** : l'image tourne sans root, avec des fichiers appartenant à root et aucun secret dedans. Le compose retire toutes les capacités et active `no-new-privileges`, `pids_limit` et `init`, avec des journaux bornés. Le volume du programme est en lecture seule pour le serveur. Le conteneur de mise à jour est sur un réseau interne, sans port publié.
- **10.3** :
  - **Réseau et accès** : écoute sur `127.0.0.1` pour le binaire seul. Aucune inscription publique : invitation par un administrateur, valable 7 jours. Pas de CORS. `X-Forwarded-For` ignoré tant qu'aucun proxy n'est déclaré. L'écoute d'exploitation (`/metrics`, `pprof`) est coupée.
  - **Découverte locale** : réponses limitées au réseau local (zone 6).
  - **Rien ne part vers le projet sans accord** : mises à jour, rapports d'erreur, point de rendez-vous et relais sont coupés.
  - **Limites** : tailles de requête et délais bornés ; limitation des connexions toujours active.
- **10.4** :
  - **Le code** : 8 caractères tirés de `crypto/rand`, nouveau à chaque démarrage, dans un fichier en 0600 retiré une fois le serveur configuré. Il est comparé en temps constant, avec des essais limités par adresse.
  - **Configuration depuis Internet** : refusée, même à travers un proxy non déclaré.
  - **Deux configurations simultanées** : départagées dans la même transaction. Le premier compte est administrateur et noté `server.setup`.

#### Ouverts

| # | Sujet | Proposition | Qui décide |
|---|---|---|---|
| 10.3 | **Mot de passe accepté en HTTP simple depuis l'extérieur.** Le paquet et Docker écoutent sur `0.0.0.0:8097`, et Docker contourne ufw. | Refuser connexion, invitation et réinitialisation venant de l'extérieur sans HTTPS (avec un réglage pour forcer), et un bandeau dans l'administration. Refuser une adresse publique en `http://` hors du réseau local. | **fait (2026-12-10)**, choix du propriétaire « refusé par défaut, l'admin pouvant l'autoriser » : depuis l'extérieur en HTTP simple, connexion, invitation, réinitialisation, changement de mot de passe, confirmations (export, double authentification) et identifiants du débrideur répondent `403 https_required`, avant de lire le corps. `PROTOFLIX_PLAIN_PASSWORD_FROM_OUTSIDE=true` l'accepte (signalé dans le journal une fois par heure). HTTPS direct ou par un proxy déclaré passe. Test `TestNoPasswordFromOutsideOverPlainHTTP`. **Restent** : un bandeau dans l'administration, et refuser d'enregistrer une adresse publique en `http://` dans les apps. |
| 10.3 | Docker en IPv6 sans pare-feu, Docker ou Podman sans root, un tunnel : tous les visiteurs arrivent de la passerelle ou de 127.0.0.1, comptés « maison » | Au démarrage, repérer la passerelle du conteneur et la compter comme extérieure, sauf réglage | **fait (V2, 2026-12-10)** : dans un conteneur (`/.dockerenv`, `/run/.containerenv`), les passerelles par défaut (`/proc/net/route`, `ipv6_route`) comptent comme extérieures, sauf si `PROTOFLIX_LOCAL_NETWORKS` est donné. Test `TestContainerGatewayIsNotHome` ; vérifié dans un vrai conteneur (`172.17.0.1`). Un tunnel vers 127.0.0.1 reste compté « maison » : c'est documenté. |
| 10.3 | Les mises à jour du serveur sont coupées tant que l'administrateur ne les ouvre pas, et rien ne le lui demande. Un serveur oublié ne reçoit aucune correction de sécurité. | Les vérifier par défaut (sans installer), ou poser la question au premier démarrage. Cela envoie une requête au projet. | **propriétaire** (vous avez demandé des mises à jour automatiques) |
| 10.1 | L'unité de mise à jour en root n'a aucun confinement systemd | `ProtectSystem=strict` et chemins d'écriture du paquet. À essayer : `apt-get` et `dpkg` écrivent partout. | **fait (V2, 2026-12-10)** : `ProtectSystem=strict` avec écriture sur `/usr /etc /var /run`, `ProtectHome=read-only`, `PrivateTmp`, `PrivateDevices`, noyau, horloge et cgroups protégés, familles de sockets bornées. Vérifié sur un banc systemd : installation apt d'un .deb avec dépendances nouvelles, `--reinstall --force-confold`, redémarrage du service ; `/srv` et `/opt` restent en lecture seule. Un dossier de données hors de `/var` demande un complément (commentaire de l'unité). |
| 10.1 | `ProtectSystem=strict` rend les bibliothèques en lecture seule : un téléchargement rangé dans une bibliothèque, ou un dossier de conversion ailleurs, échouerait | **Vérifié sur Zetta le 2026-12-11** (paquet 1.2.0, bibliothèques sur le disque mécanique). Avant, trois réponses trompeuses : la suppression d'un film répondait 500, un envoi « aucun dossier de cette bibliothèque n'est en ligne », et un téléchargement était réessayé 8 fois avant « erreur du serveur ». Les trois disent maintenant `library_read_only` (409, ou l'erreur du téléchargement, sans nouvel essai), avec le chemin dans le journal. Le guide (`deployment.md` §4) dit d'ouvrir le dossier par `ReadWritePaths=` dans un complément, avec les droits Unix du compte. Vérifié aussi : avec ce complément, la suppression passe. Le dossier de conversion est dans `/var/lib/protoflix`. | fait |
| 10.1 | `MemoryDenyWriteExecute` peut empêcher les pilotes qui compilent sur le processeur (CUDA, llvmpipe). Les cartes ARM (`/dev/video*`) ne sont pas dans la liste blanche. Pas de `MemoryHigh` ni de `ProtectProc`. | **Essayé le 2026-12-11**, avec le FFmpeg du paquet 1.2.0 sous la règle. Marchent : VAAPI (Zetta), NVENC, NVDEC, `scale_cuda`, `tonemap_protoflix_cuda`, Vulkan et `tonemap_protoflix_vulkan` (RTX 3050, pilote 620). Seul lavapipe échoue, et le serveur ne s'en sert jamais. **Trouvé en route** : le pilote 620 nomme la carte `nvidia` dans `/proc/devices`, et l'unité n'ouvrait que `char-nvidia-frontend`. Le paquet 1.2.0 ne trouvait donc aucune chaîne Nvidia. `char-nvidia` est ajouté aux unités du serveur et du worker ; avec un complément, la chaîne `nvidia` est trouvée, tons CUDA compris. Les autres points : `char-video4linux` n'est pas ajouté, car il ouvrirait les webcams, et le Tensor du Pixel garde son complément. `MemoryHigh` est laissé à l'administrateur (exemple du Pixel dans le guide). `ProtectProc=invisible` : démarrage, chaînes, modules et scans essayés sans souci, mais pas mis, faute d'une conversion réelle mesurée avec. | fait |
| 10.2 | Compte de l'image en UID 1000 (celui du premier utilisateur de l'hôte). Pas de `read_only`. Contrôle de santé qui ne touche pas le serveur. Images de base et `:latest` non épinglées. | UID système (avec migration des volumes) ; `read_only` et `tmpfs` ; vrai contrôle `/health` ; empreintes | **fait en partie (V2, 2026-12-10)** :<br>– Compose : `read_only: true` et `/tmp` en tmpfs. Vérifié sur un banc avec l'image 1.1.1 : premier compte, scan, lecture directe, deux conversions (dont HDR), aperçus, redémarrage, aucun refus.<br>– Contrôle de santé : `protoflix health` interroge `/livez` (vérifié : 0 serveur en marche, 1 sans réponse). Prend effet avec la prochaine image.<br>– **2026-12-10, décisions mises en œuvre** :<br>– UID : l'agent de mise à jour (root) donne le dossier du serveur au compte de l'image avant de la lancer, et le rend si elle ne répond pas ; à son démarrage aussi (image tirée à la main). L'image porte son compte en chiffres (`USER 1000:1000`). Tests `TestTheFolderGoesToTheImagesAccount`, `TestImageAccount` ; bascule 1000 → 961 essayée sur un banc compose (18 entrées données, serveur sans erreur). **Le passage à un UID système se fait dans la version d'après** celle qui porte cet agent : l'agent 1.1.1 ne sait pas donner le dossier.<br>– Images de base : voir 8.4. |
| 10.4 | Version et commit donnés à tout le monde par `/server/info` | Les réserver aux comptes connectés (les applications s'en servent : à vérifier) | à faire |
| 10.5 | L'IP du serveur OVH et le nom de sa clé SSH sont dans `publish.sh`, public | Une variable d'environnement | **fait (V2, 2026-12-01)** :<br>– `publish.sh` et `renew-manifest.sh` lisent l'hôte et la clé SSH dans `PUBLISH_HOST` et `PUBLISH_SSH_KEY`, ou dans `~/.protoflix/publish.env`, hors du dépôt. Ce fichier est créé sur le PC du propriétaire.<br>– L'adresse reste dans la doc d'exploitation et dans le DNS public : elle n'était pas secrète, seulement inutile dans un script public. |

## Zone 11 — Lecture et livraison

- **11.1 Jetons de lecture.** Durée, liaison au compte et à l'appareil, révocation, jeton
  dans les URL (journaux du proxy), jeton pris à la maison utilisé dehors (risque de
  novembre). Piste : HMAC sur la session de lecture et 4 h de vie
  (`playback/token.go`, `session.go:29`) ; `OpenFile` (`session.go:884`) vérifie la
  session de lecture, peut-être plus l'état du compte ni son accès distant, alors que
  novembre et `authn-authz.md` § 5 disent l'inverse.
- **11.2 Direct Play et plages d'octets.** `Range` hostiles, fichiers privés, fichiers
  supprimés pendant la lecture.
- **11.3 HLS.** Listes et segments d'une session lus par une autre, dossiers de session,
  nettoyage, plafonds de conversions (revoir novembre).
- **11.4 Sous-titres et images.** Conversion des formats, tailles, type servi.
- **11.5 Hors-ligne (ADR 0017, 0048).** M : fichiers téléchargés sur le téléphone, licence
  ou droit expiré, compte retiré ; regarder pendant le téléchargement.
- **11.6 Opt.** Temps jusqu'à la première image, changement de qualité (ADR 0026),
  reprise, mémoire du lecteur sur la TV et le téléphone, débit sur le Pixel contre
  Jellyfin.

### Résultats de la zone 11 (2026-11-30)

Relu sur le code en deux moitiés parallèles. D'un côté, les jetons de lecture, la lecture directe et le HLS. De l'autre, les sous-titres, les images et les copies hors ligne. Chaque constat a été vérifié. La course entre deux sauts dans la vidéo a été reproduite (3 fois sur 50) puis corrigée : elle est maintenant couverte par un test permanent. La partie mesures de la zone (11.6 : temps jusqu'à la première image, débit sur le Pixel face à Jellyfin) relève des bancs de la session Architecture et n'est pas reprise ici. Le seul test qui échoue, `lut3d`, échouait déjà avant : le FFmpeg de ce PC n'a pas ce filtre.

#### Défauts corrigés

| # | Gravité | Défaut | Correctif |
|---|---|---|---|
| 11.3 | Moyenne | Deux sauts rapides dans une même vidéo : le premier, remplacé, effaçait en échouant tout le dossier de la session, y compris la liste et les segments du second. Le lecteur recevait alors des 404 jusqu'à 2 minutes. | Un lancement remplacé n'efface que son propre dossier. Test `TestOverlappingSeeksKeepTheNewestOutput` (0 perte sur 50, contre 3 avant). |
| 11.1 | Moyenne | Retirer une bibliothèque, abaisser l'âge permis ou retirer l'accès à distance n'arrêtait pas une lecture en cours. Seul le signal périodique du lecteur revérifiait les droits. Un lecteur qui continuait de charger sans l'envoyer gardait le titre jusqu'à 4 heures. | Un changement des droits d'un compte termine ses lectures (`rights_withdrawn`). Le lecteur en ouvre une nouvelle, sous les nouveaux droits. Test `TestNewRightsAreTold`. |
| 11.5 | Moyenne | Copies hors ligne converties : aucune borne d'espace, seulement 50 copies par compte. Un compte pouvait remplir le disque, qui porte souvent la base (50 films en « haute », soit environ 250 Go). | Une conversion laisse 10 Gio libres, comme les téléchargements. L'espace est vérifié à la demande et de nouveau au lancement. Sinon, refus `offline_no_space` (507). Test `TestACopyLeavesRoomOnTheDisk`. |
| 11.3 | Faible | Le plafond de conversions par compte se lisait, puis se prenait plus tard : des demandes simultanées le dépassaient. | Les démarrages de conversion d'un même compte passent un par un. |

#### Confiés aux sessions web et téléphone (2026-11-30)

- **Web, affichage seulement.** Les entités HTML des sous-titres convertis s'affichent telles quelles (« &amp; »). Le rendu reste du texte, donc sans risque.
- **Fait sur le téléphone (3f423ba8).** « Mon compte » montre les copies d'un autre compte ou d'un autre serveur, avec leur nombre et leur taille mais jamais leurs titres, et les retire après confirmation. Il n'y a pas de retrait automatique sur 401, pour qu'une erreur passagère n'efface pas des téléchargements valides. Essayé sur le Pixel avec l'application de debug.
- **Fait sur le web (9069578b).** Les entités sont décodées après le retrait des balises, et `&amp;` en dernier. Un test le vérifie.
- **Téléphone, Faible.** Les copies d'un compte supprimé ou révoqué restent cachées sur l'appareil. À faire : les lister pour pouvoir les retirer, ou les retirer après une réponse 401 ou 404.

#### Points sains

- **11.1** :
  - **Le jeton** est un HMAC sur la session, comparé en temps constant, valable 4 h. Il ne vaut que pour une session, donc un seul fichier.
  - **À chaque requête de média**, le serveur vérifie la session, l'état du compte et l'appareil (non révoqué).
  - **La lecture s'arrête** quand la session est arrêtée (par le client ou par un administrateur), quand le compte est désactivé ou supprimé, à la déconnexion, et quand le mot de passe change.
  - **Fuites** : le journal ne garde que le motif de la route ; `Referrer-Policy: same-origin` ; `no-store`.
- **11.2** : la lecture directe passe par `os.Root` de la source (fichiers ordinaires seulement), et FFmpeg reçoit un descripteur, pas un chemin. Go borne les demandes de plages (200 au plus, pas d'amplification). Les espaces privés restent fermés aux autres comptes.
- **11.3** :
  - **Isolation** : le nom d'un fichier HLS doit correspondre à un motif fixe, et l'identifiant de session vient du jeton signé.
  - **Dossiers** : en 0700, nommés par le serveur.
  - **Nettoyage** : à l'arrêt, par le ramasseur chaque minute et au démarrage.
  - **Plafonds** : nombre total de conversions et d'encodages, 2 Gio toujours libres, 40 Gio par conversion. Un lancement bloqué 2 minutes est arrêté.
  - **Segment lointain** : une demande pour un segment loin devant ne relance rien (404).
- **11.4** :
  - **Affichage** : les trois clients affichent les sous-titres comme du texte (ni `innerHTML`, ni piste HTML native).
  - **En-têtes** : `text/vtt; charset=utf-8`, `nosniff`, CSP `none`.
  - **Analyseurs** : bornés et linéaires.
  - **Extraction par FFmpeg** : 32 Mio par piste, 2 à la fois, cache de 1 Gio, index entiers.
  - **Planches d'aperçu** : vérifiées par les droits, JPEG de taille fixe.
- **11.5** :
  - **À la demande** : il faut être administrateur ou avoir le droit hors ligne, avec les droits de la bibliothèque et de l'âge.
  - **À chaque téléchargement** : droits revérifiés, reprise par plage refusée quand le droit est parti.
  - **Le fichier** passe par l'en-tête `Authorization`, jamais par l'URL, en pièce jointe `no-store`.
  - **Sur le téléphone** : copies dans le dossier de l'application, identifiant vérifié avant de devenir un nom de fichier, et aucun serveur local.
  - **TV** : elle n'a pas de hors-ligne.

#### Ouverts

| # | Sujet | Proposition | Qui décide |
|---|---|---|---|
| 11.5 | **Un droit retiré n'atteint pas une copie déjà gardée sur le téléphone.** Le téléphone ne redemande rien une fois la copie finie. Les fichiers convertis d'un compte dont le droit a été retiré restent aussi sur le serveur. | Si « droit retiré » veut dire « le titre sort de l'application » : le serveur dit `available:false`, et le téléphone rapproche ses copies quand il est en ligne. Sinon, l'écrire dans l'ADR (fichiers libres, votre choix de novembre). | **décidé par le propriétaire (2026-12-10)** : les copies déjà gardées sur le téléphone restent jusqu'à leur expiration. Rien à coder : un droit retiré n'atteint que les copies à venir. |
| 11.1 | Une session ouverte à la maison peut être renouvelée depuis l'extérieur, au-delà du plafond de qualité à distance du compte | Refuser le renouvellement depuis l'extérieur quand la qualité dépasse le plafond : le lecteur ouvre une nouvelle session | **fait (V2, 2026-12-01)** :<br>– Un renouvellement depuis l'extérieur au-delà du plafond du compte termine la session (`remote_quality_cap`), et le serveur répond `session_ended`. Le lecteur web en ouvre alors une nouvelle au même endroit, qui reçoit le plafond.<br>– Test `TestRenewalFromOutsideKeepsTheRemoteCap`.<br>– **TV (8913b9f8, vérifié dans le code)** :<ul><li>Le renouvellement ignorait ses erreurs, et seul le battement de 10 s rattrapait `session_ended`. Le signal de progression répond bien `session_ended` pour une session terminée.</li><li>Maintenant, un `session_ended` au renouvellement relance aussitôt une session au même endroit.</li></ul>– **Téléphone (4c98b19b, pas encore publié)** :<ul><li>Le renouvellement ignorait `session_ended`. Le jeton du flux n'était plus renouvelé, et la lecture se serait coupée à son expiration.</li><li>Maintenant, il relance une session au même endroit. `session_stopped` y est traité comme un arrêt par l'administrateur.</li><li>Test `aSessionEndedAtRenewalReopensWhereItStood`. Pas essayé contre un vrai serveur.</li></ul> |
| 11.5 | Les conversions hors ligne ne revérifient pas les droits au lancement, et passent une par une : 50 copies d'un compte font attendre les autres | Revérifier au lancement ; 2 en préparation par compte au plus | **fait (V2, 2026-12-10)** : une conversion prend la priorité 20 moins les autres copies du compte encore en préparation (1 au moins) : les comptes passent chacun leur tour. Test `TestConversionsTakeTurns`. Les droits ne sont pas revérifiés au lancement mais quand la copie est remise (`Open`), ce qui suffit : **accepté**. |
| 11.2 | ETag de lecture directe tiré de la base, pas du fichier ouvert. Fichier vérifié puis ouvert en deux temps (un tube glissé entre les deux bloque la requête). | ETag pris sur le fichier ouvert ; ouverture sans attente | **fait (V2, 2026-12-01)** :<br>– L'ETag et la date viennent du fichier ouvert, et non plus de la base. L'ouverture passe par `Root.Open`, sans attente (voir 3.2).<br>– Test `TestDirectPlayETagFollowsTheFileOpened`. |

## Zone 12 — Moteur FFmpeg (après la session Architecture)

- **12.1 Isolation (ADR 0028).** Landlock et seccomp vérifiés en vrai sur chaque cible ;
  ce qui reste ouvert sans Landlock.
- **12.2 Construction des commandes.** Aucune option venue d'un fichier ou d'un compte ;
  protocoles et démuxeurs en liste fermée.
- **12.3 Fichiers hostiles.** Corpus de fichiers piégés (`docs/testing/media-corpus.md`),
  plafonds de temps, mémoire et disque.
- **12.4 Patchs maison (`engine/ffmpeg/patches`).** Relus pour la mémoire (tampons, fils,
  courses), pas seulement pour le son.
- **12.5 Décodeurs emportés par les applications (ADR 0042) et AAC séparé (ADR 0055).** M/T :
  mêmes contrôles sur les bibliothèques embarquées.

### Résultats de la zone 12 (2026-11-30)

Relecture du code commité, en deux moitiés parallèles, menées pendant que la session Architecture travaille encore sur le moteur. D'un côté : l'isolation des moteurs et la construction des commandes, côté Go. De l'autre : les 32 patchs maison, la compilation de FFmpeg et les décodeurs des applications. Rien n'a été compilé ni lancé. Les deux points principaux ont été vérifiés dans le code.

**Ce qui touche le moteur est confié à la session Architecture**, qui y travaille : rien n'est corrigé ici. Deux parties bougeaient encore au moment de la relecture : `mediaexec`, qui choisit les cœurs du Pixel, et le filtre de tons sur processeur. Leurs constats seront relus de nouveau après son commit.

#### Confiés à la session Architecture (2026-11-30)

| # | Gravité | Défaut | Proposition |
|---|---|---|---|
| 12.4 | **Haute** | Patch 0013 (décodeur AV1 BigOcean du Pixel 6) : le tampon d'entrée est agrandi à la taille du paquet seulement, puis le code écrit 64 octets de plus, sans revérifier la taille obtenue. Un fichier AV1 piégé, avec une unité juste sous un multiple de page, fait écrire hors du tampon. Si le démon plafonne la taille, ce sont des octets choisis par l'attaquant qui débordent. | Demander `taille + 64` et vérifier ce qui revient. |
| 12.4 | Moyenne | Patch 0013 : la géométrie envoyée par le démon (pas, largeur, hauteur, décalage du chroma) n'est pas vérifiée. Une carte remplacée en cours de flux est libérée alors que des images en dépendent encore. | Bornes sur la géométrie ; une référence par carte. |
| 12.1 | Moyenne | Landlock n'est accepté qu'à partir de sa version 3 (Linux 6.2). Debian 12 et Ubuntu 22.04 sont donc traités comme sans Landlock, et un FFmpeg pris peut **lire et écrire** la base et la clé des secrets. Le message de démarrage dit seulement « lire ». | Accepter les versions 1 et 2 de Landlock, la troncature étant fermée par seccomp ; corriger le message. |
| 12.1 | Moyenne | TV en direct sans Landlock (le Pixel) : FFmpeg tourne sous le compte du serveur, réseau compris. Un flux IPTV piégé prend la base et l'envoie dehors. | Le serveur lit le flux et le passe à FFmpeg en tube, sans réseau pour FFmpeg ; ou refus de l'IPTV http sans Landlock. |
| 12.3 | Moyenne | FFmpeg est compilé **sans aucune option de durcissement** : ni protection de pile, ni `FORTIFY`, ni `RELRO`/`BIND_NOW`. Il en va de même pour dav1d, x264 et les pilotes. | Ajouter ces options, vérifier avec checksec, mesurer le coût. |
| 12.5 | Moyenne | Décodeurs FFmpeg dans le processus de l'application (téléphone : h264, hevc, mpeg2, vc1… ; téléphone et TV : ac3, dts, truehd…). Ce processus n'a aucune isolation, et il tient le jeton de session et les copies hors ligne. Le décalage du plan U en YV12 est faux pour une hauteur impaire, ce qui peut écrire hors du tampon graphique. | Corriger le calcul YV12 ; `max_pixels` ; convertir côté serveur ce qui irait vers ces décodeurs, ou les faire tourner dans un processus isolé. |
| 12.3 | Moyenne | La veille des versions de FFmpeg (promesse de 7 jours, ADR 0041) n'est planifiée nulle part. Plusieurs parseurs maison ne sont pas fuzzés : SEI de 0009, 0013, recherche de codes de début de 0006, décodeurs des applications, filtres CUDA et Vulkan. Aucune passe sous TSan pour l'encodeur AAC en fils. | Minuteur de veille ; cibles libFuzzer ; un fuzzing à chaque nouvelle version. |
| 12.1, 12.2 | Faible | Les dossiers de travail des moteurs couvrent tout le cache des sous-titres et des copies hors ligne. Lectures de sortie de FFmpeg sans borne dans le serveur (repères, empreintes). Aucune limite de mémoire, de taille de fichier ni de temps pour les moteurs. Le cache Mesa suit les liens. Plusieurs décodeurs anciens, riches en failles connues, sont encore compilés. Courses et fuites mineures dans les patchs 0024 et 0028 à 0032. | Un dossier par tâche ; sorties bornées ; `--mem` et `RLIMIT_FSIZE` ; fichiers ordinaires seulement ; retirer les décodeurs qu'aucune bibliothèque n'utilise. |
| 12.1 | Moyenne et Faible | **À relire après le commit de `mediaexec`** : le service média laissé « dumpable » parce que `cmd.Dir` passe par `/proc/<pid>/fd` ; une place prise avant la vérification du compte appelant (déni de service local) ; toutes les webcams permises ; pas de `-format_whitelist` sur l'entrée par descripteur. | Dossier passé par descripteur, puis non « dumpable » ; vérifier l'appelant d'abord ; nœuds M2M seulement ; liste de formats. |

- **Fait par la session Architecture (5547ff76, bb0b1e48).**
  - **Landlock :** pris dès sa version 1. Sous la version 3, seccomp ferme la troncature : `truncate` par chemin, `open` avec `O_TRUNC` sans écriture, `openat2`.
  - **Dossiers et limites :** un dossier par tâche pour les sous-titres et les copies hors ligne. Sorties et durées bornées pour les repères et les empreintes. Mémoire limitée à la moitié de la RAM (pas avec CUDA), taille des fichiers à 9/10 de la place libre.
  - **Caches et entrée :** caches copiés sans liens, en 0700. Liste blanche des formats sur l'entrée par descripteur. Message de démarrage corrigé (« lire et modifier »).
  - **Vérifié** sur le N100, avec Landlock 1, 2 et 3 forcés, et une contre-épreuve sans seccomp qui échoue. Vérifié aussi sur le Pixel (service média, mêmes images).
- **Compilation durcie, faite par la session Architecture (d0e285ba).**
  - **Options :** `-fstack-protector-strong`, `-fstack-clash-protection`, `-D_FORTIFY_SOURCE=2`, `-fcf-protection` (x86_64) ou `-mbranch-protection=standard` (arm64), et `-z relro -z now`. Elles s'appliquent à FFmpeg et à toutes ses bibliothèques.
  - **Vérification :** `build.sh` échoue si le binaire n'a pas RELRO, BIND_NOW, le canari et les fonctions fortifiées. checksec passe de « partial » à « full RELRO », avec canari et 9 imports fortifiés, en amd64 comme en arm64.
  - **Coût :** dans le bruit (−0,9 à +0,3 %), et les sorties restent identiques au bit près.
  - **Limite :** l'assembleur de FFmpeg et de x264 n'a pas les marques CET/BTI, donc ces protections ne sont pas appliquées strictement.
- **Surface et veille (d0e285ba).**
  - **Composants :** 4 décodeurs retirés d'abord (tak, shorten, jpegls, targa). **Retrait annulé par la suite (eba7b660), au choix du propriétaire** : ProtoFlix lit ce qu'une bibliothèque peut contenir, vieux fichiers compris. Les décodeurs anciens sont donc durcis plutôt que retirés.
    - **Ajouts :** les quatre reviennent, avec 22 démuxeurs et 50 décodeurs de plus. Aucun n'a besoin d'une bibliothèque de plus.
    - **Fuzzing :** 93 cibles (71 décodeurs et 22 démuxeurs) passées sous libFuzzer, ASan et UBSan sur Zetta. Cela couvre toute la liste de l'audit (jpeg2000, h261, tiff, indeo4/5, codecs téléphoniques…). Aucune erreur mémoire. 4 défauts trouvés et corrigés par les patchs 0060 à 0063. Le plus sérieux, de gravité moyenne : un fichier Smacker de 44 octets annonçant 16 millions d'images, un déni de service à l'analyse.
    - **Reste :** la construction officielle de FFmpeg avec ces codecs est encore à vérifier. Le scanner du serveur indexe ces extensions depuis d2070fef. Les téléchargements rangent aussi ces fichiers audio en musique.
    - **Détail :** « Plus de formats lus, et les vieux décodeurs durcis », dans `engine/ffmpeg/README.md`.
  - **Veille des versions :** `watch.sh` suit aussi chromaprint, Media3 et le NDK. Le minuteur quotidien `protoflix-ffmpeg-watch.timer` tourne sur OVH depuis le 2026-11-30 (6a8971bb). Il prévient par courriel et sur la page d'état du site. La veille a déjà repéré le NDK r27d.
  - **Fuzzing :** 33 millions d'entrées chacun pour les parseurs de 0009, 0006 et 0013, sans erreur. Ne sont pas couverts : les messages du démon de 0013, et tone/dovi, à relancer sous ASan et UBSan.
- **Patchs FFmpeg, faits par la session Architecture (e9b8288b).**
  - **0013, le défaut grave :** le tampon est demandé avec sa marge. S'il revient plus petit, refus, et l'image passe par libdav1d.
  - **0013, les autres points :** la géométrie est vérifiée. Chaque carte est tenue par les images qui s'en servent, ce qui corrige au passage un « use-after-free » sur une image à moitié montée. L'appelant du démon est vérifié (`SO_PEERCRED`).
  - **Autres patchs :** 0024, 0010, 0012, 0014, 0005, 0027 et 0028 sont corrigés. 0029, 0030 et 0032 sont vérifiés sains.
  - **Essais :** 136 sorties AAC identiques, 15 encodages sous TSan sans avertissement, images AV1 du Pixel inchangées, construction en amd64 et arm64.
  - **Deux points restent, acceptés :**
    - dans 0013, pas de `DMA_BUF_SYNC_END` après la lecture par le processeur. Cela coûterait une passe de cache par image 4K. Le seul risque est la cohérence des pixels, sans effet sur la mémoire du système.
    - dans 0012, le cache n'est vidé qu'à la reconfiguration.
- **Service média, fait par la session Architecture (4ff70781).**
  - **Dossier de travail :** le dossier de chaque tâche est passé au lanceur par descripteur, et le lanceur s'y place lui-même (`fchdir`). Il n'y a donc plus de chemin `/proc/<service>`, et le service média est **de nouveau non « dumpable »**, vérifié sur le Pixel avec les mêmes images. Les dossiers de tâche sont en 0770 pour le groupe du socket, ou 0733 sans groupe.
  - **Appelant vérifié :** il l'est dès la connexion, avant de prendre une place. 40 connexions tenues par un autre compte n'empêchent plus le serveur de lancer ses moteurs. Le socket est en 0660, pour le groupe `protoflix-media` (unité à jour).
  - **Périphériques vidéo :** seuls les nœuds vidéo mémoire à mémoire sont permis, plus les nœuds `/dev/media*` du même matériel, donc plus de webcam. **Sans Landlock (le Pixel), ce filtre n'est pas imposé par le noyau** : c'est l'unité qui l'impose désormais.
    - **Appliqué sur le Pixel le 2026-11-30 (d2070fef), avec l'accord du propriétaire.** `DevicePolicy=closed`, avec `DeviceAllow` en lecture-écriture sur `/dev/video6`, `/dev/video7`, `/dev/g2d`, `/dev/fimg2d`, `/dev/dma_heap/system`, `/dev/dri/renderD128` et `/dev/bigocean`.
    - **Accès au service :** `protoflix` est dans le groupe `protoflix-media`, et le service média démarre avec `--group protoflix-media`. Son socket est en `srw-rw----`, `protoflix-media:protoflix-media`.
    - **Essais :** la chaîne matérielle gs101 a passé ses essais de démarrage sous cette règle (encodage MFC, filtres de tons HLG, dynamique et DoVi). Aucun « encodage indisponible ».
    - **Pas encore vu :** une vraie lecture depuis le déploiement.
    - **Retour arrière :** l'ancienne unité est gardée en `protoflix-test-media.service.avant-durcissement`.
  - **Déploiement :** `protoflix` et `protoflix-engine` doivent partir ensemble.
  - **TV en direct (bede5e88) :** le serveur lit maintenant lui-même les flux IPTV (TS progressif, et HLS avec AES-128) et les passe à FFmpeg par un tube. FFmpeg tourne confiné, sans réseau.
    - **Contrôle des adresses :** chaque requête (variantes, segments, clés, redirections) passe par le client sortant commun ; avant, seule l'adresse de la chaîne était vérifiée.
    - **Bornes :** 2 Mio par liste, 64 Mio par segment, délais.
    - **Vérifié sur le N100 :** aucun socket ouvert par FFmpeg. Contre-épreuve : le même FFmpeg confiné qui ouvre lui-même l'adresse échoue.
    - **Restent avec le réseau dans FFmpeg :** RTSP (la Freebox), SAMPLE-AES et les pistes audio séparées ne sont pas pris en charge par le tube.
- **Relu (2257ca78), sain.** Le choix des cœurs dans `mediaexec` lit le masque de l'appelant (`sched_getaffinity` sur le pid de `SO_PEERCRED`) et ne garde que son intersection avec celui du service. Il ne peut donc que réduire les processeurs, jamais les élargir. Un pid réutilisé ne donnerait qu'un autre masque, sans droit de plus. Le fil d'origine est rendu après le fork, déverrouillé, et il reste vivant, si bien que `Pdeathsig` ne tue pas le moteur à tort. Les quatre points du broker restent à faire, après la TV en direct par tube.
- **Fait sur le téléphone (40509699).** YV12 : largeur et hauteur arrondies au pair, copie bornée par le tampon reçu. `max_pixels` à 1920×1088. Bibliothèque reconstruite pour les 3 architectures. Un MPEG-2 de hauteur impaire a été lu sur le Pixel 9 Pro, sans plantage ; le dépassement de l'ancienne version n'est pas démontré. **Le décodage dans un processus isolé est reporté après la V1** : il faudrait sortir de l'application le décodage et le rendu Media3. Piste d'après-V1 : un réglage « ne pas décoder la vidéo dans l'application ». **Le son, lui, est isolé depuis 66f530d1** : il passe par le même service `isolatedProcess` que la TV, pour la vidéo comme pour la musique. Essayé sur le Pixel 9 Pro (945da246) : un DTS 5.1 en lecture directe est décodé dans le processus isolé, sous un uid isolé, et sort en 6 canaux sans sous-alimentation. Le processus prend 77 Mo, contre 11 Mo sur la TV : à surveiller. Il s'arrête 60 s après la lecture. La vidéo FFmpeg reste dans le processus de l'application.
- **Fait sur la TV (7909f6e8), avec la piste choisie par le propriétaire.** Le son que la TV ne décode pas passe par un service `isolatedProcess` (`:ffmpeg`, contexte `isolated_app`), sans jeton, sans réseau et sans données de l'application. L'application ne donne plus aucune donnée à décoder à FFmpeg, et le décodeur vidéo FFmpeg est retiré du lecteur. Essayé sur la TV avec un DTS 5.1 en lecture directe : son correct, 11 Mo. Pas essayés : la mort du processus pendant un film, TrueHD, FLAC, ALAC, la synchro du son. Le code partagé permet au téléphone de faire de même pour le son.

#### Points sains

- **12.2** : aucun titre, nom de fichier, réglage de compte ni donnée de module n'entre dans une commande. Les sous-titres incrustés passent par l'index de leur flux : ni `subtitles=` ni `drawtext`. Les métadonnées sont retirées (`-map_metadata -1`), et les noms de sortie sont fixés par le serveur. L'entrée arrive par descripteur, avec `-protocol_whitelist fd` : une ouverture imbriquée (hls, concat) n'atteint rien. FFmpeg 5.1 a une liste fermée de formats. La TV en direct a une liste de protocoles par schéma. `-nostdin`, `-max_alloc` et `-fs` sont posés là où il faut.
- **12.1** : Landlock (ABI 3 et plus) ne donne aux moteurs qu'une lecture du système, une écriture dans leur dossier seulement, et pas de réseau. seccomp refuse ptrace, `process_vm_*`, io_uring, bpf, les espaces de noms, chmod et chown. L'environnement est refait de zéro, les descripteurs fermés, et `no_new_privs` posé. Le moteur est tué avec son groupe. Le lanceur doit appartenir au propriétaire du serveur.
- **12.3, 12.5** :
  - **Sources vérifiées** : toutes par SHA-256, et FFmpeg en plus par GPG. Une liste explicite de composants, que `configure` refuse si un nom est inconnu.
  - **Décodeurs des applications** : sans démuxeur ni filtre.
  - **Patchs sains** : 0015 a été fuzzé 20 millions de fois sous ASan et UBSan ; la plupart des autres sont bornés et sains.
  - **Filtres de tons** : index bornés, et le filtre processeur fuzzé.

## Zone 13 — Performance transversale

- **13.1 Base.** Index manquants (plans de requêtes des écrans principaux), WAL,
  verrouillage entre rôles, taille de la base après un an.
- **13.2 Mémoire et fils.** Profil au repos et en charge, fuites de goroutines (flux SSE,
  modules, liens entre serveurs), au bout de 48 h.
- **13.3 Démarrage.** Temps de démarrage du serveur, migrations sur une grosse base.
- **13.4 Web.** Taille du bundle, découpage par écran, images, premier affichage sur
  téléphone lent.
- **13.5 Téléphone et TV.** Démarrage à froid, mémoire, réveils en arrière-plan, batterie,
  TV d'entrée de gamme.

### Résultats de la zone 13 (2026-11-30)

Relu sur le code en deux moitiés parallèles : d'un côté le serveur (base, mémoire, démarrage, analyse), de l'autre le web, le téléphone et la TV. Les requêtes ont été passées à `EXPLAIN QUERY PLAN` et chronométrées sur une base d'essai jetable, faite avec les 56 migrations : 3 000 films, 100 séries de 30 épisodes, 5 000 lignes d'historique, sur ce PC, un seul fil. Toutes les mesures sont dans `engine/ffmpeg/README.md`, avec leurs conditions. **Les mesures sur un vrai jeu de 50 000 titres sont à faire sur Zetta**, retenu comme banc mais injoignable le 2026-11-30.

#### Défauts corrigés

| # | Impact | Défaut | Correctif et mesure |
|---|---|---|---|
| 13.1 | **Critique** | Chaque mise à jour de l'index de recherche (identification, nouveau titre, renommage, import d'un serveur lié) **lisait l'index en entier**, car `item_id` n'est pas indexé en FTS5. Pour 50 000 fichiers à identifier, cela faisait environ une demi-heure de plus sur un PC, en gardant l'écrivain pour soi. | Chaque titre a un numéro (`search_keys`, migration 00058), et l'index est atteint par ce numéro. 2,48 ms → 0,19 ms par mise à jour, à 3 200 titres. Le coût d'avant grandissait avec la bibliothèque, celui d'après non. |
| 13.1 | Critique | Grilles par ajout, titre et année : SQLite prenait tous les titres des bibliothèques, puis les triait, **à chaque page**. Le web lit tout le catalogue page par page, d'où un coût en N². | Filtre des bibliothèques sans son index (`+i.library_id`) et index d'année. Par page de 50 : 24,8 → 0,8 ms (ajout), 19,1 → 1,4 ms (titre), 20,6 → 1,7 ms (année). |
| 13.1 | Haute | Quatorze clés étrangères sans index (historique, progression, sessions, listes, copies, téléchargements, appareils…) : chaque suppression d'un titre, d'un fichier, d'une bibliothèque ou d'un appareil parcourait ces tables. | Index (migration 00057). Supprimer un titre qui a 80 000 lignes d'historique : 38 → 1,5 ms. |
| 13.1 | Moyenne | « Continuer à regarder » triait toutes les progressions du compte (morceaux de musique compris) à chaque accueil. | Index `(account_id, updated_at, item_id)` : 64,6 → 1,6 ms. |
| 13.4 | Haute | **Le serveur ne compressait rien.** Le premier chargement du site faisait 675 Kio, et les listes JSON partaient brutes vers le web, le téléphone et la TV. | gzip pour les fichiers du site et pour les listes (titres, musique, bibliothèques, recherche, reprise) : 675 → 209 Kio au premier chargement. Rien de ce qui porte un jeton ou un code n'est compressé (BREACH). Test `TestListingsAreCompressedSecretsAreNot`. |
| 13.3 | Faible | La relecture des titres tirés des noms de fichiers parcourait tous les films à chaque démarrage. | Une fois seulement, notée dans les réglages (comme les clés de tri). |

#### Confiés aux sessions web, TV et téléphone (2026-11-30)

- **Web, haute.** Accueil et Parcourir téléchargent **tout le catalogue**, pour les trois sortes, et le relisent à chaque changement : toutes les 5 s pendant une analyse. À faire : des lectures limitées, comme le téléphone et la TV.
- **Web, moyenne.** La position de la musique fait re-rendre toute l'interface 4 fois par seconde. Deux copies de hls.js. Quatre allers-retours avant le premier affichage.
- **TV, moyenne.** Tampon du lecteur de 96 Mo et cache d'images de 56 Mo, fixes : trop pour une TV à 1 Go. Deux boucles qui continuent l'application arrêtée.
- **Fait sur le web (950eacd2).** L'accueil ne lit que ce qu'il montre, par lectures limitées en parallèle, avec les totaux pris dans `total` ; l'index complet ne sert plus qu'à la recherche par titre. Un changement reçu pendant une lecture en cours donne une seule relecture, à la fin. La position de la musique n'est plus lue que par la frise du mini-lecteur. Une seule copie de hls.js (light). `/me` est lancé avant la langue. Mesuré sur un serveur jetable de 441 films : accueil 81 → 22 ko ; 10 s de musique : 1 813 → 74 composants redessinés ; 180 ko gzip retirés.
- **Fait sur le téléphone (b9f0a985).** Vérification des notifications toutes les 6 h avec le push, 15 min sans ; c'est vérifié sur le Pixel dans les deux sens. Revers : en arrière-plan, l'avis d'une nouvelle version de l'application peut attendre 6 h. Firebase et la planification passent après la première image : démarrage à froid de 652 à 635 ms en médiane (version de debug, 10 lancements). Liste de recherche avec clés. APK de publication sans x86_64 : 17,6 → 12,5 Mo. Pas encore publié.
- **Fait sur la TV (0504e74d).** Tampon du lecteur et cache d'images proportionnels à la mémoire : 40 % et 15 % de `memoryClass`, au plus 96 et 56 Mo, 48 et 24 Mo sur un appareil à faible mémoire. Écran de veille et mises à jour arrêtés quand l'application ne tourne plus. Compilé, ni installé ni mesuré : il n'y a pas de TV à 1 Go pour l'essayer.
- **Téléphone, moyenne.** Vérification des notifications toutes les 15 min même avec le push. Keystore et Firebase sur le fil principal avant la première image. Une liste sans clés. 5 Mo d'x86_64 dans l'APK.

#### Points sains

- **13.1** : WAL, `synchronous=NORMAL`, délai d'attente, un écrivain `BEGIN IMMEDIATE` et des lecteurs en lecture seule, avec la mesure de l'attente de l'écrivain. Fiche d'un titre, enfants, historique, sessions, notifications et file des tâches passent tous par leurs index. Les cartes sont lues par lots.
- **13.2** : bus d'événements borné (1 024, un abonné lent est lâché), caches bornés, appels de module bornés. Avec Go 1.27, `time.After` en boucle ne fuit plus.
- **13.3** : migrations avec sauvegarde et `integrity_check` seulement quand il y en a une à faire. Le reste du démarrage est en arrière-plan : matériel, modules, tons des images. L'empreinte d'un module se calcule à son lancement, pas au démarrage du serveur.
- **3.8** : l'analyse écrit par lots de 300, avec des garde-fous contre une disparition en masse. Elle ne calcule l'empreinte et ne lance ffprobe que pour un fichier nouveau ou changé. La surveillance par inotify se limite aux disques locaux.
- **Clients** : un seul flux SSE pour tout le site, événements groupés à l'image, routes chargées à la demande, grilles virtualisées au-delà de 300 cartes, images à la taille demandée au serveur. Les accueils du téléphone et de la TV lisent par petites pages. Profils de démarrage dans les deux APK.

#### Ouverts

| # | Sujet | Proposition | Qui décide |
|---|---|---|---|
| 13.1 | **Mesuré sur Zetta** (50 000 films, test `TestBrowseAndIndex50k`). Page de grille : 774 → 3,6 ms. Entrée de recherche : 71,7 → 0,97 ms. Reprise : 398 → 1,9 ms. Suppression : 47 → 5,2 ms. Restent à mesurer : l'effet de `PRAGMA optimize` et des caches, l'import d'un serveur lié, les réveils du disque. | Suite sur Zetta | à faire |
| 13.1 | **Fait (c8f1a936)** : `mmap` de 256 Mio pour les lecteurs, mesuré sur Zetta. À froid, le comptage passe de 8,3 à 2,9 s et la recherche de 168 à 41 ms. `PRAGMA optimize` n'apporte rien et coûte 7,8 s : il n'est pas lancé. **Reste** : le total d'une grille coûte environ 640 ms à chaud pour 50 000 titres. Un cache de 30 s a été essayé, puis retiré : il donnait un total faux juste après une analyse. | Total gardé jusqu'au prochain changement du catalogue (une empreinte ou l'évènement `catalog.changed`) | **fait (V2, 2026-12-10)** : total gardé par vue (bibliothèques, filtres, âge), oublié dès qu'une bibliothèque annonce un changement, avant l'évènement, et au plus tard après 10 min ; recherche par texte jamais gardée. Zetta, 50 000 films : 577 → 3,6 ms. |
| 13.1 | Import d'un serveur lié : chaque page relit tous les identifiants du lien, et l'ETag n'est qu'en mémoire, donc tout est réimporté à chaque redémarrage | Identifiants lus une fois ; ETag en base | **fait (V2, 2026-12-10)** : identifiants lus à la première page seulement ; ETag gardé dans `federation_links.catalog_tag` (migration 00070), oublié si une bibliothèque du lien est supprimée ici. Zetta, 13 400 entrées : relecture 2,47 → 0,53 s ; un redémarrage ne relit plus rien d'inchangé. |
| 13.1 | Musique : un `count(*)` et un tri à chaque page, une recherche en `LIKE`, des N+1 (titres des albums, listes de lecture) | Curseurs, total gardé, jointures | **fait (V2, 2026-12-10)** : total des albums et des artistes gardé jusqu'au prochain changement du catalogue (75 ms au lieu de 137 ms par page sur Zetta, 48 000 morceaux) ; titres d'albums joints à la recherche et aux listes de lecture (100 morceaux : 8,0 → 4,5 ms). Pas de curseur : la page à 3 900 coûte autant que la première. Le `LIKE` des morceaux, albums et artistes passe par un index de trigrammes (migration 00074, 2026-12-11) : sur la tour, « love night » passe de 29,5 à 10-11 ms, un texte rare de 21 à 0,5 ms, un texte courant de 114 à 20 ms. À remesurer sur Zetta, qui donnait 54 ms. Tests `TestMusicTotalsKept`, `TestMusic48k`, `TestMusicSearchFindsAnyPart`. Mesures dans `engine/ffmpeg/README.md`. |
| 13.1 | Index des personnes : les déclencheurs suppriment encore par une colonne non indexée | Même numéro stable que pour la recherche | **fait (V2, 2026-12-10)** : migration 00071, table `people_keys` ; les déclencheurs retrouvent les entrées par leur numéro. À 50 000 personnes sur Zetta : renommage 56 → 0,8 ms, suppression 83 → 0,7 ms. Tests `TestPeopleIndexByNumber`, `TestPeopleIndex50k`. |
| 13.1 | Tables jamais élaguées : sessions de lecture et leurs événements, événements du gardien, analyses, journal d'audit, fichiers marqués supprimés | Une durée par défaut (par exemple 365 jours pour les sessions) ; purge des fichiers supprimés | **fait (V2, 2026-12-01 et 2026-12-10)** : sessions de lecture, journal d'audit et événements du gardien sont élagués (voir 1.3). **2026-12-10** : un fichier marqué supprimé part au bout de 365 jours, avec son analyse, ses repères, ses sessions de lecture et ses copies hors-ligne. Un fichier seulement absent reste, car il peut revenir. Les analyses de bibliothèque terminées partent au bout de 90 jours, sauf la dernière de chaque dossier. Les analyses des fichiers présents restent : elles servent. Test `TestScansAndDeletedFilesAreForgotten`. |
| 13.1 | Une page de 200 longues séries peut dépasser la limite de 32 766 variables de SQLite (`FilesUnder`, `StreamsOfFiles`) | `json_each` ou lots | **fait (V2, 2026-12-10)** : flux lus par lots de 4 000 fichiers ; test à 33 000 fichiers. |
| 3.8 | **Mesuré sur Zetta** (3 h, disque mécanique de 1 To) : un serveur au repos a réveillé le disque 2 fois dans sa première heure, puis plus du tout pendant 2 heures, malgré les passes du gardien et la sonde des sources. **Pas mesuré** : la réconciliation complète de chaque jour, et ce qu'inotify relance quand un fichier change. | **Mesuré le 2026-12-11 sur Zetta**, paquet 1.2.0, 6 502 fichiers dans 1 055 dossiers (487 Mo, disque ST1000LM049) ; chiffres dans `engine/ffmpeg/README.md`. **Réconciliation complète** des 3 bibliothèques : 0,9 s cache chaud, sans lire le disque ; 1,4 s cache froid, 1 057 lectures (une par dossier), 4,2 Mio ; 3,4 s disque endormi, réveillé une fois par jour. **Un fichier ajouté** : 2 analyses de toute la source (20 s après, puis 2 min 30 plus tard), 641 lectures et 4 Mio à froid en 1,1 s ; la seconde se fait dans le cache. **Pas d'analyse limitée aux dossiers changés** : le changement a déjà réveillé le disque, et une source de 15 000 dossiers coûterait de l'ordre de 15 à 20 s à froid (extrapolé). Les passes du gardien ne lisent que les fichiers dus. **Trouvé en route**, sur l'aide SMART facultative : elle réveillait chaque heure un disque endormi, et chacun de ses passages ajoutait 2 ou 3 erreurs au compteur d'E/S du noyau. Le gardien y voyait de « nouvelles erreurs d'E/S », d'où une alerte à chaque passage. Corrigé : `-n standby` pour l'aide, et le gardien retire les erreurs qu'elle cause. | fait |
| 13.2 | Doublons recalculés chaque minute ; JSON des événements sérialisé pour chaque abonné ; connexions de tunnel sans délai | Mineurs | à faire |
