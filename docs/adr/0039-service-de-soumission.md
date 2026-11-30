# ADR 0039 — Le service de soumission des modules communautaires

- **Statut** : Proposé, le 2026-11-08. Décisions de l'utilisateur prises le même jour (voir la fin). Construit le 2026-11-08 (voir « État »), **pas déployé** : rien ne va sur le serveur OVH sans son accord.
- **Remplacé en partie** par l'ADR 0045 (2026-11-10) : les comptes d'auteurs deviennent des comptes du site, le jeton unique du relecteur des jetons personnels, les pages du service des pages du site, et `pfsubmit` devient `pfclub`. Le parcours d'une soumission, la vérification automatique et la signature sur le poste de l'éditeur ne changent pas.
- **Date** : 2026-11-08
- **Complète** : ADR 0038 (modules décrits), ADR 0024 (dépôt signé et clés).

## Contexte

Un auteur fait un module sans code dans l'éditeur de son serveur (ADR 0038), puis veut le proposer au **catalogue communautaire**. Les décisions de l'utilisateur, du 2026-11-08, cadrent la réponse :

- le catalogue communautaire est dans **le même dépôt** que les modules officiels, avec une mention à part (décision n°2) ;
- l'utilisateur relit lui-même, **sans délai annoncé**. La relecture et la validation se feront dans un **espace de gestion** réservé à lui et au personnel de ProtoFlix, un service à part, qui n'existe pas encore (décision n°3) ;
- le service de soumission est hébergé **sur le serveur OVH**, à côté du dépôt, **sans toucher aux services Klarvi** qui y tournent, et rien n'est déployé sans son accord (décision n°4) ;
- les modules d'acquisition sont admis s'il les valide lui-même (décision n°6).

Ce qui existe déjà depuis le lot 7 :

- La **vérification automatique**, `server/internal/blueprint/review` : la même dans l'éditeur (« Vérifier pour soumettre »), dans `pfrepo review` et, demain, dans ce service. Elle ne contacte rien, sauf le DNS si on le lui demande.
- La **fiche du relecteur**, produite en Markdown : ce que le module contacte et pourquoi, ce qu'il demande, montre et garde, sa logique événement par événement, et l'essai de ses écrans hors ligne.

## Décision

### Trois rôles séparés

| Rôle | Où | Ce qu'il tient | Ce qu'il ne tient jamais |
|---|---|---|---|
| **Service de soumission** | Serveur OVH, compte système à lui, derrière Caddy | Les comptes d'auteurs, les fichiers `.pfmod` reçus, l'état de chaque soumission, les échanges | Aucune clé de signature, aucun accès en écriture au dépôt |
| **Espace de gestion** | Service à part, plus tard (décision n°3) | La file de relecture, les décisions | Aucune clé de signature |
| **Poste de l'éditeur** | Machine de l'utilisateur | La clé de publication (ADR 0024) | — |

**La signature reste sur le poste de l'éditeur**, comme pour les modules officiels : un service en ligne compromis ne peut rien publier. Une soumission acceptée attend dans le service. `pfrepo community` la récupère, refait la vérification, la signe avec la clé de publication en canal `community`, puis l'envoie au dépôt. L'index continue d'être signé par le minuteur du serveur.

### Le parcours d'une soumission

```mermaid
flowchart LR
  A[Envoi du .pfmod] --> B{Vérification automatique}
  B -- refus --> R1[Refusée, avec le rapport]
  B -- passée --> C[En attente de relecture]
  C --> D{Relecteur}
  D -- changements --> E[Changements demandés]
  E --> A
  D -- refus --> R2[Refusée, avec un motif]
  D -- accord --> F[Acceptée]
  F --> G[pfrepo community : vérifie, signe, publie]
  G --> H[Publiée]
```

- **Compte d'auteur** : une adresse électronique vérifiée par un lien à usage unique, sans mot de passe, et un nom affiché sur la fiche du module. Une nouvelle version de son module ne peut venir que de lui.
- **Envoi** : un `.pfmod` de 8 Mio au plus, que le service vérifie aussitôt (`review.Archive`, DNS compris). Un refus automatique répond en quelques secondes, avec le rapport.
- **Relecture** : le relecteur voit la fiche, installe le fichier sur un serveur d'essai, puis accepte, refuse avec un motif, ou demande des changements. L'auteur suit l'état et les échanges. **Aucun délai n'est annoncé.**
- **Avant l'espace de gestion** : le relecteur agit depuis son poste, `pfrepo community list | show | accept | refuse | changes`, avec un jeton de relecteur que le service ne donne qu'à lui. L'espace de gestion prendra ces mêmes routes.
- **Mise à jour** : chaque version repasse par la vérification et la relecture. Une version qui demande une capacité nouvelle reste à accepter par chaque administrateur, comme pour un module officiel (ADR 0024).

### Le dépôt : le même, avec un canal

- Une version publiée porte, **dans sa signature**, `"channel": "community"`, le nom de son auteur et la date de la relecture. Un serveur affiche « Communauté, vérifié par ProtoFlix », et une notation en étoiles pourra s'y ajouter plus tard (décision n°2).
- Un module communautaire a un identifiant en `x.`, jamais celui d'un module officiel.
- Il **ne s'installe jamais automatiquement**, ni à la première installation ni pour une mise à jour : il faut l'accord de l'administrateur.
- **Retrait** : une liste signée des versions retirées, lue avec l'index. Un serveur désactive un module retiré et le dit à l'administrateur.

Le canal, la mention, le filtre « Communauté » et le retrait sont le lot 8. Ils demandent un changement du format signé du dépôt, compatible : un serveur actuel ignore un champ qu'il ne connaît pas dans une version, mais ne doit pas installer sans accord ce qu'il prendrait pour un module officiel. Le lot 8 tranchera donc entre un champ nouveau, que les serveurs plus anciens refusent, et une catégorie à part dans l'index.

