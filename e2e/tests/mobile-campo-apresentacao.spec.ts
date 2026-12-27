import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout, aplicarTema } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { assentar } from "./helpers/esperas";
import { linhaCat as linha } from "./helpers/pedido-passos";
import { emailsUnicos, cadastrarEmpresa, apiLogada } from "./helpers/empresa";
import { abrirMaisDoCampo } from "./helpers/navegacao";

// VC-10: «Catálogo para o cliente» (apresentação na tela: claro, foto primeiro, sem custo, saída só segurando).
// VC-11: tablet na horizontal em duas colunas (catálogo + pedido fixo) e o resto (retrato, celular, computador) como era.
// Roda no desktop e em todos os perfis de toque.

const run = Date.now().toString(36);
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");
const LAYOUT_CLIENTE = { navegacao: ".cp-apr-top, .cp-apr-sair .btn, .cp-apr-tabelas button, .cp-chip" };
const LAYOUT_DUAS = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-prod, .cp-chip, .cp-painel .cp-st, .cp-painel .cp-cta-pedido, .cp-painel .cp-stp button" };

const cartao = (page: Page, nome: string) => page.getByTestId("cliente-produto").filter({ hasText: nome });

/** Segura o «Sair» por `ms` com o ponteiro (mouse ou toque emulado) e solta. */
async function segurar(page: Page, ms: number) {
  const caixa = (await page.getByTestId("cliente-sair").boundingBox())!;
  await page.mouse.move(caixa.x + caixa.width / 2, caixa.y + caixa.height / 2);
  await page.mouse.down();
  await page.waitForTimeout(ms);
  await page.mouse.up();
}

