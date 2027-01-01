// ROB-20: a requisição da lista falha (500): aparece o erro com «Tentar de novo», nunca o estado vazio («Nenhum…»);
// ao tentar de novo os dados voltam. Com a lista já na tela e falha ao atualizar, ela fica e só entra a faixa «Não foi possível atualizar».
import { expect, test, type Locator } from "@playwright/test";
import { conferirErroDeLista, type CasoDeErro } from "./helpers/erro-lista";
import { falharEmOrdem, falharLista } from "./helpers/falhar-rota";
import { perfil } from "./helpers/perfil";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { hoje as hojeBR } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { TEMPO } from "./helpers/tempos";
import { simularAreaDeTransferencia } from "./helpers/area-de-transferencia";
import { barraCelular } from "./helpers/navegacao";

test("listas do dia a dia: erro de carregamento não vira «Nenhum…» e dá para tentar de novo", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const celular = perfil(info).celular;
  const email = emailUnico("rob20", info);
  await cadastrarEmpresa(page, "Erro Listas", email, { nome: "Admin Erro" });
  const { get, post } = await apiLogada(page.request, email);
  const lojas = await get("/lojas");
  const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Erro Lista" });
  const produto = await post("/produtos", { nome: "Produto erro lista", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "50" }] });
  const sits = await get("/situacoes-pedido");
  const aberta = sits.find((x: { etapa: string; nome: string }) => x.etapa === "venda" && x.nome === "Em aberto");
  const hoje = hojeBR();
  await post("/vendas", { cliente_id: cliente.id, data: hoje, situacao_id: aberta.id, itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "20,00" }], parcelas: [{ vencimento: hoje, valor: "20" }] });
  // «Em aberto» não lança no financeiro: a conta a receber do cliente vem direto pela API
  const api = { get };
  await post("/financeiro/contas-a-receber", {
    descricao: "Receber erro lista", competencia: hoje.slice(0, 7) + "-01", vencimento: hoje, valor: "20,00", pago: false, pessoa_id: cliente.id,
    plano_conta_id: await planoDeContas(api, "receita"), forma_pagamento_id: await formaDePagamento(api, "boleto"), conta_bancaria_id: await contaBancaria(api),
  });

  const casos: CasoDeErro[] = [
    { nome: "vendas", url: "/vendas", api: /\/v1\/vendas(\?|$)/, depois: (p) => p.getByText("Cliente Erro Lista"), vazio: (p) => p.getByText(/Nenhuma venda|Nenhum registro/i) },
    { nome: "lançamentos", url: "/financeiro/contas-a-receber", api: /\/v1\/financeiro\/contas-a-receber(\?|$)/, depois: (p) => p.getByText("Cliente Erro Lista"), vazio: (p) => p.getByText(/Nenhum lançamento|Nenhum registro|Nada encontrado/i) },
  ];
  // erro 500 (ApiError com status) não é repetido pelo query-client: só a 1ª chamada falha; a lista do dia a dia não confere o motivo
  for (const c of casos) await test.step(c.nome, () => conferirErroDeLista(page, { ...c, motivo: false }, { toque: celular, confere: "primeiro" }));

  // lista na tela + falha ao atualizar: a lista continua e só entra a faixa pequena
  await page.clock.install(); // o relógio anda sozinho; adiantar 16 s passa o staleTime (15 s) sem esperar
  await page.goto("/vendas");
  await expect(page.getByText("Cliente Erro Lista").first()).toBeVisible();
  await page.clock.fastForward(16_000);
  const f = await falharLista(page, /\/v1\/vendas(\?|$)/, 99);
  // sair e voltar pelas abas (no celular, pela barra de baixo) remonta a lista (cache velho): ela refaz a consulta com os dados antigos na tela
  if (celular) {
    await barraCelular(page).getByRole("link", { name: "Início" }).click();
    await expect(page).toHaveURL(/\/$/);
    await barraCelular(page).getByRole("link", { name: "Vendas" }).click();
  } else {
    await page.getByRole("tab", { name: "Orçamentos" }).click();
    await expect(page).toHaveURL(/\/orcamentos/);
    await page.getByRole("tab", { name: "Vendas", exact: true }).click();
  }
  await expect(page.getByText("Não foi possível atualizar")).toBeVisible();
  expect(f.falhas()).toBeGreaterThan(0);
  await expect(page.getByText("Cliente Erro Lista").first()).toBeVisible();
  await expect(page.getByRole("alert").filter({ hasText: "Não foi possível carregar" })).toHaveCount(0);
  await f.parar();
  await page.getByRole("button", { name: "Tentar novamente" }).click();
  await expect(page.getByText("Não foi possível atualizar")).toHaveCount(0);
});

