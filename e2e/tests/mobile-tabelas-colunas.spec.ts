import { DIA_FISCAL, MEIO_DIA_FISCAL } from "./datas";
import { expect, test } from "@playwright/test";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { CNPJ_LOJA, configFiscal, xmlNFSe } from "./helpers/nfse";
import { semRolagemLateral } from "./helpers/layout";
import { emailUnico, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// UI-05: a regra de ≤ 760 px que escondia a 5ª coluna de TODA tabela agora vale só em células com `.col5-oculta-cel` (UI-08: classe explícita).
// NFS-e (fora da classe): o cliente aparece no celular. Vendas (na classe): a 5ª coluna continua escondida no celular e visível acima de 760 px.

test("5ª coluna: NFS-e mostra o cliente no celular; vendas continua escondendo a sua", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("colunas", info);
  await cadastrarEmpresa(page, "Mercado Colunas", email, { nome: "Admin Colunas" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  expect(login.ok()).toBeTruthy();
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const cfg = await page.request.put("/v1/fiscal/config", { headers, data: configFiscal("Mercado Colunas Ltda", "Mercado Colunas") });
  expect(cfg.ok(), await cfg.text()).toBeTruthy();
  const imp = await page.request.post("/v1/fiscal/nfse/importar-xml", { headers, multipart: { arquivos: { name: "emitida.xml", mimeType: "text/xml", buffer: Buffer.from(xmlNFSe(CNPJ_LOJA, "Mercado Colunas Ltda", "11444777000161", "Comercial Colunas Ltda", 9100, 91, "200.00")) } } });
  expect(imp.ok(), await imp.text()).toBeTruthy();
  const cli = await page.request.post("/v1/clientes", { headers, data: { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", email: emailUnico("cliente", info) } });
  expect(cli.ok(), await cli.text()).toBeTruthy();
  const lojaId = (await (await page.request.get("/v1/lojas", { headers })).json())[0].id; // o produto exige ao menos uma loja
  const prod = await page.request.post("/v1/produtos", { headers, data: { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: lojaId }] } });
  expect(prod.ok(), await prod.text()).toBeTruthy();
  const venda = await page.request.post("/v1/vendas", { headers, data: { cliente_id: (await cli.json()).id, data: DIA_FISCAL, itens: [{ item_id: (await prod.json()).id, quantidade: "1" }] } });
  expect(venda.ok(), await venda.text()).toBeTruthy();

  // a regra é de largura (≤ 760 px): o tablet de 1180 px (isMobile) mostra a 5ª coluna
  const celular = (page.viewportSize()?.width ?? 1200) <= 760;
  const toque = perfil(info).toque;

  // NFS-e: o cliente é uma coluna visível em qualquer tamanho
  await page.clock.setFixedTime(MEIO_DIA_FISCAL); // NFS-e e venda são do DIA_FISCAL: as listas abrem nesse mês
  await page.goto("/fiscal/nfse");
  // no modo celular a NFS-e é uma lista de linhas, com o cliente no título; nos demais, uma tabela
  const lista = (await page.evaluate(() => document.documentElement.dataset.ui)) === "celular";
  const linha = lista
    ? page.getByTestId("linha-nfse").filter({ hasText: "Comercial Colunas Ltda" }).first()
    : page.getByRole("row", { name: /Comercial Colunas Ltda/ }).first();
  await expect(linha).toBeVisible();
  await expect(linha.getByText("Comercial Colunas Ltda")).toBeVisible();
  if (!lista) await expect(page.locator("table th:nth-child(5)").first()).toBeVisible();
  await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });

  // Vendas: a 5ª coluna continua escondida só no celular (<= 760 px)
  await page.goto("/vendas");
  const quinta = page.locator("table th.col5-oculta-cel, table td.col5-oculta-cel").first();
  if ((await page.evaluate(() => document.documentElement.dataset.ui)) === "celular") {
    // no modo celular a lista de vendas é uma lista de linhas: não há tabela nem 5ª coluna para esconder
    await expect(page.getByTestId("linha-venda").filter({ hasText: "Mercado Serra" }).first()).toBeVisible();
    await expect(quinta).toHaveCount(0);
  } else {
    await expect(page.getByRole("row", { name: /Mercado Serra/ }).first()).toBeVisible();
    await expect(quinta).toBeAttached();
    // no tablet abaixo de 900 px as colunas de prioridade 2 (.col-p2) saem da tabela (vão para a linha secundária): a «Data» é uma delas
    const p2NoTablet = (await page.evaluate(() => document.documentElement.dataset.ui)) === "tablet" && (page.viewportSize()?.width ?? 1200) < 900 && (await quinta.evaluate((el) => el.classList.contains("col-p2")));
    if (celular || p2NoTablet) await expect(quinta).toBeHidden();
    else await expect(quinta).toBeVisible();
  }
  await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });

  // varredura (revisão UI-05): telas com tabela de 5 colunas ou mais, que agora mostram a 5ª coluna no celular, não ganham rolagem lateral da página
  const vendaId = (await venda.json()).id as string;
  for (const rota of ["/vendas", "/orcamentos", "/cadastros/clientes", "/itens/produtos", "/financeiro/contas-a-receber", "/estoque/movimentacoes", "/fiscal/nfe", "/fiscal/nfse", `/vendas/${vendaId}`, "/configuracoes/webhooks", "/configuracoes/seguranca"]) {
    await page.goto(rota);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await semEsqueleto(page);
    await assentar(page);
    if (toque) await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
  }
});
