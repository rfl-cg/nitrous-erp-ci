import { mkdirSync } from "node:fs";
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { aplicarTema, capturaInteira, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// REG-04: tela «Central de registros» do console do dono. Primeiro com a API de verdade; os estados são simulados no navegador.

const CODIGO_LONGO = "pedido.situacao.alterada_por_automacao_de_integracao_com_marketplace_sem_nenhum_espaco";
const OPERACAO = "7f3c9a10b2d44e6f8a1c5e9d0b3f7a2c4d6e8f0a1b2c3d4e5f60718293a4b5c6";
const LISTA = /\/v1\/plataforma\/registros(\?|$)/;
const TUDO = /\/v1\/plataforma\/registros(\/|\?|$)/;

const registro = (id: string, extra: Record<string, unknown> = {}) => ({
  id, fonte: "alteracoes", quando: "2026-12-01T12:00:00Z", gravidade: "info", tipo: "alteracoes", area: "vendas", area_nome: "Vendas e entregas",
  acao: "pedido.alterado", rotulo: "Pedido alterado", resultado: "ok", empresa_nome: "Comércio de teste", usuario: "Usuário a1b2", ...extra,
});

const pagina = (items: unknown[], extra: Record<string, unknown> = {}) => ({
  items, total: items.length, total_exato: true, page: 1, per_page: 50, de: "2026-12-01T03:00:00Z", ate: "2026-12-02T03:00:00Z",
  areas_filtro: [{ area: "fiscal", nome: "Fiscal" }, { area: "vendas", nome: "Vendas e entregas" }],
  fontes: [{ fonte: "tecnicos", nome: "Registros técnicos", disponivel: false, motivo: "Registros técnicos ainda não são armazenados no servidor." }], ...extra,
});

const resumo = (extra: Record<string, unknown> = {}) => ({
  de: "2026-12-01T03:00:00Z", ate: "2026-12-02T03:00:00Z", intervalo: "hora", total: 12345, erros: 12, avisos: 3, areas: 5, fontes: [],
  areas_filtro: [{ area: "fiscal", nome: "Fiscal" }, { area: "vendas", nome: "Vendas e entregas" }],
  pontos: Array.from({ length: 24 }, (_, i) => ({ inicio: new Date(Date.UTC(2026, 11, 1, 3 + i)).toISOString(), info: 400 + i, aviso: i % 3, erro: i % 5 })),
  erros_por_area: [{ area: "integracoes", nome: "Vendas online e integrações", total: 9 }, { area: "fiscal", nome: "Fiscal", total: 3 }], ...extra,
});

async function abrirTela(page: Page, info: TestInfo) {
  await irPara(page, /^Central de registros$/);
  await expect(page.getByRole("heading", { level: 1, name: "Central de registros", exact: true })).toBeVisible();
  if (!perfil(info).toque) await page.setViewportSize({ width: 1366, height: 768 });
}

// imagens para conferência (o espelho guarda test-results/telas): 1366 px no computador e 390 px no celular, claro e escuro
async function fotos(page: Page, nome: string, inteira = true) {
  const largura = page.viewportSize()!.width;
  if (largura !== 1366 && largura !== 390) return;
  mkdirSync("test-results/telas", { recursive: true });
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    // a troca de tema tem transição de cor: a imagem sai depois dela
    await page.evaluate(() => Promise.all(document.getAnimations().filter((a) => a instanceof CSSTransition).map((a) => a.finished.catch(() => undefined))));
    const caminho = `test-results/telas/reg04-${largura}-${nome}-${tema}.png`;
    if (inteira) await capturaInteira(page, caminho);
    else await page.screenshot({ path: caminho });
  }
  await aplicarTema(page, "light");
}

async function abrirConsole(page: Page, request: Parameters<typeof criarDono>[1], info: TestInfo) {
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
}

