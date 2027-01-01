// LOJAS-76: as listas de vendas e de orçamentos aceitam «Todas as lojas», dizendo a loja de cada documento, sem mostrar a
// quem não pode; e o Início do celular conta todas as aprovações que a pessoa decide, não só as primeiras.
import { expect, test } from "@playwright/test";
import { hoje } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { clienteApi, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, TEMAS } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

const DIA = hoje(); // data-real: a lista abre no mês corrente e o Início mostra o dia de hoje
// nome comprido de propósito: a linha, o cartão, a coluna e a pergunta da cópia têm de o comportar
const NORTE = "Zona Norte Distribuidora e Atendimento ao Comércio Varejista da Avenida Brasil";

test("todas as lojas: soma as duas, diz a loja de cada venda e esconde a que a pessoa não pode ver", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "vdalojas", empresa: "Vendas Lojas E2E", nome: "Dona das Lojas", base }, info);
  const norte = (await api.post("/lojas", { nome: NORTE })).id as string;
  const { id: matriz, nome: nomeMatriz } = ((await api.get("/lojas")) as { id: string; nome: string }[]).find((l) => l.id !== norte)!;
  const servico = (await api.post("/servicos", { nome: "Instalação de balcão", custo: "10", valor_venda: "100,00", lojas: [{ loja_id: matriz }, { loja_id: norte }] })).id as string;
  const cliente = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Mercadinho Aurora" })).id as string;
  const vender = (quem: Pick<typeof api, "post">, valor: string) => quem.post("/vendas", { cliente_id: cliente, data: DIA, itens: [{ item_id: servico, quantidade: "1", valor_unit: valor }] });
  await vender(api, "10,00");
  const sessao = async (rota: "login" | "refresh", data: Record<string, string>) => {
    const r = await request.post(`${base}/v1/auth/${rota}?modo=token`, { data });
    expect(r.ok(), await r.text()).toBeTruthy();
    return (await r.json()) as { access_token: string; refresh_token: string };
  };
  const { refresh_token } = await sessao("login", { email: api.email, senha: SENHA });
  const { access_token } = await sessao("refresh", { refresh_token, loja_id: norte });
  await vender(clienteApi(request, { Authorization: `Bearer ${access_token}` }, { base }), "25,00");

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto("/vendas");
  const linhas = page.getByTestId("linha-venda");
  await expect(linhas).toHaveCount(1); // o padrão segue a loja atual

  if (perfil(info).celular) {
    await page.getByRole("button", { name: /^Filtros/ }).click();
    const folha = page.getByRole("dialog", { name: "Filtrar vendas" });
    await folha.getByTestId("filtro-loja").selectOption({ label: "Todas as lojas" });
    await folha.getByRole("button", { name: "Exibir 2 vendas" }).click();
    await expect(page.getByTestId("lista-celular").locator(".cel-topo-sub")).toContainText("Todas as lojas");
    await expect(page.getByTestId("total-da-lista")).toContainText("Total de 2 vendas");
    await expect(page.getByTestId("total-da-lista")).toContainText("35,00");
  } else {
    await page.getByRole("button", { name: /Busca avançada/ }).click();
    await page.getByTestId("filtro-loja").selectOption({ label: "Todas as lojas" });
  }
  await expect(linhas).toHaveCount(2);
  await expect(linhas.filter({ hasText: "Zona Norte" })).toHaveCount(1);
  const medir = async (quando: string) => {
    const m = await page.evaluate(() => {
      const w = document.querySelector(".table-wrap")!;
      return { ui: document.documentElement.dataset.ui, vw: window.innerWidth, vh: window.innerHeight, wrap: [w.clientWidth, w.scrollWidth], ths: [...w.querySelectorAll("th")].map((t) => `${t.textContent}:${Math.round(t.getBoundingClientRect().width)}:${getComputedStyle(t).display}`), linhas: [...w.querySelectorAll("tbody tr")].map((r) => Math.round(r.getBoundingClientRect().height)) };
    });
    console.log(`DIAG ${quando} ${JSON.stringify(m)}`);
  };
  if (!perfil(info).celular) {
    await medir("antes");
    await linhas.first().scrollIntoViewIfNeeded();
    await page.screenshot({ path: `test-results/telas/diag-${info.project.name}-janela.png` });
    await page.screenshot({ fullPage: true, path: `test-results/telas/diag-${info.project.name}-inteira.png` });
    await medir("depois");
  }
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `vendas de todas as lojas (${tema})` });
    // em `test-results/telas`, que o espelho guarda também quando a rodada é verde
    await page.screenshot({ animations: "disabled", fullPage: true, path: `test-results/telas/lojas76-${info.project.name}-${tema}.png` });
    if (!perfil(info).celular) {
      // o nome comprido quebra entre palavras: medido depois da captura, com a tabela já assentada
      const nomes = linhas.filter({ hasText: "Zona Norte" }).locator("td > span:not([class]), .cel-sec > span").filter({ hasText: NORTE, visible: true });
      await expect(nomes.first()).toBeVisible();
      const larguras = await nomes.evaluateAll((els) => els.map((el) => Math.round(el.getBoundingClientRect().width)));
      console.log(`largura do nome da loja (${tema}): ${larguras.join(", ")}`);
      expect(Math.min(...larguras), "largura do nome da loja na lista").toBeGreaterThanOrEqual(80);
    }
  }
  await aplicarTema(page, "light");
  if (!perfil(info).toque) {
    for (const width of [1920, 1366]) {
      await page.setViewportSize({ width, height: 1000 });
      await semRolagemLateral(page, { mensagem: `vendas de todas as lojas em ${width} px` });
      await page.screenshot({ animations: "disabled", fullPage: true, path: `test-results/telas/lojas76-desktop-${width}.png` });
    }
  }

  // o número se repete entre as lojas: o nome de cada ação diz a loja
  if (!perfil(info).celular) {
    for (const acao of ["Selecionar", "Editar", "Ações do"]) await expect(page.getByLabel(`${acao} nº 1, loja ${NORTE}`, { exact: true })).toHaveCount(1);
    await page.getByLabel(`Ações do nº 1, loja ${NORTE}`, { exact: true }).click();
    await expect(page.getByLabel(`Situação do nº 1, loja ${NORTE}`, { exact: true })).toHaveCount(1);
    await page.keyboard.press("Escape");
    await page.getByTestId("visao-quadro").click();
    await expect(page.getByLabel(`Ações do nº 1, loja ${NORTE}`, { exact: true })).toHaveCount(1);
    await page.screenshot({ animations: "disabled", fullPage: true, path: `test-results/telas/lojas76-${info.project.name}-quadro.png` });
    await page.getByTestId("visao-lista").click();
  }

  // cópia de documento de outra loja pergunta antes e diz onde a cópia nasce; da própria loja, segue como antes
  const contar = async () => ((await api.get(`/vendas?loja_id=todas&de=${DIA}&ate=${DIA}`)) as { total: number }).total;
  const copiar = async (loja: string) => {
    await page.goto(`/vendas?de=${DIA}&ate=${DIA}&loja=todas`);
    const linha = linhas.filter({ hasText: loja }).first();
    if (perfil(info).celular) {
      await linha.click();
      await page.getByRole("button", { name: "Mais ações" }).click();
    } else await linha.getByRole("button", { name: /^Ações do nº/ }).click();
    await page.getByRole("button", { name: "Gerar cópia" }).click();
  };
  await copiar(NORTE);
  const pergunta = page.getByRole("dialog", { name: `Criar a cópia na loja ${nomeMatriz}?` });
  await expect(pergunta).toContainText(NORTE);
  await page.screenshot({ animations: "disabled", path: `test-results/telas/lojas76-${info.project.name}-copia.png` });
  await pergunta.getByRole("button", { name: "Cancelar" }).click();
  await expect(pergunta).toHaveCount(0);
  expect(await contar()).toBe(2);
  await copiar(NORTE);
  await pergunta.getByRole("button", { name: "Criar cópia" }).click();
  await expect(page.getByText(`Cópia criada na loja ${nomeMatriz}: nº 2`, { exact: true })).toBeVisible();
  await expect(page).toHaveURL(/\/vendas\/[^/]+\/editar/);
  expect(await contar()).toBe(3);
  await copiar(nomeMatriz);
  await expect(page).toHaveURL(/\/vendas\/[^/]+\/editar/);
  await expect(page.getByRole("dialog", { name: /^Criar a cópia/ })).toHaveCount(0);
  expect(await contar()).toBe(4);

  // quem só tem a matriz não vê a Zona Norte, nem pedindo «todas» pelo endereço
  const grupo = (await api.post("/grupos-acesso", { nome: "Só vendas", permissoes: ["vendas.vendas.ver"] })).id as string;
  const email = `vendedor.${api.email}`;
  await api.post("/funcionarios", { nome: "Vera Vendedora", email, lojas: [matriz], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } });
  await page.context().clearCookies();
  await page.evaluate(() => localStorage.clear());
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto(`/vendas?de=${DIA}&ate=${DIA}&loja=todas`);
  // as três da matriz: a dela e as duas cópias
  await expect(linhas).toHaveCount(3);
  await expect(page.getByText("Zona Norte")).toHaveCount(0);
  // com uma loja só, «todas» no endereço é o padrão: sem o rótulo, sem a coluna e sem filtro contado
  if (perfil(info).celular) {
    await expect(page.getByTestId("lista-celular").locator(".cel-topo-sub")).toHaveText("Hoje");
    await expect(page.getByRole("button", { name: "Filtros", exact: true })).toBeVisible();
  } else {
    await expect(page.getByRole("button", { name: "Busca avançada", exact: true })).toBeVisible();
    await expect(page.getByRole("columnheader", { name: "Loja" })).toHaveCount(0);
  }
});

