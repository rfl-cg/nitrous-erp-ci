import { mkdirSync } from "node:fs";
import { expect, test, type Page } from "@playwright/test";
import { hoje, somarDias } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar, SENHA } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { respostaProblema } from "./helpers/falhar-rota";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { TEMAS, aplicarTema, semRolagemLateral } from "./helpers/layout";
import { ehCelular } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";

// TEMPORÁRIO (CEL-03): capturas de conferência visual em 390 e 360 px (claro, escuro, texto 200%, nomes longos, R$ 1.234.567,89, vazio, offline e erro).
// data-real-arquivo: capturas do dia de hoje para o Início e o Hoje do celular

const DIA = hoje();
const VENCIDA = "2026-01-10";

const dobrarTexto = (page: Page) =>
  page.evaluate(() => {
    const els = [...document.querySelectorAll<HTMLElement>("body *")];
    const tamanhos = els.map((e) => parseFloat(getComputedStyle(e).fontSize));
    els.forEach((e, i) => (e.style.fontSize = `${tamanhos[i] * 2}px`));
  });

const foto = async (page: Page, largura: number, nome: string) => {
  await semEsqueleto(page);
  await expect(page.locator(".spinner")).toHaveCount(0);
  await page.evaluate(() => document.fonts.ready);
  await assentar(page);
  await page.screenshot({ path: `test-results/telas/${largura}-${nome}.png`, fullPage: true });
};

