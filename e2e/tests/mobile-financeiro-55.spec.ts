import { expect, test } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { emTodasAsLarguras, semRolagemLateral, verificaNaTela } from "./helpers/layout";
import { ateRevisar, irAoPasso } from "./helpers/pedido-passos";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { TEMPO } from "./helpers/tempos";
import { escolherDaLista, expectValor, rotuloDe, valorDe } from "./helpers/listas";
import { abrirFiltros, abrirSecao, aplicarFiltros } from "./helpers/pedido-celular";

// financeiro-55: filtro da lista de vendas por campo personalizado de escolha, plano de contas na parcela da venda e rateio e
// competência na conta fixa. Roda no computador e em todos os perfis de toque (mobile-*.spec.ts).

const run = Date.now().toString(36);

test("vendas: o campo de escolha filtra exato e a parcela ganha o plano de contas; conta fixa rateada", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const sufixo = `${run}.${info.project.name}`;
  const { email, get, post } = await empresaPorApi(request, { prefixo: "financeiro55", empresa: `Fin55 ${sufixo}`, nome: "Dono Fin" }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const campo = (await post("/campos-extras", { entidade: "venda", nome: "Tamanho", tipo: "lista", opcoes: ["P", "PP"] })).id as string;
  const produto = (await post("/produtos", { nome: `Camisa ${run}`, custo: "10,00", lojas: [{ loja_id: loja, atual: "20" }] })).id as string;
  let cliente = "";
  for (const [tamanho, nome] of [["P", "Mercado Pequeno"], ["PP", "Mercado Miudo"]] as const) {
    cliente = (await post("/clientes", { tipo_pessoa: "PJ", nome, razao_social: `${nome} Ltda` })).id as string;
    await post("/vendas", {
      cliente_id: cliente,
      data: hoje(), // data-real: a lista abre no mês corrente
      itens: [{ item_id: produto, quantidade: "1", valor_unit: "100,00" }],
      condicao: "avista",
      parcelas: [{ vencimento: hoje(), valor: "100,00" }], // data-real: a lista abre no mês corrente
      campos_extras: { [campo]: tamanho },
    });
  }
  // a venda concretizada trava o pagamento: o plano por parcela é escolhido num orçamento
  const orcamento = (await post("/orcamentos", {
    cliente_id: cliente,
    data: hoje(), // data-real: o mesmo dia das vendas acima
    itens: [{ item_id: produto, quantidade: "1", valor_unit: "100,00" }],
    condicao: "avista",
    parcelas: [{ vencimento: hoje(), valor: "100,00" }], // data-real: o mesmo dia das vendas acima
  })).id as string;

  await entrar(page, email, { aguardarSaida: true });
  await fazerDepois(page);

  // ---- Lista de vendas: escolher «P» não traz «PP» ----
  await page.goto("/vendas");
  const linhas = page.getByTestId("linha-venda");
  await expect(linhas).toHaveCount(2);
  await abrirFiltros(page, info);
  await page.getByRole("combobox", { name: "Campo extra" }).selectOption({ label: "Tamanho" });
  await page.getByTestId("filtro-valor").selectOption("P");
  await aplicarFiltros(page, info);
  await expect(linhas).toHaveCount(1);
  await expect(linhas).toContainText("Mercado Pequeno");
  await semRolagemLateral(page, { repetir: true });

  // ---- Plano de contas na parcela ----
  await page.goto(`/orcamentos/${orcamento}/editar`);
  await irAoPasso(page, 3);
  const plano = page.getByTestId("plano-parcela");
  await expect(plano).toBeVisible();
  await escolherDaLista(plano, { index: 2 }); // 0 é o padrão e 1 é a própria «Vendas de produtos»: a terceira opção prova a escolha
  const conta = await rotuloDe(plano);
  await semRolagemLateral(page, { repetir: true });
  await ateRevisar(page);
  await page.getByTestId("salvar-pedido").click();
  await expect(page).toHaveURL(new RegExp(`/orcamentos/${orcamento}$`));
  await abrirSecao(page, info, "Pagamento");
  await expect(page.getByText(`Plano de contas: ${conta}`)).toBeVisible();

  // ---- Parcelado: a coluna do plano em todas as larguras e temas; regerar as parcelas mantém a conta escolhida ----
  await page.goto(`/orcamentos/${orcamento}/editar`);
  await irAoPasso(page, 3);
  const doAvista = await valorDe(plano);
  await page.getByRole("radio", { name: /Parcelado/ }).click();
  const planoDaParcela = page.getByRole("combobox", { name: "Plano de contas da parcela 1" });
  const planoDaSegunda = page.getByRole("combobox", { name: "Plano de contas da parcela 2" });
  // a conta do à vista vai junto para as parcelas
  await expectValor(planoDaParcela, doAvista);
  await expectValor(planoDaSegunda, doAvista);
  await escolherDaLista(planoDaParcela, { index: 1 }); // outra que não a do à vista
  const escolhida = await valorDe(planoDaParcela);
  await page.getByTestId("gerar-parcelas").click();
  await expectValor(planoDaParcela, escolhida);
  // a parcela que nasce num novo «Gerar parcelas» também herda a conta do à vista
  await page.getByRole("textbox", { name: "Número de parcelas" }).fill("3");
  await page.getByTestId("gerar-parcelas").click();
  const planoDaTerceira = page.getByRole("combobox", { name: "Plano de contas da parcela 3" });
  await expectValor(planoDaTerceira, doAvista);
  await expectValor(planoDaParcela, escolhida);
  // troca no à vista: acompanha a parcela que só herdou; a que a pessoa mudou fica
  await page.getByRole("radio", { name: /À vista/ }).click();
  await escolherDaLista(plano, { index: 0 });
  await page.getByRole("radio", { name: /Parcelado/ }).click();
  await expectValor(planoDaParcela, escolhida);
  await expectValor(planoDaSegunda, "");
  await expectValor(planoDaTerceira, "");
  await emTodasAsLarguras(page, async () => {
    await planoDaParcela.scrollIntoViewIfNeeded();
    await verificaNaTela(planoDaParcela, "plano da parcela");
    await semRolagemLateral(page, { repetir: true });
  }, { larguras: [1366, 1024, 820, 390] });

  // ---- Conta fixa rateada entre dois planos ----
  await page.goto("/financeiro/contas-fixas");
  await page.getByTestId("nova-fixa").click();
  await page.getByTestId("fixa-descricao").fill("Aluguel rateado");
  await page.getByTestId("fixa-valor").fill("1.000,00");
  await escolherDaLista(page.getByTestId("fixa-plano"), { index: 1 });
  await page.getByTestId("fixa-ratear").click();
  const linhasRateio = page.getByRole("table", { name: "Linhas do rateio" });
  await linhasRateio.getByLabel("Porcentagem da linha 1").fill("60");
  await page.getByRole("button", { name: "Adicionar plano de contas" }).click();
  await escolherDaLista(linhasRateio.getByLabel("Plano de contas da linha 2"), { index: 2 });
  await page.getByTestId("aplicar-rateio").click();
  await expect(page.getByRole("table", { name: "Rateio da conta fixa" })).toContainText("R$ 400,00");
  // competência e resumo do rateio nas larguras do plano, claro e escuro
  await emTodasAsLarguras(page, async () => {
    const competencia = page.getByTestId("fixa-competencia");
    // ao cruzar 768 px a vista do computador dá lugar à do celular: o campo é outro elemento, e a rolagem espera o novo
    await expect(() => competencia.scrollIntoViewIfNeeded({ timeout: 2_000 })).toPass();
    await verificaNaTela(competencia, "competência");
    await expect(page.getByRole("table", { name: "Rateio da conta fixa" })).toBeVisible();
    await semRolagemLateral(page, { repetir: true });
  }, { larguras: [1366, 1024, 820, 390] });
  await page.getByTestId("salvar-fixa").click();
  await expect(page.getByText("Conta fixa salva")).toBeVisible();
  await expect(page.getByTestId("fixa-rateada")).toContainText("rateada em 2 linhas");
});
