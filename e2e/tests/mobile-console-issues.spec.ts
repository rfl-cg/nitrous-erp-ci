import { expect, test, type Page } from "@playwright/test";
import { conferirLayout, criarDono, entrarNoConsole, irPara, descartarPreenchido } from "./helpers/console";
import { TEMPO } from "./helpers/tempos";

// CD-47: tela «Issues do GitHub» do console do dono. Os dados são simulados no navegador; o estado «não configurado» é o do servidor de teste.

const TITULO_LONGO = "Falha ao salvar o pedido quando a condição de pagamento tem um nome muito comprido-sem-nenhum-espaco-para-quebrar-a-linha-na-tela";

const item = (numero: number, titulo: string, extra: Record<string, unknown> = {}) => ({
  numero, titulo, tipo: "erro", origem: "sentry", prioridade: "alta", situacao: "nova", criada_em: "2026-12-01T12:00:00Z",
  url: `https://github.com/exemplo/repo/issues/${numero}`, ...extra,
});

const pagina = (extra: Record<string, unknown> = {}) => ({
  configurado: true, disponivel: true, repo: "exemplo/repo", atualizado_em: "2026-12-01T12:00:00Z", truncada: false,
  itens: [item(418, TITULO_LONGO), item(402, "Relatório por loja", { tipo: "funcao", origem: "ideia", prioridade: "", lote: 67, situacao: "em_construcao" })],
  total: 2, pagina: 1, por_pagina: 25,
  resumo: { abertas: 12, abertas_prioridade_alta: 3, abertas_do_sentry: 5, fechadas_7_dias: 4, horas_para_fechar: 30, reabertas: 1 },
  serie: Array.from({ length: 14 }, (_, i) => ({ dia: `2026-12-${String(i + 1).padStart(2, "0")}`, abertas: i % 3, fechadas: i % 2 })),
  regras: { sentry_abre_issue: false, sentry_configurado: true }, ...extra,
});

async function abrirTela(page: Page) {
  await irPara(page, /^Issues do GitHub$/);
  await expect(page.getByRole("heading", { level: 1, name: "Issues do GitHub", exact: true })).toBeVisible();
}

test("sem o token no servidor, a tela nomeia a variável que falta", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await abrirTela(page);
  await expect(page.getByText("Integração com o GitHub não configurada")).toBeVisible();
  await expect(page.getByText("NITROUS_GITHUB_ISSUES_TOKEN")).toBeVisible();
  await expect(page.getByRole("button", { name: "Abrir issue" })).toBeDisabled();
  await conferirLayout(page, info, "Issues não configuradas");
});

