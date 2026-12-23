# ADR 0018 — « Ma bibliothèque » : stockage privé par compte

- **Statut** : Accepté le 2026-11-07 (mis en œuvre sans les photos ni les téléchargements, voir « État »)
- **Date** : 2026-11-05

## Contexte

Chaque compte dispose d'un espace privé (photos, vidéos, musique), alimenté par envoi de fichiers ou par les téléchargements. L'administrateur fixe un quota par compte. Le contenu n'est jamais visible des autres comptes.

## Décision

- **Une bibliothèque privée est une `Library` comme les autres**, avec `owner_account_id` non nul et `kind = private`. Le catalogue, l'analyse, la lecture et le moteur de décision sont donc réutilisés sans cas particulier. La règle d'accès s'écrit simplement : `owner_account_id = compte courant`, sans exception pour l'administrateur.
- **Stockage** : une racine dédiée, `PROTOFLIX_PRIVATE_DIR/<account_id opaque>/`, gérée par la couche `storage`. Les noms de fichiers envoyés ne servent jamais de chemin : chaque fichier est stocké sous un nom généré, et le nom d'origine est conservé comme métadonnée.
- **Envoi de fichiers** : protocole **tus** (envoi reprenable, standard ouvert) ou envoi en morceaux maison. **À choisir**, avec tus préféré pour les gros fichiers vidéo. Les limites sont vérifiées **avant** l'acceptation (quota restant, taille déclarée) puis pendant le transfert. Le type réel est vérifié par lecture de la signature et par ffprobe, pas par l'extension. Le fichier transite par une zone temporaire, puis est déplacé atomiquement.
- **Quota** : la consommation est calculée en base et réconciliée périodiquement avec le disque. Un dépassement bloque les nouveaux envois sans jamais supprimer de fichiers.
- **Photos** : avec analyse EXIF minimale et vignettes. Les métadonnées EXIF de localisation sont conservées, mais jamais exposées hors du compte propriétaire.
- **Suppression d'un compte** : l'administrateur choisit entre conserver l'espace pendant un délai, le transférer ou le supprimer. Rien n'est supprimé silencieusement.

## État au 2026-11-07

Fait : bibliothèque par compte créée au premier envoi, envoi reprenable, quota, suppression par le propriétaire, invisibilité pour les autres comptes et l'administrateur.

Écarts avec ce qui précède :

- **Envoi** : création en JSON, puis `PATCH`/`HEAD` avec la sémantique du cœur de tus. Pas besoin de la bibliothèque tus côté client, qui pèserait sur le budget du web.
- **Noms de fichiers** : le fichier garde son nom, rendu sûr (`storage.SafeName`, écriture sans écrasement par `os.Root`), dans le dossier opaque du compte. C'est lui qui identifie une vidéo ; un nom généré aurait demandé une table de correspondance sans gain, puisque le chemin n'est jamais exposé et que quiconque a la main sur l'hôte lit de toute façon les fichiers.
- **Quota** : mesuré sur le disque à chaque demande, rien à réconcilier. Les envois en cours réservent leur taille annoncée. Des fichiers posés à la main dans le dossier d'un compte (par qui a la machine) ne sont indexés que dans son quota : au-delà, l'analyse refuse les plus récents parmi ceux qu'elle ne connaît pas encore, les laisse sur le disque et l'écrit au journal. Ce qui est déjà indexé n'est jamais retiré, et un quota à 0 n'indexe plus rien de nouveau (V2, 2026-12-10).
- **Hors des listes** : la bibliothèque privée n'apparaît ni à l'accueil, ni dans les catalogues, ni dans la recherche de son propriétaire, tant qu'il ne la demande pas par `library_id` : un écran est souvent partagé. Elle reste dans « Reprendre », l'historique et « Ma liste », qui sont déjà à lui.

Téléchargements : `POST /downloads` avec `destination: "private"`. Le fichier compte dans le quota, vérifié dès que sa taille est connue, en cours de route et à l'arrivée. Tant qu'il n'est pas arrivé, il reste dans `DATA_DIR/downloads`, hors du quota. L'administrateur ne voit ni le téléchargement, ni ses événements, et ne peut pas agir dessus. Le service distant, lui, voit le lien.

Suppression de compte : `DELETE /accounts/{id}`, en répétant l'id dans `X-Confirm-Delete`. L'espace part avec le compte, sans délai ni transfert : l'administrateur n'a pas à voir ce qu'il transférerait. Pour tout garder, il désactive le compte, ce qui ne supprime rien. Plafond de tous les espaces : `PROTOFLIX_PRIVATE_MAX_GIB`, refusé à l'envoi comme un disque plein.

Photos : pas un type du catalogue, comme prévu au départ, mais une table à part. Une photo n'a ni édition, ni version, ni lecture, et ouvrir le scanner aux images ferait des affiches rangées dans les dossiers de films autant de photos. Le vrai type est lu dans le fichier, et rien qui puisse porter un script n'est accepté (SVG). Date, appareil et lieu viennent de l'EXIF des JPEG ; les vignettes n'en gardent rien.

Sauvegarde des photos du téléphone (Android, 2026-12-21) : éteinte d'office, par album, Wi-Fi seulement par défaut (réseau non facturé), et les photos déjà là seulement si on le demande. Les règles sont dans `apps/core` (`backup/PhotoBackup.kt`), l'accès au téléphone dans `apps/mobile-android`. Le planificateur d'Android la réveille au mieux une fois par heure, sans service permanent ni dépendance.

- **Jamais deux fois** : un journal sur le téléphone, puis, s'il est perdu, la comparaison avec les photos de l'espace (même taille, mêmes octets au début, au milieu et à la fin, lus par `Range`). Un envoi coupé reprend à `Upload-Offset`.
- **Jamais de suppression** : le téléphone n'est ouvert qu'en lecture, l'application ne demande aucun droit d'écriture.
- **Autorisations** : demandées quand on choisit les albums. `ACCESS_MEDIA_LOCATION` en fait partie, sinon Android retire le lieu de la copie.
- **Coupure** : un client qui disparaît pendant un `PATCH` reçoit `408` et ne fait plus d'erreur `500` au journal, ce qui demandait un rapport à l'administrateur à chaque Wi-Fi perdu.
- **Pas fait** : les vidéos, les RAW (refusés par le serveur), iOS.

Pas fait : l'EXIF des HEIC, les albums de photos, les photos dans la recherche, le transfert d'un espace à un autre compte, ni le délai de conservation prévu plus haut. L'administrateur système lit toujours les fichiers : le risque est dans `threat-model.md`.

## Alternatives

- **Stockage objet (S3 et compatibles)** : non requis en V1, l'interface `storage` le permettra plus tard.
- **Arborescence lisible par nom d'utilisateur** : rejetée, car elle exposerait les noms et créerait des risques de traversée de chemin.

## Conséquences

- (+) Aucune pile de lecture spécifique.
- (−) Le contrôle d'accès des bibliothèques doit traiter correctement le propriétaire. C'est un test de sécurité obligatoire : un compte A ne doit jamais lire, lister, chercher ni lancer en lecture un objet d'une bibliothèque privée de B, y compris en tant qu'administrateur.