// OBS-08: erro inesperado (5xx) mostra o código da requisição com «Copiar»; sem código, ou em erro de validação (4xx), não mostra nada.
test("erro inesperado de lista mostra o código para copiar; sem código ou em 4xx não", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque } = perfil(info);
  await cadastrarEmpresa(page, "Erro Código", emailUnico("obs08", info), { nome: "Admin Código" });
  const area = await simularAreaDeTransferencia(page, "ok");
  const rota = await falharEmOrdem(page, /\/v1\/vendas(\?|$)/, [
    { status: 500, headers: { "X-Request-Id": "req-e2e-obs08-a" } },
    { status: 500, headers: { "X-Request-Id": "req-e2e-obs08-b" } },
    { status: 500 },
    { status: 422, headers: { "X-Request-Id": "req-e2e-4xx" } },
  ]);
  await page.goto("/vendas");
  const erro = page.getByRole("alert").filter({ hasText: "Não foi possível carregar" });
  await expect(erro).toBeVisible();
  const codigo = page.getByTestId("codigo-erro");
  await expect(codigo).toContainText("req-e2e-obs08-a");
  const copiar = codigo.getByRole("button", { name: /Copiar/ });
  if (toque) {
    // celular E tablet: alvo de 44 px e texto de 16 px (sem zoom do iOS)
    conferirAlturaDeToque((await copiar.boundingBox())!.height);
    expect(await codigo.evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
  }
  await copiar.click();
  await expect(codigo.getByRole("status")).toHaveText("Código copiado.");
  expect(await area.copiados(), "o app mandou copiar o código da requisição").toEqual(["req-e2e-obs08-a"]);
  await semRolagemLateral(page);

  await page.getByRole("button", { name: "Tentar novamente" }).click(); // outro erro, outro código: o «copiado» do anterior some
  await expect(codigo).toContainText("req-e2e-obs08-b");
  await expect(codigo.getByRole("status")).toHaveText("");
  await copiar.click();
  await expect(codigo.getByRole("status")).toHaveText("Código copiado.");
  expect(await area.copiados()).toEqual(["req-e2e-obs08-a", "req-e2e-obs08-b"]);

  await page.getByRole("button", { name: "Tentar novamente" }).click(); // 500 sem id: nada de código
  await expect(erro).toBeVisible();
  await expect(codigo).toHaveCount(0);

  await page.getByRole("button", { name: "Tentar novamente" }).click(); // 422 de validação: nada de código, mesmo com o cabeçalho
  await expect(erro).toBeVisible();
  await expect(codigo).toHaveCount(0);
  expect(rota.chamadas()).toBeGreaterThanOrEqual(4);

  await page.getByRole("button", { name: "Tentar novamente" }).click(); // a API de verdade volta
  await expect(erro).toHaveCount(0);
});

test("copiar o código com a área de transferência recusada avisa e deixa o código na tela para selecionar", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  await cadastrarEmpresa(page, "Erro Código Recusa", emailUnico("obs08r", info), { nome: "Admin Recusa" });
  const area = await simularAreaDeTransferencia(page, "recusa");
  await falharEmOrdem(page, /\/v1\/vendas(\?|$)/, [{ status: 500, headers: { "X-Request-Id": "req-e2e-obs08-recusa" } }]);
  await page.goto("/vendas");
  const codigo = page.getByTestId("codigo-erro");
  await expect(codigo).toContainText("req-e2e-obs08-recusa");
  await codigo.getByRole("button", { name: /Copiar/ }).click();
  await expect(codigo.getByRole("status")).toHaveText("Não foi possível copiar: selecione o código e copie.");
  await expect(codigo.getByTestId("codigo-erro-valor")).toHaveText("req-e2e-obs08-recusa");
  expect(await area.copiados()).toEqual([]);
  await semRolagemLateral(page);
});

// OBS-08b: a gravação que falha com erro inesperado mostra o mesmo código, com «Copiar», no próprio aviso.
test("aviso de erro ao gravar mostra o código da requisição para copiar; em 4xx não", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque } = perfil(info);
  await cadastrarEmpresa(page, "Erro Aviso", emailUnico("obs08b", info), { nome: "Admin Aviso" });
  const area = await simularAreaDeTransferencia(page, "ok");
  await falharEmOrdem(page, /\/v1\/unidades(\?|$)/, [
    { status: 500, detail: "Falha ao gravar a unidade", headers: { "X-Request-Id": "req-e2e-obs08b" } },
    { status: 422, detail: "Unidade repetida", headers: { "X-Request-Id": "req-e2e-4xx" } },
  ], "POST");
  await page.goto("/itens/auxiliares?aba=unidades");
  await page.getByRole("button", { name: "Nova unidade" }).click();
  const janela = page.getByRole("dialog", { name: "Nova unidade" });
  await janela.getByLabel(/^Nome/).fill("Caixote");
  await janela.getByLabel(/^Sigla/).fill("CXT");
  await janela.getByRole("button", { name: "Salvar" }).click();

  const aviso = page.locator(".toast.erro").filter({ hasText: "Falha ao gravar a unidade" });
  await expect(aviso.getByTestId("codigo-erro-valor")).toHaveText("req-e2e-obs08b");
  const copiar = aviso.getByRole("button", { name: /Copiar/ });
  if (toque) conferirAlturaDeToque((await copiar.boundingBox())!.height);
  await copiar.click();
  await expect(aviso.getByTestId("codigo-erro").getByRole("status")).toHaveText("Código copiado.");
  expect(await area.copiados()).toEqual(["req-e2e-obs08b"]);
  await semRolagemLateral(page);

  // com o aviso ainda na tela o «Salvar» segue livre (ele fica no alto)
  await expect(aviso).toBeVisible();
  const fechar = aviso.getByRole("button", { name: "Fechar aviso" });
  if (toque) conferirAlturaDeToque((await fechar.boundingBox())!.height);
  await janela.getByRole("button", { name: "Salvar" }).click(); // 422 de regra: aviso sem código
  const regra = page.locator(".toast.erro").filter({ hasText: "Unidade repetida" });
  await expect(regra).toBeVisible();
  await expect(regra.getByTestId("codigo-erro")).toHaveCount(0);
  await fechar.click();
  await expect(aviso).toHaveCount(0);
});

