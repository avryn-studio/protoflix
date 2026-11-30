# Politique de confidentialité du service de soumission

> **BROUILLON — à faire relire par un juriste avant toute ouverture du service.**
> Écrit le 2026-11-08 d'après le code du service (`server/internal/submissions`, `server/cmd/pfsubmit`). Si le code change, cette page change avec lui. Les passages entre crochets sont à compléter ; les notes « Pour le juriste » sont à retirer de la version publiée.

## Qui est responsable

[Nom de l'éditeur, adresse, adresse de contact], responsable du traitement pour le service `soumettre.modules.protoflix.club`.

## Ce que le service garde, et pourquoi

| Donnée | Pourquoi | Base légale | Combien de temps |
|---|---|---|---|
| Adresse électronique | Ouvrir le compte, envoyer le lien de connexion, prévenir des décisions et des messages | Exécution des conditions des auteurs | Tant que le compte existe. Une adresse jamais confirmée est effacée au bout d'un jour. |
| Nom d'auteur (facultatif) | Saluer l'auteur, le nommer dans le catalogue si son module est publié | Exécution des conditions | Tant que le compte existe |
| Fichiers `.pfmod` envoyés, empreinte, taille, dates | Relire le module, le publier s'il est accepté | Exécution des conditions | Tant que le compte existe, ou jusqu'à ce que l'auteur les retire |
| Rapport de vérification automatique | Montrer à l'auteur et au relecteur ce qui est refusé ou à vérifier | Exécution des conditions | Avec la soumission |
| Échanges entre l'auteur et le relecteur | Le suivi de la relecture | Exécution des conditions | Avec la soumission |
| Jetons de connexion et de session | Garder l'auteur connecté | Exécution des conditions | 15 minutes pour un lien, 30 jours pour une session. Seule leur empreinte est écrite. |
| Adresse IP | Limiter les inscriptions abusives : 20 par adresse et par jour | Intérêt légitime : protéger le service | En mémoire seulement, jamais écrite, au plus un jour |
| Journaux d'accès du serveur web : adresse IP, date, page demandée | Sécurité, diagnostic | Intérêt légitime : protéger le service | 7 jours (`deploy/submissions/Caddyfile.snippet`) [à confirmer d'après la configuration réelle du serveur] |

Le service ne fait ni publicité, ni mesure d'audience, ni profilage. Il ne charge aucun script ni aucune ressource d'un autre site.

## Cookie

Un seul cookie : la session de l'auteur connecté (`HttpOnly`, `Secure`, `SameSite=Strict`). Il est nécessaire au service ; il ne demande pas de consentement. Il n'y en a pas d'autre.

## Qui y a accès

- **L'éditeur**, qui relit les modules. Il voit l'adresse et le nom de l'auteur, ses fichiers et ses échanges.
- **Les utilisateurs de ProtoFlix**, pour un module publié seulement. Ils voient le module et le nom d'auteur ; jamais l'adresse.
- **[Hébergeur]**, OVH, qui héberge le serveur en [pays, région]. Il agit en sous-traitant.
- **Le serveur de courriel** de l'éditeur, sur la même machine, qui envoie les messages.

Rien n'est vendu ni cédé. Aucune donnée ne quitte l'Union européenne [à confirmer selon le centre de données].

## Vos droits

Vous pouvez à tout moment :

- **supprimer votre compte**, depuis votre espace : l'adresse, le nom, les fichiers et les échanges sont effacés aussitôt. Les modules déjà publiés restent publiés ; voir les conditions des auteurs, articles 7 et 8 ;
- **demander l'accès à vos données, leur rectification ou leur portabilité**, et vous opposer au traitement fondé sur l'intérêt légitime, en écrivant à [adresse de contact].

Vous pouvez saisir la CNIL (www.cnil.fr) si vous estimez que vos droits ne sont pas respectés.

> Pour le juriste : l'écran du compte ne permet pas encore de changer d'adresse ni d'exporter ses données. La demande par courriel suffit-elle ?

## Sauvegardes

[Si le dossier du service est sauvegardé : dire où, et combien de temps une donnée effacée peut y demeurer, par exemple 30 jours.]

## Changements

Cette page est datée. Un changement qui touche vos droits est annoncé par courriel.

Dernière mise à jour : [date de publication].
