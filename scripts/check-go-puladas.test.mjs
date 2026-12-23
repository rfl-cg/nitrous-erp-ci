// Testa o scripts/check-go-puladas.mjs (QUAL-31) e o filtro scripts/lib/go-json-texto.mjs com saídas sintéticas de `go test -json`
// e uma amostra real. Rode: node --test scripts/check-go-puladas.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { avaliar, classificar, coletar, lerArgs, lerEventos, rodouNaFatia } from "./check-go-puladas.mjs";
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

test("QUAL-31 subtestes: skip em arquivo .go auxiliar (contrato.go), subteste aninhado e pai que passa", () => {
  const chaveContrato = "canais/amazon.TestContratoConectorAmazon/reset_em_milissegundos_absurdo_não_trava_a_fila";
  const texto = saida(
    [ev("canais/amazon", "TestContratoConectorAmazon", "run")],
    teste("canais/amazon", "TestContratoConectorAmazon/outro_caso", "pass"),
    teste("canais/amazon", "TestContratoConectorAmazon/reset_em_milissegundos_absurdo_não_trava_a_fila", "skip", "contrato.go:325", "o canal não diz a espera num cabeçalho de reset"),
    [ev("canais/amazon", "TestContratoConectorAmazon", "pass")],
  );
  const { puladas, executados } = coletar(lerEventos(texto));
  assert.equal(puladas.length, 1);
  assert.equal(puladas[0].chave, chaveContrato);
  assert.equal(puladas[0].motivo, "o canal não diz a espera num cabeçalho de reset");
  assert.ok(executados.has("canais/amazon.TestContratoConectorAmazon"));
  assert.ok(executados.has(chaveContrato));
  assert.deepEqual(avaliar(puladas, { [chaveContrato]: { max: 1, motivo: "MundoComReset" } }).erros, []);
  // subteste fora do teto (inclusive aninhado) reprova com a chave completa
  const aninhado = rodar(saida(teste("app", "TestPai/sub/neto", "skip", "pai_test.go:20", "motivo novo")));
  assert.equal(aninhado.erros.length, 1);
  assert.match(aninhado.erros[0], /app\.TestPai\/sub\/neto.*fora do teto/);
});

test("QUAL-31 fatias (--parcial): teto de outra fatia não reprova; teto desta fatia que não pulou reprova", () => {
  const teto = {
    "app.TestAcessoGerarRotas": { max: 1, motivo: "gerador" },
    "canais/amazon.TestContratoConectorAmazon/reset_em_milissegundos_absurdo_não_trava_a_fila": { max: 1, motivo: "MundoComReset" },
    "assistente/avaliacao.TestIAAvaliacaoReal": { max: 1, motivo: "provedor real" },
  };
  // Fatia 0 do internal/app: só rodou TestOutro (nenhum dos 3 do teto rodou aqui) -> passa no modo parcial
  const f0 = coletar(lerEventos(saida(teste("app", "TestOutro", "pass"))));
  assert.deepEqual(avaliar(f0.puladas, teto, { parcial: true, executados: f0.executados }).erros, []);
  assert.equal(avaliar(f0.puladas, teto, { parcial: false, executados: f0.executados }).erros.length, 3);

  // Fatia onde TestAcessoGerarRotas rodou e PASSOU (não pulou mais) -> reprova como teto velho; as outras 2 ficam quietas
  const fVelho = coletar(lerEventos(saida(teste("app", "TestAcessoGerarRotas", "pass"))));
  const rVelho = avaliar(fVelho.puladas, teto, { parcial: true, executados: fVelho.executados });
  assert.equal(rVelho.erros.length, 1);
  assert.match(rVelho.erros[0], /app\.TestAcessoGerarRotas: não pulou; baixe o teto/);

  // Fatia de canais onde o pai rodou e o subteste foi removido ou passou -> reprova como teto velho pelo ancestral
  const fSubVelho = coletar(lerEventos(saida(
    [ev("canais/amazon", "TestContratoConectorAmazon", "run")],
    teste("canais/amazon", "TestContratoConectorAmazon/outro", "pass"),
    [ev("canais/amazon", "TestContratoConectorAmazon", "pass")],
  )));
  assert.equal(rodouNaFatia("canais/amazon.TestContratoConectorAmazon/reset_em_milissegundos_absurdo_não_trava_a_fila", fSubVelho.executados), true);
  const rSubVelho = avaliar(fSubVelho.puladas, teto, { parcial: true, executados: fSubVelho.executados });
  assert.equal(rSubVelho.erros.length, 1);
  assert.match(rSubVelho.erros[0], /canais\/amazon\.TestContratoConectorAmazon\/reset_em_milissegundos_absurdo_não_trava_a_fila: não pulou; baixe o teto/);

  // Fatia parcial ainda reprova pulo fora do teto e banco ausente
  const fRuim = coletar(lerEventos(saida(
    teste("app", "TestSemBanco", "skip", "x_test.go:5", "banco de teste ausente"),
    teste("app", "TestInesperado", "skip", "x_test.go:9", "pulado sem teto"),
  )));
  const rRuim = avaliar(fRuim.puladas, teto, { parcial: true, executados: fRuim.executados });
  assert.equal(rRuim.erros.length, 2);
  assert.ok(rRuim.erros.some((e) => /banco de teste ausente/.test(e)));
  assert.ok(rRuim.erros.some((e) => /app\.TestInesperado.*fora do teto/.test(e)));
});

