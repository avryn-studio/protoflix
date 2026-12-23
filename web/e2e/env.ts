import { join, resolve } from 'node:path'

/** The tests' own ports: neither the development server (8096) nor its Vite (5173). */
export const API_PORT = Number(process.env.E2E_API_PORT ?? 8098)
export const WEB_PORT = Number(process.env.E2E_WEB_PORT ?? 5174)
export const BASE_URL = `http://localhost:${WEB_PORT}`

/** What a run leaves for the next steps (built server, signed-in state, item ids); not versioned. */
export const STATE_DIR = resolve(import.meta.dirname, process.env.E2E_API_PORT ? `.state-${process.env.E2E_API_PORT}` : '.state')
export const STATE = join(STATE_DIR, 'session.json')
