import { expect, test, type Page } from "@playwright/test";
import { conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// CD-48: «Erros e desempenho» do console do dono. Os dados são simulados no navegador; o estado «não configurado» é o do servidor de teste.

const TITULO_LONGO = "Falha ao emitir a nota quando o nome do produto é muito comprido-sem-nenhum-espaco-para-quebrar-a-linha-na-tela-do-celular";
const REQUISICAO = "req-0f3a9c1d2b7e4a55";

const problema = (codigo: string, titulo: string) => ({
  codigo, titulo, local: "emissao.Transmitir", eventos: 214, usuarios_afetados: 5, visto_por_ultimo: "2026-12-01T12:00:00Z",
  link: `https://exemplo.sentry.io/issues/${codigo}/`,
});

const P1 = problema("NITROUS-7", TITULO_LONGO);
const P2 = problema("NITROUS-8", "Tela de pedidos sem resposta");

const base = {
  agora: { em: "2026-12-01T12:00:00Z", requisicoes: 3 }, requisicoes_por_minuto: 12, pico_requisicoes_por_minuto: 40,
  p50_ms: 80, p95_ms: 320, taxa_5xx_pct: 0.2, serie_24h: [], rotas_lentas: [], medindo_desde: "2026-12-01T00:00:00Z",
  sentry: { configurado: true, disponivel: true, atualizado_em: "2026-12-01T12:00:00Z", problemas: [P1, P2] },
};

const linha1 = { ...P1, origem: "api", versao: "a1b2c3d", empresas: 100, empresas_mais: true };
const linha2 = { ...P2, origem: "interface", issue: { numero: 418, url: "https://github.com/exemplo/repo/issues/418", situacao: "em_construcao" } };

const porDia = {
  visivel: true, disponivel: true,
  dias: Array.from({ length: 14 }, (_, i) => `2026-12-${String(i + 1).padStart(2, "0")}`),
  api: Array.from({ length: 14 }, (_, i) => i), interface: Array.from({ length: 14 }, (_, i) => 14 - i),
};

async function abrirTela(page: Page) {
  await irPara(page, /Erros e desempenho/);
  await expect(page.getByRole("heading", { level: 1, name: "Erros e desempenho", exact: true })).toBeVisible();
}

type Envio = { motivo: string };

// fotos para conferência visual: o espelho sempre guarda e2e/test-results/telas
const LARGURAS: Record<string, { width: number; height: number } | undefined> = { desktop: { width: 1366, height: 900 }, celular: { width: 390, height: 844 } };
async function fotografar(page: Page, projeto: string, nome: string, inteira = true) {
  const tamanho = LARGURAS[projeto];
  if (!tamanho) return;
  const antes = page.viewportSize();
  await page.setViewportSize(tamanho);
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    // a foto espera a gaveta entrar e a troca de cores terminar
    await page.evaluate(() => Promise.all(document.getAnimations().filter((x) => x.effect?.getTiming().iterations !== Infinity).map((x) => x.finished.catch(() => null))));
    await page.screenshot({ path: `test-results/telas/cd48-${nome}-${projeto}-${tema}.png`, fullPage: inteira });
  }
  await aplicarTema(page, "light");
  if (antes) await page.setViewportSize(antes);
}

/** Texto a 200%: o tamanho calculado de cada elemento, dobrado. */
const dobrarTexto = (page: Page) =>
  page.evaluate(() => {
    const medidas = [...document.querySelectorAll<HTMLElement>("body *")].map((el) => [el, parseFloat(getComputedStyle(el).fontSize)] as const);
    for (const [el, px] of medidas) el.style.fontSize = `${px * 2}px`;
  });