test("lista, filtra, abre a issue, registra uma nova e ativa a regra", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);

  const consultas: string[] = [];
  const envios: Record<string, unknown>[] = [];
  let regraLigada = false;
  let motivoDaRegra = "";
  await page.route("**/v1/plataforma/issues*", async (rota) => {
    if (rota.request().method() === "POST") {
      envios.push(rota.request().postDataJSON());
      if (envios.length === 1) return rota.fulfill({ status: 409, json: { status: 409, detail: "Não foi possível abrir a issue no GitHub. Tente novamente em instantes." } });
      return rota.fulfill({ status: 201, json: { numero: 430, url: "https://github.com/exemplo/repo/issues/430" } });
    }
    consultas.push(new URL(rota.request().url()).search);
    return rota.fulfill({ json: pagina({ regras: { sentry_abre_issue: regraLigada, sentry_configurado: true } }) });
  });
  await page.route("**/v1/plataforma/issues/regras", async (rota) => {
    const corpo = rota.request().postDataJSON();
    regraLigada = corpo.sentry_abre_issue;
    motivoDaRegra = corpo.motivo;
    await rota.fulfill({ json: { sentry_abre_issue: regraLigada, sentry_configurado: true } });
  });
  await page.route("**/v1/plataforma/melhorias/418", (rota) => rota.fulfill({
    json: { numero: 418, titulo: TITULO_LONGO, tipo: "sentry", status: "nova", corpo: "Texto da issue.", url: "https://github.com/exemplo/repo/issues/418",
      criada_em: "2026-12-01T12:00:00Z", atualizada_em: "2026-12-01T12:00:00Z", comentarios: 0, lista_comentarios: [] },
  }));

  await abrirTela(page);
  for (const rotulo of ["Issues abertas", "Abertas originadas no Sentry", "Issues resolvidas em 7 dias", "Issues reabertas"]) {
    await expect(page.locator(".kpi-l", { hasText: rotulo })).toBeVisible();
  }
  const linha = page.locator('tr[data-id="402"]');
  await expect(linha).toContainText("Função nova");
  await expect(linha).toContainText("Sem prioridade");
  await expect(linha).toContainText("Lote 67");
  await expect(page.locator('tr[data-id="418"]')).toContainText("A definir");
  await conferirLayout(page, info, "Issues com dados");

  await page.getByRole("group", { name: "Tipo de issue" }).getByRole("button", { name: "Erros", exact: true }).click();
  await expect.poll(() => consultas.some((c) => c.includes("tipo=erro") && c.includes("situacao=abertas"))).toBe(true);
  await expect(page).toHaveURL(/#issues\?tipo=erro$/);

  await page.getByRole("button", { name: "Abrir a issue nº 418" }).click();
  const gaveta = page.getByRole("dialog");
  await expect(gaveta.getByText("Texto da issue.")).toBeVisible();
  await expect(gaveta.getByText("Prioridade alta")).toBeVisible();
  await gaveta.getByRole("button", { name: "Fechar" }).click();
  await expect(gaveta).toBeHidden();

  await page.getByRole("button", { name: "Abrir issue", exact: true }).click();
  const modal = page.getByRole("dialog");
  await modal.getByRole("button", { name: "Abrir issue" }).click();
  await expect(modal.getByText("Informe um título com pelo menos 3 caracteres.")).toBeVisible();
  await expect(modal.getByLabel("Título")).toBeFocused();
  expect(envios).toHaveLength(0);
  await modal.getByLabel("Título").fill("Falha no fechamento");
  await modal.getByLabel("Prioridade").selectOption("alta");
  await modal.getByLabel(/^Motivo/).fill("erro relatado em atendimento");
  await modal.getByRole("button", { name: "Abrir issue" }).click();
  await expect(modal.getByRole("alert")).toContainText("Não foi possível abrir a issue no GitHub.");
  // fechar e digitar o mesmo texto de novo repete o pedido
  await modal.getByRole("button", { name: "Cancelar" }).click();
  await descartarPreenchido(modal);
  await page.getByRole("button", { name: "Abrir issue", exact: true }).click();
  await modal.getByLabel("Título").fill("Falha no fechamento");
  await modal.getByLabel("Prioridade").selectOption("alta");
  await modal.getByLabel(/^Motivo/).fill("erro relatado em atendimento");
  await modal.getByRole("button", { name: "Abrir issue" }).click();
  await expect(page.getByText("Issue nº 430 aberta")).toBeVisible();
  expect(envios).toHaveLength(2);
  expect(envios[0]).toMatchObject({ tipo: "erro", prioridade: "alta", titulo: "Falha no fechamento" });
  expect(envios[1].pedido).toBe(envios[0].pedido); // repetir o mesmo texto não abre outra issue

  const chave = page.getByRole("switch", { name: "Erro novo no Sentry abre issue" });
  await expect(chave).toHaveAttribute("aria-checked", "false");
  await chave.click();
  await page.getByRole("dialog").getByLabel(/^Motivo/).fill("abrir issue de erro novo");
  await page.getByRole("dialog").getByRole("button", { name: "Ativar a regra" }).click();
  await expect(chave).toHaveAttribute("aria-checked", "true");
  expect(motivoDaRegra).toBe("abrir issue de erro novo");
});

test("GitHub sem resposta e leitura cortada aparecem como avisos", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  let resposta: Record<string, unknown> = pagina({ disponivel: false, truncada: true, itens: [], total: 0 });
  await page.route("**/v1/plataforma/issues*", (rota) => rota.fulfill({ json: resposta }));
  await abrirTela(page);
  await expect(page.getByText("GitHub sem resposta")).toBeVisible();
  await expect(page.getByText("Os totais e o gráfico não incluem registros mais antigos.")).toBeVisible();
  await expect(page.getByText("Nenhuma issue aberta")).toBeVisible();
  await conferirLayout(page, info, "Issues sem resposta");

  resposta = pagina({ disponivel: false, atualizado_em: undefined, itens: [], total: 0 });
  await page.getByRole("searchbox", { name: "Buscar issue" }).fill("pedido");
  await expect(page.getByText("Issues indisponíveis")).toBeVisible();
});
