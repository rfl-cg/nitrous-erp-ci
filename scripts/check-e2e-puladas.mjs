#!/usr/bin/env node
// Guarda TEST-25: teste E2E pulado conta como verde. Se a pilha da CI local deixar de subir o falso do Mercado Livre,
// a Nuvemshop, a Shopee, a Shopify, a Tray, o build de produção (E2E_PWA_URL) ou o segredo do marketing, dezenas de testes
// somem sem ninguém ver. Lê o relatório JSON do Playwright (e2e/test-results/relatorio.json, escrito pelo reporter `json`
// do playwright.config.ts) e separa os testes `skipped` por motivo:
//   - pilha:    «sem E2E_…», «a pilha precisa…», «defina E2E_…» → variável que o ci-local.sh SEMPRE configura. REPROVA.
//   - opcional: E2E_PERF / E2E_PRINTS (só com pedido explícito). Passa até o teto de scripts/check-e2e-puladas.teto.json
//               (arquivo -> { max, motivo }); o teto só desce, e acima dele reprova.
//   - perfil:   o resto (desktop × toque, `isMobile`…). É esperado e só entra no resumo.
// Uso: node scripts/check-e2e-puladas.mjs [relatorio.json]
import { existsSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";

const PILHA = /\bsem E2E_[A-Z_]+|a pilha precisa|\bdefina E2E_[A-Z_]+|precisa do build de produção/i;
const OPCIONAL = /\bE2E_(PERF|PRINTS)\b/;

/** "pilha" | "opcional" | "perfil" a partir do motivo do `test.skip(cond, motivo)`. */
export function classificar(motivo) {
  if (PILHA.test(motivo)) return "pilha";
  if (OPCIONAL.test(motivo)) return "opcional";
  return "perfil";
}

/** Percorre o relatório JSON do Playwright e devolve os testes pulados: [{ arquivo, projeto, titulo, motivo, tipo }]. */
export function coletar(relatorio) {
  const puladas = [];
  const visita = (suite) => {
    for (const spec of suite.specs ?? []) {
      for (const t of spec.tests ?? []) {
        const pulado = t.status === "skipped" || (t.results?.length > 0 && t.results.every((r) => r.status === "skipped"));
        if (!pulado) continue;
        const nota = (t.annotations ?? []).find((a) => a.type === "skip" && a.description);
        const motivo = nota?.description ?? "(sem motivo)";
        const file = String(spec.file ?? suite.file ?? "").replace(/^e2e\/tests\//, "").replace(/^tests\//, "");
        puladas.push({ arquivo: `e2e/tests/${file}`, projeto: t.projectName ?? "", titulo: spec.title, motivo, tipo: classificar(motivo) });
      }
    }
    (suite.suites ?? []).forEach(visita);
  };
  (relatorio.suites ?? []).forEach(visita);
  return puladas;
}

/** Aplica as regras: { erros, avisos, resumo }. `teto` é o conteúdo de check-e2e-puladas.teto.json. */
export function avaliar(puladas, teto) {
  const erros = [];
  const pilha = {};
  const opcionais = {};
  const resumo = { pilha: 0, opcional: 0, perfil: 0 };
  for (const p of puladas) {
    resumo[p.tipo]++;
    if (p.tipo === "pilha") (pilha[p.arquivo] ??= []).push(p);
    if (p.tipo === "opcional") (opcionais[p.arquivo] ??= []).push(p);
  }
  const arquivos = Object.keys(pilha);
  if (arquivos.length) {
    const motivos = [...new Set(Object.values(pilha).flat().map((p) => p.motivo))];
    erros.push(
      `${resumo.pilha} teste(s) em ${arquivos.length} spec(s) foram pulados por falta de variável da pilha, que a scripts/ci-local.sh sempre configura. ` +
        `Suba a pilha pela ci-local.sh (ou configure a variável) e rode de novo.\n  motivos: ${motivos.join(" | ")}\n  specs:\n    ${arquivos.map((a) => `${a} (${pilha[a].length})`).join("\n    ")}`,
    );
  }
  const r = compararComTeto(opcionais, teto, {
    novo: (arq, l) => `${arq}: ${l.length} teste(s) pulado(s) por variável opcional (E2E_PERF/E2E_PRINTS) fora do teto. Acrescente em scripts/check-e2e-puladas.teto.json, com motivo.`,
    acima: (arq, l, max) => `${arq}: ${l.length} pulado(s) por variável opcional, o teto é ${max}. Acrescente ao teto em scripts/check-e2e-puladas.teto.json, com motivo.`,
    abaixo: (arq, l, max) => `${arq}: ${l.length} pulado(s), o teto é ${max}; baixe o teto em scripts/check-e2e-puladas.teto.json (ou rodou só alguns perfis).`,
    sumiu: (arq) => `${arq}: nenhum pulado por variável opcional; tire do teto em scripts/check-e2e-puladas.teto.json (ou rodou só alguns perfis).`,
  });
  return { erros: [...erros, ...r.erros], avisos: r.avisos, resumo };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const caminho = process.argv[2] ?? join(raiz, "e2e", "test-results", "relatorio.json");
  if (!existsSync(caminho)) {
    console.error(`ERRO: relatório do Playwright não encontrado em ${caminho} (o reporter json do e2e/playwright.config.ts o escreve ao fim do E2E).`);
    process.exit(1);
  }
  const puladas = coletar(JSON.parse(readFileSync(caminho, "utf8")));
  const { erros, avisos, resumo } = avaliar(puladas, lerTeto(join(raiz, "scripts", "check-e2e-puladas.teto.json")));
  if (imprimir({ erros, avisos })) process.exit(1);
  console.log(`check-e2e-puladas: ok (${puladas.length} pulado(s): ${resumo.perfil} por perfil, ${resumo.opcional} por variável opcional, ${resumo.pilha} por pilha)`);
}