test.describe.serial("Catálogo para o cliente e tablet em duas colunas (VC-10, VC-11)", () => {
  let ctx: BrowserContext;
  let page: Page;
  let largura = 0;
  let toque = false;
  let sufixo = "";
  let emails: ReturnType<typeof emailsUnicos>; // criado no beforeAll: o describe roda uma vez por arquivo e os perfis o compartilham
  const admin = () => emails("admin");
  const sabao = `Sabão Brisa ${run}`;
  const amaciante = `Amaciante Lume ${run}`;
  const escondido = `Detergente Oculto ${run}`;
  let nomeOutra = "";

  test.beforeAll(async ({ browser }, testInfo) => {
    const p = perfil(testInfo);
    largura = p.largura;
    toque = p.toque;
    sufixo = testInfo.project.name;
    emails = emailsUnicos("apres", testInfo);
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `Apresentação ${run} ${sufixo}`, admin(), { nome: "Admin Apresentação" });

    const { cabecalho: h, post } = await apiLogada(page.request, admin());
    const lojaId = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
    const tabelas = (await (await page.request.get("/v1/tabelas-preco", { headers: h })).json()) as { id: string; nome: string; padrao: boolean }[];
    const atacado = tabelas.find((t) => t.padrao)!;
    // a empresa já nasce só com a tabela padrão; a segunda é a que o cliente escolhe na tela
    nomeOutra = `Atacado ${run}`;
    const varejo = await post("/tabelas-preco", { nome: nomeOutra, lucro_pct: "0", lojas: [lojaId] });
    const gBrisa = await post("/grupos-produtos", { nome: "Brisa" });
    const gLume = await post("/grupos-produtos", { nome: "Lume" });
    const preco = (a: string, v: string) => [{ tabela_id: atacado.id, valor: a }, { tabela_id: varejo.id, valor: v }];
    // custo 7,77 (o dono tem a permissão de custos: mesmo assim a apresentação não pode mostrar nem trazer); saldo 13 (nunca em número)
    const pSabao = await post("/produtos", { nome: sabao, custo: "7,77", grupo_id: gBrisa.id, precos: preco("120.00", "150.00"), lojas: [{ loja_id: lojaId, atual: "13" }] });
    await post("/produtos", { nome: amaciante, custo: "7,77", grupo_id: gLume.id, precos: preco("86.00", "99.00"), lojas: [{ loja_id: lojaId, atual: "0" }] });
    await post("/produtos", { nome: escondido, custo: "7,77", grupo_id: gBrisa.id, precos: preco("40.00", "45.00"), lojas: [{ loja_id: lojaId, atual: "0" }] });
    const f = await page.request.post(`/v1/produtos/${pSabao.id}/fotos`, { headers: h, multipart: { arquivo: { name: "sabao.png", mimeType: "image/png", buffer: PNG } } });
    expect(f.ok(), await f.text()).toBeTruthy();
    // regra do vendedor (§17.10): sem estoque só aparece o grupo liberado («Lume»); o cliente segue a mesma regra
    const c = await page.request.put("/v1/campo/config", { headers: h, data: { filtrar_estoque: true, grupos_sem_estoque: [gLume.id] } });
    expect(c.ok(), await c.text()).toBeTruthy();
  });
  test.afterAll(async () => {
    await ctx.close();
  });

  test("VC-10: apresentação clara, sem custo, com a regra do vendedor e tabela de preços", async () => {
    const respostas: { url: string; corpo: string }[] = [];
    const pedidos: string[] = []; // chamadas do catálogo feitas já dentro da apresentação
    let dentro = false;
    page.on("request", (r) => dentro && r.url().includes("/campo/catalogo") && pedidos.push(r.url()));
    page.on("response", async (r) => {
      if (r.url().includes("/campo/catalogo")) respostas.push({ url: r.url(), corpo: await r.text().catch(() => "") });
    });
    // o aparelho está no tema escuro: a apresentação continua clara
    await page.goto("/campo");
    await aplicarTema(page, "dark");
    await abrirMaisDoCampo(page);
    await page.getByTestId("campo-ao-cliente").click();
    await expect(page).toHaveURL(/\/campo\/cliente$/);
    dentro = true; // as chamadas do catálogo do vendedor (antes de abrir a apresentação) não contam
    const tela = page.getByTestId("campo-apresentacao");
    await expect(tela).toBeVisible();
    expect(await tela.evaluate((el) => getComputedStyle(el).backgroundColor)).toBe("rgb(246, 246, 247)");
    // sem barra, sem cabeçalho do vendedor, sem pedido
    await expect(page.locator(".cp-fbar, .cp-top, .cp-painel, .cs-barra")).toHaveCount(0);

    // regra do vendedor: o item sem estoque de grupo comum some; o de grupo liberado mostra «Indisponível agora»
    await expect(cartao(page, sabao)).toBeVisible();
    await expect(cartao(page, sabao).getByTestId("cliente-disponibilidade")).toHaveText("Disponível");
    await expect(cartao(page, sabao).locator(".cp-foto img")).toBeVisible();
    await expect(cartao(page, sabao)).toContainText("R$ 120,00");
    await expect(cartao(page, escondido)).toHaveCount(0);
    // a tabela de preços escolhida troca o preço
    await page.getByRole("radio", { name: nomeOutra, exact: true }).click();
    await expect(cartao(page, sabao)).toContainText("R$ 150,00");
    // grupos viram chips; «Lume» mostra o indisponível
    await page.getByRole("button", { name: "Lume", exact: true }).click();
    await expect(cartao(page, amaciante)).toBeVisible();
    await expect(cartao(page, amaciante).getByTestId("cliente-disponibilidade")).toHaveText("Indisponível agora");
    await expect(cartao(page, amaciante)).toContainText("R$ 99,00");
    await expect(cartao(page, sabao)).toHaveCount(0);
    await page.getByRole("button", { name: "Todos", exact: true }).click();
    await page.getByLabel("Procurar produto").fill("amaciante");
    await expect(cartao(page, amaciante)).toBeVisible();
    await expect(cartao(page, sabao)).toHaveCount(0);
    await page.getByLabel("Limpar busca").click();
    await expect(cartao(page, sabao)).toBeVisible();

    // nada de custo, margem, saldo numérico nem edição (DOM e respostas da API)
    const html = await tela.evaluate((el) => el.outerHTML); // só a tela (o HTML da página inclui o código do app)
    const texto = await tela.innerText();
    for (const proibido of ["7,77", "7.77", "Margem", "Custo", "custo"]) {
      expect(html, `DOM com «${proibido}»`).not.toContain(proibido);
    }
    expect(texto).not.toMatch(/\b13\b/);
    expect(respostas.length).toBeGreaterThan(0);
    for (const r of respostas.filter((x) => x.url.includes("para_cliente=true"))) expect(r.corpo, r.url).not.toContain('"custo"');
    // a sincronização do catálogo do aparelho (VC-08, `desde=`) roda em segundo plano por baixo da tela e não é consulta da apresentação
    const consultas = pedidos.filter((u) => !u.includes("desde="));
    expect(consultas.length).toBeGreaterThan(0);
    expect(consultas.every((u) => u.includes("para_cliente=true")), consultas.join(", ")).toBeTruthy();
    await expect(page.getByRole("button", { name: /Adicionar|Mais |Menos /i })).toHaveCount(0);
    await expect(page.locator("input")).toHaveCount(1); // só a busca
    await expect(page.locator(".cp-add, .cp-stp, a[href]")).toHaveCount(0);
    if (toque) await verificaLayout(page, LAYOUT_CLIENTE);
  });

  test("VC-10: a saída exige segurar; toque curto e «voltar» não saem", async () => {
    // toque curto: só explica
    await page.getByTestId("cliente-sair").click();
    await expect(page.getByTestId("cliente-dica-sair")).toHaveText("Segure para sair");
    await expect(page).toHaveURL(/\/campo\/cliente$/);
    // soltar antes da hora não sai
    await segurar(page, 500);
    await page.waitForTimeout(900);
    await expect(page).toHaveURL(/\/campo\/cliente$/);
    // o botão «voltar» do aparelho não leva ao app
    await page.goBack().catch(() => undefined);
    await page.waitForTimeout(300);
    await expect(page).toHaveURL(/\/campo\/cliente$/);
    await expect(page.getByTestId("campo-apresentacao")).toBeVisible();
    // segurando o tempo todo, sai e volta ao catálogo do vendedor (com as barras)
    await segurar(page, 1500);
    await expect(page).toHaveURL(/\/campo$/);
    await expect(page.getByTestId("campo-catalogo")).toBeVisible();
    await expect(page.locator(".cp-top")).toBeVisible();
  });

  test("VC-10: «voltar» repetido, recarregar e endereço direto do sistema não saem da apresentação", async () => {
    await page.goto("/cadastros/clientes");
    await expect(page).toHaveURL(/\/cadastros\/clientes/);
    // ida ao Modo vendedor dentro do app (como pelo menu): o histórico fica [sistema, /campo, apresentação]
    // com telas do sistema de sobra atrás, para o «voltar» ter por onde escapar (além do começo do histórico o navegador sai do app)
    for (const rota of ["/itens/produtos", "/cadastros/clientes", "/itens/produtos", "/cadastros/clientes", "/itens/produtos", "/cadastros/clientes", "/campo"]) {
      await page.evaluate((r) => window.history.pushState({}, "", r), rota);
      await expect(page).toHaveURL((u) => u.pathname === rota);
    }
    await abrirMaisDoCampo(page);
    await page.getByTestId("campo-ao-cliente").click();
    const presa = async () => {
      await expect(page).toHaveURL(/\/campo\/cliente$/);
      await expect(page.getByTestId("campo-apresentacao")).toBeVisible();
    };
    const voltarVarias = async () => {
      for (let i = 0; i < 3; i++) {
        await page.goBack().catch(() => undefined);
        await assentar(page); // dá tempo de uma escapada aparecer
        await presa();
      }
    };
    await presa();
    await voltarVarias();
    await page.reload();
    await presa();
    await voltarVarias();
    for (const endereco of ["/cadastros/clientes", "/", "/campo/rascunhos"]) {
      await page.goto(endereco);
      await presa();
    }
    // a saída segurada continua valendo e solta a trava
    await segurar(page, 1500);
    await expect(page).toHaveURL(/\/campo$/);
    await page.goto("/cadastros/clientes");
    await expect(page).toHaveURL(/\/cadastros\/clientes/);
  });

  test("VC-11: duas colunas só no tablet na horizontal; adicionar não troca de tela", async () => {
    await aplicarTema(page, "light");
    await page.goto("/campo");
    await expect(page.getByTestId("campo-catalogo")).toBeVisible();
    const duas = toque && largura >= 1024;
    const painel = page.getByTestId("campo-painel-pedido");
    if (!duas) {
      // retrato (820), celular e computador: o fluxo de sempre, sem painel
      await expect(painel).toHaveCount(0);
      await expect(page.getByTestId("campo-topo-pedido")).toHaveCount(1);
      return;
    }
    await expect(painel).toBeVisible();
    await expect(page.getByTestId("campo-pedido")).toBeVisible();
    // catálogo à esquerda, pedido à direita, lado a lado
    const cat = (await page.getByTestId("campo-catalogo").boundingBox())!;
    const ped = (await painel.boundingBox())!;
    expect(ped.x).toBeGreaterThanOrEqual(cat.x + cat.width - 2);
    expect(Math.abs(ped.y - cat.y)).toBeLessThan(120);
    await expect(page.getByTestId("campo-topo-pedido")).toHaveCount(0);
    await expect(painel.getByText("Nenhum item no pedido")).toBeVisible();

    await linha(page, sabao).getByRole("button", { name: `Adicionar ${sabao}` }).click();
    await expect(page).toHaveURL(/\/campo$/); // não trocou de tela
    await expect(page.getByTestId("campo-catalogo")).toBeVisible();
    await expect(painel.getByTestId("campo-linha").filter({ hasText: sabao })).toBeVisible();
    await expect(painel.getByTestId("campo-total")).toHaveText(/R\$\s*120,00/);
    await linha(page, sabao).getByRole("button", { name: `Mais ${sabao}` }).click();
    await expect(painel.getByTestId("campo-total")).toHaveText(/R\$\s*240,00/);
    await expect(painel.getByTestId("campo-linha").filter({ hasText: sabao })).toHaveCount(1);
    // o painel mexe no mesmo pedido: «+» dele aparece no catálogo
    await painel.getByRole("button", { name: `Mais ${sabao}` }).click();
    await expect(linha(page, sabao).locator(".cp-stp b")).toHaveText("3");
    await expect(painel.getByTestId("campo-passo-cta")).toHaveText(/Passo 1 de 4/);
    await verificaLayout(page, LAYOUT_DUAS);

    // o pedido continua depois de recarregar (o mesmo guardado no aparelho)
    await page.reload();
    await expect(painel.getByTestId("campo-linha").filter({ hasText: sabao })).toBeVisible();
    await expect(painel.getByTestId("campo-total")).toHaveText(/R\$\s*360,00/);
  });
});