test("capturas CEL-03: Início do dono e Hoje do vendedor", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo * 3);
  mkdirSync("test-results/telas", { recursive: true });
  const api = await empresaPorApi(request, { prefixo: "cel03pr", empresa: "Distribuidora Nossa Senhora da Conceição do Alto da Boa Vista Ltda", nome: "Dora Dona", base }, info);
  const largura = page.viewportSize()!.width;
  const loja = (await api.get("/lojas"))[0].id as string;
  const conta = await contaBancaria(api);
  const forma = await formaDePagamento(api, "boleto");
  const recPlano = await planoDeContas(api, "receita");
  const despPlano = await planoDeContas(api, "despesa");
  const cliente = (await api.post("/clientes", {
    tipo_pessoa: "PF",
    nome: "Padaria e Confeitaria Nossa Senhora da Conceição do Alto da Boa Vista Ltda",
    celular: "(75) 99999-0009",
    enderecos: [{ principal: true, logradouro: "Avenida Presidente Getúlio Vargas de Albuquerque", numero: "1450", bairro: "Centro Histórico", cidade: "Salvador", uf: "BA" }],
  })).id as string;
  const prod = (await api.post("/produtos", {
    nome: "Café Torrado Especial 500 g",
    custo: "10,00",
    lojas: [{ loja_id: loja, atual: "500" }],
  })).id as string;
  await api.post("/produtos", {
    nome: "Detergente Líquido Neutro Concentrado Embalagem Econômica 5 L",
    custo: "10,00",
    lojas: [{ loja_id: loja, atual: "2", minimo: "10" }],
  });
  const sits = (await api.get("/situacoes-pedido")) as { id: string; nome: string; etapa: string }[];
  const concretizada = sits.find((x) => x.nome === "Concretizada" && x.etapa !== "orcamento")!.id;
  // vendas nos últimos 7 dias + semana anterior para preencher as barras e a comparação
  for (const [dias, qtd] of [[7, "20"], [5, "30"], [4, "18"], [3, "40"], [2, "12"], [1, "45"], [0, "24"]] as const) {
    await api.post("/vendas", { cliente_id: cliente, data: somarDias(DIA, -dias), situacao_id: concretizada, itens: [{ item_id: prod, quantidade: qtd, valor_unit: "85,41" }] });
  }
  await api.post("/financeiro/contas-a-receber", { descricao: "Boleto grande de hoje", competencia: DIA, vencimento: DIA, valor: "1234567,89", forma_pagamento_id: forma, conta_bancaria_id: conta, plano_conta_id: recPlano, pessoa_id: cliente });
  await api.post("/financeiro/contas-a-pagar", { descricao: "Fornecedor de hoje", competencia: DIA, vencimento: DIA, valor: "860,00", forma_pagamento_id: forma, conta_bancaria_id: conta, plano_conta_id: despPlano });
  await api.post("/financeiro/contas-a-pagar", { descricao: "Aluguel atrasado", competencia: VENCIDA, vencimento: VENCIDA, valor: "4200,00", forma_pagamento_id: forma, conta_bancaria_id: conta, plano_conta_id: despPlano });

  // 1) Início cheio (dono): claro, escuro, 200%, offline e erro
  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto("/");
  if (!(await ehCelular(page))) return;
  const inicio = page.getByTestId("inicio-celular");
  await expect(inicio.getByTestId("inicio-receber-valor")).toContainText(/R\$\s1\.234\.567,89/);
  await expect(inicio.getByTestId("inicio-estoque")).toBeVisible();
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await foto(page, largura, `inicio-cheio-${tema}`);
  }
  await aplicarTema(page, "light");
  await dobrarTexto(page);
  await semRolagemLateral(page, { mensagem: `rolagem lateral no Início 200% em ${largura}` });
  await foto(page, largura, "inicio-200-light");

  // offline
  await page.reload();
  await expect(inicio.getByTestId("inicio-receber-valor")).toBeVisible();
  await page.context().setOffline(true);
  await expect(inicio.getByTestId("inicio-sem-conexao")).toBeVisible();
  await foto(page, largura, "inicio-offline-light");
  await page.context().setOffline(false);

  // erro
  await page.route("**/v1/painel/dados", (r) => r.fulfill(respostaProblema(500, "Falha simulada")));
  await page.reload();
  await expect(page.getByRole("button", { name: "Tentar novamente" }).first()).toBeVisible();
  await foto(page, largura, "inicio-erro-light");
  await page.unroute("**/v1/painel/dados");

  // 2) Início vazio (perfil estoque + agenda sem pendências nem compromissos)
  const gEst = (await api.post("/grupos-acesso", { nome: "Só agenda", permissoes: ["agenda.ver"] })).id as string;
  const emailVazio = `vazio.${api.email}`;
  await api.post("/funcionarios", { nome: "Elias Vazio", email: emailVazio, lojas: [loja], acesso: { permitir: true, grupo_id: gEst, senha: SENHA } });
  await entrar(page, emailVazio, { exato: true, aguardarSaida: true });
  await page.goto("/");
  await expect(page.getByTestId("inicio-celular")).toBeVisible();
  await expect(page.getByText("Nenhum compromisso para hoje.")).toBeVisible();
  await foto(page, largura, "inicio-vazio-light");

  // 3) Hoje do vendedor: cheio (claro, escuro, 200%, offline, erro) e vazio
  const gVend = (await api.post("/grupos-acesso", {
    nome: "Vendedor Prints",
    permissoes: ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver", "cadastros.clientes.ver", "rotas.visitar", "agenda.ver", "agenda.editar"],
  })).id as string;
  const emailVend = `vend.${api.email}`;
  const vendedor = (await api.post("/funcionarios", { nome: "Hugo Vendedor", email: emailVend, lojas: [loja], acesso: { permitir: true, grupo_id: gVend, senha: SENHA } })).id as string;
  const cliente1 = (await api.post("/clientes", {
    tipo_pessoa: "PF", nome: "Padaria e Confeitaria Nossa Senhora da Conceição do Alto da Boa Vista Ltda", vendedor_id: vendedor, celular: "(75) 99999-0009",
    enderecos: [{ principal: true, logradouro: "Avenida Presidente Getúlio Vargas de Albuquerque", numero: "1450", bairro: "Centro Histórico", cidade: "Salvador", uf: "BA" }],
  })).id as string;
  const cliente2 = (await api.post("/clientes", {
    tipo_pessoa: "PF", nome: "Mercearia Dois Irmãos do Jardim Esperança", vendedor_id: vendedor, celular: "(75) 99999-0010",
    enderecos: [{ principal: true, logradouro: "Travessa da Paz", numero: "7", bairro: "Centro", cidade: "Salvador", uf: "BA" }],
  })).id as string;
  await api.put(`/rotas-visita/ancoras/${cliente1}`, { lat: -12.9714, lng: -38.5014 });
  await api.post("/rotas-visita", { vendedor_id: vendedor, data: DIA, nome: "Centro", paradas: [{ cliente_id: cliente1 }, { cliente_id: cliente2 }] });
  await api.put(`/crm-campo/metas/${vendedor}`, { mes: DIA.slice(0, 7), valor: "18000,00" });
  const lv = await request.post(`${base}/v1/auth/login`, { data: { email: emailVend, senha: SENHA } });
  const hv = { Authorization: `Bearer ${((await lv.json()) as { access_token: string }).access_token}` };
  await request.post(`${base}/v1/agenda/itens`, { headers: hv, data: { tipo: "retorno", titulo: "Retorno ao Bar do Zé sobre cotação de arroz", descricao: "Cotação de arroz solicitada", dia_todo: true, inicio: `${somarDias(DIA, -1)}T00:00:00-03:00`, pessoa_id: cliente1 } });
  await request.post(`${base}/v1/agenda/itens`, { headers: hv, data: { tipo: "tarefa", titulo: "Conferir expositor promocional", dia_todo: true, inicio: `${DIA}T00:00:00-03:00` } });

  await entrar(page, emailVend, { exato: true, aguardarSaida: true });
  await page.goto("/campo/hoje");
  await expect(page.getByTestId("hoje-parada")).toHaveCount(2);
  await expect(page.getByTestId("hoje-meta")).toBeVisible();
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await foto(page, largura, `hoje-cheio-${tema}`);
  }
  await aplicarTema(page, "light");
  await dobrarTexto(page);
  await semRolagemLateral(page, { mensagem: `rolagem lateral no Hoje 200% em ${largura}` });
  await foto(page, largura, "hoje-200-light");

  // Hoje offline
  await page.reload();
  await expect(page.getByTestId("hoje-parada")).toHaveCount(2);
  await page.context().setOffline(true);
  await expect(page.getByTestId("hoje-offline")).toBeVisible();
  await foto(page, largura, "hoje-offline-light");
  await page.context().setOffline(false);

  // Hoje vazio (vendedor sem rota nem agenda)
  const emailVendVazio = `vendvazio.${api.email}`;
  await api.post("/funcionarios", { nome: "Vitor Vazio", email: emailVendVazio, lojas: [loja], acesso: { permitir: true, grupo_id: gVend, senha: SENHA } });
  await entrar(page, emailVendVazio, { exato: true, aguardarSaida: true });
  await page.goto("/campo/hoje");
  await expect(page.getByText("Nenhuma visita hoje")).toBeVisible();
  await foto(page, largura, "hoje-vazio-light");

  // Hoje erro (500 em /campo/rota e /agenda)
  await page.route("**/v1/campo/rota*", (r) => r.fulfill(respostaProblema(500, "Falha simulada")));
  await page.route("**/v1/agenda*", (r) => r.fulfill(respostaProblema(500, "Falha simulada")));
  await page.reload();
  await expect(page.getByRole("button", { name: "Tentar novamente" }).first()).toBeVisible();
  await foto(page, largura, "hoje-erro-light");
  await page.unroute("**/v1/campo/rota*");
  await page.unroute("**/v1/agenda*");
});
