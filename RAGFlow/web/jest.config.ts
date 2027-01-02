import type { Config } from 'jest';

const config: Config = {
  testEnvironment: 'jsdom',
  transform: {
    // Local wrapper around esbuild-jest that also defines import.meta.env;
    // see jest-esbuild-transformer.cjs
    '^.+\\.(ts|tsx|js|jsx|mjs)$': '<rootDir>/jest-esbuild-transformer.cjs',
  },
  // ESM-only packages (markdown/unified ecosystem, d3-force + d3-* deps, and
  // react-resizable-panels) must be transformed by Jest.
  transformIgnorePatterns: [
    '/node_modules/(?!(?:react-markdown|remark-[^/]+|rehype-[^/]+|hast[^/]*|mdast-[^/]+|unist-[^/]+|micromark[^/]*|unified|vfile[^/]*|bail|trough|devlop|is-plain-obj|property-information|space-separated-tokens|comma-separated-tokens|zwitch|ccount|character-[^/]+|decode-named-character-reference|trim-lines|longest-streak|parse5|entities|html-[^/]+|web-namespaces|markdown-[^/]+|inline-style-parser|estree-[^/]+|escape-string-regexp|d3-force|d3-dispatch|d3-quadtree|d3-timer|react-resizable-panels)/)',
  ],
  moduleNameMapper: {
    // Asset/style stubs must precede the `@/` alias — the alias rewrites
    // `@/assets/x.png` to a real path and only the first matching mapper runs.
    '\\.(css|less|scss|sass)$': '<rootDir>/__mocks__/styleMock.js',
    '\\.(jpg|jpeg|png|gif|svg|webp)(\\?raw)?$':
      '<rootDir>/__mocks__/fileMock.js',
    // Drags the app shell (routes/react-router) into jsdom; see __mocks__
    '^@/components/layout-recognize-form-field$':
      '<rootDir>/__mocks__/layout-recognize-form-field.js',
    // The app shell itself: createBrowserRouter runs at module scope and
    // needs the fetch Request global, which jsdom does not provide.
    '^@/routes$': '<rootDir>/__mocks__/routes.js',
    // Keep the OSS no-op mapping ahead of the generic `@/` mapping.
    '^@/ee/(.*)$': '<rootDir>/src/ee-stub/$1',
    '^@/(.*)$': '<rootDir>/src/$1',
    '^human-id$': '<rootDir>/__mocks__/human-id.js',
  },
  setupFilesAfterEnv: ['<rootDir>/jest-setup.ts'],
  collectCoverageFrom: [
    'src/**/*.{ts,tsx,js,jsx}',
    '!src/.umi/**',
    '!src/.umi-test/**',
    '!src/.umi-production/**',
    '!**/*.d.ts',
    '!coverage/**',
    '!dist/**',
    '!config/**',
    '!mock/**',
  ],
  coverageThreshold: {
    global: {
      lines: 1,
    },
  },
  testPathIgnorePatterns: ['/node_modules/', '/dist/'],
};

export default config;
