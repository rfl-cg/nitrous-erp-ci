import { expect, test, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { conferirAlturaDeToque, semRolagemLateralTolerante, verificaLayout } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { expectEscolhida } from "./helpers/listas";

// FIN-02: «Adicionar com IA» nas contas a pagar, a receber e fixas. A API do E2E usa o provedor FALSO (NITROUS_AI_FAKE): nunca fala com
// um provedor de verdade. Só rascunho: nada é gravado antes de o formulário ser salvo. Desktop e todos os perfis de toque.
const semAlvoDeToque = { navegacao: ".nao-existe-no-desktop" };

async function abrirEmpresa(page: Page, rotulo: string) {
  const email = emailUnico(`fin02.${rotulo}`, test.info());
  await cadastrarEmpresa(page, `Empresa FIN02 ${rotulo}`, email, { nome: "Admin FIN02" });
  return (await apiLogada(page.request, email)).cabecalho;
}

async function semear(page: Page, h: Record<string, string>) {
  const planos = await (await page.request.get("/v1/financeiro/plano-contas", { headers: h })).json();
  const mae = planos.find((p: { codigo: string }) => p.codigo === "1.2").id;
  // o plano de fábrica já tem «Energia elétrica» (1.1.16): com «Energia solar» a frase «energia» casa com duas categorias, não três
  for (const nome of ["Conta de luz", "Energia solar"]) {
    expect((await page.request.post("/v1/financeiro/plano-contas", { headers: h, data: { conta_mae_id: mae, nome } })).status()).toBe(201);
  }
  expect((await page.request.post("/v1/lojas", { headers: h, data: { nome: "Loja 2" } })).status()).toBe(201);
  const pj = (nome: string, doc: string) => ({ tipo_pessoa: "PJ", nome, documento: doc });
  expect((await page.request.post("/v1/clientes", { headers: h, data: pj("Mercado Serra", "11222333000181") })).status()).toBe(201);
}

async function abrirIA(page: Page, celular: boolean) {
  if (celular && /\/(contas-a-(pagar|receber)|contas-fixas)/.test(page.url())) {
    await page.getByRole("button", { name: "Mais ações", exact: true }).click();
    await page.getByRole("button", { name: "Adicionar com IA", exact: true }).click();
    return;
  }
  await page.getByTestId("adicionar-ia").click();
}

async function perguntar(page: Page, frase: string, celular: boolean) {
  await abrirIA(page, celular);
  const modal = page.getByRole("dialog");
  await modal.getByTestId("ia-texto").fill(frase);
  await modal.getByTestId("ia-entender").click();
  await expect(modal.getByTestId("ia-rascunho")).toBeVisible();
  return modal;
}

test("Adicionar com IA: pagar, pendência, receber e fixa abrem o formulário preenchido sem gravar nada", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque, celular } = perfil(testInfo);
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  const h = await abrirEmpresa(page, "pagar");
  await semear(page, h);
  const total = async (rota: string) => (await (await page.request.get(`/v1/financeiro/${rota}`, { headers: h, params: { de: "2000-01-01", ate: "2099-12-31" } })).json()).total as number;

  // a pagar: valor, «ontem», loja pelo nome, categoria pela descrição, «paguei» sugere baixa
  await page.goto("/financeiro/contas-a-pagar");
  const modal = await perguntar(page, "paguei 350 de luz da loja 2 ontem", celular);
  const rascunho = modal.getByTestId("ia-rascunho");
  await expect(rascunho).toContainText("350,00");
  await expect(rascunho).toContainText("Conta de luz");
  await expect(rascunho).toContainText("Loja 2");
  await expect(modal.getByTestId("ia-aviso").first()).toContainText("loja ativa"); // a Loja 2 não é a loja ativa
  await expect(modal).toContainText("com os nomes informados"); // a tela diz que o nome vai para a IA
  if (toque) await verificaLayout(page); // 360/390: nada estoura para o lado, alvos de 44 px
  await semRolagemLateralTolerante(page);
  await modal.getByTestId("ia-abrir-formulario").click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar\/novo/);
  await expect(page.getByTestId("lanc-descricao")).toHaveValue("Luz");
  await expect(page.getByTestId("lanc-valor")).toHaveValue("350,00");
  await expectEscolhida(page.getByTestId("lanc-plano"), "Conta de luz");
  expect(await total("contas-a-pagar")).toBe(0); // só rascunho

  // recarregar o formulário novo não repete o rascunho (uso único)
  await page.reload();
  await expect(page.getByTestId("lanc-descricao")).toHaveValue("");

  // frase ambígua: duas categorias combinam, a pessoa escolhe com um toque
  await page.goto("/financeiro/contas-a-pagar");
  const m2 = await perguntar(page, "paguei 80 de energia ontem", celular);
  const pend = m2.getByTestId("ia-pendencia-plano");
  await expect(pend).toBeVisible();
  await expect(pend.getByTestId("ia-opcao")).toHaveCount(2);
  const alvo = await pend.getByTestId("ia-opcao").first().boundingBox();
  if (toque) conferirAlturaDeToque(alvo!.height);
  await pend.getByTestId("ia-opcao").nth(1).click();
  const escolhida = (await pend.getByTestId("ia-opcao").nth(1).textContent())!.trim();
  await expect(m2.getByTestId("ia-rascunho")).toContainText(escolhida);
  await m2.getByTestId("ia-abrir-formulario").click();
  await expectEscolhida(page.getByTestId("lanc-plano"), escolhida);

  // a receber: o cliente é achado pelo nome
  await page.goto("/financeiro/contas-a-receber");
  const m3 = await perguntar(page, "recebi 1500 do cliente mercado serra hoje", celular);
  await expect(m3.getByTestId("ia-rascunho")).toContainText("Mercado Serra");
  await m3.getByTestId("ia-abrir-formulario").click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-receber\/novo/);
  await expect(page.getByTestId("lanc-valor")).toHaveValue("1.500,00");
  await expect(page.getByText("Mercado Serra").first()).toBeVisible();
  expect(await total("contas-a-receber")).toBe(0);

  // conta fixa: abre o modal da fixa preenchido
  await page.goto("/financeiro/contas-fixas");
  const m4 = await perguntar(page, "pagar 980 de luz todo dia 10", celular);
  await m4.getByTestId("ia-abrir-formulario").click();
  await expect(page.getByTestId("fixa-descricao")).toHaveValue("Luz");
  await expect(page.getByTestId("fixa-valor")).toHaveValue("980,00");
  await expectEscolhida(page.getByTestId("fixa-plano"), "Conta de luz");
  await verificaLayout(page, toque ? undefined : semAlvoDeToque);

  await context.close();
});

