import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { abrirAbaDosPedidos, esperarContagemDeRascunhos, adicionarAoPedido, botaoEnviar, cartaoRascunho, ctaDoPasso, esperarPedidoGuardado, montarPedido, noCelular, revisarCelular, salvarDaRevisao, semCusto, totalDoPedido } from "./helpers/pedido-passos";
import { hashDocumento } from "../../apps/web/src/pages/campo/hash";
import { entrar, emailsUnicos, cadastrarEmpresa, apiLogada, SENHA } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { ehCelular, esperarPedidoVazio } from "./helpers/navegacao";

// VC-06: rascunhos e envio do Modo vendedor. Salvar no aparelho (IndexedDB) e reabrir; «Rascunhos × No sistema»; «Enviar ao
// sistema» com Idempotency-Key = id do rascunho (duplo toque nunca duplica); 422 volta aos «pontos para conferir»; lote
// «Enviar N prontos»; validade (assinado nunca some, sem assinatura 30 dias com aviso); sem sinal; cópia ao cliente.

const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-rasc-env, .cp-rasc-corpo, .cp-rasc-ac .btn, .cp-acoes3 .btn, .cp-rasc-lote .btn, .tab, .cp-cta-sheet" };

/** Monta o pedido completo (helper) e confere a frase «<cliente> vai pagar» da revisão. */
async function pedidoProntoComFrase(p: Page, cliente: string, produto: string) {
  await montarPedido(p, cliente, produto);
  await expect(p.getByTestId("campo-frase")).toContainText(`${cliente} vai pagar`);
}

/** Salva o pedido da revisão como rascunho e confere que a lista o mostra. */
async function salvar(p: Page, cliente: string) {
  await salvarDaRevisao(p);
  await expect(p).toHaveURL(/\/campo\/rascunhos$/);
  await expect(cartaoRascunho(p, cliente)).toBeVisible();
}

/** Mexe nos rascunhos guardados no aparelho (IndexedDB) para simular o tempo passando ou uma assinatura (VC-07). */
async function mexerNosGuardados(page: Page, regra: "clonar-vencimentos" | "envelhecer-tudo") {
  // a assinatura do rascunho «assinado» vale para o documento: o hash é o do próprio pedido pronto que será clonado
  const pronto = regra === "clonar-vencimentos" ? await page.evaluate(async () => {
    const db = await new Promise<IDBDatabase>((ok) => {
      const q = indexedDB.open("nitrous-campo");
      q.onsuccess = () => ok(q.result);
    });
    const todos = await new Promise<Record<string, unknown>[]>((ok) => {
      const q = db.transaction("rascunhos").objectStore("rascunhos").getAll();
      q.onsuccess = () => ok(q.result as Record<string, unknown>[]);
    });
    db.close();
    return todos.find((v) => v.estado === "pronto") ?? null;
  }) : null;
  const hash = pronto ? hashDocumento(pronto as unknown as Parameters<typeof hashDocumento>[0]) : "";
  await page.evaluate(async ([r, hash]) => {
    const db = await new Promise<IDBDatabase>((ok, erro) => {
      const q = indexedDB.open("nitrous-campo"); // sem versão: abre a atual (o LX-00a subiu o banco para a versão 2)
      q.onsuccess = () => ok(q.result);
      q.onerror = () => erro(q.error);
    });
    const tx = db.transaction("rascunhos", "readwrite");
    const s = tx.objectStore("rascunhos");
    const todos: { chave: string; v: Record<string, unknown> }[] = [];
    await new Promise<void>((ok) => {
      const c = s.openCursor();
      c.onsuccess = () => {
        const cur = c.result;
        if (!cur) return ok();
        if (String(cur.key).startsWith("rasc:")) todos.push({ chave: String(cur.key), v: cur.value });
        cur.continue();
      };
    });
    const dias = (n: number) => new Date(Date.now() - n * 86_400_000).toISOString();
    if (r === "envelhecer-tudo") for (const t of todos) s.put({ ...t.v, mexido_em: dias(25) }, t.chave);
    if (r === "clonar-vencimentos") {
      const base = todos.find((t) => t.v.estado === "pronto")!; // os já enviados também ficam no aparelho (histórico)
      const pref = base.chave.slice(0, base.chave.lastIndexOf(":") + 1);
      // 25 dias sem assinatura: avisa; 90 dias com assinatura: nunca some; 31 dias sem assinatura: some
      s.put({ ...base.v, id: "campo-aviso", mexido_em: dias(25) }, pref + "campo-aviso");
      s.put({ ...base.v, id: "campo-assinado", mexido_em: dias(90), assinatura: { imagem: "data:image/png;base64,AAAA", em: dias(90), hash } }, pref + "campo-assinado");
      s.put({ ...base.v, id: "campo-vencido", mexido_em: dias(31) }, pref + "campo-vencido");
    }
    await new Promise<void>((ok, erro) => {
      tx.oncomplete = () => ok();
      tx.onerror = () => erro(tx.error);
    });
    db.close();
  }, [regra, hash] as const);
}

