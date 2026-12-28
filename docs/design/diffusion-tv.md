# Diffuser sur la TV : pourquoi c'est hasardeux, et le parcours proposé

Le 2026-12-13, demande du propriétaire : rendre la diffusion et la télécommande fiables et simples, et permettre à une deuxième personne de diffuser. Prolonge l'ADR 0044. Les choix du propriétaire sont au § 4 ; le parcours est construit sur la branche `claude/diffusion-tv`, sans essai sur un vrai appareil.

## 1. Diagnostic

### Reproduit par un test, corrigé sur la branche `claude/diffusion-tv`

| Défaut | Ce qu'on vit | Preuve |
|---|---|---|
| Après une coupure, la TV reprenait le flux sans dire où elle en était | L'appui fait pendant la coupure est perdu, alors que le téléphone le croit envoyé | `ListenRemoteTest.aCommandSentWhileTheStreamWasDownIsHeardAfter` |
| Ou elle le reprenait de trop loin | Le même appui est exécuté deux fois : pause puis lecture, saut en double | `ListenRemoteTest.aCommandIsNeverHeardTwice` |
| Un flux coupé avant son premier message n'avait aucun repère | Le premier titre envoyé peut être perdu | `ListenRemoteTest`, `TestRemoteRelay` |

### Lu dans le code, sans reproduction, corrigé sur la branche

- La TV jette toute commande de plus de 30 s d'après **sa propre horloge** : une TV en avance de 30 s n'obéit à rien, sans un mot. L'horloge du serveur sert maintenant de référence.
- Une annonce ratée, ou un serveur redémarré, faisait disparaître la TV jusqu'à 30 s. Elle s'annonce de nouveau tout de suite.
- Serveur passé à une autre adresse pendant que ProtoFlix est fermé sur la TV : le service interrogeait l'ancienne adresse jusqu'à la prochaine ouverture.
- Titre que la TV ne peut pas lire : le téléphone n'en savait rien, contrairement à l'ADR.
- Envoi raté : la télécommande s'ouvrait quand même, vide.
- « Pause » appuyé deux fois repartait en lecture : le bouton envoyait « inverser », pas « pause ».

### Lu dans le code, pas corrigé : c'est l'objet du parcours

- **« Envoyé » ne veut pas dire « reçu »** : le serveur répond `sent` même si la TV n'écoute plus. Le téléphone ne montre rien avant le prochain état de la TV.
- **Le bouton disparaît** quand aucune TV n'est joignable : rien ne dit pourquoi.
- **La même TV peut apparaître deux fois**, en Google Cast puis en ProtoFlix, avec deux comportements différents. La ligne Google Cast est placée en premier.
- **La télécommande se perd** : la barre n'existe que pendant une lecture, et rien ne la montre hors de l'application.
- **La demande d'une autre personne passe inaperçue** si ProtoFlix est fermé sur la TV : un message de quelques secondes, puis la demande expire au bout d'une minute. Un « Refuser » bloque une heure.
- **Ouvrir ProtoFlix à distance** exige une autorisation Android (« par-dessus les autres applications ») que l'on ne propose que dans les réglages.

### Pas vérifié

Aucun essai sur un vrai appareil ni sur un émulateur. La TV ne répondait pas le 13 décembre, et la tour construisait la 1.4.0. On ne sait donc pas laquelle de ces causes pèse le plus à la maison.

## 2. Le parcours proposé

1. **Un seul bouton « Lire sur… »**, toujours là, sur chaque fiche et dans le lecteur.
2. **Une liste, une ligne par TV**, ProtoFlix d'abord, Google Cast seulement si ProtoFlix n'y est pas. Chaque ligne dit l'état et quoi faire :
   - « Prête » ou « Lit Severance » ;
   - « ProtoFlix fermé : il va s'ouvrir » ou « Ouvrez ProtoFlix sur la TV » ;
   - « Éteinte : allumez-la », pour une TV déjà connue.
3. **Un retour à chaque appui** : le bouton réagit aussitôt, la TV accuse réception, et sans réponse en 3 s le téléphone dit « La TV ne répond pas », avec « Réessayer ».
4. **La télécommande toujours à portée** : la barre reste tant que la TV est pilotée, et une notification Android donne lecture, pause et accès.

