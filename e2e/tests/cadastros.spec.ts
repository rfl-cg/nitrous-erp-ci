import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa, entrar } from "./helpers/empresa";
import { sairDaConta } from "./helpers/navegacao";

// Etapa 0 — Cadastros de ponta a ponta no navegador (API real + banco real).

const run = Date.now().toString(36);
const email = (p: string) => `${p}.${run}@nitrous.test`;

test.describe.serial("Cadastros", () => {
  let page: Page;
  test.beforeAll(async ({ browser }) => {
    page = await browser.newPage();
  });
  test.afterAll(async () => page.close());

  test("cadastra a empresa e mostra o dock com o submenu de Cadastros", async () => {
    await cadastrarEmpresa(page, `Loja E2E ${run}`, email("admin"));
    await expect(page.getByTestId("loja-atual")).toContainText(`Loja E2E ${run}`);
    await page.getByRole("button", { name: "Cadastros" }).hover();
    const menu = page.getByRole("menu", { name: "Cadastros" });
    await expect(menu).toBeVisible();
    for (const s of ["Clientes", "Fornecedores", "Funcionários", "Transportadoras", "Tipos e campos extras"]) await expect(menu.getByRole("menuitem", { name: s })).toBeVisible();
    await menu.getByRole("menuitem", { name: "Clientes" }).click();
    await expect(page).toHaveURL(/\/cadastros\/clientes$/);
    await expect(page.getByText("Cadastre o primeiro cliente")).toBeVisible();
  });

  test("valida CPF inválido no formulário", async () => {
    await page.goto("/cadastros/clientes/novo?completo=1");
    await page.getByRole("radio", { name: /Pessoa física/ }).click();
    await page.getByTestId("nome").fill("Cliente CPF Ruim");
    await page.getByTestId("documento").fill("11111111111");
    await page.getByTestId("salvar").click();
    await expect(page.getByText("CPF inválido. Confira os números.")).toBeVisible();
  });

  test("cria cliente PJ buscando o CNPJ e edita", async () => {
    await page.goto("/cadastros/clientes/novo?completo=1");
    await page.getByTestId("documento").fill("47960950000121");
    await page.getByTestId("buscar-cnpj").click();
    await expect(page.getByRole("textbox", { name: "Razão social", exact: true })).not.toHaveValue("", { timeout: 15_000 });
    await page.getByTestId("nome").fill("Cliente E2E PJ");
    await page.getByTestId("salvar").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Cliente E2E PJ");
    await expect(page.getByText("47.960.950/0001-21")).toBeVisible();

    await page.getByTestId("editar").click();
    await page.getByRole("textbox", { name: "Celular", exact: true }).fill("75991049960");
    await page.getByTestId("salvar").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Cliente E2E PJ");
    await page.getByRole("tab", { name: "Eventos" }).click();
    await expect(page.getByText("Dados alterados")).toBeVisible();
    await expect(page.getByText("Cadastro criado")).toBeVisible();
  });

  test("cria cliente com CNPJ alfanumérico (letras em maiúsculas) e recusa DV errado", async () => {
    await page.goto("/cadastros/clientes/novo?completo=1");
    await page.getByTestId("nome").fill("Cliente CNPJ Alfa");
    const doc = page.getByTestId("documento");
    await doc.fill("12.abc.345/01de-36");
    await expect(doc).toHaveValue("12.ABC.345/01DE-36");
    await page.getByTestId("salvar").click();
    await expect(page.getByText("CNPJ inválido. Confira os números.")).toBeVisible();

    await doc.fill("12abc34501de35");
    await expect(doc).toHaveValue("12.ABC.345/01DE-35");
    await page.getByTestId("salvar").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Cliente CNPJ Alfa");
    await expect(page.getByText("12.ABC.345/01DE-35")).toBeVisible();

    await page.goto("/cadastros/clientes");
    await page.getByTestId("busca-lista").fill("12abc345");
    await expect(page.locator("tbody tr")).toHaveCount(1);
    await expect(page.locator("tbody")).toContainText("12.ABC.345/01DE-35");
  });

  test("cria cliente pessoa física e busca na lista", async () => {
    await page.goto("/cadastros/clientes/novo?completo=1");
    await page.getByRole("radio", { name: /Pessoa física/ }).click();
    await page.getByTestId("nome").fill("Ana Paula E2E");
    await page.getByTestId("documento").fill("12345678909");
    await page.getByTestId("salvar").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Ana Paula E2E");

    await page.goto("/cadastros/clientes");
    await page.getByTestId("busca-lista").fill("ana paula");
    await expect(page.locator("tbody tr")).toHaveCount(1);
    await expect(page.locator("tbody")).toContainText("123.456.789-09");
    // painel rápido
    await page.locator("tbody tr td.cell-name").first().click();
    await expect(page.getByRole("complementary", { name: /Resumo/ }).getByRole("heading", { name: "Ana Paula E2E" })).toBeVisible();
    await page.keyboard.press("Escape");
  });

  test("ações em massa: inativar", async () => {
    await page.goto("/cadastros/clientes");
    // Aguarda a consulta: selecionar enquanto a tabela ainda está vazia não marca linhas.
    await expect(page.locator("tbody tr")).toHaveCount(3);
    await page.getByLabel("Selecionar todos").check();
    await expect(page.getByRole("toolbar", { name: "Ações em massa" })).toContainText("3 selecionados");
    await page.getByRole("toolbar", { name: "Ações em massa" }).getByRole("button", { name: "Inativar" }).click();
    await expect(page.getByText(/3 clientes inativados/)).toBeVisible();
    await page.getByRole("button", { name: /^Ativo/ }).click();
    await page.getByRole("button", { name: "Inativos" }).click();
    await expect(page.locator("tbody tr")).toHaveCount(3);
  });

  test("importa clientes de uma planilha CSV", async () => {
    await page.goto("/cadastros/clientes/importar");
    const csv = "Nome;CPF/CNPJ;E-mail;Cidade;UF\nPadaria Importada;23.033.425/0001-00;pad@imp.com;Feira de Santana;BA\nCPF ruim;111.111.111-11;;;\n";
    await page.getByTestId("arquivo-importacao").setInputFiles({ name: "clientes.csv", mimeType: "text/csv", buffer: Buffer.from(csv) });
    await expect(page.getByText("Ligue as colunas aos campos")).toBeVisible();
    await page.getByTestId("conferir").click();
    await expect(page.getByText("1 prontas")).toBeVisible();
    await page.getByTestId("confirmar-importacao").click();
    await expect(page.getByRole("heading", { name: "1 importados" })).toBeVisible();
    await page.goto("/cadastros/clientes");
    await expect(page.locator("tbody")).toContainText("Padaria Importada");
  });

  test("fornecedor e transportadora", async () => {
    for (const [rota, nome] of [["fornecedores", "Fornecedor E2E"], ["transportadoras", "Transportadora E2E"]]) {
      await page.goto(`/cadastros/${rota}/novo?completo=1`);
      await page.getByTestId("nome").fill(nome);
      await page.getByTestId("salvar").click();
      await expect(page.getByRole("heading", { level: 1 })).toContainText(nome);
      await page.goto(`/cadastros/${rota}`);
      await expect(page.locator("tbody")).toContainText(nome);
    }
  });

  test("campo extra obrigatório aparece e é validado no cliente", async () => {
    await page.goto("/cadastros/auxiliares");
    await page.getByRole("tab", { name: "Campos extras", exact: true }).click();
    await page.getByRole("button", { name: "Novo campo" }).click();
    const dlg = page.getByRole("dialog");
    await dlg.getByLabel("Nome").fill("Ramo E2E");
    await dlg.getByRole("switch", { name: "Obrigatório" }).click();
    await dlg.getByRole("button", { name: "Salvar campo" }).click();
    await expect(page.getByRole("cell", { name: "Ramo E2E" })).toBeVisible();

    await page.goto("/cadastros/clientes/novo?completo=1");
    await page.getByRole("radio", { name: /Pessoa física/ }).click();
    await page.getByTestId("nome").fill("Sem ramo");
    await page.getByTestId("salvar").click();
    await expect(page.getByText("Preencha Ramo E2E.")).toBeVisible();
    await page.getByLabel("Ramo E2E").fill("Varejo");
    await page.getByTestId("salvar").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Sem ramo");
  });

  test("chave de API e MCP pelo navegador", async () => {
    await page.goto("/configuracoes/chaves-api");
    await page.getByTestId("nova-chave").click();
    await page.getByRole("dialog").getByLabel("Nome").fill("Agente E2E");
    await page.getByRole("dialog").getByRole("button", { name: "Criar chave" }).click();
    const chave = (await page.getByTestId("chave-criada").textContent())!.trim();
    expect(chave).toMatch(/^nk_/);
    await page.getByRole("button", { name: "Pronto, guardei" }).click();

    const res = await page.request.post("/mcp", {
      headers: { Authorization: `Bearer ${chave}`, "Content-Type": "application/json", Accept: "application/json, text/event-stream" },
      data: { jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "buscar_clientes", arguments: { busca: "padaria" } } },
    });
    expect(res.ok()).toBeTruthy();
    const corpo = await res.text();
    expect(corpo).toContain("Padaria Importada");
    const semChave = await page.request.post("/mcp", { data: { jsonrpc: "2.0", id: 1, method: "tools/list" } });
    expect(semChave.status()).toBe(401);
  });

  test("funcionário com acesso entra com permissões de vendedor", async () => {
    await page.goto("/cadastros/funcionarios/novo?completo=1");
    await page.getByTestId("func-nome").fill("Vendedora E2E");
    await page.getByTestId("func-email").fill(email("vendedora"));
    await page.getByRole("switch", { name: "Permitir acesso ao sistema" }).click();
    await page.getByTestId("func-grupo").selectOption({ label: "Vendedor" });
    await page.getByTestId("func-senha").fill("vendedora-123");
    await page.getByTestId("salvar").click();
    await expect(page.getByText("Funcionário cadastrado")).toBeVisible();

    await sairDaConta(page, false);
    await entrar(page, email("vendedora"), { senha: "vendedora-123" });
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Vendedora");
    await page.goto("/cadastros/clientes");
    await expect(page.getByTestId("novo")).toBeVisible(); // vendedor cria cliente
    await page.goto("/cadastros/fornecedores");
    await expect(page.getByTestId("novo")).toHaveCount(0); // mas não cria fornecedor
    await sairDaConta(page, false);
  });

  test("outra empresa não enxerga os dados da primeira", async () => {
    await cadastrarEmpresa(page, `Concorrente ${run}`, email("outra"));
    await page.goto("/cadastros/clientes");
    await expect(page.getByText("Cadastre o primeiro cliente")).toBeVisible();
    await page.getByTestId("busca-global").click();
    await page.getByRole("textbox", { name: "Busca global" }).fill("Cliente E2E");
    // IA-01: a paleta sempre oferece «Pedir ao Assistente»; o que não pode aparecer é cliente da outra empresa
    const paleta = page.getByRole("dialog", { name: "Paleta de comandos" });
    await expect(paleta.getByText("Pedir ao Assistente: Cliente E2E")).toBeVisible();
    await expect(paleta.getByText("Clientes", { exact: true })).toHaveCount(0);
  });
});
