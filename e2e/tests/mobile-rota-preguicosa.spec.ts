import { expect, test, type Page } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { cadastrarConfirmado, codigoNoMailpit } from "./helpers/confirmacao-email";
import { convidarEAceitarContador } from "./helpers/contador";
import { emailUnico, SENHA } from "./helpers/empresa";
import { segurarPedacos } from "./helpers/pedacos";
import { contarRequisicoes, segurarPedidos } from "./helpers/requisicoes";
import { TEMPO } from "./helpers/tempos";

// ROB-141: a partir de um formulário, a tela velha não pode aceitar texto nem um segundo envio enquanto a nova carrega. Os pedaços JS
// ficam presos (rede lenta) e o spec olha esse intervalo. «Esqueci a senha» tem o mesmo teste em `esqueci-senha.spec.ts`.

async function preencherEntrada(page: Page, email: string) {
  await page.getByLabel("E-mail").fill(email);
  await page.getByLabel("Senha").fill(SENHA);
}

async function preencherCadastro(page: Page, email: string) {
  await page.goto("/cadastro");
  await page.getByLabel("Nome da empresa").fill("Rota Preguiçosa E2E");
  await page.getByLabel("Seu nome").fill("Dona Rota");
  await preencherEntrada(page, email);
}

/** O formulário de origem, ainda na tela, ocupado: botão desligado, campos só de leitura e Enter sem efeito. */
async function formularioOcupado(page: Page, botao: string, campos: string[]) {
  await expect(page.getByRole("button", { name: botao })).toBeDisabled();
  for (const campo of campos) await expect(page.getByLabel(campo)).not.toBeEditable();
  await page.getByLabel("Senha").press("Enter");
}

/**
 * O formulário meio segundo depois de a página começar a sair por carga inteira. Com a navegação presa, o `expect` e o `evaluate` só
 * respondem depois dela (o teste travaria): quem olha é a própria tela velha, que conta pelo console.
 */
async function retratarAoSair(page: Page) {
  const marca = "rob141:";
  await page.evaluate((prefixo) => {
    // A sessão pode desmontar a tela durante a navegação. Guarde a referência antes do envio.
    const form = document.querySelector<HTMLFormElement>("form.auth-form")!;
    addEventListener("beforeunload", () => setTimeout(() => {
      console.log(prefixo + JSON.stringify({
        botaoDesligado: form.querySelector<HTMLButtonElement>("button.primary")!.disabled,
        camposTravados: [...form.querySelectorAll("input")].map((i) => i.readOnly),
      }));
    }, 500), { once: true });
  }, marca);
  const aviso = page.waitForEvent("console", (m) => m.text().startsWith(marca));
  // dentro de um objeto: a promessa devolvida direto seria esperada já aqui, antes do clique
  return { retrato: aviso.then((m) => JSON.parse(m.text().slice(marca.length)) as { botaoDesligado: boolean; camposTravados: boolean[] }) };
}

test("cadastrar a empresa: a confirmação do e-mail abre sem baixar a tela, e a espera da configuração não deixa campo nenhum", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const email = emailUnico("rota.cadastro", info);
  await preencherCadastro(page, email);
  await segurarPedacos(page, "ConfirmarEmail"); // nunca solta: a tela tem de vir sem este pedido
  await page.getByRole("button", { name: "Criar conta" }).click();
  await expect(page.getByRole("heading", { name: "Confirme seu e-mail" })).toBeVisible();
  await expect(page.getByLabel("Nome da empresa")).toHaveCount(0);

  const configurar = await segurarPedacos(page, "Configurar");
  await page.getByLabel("Código de 6 dígitos").fill(await codigoNoMailpit(page.request, email));
  await expect.poll(configurar.chegaram).toBeGreaterThan(0);
  await expect(page.getByTestId("email-confirmado")).toBeVisible();
  await expect(page.getByRole("textbox")).toHaveCount(0);
  configurar.liberar();
  await expect(page.getByTestId("cfg-continuar")).toBeVisible();
});

