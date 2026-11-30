/*
 * Whether this build carries the demo (vite.config.ts): the development
 * server does, a production build does not. Without it, a browser that finds
 * no ProtoFlix server says so instead of showing synthetic data.
 */
export const DEMO = import.meta.env.VITE_DEMO === 'true'
