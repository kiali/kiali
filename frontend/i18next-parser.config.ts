// I18next parser configuration

const translationFunctions = ['t', 'translateFn', 'filterText'];

const i18nextParserConfig = {
  createOldCatalogs: false,
  // Save the \_old files

  defaultNamespace: 'translation',
  // Default namespace used in your i18next config

  defaultValue: (_locale: string, _namespace: string, key: string, value: string): string => {
    return value || key;
  },
  // Default value to give to keys with no value
  // You may also specify a function accepting the locale, namespace, key, and value as arguments

  keySeparator: false,
  // Key separator used in your translation keys
  // If you want to use plain english keys, separators such as `.` and `:` will conflict. You might want to set `keySeparator: false` and `namespaceSeparator: false`. That way, `t('Status: Loading...')` will not think that there are a namespace and three separator dots for instance.

  // see below for more details
  lexers: {
    hbs: ['HandlebarsLexer'],
    handlebars: ['HandlebarsLexer'],

    htm: ['HTMLLexer'],
    html: ['HTMLLexer'],

    mjs: ['JavascriptLexer'],
    js: ['JavascriptLexer'], // if you're writing jsx inside .js files, change this to JsxLexer
    ts: [{ lexer: 'JavascriptLexer', functions: translationFunctions }],
    jsx: ['JsxLexer'],
    tsx: [{ lexer: 'JsxLexer', functions: translationFunctions }],

    default: ['JavascriptLexer']
  },

  locales: ['en', 'es', 'fr', 'ja', 'ko', 'zh'],
  // Locales whose catalogs are written by i18next-parser.
  // `en` is generated locally for reference and is gitignored; commit translated catalogs only.

  namespaceSeparator: '~',
  // Namespace separator used in your translation keys
  // If you want to use plain english keys, separators such as `.` and `:` will conflict. You might want to set `keySeparator: false` and `namespaceSeparator: false`. That way, `t('Status: Loading...')` will not think that there are a namespace and three separator dots for instance.

  output: 'public/locales/$LOCALE/$NAMESPACE.json',
  // Supports $LOCALE and $NAMESPACE injection
  // Supports JSON (.json) and YAML (.yml) file formats
  // Where to write the locale files relative to process.cwd()

  sort: true
  // Whether or not to sort the catalog. Can also be a [compareFunction](https://developer.mozilla.org/en-US/docs/Web/JavaScript/Reference/Global_Objects/Array/sort#parameters)
};

export default i18nextParserConfig;
