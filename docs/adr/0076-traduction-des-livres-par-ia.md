# ADR 0076 — Traduction des livres par IA

- Statut : proposé (2026-12-23), codé. Demande du propriétaire : traduire les livres (EPUB et PDF) par IA, au choix avec Claude, OpenAI ou une IA locale.
- Complète : ADR 0022 (modules), 0068 (priorité à la lecture), 0069 (traduction des sous-titres), 0073 (livres).

## Contexte

Un livre compte de 300 000 à 1 000 000 de caractères : des centaines de demandes, des heures de travail avec une IA de la maison, et de l'argent avec un service payant. Trois choses en découlent : l'administrateur doit savoir avant de payer, un arrêt ne doit rien faire repayer, et un nom traduit au premier chapitre doit rester le même au dernier.

## Décision

### 1. Un module intégré, éteint d'office

`books.translate` est un module intégré (ADR 0022), pas un programme séparé (ADR 0024). Il a besoin des fichiers des bibliothèques, des droits des livres, de la file des tâches et des clés déjà réglées : un programme séparé ne pourrait rien faire sans qu'on lui ouvre tout cela, et n'isolerait donc rien. Il n'ajoute aucune dépendance.

Les fournisseurs sont ceux des sous-titres. Leur code devient un paquet commun, `internal/llm`. Les clés et l'adresse sont gardées une seule fois, avec les réglages du module des sous-titres ; l'écran du module des livres les montre et les règle aussi, sans allumer l'autre. Le module des livres peut choisir un autre fournisseur ou un autre modèle. Éteint, il laisse lire les traductions déjà faites.

### 2. Une traduction finie est un fichier de plus du livre

C'est un EPUB rangé dans `DATA_DIR/books/translations`, jamais dans la bibliothèque. L'original n'est ouvert qu'en lecture. Il apparaît parmi les fichiers du livre : le lecteur, la recherche, la place, les marque-pages et les notes marchent sans rien savoir de plus, et les droits sont exactement ceux du livre (bibliothèques, âge, espace privé). Dans le lecteur, un choix discret passe de l'original à la traduction, à peu près au même endroit. La lecture à voix haute prend une voix de la langue du texte ouvert. Supprimer une traduction retire ses marque-pages ; les notes que les gens y ont écrites restent, mais sans leur fichier : dans l'original, leur surlignage peut tomber au mauvais endroit.

Seul un administrateur estime, lance, arrête ou supprime. Une fois finie, la traduction est offerte à tous ceux qui peuvent ouvrir le livre.

### 3. Rien ne part sans un accord éclairé

1. **Estimer** lit le livre sur place et n'envoie rien : passages, caractères, jetons, coût aux prix connus du serveur.
2. **Accepter** renvoie la destination montrée (fournisseur, adresse, modèle). Si elle a changé, 409 `ai_changed`. L'accord est inscrit au journal d'audit, sans le titre.
3. **Plafond** : au double des jetons estimés, le travail s'arrête et redemande.

Avec un service extérieur partent tout le texte, le titre et les auteurs. Les images restent, sauf si l'administrateur choisit la lecture des pages (section 7). Avec une IA de la maison, rien ne sort.

### 4. EPUB : seul le texte change

Les passages sont les blocs de texte (paragraphes, titres, cellules, notes), la table des matières et le titre. Dans un passage, la mise en forme, les liens, les appels de note et les images deviennent des balises numérotées que le modèle doit rendre. Le livre est réécrit avec les mêmes fichiers, seuls ces textes changent. Si des balises manquent, le passage est redemandé une fois, puis rendu sans les paires perdues : les images et les ancres sont toujours remises, un lien peut alors perdre son texte.

### 5. PDF : le texte, pas la page

Un PDF place des lettres sur une feuille et ne sait pas ce qu'est un paragraphe. Remettre une traduction plus longue dans la même page demanderait de recomposer chaque page. Le texte est donc extrait, remis en paragraphes, puis donné dans un EPUB, qui s'adapte à tout écran.

