import { expect, request as playwrightRequest, test, type APIRequestContext, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout, aplicarTema } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { adicionarAoPedido, cartaoRascunho, clienteDoCache, guardado, pagarERevisar } from "./helpers/pedido-passos";
import { emailsUnicos, cadastrarEmpresa, apiLogada, SENHA, entrar } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// SESSAO-CAMPO-2: o campo aberto sem sinal tem a sessão recusada quando o sinal volta. A tela avisa e oferece entrar de novo, sem perder o
// pedido em andamento; a fila só sobe quando a mesma pessoa entra, e uma vez só. Precisa do build de produção (E2E_PWA_URL).

const PWA = process.env.E2E_PWA_URL;
const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cp-strip, .cp-strip .btn" };

test.describe.serial("Modo vendedor: sessão encerrada com o campo aberto sem sinal", () => {
  test.skip(!PWA, "defina E2E_PWA_URL (build de produção servido por vite preview)");
  let ctx: BrowserContext;
  let page: Page;
  let api: APIRequestContext;
  let toque = false;
  let sessao: Awaited<ReturnType<typeof apiLogada>>;
  let emails: ReturnType<typeof emailsUnicos>;
  const item = `Sal Sessão ${run}`;
  const nomes = [`Cliente Fila ${run}`, `Cliente Andamento ${run}`, `Cliente Outra Pessoa ${run}`];
  const ids: string[] = [];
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
    await ctx.clearCookies();
    await entrar(page, emails("ana"), { aguardarSaida: true });
  });

  test.afterAll(async () => {
    await ctx?.close();
    await api?.dispose();
  });

  /** Abre o campo com sinal, guarda catálogo e clientes, e passa a trabalhar sem sinal com um pedido na fila. */
  async function filaSemSinal(i: number) {
    await page.goto("/campo");
    await expect.poll(async () => JSON.stringify(await guardado(page, "clientes")), { timeout: 30_000 }).toContain(nomes[i]!);
    await expect.poll(async () => JSON.stringify(await guardado(page, "catalogo")), { timeout: 30_000 }).toContain(item);
    await ctx.setOffline(true);
    await page.reload(); // aberto sem sinal
    await adicionarAoPedido(page, item);
    await clienteDoCache(page, nomes[i]!);
    await pagarERevisar(page, nomes[i]!);
    await page.getByTestId("campo-enviar").click();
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
    await expect(aviso()).toContainText("Os pedidos guardados neste aparelho ficam");
    await expect(page.getByTestId("campo-sem-sinal")).toHaveCount(0);
  }

  test("avisa, guarda o pedido em andamento, volta a ele depois do login e envia a fila uma vez", async () => {
    test.setTimeout(TEMPO.fluxoLongo); // várias telas, recargas sem sinal, dois temas e um login
    await filaSemSinal(0);
    await adicionarAoPedido(page, item);
    await clienteDoCache(page, nomes[1]!); // o pedido que está sendo montado
    await sessaoAcabaEOSinalVolta();
    await expect(page).toHaveURL(/\/campo\/pedido$/);
    await expect(page.getByTestId("campo-cliente-card")).toContainText(nomes[1]!);
    if (toque) {
      for (const tema of ["light", "dark"]) {
        await aplicarTema(page, tema);
        await verificaLayout(page, LAYOUT);
      }
      await aplicarTema(page, "light");
    }
    // trocar de aba não joga para o login, e o pedido da fila segue como estava (nem enviado nem «Para conferir»)
    await page.locator('.cp-fbar a[href="/campo/rascunhos"]').click();
    await expect(estado(nomes[0]!)).toHaveText("Na fila");
    await expect(aviso()).toBeVisible();
    expect(await orcamentos(0)).toBe(0);
    await page.getByTestId("campo-barra-pedido").click();
    await aviso().getByRole("button", { name: "Entrar de novo" }).click();
    await expect(page).toHaveURL(/\/login$/);

    await entrar(page, emails("ana"), { aguardarSaida: true });
    await expect(page).toHaveURL(/\/campo\/pedido$/);
    await expect(page.getByTestId("campo-cliente-card")).toContainText(nomes[1]!);
    // a fila sobe sozinha e a folha do resultado abre por cima do pedido (como em toda volta de sinal): confere e fecha
    await expect(page.getByTestId("campo-sincronia-enviado")).toHaveCount(1, { timeout: 30_000 });
    await expect(page.getByTestId("campo-sincronia-enviado")).toContainText(nomes[0]!);
    expect(await orcamentos(0)).toBe(1);
    await page.getByTestId("campo-sincronia-fechar").click();
    await expect(page.getByTestId("campo-sincronia")).toHaveCount(0);
    await pagarERevisar(page, nomes[1]!);
    await page.getByTestId("campo-enviar").click();
    await expect.poll(() => orcamentos(1), { timeout: 30_000 }).toBe(1);
    await page.goto("/campo/rascunhos"); // carga nova: nada fica na fila e nada sobe de novo
    await expect(page.getByTestId("campo-rascunho")).toHaveCount(0);
    await expect(page.getByTestId("campo-aba-contador")).toHaveCount(0);
    expect(await orcamentos(0)).toBe(1);
  });

  test("outra pessoa que entra não vê nem envia a fila; a dona envia quando volta", async () => {
    test.setTimeout(TEMPO.fluxoLongo); // duas pessoas entrando no mesmo aparelho
    await filaSemSinal(2);
    await sessaoAcabaEOSinalVolta();
    await aviso().getByRole("button", { name: "Entrar de novo" }).click();
    await expect(page).toHaveURL(/\/login$/);

    await entrar(page, emails("bruno"), { aguardarSaida: true });
    await page.goto("/campo/rascunhos");
    await expect.poll(async () => JSON.stringify(await guardado(page, "catalogo")), { timeout: 30_000 }).toContain(item); // o motor de Bruno já rodou
    await expect(page.getByTestId("campo-rascunho")).toHaveCount(0);
    await expect(page.getByTestId("campo-aba-contador")).toHaveCount(0);
    expect(await orcamentos(2)).toBe(0);

    await entrar(page, emails("ana"), { aguardarSaida: true });
    await page.goto("/campo/rascunhos");
    await expect.poll(() => orcamentos(2), { timeout: 30_000 }).toBe(1);
  });
});
