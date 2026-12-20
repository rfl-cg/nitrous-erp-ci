// Testa o scripts/check-go-testes.mjs com código Go sintético bom e ruim. Rode: node --test scripts/check-go-testes.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar, REGRAS } from "./check-go-testes.mjs";

test("time.Sleep em teste reprova, com a linha certa", () => {
  const a = analisar("x := 1\n\ttime.Sleep(11 * time.Second)");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(a[0].regra, "sleep");
  assert.equal(analisar("time.Sleep(time.Second); time.Sleep(50 * time.Millisecond)").length, 2); // cada ocorrência conta
});

test("// espera:ok motivo na linha ou na de cima libera; sem motivo não libera", () => {
  assert.deepEqual(analisar("time.Sleep(300 * time.Millisecond) // espera:ok o servidor percebe a conexão fechada"), []);
  assert.deepEqual(analisar("// espera:ok TTL de verdade\ntime.Sleep(d)"), []);
  assert.equal(analisar("time.Sleep(d) // espera:ok").length, 1); // marca sem motivo
  assert.equal(analisar("// espera:ok TTL\n\nx := 1\ntime.Sleep(d)").length, 1); // a marca só vale na linha de cima
  assert.equal(analisar("// espera:okay TTL\ntime.Sleep(d)").length, 1); // outra palavra
});

test("comentário e texto entre aspas não contam", () => {
  assert.deepEqual(analisar("// antes: time.Sleep(d)\nx := 1 // time.Sleep(d)"), []);
  assert.deepEqual(analisar('t.Log("time.Sleep(d)")'), []);
  assert.deepEqual(analisar("sql := `SELECT pg_sleep(2) -- time.Sleep(1)`"), []);
  assert.deepEqual(analisar("/* time.Sleep(d) */ x := 1"), []);
});

test("Sleep de outro pacote ou de outro dono não conta", () => {
  assert.deepEqual(analisar("espera.Sleep(d)\nrelogio.Sleep(d)\nh.time.Sleep(d)\nsleepTime.Sleep(d)"), []);
  assert.deepEqual(analisar("func (r *roteiro) Sleep(d time.Duration) { r.dormiu += d }"), []);
  assert.equal(analisar("tempo.Sleep(d)\ntime.Sleep(d)").length, 1);
});

test("chamada quebrada em várias linhas conta na linha da abertura", () => {
  const a = analisar("x := 1\ntime.Sleep(\n\t2 * time.Second,\n)");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
});

test("a marca de uma regra não libera a de outra (o vetor REGRAS é extensível)", () => {
  const outra = { id: "outra", conta: (c) => (c.includes("Fantasma(") ? 1 : 0), marca: "fantasma:ok", dica: "x" };
  const regras = [...REGRAS, outra];
  const a = analisar("Fantasma() // espera:ok motivo\n\ntime.Sleep(d) // fantasma:ok motivo", regras);
  assert.deepEqual(a.map((x) => x.regra).sort(), ["outra", "sleep"]);
  assert.deepEqual(analisar("Fantasma() // fantasma:ok motivo\n\ntime.Sleep(d) // espera:ok motivo", regras), []);
});

const URL_APP = 'url := "postgres://nitrous_app:nitrous_app@localhost:5433/nitrous_test?sslmode=disable"';
const URL_ADMIN = 'admin := env("X", "postgres://nitrous:nitrous@localhost:5433/nitrous_test?sslmode=disable")';

test("DUP-227: a URL do banco de teste escrita à mão reprova, em texto entre aspas também", () => {
  const a = analisar(`x := 1\n\t${URL_APP}`);
  assert.equal(a.length, 1);
  assert.equal(a[0].regra, "banco-teste");
  assert.equal(a[0].linha, 2);
  assert.equal(analisar(URL_ADMIN).length, 1);
  assert.equal(analisar(`${URL_APP}; ${URL_ADMIN}`).length, 2); // cada ocorrência conta
  assert.equal(analisar("u := dbtest.Ambiente()\nadmin, app := u.Admin, u.App").length, 0);
});

