import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { ApiError } from "@nitrous/api-client";
import { baixarDoCliente, baixarUmaVez, celulaCsv, esperarVez, exportarUmaVez, lerTodasAsPaginas, montarCsv, MSG_PREPARANDO_ARQUIVO, MSG_PREPARANDO_PLANILHA } from "../src/lib/csv.ts";

// ROB-29: a célula, o arquivo e a leitura de todas as páginas das exportações CSV.

test("celulaCsv: aspas dobradas, vazio e null viram \"\"", () => {
  assert.equal(celulaCsv('Padaria "Pão Bom"'), '"Padaria ""Pão Bom"""');
  assert.equal(celulaCsv(""), '""');
  assert.equal(celulaCsv(null), '""');
  assert.equal(celulaCsv(undefined), '""');
  assert.equal(celulaCsv(42), '"42"');
  assert.equal(celulaCsv("2026-12-08"), '"2026-12-08"');
  assert.equal(celulaCsv("    Aluguel"), '"    Aluguel"');
});

test("celulaCsv: texto que vira fórmula ganha apóstrofo", () => {
  assert.equal(celulaCsv("=SOMA(A1:A9)"), `"'=SOMA(A1:A9)"`);
  assert.equal(celulaCsv('=HYPERLINK("http://x")'), `"'=HYPERLINK(""http://x"")"`);
  assert.equal(celulaCsv("@cmd"), `"'@cmd"`);
  assert.equal(celulaCsv("+A1"), `"'+A1"`);
  assert.equal(celulaCsv("-2+3+cmd|' /C calc'!A0"), `"'-2+3+cmd|' /C calc'!A0"`);
  assert.equal(celulaCsv("  =1+1"), `"'  =1+1"`);
  assert.equal(celulaCsv("\tx"), `"'\tx"`);
  assert.equal(celulaCsv("\rx"), `"'\rx"`);
});

test("celulaCsv: número com sinal não é tocado", () => {
  assert.equal(celulaCsv("-12,50"), '"-12,50"');
  assert.equal(celulaCsv("-1.234,56"), '"-1.234,56"');
  assert.equal(celulaCsv("-12.50"), '"-12.50"');
  assert.equal(celulaCsv("+5511999990000"), '"+5511999990000"');
  assert.equal(celulaCsv(-3), '"-3"');
});

test("celulaCsv: telefone internacional não é tocado, como no Go (DUP-77)", () => {
  assert.equal(celulaCsv("+55 11 99999-0000"), '"+55 11 99999-0000"');
  assert.equal(celulaCsv("+55 (75) 99104-9960"), '"+55 (75) 99104-9960"');
  assert.equal(celulaCsv("+55 11 cmd"), `"'+55 11 cmd"`);
});

test("celulaCsv: a mesma tabela de casos do planilha.SeguroCSV (Go)", () => {
  const caminho = new URL("../../../api/internal/platform/planilha/testdata/formula.json", import.meta.url);
  const casos = JSON.parse(readFileSync(caminho, "utf8"));
  assert.ok(casos.length >= 30, `tabela de casos curta demais: ${casos.length}`);
  for (const { entrada, saida } of casos) {
    assert.equal(celulaCsv(entrada), `"${saida.replaceAll('"', '""')}"`, JSON.stringify(entrada));
  }
});

test("montarCsv: BOM, separador e quebra (padrão ; e CRLF, ou os de quem chama)", () => {
  const l = [["A", "B"], ["x", 1]];
  assert.equal(montarCsv(l), '﻿"A";"B"\r\n"x";"1"');
  assert.equal(montarCsv(l, { quebra: "\n" }), '﻿"A";"B"\n"x";"1"');
  // a expressão antiga das telas é o oráculo: dado normal sai idêntico
  const antigo = (ls) => "﻿" + ls.map((r) => r.map((c) => `"${String(c ?? "").replaceAll('"', '""')}"`).join(";")).join("\r\n");
  const normal = [["Número", "Cliente", "Valor"], [12, 'Mercado "Sol"', "1234,50"], [13, null, "-10,00"]];
  assert.equal(montarCsv(normal), antigo(normal));
});

/** Uma rota falsa paginada: `total` linhas, no máximo `teto` por página (como o servidor). */
function rota(total, teto = 500) {
  const chamadas = [];
  const buscar = async (page, perPage) => {
    chamadas.push([page, perPage]);
    const n = Math.min(perPage, teto);
    const ini = (page - 1) * n;
    return { items: Array.from({ length: Math.max(0, Math.min(n, total - ini)) }, (_, i) => ini + i), total };
  };
  return { buscar, chamadas };
}

