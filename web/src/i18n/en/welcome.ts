import type fr from '../fr/welcome'

const welcome: typeof fr = {
  share: 'Share',
  shareTitle: 'Send the invitation',
  shareLead: 'Send this message, or have the person scan the QR code with their phone.',
  copyMessage: 'Copy the message',
  copyLink: 'Copy the link',
  copied: 'Copied',
  qrLabel: 'QR code of the invitation link',
  message: (from: string, word: string, link: string) =>
    `${from} invites you to ProtoFlix to watch movies and series.${word ? `\n\n${word}` : ''}\n\nCreate your account here: ${link}`,
  linkOnce: 'The link is only shown when it is created: keep this message or send it now.',
  speedOf: (rate: string, where: string) => `${rate} ${where}`,
  remote: 'away from home',
  local: 'at home',
  invitedBy: 'A word from the person who invites you',
  title: 'Welcome!',
  lead: 'Two minutes to make everything work well: we measure your connection, then set ProtoFlix up on the device of your choice.',
  speed: {
    title: 'Your connection',
    start: 'Measure my connection',
    again: 'Measure again',
    running: 'Measuring…',
    failed: 'The measure did not complete. Check your connection, then try again.',
    result: (rate: string, ms: string) => `${rate}, response time ${ms}`,
    verdict: {
      uhd: 'Perfect: 4K plays with no trouble.',
      fhd: 'Very good: Full HD (1080p) plays with no trouble.',
      hd: 'Good: HD (720p) plays; Full HD may pause now and then.',
      low: 'Tight: ProtoFlix will lower the quality so playback stays smooth.',
    },
    kept: 'The result goes to the person who invites you, so they can set your quality as well as possible.',
  },
  devices: {
    title: 'Which device will you watch on?',
    label: 'Choose a device',
    tv: 'Android TV',
    phone: 'Android phone',
    computer: 'Computer',
    other: 'Other TV, iPhone, iPad',
  },
  address: 'Server address',
  copyAddress: 'Copy the address',
  guide: {
    tv: [
      'On the TV, install the ProtoFlix app: download it below onto a USB stick, or from the TV’s browser.',
      'Open the app: at home it finds the server by itself. Elsewhere, enter the address above.',
      'The TV shows a code: open the Pair a device page on your phone or computer, and enter it.',
    ],
    phone: [
      'Download the ProtoFlix app below and install it (Android asks you to allow the installation).',
      'Open it, then sign in with your email address and password.',
      'Or, quicker: on a computer already signed in, open your account and scan the sign-in QR code.',
    ],
    computer: ['Nothing to install: ProtoFlix plays in the browser.', 'Bookmark this address to come back.'],
    other: [
      'On an iPhone, an iPad or a TV without Android, open ProtoFlix in the browser, at the address above.',
      'For the living-room TV, an Android TV box or a Chromecast with Google TV will do, with the ProtoFlix app.',
    ],
  },
  downloadTv: 'Download the TV app',
  downloadPhone: 'Download the app',
  pair: 'Pair a device',
  done: 'Let’s go',
}

export default welcome