## 3. Une deuxième personne

**L'ajouter, une fois.** Réglages de la TV, « Ajouter une personne » : la TV explique quoi faire sur l'autre téléphone, puis pose sa question, « Accepter » ou « Refuser ». L'étude proposait un code QR ; la demande actuelle suffit, elle nomme déjà la personne et évite un second système.

**Quand elle envoie un titre** :

| Choix | Reprise et historique | Profil de la TV |
|---|---|---|
| La TV, sans rien préciser | celui de la TV | inchangé |
| « Avec mon profil » | le sien | inchangé |

**Droits.** « Avec mon profil » donne à la TV un laissez-passer pour cette œuvre seulement, pas un jeton de compte : 12 h au plus, sur cette TV, tant que l'accord tient. La limite d'âge du profil de la TV s'applique toujours. Détail : ADR 0044.

## 4. Tranché par le propriétaire (2026-12-13)

1. **Reprise et historique** : « si la personne utilise son profil, c'est son historique, si non c'est celui de la TV ». Si elle diffuse l'épisode 6 en entier, « Reprendre » sur la TV propose le 7 (`TestCastingOnSomeoneElsesTV`).
2. **Titre que le profil de la TV ne voit pas** : lu, sauf au-dessus de sa limite d'âge. Il compte alors pour la personne qui l'envoie, seule à le voir.
3. **À la fin, avec son profil** : la TV est restée sur le profil d'avant.

## 5. Limites connues

- L'image de fond d'un titre que le profil de la TV ne voit pas peut manquer dans le lecteur.
- La notification Android montre ce que le téléphone savait en quittant l'application ; elle ne suit pas la TV en direct.
- « Ouvrir ProtoFlix à la demande » exige toujours l'autorisation d'Android.

## 6. Compatibilité

Tout s'ajoute, rien n'est retiré. Une application déjà publiée garde son comportement : elle ne voit pas les TV éteintes (`known=true`), n'envoie pas `as`, et une TV ancienne n'est jamais dite muette. « Avec mon profil » n'apparaît que si la TV et le serveur savent le faire.

## 7. L'écran de la télécommande (2026-12-23)

De haut en bas, sur un téléphone de 360 × 740 dp, sans défiler :

| Zone | Hauteur | Contenu |
|---|---|---|
| En-tête | 60 dp | Retour, nom de la TV (touché : en changer), état, marche/arrêt si la TV est associée |
| Milieu | le reste, 176 dp au moins | Ce qui joue, ou l'association, ou un message, ou le clavier |
| Anneau | 168 à 288 dp | Quatre flèches, OK au centre |
| Touches | 56 dp | Retour, Accueil, Clavier |
| Volume | 56 dp | Muet, moins, niveau, plus |

Code : `apps/mobile/.../remote/RemoteScreen.kt` (la page), `RemotePad.kt` (l'anneau et la file des touches),
`RemoteKeyboard.kt`, `RemoteScreens.kt` (entrées, liste « Lire sur… », barre, erreurs), `Cast.kt` (l'état).

Pas encore vérifié sur de vrais appareils : la taille de l'anneau en main, la cadence de répétition, et les touches de
volume du service de la TV.

## 8. Depuis le site (2026-12-23)

La branche `web-lire-sur-la-tv` (13 décembre) réunie avec la 1.5.0. Le site suit les mêmes règles que le téléphone : TV en veille,
TV associée allumée par le serveur, épisode choisi selon le compte de la TV (`up_next`). Il ne pilote que ProtoFlix, pas toute la TV,
et n'envoie pas encore de musique.

Essais : `web/e2e/lire-sur-la-tv.e2e.ts`, 10 scénarios, avec un vrai serveur et une fausse TV (`web/e2e/tv.ts`), sur le PC de
développement. Pas essayé avec une vraie TV ; l'allumage d'une TV associée n'est pas couvert par ces scénarios.

Code : `web/src/lib/remote.ts` (l'état), `web/src/features/remote/` (liste et barre).
