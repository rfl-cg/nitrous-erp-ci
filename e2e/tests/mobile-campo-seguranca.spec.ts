import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico, SENHA, entrar } from "./helpers/empresa";
import { sairDoCampo } from "./helpers/navegacao";
import { noCelular, rodapeDoPedido } from "./helpers/pedido-passos";

// Privacidade do aparelho no Modo vendedor (vendas-campo.md §9): o catálogo guardado no aparelho nunca leva custo, e sair apaga tudo,
// avisando antes quando há pedido que ainda não foi enviado.

const run = Date.now().toString(36);

const confirmacao = (page: Page) => page.getByRole("dialog", { name: "Sair e excluir os dados deste aparelho?" });

/** Tudo o que o campo guardou no aparelho, de todas as coleções: a lista dos valores (JSON) por coleção, ou vazio se o banco nem existe. */
async function noAparelho(page: Page): Promise<Record<string, string[]>> {
  return page.evaluate(async () => {
    const bancos = await indexedDB.databases();
    if (!bancos.some((b) => b.name === "nitrous-campo")) return {};
    const db = await new Promise<IDBDatabase>((ok, erro) => {
      const r = indexedDB.open("nitrous-campo");
      r.onsuccess = () => ok(r.result);
      r.onerror = () => erro(r.error);
    });
    const out: Record<string, string[]> = {};
    for (const nome of [...db.objectStoreNames]) {
      out[nome] = await new Promise<string[]>((ok, erro) => {
        const r = db.transaction(nome).objectStore(nome).getAll();
        r.onsuccess = () => ok((r.result as unknown[]).map((v) => JSON.stringify(v)));
        r.onerror = () => erro(r.error);
      });
    }
    db.close();
    return out;
  });
}

