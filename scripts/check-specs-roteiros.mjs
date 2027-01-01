#!/usr/bin/env node
// Corredor de guardas de roteiro dos E2E (TEST-60): cada regra mora em scripts/lib/roteiros/<nome>.mjs e este arquivo as carrega todas.
// Regra nova = arquivo novo na pasta (mais o `<nome>.teto.json` ao lado, se precisar de teto); este corredor não muda e o `check-specs-helpers` não é tocado.
// Uma regra exporta { nome, analisar(fonte, caminho) → [{ linha, trecho }], liberacao, donos?, orientacao? }:
//   - `liberacao`: regex da exceção `// roteiro:<nome>:ok motivo` (o motivo é obrigatório), lida na linha do achado e na de cima;
//   - `donos`: arquivos (caminho relativo à raiz) que são o lar do que a regra proíbe e ficam fora da varredura;
//   - `orientacao`: o que usar no lugar, dita na mensagem de erro.
// O teto de cada regra é `<nome>.teto.json`: arquivo -> { max, motivo }. Passou do teto ou apareceu fora da lista = erro; abaixo = aviso (o teto só desce).
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { achatarTeto, chave, compararComTeto, imprimir, lerTeto, partes } from "./lib/teto.mjs";
import { arquivosDe } from "./lib/varredor.mjs";

const AQUI = dirname(fileURLToPath(import.meta.url));
export const PASTA_DAS_REGRAS = join(AQUI, "lib", "roteiros");

/** Carrega toda regra `*.mjs` da pasta (os `*.test.mjs` não entram): [{ nome, analisar, liberacao, donos, orientacao, teto }]. */
export async function carregarRegras(pasta = PASTA_DAS_REGRAS) {
  const regras = [];
  for (const arq of readdirSync(pasta).sort()) {
    if (!/\.mjs$/.test(arq) || /\.test\.mjs$/.test(arq)) continue;
    const m = await import(pathToFileURL(join(pasta, arq)).href);
    if (typeof m.nome !== "string" || typeof m.analisar !== "function") throw new Error(`check-specs-roteiros: ${arq} precisa exportar { nome, analisar }`);
    if (regras.some((r) => r.nome === m.nome)) throw new Error(`check-specs-roteiros: a regra «${m.nome}» aparece duas vezes (${arq})`);
    const arqTeto = join(pasta, `${m.nome}.teto.json`);
    regras.push({
      nome: m.nome,
      analisar: m.analisar,
      liberacao: m.liberacao instanceof RegExp ? m.liberacao : new RegExp(`//\\s*roteiro:${m.nome}:ok[ \\t]+\\S`),
      donos: m.donos ?? [],
      orientacao: m.orientacao ?? "",
      teto: lerTeto(arqTeto),
      arqTeto: existsSync(arqTeto) ? relative(join(AQUI, ".."), arqTeto) : `scripts/lib/roteiros/${m.nome}.teto.json`,
    });
  }
  return regras;
}

/** Achados de uma regra num arquivo, sem os liberados por `// roteiro:<nome>:ok motivo` (na linha ou na de cima). */
export function achadosDaRegra(regra, fonte, caminho) {
  const orig = fonte.split("\n");
  return regra.analisar(fonte, caminho).filter((a) => ![orig[a.linha - 1], orig[a.linha - 2]].some((l) => l && regra.liberacao.test(l)));
}

/** uso: { "regra\tarquivo": [achados] } para as fontes dadas ([{ caminho, fonte }], caminho relativo à raiz). */
export function usoDasFontes(regras, fontes) {
  const uso = {};
  for (const r of regras) {
    for (const { caminho, fonte } of fontes) {
      if (r.donos.includes(caminho)) continue;
      const achados = achadosDaRegra(r, fonte, caminho);
      if (achados.length) uso[chave(r.nome, caminho)] = achados;
    }
  }
  return uso;
}

/** Compara o uso com os tetos de cada regra: { erros, avisos }. */
export function conferir(regras, uso) {
  const teto = achatarTeto(Object.fromEntries(regras.map((r) => [r.nome, r.teto])));
  const porNome = Object.fromEntries(regras.map((r) => [r.nome, r]));
  const lista = (l) => l.map((a) => `linha ${a.linha}: ${a.trecho}`).join(" | ");
  const dono = (k) => porNome[partes(k)[0]];
  return compararComTeto(uso, teto, {
    novo: (k, l) => `[${partes(k)[0]}] ${partes(k)[1]}: ${lista(l)}. ${dono(k).orientacao} Exceção: // roteiro:${partes(k)[0]}:ok motivo.`,
    acima: (k, l, max) => `[${partes(k)[0]}] ${partes(k)[1]}: ${l.length} ocorrência(s), o teto é ${max}. ${dono(k).orientacao}`,
    abaixo: (k, l, max) => `[${partes(k)[0]}] ${partes(k)[1]}: ${l.length} ocorrência(s), o teto é ${max}; baixe o teto em ${dono(k).arqTeto}.`,
    sumiu: (k) => `[${partes(k)[0]}] ${partes(k)[1]}: sem ocorrência; tire do teto em ${dono(k).arqTeto}.`,
  });
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(AQUI, "..");
  const regras = await carregarRegras();
  const fontes = [...arquivosDe(join(raiz, "e2e", "tests"))].map((arq) => ({ caminho: relative(raiz, arq), fonte: readFileSync(arq, "utf8") }));
  const uso = usoDasFontes(regras, fontes);
  if (imprimir(conferir(regras, uso), { cabecalho: "ERRO: roteiro de E2E escrito à mão onde há helper (TEST-60):" })) process.exit(1);
  console.log(`check-specs-roteiros: ok (${regras.length} regra(s): ${regras.map((r) => r.nome).join(", ")}; ${Object.values(uso).reduce((a, b) => a + b.length, 0)} ocorrência(s), todas no teto)`);
}
