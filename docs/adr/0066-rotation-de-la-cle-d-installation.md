# ADR 0066 : rotation de la clé d'installation

Date : 2026-12-10. État : décidé par le propriétaire (« à faire maintenant », ADR 0050, liens v2).

## Contexte

La clé d'installation est la graine Ed25519 de `DATA_DIR/push-install.key`. Elle n'a rien à voir avec `protoflix.key`, la clé des secrets, qui a déjà sa rotation (`protoflix secrets rotate`). Cette clé d'installation est l'identité du serveur :

- les **liens entre serveurs** signent leurs requêtes avec elle, épinglent celle de l'autre (`peer_key`) et en font le certificat de leur HTTPS propre et de QUIC (ADR 0050, 0052) ;
- la **TV et le téléphone** l'épinglent au premier contact (audit 6.6) et la vérifient par une preuve sur un nonce (`/server/info?nonce=`) ;
- le **mDNS** annonce son empreinte (`fp=`) ;
- le **relais push** lie chaque téléphone (`handle`) à la première clé qui l'a écrit (ADR 0034).

Aujourd'hui, la changer coupe tout : les liens refusent le serveur (`ErrPeerUnknown`), la TV et le téléphone affichent « Ce n'est plus le même serveur », et le relais répond `not_yours`, ce qui fait oublier les téléphones.

## Décision

**Une succession signée.** Une clé qui cède sa place signe sa successeure. Qui a épinglé l'ancienne clé suit la chaîne jusqu'à la clé présentée, et l'épingle à la place, sans rien demander à personne.

### L'acte de succession

```json
{ "from": "ed25519:<32 octets, base64>", "to": "ed25519:<32 octets, base64>", "at": 1797000000, "sig": "<64 octets, base64>" }
```

- `sig` = Ed25519 de la clé `from` sur `"protoflix-key-succession-v1\n" ‖ from (32 octets) ‖ to (32 octets) ‖ at (8 octets, gros-boutiste)`.
- `at` est la date de la rotation, en secondes Unix. Elle est donnée à titre d'information : la chaîne ne dépend pas de l'horloge.
- **Suivre une chaîne.** On part de la clé épinglée `P`. Pour chaque acte, dans l'ordre, si `from` est la clé courante et que `sig` est bonne, la clé courante devient `to`. On accepte la clé présentée `K` seulement si la chaîne mène à `K`. Un acte qui ne s'enchaîne pas est ignoré. Une chaîne qui n'arrive pas à `K` reste le cas « Ce n'est plus le même serveur » d'aujourd'hui.

### Où la chaîne se trouve

- `/server/info` : `key_history`, la liste des actes, du plus ancien au plus récent, 8 au plus. Elle est absente si la clé n'a jamais changé. La preuve sur le nonce reste faite par la clé courante.
- **Requêtes entre serveurs** : l'en-tête `Protoflix-Succession`, qui porte le JSON de la liste (4 actes au plus) en base64url. Il part avec chaque requête signée quand l'historique n'est pas vide.
- **Relais push** : l'en-tête `X-Protoflix-Succession`, au même format.

### Le serveur

- **Commande** `protoflix key rotate [-forget-old]`, à lancer serveur arrêté, sur le modèle de `secrets rotate` :
  1. la nouvelle graine est écrite entière dans `push-install.key.new` ;
  2. l'acte, signé par l'ancienne clé, est ajouté à `key-history.json` (données publiques, écriture atomique) ;
  3. l'ancienne graine passe dans `push-install.key.retired-<date>` (sauf `-forget-old`), puis la nouvelle prend le nom `push-install.key` ;
  4. les invitations pas encore utilisées sont retirées : elles portent l'empreinte de l'ancienne clé.
  - Un arrêt en cours de route laisse `push-install.key.new` : le serveur refuse de démarrer, et relancer la commande finit le travail.
- **Au démarrage avec une nouvelle clé**, le serveur synchronise tout de suite chaque lien actif. Ses requêtes portent la succession, et l'autre serveur met à jour `peer_key`.

### Celui qui reçoit

- **Serveur lié** : une requête signée par une clé inconnue, pour un lien dont `peer_key` est l'ancienne, est acceptée si `Protoflix-Succession` mène de `peer_key` à la clé qui signe. `peer_key` est alors remplacée, et une ligne va au journal et à l'audit (`federation.peer_key_changed`). Tant que l'autre n'a pas reçu la nouvelle clé, ses propres appels échouent : l'épinglage TLS et les réponses signées refusent la nouvelle clé. Ils reprennent dès que le serveur qui a tourné l'a appelé, ce qu'il fait au démarrage.
- **TV et téléphone** : quand `ServerIdentity.check` trouve une clé différente, il suit `key_history` depuis la clé épinglée. Si la chaîne mène à la clé présentée, il épingle la nouvelle et continue sans déconnecter. Sinon, l'écran « Ce n'est plus le même serveur » reste. Le suivi par mDNS cherche aussi l'empreinte de la nouvelle clé.
- **Relais push** : `Bind` accepte un `handle` lié à l'ancienne clé quand `X-Protoflix-Succession` mène de cette clé à celle qui signe, et le lie à la nouvelle.

## Conséquences

- Une rotation ne coupe ni les liens, ni les appareils, ni les notifications, pourvu que chacun soit à jour (serveurs ≥ 1.2, apps à venir, relais redéployé).
- Un appareil ou un serveur qui n'est pas à jour retombe sur le cas d'aujourd'hui : « Ce n'est plus le même serveur », ou un lien à refaire.
- **Ce que la rotation ne règle pas** : une clé volée peut signer une fausse succession. La rotation sert à changer de clé par précaution, ou après une copie du dossier de données. Après un vol avéré, la seule voie sûre reste une nouvelle installation, et des liens et appareils refaits à la main. La commande le rappelle.
- La chaîne est publique : elle ne dit que les clés successives, déjà publiques.
