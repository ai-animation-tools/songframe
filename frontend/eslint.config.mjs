// Проверка кода фронтенда: ошибки TypeScript-кода, правила хуков React и запрет русских подписей вне словарей
// текстов. Форматирование делает Prettier, поэтому стилевые правила ESLint выключены.
import js from '@eslint/js';
import prettier from 'eslint-config-prettier';
import reactHooks from 'eslint-plugin-react-hooks';
import globals from 'globals';
import tseslint from 'typescript-eslint';

export default tseslint.config(
  // Сгенерированные bindings Wails и результаты сборок не проверяются: их не правят руками.
  { ignores: ['bindings/', 'dist/', 'storybook-static/', 'playwright-report/', 'test-results/', 'node_modules/', '.yarn/'] },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    files: ['**/*.{ts,tsx}'],
    languageOptions: { ecmaVersion: 2022, sourceType: 'module', globals: globals.browser },
    rules: {
      '@typescript-eslint/no-unused-vars': ['error', { argsIgnorePattern: '^_', varsIgnorePattern: '^_' }],
      // typeof import(...) оставлен для ленивой загрузки bindings: модуль грузится при первом вызове, а не при старте.
      '@typescript-eslint/consistent-type-imports': ['error', { fixStyle: 'inline-type-imports', disallowTypeAnnotations: false }]
    }
  },
  {
    files: ['src/renderer/**/*.{ts,tsx}', '.storybook/**/*.{ts,tsx}'],
    plugins: { 'react-hooks': reactHooks },
    // Только классические правила хуков: проверки React Compiler к этому коду не применяются.
    rules: { 'react-hooks/rules-of-hooks': 'error', 'react-hooks/exhaustive-deps': 'error' }
  },
  {
    // Конфигурации сборки, служебные скрипты и браузерный набор Playwright выполняются в Node.
    files: ['*.ts', '.storybook/main.ts', 'scripts/**/*.{js,mjs,cjs}', 'tests/**/*.ts'],
    languageOptions: { globals: { ...globals.node, ...globals.browser } }
  },
  {
    // Исключения и формат словарей — в docs/ui/texts.md.
    files: ['src/**/*.{ts,tsx}'],
    ignores: [
      '**/*.test.{ts,tsx}',
      // Истории — демонстрационные данные: их русские названия и тексты не входят в рабочий интерфейс.
      '**/*.stories.{ts,tsx}',
      '**/testing/**',
      'src/shared/texts/**',
      // Статьи справки — сами себе словарь.
      'src/renderer/pages/HelpPage/glossary.ts',
      // Служебный режим нативной проверки (--native-check): страницы и их адаптер видит разработчик, а не пользователь.
      'src/platform/native-check.ts',
      'src/renderer/pages/NativeCheckPage/**',
      'src/renderer/pages/NativePreviewPage/**'
    ],
    rules: {
      'no-restricted-syntax': [
        'error',
        ...['JSXText[value=/[А-Яа-яЁё]/]', 'Literal[value=/[А-Яа-яЁё]/]', 'TemplateElement[value.cooked=/[А-Яа-яЁё]/]'].map((selector) => ({
          selector,
          message: 'Перенесите текст интерфейса в src/shared/texts/. Исключение данных, промпта или журнала поясните точечно.'
        }))
      ]
    }
  },
  prettier
);