test("Adicionar com IA: a folha cabe na tela, o botão de entender fica à vista com o campo em foco e não há rolagem lateral", async ({ browser }, testInfo) => {
  const { celular } = perfil(testInfo);
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  await abrirEmpresa(page, "layout");
  await page.goto("/financeiro/contas-a-pagar");
  await abrirIA(page, celular);
  const modal = page.getByRole("dialog");
  const campo = modal.getByTestId("ia-texto");
  await campo.focus();
  const altura = page.viewportSize()!.height;
  const largura = page.viewportSize()!.width;
  // a folha sobe com uma animação (transform): mede de novo até ela parar, sem afrouxar nenhum limite
  await expect(async () => {
    for (const alvo of [campo, modal.getByTestId("ia-entender"), modal.getByRole("button", { name: "Cancelar" })]) {
      const caixa = (await alvo.boundingBox())!;
      expect(caixa.y).toBeGreaterThanOrEqual(0);
      expect(caixa.y + caixa.height).toBeLessThanOrEqual(altura + 1); // o rodapé da folha não some atrás do teclado ou da borda
      expect(caixa.x + caixa.width).toBeLessThanOrEqual(largura + 1);
    }
  }).toPass({ timeout: 5_000 });
  const fonte = await campo.evaluate((el) => parseFloat(getComputedStyle(el).fontSize));
  expect(fonte).toBeGreaterThanOrEqual(16); // 16 px: o celular não aproxima a tela ao digitar
  await semRolagemLateralTolerante(page);
  await context.close();
});

test("Adicionar com IA: sem chave o botão some e a dica aparece; sem a permissão ia.usar nada aparece", async ({ browser }, testInfo) => {
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  await abrirEmpresa(page, "semia");

  // sem chave de IA no servidor
  await page.route("**/v1/financeiro/rascunho-ia/status", (r) => r.fulfill({ json: { disponivel: false, dica: "Para escrever o lançamento em uma frase, o administrador precisa ativar o Assistente." } }));
  await page.goto("/financeiro/contas-a-pagar");
  await expect(page.getByTestId("novo-lancamento")).toBeVisible();
  await expect(page.getByTestId("adicionar-ia")).toHaveCount(0);
  await expect(page.getByTestId("adicionar-ia-dica")).toBeVisible();
  await expect(page.getByTestId("adicionar-ia-dica")).toHaveAttribute("title", /ativar o Assistente/);
  await page.unroute("**/v1/financeiro/rascunho-ia/status");

  // sem a permissão ia.usar: nem o botão nem a dica
  await page.route("**/v1/auth/me", async (r) => {
    const resp = await r.fetch();
    const me = await resp.json();
    me.permissoes = ["financeiro.pagar.ver", "financeiro.pagar.criar", "financeiro.receber.ver", "financeiro.auxiliares.ver"];
    await r.fulfill({ response: resp, json: me });
  });
  await page.goto("/financeiro/contas-a-pagar");
  await expect(page.getByTestId("novo-lancamento")).toBeVisible();
  await expect(page.getByTestId("adicionar-ia")).toHaveCount(0);
  await expect(page.getByTestId("adicionar-ia-dica")).toHaveCount(0);
  await context.close();
});