// gestaoclick-63: loja com tabela própria; o preço é decidido produto a produto, mesmo quando o primeiro da lista não tem preço nela
test("Catálogo para o cliente na loja com tabela própria: preço por produto e nada de R$ 0,00", async ({ browser }, testInfo) => {
  const emails = emailsUnicos("apresloja", testInfo);
  const ctx = await contextoDoPerfil(browser, testInfo);
  const page = await ctx.newPage();
  await cadastrarEmpresa(page, `Apresentação Loja ${run} ${testInfo.project.name}`, emails("admin"), { nome: "Admin Apresentação" });
  const { cabecalho: h, post } = await apiLogada(page.request, emails("admin"));
  const lojaId = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
  const padrao = ((await (await page.request.get("/v1/tabelas-preco", { headers: h })).json()) as { id: string; nome: string; padrao: boolean }[]).find((t) => t.padrao)!;
  const daLoja = await post("/tabelas-preco", { nome: `Preço da loja ${run}`, lucro_pct: "0", forma_utilizacao: "regras", lojas: [lojaId] });
  await post(`/tabelas-preco/${daLoja.id}/regras`, { escopo: "geral", tipo_ajuste: "percentual", valor: "0", prioridade: -1000 });
  // o primeiro em ordem de nome só tem preço na tabela padrão
  const arroz = `Arroz ${run}`;
  const biscoito = `Biscoito ${run}`;
  const cafe = `Café ${run}`;
  const lojas = [{ loja_id: lojaId, atual: "5" }];
  await post("/produtos", { nome: arroz, precos: [{ tabela_id: padrao.id, valor: "20.00" }], lojas });
  await post("/produtos", { nome: biscoito, precos: [{ tabela_id: padrao.id, valor: "30.00" }, { tabela_id: daLoja.id, valor: "32.00" }], lojas });
  await post("/produtos", { nome: cafe, precos: [], lojas });

  await page.goto("/campo");
  await abrirMaisDoCampo(page);
  await page.getByTestId("campo-ao-cliente").click();
  await expect(page.getByTestId("campo-apresentacao")).toBeVisible();
  const opcao = (nome: string) => page.getByRole("radio", { name: nome, exact: true });
  await expect(opcao(`Preço da loja ${run}`)).toHaveAttribute("aria-checked", "true");
  await expect(cartao(page, arroz)).toContainText("R$ 20,00");
  await expect(cartao(page, biscoito)).toContainText("R$ 32,00");
  await expect(cartao(page, cafe).getByTestId("cliente-disponibilidade")).toBeVisible();
  await expect(cartao(page, cafe)).not.toContainText("R$");
  await opcao(padrao.nome).click();
  await expect(cartao(page, biscoito)).toContainText("R$ 30,00");
  await opcao(`Preço da loja ${run}`).click();
  await expect(cartao(page, biscoito)).toContainText("R$ 32,00");
  await ctx.close();
});
