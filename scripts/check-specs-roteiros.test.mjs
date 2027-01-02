// Testa o corredor scripts/check-specs-roteiros.mjs e as regras `certificado`, `erro-lista`, `campo-pedido`, `cartoes`, `financeiro-base`, `senha`, `contexto-perfil`, `login`, `arquivos`, `config-fiscal`, `config-nfse`, `tema`, `larguras`, `pagina-erros`, `problema-json`, `totp-sair`, `desempenho`, `ambiente`, `mailpit`, `locators-comuns` e `tempos`. Rode: node --test scripts/check-specs-roteiros.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { achadosDaRegra, carregarRegras, conferir, usoDasFontes } from "./check-specs-roteiros.mjs";

const regras = await carregarRegras();
const certificado = regras.find((r) => r.nome === "certificado");
const achados = (fonte) => achadosDaRegra(certificado, fonte, "e2e/tests/x.spec.ts");

const erroLista = regras.find((r) => r.nome === "erro-lista");
const achadosLista = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(erroLista, fonte, caminho);

const campoPedido = regras.find((r) => r.nome === "campo-pedido");
const achadosCampo = (fonte, caminho = "e2e/tests/mobile-campo-novo.spec.ts") => achadosDaRegra(campoPedido, fonte, caminho);

test("a regra `certificado` vem carregada da pasta", () => {
  assert.ok(certificado);
  assert.ok(certificado.donos.includes("e2e/tests/helpers/certificado.ts"));
});

test("openssl e mkdtempSync num spec reprovam, com a linha certa", () => {
  const c = `import { mkdtempSync } from "node:fs";\nconst pasta = mkdtempSync(join(tmpdir(), "x"));\nexecFileSync("openssl", ["req"]);\nexecFileSync(\`C:/Git/usr/bin/openssl.exe\`, []);`;
  assert.deepEqual(achados(c).map((a) => a.linha), [1, 2, 3, 4]);
});

test("importar o helper e chamar certificadoA1Teste não reprova", () => {
  assert.deepEqual(achados(`import { certificadoA1Teste, lerFixture } from "./helpers/certificado";\nconst { buffer, senha } = certificadoA1Teste();`), []);
});

test("comentário não conta", () => {
  assert.deepEqual(achados(`// o openssl gera o A1\n/* mkdtempSync */\nconst a = 1;`), []);
});

test("o marcador `// roteiro:certificado:ok motivo` libera na linha ou na de cima; sem motivo não vale", () => {
  assert.deepEqual(achados(`execFileSync("openssl", []); // roteiro:certificado:ok testa a própria geração`), []);
  assert.deepEqual(achados(`// roteiro:certificado:ok testa a própria geração\nexecFileSync("openssl", []);`), []);
  assert.equal(achados(`execFileSync("openssl", []); // roteiro:certificado:ok`).length, 1);
  assert.equal(achados(`// roteiro:certificado:ok   \nexecFileSync("openssl", []);`).length, 1);
  assert.equal(achados(`// roteiro:outra:ok motivo\nexecFileSync("openssl", []);`).length, 1);
  assert.equal(achados(`// roteiro:certificado:ok motivo\n\nexecFileSync("openssl", []);`).length, 1);
});

test("o dono (helpers/certificado.ts) fica fora da varredura; o spec com a cópia entra", () => {
  const fonte = `execFileSync("openssl", []);`;
  const uso = usoDasFontes(regras, [{ caminho: "e2e/tests/helpers/certificado.ts", fonte }, { caminho: "e2e/tests/a.spec.ts", fonte }]);
  assert.deepEqual(Object.keys(uso), ["certificado\te2e/tests/a.spec.ts"]);
});

test("conferir: fora do teto é erro com a orientação; no teto passa; abaixo do teto avisa", () => {
  const fonte = `execFileSync("openssl", []);`;
  const uso = usoDasFontes(regras, [{ caminho: "e2e/tests/a.spec.ts", fonte }]);
  // as regras sem o teto de verdade: este teste confere só o corredor com a regra `certificado`
  const semTeto = regras.map((r) => ({ ...r, teto: {} }));
  const { erros, avisos } = conferir(semTeto, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[certificado\] e2e\/tests\/a\.spec\.ts: linha 1/);
  assert.match(erros[0], /certificadoA1Teste/);
  assert.deepEqual(avisos, []);
  const comTeto = semTeto.map((r) => (r.nome === "certificado" ? { ...r, teto: { "e2e/tests/a.spec.ts": { max: 1, motivo: "teste" }, "e2e/tests/b.spec.ts": { max: 1, motivo: "teste" } } } : r));
  const r2 = conferir(comTeto, uso);
  assert.deepEqual(r2.erros, []);
  assert.equal(r2.avisos.length, 1);
  assert.match(r2.avisos[0], /b\.spec\.ts: sem ocorrência/);
});

// ---- TEST-62: a regra `erro-lista` (o laço «500, erro, Tentar de novo» mora em helpers/erro-lista.ts) ----

const LACO_ANTIGO = `for (const c of CASOS) {
  await test.step(c.nome, async () => {
    const f = await falharLista(page, c.api, 1);
    await page.goto(c.url);
    await f.parar();
  });
}`;

test("a regra `erro-lista` vem carregada, com o helper como dono", () => {
  assert.ok(erroLista);
  assert.deepEqual(erroLista.donos, ["e2e/tests/helpers/erro-lista.ts"]);
  assert.deepEqual(erroLista.teto, {});
});

test("`falharLista(page, c.api` dentro de um for reprova, na linha da chamada, com qualquer nome de spec", () => {
  assert.deepEqual(achadosLista(LACO_ANTIGO).map((a) => a.linha), [3]);
  assert.deepEqual(achadosLista(LACO_ANTIGO, "e2e/tests/mobile-qualquer-coisa.spec.ts").map((a) => a.linha), [3]);
  assert.deepEqual(achadosLista(`for (const d of DETALHES)\n  await falharLista(page, d.api, 1);`).map((a) => a.linha), [2]);
  assert.deepEqual(achadosLista(`for await (const c of x) { await falharLista(page,c.api,99,"rede"); }`).map((a) => a.linha), [1]);
  assert.deepEqual(achadosLista(`for (const c of [...CASOS, ...outros]) {\n  if (a) { b(); }\n  await falharLista(page, c.api, 1);\n}`).map((a) => a.linha), [3]);
});

test("`falharLista` fora do for, com regex ou variável solta não reprova", () => {
  assert.deepEqual(achadosLista(`const f = await falharLista(page, c.api, 1);`), []);
  assert.deepEqual(achadosLista(`for (const x of y) { await falharLista(page, /\\/v1\\/x/, 1); }`), []);
  assert.deepEqual(achadosLista(`for (const x of y) { await falharLista(page, api, 1); }`), []);
  assert.deepEqual(achadosLista(`for (const x of y) { a(); }\nawait falharLista(page, c.api, 1);`), []);
  assert.deepEqual(achadosLista(`for (const c of CASOS) await test.step(c.nome, () => conferirErroDeLista(page, c, { toque }));`), []);
  assert.deepEqual(achadosLista(`// for (const c of CASOS) { falharLista(page, c.api, 1) }`), []);
});

test("`type Caso = {` reprova só num spec `mobile-erro-listas*`", () => {
  const tipo = `type Caso = {\n  nome: string;\n};`;
  assert.deepEqual(achadosLista(tipo, "e2e/tests/mobile-erro-listas-novo.spec.ts").map((a) => a.linha), [1]);
  assert.deepEqual(achadosLista(tipo, "e2e/tests/mobile-erro-listas.spec.ts").map((a) => a.linha), [1]);
  assert.deepEqual(achadosLista(tipo, "e2e/tests/mobile-sair-sem-salvar.spec.ts"), []);
  assert.deepEqual(achadosLista(`type CasoDeErro = {\n};`, "e2e/tests/mobile-erro-listas.spec.ts"), []);
});

