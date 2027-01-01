import { expect, request as playwrightRequest, test, type APIRequestContext, type BrowserContext, type Page } from "@playwright/test";
import { prepararCargaIdempotente } from "./helpers/entregas";
import { perderPrimeiraResposta } from "./helpers/falhar-rota";
import { verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { arrastar } from "./helpers/toque";
import { apiLogada, cadastrarEmpresa, emailsUnicos, SENHA, entrar } from "./helpers/empresa";
import { hoje as hojeBR } from "./datas";
import { TEMPO } from "./helpers/tempos";

// LX-07: entregas. O escritório monta a carga (API); o entregador abre no aparelho, e SEM SINAL separa a carga, sai para a rota,
// avisa que chegou, registra a prova (foto, assinatura, nome) e o recebimento em Pix. Com o sinal de volta a fila sobe uma vez
// só: a parada fica entregue, o recebimento baixa a conta a receber no caixa do entregador e a venda muda de situação.
// Precisa do BUILD de produção servido (service worker): E2E_PWA_URL = `vite preview` apontando para a API (o scripts/ci-local.sh faz isso).

const PWA = process.env.E2E_PWA_URL;
const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-rasc-corpo, .ent-stp button, .ent-acoes .btn, .ent-parada-corpo, .ent-parada-ac .btn, .cp-chip, .assin-rodape .btn, .ent-rodape .btn" };
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

test.describe.serial("Entregas: carga, separação, prova e recebimento sem sinal (LX-07)", () => {
  test.skip(!PWA, "defina E2E_PWA_URL (build de produção servido por vite preview)");
  let ctx: BrowserContext;
  let page: Page;
  let api: APIRequestContext;
  let toque = false;
  let sufixo = "";
  let apiEmpresa: Awaited<ReturnType<typeof apiLogada>>; // a API da empresa do teste (o `api` acima é só o contexto, que o afterAll fecha)
  let cargaId = "";
  let contaId = "";
  let vendaId = "";
  let emails: ReturnType<typeof emailsUnicos>; // criado no beforeAll: o describe roda uma vez por arquivo e os perfis o compartilham
  const admin = () => emails("admin");
  const entregador = () => emails("diego");
  const cliente = `Cliente Entrega ${run}`;

  const assinar = async () => {
    const quadro = page.getByTestId("assinatura-canvas");
    await expect(quadro).toBeVisible();
    let b = (await quadro.boundingBox())!;
    await expect
      .poll(async () => {
        const antes = b;
        b = (await quadro.boundingBox())!;
        return b.x === antes.x && b.y === antes.y && b.width === antes.width && b.height === antes.height;
      })
      .toBe(true);
    const pts = Array.from({ length: 24 }, (_, i) => ({ x: b.x + b.width * (0.1 + 0.035 * i), y: b.y + b.height * (0.5 + 0.28 * Math.sin(i / 2.2)) }));
    if (toque) {
      await arrastar(page, pts[0]!, pts.slice(1));
    } else {
      await page.mouse.move(pts[0]!.x, pts[0]!.y);
      await page.mouse.down();
      for (const p of pts.slice(1)) await page.mouse.move(p.x, p.y, { steps: 2 });
      await page.mouse.up();
    }
  };

  test.beforeAll(async ({ browser }, testInfo) => {
    toque = perfil(testInfo).toque;
    sufixo = testInfo.project.name;
    emails = emailsUnicos("ent", testInfo);
    ctx = await contextoDoPerfil(browser, testInfo, { baseURL: PWA, permissions: ["geolocation"], geolocation: { latitude: -12.97, longitude: -38.5, accuracy: 10 } });
    page = await ctx.newPage();
    api = await playwrightRequest.newContext({ baseURL: PWA });
    await cadastrarEmpresa(page, `Entregas ${run} ${sufixo}`, admin(), { nome: "Admin Entregas" });

    apiEmpresa = await apiLogada(api, admin(), { senha: SENHA, verificarGet: true });
    const lojaId = (await apiEmpresa.get("/lojas"))[0].id as string;
    const tabela = ((await apiEmpresa.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    const item = (await apiEmpresa.post("/produtos", { nome: `Arroz Entrega ${run}`, custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "500" }] })).id as string;
    const cli = (await apiEmpresa.post("/clientes", { tipo_pessoa: "PF", nome: cliente, documento: "86288366757" })).id as string;
    const formas = (await apiEmpresa.get("/formas-pagamento")) as { id: string; nome: string }[];
    const hoje = hojeBR();
    vendaId = (await apiEmpresa.post("/vendas", { cliente_id: cli, data: hoje, itens: [{ item_id: item, quantidade: "2" }], parcelas: [{ vencimento: hoje, valor: "20,00", forma_id: formas[0]!.id }] })).id as string;
    const grupo = (await apiEmpresa.post("/grupos-acesso", { nome: "Entregadores E2E", permissoes: ["vendas.entregas.ver", "vendas.entregas.editar"] })).id as string;
    const func = (await apiEmpresa.post("/funcionarios", { nome: "Diego Entregador", email: entregador(), lojas: [lojaId], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } })).id as string;
    contaId = (await apiEmpresa.post("/financeiro/contas-bancarias", { nome: "Caixa Diego", saldo_inicial: "0" })).id as string;
    const entregue = (await apiEmpresa.post("/situacoes-pedido/venda", { nome: "Entregue", cor: "azul", lanca_estoque: true, lanca_financeiro: true })).id as string;
    await apiEmpresa.put("/entregas/config", { situacao_entregue_id: entregue, entregadores: [{ funcionario_id: func, conta_id: contaId }] });
    cargaId = (await apiEmpresa.post("/entregas", { entregador_id: func, paradas: [{ pedido_id: vendaId, receber: true }] })).id as string;

    await ctx.clearCookies();
    await entrar(page, entregador(), { aguardarSaida: true });
  });

  test.afterAll(async () => {
    await ctx?.close();
    await api?.dispose();
  });

  test("quem só entrega abre direto nas Entregas e a carga fica no aparelho", async () => {
    await page.goto("/campo");
    await expect(page).toHaveURL(/\/campo\/entregas$/);
    await expect(page.getByTestId("entrega-carga")).toContainText("Carga nº 1");
    await expect(page.getByTestId("entregas-nova")).toHaveCount(0);
    if (toque) await verificaLayout(page, LAYOUT);
  });

  test("sem sinal: separa no papel, sai para a rota e registra a prova com Pix", async () => {
    await page.getByTestId("entrega-carga").click();
    await expect(page.getByTestId("campo-carga")).toBeVisible();
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Entregas");
    if (toque) await verificaLayout(page, LAYOUT); // Separar: o rótulo longo da lista da carga cabe no botão e nada encosta na margem
    await expect(page.locator(".ent-prog")).toContainText(/0 de 1 linha completa(?!s)/); // concordância com uma linha só
    await expect(page.getByTestId("separar-ir-rota")).toContainText("Pendente 1 linha:");
    // linha de produto: o quadro da foto (ícone quando não há) e cada número com o título
    await expect(page.getByTestId("separar-item").first().getByRole("term")).toHaveText(["Pedido", "Separado"]);
    await expect(page.getByTestId("separar-item").first().getByTestId("campo-foto")).toBeVisible();
    await ctx.setOffline(true);
    // ENT-04: a lista consolidada da carga precisa de internet; sem sinal avisa em vez de abrir uma aba morta
    await page.getByTestId("separar-lista").click();
    await expect(page.getByText("Sem conexão: a lista da carga precisa de internet")).toBeVisible();
    await page.getByTestId("separar-papel").click();
    await page.getByRole("button", { name: "Marcar todos e ir para a rota" }).click();
    await page.getByTestId("rota-sair").click();
    await expect(page.getByTestId("parada")).toHaveAttribute("data-status", "pendente");
    if (toque) await verificaLayout(page, LAYOUT);
    await page.getByTestId("parada-cheguei").click();
    await expect(page.getByTestId("parada-entregue")).toBeVisible(); // «Cheguei» já abre a parada
    await page.getByTestId("parada-entregue").click();
    await page.getByTestId("prova-foto").setInputFiles({ name: "porta.png", mimeType: "image/png", buffer: PNG });
    await assinar();
    await page.getByTestId("prova-nome").fill("Juliana");
    await page.getByTestId("prova-forma-pix").click();
    if (toque) await verificaLayout(page, LAYOUT);
    await page.getByTestId("prova-confirmar").click();
    await expect(page.getByTestId("carga-concluida")).toBeVisible(); // única parada entregue: a carga fecha
    if (toque) await verificaLayout(page, LAYOUT);
  });

  test("com o sinal de volta: a fila sobe uma vez, baixa no caixa do entregador e a venda muda de situação", async () => {
    await ctx.setOffline(false);
    await page.reload();
    await expect
      .poll(async () => {
        const c = (await apiEmpresa.get(`/entregas/${cargaId}`)) as { status: string; recebido: string };
        return `${c.status}/${c.recebido}`;
      }, { timeout: 60_000 })
      .toBe("concluida/20.00");
    // a troca de situação da venda vem logo depois de a carga concluir: espera, em vez de ler uma vez só
    await expect
      .poll(async () => JSON.stringify(await apiEmpresa.get(`/vendas/${vendaId}`)), { timeout: 30_000 })
      .toContain("Entregue");
    const lanc = JSON.stringify(await apiEmpresa.get(`/financeiro/contas-bancarias/${contaId}`));
    expect(lanc).toContain(contaId);
  });
});