test("a entrada no console aparece na central: filtra, abre o registro e exporta", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await abrirConsole(page, request, info);
  await abrirTela(page, info);
  await expect(page.locator(".kpi-l", { hasText: /^Registros hoje$/ })).toBeVisible();
  // CON-70B: as áreas do filtro vêm da API
  await expect(page.getByRole("combobox", { name: "Área" }).locator("option", { hasText: "Vendas e entregas" })).toHaveCount(1);

  await page.getByRole("group", { name: "Tipo de registro" }).getByRole("button", { name: "Console", exact: true }).click();
  await page.getByRole("searchbox", { name: "Buscar nos registros" }).fill("console.entrada");
  await expect(page).toHaveURL(/#logs\?q=console\.entrada&tipo=console$/);
  const linha = page.locator("table.tbl-cards tbody tr").first();
  await expect(linha).toContainText("Entrada no console"); // o nome vem da API
  await expect(linha).not.toContainText("console.entrada"); // código interno não vai para a lista
  await conferirLayout(page, info, "Registros do console");

  await linha.getByRole("button", { name: /^Abrir o registro/ }).click();
  const gaveta = page.getByRole("dialog");
  await expect(gaveta.getByRole("heading", { name: "Dados do registro" })).toBeVisible();
  await expect(gaveta).not.toContainText("console.entrada");
  await expect(gaveta).not.toContainText("Código da ação");
  await gaveta.getByRole("button", { name: "Fechar o registro" }).click();
  await expect(gaveta).toBeHidden();

  // o filtro volta do endereço
  await page.reload();
  await expect(page.getByRole("searchbox", { name: "Buscar nos registros" })).toHaveValue("console.entrada");
  await expect(page.locator("table.tbl-cards tbody tr").first()).toContainText("Entrada no console");

  const baixado = page.waitForEvent("download");
  await page.getByRole("button", { name: "Exportar CSV" }).click();
  expect((await baixado).suggestedFilename()).toMatch(/^registros-\d{4}-\d{2}-\d{2}\.csv$/);
});