// `extras` muda a resposta das linhas (token sem permissão, origem vazia etc.)
async function simular(page: Page, extras: Record<string, unknown> = {}, comPorDia: Record<string, unknown> = porDia) {
  const consultas: string[] = [];
  const envios: Envio[] = [];
  let pedida = false;
  await page.route(/\/v1\/plataforma\/erros(\/|\?|$)/, async (rota) => {
    const url = new URL(rota.request().url());
    const caminho = url.pathname.replace(/^.*\/v1\/plataforma\/erros/, "");
    const issue = { numero: 430, url: "https://github.com/exemplo/repo/issues/430", situacao: "nova" };
    const primeira = pedida ? { ...linha1, issue } : linha1;
    if (caminho === "") return rota.fulfill({ json: base });
    if (caminho === "/por-dia") return rota.fulfill({ json: comPorDia });
    if (caminho === "/problemas") {
      const origem = url.searchParams.get("origem") ?? "todos";
      consultas.push(origem);
      const itens = [primeira, linha2].filter((p) => origem === "todos" || p.origem === origem);
      return rota.fulfill({ json: { configurado: true, disponivel: true, total: itens.length, itens, versao_visivel: true, empresas_visivel: true, issues_configurado: true, tarefas_incompleta: false, ...extras } });
    }
    if (caminho === "/problemas/NITROUS-7/correcao") {
      envios.push(rota.request().postDataJSON());
      if (envios.length === 1) return rota.fulfill({ status: 409, json: { status: 409, detail: "Não foi possível abrir a issue no GitHub. Tente novamente em instantes." } });
      pedida = true;
      return rota.fulfill({ status: 201, json: { numero: 430, url: issue.url } });
    }
    if (caminho === "/problemas/NITROUS-7") {
      return rota.fulfill({ json: { ...primeira, versao_visivel: true, empresas_visivel: true, empresas_nomes: ["Comércio Exemplo", "Loja Modelo"], empresas_mais: true, evento_disponivel: true, evento_em: "2026-12-01T12:00:00Z", requisicao_id: REQUISICAO } });
    }
    return rota.fulfill({ status: 404, json: { status: 404, detail: "Problema não encontrado." } });
  });
  return { consultas, envios };
}

test("sem o token do Sentry no servidor, a tela nomeia as variáveis que faltam", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await abrirTela(page);
  await expect(page.getByText("Sentry não configurado")).toBeVisible();
  await expect(page.getByText("NITROUS_SENTRY_API_TOKEN")).toBeVisible();
  await expect(page.getByRole("group", { name: "Origem do erro" })).toHaveCount(0);
  await expect(page.getByText("Eventos recebidos pelo Sentry por dia")).toHaveCount(0);
  await conferirLayout(page, info, "Erros sem Sentry");
});

test("lista, filtra por origem, mostra o detalhe e pede correção", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async (t: string) => { (window as unknown as { copiado: string }).copiado = t; } } });
  });
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  const { consultas, envios } = await simular(page);
  await abrirTela(page);

  const um = page.locator('tr[data-codigo="NITROUS-7"]');
  const dois = page.locator('tr[data-codigo="NITROUS-8"]');
  await expect(um).toContainText("a1b2c3d");
  await expect(um).toContainText("100 ou mais");
  await expect(um).toContainText("API");
  await expect(um).toContainText("Sem issue vinculada");
  await expect(dois).toContainText("Issue 418");
  await expect(dois).toContainText("Em construção");
  await expect(dois).toContainText("Não informada"); // versão ausente nunca vira zero
  await expect(dois.getByRole("button", { name: /^Pedir correção/ })).toHaveCount(0);
  await expect(page.getByText("Eventos recebidos pelo Sentry por dia")).toBeVisible();
  await page.getByText("Ver os números por dia").click();
  await expect(page.getByRole("cell", { name: "14/12" })).toBeVisible();
  await conferirLayout(page, info, "Erros com dados");
  await fotografar(page, info.project.name, "lista");

  const filtro = page.getByRole("group", { name: "Origem do erro" });
  await filtro.getByRole("button", { name: "Interface", exact: true }).click();
  await expect(um).toHaveCount(0);
  await expect(dois).toBeVisible();
  await expect(page).toHaveURL(/#erros\?origem=interface$/);
  await filtro.getByRole("button", { name: "Tarefas", exact: true }).click();
  await expect(page.getByText("Nenhum problema aberto em Tarefas")).toBeVisible();
  await filtro.getByRole("button", { name: "Todos", exact: true }).click();
  await expect(um).toBeVisible();
  expect(consultas).toContain("interface");

  await um.getByRole("button", { name: /^Ver detalhe/ }).click();
  const gaveta = page.getByRole("dialog");
  await expect(gaveta.getByText(REQUISICAO)).toBeVisible();
  await expect(gaveta.getByText("Comércio Exemplo")).toBeVisible();
  await expect(gaveta.getByText("Há mais empresas além das listadas.")).toBeVisible();
  await fotografar(page, info.project.name, "detalhe", false);
  await gaveta.getByRole("button", { name: "Copiar identificador" }).click();
  expect(await page.evaluate(() => (window as unknown as { copiado: string }).copiado)).toBe(REQUISICAO);
  await gaveta.getByRole("button", { name: "Fechar" }).click();
  await expect(gaveta).toBeHidden();

  await um.getByRole("button", { name: /^Pedir correção/ }).click();
  const modal = page.getByRole("dialog");
  await modal.getByRole("button", { name: "Abrir issue" }).click();
  await expect(modal.getByText("Informe o motivo, com pelo menos 10 caracteres.")).toBeVisible();
  expect(envios).toHaveLength(0);
  await modal.getByLabel(/^Motivo/).fill("erro recorrente na emissão");
  await modal.getByRole("button", { name: "Abrir issue" }).click();
  await expect(modal.getByRole("alert")).toContainText("Não foi possível abrir a issue no GitHub.");
  await modal.getByRole("button", { name: "Abrir issue" }).click();
  await expect(page.getByText("Issue nº 430 aberta")).toBeVisible();
  await expect(um).toContainText("Issue 430");
  await expect(um.getByRole("button", { name: /^Pedir correção/ })).toHaveCount(0);
  await expect(um.getByRole("button", { name: /^Ver detalhe/ })).toBeFocused();
  expect(envios).toHaveLength(2);
  expect(envios[1]).toEqual({ motivo: "erro recorrente na emissão" });
});

