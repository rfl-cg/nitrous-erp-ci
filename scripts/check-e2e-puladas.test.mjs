// Testa o scripts/check-e2e-puladas.mjs com relatórios sintéticos do Playwright. Rode: node --test scripts/check-e2e-puladas.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { avaliar, classificar, coletar } from "./check-e2e-puladas.mjs";

const teste = (projectName, status, description) => ({
  projectName,
  status,
  annotations: description ? [{ type: "skip", description }] : [],
  results: [{ status: status === "skipped" ? "skipped" : "passed" }],
});
const spec = (file, title, tests) => ({ file, title, tests });
const relatorio = (...specs) => ({ suites: [{ title: "x", file: "x", suites: [{ title: "grupo", specs }] }] });

test("classifica o motivo do skip", () => {
  assert.equal(classificar("sem E2E_ML_URL (Mercado Livre falso): suba a pilha pela scripts/ci-local.sh"), "pilha");
  assert.equal(classificar("A pilha precisa do Mailpit de marketing e do segredo do webhook de teste."), "pilha");
  assert.equal(classificar("defina E2E_PWA_URL (build de produção servido por vite preview)"), "pilha");
  assert.equal(classificar("precisa do build de produção (E2E_PWA_URL)"), "pilha");
  assert.equal(classificar("pesado: rode com E2E_PERF=1"), "opcional");
  assert.equal(classificar("só com E2E_PRINTS"), "opcional");
  assert.equal(classificar("só no toque"), "perfil");
  assert.equal(classificar("(sem motivo)"), "perfil");
});

test("só pulado por perfil passa e entra no resumo", () => {
  const puladas = coletar(relatorio(
    spec("mobile-navegacao.spec.ts", "gaveta", [teste("desktop", "skipped", "só no toque"), teste("celular", "passed")]),
  ));
  assert.equal(puladas.length, 1);
  assert.equal(puladas[0].arquivo, "e2e/tests/mobile-navegacao.spec.ts");
  const r = avaliar(puladas, {});
  assert.deepEqual(r.erros, []);
  assert.deepEqual(r.resumo, { pilha: 0, opcional: 0, perfil: 1 });
});

test("«sem E2E_ML_URL» reprova e a mensagem cita o spec", () => {
  const puladas = coletar(relatorio(
    spec("mobile-navegacao.spec.ts", "gaveta", [teste("desktop", "skipped", "só no toque")]),
    spec("mobile-canais-venda.spec.ts", "venda", [teste("celular", "skipped", "sem E2E_ML_URL (Mercado Livre falso): suba a pilha pela scripts/ci-local.sh")]),
  ));
  const r = avaliar(puladas, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /mobile-canais-venda\.spec\.ts \(1\)/);
  assert.match(r.erros[0], /sem E2E_ML_URL/);
  assert.doesNotMatch(r.erros[0], /mobile-navegacao/);
  assert.equal(r.resumo.pilha, 1);
});

test("segredo do marketing e build de produção ausentes também reprovam", () => {
  const puladas = coletar(relatorio(
    spec("mobile-campanhas.spec.ts", "a", [teste("desktop", "skipped", "A pilha precisa do Mailpit de marketing e do segredo do webhook de teste.")]),
    spec("mobile-campo-rota.spec.ts", "b", [teste("celular", "skipped", "precisa do build de produção (E2E_PWA_URL)")]),
  ));
  assert.equal(avaliar(puladas, {}).resumo.pilha, 2);
  assert.equal(avaliar(puladas, {}).erros.length, 1);
});

test("variável opcional: passa até o teto, reprova acima e fora dele, avisa quando sobra", () => {
  const f = "mobile-desempenho.spec.ts";
  const pulados = (n) => coletar(relatorio(spec(f, "d", Array.from({ length: n }, (_, i) => teste(`p${i}`, "skipped", "pesado: rode com E2E_PERF=1")))));
  const teto = { "e2e/tests/mobile-desempenho.spec.ts": { max: 2, motivo: "x" } };
  assert.deepEqual(avaliar(pulados(2), teto).erros, []);
  assert.equal(avaliar(pulados(3), teto).erros.length, 1);
  assert.equal(avaliar(pulados(2), {}).erros.length, 1);
  const abaixo = avaliar(pulados(1), teto);
  assert.deepEqual(abaixo.erros, []);
  assert.equal(abaixo.avisos.length, 1);
  assert.equal(avaliar([], teto).avisos.length, 1);
});

test("testes que rodaram (passou, falhou) não contam; pulado sem anotação conta como perfil", () => {
  const puladas = coletar(relatorio(
    spec("a.spec.ts", "a", [teste("desktop", "expected"), { projectName: "celular", status: "unexpected", annotations: [], results: [{ status: "failed" }] }, teste("tablet", "skipped")]),
  ));
  assert.equal(puladas.length, 1);
  assert.equal(puladas[0].tipo, "perfil");
  assert.equal(puladas[0].motivo, "(sem motivo)");
});
