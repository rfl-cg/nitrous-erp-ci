import { expect, test, type Page } from "@playwright/test";
import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { SENHA } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";
import { ehCelular } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";
import { pedirNoTopo } from "./helpers/troca-loja";

// CEL-16B: Marketing no celular. Nada sai sem a confirmação com público, contagem e exclusões; voltar com a gravação lenta
// não envia. Nenhum envio é pedido aqui (o caminho que envia está em mobile-campanhas.spec.ts, com o Mailpit de teste).

async function preparar(page: Page, sufixo: string) {
  const conta = await cadastrarConfirmado(page.request, "/v1/auth/cadastro?modo=cookie", { data: {
    empresa: "Marketing Celular E2E", nome: "Admin", email: `mk-cel-${sufixo}@nitrous.test`, senha: SENHA,
  } });
  expect(conta.ok(), await conta.text()).toBeTruthy();
  const headers = { Authorization: `Bearer ${(await conta.json()).access_token}` };
  const acesso = await page.request.post("/v1/primeiro-acesso/encerrar", { headers, data: { acao: "dispensar" } });
  expect(acesso.ok(), await acesso.text()).toBeTruthy();
  return headers;
}

test("a promoção confirma público e exclusões, e voltar com a gravação lenta não envia", async ({ browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor }, info) => {
  test.setTimeout(TEMPO.outro(120_000));
  const page = await browser.newPage({ baseURL, viewport, isMobile, hasTouch, deviceScaleFactor, reducedMotion: "reduce" });
  try {
    const headers = await preparar(page, `${Date.now()}-${info.project.name}`);
    await page.goto("/marketing/promocoes");
    test.skip(!(await ehCelular(page)), "O assistente em etapas é do celular.");
    const cliente = await page.request.post("/v1/clientes", { headers, data: { nome: "Cliente Celular", tipo_pessoa: "PF", email: `mk-cel-destino-${Date.now()}-${info.project.name}@nitrous.test` } });
    expect(cliente.ok(), await cliente.text()).toBeTruthy();
    const consentimento = await page.request.put(`/v1/clientes/${(await cliente.json()).id}/consentimento-email`, { headers, data: { ativo: true, origem: "campo" } });
    expect(consentimento.ok(), await consentimento.text()).toBeTruthy();

    const envios: string[] = [];
    page.on("request", (r) => { if (r.method() === "POST" && /\/marketing\/campanhas\/[^/]+\/(enviar|teste)$/.test(r.url())) envios.push(r.url()); });

    await page.getByRole("button", { name: "Nova promoção" }).click();
    await page.getByLabel("Nome da promoção").fill("Oferta no celular");
    await page.getByRole("button", { name: "Continuar para conteúdo" }).click();
    await expect(page.getByText("Etapa 2 de 4")).toBeVisible();
    // o «voltar» do aparelho desce uma etapa, sem perder o que foi digitado
    await page.goBack();
    await expect(page.getByText("Etapa 1 de 4")).toBeVisible();
    await expect(page.getByLabel("Nome da promoção")).toHaveValue("Oferta no celular");
    await page.getByRole("button", { name: "Continuar para conteúdo" }).click();
    await page.getByLabel("Assunto", { exact: true }).fill("Ofertas");
    await page.getByRole("button", { name: "Continuar para envio" }).click();
    await page.getByRole("button", { name: "Revisar promoção" }).click();
    await expect(page.getByTestId("mk-rev-total")).toHaveText("1");
    await expect(page.getByTestId("mk-rev-exclusoes")).toContainText("Exclusões:");
    await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });

    // sempre pergunta, com público, destinatários e exclusões; «Cancelar» não envia
    await page.getByTestId("mk-enviar-promocao").click();
    const pergunta = page.getByRole("dialog", { name: "Confirmar envio da promoção?" });
    await expect(pergunta).toContainText("Destinatários: 1 destinatário.");
    await expect(pergunta).toContainText("Exclusões:");
    await pergunta.getByRole("button", { name: "Cancelar", exact: true }).click();
    await expect(pergunta).toBeHidden();
    expect(envios).toEqual([]);

    // o e-mail de teste também pergunta; o pedido é atendido aqui no navegador, nada sai
    await page.route(/\/marketing\/campanhas\/[^/]+\/teste$/, (rota) => rota.fulfill({ status: 204 }));
    await page.getByRole("button", { name: "Enviar teste" }).click();
    await page.getByLabel("Endereços de teste").fill("teste-cel@nitrous.test");
    const folhaTeste = page.getByRole("dialog", { name: "Enviar e-mail de teste" });
    await folhaTeste.getByRole("button", { name: "Enviar teste" }).click();
    const perguntaTeste = page.getByRole("dialog", { name: "Confirmar o e-mail de teste?" });
    await expect(perguntaTeste).toContainText("teste-cel@nitrous.test");
    await perguntaTeste.getByRole("button", { name: "Cancelar", exact: true }).click();
    await expect(perguntaTeste).toBeHidden();
    expect(envios).toEqual([]);
    await folhaTeste.getByRole("button", { name: "Enviar teste" }).click();
    await perguntaTeste.getByRole("button", { name: "Confirmar teste" }).click();
    await expect(page.getByText("E-mail de teste enviado.")).toBeVisible();
    await expect(folhaTeste).toBeHidden();
    expect(envios).toHaveLength(1);
    envios.length = 0;

    // gravação presa: voltar uma etapa antes de ela terminar interrompe, e o envio não é pedido
    let soltar = () => {};
    let presa = new Promise<void>((ok) => { soltar = ok; });
    let chegou = false;
    await page.route(/\/v1\/marketing\/campanhas\/[0-9a-f-]{36}$/, async (rota) => {
      if (rota.request().method() !== "PUT") return rota.fallback();
      chegou = true;
      await presa;
      // melhor-esforço: o app já abortou o pedido, e continuar um pedido abortado falha
      await rota.continue().catch(() => {});
    });
    await page.getByTestId("mk-enviar-promocao").click();
    await pergunta.getByRole("button", { name: "Confirmar envio", exact: true }).click();
    await expect.poll(() => chegou).toBe(true);
    await page.goBack();
    await expect(page.getByText("Etapa 3 de 4")).toBeVisible();
    soltar();
    const interrompido = page.getByText("Envio interrompido antes de ser pedido. Nada foi enviado.");
    await expect(interrompido).toBeVisible();
    expect(envios).toEqual([]);

    // o mesmo pelas linhas da revisão: tocar em «E-mail» volta ao conteúdo e o envio não é pedido
    await expect(interrompido).toBeHidden({ timeout: 20_000 });
    presa = new Promise<void>((ok) => { soltar = ok; });
    chegou = false;
    await page.getByRole("button", { name: "Revisar promoção" }).click();
    await page.getByTestId("mk-enviar-promocao").click();
    await pergunta.getByRole("button", { name: "Confirmar envio", exact: true }).click();
    await expect.poll(() => chegou).toBe(true);
    await page.getByTestId("mk-rev-canal").getByRole("button").click();
    await expect(page.getByText("Etapa 2 de 4")).toBeVisible();
    soltar();
    await expect(interrompido).toBeVisible();
    expect(envios).toEqual([]);
    const lista = await page.request.get("/v1/marketing/campanhas", { headers });
    expect((await lista.json()).items.map((c: { situacao: string }) => c.situacao)).toEqual(["rascunho"]);
  } finally {
    await page.close();
  }
});

