import { expect, request as playwrightRequest, test, type APIRequestContext, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { adicionarAoPedido, cartaoRascunho, escolherClienteCelular, guardado, linhaCat, revisarCelular } from "./helpers/pedido-passos";
import { entrar, emailsUnicos, cadastrarEmpresa, apiLogada, SENHA } from "./helpers/empresa";

// CEL-05: o novo pedido no celular, do catálogo ao envio: catálogo com a quantidade na própria linha, cliente, condições de
// pagamento (parcelas e entrada editáveis), revisão e «Pedido enviado». Nenhuma etapa avança sem o que precisa. Cobre também a
// escolha entre orçamento e venda e o pedido guardado antes da regra do prazo, que volta para conferência e não se perde.

const PWA = process.env.E2E_PWA_URL;
const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cel-topo-bt, .cel-rodape .btn, .cp-add, .cp-stp button, .cc-abre, .cc-grupo, .cc-forma, .cp-chip, .cc-alterar, .cc-linhas-revisao .btn, .cc-fim-acoes .btn" };
const REAIS = (v: string) => new RegExp(`R\\$\\s*${v}`);
const rodape = (p: Page) => p.getByTestId("rodape-tarefa");
const PRAZO = "Prazo e parcelamento somente no boleto e no cartão de crédito.";

/** O catálogo, a busca e um toque no «+». */
async function buscar(p: Page, nome: string) {
  await p.getByRole("searchbox", { name: "Buscar produto" }).fill(nome);
  await expect(linhaCat(p, nome)).toBeVisible();
}

test.describe.serial("Novo pedido no celular (CEL-05)", () => {
  let ctx: BrowserContext;
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let emails: ReturnType<typeof emailsUnicos>;
  const admin = () => emails("admin");
  const arroz = `Arroz CEL05 ${run}`;
  const amaciante = `Amaciante CEL05 ${run}`;
  const cliente = `Cliente CEL05 ${run}`;
  const cliente2 = `Mercado CEL05 ${run}`;
  let clienteId = "";
  let cliente2Id = "";

  test.beforeAll(async ({ browser }, info) => {
    test.skip(!perfil(info).celular, "só no celular: no computador e no tablet o pedido não muda");
    emails = emailsUnicos("cel05", info);
    ctx = await contextoDoPerfil(browser, info);
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `Pedido celular ${run} ${info.project.name}`, admin(), { nome: "Admin Pedido Celular" });
    api = await apiLogada(page.request, admin());
    const lojaId = (await api.get("/lojas"))[0].id;
    const tabela = ((await api.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    const estoque = (atual: string) => [{ loja_id: lojaId, atual }];
    const mercearia = await api.post("/grupos-produtos", { nome: "Mercearia" });
    const limpeza = await api.post("/grupos-produtos", { nome: "Limpeza" });
    await api.post("/produtos", { nome: arroz, custo: "6,00", grupo_id: mercearia.id, precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: estoque("50") });
    await api.post("/produtos", {
      nome: amaciante,
      custo: "6,00",
      grupo_id: limpeza.id,
      precos: [{ tabela_id: tabela, valor: "12.00" }],
      possui_variacoes: true,
      variacoes: [
        { variacao: "Lavanda", estoque: estoque("20") },
        { variacao: "Maçã verde", estoque: estoque("20") },
      ],
      lojas: estoque("0"),
    });
    clienteId = (await api.post("/clientes", { tipo_pessoa: "PF", nome: cliente, documento: "52998224725" })).id;
    cliente2Id = (await api.post("/clientes", { tipo_pessoa: "PF", nome: cliente2, documento: "12345678909" })).id;
  });

  test.afterAll(async () => {
    await ctx?.close();
  });

  test("a etapa não avança sem cliente nem pagamento e o botão diz o que falta", async () => {
    await page.goto("/campo/pedido");
    await expect(page.getByRole("heading", { name: "Cliente do pedido", level: 1 })).toBeVisible();
    await expect(page.getByText("Etapa 1 de 2 · Cliente")).toBeVisible();
    await rodape(page).getByRole("button", { name: "Selecione o cliente" }).click();
    await expect(page.getByRole("textbox", { name: "Buscar cliente por nome, CNPJ ou telefone" })).toBeFocused();
    await expect(page).toHaveURL(/\/campo\/pedido$/);
    await verificaLayout(page, LAYOUT);
    await page.goto("/campo/revisar");
    await expect(page.getByText("O pedido ainda não está pronto")).toBeVisible();
  });

  test("catálogo: quantidade na própria linha, variações no lugar e grupos com a contagem do pedido", async () => {
    await page.goto("/campo");
    await expect(page.getByTestId("campo-grupo")).toHaveCount(2);
    await buscar(page, arroz);
    const linha = linhaCat(page, arroz);
    await linha.getByRole("button", { name: `Adicionar ${arroz}` }).click();
    await linha.getByRole("button", { name: `Mais ${arroz}` }).click();
    await expect(linha.getByTestId("campo-qtd")).toHaveText("2");
    await linha.getByRole("button", { name: `Menos ${arroz}` }).click();
    await expect(linha.getByTestId("campo-qtd")).toHaveText("1");

    await buscar(page, amaciante);
    await page.getByRole("button", { name: `Selecionar variação de ${amaciante}` }).click();
    const lavanda = page.getByTestId("campo-variacao").filter({ hasText: "Lavanda" });
    await lavanda.getByRole("button", { name: `Adicionar ${amaciante} Lavanda` }).click();
    await lavanda.getByTestId("campo-qtd").click();
    await lavanda.getByTestId("campo-qtd-campo").fill("3");
    await lavanda.getByTestId("campo-qtd-campo").press("Enter");
    await expect(lavanda.getByTestId("campo-qtd")).toHaveText("3");
    await expect(rodape(page)).toContainText("2 itens");
    await expect(rodape(page)).toContainText(REAIS("46,00"));
    await expect(rodape(page).getByRole("button", { name: "Selecionar cliente" })).toBeVisible();

    await page.getByRole("button", { name: "Limpar busca" }).click();
    await page.getByTestId("campo-grupo").filter({ hasText: "Mercearia" }).click();
    await expect(page.getByTestId("campo-grupo").filter({ hasText: "Mercearia" }).getByTestId("campo-grupo-pedido")).toContainText("1");
    await expect(linhaCat(page, arroz)).toContainText("Total");
    await verificaLayout(page, LAYOUT);

    // o carrinho do topo abre os itens em qualquer tela do pedido
    await page.getByTestId("campo-topo-pedido").click();
    const itens = page.getByRole("dialog", { name: "Itens do pedido" });
    await expect(itens.getByTestId("campo-linha")).toHaveCount(2);
    await expect(itens.getByTestId("campo-total")).toHaveText(REAIS("46,00"));
  });

  test("condições de pagamento: Pix só à vista; no boleto, entrada e parcelas editáveis com a soma igual ao total", async () => {
    await page.goto("/campo/pedido?passo=cliente");
    await escolherClienteCelular(page, cliente);
    await expect(rodape(page).getByRole("button", { name: "Selecione o pagamento" })).toBeVisible();

    await page.getByTestId("campo-pag-forma-pix").click();
    await expect(page.getByTestId("campo-pag-avista")).toContainText("À vista");
    await expect(page.getByTestId("campo-pag-prazo")).toHaveCount(0);
    await expect(page.getByTestId("campo-pag-alterar")).toHaveCount(0);

    await page.getByTestId("campo-pag-forma-boleto").click();
    await expect(page.getByTestId("campo-pag-resumo")).toContainText("Parcela 1");
    await page.getByTestId("campo-pag-alterar").click();
    const folha = page.getByRole("dialog", { name: "Parcelas do boleto" });
    await folha.getByTestId("campo-parcelas-qtd").fill("3");
    await expect(folha.getByTestId("campo-parcela-valor")).toHaveCount(3);
    await folha.getByTestId("campo-parcelas-intervalo").fill("15");
    await folha.getByTestId("campo-parcelas-entrada").check();
    const entrada = folha.getByTestId("campo-parcelas-entrada-valor");
    await entrada.fill("16,00");
    await entrada.press("Enter");
    await expect(folha.getByRole("radiogroup", { name: "Forma da entrada" }).getByRole("radio", { checked: true })).toBeVisible();
    await expect(folha.getByTestId("campo-parcelas-soma")).toHaveText(REAIS("46,00"));
    await expect(folha.getByTestId("campo-parcela-valor").first()).toHaveValue("10,00");

    // valor acima do total não vale; valor menor redistribui o resto entre as outras
    const primeira = folha.getByTestId("campo-parcela-valor").first();
    await primeira.fill("99,00");
    await primeira.press("Enter");
    await expect(page.getByText("O valor passa do total do pedido")).toBeVisible();
    await expect(primeira).toHaveValue("10,00");
    await primeira.fill("20,00");
    await primeira.press("Enter");
    await expect(folha.getByTestId("campo-parcela-valor").nth(1)).toHaveValue("5,00");
    await expect(folha.getByTestId("campo-parcelas-soma")).toHaveText(REAIS("46,00"));
    await verificaLayout(page, LAYOUT);
    await folha.getByTestId("campo-parcelas-confirmar").click();
    await expect(folha).toHaveCount(0);
    await expect(page.getByTestId("campo-pag-resumo")).toContainText("Entrada");
    await expect(page.getByTestId("campo-pag-resumo")).toContainText("Parcela 3");
    await revisarCelular(page);
  });

  test("revisão e envio: o pedido entra no sistema com as parcelas acertadas", async () => {
    await page.goto("/campo/revisar");
    await expect(page.getByTestId("campo-frase")).toContainText(`${cliente} vai pagar`);
    await expect(page.getByTestId("campo-documento-orcamento")).toHaveAttribute("aria-checked", "true");
    await verificaLayout(page, LAYOUT);
    await rodape(page).getByRole("button", { name: "Enviar pedido" }).click();
    await expect(page.getByRole("heading", { name: "Pedido enviado" })).toBeVisible();
    await expect(page.getByTestId("campo-enviado-copia")).toBeVisible();
    await verificaLayout(page, LAYOUT);

    const lista = (await api.get(`/orcamentos?cliente_id=${clienteId}`)) as { items: { id: string }[] };
    expect(lista.items).toHaveLength(1);
    const p = (await api.get(`/orcamentos/${lista.items[0]!.id}`)) as { total: string; parcelas: { valor: string; forma_nome: string }[] };
    expect(p.parcelas.map((x) => Number(x.valor))).toEqual([16, 20, 5, 5]);
    expect(p.parcelas.reduce((t, x) => t + Number(x.valor), 0)).toBe(Number(p.total));
    expect(p.parcelas[0]!.forma_nome).not.toBe(p.parcelas[1]!.forma_nome);

    await page.getByTestId("campo-enviado-novo").click();
    await expect(page).toHaveURL(/\/campo$/);
    await expect(rodape(page)).toHaveCount(0);
  });

  test("com permissão de venda, o mesmo fluxo registra a venda", async () => {
    await adicionarAoPedido(page, arroz);
    await page.goto("/campo/pedido?passo=cliente");
    await escolherClienteCelular(page, cliente2);
    await page.getByTestId("campo-pag-forma-pix").click();
    await revisarCelular(page);
    await page.getByTestId("campo-documento-venda").click();
    await rodape(page).getByRole("button", { name: "Registrar venda" }).click();
    await expect(page.getByRole("heading", { name: "Venda registrada" })).toBeVisible();
    const vendas = (await api.get(`/vendas?cliente_id=${cliente2Id}`)) as { items: unknown[] };
    expect(vendas.items).toHaveLength(1);
  });
});

test.describe.serial("Novo pedido no celular: pedido na fila antes da regra do prazo (CEL-05)", () => {
  test.skip(!PWA, "defina E2E_PWA_URL (build de produção servido por vite preview)");
  let ctx: BrowserContext;
  let page: Page;
  let fora: APIRequestContext;
  let emails: ReturnType<typeof emailsUnicos>;
  const sal = `Sal CEL05 ${run}`;
  const cliente = `Cliente Fila CEL05 ${run}`;

  test.beforeAll(async ({ browser }, info) => {
    test.skip(!perfil(info).celular, "só no celular: no computador e no tablet o pedido não muda");
    emails = emailsUnicos("cel05f", info);
    ctx = await contextoDoPerfil(browser, info, { baseURL: PWA });
    page = await ctx.newPage();
    fora = await playwrightRequest.newContext({ baseURL: PWA });
    await cadastrarEmpresa(page, `Fila celular ${run} ${info.project.name}`, emails("admin"), { nome: "Admin Fila Celular" });
    const api = await apiLogada(fora, emails("admin"), { verificarGet: true });
    const lojaId = (await api.get("/lojas"))[0].id;
    const tabela = ((await api.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    await api.post("/produtos", { nome: sal, custo: "3,00", precos: [{ tabela_id: tabela, valor: "5.00" }], lojas: [{ loja_id: lojaId, atual: "50" }] });
    await api.post("/clientes", { tipo_pessoa: "PF", nome: cliente, documento: "86288366757" });
    const grupos = (await api.get("/grupos-acesso")) as { id: string; nome: string }[];
    await api.post("/funcionarios", { nome: "Paulo Fila", email: emails("vend"), lojas: [lojaId], acesso: { permitir: true, grupo_id: grupos.find((g) => g.nome === "Vendedor")!.id, senha: SENHA } });
    await ctx.clearCookies();
    await entrar(page, emails("vend"), { aguardarSaida: true });
  });

  test.afterAll(async () => {
    await ctx?.close();
    await fora?.dispose();
  });

  test("o serviço recusa e o pedido volta para conferência, sem perder itens nem cliente", async () => {
    await page.goto("/campo");
    await expect(page.getByTestId("campo-catalogo")).toBeVisible();
    for (const loja of ["catalogo", "clientes", "formas_pagamento"]) await expect.poll(async () => (await guardado(page, loja)).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
    await ctx.setOffline(true);

    await buscar(page, sal);
    await linhaCat(page, sal).getByRole("button", { name: `Adicionar ${sal}` }).click();
    await rodape(page).getByRole("button", { name: "Selecionar cliente" }).click();
    await escolherClienteCelular(page, cliente);
    await page.getByTestId("campo-pag-forma-pix").click();
    await revisarCelular(page);
    await rodape(page).getByRole("button", { name: "Enviar pedido" }).click();
    await expect(page.getByRole("heading", { name: "Pedido na fila de envio" })).toBeVisible();

    // o que a versão anterior do aplicativo deixava guardar: Pix em 30 dias
    const mudados = await page.evaluate(async () => {
      const db = await new Promise<IDBDatabase>((ok, erro) => {
        const q = indexedDB.open("nitrous-campo");
        q.onsuccess = () => ok(q.result);
        q.onerror = () => erro(q.error);
      });
      const tx = db.transaction("rascunhos", "readwrite");
      const loja = tx.objectStore("rascunhos");
      let n = 0;
      await new Promise<void>((ok) => {
        const cursor = loja.openCursor();
        cursor.onsuccess = () => {
          const c = cursor.result;
          if (!c) return ok();
          const v = c.value as { estado?: string; pagamento?: Record<string, unknown> };
          if (v.estado === "na_fila" && v.pagamento) {
            c.update({ ...v, pagamento: { ...v.pagamento, quando: "dias30", plano: undefined } });
            n++;
          }
          c.continue();
        };
      });
      await new Promise<void>((ok) => (tx.oncomplete = () => ok()));
      db.close();
      return n;
    });
    expect(mudados).toBe(1);

    await ctx.setOffline(false);
    await page.getByTestId("campo-enviado-pedidos").click();
    const cartao = cartaoRascunho(page, cliente);
    await expect(cartao.getByTestId("campo-rascunho-estado")).toHaveText("Pendente de conferência", { timeout: 60_000 });
    await expect(cartao).toContainText(PRAZO);
    // o resultado do envio abre sozinho por cima da lista
    const resultado = page.getByRole("dialog", { name: "Sincronização" });
    await resultado.getByRole("button", { name: "Revisar 1 pedido" }).click();
    await expect(resultado).toHaveCount(0);
    await cartao.getByRole("button", { name: /Abrir rascunho/ }).click();
    await page.getByTestId("campo-folha-continuar").click();

    await expect(page.getByTestId("campo-pag-prazo-indevido")).toContainText(PRAZO);
    await expect(rodape(page).getByRole("button", { name: "Ajuste o pagamento" })).toBeVisible();
    await page.getByTestId("campo-pag-a-vista").click();
    await revisarCelular(page);
    await rodape(page).getByRole("button", { name: "Enviar pedido" }).click();
    await expect(page.getByRole("heading", { name: "Pedido enviado" })).toBeVisible();
  });
});
