// The web UI's stylesheet, built into ../static/app.css by `npm run build`, so pages need no CDN.
// Classes are found in the templates, the scripts and in the Go code that builds class names.
const plugin = require('tailwindcss/plugin')
const palette = require('tailwindcss/colors')

const shades = [50, 100, 200, 300, 400, 500, 600, 700, 800, 900, 950]

// The greys, Apple's system ones. A template names the dark theme's shade, such as
// text-zinc-100; the light theme turns the scale over, so the same class is dark text there.
const greys = {
	dark: ['#ffffff', '#f5f5f7', '#e5e5ea', '#c7c7cc', '#a1a1a6', '#8e8e93', '#7c7c80', '#48484a', '#2c2c2e', '#1c1c1e', '#000000'],
	light: ['#1d1d1f', '#1d1d1f', '#333336', '#48484a', '#5f5f64', '#6a6a6f', '#7c7c80', '#c7c7cc', '#e5e5ea', '#ffffff', '#f2f2f7'],
}
// The accent: the system blue, for what can be pressed and what is running.
const accents = {
	dark: ['#f0f7ff', '#d9ebff', '#add5ff', '#7cbcff', '#409cff', '#0a84ff', '#0071e3', '#0a4a8f', '#0b3a6e', '#0a2a4f', '#071c35'],
	light: ['#00254d', '#003566', '#004a94', '#0058b0', '#0066cc', '#007aff', '#0071e3', '#7ab8ff', '#a8d1ff', '#cfe5ff', '#e6f1ff'],
}
// The other hues, their middle shades the system colours. They are turned over the same way: pale
// text on dark becomes dark text on pale.
const ramps = {
	red: { ...palette.red, 400: '#ff6961', 500: '#ff3b30' },
	emerald: { ...palette.green, 400: '#30d158', 500: '#34c759' },
	amber: { ...palette.amber, 400: '#ffb340', 500: '#ff9f0a' },
	indigo: palette.indigo,
	orange: palette.orange,
}
const over = { 50: 950, 100: 900, 200: 800, 300: 700, 400: 600, 500: 500, 600: 600, 700: 400, 800: 300, 900: 300, 950: 200 }

const rgb = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)).join(' ')

function vars(theme) {
	const out = { 'color-scheme': theme }
	shades.forEach((s, i) => {
		out[`--zinc-${s}`] = rgb(greys[theme][i])
		out[`--accent-${s}`] = rgb(accents[theme][i])
		for (const h in ramps) { out[`--${h}-${s}`] = rgb(ramps[h][theme === 'light' ? over[s] : s]) }
	})
	return out
}
const scale = (name) => Object.fromEntries(shades.map((s) => [s, `rgb(var(--${name}-${s}) / <alpha-value>)`]))

module.exports = {
	// a tap must not leave a hover look behind on a phone
	future: { hoverOnlyWhenSupported: true },
	content: ['../ui/**/*.templ', '../ui/**/*.go', '../../websrv/**/*.go', '../static/ui.js', '../static/timeline.js', '../static/map.js', './src/editor.js'],
	theme: {
		extend: {
			colors: {
				...Object.fromEntries(['zinc', ...Object.keys(ramps)].map((n) => [n, scale(n)])),
				accent: { ...scale('accent'), DEFAULT: 'rgb(var(--accent-600) / <alpha-value>)' },
			},
			// the accent as text is lighter on dark and darker on light, to stay readable
			textColor: { accent: { DEFAULT: 'rgb(var(--accent-400) / <alpha-value>)' } },
			borderRadius: { lg: '0.625rem', '2xl': '1.125rem', '3xl': '1.5rem' },
			// San Francisco on Apple's devices, and Inter, served by gorun, everywhere else
			fontFamily: {
				sans: ['-apple-system', 'BlinkMacSystemFont', 'Inter', 'ui-sans-serif', 'system-ui', 'sans-serif'],
				mono: ['ui-monospace', 'SFMono-Regular', 'Menlo', 'monospace'],
			},
		},
	},
	plugins: [plugin(({ addBase }) => addBase({ ':root': vars('dark'), ':root.light': vars('light') }))],
}