/** Confirma o envio de uma promoção no celular com a gravação presa: devolve os envios pedidos e quem solta a gravação. */
async function confirmarComGravacaoPresa(page: Page, headers: Record<string, string>, sufixo: string, nome: string) {
  const cliente = await page.request.post("/v1/clientes", { headers, data: { nome: "Cliente Girado", tipo_pessoa: "PF", email: `mk-cel-girado-${sufixo}@nitrous.test` } });
  expect(cliente.ok(), await cliente.text()).toBeTruthy();
  const consentimento = await page.request.put(`/v1/clientes/${(await cliente.json()).id}/consentimento-email`, { headers, data: { ativo: true, origem: "campo" } });
  expect(consentimento.ok(), await consentimento.text()).toBeTruthy();
  const envios: string[] = [];
  page.on("request", (r) => { if (r.method() === "POST" && /\/marketing\/campanhas\/[^/]+\/(enviar|teste)$/.test(r.url())) envios.push(r.url()); });

  await page.getByRole("button", { name: "Nova promoção" }).click();
  await page.getByLabel("Nome da promoção").fill(nome);
  await page.getByRole("button", { name: "Continuar para conteúdo" }).click();
  await page.getByLabel("Assunto", { exact: true }).fill("Ofertas");
  await page.getByRole("button", { name: "Continuar para envio" }).click();
  await page.getByRole("button", { name: "Revisar promoção" }).click();
  await expect(page.getByTestId("mk-rev-total")).toHaveText("1");

  let soltar = () => {};
  const presa = new Promise<void>((ok) => { soltar = ok; });
  let chegou = false;
  await page.route(/\/v1\/marketing\/campanhas\/[0-9a-f-]{36}$/, async (rota) => {
    if (rota.request().method() !== "PUT") return rota.fallback();
    chegou = true;
    await presa;
    // melhor-esforço: o app já abortou o pedido, e continuar um pedido abortado falha
    await rota.continue().catch(() => {});
  });
  await page.getByTestId("mk-enviar-promocao").click();
  await page.getByRole("dialog", { name: "Confirmar envio da promoção?" }).getByRole("button", { name: "Confirmar envio", exact: true }).click();
  await expect.poll(() => chegou).toBe(true);
  return { envios, soltar };
}

