import type * as Demo from '../tv'
import { makeTv } from '../../lib/tvGuide'

/* The demo's channels, none (see none/mock.ts). */
export const channels: typeof Demo.channels = []
export const schedule: typeof Demo.schedule = []
export const demoTv: typeof Demo.demoTv = makeTv([], [], 'demo')
