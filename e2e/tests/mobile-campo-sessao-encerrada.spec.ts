import { expect, request as playwrightRequest, test, type APIRequestContext, type BrowserContext, type Page } from "@playwright/test";
import { assentar } from "./helpers/esperas";
import { verificaLayout, aplicarTema } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { adicionarAoPedido, botaoEnviar, cartaoRascunho, clienteDoCache, clienteDoPedido, enviarDaRevisao, guardado, irDentroDoApp, noCelular, pagarERevisar } from "./helpers/pedido-passos";
import { emailsUnicos, cadastrarEmpresa, apiLogada, SENHA, entrar } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { abaDoCampo, abrirPedidoDoCampo, barraDoCampo, contadorDaFila, ehCelular, sairDoCampo } from "./helpers/navegacao";

// SESSAO-CAMPO-2: o campo aberto sem sinal tem a sessão recusada quando o sinal volta. A tela avisa e oferece entrar de novo, sem perder o
// pedido em andamento; a fila só sobe quando a mesma pessoa entra, e uma vez só. Precisa do build de produção (E2E_PWA_URL).

const PWA = process.env.E2E_PWA_URL;
const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-strip, .cp-strip .btn" };

test.describe.serial("Modo vendedor: sessão encerrada com o campo aberto sem sinal", () => {
  test.skip(!PWA, "defina E2E_PWA_URL (build de produção servido por vite preview)");
  let ctx: BrowserContext;
  let page: Page;
  let api: APIRequestContext;
  let toque = false;
  let sessao: Awaited<ReturnType<typeof apiLogada>>;
  let emails: ReturnType<typeof emailsUnicos>;
  const item = `Sal Sessão ${run}`;
  const nomes = [`Cliente Fila ${run}`, `Cliente Andamento ${run}`, `Cliente Outra Pessoa ${run}`, `Cliente Outra Empresa ${run}`, `Cliente Montado ${run}`, `Cliente Aba Antes ${run}`, `Cliente Rede Bloqueada ${run}`, `Cliente Só Cliente ${run}`];
  const ids: string[] = [];
  // a empresa B: quem entra na segunda aba. Nada da empresa A pode aparecer nela
  let apiB: APIRequestContext;
  let sessaoB: Awaited<ReturnType<typeof apiLogada>>;
  const nadaNaB = async () => {
    for (const lista of ["/orcamentos", "/clientes"]) expect(((await sessaoB.get(`${lista}?per_page=50`)) as { items: unknown[] }).items).toHaveLength(0);
  };
  const orcamentos = async (i: number) => ((await sessao.get(`/orcamentos?cliente_id=${ids[i]}&per_page=50`)) as { items: unknown[] }).items.length;
  const aviso = () => page.getByTestId("campo-sessao-encerrada");
  const estado = (nome: string) => cartaoRascunho(page, nome).getByTestId("campo-rascunho-estado");

  test.beforeAll(async ({ browser }, info) => {
    toque = perfil(info).toque;
    emails = emailsUnicos("sessao", info);
    ctx = await contextoDoPerfil(browser, info, { baseURL: PWA });
    page = await ctx.newPage();
    api = await playwrightRequest.newContext({ baseURL: PWA });
    await cadastrarEmpresa(page, `Sessão Campo ${run} ${info.project.name}`, emails("admin"), { nome: "Admin Sessão" });
    sessao = await apiLogada(api, emails("admin"), { verificarGet: true });
    const loja = (await sessao.get("/lojas"))[0].id;
    const tabela = ((await sessao.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    await sessao.post("/produtos", { nome: item, custo: "3,00", precos: [{ tabela_id: tabela, valor: "5.00" }], lojas: [{ loja_id: loja, atual: "500" }] });
    for (const nome of nomes) ids.push((await sessao.post("/clientes", { tipo_pessoa: "PF", nome })).id as string);
    const vendedor = ((await sessao.get("/grupos-acesso")) as { id: string; nome: string }[]).find((g) => g.nome === "Vendedor")!.id;
    for (const [quem, nome] of [["ana", "Ana Sessão"], ["bruno", "Bruno Sessão"]] as const)
      await sessao.post("/funcionarios", { nome, email: emails(quem), lojas: [loja], acesso: { permitir: true, grupo_id: vendedor, senha: SENHA } });
    const outra = await contextoDoPerfil(browser, info, { baseURL: PWA });
    await cadastrarEmpresa(await outra.newPage(), `Outra Empresa ${run} ${info.project.name}`, emails("outra"), { nome: "Admin Outra" });
    await outra.close();
    apiB = await playwrightRequest.newContext({ baseURL: PWA });
    sessaoB = await apiLogada(apiB, emails("outra"), { verificarGet: true });
    await ctx.clearCookies();
    await entrar(page, emails("ana"), { aguardarSaida: true });
  });

  test.afterAll(async () => {
    await ctx?.close();
    await api?.dispose();
    await apiB?.dispose();
  });

  /** Abre o campo com sinal, guarda catálogo e clientes, e passa a trabalhar sem sinal com um pedido na fila. */
  async function filaSemSinal(i: number) {
    await page.goto("/campo");
    await expect.poll(async () => JSON.stringify(await guardado(page, "clientes")), { timeout: 30_000 }).toContain(nomes[i]!);
    await expect.poll(async () => JSON.stringify(await guardado(page, "catalogo")), { timeout: 30_000 }).toContain(item);
    // as formas de pagamento chegam depois do catálogo; sem elas não dá para fechar o pedido sem sinal
    await expect.poll(async () => (await guardado(page, "formas_pagamento")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
    // sem o service worker no comando da página, a recarga sem sinal não abre nada (net::ERR_INTERNET_DISCONNECTED)
    await page.evaluate(() => navigator.serviceWorker.ready.then(() => true));
    await expect.poll(() => page.evaluate(() => !!navigator.serviceWorker.controller)).toBe(true);
    await ctx.setOffline(true);
    await page.reload(); // aberto sem sinal
    await adicionarAoPedido(page, item);
    await clienteDoCache(page, nomes[i]!);
    await pagarERevisar(page, nomes[i]!);
    await enviarDaRevisao(page);
    await expect(estado(nomes[i]!)).toHaveText("Na fila");
  }

  /** O servidor encerra a sessão deste aparelho e o sinal volta, sem recarregar a página. */
  async function sessaoAcabaEOSinalVolta() {
    const refresh = (await ctx.cookies()).find((c) => c.name === "nitrous_refresh")!.value;
    const saida = await api.post("/v1/auth/logout?modo=token", { data: { refresh_token: refresh } });
    expect(saida.ok(), await saida.text()).toBeTruthy();
    await expect(aviso()).toHaveCount(0); // sem sinal nada muda
    await ctx.setOffline(false);
    await expect(aviso()).toBeVisible({ timeout: 30_000 });
    await expect(aviso()).toContainText("Os pedidos salvos neste aparelho são mantidos");
    await expect(page.getByTestId("campo-sem-sinal")).toHaveCount(0);
  }

  /** A folha «Sincronização» abre sozinha quando o sinal volta com pedido na fila, e cobre a tela. */
  async function fecharSincronia() {
    if (await page.getByTestId("campo-sincronia").isVisible()) await page.getByTestId("campo-sincronia-fechar").click();
    await expect(page.getByTestId("campo-sincronia")).toHaveCount(0);
  }

  /** Na mesma janela (mesmo cookie), outra aba entra com a pessoa da empresa B e abre o campo. */
  async function outraAbaEntraNaB(): Promise<Page> {
    const aba = await ctx.newPage();
    await entrar(aba, emails("outra"), { aguardarSaida: true });
    await aba.goto("/campo");
    await expect(aba.getByTestId("campo-atualizar")).toBeVisible();
    return aba;
  }

  /** Entra pelo formulário que o «Entrar de novo» abre, sem limpar o cookie (que pode ser o da outra aba). */
  async function anaEntraNoFormulario() {
    await aviso().getByRole("button", { name: "Entrar novamente" }).click();
    await expect(page).toHaveURL(/\/login$/);
    await page.getByLabel("E-mail").fill(emails("ana"));
    await page.getByLabel("Senha").fill(SENHA);
    await page.getByRole("button", { name: "Entrar" }).click();
    await expect(page).toHaveURL(/\/campo\//);
  }

  test("avisa, guarda o pedido em andamento, volta a ele depois do login e envia a fila uma vez", async () => {
    test.setTimeout(TEMPO.fluxoLongo); // várias telas, recargas sem sinal, dois temas e um login
    await filaSemSinal(0);
    await adicionarAoPedido(page, item);
    await clienteDoCache(page, nomes[1]!); // o pedido que está sendo montado
    await sessaoAcabaEOSinalVolta();
    await expect(page).toHaveURL(/\/campo\/pedido$/);
    await expect(clienteDoPedido(page)).toContainText(nomes[1]!);
    if (toque) {
      for (const tema of ["light", "dark"]) {
        await aplicarTema(page, tema);
        await verificaLayout(page, LAYOUT);
      }
      await aplicarTema(page, "light");
    }
    // trocar de aba não joga para o login, e o pedido da fila segue como estava (nem enviado nem «Para conferir»)
    if (noCelular(page)) await irDentroDoApp(page, "/campo/rascunhos");
    else await abaDoCampo(page, "/campo/rascunhos").click();
    await expect(estado(nomes[0]!)).toHaveText("Na fila");
    await expect(aviso()).toBeVisible();
    expect(await orcamentos(0)).toBe(0);
    await abrirPedidoDoCampo(page);
    await aviso().getByRole("button", { name: "Entrar novamente" }).click();
    await expect(page).toHaveURL(/\/login$/);

    await entrar(page, emails("ana"), { aguardarSaida: true });
    await expect(page).toHaveURL(/\/campo\/pedido$/);
    await expect(clienteDoPedido(page)).toContainText(nomes[1]!);
    // a fila sobe sozinha e a folha do resultado abre por cima do pedido (como em toda volta de sinal): confere e fecha
    await expect(page.getByTestId("campo-sincronia-enviado")).toHaveCount(1, { timeout: 30_000 });
    await expect(page.getByTestId("campo-sincronia-enviado")).toContainText(nomes[0]!);
    expect(await orcamentos(0)).toBe(1);
    await page.getByTestId("campo-sincronia-fechar").click();
    await expect(page.getByTestId("campo-sincronia")).toHaveCount(0);
    await pagarERevisar(page, nomes[1]!);
    await botaoEnviar(page).click();
    await expect.poll(() => orcamentos(1), { timeout: 30_000 }).toBe(1);
    await page.goto("/campo/rascunhos"); // carga nova: nada fica na fila e nada sobe de novo
    await expect(page.getByTestId("campo-rascunho")).toHaveCount(0);
    await expect(contadorDaFila(page)).toHaveCount(0);
    expect(await orcamentos(0)).toBe(1);
  });

  test("outra pessoa que entra não vê nem envia a fila; a dona envia quando volta", async () => {
    test.setTimeout(TEMPO.fluxoLongo); // duas pessoas entrando no mesmo aparelho
    await filaSemSinal(2);
    await sessaoAcabaEOSinalVolta();
    await aviso().getByRole("button", { name: "Entrar novamente" }).click();
    await expect(page).toHaveURL(/\/login$/);

    await entrar(page, emails("bruno"), { aguardarSaida: true });
    await page.goto("/campo/rascunhos");
    await expect.poll(async () => JSON.stringify(await guardado(page, "catalogo")), { timeout: 30_000 }).toContain(item); // o motor de Bruno já rodou
    await expect(page.getByTestId("campo-rascunho")).toHaveCount(0);
    await expect(contadorDaFila(page)).toHaveCount(0);
    expect(await orcamentos(2)).toBe(0);

    await entrar(page, emails("ana"), { aguardarSaida: true });
    await page.goto("/campo/rascunhos");
    await expect.poll(() => orcamentos(2), { timeout: 30_000 }).toBe(1);
  });

  test("outra empresa entra na segunda aba depois do aviso: nada sai nem é gravado nela, e a fila sobe uma vez", async () => {
    test.setTimeout(TEMPO.fluxoLongo); // duas abas, duas empresas e um login
    await filaSemSinal(3);
    await adicionarAoPedido(page, item);
    await clienteDoCache(page, nomes[4]!);
    await sessaoAcabaEOSinalVolta();
    const aba = await outraAbaEntraNaB();

    await fecharSincronia();
    // no celular o «Atualizar» fica no alto do catálogo, não nas telas do pedido
    if (noCelular(page)) await irDentroDoApp(page, "/campo");
    await page.getByTestId("campo-atualizar").click();
    await expect(page.getByText("Entre novamente para atualizar")).toBeVisible();
    // sem recarregar: a segunda aba trocou o cookie, e uma carga nova abriria a outra empresa
    if (noCelular(page)) await irDentroDoApp(page, "/campo/pedido");
    await pagarERevisar(page, nomes[4]!);
    await Promise.all([page.waitForResponse((r) => r.url().includes("/v1/") && r.status() === 401), botaoEnviar(page).click()]);
    await expect(aviso()).toBeVisible();
    await nadaNaB();
    expect(await orcamentos(3)).toBe(0);
    expect(await orcamentos(4)).toBe(0);

    await anaEntraNoFormulario();
    await expect.poll(() => orcamentos(3), { timeout: 30_000 }).toBe(1);
    await page.goto("/campo/rascunhos"); // carga nova: nada sobe de novo
    await expect(contadorDaFila(page)).toHaveCount(0);
    expect(await orcamentos(3)).toBe(1);
    await nadaNaB();
    await aba.close();
  });

  test("outra empresa entra na segunda aba antes de esta ver o 401: o token dela não é usado aqui", async () => {
    test.setTimeout(TEMPO.fluxoLongo); // duas abas, duas empresas e um login
    await filaSemSinal(5);
    await page.route("**/v1/**", (r) => r.abort()); // o sinal volta para a outra aba antes de esta conseguir falar com o servidor
    await ctx.setOffline(false);
    const aba = await outraAbaEntraNaB();
    await page.unroute("**/v1/**");
    await expect(async () => {
      if (!(await aviso().isVisible())) await page.getByTestId("campo-atualizar").click({ timeout: 2_000 });
      await expect(aviso()).toBeVisible({ timeout: 3_000 });
    }).toPass({ timeout: 90_000 });
    await nadaNaB();
    expect(await orcamentos(5)).toBe(0);
    await fecharSincronia();

    await anaEntraNoFormulario();
    await expect.poll(() => orcamentos(5), { timeout: 60_000 }).toBe(1);
    await page.goto("/campo/rascunhos");
    await expect(contadorDaFila(page)).toHaveCount(0);
    expect(await orcamentos(5)).toBe(1);
    await nadaNaB();
    await aba.close();
  });

  test("sair com o aviso na tela e tocar em «Voltar» mostra o login, sem ficar carregando", async () => {
    test.setTimeout(TEMPO.fluxoLongo); // recarga sem sinal, saída e volta
    await page.goto("/campo");
    await expect.poll(async () => JSON.stringify(await guardado(page, "catalogo")), { timeout: 30_000 }).toContain(item);
    await ctx.setOffline(true);
    await page.reload();
    await expect(barraDoCampo(page)).toBeVisible();
    await sessaoAcabaEOSinalVolta();
    await fecharSincronia();
    await sairDoCampo(page);
    const confirmar = page.getByRole("dialog", { name: (await ehCelular(page)) ? "Sair da conta?" : "Sair do Modo vendedor?" }); // sobrou pedido de um teste anterior: fica no aparelho
    await expect(confirmar.or(page.getByLabel("E-mail"))).toBeVisible();
    if (await confirmar.isVisible()) await confirmar.getByRole("button", { name: "Sair", exact: true }).click();
    await expect(page).toHaveURL(/\/login$/);
    await page.goBack();
    await expect(page).toHaveURL(/\/login$/);
    await expect(page.getByLabel("E-mail")).toBeVisible();
  });

  // recusa que NÃO mata a sessão (rede não permitida): «Sair» tem de encerrá-la no servidor, senão ela volta sozinha quando a regra passar
  test("sair com a rede recusada encerra a sessão no servidor e guarda o pedido não enviado", async () => {
    test.setTimeout(TEMPO.fluxoLongo); // recarga sem sinal, saída e novo login
    await entrar(page, emails("ana"), { aguardarSaida: true });
    await filaSemSinal(6);
    const ana = ((await sessao.get("/funcionarios?q=Ana")) as { items: { id: string }[] }).items[0]!.id;
    const ficha = (await sessao.get(`/funcionarios/${ana}`)) as { nome: string; email: string; lojas: string[]; acesso: { grupo_id: string } };
    const redes = (ips: string[]) => sessao.put(`/funcionarios/${ana}`, { nome: ficha.nome, email: ficha.email, lojas: ficha.lojas, acesso: { permitir: true, grupo_id: ficha.acesso.grupo_id }, ips });
    const cookie = (await ctx.cookies()).find((c) => c.name === "nitrous_refresh")!.value;
    await redes(["192.0.2.1"]);
    await ctx.setOffline(false);
    await expect(aviso()).toBeVisible({ timeout: 30_000 });
    await fecharSincronia();
    await sairDoCampo(page);
    const confirmar = page.getByRole("dialog", { name: (await ehCelular(page)) ? "Sair da conta?" : "Sair do Modo vendedor?" });
    await expect(confirmar).toContainText("neste aparelho. Quando o mesmo usuário entrar");
    await confirmar.getByRole("button", { name: "Sair", exact: true }).click();
    await expect(page).toHaveURL(/\/login$/);
    await redes([]); // a regra passou: o token de antes não pode valer
    const volta = await api.post("/v1/auth/refresh?modo=token", { data: { refresh_token: cookie } });
    expect(volta.status(), await volta.text()).toBe(401);
    expect(await orcamentos(6)).toBe(0);
    await entrar(page, emails("ana"), { aguardarSaida: true });
    await page.goto("/campo/rascunhos");
    await expect.poll(() => orcamentos(6), { timeout: 30_000 }).toBe(1);
  });

  // CAMPO-02: o pedido que só tem o cliente não pode sumir quando o app é fechado antes de entrar de novo
  test("pedido só com o cliente fica no aparelho quando o app é fechado antes de entrar de novo", async () => {
    test.setTimeout(TEMPO.fluxoLongo); // recarga sem sinal, app fechado e novo login
    await entrar(page, emails("ana"), { aguardarSaida: true });
    await page.goto("/campo");
    await expect.poll(async () => JSON.stringify(await guardado(page, "clientes")), { timeout: 30_000 }).toContain(nomes[7]!);
    await ctx.setOffline(true);
    await page.reload();
    await clienteDoCache(page, nomes[7]!);
    await sessaoAcabaEOSinalVolta();
    await page.close(); // sem tocar em «Entrar de novo»
    page = await ctx.newPage();
    await entrar(page, emails("ana"), { aguardarSaida: true });
    await page.goto("/campo/pedido");
    await expect(clienteDoPedido(page)).toContainText(nomes[7]!);
  });

  test("a apresentação ao cliente também avisa que a sessão terminou", async () => {
    test.setTimeout(TEMPO.fluxoLongo); // recarga sem sinal e novo login
    await page.goto("/campo/cliente");
    await expect.poll(async () => JSON.stringify(await guardado(page, "catalogo")), { timeout: 30_000 }).toContain(item);
    await ctx.setOffline(true);
    await page.reload();
    await expect(page.getByTestId("campo-apresentacao")).toBeVisible();
    const refresh = (await ctx.cookies()).find((c) => c.name === "nitrous_refresh")!.value;
    expect((await api.post("/v1/auth/logout?modo=token", { data: { refresh_token: refresh } })).ok()).toBeTruthy();
    await ctx.setOffline(false);
    await expect(aviso()).toBeVisible({ timeout: 30_000 });
    await expect(aviso()).not.toContainText("pedidos"); // quem olha a tela é o cliente
    await expect(page.getByTestId("campo-apresentacao")).toBeVisible();
    if (toque) {
      for (const tema of ["light", "dark"]) {
        await aplicarTema(page, tema);
        await verificaLayout(page, { navegacao: ".cp-strip, .cp-strip .btn, .cp-apr-top" });
      }
      await aplicarTema(page, "light");
    }
    await aviso().getByRole("button", { name: "Entrar novamente" }).click();
    await expect(page).toHaveURL(/\/login$/);
    await expect(page.getByLabel("E-mail")).toBeVisible(); // fica no login, sem voltar sozinho para a apresentação
    await page.getByRole("link", { name: "Esqueci a senha" }).click(); // tela pública: abre mesmo com a apresentação travada
    await expect(page).toHaveURL(/\/esqueci-senha$/);
    await page.getByRole("link", { name: "Voltar para entrar" }).click();
    await expect(page).toHaveURL(/\/login$/);
    // o endereço muda antes da tela: sem esperar, o e-mail iria para o campo de «Esqueci a senha», que também tem «E-mail»
    await expect(page.getByRole("heading", { name: "Entre na sua empresa", level: 1 })).toBeVisible();
    // quem entra com a apresentação travada volta para ela, e o «voltar» continua sem sair
    await page.getByLabel("E-mail").fill(emails("ana"));
    await page.getByLabel("Senha").fill(SENHA);
    await page.getByRole("button", { name: "Entrar" }).click();
    await expect(page).toHaveURL(/\/campo\/cliente$/);
    for (let i = 0; i < 3; i++) {
      await page.goBack().catch(() => undefined);
      await assentar(page);
      await expect(page).toHaveURL(/\/campo\/cliente$/);
    }
    // página recém-carregada: a sessão ainda não foi renovada, e o «Esqueci a senha» não pode abrir para quem já entrou
    await page.goto("/esqueci-senha");
    await expect(page).toHaveURL(/\/campo\/cliente$/);
    await expect(page.getByTestId("campo-apresentacao")).toBeVisible();
  });
});