/** Nada saiu: o aviso aparece, nenhum envio foi pedido e a promoção continua como rascunho. */
async function nadaFoiEnviado(page: Page, headers: Record<string, string>, envios: string[]) {
  await expect(page.getByText("Envio interrompido antes de ser pedido. Nada foi enviado.")).toBeVisible();
  expect(envios).toEqual([]);
  const lista = await page.request.get("/v1/marketing/campanhas", { headers });
  expect((await lista.json()).items.map((c: { situacao: string }) => c.situacao)).toEqual(["rascunho"]);
}

test("girar e sair da promoção com a gravação lenta não envia", async ({ browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor }, info) => {
  test.setTimeout(TEMPO.outro(120_000));
  const page = await browser.newPage({ baseURL, viewport, isMobile, hasTouch, deviceScaleFactor, reducedMotion: "reduce" });
  try {
    const sufixo = `${Date.now()}-${info.project.name}-sair`;
    const headers = await preparar(page, sufixo);
    await page.goto("/marketing/promocoes");
    test.skip(!(await ehCelular(page)), "O envio começa no celular.");
    const { envios, soltar } = await confirmarComGravacaoPresa(page, headers, sufixo, "Oferta girada");
    await page.setViewportSize({ width: 844, height: 390 });
    await expect(page.locator("html")).not.toHaveAttribute("data-ui", "celular");
    await page.getByRole("button", { name: "Voltar às promoções" }).click();
    soltar();
    await nadaFoiEnviado(page, headers, envios);
  } finally {
    await page.close();
  }
});

