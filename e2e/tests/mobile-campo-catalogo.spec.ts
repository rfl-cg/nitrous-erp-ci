import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout, verificaNaTela, emTodasAsLarguras } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { esperarQuantidadesGuardadas, linhaCat as linha, noCelular, rodapeDoPedido, totalDoPedido } from "./helpers/pedido-passos";
import { entrar, emailsUnicos, cadastrarEmpresa, apiLogada, SENHA } from "./helpers/empresa";
import { abrirPedidoDoCampo, esperarPedidoVazio } from "./helpers/navegacao";

// VC-03: catálogo (grupos em sanfona, foto, «Com estoque», busca, «+» com Desfazer), folha do produto (variação, tabela, aviso de
// estoque), Conta da venda com perfis de percentuais (só com relatorios.custos.ver) e a configuração do estoque do vendedor.
// Roda no desktop (coluna central) e nos perfis de toque.

const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-prod, .cp-chip, .cp-gh" };
// PNG de 1×1 pixel: basta para a miniatura ser gerada pelo servidor
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

const grupo = (page: Page, nome: string) => page.getByTestId("campo-grupo").filter({ has: page.locator(".cp-gn, .cel-pg-grupo-nome", { hasText: new RegExp(`^${nome}$`) }) });
// no celular (CEL-05) os grupos são uma coluna ao lado da lista: um grupo por vez, escolhido com um toque
const folha = (page: Page, nome: string) => page.getByRole("dialog", { name: nome });
const brlNum = (t: string) => Number(t.replace(/[^\d,]/g, "").replace(",", "."));

