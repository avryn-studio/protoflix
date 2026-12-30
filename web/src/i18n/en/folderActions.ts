import type folderActions from '../fr/folderActions'

const en: typeof folderActions = {
  make: 'New folder',
  makeName: 'Name of the new folder',
  makeIn: (folder: string) => `In “${folder}”`,
  makeSubmit: 'Create',
  makeClosed: 'You can’t create a folder here.',
  remove: 'Delete this folder',
  removeAsk: (folder: string) => `Delete the empty folder “${folder}” from the disk?`,
  removeSubmit: 'Delete',
  cancel: 'Cancel',
  keep: {
    not_empty: 'This folder isn’t empty. ProtoFlix only deletes empty folders here, so that it never erases your files.',
    in_use: 'A library uses this folder. Remove it from the library first.',
    protected: 'This folder can’t be deleted from here: it’s a drive, a shortcut or a system folder.',
  } as Record<string, string>,
  refused: {
    validation_failed: 'This name won’t do: avoid / \\ : * ? and a dot at the start.',
    folder_exists: 'A folder or a file already has this name.',
    folder_read_only: 'This folder is read-only for ProtoFlix.',
    permission_denied: 'The server’s account is not allowed to write here.',
    folder_failed: 'The disk refused. Another program may be using the folder.',
  } as Record<string, string>,
}

export default en
