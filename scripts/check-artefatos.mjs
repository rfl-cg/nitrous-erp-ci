#!/usr/bin/env node
// Guarda do REPO-01: artefato de teste ou de build não entra no repositório. Reprova arquivo VERSIONADO (git ls-files) que case
// `test-results*/`, `playwright-report*/`, `dist/`, `*.tsbuildinfo`, `*.log`, `trace.zip` ou imagem de mais de 1 MB fora de
// `design/` e `apps/web/public`. Exceção legítima: arquivo -> motivo em scripts/check-artefatos.teto.json (começa vazio).
// ARTEFATOS_RAIZ troca a raiz (usado no teste da guarda).
import { execFileSync } from "node:child_process";
import { readFileSync, statSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const LIMITE_IMAGEM = 1024 * 1024;
const IMAGEM = /\.(png|jpe?g|webp|gif|bmp|tiff?)$/i;
const LIVRES = ["design/", "apps/web/public/"];

/** Motivo pelo qual o caminho (relativo, com `/`) é artefato, ou null. `tamanho` só é chamado para imagem. */
export function motivo(caminho, tamanho) {
  const partes = caminho.split("/");
  const dirs = partes.slice(0, -1);
  const nome = partes[partes.length - 1];
  if (dirs.some((d) => /^test-results/.test(d))) return "resultado de teste (test-results*/)";
  if (dirs.some((d) => /^playwright-report/.test(d))) return "relatório do Playwright (playwright-report*/)";
  if (dirs.includes("dist")) return "saída de build (dist/)";
  if (nome.endsWith(".tsbuildinfo")) return "cache do TypeScript (*.tsbuildinfo)";
  if (nome.endsWith(".log")) return "log (*.log)";
  if (nome === "trace.zip") return "trace do Playwright (trace.zip)";
  if (IMAGEM.test(nome) && !LIVRES.some((l) => caminho.startsWith(l)) && tamanho(caminho) > LIMITE_IMAGEM) return "imagem de mais de 1 MB fora de design/ e apps/web/public";
  return null;
}

/** Erros: lista de "arquivo: motivo", sem os que estão em `excecoes`. */
export function analisar(arquivos, tamanho, excecoes = {}) {
  return arquivos.flatMap((a) => {
    if (a in excecoes) return [];
    const m = motivo(a, tamanho);
    return m ? [`${a}: ${m}`] : [];
  });
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = process.env.ARTEFATOS_RAIZ || join(dirname(fileURLToPath(import.meta.url)), "..");
  const excecoes = JSON.parse(readFileSync(join(dirname(fileURLToPath(import.meta.url)), "check-artefatos.teto.json"), "utf8"));
  const arquivos = execFileSync("git", ["-C", raiz, "ls-files", "-z"], { encoding: "utf8", maxBuffer: 1 << 28 }).split("\0").filter(Boolean);
  const erros = analisar(arquivos, (c) => { try { return statSync(join(raiz, c)).size; } catch { return 0; } }, excecoes);
  if (erros.length) {
    console.error(`check-artefatos: ${erros.length} arquivo(s) de artefato versionado(s) (git rm --cached e ignore, ou exceção com motivo em scripts/check-artefatos.teto.json):`);
    console.error(erros.slice(0, 30).join("\n") + (erros.length > 30 ? `\n… e mais ${erros.length - 30}` : ""));
    process.exit(1);
  }
  console.log("check-artefatos: ok (nenhum artefato de teste ou de build versionado)");
}
