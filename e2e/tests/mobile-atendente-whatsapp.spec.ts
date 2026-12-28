import { expect, test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { verificaLayout, aplicarTema } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { SENHA } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { SEGREDO_WEBHOOK_WA as SEGREDO } from "./helpers/webhook-whatsapp";
import { abrirContaNoToque } from "./helpers/navegacao";

// WA-02: as duas chaves do Assistente pelo WhatsApp. A da empresa (desligada por padrão) fica em Assistente › Configurações (engrenagem do
// painel); a da pessoa, em Minha conta › Celular e códigos, e só liga com o celular confirmado e a chave da empresa ligada. A API do E2E usa
// o WhatsApp simulado e o provedor de IA falso (nada sai para a rede). Roda no computador e em todos os perfis de toque.

function numeroNovo(): { digitado: string; e164: string } {
  const r = String(Math.floor(Math.random() * 1e8)).padStart(8, "0");
  return { digitado: `(71) 9${r.slice(0, 4)}-${r.slice(4)}`, e164: `+55719${r}` };
}

async function codigoWhatsApp(request: APIRequestContext, e164: string): Promise<string> {
  let codigo = "";
  await expect
    .poll(
      async () => {
        const r = await request.get(`${base}/v1/teste/whatsapp?numero=${encodeURIComponent(e164)}`, { failOnStatusCode: false });
        if (!r.ok()) return "";
        codigo = (await r.json()).codigo as string;
        return codigo;
      },
      { timeout: 20_000 },
    )
    .not.toBe("");
  return codigo;
}

async function abrirCelular(page: Page, info: TestInfo) {
  if (!perfil(info).toque) {
    await page.getByTestId("menu-conta").click();
    await page.getByTestId("celular").click();
  } else {
    await abrirContaNoToque(page);
    await page.getByTestId("gaveta-celular").click();
  }
}

async function conferir(page: Page, info: TestInfo, nome: string, raiz = ".modal") {
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    if (perfil(info).toque) await verificaLayout(page, { formularios: true, navegacao: `${raiz} .btn, ${raiz} .icon-btn, ${raiz} .switch`, conteudo: raiz });
    await page.screenshot({ path: info.outputPath(`${nome}-${tema}.png`), fullPage: true });
  }
  await aplicarTema(page, "light");
}

