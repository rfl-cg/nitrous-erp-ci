import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { hoje } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { expect, test } from "@playwright/test";
import { emTodasAsLarguras, semRolagemLateral, verificaLayout } from "./helpers/layout";

// CRM-G09: relatórios do funil do CRM (conversão e tempo por etapa, ganhos e perdas com motivo, pipeline) e os widgets do Painel.
// Roda no computador e em todos os perfis de toque; sem asserção amarrada ao nome do perfil.

const run = Date.now().toString(36);

test("funil do CRM: relatórios do hub com conversão, tempo, motivos e pipeline, e widgets do painel", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "funil", empresa: "Funil E2E", nome: "Dono Funil", base }, info);
  const { email, get, post } = api;
  const lojas = await get("/lojas");
  const vend = await post("/funcionarios", { nome: "Vera Funil", lojas: [lojas[0].id], acesso: { permitir: false } });
  const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: `Mercearia Funil ${run}`, vendedor_id: vend.id });
  const motivo = await post("/motivos-perda", { nome: "Preço alto" });
  const etapas = await get("/crm-campo/oportunidade-etapas");
  const etapa = (n: string) => etapas.find((e: { nome: string }) => e.nome === n).id as string;
  const nova = async (titulo: string, valor: string) => (await post("/crm-campo/oportunidades", { titulo, cliente_id: cliente.id, valor })).id as string;
  const mover = (id: string, etapaNome: string, extra: object = {}) => post(`/crm-campo/oportunidades/${id}/mover`, { etapa_id: etapa(etapaNome), ...extra });
  const g = await nova("Gôndola de café", "1000");
  await mover(g, "Negociação");
  await mover(g, "Ganho");
  const p = await nova("Linha de limpeza", "2000");
  await mover(p, "Perdido", { motivo_perda_id: motivo.id });
  await nova("Vitrine nova", "500");

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto("/relatorios/vendas");
  for (const id of ["crm-funil", "crm-ganhos-perdas", "crm-pipeline"]) await expect(page.getByTestId(`relatorio-${id}`)).toBeVisible();

  await page.getByTestId("relatorio-crm-funil").click();
  await expect(page.getByRole("heading", { name: /Funil do CRM/ })).toBeVisible();
  await expect(page.getByTestId("rel-cartoes")).toContainText("Criadas");
  await expect(page.getByTestId("rel-cartoes")).toContainText("50.0%"); // taxa de ganho = ganhas ÷ (ganhas + perdidas) = 1 ÷ 2
  const tabela = page.getByTestId("rel-tabela");
  await expect(tabela).toContainText("Proposta");
  await expect(tabela).toContainText("Negociação");
  await expect(tabela).toContainText("Perdido");

  await page.goto("/relatorios/vendas/crm-ganhos-perdas");
  await expect(page.getByRole("heading", { name: "Ganhos e perdas do CRM" })).toBeVisible();
  await expect(page.getByTestId("rel-tabela")).toContainText("Preço alto");
  await expect(page.getByTestId("rel-cartoes")).toContainText("anterior");

  await page.goto("/relatorios/vendas/crm-pipeline");
  await expect(page.getByRole("heading", { name: "Pipeline do CRM" })).toBeVisible();
  await expect(page.getByTestId("rel-tabela")).toContainText("Proposta");
  await expect(page.getByTestId("rel-cartoes")).toContainText("Valor em aberto");
  if (info.project.use.isMobile) await verificaLayout(page, { navegacao: ".top, .gv" });

  // os widgets do Painel (pelo mesmo motor que a tela usa)
  const dia = hoje(); // data-real: o painel do dia consulta o período de hoje
  const dados = await (await request.post(base + "/v1/painel/dados", { headers: api.cabecalho, data: { de: dia, ate: dia, widgets: [{ uid: "p", tipo: "crm_pipeline", opcoes: {} }, { uid: "f", tipo: "crm_funil", opcoes: {} }] } })).json();
  expect(dados.p.status).toBe("ok");
  expect(dados.p.dados.total).toBe("500.00");
  expect(dados.f.dados.itens[0].rotulo).toBe("Proposta");

  // sem estouro horizontal em nenhuma largura, nos dois temas
  await emTodasAsLarguras(page, async ({ width, tema }) => {
    await semRolagemLateral(page, { referencia: "janela", repetir: true, mensagem: `Estouro em ${width}px / ${tema}` });
  });
});