test.describe.serial("Modo vendedor: privacidade do aparelho", () => {
  let ctx: BrowserContext;
  let page: Page;
  let toque = false;
  let email = "";
  const produto = `Produto Privacidade ${run}`;

  const entrarNaConta = async () => {
    await entrar(page, email, { aguardarSaida: true });
  };

  test.beforeAll(async ({ browser }, testInfo) => {
    toque = perfil(testInfo).toque;
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    email = emailUnico("priv", testInfo);
    await cadastrarEmpresa(page, `Privacidade ${run} ${testInfo.project.name}`, email, { nome: "Admin Privacidade" });
    const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
    const H = { Authorization: `Bearer ${(await login.json()).access_token}` };
    const loja = (await (await page.request.get("/v1/lojas", { headers: H })).json())[0].id;
    const p = await page.request.post("/v1/produtos", { headers: H, data: { nome: produto, custo: "17,31", lojas: [{ loja_id: loja, atual: "8" }] } });
    expect(p.ok(), await p.text()).toBeTruthy();
  });
  test.afterAll(async () => {
    await ctx?.close();
  });

  test("o catálogo do aparelho não guarda custo, nem de quem tem a permissão de ver custo", async () => {
    await page.goto("/campo");
    await expect(page.getByTestId("campo-produto").filter({ hasText: produto })).toHaveCount(1);
    // quem tem relatorios.custos.ver vê o custo na folha online (a calculadora é só dele)...
    await expect(page.getByTestId("campo-calculadora")).toBeVisible();
    // ...mas o que foi para o IndexedDB não tem custo
    await expect.poll(async () => ((await noAparelho(page)).catalogo ?? []).length, { timeout: 20_000 }).toBeGreaterThan(0);
    const guardado = (await noAparelho(page)).catalogo!;
    expect(guardado.some((v) => v.includes(produto))).toBe(true);
    for (const v of guardado) {
      expect(v).not.toContain('"custo"');
      expect(v).not.toContain("17.31");
    }
  });

  test("sair com pedido não enviado avisa; cancelar mantém tudo; confirmar apaga o aparelho inteiro", async () => {
    await page.goto("/campo");
    await page.getByRole("searchbox", { name: "Buscar produto" }).fill(produto);
    await page.getByTestId("campo-produto").filter({ hasText: produto }).getByRole("button", { name: `Adicionar ${produto}` }).click();
    if (noCelular(page)) await expect(rodapeDoPedido(page)).toContainText("1 item");
    else await expect(page.getByTestId("campo-barra-itens")).toHaveText("1 item · 1 un");
    await expect.poll(async () => ((await noAparelho(page)).rascunhos ?? []).length).toBeGreaterThan(0);

    // no celular, com itens no catálogo o rodapé do pedido toma o lugar da barra de baixo: sai-se pelo «Voltar» do topo
    if (noCelular(page)) {
      await page.getByRole("button", { name: "Voltar", exact: true }).click();
      await expect(page.getByText("Pedido salvo neste aparelho.")).toBeVisible();
      await expect.poll(() => new URL(page.url()).pathname).toBe("/");
    }
    await sairDoCampo(page);
    const aviso = confirmacao(page);
    await expect(aviso).toBeVisible();
    await expect(aviso).toContainText("1 pedido não enviado");
    await expect(aviso).toContainText("será excluído deste aparelho");
    // cancelar: continua logado, com o pedido e o catálogo no aparelho
    await aviso.getByRole("button", { name: "Cancelar" }).click();
    await expect(aviso).toHaveCount(0);
    await expect.poll(() => new URL(page.url()).pathname).toBe(noCelular(page) ? "/" : "/campo");
    expect(((await noAparelho(page)).rascunhos ?? []).length).toBeGreaterThan(0);

    // confirmar: volta ao login e não sobra nada
    await sairDoCampo(page);
    await confirmacao(page).getByRole("button", { name: "Sair e excluir" }).click();
    await expect(page).toHaveURL(/\/login/);
    const depois = await noAparelho(page);
    expect(Object.values(depois).flat()).toEqual([]);
  });

  test("sair sem nada pendente não pergunta e também apaga o catálogo", async () => {
    await entrarNaConta();
    await page.goto("/campo");
    await expect(page.getByTestId("campo-produto").filter({ hasText: produto })).toHaveCount(1);
    await expect.poll(async () => ((await noAparelho(page)).catalogo ?? []).length, { timeout: 20_000 }).toBeGreaterThan(0);
    await sairDoCampo(page);
    await expect(page).toHaveURL(/\/login/);
    await expect(confirmacao(page)).toHaveCount(0);
    expect(Object.values(await noAparelho(page)).flat()).toEqual([]);
    if (toque) await expect(page.getByRole("button", { name: "Entrar" })).toBeVisible();
  });

  // sem `{ page }` aqui: a página é a da suíte (a que `entrarNaConta` usa), não a do fixture
  test("outra pessoa entra pelo login (sem abrir o campo): o catálogo de quem saiu não fica no aparelho", async ({}, testInfo) => {
    await entrarNaConta();
    await page.goto("/campo");
    await expect.poll(async () => ((await noAparelho(page)).catalogo ?? []).length, { timeout: 20_000 }).toBeGreaterThan(0);
    // a outra pessoa é criada pela API (o cadastro grava a sessão no contexto), depois o contexto esquece essa sessão e ela entra pela tela
    const outra = `outra.${run}.${testInfo.project.name}@nitrous.test`;
    const criada = await cadastrarConfirmado(page.request, "/v1/auth/cadastro", { data: { empresa: `Outra ${run} ${testInfo.project.name}`, nome: "Outra Pessoa", email: outra, senha: SENHA } });
    expect(criada.ok(), await criada.text()).toBeTruthy();
    await ctx.clearCookies();
    await entrar(page, outra, { aguardarSaida: true });
    await expect.poll(async () => ((await noAparelho(page)).catalogo ?? []).length).toBe(0);
    expect((await noAparelho(page)).rascunhos ?? []).toEqual([]);
  });
});