test("lista, indicadores, gráfico, caminho da operação e texto longo a 200 %", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await abrirConsole(page, request, info);
  let leituras = 0;
  const caminhos: string[] = [];
  const EMPRESA = "0f8fad5b-d9cb-469f-a165-70867728950e";
  const erro = registro("2", { gravidade: "erro", resultado: "erro", acao: CODIGO_LONGO, rotulo: CODIGO_LONGO, codigo_erro: CODIGO_LONGO, operacao: OPERACAO, objeto: EMPRESA, objeto_tipo: "pedido", loja: EMPRESA, fonte: "integracoes", tipo: "integracoes", area: "integracoes", area_nome: "Vendas online e integrações", empresa: EMPRESA });
  await page.route(TUDO, (rota) => {
    const url = rota.request().url();
    if (url.includes("/resumo")) return rota.fulfill({ json: resumo() });
    if (url.includes("/operacao/")) caminhos.push(new URL(url).searchParams.get("empresa") ?? "");
    if (url.includes("/operacao/")) return rota.fulfill({ json: { operacao: OPERACAO, cortado: false, fontes: [], passos: [
      { ...registro("1", { operacao: OPERACAO }), deslocamento_ms: 0 },
      { ...erro, deslocamento_ms: 1250, operacao_origem: OPERACAO },
    ] } });
    leituras++;
    return rota.fulfill({ json: pagina([erro, registro("1")], { total: 5001, total_exato: false }) });
  });

  await abrirTela(page, info);
  for (const rotulo of ["Registros hoje", "Erros hoje", "Avisos hoje", "Áreas com registros hoje"]) await expect(page.locator(".kpi-l", { hasText: new RegExp(`^${rotulo}$`) })).toBeVisible();
  await expect(page.getByText("Mais de 5.000 registros · página 1")).toBeVisible();
  await expect(page.getByRole("heading", { name: "Registros por hora" })).toBeVisible();
  await expect(page.getByRole("img", { name: "Vendas online e integrações: 9" })).toBeVisible();
  await expect(page.getByText("180 dias.")).toBeVisible();
  await expect(page.getByText(/^Fichas de clientes, .*Demais alterações, inclusive de usuários, permissões e configurações: 6 meses\.$/)).toBeVisible();
  await page.getByText("Ver os números do gráfico").click();
  await expect(page.getByRole("cell", { name: "423", exact: true })).toBeVisible();
  await page.getByText("Ver os números do gráfico").click();
  await conferirLayout(page, info, "Registros com dados");
  await fotos(page, "lista");

  // ao vivo: relê sozinho; desligado, some o aviso do intervalo
  await expect(page.getByText("A cada 10 segundos")).toBeVisible();
  const antes = leituras;
  await expect.poll(() => leituras, { timeout: 30_000 }).toBeGreaterThan(antes);
  const vivo = page.getByRole("switch", { name: "Ao vivo" });
  await vivo.click();
  await expect(vivo).toHaveAttribute("aria-checked", "false");
  await expect(page.getByText("A cada 10 segundos")).toBeHidden();
  await expect(page).toHaveURL(/vivo=0/);
  await vivo.click();

  await page.locator('tr[data-id="2"]').getByRole("button", { name: /^Abrir o registro/ }).click();
  const gaveta = page.getByRole("dialog");
  await expect(gaveta.getByText("+1,25 s")).toBeVisible();
  await expect(gaveta.getByRole("listitem")).toHaveCount(2);
  expect(caminhos).toEqual([EMPRESA]); // o caminho é pedido com a empresa do registro
  await expect(gaveta).not.toContainText(EMPRESA);
  await expect(gaveta).not.toContainText("Identificador");
  await expect(gaveta).not.toContainText("Código do erro");
  await expect(page.getByText("Pausado enquanto o registro está aberto")).toBeAttached();
  await gaveta.getByRole("button", { name: "Copiar código" }).click();
  await expect(page.getByText(/Código da operação copiado|Não foi possível copiar/)).toBeVisible();
  await semRolagemLateral(page, { mensagem: "registro aberto com códigos longos", repetir: true, tolerancia: 1 });
  expect(await gaveta.locator(".dr-b").evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
  await fotos(page, "registro", false);
  await gaveta.getByRole("button", { name: "Fechar o registro" }).click();

  if (page.viewportSize()!.width < 600) {
    await vivo.click(); // sem releitura, para o texto ampliado não ser redesenhado
    await page.evaluate(() => {
      const tamanhos = [...document.querySelectorAll<HTMLElement>("body *")].map((el) => [el, parseFloat(getComputedStyle(el).fontSize)] as const);
      for (const [el, px] of tamanhos) el.style.fontSize = `${px * 2}px`;
    });
    // quem passa da borda, para a falha dizer qual elemento (o que está dentro de uma área com rolagem própria não alarga a página)
    await expect
      .poll(() => page.evaluate(() => [...document.querySelectorAll<HTMLElement>(".main *")]
        .filter((el) => {
          if (el.getBoundingClientRect().right <= document.documentElement.clientWidth + 1) return false;
          for (let pai = el.parentElement; pai; pai = pai.parentElement) if (pai !== document.body && pai !== document.documentElement && getComputedStyle(pai).overflowX !== "visible") return false;
          return true;
        })
        .slice(0, 8)
        .map((el) => `${el.tagName.toLowerCase()}.${el.className} «${(el.textContent ?? "").trim().slice(0, 30)}» ${Math.round(el.getBoundingClientRect().right)}px`)), { message: "elementos além da borda com letra a 200 %" })
      .toEqual([]);
    await semRolagemLateral(page, { mensagem: "letra a 200 %", repetir: true, tolerancia: 1 });
    await fotos(page, "letra-200");
  }
});

