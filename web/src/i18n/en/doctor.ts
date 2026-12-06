import type fr from '../fr/doctor'

const doctor: typeof fr = {
  ask: 'Why does it stutter?',
  askAdmin: 'Diagnosis',
  title: 'Playback doctor',
  reading: 'Examining the playback…',
  again: 'Examine again',
  failed: 'The diagnosis could not be made.',
  verdict: {
    smooth: 'Playback is smooth.',
    stalled: (n: number, total: string) => (n === 1 ? `One wait during playback (${total}).` : `${n} waits during playback (${total} in all).`),
    unknown: 'Not enough measures yet: watch for a minute, then examine again.',
  },
  nothing: 'Nothing to report: the file plays without a heavy conversion.',
  cause: {
    network: 'Network',
    server: 'Server',
    client: 'Device',
    file: 'File',
    settings: 'Settings',
  },
  severity: {
    info: 'Good to know',
    warning: 'Worth watching',
    problem: 'Problem',
  },
  finding: {
    network_too_slow: (got: string, need: string) =>
      need ? `The connection fell to ${got}, below the ${need} this quality needs.` : `The connection fell to ${got}, too little for this quality.`,
    server_too_slow: 'The server was not converting fast enough: the player waited for pictures not yet made.',
    device_struggles: 'The network and the server kept up: the device itself struggled to play.',
    hardware_gave_way: 'Hardware acceleration gave way during playback: the processor took over, more slowly.',
    chain_busy: (chain: string, reason: string) =>
      reason === 'cards_full_hybrid'
        ? `The cards were full: this playback was decoded by the processor, then encoded by ${chain}.`
        : reason === 'cards_full_processor'
          ? 'The cards were full: this playback was converted by the processor alone.'
          : `The best card for this playback was full: it went through ${chain}.`,
    /** What the player said failed (client_error): its code, then its own words. */
    client_error: (error: string, detail: string) => {
      const what =
        error === 'decoder_failed'
          ? 'The device’s video decoder failed'
          : error === 'audio_failed'
            ? 'The device could not play the sound'
            : error === 'no_picture'
              ? 'The device received the video but showed no picture'
              : 'The device’s player reported an error'
      return detail ? `${what} (${detail}).` : `${what}.`
    },
  },
  fix: {
    lower_quality_or_move_closer: 'Lower the quality, or move closer to the router (a cable is better still).',
    lower_quality_remote: 'Away from home, the upload speed of the server’s internet box is the limit: lower the quality.',
    enable_hardware_or_direct_play: 'Turn on the server’s hardware acceleration, or play on a device that reads this file as it is.',
    server_busy: 'The server was busy elsewhere: other playbacks or a scan.',
    restart_or_other_device: 'Restart the app, or try another device.',
    check_hardware_acceleration: 'Check hardware acceleration under Server, then play again.',
    device_cannot_read: 'A device that reads this format would avoid the conversion.',
    quality_choice: 'A higher quality is possible if the connection allows it.',
    account_limit: 'A limit set for this account: an administrator can change it.',
    pick_text_subtitles: 'Text subtitles (SRT) would avoid burning them into the picture.',
  },
  measures: {
    title: 'Measures',
    throughput: 'Throughput received',
    throughputValue: (min: string, avg: string) => `${min} at the lowest, ${avg} on average`,
    needed: 'Throughput needed',
    buffer: 'Lowest buffer',
    speed: 'Conversion speed',
    speedValue: (min: string, avg: string) => `×${min} at the lowest, ×${avg} on average`,
    samples: 'Measures',
  },
  live: 'Playing',
  off: 'The playback doctor is off: an administrator turns it on under Modules.',
}

export default doctor