test.describe.serial("Modo vendedor: catálogo e folha do produto (VC-03)", () => {
  let ctx: BrowserContext;
  let page: Page;
  let toque = false;
  let sufixo = "";
  let emails: ReturnType<typeof emailsUnicos>; // criado no beforeAll: o describe roda uma vez por arquivo e os perfis o compartilham
  const admin = () => emails("admin");
  const gerente = () => emails("ger");
  const vendedor = () => emails("vend");
  const sabao = `Sabão Brisa ${run}`;
  const amaciante = `Amaciante Brisa ${run}`;
  const esgotado = `Detergente Esgotado ${run}`;
  const solto = `Esponja Solta ${run}`;
  let h: Record<string, string>;
  let lojaId = "";
  let grupoLume = "";

  test.beforeAll(async ({ browser }, testInfo) => {
    toque = perfil(testInfo).toque;
    sufixo = testInfo.project.name;
    emails = emailsUnicos("catalogo", testInfo);
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `Catálogo ${run} ${sufixo}`, admin(), { nome: "Admin Catálogo" });

    const { cabecalho, post } = await apiLogada(page.request, admin());
    h = cabecalho;
    lojaId = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
    const gBrisa = await post("/grupos-produtos", { nome: "Brisa" });
    const gLume = await post("/grupos-produtos", { nome: "Lume" });
    grupoLume = gLume.id;
    const estoque = (atual: string) => [{ loja_id: lojaId, atual }];
    const base = { custo: "10,00", despesas_acessorias: "2,00" }; // custo final 12,00
    const pSabao = await post("/produtos", { ...base, nome: sabao, grupo_id: gBrisa.id, lojas: estoque("8") });
    await post("/produtos", {
      ...base,
      nome: amaciante,
      grupo_id: gBrisa.id,
      possui_variacoes: true,
      variacoes: [
        { variacao: "Lavanda", estoque: estoque("5") },
        { variacao: "Maçã verde", estoque: estoque("5") },
      ],
      lojas: estoque("0"),
    });
    await post("/produtos", { ...base, nome: esgotado, grupo_id: gLume.id, lojas: estoque("0") });
    await post("/produtos", { ...base, nome: solto, lojas: estoque("4") });
    // foto do sabão: a miniatura vem de /v1/campo/foto/{id}
    const f = await page.request.post(`/v1/produtos/${pSabao.id}/fotos`, { headers: h, multipart: { arquivo: { name: "sabao.png", mimeType: "image/png", buffer: PNG } } });
    expect(f.ok(), await f.text()).toBeTruthy();
    // alíquotas da loja: ICMS 10% sobre o preço e PIS/COFINS 5% sobre o agregado
    const al = await page.request.put(`/v1/lojas/${lojaId}/aliquotas`, { headers: h, data: { itens: [{ nome: "ICMS", percentual: "10", base: "preco" }, { nome: "PIS/COFINS", percentual: "5", base: "agregado" }] } });
    expect(al.ok(), await al.text()).toBeTruthy();
    // gerente (vê custos) e vendedor (não vê)
    const verbos = ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver"];
    const gG = await post("/grupos-acesso", { nome: "Gerente campo", permissoes: [...verbos, "relatorios.custos.ver"] });
    const gV = await post("/grupos-acesso", { nome: "Vendedor campo", permissoes: verbos });
    await post("/funcionarios", { nome: "Gil Gerente", email: gerente(), lojas: [lojaId], acesso: { permitir: true, grupo_id: gG.id, senha: SENHA } });
    await post("/funcionarios", { nome: "Vera Vendedora", email: vendedor(), lojas: [lojaId], acesso: { permitir: true, grupo_id: gV.id, senha: SENHA } });
  });
  test.afterAll(async () => {
    await ctx.close();
  });

  test("grupos em sanfona, selo «N no pedido», «+» com Desfazer e «Com estoque»", async () => {
    await page.goto("/campo");
    await expect(page.getByTestId("campo-catalogo")).toBeVisible();
    await expect(grupo(page, "Brisa")).toBeVisible();
    await expect(grupo(page, "Lume")).toBeVisible();
    // o primeiro grupo vem aberto; o outro fecha e abre pelo cabeçalho (no celular, pela coluna de grupos)
    const celular = noCelular(page);
    const foto = celular ? ".cel-pg-foto-bt img" : ".cp-foto img";
    await expect(linha(page, sabao)).toBeVisible();
    await expect(linha(page, esgotado)).toHaveCount(0);
    if (celular) await grupo(page, "Lume").click();
    else await grupo(page, "Lume").locator(".cp-gh").click();
    await expect(linha(page, esgotado)).toBeVisible();
    await expect(linha(page, esgotado)).toContainText("Sem estoque");
    // a miniatura da foto aparece só no produto que tem foto
    await expect(linha(page, esgotado).locator(foto)).toHaveCount(0);
    if (celular) await grupo(page, "Brisa").click();
    await expect(linha(page, sabao).locator(foto)).toBeVisible();

    // «+»: entra no pedido, o toast oferece «Desfazer»
    await linha(page, sabao).getByRole("button", { name: `Adicionar ${sabao}` }).click();
    if (celular) {
      await expect(rodapeDoPedido(page)).toContainText("1 item");
      await expect(linha(page, sabao).getByTestId("campo-qtd")).toHaveText("1");
    } else await expect(page.getByTestId("campo-barra-itens")).toHaveText("1 item · 1 un");
    await expect(grupo(page, "Brisa").getByTestId("campo-grupo-pedido")).toHaveText("1 no pedido");
    await page.getByRole("button", { name: "Desfazer" }).click();
    await esperarPedidoVazio(page);
    await expect(grupo(page, "Brisa").getByTestId("campo-grupo-pedido")).toHaveCount(0);
    await linha(page, sabao).getByRole("button", { name: `Adicionar ${sabao}` }).click();
    await linha(page, sabao).getByRole("button", { name: `Mais ${sabao}` }).click();
    await expect(grupo(page, "Brisa").getByTestId("campo-grupo-pedido")).toHaveText("2 no pedido");

    // «Com estoque» tira o que está sem saldo (e o grupo que ficou vazio)
    await page.getByTestId("campo-com-estoque").click();
    await expect(page.getByTestId("campo-com-estoque")).toHaveAttribute("aria-pressed", "true");
    await expect(grupo(page, "Lume")).toHaveCount(0);
    await expect(linha(page, sabao)).toBeVisible();
    await page.getByTestId("campo-com-estoque").click();
    await expect(grupo(page, "Lume")).toBeVisible();
    if (toque) await verificaLayout(page, LAYOUT);
  });

  test("busca instantânea: sem acento, todas as palavras, com o trecho destacado", async () => {
    await page.goto("/campo");
    const busca = page.getByRole("searchbox", { name: "Buscar produto" });
    await busca.fill(`sabao brisa`);
    await expect(linha(page, sabao)).toBeVisible();
    await expect(linha(page, amaciante)).toHaveCount(0);
    await expect(page.getByTestId("campo-resumo")).toContainText("resultado");
    // «Sabão» foi achado por «sabao»: o trecho vem em destaque, com o acento original
    await expect(linha(page, sabao).locator("mark.cp-hl").first()).toHaveText("Sabão");
    await busca.fill("amaciante");
    await expect(linha(page, amaciante)).toBeVisible();
    await expect(linha(page, sabao)).toHaveCount(0);
    await page.getByRole("button", { name: "Limpar busca" }).click();
    await expect(grupo(page, "Brisa")).toBeVisible();
  });

  test("folha do produto: variação obrigatória, tabela de preço, quantidade e soma na mesma linha", async () => {
    await page.goto("/campo");
    const busca = page.getByRole("searchbox", { name: "Buscar produto" });
    await busca.fill(amaciante);
    await linha(page, amaciante).getByRole("button", { name: `Abrir ${amaciante}` }).click();
    const f = folha(page, amaciante);
    await expect(f).toBeVisible();
    const cta = f.getByTestId("campo-folha-adicionar");
    await expect(cta).toBeDisabled();
    await expect(cta).toHaveText("Selecione a variação");
    await f.getByTestId("campo-variacao").filter({ hasText: "Lavanda" }).click();
    await expect(cta).toBeEnabled();
    // a segunda tabela troca o preço da conta
    const tabelas = f.getByTestId("campo-tabela");
    const n = await tabelas.count();
    expect(n).toBeGreaterThan(0);
    const preco0 = brlNum(await tabelas.first().locator(".v").innerText());
    if (n > 1) {
      await tabelas.nth(1).click();
      await expect(tabelas.nth(1)).toHaveAttribute("aria-checked", "true");
    }
    // 1 + 2 = 3 unidades
    await f.getByRole("button", { name: `Mais ${amaciante}` }).click();
    await f.getByRole("button", { name: `Mais ${amaciante}` }).click();
    // no celular a folha não tem atalho de quantidade (CEL-05): cinco toques no «+»
    if (noCelular(page)) for (let i = 0; i < 5; i++) await f.getByRole("button", { name: `Mais ${amaciante}` }).click();
    else await f.getByRole("button", { name: "Mais 5" }).click();
    await f.getByRole("button", { name: `Menos ${amaciante}` }).click();
    await expect(cta).toContainText("7"); // 1 + 2 + 5 − 1
    await cta.click();
    await expect(f).toHaveCount(0);
    if (noCelular(page)) {
      await expect(rodapeDoPedido(page)).toContainText("2 itens");
      await esperarQuantidadesGuardadas(page, [2, 7]);
    } else await expect(page.getByTestId("campo-barra-itens")).toContainText("2 itens · 9 un"); // o sabão do teste anterior continua no pedido
    // a outra variação do mesmo produto vira outra linha; a mesma soma na linha
    await linha(page, amaciante).getByRole("button", { name: `Abrir ${amaciante}` }).click();
    await expect(f.getByTestId("campo-folha-nopedido")).toContainText("Já no pedido");
    await f.getByTestId("campo-variacao").filter({ hasText: "Maçã verde" }).click();
    await f.getByTestId("campo-folha-adicionar").click();
    await expect(noCelular(page) ? rodapeDoPedido(page) : page.getByTestId("campo-barra-itens")).toContainText("3 itens");
    await abrirPedidoDoCampo(page);
    await expect(page.getByTestId("campo-linha")).toHaveCount(3);
    expect(preco0).toBeGreaterThan(0);
    await page.goto("/campo");
  });

  test("folha do produto: a foto amplia e fecha sem perder a folha (campo-54)", async () => {
    await page.goto("/campo");
    await page.getByRole("searchbox", { name: "Buscar produto" }).fill(sabao);
    await linha(page, sabao).getByRole("button", { name: `Abrir ${sabao}` }).click();
    const folha = page.getByRole("dialog", { name: sabao, exact: true });
    await folha.getByRole("button", { name: `Ampliar a foto de ${sabao}` }).click();
    const foto = page.getByRole("dialog", { name: `Foto de ${sabao}` });
    await expect(foto.getByRole("img", { name: sabao })).toBeVisible();
    if (toque) await verificaLayout(page, LAYOUT);
    await foto.getByRole("button", { name: "Fechar", exact: true }).click();
    await expect(foto).toHaveCount(0);
    await expect(folha).toBeVisible();
  });

  test("produto sem estoque: a folha avisa e deixa vender", async () => {
    await page.goto("/campo");
    await page.getByRole("searchbox", { name: "Buscar produto" }).fill(esgotado);
    await linha(page, esgotado).getByRole("button", { name: `Abrir ${esgotado}` }).click();
    const f = folha(page, esgotado);
    await expect(f.getByTestId("campo-folha-sem-estoque")).toContainText("Sem estoque nesta loja");
    await expect(f.getByTestId("campo-folha-estoque")).toHaveText("Sem estoque");
    await f.getByTestId("campo-folha-adicionar").click();
    await expect(page.getByText(/sem estoque suficiente na loja/)).toBeVisible();
    await expect(page.locator("main").getByTestId("campo-linha")).toHaveCount(0); // ainda no catálogo (no tablet em duas colunas o pedido fica no painel ao lado, fora do main)
    await abrirPedidoDoCampo(page);
    await expect(page.getByTestId("campo-linha").filter({ hasText: esgotado })).toBeVisible();
  });

  test("Conta da venda: mínimo sem prejuízo, margem, «toque para usar» e perfis de percentuais (gerente)", async ({ browser }, testInfo) => {
    const c2 = await contextoDoPerfil(browser, testInfo);
    const p2 = await c2.newPage();
    try {
      await entrar(p2, gerente(), { aguardarSaida: true });
      await p2.goto("/campo");
      await expect(p2.getByTestId("campo-calculadora")).toBeVisible();
      await p2.getByRole("searchbox", { name: "Buscar produto" }).fill(solto);
      await linha(p2, solto).getByRole("button", { name: `Abrir ${solto}` }).click();
      const f = folha(p2, solto);
      await expect(f.getByTestId("campo-conta-abrir")).toBeVisible();
      await expect(f.getByTestId("campo-conta-status")).toBeVisible();
      await f.getByTestId("campo-conta-abrir").click();
      const conta = folha(p2, "Conta da venda");
      await expect(conta).toBeVisible();
      // custo 12,00; mínimo = 12 × 0,95 ÷ (1 − 0,10 − 0,05) = 13,41… → R$ 13,42
      if (toque) await verificaLayout(p2, { navegacao: ".cp-conta :is(.cp-usa, .cp-linha-btn)" });
      await expect(conta.getByTestId("campo-conta-custo-valor")).toContainText("12,00");
      await expect(conta.getByTestId("campo-conta-minimo")).toContainText("13,42");
      // com 10% de margem: 12 × 0,95 ÷ (1 − 0,10 − 0,05 − 0,10) = 15,20
      await expect(conta.getByTestId("campo-conta-com-margem")).toContainText("15,20");
      await conta.getByTestId("campo-conta-usar-margem").click();
      await expect(conta.getByTestId("campo-conta-vender")).toHaveValue("15,20");
      await expect(conta.getByTestId("campo-conta-sobra")).toContainText("1,52"); // 10% de 15,20
      // um preço abaixo do mínimo avisa o prejuízo
      await conta.getByTestId("campo-conta-vender").fill("12,00");
      await expect(conta.getByTestId("campo-conta-aviso")).toContainText("prejuízo");
      await conta.getByTestId("campo-conta-usar-minimo").click();
      await expect(conta.getByTestId("campo-conta-vender")).toHaveValue("13,42");

      // perfis: novo perfil com ICMS 12% e comissão 3%, salvo e aplicado
      await conta.getByTestId("campo-conta-percentuais").click();
      const perc = folha(p2, "Valores descontados do preço");
      await expect(perc.getByTestId("campo-perc-total")).toContainText("15,00%");
      const tamanho = p2.viewportSize()!;
      await emTodasAsLarguras(p2, async () => {
        await verificaNaTela(perc.getByTestId("campo-perc-aplicar"), "Aplicar percentuais");
      }, { larguras: toque ? [tamanho.width] : [1366, 1920], altura: tamanho.height });
      await p2.setViewportSize(tamanho);
      await perc.getByTestId("campo-perfil-novo").click();
      for (const [nome, pct] of [["ICMS", "12"], ["Comissão", "3"]]) {
        await perc.getByTestId("campo-perc-adicionar").click();
        const ultima = perc.getByTestId("campo-perc-linha").last();
        await ultima.getByLabel("Nome do percentual").fill(nome);
        await ultima.getByLabel("Percentual", { exact: true }).fill(pct);
      }
      await expect(perc.getByTestId("campo-perc-total")).toContainText("15,00%");
      await perc.getByTestId("campo-perfil-salvar").click();
      await perc.getByTestId("campo-perfil-nome").fill("Varejo SP");
      await perc.getByTestId("campo-perfil-confirmar").click();
      await expect(perc.getByTestId("campo-perfil").filter({ hasText: "Varejo SP" })).toHaveAttribute("aria-pressed", "true");
      await perc.getByTestId("campo-perc-aplicar").click();
      await expect(conta.getByTestId("campo-conta-percentuais")).toContainText("Varejo SP");
      // ICMS 12% + comissão 3%, nenhum sobre o agregado: mínimo = 12 ÷ 0,85 = 14,12
      await expect(conta.getByTestId("campo-conta-minimo")).toContainText("14,12");

      // «Usar no pedido» leva o preço da conta para a linha
      await conta.getByTestId("campo-conta-vender").fill("14,12");
      await conta.getByTestId("campo-conta-usar-preco").click();
      await expect(f.getByTestId("campo-preco-negociado")).toContainText("14,12");
      await f.getByTestId("campo-folha-adicionar").click();
      await expect(totalDoPedido(p2)).toContainText("14,12");

      // o perfil continua na conta da pessoa (outro aparelho/sessão) e pode ser apagado
      await p2.reload();
      await p2.getByRole("searchbox", { name: "Buscar produto" }).fill(solto);
      await linha(p2, solto).getByRole("button", { name: `Abrir ${solto}` }).click();
      await f.getByTestId("campo-conta-abrir").click();
      await conta.getByTestId("campo-conta-percentuais").click();
      await perc.getByTestId("campo-perfil").filter({ hasText: "Varejo SP" }).click();
      await perc.getByTestId("campo-perfil-apagar").click();
      await p2.getByRole("button", { name: "Excluir", exact: true }).click();
      await expect(perc.getByTestId("campo-perfil")).toHaveCount(0);
      if (toque) await verificaLayout(p2, { navegacao: ".cp-perc .cp-x, .cp-linha-acao" });
      // calculadora avulsa do topo
      await p2.keyboard.press("Escape");
      await p2.goto("/campo");
      // no celular, com itens o topo dá o lugar ao «Voltar»: a calculadora fica na folha «Itens do pedido»
      if (noCelular(p2)) {
        await expect(rodapeDoPedido(p2)).toContainText("1 item");
        await p2.getByTestId("campo-topo-pedido").click();
      }
      await p2.getByTestId("campo-calculadora").click();
      const calc = folha(p2, "Calculadora da venda");
      await calc.getByTestId("campo-conta-custo").fill("96");
      await expect(calc.getByTestId("campo-conta-minimo")).toContainText("107,30"); // 96 × 0,95 ÷ 0,85
    } finally {
      await c2.close();
    }
  });

  test("vendedor sem permissão de custo: nada de custo, margem ou Conta da venda, nem na tela nem na resposta", async ({ browser }, testInfo) => {
    const c3 = await contextoDoPerfil(browser, testInfo);
    const p3 = await c3.newPage();
    const corpos: string[] = [];
    p3.on("response", async (r) => {
      if (r.url().includes("/campo/catalogo")) corpos.push(await r.text().catch(() => ""));
    });
    try {
      await entrar(p3, vendedor(), { aguardarSaida: true });
      await p3.goto("/campo");
      await p3.getByRole("searchbox", { name: "Buscar produto" }).fill(solto);
      await expect(linha(p3, solto)).toBeVisible();
      await expect(p3.getByTestId("campo-calculadora")).toHaveCount(0);
      await linha(p3, solto).getByRole("button", { name: `Abrir ${solto}` }).click();
      const f = folha(p3, solto);
      await expect(f.getByTestId("campo-folha-adicionar")).toBeVisible();
      await expect(p3.getByTestId("campo-conta-abrir")).toHaveCount(0);
      const html = (await p3.evaluate(() => document.body.innerHTML)).toLowerCase();
      for (const palavra of ["conta da venda", "mínimo sem prejuízo", "custo no erp", "margem", "campo-conta"]) expect(html, palavra).not.toContain(palavra);
      expect(corpos.length).toBeGreaterThan(0);
      for (const c of corpos) expect(c).not.toContain('"custo"');
      // a API também recusa
      const t = await (await p3.request.post("/v1/auth/login", { data: { email: vendedor(), senha: SENHA } })).json();
      const sim = await p3.request.post("/v1/vendas/simulacao-item", { headers: { Authorization: `Bearer ${t.access_token}` }, data: { custo: "10", preco: "20" } });
      expect(sim.status()).toBe(403);
      // vendedor: o produto sem estoque fora de grupo liberado não aparece
      await f.getByRole("button", { name: "Fechar", exact: true }).click();
      await p3.getByRole("searchbox", { name: "Buscar produto" }).fill(esgotado);
      await expect(p3.getByText("Nenhum produto encontrado")).toBeVisible();
    } finally {
      await c3.close();
    }
  });

  test("configuração do estoque no catálogo: liberar o grupo mostra o produto sem estoque ao vendedor", async ({ browser }, testInfo) => {
    await page.goto("/configuracoes/vendas-campo");
    await expect(page.getByTestId("config-campo")).toBeVisible();
    await expect(page.getByTestId("config-campo-grupo").filter({ hasText: "Lume" })).toBeVisible();
    await expect(page.getByTestId("config-campo-conta")).toContainText("o vendedor vê");
    const salvar = page.getByTestId("config-campo-salvar");
    await expect(salvar).toBeDisabled();
    await page.getByRole("switch", { name: "Exibir Lume mesmo sem estoque" }).click();
    await expect(salvar).toBeEnabled();
    await salvar.click();
    await expect(page.getByText("Configuração salva.")).toBeVisible();
    await expect(salvar).toBeDisabled();
    if (toque) await verificaLayout(page, { navegacao: ".page-head, .cfg-campo-tr, .cfg-campo-busca" });

    // o vendedor passa a ver o Detergente Esgotado (grupo Lume liberado)
    const c4 = await contextoDoPerfil(browser, testInfo);
    const p4 = await c4.newPage();
    try {
      await entrar(p4, vendedor(), { aguardarSaida: true });
      await p4.goto("/campo");
      await p4.getByRole("searchbox", { name: "Buscar produto" }).fill(esgotado);
      await expect(linha(p4, esgotado)).toBeVisible();
    } finally {
      await c4.close();
    }
    // «Ver o catálogo como vendedor» abre o campo já na visão do vendedor
    await page.getByTestId("config-campo-como").click();
    await expect(page).toHaveURL(/\/campo\?como=vendedor/);
    await expect(page.getByTestId("campo-como-vendedor")).toHaveAttribute("aria-pressed", "true");
    // desliga o interruptor geral: o vendedor vê tudo; o dono vê a faixa «Visão do dono» na visão completa
    await page.goto("/configuracoes/vendas-campo");
    await page.getByRole("switch", { name: "O vendedor só vê produto com estoque" }).click();
    await salvar.click();
    await expect(page.getByText("Configuração salva.")).toBeVisible();
    await page.goto("/campo");
    await expect(page.getByText("Visão do proprietário")).toBeVisible();
    expect(grupoLume).not.toBe("");
  });
});