| Pris en charge | Non pris en charge |
|---|---|
| Texte sur une ou plusieurs colonnes, mots coupés en fin de ligne, titres (d'après la taille), plan du PDF, images | Mise en page, tableaux (leur texte est repris en ligne), dessins, formules |
| Numéros de page et titres courants retirés | Gras et italique |
| PDF scanné qui porte déjà un texte caché (OCR) : l'écran prévient qu'il peut être abîmé, et le modèle aussi | PDF scanné sans texte : refusé dans ce mode, voir la section 7 |
| | Mot de passe, lettres sans correspondance, écriture de droite à gauche : refusés, avec la raison |

### 6. Le travail

- **Lots** d'environ 2 400 jetons (700 pour une IA de la maison, dont le contexte est souvent court). Chaque lot reçoit la fin de ce qui précède, déjà traduite.
- **Cohérence** : le modèle rend avec chaque lot les noms et les termes qu'il a choisis. Le premier choix l'emporte, et chaque lot reçoit ceux qui apparaissent dans son texte.
- **Reprise** : chaque réponse est écrite en base avec sa consommation dans la même transaction, par empreinte du passage. Panne, redémarrage, arrêt : seul le reste est redemandé. Au pire, une demande en cours au moment d'une coupure est perdue.
- **Refus** : un lot refusé ou trop long est coupé en deux, jusqu'au passage seul. Un passage sans réponse garde sa langue d'origine et il est compté. Au-delà d'un cinquième du livre, ou après douze réponses inutilisables de suite, le travail échoue au lieu de rendre un livre à moitié traduit.
- **Priorité** : la tâche cède à la lecture (ADR 0068). Elle attend avant chaque demande si l'IA est à la maison.
- **Fichier d'origine changé** : la traduction en cours s'arrête et repart du début.

### 7. PDF scanné : l'IA regarde les pages, au choix

Pour un PDF, l'administrateur choisit entre « le texte du fichier » et « l'IA regarde chaque page ». Rien n'est choisi à sa place : la seconde façon envoie l'image des pages, prend plus de temps et coûte plus cher. Tesseract a été écarté : une dépendance lourde, qui lit mal sous un tampon, là où un modèle se sert du sens de la phrase.

- **Quelles pages** : celles que des images couvrent à 60 % au moins. Les autres gardent leur texte, dans le même livre.
- **L'image** : le serveur la compose lui-même (JPEG, fax G4, images sans perte), au bon sens, 1 800 points sur le grand côté. Aucune dépendance de plus.
- **La consigne** : recopier ce qui est imprimé, laisser les tampons, les ratures, les notes à la main, les numéros et titres courants. Sous un tampon, rétablir ce qui ne laisse pas de doute, sinon écrire `[…]`. Une page qui porte un dessin est ajoutée en image.
- **Une demande par page**, gardée dans `book_page_texts` avec sa consommation dans la même transaction. Elle appartient au fichier : une reprise ou une autre langue ne la paie pas deux fois. Elle disparaît avec la dernière traduction de ce fichier.
- **Transcrire sans traduire** : la langue `und` donne le texte d'origine en EPUB, sans la phase de traduction.
- **Une page sans réponse** reste en image et elle est comptée. Au-delà d'un cinquième des pages (et de trois), le travail échoue.
- **L'estimation** compte l'image selon les règles publiées par les fournisseurs (carrés de 28 points pour Claude, de 32 points pour OpenAI, relevées le 2026-12-23) et suppose la longueur du texte. Le plafond du double vaut toujours.
- **Changer de façon** en cours de route est refusé si des passages sont déjà traduits : il faut supprimer d'abord.

### 8. Enregistrer en PDF

Un livre traduit ou transcrit s'enregistre en PDF depuis sa fiche, par tous ceux qui peuvent le lire. C'est le navigateur qui le compose, par sa fenêtre d'impression : il a les lettres de toutes les écritures, coupe les pages et garde les liens. Le serveur aurait eu besoin d'une bibliothèque et de polices pour chaque écriture. Les chapitres, nettoyés par le serveur, sont rassemblés dans un cadre caché où aucun script ne tourne. Le PDF est un texte remis en page et numéroté, pas la copie des pages d'origine.

## Essai du 2026-12-23

Un manuel tamponné de 1944, 36 pages scannées en fax, environ 9 200 mots. Le serveur parlait à un relais local « compatible OpenAI » ; Claude Sonnet, lancé dans des agents Claude Code, y répondait avec la consigne du module.

- **Lecture** : 36 pages sur 36. Un seul mot laissé en `[…]`, sous un tampon (« official »). Les écarts avec l'ancien texte caché du PDF ont été passés en revue ; ceux contrôlés sur l'image donnent raison à Sonnet.
- **Traduction** : 308 passages sur 308 en 34 demandes, aucun gardé en anglais, relue en entier en français.
- **Transcription ensuite** : aucune demande de plus à l'IA.
- **Ce que l'essai ne mesure pas** : l'API d'Anthropic ou d'OpenAI elle-même, le coût réel, et la qualité d'un petit modèle de la maison. Un même agent a traduit tous les lots : il a pu garder des mots en mémoire d'un lot à l'autre, ce que l'API ne fait pas.

## Limites

- Le PDF passe par la fenêtre d'impression : la personne y choisit « Enregistrer au format PDF ». Les polices embarquées d'un EPUB y sont remplacées par celles de l'appareil.
- Les images JPEG 2000, JBIG2 et fax G3 ne sont pas ouvertes. Si plus d'un quart des pages en sont faites, le PDF est refusé avec la raison.
- La lecture des pages dépend du modèle, qui doit savoir lire les images ; un petit modèle de la maison peut se tromper ou inventer. Les passages importants sont à vérifier sur l'original.

- Un livre d'un espace privé ne peut être traduit que par son propriétaire s'il est administrateur.
- Le texte des images, celui de leur description et les extraits de code ne sont pas traduits.
- Un EPUB à mise en page fixe garde ses cadres : un texte plus long peut en déborder.
- Le passage de l'original à la traduction garde la place à peu près.
- L'estimation est un calcul sur la longueur, pas un comptage du fournisseur ; seule sa facture fait foi.
- Les livres ne sont que sur le site : rien n'est ajouté à la TV ni au téléphone.
