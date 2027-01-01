import { caixaParaEntregadores } from "./helpers/entregas";
import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { apiLogada, emailUnico, cadastrarEmpresa } from "./helpers/empresa";
import { hoje as hojeBR, somarDias } from "./datas";
import { TEMPO } from "./helpers/tempos";

// ENT-02: Vendas › Entregas › Montar cargas do dia. Cadastra veículos (Opções auxiliares › Veículos de entrega), o servidor sugere uma
// carga por veículo agrupando por região, o gestor move uma venda para a outra carga («Mover» no computador, «Mover para…» no toque;
// o arrastar com o mouse usa o mesmo caminho do quadro) e cria todas de uma vez. Roda nos perfis de toque: sem rolagem lateral, alvos de 44 px.

test("monta as cargas do dia: sugestão por região, ajuste e criação", async ({ page, isMobile }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const minimo = isMobile ? 44 : 0;
  const email = emailUnico("ent.cargas", info);
  await cadastrarEmpresa(page, "Cargas do Dia E2E", email, { nome: "Admin Cargas" });
  const { cabecalho, get, post } = await apiLogada(page.request, email);

  // ---- preparo: 4 vendas faturadas de hoje em dois bairros e um entregador ----
  const lojaId = (await get("/lojas"))[0].id as string;
  const tabela = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const item = (await post("/produtos", { nome: "Arroz Cargas Dia", custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "500" }] })).id as string;
  const formas = (await get("/formas-pagamento")) as { id: string }[];
  const hoje = hojeBR();
  const venda = async (nome: string, rua: string, bairro: string) => {
    const cli = (await post("/clientes", { tipo_pessoa: "PF", nome, enderecos: [{ principal: true, logradouro: rua, numero: "10", bairro, cidade: "Salvador", uf: "BA" }] })).id as string;
    return post("/vendas", { cliente_id: cli, data: hoje, itens: [{ item_id: item, quantidade: "1" }], prazo_entrega: hoje, parcelas: [{ vencimento: hoje, valor: "10,00", forma_id: formas[0]!.id }] });
  };
  await venda("Cliente Barra Um", "Rua Alfa", "Barra");
  await venda("Cliente Barra Dois", "Rua Beta", "Barra");
  await venda("Cliente Pituba Um", "Rua Gama", "Pituba");
  await venda("Cliente Pituba Dois", "Rua Delta", "Pituba");
  const diego = (await post("/funcionarios", { nome: "Diego Cargas", lojas: [lojaId], acesso: { permitir: false } })).id as string;
  const bruno = (await post("/funcionarios", { nome: "Bruno Cargas", lojas: [lojaId], acesso: { permitir: false } })).id as string;
  await caixaParaEntregadores(page.request, cabecalho, [diego, bruno]); // a sugestão marca «Receber» nas vendas em dinheiro

  // ---- sem veículo, a tela avisa e leva ao cadastro ----
  await page.goto("/vendas/entregas");
  await page.getByTestId("entregas-montar-dia").click();
  await expect(page.getByText("Nenhum veículo cadastrado")).toBeVisible();
  await page.keyboard.press("Escape");

  // ---- cadastro do veículo pelas Opções auxiliares ----
  await page.goto("/vendas/auxiliares?aba=veiculos");
  await page.getByRole("button", { name: "Novo veículo" }).click();
  await page.getByLabel("Placa", { exact: true }).fill("abc1d23");
  await page.getByLabel("Descrição do veículo").fill("Fiorino branca");
  await page.getByLabel("Entregador padrão").selectOption(diego);
  await page.getByRole("button", { name: "Salvar" }).click();
  await expect(page.getByText("ABC1D23", { exact: true })).toBeVisible(); // o campo da placa tem a dica «Ex.: ABC1D23»
  // o nome também é <option> do seletor de entregador (oculto): só o texto visível da lista conta
  await expect(page.getByText("Diego Cargas").filter({ visible: true })).toBeVisible();
  await semRolagemLateral(page);
  await post("/entregas/veiculos", { placa: "XYZ9876", descricao: "Moto 150", entregador_id: bruno });

  // ---- a sugestão: uma carga por veículo, a Barra numa e a Pituba na outra ----
  await page.goto("/vendas/entregas");
  await page.getByTestId("entregas-montar-dia").click();
  await expect(page.getByTestId("cargas-dia-quadro")).toBeVisible();
  await expect(page.getByTestId("cargas-dia-resumo")).toContainText("4 vendas em 2 cargas");
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });
  const cartoes = page.getByTestId("cargas-dia-cartao");
  // abas e «Mover para…» em folha só no modo celular (< 768 px); o tablet usa as colunas, como o computador
  const celular = (await page.locator("html").getAttribute("data-ui")) === "celular";
  if (celular) {
    await expect(page.getByRole("tab")).toHaveCount(2);
    await expect(cartoes).toHaveCount(2);
  } else {
    await expect(page.getByTestId("cargas-dia-coluna")).toHaveCount(2);
    await expect(cartoes).toHaveCount(4);
  }
  await expect(page.getByTestId("cargas-dia-entregador").first()).toHaveValue(diego);

  // ---- ENT-09: sem corte nada aparece; com `truncado` o aviso aparece e o botão de criar continua habilitado ----
  await expect(page.getByTestId("cargas-dia-truncado")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("cargas-dia-quadro")).toBeHidden();
  const rotaTruncada = async (route: import("@playwright/test").Route) => {
    const resposta = await route.fetch();
    await route.fulfill({ response: resposta, json: { ...(await resposta.json()), truncado: true, total_elegiveis: 1200 } });
  };
  await page.route("**/v1/entregas/sugerir-cargas*", rotaTruncada);
  await page.getByTestId("entregas-montar-dia").click();
  await expect(page.getByTestId("cargas-dia-truncado")).toContainText("Apenas as primeiras 4 de 1200 vendas foram incluídas na sugestão. Filtre por prazo para ver as demais.");
  await expect(page.getByTestId("cargas-dia-criar")).toBeEnabled();
  await semRolagemLateral(page);
  await page.unroute("**/v1/entregas/sugerir-cargas*", rotaTruncada);
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("cargas-dia-quadro")).toBeHidden();
  await page.getByTestId("entregas-montar-dia").click();
  await expect(page.getByTestId("cargas-dia-quadro")).toBeVisible();
  await expect(page.getByTestId("cargas-dia-truncado")).toHaveCount(0);
  await expect(page.getByTestId("cargas-dia-resumo")).toContainText("4 vendas em 2 cargas");

  // ---- ajuste: uma venda da primeira carga vai para a segunda ----
  await cartoes.first().getByTestId("cargas-dia-mover").click();
  if (celular) await page.getByRole("radio", { checked: false }).click();
  else await page.locator('[data-testid="cargas-dia-destino"]:not([disabled])').first().click();
  await expect(page.getByTestId("cargas-dia-criar")).toContainText("Criar 2 cargas (4 vendas)");
  if (celular) await expect(cartoes).toHaveCount(1);
  else await expect(page.getByTestId("cargas-dia-coluna").first().getByTestId("cargas-dia-cartao")).toHaveCount(1);

  // ---- cria todas de uma vez ----
  await page.getByTestId("cargas-dia-criar").click();
  await expect(page.getByTestId("cargas-dia-quadro")).toBeHidden();
  await expect(page.getByTestId("entrega-linha")).toHaveCount(2);
  const cargas = ((await get("/entregas")) as { items: { veiculo_placa: string; paradas: number }[] }).items;
  expect(cargas.map((c) => c.veiculo_placa).sort()).toEqual(["ABC1D23", "XYZ9876"]);
  expect(cargas.map((c) => c.paradas).sort()).toEqual([1, 3]);
  await semRolagemLateral(page);
});