test("a empresa libera e a pessoa aceita o Assistente pelo WhatsApp; o webhook exige o segredo", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = `atendente.${info.project.name}.${Date.now()}@nitrous.test`;
  const r = await cadastrarConfirmado(page.request, base + "/v1/auth/cadastro", { data: { empresa: "Atendente WhatsApp", nome: "Admin Atendente", email, senha: SENHA } });
  expect(r.ok(), await r.text()).toBeTruthy();
  await page.goto("/");
  await fazerDepois(page);
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
  const login = await page.request.post(`${base}/v1/auth/login`, { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const cel = numeroNovo();

  // 1. a chave da empresa nasce desligada e se liga na engrenagem do painel do Assistente
  expect((await (await page.request.get(`${base}/v1/ia/config`, { headers: h })).json()).whatsapp_ligado).toBe(false);
  await page.getByTestId("assistente-ia").click();
  await expect(page.getByTestId("painel-ia")).toBeVisible();
  await page.getByTestId("ia-config-abrir").click();
  const cfg = page.getByRole("dialog", { name: "Configurações do Assistente" });
  const chaveEmpresa = cfg.getByRole("switch", { name: "Permitir o Assistente pelo WhatsApp" });
  await expect(chaveEmpresa).toHaveAttribute("aria-checked", "false");
  await conferir(page, info, "00-config-desligada", "[data-testid=ia-config]");
  await chaveEmpresa.click();
  await expect(chaveEmpresa).toHaveAttribute("aria-checked", "true");
  await expect(page.getByText("Assistente pelo WhatsApp liberado")).toBeVisible();
  expect((await (await page.request.get(`${base}/v1/ia/config`, { headers: h })).json()).whatsapp_ligado).toBe(true);
  await conferir(page, info, "01-config-ligada", "[data-testid=ia-config]");
  await page.keyboard.press("Escape");
  await expect(cfg).toBeHidden();
  await page.keyboard.press("Escape"); // fecha o painel do Assistente

  // 2. a pessoa cadastra e confirma o celular e liga o aceite
  await abrirCelular(page, info);
  const modal = page.getByRole("dialog", { name: "Celular e códigos" });
  await expect(modal.getByTestId("atendente-cartao")).toHaveCount(0); // sem celular confirmado não há o que ligar
  await modal.getByTestId("celular-trocar").click();
  await modal.getByTestId("celular-numero").fill(cel.digitado);
  await modal.getByTestId("celular-senha").fill(SENHA);
  await modal.getByTestId("celular-enviar").click();
  await modal.getByTestId("dfa-codigo").fill(await codigoWhatsApp(page.request, cel.e164));
  await expect(page.getByText("Celular confirmado")).toBeVisible();
  const cartao = modal.getByTestId("atendente-cartao");
  const chavePessoa = cartao.getByRole("switch", { name: "Conversar com o Assistente pelo WhatsApp" });
  await expect(chavePessoa).toHaveAttribute("aria-checked", "false");
  await expect(cartao.getByTestId("atendente-texto")).toContainText("Envie mensagens ao número do Nitrous");
  await conferir(page, info, "02-celular-atendente-desligado", "[data-testid=celular-modal]");
  await chavePessoa.click();
  await expect(chavePessoa).toHaveAttribute("aria-checked", "true");
  await expect(page.getByText("Você já pode conversar com o Assistente pelo WhatsApp")).toBeVisible();
  const estado = async () => (await (await page.request.get(`${base}/v1/auth/celular`, { headers: h })).json());
  expect((await estado()).atendente).toBe(true);
  await conferir(page, info, "03-celular-atendente-ligado", "[data-testid=celular-modal]");
  await chavePessoa.click();
  await expect(chavePessoa).toHaveAttribute("aria-checked", "false");
  expect((await estado()).atendente).toBe(false);
  await chavePessoa.click();
  await expect(chavePessoa).toHaveAttribute("aria-checked", "true");
  await page.keyboard.press("Escape");

  // 3. a empresa desliga a chave: a pessoa continua com o aceite, mas o cartão avisa
  expect((await page.request.put(`${base}/v1/ia/config`, { headers: h, data: { ligada: true, teto_microusd: 1000000, reserva_resumo_microusd: 50000, whatsapp_ligado: false } })).ok()).toBeTruthy();
  await abrirCelular(page, info);
  await expect(modal.getByTestId("atendente-texto")).toContainText("a sua empresa desativou");
  await conferir(page, info, "04-celular-empresa-desligou", "[data-testid=celular-modal]");
  await page.keyboard.press("Escape");

  // 4. o webhook da Evolution só aceita o segredo (sem segredo ou com segredo errado: 401; com o certo, a mensagem de um número
  // desconhecido é ignorada em silêncio)
  const corpo = { event: "messages.upsert", instance: "nitrous", data: { key: { remoteJid: "5571900000000@s.whatsapp.net", fromMe: false, id: `E2E${Date.now()}` }, message: { conversation: "oi" } } };
  expect((await page.request.post(`${base}/v1/publico/whatsapp/evolution`, { data: corpo, failOnStatusCode: false })).status()).toBe(401);
  expect((await page.request.post(`${base}/v1/publico/whatsapp/evolution`, { data: corpo, headers: { Authorization: "Bearer segredo-errado-segredo-errado-segredo" }, failOnStatusCode: false })).status()).toBe(401);
  expect((await page.request.post(`${base}/v1/publico/whatsapp/evolution`, { data: corpo, headers: { Authorization: `Bearer ${SEGREDO}` } })).ok()).toBeTruthy();
});
