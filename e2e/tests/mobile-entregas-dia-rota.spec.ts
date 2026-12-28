import { caixaParaEntregadores } from "./helpers/entregas";
import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { apiLogada, emailUnico, cadastrarEmpresa } from "./helpers/empresa";
import { hoje as hojeBR, somarDias } from "./datas";
import { TEMPO } from "./helpers/tempos";

// ENT-01 e ENT-03: Vendas › Entregas › Nova carga mostra os pedidos do dia (hoje e atrasadas por padrão, datas, sem data, grupos por
// bairro) e monta a carga da seleção; na carga, «Otimizar a rota» ordena as paradas, mostra km, chegada prevista e o mapa. Usa os mapas
// falsos (NITROUS_MAPAS_FAKE). Roda também nos perfis de toque: sem rolagem lateral e alvos de 44 px.

// o servidor conta o dia em Brasília (br.Hoje): as datas daqui também, via hoje() de ./datas
test("pedidos do dia e rota otimizada da carga", async ({ page, isMobile }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const minimo = isMobile ? 44 : 0;
  const email = emailUnico("ent.dia", info);
  await cadastrarEmpresa(page, "Entregas do Dia E2E", email, { nome: "Admin Dia" });
  const { cabecalho, get, post } = await apiLogada(page.request, email);

  // ---- preparo: 4 vendas faturadas (hoje, atrasada, próximos dias, sem data) em dois bairros ----
  const lojaId = (await get("/lojas"))[0].id as string;
  const tabela = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const item = (await post("/produtos", { nome: "Arroz Dia Rota", custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "500" }] })).id as string;
  const formas = (await get("/formas-pagamento")) as { id: string }[];
  const hoje = hojeBR();
  const venda = async (nome: string, rua: string, bairro: string, prazo?: string) => {
    const cli = (await post("/clientes", { tipo_pessoa: "PF", nome, enderecos: [{ principal: true, logradouro: rua, numero: "10", bairro, cidade: "Salvador", uf: "BA" }] })).id as string;
    return post("/vendas", { cliente_id: cli, data: hoje, itens: [{ item_id: item, quantidade: "1" }], ...(prazo ? { prazo_entrega: prazo } : {}), parcelas: [{ vencimento: hoje, valor: "10,00", forma_id: formas[0]!.id }] });
  };
  await venda("Cliente Barra Um", "Rua Alfa", "Barra", hojeBR());
  await venda("Cliente Barra Dois", "Rua Beta", "Barra", somarDias(hojeBR(), -1));
  await venda("Cliente Pituba", "Rua Gama", "Pituba", hojeBR());
  await venda("Cliente Futuro", "Rua Delta", "Pituba", somarDias(hojeBR(), 5));
  await venda("Cliente Sem Data", "Rua Epsilon", "Centro");
  const diego = (await post("/funcionarios", { nome: "Diego Entregador", lojas: [lojaId], acesso: { permitir: false } })).id as string;
  await caixaParaEntregadores(page.request, cabecalho, [diego]); // as vendas em dinheiro vêm com «Receber» marcado

  // ---- ENT-01: os pedidos do dia ----
  await page.goto("/vendas/entregas");
  await page.getByTestId("entregas-nova-carga").click();
  await expect(page.getByTestId("entregas-filtros")).toBeVisible();
  await expect(page.getByTestId("entregas-prazo-hoje")).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByTestId("entregas-venda")).toHaveCount(3); // hoje (2) e atrasada (1)
  await expect(page.getByTestId("entregas-grupo")).toHaveCount(2); // Barra e Pituba
  await expect(page.getByText("atrasada", { exact: true })).toBeVisible();
  await page.getByTestId("entregas-prazo-sem").click();
  await expect(page.getByTestId("entregas-venda")).toHaveCount(1);
  await page.getByTestId("entregas-prazo-proximas").click();
  await expect(page.getByTestId("entregas-venda")).toHaveCount(1);
  await page.getByTestId("entregas-prazo-intervalo").click();
  await page.getByTestId("entregas-prazo-de").fill(somarDias(hojeBR(), -1));
  await page.getByTestId("entregas-prazo-ate").fill(hojeBR());
  await expect(page.getByTestId("entregas-venda")).toHaveCount(3);
  await page.getByTestId("entregas-prazo-todas").click();
  await expect(page.getByTestId("entregas-venda")).toHaveCount(5);
  await page.getByTestId("entregas-ordem").selectOption("cidade");
  await expect(page.getByTestId("entregas-grupo").first()).toBeVisible();
  await page.getByTestId("entregas-ordem").selectOption("bairro");
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });

  // escolhe todas as vendas do bairro Barra de uma vez (a seleção sobrevive à troca de filtro)
  await page.getByTestId("entregas-prazo-hoje").click();
  const barra = page.getByTestId("entregas-grupo").filter({ hasText: "Barra" });
  await barra.getByTestId("entregas-grupo-todas").check();
  await page.getByTestId("entregas-prazo-sem").click();
  await page.getByTestId("entregas-venda").first().check();
  await expect(page.getByTestId("entregas-montar")).toContainText("(3)");
  await page.getByTestId("entregas-entregador").selectOption({ label: "Diego Entregador" });
  await page.getByTestId("entregas-montar").click();

  // ---- ENT-03: otimizar a rota da carga ----
  await expect(page.getByTestId("entrega-detalhe")).toBeVisible();
  await expect(page.getByTestId("entrega-parada")).toHaveCount(3);
  await expect(page.getByTestId("entrega-mapa")).toHaveCount(0); // ainda não otimizou
  await page.getByTestId("entrega-otimizar").click();
  const resumo = page.getByTestId("entrega-rota-resumo");
  await expect(resumo).toContainText("km");
  await expect(page.getByTestId("entrega-mapa")).toBeVisible();
  await expect(page.getByTestId("entrega-mapa")).toHaveAttribute("data-pinos", "3");
  await expect(page.getByTestId("entrega-eta").first()).toContainText("primeira parada");
  await expect(page.getByTestId("entrega-otimizar")).toContainText("Reotimizar");
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });

  // a ordem à mão continua valendo: o cálculo velho some e dá para reotimizar
  await page.getByRole("button", { name: "Descer na rota" }).first().click();
  await expect(resumo).toContainText("A ordem foi alterada manualmente");
  await page.getByTestId("entrega-otimizar").click();
  await expect(resumo).toContainText("km");
});
