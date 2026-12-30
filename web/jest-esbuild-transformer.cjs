// Jest transformer wrapping esbuild with the same options esbuild-jest was
// configured with, plus `define: { 'import.meta.env': '{}' }` — esbuild-jest@0.5
// does not forward esbuild's `define` option, and source files read Vite's
// import.meta.env at module scope, which crashes under jest's cjs runtime.
// Files containing jest.mock still go through esbuild-jest for its babel-based
// mock hoisting.
const path = require('node:path');
const esbuild = require('esbuild');
const esbuildJest = require('esbuild-jest');

const esbuildJestTransformer = esbuildJest.createTransformer({
  sourcemap: true,
  loaders: { '.ts': 'tsx' },
});

const supportedLoaders = ['js', 'jsx', 'ts', 'tsx', 'json'];

module.exports = {
  createTransformer() {
    return {
      process(content, filename, config, opts) {
        const extension = path.extname(filename).slice(1);
        const sourceLoader =
          extension === 'ts'
            ? 'tsx'
            : extension === 'mjs'
              ? 'js'
              : supportedLoaders.includes(extension)
                ? extension
                : 'text';
        if (
          /\bjest\.(?:mock|unmock|enableAutomock|disableAutomock)\s*\(/.test(
            content,
          )
        ) {
          // Hoist mocks only after removing TypeScript: Babel's Jest hoister
          // must not mistake imported types for runtime bindings.
          const javascript = esbuild.transformSync(content, {
            loader: sourceLoader,
            format: 'esm',
            jsx: 'preserve',
            target: 'es2018',
            define: {
              'import.meta.env': '{}',
              'import.meta.glob': 'jestImportMetaGlob',
            },
          }).code;
          return esbuildJestTransformer.process(
            javascript,
            filename,
            config,
            opts,
          );
        }
        const result = esbuild.transformSync(content, {
          loader: sourceLoader,
          format: 'cjs',
          target: 'es2018',
          sourcemap: true,
          sourcesContent: false,
          sourcefile: filename,
          define: {
            'import.meta.env': '{}',
            // Vite's glob import; jestImportMetaGlob is set in jest-setup.ts
            'import.meta.glob': 'jestImportMetaGlob',
          },
        });
        return { code: result.code, map: JSON.parse(result.map) };
      },
    };
  },
};
