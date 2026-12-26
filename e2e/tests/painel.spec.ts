import { expect, test, type BrowserContext, type Locator, type Page } from "@playwright/test";
import { clienteApi, cadastrarEmpresa, entrar, SENHA } from "./helpers/empresa";
import { assentar } from "./helpers/esperas";
import { contarRequisicoes, segurarRequisicao, semNovaRequisicao } from "./helpers/requisicoes";
import { moduloSentry, simularSentry } from "./helpers/sentry";
import { hoje, somarDias } from "./datas";
import { contextoDoPerfil } from "./helpers/perfil";
import { LARGURAS_COMPLETAS, emTodasAsLarguras } from "./helpers/layout";
import { vigiarErrosDaPagina } from "./helpers/erros-pagina";
import { TEMPO } from "./helpers/tempos";

// D-03 a D-07: Painel (rota /painel). Roda no desktop e em todos os perfis de toque:
// leitura e filtros, edição (arrastar no mouse; setas no toque), catálogo, opções, salvar e recarregar, e widget oculto por permissão.

const run = Date.now().toString(36);

const camada = (page: Page, nome: string): Locator => page.locator(`aside[aria-label="${nome}"], [role="dialog"][aria-label="${nome}"]`);
const ordem = (page: Page) => page.locator(".pn-w[data-uid]").evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.tipo));
const widget = (page: Page, tipo: string) => page.locator(`.pn-w[data-tipo="${tipo}"]`);

/** Período «30 dias»: segmentos no computador e no tablet, seletor no celular. */
async function escolher30Dias(page: Page) {
  const seletor = page.getByRole("combobox", { name: "Período" });
  const botao30 = page.getByRole("button", { name: "30 dias", exact: true });
  await expect(seletor.or(botao30)).toBeVisible(); // isVisible() não espera a tela montar
  if (await seletor.isVisible()) await seletor.selectOption("30d");
  else await botao30.click();
}

