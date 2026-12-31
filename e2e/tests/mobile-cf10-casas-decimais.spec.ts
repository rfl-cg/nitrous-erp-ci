import { expect, test } from "@playwright/test";
import { ateRevisar, continuar, escolherCliente } from "./helpers/pedido-passos";
import { semRolagemLateral, emTodasAsLarguras } from "./helpers/layout";
import { apiLogada, emailUnico, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { escolherOpcaoToque } from "./helpers/campos";
import { CNPJ_DESTINATARIO, destinatarioFiscal } from "./helpers/destinatario";
import { configFiscal, enderecoFiscal } from "./helpers/nfse";
import { TEMPO } from "./helpers/tempos";
import { abrirSecao } from "./helpers/pedido-celular";
import { perfil } from "./helpers/perfil";
import { abaDaNota } from "./helpers/nota-celular";

test("Gerais configura a precisão da venda", async ({ browser, baseURL, viewport, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const page = await browser.newPage({ baseURL, viewport, isMobile, hasTouch });
  try {
    const email = emailUnico("cf10", info);
    await cadastrarEmpresa(page, "Precisão CF-10", email, { nome: "Admin", senha: SENHA });

    await page.goto("/configuracoes/gerais");
    await page.getByLabel("Casas decimais nas quantidades").selectOption("4");
    await page.getByLabel("Casas decimais nos valores").selectOption("4");
    await page.getByRole("button", { name: "Salvar configurações" }).click();
    await expect(page.getByText("Configurações salvas.")).toBeVisible();
    await page.reload();
    if (hasTouch) {
      for (const rotulo of ["Casas decimais nas quantidades", "Casas decimais nos valores"]) {
        expect(await page.getByLabel(rotulo).evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
      }
    }
    await expect(page.getByLabel("Casas decimais nas quantidades")).toHaveValue("4");
    await expect(page.getByLabel("Casas decimais nos valores")).toHaveValue("4");

    const larguras = hasTouch ? [viewport!.width] : [1920, 1366];
    await emTodasAsLarguras(page, async ({ width, tema }) => {
      await expect(page.getByLabel("Casas decimais nas quantidades")).toBeVisible();
      await expect(page.getByLabel("Casas decimais nos valores")).toBeVisible();
      await semRolagemLateral(page, { referencia: "dispositivo" });
      await page.screenshot({ path: info.outputPath(`gerais-${width}-${tema}.png`), fullPage: true });
    }, { larguras, altura: viewport?.height ?? 900 });

    const api = await apiLogada(page.request, email, { senha: SENHA });
    const [loja] = await api.chamar("GET", "/lojas");
    const unidade = (await api.chamar("GET", "/unidades")).find((u: { sigla: string }) => u.sigla === "UN");
    await api.chamar("POST", "/clientes", { tipo_pessoa: "PJ", nome: "Cliente Precisão", razao_social: "Cliente Precisão Ltda" });
    const produto = await api.chamar("POST", "/produtos", {
      nome: "Produto Precisão", ncm: "10063021", origem: 0, unidade_id: unidade.id, custo: "3.1234",
      lojas: [{ loja_id: loja.id, atual: "8" }],
    });

    await page.goto("/vendas/novo?completo=1");
    await escolherCliente(page, "Cliente Precisão");
    await continuar(page); // LX-20: os produtos ficam no passo 2
    await escolherOpcaoToque(page, hasTouch, "Buscar produto por nome, código ou leitor", "Produto Precisão");
    await page.getByLabel("Quantidade de Produto Precisão").fill("1,2345");
    await page.getByLabel("Valor de Produto Precisão", { exact: true }).fill("10,1234");
    await expect(page.getByTestId("total-pedido")).toHaveText("R$ 12,50");
    if (hasTouch) {
      for (const campo of [page.getByLabel("Quantidade de Produto Precisão"), page.getByLabel("Valor de Produto Precisão", { exact: true })]) {
        expect(await campo.evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
      }
    }
    await ateRevisar(page);
    await page.getByTestId("salvar-pedido").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Venda nº");
    // UX-20: a leitura da venda usa as mesmas casas da digitação (unitário e quantidade); o total segue em centavos
    await abrirSecao(page, info, "Itens");
    const linhaVenda = page.locator(".lp").filter({ hasText: "Produto Precisão" });
    await expect(linhaVenda).toContainText(/Preço\s*R\$\s10,1234/);
    await expect(linhaVenda).toContainText(/Quantidade\s*1,2345/);
    // UX-20: o mesmo documento impresso (A4 e cupom) mostra a quantidade e o unitário com as casas configuradas; o total fica em centavos
    const vendaId = page.url().match(/\/vendas\/([0-9a-f-]{36})/)?.[1];
    expect(vendaId, "id da venda na URL").toBeTruthy();
    await page.addInitScript(() => { window.print = () => {}; }); // a impressão agendada não abre o diálogo do navegador
    await page.goto(`/imprimir/venda?ids=${vendaId}`);
    const a4 = page.locator("table").filter({ hasText: "Produto Precisão" });
    await expect(a4).toContainText("1,2345");
    await expect(a4).toContainText(/R\$\s10,1234/);
    await page.goto(`/imprimir/cupom?id=${vendaId}`);
    await expect(page.getByText("CUPOM NÃO FISCAL")).toBeVisible();
    await expect(page.getByText(/1,2345\s+(?:\S+\s+)?a\s+R\$\s10,1234/)).toBeVisible(); // a unidade pode vir vazia

    // UX-20: nota fiscal (detalhe e DANFE A4) com 4 casas no unitário e na quantidade; total em centavos
    await api.chamar("PUT", "/fiscal/config", configFiscal("Precisão CF-10 Ltda", "Precisão CF-10"));
    const natureza = (await api.chamar("GET", "/fiscal/naturezas?per_page=100")).items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");
    const rascunho = await api.chamar("POST", "/fiscal/nfe", {
      natureza_id: natureza.id,
      destinatario: destinatarioFiscal("Cliente Precisão", CNPJ_DESTINATARIO, enderecoFiscal),
      itens: [{ item_id: produto.id, quantidade: "1.2345", valor_unit: "10.1234" }],
    });
    const nota = await api.chamar("POST", `/fiscal/nfe/${rascunho.id}/emitir`);
    expect(nota.status, nota.motivo).toBe("autorizada");

    await page.goto(`/fiscal/nfe/${nota.id}`);
    await abaDaNota(page, "Produtos");
    const linhaNota = page.locator(".lp").filter({ hasText: "Produto Precisão" });
    await expect(linhaNota).toContainText(/Quantidade\s*1,2345/);
    await expect(linhaNota).toContainText(/Preço\s*R\$\s10,1234/);
    await expect(linhaNota).toContainText(/R\$\s12,50/);
    await semRolagemLateral(page, { referencia: "dispositivo" });

    await page.goto(`/imprimir/danfe?modelo=55&ids=${nota.id}`);
    const danfe = page.getByTestId("danfe-a4");
    await expect(danfe).toContainText("1,2345");
    await expect(danfe).toContainText(/R\$\s10,1234/);
    await expect(danfe).toContainText("12,50");

    // UX-20: ajuste de estoque com 4 casas na quantidade e no custo unitário; subtotal e total em centavos
    const ajuste = await api.chamar("POST", "/ajustes-estoque", {
      tipo: "entrada",
      itens: [{ item_id: produto.id, quantidade: "1.2345", custo_unit: "3.1234" }],
    });
    await page.goto("/estoque/ajustes");
    const celEst = perfil(info).celular;
    if (celEst) await page.getByRole("button", { name: new RegExp(`Ajuste nº ${ajuste.numero}`) }).click();
    else await page.getByRole("button", { name: String(ajuste.numero), exact: true }).click();
    const gavetaAjuste = celEst ? page.getByTestId("folha-ajuste") : page.locator('[aria-label="Ajuste de estoque"]');
    await expect(gavetaAjuste).toContainText(celEst ? /Entrada\s*\+1,2345/ : /Entrada\s*1,2345/);
    await expect(gavetaAjuste).toContainText(/Custo\s*R\$\s3,1234/);
    await expect(gavetaAjuste).toContainText(/R\$\s3,86/);
    await semRolagemLateral(page, { referencia: "dispositivo" });
    if (celEst) await page.keyboard.press("Escape");
    else await gavetaAjuste.getByRole("button", { name: "Fechar", exact: true }).click();

    // UX-20: transferência entre lojas com 4 casas na quantidade e no custo unitário; total em centavos
    const filial = await api.chamar("POST", "/lojas", { nome: "Filial Precisão" });
    const transf = await api.chamar("POST", "/transferencias", {
      loja_origem_id: loja.id,
      loja_destino_id: filial.id,
      itens: [{ item_id: produto.id, quantidade: "1.2345" }],
    });
    await page.goto("/estoque/transferencias");
    if (celEst) await page.getByRole("button", { name: new RegExp(`Transferência nº ${transf.numero}`) }).click();
    else await page.getByRole("button", { name: String(transf.numero), exact: true }).click();
    const gavetaTransf = celEst ? page.getByTestId("folha-transferencia") : page.locator('[aria-label="Transferência"]');
    await expect(gavetaTransf).toContainText(celEst ? /Enviado\s*1,2345/ : /Quantidade\s*1,2345/);
    await expect(gavetaTransf).toContainText(/Custo\s*R\$\s3,1234/);
    await expect(gavetaTransf).toContainText(/R\$\s3,86/);
    await semRolagemLateral(page, { referencia: "dispositivo" });
    if (celEst) await page.keyboard.press("Escape");
    else await gavetaTransf.getByRole("button", { name: "Fechar", exact: true }).click();

    // UX-20: devolução de compra com 4 casas (comprado, devolvido e valor unitário; data fixa sem depender de hoje)
    const forn = await api.chamar("POST", "/fornecedores", {
      tipo_pessoa: "PJ", nome: "Fornecedor Precisão", razao_social: "Fornecedor Precisão Ltda",
      documento: "04221987000125", email: "forn.cf10@nitrous.test",
    });
    const sitsCompra = await api.chamar("GET", "/situacoes-compra");
    const sitEstoque = sitsCompra.find((s: { lancamento: string }) => s.lancamento === "estoque_financeiro" || s.lancamento === "estoque");
    expect(sitEstoque, "situação de compra que lança estoque").toBeTruthy();
    const compra = await api.chamar("POST", "/compras-produtos", {
      fornecedor_id: forn.id,
      data_emissao: "2026-11-08",
      situacao_id: sitEstoque.id,
      itens: [{ item_id: produto.id, quantidade: "1.2345", custo_unit: "10.1234" }],
    });
    await page.goto(`/estoque/compras-produtos?compra=${compra.id}`);
    await page.getByTestId("devolver-ao-fornecedor").click();
    const modalDev = page.getByRole("dialog", { name: /Devolver ao fornecedor/ });
    await expect(modalDev).toContainText(/Comprado\s*1,2345\s*Devolvido\s*0\s*Preço\s*R\$\s10,1256/);
    await modalDev.getByLabel("Quantidade a devolver de Produto Precisão").fill("0,2345");
    await modalDev.getByTestId("confirmar-devolucao-compra").click();
    await expect(page.getByTestId("devolucao-compra-feita")).toContainText("Devolução nº 1 registrada");
    await page.getByTestId("devolucao-compra-fechar").click();
    await page.getByTestId("devolver-ao-fornecedor").click();
    await expect(modalDev).toContainText(/Comprado\s*1,2345\s*Devolvido\s*0,2345\s*Preço\s*R\$\s10,1256/);
  } finally {
    await page.close();
  }
});