test("vazio, erro com nova tentativa, período grande demais, fonte indisponível, limite e técnicos", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await abrirConsole(page, request, info);
  let modo: "vazio" | "erro" | "periodo" | "fonte" | "fonte-vazia" | "inexato" | "limite" = "vazio";
  await page.route(TUDO, (rota) => {
    const url = rota.request().url();
    const fora = { total_exato: false, fontes: [{ fonte: "banco", nome: "Avisos do banco", disponivel: false, motivo: "A consulta demorou demais." }] };
    if (url.includes("/resumo")) return rota.fulfill({ json: resumo({ total: 0, erros: 0, avisos: 0, areas: 0, erros_por_area: [], fontes: modo.startsWith("fonte") ? fora.fontes : [] }) });
    if (url.includes("/exportar")) return rota.fulfill({ contentType: "text/csv", body: "Data;Ação\r\nAtenção: a fonte «Alterações» não respondeu e não foi incluída.\r\n" });
    if (modo === "inexato") return rota.fulfill({ json: pagina(Array.from({ length: 50 }, (_, i) => registro(`i${i}`)), { total: 0, total_exato: false }) });
    if (modo === "erro") return rota.fulfill({ status: 500, json: { status: 500, detail: "Falha ao consultar os registros." } });
    if (modo === "periodo") return rota.fulfill({ status: 422, json: { status: 422, errors: [{ message: "O período máximo é de 31 dias.", location: "de" }] } });
    if (modo === "limite") return rota.fulfill({ status: 429, headers: { "Retry-After": "60" }, json: { status: 429, detail: "Muitas consultas. Aguarde um minuto." } });
    return rota.fulfill({ json: pagina(modo === "fonte" ? [registro("1")] : [], modo.startsWith("fonte") ? fora : {}) });
  });

  await abrirTela(page, info);
  await expect(page.getByText("Nenhum registro hoje")).toBeVisible();
  await expect(page.getByText("Nenhum erro no período.")).toBeVisible();

  const gravidade = page.getByRole("group", { name: "Gravidade" });
  await gravidade.getByRole("button", { name: "Erros", exact: true }).click();
  await expect(page.getByText("Nenhum registro com esses filtros")).toBeVisible();
  await page.getByRole("button", { name: "Limpar filtros" }).click();
  await expect(page.getByText("Nenhum registro hoje")).toBeVisible();
  await expect(page).toHaveURL(/#logs$/);

  modo = "erro";
  await gravidade.getByRole("button", { name: "Avisos", exact: true }).click();
  await expect(page.getByRole("alert")).toContainText("Falha ao consultar os registros.");
  await conferirLayout(page, info, "Registros com erro");
  modo = "fonte";
  await page.getByRole("button", { name: "Tentar novamente" }).click();
  await expect(page.getByText("Avisos do banco: A consulta demorou demais.")).toBeVisible();
  await expect(page.locator('tr[data-id="1"]')).toBeVisible();
  // com uma fonte fora, o total não é exato e não passa por total
  await expect(page.getByText("1 registro nas fontes que responderam · página 1")).toBeVisible();
  await expect(page.getByText(/Mais de .* registros/)).toHaveCount(0);

  modo = "fonte-vazia";
  await gravidade.getByRole("button", { name: "Erros", exact: true }).click();
  await expect(page.getByText("Nenhum registro nas fontes que responderam")).toBeVisible();
  // zero com fonte fora não vira «nenhum registro no período»
  await expect(page.getByText("Não foi possível conferir todas as fontes.").first()).toBeVisible();
  await expect(page.getByText("Nenhum registro no período.")).toHaveCount(0);
  modo = "fonte";
  await page.getByRole("button", { name: "Atualizar a lista" }).click();
  await expect(page.locator('tr[data-id="1"]')).toBeVisible();

  // contagem que falhou: o número não passa por total e a próxima página continua disponível
  modo = "inexato";
  await gravidade.getByRole("button", { name: "Avisos", exact: true }).click();
  await gravidade.getByRole("button", { name: "Todas as gravidades", exact: true }).click();
  await expect(page.getByText("Pelo menos 50 registros · página 1")).toBeVisible();
  await expect(page.getByRole("button", { name: "Próxima" })).toBeEnabled();
  await page.getByRole("button", { name: "Exportar CSV" }).click();
  await expect(page.getByText("Atenção: a fonte «Alterações» não respondeu e não foi incluída.")).toBeVisible();

  // os indicadores do dia com fonte fora: traço, nunca zero
  modo = "fonte";
  await page.reload();
  await expect(page.locator(".kpi", { hasText: "Erros hoje" }).locator(".kpi-v")).toHaveText("—");

  modo = "periodo";
  await page.getByRole("combobox", { name: "Período" }).selectOption("30d");
  await expect(page.getByRole("alert")).toContainText("O período máximo é de 31 dias.");
  await expect(page.locator('tr[data-id="1"]')).toBeHidden(); // a lista de outro filtro não fica na tela

  modo = "limite";
  await page.getByRole("combobox", { name: "Período" }).selectOption("7d");
  await expect(page.getByText("Limite de consultas atingido. Nova leitura em 60 s")).toBeVisible();

  await page.getByRole("group", { name: "Tipo de registro" }).getByRole("button", { name: "Técnicos", exact: true }).click();
  await expect(page.getByText("Registros técnicos ainda não são armazenados no servidor")).toBeVisible();
  await expect(page.getByRole("button", { name: "Exportar CSV" })).toBeHidden();
  await conferirLayout(page, info, "Registros técnicos");
});