test("lerTodasAsPaginas: uma página", async () => {
  const { buscar, chamadas } = rota(30);
  const avisos = [];
  const r = await lerTodasAsPaginas(buscar, { avisar: (m) => avisos.push(m) });
  assert.equal(r.length, 30);
  assert.deepEqual(chamadas, [[1, 500]]);
  assert.deepEqual(avisos, []);
});

test("lerTodasAsPaginas: três páginas até o total, em ordem", async () => {
  const { buscar, chamadas } = rota(1100);
  const r = await lerTodasAsPaginas(buscar);
  assert.equal(r.length, 1100);
  assert.deepEqual(r.slice(498, 502), [498, 499, 500, 501]);
  assert.deepEqual(chamadas, [[1, 500], [2, 500], [3, 500]]);
});

test("lerTodasAsPaginas: rota que devolve menos por página do que o pedido continua lendo", async () => {
  const { buscar, chamadas } = rota(250, 100);
  const r = await lerTodasAsPaginas(buscar);
  assert.equal(r.length, 250);
  assert.equal(chamadas.length, 3);
});

test("lerTodasAsPaginas: lista vazia e página vazia param", async () => {
  assert.deepEqual(await lerTodasAsPaginas(rota(0).buscar), []);
  // total diz 900, mas a lista encolheu no meio: a página vazia encerra
  let n = 0;
  const r = await lerTodasAsPaginas(async () => ({ items: n++ === 0 ? [1, 2] : [], total: 900 }), { porPagina: 2 });
  assert.deepEqual(r, [1, 2]);
});

test("lerTodasAsPaginas: passou do máximo, para nele e avisa", async () => {
  const { buscar, chamadas } = rota(2600);
  const avisos = [];
  const r = await lerTodasAsPaginas(buscar, { maximo: 1200, avisar: (m) => avisos.push(m) });
  assert.equal(r.length, 1200);
  assert.equal(chamadas.length, 3);
  assert.deepEqual(avisos, ["Exportadas 1.200 de 2.600."]);
  // exatamente no máximo: nada a avisar
  const a2 = [];
  assert.equal((await lerTodasAsPaginas(rota(1000).buscar, { maximo: 1000, avisar: (m) => a2.push(m) })).length, 1000);
  assert.deepEqual(a2, []);
});

// ROB-29b: o núcleo do `useExportarCsv`. A `guarda` faz o papel do `useRef`; `estados` registra o `setExportando`.
function tela() {
  const guarda = { emAndamento: false };
  const estados = [];
  const avisos = [];
  const opcoes = { mensagemErro: "Não foi possível exportar a planilha.", aoMudar: (v) => estados.push(v), avisar: (m, t) => avisos.push([m, t]) };
  return { guarda, estados, avisos, opcoes };
}

test("exportarUmaVez: segundo clique enquanto exporta é ignorado e o estado volta a false", async () => {
  const { guarda, estados, avisos, opcoes } = tela();
  let chamadas = 0;
  let terminar;
  const gerar = () => { chamadas++; return new Promise((r) => (terminar = r)); };
  const primeira = exportarUmaVez(guarda, gerar, opcoes);
  await exportarUmaVez(guarda, gerar, opcoes); // toque duplo: volta na hora, sem nova leitura
  assert.equal(chamadas, 1);
  assert.deepEqual(estados, [true]);
  terminar();
  await primeira;
  assert.deepEqual(estados, [true, false]);
  assert.equal(guarda.emAndamento, false);
  assert.deepEqual(avisos, []);
});

test("exportarUmaVez: depois de terminar, um novo clique exporta de novo", async () => {
  const { guarda, opcoes } = tela();
  let chamadas = 0;
  const gerar = async () => { chamadas++; };
  await exportarUmaVez(guarda, gerar, opcoes);
  await exportarUmaVez(guarda, gerar, opcoes);
  assert.equal(chamadas, 2);
});

test("exportarUmaVez: a falha vira toast de erro, não rejeita, e o estado volta a false", async (t) => {
  // O Node não tem `navigator.onLine`: sem isto, o `msgErroSimples` leria «sem conexão» (como em erro-rede.test.mjs).
  const antes = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  Object.defineProperty(globalThis, "navigator", { value: { onLine: true }, configurable: true });
  t.after(() => (antes ? Object.defineProperty(globalThis, "navigator", antes) : delete globalThis.navigator));
  const { guarda, estados, avisos, opcoes } = tela();
  await exportarUmaVez(guarda, async () => { throw new Error("boom"); }, opcoes);
  assert.deepEqual(avisos, [["Não foi possível exportar a planilha.", "erro"]]);
  assert.deepEqual(estados, [true, false]);
  assert.equal(guarda.emAndamento, false);

  const t2 = tela();
  await exportarUmaVez(t2.guarda, async () => { throw new ApiError(500, { title: "Falha interna", detail: "Erro no servidor." }); }, t2.opcoes);
  assert.deepEqual(t2.avisos, [["Erro no servidor.", "erro"]]); // mensagem da API, como o msgErroSimples
});

