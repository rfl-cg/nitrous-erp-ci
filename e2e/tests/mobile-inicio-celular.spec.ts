import { expect, test } from "@playwright/test";
import { hoje } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar, SENHA } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { respostaProblema } from "./helpers/falhar-rota";
import { TEMAS, aplicarTema, verificaLayout } from "./helpers/layout";
import { ehCelular } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";

// CEL-03: o Início do celular mostra o dia por permissão e cada bloco abre a lista já filtrada; o painel inteiro fica em `/painel`.
// Computador e tablet seguem no Painel de sempre, e `/painel` neles leva ao Início.

const DIA = hoje(); // data-real: a conta «vence hoje» e o Início usa o dia do servidor
const VENCIDA = "2026-01-10";
const LAYOUT = { navegacao: ".inicio-cel, .cel-barra" };

test("o Início mostra o dia, abre as listas filtradas e leva ao painel completo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const api = await empresaPorApi(request, { prefixo: "iniciocel", empresa: "Inicio Celular E2E", nome: "Dora Dona", base }, info);
  const conta = await contaBancaria(api);
  const forma = await formaDePagamento(api, "boleto");
  const pessoa = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Mercadinho Nossa Senhora da Conceição do Alto da Boa Vista" })).id as string;
  const lancar = async (tela: "receber" | "pagar", descricao: string, vencimento: string, valor: string) =>
    api.post(`/financeiro/contas-a-${tela}`, {
      descricao, competencia: vencimento, vencimento, valor, forma_pagamento_id: forma, conta_bancaria_id: conta,
      plano_conta_id: await planoDeContas(api, tela === "receber" ? "receita" : "despesa"), ...(tela === "receber" ? { pessoa_id: pessoa } : {}),
    });
  await lancar("receber", "Boleto que vence hoje", DIA, "1234567,89");
  await lancar("receber", "Boleto para depois", "2099-01-10", "50,00");
  await lancar("pagar", "Aluguel atrasado", VENCIDA, "860,00");
  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto("/");

  if (!(await ehCelular(page))) {
    await expect(page.getByRole("button", { name: "Personalizar" })).toBeVisible();
    await expect(page.getByTestId("inicio-celular")).toHaveCount(0);
    await page.goto("/painel");
    await expect(page.getByRole("button", { name: "Personalizar" })).toBeVisible();
    await expect(page.getByTestId("inicio-celular")).toHaveCount(0);
    return;
  }

  const inicio = page.getByTestId("inicio-celular");
  await expect(inicio.getByRole("heading", { level: 1, name: /Dora/ })).toBeVisible();
  await expect(inicio.getByTestId("inicio-vendas-valor")).toContainText(/R\$\s0,00/);
  await expect(inicio.getByTestId("inicio-receber-valor")).toContainText(/R\$\s1\.234\.567,89/);
  await expect(inicio.getByTestId("inicio-receber")).toContainText("1 conta");
  await expect(inicio.getByTestId("inicio-pagar")).toContainText("Nenhuma conta");
  await expect(inicio.getByTestId("inicio-pagar-vencidas")).toContainText("1 conta a pagar vencida");
  await expect(inicio.getByTestId("inicio-pagar-vencidas")).toContainText(/R\$\s860,00/);
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await verificaLayout(page, LAYOUT);
    await info.attach(`inicio-${tema}`, { body: await page.screenshot({ fullPage: true }), contentType: "image/png" });
  }
  await aplicarTema(page, "light");

  await inicio.getByRole("link", { name: "A receber hoje" }).click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-receber\?status=vencem_hoje$/);
  await expect(page.getByText("Boleto que vence hoje").first()).toBeVisible();
  await expect(page.getByText("Boleto para depois")).toHaveCount(0);

  await page.goto("/");
  await page.getByTestId("inicio-pagar-vencidas").click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar\?status=atrasado$/);
  await expect(page.getByText("Aluguel atrasado").first()).toBeVisible(); // vencida em outro mês: a lista abre em todo o período

  await page.goto("/");
  await page.getByTestId("inicio-painel").click();
  await expect(page).toHaveURL(/\/painel$/);
  await expect(page.getByRole("button", { name: "Personalizar" })).toBeVisible();

  // erro na consulta do painel: mostra «Tentar novamente» e não afirma «Nenhuma pendência.»
  await page.route("**/v1/painel/dados", (r) => r.fulfill(respostaProblema(500, "Falha simulada")));
  await page.goto("/");
  await page.reload();
  await expect(page.getByRole("button", { name: "Tentar novamente" }).first()).toBeVisible();
  await expect(page.getByTestId("inicio-sem-pendencias")).toHaveCount(0);
  await page.unroute("**/v1/painel/dados");
  await page.getByRole("button", { name: "Tentar novamente" }).first().click();
  await expect(page.getByTestId("inicio-receber-valor")).toContainText(/R\$\s1\.234\.567,89/);

  // sem conexão: aviso visível na tela
  await page.context().setOffline(true);
  await expect(page.getByTestId("inicio-sem-conexao")).toBeVisible();
  await page.context().setOffline(false);
});

test("quem não tem o financeiro nem as vendas não vê os valores", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const api = await empresaPorApi(request, { prefixo: "inicioest", empresa: "Inicio Estoque E2E", nome: "Dora Dona", base }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  const grupo = (await api.post("/grupos-acesso", { nome: "Só estoque", permissoes: ["itens.produtos.ver", "relatorios.estoque.ver", "agenda.ver"] })).id as string;
  const email = `estoque.${api.email}`;
  await api.post("/funcionarios", { nome: "Elias Estoque", email, lojas: [loja], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } });
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/");
  if (!(await ehCelular(page))) return; // o Painel por permissão já é coberto pelos specs dele

  const inicio = page.getByTestId("inicio-celular");
  await expect(inicio.getByTestId("inicio-sem-pendencias")).toBeVisible();
  await expect(inicio.getByTestId("inicio-vendas")).toHaveCount(0);
  await expect(inicio.getByTestId("inicio-receber")).toHaveCount(0);
  await expect(inicio.getByTestId("inicio-pagar")).toHaveCount(0);
  await expect(inicio).not.toContainText("R$");
});
