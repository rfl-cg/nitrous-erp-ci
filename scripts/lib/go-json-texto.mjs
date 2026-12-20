#!/usr/bin/env node
// QUAL-31: o ci-local.sh grava `go test -json` num arquivo (para o check-go-puladas.mjs) e passa pelo `tee` para este filtro,
// que devolve ao terminal o mesmo texto do `go test` sem -json: linhas de pacote («ok», «FAIL», cobertura) e, de cada teste que falhou, o que ele imprimiu.
// Teste que passou ou foi pulado não imprime nada (como no `go test` sem -v). Linha que não é JSON (docker build, erro de build) sai como veio.
// Uso: go test -json ... | tee saida.json | node scripts/lib/go-json-texto.mjs
import { createInterface } from "node:readline";
import { fileURLToPath } from "node:url";

/** Filtro de uma linha por vez: devolve o texto a imprimir (ou "") e guarda o que cada teste imprimiu até saber se falhou. */
export function criarFiltro() {
  const buffer = new Map();
  return (linha) => {
    if (!linha.startsWith("{")) return `${linha}\n`;
    let e;
    try { e = JSON.parse(linha); } catch { return `${linha}\n`; }
    // erro de compilação: o go test -json manda como «build-output», sem Test; sai como o `go test` sem -json mostra
    if (e.Action === "build-output") return e.Output ?? "";
    if (e.Action === "output") {
      if (!e.Test) return e.Output === "PASS\n" ? "" : e.Output; // o `go test` sem -v não imprime «PASS»
      if (/^=== (RUN|PAUSE|CONT|NAME)/.test(e.Output)) return "";
      const id = `${e.Package}|${e.Test}`;
      buffer.set(id, (buffer.get(id) ?? "") + e.Output);
      return "";
    }
    if (!e.Test) return "";
    const id = `${e.Package}|${e.Test}`;
    const texto = buffer.get(id) ?? "";
    buffer.delete(id);
    return e.Action === "fail" ? texto : "";
  };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const filtro = criarFiltro();
  createInterface({ input: process.stdin, crlfDelay: Infinity }).on("line", (l) => process.stdout.write(filtro(l)));
}
