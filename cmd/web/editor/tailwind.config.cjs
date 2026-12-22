// The web UI's stylesheet, built into ../static/app.css by `npm run build`, so pages need no CDN.
// Classes are found in the templates, the scripts and in the Go code that builds class names.
const plugin = require('tailwindcss/plugin')
const palette = require('tailwindcss/colors')

const shades = [50, 100, 200, 300, 400, 500, 600, 700, 800, 900, 950]

// The greys, tinted towards the accent. A template names the dark theme's shade, such as
// text-zinc-100; the light theme turns the scale over, so the same class is dark text there.
const greys = {
	dark: ['#fafafc', '#f1f1f7', '#dedee8', '#c4c4d2', '#a1a1b4', '#8a8a9f', '#7b7b90', '#3a3a4d', '#272735', '#17171f', '#0c0c12'],
	light: ['#0d0d16', '#181824', '#2c2c3a', '#43435a', '#58586f', '#686880', '#73738b', '#c6c6d6', '#e1e1eb', '#ffffff', '#f5f5fa'],
}
// The other hues are turned over the same way: pale text on dark becomes dark text on pale.
const hues = ['red', 'emerald', 'amber', 'violet', 'sky', 'orange']
const over = { 50: 950, 100: 900, 200: 800, 300: 700, 400: 600, 500: 500, 600: 600, 700: 400, 800: 300, 900: 300, 950: 200 }

const rgb = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)).join(' ')

function vars(theme) {
	const out = { 'color-scheme': theme }
	shades.forEach((s, i) => { out[`--zinc-${s}`] = rgb(greys[theme][i]) })
	hues.forEach((h) => shades.forEach((s) => { out[`--${h}-${s}`] = rgb(palette[h][theme === 'light' ? over[s] : s]) }))
	return out
}
const scale = (name) => Object.fromEntries(shades.map((s) => [s, `rgb(var(--${name}-${s}) / <alpha-value>)`]))

module.exports = {
	content: ['../ui/**/*.templ', '../ui/**/*.go', '../../websrv/**/*.go', '../static/ui.js', './src/editor.js'],
	theme: {
		extend: {
			colors: { accent: '#7C3AED', ...Object.fromEntries(['zinc', ...hues].map((n) => [n, scale(n)])) },
			// the accent as text is lighter on dark and darker on light, to stay readable
			textColor: { accent: 'rgb(var(--violet-400) / <alpha-value>)' },
			fontFamily: {
				sans: ['Inter', 'ui-sans-serif', 'system-ui', 'sans-serif'],
				mono: ['ui-monospace', 'SFMono-Regular', 'Menlo', 'monospace'],
			},
		},
	},
	plugins: [plugin(({ addBase }) => addBase({ ':root': vars('dark'), ':root.light': vars('light') }))],
}