test("exportarUmaVez: passou de 1 s, avisa «Preparando a planilha…»; antes disso, não", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const { guarda, avisos, opcoes } = tela();
  let terminar;
  const feito = exportarUmaVez(guarda, () => new Promise((r) => (terminar = r)), opcoes);
  t.mock.timers.tick(999);
  assert.deepEqual(avisos, []);
  t.mock.timers.tick(1);
  assert.deepEqual(avisos, [[MSG_PREPARANDO_PLANILHA, undefined]]);
  terminar();
  await feito;

  const rapida = tela();
  await exportarUmaVez(rapida.guarda, async () => {}, rapida.opcoes);
  t.mock.timers.tick(5000);
  assert.deepEqual(rapida.avisos, []); // terminou antes: o aviso foi cancelado
});

// DUP-192: o núcleo do `useBaixarArquivo` (arquivos que vêm prontos da API), por cima do mesmo `exportarUmaVez`.
function arquivo() {
  const { guarda, estados, avisos } = tela();
  const salvos = [];
  const opcoes = (extra = {}) => ({ falha: "Não foi possível exportar.", aoMudar: (v) => estados.push(v), avisar: (m, t) => avisos.push([m, t]), salvar: (b, n) => salvos.push([b, n]), ...extra });
  return { guarda, estados, avisos, salvos, opcoes };
}

test("baixarUmaVez: segundo clique é ignorado e salvarArquivo roda uma vez, com o sucesso avisado", async () => {
  const { guarda, estados, avisos, salvos, opcoes } = arquivo();
  const blob = new Blob(["x"]);
  let chamadas = 0;
  let entregar;
  const obter = () => { chamadas++; return new Promise((r) => (entregar = r)); };
  const primeira = baixarUmaVez(guarda, obter, opcoes({ sucesso: "Arquivo exportado" }));
  await baixarUmaVez(guarda, obter, opcoes({ sucesso: "Arquivo exportado" })); // duplo clique
  assert.equal(chamadas, 1);
  entregar({ blob, nome: "r.xlsx" });
  await primeira;
  assert.deepEqual(salvos, [[blob, "r.xlsx"]]);
  assert.deepEqual(avisos, [["Arquivo exportado", undefined]]);
  assert.deepEqual(estados, [true, false]);
  assert.equal(guarda.emAndamento, false);
});

test("baixarUmaVez: sem `sucesso` não avisa; `nomeArquivo` troca o nome sugerido", async () => {
  const { guarda, avisos, salvos, opcoes } = arquivo();
  const blob = new Blob(["x"]);
  await baixarUmaVez(guarda, async () => ({ blob, nome: "" }), opcoes({ nomeArquivo: (n) => n || "pacote.zip" }));
  assert.deepEqual(salvos, [[blob, "pacote.zip"]]);
  assert.deepEqual(avisos, []);
});

test("baixarUmaVez: a falha vira toast de erro com o texto da tela, não salva, não rejeita e libera o botão", async (t) => {
  const antes = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  Object.defineProperty(globalThis, "navigator", { value: { onLine: true }, configurable: true });
  t.after(() => (antes ? Object.defineProperty(globalThis, "navigator", antes) : delete globalThis.navigator));
  const { guarda, estados, avisos, salvos, opcoes } = arquivo();
  await baixarUmaVez(guarda, async () => { throw new Error("boom"); }, opcoes({ falha: "Não foi possível baixar o XML." }));
  assert.deepEqual(avisos, [["Não foi possível baixar o XML.", "erro"]]);
  assert.deepEqual(salvos, []);
  assert.deepEqual(estados, [true, false]);
  assert.equal(guarda.emAndamento, false);
  const t2 = arquivo();
  await baixarUmaVez(t2.guarda, async () => { throw new ApiError(404, { title: "Não encontrado", detail: "Arquivo não encontrado." }); }, t2.opcoes());
  assert.deepEqual(t2.avisos, [["Arquivo não encontrado.", "erro"]]);
});

test("baixarUmaVez: passou de 1 s, avisa «Preparando o arquivo…» (não «planilha»)", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const { guarda, avisos, opcoes } = arquivo();
  let entregar;
  const feito = baixarUmaVez(guarda, () => new Promise((r) => (entregar = r)), opcoes());
  t.mock.timers.tick(999);
  assert.deepEqual(avisos, []);
  t.mock.timers.tick(1);
  assert.deepEqual(avisos, [[MSG_PREPARANDO_ARQUIVO, undefined]]);
  assert.notEqual(MSG_PREPARANDO_ARQUIVO, MSG_PREPARANDO_PLANILHA);
  entregar({ blob: new Blob([]), nome: "a" });
  await feito;
});