### Sécurité et vie privée

- **Le service ne fait confiance à aucun fichier reçu** : il ne l'exécute jamais. Il le lit avec `repo.Unpack` (taille, liens, chemins), et la vérification fait tourner le graphe dans le moteur, hors ligne et dans ses budgets.
- **Limites** : 5 soumissions par jour et par compte, 20 comptes par jour et par adresse IP, 8 Mio par fichier, 50 Mio par auteur.
- **Données gardées** : l'adresse électronique et le nom de l'auteur, ses fichiers et les échanges, tant que le compte existe. À la suppression du compte, tout part, sauf les versions publiées : elles restent dans le dépôt avec le nom de l'auteur, comme les conditions le diront.
- **Adresses IP** : le service les garde en mémoire seulement, un jour au plus, pour la limite des inscriptions. Les journaux de Caddy les gardent 7 jours (comme le dépôt, ADR 0024).
- Une politique de confidentialité et des conditions des auteurs, en brouillon dans `docs/legal/`, sont à faire relire par l'avocat **avant l'ouverture**.

### Technique

- **Un programme Go** du dépôt (`server/cmd/pfsubmit`), bibliothèque standard seule, sans dépendance nouvelle. Son état est un fichier JSON et un dossier de fichiers : un seul relecteur, quelques centaines de soumissions, une sauvegarde par simple copie. SQLite viendra si le volume le demande.
- Derrière Caddy, sur un sous-domaine à part, sous un compte système à lui.
- Aucun accès aux dossiers du dépôt ni aux services Klarvi de la machine.

## Alternatives

| Option | Pour | Contre | Décision |
|---|---|---|---|
| Signer dans le service, à l'acceptation | Publication immédiate | Une clé de publication en ligne : un service volé publie pour tous les serveurs | Écarté (ADR 0024) |
| Soumission par courriel seulement | Rien à héberger | Pas de suivi, pas de vérification automatique à l'envoi, des fichiers qui traînent | Gardé seulement en attendant le service |
| Une forge (GitHub, Codeberg) et des demandes de fusion | Outil connu, gratuit | Un compte chez un tiers pour chaque auteur, pas fait pour des non-développeurs | Écarté |
| Un dépôt séparé pour la communauté | Responsabilités séparées | Contraire à la décision n°2 | Écarté |

## Décisions de l'utilisateur (2026-11-08)

1. **Adresse** : `soumettre.modules.klarvi.fr`, en connaissance du lien entre Klarvi et les modules que l'ADR 0024 relève. Devenue `soumettre.modules.protoflix.club` le 2026-11-10, avec le dépôt (ADR 0024).
2. **Courriels** : par le serveur de courriel de Klarvi, sur la machine. Le service n'y fait qu'envoyer, par SMTP authentifié, avec un compte à lui ; il ne touche à rien d'autre de Klarvi.
3. **Relecture** : depuis son poste, par `pfrepo community`, en attendant l'espace de gestion.
4. **Conditions des auteurs et politique de confidentialité** : un brouillon par Claude, à faire relire par l'avocat avant l'ouverture (`docs/legal/`).

Le déploiement sur le serveur OVH attend toujours son accord, chaque fois.

## État (2026-11-08)

Construit et essayé, **pas déployé**.

- **`server/internal/submissions`** : les comptes par lien de connexion, les envois et leur vérification à l'arrivée, les décisions, les échanges, la suppression du compte, et les limites ci-dessus.
  - Les pages des auteurs sont en français, sans script, sous une CSP stricte. Leurs formulaires portent un jeton lié à la session, et l'origine est vérifiée.
  - Le premier auteur d'un identifiant de module le garde pour toutes ses versions. Une nouvelle version remplace celle qui attendait encore.
  - Une adresse jamais confirmée est oubliée au bout d'un jour.
  - Les décisions et les messages du relecteur partent par courriel à l'auteur.
- **`server/cmd/pfsubmit`** : le programme, configuré par l'environnement. Ses secrets, le jeton du relecteur et le mot de passe SMTP, sont lus dans des fichiers.
- **API du relecteur**, par jeton porteur :
  - `GET /api/review/submissions?state=` ;
  - `GET /api/review/submissions/{id}`, qui donne la soumission, la fiche et l'auteur ;
  - `GET .../file` ;
  - `POST .../decision` et `POST .../messages`.
- **`pfrepo community`**, sur le poste de l'éditeur :
  - `list`, `show [-sheet]`, `fetch -o`, `accept`, `changes -m`, `refuse -m`, `published`, `say -m` ;
  - `fetch` et `accept` téléchargent le fichier, vérifient son empreinte et refont la vérification sur le poste, avec le DNS. Ce qui est signé est ce qui a été relu sur ce poste ;
  - le jeton ne voyage qu'en https.
- **Déploiement préparé, non fait** : `deploy/submissions/` contient l'unité systemd confinée, l'exemple d'environnement et le bloc Caddy.
- **Brouillons juridiques** : `docs/legal/conditions-auteurs.md` et `docs/legal/confidentialite-soumission.md`, avec les questions pour l'avocat.

**Reste à faire avant l'ouverture :**

1. La relecture des brouillons par l'avocat. Les pages du service devront ensuite les montrer et y renvoyer à l'inscription.
2. L'accord de l'utilisateur pour le déploiement sur OVH : le compte système, le compte SMTP chez Klarvi, le DNS et Caddy.
3. Le canal communautaire du dépôt, sa mention et le retrait, au lot 8 (ADR 0038).
