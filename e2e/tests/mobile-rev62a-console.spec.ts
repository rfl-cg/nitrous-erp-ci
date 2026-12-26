// api:ok TEST-56: o cadastro por token usa o e-mail fixo por perfil (dono.<perfil>), que o console confere na tela e o mapa donos guarda
import { expect, test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { conferirAlturaDeToque, verificaLayout, semRolagemLateral, aplicarTema } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { SENHA, entrar, apiLogada } from "./helpers/empresa";
import { destinatarioFiscal } from "./helpers/destinatario";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";
import { respostaProblema } from "./helpers/falhar-rota";
import { proximoCodigoTOTP } from "./helpers/totp";
import { apiUrl } from "./api-url";
import { TEMPO } from "./helpers/tempos";
import { destinatarioUnico, emailsPara, textoDoEmail } from "./helpers/mailpit";
import { conexaoWhatsApp } from "./helpers/webhook-whatsapp";
import { assentar } from "./helpers/esperas";

// CD-00 a CD-20: console do dono (apps/console, outro host). Roda no computador e em todos os perfis de toque (nome `mobile-*`).
// O dono de cada perfil é dono.<perfil>@nitrous.test (a CI local lista os seis em NITROUS_ADMIN_PRODUTO_EMAILS). Tudo de preparo vai pela API
// (fixture `page`); o console é aberto pelo endereço próprio E2E_CONSOLE_URL.
const CONSOLE = process.env.E2E_CONSOLE_URL ?? "http://localhost:5174";
const run = Date.now().toString(36);

async function cadastrar(request: APIRequestContext, empresa: string, email: string) {
  const API = await apiUrl(request);
  const r = await cadastrarConfirmado(request, API + "/v1/auth/cadastro?modo=token", { data: { empresa, nome: "Admin " + empresa, email, senha: SENHA } });
  expect(r.ok(), await r.text()).toBeTruthy();
  return (await r.json()).access_token as string;
}

/** Cria o dono do perfil, com a verificação em duas etapas ligada, e devolve o segredo (uma vez por perfil: o e-mail é único). */
const donos = new Map<string, { email: string; segredo: string }>();
async function criarDono(page: Page, request: APIRequestContext, info: TestInfo) {
  const feito = donos.get(info.project.name);
  if (feito) return feito;
  const API = await apiUrl(request);
  const email = `dono.${info.project.name}@nitrous.test`;
  const token = await cadastrar(request, `Dono ${info.project.name} ${run}`, email);
  const h = { Authorization: `Bearer ${token}` };
  const ini = await request.post(API + "/v1/auth/2fa/iniciar", { headers: h, data: {} });
  expect(ini.ok(), await ini.text()).toBeTruthy();
  const segredo = (await ini.json()).segredo as string;
  const ativ = await request.post(API + "/v1/auth/2fa/ativar", { headers: h, data: { codigo: await proximoCodigoTOTP(page, segredo) } });
  expect(ativ.ok(), await ativ.text()).toBeTruthy();
  donos.set(info.project.name, { email, segredo });
  return { email, segredo };
}

const menuVisivel = (page: Page) => page.getByRole("button", { name: "Abrir menu" }).isVisible();
async function irPara(page: Page, nome: RegExp | string) {
  if (await menuVisivel(page)) await page.getByRole("button", { name: "Abrir menu" }).click();
  await page.getByRole("navigation", { name: "Seções do console" }).getByRole("link", { name: nome }).click();
}

async function digitarCodigo(page: Page, codigo: string) {
  const caixas = page.getByRole("textbox", { name: /Dígito/ });
  for (let i = 0; i < 6; i++) await caixas.nth(i).fill(codigo[i]);
}

async function entrarNoConsole(page: Page, email: string, segredo: string, base = CONSOLE) {
  await page.goto(base + "/");
  await expect(page.getByRole("heading", { name: "Entrar no console" })).toBeVisible();
  await page.getByLabel("E-mail").fill(email);
  await page.getByLabel("Senha").fill(SENHA);
  await page.getByRole("button", { name: "Continuar" }).click();
  await expect(page.getByText("Falta o segundo fator")).toBeVisible();
  await digitarCodigo(page, await proximoCodigoTOTP(page, segredo));
  await page.getByRole("button", { name: "Verificar código" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Visão geral" })).toBeVisible();
}


// Sonda da revisão: título longo do Sentry na lista «Alertas enviados» não pode estourar a tela do celular.
test("rev62a: alerta com rota longa cabe na tela", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  const agora = new Date().toISOString();
  const titulos = [
    "Tela com erro: /configuracoes/vendas/formas-de-pagamento/$id/editar (NITROUS-WEB-123)",
    "Erro no servidor: *github.com/jackc/pgx/v5/pgconn.PgError:GET_/v1/relatorios/{id}/exportar (NITROUS-API-9)",
  ];
  await page.route("**/v1/plataforma/resumo", (rota) => rota.fulfill({ json: {
    config: { ativo: false, hora: 8, alertas: true }, destinatarios: [email], email_ativo: true, whatsapp: "só e-mail",
    alertas_recentes: titulos.map((titulo) => ({ nivel: "atencao", area: "erros", titulo, primeiro_em: agora, ultimo_envio: agora, envios: 1 })),
  } }));
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /Resumo/);
  await expect(page.getByText(titulos[1])).toBeVisible();
  const medidas = await page.evaluate(() => ({
    janela: document.documentElement.clientWidth,
    fora: [...document.querySelectorAll(".li .mid b, .li .chip, .card-h h2")]
      .map((e) => ({ t: (e.textContent ?? "").slice(0, 50), direita: Math.round(e.getBoundingClientRect().right), sobra: e.scrollWidth - e.clientWidth }))
      .filter((m) => m.direita > document.documentElement.clientWidth + 1 || m.sobra > 1),
  }));
  console.log("REV62A layout " + info.project.name + ": " + JSON.stringify(medidas));
  expect.soft(medidas.fora).toEqual([]);
  await semRolagemLateral(page, { referencia: "janela", repetir: true, mensagem: "rolagem lateral no resumo" });
});
