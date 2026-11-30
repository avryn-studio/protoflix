# ADR 0040 — Docteur de lecture et Accueil des proches

- **Statut** : Accepté, fait le 2026-11-09 pour le serveur et le site. La TV et l'app mobile viendront plus tard.
- **Date** : 2026-11-09
- **Complète** : ADR 0022 (catalogue de modules), dont ce sont deux modules intégrés ; ADR 0026 (qualité automatique), dont le Docteur reprend les mesures.

## Contexte

Le document « ProtoFlix : modules et extensions » classe deux idées parmi les indispensables, toutes deux intégrées au binaire :

- **Docteur de lecture** : répondre à « pourquoi ça saccade ? » en croisant le client, le réseau et le serveur.
- **Accueil des proches** : un lien d'invitation, un guide par appareil et un test de débit dès la première connexion.

L'essentiel des données existe déjà. Le plan de lecture garde ses raisons, et la chronologie d'une session garde ses attentes (`buffering`) et les replis sur le processeur. Les lecteurs envoient leur débit mesuré et leur réserve de lecture, et le serveur connaît la vitesse de conversion. Mais ces trois dernières mesures restaient en mémoire et se perdaient à la fin de la lecture. Côté invitations, le lien existe, mais l'invité arrive sans guide et l'administrateur ne sait pas si sa connexion suffit.

## Décision

### Deux modules intégrés, éteints par défaut

| Module | Identifiant | Catégorie |
|---|---|---|
| Docteur de lecture | `playback.doctor` | `system` |
| Accueil des proches | `welcome` | `system` |

Un serveur les allume dans le catalogue, comme les autres modules intégrés. Éteints, ils ne coûtent rien : le Docteur ne garde aucune mesure et l'Accueil laisse les invitations telles qu'avant. Chaque service répond `module_disabled` après ses propres vérifications de droits, comme le veut l'ADR 0022.

### Docteur de lecture

**Mesures gardées.** Quand le module est allumé, chaque battement de cœur d'un lecteur alimente un résumé de la session, gardé dans `playback_health` (migration 00043). Le résumé tient en une ligne par session :

- le nombre d'échantillons ;
- le débit : minimum, somme, et nombre d'échantillons sous le débit demandé ;
- la réserve de lecture minimale ;
- la vitesse de conversion telle que FFmpeg la donne : nombre de mesures, minimum et somme, montrés seulement ;
- les attentes du lecteur pendant une conversion, et celles où la conversion était en retard sur lui : ce qu'il attendait n'était pas encore fait.

Il est écrit au plus une fois par minute et par session, et à chaque attente. Il part avec la session.

La vitesse de FFmpeg ne sert pas à juger le serveur. C'est une moyenne depuis le début de la conversion, et le serveur met la conversion en pause quand elle a assez d'avance : la vitesse baisse alors sans que le serveur soit lent. Le retard de la conversion sur le lecteur, au moment où il attend, dit la chose directement.

**Diagnostic.** `GET /api/v1/playback/sessions/{id}/diagnosis` le donne au propriétaire de la session ou à un administrateur, que la lecture soit en cours ou finie. Il vient d'une fonction pure qui lit le plan, la chronologie et le résumé. Le verdict vaut `smooth` (fluide), `stalled` (des attentes) ou `unknown` (pas assez de mesures). Chaque constat donne :

- une **cause** : `network`, `server`, `client`, `file` ou `settings` ;
- une **gravité** : `info`, `warning` ou `problem` ;
- un **remède**, sous forme de code que les clients traduisent.

Les règles, dans l'ordre :

1. Des attentes, et le débit sous le débit demandé dans au moins 30 % des mesures : **le réseau** est trop lent. Le remède : baisser la qualité, ou se rapprocher du routeur. Pour une lecture à distance, le débit montant de la box limite.
2. Des attentes, et la conversion en retard sur le lecteur pendant au moins la moitié d'entre elles : **le serveur** ne suit pas. Le remède : activer l'accélération matérielle, ou lire sur un appareil qui lit le fichier tel quel.
3. Un repli sur le processeur pendant la lecture : **l'accélération matérielle** a lâché.
4. Des attentes sans cause trouvée, avec des mesures : **l'appareil** est en cause (décodage lourd, mémoire). Sans mesures : `unknown`.
5. Chaque raison de conversion du plan devient un constat d'information : l'appareil ne lit pas ce codec, le fichier est entrelacé, les sous-titres sont incrustés, une limite de débit a été fixée… Des sous-titres incrustés avec un serveur qui ne suit pas passent en avertissement.

### Accueil des proches

**Réglages** : l'adresse publique du serveur (`public_url`, celle que les proches ouvrent) et un mot d'accueil de l'administrateur (500 caractères au plus).

**Invitation.** Le site construit le lien d'invitation sur l'adresse publique, et le montre aussi en QR code, avec un message prêt à envoyer. La consultation d'une invitation (`GET /invitations/by-code/{code}`) ajoute le mot d'accueil quand le module est allumé.

**Première connexion.** Après l'acceptation, l'invité arrive sur `/bienvenue` :

1. un test de débit, sur `GET /playback/bandwidth-test`, qui existe déjà, dit en mots ce que la connexion permet (4K, Full HD, HD ou qualité réduite) ;
2. un guide par appareil : TV Android, téléphone Android, navigateur, et les autres appareils, chacun avec ses étapes et l'adresse du serveur.

Le résultat est gardé dans `welcome_checks` (migration 00043) par `POST /api/v1/me/welcome/speed`. Il comprend le compte, le moment, le débit, le temps d'aller-retour, le réseau (local ou distant, vu par le serveur) et le type d'appareil. Les administrateurs voient la dernière mesure de chaque compte avec `GET /api/v1/admin/welcome/checks`, dans la page des comptes.

## Conséquences

- Allumé, le Docteur écrit une ligne par session et par minute de lecture. C'est négligeable devant la chronologie qui existe déjà.
- Les mesures du Docteur ne remontent pas plus loin que son allumage.
- Le débit d'un proche n'est mesuré qu'une fois, à son arrivée. Il peut refaire le test depuis `/bienvenue`.
- La TV n'a encore ni le Docteur ni l'Accueil. L'application du téléphone a les deux (2026-11-10) : « Pourquoi ça saccade ? » dans le panneau du plan du lecteur, « Tester ma connexion » dans le panneau du compte (le résultat gardé par `POST /me/welcome/speed`), et la dernière mesure de chaque compte dans l'administration. Tant qu'un module est éteint, le téléphone n'en montre rien.
