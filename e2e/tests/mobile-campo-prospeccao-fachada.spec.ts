import { randomUUID } from "node:crypto";
import { expect, test, type Page } from "@playwright/test";
import { verificaLayout, emTodasAsLarguras } from "./helpers/layout";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { respostaProblema } from "./helpers/falhar-rota";
import { TEMPO } from "./helpers/tempos";

// LX-06b: a foto da fachada é lida pela IA (leitor falso do E2E, NITROUS_AI_MONITOR_FALSO) e SUGERE telefone, ramo e nome;
// o que a pessoa digitou nunca é sobrescrito, sem sinal a leitura espera o sinal voltar e uma falha da IA não bloqueia o cadastro.

const latitude = -12.9714;
const longitude = -38.5014;
const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");
const continuar = (page: Page) => page.getByRole("button", { name: "Continuar", exact: true }).click();

async function foto(page: Page) {
  await page.getByTestId("prospeccao-arquivo").setInputFiles({ name: "fachada.png", mimeType: "image/png", buffer: png });
  await expect(page.getByAltText("Prévia da foto da fachada")).toBeVisible();
}

test("lê a fachada por IA, sugere sem sobrescrever o digitado e segue sem a IA", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const u = info.project.use;
  const contexto = await contextoDoPerfil(browser, info, {
    viewportPadrao: { width: 1920, height: 1080 }, geolocation: { latitude, longitude, accuracy: 9 }, permissions: ["geolocation"],
  });
  const page = await contexto.newPage();
  const sufixo = randomUUID().slice(0, 8);
  try {
    await contexto.route("**/tile.openstreetmap.org/**", (route) => route.fulfill({ contentType: "image/png", body: png }));
    await cadastrarEmpresa(page, `Fachada ${sufixo}`, emailUnico("fachada", info), { nome: "Admin Fachada", senha: SENHA });
    await page.goto("/campo/prospeccao");
    const larguras = u.hasTouch ? [page.viewportSize()!.width] : [1920, 1366];
    const tela = async () => {
      await emTodasAsLarguras(page, async () => {
        await verificaLayout(page, { navegacao: ".ps-etapas", minimo: u.hasTouch ? 44 : 28, formularios: true });
      }, { larguras, altura: u.viewport?.height ?? 1000 });
    };

    // 1) online: nome digitado fica; telefone e ramo vêm da foto; o nome lido é só uma oferta; Desfazer devolve o que estava
    await page.getByRole("button", { name: "Nova prospecção" }).click();
    await page.getByLabel("Nome da fachada").fill("Padaria Digitada");
    await continuar(page);
    await page.getByRole("button", { name: "Usar minha localização" }).click();
    await expect(page.getByText(/GPS com precisão de 9 m/)).toBeVisible();
    await continuar(page);
    await foto(page);
    const lido = page.getByTestId("prospeccao-lido");
    await expect(lido).toContainText("Lido da foto");
    await expect(lido).toContainText("11.222.333/0001-81");
    await tela();
    await page.getByRole("button", { name: "Voltar" }).click();
    await page.getByRole("button", { name: "Voltar" }).click();
    await expect(page.getByLabel("Nome da fachada")).toHaveValue("Padaria Digitada");
    await expect(page.getByLabel("Telefone ou WhatsApp")).toHaveValue("(71) 98888-7777");
    await expect(page.getByLabel("Ramo")).toHaveValue("Padaria");
    await page.getByRole("button", { name: "Desfazer" }).click();
    await expect(page.getByLabel("Telefone ou WhatsApp")).toHaveValue("");
    await expect(page.getByLabel("Ramo")).toHaveValue("");
    await expect(page.getByLabel("Nome da fachada")).toHaveValue("Padaria Digitada");
    await continuar(page);
    await continuar(page);
    await page.getByRole("button", { name: "Salvar prospecção" }).click();
    await expect(page.getByRole("link", { name: /Padaria Digitada/ })).toBeVisible({ timeout: 25_000 });

    // 2) sem sinal na foto: a leitura espera; o telefone digitado nesse meio-tempo NÃO é sobrescrito quando o sinal volta
    await contexto.setGeolocation({ latitude: latitude + 0.02, longitude, accuracy: 9 });
    await page.getByRole("button", { name: "Nova prospecção" }).click();
    await page.getByLabel("Nome da fachada").fill("Bar do Zé");
    await continuar(page);
    await page.getByRole("button", { name: "Usar minha localização" }).click();
    await expect(page.getByText(/GPS com precisão de 9 m/)).toBeVisible();
    await contexto.setOffline(true);
    await expect(page.getByText(/cadastro fica no aparelho/)).toBeVisible();
    await continuar(page);
    await foto(page);
    await expect(page.getByText(/a foto será lida após a reconexão/)).toBeVisible();
    await page.getByRole("button", { name: "Voltar" }).click();
    await page.getByRole("button", { name: "Voltar" }).click();
    await page.getByLabel("Telefone ou WhatsApp").fill("(11) 91111-2222");
    let leituras = 0;
    page.on("request", (r) => r.url().endsWith("/campo/prospeccoes/ler-fachada") && leituras++);
    await contexto.setOffline(false);
    await expect(page.getByTestId("prospeccao-lido")).toContainText("Lido da foto", { timeout: 30_000 });
    expect(leituras, "o sinal voltando lê a foto uma vez só").toBe(1);
    await expect(page.getByLabel("Telefone ou WhatsApp")).toHaveValue("(11) 91111-2222");
    await expect(page.getByLabel("Ramo")).toHaveValue("Padaria");
    await expect(page.getByLabel("Nome da fachada")).toHaveValue("Bar do Zé");
    await page.getByRole("button", { name: /Usar o nome lido/ }).click();
    await expect(page.getByLabel("Nome da fachada")).toHaveValue("Mercadinho Lido da Foto");
    await continuar(page);
    await continuar(page);
    await page.getByRole("button", { name: "Salvar prospecção" }).click();
    await expect(page.getByRole("link", { name: /Mercadinho Lido da Foto/ })).toBeVisible({ timeout: 25_000 });

    // 3) a IA falha: o aviso aparece e o cadastro segue normal
    await page.route("**/v1/campo/prospeccoes/ler-fachada", (route) => route.fulfill(respostaProblema(503, "Service Unavailable", { type: null, detail: null })));
    await contexto.setGeolocation({ latitude: latitude - 0.02, longitude, accuracy: 9 });
    await page.getByRole("button", { name: "Nova prospecção" }).click();
    await page.getByLabel("Nome da fachada").fill("Mercearia Sem IA");
    await continuar(page);
    await page.getByRole("button", { name: "Usar minha localização" }).click();
    await expect(page.getByText(/GPS com precisão de 9 m/)).toBeVisible();
    await continuar(page);
    await foto(page);
    await expect(page.getByText(/Não foi possível ler a foto agora/)).toBeVisible();
    await tela();
    await page.getByRole("button", { name: "Salvar prospecção" }).click();
    await expect(page.getByRole("link", { name: /Mercearia Sem IA/ })).toBeVisible({ timeout: 25_000 });

    // 4) o CNPJ lido da foto vai com o cadastro e já vem preenchido em «Virar cliente»
    await page.getByRole("link", { name: /Mercadinho Lido da Foto/ }).click();
    await page.getByRole("button", { name: "Converter em cliente" }).click();
    await expect(page.getByLabel(/CNPJ/).first()).toHaveValue("11.222.333/0001-81");
  } finally {
    await contexto.close();
  }
});
