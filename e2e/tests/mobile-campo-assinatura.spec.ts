import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { cartaoRascunho, linhaCat, montarPedido, semCusto } from "./helpers/pedido-passos";
import { entrar, emailsUnicos, cadastrarEmpresa, apiLogada, SENHA } from "./helpers/empresa";
import { arrastar } from "./helpers/toque";
import { hoje } from "./datas";
import { respostaProblema } from "./helpers/falhar-rota";

// VC-07: assinatura do cliente na tela do vendedor. Quadro (canvas) com toque e mouse, «Assinar e salvar», localização opcional
// (concedida e negada), reabrir, editar invalida («documento alterado»), envio sobe a assinatura ao orçamento (aceite presencial
// do V-03) e uma falha de rede no envio da assinatura é refeita sozinha. O vendedor nunca vê custo.

const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cp-acoes3 .btn, .cp-rasc-env, .cp-rasc-corpo, .assin-rodape .btn, .assin-limpar, .cp-cta-sheet" };

const folhaAssin = (p: Page) => p.getByRole("dialog", { name: "Assinatura do cliente" });

test.describe.serial("Modo vendedor: assinatura (VC-07)", () => {
  let ctx: BrowserContext;
  let page: Page;
  let toque = false;
  let sufixo = "";
  let H: Record<string, string> = {};
  let emails: ReturnType<typeof emailsUnicos>; // criado no beforeAll: o describe roda uma vez por arquivo e os perfis o compartilham
  const admin = () => emails("admin");
  const vendedor = () => emails("vend");
  const arroz = `Arroz VC07 ${run}`;
  const cA = `Cliente A VC07 ${run}`;
  const cB = `Cliente B VC07 ${run}`;
  const cC = `Cliente C VC07 ${run}`;
  const cD = `Cliente D VC07 ${run}`;
  const ids: Record<string, string> = {};

  /** Desenha um traço dentro do quadro: toque de verdade (CDP) nos perfis de toque, mouse no computador. */
  const assinar = async () => {
    const quadro = page.getByTestId("assinatura-canvas");
    await expect(quadro).toBeVisible();
    // a gaveta ainda desliza (sheet-in, 180 ms) quando o quadro aparece: sem esperar a posição assentar, em máquina carregada o traço cai fora do quadro e «Confirmar» nunca habilita
    // sem depender de duas leituras seguidas parecerem iguais (com a máquina carregada o quadro pode não ter avançado entre elas):
    // espera as animações finitas da página terminarem e dois quadros de pintura
    await page.evaluate(async () => {
      await Promise.all(document.getAnimations().filter((a) => a.effect?.getTiming().iterations !== Infinity).map((a) => a.finished.catch(() => undefined)));
      await new Promise<void>((ok) => requestAnimationFrame(() => requestAnimationFrame(() => ok())));
    });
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

  // O aparelho que ainda vai perguntar da localização mostra a tela de explicação; quem já negou vai direto ao quadro. Aqui nenhum dos dois muda o que se prova (assina sem localização).
  const abrirQuadroSemLocalizacao = async () => {
    const quadro = page.getByTestId("assinatura-quadro");
    const sem = page.getByTestId("assinatura-sem-localizacao");
    await expect(quadro.or(sem)).toBeVisible();
    if (await sem.isVisible()) await sem.click();
    await expect(quadro).toBeVisible();
  };

  const orcamentoDe = async (clienteId: string) => {
    const r = await page.request.get(`/v1/orcamentos?cliente_id=${clienteId}&per_page=50`, { headers: H });
    expect(r.ok(), await r.text()).toBeTruthy();
    const itens = ((await r.json()) as { items: { id: string }[] }).items;
    if (!itens.length) return null;
    const d = await page.request.get(`/v1/orcamentos/${itens[0]!.id}`, { headers: H });
    return { id: itens[0]!.id, doc: (await d.json()) as { assinatura: Record<string, unknown> } };
  };

  test.beforeAll(async ({ browser }, testInfo) => {
    toque = perfil(testInfo).toque;
    sufixo = testInfo.project.name;
    emails = emailsUnicos("assin", testInfo);
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `Assinatura ${run} ${sufixo}`, admin(), { nome: "Admin Assinatura" });

    const { cabecalho, post } = await apiLogada(page.request, admin());
    H = cabecalho;
    const lojaId = (await (await page.request.get("/v1/lojas", { headers: H })).json())[0].id;
    const tabelas = (await (await page.request.get("/v1/tabelas-preco", { headers: H })).json()) as { id: string; padrao: boolean }[];
    const tabela = tabelas.find((t) => t.padrao)!.id;
    ids[arroz] = (await post("/produtos", { nome: arroz, custo: "6,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "500" }] })).id;
    for (const [i, nome] of [cA, cB, cC, cD].entries()) ids[nome] = (await post("/clientes", { tipo_pessoa: "PF", nome, documento: ["52998224725", "12345678909", "11144477735", "86288366757"][i] })).id;
    const grupos = (await (await page.request.get("/v1/grupos-acesso", { headers: H })).json()) as { id: string; nome: string }[];
    await post("/funcionarios", { nome: "Paulo Assinatura", email: vendedor(), lojas: [lojaId], acesso: { permitir: true, grupo_id: grupos.find((g) => g.nome === "Vendedor")!.id, senha: SENHA } });
    await ctx.clearCookies();
    await entrar(page, vendedor(), { aguardarSaida: true });
  });

  test.afterAll(async () => {
    await ctx?.close();
  });

  test("localização negada: explica antes, assina sem localização e o rascunho fica Assinado", async () => {
    await montarPedido(page, cA, arroz);
    await expect(page.getByTestId("campo-assinar")).toHaveText("Assinar e salvar");
    await page.getByTestId("campo-assinar").click();
    // o aparelho ainda vai perguntar: a tela explica antes
    await expect(page.getByTestId("assinatura-permissao")).toBeVisible();
    await expect(folhaAssin(page)).toContainText("Registrar onde a venda foi feita?");
    await semCusto(page);
    if (toque) await verificaLayout(page, LAYOUT);
    // o navegador de teste nega a permissão: a venda não é barrada
    await page.getByTestId("assinatura-permitir").click();
    await expect(page.getByTestId("assinatura-quadro")).toBeVisible();
    await expect(page.getByTestId("assinatura-gps")).toContainText("Sem localização");
    await expect(folhaAssin(page)).toContainText(cA);

    // sem traço não confirma; um toque solto não vale; limpar zera
    const confirmar = page.getByTestId("assinatura-confirmar");
    await expect(confirmar).toBeDisabled();
    await expect(page.getByTestId("assinatura-canvas")).toHaveAttribute("data-vazio", "true");
    await assinar();
    await expect(confirmar).toBeEnabled();
    await expect(page.getByTestId("assinatura-canvas")).toHaveAttribute("data-vazio", "false");
    if (toque) await verificaLayout(page, LAYOUT);
    await page.getByTestId("assinatura-limpar").click();
    await expect(confirmar).toBeDisabled();
    await expect(page.getByTestId("assinatura-canvas")).toHaveAttribute("data-vazio", "true");
    await assinar();
    await confirmar.click();

    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
    const c = cartaoRascunho(page, cA);
    await expect(c.getByTestId("campo-rascunho-estado")).toHaveText("Assinado");
    await expect(c.getByTestId("campo-rascunho-assinado")).toHaveText("Assinado");
    await expect(page.getByTestId("campo-aviso-assinados")).toContainText("1 assinado e ainda não enviado");
    await semCusto(page);
    if (toque) await verificaLayout(page, LAYOUT);

    // sobrevive a recarregar; a folha diz que não some sozinho e que ficou sem localização
    await page.reload();
    await expect(cartaoRascunho(page, cA).getByTestId("campo-rascunho-estado")).toHaveText("Assinado");
    await cartaoRascunho(page, cA).getByRole("button", { name: /Abrir rascunho/ }).click();
    const folha = page.getByTestId("campo-rascunho-folha");
    await expect(folha).toContainText("assinado · sem localização");
    await expect(folha).toContainText("não some sozinho");
    if (toque) await verificaLayout(page, LAYOUT);
  });

  test("reabrir não pede assinar; editar invalida («documento alterado») e assinar de novo, com localização, vale", async () => {
    await page.getByTestId("campo-folha-continuar").click();
    await expect(page).toHaveURL(/\/campo\/revisar$/);
    await expect(page.getByTestId("campo-assinado")).toContainText("Assinado pelo cliente");
    await expect(page.getByTestId("campo-assinatura-alterada")).toHaveCount(0);
    await expect(page.getByTestId("campo-assinar")).toHaveText("Assinar de novo");

    // editar: soma mais um item
    await page.goto("/campo");
    await page.getByRole("searchbox", { name: "Buscar produto" }).fill(arroz);
    await linhaCat(page, arroz).getByRole("button", { name: `Mais ${arroz}` }).click();
    // espera o pedido registrar a 2ª unidade antes de recarregar (o rascunho local grava com atraso; no toque o goto vinha antes)
    await expect(page.getByRole("link", { name: "Pedido em andamento" })).toContainText("2 un");
    await page.goto("/campo/revisar");
    await expect(page.getByTestId("campo-assinatura-alterada")).toContainText("Documento alterado, assinar de novo");
    await expect(page.getByTestId("campo-assinado")).toHaveCount(0);
    await expect(page.getByTestId("campo-assinar")).toHaveText("Assinar e salvar");
    await page.getByTestId("campo-salvar").click();
    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
    const c = cartaoRascunho(page, cA);
    await expect(c.getByTestId("campo-rascunho-estado")).toHaveText("Assinar de novo");
    await expect(c.getByTestId("campo-rascunho-alterado")).toContainText("Documento alterado");
    // sem assinatura que valha, o rascunho volta a ter validade
    await c.getByRole("button", { name: /Abrir rascunho/ }).click();
    await expect(page.getByTestId("campo-rascunho-folha")).toContainText("Some em 30 dias");
    await expect(page.getByTestId("campo-rascunho-folha")).toContainText("documento alterado, assinar de novo");
    await expect(page.getByTestId("campo-aviso-assinados")).toHaveCount(0);

    // assina de novo, agora com a localização concedida
    const origin = new URL(page.url()).origin;
    await ctx.grantPermissions(["geolocation"], { origin });
    await ctx.setGeolocation({ latitude: -12.2664, longitude: -38.9663, accuracy: 12 });
    await page.getByTestId("campo-folha-continuar").click();
    await expect(page.getByTestId("campo-assinar")).toHaveText("Assinar e salvar");
    await page.getByTestId("campo-assinar").click();
    await expect(page.getByTestId("assinatura-quadro")).toBeVisible(); // já concedida: sem a tela de explicação
    await expect(page.getByTestId("assinatura-gps")).toContainText("Localização registrada");
    await expect(page.getByTestId("assinatura-gps")).toContainText("±12 m");
    if (toque) await verificaLayout(page, LAYOUT);
    await assinar();
    await page.getByTestId("assinatura-confirmar").click();
    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
    await expect(cartaoRascunho(page, cA).getByTestId("campo-rascunho-assinado")).toHaveText("Assinado · localização gravada");
    await expect(page.getByTestId("campo-aviso-assinados")).toBeVisible();
  });

  test("enviar sobe a assinatura ao orçamento como aceite presencial, com o hash e a localização", async () => {
    expect(await orcamentoDe(ids[cA])).toBeNull();
    await cartaoRascunho(page, cA).getByTestId("campo-rascunho-enviar").click();
    await expect(cartaoRascunho(page, cA)).toHaveCount(0);
    await page.getByRole("tab", { name: /No sistema/ }).click();
    await expect(page.getByTestId("campo-no-sistema").filter({ hasText: cA })).toHaveCount(1);
    await expect(page.getByTestId("campo-aviso-assinados")).toHaveCount(0);
    const o = (await orcamentoDe(ids[cA]))!;
    expect(o.doc.assinatura).toMatchObject({ estado: "assinado", tipo: "presencial", tem_imagem: true, nome: cA });
    expect(String(o.doc.assinatura.hash)).toHaveLength(64);
    expect(o.doc.assinatura.hash).toBe(o.doc.assinatura.hash_atual);
    expect(Number(o.doc.assinatura.lat)).toBeCloseTo(-12.2664, 3);
    expect(Number(o.doc.assinatura.lng)).toBeCloseTo(-38.9663, 3);
    const img = await page.request.get(`/v1/orcamentos/${o.id}/assinatura-presencial/imagem`, { headers: H });
    expect(img.status()).toBe(200);
    expect(img.headers()["content-type"]).toBe("image/png");
    expect((await img.body()).subarray(1, 4).toString()).toBe("PNG");
    await semCusto(page);
    if (toque) await verificaLayout(page, LAYOUT);
  });

  test("falha de rede ao subir a assinatura: o orçamento fica no sistema e a assinatura sobe sozinha depois", async () => {
    await ctx.clearPermissions();
    await montarPedido(page, cB, arroz);
    await page.getByTestId("campo-assinar").click();
    // permissão já negada antes: nem pergunta de novo, vai direto ao quadro e avisa que ficou sem localização
    await abrirQuadroSemLocalizacao();
    await expect(page.getByTestId("assinatura-gps")).toContainText("Sem localização");
    await assinar();
    await page.getByTestId("assinatura-confirmar").click();
    await expect(cartaoRascunho(page, cB).getByTestId("campo-rascunho-estado")).toHaveText("Assinado");

    // o pedido sobe, mas a rota da assinatura cai
    await page.route("**/v1/orcamentos/*/assinatura-presencial", (r) => r.abort());
    await cartaoRascunho(page, cB).getByTestId("campo-rascunho-enviar").click();
    await expect(cartaoRascunho(page, cB)).toHaveCount(0);
    await page.getByRole("tab", { name: /No sistema/ }).click();
    await expect(page.getByTestId("campo-no-sistema").filter({ hasText: cB })).toHaveCount(1);
    const sem = (await orcamentoDe(ids[cB]))!;
    expect(sem.doc.assinatura).toMatchObject({ estado: "nao_exigida", tem_imagem: false });
    await page.unroute("**/v1/orcamentos/*/assinatura-presencial");

    // ao reabrir a lista com sinal, a assinatura guardada no aparelho sobe
    await page.reload();
    await expect.poll(async () => (await orcamentoDe(ids[cB]))!.doc.assinatura.estado, { timeout: 15_000 }).toBe("assinado");
    const o = (await orcamentoDe(ids[cB]))!;
    expect(o.doc.assinatura).toMatchObject({ tipo: "presencial", tem_imagem: true });
    expect(o.doc.assinatura.lat).toBeNull();
  });

  test("orçamento alterado entre a criação e a assinatura: o sistema recusa (409), nada é gravado e «Assinar de novo» vale o documento de agora", async () => {
    await montarPedido(page, cC, arroz);
    await page.getByTestId("campo-assinar").click();
    await abrirQuadroSemLocalizacao();
    await assinar();
    await page.getByTestId("assinatura-confirmar").click();
    await expect(cartaoRascunho(page, cC).getByTestId("campo-rascunho-estado")).toHaveText("Assinado");

    // o pedido sobe e, antes de a assinatura chegar, outra pessoa muda o orçamento no sistema
    let mudou = false;
    await page.route("**/v1/orcamentos/*/assinatura-presencial", async (rota) => {
      if (!mudou && rota.request().method() === "POST") {
        mudou = true;
        const id = rota.request().url().match(/orcamentos\/([^/]+)\//)![1]!;
        const r = await page.request.put(`/v1/orcamentos/${id}`, { headers: H, data: { cliente_id: ids[cC], data: hoje(), itens: [{ item_id: ids[arroz], quantidade: "9" }] } });
        expect(r.ok(), await r.text()).toBeTruthy();
      }
      await rota.continue();
    });
    await cartaoRascunho(page, cC).getByTestId("campo-rascunho-enviar").click();
    await expect(cartaoRascunho(page, cC)).toHaveCount(0);
    await page.unroute("**/v1/orcamentos/*/assinatura-presencial");
    expect(mudou).toBe(true);
    const sem = (await orcamentoDe(ids[cC]))!;
    expect(sem.doc.assinatura).toMatchObject({ estado: "nao_exigida", tem_imagem: false, tipo: "" }); // o 409 não gravou assinatura de um documento que o cliente não viu

    // a lista avisa e oferece assinar de novo, mostrando o total de agora
    await page.getByRole("tab", { name: /No sistema/ }).click();
    const refazer = page.getByTestId("campo-assinaturas-refazer");
    await expect(refazer).toContainText("mudou depois que o cliente assinou");
    if (toque) await verificaLayout(page, LAYOUT);
    await refazer.getByTestId("campo-assinar-de-novo").click();
    await abrirQuadroSemLocalizacao();
    await expect(folhaAssin(page)).toContainText("90,00");
    await assinar();
    await page.getByTestId("assinatura-confirmar").click();
    await expect(refazer).toHaveCount(0);
    const o = (await orcamentoDe(ids[cC]))!;
    expect(o.doc.assinatura).toMatchObject({ estado: "assinado", tipo: "presencial", tem_imagem: true });
    expect(o.doc.assinatura.hash).toBe(o.doc.assinatura.hash_atual);
  });

  test("o sistema estourou o prazo (408) ao subir a assinatura: não vira «orçamento alterado» e sobe sozinha depois (DUP-86)", async () => {
    await montarPedido(page, cD, arroz);
    await page.getByTestId("campo-assinar").click();
    await abrirQuadroSemLocalizacao();
    await assinar();
    await page.getByTestId("assinatura-confirmar").click();
    await expect(cartaoRascunho(page, cD).getByTestId("campo-rascunho-estado")).toHaveText("Assinado");

    // o pedido sobe; a assinatura recebe 408 (ninguém processou): é falha passageira, não documento mudado
    const rota = "**/v1/orcamentos/*/assinatura-presencial";
    await page.route(rota, (r) =>
      r.request().method() === "POST"
        ? r.fulfill(respostaProblema(408, "Request Timeout", { detail: "Prazo estourado" }))
        : r.continue(),
    );
    await cartaoRascunho(page, cD).getByTestId("campo-rascunho-enviar").click();
    await expect(cartaoRascunho(page, cD)).toHaveCount(0);
    await page.getByRole("tab", { name: /No sistema/ }).click();
    await expect(page.getByTestId("campo-no-sistema").filter({ hasText: cD })).toHaveCount(1);
    await expect(page.getByTestId("campo-assinaturas-refazer")).toHaveCount(0);
    const sem = (await orcamentoDe(ids[cD]))!;
    expect(sem.doc.assinatura).toMatchObject({ estado: "nao_exigida", tem_imagem: false });
    await page.unroute(rota);

    // ao reabrir a lista com sinal, a assinatura guardada no aparelho sobe
    await page.reload();
    await expect.poll(async () => (await orcamentoDe(ids[cD]))!.doc.assinatura.estado, { timeout: 15_000 }).toBe("assinado");
    await expect(page.getByTestId("campo-assinaturas-refazer")).toHaveCount(0);
  });
});
