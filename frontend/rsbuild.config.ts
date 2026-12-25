import { createRequire } from 'module';
import { arch } from 'os';
import { dirname, resolve } from 'path';
import { fileURLToPath } from 'url';
import { defineConfig, loadEnv } from '@rsbuild/core';
import { pluginReact } from '@rsbuild/plugin-react';
import { pluginSass } from '@rsbuild/plugin-sass';
import { pluginSvgr } from '@rsbuild/plugin-svgr';
import { RsdoctorRspackPlugin } from '@rsdoctor/core';

const __dirname = dirname(fileURLToPath(import.meta.url));
const require = createRequire(import.meta.url);

// sass-embedded has no native bindings on ppc64le/s390x; use pure JS sass there.
const usePureSass = ['ppc64', 's390x'].includes(arch());

const { publicVars } = loadEnv({ prefixes: ['REACT_APP_'] });

// Catch-all so any unmatched process.env.X resolves to undefined instead of crashing.
// Skipped during test runs because Rstest's runtime needs real process.env access.
const isTestRunner = Boolean(process.env.RSTEST || process.env.TEST_RUNNER);
const processEnvFallback = isTestRunner ? {} : { 'process.env': JSON.stringify({}) };

// RSDOCTOR=true — Rsbuild's built-in Rsdoctor integration (local: `yarn build:rsdoctor`).
// RSDOCTOR_CI=true — brief JSON only for rsdoctor-action (`yarn build:rsdoctor:ci`).
const rsdoctorCi = process.env.RSDOCTOR_CI === 'true';

// Preserve React component names so Cypress cy.getReact() can find them via the fiber tree.
const keepNames = {
  jsOptions: {
    minimizerOptions: {
      compress: { keep_classnames: true, keep_fnames: true },
      mangle: { keep_classnames: true, keep_fnames: true }
    }
  }
};

export default defineConfig({
  plugins: [
    pluginReact(),
    pluginSass(
      usePureSass
        ? {
            sassLoaderOptions: {
              implementation: require.resolve('sass')
            }
          }
        : {}
    ),
    pluginSvgr({ mixedImport: true })
  ],
  html: {
    template: './public/index.html'
  },
  output: {
    assetPrefix: './',
    distPath: { root: 'build' },
    minify: keepNames,
    sourceMap: { css: false, js: false }
  },
  source: {
    define: {
      ...publicVars,
      ...processEnvFallback,
      'process.env.NODE_ENV': JSON.stringify(process.env.NODE_ENV || 'development'),
      'process.env.PUBLIC_URL': JSON.stringify(''),
      'process.env.API_PROXY': JSON.stringify(process.env.API_PROXY || ''),
      'process.env.CSS_PREFIX': JSON.stringify(process.env.CSS_PREFIX || 'kiali'),
      'process.env.I18N_NAMESPACE': JSON.stringify(process.env.I18N_NAMESPACE || ''),
      'process.env.RSTEST': false,
      'process.env.TEST_RUNNER': JSON.stringify(process.env.TEST_RUNNER || '')
    },
    tsconfigPath: './tsconfig.json'
  },
  resolve: {
    // PatternFly components must share one react-core instance because each copy
    // creates its own React contexts. Transitive dependencies such as react-topology
    // can resolve another copy even when their version ranges overlap with ours.
    // When a graph context menu and its items use different copies, selections do
    // not reach the menu's close handler, leaving it open over wizard modals.
    // Keep this safeguard even after deduplicating the lockfile: future dependency
    // updates can reintroduce multiple copies. Resolve all react-core imports to
    // the project-root copy supplied by our direct dependency; this does not
    // automatically select the highest installed version.
    dedupe: ['@patternfly/react-core']
  },
  tools: {
    cssExtract: {
      loaderOptions: {
        publicPath: '../../'
      }
    },
    rspack: config => {
      config.resolve = config.resolve || {};
      config.resolve.alias = config.resolve.alias || {};
      config.resolve.alias['monaco-editor$'] = resolve(
        __dirname,
        'node_modules/monaco-editor/esm/vs/editor/editor.api.js'
      );
      // monaco-editor 0.56+ moved YAML under languages/definitions; package exports do not expose deep paths.
      config.resolve.alias['monaco-editor/esm/vs/languages/definitions/yaml/register.js'] = resolve(
        __dirname,
        'node_modules/monaco-editor/esm/vs/languages/definitions/yaml/register.js'
      );
      // PatternFly 6.5+ imports useId from React for SSR-safe IDs; React 17 does not
      // export useId but PF handles that at runtime. Disable static export checks.
      config.module = config.module || {};
      config.module.parser = config.module.parser || {};
      config.module.parser.javascript = {
        ...config.module.parser.javascript,
        importExportsPresence: false
      };

      if (rsdoctorCi) {
        config.plugins = config.plugins || [];
        config.plugins.push(
          new RsdoctorRspackPlugin({
            disableClientServer: true,
            output: {
              mode: 'brief',
              options: {
                type: ['json']
              }
            }
          })
        );
      }
    }
  },
  server: {
    historyApiFallback: true,
    open: true,
    port: Number(process.env.PORT) || 3001,
    proxy: {
      '/api': {
        changeOrigin: true,
        target: process.env.KIALI_PROXY_URL || 'http://localhost:20001'
      }
    }
  }
});
