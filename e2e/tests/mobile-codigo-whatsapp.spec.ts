import { expect, test, type APIRequestContext, type Page, type Route, type TestInfo } from "@playwright/test";
import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { conferirNosTemas, verificaLayout } from "./helpers/layout";
import { sairDaConta, abrirContaNoToque } from "./helpers/navegacao";
import { perfil } from "./helpers/perfil";
import { emailsPara, textoDoEmail } from "./helpers/mailpit";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { travarWhatsApp, type Trava } from "./helpers/trava-whatsapp";
import { SENHA, entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// WA-01: celular verificado, canal dos códigos (WhatsApp ou e-mail), código enviado como segundo fator na entrada, reserva por e-mail quando o
// WhatsApp cai, recuperar a senha por código e a tela do número da plataforma. A API roda com o provedor simulado
// (NITROUS_WHATSAPP_PROVEDOR=simulado): /v1/teste/whatsapp devolve o último código enviado a um número e /v1/teste/whatsapp/conexao liga ou derruba o número.
// Roda no computador e em todos os perfis de toque. Cada teste cria a empresa pela API.
const NOVA = "senha-nova-whatsapp-456";

// O número da plataforma é um só por API: os testes que o derrubam esperam sozinhos e os demais esperam que ele esteja de pé (veja helpers/trava-whatsapp.ts).
let soltar: Trava | undefined;
test.afterEach(() => { soltar?.(); soltar = undefined; });
async function vez(info: TestInfo, escrita = false) {
  test.setTimeout(TEMPO.outro(20 * 60_000)); // a espera pela vez conta no tempo do teste
  const inicio = Date.now();
  soltar = await travarWhatsApp(escrita, `${info.project.name}-${info.workerIndex}-${info.testId}`);
  test.setTimeout(Date.now() - inicio + TEMPO.fluxoLongo);
}

/** Um celular de São Paulo/Bahia fictício e único por teste: (71) 9xxxx-xxxx. */
function numeroNovo(): { digitado: string; e164: string } {
  const r = String(Math.floor(Math.random() * 1e8)).padStart(8, "0");
  return { digitado: `(71) 9${r.slice(0, 4)}-${r.slice(4)}`, e164: `+55719${r}` };
}

/** Espera o código de um e-mail de código (assunto contém `assunto`) diferente do anterior; é por onde o código vai quando o canal é e-mail. */
async function codigoEmail(request: APIRequestContext, email: string, assunto: string, anterior = ""): Promise<string> {
  let codigo = "";
  await expect
    .poll(
      async () => {
        for (const m of (await emailsPara(request, email)).filter((x) => x.Subject.includes(assunto))) {
          const g = (await textoDoEmail(request, m.ID)).match(/Seu código é (\d{6})/);
          if (g && g[1] !== anterior) {
            codigo = g[1];
            return codigo;
          }
        }
        return "";
      },
      { timeout: 20_000 },
    )
    .not.toBe("");
  return codigo;
}

async function numeroDaPlataforma(request: APIRequestContext, conectado: boolean) {
  const r = await request.post(`${base}/v1/teste/whatsapp/conexao`, { data: { conectado } });
  expect(r.ok(), await r.text()).toBeTruthy();
}

/** Espera um código por WhatsApp diferente do anterior para o número (cada pedido gera um código novo). */
async function codigoWhatsApp(request: APIRequestContext, e164: string, anterior = ""): Promise<string> {
  let codigo = "";
  await expect
    .poll(
      async () => {
        const r = await request.get(`${base}/v1/teste/whatsapp?numero=${encodeURIComponent(e164)}`, { failOnStatusCode: false });
        if (!r.ok()) return "";
        codigo = (await r.json()).codigo as string;
        return codigo !== anterior ? codigo : "";
      },
      { timeout: 20_000 },
    )
    .not.toBe("");
  return codigo;
}

async function cadastrar(page: Page, info: TestInfo, nome: string) {
  const email = `whatsapp.${nome}.${info.project.name}.${Date.now()}@nitrous.test`;
  const r = await cadastrarConfirmado(page.request, base + "/v1/auth/cadastro", { data: { empresa: `Codigo ${nome}`, nome: "Admin WhatsApp", email, senha: SENHA } });
  expect(r.ok(), await r.text()).toBeTruthy();
  await page.goto("/");
  await fazerDepois(page);
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
  return email;
}

async function abrirMenu(page: Page, info: TestInfo, item: "celular" | "duas-etapas") {
  if (!perfil(info).toque) {
    await page.getByTestId("menu-conta").click();
    await page.getByTestId(item).click();
  } else {
    await abrirContaNoToque(page);
    await page.getByTestId(item === "celular" ? "gaveta-celular" : "gaveta-duas-etapas").click();
  }
}

test("cadastra e confirma o celular, liga o código e entra com ele por WhatsApp", async ({ page }, info) => {
  await vez(info);
  await numeroDaPlataforma(page.request, true);
  const email = await cadastrar(page, info, "fator");
  const cel = numeroNovo();

  // celular: número + senha atual -> código por WhatsApp -> confirmado
  await abrirMenu(page, info, "celular");
  const modal = page.getByRole("dialog", { name: "Celular e códigos" });
  await expect(modal.getByTestId("celular-canal-atual")).toHaveText("Códigos por e-mail"); // sem celular confirmado, o e-mail
  await expect(modal.getByTestId("canal-whatsapp")).toBeDisabled();
  await conferirNosTemas(page, info, "00-celular-inicio");
  await modal.getByTestId("celular-trocar").click();
  await modal.getByTestId("celular-numero").fill("1234-5678");
  await modal.getByTestId("celular-senha").fill(SENHA);
  await modal.getByTestId("celular-enviar").click();
  await expect(modal.getByText(/Informe um celular do Brasil/)).toBeVisible();
  await modal.getByTestId("celular-numero").fill(cel.digitado);
  await conferirNosTemas(page, info, "01-celular-numero");
  await modal.getByTestId("celular-enviar").click();
  await expect(modal.getByTestId("celular-mascarado")).toHaveText(/\(71\) •••••-\d{4}/);
  const codigo = await codigoWhatsApp(page.request, cel.e164);
  await expect(modal.getByTestId("dfa-codigo")).toHaveAttribute("autocomplete", "one-time-code");
  await modal.getByTestId("dfa-codigo").fill(codigo === "000000" ? "111111" : "000000");
  await expect(modal.getByText(/Código incorreto ou expirado/)).toBeVisible();
  await conferirNosTemas(page, info, "02-celular-codigo");
  await modal.getByTestId("dfa-codigo").fill(codigo);
  await expect(page.getByText("Celular confirmado")).toBeVisible();
  await expect(modal.getByTestId("celular-canal-atual")).toHaveText("Códigos por WhatsApp");
  await expect(modal.getByTestId("celular-numero-atual")).toHaveText(/\(71\) •••••-\d{4}/);
  await expect(modal.getByTestId("canal-whatsapp")).toBeEnabled();
  await conferirNosTemas(page, info, "03-celular-confirmado");
  // escolher o e-mail e voltar ao WhatsApp
  await modal.getByTestId("canal-email").click();
  await expect(page.getByText("Os códigos virão por e-mail")).toBeVisible();
  await expect(modal.getByTestId("celular-canal-atual")).toHaveText("Códigos por e-mail");
  await modal.getByTestId("canal-whatsapp").click();
  await expect(modal.getByTestId("celular-canal-atual")).toHaveText("Códigos por WhatsApp");
  await page.keyboard.press("Escape");

  // verificação em duas etapas: «Receber código por WhatsApp» (com a recomendação do aplicativo)
  await abrirMenu(page, info, "duas-etapas");
  const dfa = page.getByRole("dialog", { name: "Verificação em duas etapas" });
  await expect(dfa.getByTestId("dfa-codigo-estado")).toHaveText("Desligado");
  await expect(dfa.getByTestId("dfa-codigo-cartao")).toContainText("aplicativo autenticador é mais seguro");
  await conferirNosTemas(page, info, "04-duas-etapas-codigo");
  await dfa.getByTestId("dfa-codigo-ligar").click();
  const lig = page.getByRole("dialog", { name: "Receber código por WhatsApp ou e-mail" });
  await expect(lig.getByText(/aplicativo autenticador é a opção recomendada/)).toBeVisible();
  await lig.getByTestId("dfa-codigo-enviar").click();
  await expect(lig.getByTestId("dfa-codigo-onde")).toContainText("por WhatsApp");
  const c2 = await codigoWhatsApp(page.request, cel.e164, codigo);
  await lig.getByTestId("dfa-codigo").fill(c2);
  await expect(page.getByText("Código enviado ligado")).toBeVisible();

  // entrar: a senha certa pede o código; por WhatsApp o código só sai depois do clique
  await sairDaConta(page, perfil(info).toque);
  await entrar(page, email, { exato: true });
  await expect(page.getByRole("heading", { name: "Verificação em duas etapas" })).toBeVisible();
  await expect(page.getByTestId("dfa-codigo-destino")).toHaveText(/\(71\) •••••-\d{4}/);
  await conferirNosTemas(page, info, "05-entrar-whatsapp");
  await page.getByTestId("dfa-codigo-enviar").click();
  await expect(page.getByTestId("dfa-codigo")).toHaveAttribute("autocomplete", "one-time-code");
  await page.getByTestId("dfa-codigo").fill(c2 === "111111" ? "222222" : "111111");
  await expect(page.getByText(/Código incorreto/)).toBeVisible();
  const c3 = await codigoWhatsApp(page.request, cel.e164, c2);
  await page.getByTestId("dfa-codigo").fill(c3);
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
});

test("sem celular, o e-mail é o canal: liga o código por e-mail, entra com ele e recupera a senha", async ({ page }, info) => {
  await vez(info);
  await numeroDaPlataforma(page.request, true);
  const email = await cadastrar(page, info, "email");

  await abrirMenu(page, info, "celular");
  const modal = page.getByRole("dialog", { name: "Celular e códigos" });
  await expect(modal.getByTestId("celular-canal-atual")).toHaveText("Códigos por e-mail");
  await expect(modal.getByTestId("celular-numero-atual")).toHaveText("Não cadastrado");
  await conferirNosTemas(page, info, "10-canal-email");
  await page.keyboard.press("Escape");

  await abrirMenu(page, info, "duas-etapas");
  const dfa = page.getByRole("dialog", { name: "Verificação em duas etapas" });
  await dfa.getByTestId("dfa-codigo-ligar").click();
  const lig = page.getByRole("dialog", { name: "Receber código por WhatsApp ou e-mail" });
  await lig.getByTestId("dfa-codigo-enviar").click();
  await expect(lig.getByTestId("dfa-codigo-onde")).toContainText("por e-mail");
  await lig.getByTestId("dfa-codigo").fill(await codigoEmail(page.request, email, "confirmação"));
  await expect(page.getByText("Código enviado ligado")).toBeVisible();

  await sairDaConta(page, perfil(info).toque);
  await entrar(page, email, { exato: true });
  await expect(page.getByRole("heading", { name: "Verificação em duas etapas" })).toBeVisible();
  await expect(page.getByTestId("dfa-codigo-destino")).toContainText("•••@");
  await page.getByTestId("dfa-codigo-enviar").click();
  await page.getByTestId("dfa-codigo").fill(await codigoEmail(page.request, email, "entrada"));
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");

  // esqueci a senha por código: o código vai por e-mail
  await sairDaConta(page, perfil(info).toque);
  await page.goto("/esqueci-senha");
  await page.getByTestId("esqueci-aba-codigo").click();
  await page.getByTestId("esqueci-codigo-email").fill(`ninguem.existe.${info.project.name}.${Date.now()}@nitrous.test`);
  await page.getByTestId("esqueci-codigo-enviar").click();
  const msgFalsa = await page.getByTestId("esqueci-codigo-msg").innerText();
  expect(msgFalsa).toContain("Se o e-mail estiver cadastrado");
  await page.goto("/esqueci-senha");
  await page.getByTestId("esqueci-aba-codigo").click();
  await page.getByTestId("esqueci-codigo-email").fill(email);
  await page.getByTestId("esqueci-codigo-enviar").click();
  await expect(page.getByTestId("esqueci-codigo-msg")).toHaveText(msgFalsa);
  await conferirNosTemas(page, info, "11-esqueci-codigo-email");
  const c = await codigoEmail(page.request, email, "redefinir");
  await page.getByTestId("esqueci-codigo-codigo").fill(c);
  await page.getByTestId("esqueci-codigo-senha").fill(NOVA);
  await page.getByTestId("esqueci-codigo-confirma").fill(NOVA);
  await page.getByTestId("esqueci-codigo-redefinir").click();
  await expect(page.getByTestId("esqueci-codigo-pronto")).toBeVisible();
});

test("recupera a senha por código no WhatsApp sem revelar se a conta existe", async ({ page }, info) => {
  await vez(info);
  await numeroDaPlataforma(page.request, true);
  const email = await cadastrar(page, info, "recupera");
  const cel = numeroNovo();
  // celular confirmado pela API (o fluxo da tela já foi coberto acima)
  // api:ok o login por token (?modo=token, com base) é o que o spec precisa; o apiLogada entra sem o modo=token e conferiria um ok que o spec não conferia
  const login = await page.request.post(base + "/v1/auth/login?modo=token", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  expect((await page.request.post(base + "/v1/auth/celular", { headers: h, data: { numero: cel.digitado, senha_atual: SENHA } })).ok()).toBeTruthy();
  const cod = await codigoWhatsApp(page.request, cel.e164);
  expect((await page.request.post(base + "/v1/auth/celular/verificar", { headers: h, data: { codigo: cod } })).ok()).toBeTruthy();
  await sairDaConta(page, perfil(info).toque).catch(() => {});

  await page.goto("/esqueci-senha");
  await page.getByTestId("esqueci-aba-codigo").click();
  // e-mail que não existe: a mesma resposta (e nenhuma menção ao celular)
  await page.getByTestId("esqueci-codigo-email").fill(`ninguem.existe.${info.project.name}.${Date.now()}@nitrous.test`);
  await page.getByTestId("esqueci-codigo-enviar").click();
  const msgFalsa = await page.getByTestId("esqueci-codigo-msg").innerText();
  expect(msgFalsa).toContain("Se o e-mail estiver cadastrado");
  expect(msgFalsa).not.toMatch(/•|\(71\)/);

  await page.goto("/esqueci-senha");
  await page.getByTestId("esqueci-aba-codigo").click();
  await page.getByTestId("esqueci-codigo-email").fill(email);
  await page.getByTestId("esqueci-codigo-enviar").click();
  await expect(page.getByTestId("esqueci-codigo-msg")).toHaveText(msgFalsa);
  await conferirNosTemas(page, info, "12-esqueci-codigo-whatsapp");
  // a carência (0 no E2E) já passou: o código chega por WhatsApp, não por e-mail
  const c = await codigoWhatsApp(page.request, cel.e164, cod);
  await page.getByTestId("esqueci-codigo-codigo").fill(c === "000000" ? "111111" : "000000");
  await page.getByTestId("esqueci-codigo-senha").fill(NOVA);
  await page.getByTestId("esqueci-codigo-confirma").fill(NOVA);
  await page.getByTestId("esqueci-codigo-redefinir").click();
  await expect(page.getByText(/Código incorreto ou expirado/)).toBeVisible();
  await page.getByTestId("esqueci-codigo-codigo").fill(c);
  await page.getByTestId("esqueci-codigo-redefinir").click();
  await expect(page.getByTestId("esqueci-codigo-pronto")).toBeVisible();

  // a senha antiga não entra mais; a nova entra
  await entrar(page, email, { exato: true });
  await expect(page.getByText("E-mail ou senha incorretos.")).toBeVisible();
  await entrar(page, email, { exato: true, senha: NOVA });
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
});

test("só quem administra a plataforma conecta o número do WhatsApp", async ({ page }, info) => {
  await vez(info, true);
  await numeroDaPlataforma(page.request, true);
  // admin de empresa comum: sem o link e com a rota recusada
  await cadastrar(page, info, "comum");
  await abrirMenu(page, info, "celular");
  await expect(page.getByTestId("celular-plataforma")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await page.goto("/plataforma/whatsapp");
  await expect(page.getByText("Esta tela não está disponível para a sua conta.")).toBeVisible();
  await sairDaConta(page, perfil(info).toque);

  // administrador da plataforma (e-mail listado em NITROUS_ADMIN_PRODUTO_EMAILS na pilha do E2E)
  const email = `admin-plataforma.${info.project.name}@nitrous.test`;
  const r = await cadastrarConfirmado(page.request, base + "/v1/auth/cadastro", { data: { empresa: "Plataforma E2E", nome: "Admin Plataforma", email, senha: SENHA } });
  expect(r.ok() || r.status() === 409 || r.status() === 422, await r.text()).toBeTruthy();
  await page.goto("/");
  if (!r.ok()) await entrar(page, email, { exato: true }); // conta que já existe (rodada repetida): entra pela tela
  await fazerDepois(page);
  await abrirMenu(page, info, "celular");
  await page.getByTestId("celular-plataforma").click();
  await expect(page.getByRole("heading", { name: "WhatsApp dos códigos de verificação" })).toBeVisible();
  await expect(page.getByTestId("plataforma-wa-situacao")).toHaveText("Conectado");
  await conferirNosTemas(page, info, "20-plataforma-conectado");

  await page.getByTestId("plataforma-wa-desconectar").click();
  await page.getByTestId("plataforma-wa-senha").fill("senha-errada-123");
  await page.getByTestId("plataforma-wa-passo-ok").click();
  await expect(page.getByText(/Senha atual incorreta/)).toBeVisible();
  await page.getByTestId("plataforma-wa-senha").fill(SENHA);
  await page.getByTestId("plataforma-wa-passo-ok").click();
  await expect(page.getByTestId("plataforma-wa-situacao")).toHaveText("Desconectado");
  await page.getByTestId("plataforma-wa-conectar").click();
  await page.getByTestId("plataforma-wa-senha").fill(SENHA);
  await page.getByTestId("plataforma-wa-passo-ok").click();
  await expect(page.getByTestId("plataforma-wa-qr")).toBeVisible();
  await expect(page.getByRole("img", { name: /QR code/ })).toBeVisible();
  await conferirNosTemas(page, info, "21-plataforma-qr");
  await numeroDaPlataforma(page.request, true);
});

test("com o número da plataforma fora do ar, o código de entrada segue por e-mail e a tela conta onde foi", async ({ page }, info) => {
  await vez(info, true);
  await numeroDaPlataforma(page.request, true);
  const email = await cadastrar(page, info, "reserva");
  const cel = numeroNovo();
  // preparo pela API: celular confirmado e código ligado como segundo fator (a tela já foi coberta nos testes acima)
  // api:ok o login por token (?modo=token, com base) é o que o spec precisa; o apiLogada entra sem o modo=token e conferiria um ok que o spec não conferia
  const login = await page.request.post(base + "/v1/auth/login?modo=token", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  expect((await page.request.post(base + "/v1/auth/celular", { headers: h, data: { numero: cel.digitado, senha_atual: SENHA } })).ok()).toBeTruthy();
  const c1 = await codigoWhatsApp(page.request, cel.e164);
  expect((await page.request.post(base + "/v1/auth/celular/verificar", { headers: h, data: { codigo: c1 } })).ok()).toBeTruthy();
  expect((await page.request.post(base + "/v1/auth/2fa/codigo/enviar", { headers: h })).ok()).toBeTruthy();
  const c2 = await codigoWhatsApp(page.request, cel.e164, c1);
  expect((await page.request.post(base + "/v1/auth/2fa/codigo/ligar", { headers: h, data: { codigo: c2 } })).ok()).toBeTruthy();
  await sairDaConta(page, perfil(info).toque);

  await numeroDaPlataforma(page.request, false);
  try {
    await entrar(page, email, { exato: true });
    await expect(page.getByRole("heading", { name: "Verificação em duas etapas" })).toBeVisible();
    await expect(page.getByTestId("dfa-codigo-destino")).toHaveText(/\(71\) •••••-\d{4}/);
    await page.getByTestId("dfa-codigo-enviar").click();
    await expect(page.getByText(/Não conseguimos enviar pelo WhatsApp agora, então mandamos o código por e-mail para/)).toBeVisible();
    await conferirNosTemas(page, info, "07-entrar-reserva-email");
    await page.getByTestId("dfa-codigo").fill(await codigoEmail(page.request, email, "entrada"));
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
  } finally {
    await numeroDaPlataforma(page.request, true);
  }
});

// QUAL-37: a contagem «Você pode pedir outro código em N s.» (useContagem, sobre o useAgora). O relógio do navegador é controlado: nada de espera real.
test("depois de enviar o código, o reenvio fica travado e libera quando a contagem acaba", async ({ page, isMobile }, info) => {
  await vez(info);
  await numeroDaPlataforma(page.request, true);
  await page.clock.install();
  await cadastrar(page, info, "contagem");
  const cel = numeroNovo();

  await abrirMenu(page, info, "celular");
  const modal = page.getByRole("dialog", { name: "Celular e códigos" });
  await modal.getByTestId("celular-trocar").click();
  await modal.getByTestId("celular-numero").fill(cel.digitado);
  await modal.getByTestId("celular-senha").fill(SENHA);
  await modal.getByTestId("celular-enviar").click();
  await expect(modal.getByTestId("celular-mascarado")).toHaveText(/\(71\) •••••-\d{4}/);

  // logo após o envio: a espera aparece no primeiro quadro (sem esperar o tique) e o botão fica travado
  const reenviar = modal.getByTestId("codigo-reenviar");
  const linha = modal.locator(".whatsapp-reenvio");
  await expect(linha).toContainText(/Você pode pedir outro código em \d+ s\./);
  await expect(reenviar).toBeDisabled();
  if (isMobile) await verificaLayout(page, { navegacao: ".modal .btn", conteudo: ".modal" });

  // a contagem anda com o relógio, mas ainda não zerou
  await page.clock.fastForward(5_000);
  await expect(linha).toContainText(/Você pode pedir outro código em \d+ s\./);
  await expect(reenviar).toBeDisabled();

  // passada a espera, o texto vira «Não chegou?» e o botão libera
  await page.clock.fastForward(120_000);
  await expect(linha).toContainText("Não chegou?");
  await expect(linha).not.toContainText("Você pode pedir outro código em");
  await expect(reenviar).toBeEnabled();

  // pedir de novo recomeça a contagem (o servidor tem a espera real de 60 s; a resposta é simulada, no formato de CodigoEnvioOut, para o passo não depender dela)
  const pedidos: string[] = [];
  const reenvioSimulado = (rota: Route) => {
    pedidos.push(rota.request().method());
    return rota.fulfill({ json: { canal: "whatsapp", destino: "(71) •••••-0000", reserva: false, reenvio_em: 60, expira_em: 600 } });
  };
  await page.route("**/v1/auth/celular/reenviar", reenvioSimulado);
  try {
    await reenviar.click();
    await expect(linha).toContainText(/Você pode pedir outro código em (59|60) s\./);
    await expect(reenviar).toBeDisabled();
    expect(pedidos).toEqual(["POST"]);
    await page.clock.fastForward(30_000);
    await expect(linha).toContainText(/Você pode pedir outro código em (29|30|31) s\./);
    await expect(reenviar).toBeDisabled();
    await page.clock.fastForward(60_000);
    await expect(linha).toContainText("Não chegou?");
    await expect(reenviar).toBeEnabled();
  } finally {
    await page.unroute("**/v1/auth/celular/reenviar", reenvioSimulado);
  }
});