test("trocar de loja descartando a promoção com a gravação lenta não envia", async ({ browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor }, info) => {
  test.setTimeout(TEMPO.outro(120_000));
  const page = await browser.newPage({ baseURL, viewport, isMobile, hasTouch, deviceScaleFactor, reducedMotion: "reduce" });
  try {
    const sufixo = `${Date.now()}-${info.project.name}-troca`;
    const headers = await preparar(page, sufixo);
    const loja = await page.request.post("/v1/lojas", { headers, data: { nome: "Filial Centro" } });
    expect(loja.ok(), await loja.text()).toBeTruthy();
    await page.goto("/marketing/promocoes");
    test.skip(!(await ehCelular(page)), "O envio começa no celular.");
    const { envios, soltar } = await confirmarComGravacaoPresa(page, headers, sufixo, "Oferta da matriz");
    // a troca recria a tela sem mudar a rota; deitado, o seletor de loja fica à vista
    await page.setViewportSize({ width: 844, height: 390 });
    await expect(page.locator("html")).not.toHaveAttribute("data-ui", "celular");
    // a promoção em si já está gravada; a pergunta da troca só aparece com algo digitado e ainda não salvo
    await page.getByLabel("Endereços de teste").fill("teste-da-troca@nitrous.test");
    await pedirNoTopo(page, "Filial Centro");
    await page.getByTestId("escolha-loja").getByRole("button", { name: "Trocar e descartar" }).click();
    await expect(page.getByRole("button", { name: "Voltar às promoções" })).toHaveCount(0);
    soltar();
    await nadaFoiEnviado(page, headers, envios);
  } finally {
    await page.close();
  }
});

test("girar o aparelho não perde o público nem os e-mails a bloquear", async ({ browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor }, info) => {
  test.setTimeout(TEMPO.outro(120_000));
  const page = await browser.newPage({ baseURL, viewport, isMobile, hasTouch, deviceScaleFactor, reducedMotion: "reduce" });
  try {
    await preparar(page, `${Date.now()}-${info.project.name}-girar`);
    await page.goto("/marketing/promocoes");
    test.skip(!(await ehCelular(page)), "Medida do celular.");
    const emPe = page.viewportSize()!;
    const deitar = async () => {
      await page.setViewportSize({ width: 844, height: 390 });
      await expect(page.locator("html")).not.toHaveAttribute("data-ui", "celular");
    };

    await page.getByRole("button", { name: "Nova promoção" }).click();
    await page.getByLabel("Nome da promoção").fill("Oferta girada");
    await page.getByLabel("Tipo de condição").selectOption("aniversario");
    await page.getByRole("button", { name: "Adicionar condição" }).click();
    await page.getByLabel("Nome do público").fill("Aniversariantes fiéis");
    await deitar();
    await expect(page.getByLabel("Nome do público")).toHaveValue("Aniversariantes fiéis");
    await page.setViewportSize(emPe);
    await expect(page.getByLabel("Nome do público")).toHaveValue("Aniversariantes fiéis");

    await page.goto("/marketing/bloqueios");
    await page.getByRole("button", { name: "Bloquear e-mails" }).click();
    await page.getByLabel("E-mails a bloquear").fill("fora@nitrous.test");
    await deitar();
    await expect(page.getByLabel("E-mails a bloquear")).toHaveValue("fora@nitrous.test");
    await page.setViewportSize(emPe);
    await expect(page.getByRole("dialog", { name: "Bloquear e-mails" }).getByLabel("E-mails a bloquear")).toHaveValue("fora@nitrous.test");
  } finally {
    await page.close();
  }
});