test("DUP-227: comentário não conta; a marca banco-teste:ok com motivo libera", () => {
  assert.deepEqual(analisar(`// padrão: postgres://nitrous_app:nitrous_app@localhost\nx := 1`), []);
  assert.deepEqual(analisar(`${URL_APP} // banco-teste:ok mapeia a variável de configuração`), []);
  assert.deepEqual(analisar(`// banco-teste:ok mapeia a variável de configuração\n${URL_APP}`), []);
  assert.equal(analisar(`${URL_APP} // banco-teste:ok`).length, 1); // sem motivo
  assert.equal(analisar(`${URL_APP} // espera:ok motivo`).length, 1); // marca de outra regra
});

test("DUP-227: o pacote dbtest pode conhecer a URL", () => {
  assert.deepEqual(analisar(URL_APP, REGRAS, "api/internal/platform/db/dbtest/urls.go"), []);
  assert.equal(analisar(URL_APP, REGRAS, "api/internal/platform/db/outro/x_test.go").length, 1);
});

const APP = "api/internal/app/x_test.go";

test("DUP-229: abrir a sessão MCP à mão (mcpSession) em app/*_test.go reprova, uma por ocorrência", () => {
  const bloco = 'r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente", "escopos": []string{"mcp:read"}})\nexpect(t, r, 201)\ns, err := mcpSession(t, h, r.M()["chave"].(string))\nif err != nil {\n\tt.Fatal(err)\n}\ndefer s.Close()';
  const a = analisar(bloco, REGRAS, APP);
  assert.equal(a.length, 1);
  assert.equal(a[0].regra, "sessao-mcp");
  assert.equal(a[0].linha, 3);
  assert.equal(analisar("sl, err := mcpSession(t, h, a)\nsw, err := mcpSession(t, h, b)", REGRAS, APP).length, 2);
  assert.equal(analisar("if _, err := mcpSession(t, h, \"nk_xxx_yyy\"); err == nil {\n}", REGRAS, APP).length, 1);
});

test("DUP-229: o helper do harness, a definição, o texto entre aspas e o comentário não contam", () => {
  assert.deepEqual(analisar("s := h.sessaoMCP(t, c, \"mcp:read\", \"mcp:write\")\nchave, id := h.chaveMCP(t, c, \"Agente\")", REGRAS, APP), []);
  assert.deepEqual(analisar("func mcpSession(t *testing.T, h *harness, chave string) (*mcp.ClientSession, error) {\n}", REGRAS, APP), []);
  assert.deepEqual(analisar('t.Log("mcpSession(t, h, x)")\n// mcpSession(t, h, x)', REGRAS, APP), []);
  assert.deepEqual(analisar("x := outraMcpSession(t)\ny := h.mcpSession(t)", REGRAS, APP), []);
});

test("DUP-229: helpers_test.go e outros pacotes ficam de fora; a marca mcp-sessao:ok com motivo libera", () => {
  const s = "s, err := mcpSession(t, h, chave)";
  assert.deepEqual(analisar(s, REGRAS, "api/internal/app/helpers_test.go"), []);
  assert.deepEqual(analisar(s, REGRAS, "api/internal/outro/x_test.go"), []);
  assert.deepEqual(analisar(`${s} // mcp-sessao:ok a chave é o token do contador`, REGRAS, APP), []);
  assert.deepEqual(analisar(`// mcp-sessao:ok a chave é o token do contador\n${s}`, REGRAS, APP), []);
  assert.equal(analisar(`${s} // mcp-sessao:ok`, REGRAS, APP).length, 1); // sem motivo
  assert.equal(analisar(`${s} // espera:ok motivo`, REGRAS, APP).length, 1); // marca de outra regra
});
