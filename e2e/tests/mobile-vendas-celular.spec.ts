// CEL-06: vendas e orçamentos no celular. A lista por data com o total, o «voltar» que reencontra a busca, a seleção, a
// venda com uma ação preenchida e os itens como linha de produto, e o aviso de falta de conexão. No computador e no tablet
// a lista e a venda seguem as de sempre, cobertas pelos outros testes.
import { expect, test } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, TEMAS, verificaLayout } from "./helpers/layout";
import { linhaDoNumero, selecionarNaLista } from "./helpers/pedido-celular";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

test("lista por data, uma ação preenchida na venda, busca lembrada na volta e sem conexão sem tela de erro", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "telas só do celular: no computador e no tablet a lista e a venda não mudam");
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "vendascel", empresa: "Vendas Celular E2E", nome: "Dona das Vendas" }, info);
  const lojas = await api.get("/lojas");
  const servico = (await api.post("/servicos", { nome: "Instalação de câmara fria com balcão refrigerado", custo: "10", valor_venda: "100,00", lojas: [{ loja_id: lojas[0].id }] })).id as string;
  const cliente = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Mercadinho Aurora do Recôncavo e Comércio de Alimentos" })).id as string;
  const venda = await api.post("/vendas", { cliente_id: cliente, data: hoje(), itens: [{ item_id: servico, quantidade: "1", valor_unit: "1234567,89" }] }); // data-real: a lista abre no mês corrente

  await entrar(page, api.email, { titulo: "Dona" });
  await page.goto("/vendas");
  await expect(page.getByTestId("total-da-lista")).toContainText("Total de 1 venda");
  await expect(page.getByTestId("total-da-lista")).toContainText("1.234.567,89");
  const linha = linhaDoNumero(page, venda.numero_venda);
  await expect(linha).toContainText("1.234.567,89");
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `lista (${tema})` });
    await verificaLayout(page, { minimo: 44 });
  }
  await aplicarTema(page, "light");

  // a venda: uma só ação preenchida, «Enviar» ao lado e o item com os três títulos, sem «×» nem «un»
  const busca = page.getByRole("searchbox", { name: "Cliente, CPF/CNPJ ou número" });
  await busca.fill("Aurora");
  await linha.getByRole("link").click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText(`Venda nº ${venda.numero_venda}`);
  const rodape = page.getByTestId("rodape-tarefa");
  await expect(page.locator(".vd-cel .btn.primary:visible")).toHaveCount(1);
  await expect(rodape.getByRole("button", { name: "Enviar", exact: true })).toBeVisible();
  const item = page.locator(".vd-cel .lp").first();
  await expect(item).toContainText(/Quantidade\s*1\s*Preço\s*R\$\s1\.234\.567,89\s*Total\s*R\$\s1\.234\.567,89/);
  await expect(item).not.toContainText("×");
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `venda (${tema})` });
    await verificaLayout(page, { minimo: 44 });
  }
  await aplicarTema(page, "light");

  // a volta reencontra a busca; entrar e sair da seleção também não a perde
  await page.getByRole("button", { name: "Voltar", exact: true }).click();
  await expect(busca).toHaveValue("Aurora");
  await selecionarNaLista(page, info);
  await expect(rodape).toContainText("Selecione uma venda");
  await linha.getByRole("checkbox").check();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("1 selecionada");
  await verificaLayout(page, { minimo: 44 });
  await page.getByRole("button", { name: "Fechar seleção", exact: true }).click();
  await expect(busca).toHaveValue("Aurora");

  // sem conexão a lista diz o que houve, sem a tela de erro; com a rede de volta, carrega
  const orcamentos = /\/v1\/orcamentos\?/;
  await page.route(orcamentos, (rota) => rota.abort("internetdisconnected"));
  await page.goto("/orcamentos");
  await expect(page.getByText("Sem conexão com a internet")).toBeVisible({ timeout: 15_000 });
  await expect(page.getByRole("alert").filter({ hasText: "Não foi possível carregar" })).toHaveCount(0);
  await semRolagemLateral(page);
  await page.unroute(orcamentos);
  await page.getByRole("button", { name: "Tentar novamente", exact: true }).click();
  await expect(page.getByText("Sem conexão com a internet")).toHaveCount(0);
});