test("cadastrar a empresa sem código por e-mail: «Criar conta» segue ocupado até a configuração montar", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  // faz o papel do servidor sem confirmação de e-mail: confirma o código por fora e devolve à tela a sessão já liberada
  await page.route(/\/v1\/auth\/cadastro$/, async (rota) => {
    await rota.fulfill({ response: await cadastrarConfirmado(page.request, rota.request().url(), { data: rota.request().postDataJSON() }) });
  });
  const envios = contarRequisicoes(page, "POST", "/v1/auth/cadastro");
  await preencherCadastro(page, emailUnico("rota.direto", info));
  const configurar = await segurarPedacos(page, "Configurar");
  await page.getByRole("button", { name: "Criar conta" }).click();
  await expect.poll(configurar.chegaram).toBeGreaterThan(0);
  await formularioOcupado(page, "Criando…", ["Nome da empresa", "Seu nome", "E-mail", "Senha"]);
  configurar.liberar();
  await expect(page.getByTestId("cfg-continuar")).toBeVisible();
  expect(envios).toHaveLength(1);
});

test("entrar: «Entrar» segue ocupado até o sistema montar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email } = await empresaPorApi(request, { prefixo: "rota.entrar", empresa: "Rota Entrar E2E", nome: "Dona Rota", base }, info);
  const envios = contarRequisicoes(page, "POST", "/v1/auth/login");
  await page.goto("/login");
  await preencherEntrada(page, email);
  const casca = await segurarPedacos(page, "Shell");
  await page.getByRole("button", { name: "Entrar", exact: true }).click();
  await expect.poll(casca.chegaram).toBeGreaterThan(0);
  await formularioOcupado(page, "Entrando…", ["E-mail", "Senha"]);
  casca.liberar();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Dona");
  expect(envios).toHaveLength(1);
});

test("entrar com o e-mail por confirmar: o código aparece sem baixar a tela", async ({ page, request }, info) => {
  const email = emailUnico("rota.pendente", info);
  // api:ok o spec precisa da conta sem o e-mail confirmado
  const r = await request.post(base + "/v1/auth/cadastro?modo=token", { data: { empresa: "Rota Pendente E2E", nome: "Dona Rota", email, senha: SENHA } });
  expect(r.ok(), await r.text()).toBeTruthy();
  await page.goto("/login");
  await preencherEntrada(page, email);
  await segurarPedacos(page, "ConfirmarEmail"); // nunca solta
  await page.getByRole("button", { name: "Entrar", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Confirme seu e-mail" })).toBeVisible();
  await expect(page.getByLabel("Senha")).toHaveCount(0);
});

test("entrar para autorizar um aplicativo: «Entrar» segue ocupado até a autorização carregar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email } = await empresaPorApi(request, { prefixo: "rota.oauth", empresa: "Rota OAuth E2E", nome: "Dona Rota", base }, info);
  const envios = contarRequisicoes(page, "POST", "/v1/auth/login");
  await page.goto("/oauth/autorizar?client_id=rota-e2e"); // sem sessão: guarda o retorno e leva à entrada
  await expect(page).toHaveURL(/\/login$/);
  await preencherEntrada(page, email);
  const autorizacao = await segurarPedidos(page, /\/oauth\/autorizar\?/);
  const { retrato } = await retratarAoSair(page);
  await page.getByRole("button", { name: "Entrar", exact: true }).click();
  // botão de envio desligado (o Enter não envia) e os dois campos só de leitura
  expect(await retrato).toEqual({ botaoDesligado: true, camposTravados: [true, true] });
  expect(autorizacao.chegaram()).toBeGreaterThan(0);
  autorizacao.liberar();
  await expect(page).toHaveURL(/\/oauth\/autorizar\?client_id=rota-e2e/);
  expect(envios).toHaveLength(1);
});

test("convite do contador: do aceite à carteira nenhuma tela baixa mais nada", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email } = await empresaPorApi(request, { prefixo: "rota.ct.dono", empresa: "Rota Contador E2E", nome: "Dona Rota", base }, info);
  // aberto o convite, todo pedaço novo fica preso: se o aceite, a verificação em duas etapas ou a carteira dependessem de um, não apareceriam
  const { ctx } = await convidarEAceitarContador(page, request, browser, info, {
    email,
    senha: SENHA,
    emailContador: emailUnico("rota.ct", info),
    aoAbrirConvite: (ct) => segurarPedacos(ct),
  });
  await ctx.close();
});
