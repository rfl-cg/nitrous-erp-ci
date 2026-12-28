import { expect, test, type Browser, type BrowserContext, type Page, type TestInfo } from "@playwright/test";
import { hoje } from "./datas";
import { apiLogada, cadastrarEmpresa, emailsUnicos, entrar, SENHA } from "./helpers/empresa";
import { caixaParaEntregadores } from "./helpers/entregas";
import { aplicarTema, semRolagemLateral, TEMAS, verificaLayout } from "./helpers/layout";
import { escolherClienteDoCampo } from "./helpers/pedido-passos";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CEL-07: entregas, visitas, rota e telas do gestor no celular.
// Confere no celular: reordenação de paradas sem arrasto (Subir/Descer >= 44 px) com persistência,
// folha de parada de entrega com leitor de código e adiamento, «Em visita» com pedido aberto de outro cliente e check-out,
// e visões de celular do gestor sem rolagem lateral, com as folhas de estilo carregadas e o nome do cliente legível;
// no computador e no tablet: as telas continuam usando a visão padrão (sem o chunk de celular).

// data-real-arquivo: a rota e a carga do dia são relativas à data atual do servidor (preparo e asserção usam a mesma base)
const run = Date.now().toString(36);
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cel-rot-mover, .rt-acts .btn, .cel-bt, .cel-ent-hero-acoes .btn, .tab, .btn" };

async function contextoComMapa(browser: Browser, info: TestInfo, extra: Parameters<typeof contextoDoPerfil>[2] = {}): Promise<BrowserContext> {
  const ctx = await contextoDoPerfil(browser, info, extra);
  await ctx.route("**/tile.openstreetmap.org/**", (r) => r.fulfill({ status: 200, contentType: "image/png", body: PNG }));
  return ctx;
}

