import { expect, test, type BrowserContext, type Page, type TestInfo } from "@playwright/test";
import { gavetaDoMenu, abrirMaisDoCampo, barraCelular, barraDoCampo, botaoDoMenu, ehCelular, esperarPedidoVazio } from "./helpers/navegacao";
import { verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { entrar, emailsUnicos, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { rodapeDoPedido, totalDoPedido } from "./helpers/pedido-passos";

// VC-02: casca do Modo vendedor (/campo): entrada por perfil, barra inferior, pedido em andamento que sobrevive a sair e voltar.
// Roda no desktop (nada de menu novo; a rota abre numa coluna central) e nos perfis de toque.

const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-prod" };

const barraPedido = (page: Page) => page.getByTestId("campo-barra-pedido");
/** O carrinho do topo das telas do pedido no celular (CEL-05): abre «Itens do pedido» e devolve a folha. */
async function abrirCarrinho(page: Page) {
  await page.getByRole("button", { name: /^Itens do pedido/ }).first().click();
  const folha = page.getByRole("dialog", { name: "Itens do pedido" });
  await expect(folha).toBeVisible();
  return folha;
}
const maisSheet = (page: Page) => page.getByRole("dialog", { name: "Mais" });

/** Mexe no pedido guardado no aparelho (IndexedDB) para simular o tempo passando. */
async function envelhecer(page: Page, horas: number) {
  await page.evaluate(async (h) => {
    const db = await new Promise<IDBDatabase>((ok, erro) => {
      const r = indexedDB.open("nitrous-campo");
      r.onsuccess = () => ok(r.result);
      r.onerror = () => erro(r.error);
    });
    await new Promise<void>((ok, erro) => {
      const tx = db.transaction("rascunhos", "readwrite");
      const s = tx.objectStore("rascunhos");
      const c = s.openCursor();
      c.onsuccess = () => {
        const cur = c.result;
        if (!cur) return;
        cur.update({ ...cur.value, mexido_em: new Date(Date.now() - h * 3_600_000).toISOString() });
        cur.continue();
      };
      tx.oncomplete = () => ok();
      tx.onerror = () => erro(tx.error);
    });
    db.close();
  }, horas);
}

test.describe.serial("Modo vendedor: casca (VC-02)", () => {
  let ctx: BrowserContext;
  let page: Page;
  let info: TestInfo;
  let toque = false;
  let vendedor = ""; // criado no beforeAll com o perfil: o describe roda uma vez por arquivo e os perfis o compartilham
  const produto = `Produto Campo ${run}`;

  test.beforeAll(async ({ browser }, testInfo) => {
    info = testInfo;
    toque = perfil(testInfo).toque;
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    const sufixo = testInfo.project.name;
    const emails = emailsUnicos("campo", testInfo);
    const emailAdmin = emails("admin");
    vendedor = emails("vend");
    await cadastrarEmpresa(page, `Campo ${run} ${sufixo}`, emailAdmin, { nome: "Admin Campo" });

    const login = await page.request.post("/v1/auth/login", { data: { email: emailAdmin, senha: SENHA } });
    const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
    const loja = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
    const p = await page.request.post("/v1/produtos", { headers: h, data: { nome: produto, custo: "10,00", lojas: [{ loja_id: loja, atual: "8" }] } });
    expect(p.ok(), await p.text()).toBeTruthy();
    const grupo = await (await page.request.post("/v1/grupos-acesso", { headers: h, data: { nome: "Vendedor campo", permissoes: ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver"] } })).json();
    const f = await page.request.post("/v1/funcionarios", { headers: h, data: { nome: "Vera Vendedora", email: vendedor, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
    expect(f.ok(), await f.text()).toBeTruthy();
  });
  test.afterAll(async () => {
    await ctx.close();
  });

  test("dono: o ERP abre normal, com o atalho «Modo vendedor» só na gaveta do toque", async () => {
    await page.goto("/");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
    if (!toque) {
      await expect(page.locator(".dock")).toBeVisible();
      await expect(page.getByText("Modo vendedor")).toHaveCount(0); // nenhum item de menu no computador
      return;
    }
    if (await ehCelular(page)) {
      // o celular não tem «Modo vendedor»: as telas de venda estão no «Menu», em «Venda externa» (CEL-01)
      await botaoDoMenu(page).tap();
      await expect(page.getByTestId("menu-celular")).toBeVisible();
      await expect(page.getByText("Modo vendedor")).toHaveCount(0);
      await page.getByTestId("campo-catalogo").tap();
      await expect(page).toHaveURL(/\/campo$/);
      return;
    }
    await page.getByTestId("menu-gaveta").tap();
    await expect(gavetaDoMenu(page)).toBeVisible();
    await expect(gavetaDoMenu(page).getByTestId("gaveta-modo-vendedor")).toBeVisible();
    await gavetaDoMenu(page).getByTestId("gaveta-modo-vendedor").tap();
    await expect(page).toHaveURL(/\/campo$/);
  });

  test("a casca não tem dock nem cabeçalho do ERP e tem a barra do pedido", async () => {
    await page.goto("/campo");
    await expect(page.getByTestId("campo-catalogo")).toBeVisible();
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Catálogo");
    await expect(page.locator(".dock")).toHaveCount(0);
    await expect(page.locator("header.top")).toHaveCount(0);
    // no celular a barra é a da pessoa (CEL-01): o dono fica com a dele e chega aos pedidos pelo «Menu», em «Venda externa».
    // A barra do vendedor, com o Catálogo no botão «Vender», é conferida com o vendedor, no último teste
    if (await ehCelular(page)) {
      await expect(barraCelular(page)).toHaveCount(1);
      await esperarPedidoVazio(page);
      await botaoDoMenu(page).tap();
      await expect(page.getByTestId("campo-pedidos")).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(page.getByTestId("menu-celular")).toHaveCount(0);
    } else {
      const nav = page.getByRole("navigation", { name: "Modo vendedor" });
      await expect(nav.getByRole("link", { name: "Catálogo" })).toHaveAttribute("aria-current", "page");
      await esperarPedidoVazio(page);
      await expect(nav.getByRole("link", { name: "Pedidos" })).toBeVisible();
    }
    await expect(barraDoCampo(page)).toBeVisible();
    if (!toque) {
      const col = (await page.locator("main.cp-col").boundingBox())!;
      expect(col.width).toBeLessThanOrEqual(480);
    } else {
      await verificaLayout(page, LAYOUT);
    }
  });

  test("adicionar, sair, voltar: o pedido em andamento continua", async () => {
    await page.goto("/campo");
    await page.getByRole("searchbox", { name: "Buscar produto" }).fill(produto);
    // a busca tem um atraso (120 ms) e, quando entra, a lista é remontada: espera o resultado dela antes de tocar na linha
    await expect(page.getByTestId("campo-resumo")).toContainText("1 resultado");
    const linha = page.getByTestId("campo-produto").filter({ hasText: produto });
    await expect(linha).toHaveCount(1);
    // no celular (CEL-05), o rodapé do pedido conta os itens e a quantidade fica na própria linha do produto
    const noCelular = await ehCelular(page);
    const conferirContagem = async (unidades: string) => {
      if (!noCelular) return expect(page.getByTestId("campo-barra-itens")).toHaveText(`1 item · ${unidades} un`);
      await expect(rodapeDoPedido(page)).toContainText("1 item");
      await expect(linha.getByTestId("campo-qtd")).toHaveText(unidades);
    };
    await linha.getByRole("button", { name: `Adicionar ${produto}` }).click();
    await conferirContagem("1");
    await linha.getByRole("button", { name: `Mais ${produto}` }).click();
    await conferirContagem("2");
    const num = (t: string) => Number(t.replace(/[^\d,]/g, "").replace(",", "."));
    const preco = linha.locator(noCelular ? ".cc-preco" : ".cp-pz");
    // o preço sai da mesma leitura que o poll aprovou: a linha usa `content-visibility: auto`, e o `innerText` de uma linha recém-montada é vazio
    let unit = 0;
    await expect.poll(async () => (unit = num(await preco.innerText()))).toBeGreaterThan(0);
    const total = await totalDoPedido(page).innerText();
    expect(num(total)).toBeCloseTo(2 * unit, 2);

    // sai do modo (recarrega o app) e volta
    await page.goto("/vendas");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Vendas");
    await page.goto("/campo");
    await conferirContagem("2");
    await expect(totalDoPedido(page)).toHaveText(total);

    if (noCelular) await rodapeDoPedido(page).getByRole("button", { name: "Selecionar cliente" }).click();
    else await barraPedido(page).click();
    await expect(page).toHaveURL(/\/campo\/pedido$/);
    if (noCelular) await abrirCarrinho(page);
    await expect(page.getByTestId("campo-linha")).toContainText(produto);
    await expect(page.getByTestId("campo-total")).toHaveText(total);
    if (toque) await verificaLayout(page, LAYOUT);
  });

  test("pedido parado há mais de 8 h fica guardado e pede uma escolha; passado de 30 dias, some", async () => {
    await envelhecer(page, 10);
    const noCelular = await ehCelular(page);
    // no celular o rodapé do pedido toma o lugar da faixa (CEL-05): o aviso aparece no próprio Catálogo
    if (noCelular) {
      await page.goto("/campo");
      await expect(page.getByTestId("campo-parado")).toContainText("Pedido sem alterações");
    }
    await page.goto("/campo/pedido");
    await expect(page.getByTestId("campo-parado")).toBeVisible();
    if (noCelular) {
      const folha = await abrirCarrinho(page);
      await expect(folha.getByTestId("campo-linha")).toContainText(produto);
      await folha.getByRole("button", { name: "Fechar", exact: true }).click();
      await expect(folha).toHaveCount(0);
    } else {
      await expect(page.getByTestId("campo-linha")).toContainText(produto);
      await expect(barraPedido(page)).toContainText("Pedido sem alterações");
    }
    await page.getByRole("button", { name: "Continuar este pedido" }).click();
    await expect(page.getByTestId("campo-parado")).toHaveCount(0);
    if (noCelular) {
      await page.goto("/campo");
      await expect(rodapeDoPedido(page)).toContainText("1 item");
      await expect(page.getByTestId("campo-parado")).toHaveCount(0);
    } else await expect(barraPedido(page)).not.toContainText("Pedido sem alterações");

    await envelhecer(page, 31 * 24);
    await page.goto("/campo/pedido");
    if (noCelular) await abrirCarrinho(page);
    await expect(page.getByText("Nenhum item no pedido")).toBeVisible();
    if (noCelular) await page.goto("/campo");
    await esperarPedidoVazio(page);
  });

  test("Mais: «Voltar ao ERP» para quem não é vendedor", async () => {
    await page.goto("/campo");
    await expect(barraDoCampo(page)).toBeVisible();
    if (await ehCelular(page)) {
      // o celular não tem «Voltar ao ERP»: a barra é a do sistema, e o «Início» está nela (CEL-01)
      await barraCelular(page).getByRole("link", { name: "Início" }).tap();
      await expect(page.getByTestId("campo-voltar-erp")).toHaveCount(0);
    } else {
      await abrirMaisDoCampo(page);
      await expect(maisSheet(page)).toBeVisible();
      await expect(page.getByTestId("campo-voltar-erp")).toBeVisible();
      await page.getByTestId("campo-voltar-erp").click();
    }
    await expect(page).toHaveURL(/\/$/);
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
    if (toque) await expect(botaoDoMenu(page)).toBeVisible();
    else await expect(page.locator(".dock")).toBeVisible();
  });

  test("vendedor: abre direto em /campo no toque, sem «Voltar ao ERP»; no computador abre o Início", async ({ browser }, testInfo) => {
    const c2 = await contextoDoPerfil(browser, testInfo);
    const p2 = await c2.newPage();
    try {
      await entrar(p2, vendedor);
      if (!toque) {
        await expect(p2).toHaveURL(/\/$/);
        await expect(p2.locator(".dock")).toBeVisible();
        return;
      }
      await expect(p2).toHaveURL(/\/campo$/);
      await expect(p2.getByTestId("campo-catalogo")).toBeVisible();
      await esperarPedidoVazio(p2); // o pedido do dono não é dele
      if (await ehCelular(p2)) {
        await expect(barraCelular(p2).getByRole("link", { name: "Vender" })).toHaveAttribute("aria-current", "page");
        await expect(barraCelular(p2).getByRole("link", { name: "Pedidos" })).toBeVisible();
      }
      await expect(p2.getByTestId("campo-produto").filter({ hasText: produto })).toHaveCount(1);
      await expect(await abrirMaisDoCampo(p2)).toBeVisible();
      await expect(p2.getByTestId("campo-voltar-erp")).toHaveCount(0);
      await verificaLayout(p2, LAYOUT);
    } finally {
      await c2.close();
    }
  });
});
