import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { conferirAlturaDeToque, verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { emailsUnicos, cadastrarEmpresa, SENHA } from "./helpers/empresa";

// LX-09: monitor de preços dos concorrentes. A leitura do encarte usa o leitor FALSO da API do E2E (NITROUS_AI_MONITOR_FALSO): texto
// «nome ... 1,99» vira linhas; uma foto vira três linhas fixas (uma delas combo). Nenhuma IA de verdade é chamada.

const run = Date.now().toString(36);
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .pc-fontes button, .pc-link, .pc-add, .page-head .btn, .tabs button, .chip", formularios: true };

test.describe.serial("Preços dos concorrentes (LX-09)", () => {
  let ctx: BrowserContext;
  let page: Page;
  let toque = false;
  let sufixo = "";
  let token = "";
  let emails: ReturnType<typeof emailsUnicos>; // criado no beforeAll: o describe roda uma vez por arquivo e os perfis o compartilham
  const admin = () => emails("admin");

  test.beforeAll(async ({ browser }, testInfo) => {
    toque = perfil(testInfo).toque;
    sufixo = testInfo.project.name;
    emails = emailsUnicos("precos", testInfo);
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `Precos ${run} ${sufixo}`, admin(), { nome: "Admin Preços" });
    const login = await page.request.post("/v1/auth/login", { data: { email: admin(), senha: SENHA } });
    token = (await login.json()).access_token;
    const h = { Authorization: `Bearer ${token}` };
    const lojaId = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
    const tabelas = (await (await page.request.get("/v1/tabelas-preco", { headers: h })).json()) as { id: string; padrao: boolean }[];
    const tabela = tabelas.find((t) => t.padrao)!.id;
    for (const [nome, valor] of [["Detergente líquido 500 ml", "2.49"], ["Desinfetante 2 L", "8.90"]]) {
      const r = await page.request.post("/v1/produtos", { headers: h, data: { nome, custo: "1,00", precos: [{ tabela_id: tabela, valor }], lojas: [{ loja_id: lojaId, atual: "10" }] } });
      expect(r.ok(), await r.text()).toBeTruthy();
    }
  });

  test.afterAll(async () => {
    await ctx?.close();
  });

  test("Modo vendedor: texto colado → conferência → gravação → ranking do produto", async () => {
    test.skip(!toque, "o Modo vendedor é do celular e do tablet");
    await page.goto("/campo/precos");
    await expect(page.getByRole("heading", { name: "Preços dos concorrentes" })).toBeVisible();
    await verificaLayout(page, LAYOUT);
    // concorrente novo, sem sair da tela
    await page.getByTestId("precos-empresa").selectOption({ label: "+ Nova empresa…" });
    await page.getByTestId("precos-nova-empresa").fill("Atacadão E2E");
    await page.getByRole("button", { name: "Salvar", exact: true }).click();
    await expect(page.getByTestId("precos-empresa")).toContainText("Atacadão E2E");
    await expect(page.getByTestId("precos-gasto")).toContainText("US$ 0,00 de US$ 1,00");
    // sem páginas, a leitura recusa
    await page.getByTestId("precos-ler").click();
    await expect(page.getByTestId("precos-erro")).toContainText("Adicione ao menos uma página");
    await page.getByRole("button", { name: "Texto", exact: true }).click();
    await page.getByTestId("precos-texto").fill("OFERTAS ATÉ 30/11\nDetergente líquido 500 ml ... 1,99\nDesinfetante 2 L ... 7,49\nrodapé");
    await page.getByTestId("precos-ler").click();
    const linhas = page.getByTestId("precos-linha");
    await expect(linhas).toHaveCount(2);
    await expect(linhas.first()).toContainText("sugerido");
    await verificaLayout(page, LAYOUT);
    // a caixa de marcar é pequena de propósito (16 px), mas a área de toque em volta dela tem 44 px
    const area = await linhas.first().locator(".pc-ck").boundingBox();
    conferirAlturaDeToque(area!.width);
    conferirAlturaDeToque(area!.height);
    // conferência: corrige o preço do desinfetante e tira o detergente da gravação
    await linhas.nth(1).getByLabel("Preço").fill("7,59");
    await linhas.first().getByRole("checkbox").uncheck();
    await expect(page.getByTestId("precos-gravar")).toContainText("Salvar 1 preço");
    await page.getByTestId("precos-gravar").click();
    await expect(page.getByText("1 preço registrado de Atacadão E2E")).toBeVisible();
    // consultar: o produto ligado mostra o menor preço e abre o top-3
    await page.getByRole("tab", { name: "Consultar produto" }).or(page.getByRole("button", { name: "Consultar produto" })).first().click();
    await expect(page.getByText("Desinfetante 2 L")).toBeVisible();
    await page.getByText("Desinfetante 2 L").click();
    await expect(page.getByTestId("precos-ranking")).toContainText("Atacadão E2E");
    await expect(page.getByTestId("precos-ranking")).toContainText("R$ 7,59");
    await expect(page.getByTestId("precos-ranking")).toContainText("R$ 8,90");
    await verificaLayout(page, LAYOUT);
  });

  test("computador e tablet: foto → conferência com combo e item trocado → ranking e envios", async () => {
    await page.goto("/itens/precos-concorrentes");
    await expect(page.getByRole("heading", { name: "Preços dos concorrentes" })).toBeVisible();
    await page.getByTestId("precos-enviar").click();
    const janela = page.getByRole("dialog", { name: "Enviar encarte" });
    await expect(janela).toBeVisible();
    await janela.getByTestId("precos-empresa").selectOption({ label: "+ Nova empresa…" });
    await janela.getByTestId("precos-nova-empresa").fill("Mercado Rede Boa E2E");
    await janela.getByRole("button", { name: "Salvar", exact: true }).click();
    await expect(janela.getByTestId("precos-empresa")).toContainText("Mercado Rede Boa E2E");
    await janela.getByTestId("precos-arquivo").setInputFiles({ name: "encarte.png", mimeType: "image/png", buffer: PNG });
    await expect(janela.getByRole("button", { name: "Remover a página 1" })).toBeVisible();
    await janela.getByTestId("precos-ler").click();
    const linhas = janela.getByTestId("precos-linha");
    await expect(linhas).toHaveCount(3);
    // o café é combo (3 un): o botão usa o preço por unidade
    const cafe = linhas.nth(2);
    await expect(cafe).toContainText("Combo: preço de 3 unidades");
    await cafe.getByRole("button", { name: /usar R\$\s*10,60 por unidade/ }).click();
    await expect(cafe.getByLabel("Preço")).toHaveValue("10,60");
    await expect(cafe).not.toContainText("Combo");
    // ligar o café a um produto do cadastro pela busca
    await cafe.getByRole("button", { name: "Vincular a um produto…" }).click();
    await page.getByTestId("precos-busca-item").fill("Detergente");
    await page.getByRole("button", { name: /Detergente líquido 500 ml/ }).last().click();
    await expect(cafe).toContainText("Detergente líquido 500 ml");
    await janela.getByTestId("precos-gravar").click();
    await expect(page.getByText("3 preços registrados de Mercado Rede Boa E2E")).toBeVisible();
    await expect(janela).toHaveCount(0);

    // a tabela compara o nosso preço com o menor lá fora
    const tabela = page.getByTestId("precos-tabela");
    await expect(tabela).toContainText("Detergente líquido 500 ml");
    await expect(page.getByText(/\+\d+,\d%/).first()).toBeVisible();
    await tabela.getByText("Detergente líquido 500 ml").first().click();
    await expect(page.getByTestId("precos-ranking")).toContainText("Mercado Rede Boa E2E");
    await page.keyboard.press("Escape");
    if (toque) await verificaLayout(page, LAYOUT);
    // envios: o gasto de IA do mês aparece
    await page.getByRole("tab", { name: "Envios" }).click();
    await expect(page.getByTestId("precos-envios")).toContainText("Mercado Rede Boa E2E");
    await expect(page.getByText("IA no mês")).toBeVisible();
    if (toque) await verificaLayout(page, LAYOUT);
  });

  test("teto diário: no teto a leitura para, avisa e deixa lançar os preços à mão", async () => {
    const h = { Authorization: `Bearer ${token}` };
    const r = await page.request.put("/v1/precos-concorrentes/gasto/teto", { headers: h, data: { teto_diario_microusd: 1 } });
    expect(r.ok(), await r.text()).toBeTruthy();
    await page.goto("/itens/precos-concorrentes");
    await page.getByTestId("precos-enviar").click();
    const janela = page.getByRole("dialog", { name: "Enviar encarte" });
    await janela.getByRole("button", { name: "Texto", exact: true }).click();
    await janela.getByTestId("precos-texto").fill("Detergente líquido 500 ml ... 1,89");
    // no teto, a tela avisa antes e troca «Ler com IA» por «Lançar os preços à mão»
    await expect(janela.getByTestId("precos-teto-aviso")).toContainText("teto de IA de hoje");
    await expect(janela.getByTestId("precos-ler")).toHaveCount(0);
    // lança à mão e grava
    await janela.getByTestId("precos-a-mao").click();
    const linha = janela.getByTestId("precos-linha").first();
    await linha.getByLabel("Produto").fill("Detergente líquido 500 ml");
    await linha.getByLabel("Preço").fill("1,89");
    await janela.getByTestId("precos-gravar").click();
    await expect(page.getByText(/1 preço registrado de/)).toBeVisible();
    // quem tem a permissão ajusta o teto pela tela
    // CEL-09B: no celular o teto é o ícone «Teto de IA» do alto
    await page.getByTestId("precos-teto").or(page.getByRole("button", { name: "Teto de IA", exact: true })).click();
    const teto = page.getByRole("dialog", { name: "Teto diário de gasto de IA" });
    await teto.getByTestId("precos-teto-valor").fill("2,50");
    await teto.getByTestId("precos-teto-salvar").click();
    await expect(page.getByText("Teto diário salvo.")).toBeVisible();
    const g = await (await page.request.get("/v1/precos-concorrentes/gasto", { headers: h })).json();
    expect(g.teto_diario_microusd).toBe(2_500_000);
  });
});
