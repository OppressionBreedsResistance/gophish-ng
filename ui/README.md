# Admin panel

Preact and TypeScript, built with esbuild into `../static/ui`. The build is committed, so running or
building the server doesn't need Node.

```bash
npm ci --ignore-scripts
npm run watch   # rebuild on every change; reload the browser to see it
npm run check   # types
npm test        # recipients, checks before a launch, templates
npm run build   # before committing
```

- `src/app.tsx` picks the page for the address. Each address is a separate page load, served by `appPage` in
  `controllers/route.go`; a new page needs an entry in both.
- `src/api.ts` has every API call, `src/ui.tsx` the shared controls, `src/app.css` all styles.
- The server only allows scripts from `/ui` (Content-Security-Policy). Don't add inline scripts or files from
  other sites.
- `brand/` has the logo and its alternatives.
