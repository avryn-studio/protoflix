# ADR 0034 — Relais de notifications push, chiffré de bout en bout

- **Statut** : Proposé (2026-11-08 : notifications du serveur, vérification périodique, relais et envoi chiffré faits et essayés de bout en bout contre un faux FCM ; 2026-11-10 : projet Firebase créé, réception Android faite et essayée avec le vrai FCM par un relais local ; relais mis en ligne le même jour à `https://push.protoflix.club`, voir `docs/operations/push-relay.md` ; reste APNs pour l'iPhone)
- **Date** : 2026-11-08

## Contexte

L'application mobile (ADR 0033) doit prévenir un administrateur, application fermée : disque absent ou en défaut, fichier corrompu, mise à jour disponible ou échouée, tâche en échec, module arrêté. Un spectateur pourra plus tard être prévenu d'un nouvel épisode.

Sur un téléphone, une notification instantanée application fermée passe par **FCM** (Android avec services Google) ou **APNs** (iOS). Envoyer par FCM ou APNs exige la clé du projet qui publie l'application. Cette clé ne peut pas être distribuée avec un serveur auto-hébergé : qui la lit peut écrire à tous les téléphones. Il faut donc un intermédiaire tenu par le projet, comme Plex, Home Assistant ou Nextcloud.

## Décision

Un **relais** tenu par le projet, qui transmet sans pouvoir lire.

### Acteurs

```text
téléphone ──(1) jeton FCM/APNs──▶ relais ──▶ poignée opaque
téléphone ──(2) poignée + clé de chiffrement──▶ son serveur ProtoFlix (API authentifiée)
serveur ──(3) {poignée, message chiffré}, signé──▶ relais ──▶ FCM / APNs ──▶ téléphone (déchiffre, affiche)
```

1. Le téléphone donne son jeton FCM ou APNs au relais et reçoit une **poignée** opaque. Le serveur ProtoFlix ne voit jamais le jeton du système.
2. Le téléphone enregistre la poignée auprès de son serveur, avec une **clé symétrique de 32 octets** tirée au hasard sur l'appareil. Route : `PUT /me/devices/current/push`. La clé est stockée chiffrée avec la clé de secrets du serveur, jamais renvoyée.
3. Le serveur chiffre le message (AES-256-GCM, nonce aléatoire, la poignée en donnée associée : disponible dans la bibliothèque standard Go, sur Android et dans CryptoKit) et l'envoie au relais, signé par la **clé d'installation** du serveur (Ed25519, créée au premier lancement). Le relais lie chaque poignée à la première clé d'installation qui l'utilise : un autre serveur ne peut pas écrire à ce téléphone.
4. Le téléphone reçoit un message de données, le déchiffre et affiche la notification. Sur iOS, c'est l'extension de service de notification (`mutable-content`) qui déchiffre ; le relais envoie un texte générique, remplacé à l'arrivée.

### Ce que voit le relais

Une poignée, une clé publique d'installation, une taille et une heure. Ni le nom du serveur, ni son adresse, ni le contenu. Il ne garde que la table `poignée → (jeton système, plateforme, clé d'installation)` et des compteurs de débit. Pas de journal des messages.

### Contenu

Un message tient en moins de 2 Kio en clair : une sorte (`guardian.alert`, `update.available`, `job.failed`, `download.done`, `download.failed`) et ses paramètres, des identifiants opaques pour ouvrir le bon écran. Aucun chemin, aucun titre d'œuvre pour les alertes d'administration.

**Les mots viennent de l'application, pas du serveur** (changé le 2026-11-08) : comme pour les erreurs, chaque application écrit la notification dans sa langue à partir de la sorte, et une sorte qu'elle ne connaît pas se tait. Le serveur n'a pas à connaître la langue de chaque appareil.

### Ce que le serveur garde

Chaque notification est gardée 30 jours (`notifications`, migration 41 ; 39 et 40 sont prises par la branche des téléchargements), avec une clé qui empêche de dire deux fois le même événement : l'alerte du gardien, la tâche et son nombre d'essais, le téléchargement et son état, la version. Le service suit le bus d'événements, relit les alertes ouvertes du gardien à chaque `guardian.updated`, et l'état des mises à jour toutes les 10 minutes. `GET /api/v1/me/notifications?after=` les rend à un compte : les siennes, et celles de l'administration pour un administrateur (pas après un code rapide, avant le mot de passe).

### Réglages

- Côté serveur : chaque compte choisit ses sujets ; les sujets d'administration ne vont qu'aux administrateurs. L'administrateur peut couper le relais pour tout le serveur.
- Les alertes se regroupent : au plus un push par sorte et par téléphone toutes les 10 minutes ; le reste se lit à l'ouverture. Un push que le relais n'a pas pu passer ne compte pas.
- Sans services Google ou sans relais joignable, l'application Android vérifie en arrière-plan (`JobScheduler`, toutes les 15 minutes au mieux ; pas de WorkManager, une dépendance de moins) : `GET /me/notifications?after=`. Sa première vérification note seulement où en sont les choses.

### Le relais

- Un programme Go, `relay/` dans le dépôt, avec la bibliothèque standard seulement : les jetons OAuth de FCM (RS256) et d'APNs (ES256) se signent avec `crypto`, et APNs passe par `net/http` en HTTP/2. FCM est fait ; APNs vient avec l'iPhone. Exploitation : [push-relay.md](../operations/push-relay.md).
- La signature porte sur `protoflix-relay-v1\n<heure>\n<corps>`, à ±5 minutes, et une signature ne sert qu'une fois. Un vecteur fixe est vérifié par les tests du serveur et du relais : les deux bouts ne peuvent pas diverger sans le voir.
- Limites par clé d'installation et par poignée. Poignées effacées quand FCM ou APNs déclare le jeton invalide.
- Une poignée neuve à chaque inscription (8 au plus par jeton) : celle d'un premier serveur n'est jamais redonnée au suivant, qui serait refusé. Une poignée qu’aucun serveur n’a utilisée part au bout de 180 jours (un serveur n’écrit que quand il a quelque chose à dire), une poignée inutilisée depuis un an aussi. Les limites comptent l'adresse vue par le proxy (`X-Forwarded-For`, cru seulement depuis la boucle locale), et chaque adresse a 600 requêtes par minute avant toute vérification de signature (audit V1, 6.4).
- Hébergé par le projet. Le serveur OVH héberge déjà le dépôt de modules, mais il porte aussi la production Klarvi : y installer le relais demande l'accord du propriétaire.

## Conséquences

- Notifications instantanées sur Android et iOS, sans exposer le serveur domestique ni distribuer de clé.
- Le projet tient un service en ligne. S'il tombe, les notifications s'arrêtent, mais le serveur et les applications continuent de fonctionner. Le repli par vérification périodique reste sur Android.
- Un serveur qui ne veut aucune sortie vers le projet coupe le relais et garde le repli.
- Il faut un projet Firebase, une clé APNs (compte Apple Developer), et les garder hors du dépôt, comme les clés du dépôt de modules.

## Alternatives

- **Serveur qui parle directement à FCM et APNs** : impossible sans distribuer la clé du projet.
- **UnifiedPush (ntfy)** : sans Google sur Android, auto-hébergeable, mais rien pour iOS, et un service de plus à installer chez l'administrateur. Peut venir plus tard en second canal Android.
- **Vérification périodique seule** : aucune dépendance, mais quinze minutes de retard au mieux, et iOS ne garantit pas de réveil en arrière-plan.
- **Connexion permanente au serveur** : coûteuse en batterie, interdite en pratique sur iOS.
