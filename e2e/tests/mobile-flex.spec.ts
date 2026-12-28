import { expect, test } from "@playwright/test";
import { API_BASE } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { clienteApi, emailUnico, entrar, SENHA } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CRM-G11: saldo flex do vendedor. O gestor liga e define a verba, ajusta o saldo com motivo; o vendedor vê o próprio extrato,
// gasta o saldo num desconto acima do teto (sem código de gerente) e não vê a configuração nem a equipe.
// Roda no computador e nos perfis de celular e tablet.

// A medida de sempre: a janela como referência, 1 px de folga e repetida até assentar o layout.
const RODAPE = { referencia: "janela", tolerancia: 1, repetir: true } as const;

test("saldo flex: gestor liga e ajusta, vendedor gasta no desconto e vê o extrato", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.medio);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "flex", empresa: "Flex E2E", nome: "Dono Flex", base: API_BASE }, info);

  // preparo: loja, produto, cliente e o vendedor (teto de 10%)
  const lojas = await get("/lojas");
  const prod = (await post("/produtos", { nome: "Arroz flex", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "50" }] })).id as string;
  const cliente = (await post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Flex", razao_social: "Mercado Flex Ltda", email: emailUnico("cliente.flex", info) })).id as string;
  const vendedorGrupo = (await post("/grupos-acesso", { nome: "Vendedor flex", permissoes: ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "itens.produtos.ver", "cadastros.clientes.ver"] })).id as string;
  const emailV = emailUnico("vendedor.flex", info);
  const func = (
    await post("/funcionarios", {
      nome: "Paulo Vendedor",
      email: emailV,
      lojas: [lojas[0].id],
      desconto_max_pct: "10",
      horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
      acesso: { permitir: true, grupo_id: vendedorGrupo, senha: SENHA },
    })
  ).id as string;

  // o gestor liga o flex pela tela
  await entrar(page, email, { aguardarSaida: true, exato: true });
  await page.goto("/vendas/flex");
  await expect(page.getByTestId("flex-config")).toBeVisible();
  await page.getByRole("switch", { name: "Saldo flex ativado" }).click();
  await page.getByLabel("Verba sobre o faturado em %").fill("2");
  await page.getByTestId("flex-salvar").click();
  await expect(page.getByText("Configuração do saldo flex salva.")).toBeVisible();
  await page.reload();
  await expect(page.getByRole("switch", { name: "Saldo flex ativado" })).toHaveAttribute("aria-checked", "true");
  await expect(page.getByLabel("Verba sobre o faturado em %")).toHaveValue("2.00");

  // ajusta o saldo do vendedor, com motivo
  const linha = page.getByTestId("flex-linha-equipe").filter({ hasText: "Paulo Vendedor" });
  await linha.getByTestId("flex-ajustar").click();
  await page.getByLabel("Valor do ajuste").fill("50,00");
  await expect(page.getByTestId("flex-confirmar-ajuste")).toBeDisabled();
  await page.getByLabel("Motivo do ajuste").fill("Bônus da meta");
  await page.getByTestId("flex-confirmar-ajuste").click();
  await expect(linha).toContainText("50,00");
  await linha.getByRole("button", { name: "Extrato" }).click();
  await expect(page.getByTestId("flex-saldo")).toContainText("50,00");
  await expect(page.getByTestId("flex-movimentos")).toContainText("Ajuste do gestor");
  await expect(page.getByTestId("flex-movimentos")).toContainText("Bônus da meta");
  await semRolagemLateral(page, RODAPE);

  // o vendedor gasta o saldo: 30% de desconto (teto 10%) passa sem código de gerente
  const loginV = await request.post(API_BASE + "/v1/auth/login", { data: { email: emailV, senha: SENHA } });
  expect(loginV.ok(), await loginV.text()).toBeTruthy();
  const vendedor = clienteApi(request, { Authorization: `Bearer ${(await loginV.json()).access_token as string}` }, { base: API_BASE });
  const pedido = { cliente_id: cliente, data: "2026-12-01", condicao: "avista", itens: [{ item_id: prod, quantidade: "2", desconto: "30", desconto_tipo: "percentual" }] };
  const sem = await vendedor.chamar("POST", "/orcamentos", pedido, { status: 201 });
  expect(sem.flex.consumo).not.toBe("0.00");
  // sem saldo para outro igual: a recusa pede o código de gerente
  await post("/vendas-flex/ajustes", { funcionario_id: func, valor: "-1000", motivo: "Zera para o teste" });
  const recusa = await vendedor.resposta("POST", "/orcamentos", pedido);
  expect(recusa.status()).toBe(422);
  expect(await recusa.text()).toContain("saldo flex");

  // o vendedor vê o próprio extrato (com o consumo) e não vê a configuração nem a equipe
  const ctxV = await contextoDoPerfil(browser, info);
  try {
    const pv = await ctxV.newPage();
    await entrar(pv, emailV, { aguardarSaida: true, exato: true });
    await pv.goto("/vendas/flex");
    await expect(pv.getByTestId("flex-extrato")).toBeVisible();
    await expect(pv.getByTestId("flex-movimentos")).toContainText("Desconto além do teto");
    await expect(pv.getByTestId("flex-movimentos")).toContainText("Ajuste do gestor");
    await expect(pv.getByTestId("flex-config")).toHaveCount(0);
    await expect(pv.getByTestId("flex-equipe")).toHaveCount(0);
    await semRolagemLateral(pv, RODAPE);
  } finally {
    await ctxV.close();
  }
});
