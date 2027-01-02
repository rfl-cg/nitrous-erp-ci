import { expect, test, type Page } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { conferirNosTemas, semRolagemLateral, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { TEMPO } from "./helpers/tempos";
import { abrirContaNoToque } from "./helpers/navegacao";

// CON-11: «Conectar Telegram» em Minha conta (computador e perfis de toque). A API do E2E precisa de NITROUS_TELEGRAM_FALSO=1 (o Telegram de
// mentira montado em /v1/teste/telegram, que aceita qualquer token «id:segredo»); sem ele o teste se pula. Nada sai para a rede.
// O fluxo: a empresa liga o Telegram com um bot próprio de teste, a pessoa gera o link de uso único, o «Telegram» toca em Iniciar (o teste
// entrega o /start ao webhook com o segredo que o setWebhook registrou) e o cartão passa a mostrar o chat conectado e as preferências.

const TOKEN = "777000:token-de-teste-do-e2e-telegram";
const UPDATE_ID = 500001; // fixo: cada teste tem a sua empresa, e o dedupe do webhook é por empresa e update

async function abrirCelular(page: Page, toque: boolean) {
  if (!toque) {
    await page.getByTestId("menu-conta").click();
    await page.getByTestId("celular").click();
  } else {
    await abrirContaNoToque(page);
    await page.getByTestId("gaveta-celular").click();
  }
}

test("Minha conta: conectar o Telegram por link de uso único, escolher o espelho e desconectar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const toque = perfil(info).toque;
  const { email, cabecalho: h } = await empresaPorApi(request, { prefixo: "telegram", empresa: "Telegram E2E", nome: "Admin Telegram", base }, info);

  // a empresa liga o Telegram com um bot próprio (o Telegram falso aceita o token)
  const ligar = await request.put(`${base}/v1/telegram/empresa`, { headers: h, data: { modo: "proprio", ativo: true, token: TOKEN }, failOnStatusCode: false });
  test.skip(!ligar.ok(), "a API do E2E não está com NITROUS_TELEGRAM_FALSO=1");
  expect((await ligar.json()).tem_token).toBe(true);

  await entrar(page, email, { titulo: "Admin" });
  await fazerDepois(page);
  await abrirCelular(page, toque);
  const cartao = page.getByTestId("telegram-cartao");
  await expect(cartao).toBeVisible();
  await expect(page.getByTestId("telegram-texto")).toContainText("Conecte o seu Telegram");
  if (toque) await verificaLayout(page, { formularios: true, navegacao: ".modal .btn, .modal .icon-btn, .modal .switch", conteudo: ".modal" });
  await semRolagemLateral(page);

  // gera o link: abre o Telegram (aqui, o teste), código de uso único
  await page.getByTestId("telegram-conectar").click();
  const link = page.getByTestId("telegram-link");
  await expect(link).toBeVisible();
  const href = (await link.getAttribute("href")) ?? "";
  expect(href).toMatch(/^https:\/\/t\.me\/bot_777000\?start=[A-Za-z0-9_-]{20,}$/);
  const codigo = href.split("?start=")[1];
  if (toque) await verificaLayout(page, { formularios: true, navegacao: ".modal .btn, .modal .icon-btn, .modal .switch", conteudo: ".modal" });

  // o «Telegram» entrega o /start ao webhook, com o segredo registrado no setWebhook
  const wh = await (await request.get(`${base}/v1/teste/telegram/_webhook?token=${encodeURIComponent(TOKEN)}`)).json();
  expect(wh.ok).toBe(true);
  const update = { update_id: UPDATE_ID, message: { message_id: 1, date: 1, text: `/start ${codigo}`, chat: { id: 90909, type: "private" }, from: { id: 90909, is_bot: false, first_name: "Admin", username: "admin_e2e" } } };
  const envio = await request.post(wh.url.replace(/^https?:\/\/[^/]+/, base), { headers: { "X-Telegram-Bot-Api-Secret-Token": wh.secret }, data: update });
  expect(envio.ok()).toBeTruthy();
  // um segredo errado nunca entra
  const intruso = await request.post(wh.url.replace(/^https?:\/\/[^/]+/, base), { headers: { "X-Telegram-Bot-Api-Secret-Token": "errado" }, data: update, failOnStatusCode: false });
  expect(intruso.status()).toBe(401);

  await expect(page.getByTestId("telegram-texto")).toContainText("Conectado", { timeout: 20_000 });
  await expect(page.getByTestId("telegram-desconectar")).toBeVisible();

  // preferências do espelho do sino
  const prefs = page.getByTestId("telegram-preferencias");
  await expect(prefs).toBeVisible();
  // opt-in: o espelho nasce desligado, com o aviso de que o texto passa pelos servidores do Telegram
  await expect(page.getByTestId("telegram-aviso-privacidade")).toContainText("servidores do Telegram");
  const geral = prefs.getByRole("switch", { name: "Espelhar os avisos do sino no Telegram" });
  await expect(geral).toHaveAttribute("aria-checked", "false");
  await geral.click();
  await expect(geral).toHaveAttribute("aria-checked", "true");
  const sistema = prefs.getByRole("switch", { name: "Espelhar Sistema e aprovações" });
  await expect(sistema).toHaveAttribute("aria-checked", "false");
  await sistema.click();
  await expect(sistema).toHaveAttribute("aria-checked", "true");
  expect((await (await request.get(`${base}/v1/telegram`, { headers: h })).json()).categorias.find((c: { categoria: string }) => c.categoria === "sistema").ativo).toBe(true);
  await conferirNosTemas(page, info, "telegram-conectado", { navegacao: ".modal .btn, .modal .icon-btn, .modal .switch", conteudo: ".modal" });

  // desconectar
  await page.getByTestId("telegram-desconectar").click();
  await expect(page.getByTestId("telegram-conectar")).toBeVisible();
  expect((await (await request.get(`${base}/v1/telegram`, { headers: h })).json()).conectado).toBe(false);
});
