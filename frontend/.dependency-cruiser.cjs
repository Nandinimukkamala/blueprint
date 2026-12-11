// Layering for src/. Pages are the feature level (one file per section today; they become folders in B2+).
// Lower layers never import upward: shared <- api, render, export <- hooks <- components <- pages <- App.
const noUp = (name, from, ...forbidden) => ({
  name, severity: 'error', comment: `${from} must not import ${forbidden.join(', ')}`,
  from: { path: `^src/${from}/`, pathNot: '\\.test\\.' }, to: { path: forbidden.map((d) => `^src/${d}/`) },
})
module.exports = {
  forbidden: [
    { name: 'no-circular', severity: 'error', from: {}, to: { circular: true } },
    noUp('shared-is-a-leaf', 'shared', 'pages', 'components', 'hooks', 'api', 'render', 'export'),
    noUp('api-below-hooks', 'api', 'pages', 'components', 'hooks', 'render', 'export'),
    noUp('render-below-hooks', 'render', 'pages', 'components', 'hooks'),
    noUp('export-below-hooks', 'export', 'pages', 'components', 'hooks'),
    noUp('hooks-below-components', 'hooks', 'pages', 'components'),
    noUp('components-below-pages', 'components', 'pages'),
  ],
  options: { tsConfig: { fileName: 'tsconfig.json' }, doNotFollow: { path: 'node_modules' }, exclude: { path: '\\.test\\.|^src/test/' } },
}