test.describe.serial("CEL-07: entregas, rota e gestor no celular", () => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);

  let gerCtx: BrowserContext;
  let campoCtx: BrowserContext;
  let pg: Page;
  let pc: Page;
  let adminEmail = "";
  let cargaId = "";
  const nomesClientes = [`Mercado Alfa ${run}`, `Padaria Beta ${run}`];
  const produtoNome = `Café CEL07 ${run}`;

  test.beforeAll(async ({ browser }, info) => {
    const emails = emailsUnicos("cel07", info);
    adminEmail = emails("admin");
    const campoEmail = emails("campo");

    gerCtx = await contextoComMapa(browser, info);
    pg = await gerCtx.newPage();
    await cadastrarEmpresa(pg, `CEL07 ${run} ${info.project.name}`, adminEmail, { nome: "Gestor CEL07", titulo: "Gestor" });

    const api = await apiLogada(pg.request, adminEmail, { senha: SENHA, verificarGet: true });
    const lojaId = ((await api.get("/lojas")) as { id: string }[])[0]!.id;
    const tabela = ((await api.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    const formas = (await api.get("/formas-pagamento")) as { id: string }[];

    const grupo = (await api.post("/grupos-acesso", {
      nome: "Campo CEL07",
      permissoes: [
        "rotas.visitar",
        "vendas.entregas.ver",
        "vendas.entregas.editar",
        "vendas.orcamentos.ver",
        "vendas.orcamentos.criar",
        "vendas.vendas.ver",
        "itens.produtos.ver",
        "cadastros.clientes.ver",
      ],
    })) as { id: string };

    const func = (await api.post("/funcionarios", {
      nome: "Carlos Campo",
      email: campoEmail,
      lojas: [lojaId],
      acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA },
    })) as { id: string };

    const prod = (await api.post("/produtos", {
      nome: produtoNome,
      codigo_barras: "7891000100103",
      custo: "5,00",
      precos: [{ tabela_id: tabela, valor: "15.00" }],
      lojas: [{ loja_id: lojaId, atual: "200" }],
    })) as { id: string };

    const clienteIds: string[] = [];
    for (const [i, nome] of nomesClientes.entries()) {
      const cli = (await api.post("/clientes", {
        tipo_pessoa: "PF",
        nome,
        vendedor_id: func.id,
        celular: "(75) 99999-1000",
        enderecos: [{ principal: true, logradouro: `Rua CEL07 ${i + 1}`, numero: String(100 + i), bairro: "Centro", cidade: "Salvador", uf: "BA" }],
      })) as { id: string };
      clienteIds.push(cli.id);
      await api.put(`/rotas-visita/ancoras/${cli.id}`, { lat: -12.9714 + i * 0.005, lng: -38.5014 });
    }

    await api.post("/rotas-visita", {
      vendedor_id: func.id,
      data: hoje(),
      nome: "Rota CEL07",
      paradas: clienteIds.map((cliente_id) => ({ cliente_id })),
    });

    const venda1 = (await api.post("/vendas", {
      cliente_id: clienteIds[0]!,
      data: hoje(),
      itens: [{ item_id: prod.id, quantidade: "2" }],
      parcelas: [{ vencimento: hoje(), valor: "30,00", forma_id: formas[0]!.id }],
    })) as { id: string };
    const venda2 = (await api.post("/vendas", {
      cliente_id: clienteIds[1]!,
      data: hoje(),
      itens: [{ item_id: prod.id, quantidade: "1" }],
      parcelas: [{ vencimento: hoje(), valor: "15,00", forma_id: formas[0]!.id }],
    })) as { id: string };

    // uma venda fora da carga, para a «Nova carga» do gestor ter o que listar
    await api.post("/vendas", {
      cliente_id: clienteIds[0]!,
      data: hoje(),
      itens: [{ item_id: prod.id, quantidade: "1" }],
      parcelas: [{ vencimento: hoje(), valor: "15,00", forma_id: formas[0]!.id }],
    });
    // campanha vigente: a tela «Em visita» ganha o bloco «Pesquisa rápida»
    await api.post("/crm-campo/execucao/campanhas", { nome: `Campanha CEL07 ${run}`, itens: [{ tipo: "preco", texto: "Preço do café concorrente" }] });

    await caixaParaEntregadores(pg.request, api.cabecalho, [func.id]); // sem caixa a API recusa a carga com recebimento
    const carga = (await api.post("/entregas", {
      entregador_id: func.id,
      paradas: [
        { pedido_id: venda1.id, receber: true },
        { pedido_id: venda2.id, receber: false },
      ],
    })) as { id: string };
    cargaId = carga.id;

    campoCtx = await contextoComMapa(browser, info, { permissions: ["geolocation"], geolocation: { latitude: -12.9714, longitude: -38.5014, accuracy: 10 } });
    pc = await campoCtx.newPage();
    await entrar(pc, campoEmail, { aguardarSaida: true });
  });

  test.afterAll(async () => {
    await campoCtx?.close();
    await gerCtx?.close();
  });

  test("reordena paradas na rota sem arrasto e persiste a nova ordem no celular", async ({}, info) => {
    test.skip(!perfil(info).celular, "reordenação por botões Subir/Descer é exclusiva da visão de celular");
    await pc.goto("/campo/rota");
    const paradas = pc.getByTestId("campo-parada");
    await expect(paradas).toHaveCount(2);
    await expect(paradas.nth(0)).toContainText(nomesClientes[0]!);
    await expect(paradas.nth(1)).toContainText(nomesClientes[1]!);

    const btDescer = paradas.nth(0).getByTestId("campo-parada-descer");
    await expect(btDescer).toBeVisible();
    const caixa = await btDescer.boundingBox();
    expect(caixa!.width).toBeGreaterThanOrEqual(44);
    expect(caixa!.height).toBeGreaterThanOrEqual(44);

    const salvou = pc.waitForResponse((r) => r.request().method() === "PUT" && r.url().includes("/crm-campo/roteiro/") && r.ok());
    await btDescer.click();
    await salvou;

    await expect(paradas.nth(0)).toContainText(nomesClientes[1]!);
    await expect(paradas.nth(1)).toContainText(nomesClientes[0]!);

    await pc.reload();
    await expect(pc.getByTestId("campo-parada").nth(0)).toContainText(nomesClientes[1]!);

    for (const tema of TEMAS) {
      await aplicarTema(pc, tema);
      await verificaLayout(pc, LAYOUT);
    }
  });

  test("abre parada de entrega na folha, exibe conferência por câmera e permite adiar no celular", async ({}, info) => {
    test.skip(!perfil(info).celular, "folha de parada de entrega do CEL-07 é exclusiva da visão de celular");
    await pc.goto(`/campo/entregas/${cargaId}`);
    await expect(pc.getByTestId("campo-carga")).toBeVisible();
    await pc.getByTestId("carga-aba-rota").click();
    await pc.getByTestId("rota-sair").click();

    const primeira = pc.getByTestId("parada").first();
    await expect(primeira).toBeVisible();
    await expect(pc.getByTestId("carga-resumo")).toContainText("a receber"); // com ou sem rota calculada
    await expect(pc.getByTestId("parada").nth(1)).toContainText(`2. ${nomesClientes[1]!}`); // o número do marcador no mapa
    await primeira.locator(".cel-ent-hero-topo").click();

    await expect(pc.getByTestId("parada-entregue")).toBeVisible();
    await expect(pc.getByTestId("parada-ler-codigo")).toBeVisible();
    await expect(pc.getByTestId("parada-falhou")).toBeVisible();
    await expect(pc.getByTestId("parada-adiar")).toBeVisible();
    await expect(pc.locator(".cel-dados dd").first()).toHaveCSS("text-align", "right"); // ficha.css carregado
    await verificaLayout(pc, LAYOUT);

    await pc.getByTestId("parada-adiar").click();
    await expect(pc.getByTestId("parada").filter({ hasText: nomesClientes[0]! })).toHaveAttribute("data-status", "adiada");
  });

  test("«Em visita»: «Vender» com o pedido de outro cliente aberto pergunta antes, e o check-out conclui", async ({}, info) => {
    test.skip(!perfil(info).celular, "a tela «Em visita» do CEL-07 é exclusiva da visão de celular");
    await pc.goto("/campo/pedido");
    await escolherClienteDoCampo(pc, nomesClientes[1]!);
    await pc.getByTestId("campo-comeco-catalogo").click();
    await pc.getByLabel("Buscar produto").fill(produtoNome);
    await pc.getByRole("button", { name: `Adicionar ${produtoNome}` }).click();

    await pc.goto("/campo/rota");
    const parada = pc.getByTestId("campo-parada").filter({ hasText: nomesClientes[0]! });
    await parada.getByTestId("campo-parada-checkin").click();
    await expect(pc.getByTestId("campo-checkin-gps")).toHaveAttribute("data-estado", "dentro");
    await pc.getByTestId("campo-checkin-iniciar").click();
    await expect(parada).toContainText("Em andamento");
    await parada.getByTestId("campo-parada-execucao").click();

    const tela = pc.getByTestId("campo-execucao");
    await expect(tela).toBeVisible();
    await expect(tela.getByRole("button", { name: /Pesquisa rápida/ })).toBeVisible();
    const rodape = pc.getByTestId("rodape-tarefa");
    await rodape.getByRole("button", { name: "Vender" }).click();
    const pergunta = pc.getByRole("dialog", { name: "Alterar o cliente do pedido em andamento?" });
    await expect(pergunta).toBeVisible();
    await verificaLayout(pc, LAYOUT);
    await pergunta.getByRole("button", { name: "Alterar o cliente" }).click();
    await expect(pc.getByTestId("campo-cliente-card")).toContainText(nomesClientes[0]!);

    await pc.goto("/campo/rota");
    await parada.getByTestId("campo-parada-execucao").click();
    await rodape.getByRole("button", { name: "Encerrar visita" }).click();
    await pc.getByTestId("crm-vendeu").click();
    await pc.getByTestId("crm-checkout-concluir").click();
    await expect(pc.getByTestId("visita-concluida")).toBeVisible();
  });

  test("gestor: nome do cliente legível no roteiro, valores na lista de cargas e «Nova carga» com estilo", async ({}, info) => {
    test.skip(!perfil(info).celular, "visões do gestor do CEL-07 são exclusivas do celular");
    await pg.goto("/vendas/entregas");
    const linha = pg.getByTestId("entrega-linha").first();
    await expect(linha).toContainText("A receber");
    await expect(linha).toContainText("Recebido");
    await pg.getByTestId("entregas-nova-carga").click(); // sem ter passado pelas entregas do campo
    await pg.getByRole("dialog", { name: "Nova carga de entrega" }).getByRole("button", { name: /^Sem data/ }).click(); // a venda do preparo não tem prazo de entrega
    const venda = pg.locator(".cel-ent-venda-check").first();
    await expect(venda).toHaveCSS("display", "flex");
    expect((await venda.boundingBox())!.height).toBeGreaterThanOrEqual(44);

    await pg.goto("/vendas/crm-campo");
    await pg.getByTestId("crm-vendedor").selectOption({ label: "Carlos Campo" });
    const nome = pg.getByTestId("crm-visita").first().locator(".tx");
    await expect(nome).toBeVisible();
    // com as ações ao lado, o nome ficava com 16 px de largura em 360 px
    expect((await nome.boundingBox())!.width).toBeGreaterThanOrEqual(150);
    await semRolagemLateral(pg);
  });

  test("telas do gestor usam a visão de celular apenas no celular e mantêm computador/tablet intactos", async ({}, info) => {
    const cel = perfil(info).celular;
    const toque = perfil(info).toque;
    const telas: [string, string][] = [
      ["/vendas/entregas", "entregas-gestor-celular"],
      ["/vendas/entregas/acompanhamento", "acomp-celular"],
      ["/vendas/rotas-visita", "rotas-visita-celular"],
      ["/vendas/crm-campo", "crm-campo-celular"],
    ];

    for (const [rota, testid] of telas) {
      await pg.goto(rota);
      if (cel) {
        await expect(pg.getByTestId(testid)).toBeVisible();
        await semRolagemLateral(pg);
        if (toque) await verificaLayout(pg, LAYOUT);
      } else {
        await expect(pg.getByRole("heading", { level: 1 })).toBeVisible();
        await expect(pg.getByTestId(testid)).toHaveCount(0);
      }
    }
  });

  test("acertos visuais no celular: semana, montar rota, mapa, metas, folha da carga e texto a 200 %", async ({}, info) => {
    test.skip(!perfil(info).celular, "acertos visuais exclusivos da visão de celular");
    const ampliarTexto = (p: Page) =>
      p.evaluate(() => {
        const m = [...document.querySelectorAll<HTMLElement>("body *")].map((el) => [el, parseFloat(getComputedStyle(el).fontSize)] as const);
        for (const [el, px] of m) el.style.fontSize = `${px * 2}px`;
      });

    // (a) Minha rota › Semana: recuo interno e ícone à esquerda do texto
    await pc.goto("/campo/rota");
    await pc.getByTestId("campo-rota-aba-semana").click();
    const cartaoDia = pc.getByTestId("campo-rota-dia-abrir").first();
    await expect(cartaoDia).toBeVisible();
    const medDia = await cartaoDia.evaluate((btn) => {
      const cs = getComputedStyle(btn);
      const ic = btn.querySelector<HTMLElement>(".rt-dia-ic")!.getBoundingClientRect();
      const tx = btn.querySelector<HTMLElement>(":scope > span:last-child")!.getBoundingClientRect();
      return { pl: parseFloat(cs.paddingLeft), pt: parseFloat(cs.paddingTop), aoLado: ic.right <= tx.left + 1 && ic.top < tx.bottom && ic.bottom > tx.top };
    });
    expect(medDia.pl, "recuo esquerdo do cartão do dia").toBeGreaterThanOrEqual(12);
    expect(medDia.pt, "recuo superior do cartão do dia").toBeGreaterThanOrEqual(12);
    expect(medDia.aoLado, "ícone à esquerda do texto no cartão do dia").toBe(true);

    // (g) Seletor Hoje/Semana/Carteira a 200 % sem sobrepor rótulos
    await ampliarTexto(pc);
    const sobrepostos = await pc.locator(".cel-rot-topo .rt-seg button").evaluateAll((els) => {
      const caixas = els.map((e) => e.getBoundingClientRect());
      let n = 0;
      for (let i = 0; i < caixas.length; i++) {
        for (let j = i + 1; j < caixas.length; j++) {
          const a = caixas[i]!, b = caixas[j]!;
          if (a.left < b.right - 1 && a.right > b.left + 1 && a.top < b.bottom - 1 && a.bottom > b.top + 1) n++;
        }
      }
      return n;
    });
    expect(sobrepostos, "rótulos de Hoje/Semana/Carteira sem sobreposição a 200 %").toBe(0);
    await semRolagemLateral(pc, { mensagem: "Minha rota a 200 %" });

    // (b) Montar rota: campo «Buscar cliente» com recuo interno
    await pg.goto("/vendas/rotas-visita");
    await pg.getByRole("tab", { name: "Rotas" }).click();
    await pg.getByTestId("rota-editar").first().click();
    const buscaCarteira = pg.getByTestId("rota-busca");
    await expect(buscaCarteira).toBeVisible();
    const plBusca = await buscaCarteira.evaluate((el) => parseFloat(getComputedStyle(el).paddingLeft));
    expect(plBusca, "recuo esquerdo de Buscar cliente em Montar rota").toBeGreaterThanOrEqual(12);

    // (c) & (d) Mapa da carteira: caixa 20 px, folga 8 px, alvo 44 px e título em caixa de frase
    await pg.goto("/vendas/crm-campo");
    await pg.getByRole("tab", { name: "Mapa da carteira" }).click();
    const amanha = pg.locator(".mc-amanha");
    await expect(amanha).toBeVisible();
    const medMapa = await amanha.evaluate((lb) => {
      const inp = lb.querySelector("input")!.getBoundingClientRect();
      const txt = lb.querySelector("span")!.getBoundingClientRect();
      const lr = lb.getBoundingClientRect();
      return { w: inp.width, h: inp.height, alvo: lr.height, gap: txt.left - inp.right };
    });
    expect(medMapa.w, "largura da caixa Na rota de amanhã").toBeGreaterThanOrEqual(20);
    expect(medMapa.h, "altura da caixa Na rota de amanhã").toBeGreaterThanOrEqual(20);
    expect(medMapa.alvo, "alvo de toque de Na rota de amanhã").toBeGreaterThanOrEqual(44);
    expect(medMapa.gap, "folga entre caixa e texto em Na rota de amanhã").toBeGreaterThanOrEqual(7);
    await expect(pg.locator(".crm-g-cab h3", { hasText: "Mapa da carteira" })).toHaveCSS("text-transform", "none");

    // (d) & (e) Metas e ranking: mês e título em caixa de frase e texto de vazio do celular
    await pg.getByRole("tab", { name: "Metas e ranking" }).click();
    const mes = pg.getByTestId("metas-mes");
    await expect(mes).toBeVisible();
    await expect(mes).toHaveCSS("text-transform", "none");
    await expect(mes).toHaveText(/^[A-ZÁÉÍÓÚÂÊÔÃÕÇ][a-zà-ú]+ de \d{4}$/);
    await expect(pg.locator(".crm-h3", { hasText: "Ranking de vendas" })).toHaveCSS("text-transform", "none");
    await pg.getByTestId("metas-mes-proximo").click();
    await expect(pg.getByText("Selecione um vendedor em “Definir metas de”.")).toBeVisible();

    // (f) Folha da carga: singular/plural correto («1 entregue · 0 retornaram»)
    const api = await apiLogada(pg.request, adminEmail, { senha: SENHA });
    const cargaDados = (await api.get(`/entregas/${cargaId}`)) as { paradas: { id: string; status: string; a_receber: string }[] };
    const paradaLivre = cargaDados.paradas.find((p) => Number(p.a_receber) === 0 && p.status !== "entregue" && p.status !== "nao_entregue");
    expect(paradaLivre, "parada sem cobrança disponível para entregar").toBeTruthy();
    await api.post(`/entregas/${cargaId}/paradas/${paradaLivre!.id}/chegou`, { lat: -12.9714, lng: -38.5014 });
    await api.post(`/entregas/${cargaId}/paradas/${paradaLivre!.id}/entregar`, {
      recebeu_nome: "Maria",
      foto: "data:image/jpeg;base64," + Buffer.from("\xff\xd8\xff\xe0" + "j".repeat(200), "latin1").toString("base64"),
    });
    await pg.goto("/vendas/entregas");
    await pg.getByTestId("entrega-linha").first().click();
    await expect(pg.getByTestId("entrega-detalhe")).toContainText("1 entregue · 0 retornaram");
    await pg.keyboard.press("Escape");

    // (g) Entregas a 200 %: «Acompanhar o dia» cabe no botão e vai para linha própria
    await ampliarTexto(pg);
    const btAcomp = pg.getByTestId("entregas-acompanhar");
    const btMontar = pg.getByTestId("entregas-montar-dia");
    await expect(btAcomp).toBeVisible();
    const acompBox = (await btAcomp.boundingBox())!;
    const montarBox = (await btMontar.boundingBox())!;
    expect(await btAcomp.evaluate((el) => el.scrollWidth - el.clientWidth), "rótulo dentro do botão Acompanhar o dia").toBeLessThanOrEqual(1);
    expect(montarBox.y, "um botão por linha a 200 % em Entregas").toBeGreaterThanOrEqual(acompBox.y + acompBox.height - 1);
    await semRolagemLateral(pg, { mensagem: "Entregas gestor a 200 %" });
  });
});