// ROB-48: «Separar a carga» no campo guarda a Idempotency-Key da intenção. A primeira resposta chega ao servidor e se perde na volta;
// o segundo toque manda a mesma chave e o servidor devolve a carga original: uma só. Não precisa do build de produção (só a tela online).
test("«Separar a carga» tocado de novo depois de a resposta se perder não monta outra carga (ROB-48)", async ({ page, isMobile }) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { get } = await prepararCargaIdempotente(page, "campo");
  const chaves = await perderPrimeiraResposta(page, "/v1/entregas");

  await page.goto("/campo/entregas");
  await page.getByTestId("entregas-nova").click();
  await expect(page.getByTestId("entregas-venda")).toHaveCount(2);
  for (const v of await page.getByTestId("entregas-venda").all()) await v.check();
  await page.getByTestId("entregas-entregador").selectOption({ label: "Diego Idem" });
  await page.getByTestId("entregas-separar").click();
  await expect.poll(() => chaves.length).toBe(1);
  await expect(page.getByTestId("entregas-separar")).toBeEnabled(); // a gaveta ficou aberta, com a mesma seleção
  if (isMobile) await verificaLayout(page, LAYOUT);

  await page.getByTestId("entregas-separar").click(); // o segundo toque
  await expect(page.getByTestId("campo-carga")).toBeVisible();
  expect(chaves).toHaveLength(2);
  expect(chaves[0]).not.toBe("");
  expect(chaves[1]).toBe(chaves[0]);
  const cargas = ((await get("/entregas")) as { items: { paradas: number }[] }).items;
  expect(cargas).toHaveLength(1);
  expect(cargas[0]!.paradas).toBe(2);

  // a carga é de outro entregador, então não vem em «minhas»: a sincronização a relê e ela continua no aparelho
  const relida = page.waitForResponse((r) => /^\/v1\/entregas\/[0-9a-f-]{36}$/.test(new URL(r.url()).pathname));
  await page.reload();
  expect((await relida).ok()).toBeTruthy();
  await expect(page.getByTestId("campo-carga")).toBeVisible();
});
