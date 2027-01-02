import { randomUUID } from "node:crypto";
import { defineConfig } from "@playwright/test";
import "./rede-retry"; // I-19: recarrega a página quando o Chromium aborta recurso com ERR_NETWORK_CHANGED
import { TEMPO } from "./tests/helpers/tempos";

// Specs `mobile-*.spec.ts`, `painel.spec.ts`, `fiscal-homologacao.spec.ts`, `acesso-grupos-matriz.spec.ts`, `acesso-confirmacao.spec.ts`, `acesso-campos.spec.ts`, `acesso-simulador.spec.ts` e `acesso-sessoes.spec.ts` rodam também nos perfis de toque (celular, celular-pequeno e tablets); os demais, só no desktop.
// Como rodar só o toque: `npx playwright test --project=celular --project=celular-pequeno --project=tablet-retrato --project=tablet-paisagem --project=tablet-1024`
// (ou `--project=celular` para um perfil). Veja e2e/README.md.
// Só o nome do arquivo conta: um caminho com "mobile-" (ex.: worktree trem-mobile-final) não pode puxar todos os specs.
const toque = /(^|[\\/])(mobile-[^\\/]*|painel|fiscal-homologacao|acesso-grupos-matriz|acesso-confirmacao|acesso-campos|acesso-sessoes|acesso-aprovacao-link|acesso-limite-aprovacao|acesso-ia-perfil|grupos-ia-cf12|acesso-simulador)\.spec\.ts$/;

// Pré-requisito: API e Postgres no ar (docker compose -f deploy/compose.dev.yml up -d).
// O servidor web é iniciado aqui (ou reaproveitado se já estiver rodando).
// pasta temporária comum da rodada (tests/helpers/console.ts): os processos de teste herdam o identificador do principal
process.env.E2E_EXECUCAO ??= randomUUID();

export default defineConfig({
  globalTeardown: "./tests/helpers/console.ts",
  testDir: "./tests",
  timeout: TEMPO.outro(60_000), // TEST-88: o limite padrão de cada teste, também multiplicado por E2E_TEMPO_FATOR (padrão 1: 60 s)
  expect: { timeout: 10_000 },
  fullyParallel: false,
  workers: 1,
  // TEST-25: o relatório JSON alimenta scripts/check-e2e-puladas.mjs (teste pulado por falta de variável da pilha reprova a CI local).
  reporter: [["list"], ["html", { open: "never" }], ["json", { outputFile: "test-results/relatorio.json" }]],
  use: {
    baseURL: process.env.E2E_WEB_URL ?? "http://localhost:5173",
    // no Windows usa o Edge; na CI (Linux) usa o Chromium do Playwright
    channel: process.env.CI ? undefined : "msedge",
    locale: "pt-BR",
    timezoneId: "America/Sao_Paulo",
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
  },
  projects: [
    { name: "desktop" },
    { name: "celular", testMatch: toque, use: { viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, hasTouch: true, isMobile: true } },
    { name: "tablet-retrato", testMatch: toque, use: { viewport: { width: 820, height: 1180 }, deviceScaleFactor: 2, hasTouch: true, isMobile: true } },
    { name: "tablet-paisagem", testMatch: toque, use: { viewport: { width: 1180, height: 820 }, deviceScaleFactor: 2, hasTouch: true, isMobile: true } },
    { name: "celular-pequeno", testMatch: toque, use: { viewport: { width: 360, height: 740 }, deviceScaleFactor: 3, hasTouch: true, isMobile: true } },
    { name: "tablet-1024", testMatch: toque, use: { viewport: { width: 1024, height: 768 }, deviceScaleFactor: 2, hasTouch: true, isMobile: false } },
  ],
  // Com E2E_WEB_URL definida, usa a pilha já no ar e não sobe o servidor web.
  webServer: process.env.E2E_WEB_URL
    ? undefined
    : {
        command: "pnpm --filter @nitrous/web dev",
        url: "http://localhost:5173",
        reuseExistingServer: true,
        timeout: 60_000,
        cwd: "..",
      },
});
