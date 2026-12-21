// Testa o scripts/check-go-puladas.mjs (QUAL-31) e o filtro scripts/lib/go-json-texto.mjs com saídas sintéticas de `go test -json`
// e uma amostra real. Rode: node --test scripts/check-go-puladas.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { avaliar, classificar, coletar, lerEventos } from "./check-go-puladas.mjs";
import { criarFiltro } from "./lib/go-json-texto.mjs";

const AQUI = dirname(fileURLToPath(import.meta.url));
const PKG = (p) => `nitrous/api/internal/${p}`;
const ev = (pacote, teste, action, output) => JSON.stringify({ Action: action, Package: PKG(pacote), Test: teste, ...(output === undefined ? {} : { Output: output }) });

/** Eventos de um teste que roda e termina em `final` ("pass" | "fail" | "skip"), com `motivo` impresso antes de pular. */
function teste(pacote, nome, final, arquivo = "x_test.go:1", motivo) {
  const linhas = [ev(pacote, nome, "run"), ev(pacote, nome, "output", `=== RUN   ${nome}\n`)];
  if (motivo !== undefined) linhas.push(ev(pacote, nome, "output", `    ${arquivo}: ${motivo}\n`));
  linhas.push(ev(pacote, nome, "output", `--- ${final.toUpperCase()}: ${nome} (0.00s)\n`), ev(pacote, nome, final));
  return linhas;
}
const saida = (...testes) => testes.flat().join("\n");
const rodar = (texto, teto = {}) => {
  const { puladas } = coletar(lerEventos(texto));
  return { puladas, ...avaliar(puladas, teto) };
};

test("classifica o motivo do skip", () => {
  assert.equal(classificar("banco de teste ausente"), "ambiente");
  assert.equal(classificar("NITROUS_TEST_DATABASE_URL não definida"), "ambiente");
  assert.equal(classificar("xmllint ausente: teste coberto na CI"), "ambiente");
  assert.equal(classificar(""), "curto");
  assert.equal(classificar("volume"), "curto");
  assert.equal(classificar("arquivo grande"), "teto");
  assert.equal(classificar("sem tzdata UTC: erro"), "teto");
});

test("amostra real: banco ausente reprova e cita os testes; os que passam não entram", () => {
  const texto = readFileSync(join(AQUI, "testes", "go-puladas-fixtures", "amostra-real.jsonl"), "utf8");
  const r = rodar(texto);
  assert.equal(r.puladas.length, 2);
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /fiscal\/notas\.TestValorLiquidoImpostoSeletivo/);
  assert.match(r.erros[0], /platform\/db\.TestAguardar\/banco_de_testes_responde/);
  assert.doesNotMatch(r.erros[0], /TestArquiteturaConfereNumLugarSo/);
  assert.equal(r.resumo.ambiente, 2);
});

test("sem nenhum pulado passa", () => {
  const r = rodar(saida(teste("app", "TestA", "pass"), teste("app", "TestB", "pass")));
  assert.deepEqual(r.erros, []);
  assert.deepEqual(r.avisos, []);
});

test("banco ausente reprova", () => {
  const r = rodar(saida(teste("fiscal/notas", "TestValorLiquidoImpostoSeletivo", "skip", "valor_liquido_test.go:125", "banco de teste ausente")));
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /fiscal\/notas\.TestValorLiquidoImpostoSeletivo/);
});

test("variável não definida reprova", () => {
  const r = rodar(saida(teste("platform/db", "TestAguardar/banco", "skip", "aguardar_test.go:41", "NITROUS_TEST_DATABASE_URL não definida")));
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /não definida|NITROUS_TEST_DATABASE_URL/);
});

test("xmllint ausente reprova", () => {
  const r = rodar(saida(teste("fiscal/sefaz", "TestContingencia", "skip", "contingencia_test.go:30", "xmllint ausente: teste coberto na CI")));
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /xmllint ausente/);
  assert.match(r.erros[0], /fiscal\/sefaz\.TestContingencia/);
});

test("-short (sem motivo ou «volume») passa e entra no resumo", () => {
  const r = rodar(saida(
    teste("platform/planilha", "TestGrande", "skip", "planilha_test.go:122", ""),
    teste("app", "TestRelatorioEstoqueData", "skip", "relatorios_estoque_data_test.go:218", "volume"),
  ));
  assert.deepEqual(r.erros, []);
  assert.equal(r.resumo.curto, 2);
});

test("pulado no teto passa; condicional que não pulou só some do teto sem avisar", () => {
  const teto = {
    "financeiro/cnab.TestLerRetornoGrandeTerminaRapido": { max: 1, motivo: "dado", condicional: true },
    "app.TestFiscalValorLiquidoEmissao": { max: 1, motivo: "relógio", condicional: true },
  };
  const r = rodar(saida(teste("financeiro/cnab", "TestLerRetornoGrandeTerminaRapido", "skip", "retorno_fuzz_test.go:72", "arquivo grande")), teto);
  assert.deepEqual(r.erros, []);
  assert.deepEqual(r.avisos, []);
  assert.equal(r.resumo.teto, 1);
});

test("teste pulado fora do teto reprova", () => {
  const r = rodar(saida(teste("app", "TestNovo", "skip", "novo_test.go:9", "ainda não implementado")));
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /app\.TestNovo/);
  assert.match(r.erros[0], /fora do teto/);
});