test.describe.serial("Painel", () => {
  test.setTimeout(TEMPO.fluxo);
  let ctx: BrowserContext;
  let page: Page;
  let toque = false;
  let nomeProjeto = "";
  let erros: string[];
  const sufixo = () => `${nomeProjeto}.${run}`;

  test.beforeAll(async ({ browser }, info) => {
    nomeProjeto = info.project.name;
    ctx = await contextoDoPerfil(browser, info);
    page = await ctx.newPage();
    ({ erros } = vigiarErrosDaPagina(page));
    const admin = `painel.${sufixo()}@nitrous.test`;
    await cadastrarEmpresa(page, `Painel ${sufixo()}`, admin, { nome: "Admin Painel" });
    toque = await page.evaluate(() => matchMedia("(pointer: coarse)").matches);
    const r = await page.request.post("/v1/auth/login", { data: { email: admin, senha: SENHA } });
    const h = { Authorization: `Bearer ${(await r.json()).access_token}` };
    // duas vendas: uma hoje e outra 40 dias atrás (a comparação de «30 dias» olha os 30 dias anteriores)
    const api = clienteApi(page.request, h);
    const lojaId = (await (await api.resposta("GET", "/lojas")).json())[0].id;
    await api.resposta("POST", "/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", email: `cliente.${sufixo()}@nitrous.test` });
    const cliente = ((await (await api.resposta("GET", "/clientes?q=Serra")).json()).items[0]).id;
    const arroz = (await (await api.resposta("POST", "/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: lojaId, atual: "100" }] })).json()).id;
    const sits = await (await api.resposta("GET", "/situacoes-pedido")).json();
    const concretizada = sits.find((x: { nome: string; etapa: string }) => x.nome === "Concretizada" && x.etapa !== "orcamento").id;
    for (const dias of [0, 40]) {
      const rv = await api.resposta("POST", "/vendas", { cliente_id: cliente, data: somarDias(hoje(), -dias), situacao_id: concretizada, itens: [{ item_id: arroz, quantidade: "3" }] });
      expect(rv.ok(), await rv.text()).toBeTruthy();
    }
    // usuário com poucas permissões, para o teste do widget oculto
    const loja = lojaId;
    const grupo = await (await page.request.post("/v1/grupos-acesso", { headers: h, data: { nome: "Painel restrito", permissoes: ["relatorios.vendas.ver", "vendas.vendas.ver", "cadastros.clientes.ver"] } })).json();
    const f = await page.request.post("/v1/funcionarios", { headers: h, data: { nome: "Vera Restrita", email: `painel.restrito.${sufixo()}@nitrous.test`, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
    expect(f.ok(), await f.text()).toBeTruthy();
  });
  test.afterAll(async () => ctx?.close());

  test("abre o painel, mostra os widgets e leva ao relatório de origem", async () => {
    await page.goto("/painel");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
    await expect(widget(page, "kpi_faturamento")).toBeVisible();
    await expect(widget(page, "vendas_tempo")).toBeVisible();
    await expect(widget(page, "kpi_faturamento").locator(".pn-kpi-v")).toBeVisible();
    // o Início não mudou: continua em «/»
    await escolher30Dias(page);
    await expect(widget(page, "kpi_faturamento").locator(".pn-kpi-v")).toBeVisible();
    await page.getByLabel("Comparar com").selectOption("nenhum");
    await expect(widget(page, "kpi_faturamento").getByText("vs. período anterior")).toHaveCount(0);
    await page.getByLabel("Comparar com").selectOption("anterior");
    await expect(widget(page, "kpi_faturamento").getByText("vs. período anterior")).toBeVisible();
    // drill-down
    await widget(page, "kpi_faturamento").getByRole("button", { name: /Abrir Faturamento/ }).click();
    await expect(page).toHaveURL(/\/relatorios\/vendas\/vendas/);
    await page.goBack();
    await expect(widget(page, "kpi_faturamento")).toBeVisible();
  });

  test("a dica de valores aparece ao tocar ou passar o mouse no gráfico", async () => {
    await page.goto("/painel");
    // o servidor guarda cada consulta por 30 s: o «Este mês» do primeiro acesso (sem vendas) ainda pode estar em cache; «30 dias» é outra consulta
    await escolher30Dias(page);
    await expect(widget(page, "vendas_tempo").locator("rect.pn-hit").first()).toBeAttached();
    const alvo = widget(page, "vendas_tempo").locator("rect.pn-hit").nth(3);
    await alvo.scrollIntoViewIfNeeded();
    await assentar(page); // a rolagem esconde a dica: espera assentar antes de tocar
    if (toque) await alvo.tap();
    else await alvo.hover();
    await expect(page.locator(".pn-dica.on")).toContainText("Faturamento");
  });

  test("edita: tamanho, ordem (arrastar no mouse; setas no toque) e Cancelar descarta", async () => {
    await page.goto("/painel");
    await expect(widget(page, "kpi_faturamento")).toBeVisible();
    const inicial = await ordem(page);
    await page.getByRole("button", { name: "Personalizar" }).click();
    await expect(page.getByRole("region", { name: "Edição do painel" })).toBeVisible();
    // tamanho
    await widget(page, "kpi_vendas").getByRole("button", { name: "Tamanho Médio" }).click();
    await expect(widget(page, "kpi_vendas")).toHaveAttribute("data-tam", "M");
    await widget(page, "kpi_vendas").getByRole("button", { name: "Tamanho Pequeno" }).click();
    // ordem
    if (toque) {
      await widget(page, "kpi_vendas").getByRole("button", { name: /Mover Vendas realizadas para cima/ }).click();
    } else {
      const grip = widget(page, "kpi_vendas").locator('[data-acao="mover"]');
      const destino = await widget(page, "kpi_faturamento").boundingBox();
      const origem = (await grip.boundingBox())!;
      await page.mouse.move(origem.x + origem.width / 2, origem.y + origem.height / 2);
      await page.mouse.down();
      await page.mouse.move(destino!.x + 30, destino!.y + destino!.height / 2, { steps: 12 });
      await page.mouse.up();
    }
    await expect.poll(() => ordem(page).then((o) => o.slice(0, 2))).toEqual(["kpi_vendas", "kpi_faturamento"]);
    // teclado: ⋮⋮ focado + seta; leitor de tela é avisado pela região aria-live
    const gripFat = widget(page, "kpi_faturamento").locator('[data-acao="mover"]');
    await gripFat.focus();
    await page.keyboard.press("ArrowLeft");
    await expect.poll(() => ordem(page).then((o) => o.slice(0, 2))).toEqual(["kpi_faturamento", "kpi_vendas"]);
    await expect(page.locator('[aria-live="polite"]').filter({ hasText: /movido para a posição 1/ })).toHaveCount(1);
    // remover e Cancelar
    await widget(page, "kpi_ticket").getByRole("button", { name: "Remover Ticket médio" }).click();
    await expect(widget(page, "kpi_ticket")).toHaveCount(0);
    await page.getByRole("button", { name: "Cancelar" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Descartar" }).click();
    await expect(page.getByRole("button", { name: "Personalizar" })).toBeVisible();
    expect(await ordem(page)).toEqual(inicial);
  });

  test("catálogo adiciona um widget e as opções mudam o gráfico na hora", async () => {
    await page.getByRole("button", { name: "Personalizar" }).click();
    await page.getByRole("button", { name: "Adicionar widget" }).click();
    const cat = camada(page, "Adicionar widget");
    await expect(cat).toBeVisible();
    await cat.getByRole("searchbox", { name: "Buscar widget" }).fill("notas fiscais");
    await cat.getByRole("button", { name: "Adicionar Notas fiscais por situação" }).click();
    await cat.getByRole("button", { name: "Fechar" }).last().click();
    await expect(camada(page, "Adicionar widget")).not.toBeInViewport(); // no computador a gaveta sai da tela (não é removida)
    await expect.poll(() => ordem(page).then((o) => o[o.length - 1])).toBe("notas_situacao");
    await expect(widget(page, "notas_situacao")).toBeVisible();
    // opções: tipo de gráfico = tabela
    await page.getByRole("button", { name: "Opções de Vendas ao longo do tempo" }).click();
    const op = camada(page, "Opções: Vendas ao longo do tempo");
    await expect(op).toBeVisible();
    await op.getByRole("button", { name: "Tabela", exact: true }).click();
    await op.getByRole("button", { name: "Pronto" }).click();
    await expect(widget(page, "vendas_tempo").getByRole("region", { name: "Tabela de valores" })).toBeVisible();
  });

  test("salva o layout, recarrega e volta igual; o layout vira o padrão", async () => {
    const antes = await ordem(page);
    await page.getByRole("button", { name: "Salvar", exact: true }).click();
    const s = camada(page, "Salvar layout");
    await s.getByLabel("Nome do layout").fill(`Meu painel E2E ${nomeProjeto}`);
    await s.getByLabel("Abrir sempre este layout ao entrar").check();
    await s.getByTestId("pn-salvar-confirmar").click();
    await expect(page.getByRole("button", { name: "Personalizar" })).toBeVisible();
    await page.reload();
    await expect(widget(page, "kpi_faturamento")).toBeVisible();
    await expect(page.getByLabel("Layout do painel").locator("option:checked")).toContainText(`Meu painel E2E ${nomeProjeto}`);
    expect(await ordem(page)).toEqual(antes);
    await expect(widget(page, "vendas_tempo").getByRole("region", { name: "Tabela de valores" })).toBeVisible();
    // Meus layouts mostra o salvo como padrão; os modelos prontos continuam lá
    await page.getByRole("button", { name: "Meus layouts" }).click();
    const l = camada(page, "Meus layouts");
    await expect(l.getByText("Padrão", { exact: true })).toBeVisible();
    await expect(l.getByText("Dono (visão geral)")).toBeVisible();
    await l.getByRole("button", { name: "Fechar" }).last().click();
  });

  test("quem não tem a permissão não vê o widget e o catálogo mostra o que falta", async ({ browser }, info) => {
    const c2 = await contextoDoPerfil(browser, info);
    const p = await c2.newPage();
    await entrar(p, `painel.restrito.${sufixo()}@nitrous.test`, { titulo: "Vera" });
    await p.goto("/painel");
    await expect(p.locator(".pn-w[data-uid]").first()).toBeVisible();
    await expect(p.locator('.pn-w[data-tipo="fluxo_projetado"], .pn-w[data-tipo="kpi_receber"], .pn-w[data-tipo="kpi_lucro"]')).toHaveCount(0);
    await expect(p.locator('.pn-w[data-tipo="kpi_faturamento"], .pn-w[data-tipo="vendas_tempo"]').first()).toBeVisible();
    await expect(p.getByText(/widgets? do modelo ocultos? por falta de permissão/)).toBeVisible();
    await p.getByRole("button", { name: "Personalizar" }).click();
    await p.getByRole("button", { name: "Adicionar widget" }).click();
    const cat = camada(p, "Adicionar widget");
    await cat.getByRole("searchbox", { name: "Buscar widget" }).fill("fluxo de caixa");
    await expect(cat.getByText(/Requer:/)).toBeVisible();
    await expect(cat.getByRole("button", { name: "Adicionar Fluxo de caixa projetado" })).toBeDisabled();
    await c2.close();
  });

  test("N-02 mostra a composição do capital de giro", async () => {
    await page.goto("/painel");
    const giro = widget(page, "kpi_capital_giro");
    await expect(giro.locator(".pn-kpi-componentes dt button")).toHaveText(["Caixa", "+ Contas a receber", "+ Estoque a custo", "− Contas a pagar"]);
    await expect(giro.locator(".pn-kpi-componentes dd")).toHaveCount(4);
    await emTodasAsLarguras(page, async () => {
      await expect(giro.locator(".pn-kpi-componentes")).toBeVisible();
      await expect.poll(() => giro.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);
    }, { larguras: LARGURAS_COMPLETAS });
  });

  test("RV-05: os números contam só na primeira carga; trocar o período e reduzir o movimento não recontam", async () => {
    // conta quantas vezes algum número começou a contar (o valor ganha `data-contando` enquanto conta)
    await page.addInitScript(() => {
      const w = window as unknown as { __contou: number };
      w.__contou = 0;
      new MutationObserver((ms) => { for (const m of ms) if ((m.target as Element).hasAttribute?.("data-contando")) w.__contou++; })
        .observe(document, { subtree: true, attributes: true, attributeFilter: ["data-contando"] });
    });
    const contou = () => page.evaluate(() => (window as unknown as { __contou: number }).__contou);
    const assentou = async () => {
      await expect(widget(page, "kpi_vendas").locator(".pn-kpi-v")).toBeVisible();
      await expect(page.locator("[data-contando]")).toHaveCount(0);
      await assentar(page); // a animação de entrada (900 ms) já terminou (a contagem, data-contando, já foi conferida acima)
    };
    await page.goto("/painel");
    await assentou();
    // há uma venda hoje: o número de vendas de «Este mês» não é zero, então contou do zero na primeira carga
    expect(await contou()).toBeGreaterThan(0);
    await page.evaluate(() => { (window as unknown as { __contou: number }).__contou = 0; });
    await escolher30Dias(page);
    await assentou();
    expect(await contou()).toBe(0);
    // «reduzir movimento»: nada conta nem na primeira carga
    await page.emulateMedia({ reducedMotion: "reduce" });
    await page.reload();
    await assentou();
    expect(await contou()).toBe(0);
    await page.emulateMedia({ reducedMotion: null });
  });

  test("QUAL-08b: abrir o painel busca os dados, o catálogo e os layouts uma vez só", async () => {
    // as listas vazias estáveis (`SEM_ITENS`) não podem mudar quantas vezes o painel vai ao servidor ao abrir
    const dados = contarRequisicoes(page, "POST", "/v1/painel/dados");
    const catalogo = contarRequisicoes(page, "GET", "/v1/painel/catalogo");
    const layouts = contarRequisicoes(page, "GET", "/v1/painel/layouts");
    // as três respostas chegaram e o painel mostra o número: só então a contagem de idas ao servidor vale
    const caminhos = ["/v1/painel/dados", "/v1/painel/catalogo", "/v1/painel/layouts"];
    const respostas = Promise.all(caminhos.map((c) => page.waitForResponse((r) => new URL(r.url()).pathname === c)));
    respostas.catch(() => undefined); // se o goto falhar, a promessa solta não vira erro não tratado; o `await` abaixo ainda lança
    await page.goto("/painel");
    await respostas;
    await expect(widget(page, "kpi_faturamento").locator(".pn-kpi-v")).toBeVisible();
    await assentar(page);
    // a janela de silêncio que o `networkidle` dava: uma chamada repetida tardia reprova (dados é POST; catálogo e layouts, GET)
    await semNovaRequisicao(page, "POST", [caminhos[0]]);
    await semNovaRequisicao(page, "GET", caminhos.slice(1));
    expect(dados).toHaveLength(1);
    expect(catalogo).toHaveLength(1);
    expect(layouts).toHaveLength(1);
  });

  // NITROUS-WEB-2 e 3: os modelos prontos repetem os uids com tipos diferentes; enquanto o novo layout carrega, um widget não
  // pode receber o dado de outro tipo. A rota segura os dados para a janela de carregamento existir.
  test("trocar de layout com os dados atrasados não quebra a tela; trocar só o período segura os números", async () => {
    // layout da pessoa com os uids dos modelos em outros tipos (e uma métrica fora do padrão, para a volta ter de buscar)
    const login = await page.request.post("/v1/auth/login", { data: { email: `painel.${sufixo()}@nitrous.test`, senha: SENHA } });
    const item = (uid: string, tipo: string, tamanho: string, opcoes: Record<string, string> = {}) => ({ uid, tipo, tamanho, opcoes });
    const criado = await page.request.post("/v1/painel/layouts", {
      headers: { Authorization: `Bearer ${(await login.json()).access_token}` },
      data: { nome: `Troca ${nomeProjeto}`, padrao: false, itens: [
        item("a1", "produtos_top", "M", { metrica: "quantidade" }), item("a2", "kpi_faturamento", "S"), item("b1", "contas_vencer", "M"),
        item("c1", "estoque_alerta", "M"), item("c2", "fluxo_projetado", "L"),
      ] },
    });
    expect(criado.ok(), await criado.text()).toBeTruthy();
    const meu = `[data-layout="${(await criado.json()).id}"]`;

    const p = await ctx.newPage();
    const vigia = vigiarErrosDaPagina(p);
    const grade = p.getByRole("region", { name: "Widgets" });
    const telaDeErro = p.getByRole("heading", { name: "Esta tela encontrou um erro" });
    const tipos = () => grade.locator(".pn-w[data-uid]").evaluateAll((els) => Object.fromEntries(els.map((e) => [(e as HTMLElement).dataset.uid!, (e as HTMLElement).dataset.tipo!])));
    const pronto = async () => {
      await expect(grade.locator(".pn-w[data-uid]").first()).toBeVisible();
      await expect(grade.locator(".pn-skel")).toHaveCount(0);
      await expect(grade.locator(".pn-erro")).toHaveCount(0);
      await expect(p.locator("[data-contando]")).toHaveCount(0);
      await expect(telaDeErro).toHaveCount(0);
    };
    /** Faz a troca com os dados presos, confere a janela de carregamento e só então solta. */
    const comDadosPresos = async (trocar: () => Promise<void>, naJanela: () => Promise<void>) => {
      const dados = await segurarRequisicao(p, "/v1/painel/dados");
      await trocar();
      // o pedido saiu (a tela nova já foi desenhada) ou a tela quebrou antes de pedir
      await expect.poll(async () => dados.chegaram() > 0 || (await telaDeErro.count()) > 0).toBe(true);
      await expect(telaDeErro).toHaveCount(0);
      await expect(grade.locator(".pn-erro")).toHaveCount(0);
      await naJanela();
      dados.liberar();
      await pronto();
    };
    const abrir = async (alvo: string) => {
      const antes = await tipos();
      await comDadosPresos(async () => {
        await p.getByRole("button", { name: "Meus layouts" }).click();
        await camada(p, "Meus layouts").locator(alvo).getByRole("button", { name: "Abrir", exact: true }).click(); // a estrela é «Abrir … sempre»
      }, async () => {
        // tipo novo naquele uid: esqueleto; o mesmo tipo segue com o dado de antes
        for (const [uid, tipo] of Object.entries(await tipos())) await expect(grade.locator(`.pn-w[data-uid="${uid}"] .pn-skel`), `${alvo}: ${uid} ${tipo}`).toHaveCount(antes[uid] === tipo ? 0 : 1);
      });
    };
    const modelo = (id: string) => `[data-modelo="${id}"]`;

    await p.goto("/painel");
    await pronto();
    await p.getByLabel("Layout do painel").selectOption("modelo:dono");
    await pronto();
    for (const alvo of [modelo("gerente"), modelo("vendedor"), modelo("financeiro"), modelo("inicio_atual"), meu]) await abrir(alvo);
    await expect(widget(p, "produtos_top")).toContainText("Arroz 5 kg"); // o dado próprio chegou

    // só o período: os números de antes ficam na tela até os novos chegarem
    const numero = widget(p, "kpi_faturamento").locator(".pn-kpi-v");
    const antes = (await numero.textContent())!;
    await comDadosPresos(() => escolher30Dias(p), async () => {
      await expect(grade.locator(".pn-skel")).toHaveCount(0);
      await expect(numero).toHaveText(antes);
    });

    // a volta, já no período novo (nada em cache: cada troca tem a sua janela)
    for (const alvo of [modelo("inicio_atual"), modelo("financeiro"), modelo("vendedor"), modelo("gerente"), modelo("dono")]) await abrir(alvo);
    await expect(widget(p, "fluxo_projetado")).toBeVisible();
    expect(vigia.erros).toEqual([]);
    await p.close();
  });

  test("a aba escolhida num layout não vai para outro quando ele deixa de ser o padrão ou é excluído", async () => {
    const login = await page.request.post("/v1/auth/login", { data: { email: `painel.${sufixo()}@nitrous.test`, senha: SENHA } });
    const api = clienteApi(page.request, { Authorization: `Bearer ${(await login.json()).access_token}` });
    const salvos = (await (await api.resposta("GET", "/painel/layouts")).json()).items as { id: string; nome: string; padrao: boolean; itens: { uid: string; tipo: string }[] }[];
    const dono = salvos.find((l) => l.padrao)!;
    const uid = dono.itens.find((i) => i.tipo === "kpi_faturamento")!.uid; // o mesmo uid, com um tipo que não tem abas
    const criado = await api.resposta("POST", "/painel/layouts", { nome: `Abas ${nomeProjeto}`, padrao: true, itens: [{ uid, tipo: "contas_vencer", tamanho: "M", opcoes: {} }] });
    expect(criado.ok(), await criado.text()).toBeTruthy();
    const meu = await criado.json();

    const p = await ctx.newPage();
    const recusados: number[] = [];
    p.on("response", (r) => { if (new URL(r.url()).pathname === "/v1/painel/dados" && !r.ok()) recusados.push(r.status()); });
    const escolherAba = async () => {
      const hojeAba = p.locator(`.pn-w[data-uid="${uid}"][data-tipo="contas_vencer"]`).getByRole("button", { name: "Hoje", exact: true });
      await hojeAba.click();
      await expect(hojeAba).toHaveAttribute("aria-pressed", "true");
    };
    const abriuOutro = async () => {
      await expect(p.locator(`.pn-w[data-uid="${uid}"][data-tipo="kpi_faturamento"] .pn-kpi-v`)).toBeVisible();
      expect(recusados).toEqual([]);
      await camada(p, "Meus layouts").getByRole("button", { name: "Fechar" }).last().click();
    };
    // ninguém escolheu layout: abre o padrão, e o padrão muda pela estrela
    await p.goto("/painel");
    await escolherAba();
    await p.getByRole("button", { name: "Meus layouts" }).click();
    await camada(p, "Meus layouts").getByRole("button", { name: `Abrir ${dono.nome} sempre ao entrar` }).click();
    await abriuOutro();
    // o layout aberto é excluído: volta ao padrão
    await p.getByLabel("Layout do painel").selectOption(`meu:${meu.id}`);
    await escolherAba();
    await p.getByRole("button", { name: "Meus layouts" }).click();
    await camada(p, "Meus layouts").getByRole("button", { name: `Excluir ${meu.nome}` }).click();
    await p.getByRole("button", { name: "Excluir", exact: true }).click();
    await abriuOutro();
    await p.close();
  });

  test("um widget com dado malformado não derruba os outros; «Tentar de novo» recupera e o erro vai ao Sentry uma vez", async ({ baseURL }) => {
    const p = await ctx.newPage();
    const vigia = vigiarErrosDaPagina(p);
    await simularSentry(p, baseURL!);
    const eventos: string[] = [];
    p.on("request", (r) => { if (new URL(r.url()).pathname === "/api/4/envelope/" && r.postData()?.includes('"type":"event"')) eventos.push(r.url()); });
    // só a primeira resposta com «atalhos» vem torta, num formato que passa pelo adaptador e quebra ao desenhar
    let quebrar = true;
    await p.route((url) => url.pathname === "/v1/painel/dados", async (route) => {
      const resposta = await route.fetch();
      const corpo = await resposta.json();
      const alvo = (route.request().postDataJSON() as { widgets: { uid: string; tipo: string }[] }).widgets.find((w) => w.tipo === "atalhos");
      if (quebrar && alvo) { quebrar = false; corpo[alvo.uid].dados = { atalhos: "quebrado" }; }
      await route.fulfill({ response: resposta, json: corpo });
    });
    const sdk = p.waitForResponse((r) => moduloSentry.test(new URL(r.url()).pathname));
    await p.goto("/painel");
    await sdk;
    await p.getByLabel("Layout do painel").selectOption("modelo:vendedor");
    const atalhos = widget(p, "atalhos");
    await expect(atalhos.getByRole("button", { name: "Tentar de novo" })).toBeVisible();
    await expect(widget(p, "kpi_faturamento").locator(".pn-kpi-v")).toBeVisible();
    await expect(widget(p, "produtos_top")).toContainText("Arroz 5 kg");
    await expect(p.locator(".pn-erro")).toHaveCount(1);
    await expect(p.getByRole("heading", { name: "Esta tela encontrou um erro" })).toHaveCount(0);
    await expect.poll(() => eventos.length).toBe(1);
    await atalhos.getByRole("button", { name: "Tentar de novo" }).click();
    await expect(atalhos.locator(".pn-atalhos a").first()).toBeVisible();
    await expect(p.locator(".pn-erro")).toHaveCount(0);
    expect(eventos).toHaveLength(1);
    expect(vigia.erros).toEqual([]);
    await p.close();
  });

  test("sem erro de JavaScript na página", async () => {
    expect(erros).toEqual([]);
  });
});
