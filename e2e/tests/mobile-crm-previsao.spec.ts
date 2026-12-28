import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { hoje } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { expect, test } from "@playwright/test";
import { emTodasAsLarguras, semRolagemLateral, verificaLayout } from "./helpers/layout";

// CRM-G03: previsão de vendas do CRM (por mês e vendedor, contra a meta) no hub de relatórios e o widget do Painel.
// Roda no computador e em todos os perfis de toque; sem asserção amarrada ao nome do perfil.

const run = Date.now().toString(36);

test("previsão do CRM: relatório do hub com ponderado, meta e % da meta, e widget do painel", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "previsao", empresa: "Previsao E2E", nome: "Dono Previsao", base }, info);
  const { email, get, post, put } = api;
  const lojas = await get("/lojas");
  const vend = await post("/funcionarios", { nome: "Vera Previsao", lojas: [lojas[0].id], acesso: { permitir: false } });
  const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: `Mercearia Previsao ${run}`, vendedor_id: vend.id });
  const etapas = await get("/crm-campo/oportunidade-etapas");
  const negociacao = etapas.find((e: { nome: string }) => e.nome === "Negociação").id as string;
  const dia = hoje(); // data-real: a previsão e a meta são do mês corrente
  const mes = dia.slice(0, 7);
  // negociação (60%) de 2000 fechando no mês = 1200 ponderado; meta do mês 4000 = 30,0% da meta
  await post("/crm-campo/oportunidades", { titulo: "Gôndola previsão", cliente_id: cliente.id, vendedor_id: vend.id, valor: "2000", etapa_id: negociacao, previsao: `${mes}-28` });
  await put(`/crm-campo/metas/${vend.id}`, { mes, valor: "4000,00" });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto("/relatorios/vendas");
  await expect(page.getByTestId("relatorio-crm-previsao")).toBeVisible();
  await page.getByTestId("relatorio-crm-previsao").click();
  await expect(page.getByRole("heading", { name: /Previsão de vendas do CRM/ })).toBeVisible();
  await expect(page.getByTestId("rel-cartoes")).toContainText("Valor ponderado");
  await expect(page.getByTestId("rel-cartoes")).toContainText("30.0%");
  const tabela = page.getByTestId("rel-tabela");
  await expect(tabela).toContainText("Vera Previsao");
  await expect(tabela).toContainText(mes);
  if (info.project.use.isMobile) await verificaLayout(page, { navegacao: ".top, .gv" });

  // o widget do Painel (pelo mesmo motor que a tela usa)
  const dados = await (await request.post(base + "/v1/painel/dados", { headers: api.cabecalho, data: { de: dia, ate: dia, widgets: [{ uid: "p", tipo: "crm_previsao", opcoes: {} }] } })).json();
  expect(dados.p.status).toBe("ok");
  expect(dados.p.dados.total).toBe("1200.00");
  expect(dados.p.dados.itens[0].rotulo).toMatch(/\d{4}$/);

  // sem estouro horizontal em nenhuma largura, nos dois temas
  await emTodasAsLarguras(page, async ({ width, tema }) => {
    await semRolagemLateral(page, { referencia: "janela", repetir: true, mensagem: `Estouro em ${width}px / ${tema}` });
  });
});