test("teto estourado reprova", () => {
  const teto = { "app.TestTabela": { max: 1, motivo: "dado" } };
  const r = rodar(saida(teste("app", "TestTabela", "skip", "t_test.go:3", "sem dado"), teste("app", "TestTabela", "skip", "t_test.go:3", "sem dado")), teto);
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /app\.TestTabela: 2 pulado\(s\), o teto é 1/);
});

test("teto sobrando reprova «baixe o teto»", () => {
  const teto = { "app.TestAntigo": { max: 1, motivo: "dado" }, "app.TestDois": { max: 2, motivo: "dado" } };
  const r = rodar(saida(teste("app", "TestDois", "skip", "d_test.go:3", "sem dado")), teto);
  assert.equal(r.erros.length, 2);
  assert.ok(r.erros.some((e) => /app\.TestAntigo: não pulou; baixe o teto/.test(e)));
  assert.ok(r.erros.some((e) => /app\.TestDois: 1 pulado\(s\), o teto é 2; baixe o teto/.test(e)));
});

test("a mensagem do skip vem da última linha arquivo_test.go:N do próprio teste", () => {
  const linhas = [
    ev("app", "TestA", "run"),
    ev("app", "TestA", "output", "    a_test.go:5: log antes\n"),
    ev("app", "TestA", "output", "    a_test.go:9: xmllint ausente\n"),
    ev("app", "TestA", "skip"),
    ev("app", "TestB", "run"),
    ev("app", "TestB", "skip"),
  ];
  const { puladas } = coletar(lerEventos(linhas.join("\n")));
  assert.equal(puladas[0].motivo, "xmllint ausente");
  assert.equal(puladas[1].motivo, ""); // outro teste: não herda a mensagem do TestA
});

test("linha que não é JSON e skip de pacote (sem Test) são ignorados", () => {
  const texto = ["FAIL\tpkg [build failed]", JSON.stringify({ Action: "skip", Package: PKG("app") }), ...teste("app", "TestA", "pass")].join("\n");
  const { puladas, testes } = coletar(lerEventos(texto));
  assert.equal(puladas.length, 0);
  assert.equal(testes, 1);
});

test("filtro do ci-local: só pacote e teste que falhou saem; pass e skip somem", () => {
  const filtro = criarFiltro();
  const texto = [
    ...teste("app", "TestOk", "pass"),
    ...teste("app", "TestPulado", "skip", "p_test.go:1", "banco de teste ausente"),
    ...teste("app", "TestQuebra", "fail", "q_test.go:7", "esperava 1"),
    JSON.stringify({ Action: "output", Package: PKG("app"), Output: "FAIL\n" }),
    JSON.stringify({ Action: "output", Package: PKG("app"), Output: "PASS\n" }),
    JSON.stringify({ Action: "output", Package: PKG("app"), Output: "ok  \tnitrous/api/internal/app\t0.1s\n" }),
    JSON.stringify({ ImportPath: PKG("cmp") + " [" + PKG("cmp") + ".test]", Action: "build-output", Output: "cmp/a_test.go:3:39: cannot use \"s\" as int value\n" }),
    "erro do docker",
  ].map(filtro).join("");
  assert.match(texto, /a_test\.go:3:39: cannot use "s" as int value/);
  assert.match(texto, /--- FAIL: TestQuebra/);
  assert.match(texto, /q_test\.go:7: esperava 1/);
  assert.match(texto, /^FAIL$/m);
  assert.match(texto, /ok {2}\tnitrous\/api\/internal\/app/);
  assert.match(texto, /erro do docker/);
  assert.doesNotMatch(texto, /TestOk|TestPulado|=== RUN|PASS/);
});

test("filtro do ci-local: teste que não terminou (panic, timeout) mostra o que imprimiu quando o pacote falha", () => {
  const filtro = criarFiltro();
  const texto = [
    ev("app", "TestTravou", "run"),
    ev("app", "TestTravou", "output", "=== RUN   TestTravou\n"),
    ev("app", "TestTravou", "output", "    t_test.go:9: preparando o banco\n"),
    ev("app", "TestTravou", "output", "panic: test timed out after 3h0m0s\n"),
    ...teste("app", "TestOutro", "pass"),
    ev("cmp", "TestVivo", "run"),
    ev("cmp", "TestVivo", "output", "    v_test.go:3: de outro pacote\n"),
    JSON.stringify({ Action: "output", Package: PKG("app"), Output: "FAIL\tnitrous/api/internal/app\t10800.0s\n" }),
    JSON.stringify({ Action: "fail", Package: PKG("app") }),
  ].map(filtro).join("");
  assert.match(texto, /t_test\.go:9: preparando o banco/);
  assert.match(texto, /panic: test timed out after 3h0m0s/);
  assert.match(texto, /FAIL\tnitrous\/api\/internal\/app/);
  assert.doesNotMatch(texto, /de outro pacote|TestOutro/, "só o pacote que falhou descarrega");
  assert.match(filtro.fim(), /de outro pacote/, "no fim da entrada sai o que sobrou (processo morto sem evento de pacote)");
  assert.equal(filtro.fim(), "", "o que saiu não sai duas vezes");
});
