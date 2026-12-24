#!/usr/bin/env node
// Guarda do UX-37: toda ação que o Go grava no histórico (`audit.Log(ctx, tx, "<entidade>", id, "<ação>", …)`) precisa de rótulo
// no mapa da tela que a lista; sem ele a tela mostrava o código técnico (`conciliado`, `pix_api_pago`).
//   lançamento  -> ROTULOS_LANCAMENTO em apps/web/src/lib/auditoria-rotulos.ts
//   pedido      -> ROTULOS_PEDIDO no mesmo arquivo (a tela vendas/Ver.tsx usa rotuloAcaoPedido)
//   cliente     -> ROTULOS_CLIENTE no mesmo arquivo (a ficha cadastros/PessoaFicha.tsx usa rotuloAcaoCliente; inclui `string(papel)` do cadastros)
//   acesso     -> ROTULOS_ACESSO no mesmo arquivo (política, grupos, redes e sessões)
// A aprovação (`aprovacao/aprovacao.go`) grava `"aprovacao_"+acao` na entidade do alvo (`entidadeAlvo`: pagamento -> lançamento, venda -> pedido):
// o guarda lista as `acao` do arquivo (`solicitada`, `aprovada`, `rejeitada`) e cobra `aprovacao_<acao>` no lançamento e no pedido.
// Ação montada por prefixo (`"envio_"+status`) passa quando o mapa tem alguma chave com o prefixo; ação em variável não dá para conferir e é ignorada.
// O arquivo de teto scripts/check-rotulos-auditoria.teto.json (tela -> { max, motivo }) fica vazio; se uma tela precisar de prazo, o teto só desce.
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { tira } from "./lib/varredor.mjs";

const ARQUIVO_ROTULOS = "apps/web/src/lib/auditoria-rotulos.ts";
const TELAS = {
  seguranca: { entidade: 'acaoEmergencia|"acesso_emergencia"|"anomalias_config"|"usuario_acesso"', arquivo: ARQUIVO_ROTULOS, mapa: "ROTULOS_SEGURANCA" },
  acesso: { entidade: '"politica"|"grupo_acesso"|"rede_conhecida"|"sessao"|"delegacao"', arquivo: ARQUIVO_ROTULOS, mapa: "ROTULOS_ACESSO" },
  ia: { entidade: '"ia"', arquivo: ARQUIVO_ROTULOS, mapa: "ROTULOS_IA" },
  lancamento: { entidade: '"lancamento"', arquivo: ARQUIVO_ROTULOS, mapa: "ROTULOS_LANCAMENTO" },
  pedido: { entidade: '"pedido"', arquivo: ARQUIVO_ROTULOS, mapa: "ROTULOS_PEDIDO" },
  cliente: { entidade: '"cliente"|string\\((?:papel|Cliente)\\)', arquivo: ARQUIVO_ROTULOS, mapa: "ROTULOS_CLIENTE" },
  notaServico: { entidade: '"nota_servico"|"nfse_loja"', arquivo: ARQUIVO_ROTULOS, mapa: "ROTULOS_NOTA_SERVICO" },
};
const ARQUIVO_APROVACAO = "api/internal/aprovacao/aprovacao.go";
const TELAS_COM_APROVACAO = ["lancamento", "pedido"];

/** Ações que o Go grava para a entidade: [{ acao, prefixo, linha }]. `prefixo` é verdadeiro em `"envio_"+status`; ação em variável não entra. */
export function acoesDoGo(fonte, entidade) {
  const re = new RegExp(`audit\\.Log\\(\\s*[^,()]+,\\s*[^,()]+,\\s*(?:${entidade})\\s*,\\s*[^,]+,\\s*"([a-z0-9_]+)"(\\s*\\+)?`, "g");
  const achados = [];
  fonte.split("\n").forEach((l, i) => {
    if (l.trimStart().startsWith("//")) return;
    for (const m of l.matchAll(re)) achados.push({ acao: m[1], prefixo: Boolean(m[2]), linha: i + 1 });
  });
  return achados;
}

/**
 * Ações `aprovacao_<acao>` que a aprovação grava no histórico do alvo: [{ acao, linha }]. Lê as `acao` literais de `registrar(…, "solicitada", …)` e de
 * `novo, tipoEv, acao := "rejeitada", …, "rejeitada"`. Chamada `"aprovacao_"+acao` sem nenhuma `acao` achada é erro (o padrão mudou: ajuste o guarda).
 */