test("retomar um envio e ativar a fidelidade perguntam antes", async ({ browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor }, info) => {
  test.setTimeout(TEMPO.outro(120_000));
  const page = await browser.newPage({ baseURL, viewport, isMobile, hasTouch, deviceScaleFactor, reducedMotion: "reduce" });
  try {
    const headers = await preparar(page, `${Date.now()}-${info.project.name}-perguntas`);
    await page.goto("/marketing/promocoes");
    test.skip(!(await ehCelular(page)), "Medida do celular.");
    const rascunho = await page.request.post("/v1/marketing/campanhas", { headers, data: {
      nome: "Promoção pausada", assunto: "Ofertas", combinar: "e", condicoes: [], blocos: [{ tipo: "titulo", texto: "Olá" }],
    } });
    expect(rascunho.ok(), await rascunho.text()).toBeTruthy();
    // a pausa só existe com o envio configurado: a lista é reescrita no navegador e o pedido de retomar não sai dele
    await page.route(/\/v1\/marketing\/campanhas(\?.*)?$/, async (rota) => {
      if (rota.request().method() !== "GET") return rota.fallback();
      const resposta = await rota.fetch();
      const corpo = await resposta.json();
      corpo.items = corpo.items.map((c: { totais: object }) => ({ ...c, situacao: "pausada", totais: { ...c.totais, publico: 3, enviados: 1 } }));
      await rota.fulfill({ response: resposta, json: corpo });
    });
    let retomadas = 0;
    await page.route(/\/retomar$/, (rota) => {
      retomadas++;
      return rota.fulfill({ status: 204 });
    });
    await page.reload();
    await page.getByTestId("linha-promocao").filter({ hasText: "Promoção pausada" }).getByRole("button").click();
    const retomar = page.getByTestId("mk-detalhe-promocao").getByRole("button", { name: "Retomar", exact: true });
    await retomar.click();
    const pergunta = page.getByRole("dialog", { name: "Retomar o envio?" });
    await expect(pergunta).toContainText("Canal: e-mail. Destinatários que ainda não receberam: 2.");
    await pergunta.getByRole("button", { name: "Manter pausada" }).click();
    await expect(pergunta).toBeHidden();
    expect(retomadas).toBe(0);
    await retomar.click();
    await pergunta.getByRole("button", { name: "Retomar envio" }).click();
    await expect.poll(() => retomadas).toBe(1);

    await page.goto("/marketing/fidelidade");
    let salvas = 0;
    page.on("request", (r) => { if (r.method() === "PUT" && r.url().includes("/fidelidade/config/")) salvas++; });
    await page.getByRole("switch", { name: /Programa de pontos/ }).click();
    await page.getByRole("button", { name: "Salvar regras" }).click();
    const ativar = page.getByRole("dialog", { name: "Ativar o programa de pontos?" });
    await ativar.getByRole("button", { name: "Cancelar", exact: true }).click();
    await expect(ativar).toBeHidden();
    expect(salvas).toBe(0);
    await page.getByRole("button", { name: "Salvar regras" }).click();
    await ativar.getByRole("button", { name: "Ativar programa" }).click();
    await expect(page.getByText("Regras de pontos salvas.")).toBeVisible();
    expect(salvas).toBe(1);
  } finally {
    await page.close();
  }
});

test("as telas de Marketing cabem em 360 px", async ({ browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor }, info) => {
  test.setTimeout(TEMPO.outro(120_000));
  const page = await browser.newPage({ baseURL, viewport, isMobile, hasTouch, deviceScaleFactor, reducedMotion: "reduce" });
  try {
    await preparar(page, `${Date.now()}-${info.project.name}-360`);
    await page.goto("/marketing/promocoes");
    test.skip(!(await ehCelular(page)), "Medida do celular.");
    await page.setViewportSize({ width: 360, height: 740 });
    for (const [rota, titulo] of [
      ["/marketing/promocoes", "Promoções por e-mail"],
      ["/marketing/campanhas", "Campanhas"],
      ["/marketing/jornadas", "Jornadas por gatilho"],
      ["/marketing/bloqueios", "Descadastros e bloqueios"],
      ["/marketing/fidelidade", "Fidelidade"],
    ]) {
      await page.goto(rota);
      await expect(page.getByRole("heading", { name: titulo, level: 1 })).toBeVisible();
      await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1, repetir: true, mensagem: `rolagem lateral em ${rota}` });
    }
  } finally {
    await page.close();
  }
});