test.describe.serial("Modo vendedor: rascunhos e envio (VC-06)", () => {
  let ctx: BrowserContext;
  let page: Page;
  let toque = false;
  let sufixo = "";
  let H: Record<string, string> = {};
  let emails: ReturnType<typeof emailsUnicos>; // criado no beforeAll: o describe roda uma vez por arquivo e os perfis o compartilham
  const admin = () => emails("admin");
  const vendedor = () => emails("vend");
  const arroz = `Arroz VC06 ${run}`;
  const sal = `Sal VC06 ${run}`;
  const cA = `Cliente A VC06 ${run}`;
  const cB = `Cliente B VC06 ${run}`;
  const cC = `Cliente C VC06 ${run}`;
  const cD = `Cliente D VC06 ${run}`;
  const cE = `Cliente E VC06 ${run}`;
  const cF = `Cliente F VC06 ${run}`;
  const ids: Record<string, string> = {};

  /** Orçamentos do cliente no sistema (pela API do dono): o que prova que o envio não duplicou. */
  const orcamentosDe = async (clienteId: string) => {
    const r = await page.request.get(`/v1/orcamentos?cliente_id=${clienteId}&per_page=50`, { headers: H });
    expect(r.ok(), await r.text()).toBeTruthy();
    return ((await r.json()) as { items: unknown[] }).items.length;
  };

  test.beforeAll(async ({ browser }, testInfo) => {
    toque = perfil(testInfo).toque;
    sufixo = testInfo.project.name;
    emails = emailsUnicos("rasc", testInfo);
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `Rascunhos ${run} ${sufixo}`, admin(), { nome: "Admin Rascunhos" });

    const { cabecalho, post } = await apiLogada(page.request, admin());
    H = cabecalho;
    const lojaId = (await (await page.request.get("/v1/lojas", { headers: H })).json())[0].id;
    const tabelas = (await (await page.request.get("/v1/tabelas-preco", { headers: H })).json()) as { id: string; padrao: boolean }[];
    const tabela = tabelas.find((t) => t.padrao)!.id;
    await post("/produtos", { nome: arroz, custo: "6,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "500" }] });
    ids.sal = (await post("/produtos", { nome: sal, custo: "2,00", precos: [{ tabela_id: tabela, valor: "5.00" }], lojas: [{ loja_id: lojaId, atual: "500" }] })).id;
    for (const [i, nome] of [cA, cB, cC, cD, cE, cF].entries()) ids[nome] = (await post("/clientes", { tipo_pessoa: "PF", nome, documento: ["52998224725", "12345678909", "11144477735", "86288366757", "39053344705", "71460238001"][i] })).id;
    const grupos = (await (await page.request.get("/v1/grupos-acesso", { headers: H })).json()) as { id: string; nome: string }[];
    const grupoVend = grupos.find((g) => g.nome === "Vendedor")!.id;
    await post("/funcionarios", { nome: "Paulo Rascunho", email: vendedor(), lojas: [lojaId], acesso: { permitir: true, grupo_id: grupoVend, senha: SENHA } });

    // o vendedor entra no mesmo contexto (a página do dono não é mais usada)
    await ctx.clearCookies();
    await entrar(page, vendedor(), { aguardarSaida: true });
  });

  test.afterAll(async () => {
    await ctx?.close();
  });

  test("salvar rascunho: vai para a lista, sobrevive a recarregar e volta ao pedido ao continuar", async () => {
    await pedidoProntoComFrase(page, cA, arroz);
    const total = await totalDoPedido(page).innerText();
    await semCusto(page);
    if (toque) await verificaLayout(page, LAYOUT);
    await salvar(page, cA);
    // o pedido em andamento foi para a lista: a barra volta a «Novo pedido»
    await expect(page.getByTestId("campo-em-andamento")).toHaveCount(0);
    await esperarPedidoVazio(page);
    await expect(cartaoRascunho(page, cA).getByTestId("campo-rascunho-estado")).toHaveText("Pronto");
    await expect(page.getByTestId("campo-resumo-prontos")).toContainText("1 pronto");
    await esperarContagemDeRascunhos(page, 1);

    // recarregar não perde nada (IndexedDB)
    await page.reload();
    await expect(cartaoRascunho(page, cA)).toBeVisible();
    await expect(cartaoRascunho(page, cA)).toContainText("1 item");
    await semCusto(page);
    if (toque) await verificaLayout(page, LAYOUT);

    // a folha: passos, itens, validade e ações
    await cartaoRascunho(page, cA).getByRole("button", { name: /Abrir rascunho/ }).click();
    const folha = page.getByTestId("campo-rascunho-folha");
    await expect(folha).toContainText(cA);
    await expect(folha).toContainText("Pagamento");
    await expect(folha).toContainText(arroz);
    await expect(folha).toContainText("Expira em 30 dias");
    await expect(page.getByTestId("campo-folha-enviar")).toBeEnabled();
    await semCusto(page);
    if (toque) await verificaLayout(page, LAYOUT);

    // continuar: o rascunho sai da lista e volta a ser o pedido em andamento, na revisão
    await page.getByTestId("campo-folha-continuar").click();
    await expect(page).toHaveURL(/\/campo\/revisar$/);
    await expect(totalDoPedido(page)).toHaveText(total);
    await page.goto("/campo/rascunhos");
    await expect(cartaoRascunho(page, cA)).toHaveCount(0);
    await expect(page.getByTestId("campo-em-andamento")).toContainText(cA);
  });

  test("enviar ao sistema: duplo toque cria um só orçamento e o pedido vai para «No sistema»", async () => {
    await page.goto("/campo/revisar");
    await expect(page.getByTestId("campo-frase")).toContainText(`${cA} vai pagar`);
    expect(await orcamentosDe(ids[cA])).toBe(0);
    // dois toques seguidos no mesmo botão
    await botaoEnviar(page).dblclick();
    if (noCelular(page)) await page.getByTestId("campo-enviado-pedidos").click();
    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
    const sistema = page.getByTestId("campo-no-sistema");
    await expect(sistema).toHaveCount(1);
    await expect(sistema.first()).toContainText("Orçamento nº");
    await expect(sistema.first()).toContainText(cA);
    await expect(page.getByTestId("campo-em-andamento")).toHaveCount(0);
    expect(await orcamentosDe(ids[cA])).toBe(1);
    await semCusto(page);
    if (toque) await verificaLayout(page, LAYOUT);
    // a aba Rascunhos não guarda mais o pedido enviado
    await abrirAbaDosPedidos(page, "Rascunhos");
    await expect(cartaoRascunho(page, cA)).toHaveCount(0);

    // mandar cópia ao cliente: o mesmo compartilhar do sistema, com o link da proposta
    await abrirAbaDosPedidos(page, "No sistema");
    await page.getByTestId("campo-copia-cliente").first().click();
    const comp = page.getByRole("dialog", { name: "Imprimir e compartilhar" });
    await expect(comp).toBeVisible();
    await expect(comp.getByRole("textbox", { name: "Texto para compartilhar" })).toHaveValue(/orçamento nº \d+: http/);
    await expect(comp.getByRole("link", { name: "WhatsApp" })).toBeVisible();
    if (toque) await verificaLayout(page, LAYOUT);
    await page.keyboard.press("Escape");
    if (await comp.isVisible()) await comp.getByRole("button", { name: "Fechar", exact: true }).click();
    await expect(comp).toHaveCount(0);

    // depois de recarregar o orçamento continua lá (vem do sistema, filtrado pelo vendedor)
    await page.reload();
    await abrirAbaDosPedidos(page, "No sistema");
    await expect(page.getByTestId("campo-no-sistema")).toHaveCount(1);
  });

  test("o sistema recusa (422): volta aos pontos para conferir, nada é criado e depois envia com a mesma chave", async () => {
    await pedidoProntoComFrase(page, cB, sal);
    // o produto sai do catálogo entre a montagem e o envio
    const del = await page.request.delete(`/v1/produtos/${ids.sal}`, { headers: H });
    expect(del.ok(), await del.text()).toBeTruthy();
    await botaoEnviar(page).click();
    await expect(page).toHaveURL(/\/campo\/revisar$/);
    const pontos = page.getByTestId("campo-pontos");
    await expect(pontos).toBeVisible();
    await expect(pontos).toContainText("para conferir");
    await expect(page.getByTestId("campo-ponto").first()).toBeVisible();
    expect(await orcamentosDe(ids[cB])).toBe(0);
    await semCusto(page);
    if (toque) await verificaLayout(page, LAYOUT);

    // corrige (troca o produto) e envia: o 422 não "queimou" a chave
    if (!noCelular(page)) await page.getByTestId("campo-corrigir").click(); // no celular os itens se editam na própria revisão
    await page.getByRole("button", { name: `Remover ${sal}` }).click();
    await esperarPedidoGuardado(page, 0); // o goto de adicionarAoPedido recarrega a página: a remoção já tem de estar gravada no aparelho
    await adicionarAoPedido(page, arroz);
    await page.goto("/campo/pedido");
    if (noCelular(page)) await revisarCelular(page);
    else {
      await expect(ctaDoPasso(page)).toHaveText("Etapa 4 de 4: revisar o pedido");
      await ctaDoPasso(page).click();
    }
    // o sistema confere o pedido corrigido antes do envio: sem pontos, o toque em «Enviar» não cai na recusa anterior
    await expect(page.getByTestId("campo-sem-pontos")).toContainText("Nenhuma pendência", { timeout: 20_000 });
    await botaoEnviar(page).click();
    if (noCelular(page)) await page.getByTestId("campo-enviado-pedidos").click();
    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
    await expect(page.getByTestId("campo-no-sistema").filter({ hasText: cB })).toHaveCount(1);
    expect(await orcamentosDe(ids[cB])).toBe(1);
  });

  test("lote: «Enviar N prontos» manda um por vez e cada um vira um orçamento só", async () => {
    await pedidoProntoComFrase(page, cC, arroz);
    await salvar(page, cC);
    await pedidoProntoComFrase(page, cD, arroz);
    await salvar(page, cD);
    await expect(page.getByTestId("campo-resumo-prontos")).toContainText("2 prontos");
    const lote = page.getByTestId("campo-enviar-prontos");
    await expect(lote).toHaveText(/Enviar 2 prontos/);
    if (toque) await verificaLayout(page, LAYOUT);
    await lote.dblclick();
    await expect(page.getByTestId("campo-resumo-prontos")).toHaveCount(0);
    await expect(cartaoRascunho(page, cC)).toHaveCount(0);
    await expect(cartaoRascunho(page, cD)).toHaveCount(0);
    await abrirAbaDosPedidos(page, "No sistema");
    await expect(page.getByTestId("campo-no-sistema").filter({ hasText: cC })).toHaveCount(1);
    await expect(page.getByTestId("campo-no-sistema").filter({ hasText: cD })).toHaveCount(1);
    expect(await orcamentosDe(ids[cC])).toBe(1);
    expect(await orcamentosDe(ids[cD])).toBe(1);
  });

  test("enviar direto do cartão da lista", async () => {
    await pedidoProntoComFrase(page, cE, arroz);
    await salvar(page, cE);
    await cartaoRascunho(page, cE).getByTestId("campo-rascunho-enviar").dblclick();
    await expect(cartaoRascunho(page, cE)).toHaveCount(0);
    await abrirAbaDosPedidos(page, "No sistema");
    await expect(page.getByTestId("campo-no-sistema").filter({ hasText: cE })).toHaveCount(1);
    expect(await orcamentosDe(ids[cE])).toBe(1);
  });

  test("validade: assinado nunca some; sem assinatura some em 30 dias, com aviso; sem sinal o envio desliga", async () => {
    // um rascunho novo e três cópias envelhecidas no aparelho
    await page.goto("/campo");
    await pedidoProntoComFrase(page, cA, arroz);
    await salvar(page, cA);
    await mexerNosGuardados(page, "clonar-vencimentos");
    await page.reload();
    await expect(page.getByTestId("campo-rascunho")).toHaveCount(3); // o novo, o de 25 dias e o assinado; o de 31 dias sumiu
    // aviso: sem assinatura, perto de vencer
    await expect(page.getByTestId("campo-aviso-validade")).toContainText("1 expira em até 5 dias");
    // alerta em vermelho: assinado e ainda não enviado
    await expect(page.getByTestId("campo-aviso-assinados")).toContainText("1 assinado e ainda não enviado");
    await expect(page.getByTestId("campo-rascunho").filter({ hasText: "Assinado" }).first()).toBeVisible();
    // o assinado de 90 dias continua depois de recarregar de novo
    await page.reload();
    await expect(page.getByTestId("campo-rascunho")).toHaveCount(3);
    await expect(page.getByTestId("campo-aviso-assinados")).toBeVisible();
    if (toque) await verificaLayout(page, LAYOUT);
    // a folha do assinado diz que não some sozinho
    await page.getByTestId("campo-rascunho").filter({ hasText: "Assinado" }).first().getByRole("button", { name: /Abrir rascunho/ }).click();
    await expect(page.getByTestId("campo-rascunho-folha")).toContainText("não expira");
    await page.keyboard.press("Escape");
    if (await page.getByTestId("campo-rascunho-folha").isVisible()) await page.getByRole("dialog").getByRole("button", { name: "Fechar", exact: true }).click();

    // sem sinal: avisa, desliga o envio e explica; voltando o sinal, liga
    await ctx.setOffline(true);
    await expect(page.getByTestId("campo-offline-aviso")).toBeVisible();
    await expect(page.getByTestId("campo-enviar-prontos")).toBeDisabled();
    await expect(page.getByTestId("campo-rascunho-enviar").first()).toBeDisabled();
    if (toque) await verificaLayout(page, LAYOUT);
    await ctx.setOffline(false);
    await expect(page.getByTestId("campo-offline-aviso")).toHaveCount(0);
    await expect(page.getByTestId("campo-enviar-prontos")).toBeEnabled();

    // descartar pede confirmação («nada apaga sem perguntar»)
    await page.getByTestId("campo-rascunho").filter({ hasText: "Assinado" }).first().getByRole("button", { name: /Abrir rascunho/ }).click();
    await page.getByTestId("campo-folha-descartar").click();
    await page.getByRole("button", { name: "Descartar", exact: true }).last().click();
    await expect(page.getByTestId("campo-rascunho")).toHaveCount(2);
  });

  test("o sistema estourou o prazo (408): o pedido continua «Pronto», sem «para conferir», e sobe na tentativa seguinte (DUP-86)", async () => {
    await pedidoProntoComFrase(page, cF, arroz);
    await salvar(page, cF);
    // o envio chega, mas o servidor responde 408 (ninguém processou): é falha passageira, não recusa
    const rota = "**/v1/orcamentos";
    await page.route(rota, (r) =>
      r.request().method() === "POST"
        ? r.fulfill(respostaProblema(408, "Request Timeout", { detail: "Prazo estourado" }))
        : r.continue(),
    );
    await cartaoRascunho(page, cF).getByTestId("campo-rascunho-enviar").click();
    await expect(page.getByText("Sem conexão com o sistema. Os pedidos permanecem salvos.")).toBeVisible();
    await expect(cartaoRascunho(page, cF).getByTestId("campo-rascunho-estado")).toHaveText("Pronto");
    await expect(page.getByText(/precisa de conferência/)).toHaveCount(0);
    expect(await orcamentosDe(ids[cF])).toBe(0);
    await page.unroute(rota);

    await cartaoRascunho(page, cF).getByTestId("campo-rascunho-enviar").click();
    await expect(cartaoRascunho(page, cF)).toHaveCount(0);
    await abrirAbaDosPedidos(page, "No sistema");
    await expect(page.getByTestId("campo-no-sistema").filter({ hasText: cF })).toHaveCount(1);
    expect(await orcamentosDe(ids[cF])).toBe(1);
  });

  test("lista: busca pelo cliente, filtros, grupo por dia, pagamento e hora no cartão, «Selecionar» envia os marcados (campo-54)", async () => {
    await page.goto("/campo");
    await pedidoProntoComFrase(page, cB, arroz);
    await salvar(page, cB);
    await pedidoProntoComFrase(page, cC, arroz);
    await salvar(page, cC);
    const [antesB, antesC] = [await orcamentosDe(ids[cB]), await orcamentosDe(ids[cC])];
    // CEL-06b: no celular os guardados no aparelho ficam em uma seção só; o dia vai na linha
    const hoje = page.getByRole("region", { name: (await ehCelular(page)) ? "Pedidos com envio pendente" : "Hoje" });
    await expect(hoje.getByTestId("campo-rascunho").filter({ hasText: cB })).toHaveCount(1);
    await expect(cartaoRascunho(page, cB).getByTestId("campo-rascunho-pagamento")).toContainText(/ \d{2}:\d{2}$/);
    await expect(cartaoRascunho(page, cB).getByTestId("campo-rascunho-pagamento")).not.toContainText("sem pagamento");

    // pelo nome e pelo documento: a letra do cliente sozinha casaria com o sufixo de outro
    await page.getByRole("searchbox", { name: "Buscar cliente" }).fill("cliente vc06 12345678909");
    await expect(cartaoRascunho(page, cB)).toBeVisible();
    await expect(cartaoRascunho(page, cC)).toHaveCount(0);
    await page.getByRole("button", { name: "Limpar busca" }).click();
    await page.getByTestId("campo-rascunho-filtros").click();
    const filtros = page.getByRole("group", { name: "Filtros dos rascunhos" });
    await filtros.getByRole("button", { name: "Pendente de conferência" }).click();
    await expect(page.getByTestId("campo-rascunho-sem-resultado")).toBeVisible();
    await filtros.getByRole("button", { name: "Todos" }).click();
    await page.getByTestId("campo-rascunho-filtros").click();
    await expect(filtros).toHaveCount(0);

    await page.getByTestId("campo-selecionar").click();
    await expect(page.getByTestId("campo-enviar-selecionados")).toBeDisabled();
    await page.getByRole("checkbox", { name: `Selecionar rascunho de ${cB}` }).check();
    if (await ehCelular(page)) await page.getByRole("checkbox", { name: `Selecionar rascunho de ${cC}` }).check(); // a linha inteira é a caixa
    else await page.getByRole("button", { name: `Marcar rascunho de ${cC}` }).click();
    await expect(page.getByTestId("campo-selecao")).toContainText("2 selecionados");
    if (toque) await verificaLayout(page, LAYOUT);
    await page.getByTestId("campo-enviar-selecionados").click();
    await expect(cartaoRascunho(page, cB)).toHaveCount(0);
    await expect(cartaoRascunho(page, cC)).toHaveCount(0);
    await expect(page.getByTestId("campo-selecao")).toHaveCount(0);
    expect(await orcamentosDe(ids[cB])).toBe(antesB + 1);
    expect(await orcamentosDe(ids[cC])).toBe(antesC + 1);
  });
});