test("a paginação mantém o período da resposta do filtro atual e os filtros vão no pedido", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await abrirConsole(page, request, info);
  const pedidos: URLSearchParams[] = [];
  let soltar = () => {};
  const presa = new Promise<void>((ok) => { soltar = ok; });
  let semana = false;
  await page.route(/\/v1\/plataforma\/registros\/resumo/, (rota) => rota.fulfill({ json: resumo() }));
  await page.route(LISTA, async (rota) => {
    const p = new URL(rota.request().url()).searchParams;
    pedidos.push(p);
    const n = Number(p.get("page"));
    if (semana && !p.get("ate")) await presa;
    const janela = p.get("ate") ? { de: p.get("de"), ate: p.get("ate") } : semana
      ? { de: "2026-11-25T03:00:00Z", ate: "2026-12-01T18:00:00Z" } : { de: "2026-12-01T03:00:00Z", ate: `2026-12-01T1${n}:00:00Z` };
    const itens = n > 3 ? [] : Array.from({ length: 50 }, (_, i) => registro(`${n}-${i}`));
    await rota.fulfill({ json: pagina(itens, { total: 120, page: n, ...janela }) });
  });
  const ultimo = () => Object.fromEntries(pedidos.at(-1)!);
  const proxima = page.getByRole("button", { name: "Próxima" });
  const linhas = page.locator("table.tbl-cards tbody tr");

  await abrirTela(page, info);
  await expect(linhas).toHaveCount(50);
  await expect(linhas.first()).toHaveAttribute("data-id", "1-0");
  await proxima.click();
  await expect(linhas.first()).toHaveAttribute("data-id", "2-0");
  expect(ultimo()).toMatchObject({ page: "2", de: "2026-12-01T03:00:00Z", ate: "2026-12-01T11:00:00Z" });

  // endereço aberto já na página 2: o período se prende à primeira resposta
  await page.evaluate(() => history.replaceState(null, "", "#logs?pagina=2"));
  await page.reload();
  await expect(linhas.first()).toHaveAttribute("data-id", "2-0");
  expect(ultimo().ate).toBeUndefined();
  await proxima.click();
  await expect(page.getByText("120 registros · página 3")).toBeVisible();
  expect(ultimo()).toMatchObject({ page: "3", ate: "2026-12-01T12:00:00Z" });
  await expect(proxima).toBeDisabled();

  // período trocado: o paginador espera a resposta e não leva o período anterior
  semana = true;
  await page.getByRole("combobox", { name: "Período" }).selectOption("7d");
  await expect(proxima).toBeDisabled();
  soltar();
  await expect(page.getByText("120 registros · página 1")).toBeVisible();
  await proxima.click();
  await expect(linhas.first()).toHaveAttribute("data-id", "2-0");
  expect(ultimo()).toMatchObject({ page: "2", de: "2026-11-25T03:00:00Z", ate: "2026-12-01T18:00:00Z" });

  await page.getByRole("combobox", { name: "Área" }).selectOption("fiscal");
  await expect.poll(() => ultimo().area).toBe("fiscal");
  expect(ultimo().page).toBe("1");

  semana = false;
  await page.evaluate(() => history.replaceState(null, "", "#logs?pagina=5&empresa=0f8fad5b-d9cb-469f-a165-70867728950e"));
  await page.reload();
  await expect(page.getByText("Nenhum registro nesta página")).toBeVisible();
  expect(ultimo()).toMatchObject({ page: "5", empresa: "0f8fad5b-d9cb-469f-a165-70867728950e" });
  await page.getByRole("button", { name: "Voltar à primeira página" }).click();
  await expect(linhas.first()).toHaveAttribute("data-id", "1-0");
});

