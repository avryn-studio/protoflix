import type fr from '../fr/together'

const together: typeof fr = {
  title: 'Watch together',
  lead: 'Open a room: your friends and family join with the code or the link, from their own account and device. Pause, seek and resume hold for everyone.',
  open: 'Open a room',
  opening: 'Opening the room…',
  code: 'Room code',
  copyLink: 'Copy the link',
  copied: 'Link copied',
  members: 'In the room',
  you: 'you',
  creator: 'opened the room',
  loading: 'loading…',
  waiting: (names: string) => `Waiting for ${names}…`,
  leave: 'Leave the room',
  speedOff: 'Playback speed stays normal in a room.',
  failed: 'The room could not be opened.',
  off: 'Synced playback is off: an administrator turns it on under Modules.',
  notice: {
    paused: (who: string) => `${who} paused`,
    played: (who: string) => `${who} resumed playback`,
    seeked: (who: string, at: string) => `${who} went to ${at}`,
    item: (who: string) => `${who} moves on`,
    joined: (who: string) => `${who} joined the room`,
    left: (who: string) => `${who} left the room`,
    waiting: (names: string) => `Waiting for ${names}`,
    ready: 'Everyone is ready',
  },
  join: {
    title: 'Join a room',
    lead: 'Enter the code given by the person who opened the room.',
    label: 'Room code',
    submit: 'Join',
    joining: 'Joining the room…',
    notFound: 'No room with this code, or you have no access to this title.',
    full: 'This room is full: 16 devices at most.',
    rate: 'Too many tries: try again in a minute.',
    failed: 'The room could not be joined.',
  },
  list: (names: string[]) => (names.length <= 1 ? names.join('') : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`),
}

export default together
