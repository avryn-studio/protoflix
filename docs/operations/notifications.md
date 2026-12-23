# Recevoir les notifications ailleurs

Le serveur peut aussi envoyer ses notifications sur Discord, Telegram, ntfy, ou à une adresse de votre choix (Home Assistant, un script à vous). C'est réservé aux administrateurs : **Gestion**, **Serveur**, **Notifications ailleurs**. Le choix et ses raisons sont dans l'[ADR 0034](../adr/0034-relais-de-notifications.md).

Pour chaque destination, vous choisissez ce qui est envoyé : alertes du gardien, tâches échouées, erreurs qui se répètent, mises à jour, téléchargements terminés ou échoués. **Envoyer un essai** dit aussitôt si le message arrive.

## Discord

1. Dans les paramètres du salon : **Intégrations**, **Webhooks**, **Nouveau webhook**, puis **Copier l'URL du webhook**.
2. Collez-la dans ProtoFlix.

## Telegram

1. Écrivez à `@BotFather`, créez un bot : il vous donne un jeton.
2. Écrivez un premier message à votre bot, ou ajoutez-le à votre groupe. Un bot ne peut pas écrire le premier.
3. Donnez à ProtoFlix le jeton et la conversation : son numéro (négatif pour un groupe), ou `@nom` pour un canal public.

## ntfy

Donnez l'adresse du serveur suivie du sujet : `https://ntfy.sh/mon-sujet`. Sur ntfy.sh, qui connaît le nom du sujet lit ses messages : prenez un nom impossible à deviner, ou un sujet protégé avec son jeton d'accès.

Pour un ntfy installé chez vous (`http://192.168.1.20:8080/protoflix`), allumez **Cette adresse est sur le réseau de la maison**.

## Home Assistant

1. Créez une automatisation avec un déclencheur **Webhook**. Son identifiant sert de mot de passe : gardez celui, long, que Home Assistant propose. La méthode est `POST`.
2. Dans ProtoFlix, ajoutez un **Webhook** : `http://192.168.1.10:8123/api/webhook/identifiant`, avec **Cette adresse est sur le réseau de la maison**.

```yaml
triggers:
  - trigger: webhook
    webhook_id: "votre-identifiant"
    allowed_methods: [POST]
    local_only: true
actions:
  - action: notify.notify
    data:
      title: "{{ trigger.json.title }}"
      message: "{{ trigger.json.message }}"
```

Home Assistant répond « d'accord » même à un identifiant qu'il ne connaît pas. Si l'essai est dit envoyé et que rien ne se passe, vérifiez l'identifiant.

## Le webhook et sa signature

Le corps est du JSON :

```json
{"id": "ntf_…", "kind": "job.failed", "title": "Une tâche a échoué", "message": "Scan d’une bibliothèque", "params": {"type": "library.scan"}, "at": "2026-12-21T20:15:00Z"}
```

`id` reste le même d'un nouvel essai à l'autre : il sert à écarter un doublon. Un essai porte `kind: "test"`.

| En-tête | Contenu |
| --- | --- |
| `X-Protoflix-Timestamp` | L'heure de l'envoi, en secondes Unix |
| `X-Protoflix-Delivery` | Le même `id` que dans le corps |
| `X-Protoflix-Signature` | `sha256=` puis le HMAC-SHA256, en hexadécimal, de `<timestamp>.<corps reçu tel quel>` |

Le secret (`pfwh_…`) s'affiche une seule fois, à l'ajout. Perdu, il se renouvelle en modifiant la destination. Pour vérifier un message en Python :

```python
import hashlib, hmac, time

def authentique(secret: str, entetes, corps: bytes) -> bool:
    heure = entetes["X-Protoflix-Timestamp"]
    attendu = "sha256=" + hmac.new(secret.encode(), heure.encode() + b"." + corps, hashlib.sha256).hexdigest()
    recent = abs(time.time() - int(heure)) < 300
    return recent and hmac.compare_digest(attendu, entetes["X-Protoflix-Signature"])
```

## Ce qui ne sort jamais

- Rien de ce qui va dans un espace privé.
- Le titre d'un téléchargement demandé par un compte enfant, limité par âge ou protégé par un code rapide : le message dit seulement qu'un téléchargement est arrivé ou a échoué.
- Le détail d'une tâche échouée : seule sa sorte est dite.

Les adresses et les jetons sont chiffrés dans la base. Ni la page ni les journaux ne les montrent, même à un administrateur.

## Quand un envoi échoue

- Panne passagère (service injoignable, trop lent, en erreur) : quatre nouveaux essais, après 10 secondes, 1, 5 puis 30 minutes. Si le service demande d'attendre plus longtemps, ProtoFlix attend, une heure au plus.
- Refus net (jeton refusé, adresse supprimée, redirection) : pas de nouvel essai.

Dans les deux cas, la destination est ensuite **mise de côté** : plus rien n'y part, les administrateurs sont prévenus dans ProtoFlix et la page dit pourquoi. Corrigez-la, ou envoyez un essai : s'il arrive, elle reprend.

Les messages en attente sont en mémoire : un redémarrage du serveur les perd, mais les notifications restent dans ProtoFlix. Une destination en garde 50 au plus, puis les plus anciens sont abandonnés.

## Réseau

- Sans le choix **réseau de la maison**, l'adresse doit être en HTTPS et sur Internet. Avec lui, elle doit être sur votre réseau, et le HTTP est accepté.
- Une redirection n'est jamais suivie : donnez l'adresse finale.
- Vingt destinations au plus.
