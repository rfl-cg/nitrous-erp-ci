#!/usr/bin/env node
// Auxiliar do scripts/e2e-fatias.sh (E2E da CI local por perfil, com retomada). Três comandos:
//   perfis <playwright.config.ts>                       imprime os nomes dos `projects` (um por linha), na ordem do config
//   finalizar <dir> <saida.json> --perfis=a,b [--retomados=a]
//        junta os relatórios JSON <dir>/<perfil>.json em <saida.json> (o formato que scripts/check-e2e-puladas.mjs lê),
//        imprime o resumo por perfil (passou/falhou/instável/pulado) e a lista dos testes que falharam; sai com 1 se
//        algum perfil não tiver o marcador <dir>/<perfil>.ok (perfil que falhou, foi interrompido ou não rodou).
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

/** Nomes dos projetos do playwright.config.ts (só o bloco `projects: [...]`, na ordem). */
export function perfisDoConfig(texto) {
  const i = texto.indexOf("projects:");
  if (i < 0) return [];
  return [...texto.slice(i).matchAll(/\{\s*name:\s*"([^"]+)"/g)].map((m) => m[1]);
}

/** Junta relatórios JSON do Playwright: suites e erros somados, `stats` somados (início = o menor). */
export function mesclar(relatorios) {
  const saida = { config: relatorios[0]?.config ?? {}, suites: [], errors: [], stats: { startTime: "", duration: 0, expected: 0, skipped: 0, unexpected: 0, flaky: 0 } };
  for (const r of relatorios) {
    saida.suites.push(...(r.suites ?? []));
    saida.errors.push(...(r.errors ?? []));
    const s = r.stats ?? {};
    for (const k of ["duration", "expected", "skipped", "unexpected", "flaky"]) saida.stats[k] += s[k] ?? 0;
    if (s.startTime && (!saida.stats.startTime || s.startTime < saida.stats.startTime)) saida.stats.startTime = s.startTime;
  }
  return saida;
}

/** Testes cujo desfecho não foi o esperado (status `unexpected`): ["arquivo › título [projeto]"]. */
export function falhas(relatorio) {
  const lista = [];
  const visita = (suite) => {
    for (const spec of suite.specs ?? []) {
      for (const t of spec.tests ?? []) {
        if (t.status === "unexpected") lista.push(`${String(spec.file ?? suite.file ?? "").replace(/^(e2e\/)?tests\//, "")} › ${spec.title}${t.projectName ? ` [${t.projectName}]` : ""}`);
      }
    }
    (suite.suites ?? []).forEach(visita);
  };
  (relatorio.suites ?? []).forEach(visita);
  return lista;
}

/** Resumo por perfil. `lidos`: perfil -> { ok, relatorio|null }. Devolve { linhas, falhados, algumFalhou }. */
export function resumir(perfis, lidos, retomados = []) {
  const linhas = [];
  const falhados = [];
  let algumFalhou = false;
  for (const p of perfis) {
    const { ok, relatorio } = lidos[p] ?? { ok: false, relatorio: null };
    const s = relatorio?.stats;
    const origem = retomados.includes(p) ? "retomado" : "nesta rodada";
    // .ok com relatório que registra falha ou erro (estado adulterado, relatório de outra rodada) não vale como verde.
    const incoerente = ok && relatorio && ((s?.unexpected ?? 0) > 0 || (relatorio.errors ?? []).length > 0);
    let situacao = ok && !incoerente ? "VERDE" : relatorio ? "FALHOU" : "SEM RESULTADO (interrompido ou não rodou)";
    if (!ok || incoerente) algumFalhou = true;
    const n = s ? `passou ${s.expected} · falhou ${s.unexpected} · instável ${s.flaky} · pulado ${s.skipped}` : "sem relatório";
    linhas.push(`  ${p.padEnd(16)} ${situacao.padEnd(8)} ${n}  (${origem})`);
    if (relatorio) for (const f of falhas(relatorio)) falhados.push(`  [${p}] ${f}`);
  }
  return { linhas, falhados, algumFalhou };
}

function lerJson(caminho) {
  try { return JSON.parse(readFileSync(caminho, "utf8")); } catch { return null; }
}

function opcao(args, nome) {
  const a = args.find((x) => x.startsWith(`--${nome}=`));
  return a ? a.slice(nome.length + 3).split(",").filter(Boolean) : [];
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const [cmd, ...args] = process.argv.slice(2);
  if (cmd === "perfis") {
    const perfis = perfisDoConfig(readFileSync(args[0], "utf8"));
    if (!perfis.length) { console.error(`ERRO: nenhum projeto achado em ${args[0]}`); process.exit(1); }
    console.log(perfis.join("\n"));
  } else if (cmd === "finalizar") {
    const [dir, saida] = args;
    const perfis = opcao(args, "perfis");
    const lidos = {};
    for (const p of perfis) lidos[p] = { ok: existsSync(join(dir, `${p}.ok`)), relatorio: lerJson(join(dir, `${p}.json`)) };
    const existentes = perfis.map((p) => lidos[p].relatorio).filter(Boolean);
    if (existentes.length) writeFileSync(saida, JSON.stringify(mesclar(existentes)));
    if (!perfis.length) { console.error("ERRO: nenhum perfil informado (--perfis=)."); process.exit(1); }
    const { linhas, falhados, algumFalhou } = resumir(perfis, lidos, opcao(args, "retomados"));
    // Tudo verde, mas nenhum teste rodou (spec digitado errado com --pass-with-no-tests): não é verde.
    const total = existentes.reduce((n, r) => n + ["expected", "unexpected", "flaky", "skipped"].reduce((m, k) => m + (r.stats?.[k] ?? 0), 0), 0);
    const semTestes = !algumFalhou && total === 0;
    console.log("Resumo do E2E por perfil:");
    console.log(linhas.join("\n"));
    if (falhados.length) console.log(`Testes que falharam (${falhados.length}):\n${falhados.join("\n")}`);
    if (semTestes) { console.log("E2E REPROVADO: nenhum teste rodou em nenhum perfil (confira os argumentos de CI_LOCAL_E2E_ARGS)."); process.exit(1); }
    if (algumFalhou) { console.log("E2E REPROVADO: rode de novo com CI_LOCAL_RETOMAR=1 (mesmo rótulo e commit) para repetir só os perfis que não ficaram verdes."); process.exit(1); }
    console.log("E2E: todos os perfis verdes.");
  } else {
    console.error("uso: e2e-fatias.mjs perfis <config> | finalizar <dir> <saida.json> --perfis=a,b [--retomados=a]");
    process.exit(2);
  }
}
