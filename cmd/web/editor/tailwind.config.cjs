// The web UI's stylesheet, built into ../static/app.css by `npm run build`, so pages need no CDN.
// Classes are found in the templates and in the Go code that builds class names.
module.exports = {
	darkMode: 'class',
	content: ['../ui/**/*.templ', '../ui/**/*.go', '../../websrv/**/*.go'],
	theme: {
		extend: {
			colors: { accent: '#7C3AED' },
			fontFamily: {
				sans: ['Inter', 'ui-sans-serif', 'system-ui', 'sans-serif'],
				mono: ['ui-monospace', 'SFMono-Regular', 'Menlo', 'monospace'],
			},
		},
	},
}