test("QUAL-31 CLI: lerArgs aceita --parcial, --teto e vários arquivos de fatia", () => {
  const a = lerArgs(["--parcial", "--teto", "/tmp/t.json", "f0.jsonl", "f1.jsonl"], "/raiz");
  assert.deepEqual(a, { parcial: true, caminhoTeto: "/tmp/t.json", caminhos: ["f0.jsonl", "f1.jsonl"] });
  const padrao = lerArgs([], "/raiz");
  assert.deepEqual(padrao, { parcial: false, caminhoTeto: "/raiz/scripts/check-go-puladas.teto.json", caminhos: ["/raiz/api/go-test.json"] });
});

test("QUAL-31 wrapper go-test-guarda.sh: preserva o código de saída do teste e reprova pulos quando o teste passa", () => {
  const dir = mkdtempSync(join(tmpdir(), "go-puladas-"));
  try {
    const tetoPath = join(dir, "teto.json");
    writeFileSync(tetoPath, JSON.stringify({
      "app.TestAcessoGerarRotas": { max: 1, motivo: "gerador" },
      "canais/amazon.TestContratoConectorAmazon/reset": { max: 1, motivo: "MundoComReset" },
    }));
    const script = join(AQUI, "go-test-guarda.sh");
    const rodarWrapper = (linhas, exitCode, extras = []) => {
      const arq = join(dir, `in-${Math.random().toString(36).slice(2)}.jsonl`);
      writeFileSync(arq, linhas + "\n");
      return spawnSync("bash", [script, ...extras, "--teto", tetoPath, "--", "bash", "-c", `cat "$1"; exit ${exitCode}`, "_", arq], { encoding: "utf8" });
    };

    // 1. Fatia parcial passando (teto de outro pacote não reprova)
    const ok = rodarWrapper(saida(teste("app", "TestBom", "pass"), teste("app", "TestAcessoGerarRotas", "skip", "a_test.go:100", "gerador: use NITROUS_GERAR_ROTAS=1")), 0, ["--parcial"]);
    assert.equal(ok.status, 0, ok.stderr + ok.stdout);
    assert.match(ok.stdout, /check-go-puladas: ok.*parcial/);

    // 2. Pulo fora do teto com go test saindo 0 -> guarda reprova com saída 1
    const semTeto = rodarWrapper(saida(teste("app", "TestNovo", "skip", "n_test.go:7", "motivo fora do teto")), 0, ["--parcial"]);
    assert.equal(semTeto.status, 1);
    assert.match(semTeto.stderr, /app\.TestNovo.*fora do teto/);

    // 3. Banco ausente com go test saindo 0 -> guarda reprova com saída 1
    const semBanco = rodarWrapper(saida(teste("app", "TestBanco", "skip", "b_test.go:12", "banco de teste ausente")), 0, ["--parcial"]);
    assert.equal(semBanco.status, 1);
    assert.match(semBanco.stderr, /banco de teste ausente/);

    // 4. Teto velho na fatia (rodou e passou) -> guarda reprova com saída 1
    const velho = rodarWrapper(saida(teste("app", "TestAcessoGerarRotas", "pass")), 0, ["--parcial"]);
    assert.equal(velho.status, 1);
    assert.match(velho.stderr, /app\.TestAcessoGerarRotas: não pulou; baixe o teto/);

    // 5. Teste falhou com exit 1 -> preserva exit 1 (não roda a guarda por cima) e imprime a falha
    const falha1 = rodarWrapper(saida(teste("app", "TestQuebra", "fail", "q_test.go:5", "esperava 200"), teste("app", "TestNovo", "skip", "n_test.go:1", "fora")), 1, ["--parcial"]);
    assert.equal(falha1.status, 1);
    assert.match(falha1.stdout, /q_test\.go:5: esperava 200/);
    assert.doesNotMatch(falha1.stderr, /fora do teto/);

    // 6. Erro de compilação (exit 2) -> preserva exatamente exit 2
    const falha2 = rodarWrapper(JSON.stringify({ Action: "build-output", ImportPath: PKG("app"), Output: "a_test.go:3: undefined: x\n" }), 2, ["--parcial"]);
    assert.equal(falha2.status, 2);
    assert.match(falha2.stdout, /a_test\.go:3: undefined: x/);

    // 7. Várias fatias juntas sem --parcial conferem a suíte inteira
    const f1 = join(dir, "f1.jsonl");
    const f2 = join(dir, "f2.jsonl");
    writeFileSync(f1, saida(teste("app", "TestAcessoGerarRotas", "skip", "a_test.go:100", "gerador")) + "\n");
    writeFileSync(f2, saida(teste("canais/amazon", "TestContratoConectorAmazon/reset", "skip", "contrato.go:325", "sem reset")) + "\n");
    const junto = spawnSync("node", [join(AQUI, "check-go-puladas.mjs"), "--teto", tetoPath, f1, f2], { encoding: "utf8" });
    assert.equal(junto.status, 0, junto.stderr + junto.stdout);
    assert.match(junto.stdout, /check-go-puladas: ok \(2 teste\(s\), 2 pulado\(s\): 2 no teto/);

    // 8. Saída enorme (300 mil eventos numa fatia) não estoura a pilha
    const grande = join(dir, "grande.jsonl");
    const linha = ev("app", "TestGrande", "output", "x\n");
    writeFileSync(grande, `${ev("app", "TestGrande", "run")}\n${`${linha}\n`.repeat(300_000)}${ev("app", "TestGrande", "pass")}\n`);
    const enorme = spawnSync("node", [join(AQUI, "check-go-puladas.mjs"), "--parcial", "--teto", tetoPath, grande], { encoding: "utf8" });
    assert.equal(enorme.status, 0, enorme.stderr + enorme.stdout);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("QUAL-31: scripts/check-go-puladas.teto.json é JSON válido com max inteiro positivo e motivo", () => {
  const teto = JSON.parse(readFileSync(join(AQUI, "check-go-puladas.teto.json"), "utf8"));
  assert.ok(Object.keys(teto).length >= 5);
  for (const [k, v] of Object.entries(teto)) {
    assert.ok(Number.isInteger(v.max) && v.max >= 1, `${k}: max inválido`);
    assert.ok(typeof v.motivo === "string" && v.motivo.trim().length > 0, `${k}: motivo vazio`);
    if (v.condicional !== undefined) assert.equal(typeof v.condicional, "boolean", `${k}: condicional não é booleano`);
  }
});
