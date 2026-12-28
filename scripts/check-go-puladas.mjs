#!/usr/bin/env node
// Guarda QUAL-31: teste Go pulado conta como verde. O `go test` imprime «ok» com o teste pulado; se o ci-local.sh perder
// NITROUS_TEST_DATABASE_URL (ou a imagem de teste perder o xmllint), os testes de banco e de XML somem da suíte e nada reprova.
// Equivalente Go do scripts/check-e2e-puladas.mjs (TEST-25). Lê a saída `go test -json` (ou `go tool test2json`) que o
// `scripts/go-test-guarda.sh` grava num arquivo e separa os testes com "Action":"skip" pelo motivo (a linha `arquivo.go:N: motivo`
// que o t.Skip imprime):
//   - ambiente: «banco de teste ausente», «NITROUS_TEST_DATABASE_URL não definida», «xmllint ausente» → a CI SEMPRE tem. REPROVA.
//   - curto:    testing.Short() sem motivo ou «volume». A CI não roda `-short`; fica só no resumo.
//   - o resto:  tem de estar em scripts/check-go-puladas.teto.json (teste -> { max, motivo, condicional? }). Teste novo pulado,
//               ou acima do teto, reprova; entrada do teto que não pulou reprova «baixe o teto» (o teto só desce), a menos que
//               a entrada seja `condicional` (pula conforme o dado ou o relógio, como a vigência de 26/10/2026; sem pulo não avisa)
//               ou, no modo `--parcial` (fatia de `go-partes.yml`), o teste (nem seu pai, em subtestes) tenha rodado nesta fatia.
// Uso: node scripts/check-go-puladas.mjs [--parcial] [--teto teto.json] [saida-go-test.json ...]
import { existsSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";

const AMBIENTE = /banco(?: de teste)? ausente|n[aã]o definida|NITROUS_TEST_DATABASE|xmllint ausente|sem banco/i;
// Motivo vazio conta como -short: o `go test -json` não diferencia `t.Skip()` puro de `if testing.Short() { t.Skip() }`.
// Risco aceito: um `t.Skip()` sem motivo num teste de banco passaria calado; hoje o único é planilha_test.go:122 (dentro de testing.Short()).
const CURTO = /^(?:volume)?$/i;
const PREFIXO_PACOTE = /^nitrous\/api\/internal\//;

/** "ambiente" | "curto" | "teto" a partir do motivo do `t.Skip(motivo)`. */
export function classificar(motivo) {
  if (AMBIENTE.test(motivo)) return "ambiente";
  if (CURTO.test(motivo.trim())) return "curto";
  return "teto";
}

/** Lê a saída `go test -json` (uma linha JSON por evento; linha que não é JSON é ignorada) e devolve os eventos. */
export function lerEventos(texto) {
  const eventos = [];
  for (const linha of texto.split("\n")) {
    if (!linha.startsWith("{")) continue;
    try { eventos.push(JSON.parse(linha)); } catch { /* linha de build ou de docker misturada na saída */ }
  }
  return eventos;
}

/**
 * Testes pulados e executados a partir dos eventos `go test -json`:
 * `{ puladas: [{ chave, pacote, teste, motivo, tipo }], testes, executados: Set<string>, pacotes: Set<string> }`.
 * `chave` é «pacote/curto.Teste» (o pacote sem `nitrous/api/internal/`, mantendo subtestes como `TestPai/sub`).
 */
export function coletar(eventos) {
  const saida = new Map(); // pacote|teste -> última linha `arquivo.go:N: texto` impressa pelo teste
  const puladas = [];
  const executados = new Set();
  const pacotes = new Set();
  let testes = 0;
  for (const e of eventos) {
    const pacote = e.Package ? String(e.Package).replace(PREFIXO_PACOTE, "") : "";
    if (pacote) pacotes.add(pacote);
    if (!e.Test) continue;
    const id = `${e.Package}|${e.Test}`;
    const chave = `${pacote}.${e.Test}`;
    if (e.Action === "run") {
      testes++;
      executados.add(chave);
    }
    if (e.Action === "output") {
      const m = /^\s+\S+\.go:\d+: ?(.*)$/.exec(e.Output.replace(/\n$/, ""));
      if (m) saida.set(id, m[1]);
    } else if (e.Action === "skip") {
      const motivo = saida.get(id) ?? "";
      puladas.push({ chave, pacote, teste: e.Test, motivo, tipo: classificar(motivo) });
    }
  }
  return { puladas, testes, executados, pacotes };
}

/**
 * Diz se a entrada `chave` do teto pertence à fatia executada (rodou o próprio teste/subteste ou algum ancestral dele).
 * Subtestes usam `/` depois do primeiro `.` (`canais/amazon.TestPai/sub` → testa `...TestPai/sub` e `...TestPai`).
 */
export function rodouNaFatia(chave, executados) {
  if (!executados) return true;
  if (executados.has(chave)) return true;
  const ponto = chave.indexOf(".");
  if (ponto < 0) return false;
  const pref = chave.slice(0, ponto + 1);
  const partes = chave.slice(ponto + 1).split("/");
  for (let i = partes.length - 1; i >= 1; i--) {
    if (executados.has(pref + partes.slice(0, i).join("/"))) return true;
  }
  return false;
}

/**
 * Aplica as regras: `{ erros, avisos, resumo }`. `teto` é o conteúdo de check-go-puladas.teto.json.
 * Com `{ parcial: true, executados }`, uma entrada do teto que não pulou só reprova se o teste (ou seu pai) rodou nesta fatia.
 */
export function avaliar(puladas, teto, { parcial = false, executados = null } = {}) {
  const erros = [];
  const resumo = { ambiente: 0, curto: 0, teto: 0 };
  const ambiente = [];
  const uso = {};
  for (const p of puladas) {
    resumo[p.tipo]++;
    if (p.tipo === "ambiente") ambiente.push(p);
    if (p.tipo === "teto") (uso[p.chave] ??= []).push(p);
  }
  if (ambiente.length) {
    const motivos = [...new Set(ambiente.map((p) => p.motivo))];
    erros.push(
      `${ambiente.length} teste(s) Go foram pulados por falta do banco de teste ou do xmllint, que a scripts/ci-local.sh (e a imagem de teste) sempre tem. ` +
        `Confira NITROUS_TEST_DATABASE_URL e NITROUS_TEST_DATABASE_ADMIN_URL (scripts/test-api.sh) e rode de novo.\n  motivos: ${motivos.join(" | ")}\n  testes:\n    ${ambiente.map((p) => p.chave).join("\n    ")}`,
    );
  }
  const baixar = new Set(); // avisos que viram erro: o teto só desce
  const calar = new Set(); // entrada `condicional` ou fora da fatia parcial: normal, não avisa
  const marca = (k, texto, foraDaFatia = false) => { (teto[k]?.condicional || foraDaFatia ? calar : baixar).add(texto); return texto; };
  const r = compararComTeto(uso, teto, {
    novo: (k, l) => `${k}: teste pulado (${l[0].motivo || "sem motivo"}) fora do teto. Faça o teste rodar na CI ou acrescente em scripts/check-go-puladas.teto.json, com motivo.`,
    acima: (k, l, max) => `${k}: ${l.length} pulado(s), o teto é ${max}. Faça o teste rodar na CI ou acrescente ao teto em scripts/check-go-puladas.teto.json, com motivo.`,
    abaixo: (k, l, max) => marca(k, `${k}: ${l.length} pulado(s), o teto é ${max}; baixe o teto em scripts/check-go-puladas.teto.json.`),
    sumiu: (k) =>
      marca(
        k,
        `${k}: não pulou; baixe o teto: tire a entrada de scripts/check-go-puladas.teto.json (ou marque \`condicional\` se o pulo depende do dado ou do relógio).`,
        parcial && executados !== null && !rodouNaFatia(k, executados),
      ),
  });
  return {
    erros: [...erros, ...r.erros, ...r.avisos.filter((a) => baixar.has(a))],
    avisos: r.avisos.filter((a) => !baixar.has(a) && !calar.has(a)),
    resumo,
  };
}

/** Interpreta os argumentos da linha de comando: `{ parcial, caminhoTeto, caminhos }`. */
export function lerArgs(argv, raiz) {
  let parcial = false;
  let caminhoTeto = join(raiz, "scripts", "check-go-puladas.teto.json");
  const caminhos = [];
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === "--parcial") parcial = true;
    else if (a === "--teto" && i + 1 < argv.length) caminhoTeto = argv[++i];
    else caminhos.push(a);
  }
  if (!caminhos.length) caminhos.push(join(raiz, "api", "go-test.json"));
  return { parcial, caminhoTeto, caminhos };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const { parcial, caminhoTeto, caminhos } = lerArgs(process.argv.slice(2), raiz);
  const eventos = [];
  for (const caminho of caminhos) {
    if (!existsSync(caminho)) {
      console.error(`ERRO: saída do go test -json não encontrada em ${caminho} (o scripts/go-test-guarda.sh ou ci-local.sh a grava ao rodar a suíte Go).`);
      process.exit(1);
    }
    // um a um: com push(...lista), uma fatia de mais de cem mil eventos estoura a pilha (lote 49)
    for (const e of lerEventos(readFileSync(caminho, "utf8"))) eventos.push(e);
  }
  const { puladas, testes, executados } = coletar(eventos);
  if (testes === 0) {
    console.error(`ERRO: nenhum teste em ${caminhos.join(", ")}: o arquivo não é a saída de \`go test -json\`, ou a suíte nem começou.`);
    process.exit(1);
  }
  const { erros, avisos, resumo } = avaliar(puladas, lerTeto(caminhoTeto), { parcial, executados });
  if (imprimir({ erros, avisos })) process.exit(1);
  console.log(`check-go-puladas: ok (${testes} teste(s), ${puladas.length} pulado(s): ${resumo.teto} no teto, ${resumo.curto} por -short, ${resumo.ambiente} por ambiente${parcial ? ", parcial" : ""})`);
}
