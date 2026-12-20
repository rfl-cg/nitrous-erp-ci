// ROB-20: a requisição da lista falha (500): aparece o erro com «Tentar de novo», nunca o estado vazio («Nenhum…»);
// ao tentar de novo os dados voltam. Com a lista já na tela e falha ao atualizar, ela fica e só entra a faixa «Não foi possível atualizar».
import { expect, test } from "@playwright/test";
import { conferirErroDeLista, type CasoDeErro } from "./helpers/erro-lista";
import { falharEmOrdem, falharLista } from "./helpers/falhar-rota";
import { perfil } from "./helpers/perfil";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { hoje as hojeBR } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { TEMPO } from "./helpers/tempos";

test("listas do dia a dia: erro de carregamento não vira «Nenhum…» e dá para tentar de novo", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const celular = perfil(info).celular;
  const email = emailUnico("rob20", info);
  await cadastrarEmpresa(page, "Erro Listas", email, { nome: "Admin Erro" });
  const { get, post } = await apiLogada(page.request, email);
  const lojas = await get("/lojas");
  const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Erro Lista" });
  const produto = await post("/produtos", { nome: "Produto erro lista", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "50" }] });
  const sits = await get("/situacoes-pedido");
  const aberta = sits.find((x: { etapa: string; nome: string }) => x.etapa === "venda" && x.nome === "Em aberto");
  const hoje = hojeBR();
  await post("/vendas", { cliente_id: cliente.id, data: hoje, situacao_id: aberta.id, itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "20,00" }], parcelas: [{ vencimento: hoje, valor: "20" }] });
  // «Em aberto» não lança no financeiro: a conta a receber do cliente vem direto pela API
  const api = { get };
  await post("/financeiro/contas-a-receber", {
    descricao: "Receber erro lista", competencia: hoje.slice(0, 7) + "-01", vencimento: hoje, valor: "20,00", pago: false, pessoa_id: cliente.id,
    plano_conta_id: await planoDeContas(api, "receita"), forma_pagamento_id: await formaDePagamento(api, "boleto"), conta_bancaria_id: await contaBancaria(api),
  });

  const casos: CasoDeErro[] = [
    { nome: "vendas", url: "/vendas", api: /\/v1\/vendas(\?|$)/, depois: (p) => p.getByText("Cliente Erro Lista"), vazio: (p) => p.getByText(/Nenhuma venda|Nenhum registro/i) },
    { nome: "lançamentos", url: "/financeiro/contas-a-receber", api: /\/v1\/financeiro\/contas-a-receber(\?|$)/, depois: (p) => p.getByText("Cliente Erro Lista"), vazio: (p) => p.getByText(/Nenhum lançamento|Nenhum registro|Nada encontrado/i) },
  ];
  // erro 500 (ApiError com status) não é repetido pelo query-client: só a 1ª chamada falha; a lista do dia a dia não confere o motivo
  for (const c of casos) await test.step(c.nome, () => conferirErroDeLista(page, { ...c, motivo: false }, { toque: celular, confere: "primeiro" }));

  // lista na tela + falha ao atualizar: a lista continua e só entra a faixa pequena
  await page.clock.install(); // o relógio anda sozinho; adiantar 16 s passa o staleTime (15 s) sem esperar
  await page.goto("/vendas");
  await expect(page.getByText("Cliente Erro Lista").first()).toBeVisible();
  await page.clock.fastForward(16_000);
  const f = await falharLista(page, /\/v1\/vendas(\?|$)/, 99);
  // sair e voltar pelas abas remonta a lista (cache velho): ela refaz a consulta com os dados antigos na tela
  await page.getByRole("tab", { name: "Orçamentos" }).click();
  await expect(page).toHaveURL(/\/orcamentos/);
  await page.getByRole("tab", { name: "Vendas", exact: true }).click();
  await expect(page.getByText("Não foi possível atualizar")).toBeVisible();
  expect(f.falhas()).toBeGreaterThan(0);
  await expect(page.getByText("Cliente Erro Lista").first()).toBeVisible();
  await expect(page.getByRole("alert").filter({ hasText: "Não foi possível carregar" })).toHaveCount(0);
  await f.parar();
  await page.getByRole("button", { name: "Tentar de novo" }).click();
  await expect(page.getByText("Não foi possível atualizar")).toHaveCount(0);
});

// OBS-08: erro inesperado (5xx) mostra o código da requisição com «Copiar»; sem código, ou em erro de validação (4xx), não mostra nada.
test("erro inesperado de lista mostra o código para copiar; sem código ou em 4xx não", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const celular = perfil(info).celular;
  await cadastrarEmpresa(page, "Erro Código", emailUnico("obs08", info), { nome: "Admin Código" });
  const rota = await falharEmOrdem(page, /\/v1\/vendas(\?|$)/, [
    { status: 500, headers: { "X-Request-Id": "req-e2e-obs08" } },
    { status: 500 },
    { status: 422, headers: { "X-Request-Id": "req-e2e-4xx" } },
  ]);
  await page.goto("/vendas");
  const erro = page.getByRole("alert").filter({ hasText: "Não foi possível carregar" });
  await expect(erro).toBeVisible();
  const codigo = page.getByTestId("codigo-erro");
  await expect(codigo).toContainText("req-e2e-obs08");
  const copiar = codigo.getByRole("button", { name: /Copiar/ });
  if (celular) {
    conferirAlturaDeToque((await copiar.boundingBox())!.height);
    expect(await codigo.evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
  }
  await copiar.click();
  await expect(codigo.getByRole("status")).toContainText(/Código copiado|Não foi possível copiar/);
  await semRolagemLateral(page);

  await page.getByRole("button", { name: "Tentar de novo" }).click(); // 500 sem id: nada de código
  await expect(erro).toBeVisible();
  await expect(codigo).toHaveCount(0);

  await page.getByRole("button", { name: "Tentar de novo" }).click(); // 422 de validação: nada de código, mesmo com o cabeçalho
  await expect(erro).toBeVisible();
  await expect(codigo).toHaveCount(0);
  expect(rota.chamadas()).toBeGreaterThanOrEqual(3);

  await page.getByRole("button", { name: "Tentar de novo" }).click(); // a API de verdade volta
  await expect(erro).toHaveCount(0);
});
