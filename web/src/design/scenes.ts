import type { ArtworkSpec } from '../data/types'

/*
 * The drawn scenes (Artwork): fallbacks and decor, demo or server alike.
 * Generated from palettes, so nothing here is a picture of a real title.
 */

export const art = {
  frontier: {
    seed: 'frontier',
    palette: {
      skyTop: '#090b26',
      skyMid: '#3b2766',
      horizon: '#d8605a',
      glow: '#ff7a5c',
      ridges: ['#2a1838', '#180f27', '#0b0916'],
    },
    glowX: 0.74,
    planet: { x: 0.9, y: 0.12, r: 0.2, light: '#8fa6ff', dark: '#2a2f78' },
    moon: { x: 0.52, y: 0.16, r: 0.022 },
  },
  frontierDune: {
    seed: 'frontier-dune',
    palette: {
      skyTop: '#2a1630',
      skyMid: '#b2483a',
      horizon: '#ffb057',
      glow: '#ffc979',
      ridges: ['#8a3a2a', '#5c2219', '#2a100c'],
    },
    glowX: 0.4,
  },
  horizon: {
    seed: 'horizon',
    palette: {
      skyTop: '#16233a',
      skyMid: '#4f6c96',
      horizon: '#c6d5ea',
      glow: '#e8f0ff',
      ridges: ['#7a90b2', '#3e5272', '#1a2438'],
    },
    glowX: 0.3,
  },
  nexus: {
    seed: 'nexus',
    palette: {
      skyTop: '#151634',
      skyMid: '#8e4766',
      horizon: '#f0955a',
      glow: '#ffb26b',
      ridges: ['#261d3c', '#18132b', '#0d0b1a'],
    },
    glowX: 0.55,
    skyline: true,
  },
  arcanis: {
    seed: 'arcanis',
    palette: {
      skyTop: '#0d2627',
      skyMid: '#2c6650',
      horizon: '#a2cf85',
      glow: '#dcf3a3',
      ridges: ['#1f4a36', '#133424', '#0a1f15'],
    },
    glowX: 0.8,
    foliage: true,
  },
  abysses: {
    seed: 'abysses',
    palette: {
      skyTop: '#03101f',
      skyMid: '#0b3554',
      horizon: '#1f7a9a',
      glow: '#53d0e8',
      ridges: ['#0b2a40', '#071d2e', '#03111c'],
    },
    glowX: 0.66,
    moon: { x: 0.7, y: 0.22, r: 0.05 },
  },
  solstice: {
    seed: 'solstice',
    palette: {
      skyTop: '#1d1027',
      skyMid: '#7c3155',
      horizon: '#f2a65a',
      glow: '#ffd27a',
      ridges: ['#5a2340', '#35152c', '#170a16'],
    },
    glowX: 0.7,
    planet: { x: 0.78, y: 0.3, r: 0.07, light: '#ffe2a8', dark: '#e0743c' },
  },
} satisfies Record<string, ArtworkSpec>
