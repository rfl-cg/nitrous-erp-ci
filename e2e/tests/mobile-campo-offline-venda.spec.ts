import { expect, request as playwrightRequest, test, type APIRequestContext, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout, aplicarTema } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { arrastar } from "./helpers/toque";
import { abrirAbaDosPedidos, esperarContagemDeRascunhos, adicionarAoPedido, assinarDaRevisao, botaoEnviar, cartaoRascunho, clienteDoCache, clienteNovo, enviarDaRevisao, folhaCliente, guardado, irDentroDoApp, noCelular, pagarERevisar, semCusto } from "./helpers/pedido-passos";
import { emailsUnicos, cadastrarEmpresa, apiLogada, SENHA, entrar } from "./helpers/empresa";
import { deixarGuardado } from "./helpers/assinatura-quadro";
import { abaDoCampo, contadorDaFila } from "./helpers/navegacao";

// VC-08: venda em campo SEM SINAL de ponta a ponta. Com o aparelho offline (context.setOffline) o vendedor monta quatro pedidos
// (cliente do cache, cliente novo com assinatura, cliente novo que já existe no sistema, e um item cujo preço muda no sistema); tudo
// vai para a fila e sobrevive a recarregar. Com o sinal de volta a fila sobe sozinha, em ordem: um cliente e um orçamento por pedido
// (uma vez só), o cliente duplicado pede a decisão do vendedor (lado a lado, «Usar o cadastro existente») e o preço que mudou volta
// para «Para conferir» com «preço mudou de X para Y».
// Precisa do BUILD de produção servido (service worker): E2E_PWA_URL = `vite preview` apontando para a API (o scripts/ci-local.sh faz isso).

const PWA = process.env.E2E_PWA_URL;
const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-strip, .cp-rasc-env, .cp-rasc-corpo, .cp-rasc-ac .btn, .cp-acoes3 .btn, .cp-rasc-lote .btn, .cp-sync-ac .btn, .cp-sync-bt, .cp-dup-ac .btn, .tab" };

/** Capturas de tela para conferir o layout (claro e escuro) quando VC08_PRINTS aponta uma pasta; sem a variável não faz nada. */
const captura = async (p: Page, nome: string) => {
  const dir = process.env.VC08_PRINTS;
  if (!dir) return;
  for (const tema of ["light", "dark"]) {
    await aplicarTema(p, tema);
    await p.screenshot({ path: `${dir}/${nome}-${tema}-${p.viewportSize()?.width}.png` });
  }
  await aplicarTema(p, "light");
};

