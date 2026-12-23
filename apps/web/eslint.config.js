// QUAL-08: lint só dos ganchos do React (regras dos ganchos e dependências de efeito). Nada de estilo nem de tipos:
// o tsc cuida dos tipos e o resto das regras de código fica nas guardas `scripts/check-*.mjs`.
// `rules-of-hooks` é erro (gancho fora de ordem é defeito); `exhaustive-deps` é aviso com teto por arquivo em
// scripts/check-hooks.teto.json, e a guarda scripts/check-hooks.mjs (que roda este lint) cuida do teto, da supressão sem
// motivo (`-- motivo` depois da regra) e da supressão que ninguém precisa.
import tsParser from "@typescript-eslint/parser";
import reactHooks from "eslint-plugin-react-hooks";

export default [
  { ignores: ["dist/**", "node_modules/**"] },
  {
    files: ["src/**/*.{ts,tsx}"],
    languageOptions: {
      parser: tsParser,
      parserOptions: { ecmaFeatures: { jsx: true } },
    },
    plugins: { "react-hooks": reactHooks },
    linterOptions: { reportUnusedDisableDirectives: "error" },
    rules: {
      "react-hooks/rules-of-hooks": "error",
      "react-hooks/exhaustive-deps": "warn",
    },
  },
];
