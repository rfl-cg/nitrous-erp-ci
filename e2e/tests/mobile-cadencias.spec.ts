import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { semRolagemLateral, verificaLayout } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// data-real-arquivo: o D+0 de uma inscrição é o dia do servidor (preparo e asserção saem do mesmo `passo.dia` devolvido pela API, sem data do teste).
// CRM-G04: cadências de contato. O gestor monta o modelo (ligar no D+0, WhatsApp no D+2), inscreve o cliente pela ficha, o passo do dia aparece na
// aba «Cadências» e na Agenda, o WhatsApp não é oferecido sem consentimento do contato, e o vendedor conclui o passo e para a cadência.
// Sem asserção amarrada ao nome do perfil: só isMobile e a largura da janela.

const run = Date.now().toString(36);

test("cadências: modelo, inscrição pela ficha, passo feito, Agenda e parar", async ({ browser, isMobile }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const page = await browser.newPage();
  const largura = page.viewportSize()?.width ?? 1280;
  const minimo = isMobile || largura < 1100 ? 44 : 0;
  const email = emailUnico("cadencias", info);
  await cadastrarEmpresa(page, `Cadencias E2E ${largura} ${run}`, email, { nome: "Admin Cadencias" });
  const { cabecalho, get, post } = await apiLogada(page.request, email);
  const nomeCliente = `Mercearia Cadência ${run}`;
  const cliente = (await post("/clientes", { tipo_pessoa: "PF", nome: nomeCliente, enderecos: [{ principal: true, logradouro: "Rua das Cadências", numero: "1", bairro: "Centro", cidade: "Salvador", uf: "BA" }] })).id as string;
  const nomeModelo = `Cliente novo ${run}`;

  // 1) o gestor monta o modelo pela tela
  await page.goto("/vendas/crm-campo?aba=cadencias");
  await expect(page.getByTestId("crm-cadencias-tab")).toBeVisible();
  await expect(page.getByText("Nenhuma cadência em andamento")).toBeVisible();
  await page.getByTestId("cad-modelos-abrir").click();
  await page.getByTestId("cad-modelo-novo").click();
  await page.getByTestId("cad-modelo-nome").fill(nomeModelo);
  await page.getByTestId("cad-passo-dias").first().fill("0");
  await page.getByTestId("cad-passo-tipo").first().selectOption("ligar");
  await page.getByTestId("cad-passo-titulo").first().fill("Ligar para se apresentar");
  await page.getByTestId("cad-passo-novo").click();
  await page.getByTestId("cad-passo-dias").nth(1).fill("2");
  await page.getByTestId("cad-passo-tipo").nth(1).selectOption("mensagem");
  await page.getByTestId("cad-passo-titulo").nth(1).fill("WhatsApp de boas-vindas");
  await page.getByTestId("cad-passo-texto").nth(1).fill("Olá, {nome}! Obrigado pela preferência.");
  await verificaLayout(page, { minimo });
  await page.getByTestId("cad-modelo-salvar").click();
  await expect(page.getByTestId("cad-modelo-linha").filter({ hasText: nomeModelo })).toBeVisible();
  await page.keyboard.press("Escape");

  // 2) inscreve o cliente pela ficha
  // o Escape fecha a folha com um history.back() assíncrono (e ainda resta a lista de modelos por baixo do formulário): um goto no meio
  // dessa navegação aborta (ERR_ABORTED no toque), então repete, como em mobile-cadastro-mesclar
  await expect(async () => {
    await page.goto(`/cadastros/clientes/${cliente}`);
  }).toPass({ timeout: 20_000 });
  await page.getByTestId("cad-inscrever-abrir").click();
  await page.getByTestId("cad-modelo").selectOption({ label: `${nomeModelo} · 2 etapas` });
  await expect(page.getByRole("list", { name: "Etapas da cadência" })).toContainText("D+2");
  await verificaLayout(page, { minimo });
  await page.getByTestId("cad-inscrever-ok").click();
  await expect(page.getByText("Cadência iniciada")).toBeVisible();

  // 3) o passo do dia na aba e na Agenda
  await page.goto("/vendas/crm-campo?aba=cadencias");
  const card = page.getByTestId("cad-card").filter({ hasText: nomeCliente });
  await expect(card).toBeVisible();
  await expect(card.getByTestId("cad-passo")).toContainText("Ligar para se apresentar");
  await expect(card.getByTestId("cad-passo")).toContainText("etapa 1 de 2");
  const lista = (await get(`/crm-campo/cadencias/inscricoes?cliente_id=${cliente}`)) as { items: { id: string; passo: { dia: string } }[] };
  expect(lista.items).toHaveLength(1);
  const { id: inscricao, passo } = lista.items[0]!;
  const agenda = await page.request.get(`/v1/agenda?de=${passo.dia}&ate=${passo.dia}&camadas=cadencias`, { headers: cabecalho });
  expect(agenda.ok()).toBeTruthy();
  const itens = ((await agenda.json()) as { itens: { titulo: string; camada: string }[] }).itens.filter((i) => i.camada === "cadencias");
  expect(itens.some((i) => i.titulo.includes("Ligar para se apresentar"))).toBe(true);

  // 4) o passo é feito; o WhatsApp seguinte não é oferecido porque o contato não deu consentimento
  await card.getByTestId("cad-feito").click();
  await expect(card.getByTestId("cad-passo")).toContainText("WhatsApp de boas-vindas");
  await expect(card.getByTestId("cad-passo")).toContainText("etapa 2 de 2");
  await expect(card.getByTestId("cad-sem-envio")).toBeVisible();
  await expect(card.getByTestId("cad-enviar")).toHaveCount(0);
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo, conteudo: ".cad-card" });

  // 5) o Cliente 360 mostra a cadência em andamento (API: mesma fonte do bloco)
  const ativas = (await get(`/crm-campo/cadencias/inscricoes?cliente_id=${cliente}&situacao=ativa`)) as { items: { id: string }[] };
  expect(ativas.items.map((i) => i.id)).toContain(inscricao);

  // 6) parar a cadência (pede confirmação) e achar a inscrição entre as paradas
  await card.getByTestId("cad-parar").click();
  await page.getByRole("button", { name: "Interromper cadência", exact: true }).click();
  await expect(page.getByText("Cadência interrompida")).toBeVisible();
  await page.getByTestId("cad-situacao-filtro").selectOption("parada");
  const parada = page.getByTestId("cad-card").filter({ hasText: nomeCliente });
  await expect(parada.getByTestId("cad-situacao")).toContainText("Interrompida pelo vendedor");
  const depois = (await get(`/crm-campo/cadencias/inscricoes?cliente_id=${cliente}&situacao=parada`)) as { items: { motivo_parada: string }[] };
  expect(depois.items[0]?.motivo_parada).toBe("manual");
  await semRolagemLateral(page);
  await page.close();
});