test("exportarUmaVez e baixarUmaVez devolvem false quando o clique é ignorado e true quando rodou (mesmo com falha)", async (t) => {
  const antes = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  Object.defineProperty(globalThis, "navigator", { value: { onLine: true }, configurable: true });
  t.after(() => (antes ? Object.defineProperty(globalThis, "navigator", antes) : delete globalThis.navigator));
  const { guarda, opcoes } = tela();
  let terminar;
  const primeira = exportarUmaVez(guarda, () => new Promise((r) => (terminar = r)), opcoes);
  assert.equal(await exportarUmaVez(guarda, async () => {}, opcoes), false);
  terminar();
  assert.equal(await primeira, true);
  assert.equal(await exportarUmaVez(guarda, async () => { throw new Error("boom"); }, opcoes), true);
  const a = arquivo();
  assert.equal(await baixarUmaVez(a.guarda, async () => ({ blob: new Blob([]), nome: "a" }), a.opcoes()), true);
});

test("esperarVez: repete enquanto o clique é ignorado, nenhum item é pulado", async () => {
  const { guarda, salvos, opcoes } = arquivo();
  let entregar;
  const primeiro = baixarUmaVez(guarda, () => new Promise((r) => (entregar = r)), opcoes()); // um clique avulso segura a guarda
  const blob = new Blob(["x"]);
  const doLaco = esperarVez(() => baixarUmaVez(guarda, async () => ({ blob, nome: "laco.xml" }), opcoes()), { pausaMs: 5 });
  await new Promise((r) => setTimeout(r, 30)); // o laço tentou e foi ignorado
  assert.deepEqual(salvos, []);
  entregar({ blob, nome: "avulso.xml" });
  await primeiro;
  assert.equal(await doLaco, true);
  assert.deepEqual(salvos.map((x) => x[1]), ["avulso.xml", "laco.xml"]);
});

test("esperarVez: desiste depois do máximo de tentativas", async () => {
  assert.equal(await esperarVez(async () => false, { pausaMs: 1, maximo: 3 }), false);
});

// DUP-202: `cliente` do useBaixarArquivo escolhe a sessão que baixa (`api` da pessoa, `apiEmpresa` do contador); `corpo` faz POST.
function clientes() {
  const chamadas = [];
  const falso = (nome) => ({ download: async (...args) => { chamadas.push([nome, ...args]); return { blob: new Blob([nome]), nome: `${nome}.csv` }; } });
  return { chamadas, mapa: { api: falso("api"), apiEmpresa: falso("apiEmpresa") } };
}

test("baixarDoCliente: baixa pelo cliente escolhido e não toca o outro", async () => {
  const { chamadas, mapa } = clientes();
  const r = await baixarDoCliente(mapa, "apiEmpresa", "/contador/depara/csv");
  assert.equal(r.nome, "apiEmpresa.csv");
  assert.deepEqual(chamadas, [["apiEmpresa", "/contador/depara/csv", undefined, undefined]]);
  await baixarDoCliente(mapa, "api", "/produtos/exportar?formato=xlsx");
  assert.deepEqual(chamadas[1], ["api", "/produtos/exportar?formato=xlsx", undefined, undefined]);
});

test("baixarDoCliente: `corpo` e `nomePadrao` seguem para o download (POST do ZIP de DANFE)", async () => {
  const { chamadas, mapa } = clientes();
  await baixarDoCliente(mapa, "api", "/fiscal/nfe/danfes/pdf", { corpo: { ids: ["a", "b"] }, nomePadrao: "danfes-nfe.zip" });
  assert.deepEqual(chamadas, [["api", "/fiscal/nfe/danfes/pdf", { ids: ["a", "b"] }, "danfes-nfe.zip"]]);
});

test("baixarUmaVez com cliente apiEmpresa: salva o arquivo do contador uma vez e a recusa vira toast de erro", async () => {
  const { chamadas, mapa } = clientes();
  const { guarda, avisos, salvos, opcoes } = arquivo();
  await baixarUmaVez(guarda, () => baixarDoCliente(mapa, "apiEmpresa", "/contador/pacotes/1/arquivo"), opcoes());
  assert.equal(salvos.length, 1);
  assert.equal(salvos[0][1], "apiEmpresa.csv");
  assert.equal(chamadas.length, 1);
  const recusa = arquivo();
  const recusado = { apiEmpresa: { download: async () => { throw new ApiError(403, { title: "Sem permissão", detail: "A empresa não liberou este arquivo." }); } } };
  await baixarUmaVez(recusa.guarda, () => baixarDoCliente(recusado, "apiEmpresa", "/contador/x"), recusa.opcoes({ falha: "Não foi possível concluir. Tente de novo." }));
  assert.equal(recusa.salvos.length, 0);
  assert.deepEqual(recusa.avisos, [["A empresa não liberou este arquivo.", "erro"]]);
});