test("sem permissão nos complementos, só as colunas e o cartão afetados somem", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await simular(page, { versao_visivel: false, empresas_visivel: false, issues_configurado: false }, { ...porDia, visivel: false });
  await abrirTela(page);
  await expect(page.locator('tr[data-codigo="NITROUS-7"]')).toBeVisible();
  await expect(page.getByText("falta a variável NITROUS_GITHUB_ISSUES_TOKEN")).toBeVisible();
  await expect(page.getByRole("columnheader", { name: "Versão", includeHidden: true })).toHaveCount(0);
  await expect(page.getByRole("columnheader", { name: "Empresas afetadas", includeHidden: true })).toHaveCount(0);
  await expect(page.getByRole("button", { name: /^Pedir correção/ })).toHaveCount(0);
  await expect(page.getByText("Eventos recebidos pelo Sentry por dia")).toHaveCount(0);
  await conferirLayout(page, info, "Erros sem complementos");
});

test("o que não foi lido aparece como não informado, e o texto a 200% não cria rolagem lateral", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  const falhas = { ...linha2, versao_falhou: true, empresas_falhou: true };
  const antiga = { ...linha1, versao_lida_em: "2026-12-01T12:00:00Z" };
  const semInterface = { visivel: true, disponivel: false, atualizado_em: "2026-12-01T12:00:00Z", dias: porDia.dias, api: porDia.api };
  await simular(page, { itens: [antiga, falhas], total: 2, tarefas_incompleta: true }, semInterface);
  await abrirTela(page);
  await expect(page.locator('tr[data-codigo="NITROUS-8"]').getByText("Não foi possível ler")).toHaveCount(2);
  await expect(page.locator('tr[data-codigo="NITROUS-7"]')).toContainText("lido");
  await expect(page.getByText("Interface: contagem não informada.")).toBeVisible();
  await page.getByText("Ver os números por dia").click();
  await expect(page.getByRole("cell", { name: "Não informado" })).toHaveCount(14);
  await fotografar(page, info.project.name, "sem-leitura");
  await dobrarTexto(page);
  await semRolagemLateral(page, { mensagem: "erros com texto em 200%" });
  await fotografar(page, info.project.name, "texto-200");
});

test("falha na consulta de tarefas não aparece como lista vazia", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await simular(page, { itens: [], total: 0, tarefas_incompleta: true });
  await abrirTela(page);
  await page.getByRole("group", { name: "Origem do erro" }).getByRole("button", { name: "Tarefas", exact: true }).click();
  await expect(page.getByText("Erros de tarefas não consultados")).toBeVisible();
  await expect(page.getByText(/Nenhum problema aberto/)).toHaveCount(0);
});

test("sem a consulta do vínculo, a linha avisa e «Pedir correção» pela gaveta funciona", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  const { envios } = await simular(page, { itens: [{ ...linha1, issue_nao_consultada: true }], total: 1 });
  await abrirTela(page);
  const um = page.locator('tr[data-codigo="NITROUS-7"]');
  await expect(um).toContainText("Vínculo com issue não consultado");
  await expect(um).not.toContainText("Sem issue vinculada");

  await um.getByRole("button", { name: /^Ver detalhe/ }).click();
  const gaveta = page.getByRole("dialog").filter({ hasText: "Requisição do último evento" });
  await gaveta.getByRole("button", { name: "Pedir correção" }).click();
  const modal = page.getByRole("dialog", { name: "Pedir correção" });
  await modal.getByLabel(/^Motivo/).fill("erro recorrente na emissão");
  await modal.getByRole("button", { name: "Abrir issue" }).click();
  await expect(modal.getByRole("alert")).toBeVisible(); // o falso recusa o primeiro envio
  await modal.getByRole("button", { name: "Abrir issue" }).click();
  await expect(page.getByText("Issue nº 430 aberta")).toBeVisible();
  await expect(gaveta.getByRole("link", { name: "Issue 430" })).toBeVisible();
  await expect(gaveta.getByRole("button", { name: "Fechar" })).toBeFocused();
  expect(envios).toHaveLength(2);
});