test("o Início do celular conta todas as aprovações que a pessoa decide", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "o Início só muda no celular");
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(request, { prefixo: "vdaprovam", empresa: "Aprovações Início E2E", nome: "Dono", base }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  const servico = (await api.post("/servicos", { nome: "Reforma de balcão", custo: "10", valor_venda: "100,00", lojas: [{ loja_id: loja }] })).id as string;
  const cliente = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Padaria Central" })).id as string;
  await api.put("/config/alcada", { versao: "0001-01-01T00:00:00Z", tipo: "venda", limite: "50", ativo: true });
  for (let i = 0; i < 4; i++) {
    const orc = (await api.post("/orcamentos", { cliente_id: cliente, data: DIA, itens: [{ item_id: servico, quantidade: "1", valor_unit: "100,00" }] })).id as string;
    await api.post("/aprovacoes", { tipo: "venda", alvo_id: orc });
  }
  const grupo = (await api.post("/grupos-acesso", { nome: "Aprovadores", permissoes: ["alcada.aprovar", "alcada.ver", "vendas.orcamentos.ver"] })).id as string;
  const email = `aprovador.${api.email}`;
  await api.post("/funcionarios", { nome: "Ana Aprovadora", email, lojas: [loja], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } });
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/");
  await expect(page.getByTestId("inicio-aprovacao")).toHaveCount(3);
  await expect(page.getByTestId("inicio-mais-aprovacoes")).toContainText("Mais 1 aprovação");
});

test("com uma loja só, «todas» no endereço abre a lista como o padrão", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const api = await empresaPorApi(request, { prefixo: "vdaunica", empresa: "Loja Única E2E", nome: "Dono", base }, info);
  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto(`/vendas?de=${DIA}&ate=${DIA}&loja=todas`);
  if (perfil(info).celular) {
    await expect(page.getByTestId("lista-celular").locator(".cel-topo-sub")).toHaveText("Hoje");
    await expect(page.getByRole("button", { name: "Filtros", exact: true })).toBeVisible();
  } else {
    await expect(page.getByRole("button", { name: "Busca avançada", exact: true })).toBeVisible();
  }
});
