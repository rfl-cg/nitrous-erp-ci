import { expect, test, type Page } from "@playwright/test";
import { lerDownload } from "./helpers/arquivos";
import { apiLogada, cadastrarEmpresa, SENHA, entrar } from "./helpers/empresa";
import { contarRequisicoes } from "./helpers/requisicoes";
import { abrirPaginaVigiada } from "./helpers/erros-pagina";
import { assentar } from "./helpers/esperas";

// R-01 — Relatórios: hub, tela única de relatório e o relatório de Clientes, de ponta a ponta.

const run = Date.now().toString(36);
const EMAIL = `relatorios.${run}@nitrous.test`;
const EMAIL_SEM = `relatorios.sem.${run}@nitrous.test`;

test.describe.serial("Relatórios", () => {
  let page: Page;
  let erros: string[];
  test.beforeAll(async ({ browser }) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
    // espia o diálogo de impressão do navegador
    await page.addInitScript(() => {
      (window as unknown as { __impressoes: number }).__impressoes = 0;
      window.print = () => {
        (window as unknown as { __impressoes: number }).__impressoes++;
      };
    });
  });
  test.afterAll(async () => page.close());

  test("prepara a empresa, os clientes e um usuário sem permissão de relatórios", async () => {
    await cadastrarEmpresa(page, `Papelaria Relatorios ${run}`, EMAIL);
    const { get, post } = await apiLogada(page.request, EMAIL);
    const pessoa = (nome: string, cpf: string, cidade: string, email: string) => ({
      tipo_pessoa: "PF", nome, documento: cpf, email, data_nascimento: "1990-05-17",
      enderecos: [{ cep: "44001000", logradouro: "Rua A", numero: "10", bairro: "Centro", cidade, uf: "BA" }],
    });
    await post("/clientes", pessoa("Ana Relatório", "52998224725", "Salvador", `ana.${run}@nitrous.test`));
    await post("/clientes", pessoa("Bruno Relatório", "11144477735", "Feira de Santana", `bruno.${run}@nitrous.test`));
    await post("/clientes", pessoa("=Formula Relatório", "12345678909", "Salvador", `formula.${run}@nitrous.test`));

    // usuário que vê clientes, mas não tem relatórios
    const me = await get("/auth/me");
    const grupo = await post("/grupos-acesso", { nome: "Só clientes", permissoes: ["cadastros.clientes.ver"] });
    await post("/funcionarios", {
      nome: "Usuário Sem Relatórios", email: EMAIL_SEM, lojas: [me.loja_atual.id],
      horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
      acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA },
    });
  });

  test("o dock abre o submenu de Relatórios e o hub mostra o relatório de Clientes", async () => {
    await page.goto("/");
    await page.getByRole("button", { name: "Relatórios", exact: true }).hover();
    const menu = page.getByRole("menu", { name: "Relatórios" });
    await expect(menu).toBeVisible();
    for (const s of ["Todos os relatórios", "Cadastros", "Vendas", "Estoque", "Financeiro", "Fiscal"]) {
      await expect(menu.getByRole("menuitem", { name: s })).toBeVisible();
    }
    // MENU-62: os logs saíram de Relatórios e ficam em Configurações (Pessoas e acesso)
    await page.getByRole("button", { name: "Configurações", exact: true }).hover();
    await expect(page.getByRole("menu", { name: "Configurações" }).getByRole("menuitem", { name: "Logs do sistema" })).toBeVisible();
    await page.getByRole("button", { name: "Relatórios", exact: true }).hover();
    await menu.getByRole("menuitem", { name: "Todos os relatórios" }).click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Todos os relatórios");
    const hub = page.getByTestId("relatorios-hub");
    await expect(hub.getByTestId("relatorio-clientes")).toBeVisible();
    // o que já existe em outros módulos só é apontado
    await expect(hub.getByRole("link", { name: /DRE gerencial/ })).toHaveAttribute("href", "/financeiro/dre");
    await expect(hub.getByRole("link", { name: /Fluxo de caixa/ })).toHaveAttribute("href", "/financeiro/fluxo-de-caixa");
    await expect(hub.getByRole("link", { name: /Comissão por venda/ })).toHaveAttribute("href", "/vendas/comissoes");
    await expect(hub.getByRole("link", { name: /Movimentações por produto/ })).toHaveAttribute("href", "/estoque/movimentacoes");

    await page.getByRole("button", { name: "Relatórios", exact: true }).hover();
    await page.getByRole("menu", { name: "Relatórios" }).getByRole("menuitem", { name: "Cadastros" }).click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Relatórios de cadastros");
    await page.getByTestId("relatorio-clientes").click();
    await expect(page).toHaveURL(/\/relatorios\/cadastros\/clientes$/);
  });

  test("o relatório de Clientes já abre gerado, com as colunas padrão", async () => {
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Clientes");
    await expect(page.getByTestId("rel-total")).toContainText("3 resultados");
    const tabela = page.getByTestId("rel-tabela");
    for (const c of ["Tipo", "Nome/Razão social", "Documento", "Telefone/Celular", "E-mail", "Cidade", "Vendedor/Responsável"]) {
      await expect(tabela.getByRole("columnheader", { name: c })).toBeVisible();
    }
    await expect(tabela.getByRole("columnheader", { name: "Nascimento" })).toHaveCount(0);
    // ordem alfabética e célula vazia com o traço da referência
    const nomes = await tabela.locator("tbody tr td:nth-child(2)").allTextContents();
    expect([...nomes].sort()).toEqual(["=Formula Relatório", "Ana Relatório", "Bruno Relatório"]);
    expect(nomes.indexOf("Ana Relatório")).toBeLessThan(nomes.indexOf("Bruno Relatório"));
    await expect(tabela.locator("tbody tr").first().locator("td").last()).toHaveText("------");
  });

  test("Gerenciar colunas: marca e desmarca, e a escolha fica no navegador", async () => {
    await page.getByTestId("rel-colunas").click();
    await page.getByTestId("coluna-nascimento").check();
    await page.getByTestId("coluna-email").uncheck();
    const tabela = page.getByTestId("rel-tabela");
    await expect(tabela.getByRole("columnheader", { name: "Nascimento" })).toBeVisible();
    await expect(tabela.getByRole("columnheader", { name: "E-mail" })).toHaveCount(0);
    await expect(tabela.locator("tbody tr").nth(1)).toContainText("17/05/1990");
    await page.keyboard.press("Escape");
    await page.reload();
    await expect(page.getByTestId("rel-tabela").getByRole("columnheader", { name: "Nascimento" })).toBeVisible();
    await expect(page.getByTestId("rel-tabela").getByRole("columnheader", { name: "E-mail" })).toHaveCount(0);
  });

  test("Busca avançada filtra, ordena e mostra o estado vazio", async () => {
    await page.getByTestId("rel-busca").click();
    await page.getByTestId("filtro-cidade").fill("Feira");
    await page.getByTestId("rel-gerar").click();
    await expect(page.getByTestId("rel-total")).toContainText("1 resultado");
    await expect(page.getByTestId("rel-tabela")).toContainText("Bruno Relatório");

    await page.getByTestId("filtro-cidade").fill("Cidade que não existe");
    await page.getByTestId("rel-gerar").click();
    await expect(page.getByText("Nenhum resultado para estes filtros")).toBeVisible();
    await page.getByRole("button", { name: "Limpar busca" }).click();
    await expect(page.getByTestId("rel-total")).toContainText("3 resultados");

    // ordenar pelo cabeçalho: um clique inverte a ordem
    const tabela = page.getByTestId("rel-tabela");
    const antes = await tabela.locator("tbody tr td:nth-child(2)").allTextContents();
    await tabela.getByRole("columnheader", { name: "Nome/Razão social" }).click();
    await expect.poll(() => tabela.locator("tbody tr td:nth-child(2)").allTextContents()).toEqual([...antes].reverse());
  });

  test("Exportar baixa o CSV com as colunas escolhidas e sem fórmula executável", async () => {
    await page.getByTestId("rel-exportar").click();
    const [download] = await Promise.all([page.waitForEvent("download"), page.getByTestId("rel-exportar-csv").click()]);
    expect(download.suggestedFilename()).toMatch(/^relatorio-clientes-\d{4}-\d{2}-\d{2}\.csv$/);
    const csv = await lerDownload(download, "utf8");
    expect(csv).toContain("Nome/Razão social;Documento;Telefone/Celular;Nome/Nome fantasia");
    expect(csv).toContain("Nascimento");
    expect(csv).not.toContain("E-mail");
    expect(csv).toContain("Ana Relatório");
    expect(csv).toContain("'=Formula Relatório");
    expect(csv).not.toMatch(/(^|\n)=Formula/);

    const [xlsx] = await Promise.all([page.waitForEvent("download"), page.getByTestId("rel-exportar").click().then(() => page.getByTestId("rel-exportar-xlsx").click())]);
    expect(xlsx.suggestedFilename()).toMatch(/\.xlsx$/);
  });

  // DUP-192: um download só e um aviso só. O clique em «Planilha (.xlsx)» fecha o menu e o «Exportar» fica desabilitado
  // enquanto baixa, então o E2E não consegue entregar um 2º clique ao gancho; a guarda do segundo clique (`exportarUmaVez`)
  // é provada pelos testes de unidade de `apps/web/tests/csv.test.mjs`. Aqui a resposta é atrasada para a janela existir de verdade.
  test("Exportar com clique duplo baixa um arquivo só e avisa uma vez", async () => {
    const toasts = page.locator(".toasts .toast").filter({ hasText: "Arquivo exportado" });
    await expect(toasts).toHaveCount(0, { timeout: 20_000 }); // os avisos dos testes anteriores saem da tela primeiro
    const baixados: string[] = [];
    const anotar = (d: { suggestedFilename: () => string }) => baixados.push(d.suggestedFilename());
    let pedidos = 0;
    const atrasar = async (rota: import("@playwright/test").Route) => {
      pedidos++;
      await new Promise((r) => setTimeout(r, 800));
      await rota.continue();
    };
    page.on("download", anotar);
    await page.route(/\/v1\/relatorios\/[^/]+\/exportar/, atrasar);
    try {
      await page.getByTestId("rel-exportar").click();
      // com o menu ainda abrindo, o Playwright tenta de novo rolando a página e o item pode parar por cima da barra do topo:
      // o 2º clique caía na «Busca global» (menu já fechado) e a paleta ficava aberta para o teste seguinte.
      await assentar(page);
      const primeiro = page.waitForEvent("download");
      await page.getByTestId("rel-exportar-xlsx").dblclick();
      await expect(page.locator(".cmdk-overlay")).not.toHaveClass(/open/);
      expect((await primeiro).suggestedFilename()).toMatch(/\.xlsx$/);
      await expect(toasts).toHaveCount(1);
      await page.waitForTimeout(1200); // tempo para um segundo download, se houvesse
      expect(baixados).toHaveLength(1);
      expect(pedidos).toBe(1);
      await expect(toasts).toHaveCount(1);
      await expect(page.getByTestId("rel-exportar")).toBeEnabled(); // terminou: o botão volta
    } finally {
      page.off("download", anotar);
      await page.unroute(/\/v1\/relatorios\/[^/]+\/exportar/, atrasar);
    }
  });

  test("Imprimir chama a impressão do navegador", async () => {
    await page.getByTestId("rel-imprimir").click();
    expect(await page.evaluate(() => (window as unknown as { __impressoes: number }).__impressoes)).toBe(1);
  });

  test("o usuário sem permissão de relatórios não vê o item nem abre o relatório", async ({ browser }) => {
    const outro = await browser.newPage();
    try {
      await entrar(outro, EMAIL_SEM);
      await expect(outro.getByRole("heading", { level: 1 })).toBeVisible();
      // MENU-62: sem nenhum item liberado, o módulo nem aparece no dock (antes abria um submenu vazio)
      await expect(outro.locator("nav.dock [data-mod=inicio]")).toBeVisible(); // o menu já montou
      await expect(outro.locator("nav.dock [data-mod=relatorios]")).toHaveCount(0);

      await outro.goto("/relatorios");
      await expect(outro.getByText("Nenhum relatório disponível")).toBeVisible();
      await outro.goto("/relatorios/cadastros/clientes");
      await expect(outro.getByText("Relatório não encontrado")).toBeVisible();
    } finally {
      await outro.close();
    }
  });

  // Fica no fim: troca de tela, e Exportar/Imprimir usam o relatório de Clientes aberto.
  // DUP-124: o filtro avançado lê formas e centros do cache de lib/listas-apoio.ts (mesma chave de useFormas/useCentros),
  // então cada cadastro é pedido UMA vez só na tela, mesmo abrindo e fechando o filtro. Conta desde antes de abrir a tela.
  // Sem depender de perfil: o painel de busca avançada abre do mesmo jeito no computador, no tablet e no celular.
  for (const caso of [
    { rota: "/relatorios/financeiro/contas-a-pagar", filtros: [{ id: "forma_id", api: "/v1/formas-pagamento" }, { id: "centro_custo_id", api: "/v1/centros-custo" }] },
    { rota: "/relatorios/vendas/vendas", filtros: [{ id: "forma_id", api: "/v1/formas-pagamento" }] },
  ]) {
    test(`o filtro avançado de ${caso.rota} pede cada cadastro uma vez só (formas e centros pelo cache comum)`, async () => {
      const pedidos = caso.filtros.map((f) => ({ ...f, vistas: contarRequisicoes(page, "GET", f.api) }));
      await page.goto(caso.rota);
      await expect(page.getByTestId("rel-busca")).toBeVisible();
      await page.getByTestId("rel-busca").click();
      await expect(page.getByTestId("rel-busca-painel")).toBeVisible();
      // o campo vira lista (select) quando as opções chegam; antes disso é um campo de texto com o mesmo testid
      for (const f of caso.filtros) await expect(page.getByTestId(`filtro-${f.id}`)).toHaveJSProperty("tagName", "SELECT");
      for (const f of pedidos) expect(f.vistas, f.api).toHaveLength(1);
      // fecha e abre de novo: o cache vale, nada é pedido outra vez
      await page.getByTestId("rel-busca").click();
      await page.getByTestId("rel-busca").click();
      for (const f of caso.filtros) await expect(page.getByTestId(`filtro-${f.id}`)).toHaveJSProperty("tagName", "SELECT");
      for (const f of pedidos) expect(f.vistas, f.api).toHaveLength(1);
    });
  }

  test("sem erros de página durante o fluxo", async () => {
    expect(erros).toEqual([]);
  });
});
