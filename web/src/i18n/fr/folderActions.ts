/*
 * Making and removing a folder on the server (features/admin/folderText.ts).
 * Beside the picker rather than in manage.ts: the console's chunk is full.
 */
const folderActions = {
  make: 'Nouveau dossier',
  makeName: 'Nom du nouveau dossier',
  makeIn: (folder: string) => `Dans « ${folder} »`,
  makeSubmit: 'Créer',
  makeClosed: 'Impossible d’y créer un dossier.',
  remove: 'Supprimer ce dossier',
  removeAsk: (folder: string) => `Supprimer le dossier vide « ${folder} » du disque ?`,
  removeSubmit: 'Supprimer',
  cancel: 'Annuler',
  /** Why this folder stays, by the server's code (remove_problem). */
  keep: {
    not_empty: 'Ce dossier n’est pas vide. ProtoFlix ne supprime ici que les dossiers vides, pour ne jamais effacer vos fichiers.',
    in_use: 'Une bibliothèque utilise ce dossier. Retirez-le d’abord de la bibliothèque.',
    protected: 'Ce dossier ne se supprime pas d’ici : c’est un disque, un raccourci ou un dossier du système.',
  } as Record<string, string>,
  /** What the server answered, by its code. */
  refused: {
    validation_failed: 'Ce nom ne convient pas : évitez / \\ : * ? et un point au début.',
    folder_exists: 'Un dossier ou un fichier porte déjà ce nom.',
    folder_read_only: 'Ce dossier est en lecture seule pour ProtoFlix.',
    permission_denied: 'Le compte du serveur n’a pas le droit d’écrire ici.',
    folder_failed: 'Le disque a refusé. Le dossier est peut-être utilisé par un autre programme.',
  } as Record<string, string>,
}

export default folderActions