// OBS-08c: o relógio do aviso é a animação do pavio. O teste o adianta em vez de esperar os 12 s.
const relogio = (aviso: Locator) => aviso.locator(".toast-pavio").evaluate((el) => {
  const a = el.getAnimations().find((x) => !("transitionProperty" in x))!; // o relógio, não a transição de opacidade do CSS
  return { t: Number(a.currentTime), estado: a.playState };
});
const adiantar = (aviso: Locator, ms: number) => aviso.locator(".toast-pavio").evaluate((el, t) => { el.getAnimations().find((x) => !("transitionProperty" in x))!.currentTime = t; }, ms);

for (const modo of ["ok", "recusa"] as const) {
  test(modo === "ok" ? "«Copiar» recomeça o relógio do aviso de erro, que depois sai sozinho" : "com a cópia recusada o aviso de erro fica até a pessoa fechar", async ({ page }, info) => {
    test.setTimeout(TEMPO.fluxoLongo);
    await cadastrarEmpresa(page, `Erro Relógio ${modo}`, emailUnico(`obs08c${modo}`, info), { nome: "Admin Relógio" });
    await simularAreaDeTransferencia(page, modo);
    await falharEmOrdem(page, /\/v1\/unidades(\?|$)/, [{ status: 500, detail: "Falha ao gravar a unidade", headers: { "X-Request-Id": "req-e2e-obs08c" } }], "POST");
    await page.goto("/itens/auxiliares?aba=unidades");
    await page.getByRole("button", { name: "Nova unidade" }).click();
    const janela = page.getByRole("dialog", { name: "Nova unidade" });
    await janela.getByLabel(/^Nome/).fill("Caixote");
    await janela.getByLabel(/^Sigla/).fill("CXT");
    await janela.getByRole("button", { name: "Salvar" }).click();

    const aviso = page.locator(".toast.erro").filter({ hasText: "Falha ao gravar a unidade" });
    await expect(aviso).toBeVisible();
    await adiantar(aviso, 9_000);
    await aviso.getByRole("button", { name: /Copiar/ }).click();
    await page.mouse.move(2, 2); // com o mouse, o aviso pausa enquanto o ponteiro anda dentro dele
    if (modo === "ok") {
      await expect.poll(async () => (await relogio(aviso)).estado).toBe("running");
      expect((await relogio(aviso)).t).toBeLessThan(8_000);
      await adiantar(aviso, 11_900);
      await expect(aviso).toHaveCount(0);
    } else {
      await expect(aviso.getByTestId("codigo-erro").getByRole("status")).toHaveText("Não foi possível copiar: selecione o código e copie.");
      expect((await relogio(aviso)).estado).toBe("paused");
      await expect(aviso).toContainText("req-e2e-obs08c");
      await aviso.getByRole("button", { name: "Fechar aviso" }).click();
      await expect(aviso).toHaveCount(0);
    }
  });
}

// OBS-08c: o aviso de texto fixo leva o código quando a falha foi do servidor, e não leva em recusa de regra.
test("aviso de texto fixo mostra o código em erro do servidor e não em validação", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  await cadastrarEmpresa(page, "Erro Fixo", emailUnico("obs08cf", info), { nome: "Admin Fixo" });
  await falharEmOrdem(page, /\/v1\/itens\/gerar-codigo(\?|$)/, [
    { status: 500, headers: { "X-Request-Id": "req-e2e-fixo" } },
    { status: 422, headers: { "X-Request-Id": "req-e2e-4xx" } },
  ], "POST");
  await page.goto("/itens/produtos/novo");
  const gerar = page.getByRole("button", { name: "Gerar código de barras" });
  const aviso = page.locator(".toast.erro").filter({ hasText: "Não foi possível gerar o código." });
  await gerar.click();
  await expect(aviso.getByTestId("codigo-erro-valor")).toHaveText("req-e2e-fixo");
  await aviso.getByRole("button", { name: "Fechar aviso" }).click();
  await expect(aviso).toHaveCount(0);
  await gerar.click();
  await expect(aviso).toBeVisible();
  await expect(aviso.getByTestId("codigo-erro")).toHaveCount(0);
});
