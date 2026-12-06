/*
 * Whether this build carries the demo (vite.config.ts): the development
 * server does, a production build does not. Without it, a browser that finds
 * no ProtoFlix server says so instead of showing synthetic data.
 */
export const DEMO = import.meta.env.VITE_DEMO === 'true'

/**
 * The public demo of protoflix.club/essayer/ (VITE_DEMO=open): the demo, on
 * open movies, with no server behind it (lib/openDemo.ts answers in its place).
 */
export const OPEN = import.meta.env.VITE_DEMO_OPEN === 'true'