test("o marcador `// roteiro:erro-lista:ok motivo` libera; sem motivo não vale; o dono fica fora", () => {
  assert.deepEqual(achadosLista(`for (const c of CASOS) {\n  // roteiro:erro-lista:ok detalhe: 500 e depois 404\n  await falharLista(page, c.api, 1);\n}`), []);
  assert.equal(achadosLista(`for (const c of CASOS) {\n  // roteiro:erro-lista:ok\n  await falharLista(page, c.api, 1);\n}`).length, 1);
  const uso = usoDasFontes(regras, [{ caminho: "e2e/tests/helpers/erro-lista.ts", fonte: LACO_ANTIGO }, { caminho: "e2e/tests/a.spec.ts", fonte: LACO_ANTIGO }]);
  assert.deepEqual(Object.keys(uso), ["erro-lista\te2e/tests/a.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[erro-lista\] e2e\/tests\/a\.spec\.ts: linha 3.*conferirErroDeLista/);
});

// ---- TEST-65: a regra `campo-pedido` (os passos do pedido do Modo vendedor moram em helpers/pedido-passos.ts) ----

test("a regra `campo-pedido` vem carregada, com o helper como dono e sem teto", () => {
  assert.ok(campoPedido);
  assert.deepEqual(campoPedido.donos, ["e2e/tests/helpers/pedido-passos.ts"]);
  assert.deepEqual(campoPedido.teto, {});
});

test("declarar `adicionar`, `montar`, `cta` ou `semCusto` num spec `mobile-campo-*` reprova, na linha da declaração", () => {
  assert.deepEqual(achadosCampo(`async function adicionar(p: Page, nome: string) {\n}`).map((a) => a.linha), [1]);
  assert.deepEqual(achadosCampo(`\nfunction montar(p, c, x) {\n}`).map((a) => a.linha), [2]);
  assert.deepEqual(achadosCampo(`const cta = (p: Page) => p.getByTestId("campo-passo-cta");`).map((a) => a.linha), [1]);
  assert.deepEqual(achadosCampo(`const semCusto = async (p: Page) => expect(1).toBe(1);`).map((a) => a.linha), [1]);
  assert.deepEqual(achadosCampo(`let cta = null;`).map((a) => a.linha), [1]);
  assert.equal(achadosCampo(`const x = 1;\nasync function adicionar(p) {}\nconst cta = () => 1;`, "e2e/tests/mobile-campo-offline-venda.spec.ts").length, 2);
});

test("o que o spec mantém de propósito (outros nomes, chamadas, comentários, outros specs) não reprova", () => {
  assert.deepEqual(achadosCampo(`async function salvar(p, c) {}\nasync function clienteDoCache(p, n) {}\nasync function pedidoProntoComFrase(p, c, x) {}`), []);
  assert.deepEqual(achadosCampo(`await adicionarAoPedido(p, n);\nawait montarPedido(p, c, x);\nawait expect(ctaDoPasso(p)).toBeVisible();`), []);
  assert.deepEqual(achadosCampo(`const ctaDoPasso2 = 1;\nconst semCustoX = 2;`), []);
  assert.deepEqual(achadosCampo(`test("x", async () => {\n  const cta = page.getByTestId("campo-passo-cta");\n  async function adicionar(p) {}\n});`), []); // dentro de um teste: outro roteiro
  assert.deepEqual(achadosCampo(`// async function montar(p) {}\n/* const cta = 1; */`), []);
  assert.deepEqual(achadosCampo(`async function adicionar(p) {}`, "e2e/tests/vendas.spec.ts"), []);
  assert.deepEqual(achadosCampo(`async function adicionar(p) {}`, "e2e/tests/helpers/pedido-passos.ts"), []);
});

test("o marcador `// roteiro:campo-pedido:ok motivo` libera; sem motivo não vale; o dono fica fora", () => {
  assert.deepEqual(achadosCampo(`// roteiro:campo-pedido:ok este roteiro soma pelo atalho\nasync function adicionar(p) {}`), []);
  assert.equal(achadosCampo(`// roteiro:campo-pedido:ok\nasync function adicionar(p) {}`).length, 1);
  const decl = `async function montar(p, c, x) {}`;
  const uso = usoDasFontes(regras, [{ caminho: "e2e/tests/helpers/pedido-passos.ts", fonte: decl }, { caminho: "e2e/tests/mobile-campo-a.spec.ts", fonte: decl }]);
  assert.deepEqual(Object.keys(uso), ["campo-pedido\te2e/tests/mobile-campo-a.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[campo-pedido\] e2e\/tests\/mobile-campo-a\.spec\.ts: linha 1.*montarPedido/);
});

test("uma regra nova solta na pasta é carregada e conferida sem editar o corredor", async () => {
  const pasta = mkdtempSync(join(tmpdir(), "roteiros-"));
  try {
    const varredor = pathToFileURL(new URL("./lib/varredor.mjs", import.meta.url).pathname).href;
    writeFileSync(join(pasta, "porta.mjs"), `import { tira } from "${varredor}";\nexport const nome = "porta";\nexport const orientacao = "Use abrirPorta().";\nexport function analisar(fonte) {\n  return tira(fonte).split("\\n").flatMap((l, i) => (/\\bPORTA_FIXA\\b/.test(l) ? [{ linha: i + 1, trecho: l.trim() }] : []));\n}\n`);
    writeFileSync(join(pasta, "porta.teto.json"), JSON.stringify({ "e2e/tests/velho.spec.ts": { max: 1, motivo: "teste" } }));
    const todas = await carregarRegras(pasta);
    assert.deepEqual(todas.map((r) => r.nome), ["porta"]);
    const uso = usoDasFontes(todas, [{ caminho: "e2e/tests/velho.spec.ts", fonte: "const p = PORTA_FIXA;" }, { caminho: "e2e/tests/novo.spec.ts", fonte: "const p = PORTA_FIXA;\n// roteiro:porta:ok porque sim\nconst q = PORTA_FIXA;" }]);
    const { erros } = conferir(todas, uso);
    assert.equal(erros.length, 1);
    assert.match(erros[0], /\[porta\] e2e\/tests\/novo\.spec\.ts: linha 1.*Use abrirPorta\(\)/);
  } finally {
    rmSync(pasta, { recursive: true, force: true });
  }
});

test("regra sem `nome` ou sem `analisar` falha ao carregar", async () => {
  const pasta = mkdtempSync(join(tmpdir(), "roteiros-"));
  try {
    writeFileSync(join(pasta, "torta.mjs"), `export const nome = "torta";\n`);
    await assert.rejects(carregarRegras(pasta), /precisa exportar/);
  } finally {
    rmSync(pasta, { recursive: true, force: true });
  }
});

test("no repositório de verdade: nenhum spec gera certificado nem repete o laço do erro de lista à mão", () => {
  const saida = execFileSync("node", [new URL("./check-specs-roteiros.mjs", import.meta.url).pathname], { encoding: "utf8" });
  assert.match(saida, /check-specs-roteiros: ok/);
});

// ---- TEST-66: a regra `cartoes` (o anexo do extrato e o código do estabelecimento moram em helpers/cartoes.ts) ----

const cartoes = regras.find((r) => r.nome === "cartoes");
const achadosCartoes = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(cartoes, fonte, caminho);
const ANEXO_A_MAO = `await page.getByTestId("cartoes-importar").click();
await page.getByTestId("cartoes-arquivo").setInputFiles({ name: "a.TXT", mimeType: "text/plain", buffer });
await page.getByTestId("cartoes-enviar").click();`;

test("a regra `cartoes` vem carregada, com o helper como dono e sem teto", () => {
  assert.ok(cartoes);
  assert.deepEqual(cartoes.donos, ["e2e/tests/helpers/cartoes.ts"]);
  assert.deepEqual(cartoes.teto, {});
});

test("`cartoes-arquivo` com setInputFiles e `cartoes-cfg-codigo` num spec reprovam, na linha certa", () => {
  assert.deepEqual(achadosCartoes(ANEXO_A_MAO).map((a) => a.linha), [2]);
  assert.deepEqual(achadosCartoes(`await page.getByTestId("cartoes-cfg-codigo").fill("1");`, "e2e/tests/mobile-cartoes-nova.spec.ts").map((a) => a.linha), [1]);
  assert.deepEqual(achadosCartoes(`await page\n  .getByTestId( 'cartoes-arquivo' )\n  .setInputFiles(x);`).map((a) => a.linha), [2]);
});

test("o helper, a leitura do resultado e outros testids de `cartoes-` não reprovam", () => {
  assert.deepEqual(achadosCartoes(`await importarExtrato(page, { nome: "a.TXT", buffer });\nawait configurarEstabelecimento(page, "1");`), []);
  assert.deepEqual(achadosCartoes(`await expect(page.getByTestId("cartoes-arquivo")).toBeVisible();`), []);
  assert.deepEqual(achadosCartoes(`await page.getByTestId("cartoes-cfg-conta").selectOption({ index: 1 });\nawait page.getByTestId("cartoes-importar").click();`), []);
  assert.deepEqual(achadosCartoes(`// await page.getByTestId("cartoes-arquivo").setInputFiles(x);`), []);
});

test("o marcador `// roteiro:cartoes:ok motivo` libera (a Stone importa XML); sem motivo não vale; o dono fica fora", () => {
  assert.deepEqual(achadosCartoes(`// roteiro:cartoes:ok importa XML, outro formato\nawait page.getByTestId("cartoes-arquivo").setInputFiles(x);`), []);
  assert.equal(achadosCartoes(`// roteiro:cartoes:ok\nawait page.getByTestId("cartoes-arquivo").setInputFiles(x);`).length, 1);
  const uso = usoDasFontes(regras, [{ caminho: "e2e/tests/helpers/cartoes.ts", fonte: ANEXO_A_MAO }, { caminho: "e2e/tests/mobile-cartoes-nova.spec.ts", fonte: ANEXO_A_MAO }]);
  assert.deepEqual(Object.keys(uso), ["cartoes\te2e/tests/mobile-cartoes-nova.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[cartoes\] e2e\/tests\/mobile-cartoes-nova\.spec\.ts: linha 2.*importarExtrato/);
});

// ---- TEST-63: a regra `financeiro-base` (o plano padrão, a forma «Boleto» e a primeira conta moram em helpers/financeiro-api.ts) ----

const financeiroBase = regras.find((r) => r.nome === "financeiro-base");
const achadosFin = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(financeiroBase, fonte, caminho);
const LE_CONTAS = `const contas = (await get("/financeiro/contas-bancarias")).items;\n`;

test("a regra `financeiro-base` vem carregada, com o helper como dono e sem teto (TEST-64 zerou)", () => {
  assert.ok(financeiroBase);
  assert.deepEqual(financeiroBase.donos, ["e2e/tests/helpers/financeiro-api.ts"]);
  assert.deepEqual(financeiroBase.teto, {});
});

test("o plano padrão à mão reprova, nos três códigos e nas duas aspas", () => {
  for (const c of ["2.1.1", "1.1.1", "1.1.16"]) assert.deepEqual(achadosFin(`const r = plano.find((p) => p.codigo === "${c}")!.id;`).map((a) => a.linha), [1]);
  assert.equal(achadosFin(`const r = planos.find((p: { codigo: string }) => p.codigo === '2.1.1').id;`).length, 1);
  assert.deepEqual(achadosFin(`const r = plano.find((p) => p.codigo === "1.1.4")!.id;`), []);
  assert.deepEqual(achadosFin(`const p = (codigo: string) => plano.find((x) => x.codigo === codigo)!.id;`), []);
});

test("a forma «boleto» à mão reprova; outro tipo passa", () => {
  assert.deepEqual(achadosFin(`const x = 1;\nconst b = formas.find((f) => f.tipo === "boleto")!.id;`).map((a) => a.linha), [2]);
  assert.deepEqual(achadosFin(`const d = formas.find((f) => f.tipo === "dinheiro")!.id;`), []);
});

test("a primeira conta da lista reprova nas formas da resposta; saldo e lista de lançamentos chamada «contas» passam", () => {
  for (const uso of ["contas[0].id", "contas.items[0].id", "(contas.items ?? contas)[0].id"]) assert.equal(achadosFin(LE_CONTAS + `x({ conta_bancaria_id: ${uso} });`).length, 1, uso);
  assert.equal(achadosFin(`const c = (await lista("/financeiro/contas-bancarias"))[0]!.id;`).length, 1);
  assert.deepEqual(achadosFin(LE_CONTAS + `expect(contas.items[0].saldo).toBe("1.00");`), []);
  assert.deepEqual(achadosFin(`const contas = (await get("/financeiro/contas-a-receber?origem=venda")).items;\nawait post(\`/x/\${contas[0].id}/baixas\`, {});`), []);
});

test("o helper importado e o comentário não reprovam", () => {
  assert.deepEqual(achadosFin(`const p = await planoDeContas(api, "receita");\nconst f = await formaDePagamento(api, "boleto");\nconst c = await contaBancaria(api);`), []);
  assert.deepEqual(achadosFin(`// plano.find((p) => p.codigo === "2.1.1")\n/* f.tipo === "boleto" */ const a = 1;`), []);
});

test("o marcador `// roteiro:financeiro-base:ok motivo` libera na linha ou na de cima; sem motivo não vale; o dono fica fora", () => {
  const achado = `const b = formas.find((f) => f.tipo === "boleto")!;`;
  assert.deepEqual(achadosFin(`${achado} // roteiro:financeiro-base:ok confere o emite_boleto da forma`), []);
  assert.deepEqual(achadosFin(`// roteiro:financeiro-base:ok confere o emite_boleto da forma\n${achado}`), []);
  assert.equal(achadosFin(`// roteiro:financeiro-base:ok\n${achado}`).length, 1);
  assert.equal(achadosFin(`${achado} // roteiro:financeiro-base:ok  `).length, 1);
  const uso = usoDasFontes(regras, [{ caminho: "e2e/tests/helpers/financeiro-api.ts", fonte: achado }, { caminho: "e2e/tests/mobile-nova.spec.ts", fonte: achado }]);
  assert.deepEqual(Object.keys(uso), ["financeiro-base\te2e/tests/mobile-nova.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[financeiro-base\] e2e\/tests\/mobile-nova\.spec\.ts: linha 1.*planoDeContas/);
});

// ---- TEST-68: a regra `senha` (a senha padrão dos E2E mora em helpers/empresa.ts; teto zero) ----

const senhaRegra = regras.find((r) => r.nome === "senha");
const achadosSenha = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(senhaRegra, fonte, caminho);

test("a regra `senha` vem carregada, com helpers/empresa.ts como dono e sem teto", () => {
  assert.ok(senhaRegra);
  assert.deepEqual(senhaRegra.donos, ["e2e/tests/helpers/empresa.ts"]);
  assert.deepEqual(senhaRegra.teto, {});
});

test("a declaração `const SENHA`/`const senha` e o literal solto reprovam, na linha certa e com qualquer aspas", () => {
  assert.deepEqual(achadosSenha(`import { x } from "y";\nconst SENHA = "senha-e2e-123";`).map((a) => a.linha), [2]);
  assert.deepEqual(achadosSenha(`test("a", async () => {\n    const senha = "senha-e2e-123";\n});`).map((a) => a.linha), [2]);
  assert.deepEqual(achadosSenha(`const login = await page.request.post("/v1/auth/login", { data: { email, senha: "senha-e2e-123" } });`).map((a) => a.linha), [1]);
  assert.equal(achadosSenha(`await page.getByLabel("Senha").fill('senha-e2e-123');`).length, 1);
  assert.equal(achadosSenha("const s = `senha-e2e-123`;").length, 1);
});

test("o SENHA importado, outra senha e o comentário não reprovam", () => {
  assert.deepEqual(achadosSenha(`import { SENHA } from "./helpers/empresa";\nawait x.post("/v1/auth/login", { data: { email, senha: SENHA } });`), []);
  assert.deepEqual(achadosSenha(`const NOVA = "senha-nova-e2e-456";\nconst curta = "senha-e2e-1234";`), []);
  assert.deepEqual(achadosSenha(`// const SENHA = "senha-e2e-123";\n/* senha: "senha-e2e-123" */ const a = 1;`), []);
});

test("o marcador `// roteiro:senha:ok motivo` libera na linha ou na de cima; sem motivo não vale; o dono fica fora", () => {
  const achado = `await x.post("/v1/auth/login", { data: { email, senha: "senha-e2e-123" } });`;
  assert.deepEqual(achadosSenha(`${achado} // roteiro:senha:ok confere a senha antiga depois de trocar`), []);
  assert.deepEqual(achadosSenha(`// roteiro:senha:ok confere a senha antiga depois de trocar\n${achado}`), []);
  assert.equal(achadosSenha(`// roteiro:senha:ok\n${achado}`).length, 1);
  assert.equal(achadosSenha(`${achado} // roteiro:senha:ok  `).length, 1);
  const uso = usoDasFontes(regras, [{ caminho: "e2e/tests/helpers/empresa.ts", fonte: `export const SENHA = "senha-e2e-123";` }, { caminho: "e2e/tests/mobile-nova.spec.ts", fonte: achado }, { caminho: "e2e/tests/helpers/outro.ts", fonte: `const s = "senha-e2e-123";` }]);
  assert.deepEqual(Object.keys(uso).sort(), ["senha\te2e/tests/helpers/outro.ts", "senha\te2e/tests/mobile-nova.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 2);
  assert.match(erros.find((e) => e.includes("mobile-nova")), /\[senha\] e2e\/tests\/mobile-nova\.spec\.ts: linha 1.*SENHA.*helpers\/empresa/);
});

// ---- TEST-69: a regra `contexto-perfil` (a janela, o toque e a escala do perfil moram em helpers/perfil.ts: `contextoDoPerfil`) ----

const contextoPerfil = regras.find((r) => r.nome === "contexto-perfil");
const achadosCtx = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(contextoPerfil, fonte, caminho);

test("a regra `contexto-perfil` vem carregada, com o helper como dono e sem teto", () => {
  assert.ok(contextoPerfil);
  assert.deepEqual(contextoPerfil.donos, ["e2e/tests/helpers/perfil.ts"]);
  assert.deepEqual(contextoPerfil.teto, {});
});

test("o `viewport:` copiado do perfil reprova nas formas de uma linha, com `?? padrão` e nas de várias linhas", () => {
  const linha = `const ctx = await browser.newContext({ baseURL: u.baseURL, viewport: u.viewport, hasTouch: u.hasTouch, isMobile: u.isMobile });`;
  assert.deepEqual(achadosCtx(`const x = 1;\n${linha}`).map((a) => a.linha), [2]);
  assert.equal(achadosCtx(`await browser.newContext({ viewport: u.viewport ?? { width: 1920, height: 1080 }, isMobile });`).length, 1);
  assert.equal(achadosCtx(`await browser.newContext({ viewport: use.viewport });`).length, 1);
  for (const info of ["info", "testInfo"]) {
    const varias = `await browser.newContext({\n  baseURL: ${info}.project.use.baseURL,\n  viewport: ${info}.project.use.viewport,\n  hasTouch: ${info}.project.use.hasTouch,\n});`;
    assert.deepEqual(achadosCtx(varias).map((a) => a.linha), [3], info);
  }
});

test("ler a largura, a janela escolhida pelo spec e o helper não reprovam", () => {
  assert.deepEqual(achadosCtx(`const largura = u.viewport?.width ?? 1280;\nawait page.setViewportSize({ width, height: u.viewport?.height ?? 1000 });`), []);
  assert.deepEqual(achadosCtx(`const p = await browser.newPage({ baseURL, viewport: tamanho, isMobile, hasTouch });\nawait browser.newContext({ viewport: { width: 1920, height: 1080 } });`), []);
  assert.deepEqual(achadosCtx(`const ctx = await contextoDoPerfil(browser, info, { baseURL: PWA, reducedMotion: "reduce" });`), []);
  assert.deepEqual(achadosCtx(`// viewport: u.viewport\n/* viewport: info.project.use.viewport */ const a = 1;`), []);
});

test("o marcador `// roteiro:contexto-perfil:ok motivo` libera na linha ou na de cima; sem motivo não vale; o dono fica fora", () => {
  const achado = `const ctx = await browser.newContext({ viewport: u.viewport });`;
  assert.deepEqual(achadosCtx(`${achado} // roteiro:contexto-perfil:ok troca a janela de propósito`), []);
  assert.deepEqual(achadosCtx(`// roteiro:contexto-perfil:ok troca a janela de propósito\n${achado}`), []);
  assert.equal(achadosCtx(`// roteiro:contexto-perfil:ok\n${achado}`).length, 1);
  assert.equal(achadosCtx(`${achado} // roteiro:contexto-perfil:ok  `).length, 1);
  const uso = usoDasFontes(regras, [{ caminho: "e2e/tests/helpers/perfil.ts", fonte: achado }, { caminho: "e2e/tests/mobile-nova.spec.ts", fonte: achado }]);
  assert.deepEqual(Object.keys(uso), ["contexto-perfil\te2e/tests/mobile-nova.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[contexto-perfil\] e2e\/tests\/mobile-nova\.spec\.ts: linha 1.*contextoDoPerfil/);
});

test("o spread do `use` do projeto no contexto novo reprova, de uma linha, em várias e com a janela escrita à mão (TEST-73)", () => {
  const um = `const c = await browser.newContext({ ...info.project.use });`;
  assert.deepEqual(achadosCtx(`const x = 1;\n${um}`).map((a) => a.linha), [2]);
  assert.equal(achadosCtx(`await browser.newContext({ ...projeto.use, ...janelaDesktop(testInfo) });`).length, 1);
  assert.equal(achadosCtx(`await browser.newContext({ ...projeto.use, ...(!projeto.use.hasTouch ? { viewport: { width: 1366, height: 768 } } : {}) });`).length, 1);
  assert.equal(achadosCtx(`await browser.newContext({ ...testInfo.project.use, locale: "pt-BR" });`).length, 1);
  assert.equal(achadosCtx(`await browser.newContext({ ...use });`).length, 1);
  assert.deepEqual(achadosCtx(`const ctx = await browser.newContext({\n    ...info.project.use,\n    ...(hasTouch ? {} : { viewport: { width: 1366, height: 850 } }),\n  });`).map((a) => a.linha), [1]);
  assert.deepEqual(achadosCtx(`await a.newContext({ ...info.project.use });\nawait b.newContext({ ...projeto.use });`).map((a) => a.linha), [1, 2]);
});

test("contexto do helper, spread de outro objeto e `use` só lido não reprovam; o marcador libera o spread cru (TEST-73)", () => {
  assert.deepEqual(achadosCtx(`await contextoDoPerfil(browser, info, { desktop: true });\nawait contextoDoPerfil(browser, info, { viewportPadrao: { width: 1366, height: 850 } });`), []);
  assert.deepEqual(achadosCtx(`await browser.newContext({ ...opcoes, locale: "pt-BR" });\nconst toque = !!info.project.use.hasTouch;\nconst base = { ...info.project.use };`), []);
  assert.deepEqual(achadosCtx(`// roteiro:contexto-perfil:ok precisa do use cru\nawait browser.newContext({ ...info.project.use });`), []);
  assert.deepEqual(achadosCtx(`await browser.newContext({ ...info.project.use }); // roteiro:contexto-perfil:ok precisa do use cru`), []);
  assert.equal(achadosCtx(`// ...info.project.use\nconst s = "newContext({ ...info.project.use })";`).length, 0);
});

// ---- TEST-70: a regra `login` (entrar pela tela mora em helpers/empresa.ts: `entrar`; teto zero) ----

const loginRegra = regras.find((r) => r.nome === "login");
const achadosLogin = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(loginRegra, fonte, caminho);
const BLOCO_LOGIN = [`await page.goto("/login");`, `await page.getByLabel("E-mail").fill(email);`, `await page.getByLabel("Senha", { exact: true }).fill(SENHA);`, `await page.getByRole("button", { name: "Entrar", exact: true }).click();`];

test("a regra `login` vem carregada, com helpers/empresa.ts como dono e sem teto", () => {
  assert.ok(loginRegra);
  assert.deepEqual(loginRegra.donos, ["e2e/tests/helpers/empresa.ts"]);
  assert.deepEqual(loginRegra.teto, {});
});

test("o roteiro das 4 linhas reprova no clique, com ou sem `exact`, em qualquer nome de página e com a ordem trocada", () => {
  assert.deepEqual(achadosLogin(`const x = 1;\n${BLOCO_LOGIN.join("\n")}`).map((a) => a.linha), [5]);
  assert.equal(achadosLogin(BLOCO_LOGIN.join("\n").replace(', { exact: true }', "").replace(', exact: true', "")).length, 1);
  assert.equal(achadosLogin(BLOCO_LOGIN.join("\n").replaceAll("page", "pagePrep")).length, 1);
  assert.equal(achadosLogin([BLOCO_LOGIN[0], BLOCO_LOGIN[2], BLOCO_LOGIN[1], BLOCO_LOGIN[3]].join("\n")).length, 1);
  assert.equal(achadosLogin(BLOCO_LOGIN.join("\n") + "\n" + BLOCO_LOGIN.join("\n")).length, 2);
});

test("o clique solto, o `toBeVisible`, o link, o OAuth e o roteiro longe demais (mais de 8 linhas) não reprovam; comentário não conta", () => {
  assert.deepEqual(achadosLogin(`await page.goto("/login");\nawait expect(page.getByRole("button", { name: "Entrar" })).toBeVisible();`), []);
  assert.deepEqual(achadosLogin(`await page.getByRole("link", { name: "Entrar" }).click();\nawait page.getByLabel("Senha").fill(NOVA);\nawait page.getByRole("button", { name: "Entrar", exact: true }).click();`), []);
  assert.deepEqual(achadosLogin(`await page.goto(api + "/oauth/authorize?" + q);\nawait page.getByLabel("Senha").fill(senha);\nawait page.getByRole("button", { name: "Entrar", exact: true }).click();`), []);
  const longe = [BLOCO_LOGIN[0], BLOCO_LOGIN[1], BLOCO_LOGIN[2], ...Array(7).fill("await x();"), BLOCO_LOGIN[3]].join("\n");
  assert.deepEqual(achadosLogin(longe), []);
  assert.deepEqual(achadosLogin(BLOCO_LOGIN.map((l) => `// ${l}`).join("\n")), []);
  assert.deepEqual(achadosLogin(`await entrar(page, email, { exato: true, aguardarSaida: true });`), []);
});

test("o botão «Entrar» por regex (`/entrar/i`, `/Entrar/`) também reprova com o roteiro à volta (TEST-73)", () => {
  const ir = `await p.goto("/login");`, mail = `await p.getByLabel("E-mail").fill(email);`, senha = `await p.getByLabel("Senha").fill(SENHA);`;
  assert.deepEqual(achadosLogin([ir, mail, senha, `await p.getByRole("button", { name: /entrar/i }).click();`].join("\n")).map((a) => a.linha), [4]);
  assert.equal(achadosLogin([ir, mail, senha, `await p.getByRole("button", { name: /Entrar/ }).click();`].join("\n")).length, 1);
  assert.deepEqual(achadosLogin([ir, `await expect(p.getByRole("button", { name: /entrar/i })).toBeVisible();`].join("\n")), []);
});

test("o marcador `// roteiro:login:ok motivo` libera na linha do clique ou na de cima; sem motivo não vale; o dono fica fora", () => {
  const [ir, mail, senha, clique] = BLOCO_LOGIN;
  assert.deepEqual(achadosLogin([ir, mail, senha, `${clique} // roteiro:login:ok testa a senha errada`].join("\n")), []);
  assert.deepEqual(achadosLogin([ir, mail, senha, `// roteiro:login:ok testa a senha errada`, clique].join("\n")), []);
  assert.equal(achadosLogin([ir, mail, senha, `// roteiro:login:ok`, clique].join("\n")).length, 1);
  assert.equal(achadosLogin([ir, mail, senha, `${clique} // roteiro:login:ok  `].join("\n")).length, 1);
  const fonte = BLOCO_LOGIN.join("\n");
  const uso = usoDasFontes(regras, [{ caminho: "e2e/tests/helpers/empresa.ts", fonte }, { caminho: "e2e/tests/mobile-nova.spec.ts", fonte }]);
  assert.deepEqual(Object.keys(uso), ["login\te2e/tests/mobile-nova.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[login\] e2e\/tests\/mobile-nova\.spec\.ts: linha 4.*entrar\(/);
});

// ---- TEST-71: a regra `arquivos` (ler arquivo do repositório mora em helpers/arquivos.ts; teto zero) ----

const arquivosRegra = regras.find((r) => r.nome === "arquivos");
const achadosArq = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(arquivosRegra, fonte, caminho);

test("a regra `arquivos` vem carregada, com arquivos.ts como único dono e sem teto", () => {
  assert.ok(arquivosRegra);
  assert.deepEqual(arquivosRegra.donos, ["e2e/tests/helpers/arquivos.ts"]);
  assert.deepEqual(arquivosRegra.teto, {});
});

test("`new URL(…, import.meta.url)` e `readFileSync(\"../…\")` reprovam, na linha certa e com qualquer aspas", () => {
  assert.deepEqual(achadosArq(`const x = 1;\nconst p = fileURLToPath(new URL("../../fixtures/a.crt", import.meta.url));`).map((a) => a.linha), [2]);
  assert.equal(achadosArq("readFileSync(new URL(`../../../api/x/${nome}`, import.meta.url));").length, 1);
  assert.deepEqual(achadosArq(`const linhas = readFileSync(\`../apps/web/src/pages/\${arquivo}\`, "utf8").split("\\n");`).map((a) => a.linha), [1]);
  assert.equal(achadosArq(`readFileSync('../apps/web/src/x.tsx', "utf8");`).length, 1);
  assert.equal(achadosArq(`readFileSync( "../apps/web/src/x.tsx", "utf8");`).length, 1);
});

test("o helper importado, outro `new URL`, `readFileSync` de caminho absoluto e o comentário não reprovam", () => {
  assert.deepEqual(achadosArq(`import { lerDoRepo, lerDownload } from "./helpers/arquivos";\nconst t = lerDoRepo("apps", "web", "x.tsx");\nconst c = await lerDownload(download, "utf8");`), []);
  assert.deepEqual(achadosArq(`const u = new URL("/v1/x", base);\nconst v = new URL(page.url());`), []);
  assert.deepEqual(achadosArq(`readFileSync(caminho, "utf8");\nreadFileSync(join(pasta, "a.txt"));`), []);
  assert.deepEqual(achadosArq(`// new URL("../x", import.meta.url)\n/* readFileSync("../x") */ const a = 1;`), []);
});

test("o marcador `// roteiro:arquivos:ok motivo` libera na linha ou na de cima; sem motivo não vale; o dono fica fora", () => {
  const achado = `const t = readFileSync("../apps/web/src/x.tsx", "utf8");`;
  assert.deepEqual(achadosArq(`${achado} // roteiro:arquivos:ok lê o arquivo que o próprio teste acabou de gerar`), []);
  assert.deepEqual(achadosArq(`// roteiro:arquivos:ok lê o arquivo que o próprio teste acabou de gerar\n${achado}`), []);
  assert.equal(achadosArq(`// roteiro:arquivos:ok\n${achado}`).length, 1);
  assert.equal(achadosArq(`${achado} // roteiro:arquivos:ok  `).length, 1);
  const uso = usoDasFontes(regras, [
    { caminho: "e2e/tests/helpers/arquivos.ts", fonte: `new URL("../../../x", import.meta.url);` },
    { caminho: "e2e/tests/mobile-nova.spec.ts", fonte: achado },
  ]);
  assert.deepEqual(Object.keys(uso), ["arquivos\te2e/tests/mobile-nova.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[arquivos\] e2e\/tests\/mobile-nova\.spec\.ts: linha 1.*caminhoDoRepo.*helpers\/arquivos/);
});

test("o download lido à mão (`readFile(await dl.path())`, com `!` ou em duas linhas) reprova; o `// roteiro:arquivos:ok motivo` libera", () => {
  assert.deepEqual(achadosArq(`const x = 1;\nconst t = readFileSync((await dl.path())!, "utf8");`).map((a) => a.linha), [2]);
  assert.equal(achadosArq(`expect((await readFile((await download.path())!)).subarray(0, 5).toString()).toBe("%PDF-");`).length, 1);
  assert.deepEqual(achadosArq(`const arquivo = await (await baixar).path();\nconst csv = readFileSync(arquivo!, "utf8");`).map((a) => a.linha), [1]);
  assert.deepEqual(achadosArq(`// roteiro:arquivos:ok confere o nome do arquivo temporário do Playwright\nconst caminho = await download.path();`), []);
  assert.deepEqual(achadosArq(`const csv = await lerDownload(download, "utf8"); // o helper não reprova`), []);
});

// ---- TEST-74: a regra `config-fiscal` (o corpo da configuração fiscal da loja mora em helpers/nfse.ts: `configFiscal`; teto zero) ----

const configFiscalRegra = regras.find((r) => r.nome === "config-fiscal");
const achadosCfgFiscal = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(configFiscalRegra, fonte, caminho);
const ENDERECO_A_MAO = `  cep: "01001000", logradouro: "Rua do Comércio", numero: "100", complemento: "", bairro: "Centro", cidade: "São Paulo", uf: "SP", codigo_municipio: "3550308",`;

test("a regra `config-fiscal` vem carregada, com helpers/nfse.ts como dono e sem teto", () => {
  assert.ok(configFiscalRegra);
  assert.deepEqual(configFiscalRegra.donos, ["e2e/tests/helpers/nfse.ts"]);
  assert.deepEqual(configFiscalRegra.teto, {});
});

test("o endereço da loja escrito à mão reprova, na linha certa, em uma linha, em várias e com qualquer aspas", () => {
  assert.deepEqual(achadosCfgFiscal(`const configFiscal = {\n${ENDERECO_A_MAO}\n};`).map((a) => a.linha), [2]);
  assert.deepEqual(achadosCfgFiscal(`const endereco = { cep: "01001000", logradouro: "Rua do Comércio", numero: "100" };`).map((a) => a.linha), [1]);
  assert.equal(achadosCfgFiscal(`{\n  logradouro: "Rua do Comércio",\n  numero: "100",\n}`).length, 1);
  assert.equal(achadosCfgFiscal(`const e = { logradouro:'Rua do Comércio' };`).length, 1);
  assert.equal(achadosCfgFiscal("const e = { logradouro: `Rua do Comércio` };").length, 1);
  assert.equal(achadosCfgFiscal(`${ENDERECO_A_MAO}\n${ENDERECO_A_MAO}`).length, 2);
});

test("o helper, o destinatário de outra rua, outro logradouro e o comentário não reprovam", () => {
  assert.deepEqual(achadosCfgFiscal(`import { configFiscal, enderecoFiscal } from "./helpers/nfse";\nawait api.put("/fiscal/config", configFiscal("A Ltda", "A"));\nconst d = { ...enderecoFiscal, documento: "1" };`), []);
  assert.deepEqual(achadosCfgFiscal(`const destino = { logradouro: "Avenida Paulista", numero: "1000" };`), []);
  assert.deepEqual(achadosCfgFiscal(`const x = { logradouro: "Rua do Comércio Velho" };\nconst y = { logradouro: "Rua do Comercio" };`), []);
  assert.deepEqual(achadosCfgFiscal(`// logradouro: "Rua do Comércio"\n/* { logradouro: "Rua do Comércio" } */ const a = 1;`), []);
});

test("o marcador `// roteiro:config-fiscal:ok motivo` libera na linha ou na de cima; sem motivo não vale; o dono fica fora", () => {
  const achado = `const e = { logradouro: "Rua do Comércio", numero: "100" };`;
  assert.deepEqual(achadosCfgFiscal(`${achado} // roteiro:config-fiscal:ok o corpo não tem o campo da nfe`), []);
  assert.deepEqual(achadosCfgFiscal(`// roteiro:config-fiscal:ok o corpo não tem o campo da nfe\n${achado}`), []);
  assert.equal(achadosCfgFiscal(`// roteiro:config-fiscal:ok\n${achado}`).length, 1);
  assert.equal(achadosCfgFiscal(`${achado} // roteiro:config-fiscal:ok  `).length, 1);
  assert.equal(achadosCfgFiscal(`// roteiro:config-fiscal:ok motivo\n\n${achado}`).length, 1);
  const uso = usoDasFontes(regras, [{ caminho: "e2e/tests/helpers/nfse.ts", fonte: ENDERECO_A_MAO }, { caminho: "e2e/tests/mobile-nova.spec.ts", fonte: ENDERECO_A_MAO }]);
  assert.deepEqual(Object.keys(uso), ["config-fiscal\te2e/tests/mobile-nova.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[config-fiscal\] e2e\/tests\/mobile-nova\.spec\.ts: linha 1.*configFiscal.*helpers\/nfse/);
});

// ---- TEST-87: a regra `config-nfse` (a configuração fictícia da NFS-e e a série da rodada moram em helpers/nfse.ts: `configNfse`, `serieDaRodada`; teto zero) ----

const configNfseRegra = regras.find((r) => r.nome === "config-nfse");
const achadosCfgNfse = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(configNfseRegra, fonte, caminho);
const PUT_A_MAO = `await put("/fiscal/nfse/config", { ambiente: 2, serie: 100 + Math.floor(Math.random() * 80000), ultimo: 0, regime: "sn", regime_especial: 0, apuracao: 1, natureza: "tributacao_municipio", info_complementar: "", im: "123456" });`;

test("a regra `config-nfse` vem carregada, com helpers/nfse.ts como dono e sem teto", () => {
  assert.ok(configNfseRegra);
  assert.deepEqual(configNfseRegra.donos, ["e2e/tests/helpers/nfse.ts"]);
  assert.deepEqual(configNfseRegra.teto, {});
});

test("a série ao acaso e a natureza da NFS-e escritas à mão reprovam, na linha certa, com qualquer aspas e espaçamento", () => {
  assert.deepEqual(achadosCfgNfse(`const x = 1;
${PUT_A_MAO}`).map((a) => a.linha), [2]);
  assert.deepEqual(achadosCfgNfse(`const SERIE = String(100 + Math.floor(Math.random() * 80000));`).map((a) => a.linha), [1]);
  assert.equal(achadosCfgNfse(`const s = 100 + Math.floor(Math.random()*80000);`).length, 1);
  assert.equal(achadosCfgNfse(`const c = {\n  natureza: "tributacao_municipio",\n};`).length, 1);
  assert.equal(achadosCfgNfse(`const c = { natureza:'tributacao_municipio' };`).length, 1);
  assert.equal(achadosCfgNfse(`${PUT_A_MAO}\n${PUT_A_MAO}`).length, 2);
});

test("o helper, outro intervalo, outra natureza e o comentário não reprovam", () => {
  assert.deepEqual(achadosCfgNfse(`import { configNfse, serieDaRodada } from "./helpers/nfse";\nawait put("/fiscal/nfse/config", configNfse({ ibscbsModo: "emitir" }));\nconst SERIE = String(serieDaRodada());`), []);
  assert.deepEqual(achadosCfgNfse(`const cnpj = String(Math.floor(Math.random() * 1e8));\nconst n = Math.floor(Math.random() * 800000);`), []);
  assert.deepEqual(achadosCfgNfse(`const c = { natureza: "isenta" };\nconst d = { natureza: "tributacao_municipio_x" };`), []);
  assert.deepEqual(achadosCfgNfse(`// natureza: "tributacao_municipio" e Math.random() * 80000\n/* natureza: "tributacao_municipio" */ const a = 1;`), []);
});

test("o marcador `// roteiro:config-nfse:ok motivo` libera na linha ou na de cima; sem motivo não vale; o dono fica fora", () => {
  const achado = `const c = { natureza: "tributacao_municipio" };`;
  assert.deepEqual(achadosCfgNfse(`${achado} // roteiro:config-nfse:ok o corpo não leva o im`), []);
  assert.deepEqual(achadosCfgNfse(`// roteiro:config-nfse:ok o corpo não leva o im\n${achado}`), []);
  assert.equal(achadosCfgNfse(`// roteiro:config-nfse:ok\n${achado}`).length, 1);
  assert.equal(achadosCfgNfse(`${achado} // roteiro:config-nfse:ok  `).length, 1);
  assert.equal(achadosCfgNfse(`// roteiro:config-nfse:ok motivo\n\n${achado}`).length, 1);
  const uso = usoDasFontes(regras, [{ caminho: "e2e/tests/helpers/nfse.ts", fonte: PUT_A_MAO }, { caminho: "e2e/tests/mobile-nova.spec.ts", fonte: PUT_A_MAO }]);
  assert.deepEqual(Object.keys(uso), ["config-nfse\te2e/tests/mobile-nova.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[config-nfse\] e2e\/tests\/mobile-nova\.spec\.ts: linha 1.*configNfse.*serieDaRodada.*helpers\/nfse/);
});

// ---- TEST-75: a regra `tema` (escrever data-theme no <html> mora em helpers/layout.ts: `aplicarTema`; teto zero) ----
const temaRegra = regras.find((r) => r.nome === "tema");
const achadosTema = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(temaRegra, fonte, caminho);

test("a regra `tema` vem carregada, com helpers/layout.ts como dono e sem teto", () => {
  assert.ok(temaRegra);
  assert.deepEqual(temaRegra.donos, ["e2e/tests/helpers/layout.ts"]);
  assert.deepEqual(temaRegra.teto, {});
});

test("a regra `tema` reprova as duas formas de escrever o tema à mão (e o `= valor` solto)", () => {
  assert.deepEqual(achadosTema(`await page.evaluate((t) => document.documentElement.setAttribute("data-theme", t), tema);`).map((a) => a.linha), [1]);
  assert.equal(achadosTema(`await page.evaluate((t) => document.documentElement.setAttribute('data-theme', t), tema);`).length, 1);
  assert.equal(achadosTema(`await page.evaluate((t) => { document.documentElement.dataset.theme = t; }, tema);`).length, 1);
  assert.equal(achadosTema(`await page.evaluate(() => { document.documentElement.dataset["theme"] = "light"; });`).length, 1);
  assert.deepEqual(achadosTema(`await a();\nawait page.evaluate((t) => { document.documentElement.dataset.theme = t; }, tema);`).map((a) => a.linha), [2]);
});

test("a regra `tema` deixa ler o tema, apagar o atributo, conferir o botão e usar o helper", () => {
  assert.deepEqual(achadosTema(`const tema = await page.evaluate(() => document.documentElement.dataset.theme);`), []);
  assert.deepEqual(achadosTema(`if (t === undefined) delete document.documentElement.dataset.theme;`), []);
  assert.deepEqual(achadosTema(`const igual = document.documentElement.dataset.theme === "dark";`), []);
  assert.deepEqual(achadosTema(`await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");`), []);
  assert.deepEqual(achadosTema(`await aplicarTema(page, tema);`), []);
  assert.deepEqual(achadosTema(`// document.documentElement.dataset.theme = t;`), []);
});

test("o marcador `// roteiro:tema:ok motivo` libera na linha ou na de cima; sem motivo não vale; o dono fica fora", () => {
  const escrita = `await page.evaluate((t) => { document.documentElement.dataset.theme = t; }, tema);`;
  assert.deepEqual(achadosTema(`${escrita} // roteiro:tema:ok testa o init script`), []);
  assert.deepEqual(achadosTema(`// roteiro:tema:ok aplica antes da página carregar\n${escrita}`), []);
  assert.equal(achadosTema(`// roteiro:tema:ok\n${escrita}`).length, 1);
  assert.equal(achadosTema(`${escrita} // roteiro:tema:ok  `).length, 1);
  const uso = usoDasFontes(regras, [{ caminho: "e2e/tests/helpers/layout.ts", fonte: escrita }, { caminho: "e2e/tests/mobile-nova.spec.ts", fonte: escrita }]);
  assert.deepEqual(Object.keys(uso), ["tema\te2e/tests/mobile-nova.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[tema\] e2e\/tests\/mobile-nova\.spec\.ts: linha 1.*aplicarTema/);
});

// ---- TEST-76: a regra `larguras` (o laço «largura × tema» mora em helpers/layout.ts: `emTodasAsLarguras`; teto só dos dois com passo entre a largura e os temas) ----
const largurasRegra = regras.find((r) => r.nome === "larguras");
const achadosLarguras = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(largurasRegra, fonte, caminho);
const LACO = (lista, { var: v = "width", tema = "tema", janela = "await page.setViewportSize({ width, height: 900 });" } = {}) =>
  `for (const ${v} of ${lista}) {\n  ${janela}\n  for (const ${tema} of ["light", "dark"]) {\n    await aplicarTema(page, ${tema});\n    await verifica(${v});\n  }\n}`;

test("a regra `larguras` vem carregada, com helpers/layout.ts como dono e o teto dos dois specs com passo entre a largura e os temas", () => {
  assert.ok(largurasRegra);
  assert.deepEqual(largurasRegra.donos, ["e2e/tests/helpers/layout.ts"]);
  assert.deepEqual(Object.keys(largurasRegra.teto).sort(), ["e2e/tests/mobile-formularios.spec.ts", "e2e/tests/mobile-vendas.spec.ts"]);
  for (const t of Object.values(largurasRegra.teto)) assert.ok(t.motivo.length > 20);
});

test("a regra `larguras` reprova os 3 formatos da lista: o literal do plano, o de 7 larguras e a constante local (e as variações)", () => {
  assert.deepEqual(achadosLarguras(LACO("[1920, 1366, 820, 1180, 390]")).map((a) => a.linha), [1]);
  assert.equal(achadosLarguras(LACO("[1920, 1366, 1180, 1024, 820, 390, 360]", { var: "largura", tema: "theme" })).length, 1);
  assert.equal(achadosLarguras(`const larguras = [1920, 1366];\n${LACO("larguras")}`).map((a) => a.linha)[0], 2);
  assert.equal(achadosLarguras(LACO("perfil(info).larguras", { janela: "if (!toque) await page.setViewportSize({ width, height: 900 });" })).length, 1);
  assert.equal(achadosLarguras(LACO("toque ? [tamanho.width] : [1366, 1920]", { janela: "await page.setViewportSize({ ...tamanho, width });" })).length, 1);
  assert.equal(achadosLarguras(LACO("medidas")).length, 1);
  assert.equal(achadosLarguras(LACO("[1920, 1366]").replace(/ /g, " ").replace("for (const", "for(const")).length, 1);
});

test("a regra `larguras` pega o laço de linha única (`for … for … {}`) e só o de dentro quando há laço de casos por fora", () => {
  const unico = `for (const width of [1920, 1366]) for (const theme of ['light', 'dark']) {\n  await page.setViewportSize({ width, height: 1080 });\n  await aplicarTema(page, theme);\n}`;
  assert.deepEqual(achadosLarguras(unico).map((a) => a.linha), [1]);
  const aninhado = `for (const id of casos) {\n  await page.goto(id);\n${LACO("[1920, 1366]")}\n}`;
  assert.deepEqual(achadosLarguras(aninhado).map((a) => a.linha), [3]);
});

test("a regra `larguras` deixa o laço do tema por fora, o que só mede, o que só troca a janela, o helper e o comentário", () => {
  const temaFora = `for (const tema of ["light", "dark"]) {\n  await aplicarTema(page, tema);\n  for (const width of [1920, 1366]) {\n    await page.setViewportSize({ width, height: 900 });\n    await verifica();\n  }\n}`;
  assert.deepEqual(achadosLarguras(temaFora), []);
  assert.deepEqual(achadosLarguras(`for (const t of TEMAS) {\n  await aplicarTema(page, t);\n  await page.setViewportSize({ width: 390, height: 900 });\n}`), []);
  assert.deepEqual(achadosLarguras(`for (const width of [1920, 1366]) {\n  await expect(caixa(width)).toBeVisible();\n  await aplicarTema(page, "dark");\n}`), []);
  assert.deepEqual(achadosLarguras(`for (const width of [1366, 820, 390]) {\n  await page.setViewportSize({ width, height: 1000 });\n  await semRolagemLateral(page);\n}`), []);
  assert.deepEqual(achadosLarguras(`await emTodasAsLarguras(page, async ({ width, tema }) => {\n  await verifica(width, tema);\n}, { larguras: [1920, 1366] });\nawait semEstouroEmTodas(page);`), []);
  assert.deepEqual(achadosLarguras(`// for (const width of [1920]) { setViewportSize(...); aplicarTema(...); }\nconst x = "for (const width of [1]) { page.setViewportSize(); aplicarTema() }";`), []);
});

test("o marcador `// roteiro:larguras:ok motivo` libera na linha do for ou na de cima; sem motivo não vale; o dono fica fora e o teto dos dois specs vale", () => {
  const laco = LACO("[1920, 1366]");
  assert.deepEqual(achadosLarguras(`// roteiro:larguras:ok o passo entre a largura e os temas roda uma vez por largura\n${laco}`), []);
  assert.deepEqual(achadosLarguras(laco.replace("{\n", "{ // roteiro:larguras:ok passo por largura\n")), []);
  assert.equal(achadosLarguras(`// roteiro:larguras:ok\n${laco}`).length, 1);
  assert.equal(achadosLarguras(`// roteiro:larguras:ok motivo\n\n${laco}`).length, 1);
  const uso = usoDasFontes(regras, [{ caminho: "e2e/tests/helpers/layout.ts", fonte: laco }, { caminho: "e2e/tests/mobile-nova.spec.ts", fonte: laco }, { caminho: "e2e/tests/mobile-vendas.spec.ts", fonte: laco }]);
  assert.deepEqual(Object.keys(uso).sort(), ["larguras\te2e/tests/mobile-nova.spec.ts", "larguras\te2e/tests/mobile-vendas.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[larguras\] e2e\/tests\/mobile-nova\.spec\.ts: linha 1.*emTodasAsLarguras.*helpers\/layout/);
});

test("`fimDoFor` do varredor: bloco, instrução única e `for` encadeados (o corpo é o do último)", async () => {
  const { fimDoFor } = await import("./lib/varredor.mjs");
  const a = "for (const x of [1]) { f({ a: 1 }); }\nfora();";
  assert.equal(a.slice(0, fimDoFor(a, 0) + 1), "for (const x of [1]) { f({ a: 1 }); }");
  const b = "for (const x of y) await f(x);\nfora();";
  assert.equal(b.slice(0, fimDoFor(b, 0) + 1), "for (const x of y) await f(x);");
  const c = "for (const x of y) for (const z of w) { g(z); }\nfora();";
  assert.equal(c.slice(0, fimDoFor(c, 0) + 1), "for (const x of y) for (const z of w) { g(z); }");
});

// ---- TEST-77: a regra `pagina-erros` (a vigia do `pageerror` mora em helpers/erros-pagina.ts; teto zero) ----
const paginaErrosRegra = regras.find((r) => r.nome === "pagina-erros");
const achadosPaginaErros = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(paginaErrosRegra, fonte, caminho);

test("a regra `pagina-erros` vem carregada, com helpers/erros-pagina.ts como dono e sem teto", () => {
  assert.ok(paginaErrosRegra);
  assert.deepEqual(paginaErrosRegra.donos, ["e2e/tests/helpers/erros-pagina.ts"]);
  assert.deepEqual(paginaErrosRegra.teto, {});
});

test("a regra `pagina-erros` reprova as formas de ouvir o pageerror à mão (on, once, addListener, aspas, outro nome de página)", () => {
  assert.deepEqual(achadosPaginaErros(`await a();\npage.on("pageerror", (e) => erros.push(e.message));`).map((a) => a.linha), [2]);
  assert.equal(achadosPaginaErros(`page.on('pageerror', (error) => erros.push(error.message));`).length, 1);
  assert.equal(achadosPaginaErros("page.on(`pageerror`, (e) => erros.push(`pageerror: ${e.message}`));").length, 1);
  assert.equal(achadosPaginaErros(`p.once("pageerror", (e) => erros.push(e.message));`).length, 1);
  assert.equal(achadosPaginaErros(`pg.addListener("pageerror", (e) => erros.push(e.message));`).length, 1);
  assert.equal(achadosPaginaErros(`page.on(\n  "pageerror",\n  (e) => erros.push(e.message),\n);`).length, 1);
  assert.equal(achadosPaginaErros(`page.on("pageerror", (e) => erros.push(e.message)); page.on("pageerror", () => {});`).length, 1); // uma vez por linha
});

test("a regra `pagina-erros` deixa usar o helper, esperar o evento e outros eventos", () => {
  assert.deepEqual(achadosPaginaErros(`const { page, erros } = await abrirPaginaVigiada(browser);\nawait fecharSemErros(page, erros);`), []);
  assert.deepEqual(achadosPaginaErros(`const { erros } = vigiarErrosDaPagina(page, { prefixo: "pageerror: " });`), []);
  assert.deepEqual(achadosPaginaErros(`const [erro] = await Promise.all([page.waitForEvent("pageerror"), page.click("a")]);`), []);
  assert.deepEqual(achadosPaginaErros(`page.on("console", (m) => m.type() === "error" && erros.push(m.text()));`), []);
  assert.deepEqual(achadosPaginaErros(`// page.on("pageerror", (e) => erros.push(e.message));`), []);
});

test("o marcador `// roteiro:pagina-erros:ok motivo` libera na linha ou na de cima; sem motivo não vale; o dono fica fora", () => {
  const ouve = `page.on("pageerror", (e) => erros.push(e.message));`;
  assert.deepEqual(achadosPaginaErros(`${ouve} // roteiro:pagina-erros:ok testa o relato do erro de JS`), []);
  assert.deepEqual(achadosPaginaErros(`// roteiro:pagina-erros:ok testa o relato do erro de JS\n${ouve}`), []);
  assert.equal(achadosPaginaErros(`// roteiro:pagina-erros:ok\n${ouve}`).length, 1);
  assert.equal(achadosPaginaErros(`${ouve} // roteiro:pagina-erros:ok  `).length, 1);
  assert.equal(achadosPaginaErros(`// roteiro:pagina-erros:ok motivo\n\n${ouve}`).length, 1);
  const uso = usoDasFontes(regras, [{ caminho: "e2e/tests/helpers/erros-pagina.ts", fonte: ouve }, { caminho: "e2e/tests/mobile-nova.spec.ts", fonte: ouve }]);
  assert.deepEqual(Object.keys(uso), ["pagina-erros\te2e/tests/mobile-nova.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[pagina-erros\] e2e\/tests\/mobile-nova\.spec\.ts: linha 1.*abrirPaginaVigiada.*helpers\/erros-pagina/);
});

// ---- TEST-78: a regra `problema-json` (a resposta de erro simulada mora em helpers/falhar-rota.ts; teto zero) ----
const problemaJsonRegra = regras.find((r) => r.nome === "problema-json");
const achadosProblemaJson = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(problemaJsonRegra, fonte, caminho);

test("a regra `problema-json` vem carregada, com helpers/falhar-rota.ts como dono e sem teto", () => {
  assert.ok(problemaJsonRegra);
  assert.deepEqual(problemaJsonRegra.donos, ["e2e/tests/helpers/falhar-rota.ts"]);
  assert.deepEqual(problemaJsonRegra.teto, {});
});

test("a regra `problema-json` reprova o tipo do problema escrito à mão, na linha certa e com qualquer aspas", () => {
  assert.deepEqual(achadosProblemaJson(`await a();\nroute.fulfill({ status: 500, contentType: "application/problem+json", body: "{}" });`).map((a) => a.linha), [2]);
  assert.equal(achadosProblemaJson(`route.fulfill({ status: 409, contentType: 'application/problem+json', body: JSON.stringify({ status: 409 }) });`).length, 1);
  assert.equal(achadosProblemaJson("r.fulfill({ contentType: `application/problem+json`, json: { status: 500 } });").length, 1);
  assert.equal(achadosProblemaJson(`const recusa = {\n  status: 422,\n  contentType: "application/problem+json",\n  body: "{}",\n};`).map((a) => a.linha).join(), "3");
  assert.equal(achadosProblemaJson(`a("application/problem+json"); b("application/problem+json");`).length, 1); // uma vez por linha
});

test("a regra `problema-json` deixa usar o helper, outros tipos de conteúdo e o comentário", () => {
  assert.deepEqual(achadosProblemaJson(`route.fulfill(respostaProblema(409, "Conflito", { type: null }));`), []);
  assert.deepEqual(achadosProblemaJson(`const rota = await falharEmOrdem(page, /\\/v1\\/x/, [401, "real", 500], "POST");`), []);
  assert.deepEqual(achadosProblemaJson(`route.fulfill({ status: 200, contentType: "application/json", body: "{}" });`), []);
  assert.deepEqual(achadosProblemaJson(`// contentType: "application/problem+json" vem do helper\nconst x = 1; /* application/problem+json */`), []);
});

test("o marcador `// roteiro:problema-json:ok motivo` libera na linha ou na de cima; sem motivo não vale; o dono fica fora", () => {
  const cru = `route.fulfill({ contentType: "application/problem+json", body: "{}" });`;
  assert.deepEqual(achadosProblemaJson(`${cru} // roteiro:problema-json:ok o spec confere o content-type`), []);
  assert.deepEqual(achadosProblemaJson(`// roteiro:problema-json:ok o spec confere o content-type\n${cru}`), []);
  assert.equal(achadosProblemaJson(`// roteiro:problema-json:ok\n${cru}`).length, 1);
  assert.equal(achadosProblemaJson(`${cru} // roteiro:problema-json:ok  `).length, 1);
  assert.equal(achadosProblemaJson(`// roteiro:problema-json:ok motivo\n\n${cru}`).length, 1);
  const uso = usoDasFontes(regras, [{ caminho: "e2e/tests/helpers/falhar-rota.ts", fonte: cru }, { caminho: "e2e/tests/mobile-nova.spec.ts", fonte: cru }]);
  assert.deepEqual(Object.keys(uso), ["problema-json\te2e/tests/mobile-nova.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[problema-json\] e2e\/tests\/mobile-nova\.spec\.ts: linha 1.*respostaProblema.*falharEmOrdem/);
});

const totpSairRegra = regras.find((r) => r.nome === "totp-sair");
const achadosTotpSair = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(totpSairRegra, fonte, caminho);

test("a regra `totp-sair` vem carregada, com helpers/totp.ts e helpers/navegacao.ts como donos e sem teto", () => {
  assert.ok(totpSairRegra);
  assert.deepEqual(totpSairRegra.donos, ["e2e/tests/helpers/totp.ts", "e2e/tests/helpers/navegacao.ts"]);
  assert.deepEqual(totpSairRegra.teto, {});
});

test("a regra `totp-sair` reprova o TOTP à mão (createHmac sha1, qualquer aspas) e o clique em gaveta-sair", () => {
  assert.deepEqual(achadosTotpSair(`const a = 1;\nconst h = createHmac("sha1", chave).update(msg).digest();`).map((a) => a.linha), [2]);
  assert.equal(achadosTotpSair(`const h = createHmac('sha1', chave);`).length, 1);
  assert.equal(achadosTotpSair("const h = createHmac(`sha1`, chave);").length, 1);
  assert.equal(achadosTotpSair(`const h = crypto.createHmac( "sha1" , chave);`).length, 1);
  assert.equal(achadosTotpSair(`await page.getByTestId("gaveta-sair").click();`).length, 1);
  assert.equal(achadosTotpSair(`await gaveta(page).getByTestId('gaveta-sair').tap();`).length, 1);
  assert.equal(achadosTotpSair(`createHmac("sha1", a); await page.getByTestId("gaveta-sair").click();`).length, 1); // uma vez por linha
});

test("a regra `totp-sair` deixa usar os helpers, outro HMAC, outros testids e comentário", () => {
  assert.deepEqual(achadosTotpSair(`const codigo = await proximoCodigoTOTP(page, segredo);\nawait sairDaConta(page, perfil(info).toque);`), []);
  assert.deepEqual(achadosTotpSair(`const c = codigoTOTP(segredo, 1);`), []);
  assert.deepEqual(achadosTotpSair(`const h = createHmac("sha256", chave).update(corpo).digest("hex");`), []);
  assert.deepEqual(achadosTotpSair(`await page.getByTestId("gaveta-duas-etapas").click();\nawait page.getByTestId("sair").click();`), []);
  assert.deepEqual(achadosTotpSair(`// createHmac("sha1", chave)\n/* getByTestId("gaveta-sair") */`), []);
});

test("o marcador `// roteiro:totp-sair:ok motivo` libera na linha ou na de cima; sem motivo não vale; os donos ficam fora", () => {
  const sai = `await gaveta(page).getByTestId("gaveta-sair").tap();`;
  assert.deepEqual(achadosTotpSair(`${sai} // roteiro:totp-sair:ok testa a gaveta`), []);
  assert.deepEqual(achadosTotpSair(`// roteiro:totp-sair:ok testa a gaveta\n${sai}`), []);
  assert.equal(achadosTotpSair(`// roteiro:totp-sair:ok\n${sai}`).length, 1);
  assert.equal(achadosTotpSair(`// roteiro:totp-sair:ok motivo\n\n${sai}`).length, 1);
  const hmac = `const h = createHmac("sha1", chave).update(msg).digest();`;
  const uso = usoDasFontes(regras, [
    { caminho: "e2e/tests/helpers/totp.ts", fonte: hmac },
    { caminho: "e2e/tests/helpers/navegacao.ts", fonte: sai },
    { caminho: "e2e/tests/mobile-nova.spec.ts", fonte: hmac },
  ]);
  assert.deepEqual(Object.keys(uso), ["totp-sair\te2e/tests/mobile-nova.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[totp-sair\] e2e\/tests\/mobile-nova\.spec\.ts: linha 1.*proximoCodigoTOTP.*sairDaConta/);
});

const desempenhoRegra = regras.find((r) => r.nome === "desempenho");
const achadosDesempenho = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(desempenhoRegra, fonte, caminho);

test("a regra `desempenho` vem carregada, com helpers/desempenho.ts como dono e sem teto", () => {
  assert.ok(desempenhoRegra);
  assert.deepEqual(desempenhoRegra.donos, ["e2e/tests/helpers/desempenho.ts"]);
  assert.deepEqual(desempenhoRegra.teto, {});
});

test("a regra `desempenho` reprova o estrangulamento de CPU e o observador de longtask à mão", () => {
  assert.deepEqual(achadosDesempenho(`const cdp = await page.context().newCDPSession(page);\nawait cdp.send("Emulation.setCPUThrottlingRate", { rate: 4 });`).map((a) => a.linha), [2]);
  assert.equal(achadosDesempenho(`await cdp.send('Emulation.setCPUThrottlingRate', { rate: 1 });`).length, 1);
  assert.equal(achadosDesempenho(`po.observe({ type: "longtask", buffered: false });`).length, 1);
  assert.equal(achadosDesempenho("po.observe({ type: `longtask`, buffered: false });").length, 1);
  assert.equal(achadosDesempenho(`po.observe({type:'longtask'}); await cdp.send("Emulation.setCPUThrottlingRate", { rate: 4 });`).length, 1); // uma vez por linha
});

test("a regra `desempenho` deixa usar o helper, ler tarefas longas e diagnosticar outra medida", () => {
  assert.deepEqual(achadosDesempenho(`const cdp = await limitarDispositivo(page);\nconst r = await medirRolagem(page, { seletorLinhas: "tr" });\nawait liberarDispositivo(cdp);`), []);
  assert.deepEqual(achadosDesempenho(`performance.getEntriesByType("longtask").map((e) => e.duration);`), []);
  assert.deepEqual(achadosDesempenho(`.observe({ entryTypes: ["resource", "longtask"] });`), []);
  assert.deepEqual(achadosDesempenho(`.observe({ type: "event", durationThreshold: 16, buffered: false });`), []);
  assert.deepEqual(achadosDesempenho(`// cdp.send("Emulation.setCPUThrottlingRate", { rate: 4 });\n/* type: "longtask" */`), []);
});

test("o marcador `// roteiro:desempenho:ok motivo` libera na linha ou na de cima; sem motivo não vale; o dono fica fora", () => {
  const cpu = `await cdp.send("Emulation.setCPUThrottlingRate", { rate: 6 });`;
  assert.deepEqual(achadosDesempenho(`${cpu} // roteiro:desempenho:ok mede só a CPU de um aparelho muito fraco`), []);
  assert.deepEqual(achadosDesempenho(`// roteiro:desempenho:ok mede só a CPU de um aparelho muito fraco\n${cpu}`), []);
  assert.equal(achadosDesempenho(`// roteiro:desempenho:ok\n${cpu}`).length, 1);
  assert.equal(achadosDesempenho(`// roteiro:desempenho:ok motivo\n\n${cpu}`).length, 1);
  const uso = usoDasFontes(regras, [{ caminho: "e2e/tests/helpers/desempenho.ts", fonte: cpu }, { caminho: "e2e/tests/mobile-novo.spec.ts", fonte: cpu }]);
  assert.deepEqual(Object.keys(uso), ["desempenho\te2e/tests/mobile-novo.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[desempenho\] e2e\/tests\/mobile-novo\.spec\.ts: linha 1.*helpers\/desempenho/);
});

// ---- TEST-79: a regra `ambiente` (as URLs do ambiente dos E2E moram em helpers/ambiente.ts; teto zero) ----
const ambienteRegra = regras.find((r) => r.nome === "ambiente");
const achadosAmbiente = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(ambienteRegra, fonte, caminho);

test("a regra `ambiente` vem carregada, com helpers/ambiente.ts, api-url.ts e o playwright.config.ts como donos e sem teto", () => {
  assert.ok(ambienteRegra);
  assert.deepEqual(ambienteRegra.donos, ["e2e/tests/helpers/ambiente.ts", "e2e/tests/api-url.ts", "e2e/playwright.config.ts"]);
  assert.deepEqual(ambienteRegra.teto, {});
});

test("a regra `ambiente` reprova a leitura solta das 4 variáveis (ponto, colchetes, desestruturação, com ou sem padrão)", () => {
  assert.deepEqual(achadosAmbiente(`const a = 1;\nconst base = process.env.E2E_API_URL ?? "";`).map((a) => a.linha), [2]);
  assert.equal(achadosAmbiente(`const api = process.env.E2E_API_URL ?? "";`).length, 1);
  assert.equal(achadosAmbiente(`const baseAPI = process.env.E2E_API_URL ?? "http://127.0.0.1:8080";`).length, 1);
  assert.equal(achadosAmbiente(`const API = process.env["E2E_API_URL"];`).length, 1);
  assert.equal(achadosAmbiente(`const { E2E_API_URL, outra } = process.env;`).length, 1);
  assert.equal(achadosAmbiente(`const mailpit = process.env.E2E_MAILPIT_URL ?? "http://localhost:8025";`).length, 1);
  assert.equal(achadosAmbiente(`if (process.env.E2E_DEV_URL) test.use({ baseURL: process.env.E2E_DEV_URL });`).length, 1); // uma vez por linha
  assert.equal(achadosAmbiente(`test.skip(!process.env.E2E_DEV_URL, "precisa do Vite dev");`).length, 1);
  assert.equal(achadosAmbiente(`const fator = Number(process.env.E2E_TEMPO_FATOR ?? "1");`).length, 1); // TEST-88
  assert.equal(achadosAmbiente(`const { E2E_TEMPO_FATOR } = process.env;`).length, 1);
});

test("a regra `ambiente` deixa usar os helpers, as variáveis de um spec só e comentário", () => {
  assert.deepEqual(achadosAmbiente(`import { TEMPO_FATOR } from "./helpers/ambiente";\nconst dobro = 2 * TEMPO_FATOR;`), []);
  assert.deepEqual(achadosAmbiente(`import { API_BASE as base, MAILPIT_URL, usarServidorDeDesenvolvimento } from "./helpers/ambiente";\nusarServidorDeDesenvolvimento(test);\nconst url = await apiUrl(request);`), []);
  assert.deepEqual(achadosAmbiente(`const pwa = process.env.E2E_PWA_URL ?? "";\nconst ml = process.env.E2E_ML_URL;\nconst web = process.env.E2E_WEB_URL;`), []);
  assert.deepEqual(achadosAmbiente(`test.skip(!DEV_URL, "precisa do Vite dev (E2E_DEV_URL) para importar o roteador");`), []);
  assert.deepEqual(achadosAmbiente(`// const base = process.env.E2E_API_URL ?? "";\n/* process.env.E2E_DEV_URL */`), []);
});

test("o marcador `// roteiro:ambiente:ok motivo` libera na linha ou na de cima; sem motivo não vale; os donos ficam fora", () => {
  const le = `const base = process.env.E2E_API_URL ?? "";`;
  assert.deepEqual(achadosAmbiente(`${le} // roteiro:ambiente:ok testa a leitura`), []);
  assert.deepEqual(achadosAmbiente(`// roteiro:ambiente:ok testa a leitura\n${le}`), []);
  assert.equal(achadosAmbiente(`// roteiro:ambiente:ok\n${le}`).length, 1);
  assert.equal(achadosAmbiente(`// roteiro:ambiente:ok motivo\n\n${le}`).length, 1);
  const uso = usoDasFontes(regras, [
    { caminho: "e2e/tests/helpers/ambiente.ts", fonte: le },
    { caminho: "e2e/tests/api-url.ts", fonte: le },
    { caminho: "e2e/playwright.config.ts", fonte: le },
    { caminho: "e2e/tests/mobile-nova.spec.ts", fonte: le },
  ]);
  assert.deepEqual(Object.keys(uso), ["ambiente\te2e/tests/mobile-nova.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[ambiente\] e2e\/tests\/mobile-nova\.spec\.ts: linha 1.*API_BASE.*helpers\/ambiente.*apiUrl/);
});

// ---- TEST-82: a regra `mailpit` (a chamada à API do Mailpit mora em helpers/mailpit.ts; teto zero) ----
const mailpitRegra = regras.find((r) => r.nome === "mailpit");
const achadosMailpit = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(mailpitRegra, fonte, caminho);

test("a regra `mailpit` vem carregada, com helpers/mailpit.ts como dono e sem teto", () => {
  assert.ok(mailpitRegra);
  assert.deepEqual(mailpitRegra.donos, ["e2e/tests/helpers/mailpit.ts"]);
  assert.deepEqual(mailpitRegra.teto, {});
});

test("a regra `mailpit` reprova a busca e a leitura de mensagem à mão (aspas ou crase, uma vez por linha)", () => {
  assert.deepEqual(achadosMailpit(`const a = 1;\nawait page.request.get(\`\${mailpit}/api/v1/search?query=\${encodeURIComponent("to:" + para)}\`);`).map((a) => a.linha), [2]);
  assert.equal(achadosMailpit(`await request.get(\`\${mailpit}/api/v1/message/\${id}\`);`).length, 1);
  assert.equal(achadosMailpit(`await request.get(mailpit + "/api/v1/message/" + id);`).length, 1);
  assert.equal(achadosMailpit(`await request.get(MAILPIT_URL + "/api/v1/search", { params: { query } });`).length, 1);
});

test("a regra `mailpit` deixa usar os helpers, outras rotas e comentário", () => {
  assert.deepEqual(achadosMailpit(`import { emailsPara, mensagemDoEmail } from "./helpers/mailpit";\nconst [m] = await emailsPara(request, para);\nconst d = await mensagemDoEmail(request, m.ID);`), []);
  assert.deepEqual(achadosMailpit(`await request.delete(\`\${mailpit}/api/v1/messages\`);\nawait request.get("/api/v1/messages-x");`), []);
  assert.deepEqual(achadosMailpit(`// request.get(\`\${mailpit}/api/v1/search\`)\n/* api/v1/message/1 */`), []);
});

test("o marcador `// roteiro:mailpit:ok motivo` libera na linha ou na de cima; sem motivo não vale; o dono fica fora", () => {
  const le = "await request.get(`${mailpit}/api/v1/search`);";
  assert.deepEqual(achadosMailpit(`${le} // roteiro:mailpit:ok testa o Mailpit`), []);
  assert.deepEqual(achadosMailpit(`// roteiro:mailpit:ok testa o Mailpit\n${le}`), []);
  assert.equal(achadosMailpit(`// roteiro:mailpit:ok\n${le}`).length, 1);
  assert.equal(achadosMailpit(`// roteiro:mailpit:ok motivo\n\n${le}`).length, 1);
  const uso = usoDasFontes(regras, [
    { caminho: "e2e/tests/helpers/mailpit.ts", fonte: le },
    { caminho: "e2e/tests/mobile-nova.spec.ts", fonte: le },
  ]);
  assert.deepEqual(Object.keys(uso), ["mailpit\te2e/tests/mobile-nova.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[mailpit\] e2e\/tests\/mobile-nova\.spec\.ts: linha 1.*emailsPara.*mensagemDoEmail.*helpers\/mailpit/);
});

// ---- TEST-84: a regra `locators-comuns` (gaveta do menu, passo do assistente e destinatário fiscal moram em helpers; teto zero) ----
const locatorsRegra = regras.find((r) => r.nome === "locators-comuns");
const achadosLocators = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(locatorsRegra, fonte, caminho);

test("a regra `locators-comuns` vem carregada, com os três helpers como donos e sem teto", () => {
  assert.ok(locatorsRegra);
  assert.deepEqual(locatorsRegra.donos, ["e2e/tests/helpers/navegacao.ts", "e2e/tests/helpers/campos.ts", "e2e/tests/helpers/destinatario.ts"]);
  assert.deepEqual(locatorsRegra.teto, {});
});

test("a regra `locators-comuns` reprova a gaveta, o passo e o destinatário escritos à mão (uma vez por linha)", () => {
  assert.deepEqual(achadosLocators(`const a = 1;\nconst gaveta = (page: Page) => page.getByRole("dialog", { name: "Menu de navegação" });`).map((a) => a.linha), [2]);
  assert.equal(achadosLocators(`const g = page.getByRole('dialog', { name:  \`Menu de navegação\` });`).length, 1);
  assert.equal(achadosLocators(`const passo = (p: Page) => p.getByTestId("assistente-passo");`).length, 1);
  assert.equal(achadosLocators(`await expect(page.getByTestId( 'assistente-passo' )).toHaveCount(0);`).length, 1);
  assert.equal(achadosLocators(`destinatario: { documento: "11444777000161", nome: "X", indicador_ie: 1, ie: "111222333", cep: "01310100" },`).length, 1);
  assert.equal(achadosLocators(`const d = (nome) => ({ nome, indicador_ie:1,ie:"111222333" });`).length, 1);
  // os três na mesma linha contam uma vez; em linhas diferentes, uma por linha
  assert.deepEqual(achadosLocators(`x({ name: "Menu de navegação" }); y.getByTestId("assistente-passo");\nz({ indicador_ie: 1, ie: "111222333" });`).map((a) => a.linha), [1, 2]);
});

test("a regra `locators-comuns` deixa usar os helpers, outros IEs, outros nomes e comentário", () => {
  assert.deepEqual(achadosLocators(`import { gavetaDoMenu } from "./helpers/navegacao";\nawait gavetaDoMenu(page).getByRole("link", { name: "Integrações" }).click();`), []);
  assert.deepEqual(achadosLocators(`await expect(passoDoAssistente(p)).toHaveText("Etapa 1 de 6: Sua empresa");\nconst d = destinatarioFiscal("Destino Teclado");`), []);
  assert.deepEqual(achadosLocators(`const t = page.getByTestId("assistente-passo-titulo");\npage.getByRole("dialog", { name: "Menu da conta" });`), []);
  assert.deepEqual(achadosLocators(`const d = { documento: "1", nome: "X", ie: "111222333", uf: "SP" };\nconst e = { indicador_ie: 9, ie: "111222333" };`), []);
  assert.deepEqual(achadosLocators(`// page.getByRole("dialog", { name: "Menu de navegação" })\n/* getByTestId("assistente-passo") e indicador_ie: 1, ie: "111222333" */`), []);
});

test("o marcador `// roteiro:locators-comuns:ok motivo` libera na linha ou na de cima; sem motivo não vale; os donos ficam fora", () => {
  const le = `await expect(page.getByRole("dialog", { name: "Menu de navegação" })).toBeVisible();`;
  assert.deepEqual(achadosLocators(`${le} // roteiro:locators-comuns:ok testa o rótulo da gaveta`), []);
  assert.deepEqual(achadosLocators(`// roteiro:locators-comuns:ok testa o rótulo da gaveta\n${le}`), []);
  assert.equal(achadosLocators(`// roteiro:locators-comuns:ok\n${le}`).length, 1);
  assert.equal(achadosLocators(`// roteiro:locators-comuns:ok motivo\n\n${le}`).length, 1);
  const uso = usoDasFontes(regras, [
    ...locatorsRegra.donos.map((caminho) => ({ caminho, fonte: le })),
    { caminho: "e2e/tests/mobile-nova.spec.ts", fonte: le },
  ]);
  assert.deepEqual(Object.keys(uso), ["locators-comuns\te2e/tests/mobile-nova.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[locators-comuns\] e2e\/tests\/mobile-nova\.spec\.ts: linha 1.*gavetaDoMenu.*passoDoAssistente.*destinatarioFiscal/);
});

// ---- TEST-88: a regra `tempos` (o limite de cada teste vem de `TEMPO`, em helpers/tempos.ts, que multiplica por E2E_TEMPO_FATOR; teto zero) ----
const temposRegra = regras.find((r) => r.nome === "tempos");
const achadosTempos = (fonte, caminho = "e2e/tests/x.spec.ts") => achadosDaRegra(temposRegra, fonte, caminho);

test("a regra `tempos` vem carregada, com helpers/tempos.ts como dono e sem teto", () => {
  assert.ok(temposRegra);
  assert.deepEqual(temposRegra.donos, ["e2e/tests/helpers/tempos.ts"]);
  assert.deepEqual(temposRegra.teto, {});
});

test("o limite escrito com número reprova, na linha certa: literal, conta, valor misto, `testInfo`, e em argumento de várias linhas", () => {
  assert.deepEqual(achadosTempos(`test("a", async () => {\n  test.setTimeout(180_000);\n});`).map((a) => a.linha), [2]);
  assert.equal(achadosTempos(`test.setTimeout(240000);`).length, 1);
  assert.equal(achadosTempos(`test.setTimeout(20 * 60_000); // espera a vez`).length, 1);
  assert.equal(achadosTempos(`test.setTimeout(Date.now() - inicio + 180_000);`).length, 1);
  assert.equal(achadosTempos(`testInfo.setTimeout(90_000);\ninfo.setTimeout(90_000);`).length, 2);
  assert.equal(achadosTempos(`test.setTimeout(2 * TEMPO.fluxoLongo + 5_000);`).length, 1);
  assert.deepEqual(achadosTempos(`test.setTimeout(\n  300_000,\n);`).map((a) => a.linha), [1]);
  assert.equal(achadosTempos(`test.setTimeout(180_000);\ntest.setTimeout(120_000);`).length, 2);
});

test("o limite pelo `TEMPO`, o `timeout` de espera, o `setTimeout` da janela e o comentário não reprovam", () => {
  assert.deepEqual(achadosTempos(`import { TEMPO } from "./helpers/tempos";\ntest.setTimeout(TEMPO.fluxoLongo);\ntest.setTimeout(2 * TEMPO.fluxoLongo);`), []);
  assert.deepEqual(achadosTempos(`test.setTimeout(TEMPO.outro(90_000));\ntest.setTimeout(TEMPO.outro(20 * 60_000)); // a espera conta`), []);
  assert.deepEqual(achadosTempos(`test.setTimeout(Date.now() - inicio + TEMPO.fluxoLongo);`), []);
  assert.deepEqual(achadosTempos(`await expect(x).toBeVisible({ timeout: 20_000 });\ntest.slow();\nawait new Promise((r) => setTimeout(r, 1000));\nwindow.setTimeout(fn, 500);`), []);
  assert.deepEqual(achadosTempos(`// test.setTimeout(180_000);\n/* test.setTimeout(120_000) */`), []);
});

test("o marcador `// roteiro:tempos:ok motivo` libera na linha ou na de cima; sem motivo não vale; o dono fica fora", () => {
  const le = `test.setTimeout(180_000);`;
  assert.deepEqual(achadosTempos(`${le} // roteiro:tempos:ok o limite não segue o fator`), []);
  assert.deepEqual(achadosTempos(`// roteiro:tempos:ok o limite não segue o fator\n${le}`), []);
  assert.equal(achadosTempos(`// roteiro:tempos:ok\n${le}`).length, 1);
  assert.equal(achadosTempos(`// roteiro:tempos:ok motivo\n\n${le}`).length, 1);
  const uso = usoDasFontes(regras, [
    { caminho: "e2e/tests/helpers/tempos.ts", fonte: le },
    { caminho: "e2e/tests/mobile-nova.spec.ts", fonte: le },
  ]);
  assert.deepEqual(Object.keys(uso), ["tempos\te2e/tests/mobile-nova.spec.ts"]);
  const { erros } = conferir(regras, uso);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /\[tempos\] e2e\/tests\/mobile-nova\.spec\.ts: linha 1.*TEMPO.*helpers\/tempos/);
});