test.describe.serial("Modo vendedor: venda sem sinal e sincronização (VC-08)", () => {
  test.skip(!PWA, "defina E2E_PWA_URL (build de produção servido por vite preview)");
  let ctx: BrowserContext;
  let page: Page;
  let api: APIRequestContext;
  let toque = false;
  let sufixo = "";
  let H: Record<string, string> = {};
  let sessao: Awaited<ReturnType<typeof apiLogada>>;
  let lojaId = "";
  let tabela = "";
  const ids: Record<string, string> = {};
  let emails: ReturnType<typeof emailsUnicos>; // criado no beforeAll: o describe roda uma vez por arquivo e os perfis o compartilham
  const admin = () => emails("admin");
  const vendedor = () => emails("vend");
  const sal = `Sal VC08 ${run}`;
  const arroz = `Arroz VC08 ${run}`;
  const feijao = `Feijão VC08 ${run}`;
  const precoMuda = `Óleo VC08 ${run}`;
  const cCache = `Cliente Cache VC08 ${run}`;
  const cPreco = `Cliente Preço VC08 ${run}`;
  const cExistente = `Mercadinho Existente VC08 ${run}`;
  const cNovo = `Empório Novo VC08 ${run}`;
  const cDup = `Mercadinho Duplicado VC08 ${run}`;
  const CPF_NOVO = "11144477735";
  const CPF_EXISTENTE = "52998224725";

  const orcamentosDe = async (clienteId: string) => ((await sessao.get(`/orcamentos?cliente_id=${clienteId}&per_page=50`)) as { items: { id: string; numero_orcamento: number }[] }).items;
  const clientesComDoc = async (doc: string) => ((await sessao.get(`/clientes?q=${doc}&per_page=50`)) as { items: { id: string; nome: string }[] }).items;

  test.beforeAll(async ({ browser }, testInfo) => {
    toque = perfil(testInfo).toque;
    sufixo = testInfo.project.name;
    emails = emailsUnicos("off", testInfo);
    ctx = await contextoDoPerfil(browser, testInfo, { baseURL: PWA });
    page = await ctx.newPage();
    api = await playwrightRequest.newContext({ baseURL: PWA }); // fora do navegador: continua com sinal quando a página fica offline
    await cadastrarEmpresa(page, `Offline Venda ${run} ${sufixo}`, admin(), { nome: "Admin Offline Venda" });

    sessao = await apiLogada(api, admin(), { verificarGet: true });
    H = sessao.cabecalho;
    lojaId = (await sessao.get("/lojas"))[0].id;
    tabela = ((await sessao.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    const produto = async (nome: string, valor: string) => (await sessao.post("/produtos", { nome, custo: "3,00", precos: [{ tabela_id: tabela, valor }], lojas: [{ loja_id: lojaId, atual: "500" }] })).id as string;
    await produto(sal, "5.00");
    await produto(arroz, "10.00");
    await produto(feijao, "8.00");
    ids.precoMuda = await produto(precoMuda, "10.00");
    for (const [nome, doc] of [[cCache, "86288366757"], [cPreco, "39053344705"], [cExistente, CPF_EXISTENTE]] as const) ids[nome] = (await sessao.post("/clientes", { tipo_pessoa: "PF", nome, documento: doc })).id;
    const grupos = (await sessao.get("/grupos-acesso")) as { id: string; nome: string }[];
    await sessao.post("/funcionarios", { nome: "Paulo Offline", email: vendedor(), lojas: [lojaId], acesso: { permitir: true, grupo_id: grupos.find((g) => g.nome === "Vendedor")!.id, senha: SENHA } });
    await ctx.clearCookies();
    await entrar(page, vendedor(), { aguardarSaida: true });
  });

  test.afterAll(async () => {
    await ctx?.close();
    await api?.dispose();
  });

  test("com sinal: o aparelho aprende catálogo, clientes, formas e regras, e nada de custo chega ao vendedor", async () => {
    await page.goto("/campo");
    await expect(page.getByTestId("campo-catalogo")).toBeVisible();
    await expect.poll(async () => (await guardado(page, "catalogo")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(4);
    await expect.poll(async () => (await guardado(page, "clientes")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(3);
    await expect.poll(async () => (await guardado(page, "formas_pagamento")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
    await expect.poll(async () => JSON.stringify(await guardado(page, "meta")), { timeout: 30_000 }).toContain("desconto_max_pct");
    // o vendedor não recebe o custo, nem no DOM nem no aparelho
    expect(JSON.stringify(await guardado(page, "catalogo"))).not.toContain('"custo"');
    await semCusto(page);
  });

  test("sem sinal: monta quatro pedidos (cliente do cache, cliente novo assinado, cliente que já existe e um item que vai mudar de preço)", async () => {
    await page.goto("/campo");
    await ctx.setOffline(true);
    await page.reload();
    await expect(page.getByTestId("campo-sem-sinal")).toContainText("Sem conexão");
    await expect(page.getByTestId("campo-faixa-sem-sinal")).toContainText("Sem conexão.");
    await expect(page.getByTestId("campo-atualizar")).toHaveAttribute("data-rede", "offline");
    if (toque) await verificaLayout(page, LAYOUT);

    // P0: cliente do cache, direto para a fila pelo «Enviar ao sistema»
    await adicionarAoPedido(page, sal);
    await clienteDoCache(page, cCache);
    await pagarERevisar(page, cCache);
    await expect(page.getByTestId("campo-enviar-offline")).toContainText("coloca o pedido na fila");
    await expect(botaoEnviar(page)).toBeEnabled();
    await semCusto(page);
    await enviarDaRevisao(page);
    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
    await expect(cartaoRascunho(page, cCache).getByTestId("campo-rascunho-estado")).toHaveText("Na fila");

    // P1: cliente novo (cadastrado sem sinal), assinatura na tela e fila
    await adicionarAoPedido(page, arroz);
    await clienteNovo(page, cNovo, CPF_NOVO);
    await pagarERevisar(page, cNovo);
    await assinarDaRevisao(page);
    await page.getByTestId("assinatura-permitir").click();
    const quadro = page.getByTestId("assinatura-canvas");
    await expect(quadro).toBeVisible();
    const b = (await quadro.boundingBox())!;
    const pts = Array.from({ length: 24 }, (_, i) => ({ x: b.x + b.width * (0.1 + 0.035 * i), y: b.y + b.height * (0.5 + 0.28 * Math.sin(i / 2.2)) }));
    if (toque) {
      await arrastar(page, pts[0]!, pts.slice(1));
    } else {
      await page.mouse.move(pts[0]!.x, pts[0]!.y);
      await page.mouse.down();
      for (const p of pts.slice(1)) await page.mouse.move(p.x, p.y, { steps: 2 });
      await page.mouse.up();
    }
    await page.getByTestId("assinatura-confirmar").click();
    await deixarGuardado(page);
    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
    await expect(cartaoRascunho(page, cNovo).getByTestId("campo-rascunho-estado")).toHaveText("Assinado");
    // o pedido assinado entra na fila pela folha do rascunho (o botão de enviar fica desligado sem sinal)
    await expect(cartaoRascunho(page, cNovo).getByTestId("campo-rascunho-enviar")).toBeDisabled();
    await cartaoRascunho(page, cNovo).getByRole("button", { name: /Abrir rascunho/ }).click();
    await page.getByTestId("campo-folha-fila").click();
    await expect(cartaoRascunho(page, cNovo).getByTestId("campo-rascunho-estado")).toHaveText("Na fila");
    await expect(page.getByTestId("campo-aviso-assinados")).toContainText("assinado");

    // P2: cliente novo com o CPF de um cliente que já existe no sistema (o aparelho não sabe)
    await adicionarAoPedido(page, feijao);
    await clienteNovo(page, cDup, CPF_EXISTENTE);
    await pagarERevisar(page, cDup);
    await enviarDaRevisao(page);
    await expect(cartaoRascunho(page, cDup).getByTestId("campo-rascunho-estado")).toHaveText("Na fila");

    // P3: cliente do cache e um produto cujo preço vai mudar no sistema enquanto isto estiver offline
    await adicionarAoPedido(page, precoMuda);
    await clienteDoCache(page, cPreco);
    await pagarERevisar(page, cPreco);
    await enviarDaRevisao(page);
    await expect(cartaoRascunho(page, cPreco).getByTestId("campo-rascunho-estado")).toHaveText("Na fila");

    // os três lugares do «sem sinal»: ícone do topo, faixa e contador da aba (4 pedidos + 2 cadastros de cliente = 6 na fila)
    await expect(page.getByTestId("campo-offline-aviso")).toContainText("4 pedidos salvos neste aparelho");
    await expect(contadorDaFila(page)).toHaveText("6");
    await expect(page.getByTestId("campo-fila-contador")).toHaveText("6");
    await esperarContagemDeRascunhos(page, 4);
    await semCusto(page);
    await captura(page, "fila-sem-sinal");
    if (toque) await verificaLayout(page, LAYOUT);

    // nada subiu: o sistema não tem nenhum dos clientes novos nem orçamento nenhum
    expect(await clientesComDoc(CPF_NOVO)).toHaveLength(0);
    expect(await orcamentosDe(ids[cCache]!)).toHaveLength(0);
  });

  test("recarregar sem sinal não perde nada: fila, rascunhos e clientes novos continuam", async () => {
    await page.reload();
    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
    await expect(page.getByTestId("campo-rascunho")).toHaveCount(4);
    for (const c of [cCache, cNovo, cDup, cPreco]) await expect(cartaoRascunho(page, c).getByTestId("campo-rascunho-estado")).toHaveText("Na fila");
    await expect(page.getByTestId("campo-offline-aviso")).toContainText("4 pedidos salvos");
    await expect(contadorDaFila(page)).toHaveText("6");
    // a folha da fila mostra cada item, em ordem, e explica que sobem sozinhos
    await page.getByTestId("campo-atualizar").click();
    await expect(page.getByRole("dialog", { name: "Fila de envio" })).toBeVisible();
    await expect(page.getByTestId("campo-sincronia-na-fila")).toHaveCount(6);
    await expect(page.getByTestId("campo-sincronia")).toContainText(`${cNovo} · cliente novo`);
    if (toque) await verificaLayout(page, LAYOUT);
    await page.getByTestId("campo-sincronia-fechar").click();
    await expect(page.getByTestId("campo-sincronia")).toHaveCount(0);
    // o cliente novo já aparece na escolha, marcado como novo
    await page.goto("/campo/pedido");
    if (noCelular(page)) {
      await page.getByRole("textbox", { name: "Buscar cliente por nome, CNPJ ou telefone" }).fill(cNovo);
      await expect(page.getByTestId("campo-cliente-linha").filter({ hasText: cNovo })).toContainText("Novo · sincroniza");
    } else {
      await page.getByTestId("campo-cliente-card").click();
      await folhaCliente(page).getByPlaceholder("Nome, CNPJ ou telefone").fill(cNovo);
      await expect(folhaCliente(page).getByRole("option", { name: new RegExp(cNovo) })).toContainText("Novo · sincroniza");
      await page.keyboard.press("Escape");
    }
  });

  test("o sinal volta: a fila sobe sozinha e em ordem; duplicado pede decisão; preço que mudou volta para conferir", async () => {
    // o preço muda no sistema enquanto o aparelho está sem sinal
    const r = await api.put(`/v1/produtos/${ids.precoMuda}`, { headers: H, data: { nome: precoMuda, custo: "3,00", precos: [{ tabela_id: tabela, valor: "12.00" }], lojas: [{ loja_id: lojaId, atual: "500" }] } });
    expect(r.ok(), await r.text()).toBeTruthy();
    // sem recarregar: o sinal volta com o app aberto (no celular a etapa do cliente não tem barra)
    if (noCelular(page)) await irDentroDoApp(page, "/campo/rascunhos");
    else await abaDoCampo(page, "/campo/rascunhos").click();
    await ctx.setOffline(false);

    const folha = page.getByTestId("campo-sincronia");
    await expect(folha).toBeVisible({ timeout: 30_000 });
    // resultado por pedido: dois enviados, um cliente criado, um que precisa de revisão por causa do preço
    await expect(page.getByTestId("campo-sincronia-enviado")).toHaveCount(2, { timeout: 30_000 });
    await expect(page.getByTestId("campo-sincronia-cliente")).toHaveCount(1);
    await expect(page.getByTestId("campo-sincronia-revisao")).toContainText("preço alterado de R$ 10,00 para R$ 12,00");
    // o cliente duplicado espera a decisão do vendedor (e o pedido dele fica na fila, sem gastar tentativa)
    await expect(page.getByTestId("campo-sincronia-decidir")).toBeVisible();
    await expect(page.getByTestId("campo-sincronia-progresso")).toContainText("processados");
    await semCusto(page);
    await captura(page, "sinal-de-volta");
    if (toque) await verificaLayout(page, LAYOUT);

    // no sistema: um cliente novo e um orçamento por pedido (uma vez só); o duplicado NÃO foi criado
    const novos = await clientesComDoc(CPF_NOVO);
    expect(novos).toHaveLength(1);
    expect(novos[0]!.nome).toBe(cNovo);
    const o0 = await orcamentosDe(ids[cCache]!);
    const o1 = await orcamentosDe(novos[0]!.id);
    expect(o0).toHaveLength(1);
    expect(o1).toHaveLength(1);
    expect(o0[0]!.numero_orcamento).toBeLessThan(o1[0]!.numero_orcamento); // a ordem da fila foi respeitada
    const doc = (await sessao.get(`/orcamentos/${o1[0]!.id}`)) as { assinatura?: { tipo?: string } | null };
    expect(doc.assinatura?.tipo).toBe("presencial"); // a assinatura subiu encadeada, depois do orçamento
    expect(await clientesComDoc(CPF_EXISTENTE)).toHaveLength(1);
    expect(await orcamentosDe(ids[cExistente]!)).toHaveLength(0);
    expect(await orcamentosDe(ids[cPreco]!)).toHaveLength(0);

    // decidir: lado a lado, «Usar o cadastro existente» já em destaque
    await page.getByTestId("campo-sincronia-decidir").click();
    const dup = page.getByTestId("campo-cliente-duplicado");
    await expect(dup).toBeVisible();
    await expect(page.getByTestId("campo-dup-aparelho")).toHaveText(cDup);
    await expect(page.getByTestId("campo-dup-sistema")).toHaveText(cExistente);
    await expect(page.getByTestId("campo-dup-usar")).toBeFocused();
    await expect(page.getByTestId("campo-dup-criar")).toHaveCount(0); // a empresa bloqueia documento repetido
    await semCusto(page);
    await captura(page, "cliente-duplicado");
    if (toque) await verificaLayout(page, LAYOUT);
    await page.getByTestId("campo-dup-usar").click();

    // o pedido sobe ligado ao cadastro existente; nenhum cliente duplicado
    await expect.poll(async () => (await orcamentosDe(ids[cExistente]!)).length, { timeout: 30_000 }).toBe(1);
    expect(await clientesComDoc(CPF_EXISTENTE)).toHaveLength(1);
    expect((await clientesComDoc("")).filter((c) => c.nome === cDup)).toHaveLength(0);
  });

  test("tentar de novo é seguro: nada duplica; o preço novo é aceito e o pedido sobe", async () => {
    // outra rodada (atualizar) e recarregar não criam nada de novo
    await page.goto("/campo/rascunhos");
    // o resultado da sincronização não fechado volta sozinho ao abrir o app; fechar o limpa
    await expect(page.getByTestId("campo-sincronia")).toBeVisible();
    await expect(page.getByTestId("campo-sincronia-revisao")).toContainText("preço alterado de R$ 10,00 para R$ 12,00");
    await page.getByTestId("campo-sincronia-fechar").click();
    await expect(page.getByTestId("campo-sincronia")).toHaveCount(0);
    await page.getByTestId("campo-atualizar").click();
    await page.reload();
    await expect(page.getByTestId("campo-sincronia")).toHaveCount(0);
    expect(await clientesComDoc(CPF_NOVO)).toHaveLength(1);
    expect(await orcamentosDe(ids[cCache]!)).toHaveLength(1);
    expect(await orcamentosDe(ids[cExistente]!)).toHaveLength(1);

    // o rascunho do preço que mudou ficou «Para conferir», com o motivo, e nada foi descartado
    const c = cartaoRascunho(page, cPreco);
    await expect(c.getByTestId("campo-rascunho-estado")).toHaveText("Pendente de conferência");
    await expect(c).toContainText("preço alterado de R$ 10,00 para R$ 12,00");
    await expect(page.getByTestId("campo-rascunho")).toHaveCount(1);
    await expect(contadorDaFila(page)).toHaveCount(0);
    await expect(page.getByTestId("campo-fila-contador")).toHaveCount(0);
    await c.getByRole("button", { name: /Abrir rascunho/ }).click();
    await expect(page.getByTestId("campo-rascunho-erros")).toContainText("preço alterado de R$ 10,00 para R$ 12,00");
    if (toque) await verificaLayout(page, LAYOUT);
    await page.getByTestId("campo-folha-precos-novos").click();
    await expect(cartaoRascunho(page, cPreco).getByTestId("campo-rascunho-estado")).toHaveText("Pronto");
    await page.getByTestId("campo-folha-enviar").click();
    await expect.poll(async () => (await orcamentosDe(ids[cPreco]!)).length, { timeout: 30_000 }).toBe(1);
    // o orçamento saiu com o preço novo (R$ 12,00)
    const o = (await orcamentosDe(ids[cPreco]!))[0]!;
    const d = (await sessao.get(`/orcamentos/${o.id}`)) as { total: string };
    expect(Number(d.total)).toBe(12);
    await semCusto(page);
  });

  test("empresa que aceita documento repetido: o vendedor pode «Criar mesmo assim» depois de ver o existente", async () => {
    const cfg = await api.put("/v1/configuracoes/gerais", { headers: H, data: { registros_por_pagina: 20, bloquear_documento_repetido: false } });
    expect(cfg.ok(), await cfg.text()).toBeTruthy();
    const outro = `Mercadinho Gêmeo VC08 ${run}`;
    await page.goto("/campo/pedido");
    await ctx.setOffline(true);
    await clienteNovo(page, outro, CPF_EXISTENTE);
    if (noCelular(page)) await irDentroDoApp(page, "/campo/rascunhos"); // o contador fica no alto das abas, não nas etapas do pedido
    await expect(page.getByTestId("campo-fila-contador")).toHaveText("1");
    await ctx.setOffline(false);
    await abaDoCampo(page, "/campo/rascunhos").click();
    await expect(page.getByTestId("campo-sincronia-decidir")).toBeVisible({ timeout: 30_000 });
    await page.getByTestId("campo-sincronia-decidir").click();
    await expect(page.getByTestId("campo-dup-criar")).toBeVisible(); // agora a empresa aceita repetição
    await expect(page.getByTestId("campo-dup-usar")).toBeFocused(); // e a escolha segura continua em primeiro
    expect(await clientesComDoc(CPF_EXISTENTE)).toHaveLength(1);
    await page.getByTestId("campo-dup-criar").click();
    await expect.poll(async () => (await clientesComDoc(CPF_EXISTENTE)).length, { timeout: 30_000 }).toBe(2);
    await expect(page.getByTestId("campo-fila-contador")).toHaveCount(0);
  });

  test("a sessão acaba enquanto o aparelho está sem sinal: o pedido na fila fica e sobe quando a pessoa entra de novo", async () => {
    const nome = `Cliente Sessão VC08 ${run}`;
    const id = (await sessao.post("/clientes", { tipo_pessoa: "PF", nome, documento: "71428793860" })).id as string;
    await page.goto("/campo");
    await expect.poll(async () => JSON.stringify(await guardado(page, "clientes")), { timeout: 30_000 }).toContain(nome);
    await ctx.setOffline(true);
    await adicionarAoPedido(page, sal);
    await clienteDoCache(page, nome);
    await pagarERevisar(page, nome);
    await enviarDaRevisao(page);
    await expect(cartaoRascunho(page, nome).getByTestId("campo-rascunho-estado")).toHaveText("Na fila");
    await page.reload(); // o access token some da memória: ao voltar o sinal, tudo depende da renovação
    await expect(cartaoRascunho(page, nome).getByTestId("campo-rascunho-estado")).toHaveText("Na fila");

    const refresh = (await ctx.cookies()).find((c) => c.name === "nitrous_refresh")!.value;
    const saida = await api.post("/v1/auth/logout?modo=token", { data: { refresh_token: refresh } });
    expect(saida.ok(), await saida.text()).toBeTruthy();
    await ctx.setOffline(false);
    await page.reload();
    await expect(page).toHaveURL(/\/login/);
    expect(await orcamentosDe(id)).toHaveLength(0);

    await entrar(page, vendedor(), { aguardarSaida: true });
    await page.goto("/campo/rascunhos");
    await expect.poll(async () => (await orcamentosDe(id)).length, { timeout: 30_000 }).toBe(1);
  });
});