test("a resposta de um filtro antigo não substitui a do mais novo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await abrirConsole(page, request, info);
  let soltar = () => {};
  const presa = new Promise<void>((ok) => { soltar = ok; });
  await page.route(/\/v1\/plataforma\/registros\/resumo/, (rota) => rota.fulfill({ json: resumo() }));
  await page.route(LISTA, async (rota) => {
    const tipo = new URL(rota.request().url()).searchParams.get("tipo");
    if (tipo === "acessos") await presa;
    await rota.fulfill({ json: pagina([registro(tipo ?? "todos", { rotulo: `Registro de ${tipo ?? "todos"}` })]) });
  });

  await abrirTela(page, info);
  await expect(page.locator('tr[data-id="todos"]')).toBeVisible();
  const tipos = page.getByRole("group", { name: "Tipo de registro" });
  const antigo = page.waitForRequest((r) => r.url().includes("tipo=acessos") && !r.url().includes("/resumo"));
  await tipos.getByRole("button", { name: "Acessos", exact: true }).click();
  await antigo;
  await tipos.getByRole("button", { name: "Integrações", exact: true }).click();
  await expect(page.locator('tr[data-id="integracoes"]')).toBeVisible();
  const chegou = page.waitForResponse((r) => r.url().includes("tipo=acessos") && !r.url().includes("/resumo"));
  soltar();
  await (await chegou).finished();
  await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
  await expect(page.locator('tr[data-id="integracoes"]')).toBeVisible();
  await expect(page.locator('tr[data-id="acessos"]')).toHaveCount(0);
});

test("filtro que falha não mostra a lista anterior; as áreas vêm mesmo sem os números", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await abrirConsole(page, request, info);
  await page.route(TUDO, async (rota) => {
    const url = rota.request().url();
    if (url.includes("/resumo")) return rota.fulfill({ status: 500, json: { status: 500, detail: "Falha nos números." } });
    if (new URL(url).searchParams.get("area") !== "vendas") return rota.fulfill({ json: pagina([registro("1")]) });
    // mais lenta que o intervalo de 10 s da releitura, e termina em falha
    await new Promise((pronto) => setTimeout(pronto, 13_000));
    return rota.fulfill({ status: 500, json: { status: 500, detail: "Falha ao consultar os registros." } });
  });
  await abrirTela(page, info);
  const linhas = page.locator("table.tbl-cards tbody tr");
  await expect(linhas).toHaveCount(1);
  await page.getByRole("combobox", { name: "Área" }).selectOption({ label: "Vendas e entregas" });
  await expect(page.getByText("Falha ao consultar os registros.")).toBeVisible({ timeout: 40_000 });
  await expect(linhas).toHaveCount(0);
});
