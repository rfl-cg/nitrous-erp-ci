import { expect, test, type Browser, type BrowserContext, type Page, type TestInfo } from "@playwright/test";
import { hoje } from "./datas";
import { apiLogada, cadastrarEmpresa, emailsUnicos, entrar, SENHA } from "./helpers/empresa";
import { caixaParaEntregadores } from "./helpers/entregas";
import { aplicarTema, semRolagemLateral, TEMAS, verificaLayout } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CEL-07: entregas, visitas, rota e telas do gestor no celular.
// Confere no celular: reordenação de paradas sem arrasto (Subir/Descer >= 44 px) com persistência,
// folha de parada de entrega com leitor de código e adiamento, e visões de celular do gestor sem rolagem lateral;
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
  let cargaId = "";
  const nomesClientes = [`Mercado Alfa ${run}`, `Padaria Beta ${run}`];

  test.beforeAll(async ({ browser }, info) => {
    const emails = emailsUnicos("cel07", info);
    const adminEmail = emails("admin");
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
      nome: `Café CEL07 ${run}`,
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
    await primeira.locator(".cel-ent-hero-topo").click();

    await expect(pc.getByTestId("parada-entregue")).toBeVisible();
    await expect(pc.getByTestId("parada-ler-codigo")).toBeVisible();
    await expect(pc.getByTestId("parada-falhou")).toBeVisible();
    await expect(pc.getByTestId("parada-adiar")).toBeVisible();
    await verificaLayout(pc, LAYOUT);

    await pc.getByTestId("parada-adiar").click();
    await expect(pc.getByTestId("parada").filter({ hasText: nomesClientes[0]! })).toHaveAttribute("data-status", "adiada");
  });

  test("telas do gestor usam a visão de celular apenas no celular e mantêm computador/tablet intactos", async ({}, info) => {
    const cel = perfil(info).celular;
    const toque = perfil(info).toque;
    const telas: [string, string][] = [
      ["/vendas/entregas", "entregas-gestor-celular"],
      ["/vendas/entregas/acompanhamento", "acompanhamento-entregas-celular"],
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
});