export function acoesDeAprovacao(fonte) {
  if (!/audit\.Log\(\s*[^,()]+,\s*[^,()]+,\s*entidadeAlvo\s*,[^\n]*"aprovacao_"\s*\+\s*acao/.test(fonte)) return [];
  const achados = [];
  fonte.split("\n").forEach((l, i) => {
    if (l.trimStart().startsWith("//")) return;
    for (const m of l.matchAll(/\.registrar\([^,]+,[^,]+,[^,]+,[^,]+,\s*"([a-z0-9_]+)"\s*,/g)) achados.push({ acao: `aprovacao_${m[1]}`, prefixo: false, linha: i + 1 });
    for (const m of l.matchAll(/tipoEv,\s*acao\s*:?=\s*"[a-z0-9_]+",\s*[\w.]+,\s*"([a-z0-9_]+)"/g)) achados.push({ acao: `aprovacao_${m[1]}`, prefixo: false, linha: i + 1 });
  });
  if (!achados.length) throw new Error('aprovacao.go: "aprovacao_"+acao sem nenhuma acao literal; ajuste acoesDeAprovacao em scripts/check-rotulos-auditoria.mjs');
  return achados;
}

/** Chaves de um mapa `const NOME ... = { chave: "...", ...OUTRO }` do TS; o espalhamento (`...ROTULOS_ANEXO`) traz as chaves do outro mapa do `fontesDeMapas`. */
export function chavesDoMapa(fonte, nome, fontesDeMapas = {}) {
  const sem = tira(fonte);
  const ini = sem.search(new RegExp(`(?:const|export const)\\s+${nome}\\b[^=\\n]*=\\s*\\{`));
  if (ini < 0) throw new Error(`mapa ${nome} não encontrado`);
  const corpo = sem.slice(sem.indexOf("{", ini)).split(/^\s*\};?/m)[0];
  const chaves = new Set();
  for (const m of corpo.matchAll(/^\s*([a-z0-9_]+)\s*:/gm)) chaves.add(m[1]);
  for (const m of corpo.matchAll(/\.\.\.([A-Za-z0-9_]+)/g)) {
    const outro = fontesDeMapas[m[1]];
    if (outro) for (const c of chavesDoMapa(outro, m[1])) chaves.add(c);
  }
  return chaves;
}

/** Ações do Go sem rótulo no mapa (sem repetir): [{ acao, linha }]. */
export function semRotulo(acoes, chaves) {
  const faltam = new Map();
  for (const a of acoes) {
    const ok = a.prefixo ? [...chaves].some((c) => c.startsWith(a.acao)) : chaves.has(a.acao);
    if (!ok && !faltam.has(a.acao)) faltam.set(a.acao, a);
  }
  return [...faltam.values()];
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const arquivosGo = execFileSync("git", ["ls-files", "--", "api/internal/**/*.go"], { cwd: raiz, encoding: "utf8" })
    .split("\n").filter((f) => f && !f.endsWith("_test.go"));
  const go = arquivosGo.map((f) => ({ f, fonte: readFileSync(join(raiz, f), "utf8") }));
  const anexos = { ROTULOS_ANEXO: readFileSync(join(raiz, ARQUIVO_ROTULOS), "utf8") };
  const teto = lerTeto(join(raiz, "scripts", "check-rotulos-auditoria.teto.json"));
  const uso = {};
  for (const [tela, cfg] of Object.entries(TELAS)) {
    const chaves = chavesDoMapa(readFileSync(join(raiz, cfg.arquivo), "utf8"), cfg.mapa, anexos);
    const acoes = go.flatMap(({ f, fonte }) => [...acoesDoGo(fonte, cfg.entidade), ...(TELAS_COM_APROVACAO.includes(tela) && f === ARQUIVO_APROVACAO ? acoesDeAprovacao(fonte) : [])].map((a) => ({ ...a, f })));
    const faltam = semRotulo(acoes, chaves);
    if (faltam.length) uso[tela] = faltam.map((a) => `${a.f}:${a.linha} ${a.acao}`);
  }
  const resultado = compararComTeto(uso, teto, {
    acima: (tela, l, max) => `${tela}: ${l.length} ação(ões) do Go sem rótulo em ${TELAS[tela].arquivo} (${TELAS[tela].mapa}); o teto é ${max}. Acrescente o rótulo em português.\n  ${l.join("\n  ")}`,
    abaixo: (tela, l, max) => `${tela}: ${l.length} ação(ões) sem rótulo, o teto é ${max}; baixe o teto em scripts/check-rotulos-auditoria.teto.json.`,
    sumiu: (tela) => `${tela}: todas as ações têm rótulo; tire do teto em scripts/check-rotulos-auditoria.teto.json.`,
  });
  if (imprimir(resultado)) process.exit(1);
  console.log("check-rotulos-auditoria: ok (ações de acesso, lançamento, pedido, cliente, NFS-e e segurança com rótulo)");
}
