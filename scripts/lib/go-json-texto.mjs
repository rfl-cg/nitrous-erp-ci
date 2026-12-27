#!/usr/bin/env node
// QUAL-31: o ci-local.sh grava `go test -json` num arquivo (para o check-go-puladas.mjs) e passa pelo `tee` para este filtro,
// que devolve ao terminal o mesmo texto do `go test` sem -json: linhas de pacote («ok», «FAIL», cobertura) e, de cada teste que falhou, o que ele imprimiu.
// Teste que passou ou foi pulado não imprime nada (como no `go test` sem -v). Linha que não é JSON (docker build, erro de build) sai como veio.
// Teste que não chegou a terminar (timeout, panic, os.Exit, processo morto) não tem evento próprio de «fail»: o que ele imprimiu sai quando o PACOTE falha
// e, se nem isso vier, no fim da entrada (`fim()`), porque o `limpar` do ci-local.sh apaga o arquivo -json e esta seria a única cópia do erro.
// Uso: go test -json ... | tee saida.json | node scripts/lib/go-json-texto.mjs
import { createInterface } from "node:readline";
import { fileURLToPath } from "node:url";

/** Filtro de uma linha por vez: devolve o texto a imprimir (ou "") e guarda o que cada teste imprimiu até saber se falhou.
 * `filtro.fim()` devolve o que sobrou guardado (testes que nunca terminaram), para chamar quando a entrada acabar. */
export function criarFiltro() {
  const buffer = new Map();
  /** Devolve e apaga o que está guardado; com `pacote`, só o dos testes desse pacote. */
  const esvaziar = (pacote) => {
    let texto = "";
    for (const [id, t] of buffer) {
      if (pacote !== undefined && !id.startsWith(`${pacote}|`)) continue;
      texto += t;
      buffer.delete(id);
    }
    return texto;
  };
  const filtro = (linha) => {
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
    if (!e.Test) return e.Action === "fail" ? esvaziar(e.Package) : ""; // pacote falhou: testes que não terminaram (panic, timeout) mostram o que imprimiram
    const id = `${e.Package}|${e.Test}`;
    const texto = buffer.get(id) ?? "";
    buffer.delete(id);
    return e.Action === "fail" ? texto : "";
  };
  filtro.fim = () => esvaziar();
  return filtro;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const filtro = criarFiltro();
  createInterface({ input: process.stdin, crlfDelay: Infinity })
    .on("line", (l) => process.stdout.write(filtro(l)))
    .on("close", () => process.stdout.write(filtro.fim()));
}
